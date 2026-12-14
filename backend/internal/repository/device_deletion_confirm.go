package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

// ConfirmUnlinkedDevice is a separate, administrator-confirmed local action.
// The caller has collected the administrator's statement about the phone.
// A transport failure alone never authorizes this path or proves remote logout.
func (r *DeviceRepository) ConfirmUnlinkedDevice(ctx context.Context, accountID, deviceID, operationID, actorID uuid.UUID, attempts int,
	verify func(jid string, fingerprint string, registrationID uint32, noisePrivate, identityPrivate []byte) bool,
) (*domain.DeviceDeletionResult, error) {
	if accountID == uuid.Nil || deviceID == uuid.Nil || operationID == uuid.Nil || actorID == uuid.Nil ||
		attempts < domain.MaxAutomaticDeletionAttempts || verify == nil {
		return nil, ErrDeviceDeletionChanged
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	// Lock the current membership through commit. A global role or a cached
	// claim cannot substitute for an active administrator in this account.
	var authorized bool
	err = tx.QueryRow(ctx, `SELECT TRUE FROM user_accounts ua
		JOIN users u ON u.id=ua.user_id JOIN accounts a ON a.id=ua.account_id
		WHERE ua.account_id=$1 AND ua.user_id=$2 AND ua.role IN ('admin','super_admin')
		AND u.is_active AND a.is_active FOR SHARE OF ua,u,a`, accountID, actorID).Scan(&authorized)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrDeviceDeletionChanged
	}
	if err != nil {
		return nil, err
	}
	if err = lockDeviceResource(ctx, tx, deviceID); err != nil {
		return nil, err
	}
	var jid string
	err = tx.QueryRow(ctx, `SELECT COALESCE(jid,'') FROM devices WHERE account_id=$1 AND id=$2`, accountID, deviceID).Scan(&jid)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrDeviceNotFound
	}
	if err != nil {
		return nil, err
	}
	if jid == "" {
		return nil, ErrDeviceSessionConflict
	}
	if err = lockDeviceSession(ctx, tx, jid); err != nil {
		return nil, err
	}
	// Revalidate after both reservations, including a concurrent retry or
	// worker claim. Only a recorded, paused failure can be confirmed.
	var fingerprint, code string
	err = tx.QueryRow(ctx, `SELECT COALESCE(delete_session_fingerprint,''),COALESCE(delete_last_error_code,'')
		FROM devices WHERE account_id=$1 AND id=$2 AND delete_operation_id=$3 AND delete_attempts=$4
		AND jid=$5::varchar AND provider='whatsapp_web' AND status='deleting' AND delete_phase='pending'
		AND delete_lease_token IS NULL AND delete_lease_until IS NULL AND delete_next_attempt_at IS NULL
		FOR UPDATE`, accountID, deviceID, operationID, attempts, jid).Scan(&fingerprint, &code)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrDeviceDeletionChanged
	}
	if err != nil {
		return nil, err
	}
	if !domain.IsConfirmableDeletionError(code) {
		return nil, ErrDeviceDeletionChanged
	}
	if fingerprint == "" {
		return nil, ErrDeviceSessionConflict
	}

	// Whatsmeow keys are global by full companion JID. Fetch them only for
	// the locked, uniquely owned row and hold that exact store until commit.
	var registrationID uint32
	var noise, identity []byte
	err = tx.QueryRow(ctx, `SELECT w.registration_id,w.noise_key,w.identity_key
		FROM devices d JOIN whatsmeow_device w ON w.jid=d.jid
		WHERE d.account_id=$1 AND d.id=$2 AND d.delete_operation_id=$3
		AND NOT EXISTS (SELECT 1 FROM devices other WHERE other.id<>d.id AND other.jid=d.jid)
		FOR UPDATE OF w`, accountID, deviceID, operationID).Scan(&registrationID, &noise, &identity)
	defer clear(noise)
	defer clear(identity)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrDeviceSessionConflict
	}
	if err != nil {
		return nil, err
	}
	if len(noise) != 32 || len(identity) != 32 || !verify(jid, fingerprint, registrationID, noise, identity) {
		return nil, ErrDeviceSessionConflict
	}

	// Same parent row and cascades as sqlstore.DeleteDevice, inside this
	// transaction so a failed device delete or audit also restores the store.
	tag, err := tx.Exec(ctx, `DELETE FROM whatsmeow_device w USING devices d
		WHERE d.account_id=$1 AND d.id=$2 AND d.delete_operation_id=$3 AND w.jid=d.jid`, accountID, deviceID, operationID)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() != 1 {
		return nil, ErrDeviceSessionConflict
	}
	tag, err = tx.Exec(ctx, `DELETE FROM devices WHERE account_id=$1 AND id=$2 AND delete_operation_id=$3`, accountID, deviceID, operationID)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() != 1 {
		return nil, ErrDeviceDeletionChanged
	}
	if _, err = tx.Exec(ctx, `INSERT INTO crm_audit_events
		(account_id,category,action,actor_type,actor_user_id,source,correlation_id,metadata)
		VALUES ($1,'device_deletion','local_removal_confirmed','user',$2,'devices',$3,
			jsonb_build_object('device_id',$4::uuid,'attempts',$5::int,'error_code',$6::text))`,
		accountID, actorID, operationID, deviceID, attempts, code); err != nil {
		return nil, err
	}
	result := &domain.DeviceDeletionResult{DeviceID: deviceID, OperationID: operationID, DeletionStatus: "completed", CleanupScope: "local"}
	if err = deviceDeletionCounts(ctx, tx, accountID, result); err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return result, nil
}
