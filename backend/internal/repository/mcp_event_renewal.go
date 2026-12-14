package repository

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// A renewal can only move the deadline of the exact subscription
// observed before verifying the callback. Never turn it into an upsert.
type MCPEventRenewal struct {
	actor            MCPChatActor
	id, callback     string
	revision         int64
	expiresAt        time.Time
	Connected        bool
	SecretCiphertext string `json:"-"`
}

const mcpRenewalGrant = `
 FROM mcp_authorized_event_grants g JOIN mcp_sessions auth ON auth.id=g.session_id `

const mcpRenewalSubscription = ` mcp_event_subscriptions s ON g.account_id=s.account_id AND g.client_id=s.client_id
 AND g.user_id=s.user_id AND g.session_id=s.session_id AND g.events_revision=s.events_revision
 AND s.id=$5 AND s.callback_url=$6 AND s.event_name=$7 AND s.status='active'
 AND s.expires_at>clock_timestamp()
 WHERE g.account_id=$1 AND g.client_id=$2 AND g.user_id=$3 AND g.session_id=$4
 AND g.device_status IN ('connected','disconnected','connecting') AND auth.expires_at>clock_timestamp()`

// Only an online grant may proceed without an exact match, for a new
// subscription, reactivation, or signing key rotation through the usual upsert.
func (r *MCPRepository) PrepareMCPEventRenewal(ctx context.Context, actor MCPChatActor, id, callback string) (*MCPEventRenewal, error) {
	proof := &MCPEventRenewal{actor: actor, id: id, callback: callback}
	err := r.db.QueryRow(ctx, `SELECT g.device_status='connected',g.events_revision,
        COALESCE(s.expires_at,'epoch'::timestamptz),COALESCE(s.secret_ciphertext,'')`+
		mcpRenewalGrant+` LEFT JOIN `+mcpRenewalSubscription+`
        AND (g.device_status='connected' OR s.id IS NOT NULL)`,
		actor.Account, actor.Client, actor.User, actor.Session, id, callback, MCPAssistantMessageEvent).
		Scan(&proof.Connected, &proof.revision, &proof.expiresAt, &proof.SecretCiphertext)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrMCPEventUnauthorized
	}
	if err != nil {
		return nil, err
	}
	return proof, nil
}

func (r *MCPRepository) RenewMCPEventSubscription(ctx context.Context, proof *MCPEventRenewal, expires time.Time) (*MCPEventSubscription, error) {
	now := time.Now()
	if proof == nil || proof.id == "" || proof.SecretCiphertext == "" || !expires.After(now) || expires.After(now.Add(24*time.Hour)) {
		return nil, ErrMCPEventUnauthorized
	}
	actor := proof.actor
	// Recheck durable consent, ownership and the current lease under row locks.
	// Use wall time again after any lock wait. Never revive expired work or
	// change the delivery destination, signing key or queue state. As with an
	// upsert, only an online success clears the previous delivery error.
	var renewed MCPEventSubscription
	err := r.db.QueryRow(ctx, `WITH eligible AS MATERIALIZED (
        SELECT s.id,auth.expires_at AS valid_until,g.device_status`+mcpRenewalGrant+` JOIN `+mcpRenewalSubscription+`
        AND s.events_revision=$8 AND s.expires_at=$9 AND s.secret_ciphertext=$10
        FOR SHARE OF g,auth FOR UPDATE OF s
    )
    UPDATE mcp_event_subscriptions target SET expires_at=$11,updated_at=clock_timestamp(),
        last_error=CASE WHEN eligible.device_status='connected' THEN '' ELSE target.last_error END
    FROM eligible WHERE target.id=eligible.id AND target.expires_at>clock_timestamp()
    AND eligible.valid_until>clock_timestamp() AND $11::timestamptz>clock_timestamp()
    RETURNING target.id,target.expires_at`,
		actor.Account, actor.Client, actor.User, actor.Session, proof.id, proof.callback, MCPAssistantMessageEvent,
		proof.revision, proof.expiresAt, proof.SecretCiphertext, expires).Scan(&renewed.ID, &renewed.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrMCPEventUnauthorized
	}
	if err != nil {
		return nil, err
	}
	return &renewed, nil
}
