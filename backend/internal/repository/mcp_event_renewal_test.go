package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestMCPEventsOfflineRenewalPreservesSubscriptionAndQueue(t *testing.T) {
	f := newTimeQueryFixture(t)
	ctx, cancel := context.WithTimeout(f.ctx, 20*time.Second)
	defer cancel()
	f.ctx = ctx
	repo := f.repos.MCP
	line := eventTestLine(t, f)
	a := line.actor
	first := eventTestSubscribe(t, f, line, "sub-renewal")
	message := eventTestMessage(t, f, line, "51900000001", true, nil)
	hidden := eventTestMessage(t, f, line, "51900000001", true, nil)
	before := eventRecoveryState(t, f, message.ID)
	f.exec(t, `UPDATE messages SET is_revoked=true WHERE id=$1`, hidden.ID)
	f.exec(t, `UPDATE devices SET status='disconnected' WHERE id=$1`, line.device)
	f.exec(t, `UPDATE mcp_event_subscriptions SET last_error='timeout' WHERE id=$1`, first.ID)
	if items, err := repo.ClaimMCPEventDeliveries(ctx, 5); err != nil || len(items) != 0 {
		t.Fatal("offline delivery escaped", err)
	}
	if state := eventRecoveryState(t, f, hidden.ID); state.Status != "pending" {
		t.Fatal("claim unexpectedly ran the maintenance sweep")
	}
	if retired, err := repo.RetireInvalidMCPEvents(ctx); err != nil || retired != 1 {
		t.Fatal("retire only the hidden event", retired, err)
	}
	if bad := eventRecoveryState(t, f, hidden.ID); bad.Status != "cancelled" {
		t.Fatal("expected permanently cancelled event")
	}
	// A second authorized session on this exact client cannot take ownership offline.
	other := a
	other.Session = uuid.New()
	f.exec(t, `INSERT INTO mcp_sessions(id,client_id,user_id,session_key_hash,scope,expires_at)
        VALUES($1::uuid,$2::uuid,$3::uuid,$1::uuid::text,'mcp:send',NOW()+INTERVAL '1 hour')`, other.Session, a.Client, a.User)
	f.exec(t, `INSERT INTO mcp_event_session_grants(session_id,account_id,client_id,user_id,events_revision,device_id,epoch_id)
        SELECT $1::uuid,account_id,id,$2::uuid,events_revision,sender_device_id,sender_epoch_id FROM mcp_clients WHERE id=$3::uuid`, other.Session, a.User, a.Client)
	for _, mutate := range []func(*MCPChatActor){
		func(x *MCPChatActor) { x.Account = uuid.New() }, func(x *MCPChatActor) { x.Client = uuid.New() },
		func(x *MCPChatActor) { x.User = uuid.New() }, func(x *MCPChatActor) { x.Session = other.Session },
	} {
		wrong := a
		mutate(&wrong)
		if proof, err := repo.PrepareMCPEventRenewal(ctx, wrong, first.ID, first.CallbackURL); proof != nil || !errors.Is(err, ErrMCPEventUnauthorized) {
			t.Fatal("matched another principal", err)
		}
	}
	if proof, err := repo.PrepareMCPEventRenewal(ctx, a, first.ID, first.CallbackURL+"/other"); proof != nil || !errors.Is(err, ErrMCPEventUnauthorized) {
		t.Fatal("matched another callback", err)
	}
	for _, status := range []string{"disconnected", "connecting"} {
		f.exec(t, `UPDATE devices SET status=$2 WHERE id=$1`, line.device, status)
		proof, err := repo.PrepareMCPEventRenewal(ctx, a, first.ID, first.CallbackURL)
		if err != nil || proof.SecretCiphertext != first.SecretCiphertext {
			t.Fatal("preflight did not match", err)
		}
		if _, err = repo.RenewMCPEventSubscription(ctx, proof, time.Now().Add(25*time.Hour)); !errors.Is(err, ErrMCPEventUnauthorized) {
			t.Fatal("extended beyond the server lifetime", err)
		}
		expires := time.Now().Add(2 * time.Hour).Truncate(time.Microsecond)
		renewed, err := repo.RenewMCPEventSubscription(ctx, proof, expires)
		if err != nil || renewed.ID != first.ID || !renewed.ExpiresAt.Equal(expires) {
			t.Fatal("failed to renew matching subscription", err)
		}
		if _, err = repo.RenewMCPEventSubscription(ctx, proof, time.Now().Add(time.Hour)); !errors.Is(err, ErrMCPEventUnauthorized) {
			t.Fatal("stale preflight overwrote the lease", err)
		}
		var intact bool
		err = f.db.QueryRow(ctx, `SELECT session_id=$2 AND callback_url=$3 AND secret_ciphertext=$4 AND secret_rotated_at IS NULL
            AND expires_at=$5 AND last_error='timeout' AND status='active' FROM mcp_event_subscriptions WHERE id=$1`,
			first.ID, a.Session, first.CallbackURL, first.SecretCiphertext, expires).Scan(&intact)
		if err != nil || !intact {
			t.Fatal("renewal mutated the signing key, destination, session or delivery error", err)
		}
		if authority, err := repo.GetMCPEventAuthority(ctx, a); authority != nil || !errors.Is(err, ErrMCPEventUnauthorized) {
			t.Fatal("offline renewal granted active message access", err)
		}
		if items, err := repo.ClaimMCPEventDeliveries(ctx, 5); err != nil || len(items) != 0 {
			t.Fatal("offline renewal dispatched a webhook", err)
		}
		if eventRecoveryState(t, f, message.ID) != before || eventRecoveryState(t, f, hidden.ID).Status != "cancelled" {
			t.Fatal("renewal changed pending work or revived an invalid message")
		}
	}
	f.exec(t, `UPDATE devices SET status='connected' WHERE id=$1`, line.device)
	if items, err := repo.ClaimMCPEventDeliveries(ctx, 5); err != nil || len(items) != 1 || items[0].EventID != before.EventID || items[0].Actor.Session != a.Session {
		t.Fatal("reconnection lost the original queue or revived a forbidden event", err)
	}
}

func TestMCPEventsOfflineRenewalRechecksAfterVerification(t *testing.T) {
	f := newTimeQueryFixture(t)
	ctx, cancel := context.WithTimeout(f.ctx, 30*time.Second)
	defer cancel()
	f.ctx = ctx
	repo := f.repos.MCP
	for _, tc := range []struct{ name, sql string }{
		{"expired", `UPDATE mcp_event_subscriptions SET expires_at=NOW() WHERE id=$1`},
		{"unsubscribed", `UPDATE mcp_event_subscriptions SET status='closed' WHERE id=$1`},
		{"failed", `UPDATE mcp_event_subscriptions SET status='error' WHERE id=$1`},
		{"destination", `UPDATE mcp_event_subscriptions SET callback_url=callback_url||'/other' WHERE id=$1`},
		{"wrong_revision", `UPDATE mcp_event_subscriptions SET events_revision=events_revision+1 WHERE id=$1`},
		{"session_closed", `UPDATE mcp_sessions SET status='closed' WHERE id=(SELECT session_id FROM mcp_event_subscriptions WHERE id=$1)`},
		{"session_expired", `UPDATE mcp_sessions SET expires_at=NOW() WHERE id=(SELECT session_id FROM mcp_event_subscriptions WHERE id=$1)`},
		{"permission_revoked", `UPDATE mcp_event_session_grants SET revoked_at=NOW() WHERE session_id=(SELECT session_id FROM mcp_event_subscriptions WHERE id=$1)`},
		{"disabled", `UPDATE mcp_clients SET events_enabled=false WHERE id=(SELECT client_id FROM mcp_event_subscriptions WHERE id=$1)`},
		{"logged_out", `UPDATE devices SET status='logged_out' WHERE id=(SELECT g.device_id FROM mcp_event_subscriptions s JOIN mcp_event_session_grants g USING(session_id) WHERE s.id=$1)`},
		{"identity_lost", `UPDATE whatsapp_device_owner_epochs SET ended_at=NOW() WHERE id=(SELECT g.epoch_id FROM mcp_event_subscriptions s JOIN mcp_event_session_grants g USING(session_id) WHERE s.id=$1)`},
		{"membership_lost", `DELETE FROM user_accounts WHERE (account_id,user_id) IN (SELECT account_id,user_id FROM mcp_event_subscriptions WHERE id=$1)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			line := eventTestLine(t, f)
			sub := eventTestSubscribe(t, f, line, "sub-renewal-"+tc.name)
			f.exec(t, `UPDATE devices SET status='disconnected' WHERE id=$1`, line.device)
			proof, err := repo.PrepareMCPEventRenewal(ctx, line.actor, sub.ID, sub.CallbackURL)
			if err != nil {
				t.Fatal(err)
			}
			f.exec(t, tc.sql, sub.ID)
			if result, err := repo.RenewMCPEventSubscription(ctx, proof, time.Now().Add(2*time.Hour)); result != nil || !errors.Is(err, ErrMCPEventUnauthorized) {
				t.Fatal("invalidated proof could renew", err)
			}
			if result, err := repo.PrepareMCPEventRenewal(ctx, line.actor, sub.ID, sub.CallbackURL); result != nil || !errors.Is(err, ErrMCPEventUnauthorized) {
				t.Fatal("invalidated destination passed preflight", err)
			}
		})
	}
}

func TestMCPEventsOfflineRenewalAcrossConnectivityChanges(t *testing.T) {
	f := newTimeQueryFixture(t)
	ctx, cancel := context.WithTimeout(f.ctx, 20*time.Second)
	defer cancel()
	f.ctx = ctx
	repo := f.repos.MCP
	line := eventTestLine(t, f)
	sub := eventTestSubscribe(t, f, line, "sub-racing-renewal")
	for _, tc := range []struct{ from, to, expectedError string }{
		{"connected", "disconnected", "timeout"},
		{"disconnected", "connected", ""},
		{"connected", "connected", ""},
	} {
		f.exec(t, `UPDATE devices SET status=$2 WHERE id=$1`, line.device, tc.from)
		f.exec(t, `UPDATE mcp_event_subscriptions SET last_error='timeout' WHERE id=$1`, sub.ID)
		proof, err := repo.PrepareMCPEventRenewal(ctx, line.actor, sub.ID, sub.CallbackURL)
		if err != nil || proof.Connected != (tc.from == "connected") {
			t.Fatal("preflight failed", err)
		}
		f.exec(t, `UPDATE devices SET status=$2 WHERE id=$1`, line.device, tc.to)
		// Two challenges complete against the same snapshot. Only one may
		// update its deadline even if the line reconnected in the meantime.
		start := make(chan struct{})
		results := make(chan error, 2)
		for i := 0; i < 2; i++ {
			go func() {
				<-start
				_, err := repo.RenewMCPEventSubscription(ctx, proof, time.Now().Add(time.Duration(i+2)*time.Hour))
				results <- err
			}()
		}
		close(start)
		committed := 0
		for range 2 {
			err := <-results
			if err == nil {
				committed++
			} else if !errors.Is(err, ErrMCPEventUnauthorized) {
				t.Fatal(err)
			}
		}
		if committed != 1 {
			t.Fatalf("got %d successful renewals of one snapshot", committed)
		}
		var lastError string
		if err = f.db.QueryRow(ctx, `SELECT last_error FROM mcp_event_subscriptions WHERE id=$1`, sub.ID).Scan(&lastError); err != nil || lastError != tc.expectedError {
			t.Fatal("wrong delivery error after connectivity change", err)
		}
	}
}
