package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/naperu/clarin/internal/repository"
)

func TestMCPEventDeliveryRecoversAfterMasterRotation(t *testing.T) {
	now := time.Now()
	currentMaster := eventTestMaster + "-rotated"
	currentSecret := "whsec_" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	current, err := sealMCPEventSecret(currentMaster, "sub_rotation", currentSecret)
	if err != nil {
		t.Fatal(err)
	}
	previous, err := sealMCPEventSecret(eventTestMaster, "sub_rotation", eventTestSecret)
	if err != nil {
		t.Fatal(err)
	}
	subscription := repository.MCPEventSubscription{ID: "sub_rotation", SecretCiphertext: current, PreviousSecretCiphertext: previous, SecretRotatedAt: &now}
	secret, oldSecret, err := mcpEventDeliverySecrets(currentMaster, subscription, now)
	if err != nil || secret != currentSecret || oldSecret != "" {
		t.Fatal("old optional ciphertext prevented recovery with the newly verified signing secret")
	}
	request, err := mcpWebhookRequest(context.Background(), "https://receiver.example/callback", subscription.ID, "evt_rotation", secret, oldSecret, []byte("{}"), now)
	if err != nil || len(strings.Fields(request.Header.Get("webhook-signature"))) != 1 {
		t.Fatal("delivery should use the available current signature after master rotation")
	}
	if current, previous, err := mcpEventDeliverySecrets(eventTestMaster, subscription, now); err == nil || current != "" || previous != "" {
		t.Fatal("an undecryptable primary signing secret must still deny delivery")
	}
}

type mcpEventReadFailureRecorder struct {
	deferred, finished int
	id, leaseID        uuid.UUID
	status, reason     string
	nextAttempt        time.Time
}

func (r *mcpEventReadFailureRecorder) DeferMCPEventDelivery(_ context.Context, id, leaseID uuid.UUID, nextAttempt time.Time) error {
	r.deferred++
	r.id, r.leaseID, r.nextAttempt = id, leaseID, nextAttempt
	return nil
}

func (r *mcpEventReadFailureRecorder) FinishMCPEventDelivery(_ context.Context, id, leaseID uuid.UUID, status, reason string, nextAttempt time.Time) error {
	r.finished++
	r.id, r.leaseID, r.status, r.reason, r.nextAttempt = id, leaseID, status, reason, nextAttempt
	return nil
}

func TestMCPEventOfflineDefersSameLeaseWithoutExhaustingHTTPAttempts(t *testing.T) {
	now := time.Unix(1700000000, 0)
	for _, attempts := range []int{0, 1, mcpEventMaxAttempts, mcpEventMaxAttempts + 1, 100} {
		for _, failure := range []error{repository.ErrMCPEventTemporarilyUnavailable, fmt.Errorf("provider disconnected: %w", repository.ErrMCPEventTemporarilyUnavailable)} {
			delivery := repository.MCPEventDelivery{ID: uuid.New(), LeaseID: uuid.New(), EventID: "evt_preserved", Attempts: attempts}
			store := &mcpEventReadFailureRecorder{}
			settleMCPEventReadFailure(context.Background(), store, delivery, failure, now)
			if store.deferred != 1 || store.finished != 0 || store.id != delivery.ID || store.leaseID != delivery.LeaseID || !store.nextAttempt.Equal(now.Add(5*time.Second)) {
				t.Fatalf("offline claim with %d attempts was not refunded through the same lease", attempts)
			}
		}
	}
}

func TestMCPEventOfflineDeferralDoesNotReplaceRevocationOrHTTPFailures(t *testing.T) {
	now := time.Unix(1700000000, 0)
	for _, test := range []struct {
		err            error
		attempts       int
		status, reason string
	}{
		{repository.ErrMCPEventUnauthorized, 1, "cancelled", "authorization_revoked"},
		{fmt.Errorf("revoked: %w", repository.ErrMCPEventUnauthorized), mcpEventMaxAttempts, "cancelled", "authorization_revoked"},
		{errors.New("database unavailable"), 1, "retry", "database_error"},
		{errors.New("database unavailable"), mcpEventMaxAttempts, "failed", "database_error"},
	} {
		delivery := repository.MCPEventDelivery{ID: uuid.New(), LeaseID: uuid.New(), Attempts: test.attempts}
		store := &mcpEventReadFailureRecorder{}
		settleMCPEventReadFailure(context.Background(), store, delivery, test.err, now)
		if store.deferred != 0 || store.finished != 1 || store.status != test.status || store.reason != test.reason || store.id != delivery.ID || store.leaseID != delivery.LeaseID {
			t.Fatalf("non-offline failure incorrectly deferred or completed: %s/%s", store.status, store.reason)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	store := &mcpEventReadFailureRecorder{}
	settleMCPEventReadFailure(ctx, store, repository.MCPEventDelivery{}, repository.ErrMCPEventTemporarilyUnavailable, now)
	if store.deferred != 0 || store.finished != 0 {
		t.Fatal("shutdown must preserve the existing lease for recovery")
	}
}

func TestMCPEventDeliveryRetainsOptionalSigningGraceWhenAvailable(t *testing.T) {
	now := time.Now()
	currentSecret := "whsec_" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	current, err := sealMCPEventSecret(eventTestMaster, "sub_rotation", currentSecret)
	if err != nil {
		t.Fatal(err)
	}
	previous, err := sealMCPEventSecret(eventTestMaster, "sub_rotation", eventTestSecret)
	if err != nil {
		t.Fatal(err)
	}
	subscription := repository.MCPEventSubscription{ID: "sub_rotation", SecretCiphertext: current, PreviousSecretCiphertext: previous, SecretRotatedAt: &now}
	secret, oldSecret, err := mcpEventDeliverySecrets(eventTestMaster, subscription, now)
	if err != nil || secret != currentSecret || oldSecret != eventTestSecret {
		t.Fatal("available grace-period signature was lost")
	}
	_, oldSecret, err = mcpEventDeliverySecrets(eventTestMaster, subscription, now.Add(11*time.Minute))
	if err != nil || oldSecret != "" {
		t.Fatal("previous signing secret survived its grace period")
	}
}

type mcpFlakySettlement struct{ mcpEventReadFailureRecorder }

func (r *mcpFlakySettlement) FinishMCPEventDelivery(ctx context.Context, id, lease uuid.UUID, status, reason string, next time.Time) error {
	if r.finished == 0 {
		r.finished++
		return context.DeadlineExceeded
	}
	return r.mcpEventReadFailureRecorder.FinishMCPEventDelivery(ctx, id, lease, status, reason, next)
}

func TestMCPEventRetriesOnlySettlementAfterTimeout(t *testing.T) {
	d := repository.MCPEventDelivery{ID: uuid.New(), LeaseID: uuid.New()}
	store := &mcpFlakySettlement{}
	settleMCPEvent(context.Background(), store, d, "delivered", "", time.Now())
	if store.finished != 2 || store.status != "delivered" || store.id != d.ID || store.leaseID != d.LeaseID {
		t.Fatal("acknowledgement was not retried on the original lease")
	}
	for err, want := range map[error]string{context.DeadlineExceeded: "database_timeout", context.Canceled: "database_cancelled", &pgconn.PgError{Code: "57014"}: "database_cancelled", errors.New("private value"): "database_error"} {
		if got := mcpDatabaseFailure(fmt.Errorf("wrapped: %w", err)); got != want {
			t.Fatal("incorrect database failure category", got)
		}
	}
}
