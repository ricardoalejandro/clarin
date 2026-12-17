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
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

// Use the browser consent flow twice after the initial subscription. Only the
// browser login, callback verification and WhatsApp provider are synthetic.
func TestMCPEventOAuthReconnectHTTP(t *testing.T) {
	testMCPEventReconnect(t, false, false)
}

func TestMCPEventReconnectWithNoticesHTTP(t *testing.T) {
	testMCPEventReconnect(t, true, false)
}

func TestMCPEventReconnectAfterProfileAndNoticeUpgradeHTTP(t *testing.T) {
	testMCPEventReconnect(t, true, true)
}

func testMCPEventReconnect(t *testing.T, withNotices, upgrade bool) {
	t.Helper()
	if os.Getenv("MCP_TEST_DATABASE_URL") == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	h := newDotCompatibilityHarness(t, ctx, "https://qa.example.invalid", "synthetic-reconnect")
	repos := h.server.repos
	callback := "https://chatgpt.com/connector/oauth/reconnect-" + uuid.NewString()
	on := true
	phones := []string{"+12025550101", "+12025550102"}
	const events = "mcp:send mcp:events"
	scope := events
	settings := repository.MCPClientSettings{SendOnly: &on, EventsEnabled: &on, EventsAuthorizedPhones: &phones}
	if withNotices {
		phones = phones[:1]
		members := []domain.MCPNoticeMember{{Name: "Titular", Phone: phones[0]}}
		settings.NoticeMembers = &members
		settings.NoticeConsent, settings.NoticeProactive = &on, &on
		settings.NoticeTeam, settings.NoticeDelegated = &on, &on
		scope += " " + mcpOAuthNoticeScope
	}
	client, err := repos.MCP.CreateMessagingClient(ctx, h.account, h.user, "Dot QA", callback,
		&repository.MCPSenderSelection{DeviceID: h.device, EpochID: h.epoch}, settings)
	if err != nil {
		t.Fatal("could not register synthetic Dot client")
	}

	handler := h.handler()
	form := func(method, path string, values url.Values, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, h.origin+path, strings.NewReader(values.Encode())).WithContext(ctx)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if strings.HasPrefix(path, "/oauth/authorize") {
			req.Header.Set("Origin", h.origin)
			req.AddCookie(&http.Cookie{Name: "auth-token", Value: h.cookie()})
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("OAuth returned HTTP %d, expected %d", res.Code, want)
		}
		return res
	}
	type credentials struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Scope   string `json:"scope"`
		session uuid.UUID
	}
	exchange := func(values url.Values, want string) credentials {
		t.Helper()
		values.Set("client_id", client.ID.String())
		values.Set("resource", h.origin+"/mcp")
		res := form(http.MethodPost, "/oauth/token", values, http.StatusOK)
		var pair credentials
		if json.Unmarshal(res.Body.Bytes(), &pair) != nil || pair.Scope != want || pair.Access == "" || pair.Refresh == "" || pair.Refresh == values.Get("refresh_token") {
			t.Fatal("incorrect OAuth scope or token rotation")
		}
		g, err := repos.MCP.AuthenticateMessagingToken(ctx, hashKey(pair.Access), mcpResourceURI)
		if err != nil || g.AccountID != h.account || g.ClientID != client.ID || g.UserID != h.user || g.SessionID == uuid.Nil || g.Scope != mcpOAuthSendScope || !g.EventRepliesOnly || g.Notices != strings.Contains(want, mcpOAuthNoticeScope) {
			t.Fatal("OAuth changed the actor or widened the messaging grant")
		}
		pair.session = g.SessionID
		return pair
	}
	var subscribed bool
	authorize := func(want string) url.Values {
		t.Helper()
		verifier := uuid.NewString() + uuid.NewString()
		state := uuid.NewString() + "+/="
		query := url.Values{"client_id": {client.ID.String()}, "redirect_uri": {callback}, "response_type": {"code"},
			"scope": {want}, "state": {state}, "resource": {h.origin + "/mcp"}, "code_challenge_method": {"S256"}, "code_challenge": {pkceChallenge(verifier)}}
		path := "/oauth/authorize?" + query.Encode()
		page := form(http.MethodGet, path, nil, http.StatusOK)
		if strings.Contains(page.Body.String(), "Autorizar y actualizar Dot") != (subscribed && want == scope) {
			t.Fatal("consent did not describe the exact subscription handoff")
		}
		proof := regexp.MustCompile(`name="consent" value="([^"]+)"`).FindStringSubmatch(page.Body.String())
		if len(proof) != 2 {
			t.Fatal("missing browser consent")
		}
		approved := form(http.MethodPost, path, url.Values{"decision": {"allow"}, "consent": {proof[1]}}, http.StatusSeeOther)
		location, err := url.Parse(approved.Header().Get("Location"))
		if err != nil || location.Query().Get("code") == "" || location.Query().Get("state") != state {
			t.Fatal("missing authorization code or incorrect state")
		}
		return url.Values{"grant_type": {"authorization_code"}, "redirect_uri": {callback}, "code": {location.Query().Get("code")}, "code_verifier": {verifier}}
	}
	consent := func(want string) credentials {
		t.Helper()
		return exchange(authorize(want), want)
	}

	type params = map[string]any
	rpc := func(pair credentials, method string, input params, denied bool) string {
		t.Helper()
		body, err := json.Marshal(params{"jsonrpc": "2.0", "id": 1, "method": method, "params": input})
		if err != nil {
			t.Fatal("could not encode MCP request")
		}
		req := httptest.NewRequest(http.MethodPost, h.origin+"/mcp", bytes.NewReader(body)).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer "+pair.Access)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("MCP-Protocol-Version", "2025-06-18")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		var out struct {
			ID     int
			Error  *mcpEventRPCError
			Result *struct {
				ID      string
				IsError bool
				Content []struct{ Text string }
			}
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.ID != 1 || (out.Result == nil && out.Error == nil) ||
			(out.Error != nil || out.Result.IsError) != denied {
			t.Fatalf("unexpected MCP response for %s, HTTP %d, expected rejection=%t", method, rec.Code, denied)
		}
		if denied {
			return ""
		}
		if method == "events/subscribe" {
			return out.Result.ID
		}
		if len(out.Result.Content) != 1 {
			t.Fatal("missing MCP tool content")
		}
		return out.Result.Content[0].Text
	}
	a := consent(scope)
	actor := repository.MCPChatActor{Account: h.account, Client: client.ID, User: h.user, Session: a.session}
	subscribe := eventSubscriptionFixture()
	delivery := subscribe["delivery"].(map[string]any)
	destination := delivery["url"].(string)
	id := mcpEventSubscriptionID(actor, destination)
	// Rotate once while A owns the subscription. Both protected keys must
	// survive the handoff, without another subscription or a new deadline.
	current := strings.Replace(eventTestSecret, "AAEC", "BAEC", 1)
	var beforeRotation url.Values
	for _, secret := range []string{eventTestSecret, current} {
		if secret == current {
			subscribed = true
			beforeRotation = authorize(scope)
		}
		delivery["secret"] = secret
		cache := hashKey(h.server.jwtSecret + "\x00" + a.session.String() + "\x00" + id + "\x00" + secret)
		mcpEventVerifiedCallbacks.Lock()
		mcpEventVerifiedCallbacks.entries[cache] = time.Now().Add(time.Minute)
		mcpEventVerifiedCallbacks.Unlock()
		t.Cleanup(func() {
			mcpEventVerifiedCallbacks.Lock()
			delete(mcpEventVerifiedCallbacks.entries, cache)
			mcpEventVerifiedCallbacks.Unlock()
		})
		if rpc(a, "events/subscribe", subscribe, false) != id {
			t.Fatal("unexpected subscription identity")
		}
	}
	type binding struct {
		active, previous string
		rotated, expiry  time.Time
	}
	snapshot := func(pair credentials) binding {
		t.Helper()
		var v binding
		err := h.db.QueryRow(ctx, `SELECT secret_ciphertext,previous_secret_ciphertext,secret_rotated_at,expires_at
   FROM mcp_event_subscriptions WHERE account_id=$1 AND client_id=$2 AND user_id=$3 AND session_id=$4
   AND id=$5 AND callback_url=$6 AND event_name=$7 AND events_revision=$8 AND status='active' AND expires_at>now()
   AND mcp_event_client_status(client_id)='active'`, h.account, client.ID, h.user, pair.session, id, destination, mcpAssistantEventName, client.EventsRevision).
			Scan(&v.active, &v.previous, &v.rotated, &v.expiry)
		if err != nil {
			t.Fatal("expected the existing active subscription on this session")
		}
		return v
	}
	original := snapshot(a)
	beforeRotation.Set("client_id", client.ID.String())
	beforeRotation.Set("resource", h.origin+"/mcp")
	stale := form(http.MethodPost, "/oauth/token", beforeRotation, http.StatusBadRequest)
	if !strings.Contains(stale.Body.String(), "invalid_grant") || snapshot(a) != original {
		t.Fatal("an approval from before key rotation was accepted or changed the subscription")
	}
	if !sameMCPEventSecret(h.server.jwtSecret, id, original.active, current) || !sameMCPEventSecret(h.server.jwtSecret, id, original.previous, eventTestSecret) {
		t.Fatal("synthetic key rotation failed")
	}

	incoming := func(pair credentials, body string) string {
		t.Helper()
		from, kind, status := "12025550101@s.whatsapp.net", "text", "received"
		m := &domain.Message{AccountID: h.account, ChatID: h.chat, DeviceID: &h.device, MessageID: uuid.NewString(), FromJID: &from, Body: &body, MessageType: &kind, Status: &status, Timestamp: time.Now()}
		if err := repos.Message.Create(repository.WithMCPEventIncoming(repository.WithCompanionSession(ctx, h.epoch.String())), m); err != nil {
			t.Fatal("could not create private incoming message")
		}
		deliveries, err := repos.MCP.ClaimMCPEventDeliveries(ctx, 2)
		if err != nil || len(deliveries) != 1 {
			t.Fatal("expected one queued event")
		}
		d := deliveries[0]
		expected := actor
		expected.Session = pair.session
		if d.Actor != expected || d.Subscription.ID != id || d.Subscription.SecretCiphertext != original.active || d.Subscription.CallbackURL != destination {
			t.Fatal("delivery used the wrong session or callback")
		}
		payload, err := repos.MCP.GetMCPEventPayload(ctx, d.ID, d.LeaseID)
		if err != nil || payload.MessageID != m.ID || payload.Text != body {
			t.Fatal("unexpected event payload")
		}
		if err := repos.MCP.FinishMCPEventDelivery(ctx, d.ID, d.LeaseID, "delivered", "", time.Now()); err != nil {
			t.Fatal("could not acknowledge event")
		}
		return d.EventID
	}
	read := func(pair credentials, event, want string) {
		t.Helper()
		content := rpc(pair, "tools/call", params{"name": "get_assistant_event_message", "arguments": params{"event_id": event}}, want == "")
		var payload repository.MCPEventPayload
		if want != "" && (json.Unmarshal([]byte(content), &payload) != nil || payload.Text != want || payload.ChatID != h.chat) {
			t.Fatal("incorrect event read")
		}
	}
	first := incoming(a, "first")
	read(a, first, "first")
	if upgrade {
		// Reproduce a pre-profile subscription and two subsequent edits of
		// notice policy. The event grant and WhatsApp line are unchanged.
		if _, err := h.db.Exec(ctx, `UPDATE mcp_event_session_grants SET include_member_services=false
			WHERE account_id=$1 AND client_id=$2 AND session_id=$3`, h.account, client.ID, a.session); err != nil {
			t.Fatal(err)
		}
		for _, enabled := range []bool{false, true} {
			if _, err := h.db.Exec(ctx, `UPDATE mcp_clients SET notice_team=$3 WHERE account_id=$1 AND id=$2`,
				h.account, client.ID, enabled); err != nil {
				t.Fatal(err)
			}
		}
	}
	b := consent(scope)
	if b.session == a.session || snapshot(b) != original {
		t.Fatal("first reconnect changed the lease")
	}
	if upgrade {
		var correct bool
		err := h.db.QueryRow(ctx, `SELECT count(*)=2 AND bool_and(
			e.include_member_services=(e.session_id=$3) AND (ng.notice_revision=c.notice_revision)=(e.session_id=$3))
			FROM mcp_event_session_grants e JOIN mcp_notice_grants ng USING(account_id,client_id,user_id,session_id)
			JOIN mcp_clients c ON c.account_id=e.account_id AND c.id=e.client_id
			WHERE e.account_id=$1 AND e.client_id=$2 AND e.session_id IN ($3,$4)`,
			h.account, client.ID, b.session, a.session).Scan(&correct)
		if err != nil || !correct {
			t.Fatal("new consent was lost or applied retroactively", err)
		}
		check, err := repos.MCP.GetMessagingClientWithCheck(ctx, h.account, client.ID)
		if err != nil || check.EventsCheck == nil || check.EventsCheck.State != "active" || check.DotConnectionRef != domain.DotConnectionRef(h.account, client.ID) {
			t.Fatal("subscription did not reconcile after the permission upgrade")
		}
	}
	read(b, first, "")
	second := incoming(b, "second")
	read(b, second, "second")
	delayed := authorize(scope)
	c := consent(scope)
	if c.session == a.session || c.session == b.session || snapshot(c) != original {
		t.Fatal("second reconnect changed the lease")
	}
	read(c, first, "")
	read(c, second, "")
	delayed.Set("client_id", client.ID.String())
	delayed.Set("resource", h.origin+"/mcp")
	late := form(http.MethodPost, "/oauth/token", delayed, http.StatusBadRequest)
	var unchanged bool
	err = h.db.QueryRow(ctx, `SELECT consumed_at IS NULL AND
		(SELECT count(*) FROM mcp_sessions WHERE client_id=$1)=3
		FROM mcp_oauth_codes WHERE client_id=$1 AND code_hash=$2`,
		client.ID, hashKey(delayed.Get("code"))).Scan(&unchanged)
	if err != nil || !unchanged || !strings.Contains(late.Body.String(), "invalid_grant") || snapshot(c) != original {
		t.Fatal("a delayed approval created a detached session or took over another authorization", err)
	}
	rpc(c, "tools/call", params{"name": "get_chat_history", "arguments": params{"chat_id": h.chat}}, true)

	// Neither an old token rotation nor a grant without events may take
	// the callback away from the last explicitly consented session.
	refresh := func(prev credentials) credentials {
		t.Helper()
		next := exchange(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {prev.Refresh}}, scope)
		if next.session != prev.session || snapshot(c) != original {
			t.Fatal("refresh changed the subscription binding")
		}
		return next
	}
	if !upgrade {
		a = refresh(a)
	}
	c = refresh(c)
	if withNotices {
		consent(events)
		if snapshot(c) != original {
			t.Fatal("authorization without notice permission took over the subscription")
		}
	}
	base := consent(mcpOAuthSendScope)
	if base.session == c.session || snapshot(c) != original {
		t.Fatal("authorization without events took over the subscription")
	}
	latest := incoming(c, "latest")
	read(a, latest, "")
	read(b, latest, "")
	read(base, latest, "")
	read(c, latest, "latest")

	// Only the two explicit reconnects moved the subscription. Audit metadata
	// must never contain webhook credentials, phone numbers or event identifiers.
	var audited bool
	err = h.db.QueryRow(ctx, `SELECT count(*)=2 AND count(*) FILTER (WHERE session_id=$3)=1
		AND count(*) FILTER (WHERE session_id=$4)=1
		AND bool_and(metadata=jsonb_build_object('actor_id',$5::uuid,'cancelled_count',0))
		FROM mcp_audit_events WHERE account_ids=ARRAY[$1::text] AND client_id=$2 AND event_type='events_session_transferred'`,
		h.account.String(), client.ID, b.session, c.session, h.user).Scan(&audited)
	if err != nil || !audited {
		t.Fatal("missing, duplicate or unsafe OAuth transfer audit")
	}
	err = h.db.QueryRow(ctx, `SELECT count(*)=1 AND bool_and(tool_name='get_assistant_event_message'
		AND metadata=jsonb_build_object('reason','subscription_other_session','user_id',$4::uuid))
		FROM mcp_audit_events WHERE account_ids=ARRAY[$1::text] AND client_id=$2 AND session_id=$3
		AND event_type='event_content_read_denied'`, h.account.String(), client.ID, a.session, h.user).Scan(&audited)
	if err != nil || !audited {
		t.Fatal("rejected cross-session read did not produce a sanitized audit reason")
	}

	sends := 0
	h.server.SendChat = func(ctx context.Context, p repository.MCPChatActor, chat, key uuid.UUID, body string, groups bool, replies ...uuid.UUID) (*repository.MCPSendResult, error) {
		if p.Session != c.session || chat != h.chat || len(replies) != 0 {
			t.Fatal("reply escaped its event or session")
		}
		if prior, err := repos.MCPFindSend(ctx, p, chat, key, body, replies...); err != nil || prior != nil {
			return prior, err
		}
		target, err := repos.MCPResolveSendTarget(ctx, p, chat, groups)
		if err != nil {
			return nil, err
		}
		op, msg := uuid.New(), uuid.New()
		if prior, err := repos.MCPAdmitSend(ctx, p, target, op, chat, key, body, groups, replies...); err != nil || prior != nil {
			return prior, err
		}
		sends++
		_, err = h.db.Exec(ctx, `INSERT INTO messages(id,account_id,chat_id,device_id,message_id,from_jid,body,is_from_me,timestamp,send_operation_id,sender)
   VALUES($1,$2,$3,$4,$5,'fixture@lid',$6,true,now(),$7,jsonb_build_object('origin','mcp','user_id',$8::text))`, msg, p.Account, chat, h.device, msg.String(), body, op, p.User.String())
		if err != nil {
			t.Fatal("could not record synthetic provider receipt")
		}
		return repos.MCPFinishSend(ctx, p, op, &msg)
	}
	key := uuid.New()
	reply := func(pair credentials, event string, denied bool) uuid.UUID {
		t.Helper()
		content := rpc(pair, "tools/call", params{"name": "send_chat_message", "arguments": params{"event_id": event, "body": "respuesta", "idempotency_key": key}}, denied)
		var receipt repository.MCPSendResult
		if !denied && (json.Unmarshal([]byte(content), &receipt) != nil || receipt.State != "sent" || receipt.OperationID == uuid.Nil || receipt.ChatID != h.chat) {
			t.Fatal("missing reply receipt")
		}
		return receipt.OperationID
	}
	reply(c, first, true)
	reply(a, latest, true)
	operation := reply(c, latest, false)
	if reply(c, latest, false) != operation || sends != 1 {
		t.Fatal("replayed event reply reached provider twice")
	}
}
