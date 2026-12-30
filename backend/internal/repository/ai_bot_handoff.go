package repository

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

// Opt-outs can span multiple short incoming texts. A stop found when
// reconstructing that turn must be just as protective as a single STOP.
var ErrAIBotOptOut = errors.New("El contacto pidió dejar de recibir mensajes.")

// Control messages (including a local rehearsal) do not incur provider
// costs and may not validate a key. Resolve text from the authorized, saved
// revision, never a profile supplied alongside a customer's message.
func (r *BotRepository) AITrialHandoffProfile(ctx context.Context, actor AIBotActor, change AIBotChange) (domain.AIBotProfile, error) {
	var p domain.AIBotProfile
	err := r.db.QueryRow(ctx, `SELECT b.profile FROM ai_bots b
        JOIN (`+aiBotAdminSQL+`) admin ON admin.account_id=b.account_id AND admin.user_id=$2
        JOIN ai_bot_credentials k ON k.account_id=b.account_id AND k.revision=$5 AND k.ciphertext IS NOT NULL
        WHERE b.account_id=$1 AND b.id=$3 AND b.revision=$4`, actor.Account, actor.User, change.ID, change.Revision, change.KeyRevision).Scan(&p)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, ErrAIBotConflict
	}
	if err == nil && p.Validate(true) != nil {
		return p, ErrAIBotTest
	}
	return p, err
}

func handoffAction(reply domain.AIBotReply) string {
	switch {
	case reply.Handoff && reply.Text != "":
		return "notice"
	case reply.AwaitingConfirmation && reply.HandoffReason == "requested":
		return "prompt"
	case reply.AwaitingConfirmation:
		return "offer"
	case reply.HandoffReason == "declined":
		return "decline"
	default:
		return ""
	}
}

// A handoff confirmation is state of this exact publication and private
// conversation. A new topic, intervening message, failed/revoked offer,
// manual resume, memory reset or expiry ends its validity. A thumbs-up
// elsewhere in the conversation is not permission to transfer.
func (j *AIDelivery) classifyTurn(ctx context.Context, tx pgx.Tx) error {
	if j.Profile.HandoffMode != "" {
		var reflected bool
		err := tx.QueryRow(ctx, `SELECT prev.id,lower(trim(coalesce(sent.body,'')))=lower(trim($5::text))
			FROM ai_bot_runs src
			JOIN messages current ON current.account_id=src.account_id AND current.chat_id=src.chat_id AND current.id=$3
			JOIN LATERAL (
			  SELECT m.id,m.status,m.is_revoked,m.is_edited,m.sender,m.is_from_me,m.created_at,m.body
			  FROM messages m WHERE m.account_id=src.account_id AND m.chat_id=src.chat_id
			    AND m.created_at<current.created_at
			    AND m.timestamp<date_trunc('second',current.timestamp)+interval '1 second'
			  ORDER BY m.timestamp DESC,m.created_at DESC,m.id DESC LIMIT 1
			) sent ON sent.is_from_me AND sent.sender->>'origin'='ai_bot' AND sent.status<>'failed'
				AND NOT coalesce(sent.is_revoked,false) AND NOT coalesce(sent.is_edited,false)
				AND current.created_at>sent.created_at
			JOIN ai_bot_runs prev ON prev.account_id=src.account_id AND prev.publication_id=src.publication_id
				AND prev.chat_id=src.chat_id AND prev.contact_id=src.contact_id AND prev.binding_revision=src.binding_revision
				AND prev.state='sent' AND prev.outgoing_id=sent.id AND prev.handoff_action IN ('prompt','offer')
				AND prev.confirmation_expires_at>clock_timestamp()
				AND prev.created_at>now()-interval '16 minutes' AND ($4::timestamptz IS NULL OR prev.created_at>$4)
			WHERE src.account_id=$1 AND src.id=$2`, j.Run.Account, j.Run.ID, j.IncomingIDs[0], j.contextAfter(), j.Question).Scan(&j.PendingOffer, &reflected)
		if err == nil && reflected {
			return ErrAIBotLoop
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}
	j.Profile.RuntimeOfferPending = j.PendingOffer != uuid.Nil
	if local, ok := j.Profile.LocalHandoff(j.Question, j.Profile.RuntimeOfferPending); ok {
		if local.HandoffReason == "opt_out" {
			return ErrAIBotOptOut
		}
		if local.Text == "" {
			return ErrAIBotDenied
		}
		j.LocalReply = &local
	}
	return nil
}

// The most recent eligible job wins. Keep short consecutive fragments without
// re-reading ambient CRM history. Resolve the same bounded set again before
// the actual send to catch edits, withdrawals, new alias conflicts or resets.
func (j *AIDelivery) collectBurst(ctx context.Context, q aiBotControlQuery) error {
	j.IncomingIDs = []uuid.UUID{j.Incoming}
	if j.Profile.HandoffMode == "" {
		return nil
	}
	rows, err := q.Query(ctx, `SELECT m.id,coalesce(CASE WHEN part.id IS NOT NULL THEN m.body END,'')
		FROM ai_bot_runs src
		JOIN messages last ON last.account_id=src.account_id AND last.chat_id=src.chat_id AND last.id=src.incoming_id
		JOIN LATERAL (
			SELECT msg.id,msg.account_id,msg.chat_id,msg.timestamp,msg.created_at,msg.body,msg.provider,msg.device_id,
			       msg.from_jid,msg.sender,msg.is_from_me,msg.message_type,msg.media_url,msg.is_revoked,msg.is_edited,
			       msg.is_view_once,msg.mcp_hide_after,msg.wa_inbound_lid
			FROM messages msg
			WHERE msg.account_id=last.account_id AND msg.chat_id=last.chat_id
			  AND (msg.timestamp,msg.created_at,msg.id)<(last.timestamp,last.created_at,last.id)
			  AND msg.timestamp>=last.timestamp-interval '6 seconds'
			ORDER BY msg.timestamp DESC,msg.created_at DESC,msg.id DESC LIMIT 5
		) m ON TRUE
		LEFT JOIN ai_bot_runs part ON part.account_id=src.account_id AND part.incoming_id=m.id
		  AND part.publication_id=src.publication_id AND part.chat_id=src.chat_id
		  AND part.binding_revision=src.binding_revision AND part.contact_id=src.contact_id
		  AND part.state IN ('skipped','queued') AND NOT part.hard_stop
		  AND m.device_id=last.device_id AND m.provider=last.provider AND m.from_jid=last.from_jid
		  AND m.created_at>=last.created_at-interval '6 seconds' AND m.timestamp>=clock_timestamp()-interval '5 minutes'
		  AND ($3::timestamptz IS NULL OR (m.timestamp>$3 AND m.created_at>$3 AND part.created_at>$3))
		  AND m.sender IS NULL AND NOT m.is_from_me AND m.message_type='text' AND m.media_url IS NULL
		  AND NOT coalesce(m.is_revoked,false) AND NOT coalesce(m.is_edited,false) AND NOT coalesce(m.is_view_once,false)
		  AND m.mcp_hide_after IS NULL AND length(m.body) BETWEEN 1 AND 2000
		  AND NOT EXISTS (SELECT FROM whatsapp_message_aliases a WHERE a.account_id=m.account_id AND a.alias_message_id=m.id)
		  AND (m.wa_inbound_lid IS NULL OR EXISTS (
		    SELECT FROM whatsapp_identity_scopes s JOIN whatsapp_transport_pairs t
		        ON t.account_id=s.account_id AND t.device_id=s.device_id AND t.session_generation=s.session_generation
		        AND t.pn_jid=m.from_jid AND t.lid_jid=m.wa_inbound_lid
		    WHERE s.account_id=m.account_id AND s.device_id=m.device_id AND s.session_fingerprint=$4::text))
		WHERE src.account_id=$1 AND src.id=$2
		ORDER BY m.timestamp DESC,m.created_at DESC,m.id DESC`, j.Run.Account, j.Run.ID, j.contextAfter(), j.Line.Session)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var body string
		if err = rows.Scan(&id, &body); err != nil {
			return err
		}
		if strings.TrimSpace(body) == "" || !domain.SafeAIBotText(body+"\n"+j.Question, domain.AIBotMaxMessage) {
			break
		}
		j.IncomingIDs = append([]uuid.UUID{id}, j.IncomingIDs...)
		j.Question = body + "\n" + j.Question
	}
	return rows.Err()
}
