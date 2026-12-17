package repository

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestMCPEventReconnectRetiresLeases(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := eventTestLine(t, f)
	repo := f.repos.MCP
	client, err := repo.GetMessagingClient(f.ctx, line.actor.Account, line.actor.Client)
	if err != nil {
		t.Fatal(err)
	}
	old, _ := phoneEventSession(t, f, line, client, false)
	sub := eventTestSubscribe(t, f, old, "sub-reconnect")
	proof, err := repo.PrepareMCPEventRenewal(f.ctx, old.actor, sub.ID, sub.CallbackURL)
	if err != nil {
		t.Fatal(err)
	}
	one := eventTestMessage(t, f, old, "51900000001", true, nil)
	claims, err := repo.ClaimMCPEventDeliveries(f.ctx, 1)
	if err != nil || len(claims) != 1 {
		t.Fatal("expected one in-flight event", err)
	}
	two := eventTestMessage(t, f, old, "51900000001", true, nil)
	three := eventTestMessage(t, f, old, "51900000001", true, nil)
	f.exec(t, `UPDATE mcp_event_outbox SET status='retry' WHERE message_id=$1`, three.ID)
	next, _ := phoneEventSession(t, f, line, client, false)
	for _, msg := range []uuid.UUID{one.ID, two.ID, three.ID} {
		state := eventRecoveryState(t, f, msg)
		if state.Status != "cancelled" || state.LeaseID != nil {
			t.Fatal("the prior queue still contains deliverable work")
		}
	}
	var retained int
	if err = f.db.QueryRow(f.ctx, `SELECT count(*) FROM mcp_event_outbox WHERE account_id=$1 AND subscription_id=$2
		AND grant_session_id=$3 AND last_error='session_replaced' AND lease_until IS NULL`,
		old.actor.Account, sub.ID, old.actor.Session).Scan(&retained); err != nil || retained != 3 {
		t.Fatal("historical session bindings changed", err)
	}
	// Late completion of a request already on the wire cannot disable the
	// subscription, even on a terminal provider error.
	if err = repo.FinishMCPEventDelivery(f.ctx, claims[0].ID, claims[0].LeaseID, "failed", "gone", time.Now()); err != nil {
		t.Fatal(err)
	}
	fresh := eventTestMessage(t, f, next, "51900000001", true, nil)
	if _, err := repo.RenewMCPEventSubscription(f.ctx, proof, time.Now().Add(time.Hour)); !errors.Is(err, ErrMCPEventUnauthorized) {
		t.Fatal("a stale renewal took over the new binding", err)
	}
	if _, err := repo.UpsertMCPEventSubscription(f.ctx, old.actor, *sub); !errors.Is(err, ErrMCPEventUnauthorized) {
		t.Fatal("a stale subscribe took over the new binding", err)
	}
	if err := repo.UnsubscribeMCPEventSubscription(f.ctx, old.actor, sub.ID); !errors.Is(err, ErrMCPEventUnauthorized) {
		t.Fatal("a stale unsubscribe closed the new subscription", err)
	}
	if err := repo.CloseMessagingSession(f.ctx, old.actor.Account, old.actor.User, old.actor.Session); err != nil {
		t.Fatal(err)
	}
	claims, err = repo.ClaimMCPEventDeliveries(f.ctx, 2)
	if err != nil || len(claims) != 1 || claims[0].Actor != next.actor || claims[0].ID != eventRecoveryState(t, f, fresh.ID).ID {
		t.Fatal("new event was blocked, duplicated or misrouted", err)
	}
	latest, _ := phoneEventSession(t, f, line, client, false)
	if err = repo.UnsubscribeMCPEventSubscription(f.ctx, latest.actor, sub.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = repo.UpsertMCPEventSubscription(f.ctx, next.actor, *sub); !errors.Is(err, ErrMCPEventUnauthorized) {
		t.Fatal("a delayed subscribe undid a newer unsubscribe", err)
	}
	if _, err = repo.UpsertMCPEventSubscription(f.ctx, latest.actor, *sub); err != nil {
		t.Fatal("the current owner could not reactivate its own subscription", err)
	}
}

func TestMCPEventReconnectRequiresEquivalentConsent(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := eventTestLine(t, f)
	repo := f.repos.MCP
	a := line.actor
	client, err := repo.GetMessagingClient(f.ctx, a.Account, a.Client)
	if err != nil {
		t.Fatal(err)
	}
	old, _ := phoneEventSession(t, f, line, client, false)
	sub := eventTestSubscribe(t, f, old, "sub-equivalent")
	pending := eventTestMessage(t, f, old, "51900000001", true, nil)
	assertUnchanged := func() {
		t.Helper()
		var same bool
		err := f.db.QueryRow(f.ctx, `SELECT session_id=$1 FROM mcp_event_subscriptions WHERE id=$2 AND account_id=$3`,
			old.actor.Session, sub.ID, a.Account).Scan(&same)
		if err != nil || !same {
			t.Fatal("transferred without matching authorization", err)
		}
	}
	// A grant without permission to disclose sender identity is different.
	phoneEventSession(t, f, line, client, true)
	assertUnchanged()
	// A previous release disclosed the phone but never the member profile.
	// The existing callback cannot silently gain the newly authorized fields.
	f.exec(t, `UPDATE mcp_event_session_grants SET include_member_services=false WHERE session_id=$1`, old.actor.Session)
	phoneEventSession(t, f, line, client, false)
	assertUnchanged()
	f.exec(t, `UPDATE mcp_event_session_grants SET include_member_services=true WHERE session_id=$1`, old.actor.Session)
	other := line
	other.actor.User = uuid.New()
	f.exec(t, `INSERT INTO users(id,account_id,username,email,password_hash) VALUES($1,$2,$3,$4,'unused')`,
		other.actor.User, a.Account, other.actor.User.String(), other.actor.User.String()+"@example.invalid")
	f.exec(t, `INSERT INTO user_accounts(user_id,account_id,role) VALUES($1,$2,'admin')`, other.actor.User, a.Account)
	phoneEventSession(t, f, other, client, false)
	assertUnchanged()
	if state := eventRecoveryState(t, f, pending.ID); state.Status != "pending" {
		t.Fatal("an unrelated authorization cancelled the existing subscription's delivery")
	}
	f.exec(t, `UPDATE mcp_event_subscriptions SET expires_at=NOW()-interval '1 minute' WHERE id=$1`, sub.ID)
	phoneEventSession(t, f, line, client, false)
	assertUnchanged()
	f.exec(t, `UPDATE mcp_event_subscriptions SET expires_at=NOW()+interval '1 hour' WHERE id=$1`, sub.ID)
	f.exec(t, `UPDATE mcp_event_session_grants SET revoked_at=NOW() WHERE session_id=$1`, old.actor.Session)
	phoneEventSession(t, f, line, client, false)
	assertUnchanged()
}
