package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

// Use the real token middleware, incoming event filters, SQL admission, and
// receipt lookup. Only the final provider call is simulated.
func TestSharedDotReplyHTTP(t *testing.T) {
	if os.Getenv("MCP_TEST_DATABASE_URL") == "" {
		t.Skip("requires MCP_TEST_DATABASE_URL pointing to disposable PostgreSQL")
	}
	for _, tc := range []struct {
		name   string
		phones []string
		groups bool
	}{
		{"private", []string{"+12025550101", "+12025550102"}, false},
		{"mentions", []string{"+12025550101"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) { exerciseSharedDotReplies(t, tc.phones, tc.groups) })
	}
}

func exerciseSharedDotReplies(t *testing.T, phones []string, groups bool) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	h := newDotCompatibilityHarness(t, ctx, "https://qa.example.invalid", "synthetic-shared-reply-test")
	repos := h.server.repos
	yes := true
	client, err := repos.MCP.CreateMessagingClient(ctx, h.account, h.user, "Dot QA", "https://chatgpt.com/connector/oauth/reply-"+uuid.NewString(),
		&repository.MCPSenderSelection{DeviceID: h.device, EpochID: h.epoch},
		repository.MCPClientSettings{SendOnly: &yes, EventsEnabled: &yes, EventsGroupMentions: &groups, EventsAuthorizedPhones: &phones})
	if err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := h.db.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	actor := repository.MCPChatActor{Account: h.account, User: h.user, Client: client.ID, Session: uuid.New()}
	token, sub := "clarin_mcp_at_"+uuid.NewString(), "sub-"+uuid.NewString()
	exec(`INSERT INTO mcp_sessions(id,client_id,user_id,session_key_hash,scope,expires_at) VALUES($1::uuid,$2,$3,$1::uuid::text,'mcp:send',NOW()+INTERVAL '1 hour')`, actor.Session, client.ID, h.user)
	exec(`INSERT INTO mcp_event_session_grants(session_id,account_id,client_id,user_id,events_revision,device_id,epoch_id)
	 SELECT $1,account_id,id,$2,events_revision,sender_device_id,sender_epoch_id FROM mcp_clients WHERE id=$3`, actor.Session, h.user, client.ID)
	exec(`INSERT INTO mcp_oauth_tokens(token_hash,client_id,session_id,resource,scope,expires_at) VALUES($1,$2,$3,$4,'mcp:send',NOW()+INTERVAL '1 hour')`, hashKey(token), client.ID, actor.Session, mcpResourceURI)
	exec(`INSERT INTO mcp_event_subscriptions(id,account_id,client_id,user_id,session_id,events_revision,event_name,callback_url,secret_ciphertext,expires_at)
	 VALUES($1,$2,$3,$4,$5,$6,'whatsapp.assistant.message.received','https://receiver.example.invalid/dot','unused',NOW()+INTERVAL '1 hour')`, sub, h.account, client.ID, h.user, actor.Session, client.EventsRevision)
	companion := repository.WithCompanionSession(ctx, h.epoch.String())
	first, second := h.chat, h.outsiderChat
	const author = "12025550101@s.whatsapp.net"
	secondAuthor := "12025550102@s.whatsapp.net"
	if groups {
		group, err := repos.Chat.GetOrCreateGroup(companion, h.account, h.device, "1002@g.us", "Synthetic group")
		if err != nil {
			t.Fatal(err)
		}
		second, secondAuthor = group.ID, author
		exec(`INSERT INTO chat_groups(account_id,chat_id,subject,membership_status) VALUES($1,$2,'Synthetic group','member')
		 ON CONFLICT(account_id,chat_id) DO UPDATE SET membership_status='member'`, h.account, second)
	}
	incoming := func(chat uuid.UUID, from string) (uuid.UUID, string) {
		t.Helper()
		body, kind, status := "synthetic", "text", "received"
		m := &domain.Message{AccountID: h.account, DeviceID: &h.device, ChatID: chat, MessageID: uuid.NewString(), FromJID: &from,
			Body: &body, MessageType: &kind, Status: &status, Timestamp: time.Now()}
		if groups && chat == second {
			m.Mentions = []domain.MessageMention{{JID: "12025550100@s.whatsapp.net"}}
		}
		if err := repos.Message.Create(repository.WithMCPEventIncoming(companion), m); err != nil {
			t.Fatal(err)
		}
		var id string
		if err := h.db.QueryRow(ctx, `UPDATE mcp_event_outbox SET status='delivered' WHERE account_id=$1 AND message_id=$2 RETURNING event_id`, h.account, m.ID).Scan(&id); err != nil {
			t.Fatal("missing incoming event", err)
		}
		return m.ID, id
	}
	m1, e1 := incoming(first, author)
	m2, e2 := incoming(second, secondAuthor)
	if _, err := repos.MCPResolveSendTarget(ctx, actor, first, true); err == nil {
		t.Fatal("unbound chat authorized")
	}
	if _, err := repos.MCPPhoneLine(ctx, actor); err == nil {
		t.Fatal("unbound phone authorized")
	}
	foreign := actor
	foreign.Session = uuid.New()
	if _, _, _, err := repos.BindMCPEventReply(ctx, foreign, e1, true); err == nil {
		t.Fatal("foreign session used event")
	}
	bound, _, _, err := repos.BindMCPEventReply(ctx, actor, e1, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repos.MCPResolveSendTarget(bound, actor, second, true); err == nil {
		t.Fatal("event switched chats")
	}

	var sent []uuid.UUID
	var beforeAdmission func()
	h.server.SendChat = func(ctx context.Context, p repository.MCPChatActor, chat, key uuid.UUID, body string, enabled bool, replies ...uuid.UUID) (*repository.MCPSendResult, error) {
		if prior, err := repos.MCPFindSend(ctx, p, chat, key, body, replies...); err != nil || prior != nil {
			return prior, err
		}
		target, err := repos.MCPResolveSendTarget(ctx, p, chat, enabled)
		if err != nil {
			return nil, err
		}
		if groups && chat == second {
			if !enabled || target.JID != "1002@g.us" || len(replies) != 1 || replies[0] != m2 {
				t.Fatal("missing original group or automatic quote")
			}
			q, err := repos.MCPSendQuote(ctx, h.account, chat, m2)
			if err != nil || q.SenderJID != author || q.FromMe || q.ProviderID == "" {
				t.Fatal("group quote lost sender or provider identity", err)
			}
		}
		if beforeAdmission != nil {
			beforeAdmission()
			beforeAdmission = nil
		}
		op, msg := uuid.New(), uuid.New()
		if prior, err := repos.MCPAdmitSend(ctx, p, target, op, chat, key, body, enabled, replies...); err != nil || prior != nil {
			return prior, err
		}
		sent = append(sent, chat)
		exec(`INSERT INTO messages(id,account_id,chat_id,message_id,from_jid,body,is_from_me,timestamp,send_operation_id,sender)
		    VALUES($1,$2,$3,$4,'fixture@lid',$5,true,now(),$6,jsonb_build_object('origin','mcp','user_id',$7::text))`,
			msg, p.Account, chat, msg.String(), body, op, p.User.String())
		return repos.MCPFinishSend(ctx, p, op, &msg)
	}
	call := func(name string, args map[string]any, denied bool) repository.MCPSendResult {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		req := httptest.NewRequest(http.MethodPost, mcpPublicBaseURL+"/mcp", bytes.NewReader(body)).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("MCP-Protocol-Version", "2025-06-18")
		res := httptest.NewRecorder()
		h.server.routes().ServeHTTP(res, req)
		var rpc struct {
			Error  *mcpEventRPCError
			Result *struct {
				IsError bool
				Content []struct{ Text string }
			}
		}
		if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &rpc) != nil || (rpc.Error == nil && rpc.Result == nil) || (rpc.Error != nil || rpc.Result.IsError) != denied {
			t.Fatalf("%s denied=%t, unexpected HTTP %d or MCP response", name, denied, res.Code)
		}
		var result repository.MCPSendResult
		if !denied && (len(rpc.Result.Content) != 1 || json.Unmarshal([]byte(rpc.Result.Content[0].Text), &result) != nil || result.State != "sent") {
			t.Fatal("invalid receipt")
		}
		return result
	}
	const send, status = "send_chat_message", "get_chat_message_status"
	args := func(event string) map[string]any {
		return map[string]any{"event_id": event, "body": "respuesta", "idempotency_key": uuid.New()}
	}
	call("get_chat_history", map[string]any{"chat_id": first}, true)
	call(send, map[string]any{"chat_id": first, "body": "respuesta", "idempotency_key": uuid.New()}, true)
	call(send, map[string]any{"recipient_phone": phones[0], "body": "respuesta", "idempotency_key": uuid.New()}, true)
	call(send, args("evt_"+uuid.NewString()), true)
	if groups {
		call(send, args(e2), true)
		h.server.GroupsEnabledForAccount = func(account uuid.UUID) bool { return account == h.account }
	}
	bad := args(e2)
	bad["reply_to_message_id"] = m1
	call(send, bad, true)
	a, b := args(e1), args(e2)
	if !groups {
		b["reply_to_message_id"] = m2
	}
	one := call(send, a, false)
	two := call(send, b, false)
	if one.ChatID != first || two.ChatID != second || call(send, a, false).OperationID != one.OperationID {
		t.Fatal("wrong recipient or duplicate delivery")
	}
	if groups {
		// Explicit and automatic quotes describe the same intent.
		b["reply_to_message_id"] = m2
		if call(send, b, false).OperationID != two.OperationID {
			t.Fatal("retry changed the automatic group quote")
		}
	}
	// Equal destination, body and key cannot transfer the receipt to another event.
	_, sameChat := incoming(first, author)
	a["event_id"] = sameChat
	call(send, a, true)
	call(status, map[string]any{"operation_id": one.OperationID, "event_id": sameChat}, true)
	call(status, map[string]any{"operation_id": one.OperationID}, true)
	call(status, map[string]any{"operation_id": one.OperationID, "event_id": e2}, true)
	call(status, map[string]any{"operation_id": one.OperationID, "event_id": e1}, false)

	// Revoke in the window between preparing a reply and admitting it.
	beforeAdmission = func() { exec(`UPDATE messages SET is_revoked=true WHERE id=$1`, m2) }
	call(send, args(e2), true)
	call(status, map[string]any{"operation_id": two.OperationID, "event_id": e2}, true)
	if beforeAdmission != nil || !slices.Equal(sent, []uuid.UUID{first, second}) {
		t.Fatal("unauthorized or duplicate admission")
	}
}
