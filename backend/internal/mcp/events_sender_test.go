package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
)

func TestMCPEventSenderIdentityIsScopedAndConsistent(t *testing.T) {
	s := &MCPServer{jwtSecret: "synthetic-identity-test"}
	actor := repository.MCPChatActor{Account: uuid.New(), Client: uuid.New(), Session: uuid.New()}
	p := &repository.MCPEventPayload{ChatID: uuid.New(), MessageID: uuid.New(), SenderPhone: "+12025550101",
		SenderName: "Eva", SenderEmail: "eva@example.org"}
	data := s.eventPayloadData(actor, p, true)
	id, ok := data["sender_id"].(string)
	if !ok || !strings.HasPrefix(id, "src_") || strings.Contains(id, "1202555") || data["sender_phone"] != p.SenderPhone {
		t.Fatal("missing or invalid author")
	}
	raw, _ := json.Marshal(p)
	if strings.Contains(string(raw), p.SenderPhone) || strings.Contains(string(raw), p.SenderName) || strings.Contains(string(raw), p.SenderEmail) {
		t.Fatal("internal payload serialization leaked identity")
	}
	if data["sender_name"] != p.SenderName || data["sender_email"] != p.SenderEmail {
		t.Fatal("missing verified sender profile")
	}
	p.Group = true
	p.ChatID = uuid.New()
	p.ReplyTo = &repository.MCPChatQuote{Body: "another person's message"}
	actor.Session = uuid.New()
	for _, truncate := range []bool{true, false} {
		d := s.eventPayloadData(actor, p, truncate)
		if d["sender_id"] != id || d["sender_phone"] != p.SenderPhone || d["is_group"] != true || d["reply_to"] != nil {
			t.Fatal("group projection changed identity or disclosed quote")
		}
	}
	for _, other := range []repository.MCPChatActor{{Account: actor.Account, Client: uuid.New()}, {Account: uuid.New(), Client: actor.Client}} {
		if s.eventPayloadData(other, p, false)["sender_id"] == id {
			t.Fatal("cross-connection identifier")
		}
	}
	p.SenderPhone = "+12025550102"
	if s.eventPayloadData(actor, p, true)["sender_id"] == id {
		t.Fatal("confused two senders")
	}
	for _, invalid := range []string{"", "12025550102@lid", "not a number"} {
		p.SenderPhone = invalid
		if d := s.eventPayloadData(actor, p, true); d["sender_id"] != nil || d["sender_phone"] != nil || d["sender_name"] != nil || d["sender_email"] != nil {
			t.Fatal("exposed identity without consent or proof")
		}
	}
}
