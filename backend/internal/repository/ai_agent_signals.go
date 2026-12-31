package repository

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

// AIAgentSignals targets only the incoming texts being answered. MessageIDs
// are provider keys (oldest first), never database IDs. PresenceJID is for
// QR typing only. Read receipts stay on the actual conversation.
type AIAgentSignals struct {
	PresenceJID string
	MessageIDs  []string
}

// Reuse the worker's live authorization on every renewal. Do not use
// MarkAsRead or an attention watermark here: a receipt sent by the agent
// must not clear items the operator has not seen or resolved.
func (r *BotRepository) AgentSignals(ctx context.Context, j *AIDelivery) (AIAgentSignals, error) {
	if j == nil || j.Run.Account == uuid.Nil || j.Run.ID == uuid.Nil || j.Incoming == uuid.Nil {
		return AIAgentSignals{}, ErrAIBotDenied
	}
	ids := j.IncomingIDs
	if len(ids) == 0 {
		ids = []uuid.UUID{j.Incoming}
	}
	if len(ids) > 6 || ids[len(ids)-1] != j.Incoming {
		return AIAgentSignals{}, ErrAIBotConflict
	}
	if blocked, err := aiRecipientSuppressed(ctx, r.db, j.Run.Account, j.JID); err != nil {
		return AIAgentSignals{}, err
	} else if blocked {
		return AIAgentSignals{}, ErrAIBotDenied
	}
	var target AIAgentSignals
	err := r.db.QueryRow(ctx, `
	SELECT coalesce(peer.lid_jid,$9::text),array_agg(msg.message_id ORDER BY array_position($5::uuid[],msg.id))
	FROM ai_bot_runs src
	JOIN messages newest ON newest.account_id=src.account_id AND newest.chat_id=src.chat_id AND newest.id=src.incoming_id
	JOIN ai_bot_runs part ON part.account_id=src.account_id AND part.publication_id=src.publication_id
	  AND part.chat_id=src.chat_id AND part.binding_revision=src.binding_revision AND part.contact_id=src.contact_id
	  AND part.incoming_id=ANY($5::uuid[]) AND NOT part.hard_stop
	  AND (part.id=src.id OR part.state IN ('skipped','queued'))
	JOIN messages msg ON msg.account_id=src.account_id AND msg.chat_id=src.chat_id AND msg.id=part.incoming_id
	  AND msg.device_id=$6 AND msg.provider=$7 AND msg.from_jid=$9 AND msg.message_type='text'
	  AND NOT msg.is_from_me AND msg.sender IS NULL AND NOT coalesce(msg.is_revoked,false)
	  AND NOT coalesce(msg.is_edited,false) AND NOT coalesce(msg.is_view_once,false)
	  AND msg.mcp_hide_after IS NULL AND msg.media_url IS NULL
	  AND msg.timestamp>=newest.timestamp-make_interval(secs=>$19) AND msg.created_at>=newest.created_at-make_interval(secs=>$19)
	  AND ($18::timestamptz IS NULL OR (msg.timestamp>$18 AND msg.created_at>$18))
	  AND NOT EXISTS (SELECT FROM whatsapp_message_aliases a WHERE a.account_id=msg.account_id AND a.alias_message_id=msg.id)
	LEFT JOIN whatsapp_identity_scopes scope ON msg.provider='whatsapp_web' AND scope.account_id=src.account_id
	  AND scope.device_id=msg.device_id AND scope.session_fingerprint=$8
	LEFT JOIN whatsapp_transport_pairs peer ON peer.account_id=scope.account_id AND peer.device_id=scope.device_id
	  AND peer.session_generation=scope.session_generation AND peer.pn_jid=msg.from_jid
	WHERE src.account_id=$1 AND src.id=$2 AND src.incoming_id=$10 AND src.chat_id=$11 AND src.binding_revision=$12
	  AND ((msg.from_jid LIKE '%@lid' AND msg.wa_inbound_lid=msg.from_jid)
		OR (msg.from_jid NOT LIKE '%@lid' AND (msg.wa_inbound_lid IS NULL OR peer.lid_jid=msg.wa_inbound_lid)))
	  AND EXISTS (`+aiBotDeliverySQL+`
	    AND d.id=$6 AND d.provider=$7 AND d.session=$8 AND c.jid=$9
	    AND d.binding=$13 AND d.generation=$14 AND d.phone=$15 AND p.bot_id=$16
	    AND ctl.resumed_at IS NOT DISTINCT FROM $17::timestamptz)
	GROUP BY peer.lid_jid`, j.Run.Account, j.Run.ID, "generating", domain.AIBotModels(), ids,
		j.Line.DeviceID, j.Line.Provider, j.Line.Session, j.JID, j.Incoming, j.Chat, j.BindingRevision,
		j.Line.Binding, j.Line.Generation, j.Line.Phone, j.Bot, j.ResumedAt, j.contextAfter(), j.burstSeconds()).Scan(&target.PresenceJID, &target.MessageIDs)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && len(target.MessageIDs) != len(ids) {
		return AIAgentSignals{}, ErrAIBotConflict
	}
	if err != nil {
		return AIAgentSignals{}, err
	}
	for _, id := range target.MessageIDs {
		// An empty ID means "typing" to the native QR transport.
		if id == "" || strings.TrimSpace(id) != id {
			return AIAgentSignals{}, ErrAIBotConflict
		}
	}
	return target, nil
}
