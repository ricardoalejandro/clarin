package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ExchangeMessagingTokens holds the client row lock, shared by event enqueue
// and exclusive for OAuth, settings, subscribe and unsubscribe. A fresh grant
// must match the subscriber's live authority, including identity disclosure.
// Neither the verified callback nor its key, expiry or event history moves to
// another destination. A different permission set needs explicit subscription.
// A delayed code exchange must not replace a subscription or session that
// did not yet exist when that authorization code was issued.
func reconnectMCPEventsTx(ctx context.Context, tx pgx.Tx, grant *MCPGrant, codeID uuid.UUID) error {
	// FinishMCPEventDelivery locks the outbox before the subscription.
	// Wait for any in-flight acknowledgements in the same order, then check
	// eligibility with a fresh snapshot. No events can enqueue under the
	// client lock. Never cancel work unless the transfer actually succeeds.
	if _, err := tx.Exec(ctx, `SELECT o.id FROM mcp_event_outbox o
		JOIN mcp_event_subscriptions s ON s.id=o.subscription_id AND s.account_id=o.account_id
			AND s.session_id=o.grant_session_id
		WHERE s.account_id=$1 AND s.client_id=$2 AND s.user_id=$3 AND s.status='active'
		  AND o.status IN ('pending','retry','sending')
		ORDER BY o.created_at,o.id FOR UPDATE OF o`, grant.AccountID, grant.ClientID, grant.UserID); err != nil {
		return err
	}
	var id string
	var previous uuid.UUID
	err := tx.QueryRow(ctx, `WITH eligible AS MATERIALIZED (
		SELECT g.session_id,g.events_revision,g.device_id,g.epoch_id,g.owner_id,g.session_fingerprint,
		       e.include_sender_identity,e.include_member_services,auth.scope,auth.first_seen_at,
		       EXISTS(SELECT FROM mcp_notice_grants n JOIN mcp_clients c
		              ON c.id=n.client_id AND c.account_id=n.account_id AND c.notice_revision=n.notice_revision
		              WHERE n.account_id=g.account_id AND n.client_id=g.client_id
		                AND n.user_id=g.user_id AND n.session_id=g.session_id) AS notices
		FROM mcp_active_event_grants g
		JOIN mcp_sessions auth ON auth.id=g.session_id AND auth.client_id=g.client_id AND auth.user_id=g.user_id
		JOIN mcp_event_session_grants e ON e.session_id=g.session_id AND e.account_id=g.account_id
		    AND e.client_id=g.client_id AND e.user_id=g.user_id
		WHERE g.account_id=$1 AND g.client_id=$2 AND g.user_id=$3 AND auth.expires_at>clock_timestamp()
		  AND (g.session_id=$4 OR EXISTS(SELECT FROM mcp_event_subscriptions current_sub
		       WHERE current_sub.account_id=$1 AND current_sub.client_id=$2
		         AND current_sub.status='active' AND current_sub.session_id=g.session_id))
	)
	UPDATE mcp_event_subscriptions s SET session_id=$4,updated_at=clock_timestamp()
	FROM eligible prior,eligible fresh,mcp_oauth_codes code
	WHERE s.account_id=$1 AND s.client_id=$2 AND s.user_id=$3 AND s.event_name=$5
	  AND prior.session_id=s.session_id AND prior.events_revision=s.events_revision
	  AND fresh.session_id=$4 AND fresh.events_revision=s.events_revision
	  AND code.client_id=s.client_id AND code.user_id=s.user_id AND code.id=$6
	  AND s.status='active' AND s.expires_at>clock_timestamp()
	  AND prior.first_seen_at<=code.created_at AND s.created_at<=code.created_at
	  AND prior.first_seen_at<fresh.first_seen_at AND prior.scope=fresh.scope
	  AND prior.include_sender_identity=fresh.include_sender_identity AND prior.notices=fresh.notices
	  AND prior.include_member_services=fresh.include_member_services
	  AND prior.device_id=fresh.device_id AND prior.epoch_id=fresh.epoch_id
	  AND prior.owner_id=fresh.owner_id AND prior.session_fingerprint=fresh.session_fingerprint
	RETURNING s.id,prior.session_id`,
		grant.AccountID, grant.ClientID, grant.UserID, grant.SessionID, MCPAssistantMessageEvent, codeID).Scan(&id, &previous)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}

	// Never reassign or replay a prior message.
	retired, err := tx.Exec(ctx, `UPDATE mcp_event_outbox SET status='cancelled',
		lease_id=NULL,lease_until=NULL,last_error='session_replaced'
		WHERE account_id=$1 AND subscription_id=$2 AND grant_session_id=$3
		  AND status IN ('pending','retry','sending')`, grant.AccountID, id, previous)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO mcp_audit_events(client_id,session_id,event_type,account_ids,metadata)
		VALUES($1,$2,'events_session_transferred',ARRAY[$3::text],
		    jsonb_build_object('actor_id',$4::uuid,'cancelled_count',$5::bigint))`,
		grant.ClientID, grant.SessionID, grant.AccountID.String(), grant.UserID, retired.RowsAffected())
	return err
}

// Diagnostic context only. Never use this result to authorize content.
func (r *MCPRepository) MCPEventSubscriptionSessionMismatch(ctx context.Context, actor MCPChatActor) (bool, error) {
	var mismatch bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM mcp_event_subscriptions
		WHERE account_id=$1 AND client_id=$2 AND user_id=$3 AND session_id<>$4
		  AND event_name=$5 AND status='active' AND expires_at>clock_timestamp())`,
		actor.Account, actor.Client, actor.User, actor.Session, MCPAssistantMessageEvent).Scan(&mismatch)
	return mismatch, err
}
