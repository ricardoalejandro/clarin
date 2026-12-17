package repository

import (
	"testing"

	"github.com/google/uuid"
)

func TestDotDeliveryLinesFollowActiveSubscription(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := eventTestLine(t, f)
	check := func(account uuid.UUID, enabled bool) {
		t.Helper()
		lines, err := f.repos.MCP.DotDeliveryLines(f.ctx, []uuid.UUID{account})
		if err != nil {
			t.Fatal(err)
		}
		want := DotDeliveryLine{line.actor.Account, line.device, line.epoch.String()}
		if lines[want] != enabled || (!enabled && len(lines) != 0) || len(lines) > 1 {
			t.Fatalf("unexpected delivery mode for scoped device, expected active=%t", enabled)
		}
	}
	check(line.actor.Account, false)
	sub := eventTestSubscribe(t, f, line, "sub-delivery")
	check(line.actor.Account, true)
	check(uuid.New(), false)
	f.exec(t, `UPDATE devices SET status='disconnected' WHERE account_id=$1 AND id=$2`, line.actor.Account, line.device)
	check(line.actor.Account, false)
	f.exec(t, `UPDATE devices SET status='connected' WHERE account_id=$1 AND id=$2`, line.actor.Account, line.device)
	check(line.actor.Account, true)
	f.exec(t, `UPDATE mcp_event_subscriptions SET expires_at=NOW()-interval '1 second' WHERE account_id=$1 AND id=$2`, line.actor.Account, sub.ID)
	check(line.actor.Account, false)
	eventTestSubscribe(t, f, line, sub.ID)
	check(line.actor.Account, true)
	if err := f.repos.MCP.UnsubscribeMCPEventSubscription(f.ctx, line.actor, sub.ID); err != nil {
		t.Fatal(err)
	}
	check(line.actor.Account, false)
}
