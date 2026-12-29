package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Google belongs to the Clarín account. MCP consent and replay keys belong to
// one administrator and connection. Neither accepts a destination or token.
type MCPGoogleRequest struct {
	MCPChatActor
	Contact                     uuid.UUID
	Tool, KeyHash, RequestHash  string
	Configured, DryRun, Refresh bool
}

type MCPGoogleResult struct {
	ContactID uuid.UUID  `json:"contact_id"`
	Status    string     `json:"status"`
	Action    string     `json:"action,omitempty"`
	Connected bool       `json:"connected"`
	Enabled   bool       `json:"enabled"`
	Linked    bool       `json:"linked"`
	LastSync  *time.Time `json:"last_synced_at,omitempty"`
	DryRun    bool       `json:"dry_run,omitempty"`
	Replayed  bool       `json:"replayed,omitempty"`
}

var (
	ErrMCPGoogleKey         = errors.New("clave de sincronización ya utilizada para otra solicitud")
	ErrMCPGoogleUnavailable = errors.New("la integración de Google no está disponible para esta cuenta")
	ErrMCPGoogleLimit       = errors.New("la cuenta llegó al límite de contactos sincronizados con Google")
	ErrMCPGoogleReview      = errors.New("hay una sincronización sin confirmar, revisa el vínculo en Google antes de continuar")
)

// Reserve before making any external call. The same account lock serializes
// quota checks and independent clients targeting the same Contact. No SQL
// locks or pool connections are held over network I/O.
func (r *MCPRepository) StartGoogleContact(ctx context.Context, req MCPGoogleRequest) (*MCPGoogleResult, bool, error) {
	write := req.Tool == "sync_contact_google"
	if !write && req.Tool != "get_contact_google_sync" {
		return nil, false, ErrMCPContactAccess
	}
	options := pgx.TxOptions{}
	if !write {
		options = pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}
	} else if req.KeyHash == "" || req.RequestHash == "" {
		return nil, false, invalidContactInput
	}
	tx, err := r.db.BeginTx(ctx, options)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback(ctx)
	if err = RequireMCPContactTool(ctx, tx, req.Account, req.User, req.Client, req.Session, req.Tool); err != nil {
		return nil, false, err
	}
	if write {
		if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1::text))`, req.Account.String()); err != nil {
			return nil, false, err
		}
	}
	result := &MCPGoogleResult{ContactID: req.Contact, DryRun: req.DryRun}
	var failed, entitled bool
	var quota int
	sql := `SELECT coalesce(c.google_sync,false),coalesce(c.google_resource_name,'')<>'',c.google_synced_at,
        coalesce(c.google_sync_error,'')<>'',coalesce(a.google_email,'')<>'' AND coalesce(a.google_access_token,'')<>'',
        coalesce(a.google_sync_limit,20000), EXISTS(SELECT FROM subscriptions s JOIN plan_entitlements pe
        ON pe.plan_code=s.plan_code WHERE s.account_id=a.id AND pe.key='google_contacts' AND pe.value_json #>> '{}'='true'
          AND CASE s.status
            WHEN 'active' THEN s.current_period_end IS NULL OR s.current_period_end>=now()
            WHEN 'trialing' THEN s.trial_ends_at IS NULL OR s.trial_ends_at>=now()
            WHEN 'grace' THEN s.grace_ends_at IS NULL OR s.grace_ends_at>=now()
            ELSE false END)
        FROM contacts c JOIN accounts a ON a.id=c.account_id WHERE c.account_id=$1 AND c.id=$2 AND NOT c.is_group`
	if write {
		sql += " FOR UPDATE OF c"
	}
	if err = tx.QueryRow(ctx, sql, req.Account, req.Contact).Scan(&result.Enabled, &result.Linked, &result.LastSync, &failed, &result.Connected, &quota, &entitled); err != nil {
		return nil, false, err
	}
	result.Connected = result.Connected && req.Configured
	if write {
		var hash string
		var prior MCPGoogleResult
		var stale bool
		err = tx.QueryRow(ctx, `SELECT request_hash,result,created_at < now()-interval '2 minutes' FROM mcp_contact_operations
            WHERE account_id=$1 AND user_id=$2 AND client_id=$3 AND tool=$4 AND key_hash=$5`,
			req.Account, req.User, req.Client, req.Tool, req.KeyHash).Scan(&hash, &prior, &stale)
		if err == nil {
			if hash != req.RequestHash || prior.ContactID != req.Contact {
				return nil, false, ErrMCPGoogleKey
			}
			if stale && prior.Status == "processing" {
				prior.Status = "uncertain"
			}
			prior.Replayed = true
			prior.DryRun = req.DryRun
			return &prior, false, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, false, err
		}
	}
	// An interrupted initial create might already exist on Google's side.
	// A different client or key must not convert uncertainty into a new create.
	var pending string
	err = tx.QueryRow(ctx, `SELECT CASE WHEN result->>'status'='processing' AND created_at<now()-interval '2 minutes' THEN 'uncertain'
        ELSE result->>'status' END FROM mcp_contact_operations
        WHERE account_id=$1 AND result->>'contact_id'=$2::text AND tool='sync_contact_google'
        AND result->>'status' IN ('processing','uncertain')
        AND ($3::timestamptz IS NULL OR created_at>=$3) ORDER BY created_at DESC LIMIT 1`, req.Account, req.Contact.String(), result.LastSync).Scan(&pending)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, false, err
	}
	switch {
	case pending != "":
		result.Status = pending
	case failed:
		result.Status = "error"
	case result.Linked && result.Enabled:
		result.Status = "synced"
	case result.Enabled:
		result.Status = "processing"
	default:
		result.Status = "disabled"
	}
	if !write {
		return result, false, nil
	}
	if !result.Connected || !entitled {
		return nil, false, ErrMCPGoogleUnavailable
	}
	switch {
	case result.Status == "processing":
		return nil, false, ErrMCPGoogleReview
	case (result.Status == "uncertain" || failed) && !(result.Linked && req.Refresh):
		return nil, false, ErrMCPGoogleReview
	case result.Status == "synced" && !req.Refresh:
		result.Action = "unchanged"
	case result.Linked:
		result.Action = "refresh"
	default:
		result.Action = "enable"
	}
	if !result.Enabled {
		var used int
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM contacts WHERE account_id=$1 AND google_sync=TRUE`, req.Account).Scan(&used); err != nil {
			return nil, false, err
		}
		if used >= quota {
			return nil, false, ErrMCPGoogleLimit
		}
	}
	if req.DryRun {
		return result, false, nil
	}
	dispatch := result.Action != "unchanged"
	if dispatch {
		result.Status = "processing"
		result.Enabled = true
		if _, err = tx.Exec(ctx, `UPDATE contacts SET google_sync=true,google_sync_error=NULL,updated_at=now() WHERE account_id=$1 AND id=$2`, req.Account, req.Contact); err != nil {
			return nil, false, err
		}
	}
	if _, err = tx.Exec(ctx, `INSERT INTO mcp_contact_operations(account_id,user_id,client_id,tool,key_hash,request_hash,result)
        VALUES ($1,$2,$3,$4,$5,$6,$7)`, req.Account, req.User, req.Client, req.Tool, req.KeyHash, req.RequestHash, result); err != nil {
		return nil, false, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, false, err
	}
	return result, dispatch, nil
}

// Finalize only the claimed receipt. A failed response or a lost database
// commit cannot authorize an additional People API create.
func (r *MCPRepository) FinishGoogleContact(ctx context.Context, req MCPGoogleRequest, result *MCPGoogleResult, sent bool) error {
	result.Status = "uncertain"
	if sent {
		var at time.Time
		err := r.db.QueryRow(ctx, `SELECT google_synced_at FROM contacts WHERE account_id=$1 AND id=$2 AND google_sync
            AND coalesce(google_resource_name,'')<>'' AND google_synced_at IS NOT NULL AND google_sync_error IS NULL`,
			req.Account, req.Contact).Scan(&at)
		if err == nil {
			result.Linked = true
			result.Status = "synced"
			result.LastSync = &at
		}
	}
	cmd, err := r.db.Exec(ctx, `UPDATE mcp_contact_operations SET result=$7 WHERE account_id=$1 AND user_id=$2
        AND client_id=$3 AND tool=$4 AND key_hash=$5 AND request_hash=$6 AND result->>'status'='processing'`,
		req.Account, req.User, req.Client, req.Tool, req.KeyHash, req.RequestHash, result)
	if err == nil && cmd.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	return err
}
