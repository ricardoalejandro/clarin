package mcp

import (
	"context"
	"encoding/json"
	"errors"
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
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
)

func TestMCPContactScopes(t *testing.T) {
	client := domain.MCPClient{ContactTools: []string{"create_contact"}, ContactRevision: 2}
	mixed := client
	mixed.AllowSend = true
	full := strings.Join(messagingOAuthScopes, " ")
	dot := domain.MCPClient{SendOnly: true, AllowSend: true, EventsEnabled: true, EventsRepliesOnly: true}
	onlySend, withEvents := mixed, mixed
	onlySend.SendOnly, withEvents.EventsEnabled = true, true
	private := onlySend
	private.EventsEnabled = true
	private.EventsAuthorizedPhones = []string{"+12025550109"}
	isolated := client
	isolated.ContactsOnly = true
	const ask = "mcp:read mcp:contacts"
	for _, tc := range []struct {
		raw      string
		c        domain.MCPClient
		want     string
		contacts bool
	}{
		{"", client, "mcp:read", false},
		{"mcp:contacts", isolated, "mcp:contacts", true},
		{full, isolated, "mcp:contacts", true},
		{"", isolated, "", false},
		{ask, isolated, "", false},
		{"mcp:contacts mcp:send", isolated, "", false},
		{"mcp:contacts mcp:contacts", isolated, "", false},
		{"mcp:contacts mcp:events", isolated, "", false},
		{"mcp:send mcp:contacts", onlySend, "mcp:send", true},
		{"mcp:contacts mcp:send mcp:events", private, "mcp:send", true},
		{full, private, "mcp:send", true},
		{"mcp:send mcp:contacts", private, "", false},
		{"mcp:read", client, "mcp:read", false},
		{"mcp:contacts", client, "", false},
		{ask, client, "mcp:read", true},
		{full, client, "mcp:read", true},
		{ask, mixed, "mcp:read", true},
		{ask + " mcp:send", mixed, "mcp:read mcp:send", true},
		{full, mixed, "mcp:read mcp:send", true},
		{ask, withEvents, "", false},
		{ask + " mcp:send", onlySend, "", false},
		{ask, domain.MCPClient{}, "", false},
		{full, domain.MCPClient{}, "mcp:read", false},
		{full, dot, "mcp:send", false},
		{"mcp:send mcp:contacts", dot, "", false},
		{ask + " mcp:contacts", client, "", false},
		{ask + " mcp:send", client, "", false},
		{ask + " mcp:send mcp:events", client, "", false},
		{ask + " unknown", client, "", false},
	} {
		base, _, _, contacts, ok := normalizedConsentScopes(tc.raw, &tc.c)
		if base != tc.want || contacts != tc.contacts || ok != (tc.want != "") {
			t.Fatalf("scope %q: base=%q contacts=%t ok=%t", tc.raw, base, contacts, ok)
		}
	}
}

// The browser login is synthetic; all consent, token, grant and catalog
// checks use the production handlers against an isolated PostgreSQL database.
func TestMCPContactConsentLifecycle(t *testing.T) {
	t.Run("messaging", func(t *testing.T) { exerciseContactConsent(t, false) })
	t.Run("contacts_only", func(t *testing.T) { exerciseContactConsent(t, true) })
}
func exerciseContactConsent(t *testing.T, isolated bool) {
	if os.Getenv("MCP_TEST_DATABASE_URL") == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	h := newDotCompatibilityHarness(t, ctx, "https://qa.example.invalid", "synthetic-contact-consent")
	repo := h.server.repos.MCP
	callback := "https://chatgpt.com/connector/oauth/contacts-" + uuid.NewString()
	settings := repository.MCPClientSettings{ContactsOnly: isolated}
	if isolated {
		settings.ContactTools = &[]string{"get_contact"}
	}
	client, err := repo.CreateMessagingClient(ctx, h.account, h.user, "Contacts QA", callback, nil, settings)
	if err != nil || client.ContactsOnly != isolated || (len(client.ContactTools) > 0) != isolated {
		t.Fatal("unexpected initial policy", err)
	}
	permissions := []string{"create_contact", "search_contacts"}
	update := func(tools []string) {
		t.Helper()
		prev := client.ContactRevision
		settings := repository.MCPClientSettings{ContactTools: &tools, ContactRevision: &prev}
		if e := repo.ChangeMessagingClient(ctx, h.account, h.user, client.ID, "", "", nil, settings); e != nil {
			t.Fatal(e)
		}
		client, err = repo.GetMessagingClient(ctx, h.account, client.ID)
		if err != nil || client.ContactRevision <= prev || !slices.Equal(client.ContactTools, tools) {
			t.Fatal("missing policy revision", err)
		}
		if e := repo.ChangeMessagingClient(ctx, h.account, h.user, client.ID, "", "", nil, settings); !errors.Is(e, repository.ErrMCPContactRevision) {
			t.Fatal("accepted stale admin update", e)
		}
	}
	verifier := strings.Repeat("k", 64)
	base, full := "mcp:read", "mcp:read mcp:contacts"
	if isolated {
		base, full = mcpOAuthContactScope, mcpOAuthContactScope
	}
	authorize := h.server.oauthConsentHandler(func(context.Context, string) (*service.JWTClaims, error) {
		return &service.JWTClaims{AccountID: h.account, UserID: h.user}, nil
	})
	consent := func(scope, proof string, wantStatus int) string {
		t.Helper()
		q := url.Values{"client_id": {client.ID.String()}, "scope": {scope}, "redirect_uri": {callback},
			"response_type": {"code"}, "resource": {mcpResourceURI}, "code_challenge_method": {"S256"}, "code_challenge": {pkceChallenge(verifier)}}
		method := http.MethodGet
		if proof != "" {
			method = http.MethodPost
		}
		body := url.Values{"decision": {"allow"}, "consent": {proof}}
		req := httptest.NewRequest(method, "/oauth/authorize?"+q.Encode(), strings.NewReader(body.Encode())).WithContext(ctx)
		req.AddCookie(&http.Cookie{Name: "auth-token", Value: "synthetic-browser"})
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", mcpPublicBaseURL)
		rec := httptest.NewRecorder()
		authorize.ServeHTTP(rec, req)
		if rec.Code != wantStatus {
			t.Fatalf("consent returned %d want %d", rec.Code, wantStatus)
		}
		if rec.Code == http.StatusOK {
			page := rec.Body.String()
			if strings.Contains(page, "Crear contactos") != (scope == full || isolated) || strings.Contains(page, "Leer mensajes individuales") == isolated || strings.Contains(page, "Sin acceso a chats") != isolated || strings.Contains(page, "Enviar mensajes y archivos") || strings.Contains(page, "Google Contacts") {
				t.Fatal("incorrect disclosure")
			}
			m := regexp.MustCompile(`name="consent" value="([^"]+)"`).FindStringSubmatch(page)
			if len(m) != 2 {
				t.Fatal("missing consent")
			}
			return m[1]
		}
		if rec.Code != http.StatusSeeOther {
			return ""
		}
		u, e := url.Parse(rec.Header().Get("Location"))
		if e != nil || u.Query().Get("code") == "" {
			t.Fatal("missing code")
		}
		return u.Query().Get("code")
	}
	code := func(scope string) string { t.Helper(); return consent(scope, consent(scope, "", 200), 303) }
	type pair struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Scope   string `json:"scope"`
	}
	exchange := func(code, refresh, want string) pair {
		t.Helper()
		form := url.Values{"client_id": {client.ID.String()}}
		if refresh == "" {
			form.Set("grant_type", "authorization_code")
			form.Set("code", code)
			form.Set("redirect_uri", callback)
			form.Set("code_verifier", verifier)
		} else {
			form.Set("grant_type", "refresh_token")
			form.Set("refresh_token", refresh)
		}
		req := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(form.Encode())).WithContext(ctx)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		h.server.oauthTokenHandler()(rec, req)
		var got pair
		if want == "" && rec.Code == http.StatusBadRequest {
			return got
		}
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.Scope != want || got.Access == "" || got.Refresh == "" || got.Refresh == refresh {
			t.Fatalf("token status=%d scope=%q want %q", rec.Code, got.Scope, want)
		}
		return got
	}
	check := func(tok pair, enabled bool) uuid.UUID {
		t.Helper()
		g, e := repo.AuthenticateMessagingToken(ctx, hashKey(tok.Access), mcpResourceURI)
		if e != nil || g.Scope != base || g.EventsAuthorized || g.Notices || len(g.ContactTools) != 0 && !enabled || enabled && !slices.Equal(g.ContactTools, permissions) {
			t.Fatal("wrong grant", e)
		}
		req := httptest.NewRequest(http.MethodPost, mcpResourceURI, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer "+tok.Access)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("MCP-Protocol-Version", "2025-06-18")
		rec := httptest.NewRecorder()
		h.server.routes().ServeHTTP(rec, req)
		page := rec.Body.String()
		if rec.Code != 200 || strings.Contains(page, `"create_contact"`) != enabled || strings.Contains(page, `"search_contacts"`) != enabled || strings.Contains(page, `"get_contact"`) || strings.Contains(page, `"send_chat_message"`) {
			t.Fatalf("catalog differs from consent HTTP %d", rec.Code)
		}
		if isolated && (strings.Contains(page, `"list_chats"`) || strings.Contains(page, `"mcp:read"`) || strings.Contains(page, `"mcp:send"`) || strings.Contains(page, `"get_connected_line"`) || !strings.Contains(page, `"mcp:contacts"`)) {
			t.Fatal("incorrect isolated catalog")
		}
		return g.SessionID
	}
	connected := func(want bool) {
		t.Helper()
		current, e := repo.GetMessagingClientWithCheck(ctx, h.account, client.ID)
		if e != nil || current.ContactsConnected == nil || *current.ContactsConnected != want {
			t.Fatal("wrong connection indicator", e)
		}
		sessions, e := repo.ListMessagingSessions(ctx, h.account)
		if e != nil || slices.ContainsFunc(sessions, func(s *domain.MCPSession) bool { return len(s.ContactTools) > 0 }) != want {
			t.Fatal("wrong session indicator", e)
		}
	}
	if isolated {
		for _, invalid := range []string{"", "mcp:read", "mcp:send", "mcp:read mcp:contacts", "mcp:contacts mcp:events"} {
			consent(invalid, "", 400)
		}
		update(permissions)
		discoveryCode := code(strings.Join(messagingOAuthScopes, " "))
		check(exchange(discoveryCode, "", full), true)
		exchange(discoveryCode, "", "")
		connected(true)
	} else {
		consent(full, "", 400)
		old := exchange(code(base), "", base)
		update(permissions)
		connected(false)
		check(old, false)
		check(exchange("", old.Refresh, base), false)
		check(exchange(code(base), "", base), false)
	}
	staleProof, staleCode := consent(full, "", 200), code(full)
	active := exchange(code(full), "", full)
	active = exchange("", active.Refresh, full)
	session := check(active, true)
	connected(true)
	authorizeTool := func(account uuid.UUID, tool string, want bool) {
		t.Helper()
		opts := pgx.TxOptions{}
		if tool == "search_contacts" {
			opts.AccessMode = pgx.ReadOnly
		}
		tx, e := h.db.BeginTx(ctx, opts)
		if e != nil {
			t.Fatal(e)
		}
		defer tx.Rollback(ctx)
		e = repository.RequireMCPContactTool(ctx, tx, account, h.user, client.ID, session, tool)
		if want && e != nil || !want && !errors.Is(e, repository.ErrMCPContactAccess) {
			t.Fatalf("grant for %q: %v", tool, e)
		}
	}
	authorizeTool(h.account, "create_contact", true)
	authorizeTool(h.account, "search_contacts", true)
	authorizeTool(h.account, "get_contact", false)
	authorizeTool(uuid.New(), "create_contact", false)
	if isolated {
		update([]string{"get_contact"})
	} else {
		update([]string{})
	}
	update(permissions)
	consent(full, staleProof, 403)
	exchange(staleCode, "", "")
	connected(false)
	if isolated {
		if _, err := repo.AuthenticateMessagingToken(ctx, hashKey(active.Access), mcpResourceURI); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal("old contacts-only grant still active", err)
		}
		exchange("", active.Refresh, "")
	} else {
		check(active, false)
		check(exchange("", active.Refresh, base), false)
	}
	authorizeTool(h.account, "create_contact", false)
	session = check(exchange(code(full), "", full), true)
	if e := repo.CloseMessagingSession(ctx, h.account, h.user, session); e != nil {
		t.Fatal(e)
	}
	connected(false)
	authorizeTool(h.account, "create_contact", false)
}
