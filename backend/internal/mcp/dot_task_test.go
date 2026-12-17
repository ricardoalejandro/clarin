package mcp

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
)

func TestDotTaskCatalogAndArguments(t *testing.T) {
	for _, shared := range []bool{true, false} {
		props := map[string]any{}
		send := map[string]any{"name": "send_chat_message", "inputSchema": map[string]any{"properties": props}}
		p := &MCPPrincipal{EventRepliesOnly: shared}
		tools := dotTools([]any{send}, p, []string{"mcp:send"})
		if props["task_status"] == nil || (props["task_event_id"] != nil) == shared || tools[len(tools)-1].(map[string]any)["name"] != dotTaskTool {
			t.Fatal("incorrect task fields for chat profile")
		}
		args := map[string]any{"body": "QA", "idempotency_key": uuid.NewString()}
		event := "evt_" + uuid.NewString()
		if shared {
			args["event_id"] = event
		} else {
			args["chat_id"] = uuid.NewString()
			args["task_event_id"] = event
		}
		for _, status := range dotStatuses {
			args["task_status"] = status
			if v, err := parseChatTool("send_chat_message", args); err != nil || v.taskStatus != status {
				t.Fatal(status, err)
			}
		}
		args["task_status"] = "unknown"
		if _, err := parseChatTool("send_chat_message", args); err == nil {
			t.Fatal("invalid status accepted")
		}
		args["task_status"] = "completed"
		delete(args, "task_event_id")
		delete(args, "event_id")
		args["chat_id"] = uuid.NewString()
		if _, err := parseChatTool("send_chat_message", args); err == nil {
			t.Fatal("ordinary direct send could close a task")
		}
	}
}

func TestDotSilentUpdateRejectsFreeDestinations(t *testing.T) {
	args := map[string]any{"name": dotTaskTool, "arguments": map[string]any{"event_id": "evt_" + uuid.NewString(), "task_status": "processing", "chat_id": uuid.NewString()}}
	raw, _ := json.Marshal(args)
	if _, err := new(MCPServer).handleDotUpdate(context.Background(), &MCPPrincipal{}, mcpEventRPCRequest{Params: raw}); err == nil {
		t.Fatal("unexpected destination allowed")
	}
}

func TestDotActivitySharedChatAndIndependentRequests(t *testing.T) {
	chat := repository.DotChat{Account: uuid.New(), Chat: uuid.New(), Device: uuid.New()}
	other := chat
	other.Account = uuid.New()
	active := dotChatActivities([]repository.DotActivity{
		{DotChat: chat, Typing: true, PresenceJID: "12345@lid"},
		{DotChat: chat, ReadPending: true, ProviderID: "one"},
		{DotChat: other, ReadPending: true, ProviderID: "two"},
	})
	if len(active) != 2 || !active[chat].typing || active[chat].presence.jid != "12345@lid" || active[other].typing || len(active[chat].receipts) != 1 || active[other].receipts[0].ProviderID != "two" {
		t.Fatal("task or receipt crossed account or request")
	}
}
