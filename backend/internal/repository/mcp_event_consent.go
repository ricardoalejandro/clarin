package repository

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// MCPEventConsentState describes discovery and incremental consent, never access
// to a message. Durable consent survives a temporary WhatsApp disconnection.
type MCPEventConsentState struct {
	BaseScope string
	Connected bool
	Consented bool
}

func (r *MCPRepository) GetMCPEventConsentState(ctx context.Context, actor MCPChatActor) (*MCPEventConsentState, error) {
	state := &MCPEventConsentState{}
	err := r.db.QueryRow(ctx, `SELECT b.scope,line.device_status='connected',
	 EXISTS(SELECT FROM mcp_authorized_event_grants e
	 WHERE e.account_id=b.account_id AND e.client_id=b.client_id AND e.user_id=b.user_id AND e.session_id=b.session_id)
	 FROM mcp_active_chat_grants_v2 b
	 JOIN mcp_clients c ON c.account_id=b.account_id AND c.id=b.client_id
	 JOIN mcp_verified_chat_lines line ON line.account_id=c.account_id AND line.device_id=c.sender_device_id
	 AND line.epoch_id=c.sender_epoch_id AND line.owner_id=c.sender_owner_id AND line.phone=c.sender_phone
	 WHERE b.account_id=$1 AND b.client_id=$2 AND b.user_id=$3 AND b.session_id=$4
	 AND c.events_enabled AND 'mcp:send'=ANY(string_to_array(b.scope,' '))
	 AND cardinality(c.events_authorized_phones) BETWEEN 1 AND 20 AND line.phone<>ALL(c.events_authorized_phones)`,
		actor.Account, actor.Client, actor.User, actor.Session).Scan(&state.BaseScope, &state.Connected, &state.Consented)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrMCPEventUnauthorized
	}
	return state, err
}
