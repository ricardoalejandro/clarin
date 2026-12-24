package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// The worker only learns about current jobs. Neither the companion fingerprint
// nor a provider address is copied into the queue. The database generation
// survives a reconnect but changes on replacement of the authenticated session.
const privateHistoryScope = `
 SELECT d.account_id,d.id AS device_id,e.id AS epoch_id,e.owner_id,s.session_generation
 FROM devices d
 JOIN whatsapp_device_owner_epochs e ON e.account_id=d.account_id AND e.device_id=d.id
    AND e.ended_at IS NULL AND e.session_fingerprint=$3
 JOIN whatsapp_identity_scopes s ON s.account_id=d.account_id AND s.device_id=d.id
    AND s.session_fingerprint=e.session_fingerprint
 WHERE d.account_id=$1 AND d.id=$2 AND d.status='connected' AND d.receive_messages
   AND d.delete_operation_id IS NULL AND coalesce(nullif(d.provider,''),'whatsapp_web')='whatsapp_web'
`

const privateHistoryScopeJoin = `j.account_id=a.account_id AND j.device_id=a.device_id
 AND j.epoch_id=a.epoch_id AND j.owner_id=a.owner_id AND j.session_generation=a.session_generation`
const privateHistoryOutstanding = `j.state IN ('pending','running','retry','project','publishing')`

// QueuePrivateHistory uses the same broad filter as PrivateHistoryCandidates.
// The root state_version advances on message insertion. A repeated provider
// page adds nothing, but additional evidence can reopen an insufficient case.
func (r *ChatRepository) QueuePrivateHistory(ctx context.Context, account, device uuid.UUID, seen []uuid.UUID) (candidates, queued int, err error) {
	fp, _ := ctx.Value(companionSessionKey{}).(string)
	if fp == "" {
		return 0, 0, ErrWhatsAppIdentitySessionChanged
	}
	if len(seen) == 0 {
		return 0, 0, nil
	}
	var active bool
	err = r.db.QueryRow(ctx, `WITH active AS (`+privateHistoryScope+` FOR SHARE OF d,e,s),
 candidates AS (
   SELECT c.id,c.state_version,c.whatsapp_owner_id FROM chats c
   JOIN active a ON a.owner_id=c.whatsapp_owner_id AND a.account_id=c.account_id AND a.device_id=c.device_id
   `+privateHistoryCandidateFilter+` AND c.id=ANY($4::uuid[])
 ), queued AS (
   INSERT INTO whatsapp_private_history_jobs(account_id,device_id,epoch_id,session_generation,owner_id,chat_id,evidence_version)
   SELECT a.account_id,a.device_id,a.epoch_id,a.session_generation,a.owner_id,c.id,c.state_version
   FROM candidates c JOIN active a ON a.owner_id=c.whatsapp_owner_id
   ORDER BY c.id ON CONFLICT DO NOTHING RETURNING chat_id
 )
 SELECT EXISTS(SELECT FROM active),(SELECT count(*) FROM candidates),(SELECT count(*) FROM queued)`,
		account, device, fp, seen).Scan(&active, &candidates, &queued)
	if err == nil && !active {
		err = ErrWhatsAppIdentitySessionChanged
	}
	return
}

// Claim one review or one batch of cheap view refreshes. Each claim has a
// fresh token and is visible immediately. A crashed process cannot strand a
// row. A late worker cannot acknowledge a replacement worker's lease.
func (r *ChatRepository) ClaimPrivateHistory(ctx context.Context, account, device uuid.UUID, project bool) (uuid.UUID, []uuid.UUID, error) {
	fp, _ := ctx.Value(companionSessionKey{}).(string)
	if fp == "" {
		return uuid.Nil, nil, ErrWhatsAppIdentitySessionChanged
	}
	token := uuid.New()
	rows, err := r.db.Query(ctx, `WITH active AS (`+privateHistoryScope+`), due AS (
   SELECT j.ctid FROM whatsapp_private_history_jobs j JOIN active a ON `+privateHistoryScopeJoin+`
   WHERE `+privateHistoryOutstanding+` AND j.next_attempt_at<=now()
     AND (j.state IN ('project','publishing'))=$4::boolean
   ORDER BY j.next_attempt_at,j.chat_id,j.evidence_version LIMIT (CASE WHEN $4 THEN 32 ELSE 1 END)
   FOR UPDATE OF j SKIP LOCKED
 )
 UPDATE whatsapp_private_history_jobs j
 SET lease_id=$5, state=CASE WHEN $4 THEN 'publishing' ELSE 'running' END,
     attempts=attempts+CASE WHEN $4 THEN 0 ELSE 1 END,
     projection_attempts=projection_attempts+CASE WHEN $4 THEN 1 ELSE 0 END,
     updated_at=now(),next_attempt_at=now()+interval '45 seconds'
 FROM due WHERE j.account_id=$1 AND j.device_id=$2 AND j.ctid=due.ctid RETURNING j.chat_id`, account, device, fp, project, token)
	if err != nil {
		return uuid.Nil, nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil || len(ids) == 0 {
		return uuid.Nil, nil, err
	}
	return token, ids, nil
}

// The certified link, message aliases and durable request to refresh the
// projection commit together. Never hold a DB transaction during publication.
func (r *ChatRepository) RunPrivateHistory(ctx context.Context, account, device, token uuid.UUID, pn, lid string) (string, error) {
	fp, _ := ctx.Value(companionSessionKey{}).(string)
	if fp == "" || token == uuid.Nil {
		return "", ErrWhatsAppIdentitySessionChanged
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	// A busy historical source must not monopolize the peer advisory lock
	// needed by a concurrent live message for this device.
	if _, err = tx.Exec(ctx, `SET LOCAL lock_timeout = '2s'`); err != nil {
		return "", err
	}
	if err = lockWhatsAppIdentityScope(ctx, tx, account, device); err != nil {
		return "", err
	}
	var chat uuid.UUID
	err = tx.QueryRow(ctx, `WITH active AS (`+privateHistoryScope+` FOR SHARE OF d,e,s)
 SELECT j.chat_id FROM whatsapp_private_history_jobs j JOIN active a ON `+privateHistoryScopeJoin+`
 WHERE j.account_id=$1 AND j.device_id=$2 AND j.lease_id=$4 AND j.state='running'
   AND j.next_attempt_at>clock_timestamp() FOR UPDATE OF j`, account, device, fp, token).Scan(&chat)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrWhatsAppIdentitySessionChanged
	}
	if err != nil {
		return "", err
	}
	result, err := recoverPrivateHistoryTx(ctx, tx, account, device, chat, pn, lid)
	if err != nil {
		return "", err
	}
	if result == "recovered" {
		result = "project"
	}
	tag, err := tx.Exec(ctx, `UPDATE whatsapp_private_history_jobs
 SET state=$4,lease_id=NULL,next_attempt_at=now(),updated_at=now(),last_error_code=''
 WHERE account_id=$1 AND device_id=$2 AND lease_id=$3 AND state='running' AND next_attempt_at>clock_timestamp()`, account, device, token, result)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() != 1 {
		return "", ErrWhatsAppIdentitySessionChanged
	}
	return result, tx.Commit(ctx)
}

// FinishPrivateHistory handles only failed reviews or projection completions.
// A failed refresh never returns to evidence review. Reasons are coarse,
// intentionally excluding database, message and provider data.
func (r *ChatRepository) FinishPrivateHistory(ctx context.Context, account, device, token uuid.UUID, cause error) error {
	fp, _ := ctx.Value(companionSessionKey{}).(string)
	if fp == "" || token == uuid.Nil {
		return ErrWhatsAppIdentitySessionChanged
	}
	code := ""
	var dbErr *pgconn.PgError
	switch {
	case errors.Is(cause, ErrWhatsAppIdentitySessionChanged):
		code = "session_changed"
	case errors.Is(cause, context.DeadlineExceeded):
		code = "timeout"
	case errors.As(cause, &dbErr) && dbErr.Code == "55P03":
		code = "lock_timeout"
	case cause != nil:
		code = "unavailable"
	}
	tag, err := r.db.Exec(ctx, `WITH active AS (`+privateHistoryScope+` FOR SHARE OF d,e,s)
 UPDATE whatsapp_private_history_jobs j
 SET state=CASE WHEN $5='session_changed' THEN 'expired'
     WHEN $5='' THEN 'recovered'
     WHEN j.state='publishing' THEN CASE WHEN j.projection_attempts>=5 THEN 'projection_failed' ELSE 'project' END
     WHEN j.attempts>=5 THEN 'failed' ELSE 'retry' END,
   last_error_code=$5,updated_at=now(),lease_id=NULL,
   next_attempt_at=now()+interval '5 seconds' * (1 << least(5,CASE WHEN j.state='publishing' THEN j.projection_attempts ELSE j.attempts END - 1))
 FROM active a WHERE `+privateHistoryScopeJoin+` AND j.lease_id=$4
 AND j.next_attempt_at>clock_timestamp() AND (j.state='publishing' OR (j.state='running' AND $5<>''))`, account, device, fp, token, code)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrWhatsAppIdentitySessionChanged
	}
	return nil
}

// Retire incomplete work from older identities only when called by the
// CURRENT generation. Sleep until a retry becomes due, or indefinitely if
// there's no pending work. An enqueue wakes the worker without polling.
func (r *ChatRepository) PrivateHistoryDelay(ctx context.Context, account, device uuid.UUID) (time.Duration, error) {
	fp, _ := ctx.Value(companionSessionKey{}).(string)
	if fp == "" {
		return 0, ErrWhatsAppIdentitySessionChanged
	}
	var millis int64
	err := r.db.QueryRow(ctx, `WITH active AS (`+privateHistoryScope+` FOR SHARE OF d,e,s),
 retired AS (
   UPDATE whatsapp_private_history_jobs j SET state='expired',last_error_code='session_changed',
     lease_id=NULL,updated_at=now() FROM active a WHERE j.account_id=a.account_id AND j.device_id=a.device_id
     AND `+privateHistoryOutstanding+` AND NOT (`+privateHistoryScopeJoin+`)
 )
 SELECT CASE WHEN min(j.next_attempt_at) IS NULL THEN 0
 ELSE greatest(100,ceil(1000*extract(epoch FROM min(j.next_attempt_at)-now())))::bigint END
 FROM whatsapp_private_history_jobs j JOIN active a ON `+privateHistoryScopeJoin+`
 WHERE `+privateHistoryOutstanding, account, device, fp).Scan(&millis)
	return time.Duration(millis) * time.Millisecond, err
}
