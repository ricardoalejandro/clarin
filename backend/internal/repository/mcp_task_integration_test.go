package repository

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

func observeDotPeer(t *testing.T, f timeQueryFixture, line timeQueryLine, pn, lid string) {
	t.Helper()
	account, fp := line.actor.Account, line.epoch.String()
	if _, err := f.repos.Chat.EnsureWhatsAppIdentitySession(f.ctx, account, line.device, fp); err != nil {
		t.Fatal(err)
	}
	_, err := f.repos.Chat.ObserveWhatsAppPeersForSession(f.ctx, account, line.device, fp, []domain.WhatsAppPeerObservation{
		{JID: lid, LID: lid, PN: pn, Source: "message", ReceivedAt: time.Now()},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDotPresenceUsesOnlyCurrentChatAlias(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := eventTestLine(t, f)
	eventTestSubscribe(t, f, line, "sub-presence")
	const pn, lid = "51900000001@s.whatsapp.net", "90000000000001@lid"
	in := eventTestMessage(t, f, line, "51900000001", true, nil)
	observeDotPeer(t, f, f.line(t, &line, "51900000003"), pn, "90000000000003@lid")
	observeDotPeer(t, f, f.line(t, nil, "51900000004"), pn, "90000000000004@lid")
	repo := f.repos.MCP
	ds, err := repo.ClaimMCPEventDeliveries(f.ctx, 1)
	if err != nil || len(ds) != 1 {
		t.Fatal("claim", err)
	}
	check := func(want string, pending bool) DotActivity {
		t.Helper()
		rows, err := repo.DotActivities(f.ctx)
		if err != nil || len(rows) != 1 {
			t.Fatalf("expected one active event, got %d: %v", len(rows), err)
		}
		a := rows[0]
		if !a.Typing || a.PresenceJID != want {
			t.Fatalf("typing=%t, presence destination=%q, want %q", a.Typing, a.PresenceJID, want)
		}
		if a.Chat != in.ChatID || a.JID != pn || a.ReadPending != pending || a.Message != in.ID || a.ProviderID != in.MessageID {
			t.Fatal("presence changed the chat or read receipt")
		}
		return a
	}
	check(pn, false)
	observeDotPeer(t, f, line, pn, lid)
	check(lid, false)
	if err = repo.FinishMCPEventDelivery(f.ctx, ds[0].ID, ds[0].LeaseID, "delivered", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err = repo.FinishDotRead(f.ctx, check(lid, true)); err != nil {
		t.Fatal(err)
	}
	check(lid, false)

	// The PN remains authorized independently of the pairing used for presence.
	f.exec(t, `UPDATE whatsapp_identity_scopes SET session_fingerprint=$3 WHERE account_id=$1 AND device_id=$2`, line.actor.Account, line.device, uuid.NewString())
	check(pn, false)
	f.exec(t, `UPDATE whatsapp_identity_scopes SET session_fingerprint=$3,session_generation=session_generation+1 WHERE account_id=$1 AND device_id=$2`, line.actor.Account, line.device, line.epoch.String())
	check(pn, false)
}

func TestDotPresenceKeepsLIDAndGroupDestinations(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := eventTestLine(t, f)
	acc := line.actor.Account
	yes := true
	if err := f.repos.MCP.ChangeMessagingClient(f.ctx, acc, line.actor.User, line.actor.Client, "", "", nil, MCPClientSettings{EventsGroupMentions: &yes}); err != nil {
		t.Fatal(err)
	}
	client, err := f.repos.MCP.GetMessagingClient(f.ctx, acc, line.actor.Client)
	if err != nil {
		t.Fatal(err)
	}
	line, _ = phoneEventSession(t, f, line, client, false)
	eventTestSubscribe(t, f, line, "sub-presence-mentions")
	const lid, groupJID = "90000000000001@lid", "12036312345@g.us"
	private := f.chat(t, line, lid, "QA")
	observeDotPeer(t, f, line, "51900000001@s.whatsapp.net", lid)
	group, err := f.repos.Chat.GetOrCreateGroup(WithCompanionSession(f.ctx, line.epoch.String()), acc, line.device, groupJID, "QA")
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO chat_groups(account_id,chat_id,subject,membership_status) VALUES($1,$2,'QA','member') ON CONFLICT(account_id,chat_id) DO UPDATE SET membership_status='member'`, acc, group.ID)
	for _, tc := range []struct {
		chat uuid.UUID
		jid  string
	}{{private, lid}, {group.ID, groupJID}} {
		in := eventTestMessage(t, f, line, "51900000001", true, func(m *domain.Message) {
			m.ChatID = tc.chat
			if tc.chat == group.ID {
				m.Mentions = []domain.MessageMention{{JID: "51900000000@s.whatsapp.net", Name: "QA"}}
			}
		})
		ds, err := f.repos.MCP.ClaimMCPEventDeliveries(f.ctx, 1)
		if err != nil || len(ds) != 1 {
			t.Fatal("claim", err)
		}
		if err = f.repos.MCP.FinishMCPEventDelivery(f.ctx, ds[0].ID, ds[0].LeaseID, "delivered", "", time.Now()); err != nil {
			t.Fatal(err)
		}
		rows, err := f.repos.MCP.DotActivities(f.ctx)
		if err != nil || len(rows) != 1 {
			t.Fatalf("expected one active event, got %d: %v", len(rows), err)
		}
		a := rows[0]
		if !a.Typing || !a.ReadPending || a.Chat != tc.chat || a.JID != tc.jid || a.PresenceJID != tc.jid || a.ProviderID != in.MessageID {
			t.Fatalf("presence or receipt redirected from %q", tc.jid)
		}
		if err = f.repos.MCP.FinishDotRead(f.ctx, a); err != nil {
			t.Fatal(err)
		}
		if _, err = f.repos.MCP.UpdateMCPTask(f.ctx, line.actor, ds[0].EventID, "completed", true); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDotTaskFollowsOnlyAuthorizedEvent(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := eventTestLine(t, f)
	eventTestSubscribe(t, f, line, uuid.NewString())
	other := eventTestMessage(t, f, line, "51900000001", false, nil)
	in := eventTestMessage(t, f, line, "51900000001", true, nil)
	repo := f.repos.MCP
	claims, err := repo.ClaimMCPEventDeliveries(f.ctx, 1)
	if err != nil || len(claims) != 1 {
		t.Fatal("claim", err)
	}
	d := claims[0]
	activity := func(count int) DotActivity {
		t.Helper()
		rows, err := repo.DotActivities(f.ctx)
		if err != nil || len(rows) != count {
			t.Fatalf("activity: expected %d got %d: %v", count, len(rows), err)
		}
		if count == 0 {
			return DotActivity{}
		}
		if rows[0].Message != in.ID || rows[0].ProviderID != in.MessageID || rows[0].Device != line.device {
			t.Fatal("wrong receipt destination")
		}
		return rows[0]
	}
	if a := activity(1); !a.Typing || a.ReadPending {
		t.Fatal("an in-flight webhook must not mark the chat read")
	}
	foreign := line.actor
	foreign.Account = uuid.New()
	if _, err := repo.UpdateMCPTask(f.ctx, foreign, d.EventID, "completed", false); !errors.Is(err, ErrMCPEventUnauthorized) {
		t.Fatal("foreign task", err)
	}
	update := func(status, want string) {
		t.Helper()
		got, err := repo.UpdateMCPTask(f.ctx, line.actor, d.EventID, status, false)
		if err != nil || got != want {
			t.Fatalf("%s got %s, expected %s: %v", status, got, want, err)
		}
	}
	update("progress", "progress")
	if err := repo.FinishMCPEventDelivery(f.ctx, d.ID, d.LeaseID, "delivered", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	a := activity(1)
	if !a.ReadPending || !a.Typing {
		t.Fatal("missing receipt")
	}
	for range 2 {
		if err := repo.FinishDotRead(f.ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if activity(1).ReadPending {
		t.Fatal("replayed read")
	}
	var ok bool
	err = f.db.QueryRow(f.ctx, `SELECT bool_and(is_read=(id=$1)) FROM messages WHERE account_id=$2 AND id IN ($1,$3)`, in.ID, line.actor.Account, other.ID).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("unrelated message marked read", err)
	}
	f.exec(t, `UPDATE mcp_event_outbox SET task_updated_at=now()-interval '4 minutes' WHERE id=$1`, d.ID)
	activity(0)
	update("processing", "processing")
	activity(1)
	// Simulate a direct Dot reply. A repeated request must not change its
	// status and a late pulse must not reopen the finished task.
	reply := func(status string, uncertain bool) {
		t.Helper()
		ctx := WithMCPTask(f.ctx, d.EventID, status)
		target, err := f.repos.MCPResolveSendTarget(ctx, line.actor, in.ChatID, false)
		if err != nil {
			t.Fatal(err)
		}
		key, op := uuid.New(), uuid.New()
		if _, err = f.repos.MCPAdmitSend(ctx, line.actor, target, op, in.ChatID, key, "QA", false); err != nil {
			t.Fatal(err)
		}
		if uncertain {
			if _, err = f.repos.MCPFinishSend(ctx, line.actor, op, nil); err != nil {
				t.Fatal(err)
			}
			return
		}
		sent := f.message(t, line, in.ChatID, time.Now(), "text", "sent", "QA", true)
		if _, err = f.repos.MCPFinishSend(ctx, line.actor, op, &sent); err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(mcpIntentHash(ctx, in.ChatID, "QA"), mcpIntentHash(f.ctx, in.ChatID, "QA")) {
			t.Fatal("status omitted from intent")
		}
	}
	reply("progress", false)
	activity(1)
	reply("completed", true)
	activity(1)
	reply("completed", false)
	activity(0)
	update("processing", "completed")
	activity(0)
}
