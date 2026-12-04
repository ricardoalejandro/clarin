package domain

import (
	"slices"
	"strings"
	"testing"
)

func TestMCPFilePolicyOrigins(t *testing.T) {
	for _, raw := range []string{"http://cdn.example.net", "https://*.example.net", "https://cdn.example.net/", "https://cdn.example.net:443", "https://cdn.example.net?", "https://cdn.example.net#x", "https://who@cdn.example.net", "https://localhost", "https://service.internal", "https://127.0.0.1", "https://[::1]", "https://a..example.net", "https://storage.example.net.", "https://" + strings.Repeat("x", 64) + ".net"} {
		if _, err := NormalizeMCPFileOrigin(raw); err == nil {
			t.Errorf("accepted invalid origin %q", raw)
		}
	}
	origins, err := NormalizeMCPFileOrigins([]string{" HTTPS://CDN.Example.Net ", "https://cdn.example.net", "https://files.example.org"})
	if err != nil || !slices.Equal(origins, []string{"https://cdn.example.net", "https://files.example.org"}) {
		t.Fatal(origins, err)
	}
	inherited, err := NormalizeMCPFileOrigins(nil)
	if err != nil || inherited != nil {
		t.Fatal("lost inheritance")
	}
	none, err := NormalizeMCPFileOrigins([]string{})
	if err != nil || none == nil || len(none) != 0 {
		t.Fatal("lost explicit empty list")
	}
	if _, err := NormalizeMCPFileOrigins(make([]string, 33)); err == nil {
		t.Fatal("unbounded list")
	}
}
