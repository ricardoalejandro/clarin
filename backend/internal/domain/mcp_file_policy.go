package domain

import (
	"errors"
	"net"
	"regexp"
	"strings"
)

const (
	MCPFileModeRestricted = "restricted"
	MCPFileModeTrusted    = "trusted"
)

type MCPFilePolicy struct {
	Mode    string   `json:"file_download_mode"`
	Origins []string `json:"file_origins"`
}

var mcpDNSLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
var mcpDNSSuffix = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)
var ErrMCPFileOrigin = errors.New("Se requiere un origen HTTPS exacto con nombre de dominio público, sin puerto, ruta ni comodines.")

// NormalizeMCPFileOrigin validates an origin's syntax. The downloader must
// also resolve and pin public addresses immediately before connecting.
func NormalizeMCPFileOrigin(raw string) (string, error) {
	origin := strings.ToLower(strings.TrimSpace(raw))
	host, found := strings.CutPrefix(origin, "https://")
	labels := strings.Split(host, ".")
	if !found || len(host) > 253 || len(labels) < 2 || net.ParseIP(host) != nil || !mcpDNSSuffix.MatchString(labels[len(labels)-1]) {
		return "", ErrMCPFileOrigin
	}
	for _, label := range labels {
		if !mcpDNSLabel.MatchString(label) {
			return "", ErrMCPFileOrigin
		}
	}
	switch labels[len(labels)-1] {
	case "localhost", "local", "localdomain", "internal", "arpa", "onion", "lan", "home", "corp", "test", "invalid", "example":
		return "", ErrMCPFileOrigin
	}
	return "https://" + host, nil
}

// A nil list inherits the installation policy. An explicitly empty list
// authorizes no hosts in restricted mode.
func NormalizeMCPFileOrigins(input []string) ([]string, error) {
	if input == nil {
		return nil, nil
	}
	if len(input) > 32 {
		return nil, errors.New("Se admiten hasta 32 orígenes de archivos por conexión.")
	}
	origins := make([]string, 0, len(input))
	seen := make(map[string]bool, len(input))
	for _, raw := range input {
		origin, err := NormalizeMCPFileOrigin(raw)
		if err != nil {
			return nil, err
		}
		if !seen[origin] {
			origins = append(origins, origin)
			seen[origin] = true
		}
	}
	return origins, nil
}
