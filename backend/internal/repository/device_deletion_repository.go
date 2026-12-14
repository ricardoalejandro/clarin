package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
)

var (
	ErrDeviceCommitUnknown       = errors.New("no se pudo confirmar el registro de la eliminación")
	ErrDeviceNotFound            = errors.New("dispositivo no encontrado")
	ErrDeviceDeleting            = errors.New("el dispositivo se está eliminando")
	ErrDeviceSessionConflict     = errors.New("la sesión pertenece a otro dispositivo o cambió")
	ErrDeviceDeletionLeaseLost   = errors.New("device deletion lease lost")
	ErrDeviceDeletionChanged     = errors.New("device deletion operation changed")
	ErrDeviceDeletionUnsupported = errors.New("este proveedor no admite baja de WhatsApp Web")
)

func (r *DeviceRepository) ValidateSessionOwner(ctx context.Context, accountID, deviceID uuid.UUID, jid string) error {
	var valid bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM devices d WHERE d.account_id=$1 AND d.id=$2 AND d.delete_operation_id IS NULL AND (COALESCE(d.jid,'')='' OR d.jid=$3::varchar) AND NOT EXISTS(SELECT 1 FROM devices other WHERE other.id<>d.id AND other.jid=$3::varchar))`, accountID, deviceID, jid).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return ErrDeviceSessionConflict
	}
	return nil
}

func (r *DeviceRepository) WithSessionReservation(ctx context.Context, accountID, deviceID uuid.UUID, jid string, action func(context.Context) error) error {
	conn, err := r.db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err = conn.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended($1::text,71128))`, deviceID.String()); err != nil {
		return err
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if _, unlockErr := conn.Exec(unlockCtx, `SELECT pg_advisory_unlock(hashtextextended($1::text,71128))`, deviceID.String()); unlockErr != nil {
			_ = conn.Conn().Close(context.Background())
		}
	}()
	if _, err = conn.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended($1::text,71127))`, jid); err != nil {
		return err
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if _, unlockErr := conn.Exec(unlockCtx, `SELECT pg_advisory_unlock(hashtextextended($1::text,71127))`, jid); unlockErr != nil {
			// Do not return a connection with a session lock to the shared pool.
			_ = conn.Conn().Close(context.Background())
		}
	}()
	if err = r.ValidateSessionOwner(ctx, accountID, deviceID, jid); err != nil {
		return err
	}
	return action(ctx)
}

// RememberPairedSession is called while WithSessionReservation and the pool's
// resource lock are held. Pairing must bind the exact companion before its
// store Save returns: whatsmeow sends the remote pairing ACK only after Save.
func (r *DeviceRepository) RememberPairedSession(ctx context.Context, accountID, deviceID uuid.UUID, jid string) error {
	ct, err := r.db.Exec(ctx, `UPDATE devices SET jid=$3::varchar,updated_at=NOW() WHERE account_id=$1 AND id=$2 AND delete_operation_id IS NULL AND (COALESCE(jid,'')='' OR jid=$3::varchar)`, accountID, deviceID, jid)
	if err != nil {
		return err
	}
	if ct.RowsAffected() != 1 {
		return ErrDeviceSessionConflict
	}
	return nil
}

// DeviceDeletion is an internal lease. Never serialize session identity.
type DeviceDeletion struct {
	DeviceID, AccountID, OperationID, LeaseToken uuid.UUID
	JID, Fingerprint, Phase                      string
	Attempts                                     int
	checkpointed                                 bool // Worker acknowledged this attempt before scheduling a storage retry.
}

func (r *DeviceRepository) Active(ctx context.Context, accountID, deviceID uuid.UUID) error {
	var owner uuid.UUID
	var deleting bool
	err := r.db.QueryRow(ctx, `SELECT account_id,delete_operation_id IS NOT NULL FROM devices WHERE id=$1`, deviceID).Scan(&owner, &deleting)
	if err == pgx.ErrNoRows || (err == nil && accountID != uuid.Nil && owner != accountID) {
		return ErrDeviceNotFound
	}
	if err != nil {
		return err
	}
	if deleting {
		return ErrDeviceDeleting
	}
	return nil
}

func lockDeviceSession(ctx context.Context, tx pgx.Tx, jid string) error {
	if jid == "" {
		return nil
	}
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text,71127))`, jid)
	return err
}

func lockDeviceResource(ctx context.Context, tx pgx.Tx, deviceID uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text,71128))`, deviceID.String())
	return err
}

// BindSession and deletion use the same full companion-JID reservation. A
// pairing callback cannot revive a tombstone or replace its cleanup target.
func (r *DeviceRepository) BindSession(ctx context.Context, id uuid.UUID, jid, phone string) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = lockDeviceResource(ctx, tx, id); err != nil {
		return err
	}
	if err = lockDeviceSession(ctx, tx, jid); err != nil {
		return err
	}
	var deleting bool
	if err = tx.QueryRow(ctx, `SELECT delete_operation_id IS NOT NULL FROM devices WHERE id=$1 FOR UPDATE`, id).Scan(&deleting); err == pgx.ErrNoRows {
		return ErrDeviceNotFound
	} else if err != nil {
		return err
	}
	if deleting {
		return ErrDeviceDeleting
	}
	var reserved bool
	if jid != "" {
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM devices WHERE id<>$1 AND jid=$2::varchar)`, id, jid).Scan(&reserved); err != nil {
			return err
		}
	}
	if reserved {
		return ErrDeviceSessionConflict
	}
	_, err = tx.Exec(ctx, `UPDATE devices SET jid=$1::varchar,phone=$2,status=$3,qr_code=NULL,delete_session_fingerprint=NULL,last_seen_at=NOW(),updated_at=NOW() WHERE id=$4 AND delete_operation_id IS NULL`, jid, phone, domain.DeviceStatusConnected, id)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// PendingDeletion reads only a committed tombstone. Operation identity and
// account counts share one MVCC statement snapshot, without waiting for a
// cleanup worker's JID reservation or Device/FK locks. A completion just after
// this snapshot is reconciled by its event and the next canonical GET.
func (r *DeviceRepository) PendingDeletion(ctx context.Context, accountID, deviceID uuid.UUID) (*domain.DeviceDeletionResult, error) {
	result := &domain.DeviceDeletionResult{DeletionStatus: "pending"}
	var operationID *uuid.UUID
	var phase *string
	err := r.db.QueryRow(ctx, `SELECT d.id,d.delete_operation_id,d.delete_next_attempt_at,d.delete_last_error_code,d.delete_phase,
	 (SELECT COUNT(*) FROM devices WHERE account_id=$1),
	 (SELECT COUNT(*) FROM devices WHERE account_id=$1 AND delete_operation_id IS NULL)
	 FROM devices d WHERE d.account_id=$1 AND d.id=$2`, accountID, deviceID).Scan(&result.DeviceID, &operationID, &result.NextRetryAt, &result.ErrorCode, &phase, &result.DevicesTotal, &result.DevicesAvailable)
	if err == pgx.ErrNoRows {
		return nil, ErrDeviceNotFound
	}
	if err != nil {
		return nil, err
	}
	if operationID == nil {
		return nil, nil
	}
	result.OperationID = *operationID
	if phase != nil && *phase == "local_detached" {
		result.CleanupScope = "local"
	}
	return result, nil
}

func (r *DeviceRepository) BeginDeletion(ctx context.Context, accountID, deviceID uuid.UUID, expectedJID, fingerprint string) (*domain.DeviceDeletionResult, error) {
	if pending, err := r.PendingDeletion(ctx, accountID, deviceID); err != nil || pending != nil {
		return pending, err
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err = lockDeviceResource(ctx, tx, deviceID); err != nil {
		return nil, err
	}
	if err = lockDeviceSession(ctx, tx, expectedJID); err != nil {
		return nil, err
	}
	var jid, status, revokedFingerprint string
	var op *uuid.UUID
	var next *time.Time
	var errorCode *string
	if err = tx.QueryRow(ctx, `SELECT COALESCE(jid,''),COALESCE(status,''),delete_operation_id,delete_next_attempt_at,delete_last_error_code,COALESCE(delete_session_fingerprint,'') FROM devices WHERE account_id=$1 AND id=$2 FOR UPDATE`, accountID, deviceID).Scan(&jid, &status, &op, &next, &errorCode, &revokedFingerprint); err == pgx.ErrNoRows {
		return nil, ErrDeviceNotFound
	} else if err != nil {
		return nil, err
	}
	result := &domain.DeviceDeletionResult{DeviceID: deviceID, DeletionStatus: "pending", NextRetryAt: next, ErrorCode: errorCode}
	if op != nil {
		result.OperationID = *op
		if err = deviceDeletionCounts(ctx, tx, accountID, result); err != nil {
			return nil, err
		}
		return result, tx.Commit(ctx)
	}
	if jid != expectedJID {
		return nil, ErrDeviceSessionConflict
	}
	var collision bool
	if jid != "" {
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM devices WHERE id<>$1 AND jid=$2::varchar)`, deviceID, jid).Scan(&collision); err != nil {
			return nil, err
		}
	}
	if collision {
		return nil, ErrDeviceSessionConflict
	}
	result.OperationID = uuid.New()
	// Epoch ownership survives both the temporary tombstone and the final
	// device DELETE. Historical Message.device_id remains untouched.
	if _, err = tx.Exec(ctx, `UPDATE whatsapp_device_owner_epochs SET ended_at=NOW() WHERE account_id=$1 AND device_id=$2 AND ended_at IS NULL`, accountID, deviceID); err != nil {
		return nil, err
	}
	phase := "pending"
	if jid == "" {
		phase = "local_detached"
	} else if status == domain.DeviceStatusLoggedOut && revokedFingerprint != "" {
		// Revocation may have cleared the store before the HTTP request.
		// A stale status alone never proves that a replacement was revoked.
		if fingerprint != "" && fingerprint != revokedFingerprint {
			return nil, ErrDeviceSessionConflict
		}
		fingerprint = revokedFingerprint
		phase = "remote_unlinked"
	}
	if _, err = tx.Exec(ctx, `UPDATE devices SET status='deleting',qr_code=NULL,receive_messages=false,delete_operation_id=$1,delete_phase=$2::text,delete_requested_at=NOW(),delete_session_fingerprint=$3::text,delete_attempts=0,delete_next_attempt_at=NOW(),delete_last_error_code=NULL,updated_at=NOW() WHERE account_id=$4 AND id=$5`, result.OperationID, phase, fingerprint, accountID, deviceID); err != nil {
		return nil, err
	}
	ct, err := tx.Exec(ctx, `UPDATE contacts SET device_id=NULL,updated_at=NOW() WHERE account_id=$1 AND device_id=$2`, accountID, deviceID)
	if err != nil {
		return nil, err
	}
	result.ContactsDetached = ct.RowsAffected()
	ct, err = tx.Exec(ctx, `UPDATE chats SET device_id=NULL,updated_at=NOW(),binding_revision=binding_revision+1,binding_state='pending' WHERE account_id=$1 AND device_id=$2`, accountID, deviceID)
	if err != nil {
		return nil, err
	}
	result.ChatsDetached = ct.RowsAffected()
	if err = deviceDeletionCounts(ctx, tx, accountID, result); err != nil {
		return nil, err
	}
	// Before Commit, a timeout is a definitive rejection. Once PostgreSQL
	// may have seen COMMIT, only a fresh read can confirm the outcome.
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, errors.Join(ErrDeviceCommitUnknown, err)
	}
	return result, nil
}

func deviceDeletionCounts(ctx context.Context, tx pgx.Tx, accountID uuid.UUID, result *domain.DeviceDeletionResult) error {
	return tx.QueryRow(ctx, `SELECT COUNT(*),COUNT(*) FILTER(WHERE delete_operation_id IS NULL) FROM devices WHERE account_id=$1`, accountID).Scan(&result.DevicesTotal, &result.DevicesAvailable)
}

func (r *DeviceRepository) ClaimDeletion(ctx context.Context) (*DeviceDeletion, error) {
	job := &DeviceDeletion{LeaseToken: uuid.New()}
	err := r.db.QueryRow(ctx, `WITH candidate AS (
	 SELECT id FROM devices WHERE delete_operation_id IS NOT NULL AND delete_next_attempt_at<=NOW()
	 AND (delete_attempts<$2 OR delete_last_error_code IS NULL)
	 AND (delete_lease_until IS NULL OR delete_lease_until<NOW()) ORDER BY delete_next_attempt_at,id FOR UPDATE SKIP LOCKED LIMIT 1
	) UPDATE devices d SET delete_lease_token=$1,delete_lease_until=NOW()+INTERVAL '120 seconds',delete_attempts=delete_attempts+1,delete_last_error_code=NULL
	 FROM candidate c WHERE d.id=c.id RETURNING d.id,d.account_id,d.delete_operation_id,COALESCE(d.jid,''),COALESCE(d.delete_session_fingerprint,''),d.delete_phase,d.delete_attempts`, job.LeaseToken, domain.MaxAutomaticDeletionAttempts).Scan(&job.DeviceID, &job.AccountID, &job.OperationID, &job.JID, &job.Fingerprint, &job.Phase, &job.Attempts)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return job, err
}

func (r *DeviceRepository) VerifyDeletion(ctx context.Context, job *DeviceDeletion) error {
	var valid bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM devices d WHERE d.account_id=$1 AND d.id=$2 AND d.delete_operation_id=$3 AND d.delete_lease_token=$4 AND d.delete_lease_until>NOW() AND COALESCE(d.jid,'')=$5::text AND COALESCE(d.delete_session_fingerprint,'')=$6::text AND d.delete_phase=$7::text AND NOT EXISTS(SELECT 1 FROM devices other WHERE other.id<>d.id AND other.jid=d.jid AND COALESCE(d.jid,'')<>''))`, job.AccountID, job.DeviceID, job.OperationID, job.LeaseToken, job.JID, job.Fingerprint, job.Phase).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return ErrDeviceDeletionLeaseLost
	}
	return nil
}

func (r *DeviceRepository) CheckpointUnlinked(ctx context.Context, job *DeviceDeletion) error {
	ct, err := r.db.Exec(ctx, `UPDATE devices SET delete_phase='remote_unlinked',delete_last_error_code=NULL WHERE account_id=$1 AND id=$2 AND delete_operation_id=$3 AND delete_lease_token=$4 AND delete_lease_until>NOW() AND COALESCE(jid,'')=$5::text AND COALESCE(delete_session_fingerprint,'')=$6::text`, job.AccountID, job.DeviceID, job.OperationID, job.LeaseToken, job.JID, job.Fingerprint)
	if err != nil {
		return err
	}
	if ct.RowsAffected() != 1 {
		return ErrDeviceDeletionLeaseLost
	}
	job.checkpointed = true
	return nil
}

// CheckpointLocalDetachment records local-only cleanup, never remote logout.
// The worker supplies its reserved connection so the same full companion-JID
// fence remains held across the store read, this proof and finalization.
func (r *DeviceRepository) CheckpointLocalDetachment(ctx context.Context, job *DeviceDeletion, conn *pgxpool.Conn) error {
	// If the operation began with saved credentials, a missing store is
	// not proof of revocation. Require the remote checkpoint instead.
	if conn == nil || job.JID == "" || job.Fingerprint != "" {
		return ErrDeviceSessionConflict
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = lockDeviceSession(ctx, tx, job.JID); err != nil {
		return err
	}
	ct, err := tx.Exec(ctx, `UPDATE devices d SET delete_phase='local_detached',delete_last_error_code=NULL
	 WHERE d.account_id=$1 AND d.id=$2 AND d.delete_operation_id=$3 AND d.delete_lease_token=$4 AND d.delete_lease_until>NOW()
	 AND COALESCE(d.jid,'')=$5::text AND COALESCE(d.delete_session_fingerprint,'')=$6::text
	 AND d.delete_phase IN ('pending','local_detached')
	 AND NOT EXISTS(SELECT 1 FROM devices other WHERE other.id<>d.id AND other.jid=d.jid)
	 AND NOT EXISTS(SELECT 1 FROM whatsmeow_device session WHERE session.jid=$5::text)`, job.AccountID, job.DeviceID, job.OperationID, job.LeaseToken, job.JID, job.Fingerprint)
	if err != nil {
		return err
	}
	if ct.RowsAffected() != 1 {
		return ErrDeviceSessionConflict
	}
	return tx.Commit(ctx)
}

func (r *DeviceRepository) Unlinked(ctx context.Context, job *DeviceDeletion) error {
	var unlinked bool
	if err := r.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM devices WHERE account_id=$1 AND id=$2 AND delete_operation_id=$3 AND delete_lease_token=$4 AND delete_phase='remote_unlinked' AND delete_lease_until>NOW())`, job.AccountID, job.DeviceID, job.OperationID, job.LeaseToken).Scan(&unlinked); err != nil {
		return err
	}
	if !unlinked {
		return ErrDeviceDeletionLeaseLost
	}
	return nil
}

func (r *DeviceRepository) RetryDeletion(ctx context.Context, job *DeviceDeletion, next time.Time, code string) error {
	// NULL keeps the tombstone, quota and checkpoint intact while the worker
	// waits for a deliberate retry. A stale lease cannot pause the next attempt.
	var scheduled *time.Time
	if !next.IsZero() {
		scheduled = &next
	}
	// An external revocation can advance a pending job while this worker
	// owns the JID reservation. Release that lease and let a new claim finish
	// the local work immediately. Never pause on the obsolete provider error.
	reconcile := job.Phase == "pending" && !job.checkpointed
	ct, err := r.db.Exec(ctx, `UPDATE devices SET delete_lease_token=NULL,delete_lease_until=NULL,
		delete_next_attempt_at=CASE WHEN $7::boolean AND delete_phase='remote_unlinked' THEN NOW() ELSE $5::timestamptz END,
		delete_last_error_code=CASE WHEN $7::boolean AND delete_phase='remote_unlinked' THEN NULL ELSE NULLIF($6::text,'') END
		WHERE account_id=$1 AND id=$2 AND delete_operation_id=$3 AND delete_lease_token=$4 AND delete_lease_until>NOW()`,
		job.AccountID, job.DeviceID, job.OperationID, job.LeaseToken, scheduled, code, reconcile)
	if err != nil {
		return err
	}
	if ct.RowsAffected() != 1 {
		return ErrDeviceDeletionLeaseLost
	}
	return nil
}

// RequestDeletionRetry only moves the matching failed attempt to the front
// of the queue. Duplicate clicks cannot take a lease or replay a newer failure.
func (r *DeviceRepository) RequestDeletionRetry(ctx context.Context, accountID, deviceID, operationID uuid.UUID, attempts int) error {
	ct, err := r.db.Exec(ctx, `UPDATE devices SET delete_next_attempt_at=NOW(),delete_last_error_code=NULL
		WHERE account_id=$1 AND id=$2 AND delete_operation_id=$3 AND delete_attempts=$4
		AND COALESCE(NULLIF(provider,''),'whatsapp_web')='whatsapp_web'
		AND delete_last_error_code IS NOT NULL AND (delete_lease_until IS NULL OR delete_lease_until<=NOW())`,
		accountID, deviceID, operationID, attempts)
	if err != nil || ct.RowsAffected() == 1 {
		return err
	}
	// An accepted operation may already have been claimed by another worker.
	// Reading its committed state must not wait on a finalization row lock.
	var accepted bool
	err = r.db.QueryRow(ctx, `SELECT COALESCE(delete_operation_id=$3 AND
		((delete_last_error_code IS NULL AND delete_next_attempt_at IS NOT NULL) OR delete_lease_until>NOW()),false)
		FROM devices WHERE account_id=$1 AND id=$2 AND COALESCE(NULLIF(provider,''),'whatsapp_web')='whatsapp_web'`,
		accountID, deviceID, operationID).Scan(&accepted)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrDeviceNotFound
	}
	if err != nil {
		return err
	}
	if !accepted {
		return ErrDeviceDeletionChanged
	}
	return nil
}

func (r *DeviceRepository) FinishDeletion(ctx context.Context, job *DeviceDeletion) (*domain.DeviceDeletionResult, error) {
	return r.finishDeletion(ctx, job, nil)
}

func (r *DeviceRepository) FinishLocalDeletion(ctx context.Context, job *DeviceDeletion, conn *pgxpool.Conn) (*domain.DeviceDeletionResult, error) {
	if conn == nil {
		return nil, ErrDeviceSessionConflict
	}
	return r.finishDeletion(ctx, job, conn)
}

func (r *DeviceRepository) finishDeletion(ctx context.Context, job *DeviceDeletion, reserved *pgxpool.Conn) (*domain.DeviceDeletionResult, error) {
	var tx pgx.Tx
	var err error
	if reserved == nil {
		tx, err = r.db.Begin(ctx)
	} else {
		tx, err = reserved.Begin(ctx)
	}
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if reserved != nil {
		if err = lockDeviceSession(ctx, tx, job.JID); err != nil {
			return nil, err
		}
	}
	var found uuid.UUID
	var phase string
	if err = tx.QueryRow(ctx, `SELECT id,delete_phase FROM devices WHERE account_id=$1 AND id=$2 AND delete_operation_id=$3 AND delete_lease_token=$4 AND delete_phase IN ('remote_unlinked','local_detached') AND delete_lease_until>NOW() AND COALESCE(jid,'')=$5::text AND COALESCE(delete_session_fingerprint,'')=$6::text AND NOT EXISTS(SELECT 1 FROM devices other WHERE other.id<>devices.id AND other.jid=devices.jid AND COALESCE(devices.jid,'')<>'') FOR UPDATE`, job.AccountID, job.DeviceID, job.OperationID, job.LeaseToken, job.JID, job.Fingerprint).Scan(&found, &phase); err == pgx.ErrNoRows {
		return nil, ErrDeviceDeletionLeaseLost
	} else if err != nil {
		return nil, err
	}
	if phase == "local_detached" {
		if reserved == nil || job.Fingerprint != "" {
			return nil, ErrDeviceSessionConflict
		}
		if job.JID != "" {
			var exists bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM whatsmeow_device WHERE jid=$1::text)`, job.JID).Scan(&exists); err != nil {
				return nil, err
			}
			if exists {
				return nil, ErrDeviceSessionConflict
			}
		}
	}
	// Status inventory is reconciled by the existing durable periodic media GC;
	// Contact/chat/message objects are preserved and never deleted here.
	if _, err = tx.Exec(ctx, `DELETE FROM devices WHERE account_id=$1 AND id=$2`, job.AccountID, job.DeviceID); err != nil {
		return nil, err
	}
	result := &domain.DeviceDeletionResult{DeviceID: job.DeviceID, OperationID: job.OperationID, DeletionStatus: "completed"}
	result.CleanupScope = "remote"
	if phase == "local_detached" || job.JID == "" {
		result.CleanupScope = "local"
	}
	if err = deviceDeletionCounts(ctx, tx, job.AccountID, result); err != nil {
		return nil, err
	}
	return result, tx.Commit(ctx)
}
