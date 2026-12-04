package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/naperu/clarin/internal/domain"
)

var errMCPFileDownload = errors.New("No se pudo descargar el archivo de ChatGPT. Adjunta el archivo de nuevo.")

// The signer chooses the URL path and query. Only the operator chooses eligible
// origins, and the pinned transport checks every address from DNS on each dial.
func mcpFileOrigin(raw string, origins []string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 8192 || strings.ContainsAny(raw, "\\\r\n") || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.Opaque != "" || u.Host != u.Hostname() || u.Path == "" || u.Path == "/" {
		return nil, errMCPFileDownload
	}
	host := strings.ToLower(u.Host)
	official := func(zone string) bool { return host == zone || strings.HasSuffix(host, "."+zone) }
	if !official("oaiusercontent.com") && !official("chatgpt.com") && !official("openai.com") {
		return nil, errMCPFileDownload
	}
	for _, origin := range origins {
		if strings.ToLower(strings.TrimSpace(origin)) == "https://"+host {
			return u, nil
		}
	}
	return nil, errMCPFileDownload
}

func DownloadMCPChatFile(ctx context.Context, raw string, origins []string) ([]byte, error) {
	u, err := mcpFileOrigin(raw, origins)
	if err != nil {
		return nil, err
	}
	client := pinnedPublicHostClient(u.Hostname(), 12*time.Second, errMCPFileDownload)
	defer client.CloseIdleConnections()
	return readMCPChatFile(ctx, u, client)
}

func readMCPChatFile(ctx context.Context, u *url.URL, client *http.Client) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errMCPFileDownload
	}
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := client.Do(req)
	if err != nil {
		return nil, errMCPFileDownload
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > domain.MCPFileMaxBytes || (resp.Header.Get("Content-Encoding") != "" && resp.Header.Get("Content-Encoding") != "identity") {
		return nil, errMCPFileDownload
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, domain.MCPFileMaxBytes+1))
	if err != nil || len(data) == 0 || len(data) > domain.MCPFileMaxBytes {
		return nil, errMCPFileDownload
	}
	return data, nil
}
