package metastudio

import (
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Organic only calls Meta. External media URLs are passed to Graph, never
// resolved, downloaded, or proxied by the Clarín server.
type Organic struct {
	BeforeWrite        WriteGuard
	HTTP               *http.Client
	Version, AppSecret string
}

type Page struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	InstagramID       string   `json:"instagram_id"`
	InstagramUsername string   `json:"instagram_username"`
	InstagramStories  *bool    `json:"instagram_stories,omitempty"`
	Tasks             []string `json:"tasks"`
}

// Catalogs saved before story eligibility was available have no flag. The
// worker always checks the current Page again before creating a container.
func (p Page) ValidateInstagramFormat(format string) error {
	if format == "story" && p.InstagramStories != nil && !*p.InstagramStories {
		return notice("Las historias de Instagram requieren una cuenta comercial. Elige otra cuenta u otro formato.")
	}
	return nil
}

type Post struct {
	Platform    string   `json:"platform"`
	PageID      string   `json:"page_id"`
	InstagramID string   `json:"instagram_id"`
	Format      string   `json:"format"`
	Text        string   `json:"text"`
	Link        string   `json:"link"`
	AltText     string   `json:"alt_text"`
	Media       []string `json:"media"`
}

type OrganicProgress struct {
	AwaitingConfirmation bool
	State                json.RawMessage
	PublishedID          string
	Wait                 time.Duration
}

type PostReport struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	Permalink string `json:"permalink"`
	CreatedAt string `json:"created_at"`
	MediaType string `json:"media_type"`
	Likes     int    `json:"likes"`
	Comments  int    `json:"comments"`
}

var (
	organicID         = regexp.MustCompile(`^[1-9][0-9]{0,31}$`)
	organicHost       = regexp.MustCompile(`(?i)^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
	organicTags       = regexp.MustCompile(`(?:^|[^\pL\pN_])([#@])[\pL\pN_]`)
	organicSecret     = regexp.MustCompile(`(?i)(?:^|\W)(?:sk-[a-z0-9_-]{16,}|(?-i:EAA)[A-Za-z0-9_-]{28,}|(?:access_token|appsecret_proof|client_secret|api_key|authorization|refresh_token)\s*[:=])`)
	errOrganicFormat  = notice("Revisa el formato y los campos de la publicación para esta red social.")
	errOrganicURL     = notice("Usa una URL HTTPS pública sin credenciales ni direcciones internas.")
	errOrganicAccount = notice("La página o la cuenta de Instagram ya no está disponible con estos permisos. Actualiza la conexión.")
	errOrganicMedia   = notice("Meta no pudo procesar el contenido. Revisa el archivo, su disponibilidad y los requisitos de la red.")
	errOrganicCursor  = notice("El progreso de la publicación no coincide con el contenido. Revisa la solicitud.")
	errOrganicQuota   = notice("Meta alcanzó un límite temporal de publicaciones o solicitudes. Inténtalo más tarde.")
)

func ValidTitle(title string) bool { return organicText(title, 120) && strings.TrimSpace(title) != "" }

func organicText(text string, limit int) bool {
	return utf8.ValidString(text) && utf8.RuneCountInString(text) <= limit && !credentialInText.MatchString(text) &&
		!organicSecret.MatchString(text) && strings.IndexFunc(text, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t'
	}) < 0
}

func publicOrganicURL(raw string) (*url.URL, bool) {
	if len(raw) > 4096 || strings.ContainsAny(raw, "\\ \r\n\t#") || !organicText(raw, 4096) {
		return nil, false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Opaque != "" || (u.Port() != "" && u.Port() != "443") || strings.HasSuffix(u.Host, ":") {
		return nil, false
	}
	host := strings.ToLower(u.Hostname())
	if len(host) > 253 || net.ParseIP(host) != nil || !organicHost.MatchString(host) {
		return nil, false
	}
	for _, suffix := range []string{".local", ".localhost", ".internal", ".home", ".lan", ".onion", ".invalid", ".test", ".arpa"} {
		if strings.HasSuffix(host, suffix) {
			return nil, false
		}
	}
	decoded, err := url.QueryUnescape(raw)
	if err != nil || strings.ContainsAny(decoded, "\r\n\t\\") || !organicText(decoded, 4096) {
		return nil, false
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, false
	}
	for field := range query {
		if secretName.MatchString(field) {
			return nil, false
		}
	}
	return u, true
}

func mediaKind(raw string) string {
	u, ok := publicOrganicURL(raw)
	if !ok {
		return ""
	}
	return mediaPathKind(u.Path)
}

func mediaPathKind(file string) string {
	switch strings.ToLower(path.Ext(file)) {
	case ".jpg", ".jpeg":
		return "jpeg"
	case ".png":
		return "png"
	case ".mp4", ".mov":
		return "video"
	}
	return "unsupported"
}

func (p Post) Validate() error {
	ig := p.Platform == "instagram"
	if (!ig && p.Platform != "facebook") || !organicID.MatchString(p.PageID) ||
		((ig || p.InstagramID != "") && !organicID.MatchString(p.InstagramID)) {
		return errOrganicFormat
	}
	limit := 5000
	if ig {
		limit = 2200
	}
	if !organicText(p.Text, limit) || !organicText(p.AltText, 1000) {
		return notice("Revisa la extensión del texto y evita incluir credenciales.")
	}
	if ig {
		tags, mentions := 0, 0
		for _, match := range organicTags.FindAllStringSubmatch(p.Text, -1) {
			if match[1] == "#" {
				tags++
			} else {
				mentions++
			}
		}
		if tags > 30 || mentions > 20 {
			return notice("Instagram admite hasta 30 hashtags y 20 menciones en el texto.")
		}
	}
	if (p.Format != "link" && p.Link != "") || (p.Format != "photo" && p.AltText != "") {
		return errOrganicFormat
	}
	switch p.Format {
	case "text":
		if ig || len(p.Media) != 0 || strings.TrimSpace(p.Text) == "" {
			return errOrganicFormat
		}
	case "link":
		if ig || len(p.Media) != 0 {
			return errOrganicFormat
		}
		if _, ok := publicOrganicURL(p.Link); !ok {
			return errOrganicURL
		}
	case "photo", "reel", "story":
		if len(p.Media) != 1 || (p.Format == "story" && (!ig || p.Text != "")) {
			return errOrganicFormat
		}
	case "carousel":
		if !ig || len(p.Media) < 2 || len(p.Media) > 20 {
			return notice("El carrusel de Instagram necesita entre 2 y 20 archivos.")
		}
	default:
		return errOrganicFormat
	}
	for _, media := range p.Media {
		kind := mediaKind(media)
		switch {
		case kind == "":
			return errOrganicURL
		case p.Format == "reel" && kind != "video":
			return notice("Usa un vídeo MP4 o MOV para el reel.")
		case kind == "unsupported" || (kind == "png" && ig) || (kind == "video" && p.Format == "photo"):
			if ig {
				return notice("Usa fotos JPEG y vídeos MP4 o MOV en Instagram.")
			}
			return notice("Usa una foto JPEG o PNG en Facebook.")
		}
	}
	return nil
}
