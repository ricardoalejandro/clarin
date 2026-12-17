package repository

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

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
