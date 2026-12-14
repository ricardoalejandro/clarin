package domain

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestHydrateDeletionRetryStates(t *testing.T) {
	id, requested, next := uuid.New(), time.Now(), time.Now().Add(time.Minute)
	code, phase := "whatsapp_cleanup_timeout", "pending"
	for _, tc := range []struct {
		state    string
		attempts int
		working  bool
		code     *string
		next     *time.Time
		retry    bool
	}{
		{"queued", 0, false, nil, &next, false},
		{"working", 7, true, &code, &next, false},
		{"retrying", 3, false, &code, &next, true},
		{"paused", 5, false, &code, nil, true},
		{"paused", 7, false, &code, &next, true}, // Old backend recorded a future retry.
		{"queued", 7, false, nil, &next, false},  // Administrator has requested a retry.
	} {
		d := Device{
			DeletionOperationID: &id, DeletionPhase: &phase, DeletionRequestedAt: &requested,
			DeletionAttempts: tc.attempts, DeletionWorking: tc.working, DeletionErrorCode: tc.code,
			DeletionNextRetryAt: tc.next,
		}
		d.HydrateDeletion()
		if d.Deletion.State != tc.state || d.Deletion.CanRetry != tc.retry || d.Deletion.OperationID != id || d.Deletion.RequestedAt != &requested ||
			(d.Deletion.NextRetryAt != nil) != (tc.state == "retrying") || (d.Deletion.ErrorCode != nil) != tc.retry ||
			*d.Status != DeviceStatusDeleting || d.RuntimeCapabilities.CanStartChat {
			t.Fatalf("incorrect %s snapshot: %+v", tc.state, d.Deletion)
		}
	}
}
