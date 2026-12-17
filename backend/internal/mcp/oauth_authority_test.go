package mcp

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/naperu/clarin/internal/domain"
)

func TestConsentPageStylesMatchCSP(t *testing.T) {
	var body bytes.Buffer
	err := mcpConsentPage.Execute(&body, map[string]any{
		"Client": "<client>", "Account": "<account>", "Proof": "proof", "Send": true, "Sender": "+10000000000",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body.String(), "Enviar mensajes y archivos directamente") || !strings.Contains(body.String(), "10000000000") {
		t.Fatal("direct consent did not identify the action and configured sender")
	}
	var readOnly bytes.Buffer
	if err := mcpConsentPage.Execute(&readOnly, map[string]any{"Send": false, "Sender": "+10000000000"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(readOnly.String(), "Enviar mensajes y archivos") || strings.Contains(readOnly.String(), "10000000000") {
		t.Fatal("read-only consent included the direct sender")
	}
	hash := sha256.Sum256([]byte(mcpConsentCSS))
	styleHash := "'sha256-" + base64.StdEncoding.EncodeToString(hash[:]) + "'"
	if !strings.Contains(mcpConsentCSP("https://chatgpt.com/connector/oauth/test"), styleHash) ||
		!strings.Contains(body.String(), "<style>"+mcpConsentCSS+"</style>") {
		t.Fatal("consent styles do not match the CSP hash")
	}
	if strings.Contains(body.String(), "<client>") || !strings.Contains(body.String(), "&lt;client&gt;") {
		t.Fatal("client name is not HTML-escaped")
	}
}

func TestMessagingTransportIdentityAndOrigin(t *testing.T) {
	r := httptest.NewRequest("POST", "/mcp", nil)
	r.RemoteAddr = "192.0.2.1:1000"
	r.Header.Set("X-Forwarded-For", "other")
	r.Header.Set("X-Real-IP", "other")
	if remoteIP(r) != "192.0.2.1" {
		t.Fatal("untrusted header changed rate identity")
	}
	s := &MCPServer{}
	if !s.allowMCPRate("peer:test", 1) || s.allowMCPRate("peer:test", 1) || !s.allowMCPRate("grant:test", 1) {
		t.Fatal("rate limits not enforced independently")
	}
	for _, v := range []string{"null", "http://localhost:3000", "https://notchatgpt.invalid", "https://chatgpt.com.evil.invalid"} {
		if isAllowedMCPOrigin(v) {
			t.Fatal("unregistered origin allowed")
		}
	}
	if !isAllowedMCPOrigin(mcpPublicBaseURL) || !isAllowedMCPOrigin("https://chatgpt.com") {
		t.Fatal("registered origin rejected")
	}
}

func TestMessagingSessionRequestBudget(t *testing.T) {
	s := &MCPServer{}
	for i := 1; i <= 600; i++ {
		if !s.allowMCPRate("grant:first", mcpSessionRequestsPerMinute) {
			t.Fatalf("session throttled on request %d", i)
		}
	}
	if s.allowMCPRate("grant:first", mcpSessionRequestsPerMinute) {
		t.Fatal("request 601 allowed within one minute")
	}
	if !s.allowMCPRate("grant:second", mcpSessionRequestsPerMinute) {
		t.Fatal("one session throttled another")
	}
	s.rateByIP[hashKey("grant:first")].resetAt = time.Now().Add(-time.Second)
	if !s.allowMCPRate("grant:first", mcpSessionRequestsPerMinute) {
		t.Fatal("session remained throttled after expiry")
	}
}

func TestMessagingConsentBoundToBrowserRequestAndExpiry(t *testing.T) {
	at := time.Now()
	q := url.Values{"client_id": {"client"}, "scope": {"mcp:read"}}
	p, err := issueConsent("test-secret", "test-browser", q, at)
	if err != nil || !validConsent("test-secret", "test-browser", q, p, at) {
		t.Fatal("valid proof rejected")
	}
	for _, v := range []struct {
		s, b string
		q    url.Values
		t    time.Time
	}{
		{"other", "test-browser", q, at}, {"test-secret", "other", q, at}, {"test-secret", "test-browser", url.Values{"scope": {"mcp:read mcp:send"}}, at},
		{"test-secret", "test-browser", q, at.Add(mcpOAuthCodeTTL + time.Second)}, {"test-secret", "test-browser", q, at.Add(-time.Minute)},
	} {
		if validConsent(v.s, v.b, v.q, p, v.t) {
			t.Error("invalid consent accepted")
		}
	}
}
func TestMessagingScopePKCEAndCallback(t *testing.T) {
	for _, requested := range []string{"mcp:send", "mcp:read mcp:send", "mcp:send mcp:read"} {
		if got, ok := normalizedMessagingScope(requested, true, true); !ok || got != "mcp:send" {
			t.Fatal("minimal scope was widened", requested, got)
		}
	}
	for _, requested := range []string{"", "mcp:read", "mcp:send mcp:send", "mcp:write"} {
		if _, ok := normalizedMessagingScope(requested, true, true); ok {
			t.Fatal("unexpected scope", requested)
		}
	}
	for _, c := range []struct {
		s         string
		allow, ok bool
		want      string
	}{
		{"", false, true, "mcp:read"}, {"mcp:read", false, true, "mcp:read"}, {"mcp:send mcp:read", true, true, "mcp:read mcp:send"},
		{"mcp:read mcp:send", false, false, ""}, {"mcp:send", true, false, ""}, {"mcp:read mcp:write", true, false, ""}, {"mcp:read crm", true, false, ""}, {"mcp:read mcp:read", true, false, ""},
	} {
		v, ok := normalizedMessagingScope(c.s, c.allow, false)
		if v != c.want || ok != c.ok {
			t.Errorf("%q: got %q %t", c.s, v, ok)
		}
	}
	v := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	ch := "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	if !pkceVerifier.MatchString(v) || pkceChallenge(v) != ch || !validPKCEChallenge(ch) || validPKCEChallenge("plain") || validPKCEChallenge(ch+"=") {
		t.Fatal("invalid RFC7636 S256 behavior")
	}
	good := "https://chatgpt.com/connector/oauth/test-id"
	if !domain.ValidMCPChatGPTRedirect(good) {
		t.Fatal("callback rejected")
	}
	for _, u := range []string{good + "?x=y", good + "#x", good + "/extra", "https://wrong@chatgpt.com/connector/oauth/id", "http://chatgpt.com/connector/oauth/id", "https://chatgpt.com/connector/oauth/%2F", "https://chatgpt.com:443/connector/oauth/id"} {
		if domain.ValidMCPChatGPTRedirect(u) {
			t.Error("malformed callback accepted")
		}
	}
}
