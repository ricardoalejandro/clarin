package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/repository"
)

// Called only with authenticated synthetic OAuth grants and a fresh disposable
// database from TestMessagingOAuthLifecycle. Open a real loopback HTTP listener
// so the assertions cover the SDK wire format, middleware and repository together.
func assertMessagingHTTPTools(t *testing.T, s *MCPServer, db *pgxpool.Pool, a, other uuid.UUID, write, read, foreign string, dev uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	insert := func(q string, v ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, v...); err != nil {
			t.Fatal(err)
		}
	}
	devOther, otherOwner := uuid.New(), uuid.New()
	insert(`INSERT INTO devices(id,account_id,name,status) VALUES($1,$2,'Synthetic B','connected')`, devOther, other)
	insert(`INSERT INTO whatsapp_conversation_owners(id,account_id,own_lid) VALUES($1,$2,'http-synthetic-owner@lid')`, otherOwner, other)
	insert(`INSERT INTO whatsapp_device_owner_epochs(account_id,device_id,owner_id,session_fingerprint) VALUES($1,$2,$3,'http-synthetic-session')`, other, devOther, otherOwner)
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
	rpc := func(bearer, method string, params any) *http.Response {
		t.Helper()
		payload, e := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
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
		req.Header.Set("MCP-Protocol-Version", "2025-06-18")
		resp, e := httpServer.Client().Do(req)
		if e != nil {
			t.Fatal(e)
		}
		return resp
	}
	catalog := rpc(read, "tools/list", map[string]any{})
	var listed struct {
		Result struct{ Tools []struct{ Name string } }
	}
	if err := json.NewDecoder(catalog.Body).Decode(&listed); err != nil {
		catalog.Body.Close()
		t.Fatal(err)
	}
	catalog.Body.Close()
	if catalog.StatusCode != 200 || len(listed.Result.Tools) != 5 || !slices.ContainsFunc(listed.Result.Tools, func(tool struct{ Name string }) bool { return tool.Name == chatTimeToolName }) {
		t.Fatal("read grant could not discover the read-only catalog over HTTP")
	}
	call := func(bearer, name string, args map[string]any, denied bool) map[string]json.RawMessage {
		t.Helper()
		resp := rpc(bearer, "tools/call", map[string]any{"name": name, "arguments": args})
		defer resp.Body.Close()
		var msg struct {
			Error  json.RawMessage `json:"error"`
			Result *struct {
				IsError           bool                          `json:"isError"`
				Content           []struct{ Type, Text string } `json:"content"`
				StructuredContent map[string]json.RawMessage    `json:"structuredContent"`
			} `json:"result"`
		}
		if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&msg) != nil {
			t.Fatalf("%s unexpected response (HTTP %d)", name, resp.StatusCode)
		}
		if denied && bearer == read && (name == "send_chat_message" || name == "get_chat_message_status") {
			var rpcError struct{ Code int }
			if msg.Result != nil || json.Unmarshal(msg.Error, &rpcError) != nil || rpcError.Code != -32602 {
				t.Fatal("filtered tool must be inaccessible to this client")
			}
			return nil
		}
		if len(msg.Error) > 0 || msg.Result == nil || msg.Result.IsError != denied {
			t.Fatalf("%s denied=%t, unexpected MCP result (HTTP %d)", name, denied, resp.StatusCode)
		}
		if denied {
			return nil
		}
		var data map[string]json.RawMessage
		if len(msg.Result.Content) != 1 || msg.Result.Content[0].Type != "text" || json.Unmarshal([]byte(msg.Result.Content[0].Text), &data) != nil {
			t.Fatalf("%s returned invalid content", name)
		}
		if name == chatTimeToolName && !reflect.DeepEqual(data, msg.Result.StructuredContent) {
			t.Fatal("structuredContent must match the backwards-compatible JSON text")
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
	// Compare an entire conversation to a fixed 24-hour interval over HTTP.
	{
		const since = "2010-03-05T10:00:00-05:00"
		const until = "2010-03-06T10:00:00-05:00"
		const term = "http-window-fixture"
		for _, m := range []struct {
			account, chat uuid.UUID
			at, label     string
		}{
			{a, direct.ID, "2010-03-05T14:59:59.999999Z", "older"},
			{a, direct.ID, since, "first"},
			{a, direct.ID, since, "second"},
			{a, direct.ID, "2010-03-06T14:59:59.999999Z", "last"},
			{a, direct.ID, until, "next-day"},
			{a, group.ID, since, "group"},
			{other, otherChat.ID, since, "foreign"},
		} {
			id := uuid.New()
			insert(`INSERT INTO messages(id,account_id,chat_id,message_id,from_jid,body,is_from_me,timestamp)
				VALUES($1,$2,$3,$4,'fixture@lid',$5,false,$6::text::timestamptz)`, id, m.account, m.chat, id.String(), term+" "+m.label, m.at)
		}
		args := map[string]any{"chat_id": direct.ID, "since": since, "until": until, "limit": 2}
		first := call(read, "get_chat_history", args, false)
		page := rows(first, "messages")
		cursor := text(first, "next_cursor")
		if len(page) != 2 || page[0].Body != term+" last" || cursor == "" {
			t.Fatal("unexpected first page of the 24-hour window")
		}
		args["cursor"] = cursor
		second := call(read, "get_chat_history", args, false)
		tail := rows(second, "messages")
		if len(tail) != 1 || text(second, "next_cursor") != "" || tail[0].ID == page[1].ID {
			t.Fatal("unexpected final page of the 24-hour window")
		}
		tied := []string{page[1].Body, tail[0].Body}
		slices.Sort(tied)
		if !slices.Equal(tied, []string{term + " first", term + " second"}) {
			t.Fatal("messages sharing the inclusive lower bound must appear exactly once")
		}
		args["since"] = "2010-03-05T15:00:01Z"
		call(read, "get_chat_history", args, true)
		full := rows(call(read, "get_chat_history", map[string]any{"chat_id": direct.ID}, false), "messages")
		if len(full) != 6 {
			t.Fatalf("full direct history returned %d messages, want 6", len(full))
		}
		groupHistory := rows(call(read, "get_chat_history", map[string]any{"chat_id": group.ID, "since": since, "until": until}, false), "messages")
		if len(groupHistory) != 1 || groupHistory[0].Body != term+" group" {
			t.Fatal("group history did not respect the selected window")
		}
		for _, tc := range []struct {
			args map[string]any
			want int
		}{
			{map[string]any{"query": term, "since": since, "until": until}, 4},
			{map[string]any{"query": term, "chat_id": direct.ID, "since": until}, 1},
			{map[string]any{"query": term, "chat_id": direct.ID, "until": since}, 1},
			{map[string]any{"query": term, "chat_id": direct.ID, "since": "2010-03-06T15:00:01Z"}, 0},
		} {
			matches := rows(call(read, "search_chat_messages", tc.args, false), "messages")
			if len(matches) != tc.want {
				t.Fatalf("time-filtered search returned %d messages, want %d", len(matches), tc.want)
			}
		}
		call(foreign, "get_chat_history", map[string]any{"chat_id": direct.ID, "since": since, "until": until}, true)
	}
	// A relative window uses the server clock and survives pagination with the same arguments.
	for _, hoursAgo := range []int{1, 2, 25} {
		id := uuid.New()
		insert(`INSERT INTO messages(id,account_id,chat_id,message_id,from_jid,body,is_from_me,timestamp)
			VALUES($1,$2,$3,$4,'fixture@lid','relative-window-fixture',false,now()-($5::int * interval '1 hour'))`,
			id, a, group.ID, id.String(), hoursAgo)
	}
	recent := map[string]any{"chat_id": group.ID, "query": "relative-window-fixture", "last_hours": 24, "limit": 1}
	recentFirst := call(read, "search_chat_messages", recent, false)
	recentRows := rows(recentFirst, "messages")
	recentCursor := text(recentFirst, "next_cursor")
	if len(recentRows) != 1 || recentCursor == "" {
		t.Fatal("missing first page for last_hours")
	}
	recent["cursor"] = recentCursor
	recentSecond := call(read, "search_chat_messages", recent, false)
	lastRow := rows(recentSecond, "messages")
	if len(lastRow) != 1 || lastRow[0].ID == recentRows[0].ID || text(recentSecond, "next_cursor") != "" {
		t.Fatal("relative search must stop after the two recent matches")
	}
	recent["last_hours"] = 23
	call(read, "search_chat_messages", recent, true)
	recentHistory := rows(call(read, "get_chat_history", map[string]any{"chat_id": group.ID, "last_hours": 24}, false), "messages")
	if len(recentHistory) != 3 {
		t.Fatalf("last_hours group history returned %d messages, want 3", len(recentHistory))
	}
	// Exercise the wire contract with the same durable admission and result store
	// as production. Only the WhatsApp delivery is simulated on loopback.
	originalSend := s.SendChat
	defer func() { s.SendChat = originalSend }()
	providerCalls := 0
	s.SendChat = func(ctx context.Context, actor repository.MCPChatActor, chat, key uuid.UUID, body string, groups bool, replies ...uuid.UUID) (*repository.MCPSendResult, error) {
		if prior, err := s.repos.MCPFindSend(ctx, actor, chat, key, body, replies...); err != nil || prior != nil {
			return prior, err
		}
		target, err := s.repos.MCPResolveSendTarget(ctx, actor, chat, groups)
		if err != nil {
			return nil, err
		}
		op, msg := uuid.New(), uuid.New()
		if prior, err := s.repos.MCPAdmitSend(ctx, actor, target, op, chat, key, body, groups, replies...); err != nil || prior != nil {
			return prior, err
		}
		providerCalls++
		insert(`INSERT INTO messages(id,account_id,chat_id,message_id,from_jid,body,is_from_me,timestamp,send_operation_id,sender)
			VALUES($1,$2,$3,$4,'fixture@lid',$5,true,now(),$6,jsonb_build_object('origin','mcp','user_id',$7::text))`,
			msg, actor.Account, chat, msg.String(), body, op, actor.User.String())
		return s.repos.MCPFinishSend(ctx, actor, op, &msg)
	}
	send := func(id uuid.UUID) map[string]any {
		return map[string]any{"chat_id": id, "body": "Mensaje de prueba", "idempotency_key": uuid.New()}
	}
	args := send(direct.ID)
	delivered := call(write, "send_chat_message", args, false)
	id, err := uuid.Parse(text(delivered, "operation_id"))
	if err != nil || text(delivered, "state") != "sent" || delivered["message_id"] == nil || delivered["approval_url"] != nil {
		t.Fatal("expected immediate delivery with an operation ID")
	}
	replay := call(write, "send_chat_message", args, false)
	if text(replay, "operation_id") != id.String() || providerCalls != 1 {
		t.Fatal("repeated request caused another delivery")
	}
	args["body"] = "Otro texto"
	call(write, "send_chat_message", args, true)
	statusArgs := map[string]any{"operation_id": id}
	status := call(write, "get_chat_message_status", statusArgs, false)
	if text(status, "chat_id") != direct.ID.String() || text(status, "state") != "sent" {
		t.Fatal("unexpected delivery status")
	}
	call(read, "send_chat_message", send(direct.ID), true)
	call(read, "get_chat_message_status", statusArgs, true)
	call(foreign, "get_chat_history", map[string]any{"chat_id": direct.ID}, true)
	call(foreign, "send_chat_message", send(direct.ID), true)
	call(write, "send_chat_message", send(otherChat.ID), true)
	call(foreign, "get_chat_message_status", statusArgs, true)
	if providerCalls != 1 {
		t.Fatal("unauthorized request reached the WhatsApp provider")
	}
	// Exercise a real read-only grant, with two fresh messages from the selected device.
	var firstInstant time.Time
	if err := db.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&firstInstant); err != nil {
		t.Fatal(err)
	}
	for _, own := range []bool{false, true} {
		id := uuid.New()
		insert(`INSERT INTO messages(id,account_id,chat_id,device_id,message_id,from_jid,body,is_from_me,timestamp)
			VALUES($1,$2,$3,$4,$5,'fixture@lid','Synthetic time query',$6,clock_timestamp())`,
			id, a, direct.ID, dev, id.String(), own)
	}
	first := call(read, chatTimeToolName, map[string]any{"from": firstInstant.Format(time.RFC3339Nano), "page_size": 1, "chat_ids": []uuid.UUID{direct.ID}}, false)
	if string(first["total_pages"]) != "2" || string(first["total_messages"]) != "2" || string(first["page"]) != "1" {
		t.Fatal("expected two numbered pages from selected chat")
	}
	next := map[string]any{"query_id": text(first, "query_id"), "page": 2}
	second := call(read, chatTimeToolName, next, false)
	if string(second["page"]) != "2" || text(first, "to") != text(second, "to") || len(rows(second, "messages")) != 1 || rows(first, "messages")[0].ID == rows(second, "messages")[0].ID {
		t.Fatal("numbered continuation mixed pages or query bounds")
	}
	call(foreign, chatTimeToolName, next, true)
	call(write, chatTimeToolName, next, true) // Same account/client, different OAuth session.
}
