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
	Code    string
	Preview string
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
	incoming := func(idx int, body string) string {
		t.Helper()
		chat := []uuid.UUID{h.chat, h.outsiderChat}[idx]
		from := strings.TrimPrefix(members[idx].Phone, "+") + "@s.whatsapp.net"
		kind, status := "text", "received"
		m := &domain.Message{AccountID: h.account, DeviceID: &h.device, ChatID: chat, MessageID: uuid.NewString(), FromJID: &from,
			Body: &body, MessageType: &kind, Status: &status, Timestamp: time.Now()}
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
			msg, p.Account, chat, h.device, msg.String(), body, op, p.User.String())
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
	ids := map[string]string{}
	for _, m := range call(noticeRecipientsTool, args{}, false).Recipients {
		ids[m.Name] = m.ID
	}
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

	prepare := func(team, future bool) noticeTestReceipt {
		t.Helper()
		event := incoming(0, "Recordatorio")
		in := args{"purpose": "reminder", "event_id": event, "body": "La reunión es a las cinco.", "idempotency_key": uuid.New()}
		if team {
			in["team"] = true
		} else {
			in["recipient_id"] = bruno
		}
		if future {
			in["send_at"] = time.Now().Add(30 * time.Minute).UTC().Format(time.RFC3339)
		}
		n := call(prepareNoticeTool, in, false)
		if n.ID == "" || len(n.Code) != 8 || !strings.Contains(n.Preview, n.Code) || !strings.Contains(n.Preview, "Bruno") {
			t.Fatal("missing private preview")
		}
		call(sendNoticeTool, args{"notice_id": n.ID}, true)
		confirm := func(who int, denied bool) {
			t.Helper()
			call(confirmNoticeTool, args{"notice_id": n.ID, "event_id": incoming(who, "CONFIRMAR "+n.Code)}, denied)
		}
		confirm(0, true)
		call("send_chat_message", args{"event_id": event, "body": n.Preview, "idempotency_key": uuid.New()}, false)
		confirm(1, true)
		if !team && !future {
			// Even a matching body and code cannot authorize a modified or
			// withdrawn preview. A fresh copy must reach the requester.
			exec(`UPDATE messages SET is_edited=true WHERE account_id=$1 AND chat_id=$2 AND body=$3`, h.account, h.chat, n.Preview)
			confirm(0, true)
			exec(`UPDATE messages SET is_edited=false,is_revoked=true WHERE account_id=$1 AND chat_id=$2 AND body=$3`, h.account, h.chat, n.Preview)
			confirm(0, true)
			call("send_chat_message", args{"event_id": event, "body": n.Preview, "idempotency_key": uuid.New()}, false)
		}
		confirm(0, false)
		if future {
			call(sendNoticeTool, args{"notice_id": n.ID}, true)
		}
		return n
	}
	delegated := dispatch(prepare(false, false))
	if len(delegated.Recipients) != 1 || delegated.Recipients[0].Name != "Bruno" || delegated.Recipients[0].Operation == "" {
		t.Fatal("delegated delivery mismatch")
	}
	var attributed bool
	if err := h.db.QueryRow(ctx, `SELECT body LIKE '%Ana%' AND chat_id=$3 FROM messages WHERE account_id=$1 AND send_operation_id=$2`, h.account, delegated.Recipients[0].Operation, h.outsiderChat).Scan(&attributed); err != nil || !attributed {
		t.Fatal("missing verified attribution", err)
	}

	cancelled := prepare(false, true)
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

	// Dot retained only the notice ID. Reauthorizing after a membership
	// change must not add an unconfirmed person or revive a removed one.
	team := prepare(true, true)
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
