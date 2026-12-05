package repository

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
)

type eventRecoveryOutbox struct {
	ID       uuid.UUID
	EventID  string
	Status   string
	Attempts int
	LeaseID  *uuid.UUID
}

func eventRecoveryState(t *testing.T, f timeQueryFixture, message uuid.UUID) eventRecoveryOutbox {
	t.Helper()
	var state eventRecoveryOutbox
	if err := f.db.QueryRow(f.ctx, `SELECT id,event_id,status,attempts,lease_id FROM mcp_event_outbox WHERE message_id=$1`, message).
		Scan(&state.ID, &state.EventID, &state.Status, &state.Attempts, &state.LeaseID); err != nil {
		t.Fatal(err)
	}
	return state
}

func TestMCPEventsOfflinePendingSurvivesReconnect(t *testing.T) {
	f := newTimeQueryFixture(t)
	ctx, cancel := context.WithTimeout(f.ctx, 20*time.Second)
	defer cancel()
	f.ctx = ctx
	line := eventTestLine(t, f)
	eventTestSubscribe(t, f, line, "sub-offline-pending")
	message := eventTestMessage(t, f, line, "51900000001", true, nil)
	before := eventRecoveryState(t, f, message.ID)
	if before.Status != "pending" || before.Attempts != 0 {
		t.Fatal("pending recovery fixture was already claimed")
	}
	f.exec(t, `UPDATE devices SET status='disconnected' WHERE id=$1`, line.device)
	for i := 0; i < 3; i++ {
		deliveries, err := f.repos.MCP.ClaimMCPEventDeliveries(ctx, 1)
		if err != nil || len(deliveries) != 0 {
			t.Fatalf("offline claim returned %d deliveries: %v", len(deliveries), err)
		}
	}
	offline := eventRecoveryState(t, f, message.ID)
	if offline.ID != before.ID || offline.EventID != before.EventID || offline.Status != "pending" || offline.Attempts != 0 || offline.LeaseID != nil {
		t.Fatal("temporary disconnection changed or cancelled the queued event")
	}
	if payload, err := f.repos.MCP.GetMCPEventPayload(ctx, before.ID); payload != nil || !errors.Is(err, ErrMCPEventUnauthorized) {
		t.Fatal("offline read without a worker lease exposed content or transient authority")
	}
	f.exec(t, `UPDATE devices SET status='connected' WHERE id=$1`, line.device)
	deliveries, err := f.repos.MCP.ClaimMCPEventDeliveries(ctx, 1)
	if err != nil || len(deliveries) != 1 {
		t.Fatal("reconnection did not recover the pending event", err)
	}
	delivery := deliveries[0]
	if delivery.ID != before.ID || delivery.EventID != before.EventID || delivery.Attempts != 1 {
		t.Fatal("reconnection manufactured another event identity or consumed offline attempts")
	}
	if payload, err := f.repos.MCP.GetMCPEventPayload(ctx, delivery.ID, delivery.LeaseID); err != nil || payload == nil || payload.MessageID != message.ID {
		t.Fatal("recovered event payload unavailable", err)
	}
	if err := f.repos.MCP.FinishMCPEventDelivery(ctx, delivery.ID, delivery.LeaseID, "delivered", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if state := eventRecoveryState(t, f, message.ID); state.Status != "delivered" || state.EventID != before.EventID {
		t.Fatal("recovered event was not acknowledged under its original identity")
	}
}

func TestMCPEventsReconnectBetweenPayloadSnapshotsRemainsRetryable(t *testing.T) {
	f := newTimeQueryFixture(t)
	ctx, cancel := context.WithTimeout(f.ctx, 20*time.Second)
	defer cancel()
	f.ctx = ctx
	line := eventTestLine(t, f)
	eventTestSubscribe(t, f, line, "sub-reconnect-between-snapshots")
	message := eventTestMessage(t, f, line, "51900000001", true, nil)
	deliveries, err := f.repos.MCP.ClaimMCPEventDeliveries(ctx, 1)
	if err != nil || len(deliveries) != 1 {
		t.Fatal("initial claim failed", err)
	}
	delivery := deliveries[0]
	f.exec(t, `UPDATE devices SET status='disconnected' WHERE id=$1`, line.device)
	config := f.db.Config()
	config.MaxConns, config.MinConns = 1, 0
	var reconnect atomic.Bool
	reconnected := make(chan error, 1)
	config.AfterRelease = func(connection *pgx.Conn) bool {
		if !reconnect.CompareAndSwap(true, false) {
			return true
		}
		// The first QueryRow.Scan has closed its rows. MaxConns=1 prevents
		// the fallback from obtaining this connection until this UPDATE ends.
		updateCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		_, err := connection.Exec(updateCtx, `UPDATE devices SET status='connected' WHERE id=$1`, line.device)
		reconnected <- err
		return err == nil
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	repo := NewRepositories(pool).MCP
	reconnect.Store(true)
	if payload, err := repo.GetMCPEventPayload(ctx, delivery.ID, delivery.LeaseID); payload != nil || !errors.Is(err, ErrMCPEventTemporarilyUnavailable) {
		t.Fatal("reconnection between read snapshots permanently rejected an eligible event")
	}
	select {
	case err := <-reconnected:
		if err != nil {
			t.Fatal("deterministic reconnection fixture failed", err)
		}
	case <-ctx.Done():
		t.Fatal("reconnection fixture exceeded its deadline")
	}
	if payload, err := repo.GetMCPEventPayload(ctx, delivery.ID, delivery.LeaseID); err != nil || payload == nil || payload.MessageID != message.ID {
		t.Fatal("next payload read did not recover after reconnection", err)
	}
	if state := eventRecoveryState(t, f, message.ID); state.Status != "sending" || state.EventID != delivery.EventID || state.LeaseID == nil || *state.LeaseID != delivery.LeaseID {
		t.Fatal("classification changed the eligible event or worker lease")
	}
}

func TestMCPEventsOfflineLeaseDefersWithoutConsumingAttemptsOrReading(t *testing.T) {
	f := newTimeQueryFixture(t)
	ctx, cancel := context.WithTimeout(f.ctx, 20*time.Second)
	defer cancel()
	f.ctx = ctx
	line := eventTestLine(t, f)
	eventTestSubscribe(t, f, line, "sub-offline-lease")
	asset, err := f.repos.MediaAsset.Upsert(ctx, MediaAssetUpsert{AccountID: line.actor.Account, ContentHash: uuid.NewString(),
		ObjectKey: line.actor.Account.String() + "/media/offline.pdf", MediaType: "document", ContentType: "application/pdf", Filename: "offline.pdf", SizeBytes: 17})
	if err != nil {
		t.Fatal(err)
	}
	message := eventTestMessage(t, f, line, "51900000001", true, func(message *domain.Message) {
		kind := "document"
		message.MessageType = &kind
		message.MediaAssetID = &asset.ID
	})
	deliveries, err := f.repos.MCP.ClaimMCPEventDeliveries(ctx, 1)
	if err != nil || len(deliveries) != 1 {
		t.Fatal("initial claim failed", err)
	}
	first := deliveries[0]
	if payload, err := f.repos.MCP.GetMCPEventMessage(ctx, line.actor, first.EventID); err != nil || payload == nil || payload.MessageID != message.ID {
		t.Fatal("connected event text fixture was not accessible", err)
	}
	if attachment, err := f.repos.MCP.GetMCPEventAttachment(ctx, line.actor, first.EventID, asset.ID); err != nil || attachment == nil || attachment.ID != asset.ID {
		t.Fatal("connected event attachment fixture was not accessible", err)
	}
	f.exec(t, `UPDATE devices SET status='disconnected' WHERE id=$1`, line.device)
	if payload, err := f.repos.MCP.GetMCPEventPayload(ctx, first.ID, first.LeaseID); payload != nil || !errors.Is(err, ErrMCPEventTemporarilyUnavailable) {
		t.Fatal("valid offline lease was not distinguished without returning content")
	}
	for _, lease := range []uuid.UUID{uuid.New(), uuid.Nil} {
		if payload, err := f.repos.MCP.GetMCPEventPayload(ctx, first.ID, lease); payload != nil || !errors.Is(err, ErrMCPEventUnauthorized) {
			t.Fatal("wrong lease learned transient authority or content")
		}
	}
	f.exec(t, `UPDATE mcp_event_outbox SET lease_until=NOW()-INTERVAL '1 second' WHERE id=$1`, first.ID)
	if payload, err := f.repos.MCP.GetMCPEventPayload(ctx, first.ID, first.LeaseID); payload != nil || !errors.Is(err, ErrMCPEventUnauthorized) {
		t.Fatal("expired lease learned transient authority or content")
	}
	f.exec(t, `UPDATE mcp_event_outbox SET lease_until=NOW()+INTERVAL '60 seconds' WHERE id=$1`, first.ID)
	if payload, err := f.repos.MCP.GetMCPEventPayload(ctx, first.ID); payload != nil || !errors.Is(err, ErrMCPEventUnauthorized) {
		t.Fatal("unleased offline payload read was accepted")
	}
	if payload, err := f.repos.MCP.GetMCPEventMessage(ctx, line.actor, first.EventID); payload != nil || !errors.Is(err, ErrMCPEventUnauthorized) {
		t.Fatal("external event text was accessible offline")
	}
	if attachment, err := f.repos.MCP.GetMCPEventAttachment(ctx, line.actor, first.EventID, asset.ID); attachment != nil || !errors.Is(err, ErrMCPEventUnauthorized) {
		t.Fatal("external event attachment was accessible offline")
	}
	if err := f.repos.MCP.DeferMCPEventDelivery(ctx, first.ID, uuid.New(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if state := eventRecoveryState(t, f, message.ID); state.Status != "sending" || state.Attempts != 1 || state.LeaseID == nil || *state.LeaseID != first.LeaseID {
		t.Fatal("wrong lease changed the active claim")
	}
	if err := f.repos.MCP.DeferMCPEventDelivery(ctx, first.ID, first.LeaseID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if state := eventRecoveryState(t, f, message.ID); state.Status != "retry" || state.Attempts != 0 || state.LeaseID != nil || state.EventID != first.EventID {
		t.Fatal("temporary deferral consumed an attempt or changed event identity")
	}
	if deliveries, err := f.repos.MCP.ClaimMCPEventDeliveries(ctx, 1); err != nil || len(deliveries) != 0 {
		t.Fatal("deferred offline event became deliverable", err)
	}
	f.exec(t, `UPDATE devices SET status='connected' WHERE id=$1`, line.device)
	deliveries, err = f.repos.MCP.ClaimMCPEventDeliveries(ctx, 1)
	if err != nil || len(deliveries) != 1 {
		t.Fatal("deferred event was not recovered after reconnect", err)
	}
	recovered := deliveries[0]
	if recovered.EventID != first.EventID || recovered.ID != first.ID || recovered.LeaseID == first.LeaseID || recovered.Attempts != 1 {
		t.Fatal("recovered claim changed identity or failed to refund its offline attempt")
	}
	if err := f.repos.MCP.DeferMCPEventDelivery(ctx, first.ID, first.LeaseID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if state := eventRecoveryState(t, f, message.ID); state.Status != "sending" || state.LeaseID == nil || *state.LeaseID != recovered.LeaseID || state.Attempts != 1 {
		t.Fatal("stale worker released or refunded another worker's lease")
	}
	if payload, err := f.repos.MCP.GetMCPEventPayload(ctx, recovered.ID, recovered.LeaseID); err != nil || payload == nil || payload.MessageID != message.ID {
		t.Fatal("reconnected event could not be read by its current worker", err)
	}
	if err := f.repos.MCP.FinishMCPEventDelivery(ctx, recovered.ID, recovered.LeaseID, "delivered", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	var subscriptionStatus string
	if err := f.db.QueryRow(ctx, `SELECT status FROM mcp_event_subscriptions WHERE id=$1`, recovered.Subscription.ID).Scan(&subscriptionStatus); err != nil || subscriptionStatus != "active" {
		t.Fatal("temporary outage damaged the active subscription", err)
	}
}

func TestMCPEventsOfflineInvalidationStillCancelsPermanently(t *testing.T) {
	base := newTimeQueryFixture(t)
	cases := []struct {
		name   string
		change func(*testing.T, timeQueryFixture, timeQueryLine, *domain.Message)
	}{
		{"disabled", func(t *testing.T, f timeQueryFixture, line timeQueryLine, _ *domain.Message) {
			f.exec(t, `UPDATE mcp_clients SET events_enabled=false WHERE id=$1`, line.actor.Client)
		}},
		{"authorized_phone_changed", func(t *testing.T, f timeQueryFixture, line timeQueryLine, _ *domain.Message) {
			f.exec(t, `UPDATE mcp_clients SET events_authorized_phone='+51900000002' WHERE id=$1`, line.actor.Client)
		}},
		{"epoch_ended", func(t *testing.T, f timeQueryFixture, line timeQueryLine, _ *domain.Message) {
			f.exec(t, `UPDATE whatsapp_device_owner_epochs SET ended_at=NOW() WHERE id=$1`, line.epoch)
		}},
		{"consent_revoked", func(t *testing.T, f timeQueryFixture, line timeQueryLine, _ *domain.Message) {
			f.exec(t, `UPDATE mcp_event_session_grants SET revoked_at=NOW() WHERE session_id=$1`, line.actor.Session)
		}},
		{"subscription_expired", func(t *testing.T, f timeQueryFixture, line timeQueryLine, _ *domain.Message) {
			f.exec(t, `UPDATE mcp_event_subscriptions SET expires_at=NOW()-INTERVAL '1 second' WHERE client_id=$1`, line.actor.Client)
		}},
		{"message_revoked", func(t *testing.T, f timeQueryFixture, _ timeQueryLine, message *domain.Message) {
			f.exec(t, `UPDATE messages SET is_revoked=true WHERE id=$1`, message.ID)
		}},
		{"view_once", func(t *testing.T, f timeQueryFixture, _ timeQueryLine, message *domain.Message) {
			f.exec(t, `UPDATE messages SET is_view_once=true WHERE id=$1`, message.ID)
		}},
		{"temporary_message_expired", func(t *testing.T, f timeQueryFixture, _ timeQueryLine, message *domain.Message) {
			f.exec(t, `UPDATE messages SET mcp_hide_after=NOW()-INTERVAL '1 second' WHERE id=$1`, message.ID)
		}},
	}
	for _, testcase := range cases {
		t.Run(testcase.name, func(t *testing.T) {
			f := base
			ctx, cancel := context.WithTimeout(base.ctx, 20*time.Second)
			defer cancel()
			f.ctx = ctx
			line := eventTestLine(t, f)
			eventTestSubscribe(t, f, line, "sub-offline-invalid-"+testcase.name)
			message := eventTestMessage(t, f, line, "51900000001", true, nil)
			before := eventRecoveryState(t, f, message.ID)
			f.exec(t, `UPDATE devices SET status='disconnected' WHERE id=$1`, line.device)
			testcase.change(t, f, line, message)
			if deliveries, err := f.repos.MCP.ClaimMCPEventDeliveries(ctx, 1); err != nil || len(deliveries) != 0 {
				t.Fatal("invalid offline event was claimed", err)
			}
			if state := eventRecoveryState(t, f, message.ID); state.Status != "cancelled" || state.EventID != before.EventID {
				t.Fatal("offline authorization/privacy invalidation was not permanent")
			}
			f.exec(t, `UPDATE devices SET status='connected' WHERE id=$1`, line.device)
			if deliveries, err := f.repos.MCP.ClaimMCPEventDeliveries(ctx, 1); err != nil || len(deliveries) != 0 {
				t.Fatal("reconnect revived an invalid event", err)
			}
		})
	}
}

func TestMCPEventsOfflineDeferralRevalidatesPrivacy(t *testing.T) {
	f := newTimeQueryFixture(t)
	ctx, cancel := context.WithTimeout(f.ctx, 20*time.Second)
	defer cancel()
	f.ctx = ctx
	line := eventTestLine(t, f)
	eventTestSubscribe(t, f, line, "sub-offline-revocation-race")
	message := eventTestMessage(t, f, line, "51900000001", true, nil)
	deliveries, err := f.repos.MCP.ClaimMCPEventDeliveries(ctx, 1)
	if err != nil || len(deliveries) != 1 {
		t.Fatal("initial claim failed", err)
	}
	delivery := deliveries[0]
	f.exec(t, `UPDATE devices SET status='disconnected' WHERE id=$1`, line.device)
	if payload, err := f.repos.MCP.GetMCPEventPayload(ctx, delivery.ID, delivery.LeaseID); payload != nil || !errors.Is(err, ErrMCPEventTemporarilyUnavailable) {
		t.Fatal("offline worker did not receive a temporary refusal")
	}
	// The privacy change happens after the worker classified its read failure.
	f.exec(t, `UPDATE messages SET is_revoked=true WHERE id=$1`, message.ID)
	if payload, err := f.repos.MCP.GetMCPEventPayload(ctx, delivery.ID, delivery.LeaseID); payload != nil || !errors.Is(err, ErrMCPEventUnauthorized) {
		t.Fatal("revoked offline message was still classified as temporarily authorized")
	}
	if err := f.repos.MCP.DeferMCPEventDelivery(ctx, delivery.ID, delivery.LeaseID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if state := eventRecoveryState(t, f, message.ID); state.Status != "cancelled" || state.Attempts != 1 || state.LeaseID != nil {
		t.Fatal("deferral resurrected a revoked message or refunded a permanent refusal")
	}
	f.exec(t, `UPDATE devices SET status='connected' WHERE id=$1`, line.device)
	if deliveries, err := f.repos.MCP.ClaimMCPEventDeliveries(ctx, 1); err != nil || len(deliveries) != 0 {
		t.Fatal("reconnect revived the revoked deferred message", err)
	}
}
