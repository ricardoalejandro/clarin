package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/google/uuid"
)

func TestMessagingPublicCatalogAndRetiredRoutes(t *testing.T) {
	s := New(nil, nil, "", "test")
	rpc := func(request string) map[string]json.RawMessage {
		t.Helper()
		ctx := context.WithValue(context.Background(), ctxKeyPrincipal, &MCPPrincipal{ClientID: uuid.New(), GrantedScopes: []string{"mcp:read", "mcp:send"}})
		v := s.mcpServer.HandleMessage(ctx, json.RawMessage(request))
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
			Name         string
			Annotations  struct{ ReadOnlyHint, DestructiveHint bool }
			OutputSchema struct{ Properties map[string]json.RawMessage }
			InputSchema  struct {
				Properties map[string]struct{ Type string }
				Required   []string
			}
		}
	}
	if err := json.Unmarshal(list["result"], &result); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range result.Tools {
		names = append(names, tool.Name)
		asDocument, exists := tool.InputSchema.Properties["as_document"]
		if exists != (tool.Name == "send_chat_message") || (exists && (asDocument.Type != "boolean" || slices.Contains(tool.InputSchema.Required, "as_document"))) {
			t.Fatalf("%s exposes an invalid document mode", tool.Name)
		}
		if tool.Name == chatTimeToolName {
			if !tool.Annotations.ReadOnlyHint || tool.Annotations.DestructiveHint || len(tool.InputSchema.Properties) != 6 {
				t.Fatal("unexpected time-query input or annotations")
			}
			for _, field := range []string{"query_id", "from", "to", "page", "page_size", "total_messages", "total_pages", "messages"} {
				if _, ok := tool.OutputSchema.Properties[field]; !ok {
					t.Fatalf("time-query output schema missing %s", field)
				}
			}
		}
		messages := tool.Name == "get_chat_history" || tool.Name == "search_chat_messages"
		for bound, wantType := range map[string]string{"since": "string", "until": "string", "last_hours": "number"} {
			property, exposed := tool.InputSchema.Properties[bound]
			if exposed != messages || (exposed && (property.Type != wantType || slices.Contains(tool.InputSchema.Required, bound))) {
				t.Fatalf("%s: invalid schema for %s", tool.Name, bound)
			}
		}
		for _, selector := range []string{"account_id", "account_slug", "eros_context", "phone", "jid", "sender_device_id", "sender_phone"} {
			if _, ok := tool.InputSchema.Properties[selector]; ok {
				t.Fatalf("%s exposes %s", tool.Name, selector)
			}
		}
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"get_chat_history", "get_chat_message_status", "get_connected_line", chatTimeToolName, "list_chats", "search_chat_messages", "send_chat_message"}) {
		t.Fatalf("catalog = %v", names)
	}
	for _, name := range []string{"list_accounts", "get_lead_detail", "render_file_export", "get_event_summary", "send_message", "prepare_chat_message"} {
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

func TestSendOnlyToolCatalog(t *testing.T) {
	s := New(nil, nil, "", "test")
	p := &MCPPrincipal{ClientID: uuid.New(), GrantedScopes: []string{"mcp:send"}}
	ctx := context.WithValue(context.Background(), ctxKeyPrincipal, p)
	response := s.mcpServer.HandleMessage(ctx, json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	b, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	var rpc struct {
		Result struct{ Tools []struct{ Name string } }
	}
	if err = json.Unmarshal(b, &rpc); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range rpc.Result.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"get_chat_message_status", "get_connected_line", "send_chat_message"}) {
		t.Fatal(names)
	}
	for _, name := range []string{"list_chats", "get_chat_history", "search_chat_messages", chatTimeToolName, "unknown"} {
		if p.canUseChatTool(name) {
			t.Fatal("unexpected access", name)
		}
	}
}
