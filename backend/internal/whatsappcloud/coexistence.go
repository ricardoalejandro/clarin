package whatsappcloud

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var decimalID = regexp.MustCompile("^[0-9]{1,32}$")

func (c *Client) RequestSync(ctx context.Context, token, phone, kind string) (string, error) {
	if !decimalID.MatchString(phone) || (kind != "history" && kind != "smb_app_state_sync") {
		return "", errors.New("invalid WhatsApp sync request")
	}
	var response struct {
		ID string `json:"request_id"`
	}
	err := c.do(ctx, http.MethodPost, c.objectURL(phone, "smb_app_data"), token, map[string]string{"messaging_product": "whatsapp", "sync_type": kind}, &response)
	if err != nil {
		return "", err
	}
	if response.ID == "" || len(response.ID) > 300 {
		return "", ErrSendOutcomeUnknown
	}
	return response.ID, nil
}

type TextTemplate struct {
	Name     string   `json:"name"`
	Language string   `json:"language"`
	Category string   `json:"category"`
	Header   string   `json:"header"`
	Body     string   `json:"body"`
	Footer   string   `json:"footer"`
	Examples []string `json:"examples"`
}

var templateName = regexp.MustCompile("^[a-z0-9_]{1,128}$")
var templateLanguage = regexp.MustCompile("^[a-z]{2,3}(_[A-Z]{2})?$")
var parameter = regexp.MustCompile(`\{\{([1-9][0-9]?)\}\}`)

func (t TextTemplate) Components() (json.RawMessage, error) {
	if !templateName.MatchString(t.Name) || !templateLanguage.MatchString(t.Language) || (t.Category != "UTILITY" && t.Category != "MARKETING") {
		return nil, errors.New("Revisa el nombre, el idioma y la categoría de la plantilla.")
	}
	if strings.TrimSpace(t.Body) == "" || utf8.RuneCountInString(t.Body) > 1024 || utf8.RuneCountInString(t.Header) > 60 || utf8.RuneCountInString(t.Footer) > 60 ||
		strings.ContainsAny(t.Header+t.Footer, "{}\n\r") || strings.ContainsAny(parameter.ReplaceAllString(t.Body, ""), "{}") {
		return nil, errors.New("Revisa el texto y escribe las variables solo en el cuerpo, como {{1}}.")
	}
	matches := parameter.FindAllStringSubmatch(t.Body, -1)
	if len(matches) != len(t.Examples) || len(matches) > 10 {
		return nil, errors.New("Incluye un ejemplo por variable, hasta diez.")
	}
	for i, m := range matches {
		if m[1] != strconv.Itoa(i+1) || strings.TrimSpace(t.Examples[i]) == "" || utf8.RuneCountInString(t.Examples[i]) > 160 {
			return nil, errors.New("Numera las variables en orden desde {{1}} y completa los ejemplos.")
		}
	}
	components := []map[string]any{}
	if t.Header != "" {
		components = append(components, map[string]any{"type": "HEADER", "format": "TEXT", "text": t.Header})
	}
	body := map[string]any{"type": "BODY", "text": t.Body}
	if len(t.Examples) > 0 {
		body["example"] = map[string]any{"body_text": [][]string{t.Examples}}
	}
	components = append(components, body)
	if t.Footer != "" {
		components = append(components, map[string]any{"type": "FOOTER", "text": t.Footer})
	}
	return json.Marshal(components)
}

func (c *Client) SubmitTemplate(ctx context.Context, token, waba string, t TextTemplate) (Template, error) {
	var out Template
	components, err := t.Components()
	if err != nil {
		return out, err
	}
	if !decimalID.MatchString(waba) {
		return out, errors.New("invalid account")
	}
	err = c.do(ctx, http.MethodPost, c.objectURL(waba, "message_templates"), token, map[string]any{
		"name": t.Name, "category": t.Category, "language": t.Language, "components": components,
	}, &out)
	if err == nil && !decimalID.MatchString(out.ID) {
		err = ErrSendOutcomeUnknown
	}
	return out, err
}

const maxCloudMedia = int64(32 << 20)

var ErrMediaUnavailable = errors.New("cloud attachment unavailable")
var ErrMediaTooLarge = errors.New("cloud attachment exceeds its size limit")

func trustedMediaURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.User == nil && u.Fragment == "" &&
		(u.Host == "lookaside.fbsbx.com" || u.Host == "lookaside.facebook.com") && strings.HasPrefix(u.Path, "/whatsapp_business/")
}

// Download only on an authenticated view. The client never sees the temporary
// provider URL or credentials, and no external redirect receives a bearer.
func (c *Client) Media(ctx context.Context, token, phone, id string) ([]byte, string, error) {
	var item struct {
		URL    string `json:"url"`
		Size   int64  `json:"file_size"`
		MIME   string `json:"mime_type"`
		SHA256 string `json:"sha256"`
		ID     string `json:"id"`
	}
	if !decimalID.MatchString(id) || !decimalID.MatchString(phone) {
		return nil, "", ErrMediaUnavailable
	}
	if err := c.do(ctx, http.MethodGet, c.objectURL(id, "")+"?phone_number_id="+phone, token, nil, &item); err != nil {
		return nil, "", ErrMediaUnavailable
	}
	if item.ID != id || !trustedMediaURL(item.URL) {
		return nil, "", ErrMediaUnavailable
	}
	if item.Size > maxCloudMedia {
		return nil, "", ErrMediaTooLarge
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, item.URL, nil)
	if err != nil {
		return nil, "", ErrMediaUnavailable
	}
	req.Header.Set("Authorization", "Bearer "+token)
	download := *c.http
	download.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := download.Do(req)
	if err != nil {
		return nil, "", ErrMediaUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, "", ErrMediaUnavailable
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxCloudMedia+1))
	if int64(len(b)) > maxCloudMedia {
		return nil, "", ErrMediaTooLarge
	}
	if err != nil || len(b) == 0 || item.Size > 0 && int64(len(b)) != item.Size {
		return nil, "", ErrMediaUnavailable
	}
	if item.SHA256 != "" {
		sum := sha256.Sum256(b)
		if !strings.EqualFold(hex.EncodeToString(sum[:]), item.SHA256) && base64.StdEncoding.EncodeToString(sum[:]) != item.SHA256 {
			return nil, "", ErrMediaUnavailable
		}
	}
	mime := strings.TrimSpace(strings.Split(item.MIME, ";")[0])
	switch mime {
	case "image/jpeg", "image/png", "image/webp", "audio/aac", "audio/ogg", "audio/mpeg", "audio/mp4", "audio/amr", "video/mp4", "video/3gpp":
	default:
		mime = "application/octet-stream"
	}
	return b, mime, nil
}
