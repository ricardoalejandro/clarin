package repository

import (
	"context"

	"github.com/google/uuid"
)

// RecordCompanionLogout runs inside WithSessionReservation after comparing
// the exact SQLStore companion keys. Keep the proof when Whatsmeow erases
// the keys so that a later BeginDeletion can recognize this revocation.
func (r *DeviceRepository) RecordCompanionLogout(ctx context.Context, accountID, deviceID uuid.UUID, jid, fingerprint string) error {
	if jid == "" || fingerprint == "" {
		return ErrDeviceSessionConflict
	}
	ct, err := r.db.Exec(ctx, `UPDATE devices d
		SET status='logged_out',qr_code=NULL,delete_session_fingerprint=$4::text,updated_at=NOW()
		WHERE account_id=$1 AND id=$2 AND jid=$3::varchar AND delete_operation_id IS NULL
		  AND COALESCE(NULLIF(provider,''),'whatsapp_web')='whatsapp_web'
		  AND NOT EXISTS(SELECT 1 FROM devices other WHERE other.id<>d.id AND other.jid=d.jid)`,
		accountID, deviceID, jid, fingerprint)
	if err != nil {
		return err
	}
	if ct.RowsAffected() != 1 {
		return ErrDeviceSessionConflict
	}
	return nil
}

// ReconcileDeletionRevocation is only for a validated external LoggedOut
// from the original companion after handoff. A cleanup worker may already
// hold the session reservation across a network call. Advance its proof
// atomically without taking that reservation or deleting any local keys.
// Its current lease remains exclusive until the attempt returns or expires.
func (r *DeviceRepository) ReconcileDeletionRevocation(ctx context.Context, accountID, deviceID, operationID uuid.UUID, jid, fingerprint string) error {
	if operationID == uuid.Nil || jid == "" || fingerprint == "" {
		return ErrDeviceSessionConflict
	}
	ct, err := r.db.Exec(ctx, `UPDATE devices d
		SET delete_phase='remote_unlinked',delete_last_error_code=NULL,delete_next_attempt_at=NOW(),updated_at=NOW()
		WHERE account_id=$1 AND id=$2 AND delete_operation_id=$3 AND jid=$4::varchar
		  AND delete_session_fingerprint=$5::text AND delete_phase='pending'
		  AND COALESCE(NULLIF(provider,''),'whatsapp_web')='whatsapp_web'
		  AND NOT EXISTS(SELECT 1 FROM devices other WHERE other.id<>d.id AND other.jid=d.jid)`,
		accountID, deviceID, operationID, jid, fingerprint)
	if err != nil {
		return err
	}
	if ct.RowsAffected() != 1 {
		return ErrDeviceDeletionChanged // Duplicate event, new owner or already finished.
	}
	return nil
}
