package mcp

import (
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/naperu/clarin/internal/domain"
)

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
		{"other", "test-browser", q, at}, {"test-secret", "other", q, at}, {"test-secret", "test-browser", url.Values{"scope": {"mcp:read mcp:write"}}, at},
		{"test-secret", "test-browser", q, at.Add(mcpOAuthCodeTTL + time.Second)}, {"test-secret", "test-browser", q, at.Add(-time.Minute)},
	} {
		if validConsent(v.s, v.b, v.q, p, v.t) {
			t.Error("invalid consent accepted")
		}
	}
}
func TestMessagingScopePKCEAndCallback(t *testing.T) {
	for _, c := range []struct {
		s         string
		allow, ok bool
		want      string
	}{
		{"", false, true, "mcp:read"}, {"mcp:read", false, true, "mcp:read"}, {"mcp:write mcp:read", true, true, "mcp:read mcp:write"},
		{"mcp:read mcp:write", false, false, ""}, {"mcp:write", true, false, ""}, {"mcp:read crm", true, false, ""}, {"mcp:read mcp:read", true, false, ""},
	} {
		v, ok := normalizedMessagingScope(c.s, c.allow)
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
