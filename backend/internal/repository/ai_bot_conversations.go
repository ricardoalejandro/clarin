package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

type AIBotConversation struct {
	Processing            bool       `json:"processing"`
	BotID                 uuid.UUID  `json:"bot_id"`
	PublicationID         uuid.UUID  `json:"publication_id"`
	AgentName             string     `json:"agent_name"`
	HandoffReason         string     `json:"handoff_reason,omitempty"`
	HandoffStatus         string     `json:"handoff_status,omitempty"`
	ConfirmationExpiresAt *time.Time `json:"confirmation_expires_at,omitempty"`
	ID                    uuid.UUID  `json:"id"`
	Name                  string     `json:"name"`
	Phone                 string     `json:"phone"`
	State                 string     `json:"state"`
	LastAt                *time.Time `json:"last_at"`
	Version               string     `json:"version"`
	digest                []byte
	contact               uuid.UUID
	binding, revision     int64
}

type aiBotControlQuery interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// Bound the candidate set before inspecting the most recent activity. No
// snippets, text bodies, provider identifiers or sender details leave SQL.
func aiConversations(ctx context.Context, q aiBotControlQuery, actor AIBotActor, bot, publication uuid.UUID, phone string, chat *uuid.UUID) ([]AIBotConversation, error) {
	rows, err := q.Query(ctx, `SELECT c.id,c.display_name,split_part(c.jid,'@',1),gate.mode,c.last_message_at,
       encode(sha256(convert_to(concat_ws(':',p.id,c.id,c.contact_id,c.binding_revision,c.state_version,
          gate.mode,h.revision,stopped.handoff,stopped.restricted,staff.last_action,pending.inflight),'UTF8')),'hex'),
       `+aiBotPeerSQL+`,c.contact_id,c.binding_revision,coalesce(h.revision,0),
       p.bot_id,p.id,coalesce(p.profile->>'name',''),coalesce(last_turn.handoff_reason,''),
       CASE WHEN last_turn.state='uncertain' THEN 'uncertain'
          WHEN last_turn.state='handoff' AND last_turn.handoff_action IN ('notice','prompt') THEN
             CASE WHEN last_turn.outgoing_id IS NULL OR last_turn.status='failed' OR last_turn.revoked THEN 'failed' ELSE 'notified' END
          WHEN last_turn.state='handoff' THEN 'silent'
          WHEN last_turn.handoff_action='decline' THEN 'declined'
          WHEN last_turn.handoff_action IN ('prompt','offer') THEN
             CASE WHEN last_turn.status='failed' THEN 'failed'
                  WHEN last_turn.confirmation_expires_at>clock_timestamp() AND NOT last_turn.revoked
                    AND NOT EXISTS (SELECT FROM ai_agent_memory mem WHERE mem.account_id=p.account_id AND mem.bot_id=p.bot_id
                        AND mem.scope_digest=`+aiAgentScopeSQL+` AND mem.context_after>=last_turn.created_at) THEN 'confirming'
                  ELSE 'expired' END
          ELSE '' END,
       last_turn.confirmation_expires_at,
       EXISTS(SELECT FROM ai_bot_runs active_turn WHERE active_turn.account_id=p.account_id AND active_turn.chat_id=c.id
          AND active_turn.publication_id=p.id AND active_turn.contact_id=c.contact_id AND active_turn.binding_revision=c.binding_revision
          AND active_turn.state IN ('queued','processing','generating','sending') AND active_turn.created_at>now()-interval '6 minutes')
       FROM ai_bot_publications p
       JOIN (`+aiBotAdminSQL+`) viewer ON viewer.account_id=p.account_id AND viewer.user_id=$2
       JOIN (`+aiBotAdminSQL+`) publisher ON publisher.account_id=p.account_id AND publisher.user_id=p.activated_by
            AND publisher.membership=p.activated_membership
       JOIN (`+aiBotLinesSQL+`) d ON d.account_id=p.account_id AND d.id=p.device_id AND d.provider=p.provider
            AND d.binding=p.line_binding AND d.generation=p.line_generation AND d.phone=p.line_phone AND d.reason=''
       JOIN ai_bot_credentials k ON k.account_id=p.account_id AND k.revision=p.key_revision AND k.ciphertext IS NOT NULL
       CROSS JOIN LATERAL (
         SELECT x.id,x.account_id,x.contact_id,x.binding_revision,x.state_version,x.last_message_at,x.jid,
           coalesce(nullif(trim(ct.name),''),nullif(trim(x.name),''),'') display_name
         FROM chats x JOIN contacts ct ON ct.account_id=x.account_id AND ct.id=x.contact_id AND NOT ct.is_group
         WHERE x.account_id=p.account_id AND x.device_id=p.device_id AND x.canonical_chat_id IS NULL AND NOT x.is_archived
           AND NOT ct.do_not_contact AND x.jid ~ '^[1-9][0-9]{6,14}@s[.]whatsapp[.]net$'
           AND x.jid<>p.line_phone||'@s.whatsapp.net'
           AND (x.jid=ct.jid OR EXISTS(SELECT FROM contact_aliases ca WHERE ca.account_id=x.account_id
               AND ca.contact_id=ct.id AND ca.alias_type='jid' AND ca.normalized_value=x.jid))
           AND ((p.provider='whatsapp_cloud_api' AND x.cloud_address_retired_at IS NULL
               AND x.binding_state<>'conflict' AND x.channel_key='whatsapp_cloud_api:'||p.device_id::text)
             OR (p.provider='whatsapp_web' AND x.binding_state='verified_continuity'
               AND x.channel_key='whatsapp_web_owner:'||x.whatsapp_owner_id::text AND EXISTS (
                    SELECT FROM whatsapp_device_owner_epochs e WHERE e.account_id=p.account_id AND e.device_id=p.device_id
                      AND e.owner_id=x.whatsapp_owner_id AND e.id::text=p.line_binding AND e.ended_at IS NULL)))
           AND (p.audience='all' OR split_part(x.jid,'@',1)=ANY(p.pilot_phones))
           AND ($5::text='' OR x.jid=$5::text||'@s.whatsapp.net') AND ($6::uuid IS NULL OR x.id=$6::uuid)
         ORDER BY x.last_message_at DESC NULLS LAST,x.id LIMIT 25
       ) c `+aiBotControlScopeSQL+`
       LEFT JOIN LATERAL (
         SELECT result.created_at,result.handoff_reason,result.handoff_action,result.confirmation_expires_at,result.state,
            result.outgoing_id,sent.status,(sent.id IS NULL OR coalesce(sent.is_revoked,false) OR coalesce(sent.is_edited,false)) AS revoked
         FROM ai_bot_runs result LEFT JOIN messages sent ON sent.account_id=result.account_id AND sent.chat_id=result.chat_id
            AND sent.id=result.outgoing_id AND sent.is_from_me AND sent.sender->>'origin'='ai_bot'
         WHERE result.account_id=p.account_id AND result.chat_id=c.id AND result.publication_id=p.id
            AND result.contact_id=c.contact_id AND result.binding_revision=c.binding_revision
            AND result.state IN ('handoff','sent','uncertain')
            AND (ctl.resumed_at IS NULL OR result.created_at>ctl.resumed_at) AND result.created_at>=now()-interval '24 hours'
         ORDER BY result.created_at DESC,result.id DESC LIMIT 1
       ) last_turn ON gate.mode IN ('automatic','protected','handoff')
       WHERE p.account_id=$1 AND ((p.bot_id=$3 AND p.id=$4) OR ($8::boolean AND $6::uuid IS NOT NULL)) AND p.active AND `+aiPublishedModelSQL+` AND p.model=ANY($7::text[])
       ORDER BY c.last_message_at DESC NULLS LAST,c.id`, actor.Account, actor.User, bot, publication, phone, chat, domain.AIBotModels(), bot == uuid.Nil && publication == uuid.Nil)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]AIBotConversation, 0, 25)
	for rows.Next() {
		var item AIBotConversation
		if err = rows.Scan(&item.ID, &item.Name, &item.Phone, &item.State, &item.LastAt, &item.Version,
			&item.digest, &item.contact, &item.binding, &item.revision, &item.BotID, &item.PublicationID, &item.AgentName, &item.HandoffReason, &item.HandoffStatus, &item.ConfirmationExpiresAt, &item.Processing); err != nil {
			return nil, err
		}
		if !domain.SafeAIBotText(item.Name, 120) {
			item.Name = ""
		}
		if !domain.SafeAIBotText(item.AgentName, 64) {
			item.AgentName = ""
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

// A direct chat lookup uses the identical admin, publication and identity
// checks as the management list, including the revision used by Resume.
func (r *BotRepository) AIConversation(ctx context.Context, actor AIBotActor, chat uuid.UUID) (*AIBotConversation, error) {
	if chat == uuid.Nil {
		return nil, ErrAIBotDenied
	}
	rows, err := aiConversations(ctx, r.db, actor, uuid.Nil, uuid.Nil, "", &chat)
	if err != nil || len(rows) != 1 {
		return nil, err
	}
	return &rows[0], nil
}

func (r *BotRepository) AIConversations(ctx context.Context, actor AIBotActor, bot, publication uuid.UUID, phone string) ([]AIBotConversation, error) {
	return aiConversations(ctx, r.db, actor, bot, publication, phone, nil)
}

func (r *BotRepository) ControlAIConversation(ctx context.Context, actor AIBotActor, bot, publication, chat uuid.UUID, version string, take bool) error {
	if bot == uuid.Nil || publication == uuid.Nil || chat == uuid.Nil {
		return ErrAIBotControl
	}
	return r.aiWrite(ctx, actor, func(tx pgx.Tx) error {
		rows, err := aiConversations(ctx, tx, actor, bot, publication, "", &chat)
		if err != nil {
			return err
		}
		if len(rows) != 1 || rows[0].Version != version {
			return ErrAIBotControl
		}
		row := rows[0]
		if take {
			if row.State != "automatic" && row.State != "human" && row.State != "handoff" {
				return ErrAIBotControl
			}
		} else if row.State != "paused" && row.State != "human" && row.State != "handoff" {
			return ErrAIBotControl
		}
		// The resume time excludes every already persisted incoming message.
		// It cannot clear provider uncertainty, a customer opt-out or a
		// subsequent human response. The key-row lock serializes bot sends.
		return aiChanged(tx.Exec(ctx, `INSERT INTO ai_bot_chat_controls
           (account_id,peer_digest,paused,publication_id,chat_id,contact_id,binding_revision,updated_by,resumed_at,updated_at)
           VALUES ($1,$2,$3,$4,$5,$6,$7,$8,CASE WHEN NOT $3 THEN clock_timestamp() END,clock_timestamp())
           ON CONFLICT(account_id,peer_digest) DO UPDATE SET paused=EXCLUDED.paused,publication_id=EXCLUDED.publication_id,
             chat_id=EXCLUDED.chat_id,contact_id=EXCLUDED.contact_id,binding_revision=EXCLUDED.binding_revision,
             resumed_at=EXCLUDED.resumed_at,updated_by=EXCLUDED.updated_by,updated_at=clock_timestamp(),
             revision=ai_bot_chat_controls.revision+1
           WHERE ai_bot_chat_controls.revision=$9`, actor.Account, row.digest, take, publication, chat, row.contact, row.binding, actor.User, row.revision))
	})
}
