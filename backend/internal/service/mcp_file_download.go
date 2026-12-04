package service

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/naperu/clarin/internal/domain"
)

var errMCPFileDownload = errors.New("conexión de descarga rechazada")
var mcpLogHostname = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)

type MCPFileDownload struct {
	Data                  []byte
	Filename, ContentType string
}

// Only these locally generated fields may leave the downloader. URL errors can
// contain the complete signed URL, including on redirect and body read errors.
type mcpFileFailure struct {
	stage, class string
	status       int
}

func (e *mcpFileFailure) Error() string {
	switch e.stage {
	case "origin":
		return "El servidor del archivo no figura entre los orígenes permitidos para esta conexión en Clarín."
	case "egress":
		return "El descargador de adjuntos de Clarín no está disponible. Vuelve a intentarlo con la misma clave de envío."
	case "url":
		return "El enlace de descarga del archivo de ChatGPT no es válido. Vuelve a adjuntar el archivo."
	case "http":
		switch e.status {
		case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusGone:
			return fmt.Sprintf("El servidor de archivos de ChatGPT respondió HTTP %d. Vuelve a adjuntar el archivo para obtener un enlace nuevo.", e.status)
		}
		return fmt.Sprintf("El servidor de archivos de ChatGPT respondió HTTP %d.", e.status)
	case "size":
		return "El archivo de ChatGPT supera el máximo de 32 MiB."
	case "body":
		if e.class == "empty" {
			return "ChatGPT devolvió un archivo vacío. Vuelve a adjuntar el archivo."
		}
	}
	return fmt.Sprintf("Clarín no pudo descargar el archivo de ChatGPT (%s).", e.class)
}

func allowedMCPFileHost(host string, policy domain.MCPFilePolicy, defaults []string) bool {
	origin, err := domain.NormalizeMCPFileOrigin("https://" + host)
	if err != nil {
		return false
	}
	switch policy.Mode {
	case domain.MCPFileModeTrusted:
		return true
	case domain.MCPFileModeRestricted:
	default:
		return false
	}
	origins := policy.Origins
	if origins == nil {
		// Legacy global origins were restricted to these provider domains.
		official := func(zone string) bool { return host == zone || strings.HasSuffix(host, "."+zone) }
		if !official("oaiusercontent.com") && !official("chatgpt.com") && !official("openai.com") {
			return false
		}
		origins = defaults
	}
	for _, configured := range origins {
		if strings.EqualFold(strings.TrimSpace(configured), origin) {
			return true
		}
	}
	return false
}

// The signer chooses the URL path and query. Only the operator chooses eligible
// origins, and the pinned transport checks every address from DNS on each dial.
func mcpFileOrigin(raw string, policy domain.MCPFilePolicy, defaults []string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 8192 || strings.ContainsAny(raw, "\\\r\n") || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.Opaque != "" || u.Host != u.Hostname() || u.Path == "" || u.Path == "/" {
		return nil, &mcpFileFailure{stage: "url", class: "invalid_url"}
	}
	host := strings.ToLower(u.Host)
	if !allowedMCPFileHost(host, policy, defaults) {
		return nil, &mcpFileFailure{stage: "origin", class: "not_allowed"}
	}
	return u, nil
}

func DownloadMCPChatFile(ctx context.Context, raw string, policy domain.MCPFilePolicy, defaults []string, socket string) (download MCPFileDownload, err error) {
	start := time.Now()
	defer func() {
		var failure *mcpFileFailure
		if err == nil {
			u, _ := url.Parse(raw)
			log.Printf("[MCPFileDownload] stage=complete host=%q origin_allowed=true http_status=200 class=ok elapsed_ms=%d", strings.ToLower(u.Hostname()), time.Since(start).Milliseconds())
		}
		if errors.As(err, &failure) {
			host := ""
			if u, parseErr := url.Parse(raw); parseErr == nil {
				h := strings.ToLower(u.Hostname())
				if len(h) <= 253 && net.ParseIP(h) == nil && mcpLogHostname.MatchString(h) {
					host = h
				}
			}
			log.Printf("[MCPFileDownload] stage=%s host=%q origin_allowed=%t http_status=%d class=%s",
				failure.stage, host, allowedMCPFileHost(host, policy, defaults), failure.status, failure.class)
		}
	}()
	u, err := mcpFileOrigin(raw, policy, defaults)
	if err != nil {
		return download, err
	}
	if socket != "" {
		return downloadViaMCPEgress(ctx, u, socket)
	}
	// Older installations can still download explicitly permitted origins.
	// A trusted connection must always use the isolated egress worker.
	if policy.Mode == domain.MCPFileModeTrusted {
		return download, &mcpFileFailure{stage: "egress", class: "unavailable"}
	}
	return fetchMCPFile(ctx, u)
}

func fetchMCPFile(ctx context.Context, u *url.URL) (MCPFileDownload, error) {
	client := pinnedPublicHostClient(u.Hostname(), 25*time.Second, errMCPFileDownload)
	client.Transport.(*http.Transport).MaxResponseHeaderBytes = 32 << 10
	// Keep the original HTTP status for diagnostics without following Location.
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	defer client.CloseIdleConnections()
	return readMCPChatFile(ctx, u, client)
}

func downloadErrorClass(err error) string {
	var network net.Error
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	var alert tls.AlertError
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &network) && network.Timeout():
		return "timeout"
	case errors.Is(err, errPublicHostDNS) || errors.As(err, &dns):
		return "dns"
	case errors.As(err, &cert) || errors.As(err, &record) || errors.As(err, &alert):
		return "tls"
	case errors.Is(err, errMCPFileDownload):
		return "address_blocked"
	default:
		return "transport"
	}
}

func readMCPChatFile(ctx context.Context, u *url.URL, client *http.Client) (download MCPFileDownload, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return download, &mcpFileFailure{stage: "url", class: "invalid_request"}
	}
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := client.Do(req)
	if err != nil {
		return download, &mcpFileFailure{stage: "connect", class: downloadErrorClass(err)}
	}
	defer resp.Body.Close()
	return readMCPFileResponse(resp)
}

func readMCPFileResponse(resp *http.Response) (download MCPFileDownload, err error) {
	status := resp.StatusCode
	if status != http.StatusOK {
		return download, &mcpFileFailure{stage: "http", class: "status", status: status}
	}
	if resp.ContentLength > domain.MCPFileMaxBytes {
		return download, &mcpFileFailure{stage: "size", class: "too_large", status: status}
	}
	if encoding := resp.Header.Get("Content-Encoding"); encoding != "" && !strings.EqualFold(encoding, "identity") {
		return download, &mcpFileFailure{stage: "body", class: "content_encoding", status: status}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, domain.MCPFileMaxBytes+1))
	if err != nil {
		return download, &mcpFileFailure{stage: "body", class: downloadErrorClass(err), status: status}
	}
	if len(data) == 0 {
		return download, &mcpFileFailure{stage: "body", class: "empty", status: status}
	}
	if len(data) > domain.MCPFileMaxBytes {
		return download, &mcpFileFailure{stage: "size", class: "too_large", status: status}
	}
	download.Data = data
	download.ContentType, _, _ = mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if _, params, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition")); err == nil {
		name := params["filename"]
		if utf8.ValidString(name) && utf8.RuneCountInString(name) <= 180 && !strings.ContainsAny(name, "/\\") && strings.IndexFunc(name, unicode.IsControl) < 0 {
			download.Filename = name
		}
	}
	return download, nil
}
