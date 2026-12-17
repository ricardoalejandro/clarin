package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

// Mint a real session from an authorization code with or without the
// additional consent. A change to the inbound list requires a fresh grant.
func noticeTestSession(t *testing.T, ctx context.Context, h *dotCompatibilityHarness, clientID uuid.UUID, notices bool) string {
	t.Helper()
	repo := h.server.repos.MCP
	c, err := repo.GetMessagingClient(ctx, h.account, clientID)
	if err != nil {
		t.Fatal(err)
	}
	code := &domain.MCPOAuthCode{
		ID: uuid.New(), ClientID: c.ID, UserID: h.user, CodeHash: hashKey(uuid.NewString()), CodeChallenge: hashKey(uuid.NewString()),
		RedirectURI: c.OAuthRedirectURI, Scope: mcpOAuthSendScope, Resource: mcpResourceURI, ExpiresAt: time.Now().Add(time.Minute),
	}
	if notices {
		code.NoticeRevision = &c.NoticeRevision
	}
	if err = repo.CreateMessagingCode(ctx, code, hashKey(uuid.NewString()), c.SenderRevision, c.EventsRevision); err != nil {
		t.Fatal(err)
	}
	token := "clarin_mcp_at_" + uuid.NewString()
	until := time.Now().Add(time.Hour)
	grant, err := repo.ExchangeMessagingTokens(ctx, repository.MCPTokenExchange{
		ClientID: c.ID, Resource: mcpResourceURI, CodeHash: code.CodeHash, RedirectURI: code.RedirectURI,
		Challenge: code.CodeChallenge, AccessHash: hashKey(token), NextRefreshHash: hashKey(uuid.NewString()), AccessUntil: until, RefreshUntil: until,
	})
	if err != nil {
		t.Fatal(err)
	}
	if grant.Notices != notices || !grant.EventRepliesOnly || !grant.EventsAuthorized {
		t.Fatal("incorrect grants for private notices")
	}
	if notices {
		_, err = h.db.Exec(ctx, `INSERT INTO mcp_event_subscriptions(id,account_id,client_id,user_id,session_id,events_revision,event_name,callback_url,secret_ciphertext,expires_at)
		VALUES($1,$2,$3,$4,$5,$6,'whatsapp.assistant.message.received','https://receiver.example.invalid/dot','unused',NOW()+INTERVAL '1 hour')`,
			"sub-"+uuid.NewString(), h.account, c.ID, h.user, grant.SessionID, c.EventsRevision)
		if err != nil {
			t.Fatal(err)
		}
	}
	return token
}

type noticeTestReceipt struct {
	ID      string `json:"notice_id"`
	Self    bool
	Code    string
	Preview string
	Hint    string `json:"confirmation_hint"`
	Status  string
	Notices []struct {
		ID   string `json:"notice_id"`
		Code string
		Body string
	}
	Recipients []struct {
		ID        string `json:"recipient_id"`
		Name      string
		Status    string
		Operation string `json:"operation_id"`
	}
}

// This exercises HTTP authentication, the SDK's tool filter, actual inbound
// WhatsApp event matching, authorization, chat creation and SQL admission.
// There is no WhatsApp connection: the final provider is a synthetic receipt.
func TestNoticeWorkflowHTTP(t *testing.T) {
	if os.Getenv("MCP_TEST_DATABASE_URL") == "" {
		t.Skip("requires MCP_TEST_DATABASE_URL pointing to disposable PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	h := newDotCompatibilityHarness(t, ctx, "https://qa.example.invalid", "synthetic-notice-test")
	repos := h.server.repos
	on := true
	members := []domain.MCPNoticeMember{{Name: "Ana", Phone: "+12025550101"}, {Name: "Bruno", Phone: "+12025550102"}, {Name: "Celia", Phone: "+12025550103"}}
	settings := func(list []domain.MCPNoticeMember) repository.MCPClientSettings {
		var phones []string
		for _, m := range list {
			phones = append(phones, m.Phone)
		}
		return repository.MCPClientSettings{SendOnly: &on, EventsEnabled: &on, EventsAuthorizedPhones: &phones, NoticeMembers: &list,
			NoticeProactive: &on, NoticeDelegated: &on, NoticeTeam: &on, NoticeConsent: &on}
	}
	client, err := repos.MCP.CreateMessagingClient(ctx, h.account, h.user, "Prueba de avisos", "https://chatgpt.com/connector/oauth/notice-"+uuid.NewString(),
		&repository.MCPSenderSelection{DeviceID: h.device, EpochID: h.epoch}, settings(members))
	if err != nil {
		t.Fatal(err)
	}
	token := noticeTestSession(t, ctx, h, client.ID, false)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// The compatibility harness supplies a verified owner but no device phone.
	// Reopening a private chat also requires a matching sender in its history.
	exec(`UPDATE devices SET phone='12025550100' WHERE account_id=$1 AND id=$2`, h.account, h.device)
	incoming := func(idx int, body string, quote ...string) string {
		t.Helper()
		chat := []uuid.UUID{h.chat, h.outsiderChat}[idx]
		from := strings.TrimPrefix(members[idx].Phone, "+") + "@s.whatsapp.net"
		kind, status := "text", "received"
		m := &domain.Message{AccountID: h.account, DeviceID: &h.device, ChatID: chat, MessageID: uuid.NewString(), FromJID: &from,
			Body: &body, MessageType: &kind, Status: &status, Timestamp: time.Now()}
		if len(quote) != 0 {
			m.QuotedMessageID = &quote[0]
		}
		companion := repository.WithCompanionSession(ctx, h.epoch.String())
		if err := repos.Message.Create(repository.WithMCPEventIncoming(companion), m); err != nil {
			t.Fatal(err)
		}
		var id string
		if err := h.db.QueryRow(ctx, `UPDATE mcp_event_outbox SET status='delivered', delivered_at=clock_timestamp() WHERE account_id=$1 AND message_id=$2 RETURNING event_id`, h.account, m.ID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	h.server.ResolveSendPhone = func(ctx context.Context, p repository.MCPChatActor, phone string, key uuid.UUID) (uuid.UUID, error) {
		if chat, err := repos.MCPRecordedPhoneTarget(ctx, p, key, phone); err != nil || chat != uuid.Nil {
			return chat, err
		}
		line, err := repos.MCPPhoneLine(ctx, p)
		if err != nil {
			t.Errorf("unexpected line error: %v", err)
			return uuid.Nil, err
		}
		digits := strings.TrimPrefix(phone, "+")
		chat, err := repos.MCPOpenVerifiedPhone(ctx, p, line, digits+"@s.whatsapp.net", digits)
		if err != nil {
			t.Errorf("could not open recipient chat: %v", err)
		}
		return chat, err
	}
	uncertain, suppress := false, false
	suppressed := false
	h.server.SendChat = func(ctx context.Context, p repository.MCPChatActor, chat, key uuid.UUID, body string, groups bool, replies ...uuid.UUID) (*repository.MCPSendResult, error) {
		if groups || len(replies) > 0 {
			t.Error("unexpected group or quote")
		}
		if prior, err := repos.MCPFindSend(ctx, p, chat, key, body, replies...); err != nil || prior != nil {
			return prior, err
		}
		target, err := repos.MCPResolveSendTarget(ctx, p, chat, groups)
		if err != nil {
			t.Errorf("could not resolve target: %v", err)
			return nil, err
		}
		op, msg := uuid.New(), uuid.New()
		if suppress {
			// Simulate an opt-out after preflight but before the final claim.
			const change = `UPDATE contacts SET do_not_contact=$3 WHERE account_id=$1
				AND id=(SELECT contact_id FROM chats WHERE account_id=$1 AND id=$2)`
			exec(change, p.Account, chat, true)
			defer exec(change, p.Account, chat, false)
		}
		if prior, err := repos.MCPAdmitSend(ctx, p, target, op, chat, key, body, groups, replies...); err != nil || prior != nil {
			if suppress && err != nil {
				suppressed = true
			} else if err != nil {
				t.Errorf("admission: %v", err)
			}
			return prior, err
		}
		if uncertain {
			return repos.MCPFinishSend(ctx, p, op, nil)
		}
		_, err = h.db.Exec(ctx, `INSERT INTO messages(id,account_id,chat_id,device_id,message_id,from_jid,body,is_from_me,timestamp,send_operation_id,sender,status)
		 VALUES($1,$2,$3,$4,$5,'fixture@lid',$6,true,clock_timestamp(),$7,jsonb_build_object('origin','mcp','user_id',$8::text),'sent')`,
			msg, p.Account, chat, h.device, "WA-"+uuid.NewString(), body, op, p.User.String())
		if err != nil {
			t.Errorf("synthetic receipt: %v", err)
			return nil, err
		}
		return repos.MCPFinishSend(ctx, p, op, &msg)
	}
	type args = map[string]any
	handler := h.server.routes()
	call := func(name string, params args, denied bool) noticeTestReceipt {
		t.Helper()
		body, _ := json.Marshal(args{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": args{"name": name, "arguments": params}})
		req := httptest.NewRequest(http.MethodPost, mcpPublicBaseURL+"/mcp", bytes.NewReader(body)).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("MCP-Protocol-Version", "2025-06-18")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		var rpc struct {
			Error  *mcpEventRPCError
			Result *struct {
				IsError bool
				Content []struct{ Text string }
			}
		}
		if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &rpc) != nil || (rpc.Error == nil && rpc.Result == nil) {
			t.Fatalf("%s invalid response HTTP %d", name, res.Code)
		}
		if (rpc.Error != nil || rpc.Result.IsError) != denied {
			if rpc.Result != nil && rpc.Result.IsError && len(rpc.Result.Content) > 0 {
				t.Fatalf("%s unexpected rejection: %s", name, rpc.Result.Content[0].Text)
			}
			t.Fatalf("%s expected denied=%t", name, denied)
		}
		var out noticeTestReceipt
		if !denied {
			if bytes.Contains(res.Body.Bytes(), []byte("12025550")) {
				t.Fatalf("%s exposed a phone", name)
			}
			if len(rpc.Result.Content) != 1 {
				t.Fatalf("%s missing content", name)
			}
			if err := json.Unmarshal([]byte(rpc.Result.Content[0].Text), &out); err != nil {
				t.Fatalf("%s invalid result: %v", name, err)
			}
		}
		return out
	}
	call(noticeRecipientsTool, args{}, true)
	token = noticeTestSession(t, ctx, h, client.ID, true)
	t.Run("assistant instructions and status metadata", func(t *testing.T) {
		for _, method := range []string{"initialize", "tools/list"} {
			params := args{}
			if method == "initialize" {
				params = args{"protocolVersion": "2025-06-18", "capabilities": args{}, "clientInfo": args{"name": "QA", "version": "1"}}
			}
			body, _ := json.Marshal(args{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
			req := httptest.NewRequest(http.MethodPost, mcpResourceURI, bytes.NewReader(body)).WithContext(ctx)
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			req.Header.Set("MCP-Protocol-Version", "2025-06-18")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			bodyText := rec.Body.String()
			if rec.Code != http.StatusOK || !strings.Contains(bodyText, dotTaskTool) || !strings.Contains(bodyText, "task_status") {
				t.Fatalf("missing task metadata for %s (HTTP %d)", method, rec.Code)
			}
			if method == "initialize" && (!strings.Contains(bodyText, "sender_email") || !strings.Contains(bodyText, "self=true")) {
				t.Fatal("missing member guidance")
			}
			if method == "tools/list" && strings.Contains(bodyText, "task_event_id") {
				t.Fatal("private routing parameter exposed to shared assistant")
			}
		}
	})
	ids := map[string]string{}
	for _, m := range call(noticeRecipientsTool, args{}, false).Recipients {
		ids[m.Name] = m.ID
	}
	t.Run("progress and silent status use the original event", func(t *testing.T) {
		event := incoming(0, "Preparar informe")
		active := make(map[repository.DotChat]dotPresence)
		pn := strings.TrimPrefix(members[0].Phone, "+") + "@s.whatsapp.net"
		const lid = "45678900123@lid"
		generation, err := repos.Chat.EnsureWhatsAppIdentitySession(ctx, h.account, h.device, h.epoch.String())
		if err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO whatsapp_peer_identity_aliases(account_id,device_id,session_generation,pn_jid,lid_jid,source,source_priority,received_at)
			VALUES($1,$2,$3,$4,$5,'fixture',1,now())`, h.account, h.device, generation, pn, lid)
		var signals []string
		h.server.SendDotSignal = func(_ context.Context, account, device uuid.UUID, fingerprint, jid, message string, typing bool) error {
			want := lid
			if message != "" {
				want = pn
			}
			if account != h.account || device != h.device || fingerprint != h.epoch.String() || jid != want {
				t.Error("wrong chat for typing or receipt")
			}
			switch {
			case message != "":
				signals = append(signals, "read")
			case typing:
				signals = append(signals, "typing")
			default:
				signals = append(signals, "paused")
			}
			return nil
		}
		defer func() { h.server.SendDotSignal = nil }()
		call(dotTaskTool, args{"event_id": event, "task_status": "processing"}, false)
		h.server.refreshDotActivity(ctx, active, false)
		if strings.Join(signals, ",") != "typing,read" {
			t.Fatalf("initial signals %v", signals)
		}
		h.server.refreshDotActivity(ctx, active, false)
		if len(signals) != 2 {
			t.Fatal("duplicate signal without progress or renewal")
		}
		args1 := args{"event_id": event, "body": "Avance", "task_status": "progress", "idempotency_key": uuid.New()}
		call("send_chat_message", args1, false)
		call("send_chat_message", args1, false)
		h.server.refreshDotActivity(ctx, active, false)
		if len(active) != 1 || strings.Join(signals, ",") != "typing,read,typing" {
			t.Fatalf("progress did not resume typing: %v", signals)
		}
		// An independent notice can arrive while this very chat awaits a result.
		n := call(prepareNoticeTool, args{"recipient_id": ids["Ana"], "purpose": "work_suggestion", "body": "Revisar la agenda.", "idempotency_key": uuid.New()}, false)
		sent := call(sendNoticeTool, args{"notice_id": n.ID}, false)
		h.server.refreshDotActivity(ctx, active, true)
		if len(sent.Recipients) != 1 || sent.Recipients[0].Status != "provider_accepted" || len(active) != 1 || signals[len(signals)-1] != "typing" {
			t.Fatal("notification blocked or interrupted the live task")
		}
		call("send_chat_message", args{"event_id": event, "body": "Final", "task_status": "completed", "idempotency_key": uuid.New()}, false)
		call(dotTaskTool, args{"event_id": event, "task_status": "processing"}, false)
		h.server.refreshDotActivity(ctx, active, false)
		if len(active) != 0 || signals[len(signals)-1] != "paused" {
			t.Fatal("late update restarted the task")
		}
		call(dotTaskTool, args{"event_id": event, "task_status": "other"}, true)
	})
	bruno, celia := ids["Bruno"], ids["Celia"]
	if len(ids) != 3 || bruno == "" || celia == "" {
		t.Fatal("incomplete private directory")
	}
	call("send_chat_message", args{"recipient_phone": members[2].Phone, "body": "test", "idempotency_key": uuid.New()}, true)
	call(prepareNoticeTool, args{"recipient_id": uuid.New(), "purpose": "work_suggestion", "body": "test", "idempotency_key": uuid.New()}, true)

	// Celia has never had a chat. Retrying the same intent retains the
	// operation, while silently changing its contents must fail.
	proactive := args{"recipient_id": celia, "purpose": "work_suggestion", "body": "Revisar el cruce de horarios.", "idempotency_key": uuid.New()}
	first := call(prepareNoticeTool, proactive, false)
	if first.ID == "" || call(prepareNoticeTool, proactive, false).ID != first.ID {
		t.Fatal("unstable notice ID")
	}
	proactive["body"] = "Otro aviso."
	call(prepareNoticeTool, proactive, true)
	dispatch := func(n noticeTestReceipt) noticeTestReceipt {
		t.Helper()
		return call(sendNoticeTool, args{"notice_id": n.ID}, false)
	}
	sent := dispatch(first)
	if len(sent.Recipients) != 1 || sent.Recipients[0].Name != "Celia" || sent.Recipients[0].Operation == "" || sent.Recipients[0].Status != "provider_accepted" {
		t.Fatal("missing acceptance for new private chat")
	}
	op := sent.Recipients[0].Operation
	if again := dispatch(first); len(again.Recipients) != 1 || again.Recipients[0].Operation != op {
		t.Fatal("duplicate proactive message")
	}
	exec(`UPDATE messages SET status='delivered' WHERE account_id=$1 AND send_operation_id=$2`, h.account, op)
	received := call(noticeStatusTool, args{"notice_id": first.ID}, false)
	if len(received.Recipients) != 1 || received.Recipients[0].Status != "delivered" {
		t.Fatal("missing delivery receipt")
	}
	suppress = true
	proactive["idempotency_key"] = uuid.New()
	blocked := call(prepareNoticeTool, proactive, false)
	dispatch(blocked)
	suppress = false
	var admitted bool
	if err := h.db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM mcp_direct_sends WHERE account_id=$1 AND notice_id=$2)`, h.account, blocked.ID).Scan(&admitted); err != nil || admitted || !suppressed {
		t.Fatal("opt-out during dispatch did not block admission", err)
	}

	request := func(who int, team, future bool, body string) (noticeTestReceipt, string) {
		t.Helper()
		event := incoming(who, "Recordatorio")
		in := args{"purpose": "reminder", "event_id": event, "body": body, "idempotency_key": uuid.New()}
		if team {
			in["team"] = true
		} else {
			in["recipient_id"] = bruno
		}
		if future {
			in["send_at"] = time.Now().Add(30 * time.Minute).UTC().Format(time.RFC3339)
		}
		n := call(prepareNoticeTool, in, false)
		if n.ID == "" || !strings.Contains(n.Hint, confirmNoticeTool) || n.Status != "pending_confirmation" || len(n.Code) != 8 || strings.Contains(n.Preview, n.Code) ||
			!strings.Contains(n.Preview, "sí") || !strings.Contains(n.Preview, "OK") ||
			!strings.Contains(n.Preview, members[who].Name) || !strings.Contains(n.Preview, "Bruno") || !strings.Contains(n.Preview, body) {
			t.Fatal("expected a private preview with short replies and a separate cancellation code")
		}
		call(sendNoticeTool, args{"notice_id": n.ID}, true)
		return n, event
	}
	// WhatsApp quotes refer to the provider stanza, not the local messages.id.
	show := func(event, preview string) string {
		t.Helper()
		key := uuid.New()
		call("send_chat_message", args{"event_id": event, "body": preview, "idempotency_key": key}, false)
		var providerID string
		err := h.db.QueryRow(ctx, `SELECT m.message_id FROM mcp_direct_sends a
			JOIN messages m ON m.account_id=a.account_id AND m.id=a.message_id
			WHERE a.account_id=$1 AND a.client_id=$2 AND a.idempotency_key=$3 AND a.event_reply_id=$4`,
			h.account, client.ID, key, event).Scan(&providerID)
		if err != nil || providerID == "" {
			t.Fatal("missing WhatsApp preview receipt", err)
		}
		return providerID
	}
	confirm := func(n noticeTestReceipt, event string, denied bool) {
		t.Helper()
		result := call(confirmNoticeTool, args{"notice_id": n.ID, "event_id": event}, denied)
		if !denied && (result.ID != n.ID || result.Status != "ready") {
			t.Fatal("confirmation did not authorize the selected notice")
		}
	}

	const reminder = "La reunión es a las cinco."
	n, requestEvent := request(0, false, false, reminder)
	confirm(n, incoming(0, "OK"), true) // not shown yet
	failedPreview := show(requestEvent, n.Preview)
	exec(`UPDATE messages SET status='failed' WHERE account_id=$1 AND chat_id=$2 AND message_id=$3`, h.account, h.chat, failedPreview)
	confirm(n, incoming(0, "OK", failedPreview), true)
	preview := show(requestEvent, n.Preview)
	confirm(n, incoming(1, "sí"), true) // another authorized member
	confirm(n, incoming(0, "OK", "WA-"+uuid.NewString()), true)
	for _, body := range []string{"no", "sí, pero espera", "OK?", "CONFIRMAR " + n.Code} {
		confirm(n, incoming(0, body, preview), true)
	}
	confirm(n, incoming(0, "OK"), true) // unrelated messages intervened
	exec(`UPDATE messages SET is_edited=true WHERE account_id=$1 AND chat_id=$2 AND message_id=$3`, h.account, h.chat, preview)
	confirm(n, incoming(0, "sí", preview), true)
	exec(`UPDATE messages SET is_edited=false,is_revoked=true WHERE account_id=$1 AND chat_id=$2 AND message_id=$3`, h.account, h.chat, preview)
	confirm(n, incoming(0, "OK", preview), true)
	preview = show(requestEvent, n.Preview)
	for _, edit := range []bool{true, false} {
		reply := incoming(0, "sí", preview)
		exec(`UPDATE messages m SET is_edited=$3,is_revoked=NOT $3 FROM mcp_event_outbox o
			WHERE o.account_id=$1 AND o.event_id=$2 AND m.account_id=o.account_id AND m.id=o.message_id`, h.account, reply, edit)
		confirm(n, reply, true)
	}
	show(requestEvent, n.Preview)
	yes := incoming(0, "sí")
	confirm(n, yes, false)
	confirm(n, yes, false)              // retry the same event
	confirm(n, incoming(0, "sí"), true) // a new event cannot replace that authorization
	delegated := dispatch(n)
	if len(delegated.Recipients) != 1 || delegated.Recipients[0].Name != "Bruno" || delegated.Recipients[0].Operation == "" {
		t.Fatal("delegated delivery mismatch")
	}
	var attributed bool
	if err := h.db.QueryRow(ctx, `SELECT body LIKE '%Ana%' AND chat_id=$3 FROM messages WHERE account_id=$1 AND send_operation_id=$2`, h.account, delegated.Recipients[0].Operation, h.outsiderChat).Scan(&attributed); err != nil || !attributed {
		t.Fatal("missing verified attribution", err)
	}

	// Two distinct requests with active previews need a WhatsApp quote, even
	// when the short answer immediately follows the second preview.
	earlier, eventA := request(0, false, false, "Revisar el horario.")
	quoteA := show(eventA, earlier.Preview)
	later, eventB := request(0, false, false, "Revisar la sala.")
	quoteB := show(eventB, later.Preview)
	ambiguous := incoming(0, "OK")
	confirm(earlier, ambiguous, true)
	confirm(later, ambiguous, true)
	chosen := incoming(0, "OK", quoteA)
	confirm(later, chosen, true)
	confirm(earlier, chosen, false)
	confirm(later, chosen, true)
	confirm(later, incoming(0, "bien", quoteB), false)

	// Only a previously displayed legacy preview can authorize a legacy command.
	legacy, oldEvent := request(0, false, false, reminder)
	show(oldEvent, "Aviso privado de Ana\nPara Bruno\nAl confirmar\n\n"+reminder+"\n\nResponde CONFIRMAR "+legacy.Code+" o CANCELAR "+legacy.Code+".")
	confirm(legacy, incoming(0, "CONFIRMAR "+legacy.Code), false)

	expired, expiredEvent := request(0, false, false, reminder)
	show(expiredEvent, expired.Preview)
	exec(`UPDATE mcp_notices SET created_at=created_at-interval '31 minutes',send_at=send_at-interval '31 minutes'
		WHERE account_id=$1 AND client_id=$2 AND id=$3`, h.account, client.ID, expired.ID)
	confirm(expired, incoming(0, "OK"), true)
	if call(noticeStatusTool, args{"notice_id": expired.ID}, false).Status != "expired" {
		t.Fatal("unconfirmed notice outlived its 30 minute window")
	}

	cancelled, cancelEvent := request(0, false, true, reminder)
	show(cancelEvent, cancelled.Preview)
	confirm(cancelled, incoming(0, "continúa"), false)
	call(sendNoticeTool, args{"notice_id": cancelled.ID}, true)
	pending := call(listNoticesTool, args{"event_id": incoming(1, "Consultar encargos")}, false)
	visible := false
	for _, n := range pending.Notices {
		if n.Body != "" {
			t.Fatal("private body exposed during cancellation")
		}
		if n.ID == cancelled.ID && n.Code == cancelled.Code {
			visible = true
		}
	}
	if !visible {
		t.Fatal("a different current member cannot find the pending notice")
	}
	call(cancelNoticeTool, args{"notice_id": cancelled.ID, "event_id": incoming(1, "CANCELAR OTRO")}, true)
	call(cancelNoticeTool, args{"notice_id": cancelled.ID, "event_id": incoming(1, "CANCELAR "+cancelled.Code)}, false)
	exec(`UPDATE mcp_notices SET send_at=clock_timestamp() WHERE account_id=$1 AND id=$2`, h.account, cancelled.ID)
	call(sendNoticeTool, args{"notice_id": cancelled.ID}, true)

	// A personal reminder is a one-use private request, independent of any
	// delegated preview. Dot keeps the schedule and only needs the notice ID.
	self := args{"purpose": "reminder", "self": true, "body": "Tomar agua", "idempotency_key": uuid.New(),
		"event_id": incoming(1, "Recuérdame tomar agua en cinco minutos"), "send_at": time.Now().Add(5 * time.Minute).UTC().Format(time.RFC3339)}
	exec(`UPDATE mcp_event_session_grants SET include_member_services=false WHERE account_id=$1 AND client_id=$2`, h.account, client.ID)
	call(prepareNoticeTool, self, true)
	exec(`UPDATE mcp_event_session_grants SET include_member_services=true WHERE account_id=$1 AND client_id=$2`, h.account, client.ID)
	if !call(noticeRecipientsTool, args{}, false).Self {
		t.Fatal("missing personal reminder capability")
	}
	personal := call(prepareNoticeTool, self, false)
	if !personal.Self || personal.Status != "ready" || personal.Hint != "" || personal.Preview != "" ||
		len(personal.Recipients) != 1 || personal.Recipients[0].ID != bruno || call(prepareNoticeTool, self, false).ID != personal.ID {
		t.Fatal("personal reminder was not bound to its requester")
	}
	self["idempotency_key"] = uuid.New()
	call(prepareNoticeTool, self, true) // a new key cannot replay the request
	call(sendNoticeTool, args{"notice_id": personal.ID}, true)
	for who := range 2 {
		notices := call(listNoticesTool, args{"event_id": incoming(who, "Mis recordatorios")}, false)
		found := false
		for _, item := range notices.Notices {
			found = found || item.ID == personal.ID
		}
		if found != (who == 1) {
			t.Fatal("personal reminder directory mixed up team members")
		}
	}
	call(cancelNoticeTool, args{"notice_id": personal.ID, "event_id": incoming(0, "CANCELAR "+personal.Code)}, true)
	exec(`UPDATE mcp_notices SET send_at=clock_timestamp() WHERE account_id=$1 AND id=$2`, h.account, personal.ID)
	delivered := dispatch(personal)
	if len(delivered.Recipients) != 1 || delivered.Recipients[0].Status != "provider_accepted" || delivered.Recipients[0].ID != bruno {
		t.Fatal("personal reminder not delivered to Bruno")
	}
	var correct bool
	if err := h.db.QueryRow(ctx, `SELECT chat_id=$3 AND body=$4 FROM messages WHERE account_id=$1 AND send_operation_id=$2`,
		h.account, delivered.Recipients[0].Operation, h.outsiderChat, "Dot · Recordatorio\n\nTomar agua").Scan(&correct); err != nil || !correct {
		t.Fatal("incorrect chat or attribution for the reminder", err)
	}
	self["event_id"] = incoming(0, "Recuérdame tomar agua en cinco minutos")
	another := call(prepareNoticeTool, self, false)
	call(cancelNoticeTool, args{"notice_id": another.ID, "event_id": incoming(0, "CANCELAR "+another.Code)}, false)
	if call(noticeStatusTool, args{"notice_id": another.ID}, false).Status != "cancelled" {
		t.Fatal("requester could not cancel the personal reminder")
	}

	// Dot retained only the notice ID. Reauthorizing after a membership
	// change must not add an unconfirmed person or revive a removed one.
	// Bruno can request and confirm his own team notices without Ana's approval.
	own, ownEvent := request(1, true, false, "Revisar la agenda.")
	show(ownEvent, own.Preview)
	confirm(own, incoming(0, "OK"), true)
	confirm(own, incoming(1, "bien continúa"), false)
	team, teamEvent := request(1, true, true, reminder)
	show(teamEvent, team.Preview)
	confirm(team, incoming(1, "listo"), false)
	call(sendNoticeTool, args{"notice_id": team.ID}, true)
	if len(team.Recipients) != 3 {
		t.Fatal("team must include the requester")
	}
	next := []domain.MCPNoticeMember{members[0], members[1], {Name: "Diego", Phone: "+12025550104"}}
	if err := repos.MCP.ChangeMessagingClient(ctx, h.account, h.user, client.ID, "", "", nil, settings(next)); err != nil {
		t.Fatal(err)
	}
	call(noticeRecipientsTool, args{}, true)
	token = noticeTestSession(t, ctx, h, client.ID, true)
	// Advance only the test's synthetic authorization to its due time.
	exec(`UPDATE mcp_notices SET send_at=clock_timestamp() WHERE account_id=$1 AND id=$2`, h.account, team.ID)
	batch := dispatch(team)
	if len(batch.Recipients) != 3 {
		t.Fatal("confirmed team changed size")
	}
	for _, recipient := range batch.Recipients {
		switch recipient.Name {
		case "Ana", "Bruno":
			if recipient.Status != "provider_accepted" {
				t.Error("missing team delivery", recipient.Status)
			}
		case "Celia":
			if recipient.Status != "blocked" || recipient.Operation != "" {
				t.Error("removed recipient was not blocked")
			}
		default:
			t.Fatal("new member silently added")
		}
	}
	uncertain = true
	proactive["idempotency_key"], proactive["recipient_id"] = uuid.New(), bruno
	unknown := call(prepareNoticeTool, proactive, false)
	var uncertainID string
	for range 2 {
		status := dispatch(unknown)
		if len(status.Recipients) != 1 || status.Recipients[0].Status != "unknown" || status.Recipients[0].Operation == "" {
			t.Fatal("uncertain result should not be retried automatically")
		}
		if uncertainID != "" && uncertainID != status.Recipients[0].Operation {
			t.Fatal("new operation after uncertain result")
		}
		uncertainID = status.Recipients[0].Operation
	}

	// Even an administrator with the same line and same team must not
	// obtain a receipt or a send through a different connection.
	other, err := repos.MCP.CreateMessagingClient(ctx, h.account, h.user, "Otro Dot", "https://chatgpt.com/connector/oauth/notice-"+uuid.NewString(),
		&repository.MCPSenderSelection{DeviceID: h.device, EpochID: h.epoch}, settings(next))
	if err != nil {
		t.Fatal(err)
	}
	token = noticeTestSession(t, ctx, h, other.ID, true)
	call(noticeStatusTool, args{"notice_id": team.ID}, true)
	call(sendNoticeTool, args{"notice_id": team.ID}, true)
	call(prepareNoticeTool, proactive, true)
}
