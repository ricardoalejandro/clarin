package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestMessagingPublicCatalogAndRetiredRoutes(t *testing.T) {
	s := New(nil, nil, "", "test")
	rpc := func(request string) map[string]json.RawMessage {
		t.Helper()
		v := s.mcpServer.HandleMessage(context.Background(), json.RawMessage(request))
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var res map[string]json.RawMessage
		if err := json.Unmarshal(b, &res); err != nil {
			t.Fatal(err)
		}
		return res
	}
	list := rpc(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	var result struct {
		Tools []struct {
			Name        string
			InputSchema struct{ Properties map[string]any }
		}
	}
	if err := json.Unmarshal(list["result"], &result); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range result.Tools {
		names = append(names, tool.Name)
		for _, selector := range []string{"account_id", "account_slug", "eros_context", "phone", "jid"} {
			if _, ok := tool.InputSchema.Properties[selector]; ok {
				t.Fatalf("%s exposes %s", tool.Name, selector)
			}
		}
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"get_chat_history", "get_chat_message_status", "list_chats", "prepare_chat_message", "search_chat_messages"}) {
		t.Fatalf("catalog = %v", names)
	}
	for _, name := range []string{"list_accounts", "get_lead_detail", "render_file_export", "get_event_summary", "send_message"} {
		if len(rpc(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"` + name + `","arguments":{}}}`)["error"]) == 0 {
			t.Fatalf("retired tool %s is callable", name)
		}
	}
	for _, path := range []string{"/mcp/eros", "/mcp/sse", "/mcp/message", "/mcp/"} {
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s returned %d", path, rec.Code)
		}
	}
}
