package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

// An event ID is a selector, not a permission. Derive the conversation from
// the live grant, subscription and provider-verified incoming message. Only
// the repository can put this binding on an outbound request.
type mcpEventReplyKey struct{}

type mcpEventReply struct {
	eventID, jid, inboundLID string
	chat, message            uuid.UUID
}

func eventReplyFromContext(ctx context.Context) mcpEventReply {
	reply, _ := ctx.Value(mcpEventReplyKey{}).(mcpEventReply)
	return reply
}

func (reply mcpEventReply) permitsQuote(quotes []uuid.UUID) bool {
	if len(quotes) == 0 {
		return !domain.IsGroupJID(reply.jid)
	}
	return len(quotes) == 1 && quotes[0] == reply.message
}

func (reply mcpEventReply) revalidate(ctx context.Context, db mcpSendQueryer, p MCPChatActor, lock bool) error {
	current, err := lookupMCPEventReply(ctx, db, p, reply.eventID, lock)
	if err != nil {
		return err
	}
	if current != reply {
		return ErrMCPEventUnauthorized
	}
	return nil
}

// BindMCPEventReply returns the only allowed destination and quote. Group
// replies always quote the message that mentioned the assistant, even if
// the caller did not explicitly supply reply_to_message_id.
func (r *Repositories) BindMCPEventReply(ctx context.Context, p MCPChatActor, eventID string, groups bool, quotes ...uuid.UUID) (context.Context, uuid.UUID, []uuid.UUID, error) {
	reply, err := lookupMCPEventReply(ctx, r.DB(), p, eventID, false)
	if err != nil {
		return ctx, uuid.Nil, nil, err
	}
	if domain.IsGroupJID(reply.jid) {
		if !groups {
			return ctx, uuid.Nil, nil, ErrMCPEventUnauthorized
		}
		if len(quotes) == 0 {
			quotes = []uuid.UUID{reply.message}
		}
	}
	if !reply.permitsQuote(quotes) {
		return ctx, uuid.Nil, nil, ErrMCPEventUnauthorized
	}
	return context.WithValue(ctx, mcpEventReplyKey{}, reply), reply.chat, quotes, nil
}

func lookupMCPEventReply(ctx context.Context, db mcpSendQueryer, p MCPChatActor, eventID string, lock bool) (mcpEventReply, error) {
	reply := mcpEventReply{eventID: eventID}
	q := `SELECT ch.id,m.id,ch.jid,COALESCE(m.wa_inbound_lid,'') FROM mcp_event_outbox o ` + mcpEventMessageJoins + `
	 WHERE o.event_id=$1 AND g.account_id=$2 AND g.client_id=$3 AND g.user_id=$4 AND g.session_id=$5
	 AND event_client.events_replies_only AND event_client.send_only
	 AND o.status IN ('sending','delivered') AND s.expires_at>clock_timestamp()
	 AND (m.mcp_hide_after IS NULL OR m.mcp_hide_after>clock_timestamp()) AND ` + mcpEventMessageEligible
	if lock {
		// The caller already holds the line, chat and client locks. Recheck
		// after waiting for other reservations and serialize with revocation.
		q += " FOR SHARE OF s,o,m"
	}
	err := db.QueryRow(ctx, q, eventID, p.Account, p.Client, p.User, p.Session).Scan(&reply.chat, &reply.message, &reply.jid, &reply.inboundLID)
	if errors.Is(err, pgx.ErrNoRows) {
		return mcpEventReply{}, ErrMCPEventUnauthorized
	}
	return reply, err
}
