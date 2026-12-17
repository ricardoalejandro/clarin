package mcp

import (
	"context"
	"encoding/json"
	"testing"
	"time"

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
	const pn, lid = "12025550101@s.whatsapp.net", "12345@lid"
	chat := repository.DotChat{Account: uuid.New(), Device: uuid.New(), Chat: uuid.New(), Fingerprint: "one", JID: pn}
	alias := chat
	alias.Chat, alias.JID = uuid.New(), lid
	other := chat
	other.Account = uuid.New()
	target := dotPresenceTarget{chat.Account, chat.Device, chat.Fingerprint, lid}
	foreign := target
	foreign.Account = other.Account
	old := target
	old.JID = pn
	now := time.Now()
	active := map[dotPresenceTarget]time.Time{old: now}
	items := []repository.DotActivity{
		{DotChat: chat, Typing: true, Updated: now, PresenceJID: lid, ReadPending: true, ProviderID: "one"},
		{DotChat: alias, Typing: true, Updated: now, PresenceJID: lid, ReadPending: true, ProviderID: "two"},
		{DotChat: other, PresenceJID: lid, ReadPending: true, ProviderID: "three"},
	}
	chats := dotChatActivities(items, active)
	if len(active) != 0 || len(chats) != 2 || !chats[target].typing || chats[foreign].typing {
		t.Fatal("expected one shared indicator and no competing pause on the phone")
	}
	reads := chats[target].receipts
	if len(reads) != 2 || reads[0].DotChat != chat || reads[1].DotChat != alias || chats[foreign].receipts[0].ProviderID != "three" {
		t.Fatal("receipt crossed account or chat")
	}
	active[target] = now
	if remaining := dotChatActivities(items[1:], active); !remaining[target].typing || len(active) != 1 {
		t.Fatal("finishing one task interrupted another on the same destination")
	}
}
