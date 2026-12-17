package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// A task is linked to an incoming event, not to an arbitrary outgoing message.
// A private, direct-send connection still needs its original chat_id for delivery.
type mcpTaskKey struct{}

type mcpTask struct {
	EventID string
	Status  string
}

func WithMCPTask(ctx context.Context, event, status string) context.Context {
	return context.WithValue(ctx, mcpTaskKey{}, mcpTask{event, status})
}

func taskFromContext(ctx context.Context) mcpTask {
	task, _ := ctx.Value(mcpTaskKey{}).(mcpTask)
	return task
}

// UpdateMCPTask is the silent companion to send_chat_message. It can renew
// activity, but never authorizes a send or reactivates a finished event.
func (r *MCPRepository) UpdateMCPTask(ctx context.Context, actor MCPChatActor, event, status string, groups bool) (string, error) {
	var actual string
	err := r.db.QueryRow(ctx, `WITH eligible AS (
		SELECT o.id FROM mcp_event_outbox o `+mcpEventMessageJoins+`
		WHERE o.event_id=$1 AND g.account_id=$2 AND g.client_id=$3 AND g.user_id=$4 AND g.session_id=$5
		AND ($6 OR ch.jid NOT LIKE '%@g.us') AND o.status IN ('sending','delivered')
		AND `+mcpEventMessageEligible+`
	) UPDATE mcp_event_outbox o SET
		task_status=CASE WHEN o.task_status IN ('completed','failed','cancelled','waiting_user') THEN o.task_status ELSE $7 END,
		task_updated_at=CASE WHEN o.task_status IN ('completed','failed','cancelled','waiting_user') THEN o.task_updated_at ELSE now() END
	FROM eligible e WHERE o.id=e.id AND o.account_id=$2 AND o.status IN ('sending','delivered')
	RETURNING o.task_status`, event, actor.Account, actor.Client, actor.User, actor.Session, groups, status).Scan(&actual)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrMCPEventUnauthorized
	}
	return actual, err
}

type DotChat struct {
	Account, Device, Chat uuid.UUID
	Fingerprint, JID      string
}

type DotActivity struct {
	DotChat
	Outbox, Message     uuid.UUID
	ProviderID          string
	PresenceJID         string // Native typing target only. Receipts keep the incoming chat JID.
	Updated             time.Time
	Typing, ReadPending bool
}

const dotRecentActivity = `(status='sending' AND lease_until>now()) OR
    (status='delivered' AND task_updated_at>now()-interval '3 minutes'
     AND (task_read_at IS NULL OR task_status IN ('processing','progress')))`

// Recheck consent, membership, sender, line generation, privacy and group
// mention on every refresh. In-flight webhooks may show typing, never a read
// receipt until there is evidence that the event reached its recipient.
func (r *MCPRepository) DotActivities(ctx context.Context) ([]DotActivity, error) {
	// As in ClaimMCPEventDeliveries, avoid planning permission views while idle.
	var pending bool
	if err := r.db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM mcp_event_outbox WHERE `+dotRecentActivity+`)`).Scan(&pending); err != nil || !pending {
		return nil, err
	}
	// WhatsMeow sends chat state to the literal JID. Match the reply's LID
	// only when this exact session proves the PN pair. A group JID can
	// never match a phone, even when its author has a known LID.
	rows, err := r.db.Query(ctx, `WITH recent AS MATERIALIZED (
		SELECT * FROM mcp_event_outbox WHERE `+dotRecentActivity+`
	) SELECT g.account_id,g.device_id,ch.id,g.session_fingerprint,ch.jid,o.id,m.id,m.message_id,COALESCE(o.task_updated_at,o.lease_until),
	        COALESCE(o.task_status,'processing') IN ('processing','progress'),
	        o.task_read_at IS NULL AND (o.status='delivered' OR o.task_status IS NOT NULL),
	        COALESCE(peer.lid_jid,ch.jid)
	   FROM recent o `+mcpEventMessageJoins+`
	   LEFT JOIN whatsapp_peer_identity_aliases peer ON peer.account_id=scope.account_id
	        AND peer.device_id=scope.device_id AND peer.session_generation=scope.session_generation
	        AND peer.pn_jid=ch.jid
	   WHERE `+mcpEventMessageEligible)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (DotActivity, error) {
		var a DotActivity
		err := row.Scan(&a.Account, &a.Device, &a.Chat, &a.Fingerprint, &a.JID, &a.Outbox, &a.Message, &a.ProviderID, &a.Updated, &a.Typing, &a.ReadPending, &a.PresenceJID)
		return a, err
	})
}

// Mark only the authorized incoming message. A chat-wide read watermark
// would silently acknowledge unrelated messages, especially in groups.
func (r *MCPRepository) FinishDotRead(ctx context.Context, a DotActivity) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var chat uuid.UUID
	err = tx.QueryRow(ctx, `SELECT id FROM chats WHERE account_id=$1 AND id=$2 AND device_id=$3 FOR UPDATE`, a.Account, a.Chat, a.Device).Scan(&chat)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `WITH ack AS (
		UPDATE mcp_event_outbox SET task_read_at=now()
		WHERE account_id=$1 AND id=$2 AND message_id=$3 AND source_fingerprint=$4 AND task_read_at IS NULL
		RETURNING message_id
	) UPDATE messages m SET is_read=true,read_at=COALESCE(read_at,now())
	FROM ack WHERE m.account_id=$1 AND m.id=ack.message_id AND m.chat_id=$5 AND m.device_id=$6
	AND NOT m.is_from_me AND NOT m.is_read AND NOT COALESCE(m.is_revoked,false)`, a.Account, a.Outbox, a.Message, a.Fingerprint, chat, a.Device)
	if err != nil {
		return err
	}
	if tag.RowsAffected() > 0 {
		_, err = tx.Exec(ctx, `UPDATE chats SET unread_count=GREATEST(0,unread_count-1),
			state_version=state_version+1, updated_at=now() WHERE account_id=$1 AND id=$2`, a.Account, chat)
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
