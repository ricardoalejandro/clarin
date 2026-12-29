package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
)

func TestNoticeOAuthDisclosure(t *testing.T) {
	for _, tc := range []struct {
		proactive, delegated, team bool
	}{
		{true, false, false}, {false, true, false}, {false, false, true}, {true, true, true},
	} {
		var page strings.Builder
		err := mcpConsentPage.Execute(&page, map[string]any{
			"SharedDot": true, "Events": true, "EventsPhones": []string{"+12025550101"},
			"Notices": true, "NoticeProactive": tc.proactive, "NoticeDelegated": tc.delegated, "NoticeTeam": tc.team,
		})
		if err != nil {
			t.Fatal(err)
		}
		for phrase, want := range map[string]bool{
			"sin pedir confirmación":               tc.proactive,
			"a otra persona":                       tc.delegated,
			"recordatorios privados para sí mismo": tc.delegated,
			"incluido el solicitante":              tc.team,
			"confirmará cada encargo por WhatsApp": tc.delegated || tc.team,
			"cualquier integrante podrá cancelar":  tc.delegated || tc.team,
		} {
			if strings.Contains(page.String(), phrase) != want {
				t.Errorf("incorrect disclosure for %q", phrase)
			}
		}
	}
}

func TestNoticeOAuthDiscoveryAndScope(t *testing.T) {
	s := New(nil, nil, "", "test")
	for _, handler := range []http.HandlerFunc{s.oauthAuthorizationServerMetadataHandler(), s.oauthProtectedResourceMetadataHandler()} {
		rec := httptest.NewRecorder()
		handler(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		var result struct {
			Scopes []string `json:"scopes_supported"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil ||
			!slices.Equal(result.Scopes, []string{"mcp:read", "mcp:send", "mcp:events", "mcp:send:authorized_outbound", "mcp:contacts"}) {
			t.Fatal("incomplete OAuth discovery", err)
		}
	}
	const dot = "mcp:send mcp:events"
	const notices = dot + " " + mcpOAuthNoticeScope
	const all = "mcp:read " + notices
	direct := domain.MCPClient{AllowSend: true}
	shared := domain.MCPClient{AllowSend: true, SendOnly: true, EventsEnabled: true, EventsRepliesOnly: true}
	active := shared
	active.NoticeTeam = true
	inconsistent := active
	inconsistent.EventsRepliesOnly = false
	for _, tc := range []struct {
		raw             string
		client          domain.MCPClient
		base            string
		events, notices bool
	}{
		{all, domain.MCPClient{}, "mcp:read", false, false},
		{all, direct, "mcp:read mcp:send", false, false},
		{all, shared, "mcp:send", true, false},
		{all, active, "mcp:send", true, true},
		{notices, active, "mcp:send", true, true},
		{mcpOAuthNoticeScope + " mcp:events mcp:send", active, "mcp:send", true, true},
		{dot, active, "mcp:send", true, false},
		{"mcp:read " + dot, active, "mcp:send", true, false},
		{"mcp:send", active, "mcp:send", false, false},
		{notices, shared, "", false, false},
		{notices, direct, "", false, false},
		{notices, inconsistent, "", false, false},
		{"mcp:send " + mcpOAuthNoticeScope, active, "", false, false},
		{mcpOAuthNoticeScope, active, "", false, false},
		{all + " unknown", shared, "", false, false},
		{all + " " + mcpOAuthNoticeScope, active, "", false, false},
		{all + " mcp:events", direct, "", false, false},
	} {
		base, events, notices, ok := normalizedMessagingScopes(tc.raw, &tc.client)
		if ok != (tc.base != "") || base != tc.base || events != tc.events || notices != tc.notices {
			t.Errorf("%q: got %q events=%t notices=%t ok=%t", tc.raw, base, events, notices, ok)
		}
	}
}

// Exercise consent, the actual code exchange and refresh rotation against an
// isolated database. There is no real WhatsApp connection or external HTTP.
func TestNoticeOAuthLifecycle(t *testing.T) {
	if os.Getenv("MCP_TEST_DATABASE_URL") == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	h := newDotCompatibilityHarness(t, ctx, "https://qa.example.invalid", "synthetic-notice-consent-key")
	repo := h.server.repos.MCP
	callback := "https://chatgpt.com/connector/oauth/notices-" + uuid.NewString()
	phones := []string{"+12025550101", "+12025550102"}
	members := []domain.MCPNoticeMember{{Name: "Ana", Phone: phones[0]}, {Name: "Luis", Phone: phones[1]}}
	yes, no := true, false
	client, err := repo.CreateMessagingClient(ctx, h.account, h.user, "Dot QA", callback,
		&repository.MCPSenderSelection{DeviceID: h.device, EpochID: h.epoch},
		repository.MCPClientSettings{SendOnly: &yes, EventsEnabled: &yes, EventsAuthorizedPhones: &phones})
	if err != nil {
		t.Fatal(err)
	}
	update := func(settings repository.MCPClientSettings) {
		t.Helper()
		if err := repo.ChangeMessagingClient(ctx, h.account, h.user, client.ID, "", "", nil, settings); err != nil {
			t.Fatal(err)
		}
	}
	authorize := h.server.oauthConsentHandler(func(context.Context, string) (*service.JWTClaims, error) {
		return &service.JWTClaims{AccountID: h.account, UserID: h.user}, nil
	})
	verifier := strings.Repeat("z", 50)
	const base = "mcp:send mcp:events"
	const full = base + " " + mcpOAuthNoticeScope
	request := func(scope, proof string, wantStatus int) string {
		t.Helper()
		params := url.Values{"client_id": {client.ID.String()}, "redirect_uri": {callback}, "response_type": {"code"},
			"scope": {scope}, "resource": {mcpResourceURI}, "code_challenge_method": {"S256"}, "code_challenge": {pkceChallenge(verifier)}}
		method := http.MethodGet
		form := url.Values{}
		if proof != "" {
			method = http.MethodPost
			form.Set("decision", "allow")
			form.Set("consent", proof)
		}
		req := httptest.NewRequest(method, "/oauth/authorize?"+params.Encode(), strings.NewReader(form.Encode())).WithContext(ctx)
		req.AddCookie(&http.Cookie{Name: "auth-token", Value: "synthetic-browser"})
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", mcpPublicBaseURL)
		rec := httptest.NewRecorder()
		authorize.ServeHTTP(rec, req)
		if rec.Code != wantStatus {
			t.Fatalf("consent returned %d, expected %d", rec.Code, wantStatus)
		}
		if wantStatus != http.StatusSeeOther {
			return rec.Body.String()
		}
		location, err := url.Parse(rec.Header().Get("Location"))
		if err != nil || location.Query().Get("code") == "" {
			t.Fatal("missing authorization code")
		}
		return location.Query().Get("code")
	}
	proof := func(scope string, want bool) string {
		t.Helper()
		page := request(scope, "", http.StatusOK)
		match := regexp.MustCompile(`name="consent" value="([^"]+)"`).FindStringSubmatch(page)
		if len(match) != 2 || strings.Contains(page, "Avisos privados") != want ||
			strings.Contains(page, "sin acceso al historial general ni envíos") == want ||
			strings.Contains(page, "Leer mensajes individuales") {
			t.Fatal("incorrect notice consent disclosure")
		}
		return match[1]
	}
	type tokenPair struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Scope   string `json:"scope"`
	}
	tokens := func(code, refresh, wantScope string) tokenPair {
		t.Helper()
		form := url.Values{"client_id": {client.ID.String()}}
		if refresh == "" {
			form.Set("grant_type", "authorization_code")
			form.Set("redirect_uri", callback)
			form.Set("code_verifier", verifier)
			form.Set("code", code)
		} else {
			form.Set("grant_type", "refresh_token")
			form.Set("refresh_token", refresh)
		}
		req := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(form.Encode())).WithContext(ctx)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		h.server.oauthTokenHandler()(rec, req)
		var result tokenPair
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &result) != nil || result.Scope != wantScope ||
			result.Access == "" || result.Refresh == "" || result.Refresh == refresh {
			t.Fatalf("unexpected token response: HTTP %d scope=%q", rec.Code, result.Scope)
		}
		return result
	}
	check := func(pair tokenPair, want bool) {
		t.Helper()
		g, err := repo.AuthenticateMessagingToken(ctx, hashKey(pair.Access), mcpResourceURI)
		if err != nil || g.Scope != mcpOAuthSendScope || !g.EventRepliesOnly || g.Notices != want {
			t.Fatal("incorrect live notice grant", err)
		}
		req := httptest.NewRequest(http.MethodPost, mcpResourceURI,
			strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer "+pair.Access)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("MCP-Protocol-Version", "2025-06-18")
		rec := httptest.NewRecorder()
		h.server.routes().ServeHTTP(rec, req)
		catalog := rec.Body.String()
		if rec.Code != http.StatusOK || !strings.Contains(catalog, "send_chat_message") ||
			strings.Contains(catalog, "send_authorized_whatsapp_message") != want ||
			strings.Contains(catalog, ownerMessageTool) != want ||
			strings.Contains(catalog, "recipient_phone") || strings.Contains(catalog, "get_chat_history") {
			t.Fatal("HTTP tool catalog disagrees with consent")
		}
	}
	request(full, "", http.StatusBadRequest)
	legacy := tokens(request(base, proof(base, false), http.StatusSeeOther), "", base)
	update(repository.MCPClientSettings{NoticeMembers: &members, NoticeTeam: &yes, NoticeConsent: &yes})
	check(legacy, false)
	check(tokens("", legacy.Refresh, base), false)
	check(tokens(request(base, proof(base, false), http.StatusSeeOther), "", base), false)
	stale := proof(full, true)
	staleCode := request(full, proof(full, true), http.StatusSeeOther)
	update(repository.MCPClientSettings{NoticeDelegated: &yes, NoticeConsent: &yes})
	request(full, stale, http.StatusForbidden)
	check(tokens(staleCode, "", base), false)
	pair := tokens(request(full, proof(full, true), http.StatusSeeOther), "", full)
	check(pair, true)
	pair = tokens("", pair.Refresh, full)
	check(pair, true)
	update(repository.MCPClientSettings{NoticeDelegated: &no, NoticeTeam: &no})
	check(pair, false)
	update(repository.MCPClientSettings{NoticeDelegated: &yes, NoticeTeam: &yes, NoticeConsent: &yes})
	check(pair, false)
	check(tokens("", pair.Refresh, base), false)

	// A new list requires a new consent. One member with notices still cannot
	// switch the ordinary send tool to unrestricted messaging.
	pair = tokens(request(full, proof(full, true), http.StatusSeeOther), "", full)
	phones, members = phones[:1], members[:1]
	update(repository.MCPClientSettings{EventsAuthorizedPhones: &phones, NoticeMembers: &members, NoticeConsent: &yes})
	check(pair, false)
	check(tokens("", pair.Refresh, mcpOAuthSendScope), false)
	fresh := tokens(request(full, proof(full, true), http.StatusSeeOther), "", full)
	check(fresh, true)
}
