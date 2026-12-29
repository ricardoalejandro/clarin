package mcp

import (
	"bytes"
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
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

func TestDotContactCatalogAndArguments(t *testing.T) {
	tools := contactGoogleTools()
	for _, def := range contactDefinitions() {
		tools = append(tools, def.tool)
	}
	base := []string{mcpOAuthSendScope}
	for _, original := range tools {
		dot := dotContactTool(original, base)
		if dot.InputSchema.Properties["event_id"] == nil || !slices.Contains(dot.InputSchema.Required, "event_id") ||
			dot.InputSchema.AdditionalProperties != false || len(dot.InputSchema.Properties) != len(original.InputSchema.Properties)+1 {
			t.Fatal("missing private event requirement", dot.Name)
		}
		if _, err := json.Marshal(dot); err != nil {
			t.Fatal(err)
		}
		if original.InputSchema.Properties["event_id"] != nil || slices.Contains(original.InputSchema.Required, "event_id") {
			t.Fatal("private event requirement leaked to another connection", original.Name)
		}
	}
	ctx := context.Background()
	p := &MCPPrincipal{DotContacts: true}
	var req mcp.CallToolRequest
	for _, args := range []contactArgs{{}, {"event_id": true}, {"event_id": ""}, {"event_id": "a b"}, {"event_id": strings.Repeat("e", 129)}} {
		req.Params.Arguments = args
		if _, _, ok := contactCallArgs(ctx, p, req); ok {
			t.Fatal("missing or malformed private event accepted")
		}
	}
	req.Params.Arguments = contactArgs{"event_id": "evt_" + uuid.NewString(), "query": "QA"}
	if _, args, ok := contactCallArgs(ctx, p, req); !ok || len(args) != 1 || args["query"] != "QA" {
		t.Fatal("event selector leaked into business input")
	}
	if _, _, ok := contactCallArgs(ctx, &MCPPrincipal{}, req); ok {
		t.Fatal("ordinary connection accepted an event selector")
	}
}

// The real subscription, contact grants and HTTP handlers use synthetic
// messages only. A Google preview must not invoke any external provider.
func TestMCPDotContactPrivateEventHTTP(t *testing.T) {
	if os.Getenv("MCP_TEST_DATABASE_URL") == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	h := newDotCompatibilityHarness(t, ctx, "https://qa.example.invalid", "synthetic-dot-contacts")
	repos := h.server.repos
	on := true
	phones := []string{"+12025550101"}
	tools := []string{"list_contact_tags", "create_contact_tag", "get_contact_google_sync", "sync_contact_google"}
	settings := repository.MCPClientSettings{EventsEnabled: &on, SendOnly: &on, EventsAuthorizedPhones: &phones, ContactTools: &tools}
	line := &repository.MCPSenderSelection{DeviceID: h.device, EpochID: h.epoch}
	callback := "https://chatgpt.com/connector/oauth/dot-" + uuid.NewString()
	client, err := repos.MCP.CreateMessagingClient(ctx, h.account, h.user, "Dot QA", callback, line, settings)
	if err != nil {
		t.Fatal(err)
	}
	for _, shared := range []bool{true, false} {
		settings.EventsGroupMentions = &shared
		if !shared {
			phones = append(phones, "+12025550102")
		}
		if _, err = repos.MCP.CreateMessagingClient(ctx, h.account, h.user, "Forbidden", callback, line, settings); err == nil {
			t.Fatal("contacts enabled on a shared Dot")
		}
	}
	// Exercise the same consent, PKCE and token exchange that ChatGPT uses.
	subscribed := false
	grant := func(full bool) (string, uuid.UUID) {
		t.Helper()
		handler := h.handler()
		scope := "mcp:send mcp:events"
		if full {
			scope += " mcp:contacts"
		}
		verifier := uuid.NewString() + uuid.NewString()
		query := url.Values{"client_id": {client.ID.String()}, "redirect_uri": {callback}, "response_type": {"code"}, "scope": {scope},
			"resource": {h.origin + "/mcp"}, "code_challenge_method": {"S256"}, "code_challenge": {pkceChallenge(verifier)}}
		path := "/oauth/authorize?" + query.Encode()
		request := func(method, path string, form url.Values, want int) *httptest.ResponseRecorder {
			t.Helper()
			req := httptest.NewRequest(method, h.origin+path, strings.NewReader(form.Encode())).WithContext(ctx)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if strings.HasPrefix(path, "/oauth/authorize") {
				req.AddCookie(&http.Cookie{Name: "auth-token", Value: h.cookie()})
				req.Header.Set("Origin", h.origin)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != want {
				t.Fatalf("unexpected Dot authorization response %d, want %d", rec.Code, want)
			}
			return rec
		}
		page := request(http.MethodGet, path, nil, 200).Body.String()
		proof := regexp.MustCompile(`name="consent" value="([^"]+)"`).FindStringSubmatch(page)
		if len(proof) != 2 || strings.Contains(page, "solicitudes privadas") != full ||
			strings.Contains(page, "Autorizar y actualizar Dot") != (full && subscribed) || strings.Contains(page, "Leer mensajes individuales") {
			t.Fatal("incorrect Dot consent")
		}
		res := request(http.MethodPost, path, url.Values{"decision": {"allow"}, "consent": {proof[1]}}, 303)
		location, err := url.Parse(res.Header().Get("Location"))
		if err != nil || location.Query().Get("code") == "" {
			t.Fatal("no authorization code")
		}
		form := url.Values{"client_id": {client.ID.String()}, "grant_type": {"authorization_code"}, "redirect_uri": {callback},
			"code": {location.Query().Get("code")}, "code_verifier": {verifier}, "resource": {h.origin + "/mcp"}}
		result := request(http.MethodPost, "/oauth/token", form, 200)
		var pair struct {
			Access string `json:"access_token"`
			Scope  string `json:"scope"`
		}
		if json.Unmarshal(result.Body.Bytes(), &pair) != nil || pair.Scope != scope {
			t.Fatal("incorrect Dot token scope")
		}
		g, err := repos.MCP.AuthenticateMessagingToken(ctx, hashKey(pair.Access), mcpResourceURI)
		if err != nil || g.DotContacts != full || full && len(g.ContactTools) != len(tools) || !full && len(g.ContactTools) != 0 {
			t.Fatal("missing personal Dot grant", err)
		}
		return pair.Access, g.SessionID
	}
	other, _ := grant(true)
	token, session := grant(true)
	actor := repository.MCPChatActor{Account: h.account, Client: client.ID, User: h.user, Session: session}
	dest := "https://receiver.example.invalid/dot"
	if _, err := repos.MCP.UpsertMCPEventSubscription(ctx, actor, repository.MCPEventSubscription{
		ID: mcpEventSubscriptionID(actor, dest), CallbackURL: dest, SecretCiphertext: "unused", ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	// An incremental events-only consent cannot move the private subscription
	// onto a session that lacks its previously authorized contact tools.
	subscribed = true
	grant(false)
	var owner uuid.UUID
	if e := h.db.QueryRow(ctx, "SELECT session_id FROM mcp_event_subscriptions WHERE account_id=$1 AND client_id=$2 AND status='active'", h.account, client.ID).Scan(&owner); e != nil || owner != session {
		t.Fatal("partial reauthorization displaced the active Dot", e)
	}
	token, session = grant(true)
	if session == owner {
		t.Fatal("expected fresh session")
	}
	// The new session must receive the private event and its contact tools.
	companion := repository.WithCompanionSession(ctx, h.epoch.String())
	body, kind, status, from := "synthetic", "text", "received", "12025550101@s.whatsapp.net"
	message := &domain.Message{AccountID: h.account, DeviceID: &h.device, ChatID: h.chat, MessageID: uuid.NewString(),
		FromJID: &from, Body: &body, MessageType: &kind, Status: &status, Timestamp: time.Now()}
	if err := repos.Message.Create(repository.WithMCPEventIncoming(companion), message); err != nil {
		t.Fatal(err)
	}
	var event string
	if err := h.db.QueryRow(ctx, `UPDATE mcp_event_outbox SET status='delivered',task_status='processing'
		WHERE account_id=$1 AND message_id=$2 RETURNING event_id`, h.account, message.ID).Scan(&event); err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if result, err := h.db.Exec(ctx, query, args...); err != nil || result.RowsAffected() != 1 {
			t.Fatal("fixture update failed", err)
		}
	}
	person := uuid.New()
	exec(`INSERT INTO contacts(id,account_id,jid,name) VALUES($1,$2,'synthetic@lid','QA')`, person, h.account)
	exec(`INSERT INTO subscriptions(account_id,plan_code,status) VALUES($1,'pro','active')`, h.account)
	exec(`UPDATE accounts SET google_email='qa@example.invalid',google_access_token='synthetic' WHERE id=$1`, h.account)
	h.server.SyncGoogleContact = func(context.Context, uuid.UUID, uuid.UUID) error {
		t.Fatal("preview dispatched a sync")
		return nil
	}
	handler := h.server.routes()
	call := func(access, name string, args contactArgs, deny bool) {
		t.Helper()
		data, _ := json.Marshal(contactArgs{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": contactArgs{"name": name, "arguments": args}})
		req := httptest.NewRequest(http.MethodPost, mcpResourceURI, bytes.NewReader(data)).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer "+access)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("MCP-Protocol-Version", "2025-06-18")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		var reply struct {
			Result *struct {
				IsError           bool
				StructuredContent contactArgs
			}
		}
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &reply) != nil || reply.Result == nil || reply.Result.IsError != deny || !deny && reply.Result.StructuredContent == nil {
			t.Fatalf("unexpected %s response, HTTP %d, deny=%t", name, res.Code, deny)
		}
	}
	read := contactArgs{"event_id": event}
	write := contactArgs{"event_id": event, "name": "QA", "idempotency_key": "test"}
	google := contactArgs{"event_id": event, "contact_id": person}
	sync := contactArgs{"event_id": event, "contact_id": person, "idempotency_key": "preview", "dry_run": true}
	call(token, "list_contact_tags", read, false)
	call(token, "create_contact_tag", write, false)
	call(token, "get_contact_google_sync", google, false)
	call(token, "sync_contact_google", sync, false)
	call(token, "list_contact_tags", contactArgs{}, true)
	call(token, "list_contact_tags", contactArgs{"event_id": "evt_" + uuid.NewString()}, true)
	call(other, "list_contact_tags", read, true)
	call(other, "get_contact_google_sync", google, true)
	call(other, "sync_contact_google", sync, true)

	// An old valid request cannot authorize a later replay or a Google call.
	exec(`UPDATE mcp_event_outbox SET task_status='completed' WHERE event_id=$1`, event)
	call(token, "create_contact_tag", write, true)
	call(token, "get_contact_google_sync", google, true)
	exec(`UPDATE mcp_event_outbox SET task_status='processing',created_at=now()-interval '31 minutes' WHERE event_id=$1`, event)
	call(token, "list_contact_tags", read, true)
	exec(`UPDATE mcp_event_outbox SET created_at=now() WHERE event_id=$1`, event)
	exec(`UPDATE messages SET is_edited=true WHERE account_id=$1 AND id=$2`, h.account, message.ID)
	call(token, "list_contact_tags", read, true)
	exec(`UPDATE messages SET is_edited=false,from_jid='12025550102@s.whatsapp.net' WHERE account_id=$1 AND id=$2`, h.account, message.ID)
	call(token, "list_contact_tags", read, true)
	exec(`UPDATE messages SET from_jid=$1,is_revoked=true WHERE account_id=$2 AND id=$3`, from, h.account, message.ID)
	call(token, "list_contact_tags", read, true)
}
