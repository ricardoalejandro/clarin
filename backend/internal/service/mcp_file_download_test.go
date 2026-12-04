package service

import (
	"bytes"
	"context"
	"errors"
	"github.com/naperu/clarin/internal/domain"
	"io"
	"net/http"
	"strings"
	"testing"
)

type mcpFileRoundTripper func(*http.Request) (*http.Response, error)

func (f mcpFileRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMCPChatFileDownload(t *testing.T) {
	const origin = "https://files.oaiusercontent.com"
	origins := []string{origin, "https://untrusted.invalid"}
	for _, raw := range []string{"http://files.oaiusercontent.com/qa", "https://localhost/qa", "https://untrusted.invalid/qa", origin + ":8443/qa", "https://qa@files.oaiusercontent.com/qa", origin + "/qa#fragment", "https://different.oaiusercontent.com/qa"} {
		if _, err := mcpFileOrigin(raw, origins); err == nil {
			t.Fatal("source outside configured origin accepted")
		}
	}
	u, err := mcpFileOrigin(origin+"/qa?signature=private-test", origins)
	if err != nil {
		t.Fatal(err)
	}
	client := pinnedPublicHostClient(u.Hostname(), 0, errMCPFileDownload)
	if err := client.CheckRedirect(nil, nil); err == nil {
		t.Fatal("redirect allowed")
	}
	client.Transport = mcpFileRoundTripper(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Fatal("sent credentials")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("file")), Header: make(http.Header)}, nil
	})
	got, err := readMCPChatFile(context.Background(), u, client)
	if err != nil || string(got) != "file" {
		t.Fatal("bounded download failed")
	}
	client.Transport = mcpFileRoundTripper(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, ContentLength: -1, Body: io.NopCloser(bytes.NewReader(make([]byte, domain.MCPFileMaxBytes+1)))}, nil
	})
	if _, err = readMCPChatFile(context.Background(), u, client); err == nil {
		t.Fatal("oversized stream accepted")
	}
	client.Transport = mcpFileRoundTripper(func(*http.Request) (*http.Response, error) { return nil, errors.New("private-test") })
	if _, err = readMCPChatFile(context.Background(), u, client); err == nil || strings.Contains(err.Error(), "private-test") {
		t.Fatal("error leaked a signed URL")
	}
}
