package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// CloudSync owns the two one-shot Meta requests independently of the inbox.
// A new OAuth code or a server restart does not imply a new enrolment.
type CloudSync struct{ DB *pgxpool.Pool }

type CloudSyncStatus struct {
	DeviceID  uuid.UUID `json:"device_id"`
	Lifecycle string    `json:"lifecycle"`
	Deadline  time.Time `json:"deadline"`
	Kind      string    `json:"kind"`
	State     string    `json:"state"`
	Progress  int       `json:"progress"`
	Received  int64     `json:"received"`
	Skipped   int64     `json:"skipped"`
	Errors    int       `json:"errors"`
	Pending   int       `json:"pending"`
}
type CloudSyncJob struct {
	ID, Account, Device, Generation, Lease uuid.UUID
	Kind, Fingerprint                      string
	Payload                                []byte
	Attempts                               int
}
type CloudImportStats struct {
	Received, Skipped int
	Progress          int
	Declined          bool
}

// Existing Cloud lines can predate the sync ledger. Use the device UUID for
// their original generation so the first receipt or import only materializes
// the existing binding. A fresh enrolment or a new grant after offboarding
// still uses a random generation. Never replace a concurrent real enrolment.
// A receipt is not a lifecycle event. Use the last actual authorization as
// the ordering boundary without reopening the original import window.
const seedExistingCloudLine = `INSERT INTO cloud_coexistence(account_id,device_id,generation,enrolled_at,lifecycle_at)
 SELECT d.account_id,d.id,d.id,d.created_at,greatest(d.created_at,x.updated_at)
 FROM devices d LEFT JOIN whatsapp_cloud_credentials x ON x.account_id=d.account_id AND x.device_id=d.id
 WHERE d.account_id=$1 AND d.id=$2 AND d.provider='whatsapp_cloud_api' AND d.status='connected'`

func (r CloudSync) Enrol(ctx context.Context, account, device uuid.UUID) error {
	_, err := r.DB.Exec(ctx, `INSERT INTO cloud_coexistence AS c(account_id,device_id)
 SELECT account_id,id FROM devices WHERE account_id=$1 AND id=$2 AND provider='whatsapp_cloud_api' AND capabilities ? 'coexistence'
 ON CONFLICT (account_id,device_id) DO UPDATE SET
   generation=CASE WHEN c.lifecycle='offboarded' THEN gen_random_uuid() ELSE c.generation END,
   enrolled_at=CASE WHEN c.lifecycle='offboarded' THEN now() ELSE c.enrolled_at END,
   lifecycle='connected',lifecycle_at=now()`, account, device)
	return err
}

func (r CloudSync) Status(ctx context.Context, account uuid.UUID) ([]CloudSyncStatus, error) {
	rows, err := r.DB.Query(ctx, `SELECT d.id, COALESCE(c.lifecycle,'connected'),COALESCE(c.enrolled_at,d.created_at)+interval '24 hours',
    k.kind,COALESCE(s.state,'idle'),COALESCE(s.progress,0),COALESCE(s.received,0),COALESCE(s.skipped,0),
    b.errors,b.pending
 FROM devices d CROSS JOIN (VALUES ('smb_app_state_sync'),('history')) k(kind)
 LEFT JOIN cloud_coexistence c ON c.account_id=d.account_id AND c.device_id=d.id
 LEFT JOIN cloud_sync_requests s ON s.account_id=d.account_id AND s.device_id=d.id AND s.generation=c.generation AND s.kind=k.kind
 LEFT JOIN LATERAL (SELECT count(*) FILTER(WHERE state='failed') AS errors,
  count(*) FILTER(WHERE state IN ('pending','processing')) AS pending
  FROM cloud_sync_batches WHERE account_id=d.account_id AND device_id=d.id AND generation=c.generation AND kind=k.kind) b ON true
 WHERE d.account_id=$1 AND d.provider='whatsapp_cloud_api' AND d.capabilities ? 'coexistence' ORDER BY d.id,k.kind`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []CloudSyncStatus{}
	for rows.Next() {
		var s CloudSyncStatus
		if err = rows.Scan(&s.DeviceID, &s.Lifecycle, &s.Deadline, &s.Kind, &s.State, &s.Progress, &s.Received, &s.Skipped, &s.Errors, &s.Pending); err != nil {
			return nil, err
		}
		list = append(list, s)
	}
	return list, rows.Err()
}

// Queue requests together, then call Meta only from the worker. Only explicit
// provider rejections allow a manual retry. Never replay an uncertain POST.
func (r CloudSync) Request(ctx context.Context, account, device uuid.UUID, contacts, history bool) (int64, error) {
	tx, err := r.DB.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, seedExistingCloudLine+` AND d.capabilities ? 'coexistence'
 ON CONFLICT DO NOTHING`, account, device)
	if err != nil {
		return 0, err
	}
	// Take the same line lock as pause/offboarding before checking permission.
	// A racing consent submission must not leave a stale pending import behind.
	var active bool
	err = tx.QueryRow(ctx, `SELECT lifecycle='connected' FROM cloud_coexistence
 WHERE account_id=$1 AND device_id=$2 FOR UPDATE`, account, device).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !active {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO cloud_sync_requests AS s(account_id,device_id,generation,kind)
 SELECT c.account_id,c.device_id,c.generation,k.kind FROM cloud_coexistence c JOIN devices d ON d.account_id=c.account_id AND d.id=c.device_id
 CROSS JOIN (VALUES ('smb_app_state_sync',$3::boolean),('history',$4::boolean)) k(kind,enabled)
 WHERE k.enabled AND c.account_id=$1 AND c.device_id=$2 AND c.lifecycle='connected'
   AND d.status='connected' AND d.receive_messages AND d.provider='whatsapp_cloud_api' AND d.capabilities ? 'coexistence'
   AND d.api_webhook_status IN ('subscribed','receiving') AND d.api_sending_enabled
   AND c.enrolled_at>now()-interval '24 hours'
 ON CONFLICT(account_id,device_id,generation,kind) DO UPDATE SET state='pending', updated_at=now()
 WHERE s.state='failed'`, account, device, contacts, history)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), tx.Commit(ctx)
}

func (r CloudSync) NextRequest(ctx context.Context) (CloudSyncJob, error) {
	var j CloudSyncJob
	err := r.DB.QueryRow(ctx, `WITH next AS (
  SELECT s.*,(c.enrolled_at<=now()-interval '24 hours') AS expired FROM cloud_sync_requests s
  JOIN cloud_coexistence c USING(account_id,device_id,generation)
  JOIN devices d ON d.id=c.device_id AND d.account_id=c.account_id
  WHERE c.lifecycle='connected' AND d.receive_messages AND d.status='connected' AND d.capabilities ? 'coexistence'
  AND d.api_webhook_status IN ('subscribed','receiving') AND d.api_sending_enabled AND (s.state='pending' OR (s.state='requesting' AND s.updated_at<now()-interval '2 minutes'))
  ORDER BY s.updated_at,s.kind DESC LIMIT 1 FOR UPDATE OF s,c SKIP LOCKED
 ), claimed AS (
 UPDATE cloud_sync_requests s SET updated_at=now(),state=CASE WHEN s.state='requesting' THEN 'unknown'
 WHEN n.expired THEN 'expired' ELSE 'requesting' END FROM next n
 WHERE (s.account_id,s.device_id,s.generation,s.kind)=(n.account_id,n.device_id,n.generation,n.kind)
 RETURNING s.*
 ) SELECT account_id,device_id,generation,kind FROM claimed WHERE state='requesting'`).
		Scan(&j.Account, &j.Device, &j.Generation, &j.Kind)
	return j, err
}

// A paused line must not spend a previously claimed one-shot request after
// reconnection. Recheck after the potentially slow credential load.
func (r CloudSync) RequestCurrent(ctx context.Context, j CloudSyncJob) (bool, error) {
	var active bool
	err := r.DB.QueryRow(ctx, `SELECT EXISTS(SELECT FROM cloud_sync_requests s
 JOIN cloud_coexistence c USING(account_id,device_id,generation)
 JOIN devices d ON d.account_id=c.account_id AND d.id=c.device_id
 WHERE s.account_id=$1 AND s.device_id=$2 AND s.generation=$3 AND s.kind=$4 AND s.state='requesting'
 AND c.lifecycle='connected' AND c.enrolled_at>now()-interval '24 hours'
 AND d.provider='whatsapp_cloud_api' AND d.status='connected' AND d.receive_messages
 AND d.api_sending_enabled AND d.api_webhook_status IN ('subscribed','receiving')
 AND d.capabilities ? 'coexistence')`, j.Account, j.Device, j.Generation, j.Kind).Scan(&active)
	return active, err
}

func (r CloudSync) FinishRequest(ctx context.Context, j CloudSyncJob, state, id string) error {
	_, err := r.DB.Exec(ctx, `UPDATE cloud_sync_requests SET state=CASE WHEN state='requesting' THEN $5::text ELSE state END,
 request_id=$6, updated_at=now() WHERE account_id=$1 AND device_id=$2 AND generation=$3 AND kind=$4`, j.Account, j.Device, j.Generation, j.Kind, state, id)
	return err
}

// Pause only this CRM channel. Coexistence deregistration is controlled by
// the phone owner. Unsubscribing a shared WABA would stop its sibling lines.
func (r CloudSync) Pause(ctx context.Context, account, device uuid.UUID) error {
	_, err := r.stop(ctx, account, device, "paused", time.Now(), "")
	return err
}

type CloudLine struct{ Account, Device uuid.UUID }

func (r CloudSync) Lifecycle(ctx context.Context, waba, phone, state string, at time.Time) ([]CloudLine, error) {
	rows, err := r.DB.Query(ctx, `SELECT account_id,id FROM devices WHERE waba_id=$1 AND provider='whatsapp_cloud_api' AND ($2::text='' OR phone_number_id=$2)
 AND ($3::text='offboarded' OR capabilities ? 'coexistence')`, waba, phone, state)
	if err != nil {
		return nil, err
	}
	targets, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (CloudLine, error) {
		var line CloudLine
		err := row.Scan(&line.Account, &line.Device)
		return line, err
	})
	if err != nil {
		return nil, err
	}
	var affected []CloudLine
	for _, line := range targets {
		var changed bool
		var e error
		switch state {
		case "connected":
			changed, e = r.restore(ctx, line, waba, at)
		case "reconnect", "offboarded":
			changed, e = r.stop(ctx, line.Account, line.Device, state, at, waba)
		default:
			return nil, errors.New("unknown cloud lifecycle")
		}
		if e != nil {
			return affected, e
		}
		if changed {
			affected = append(affected, line)
		}
	}
	return affected, nil
}

// A signed ACCOUNT_RECONNECTED can restore only a temporarily suspended
// companion on the exact membership that was active before re-registration.
// It is neither a new grant nor an invitation to replay imports or messages.
func (r CloudSync) restore(ctx context.Context, line CloudLine, waba string, at time.Time) (bool, error) {
	tx, err := r.DB.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var previous string
	err = tx.QueryRow(ctx, `SELECT c.lifecycle FROM cloud_coexistence c JOIN devices d ON d.account_id=c.account_id AND d.id=c.device_id
 WHERE c.account_id=$1 AND c.device_id=$2 AND d.waba_id=$3 AND d.provider='whatsapp_cloud_api' AND d.capabilities ? 'coexistence'
 AND c.lifecycle IN ('connected','reconnect') AND c.lifecycle_at<$4
 AND (c.lifecycle='connected' OR c.lifecycle_at>now()-interval '24 hours')
 AND EXISTS(SELECT FROM whatsapp_cloud_credentials x WHERE x.account_id=c.account_id AND x.device_id=c.device_id
   AND (x.token_expires_at IS NULL OR x.token_expires_at>now()+interval '1 minute'))
 FOR UPDATE OF c`, line.Account, line.Device, waba, at).Scan(&previous)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if previous == "reconnect" {
		tag, e := tx.Exec(ctx, `UPDATE devices SET status='connected',api_webhook_status='subscribed',
  api_sending_enabled=true,updated_at=now() WHERE account_id=$1 AND id=$2 AND waba_id=$3 AND provider='whatsapp_cloud_api'
   AND status='disconnected' AND api_webhook_status='reconnect' AND capabilities ? 'coexistence'`, line.Account, line.Device, waba)
		if e != nil || tag.RowsAffected() != 1 {
			return false, e
		}
	}
	// Record the high-water mark even if the two events arrived in reverse.
	if _, err = tx.Exec(ctx, `UPDATE cloud_coexistence SET lifecycle='connected',lifecycle_at=$3 WHERE account_id=$1 AND device_id=$2`, line.Account, line.Device, at); err != nil {
		return false, err
	}
	err = tx.Commit(ctx)
	return previous == "reconnect" && err == nil, err
}
func (r CloudSync) stop(ctx context.Context, account, device uuid.UUID, state string, at time.Time, waba string) (bool, error) {
	tx, err := r.DB.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var transition string
	err = tx.QueryRow(ctx, `INSERT INTO cloud_coexistence AS c(account_id,device_id,lifecycle,lifecycle_at,enrolled_at)
 SELECT account_id,id,CASE WHEN $3='reconnect' AND NOT COALESCE(status='connected' AND api_sending_enabled
        AND capabilities ? 'coexistence' AND api_webhook_status IN ('subscribed','receiving'),false)
      THEN 'offboarded' ELSE $3 END,$4,created_at
 FROM devices WHERE account_id=$1 AND id=$2 AND provider='whatsapp_cloud_api'
 AND ($3='paused' OR date_trunc('second',created_at)<=$4) AND ($5::text='' OR waba_id=$5)
 ON CONFLICT (account_id,device_id) DO UPDATE SET lifecycle=EXCLUDED.lifecycle,lifecycle_at=GREATEST(c.lifecycle_at,$4)
 -- Meta dates events to whole seconds. When timestamps tie, removal
 -- takes precedence over both a reconnect and a local re-enrolment.
 WHERE ($3='paused' OR c.lifecycle_at<$4 OR ($3='offboarded' AND c.lifecycle<>'offboarded' AND date_trunc('second',c.lifecycle_at)=$4))
 AND NOT ($3='paused' AND c.lifecycle='offboarded') AND ($3<>'reconnect' OR c.lifecycle='connected')
 RETURNING lifecycle`, account, device, state, at, waba).Scan(&transition)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err = tx.Exec(ctx, `UPDATE devices SET status='disconnected',api_webhook_status=$3::text,api_sending_enabled=false,
 api_templates_enabled=CASE WHEN $3='reconnect' THEN api_templates_enabled ELSE false END,updated_at=now()
 WHERE account_id=$1 AND id=$2 AND provider='whatsapp_cloud_api'`, account, device, transition); err != nil {
		return false, err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM whatsapp_cloud_credentials WHERE account_id=$1 AND device_id=$2 AND $3::text<>'reconnect'`, account, device, transition); err != nil {
		return false, err
	}
	// An unclaimed request has never left Clarín. Reconnecting is not consent
	// to send it. A claimed request is ambiguous and must never be replayed.
	if _, err = tx.Exec(ctx, `DELETE FROM cloud_sync_requests WHERE account_id=$1 AND device_id=$2 AND state='pending'`, account, device); err != nil {
		return false, err
	}
	if _, err = tx.Exec(ctx, `UPDATE cloud_sync_requests SET state='unknown',updated_at=now() WHERE account_id=$1 AND device_id=$2 AND state='requesting'`, account, device); err != nil {
		return false, err
	}
	if _, err = tx.Exec(ctx, `UPDATE cloud_sync_batches SET payload=NULL,lease=NULL,state='failed' WHERE account_id=$1 AND device_id=$2 AND payload IS NOT NULL`, account, device); err != nil {
		return false, err
	}
	err = tx.Commit(ctx)
	return err == nil, err
}

func (r CloudSync) QueueBatch(ctx context.Context, account, device uuid.UUID, kind, hash string, ciphertext []byte) error {
	// Older connected lines may receive new echoes without a local enrolment row.
	if kind == "mutation" {
		_, err := r.DB.Exec(ctx, seedExistingCloudLine+` ON CONFLICT DO NOTHING`, account, device)
		if err != nil {
			return err
		}
	}
	_, err := r.DB.Exec(ctx, `INSERT INTO cloud_sync_batches(account_id,device_id,generation,kind,fingerprint,payload)
 SELECT c.account_id,c.device_id,c.generation,$3::text,$4,$5 FROM cloud_coexistence c
 WHERE c.account_id=$1 AND c.device_id=$2 AND c.lifecycle='connected'
 AND ($3='mutation' OR EXISTS(SELECT 1 FROM cloud_sync_requests s WHERE s.account_id=c.account_id AND s.device_id=c.device_id AND s.generation=c.generation AND s.kind=$3 AND s.state IN ('requesting','accepted','receiving','complete','unknown')))
 FOR SHARE OF c
 ON CONFLICT DO NOTHING`, account, device, kind, hash, ciphertext)
	return err
}

func (r CloudSync) NextBatch(ctx context.Context) (CloudSyncJob, error) {
	var j CloudSyncJob
	err := r.DB.QueryRow(ctx, `WITH next AS (
    SELECT b.id FROM cloud_sync_batches b JOIN cloud_coexistence c USING(account_id,device_id,generation)
    WHERE c.lifecycle='connected' AND b.state IN ('pending','processing') AND b.available_at<=now()
    ORDER BY b.available_at,b.id LIMIT 1 FOR UPDATE OF b SKIP LOCKED
 ) UPDATE cloud_sync_batches b SET state='processing',lease=gen_random_uuid(),attempts=attempts+1,available_at=now()+interval '3 minutes'
 FROM next n WHERE b.id=n.id RETURNING b.id,b.account_id,b.device_id,b.generation,b.kind,b.fingerprint,b.payload,b.lease,b.attempts`).
		Scan(&j.ID, &j.Account, &j.Device, &j.Generation, &j.Kind, &j.Fingerprint, &j.Payload, &j.Lease, &j.Attempts)
	return j, err
}
func (r CloudSync) FinishBatch(ctx context.Context, j CloudSyncJob, stats CloudImportStats, failed bool) error {
	state := "done"
	if failed {
		state = "pending"
		if j.Attempts >= 6 {
			state = "failed"
		}
	}
	tx, err := r.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE cloud_sync_batches SET state=$5::text,payload=CASE WHEN $5='pending' THEN payload END,lease=NULL,available_at=now()+interval '5 seconds'*(1 << attempts)
 WHERE id=$1 AND account_id=$2 AND device_id=$3 AND lease=$4 AND state='processing'`, j.ID, j.Account, j.Device, j.Lease, state)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	if !failed && j.Kind != "mutation" {
		_, err = tx.Exec(ctx, `UPDATE cloud_sync_requests SET received=received+$5,skipped=skipped+$6,progress=GREATEST(progress,$7::integer),
     state=CASE WHEN $8::boolean THEN 'declined' WHEN state='declined' THEN state
       WHEN kind='smb_app_state_sync' OR GREATEST(progress,$7::integer)=100 THEN 'complete' ELSE 'receiving' END,updated_at=now()
     WHERE account_id=$1 AND device_id=$2 AND generation=$3 AND kind=$4`, j.Account, j.Device, j.Generation, j.Kind, stats.Received, stats.Skipped, stats.Progress, stats.Declined)
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
func (r CloudSync) Expire(ctx context.Context) error {
	// Retain an unusable encrypted credential only during automatic
	// re-registration. After the grace period require fresh authorization.
	if _, err := r.DB.Exec(ctx, `WITH stale AS (
   UPDATE cloud_coexistence SET lifecycle='paused',lifecycle_at=now()
   WHERE lifecycle='reconnect' AND lifecycle_at<=now()-interval '24 hours' RETURNING account_id,device_id
  ) DELETE FROM whatsapp_cloud_credentials x USING stale s
    WHERE x.account_id=s.account_id AND x.device_id=s.device_id`); err != nil {
		return err
	}
	_, err := r.DB.Exec(ctx, `DELETE FROM cloud_sync_batches WHERE id IN (SELECT id FROM cloud_sync_batches WHERE created_at<now()-interval '14 days' LIMIT 1000)`)
	return err
}
func (r CloudSync) Enabled(ctx context.Context, account, device uuid.UUID) (bool, error) {
	var ok bool
	err := r.DB.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM cloud_coexistence WHERE account_id=$1 AND device_id=$2 AND lifecycle<>'connected')`, account, device).Scan(&ok)
	return ok, err
}

var ErrCloudStaleMessage = errors.New("cloud message not yet received")

func (r CloudSync) CheckLease(ctx context.Context, j CloudSyncJob) error {
	return r.checkLease(ctx, j, false)
}
func (r CloudSync) CheckReceiptLease(ctx context.Context, j CloudSyncJob) error {
	return r.checkLease(ctx, j, true)
}
func (r CloudSync) checkLease(ctx context.Context, j CloudSyncJob, receipt bool) error {
	var ok bool
	err := r.DB.QueryRow(ctx, `SELECT EXISTS(SELECT FROM cloud_sync_batches b JOIN cloud_coexistence c USING(account_id,device_id,generation)
 JOIN devices d ON d.id=c.device_id AND d.account_id=c.account_id WHERE b.id=$1 AND b.account_id=$2 AND b.device_id=$3
 AND b.generation=$4 AND b.lease=$5 AND c.lifecycle='connected' AND (d.receive_messages OR ($6 AND b.kind='mutation')) AND d.status='connected' AND d.provider='whatsapp_cloud_api')`,
		j.ID, j.Account, j.Device, j.Generation, j.Lease, receipt).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return pgx.ErrNoRows
	}
	return nil
}
