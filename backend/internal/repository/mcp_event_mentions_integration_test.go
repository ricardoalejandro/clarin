package repository

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

func TestMCPEventsRequireRealAssistantMentionAndVerifiedAuthor(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := eventTestLine(t, f)
	acc := line.actor.Account
	const ownPN, ownLID = "51900000000@s.whatsapp.net", "1234567890@lid"
	f.exec(t, `UPDATE whatsapp_conversation_owners SET own_lid=$3 WHERE account_id=$1 AND id=$2`, acc, line.owner, ownLID)
	companion := WithCompanionSession(f.ctx, line.epoch.String())
	group, err := f.repos.Chat.GetOrCreateGroup(companion, acc, line.device, "12036312345@g.us", "QA")
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO chat_groups(account_id,chat_id,subject,membership_status) VALUES($1,$2,'QA','member') ON CONFLICT(account_id,chat_id) DO UPDATE SET membership_status='member'`, acc, group.ID)
	post := func(author string, live bool, target string, modify func(*domain.Message)) *domain.Message {
		t.Helper()
		return eventTestMessage(t, f, line, author, live, func(m *domain.Message) {
			m.ChatID = group.ID
			text := "@Asistente"
			m.Body = &text
			if target != "" {
				m.Mentions = []domain.MessageMention{{JID: target, Name: "Amiguito"}, {JID: target, Name: "Otro nombre"}}
			}
			if modify != nil {
				modify(m)
			}
		})
	}
	eventTestSubscribe(t, f, line, "sub-direct")
	post("51900000001", true, ownPN, nil)
	if eventTestCount(t, f) != 0 {
		t.Fatal("group reception was not opted in")
	}
	yes := true
	phones := []string{"+51900000001", "+51900000002"}
	if err := f.repos.MCP.ChangeMessagingClient(f.ctx, acc, line.actor.User, line.actor.Client, "", "", nil, MCPClientSettings{EventsGroupMentions: &yes, EventsAuthorizedPhones: &phones}); err != nil {
		t.Fatal(err)
	}
	client, err := f.repos.MCP.GetMessagingClient(f.ctx, acc, line.actor.Client)
	if err != nil {
		t.Fatal(err)
	}
	line, _ = phoneEventSession(t, f, line, client, false)
	eventTestSubscribe(t, f, line, "sub-mentions")
	outsider := post("51900000003", true, ownPN, nil)
	post("51900000001", true, "", nil)
	post("51900000001", true, "51900000002@s.whatsapp.net", nil)
	post("51900000001", false, ownLID, nil)
	post("51900000001", true, ownPN, func(m *domain.Message) { m.IsFromMe = true })
	post("51900000001", true, ownPN, func(m *domain.Message) { m.IsViewOnce = true })
	post("51900000001", true, ownPN, func(m *domain.Message) { jid := "51900000001@lid"; m.FromJID = &jid })
	if n := eventTestCount(t, f); n != 0 {
		t.Fatalf("%d events without proof", n)
	}
	first := post("51900000001", true, ownPN, func(m *domain.Message) { m.QuotedMessageID = &outsider.MessageID })
	second := post("51900000002", true, ownLID, nil)
	authors := map[uuid.UUID]string{first.ID: phones[0], second.ID: phones[1]}
	if n := eventTestCount(t, f); n != 2 {
		t.Fatalf("got %d events for two valid mentions", n)
	}
	// The subscription leases one event at a time, preserving delivery order.
	var eventID string
	for i := 0; i < 2; i++ {
		deliveries, err := f.repos.MCP.ClaimMCPEventDeliveries(f.ctx, 5)
		if err != nil || len(deliveries) != 1 {
			t.Fatalf("claim count %d error %v", len(deliveries), err)
		}
		d := deliveries[0]
		eventID = d.EventID
		p, err := f.repos.MCP.GetMCPEventPayload(f.ctx, d.ID, d.LeaseID)
		if err != nil || p == nil || !p.Group || p.ChatID != group.ID || p.SenderPhone == "" || p.SenderPhone != authors[p.MessageID] || p.ReplyTo != nil {
			t.Fatalf("incorrect group author or quote: %v", err)
		}
		delete(authors, p.MessageID)
		if err := f.repos.MCP.FinishMCPEventDelivery(f.ctx, d.ID, d.LeaseID, "delivered", "", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	f.exec(t, `UPDATE chat_groups SET suspended=true WHERE account_id=$1 AND chat_id=$2`, acc, group.ID)
	post("51900000001", true, ownPN, nil)
	if n := eventTestCount(t, f); n != 2 {
		t.Fatal("accepted suspended group")
	}
	if _, err = f.repos.MCP.GetMCPEventMessage(f.ctx, line.actor, eventID); !errors.Is(err, ErrMCPEventUnauthorized) {
		t.Fatal("released event after group suspended")
	}
}
