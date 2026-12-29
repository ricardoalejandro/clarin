package repository

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

type mcpContactEventKey struct{}

// WithMCPContactEvent carries an untrusted selector. The sender is always
// derived from the provider message and the current line's identity mappings.
func WithMCPContactEvent(ctx context.Context, event string) context.Context {
	return context.WithValue(ctx, mcpContactEventKey{}, event)
}

// Check even on dry runs and receipt replays. Ordinary connections do not
// have a WhatsApp event and need no extra round trip.
func requireMCPContactEvent(ctx context.Context, tx pgx.Tx, actor MCPChatActor, dot, lock bool) error {
	event, present := ctx.Value(mcpContactEventKey{}).(string)
	if dot != present || present && event == "" {
		return ErrMCPContactAccess
	}
	if !dot {
		return nil
	}
	q := `SELECT true FROM mcp_event_outbox o ` + mcpEventMessageJoins + `
	 WHERE o.event_id=$1 AND g.account_id=$2 AND g.client_id=$3 AND g.user_id=$4 AND g.session_id=$5
	 AND cardinality(event_client.events_authorized_phones)=1
	 AND NOT event_client.events_group_mentions AND NOT event_client.events_replies_only
	 AND ch.jid NOT LIKE '%@g.us' AND NOT COALESCE(m.is_edited,false)
	 AND o.status IN ('sending','delivered') AND COALESCE(o.task_status,'processing') IN ('processing','progress')
	 AND o.created_at>clock_timestamp()-interval '30 minutes' AND s.expires_at>clock_timestamp()
	 AND (m.mcp_hide_after IS NULL OR m.mcp_hide_after>clock_timestamp()) AND ` + mcpEventMessageEligible
	if lock {
		q += " FOR SHARE OF s,o,m"
	}
	var authorized bool
	err := tx.QueryRow(ctx, q, event, actor.Account, actor.Client, actor.User, actor.Session).Scan(&authorized)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrMCPContactAccess
	}
	return err
}
