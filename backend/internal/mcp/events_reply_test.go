package mcp

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/google/uuid"
)

func TestSharedDotReplyCatalogIsScopedToPrincipal(t *testing.T) {
	s := New(nil, nil, "", "test")
	type schema struct {
		Required   []string
		Properties map[string]json.RawMessage
	}
	catalog := func(multi bool) map[string]schema {
		t.Helper()
		// Even a stale read scope must not expose chats on the shared profile.
		p := &MCPPrincipal{ClientID: uuid.New(), GrantedScopes: []string{"mcp:send", "mcp:read"}, EventRepliesOnly: multi}
		ctx := context.WithValue(context.Background(), ctxKeyPrincipal, p)
		r := s.mcpServer.HandleMessage(ctx, json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		var out struct {
			Result struct {
				Tools []struct {
					Name        string
					InputSchema schema
				}
			}
		}
		if err = json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		m := map[string]schema{}
		for _, tool := range out.Result.Tools {
			m[tool.Name] = tool.InputSchema
		}
		return m
	}
	for range 2 {
		tools := catalog(true)
		if len(tools) != 2 {
			t.Fatal("shared Dot may only answer and check its response through the chat SDK")
		}
		for _, name := range []string{"send_chat_message", "get_chat_message_status"} {
			spec := tools[name]
			if !slices.Contains(spec.Required, "event_id") || spec.Properties["event_id"] == nil || spec.Properties["chat_id"] != nil || spec.Properties["recipient_phone"] != nil {
				t.Fatal("invalid event response schema", name)
			}
		}
		send := catalog(false)["send_chat_message"]
		if send.Properties["event_id"] != nil || send.Properties["chat_id"] == nil || send.Properties["recipient_phone"] == nil || slices.Contains(send.Required, "event_id") {
			t.Fatal("event restriction leaked into single-user connection")
		}
	}
}

func TestSharedDotReplyArguments(t *testing.T) {
	key := uuid.NewString()
	base := map[string]any{"event_id": "evt_" + uuid.NewString(), "body": "respuesta", "idempotency_key": key}
	for _, invalid := range []map[string]any{
		{"event_id": ""}, {"event_id": "evt_/unsafe"}, {"event_id": false}, {"chat_id": uuid.NewString()}, {"recipient_phone": "+12025550102"}, {"idempotency_key": ""}, {"body": ""}, {"reply_to_message_id": "invalid"},
	} {
		args := maps.Clone(base)
		maps.Copy(args, invalid)
		if _, err := parseChatTool("send_chat_message", args); err == nil {
			t.Error("invalid event response accepted")
		}
	}
	v, err := parseChatTool("send_chat_message", base)
	if err != nil || v.eventID != base["event_id"] || v.chat != nil || v.phone != "" || v.key == nil || v.key.String() != key {
		t.Fatal("response lost event identity")
	}
}
