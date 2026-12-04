package service

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/naperu/clarin/internal/domain"
)

type mcpFileRoundTripper func(*http.Request) (*http.Response, error)

func (f mcpFileRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMCPConnectionFilePolicy(t *testing.T) {
	const host = "https://media.example.com"
	const regional = "https://sdmntpreastus3.oaiusercontent.com"
	defaults := []string{"https://files.oaiusercontent.com"}
	restricted := domain.MCPFilePolicy{Mode: domain.MCPFileModeRestricted, Origins: []string{host}}
	trusted := domain.MCPFilePolicy{Mode: domain.MCPFileModeTrusted}
	for _, tc := range []struct {
		policy domain.MCPFilePolicy
		url    string
		allow  bool
	}{
		{restricted, host + "/file", true},
		{restricted, regional + "/file", false},
		{restricted, defaults[0] + "/file", false},
		{domain.MCPFilePolicy{Mode: domain.MCPFileModeRestricted, Origins: []string{}}, defaults[0] + "/file", false},
		{trusted, regional + "/file", true},
		{trusted, host + "/file", true},
		{trusted, "http://media.example.com/file", false},
		{trusted, "https://127.0.0.1/file", false},
		{trusted, "https://localhost/file", false},
		{trusted, host + ":8080/file", false},
		{domain.MCPFilePolicy{}, host + "/file", false},
	} {
		_, err := mcpFileOrigin(tc.url, tc.policy, defaults)
		if (err == nil) != tc.allow {
			t.Errorf("policy %q, URL %q: expected allow=%t", tc.policy.Mode, tc.url, tc.allow)
		}
	}
}

func TestMCPChatFileDownload(t *testing.T) {
	const origin = "https://files.oaiusercontent.com"
	inherited := domain.MCPFilePolicy{Mode: domain.MCPFileModeRestricted}
	origins := []string{origin, "https://untrusted.invalid"}
	for _, raw := range []string{"http://files.oaiusercontent.com/qa", "https://localhost/qa", "https://untrusted.invalid/qa", origin + ":8443/qa", "https://qa@files.oaiusercontent.com/qa", origin + "/qa#fragment", "https://different.oaiusercontent.com/qa"} {
		if _, err := mcpFileOrigin(raw, inherited, origins); err == nil {
			t.Fatal("source outside configured origin accepted")
		}
	}
	u, err := mcpFileOrigin(origin+"/qa?signature=private-test", inherited, origins)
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
		headers := http.Header{}
		headers.Set("Content-Disposition", "attachment; filename*=UTF-8''mi%20archivo.docx")
		headers.Set("Content-Type", "application/octet-stream")
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("file")), Header: headers}, nil
	})
	got, err := readMCPChatFile(context.Background(), u, client)
	if err != nil || string(got.Data) != "file" || got.Filename != "mi archivo.docx" || got.ContentType != "application/octet-stream" {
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

func TestMCPFileDownloadDiagnostics(t *testing.T) {
	const secret = "private-test-signature"
	inherited := domain.MCPFilePolicy{Mode: domain.MCPFileModeRestricted}
	u, err := mcpFileOrigin("https://files.oaiusercontent.com/fixture?key="+secret, inherited, []string{"https://files.oaiusercontent.com"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		stage, class string
		status       int
		err          error
	}{
		{"http", "status", 403, nil},
		{"http", "status", 302, nil},
		{"body", "empty", 200, nil},
		{"connect", "dns", 0, errors.Join(errMCPFileDownload, errPublicHostDNS)},
		{"connect", "dns", 0, &net.DNSError{Name: secret}},
		{"connect", "timeout", 0, context.DeadlineExceeded},
		{"connect", "tls", 0, tls.RecordHeaderError{Msg: secret}},
		{"connect", "address_blocked", 0, errMCPFileDownload},
		{"connect", "transport", 0, errors.New(secret)},
	} {
		client := &http.Client{Transport: mcpFileRoundTripper(func(*http.Request) (*http.Response, error) {
			if tc.err != nil {
				return nil, tc.err
			}
			return &http.Response{StatusCode: tc.status, Body: http.NoBody}, nil
		})}
		_, err := readMCPChatFile(context.Background(), u, client)
		var failure *mcpFileFailure
		if !errors.As(err, &failure) || failure.stage != tc.stage || failure.class != tc.class || failure.status != tc.status || strings.Contains(err.Error(), secret) {
			t.Errorf("incorrect diagnostic for %s/%s/%d", tc.stage, tc.class, tc.status)
		}
	}
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previous)
	_, err = DownloadMCPChatFile(context.Background(), "https://cdn.example.invalid/private-path?key="+secret, inherited, []string{"https://files.oaiusercontent.com"}, "")
	if err == nil || strings.Contains(err.Error(), secret) || strings.Contains(logs.String(), secret) || strings.Contains(logs.String(), "/private-path") ||
		!strings.Contains(logs.String(), `stage=origin host="cdn.example.invalid" origin_allowed=false http_status=0 class=not_allowed`) {
		t.Fatal("missing or unsafe origin diagnostic")
	}
}
