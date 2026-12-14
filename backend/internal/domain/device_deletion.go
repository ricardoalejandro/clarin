package domain

import (
	"time"

	"github.com/google/uuid"
)

const DeviceStatusDeleting = "deleting"

// Older workers kept scheduling attempts indefinitely. A failure at the
// limit requires a manual retry, even if the previous build set a due date.
const MaxAutomaticDeletionAttempts = 5

// DeviceDeletionStatus contains only safe operational metadata. Session
// identity and leases never leave the backend.
type DeviceDeletionStatus struct {
	OperationID uuid.UUID  `json:"operation_id"`
	Phase       string     `json:"phase"`
	Attempts    int        `json:"attempts"`
	NextRetryAt *time.Time `json:"next_retry_at,omitempty"`
	ErrorCode   *string    `json:"error_code,omitempty"`
	RequestedAt *time.Time `json:"requested_at,omitempty"`
	State       string     `json:"state"`
	CanRetry    bool       `json:"can_retry"`
}

type DeviceDeletionResult struct {
	DeviceID         uuid.UUID  `json:"device_id"`
	OperationID      uuid.UUID  `json:"operation_id"`
	DeletionStatus   string     `json:"deletion_status"`
	CleanupScope     string     `json:"cleanup_scope,omitempty"`
	NextRetryAt      *time.Time `json:"next_retry_at,omitempty"`
	ErrorCode        *string    `json:"error_code,omitempty"`
	DevicesTotal     int        `json:"devices_total"`
	DevicesAvailable int        `json:"devices_available"`
	ContactsDetached int64      `json:"contacts_detached"`
	ChatsDetached    int64      `json:"chats_detached"`
}

func (d *Device) HydrateDeletion() {
	if d.DeletionOperationID == nil {
		return
	}
	phase := "pending"
	if d.DeletionPhase != nil {
		phase = *d.DeletionPhase
	}
	// Phase records the last durable checkpoint. Work state is independent:
	// even an already unlinked device may have failed during local cleanup.
	deletion := &DeviceDeletionStatus{
		OperationID: *d.DeletionOperationID, Phase: phase, Attempts: d.DeletionAttempts,
		RequestedAt: d.DeletionRequestedAt, State: "queued",
	}
	switch {
	case d.DeletionWorking:
		deletion.State = "working"
	case d.DeletionErrorCode != nil:
		deletion.ErrorCode = d.DeletionErrorCode
		deletion.CanRetry = true
		if d.DeletionNextRetryAt == nil || d.DeletionAttempts >= MaxAutomaticDeletionAttempts {
			deletion.State = "paused"
		} else {
			deletion.State = "retrying"
			deletion.NextRetryAt = d.DeletionNextRetryAt
		}
	}
	d.Deletion = deletion
	status := DeviceStatusDeleting
	d.Status = &status
	d.QRCode = nil
	d.RuntimeCapabilities = &DeviceRuntimeCapabilities{}
}
