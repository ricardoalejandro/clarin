package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Called only with authenticated synthetic OAuth grants and a fresh disposable
// database from TestMessagingOAuthLifecycle. Open a real loopback HTTP listener
// so the assertions cover the SDK wire format, middleware and repository together.
func assertMessagingHTTPTools(t *testing.T, s *MCPServer, db *pgxpool.Pool, a, other uuid.UUID, write, read, foreign string) {
	t.Helper()
	ctx := context.Background()
	insert := func(q string, v ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, v...); err != nil {
			t.Fatal(err)
		}
	}
	dev, devOther := uuid.New(), uuid.New()
	insert(`INSERT INTO devices(id,account_id,name,status) VALUES($1,$2,'Synthetic A','connected'),($3,$4,'Synthetic B','connected')`, dev, a, devOther, other)
	for _, principal := range []struct{ account, device uuid.UUID }{{a, dev}, {other, devOther}} {
		owner := uuid.New()
		insert(`INSERT INTO whatsapp_conversation_owners(id,account_id,own_lid) VALUES($1,$2,'http-synthetic-owner@lid')`, owner, principal.account)
		insert(`INSERT INTO whatsapp_device_owner_epochs(account_id,device_id,owner_id,session_fingerprint) VALUES($1,$2,$3,'http-synthetic-session')`, principal.account, principal.device, owner)
	}
	direct, err := s.repos.Chat.GetOrCreate(ctx, a, dev, "1001@s.whatsapp.net", "HTTP direct")
	if err != nil {
		t.Fatal(err)
	}
	group, err := s.repos.Chat.GetOrCreateGroup(ctx, a, dev, "1002@g.us", "HTTP group")
	if err != nil {
		t.Fatal(err)
	}
	otherChat, err := s.repos.Chat.GetOrCreate(ctx, other, devOther, "1003@s.whatsapp.net", "HTTP foreign")
	if err != nil {
		t.Fatal(err)
	}
	ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	for i, seed := range []struct {
		account, chat uuid.UUID
		body          string
	}{
		{a, direct.ID, "HTTP-fixture direct"}, {a, group.ID, "HTTP-fixture group"}, {other, otherChat.ID, "HTTP-fixture foreign"},
	} {
		insert(`INSERT INTO messages(id,account_id,chat_id,message_id,from_jid,body,is_from_me,timestamp) VALUES($1,$2,$3,$4,'fixture@lid',$5,false,NOW())`, ids[i], seed.account, seed.chat, ids[i].String(), seed.body)
	}
	original := s.GroupsEnabledForAccount
	s.GroupsEnabledForAccount = func(id uuid.UUID) bool { return id == a }
	defer func() { s.GroupsEnabledForAccount = original }()
	httpServer := httptest.NewServer(s.routes())
	defer httpServer.Close()
	call := func(bearer, name string, args map[string]any, denied bool) map[string]json.RawMessage {
		t.Helper()
		payload, e := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		if e != nil {
			t.Fatal(e)
		}
		req, e := http.NewRequest(http.MethodPost, httpServer.URL+"/mcp", bytes.NewReader(payload))
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Authorization", "Bearer "+bearer)
		resp, e := httpServer.Client().Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		var msg struct {
			Error  json.RawMessage `json:"error"`
			Result *struct {
				IsError bool                          `json:"isError"`
				Content []struct{ Type, Text string } `json:"content"`
			} `json:"result"`
		}
		if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&msg) != nil || len(msg.Error) > 0 || msg.Result == nil || msg.Result.IsError != denied {
			t.Fatalf("%s denied=%t, unexpected MCP result (HTTP %d)", name, denied, resp.StatusCode)
		}
		if denied {
			return nil
		}
		var data map[string]json.RawMessage
		if len(msg.Result.Content) != 1 || msg.Result.Content[0].Type != "text" || json.Unmarshal([]byte(msg.Result.Content[0].Text), &data) != nil {
			t.Fatalf("%s returned invalid content", name)
		}
		return data
	}
	rows := func(d map[string]json.RawMessage, field string) []struct{ ID, Kind, Body string } {
		t.Helper()
		var a []struct{ ID, Kind, Body string }
		if err := json.Unmarshal(d[field], &a); err != nil {
			t.Fatal(err)
		}
		return a
	}
	text := func(d map[string]json.RawMessage, field string) string {
		t.Helper()
		var str string
		if e := json.Unmarshal(d[field], &str); e != nil {
			t.Fatal(e)
		}
		return str
	}
	chats := rows(call(read, "list_chats", map[string]any{}, false), "chats")
	seen := map[string]string{}
	for _, c := range chats {
		seen[c.ID] = c.Kind
	}
	if len(chats) != 2 || seen[direct.ID.String()] != "direct" || seen[group.ID.String()] != "group" {
		t.Fatal("list_chats did not isolate the expected direct and group chats")
	}
	for i, ch := range []uuid.UUID{direct.ID, group.ID} {
		history := rows(call(read, "get_chat_history", map[string]any{"chat_id": ch}, false), "messages")
		if len(history) != 1 || history[0].ID != ids[i].String() {
			t.Fatal("history returned a different message")
		}
	}
	results := rows(call(read, "search_chat_messages", map[string]any{"query": "HTTP-fixture"}, false), "messages")
	found := map[string]string{}
	for _, m := range results {
		found[m.ID] = m.Body
	}
	if len(results) != 2 || found[ids[0].String()] != "HTTP-fixture direct" || found[ids[1].String()] != "HTTP-fixture group" {
		t.Fatal("search leaked or omitted a chat")
	}
	prepare := func(id uuid.UUID) map[string]any {
		return map[string]any{"chat_id": id, "body": "HTTP synthetic draft", "idempotency_key": uuid.New()}
	}
	args := prepare(direct.ID)
	p := call(write, "prepare_chat_message", args, false)
	id, err := uuid.Parse(text(p, "approval_id"))
	if err != nil {
		t.Fatal(err)
	}
	if text(p, "state") != "pending" || text(p, "approval_url") != mcpPublicBaseURL+"/dashboard/mcp/approvals/"+id.String() {
		t.Fatal("approval reference or state incorrect")
	}
	replay := call(write, "prepare_chat_message", args, false)
	if text(replay, "approval_id") != id.String() {
		t.Fatal("repeated write created another approval")
	}
	statusArgs := map[string]any{"approval_id": id}
	status := call(write, "get_chat_message_status", statusArgs, false)
	if text(status, "chat_id") != direct.ID.String() || text(status, "state") != "pending" {
		t.Fatal("status did not return the pending draft")
	}
	call(read, "prepare_chat_message", prepare(direct.ID), true)
	call(read, "get_chat_message_status", statusArgs, true)
	call(foreign, "get_chat_history", map[string]any{"chat_id": direct.ID}, true)
	call(foreign, "prepare_chat_message", prepare(direct.ID), true)
	call(write, "prepare_chat_message", prepare(otherChat.ID), true)
	call(foreign, "get_chat_message_status", statusArgs, true)
	var drafts, outgoing int
	if e := db.QueryRow(ctx, `SELECT (SELECT count(*) FROM mcp_chat_approvals WHERE account_id=ANY($1)),(SELECT count(*) FROM messages WHERE account_id=ANY($1) AND is_from_me)`, []uuid.UUID{a, other}).Scan(&drafts, &outgoing); e != nil {
		t.Fatal(e)
	}
	if drafts != 1 || outgoing != 0 {
		t.Fatalf("expected one pending approval and no outbound messages; got %d and %d", drafts, outgoing)
	}
}
