package mcp

import (
	"github.com/google/uuid"
	"strings"
	"testing"
)

func TestMCPChatToolInputs(t *testing.T) {
	id := uuid.NewString()
	for _, tc := range []struct {
		tool string
		args map[string]any
		ok   bool
	}{
		{"list_chats", nil, true}, {"list_chats", map[string]any{"kind": "group", "limit": float64(1)}, true},
		{"list_chats", map[string]any{"account_id": id}, false}, {"list_chats", map[string]any{"kind": "cloud"}, false}, {"list_chats", map[string]any{"limit": 1.5}, false},
		{"get_chat_history", map[string]any{"chat_id": id}, true}, {"get_chat_history", map[string]any{"phone": "test"}, false}, {"get_chat_history", map[string]any{"chat_id": id, "cursor": "!"}, false},
		{"search_chat_messages", map[string]any{"query": "a"}, false}, {"search_chat_messages", map[string]any{"query": "sí", "chat_id": id}, true}, {"search_chat_messages", map[string]any{"query": "ok", "chat_id": uuid.Nil.String()}, false},
		{"prepare_chat_message", map[string]any{"body": "test", "chat_id": id}, false}, {"prepare_chat_message", map[string]any{"body": " \t\n", "chat_id": id, "idempotency_key": id}, false},
		{"prepare_chat_message", map[string]any{"body": strings.Repeat("🪇", 4096), "chat_id": id, "idempotency_key": id}, true}, {"prepare_chat_message", map[string]any{"body": strings.Repeat("í", 4097), "chat_id": id, "idempotency_key": id}, false},
		{"prepare_chat_message", map[string]any{"body": "ok", "chat_id": id, "idempotency_key": id, "confirm": true}, false},
		{"get_chat_message_status", map[string]any{"approval_id": id}, true}, {"get_chat_message_status", map[string]any{"approval_id": id, "client_id": id}, false},
	} {
		_, e := parseChatTool(tc.tool, tc.args)
		if (e == nil) != tc.ok {
			t.Errorf("%s valid=%v want %v", tc.tool, e == nil, tc.ok)
		}
	}
	v, e := parseChatTool("prepare_chat_message", map[string]any{"body": "  hola\n", "chat_id": id, "idempotency_key": id})
	if e != nil || v.body != "  hola\n" {
		t.Fatal("exact text not preserved")
	}
}
