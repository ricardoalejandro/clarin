package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
)

func TestMCPEventIncrementalConsentReusesExistingConnection(t *testing.T) {
	if os.Getenv("MCP_TEST_DATABASE_URL") == "" {
		t.Skip("requires MCP_TEST_DATABASE_URL pointing to disposable PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	h := newDotCompatibilityHarness(t, ctx, "https://qa.example.invalid", "synthetic-incremental-consent-setup-key")
	exec := func(query string, arguments ...any) {
		t.Helper()
		if _, err := h.db.Exec(ctx, query, arguments...); err != nil {
			t.Fatal("could not prepare incremental-consent fixture")
		}
	}
	reads := 0
	h.server.ReadEventFile = func(context.Context, string, int64) ([]byte, error) {
		reads++
		return nil, errors.New("no original is available before an event")
	}
	type rpcReply struct {
		ID     int               `json:"id"`
		Result map[string]any    `json:"result"`
		Error  *mcpEventRPCError `json:"error"`
	}
	call := func(access, method string, params any) (*httptest.ResponseRecorder, rpcReply) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 37, "method": method, "params": params})
		req := httptest.NewRequest(http.MethodPost, mcpResourceURI, bytes.NewReader(body)).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer "+access)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("MCP-Protocol-Version", "2025-06-18")
		rec := httptest.NewRecorder()
		h.server.routes().ServeHTTP(rec, req)
		var out rpcReply
		if json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.ID != 37 {
			t.Fatal("incremental-consent MCP response lost its JSON-RPC identity")
		}
		return rec, out
	}
	form := func(handler http.Handler, method, target string, values url.Values) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, target, strings.NewReader(values.Encode())).WithContext(ctx)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", mcpPublicBaseURL)
		req.AddCookie(&http.Cookie{Name: "auth-token", Value: "synthetic-incremental-browser"})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	tokenPair := func(values url.Values) map[string]any {
		t.Helper()
		rec := form(h.server.oauthTokenHandler(), http.MethodPost, "/oauth/token", values)
		var pair map[string]any
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &pair) != nil {
			t.Fatal("incremental-consent OAuth exchange failed")
		}
		return pair
	}
	for _, minimal := range []bool{false, true} {
		name, base := "read and send", "mcp:read mcp:send"
		if minimal {
			name, base = "send only", "mcp:send"
		}
		t.Run(name, func(t *testing.T) {
			callback := "https://chatgpt.com/connector/oauth/incremental-" + uuid.NewString()
			client, err := h.server.repos.MCP.CreateMessagingClient(ctx, h.account, h.user, "Incremental QA", callback,
				&repository.MCPSenderSelection{DeviceID: h.device, EpochID: h.epoch}, repository.MCPClientSettings{SendOnly: &minimal})
			if err != nil {
				t.Fatal("could not prepare an existing assistant connection")
			}
			session, access, refresh := uuid.New(), "clarin_mcp_at_"+uuid.NewString(), "clarin_mcp_rt_"+uuid.NewString()
			exec(`INSERT INTO mcp_sessions(id,client_id,user_id,session_key_hash,scope,expires_at) VALUES($1::uuid,$2::uuid,$3::uuid,$1::uuid::text,$4,NOW()+INTERVAL '1 hour')`, session, client.ID, h.user, base)
			exec(`INSERT INTO mcp_oauth_tokens(token_hash,client_id,session_id,resource,scope,expires_at) VALUES($1,$2,$3,$4,$5,NOW()+INTERVAL '1 hour')`, hashKey(access), client.ID, session, mcpResourceURI, base)
			exec(`INSERT INTO mcp_oauth_refresh_tokens(token_hash,client_id,session_id,resource,scope,expires_at) VALUES($1,$2,$3,$4,$5,NOW()+INTERVAL '1 hour')`, hashKey(refresh), client.ID, session, mcpResourceURI, base)
			actor := repository.MCPChatActor{Account: h.account, Client: client.ID, User: h.user, Session: session}
			subscribe := eventSubscriptionFixture()
			tool := map[string]any{"name": "get_assistant_event_attachment", "arguments": map[string]string{"event_id": "evt_unavailable", "attachment_id": uuid.NewString()}}
			deniedWithoutChallenge := func(access string) {
				t.Helper()
				for _, request := range []struct {
					method string
					params any
				}{{"events/list", map[string]any{}}, {"events/subscribe", subscribe}, {"tools/call", tool}} {
					rec, out := call(access, request.method, request.params)
					if rec.Code != http.StatusOK || out.Error == nil || rec.Header().Get("WWW-Authenticate") != "" || out.Result != nil {
						t.Fatal("ineligible connection received an incremental authorization challenge")
					}
				}
			}
			deniedWithoutChallenge(access) // The administrator has not enabled reception.
			on, phone := true, "+12025550101"
			if err := h.server.repos.MCP.ChangeMessagingClient(ctx, h.account, h.user, client.ID, "", "", nil, repository.MCPClientSettings{EventsEnabled: &on, EventsAuthorizedPhone: &phone}); err != nil {
				t.Fatal("could not enable reception on the existing connection")
			}
			state, err := h.server.repos.MCP.GetMCPEventConsentState(ctx, actor)
			if err != nil || state.BaseScope != base || !state.Connected || state.Consented {
				t.Fatal("enabling reception silently granted event consent")
			}
			for _, mutate := range []func(*repository.MCPChatActor){
				func(a *repository.MCPChatActor) { a.Account = uuid.New() },
				func(a *repository.MCPChatActor) { a.Client = uuid.New() },
				func(a *repository.MCPChatActor) { a.User = uuid.New() },
				func(a *repository.MCPChatActor) { a.Session = uuid.New() },
			} {
				other := actor
				mutate(&other)
				if _, err := h.server.repos.MCP.GetMCPEventConsentState(ctx, other); !errors.Is(err, repository.ErrMCPEventUnauthorized) {
					t.Fatal("event discovery crossed an actor boundary")
				}
				body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 37, "method": "events/subscribe", "params": subscribe})
				req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				principal := &MCPPrincipal{AccountID: other.Account, ClientID: other.Client, UserID: other.User, SessionID: other.Session, GrantedScopes: strings.Fields(base)}
				req = req.WithContext(context.WithValue(ctx, ctxKeyPrincipal, principal))
				rec := httptest.NewRecorder()
				h.server.eventsHTTPHandler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("foreign actor reached SDK") })).ServeHTTP(rec, req)
				if rec.Code != http.StatusOK || rec.Header().Get("WWW-Authenticate") != "" || !strings.Contains(rec.Body.String(), `"code":-32024`) {
					t.Fatal("foreign actor received a consent challenge")
				}
			}
			rec, out := call(access, "initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "incremental-qa", "version": "1"}})
			if rec.Code != http.StatusOK || out.Result["capabilities"].(map[string]any)["events"] == nil {
				t.Fatal("eligible existing connection could not discover events")
			}
			rec, out = call(access, "events/list", map[string]any{})
			catalog, _ := json.Marshal(out.Result)
			if rec.Code != http.StatusOK || out.Error != nil || !bytes.Contains(catalog, []byte(mcpAssistantEventName)) || bytes.Contains(catalog, []byte(phone)) || bytes.Contains(catalog, []byte(h.account.String())) {
				t.Fatal("pre-consent catalog was unavailable or exposed private configuration")
			}
			rec, out = call(access, "tools/list", map[string]any{})
			found := 0
			for _, raw := range out.Result["tools"].([]any) {
				tool := raw.(map[string]any)
				if tool["name"] != "get_assistant_event_message" && tool["name"] != "get_assistant_event_attachment" {
					continue
				}
				found++
				schemes := tool["securitySchemes"].([]any)
				scopes := schemes[0].(map[string]any)["scopes"].([]any)
				want := strings.Split(base+" mcp:events", " ")
				for i, scope := range scopes {
					if i >= len(want) || scope != want[i] {
						t.Fatal("tool authorization did not preserve the existing base permissions")
					}
				}
				if len(scopes) != len(want) || !reflect.DeepEqual(tool["_meta"].(map[string]any)["securitySchemes"], schemes) {
					t.Fatal("tool OAuth metadata was incomplete")
				}
			}
			if rec.Code != http.StatusOK || found != 2 {
				t.Fatal("pre-consent read tool descriptors were not discoverable")
			}
			challenge := mcpEventConsentChallenge(base)
			rec, out = call(access, "events/subscribe", subscribe)
			if rec.Code != http.StatusForbidden || rec.Header().Get("WWW-Authenticate") != challenge || out.Error == nil || !strings.Contains(challenge, `scope="`+base+` mcp:events"`) {
				t.Fatal("subscription did not issue a scope-preserving HTTP challenge")
			}
			rec, out = call(access, "tools/call", tool)
			if rec.Code != http.StatusOK || out.Error != nil || out.Result["isError"] != true || out.Result["_meta"].(map[string]any)["mcp/www_authenticate"].([]any)[0] != challenge {
				t.Fatal("ChatGPT tool linking challenge was not an error result")
			}
			pair := tokenPair(url.Values{"grant_type": {"refresh_token"}, "client_id": {client.ID.String()}, "refresh_token": {refresh}})
			access = pair["access_token"].(string)
			if pair["scope"] != base {
				t.Fatal("refresh silently added event permission")
			}
			rec, _ = call(access, "events/subscribe", subscribe)
			if rec.Code != http.StatusForbidden {
				t.Fatal("refresh promoted the old session without explicit consent")
			}
			exec(`UPDATE devices SET status='disconnected' WHERE id=$1`, h.device)
			deniedWithoutChallenge(access)
			exec(`UPDATE devices SET status='connected' WHERE id=$1`, h.device)
			var grants, subscriptions, queued int
			if err := h.db.QueryRow(ctx, `SELECT (SELECT count(*) FROM mcp_event_session_grants WHERE client_id=$1),
			 (SELECT count(*) FROM mcp_event_subscriptions WHERE client_id=$1),(SELECT count(*) FROM mcp_event_outbox WHERE account_id=$2)`, client.ID, h.account).Scan(&grants, &subscriptions, &queued); err != nil || grants != 0 || subscriptions != 0 || queued != 0 || reads != 0 {
				t.Fatal("discovery or challenges granted authority, queued events or read storage")
			}
			// Reauthorize the same client through real explicit browser consent and PKCE.
			verifier := strings.Repeat("v", 50)
			query := url.Values{"client_id": {client.ID.String()}, "redirect_uri": {callback}, "response_type": {"code"}, "resource": {mcpResourceURI}, "scope": {base + " mcp:events"}, "code_challenge_method": {"S256"}, "code_challenge": {pkceChallenge(verifier)}}
			authorize := h.server.oauthConsentHandler(func(context.Context, string) (*service.JWTClaims, error) {
				return &service.JWTClaims{AccountID: h.account, UserID: h.user}, nil
			})
			page := form(authorize, http.MethodGet, "/oauth/authorize?"+query.Encode(), nil)
			proof := regexp.MustCompile(`name="consent" value="([^"]+)"`).FindStringSubmatch(page.Body.String())
			if page.Code != http.StatusOK || len(proof) != 2 {
				t.Fatal("same-client incremental consent page was not available")
			}
			approved := form(authorize, http.MethodPost, "/oauth/authorize?"+query.Encode(), url.Values{"consent": {proof[1]}, "decision": {"allow"}})
			redirect, err := url.Parse(approved.Header().Get("Location"))
			if err != nil || approved.Code != http.StatusSeeOther || redirect.Query().Get("code") == "" {
				t.Fatal("explicit incremental consent did not issue a code")
			}
			pair = tokenPair(url.Values{"grant_type": {"authorization_code"}, "client_id": {client.ID.String()}, "resource": {mcpResourceURI}, "redirect_uri": {callback}, "code": {redirect.Query().Get("code")}, "code_verifier": {verifier}})
			grant, err := h.server.repos.MCP.AuthenticateMessagingToken(ctx, hashKey(pair["access_token"].(string)), mcpResourceURI)
			if err != nil || grant.ClientID != client.ID || grant.Scope != base || pair["scope"] != base+" mcp:events" || grant.SessionID == session {
				t.Fatal("incremental consent changed the client or lost base permissions")
			}
			if state, err := h.server.repos.MCP.GetMCPEventConsentState(ctx, actor); err != nil || state.Consented {
				t.Fatal("new consent retroactively authorized the old session")
			}
			newActor := repository.MCPChatActor{Account: h.account, Client: client.ID, User: h.user, Session: grant.SessionID}
			id := mcpEventSubscriptionID(newActor, "https://receiver.example/callback")
			key := hashKey(h.server.jwtSecret + "\x00" + newActor.Session.String() + "\x00" + id + "\x00" + eventTestSecret)
			// Callback verification has independent HTTPS/SSRF tests. Reuse its
			// principal-bound successful cache entry without network in this test.
			mcpEventVerifiedCallbacks.Lock()
			mcpEventVerifiedCallbacks.entries[key] = time.Now().Add(time.Minute)
			mcpEventVerifiedCallbacks.Unlock()
			t.Cleanup(func() {
				mcpEventVerifiedCallbacks.Lock()
				delete(mcpEventVerifiedCallbacks.entries, key)
				mcpEventVerifiedCallbacks.Unlock()
			})
			rec, out = call(pair["access_token"].(string), "events/subscribe", subscribe)
			if rec.Code != http.StatusOK || out.Error != nil || out.Result["id"] != id {
				t.Fatal("explicit consent could not subscribe on the existing connection")
			}
			exec(`UPDATE devices SET status='disconnected' WHERE id=$1`, h.device)
			state, err = h.server.repos.MCP.GetMCPEventConsentState(ctx, newActor)
			if err != nil || state.Connected || !state.Consented {
				t.Fatal("temporary disconnect was confused with missing durable consent")
			}
			deniedWithoutChallenge(pair["access_token"].(string))
			unsubscribe := map[string]any{"name": mcpAssistantEventName, "arguments": map[string]any{}, "delivery": map[string]any{"url": "https://receiver.example/callback"}}
			rec, out = call(pair["access_token"].(string), "events/unsubscribe", unsubscribe)
			if rec.Code != http.StatusOK || out.Error != nil {
				t.Fatal("base-authorized cancellation failed during disconnection")
			}
			exec(`UPDATE devices SET status='connected' WHERE id=$1`, h.device)
			func() {
				var databaseName, definition string
				if err := h.db.QueryRow(ctx, `SELECT current_database(),pg_get_viewdef('mcp_authorized_event_grants'::regclass,true)`).Scan(&databaseName, &definition); err != nil || !regexp.MustCompile(`^clarin_dot_compat_[a-f0-9]{32}$`).MatchString(databaseName) {
					t.Fatal("refusing failure injection outside the isolated fixture database")
				}
				definition = strings.TrimSuffix(strings.TrimSpace(definition), ";")
				exec(`CREATE FUNCTION mcp_incremental_consent_lookup_failure() RETURNS boolean LANGUAGE plpgsql VOLATILE AS $$ BEGIN RAISE EXCEPTION 'synthetic event consent lookup failure'; END $$`)
				defer func() {
					exec(`CREATE OR REPLACE VIEW mcp_authorized_event_grants AS ` + definition)
					exec(`DROP FUNCTION mcp_incremental_consent_lookup_failure()`)
				}()
				exec(`CREATE OR REPLACE VIEW mcp_authorized_event_grants AS SELECT * FROM (` + definition + `) qa_consent_grant WHERE mcp_incremental_consent_lookup_failure()`)
				deniedWithoutChallenge(pair["access_token"].(string))
			}()
			phone = "+12025550102"
			if err := h.server.repos.MCP.ChangeMessagingClient(ctx, h.account, h.user, client.ID, "", "", nil, repository.MCPClientSettings{EventsAuthorizedPhone: &phone}); err != nil {
				t.Fatal("could not change the authorized number")
			}
			rec, _ = call(pair["access_token"].(string), "events/subscribe", subscribe)
			if rec.Code != http.StatusForbidden || rec.Header().Get("WWW-Authenticate") != challenge {
				t.Fatal("changing the authorized number did not require fresh event consent")
			}
		})
	}
	t.Run("read-only connection cannot request event consent", func(t *testing.T) {
		client, err := h.server.repos.MCP.CreateMessagingClient(ctx, h.account, h.user, "Read-only QA", "https://chatgpt.com/connector/oauth/read-only-incremental", nil, repository.MCPClientSettings{})
		if err != nil {
			t.Fatal("could not prepare a read-only connection")
		}
		session, access := uuid.New(), "clarin_mcp_at_"+uuid.NewString()
		exec(`INSERT INTO mcp_sessions(id,client_id,user_id,session_key_hash,scope,expires_at) VALUES($1::uuid,$2::uuid,$3::uuid,$1::uuid::text,'mcp:read',NOW()+INTERVAL '1 hour')`, session, client.ID, h.user)
		exec(`INSERT INTO mcp_oauth_tokens(token_hash,client_id,session_id,resource,scope,expires_at) VALUES($1,$2,$3,$4,'mcp:read',NOW()+INTERVAL '1 hour')`, hashKey(access), client.ID, session, mcpResourceURI)
		rec, out := call(access, "events/subscribe", eventSubscriptionFixture())
		if rec.Code != http.StatusOK || rec.Header().Get("WWW-Authenticate") != "" || out.Error == nil {
			t.Fatal("read-only access could request an event scope upgrade")
		}
	})
}

func TestMCPEventIncrementalConsentChallengeMatchesHostContract(t *testing.T) {
	for _, base := range []string{"mcp:send", "mcp:read mcp:send"} {
		for _, version := range []string{"2025-06-18", "2026-07-28"} {
			for _, tool := range []bool{false, true} {
				req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
				req.Header.Set("MCP-Protocol-Version", version)
				rec := httptest.NewRecorder()
				mcpEventRequestConsent(mcpEventResponseWriter(rec, req), mcpEventRPCRequest{ID: json.RawMessage(`"original-id"`)}, base, tool)
				challenge := mcpEventConsentChallenge(base)
				if !strings.Contains(challenge, `error="insufficient_scope"`) || !strings.Contains(challenge, `error_description="`) || !strings.Contains(challenge, `scope="`+base+` mcp:events"`) || !strings.Contains(challenge, `resource_metadata="`+mcpPublicBaseURL+`/.well-known/oauth-protected-resource"`) || !strings.Contains(rec.Body.String(), `"id":"original-id"`) || rec.Header().Get("Cache-Control") != "no-store" {
					t.Fatal("scope challenge lost the host-required fields or request identity")
				}
				if tool {
					var envelope struct {
						Error  json.RawMessage `json:"error"`
						Result struct {
							IsError bool                `json:"isError"`
							Meta    map[string][]string `json:"_meta"`
						} `json:"result"`
					}
					if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &envelope) != nil || envelope.Error != nil || !envelope.Result.IsError || !reflect.DeepEqual(envelope.Result.Meta["mcp/www_authenticate"], []string{challenge}) {
						t.Fatal("tool error did not follow the ChatGPT OAuth UI contract")
					}
				} else if rec.Code != http.StatusForbidden || rec.Header().Get("WWW-Authenticate") != challenge {
					t.Fatal("subscription error did not follow the MCP HTTP scope contract")
				}
			}
		}
	}
}
