package repository

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

type AIBotConversation struct {
	Follows               []AIFollowSummary `json:"follows,omitempty"`
	Suggestions           bool              `json:"suggestions,omitempty"`
	Suggestion            *AISuggestion     `json:"suggestion,omitempty"`
	ReplyFallback         string            `json:"reply_fallback,omitempty"`
	PauseUntil            *time.Time        `json:"pause_until,omitempty"`
	ChangedAt             *time.Time        `json:"changed_at,omitempty"`
	Processing            bool              `json:"processing"`
	BotID                 uuid.UUID         `json:"bot_id"`
	PublicationID         uuid.UUID         `json:"publication_id"`
	AgentName             string            `json:"agent_name"`
	HandoffReason         string            `json:"handoff_reason,omitempty"`
	HandoffStatus         string            `json:"handoff_status,omitempty"`
	ConfirmationExpiresAt *time.Time        `json:"confirmation_expires_at,omitempty"`
	ID                    uuid.UUID         `json:"id"`
	Name                  string            `json:"name"`
	Phone                 string            `json:"phone"`
	PrivateJID            string            `json:"private_jid,omitempty"`
	State                 string            `json:"state"`
	LastAt                *time.Time        `json:"last_at"`
	Version               string            `json:"version"`
	digest                []byte
	contact               uuid.UUID
	binding, revision     int64
}

func (r AIBotConversation) address() string {
	if r.PrivateJID != "" {
		return r.PrivateJID
	}
	return r.Phone + "@s.whatsapp.net"
}

type aiBotControlQuery interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// LastAt can be null on chats with no history. Keep full server precision
// and use the ID to break ties instead of shifting pages as activity changes.
type AgentConversationCursor struct {
	ID     uuid.UUID  `json:"id"`
	LastAt *time.Time `json:"last_at"`
}

type AgentConversationFilter struct {
	Search string                   `json:"search"`
	Filter string                   `json:"filter"`
	Cursor *AgentConversationCursor `json:"cursor"`
}

func (f AgentConversationFilter) Valid() bool {
	if !domain.SafeAIBotText(f.Search, 100) || f.Cursor != nil && f.Cursor.ID == uuid.Nil {
		return false
	}
	switch f.Filter {
	case "", "automatic", "team", "review", "excluded", "follow", "scheduled", "interested", "silent", "suggestion":
		return true
	}
	return false
}

const conversationPageSize = 25

var conversationNumber = strings.NewReplacer("+", "", " ", "", "-", "", "(", "", ")", "", ".", "")

func (r *BotRepository) SearchAIConversations(ctx context.Context, actor AIBotActor, bot, publication uuid.UUID, phone string, filter AgentConversationFilter) ([]AIBotConversation, *AgentConversationCursor, error) {
	if bot == uuid.Nil || publication == uuid.Nil || !filter.Valid() {
		return nil, nil, ErrAIBotControl
	}
	rows, err := agentConversationRows(ctx, r.db, actor, bot, publication, phone, nil, filter)
	if err != nil || len(rows) <= conversationPageSize {
		return rows, nil, err
	}
	last := rows[conversationPageSize-1]
	return rows[:conversationPageSize], &AgentConversationCursor{ID: last.ID, LastAt: last.LastAt}, nil
}

func aiConversations(ctx context.Context, q aiBotControlQuery, actor AIBotActor, bot, publication uuid.UUID, phone string, chat *uuid.UUID) ([]AIBotConversation, error) {
	rows, err := agentConversationRows(ctx, q, actor, bot, publication, phone, chat, AgentConversationFilter{})
	if len(rows) > conversationPageSize {
		rows = rows[:conversationPageSize]
	}
	return rows, err
}

// When filtering on live status, there may be many candidates before the
// first page is filled. Build the same set of sibling IDs once per line
// instead of scanning every device for every chat. All checks are shared.
const aiBotFilteredScopeSQL = ` LEFT JOIN LATERAL (
        SELECT peer.jid, array_agg(peer.id) AS ids FROM chats peer
        JOIN devices sibling ON sibling.account_id=peer.account_id AND sibling.id=peer.device_id
        WHERE peer.account_id=p.account_id
          AND ` + aiBotPeerLineSQL + `
        GROUP BY peer.jid
    ) pair ON pair.jid=c.jid ` + aiBotControlChecksSQL

// Apply the search before the page boundary. For a specific state we must
// evaluate the exact same live gate as the worker, not a client-side guess
// restricted to the first 25 chats. No message bodies leave the database.
func agentConversationRows(ctx context.Context, q aiBotControlQuery, actor AIBotActor, bot, publication uuid.UUID, phone string, chat *uuid.UUID, filter AgentConversationFilter) ([]AIBotConversation, error) {
	search := strings.TrimSpace(filter.Search)
	number := conversationNumber.Replace(search)
	if strings.Trim(number, "0123456789") != "" {
		number = ""
	}
	var before *uuid.UUID
	var stamp *time.Time
	if filter.Cursor != nil {
		before, stamp = &filter.Cursor.ID, filter.Cursor.LastAt
	}
	// Keep the one-chat route indexable even with a generic prepared plan.
	// An optional OR predicate could otherwise walk an entire line on each switch.
	matchChat := "$6::uuid IS NULL"
	capacity := conversationPageSize + 1
	if chat != nil {
		matchChat = "c.id=$6::uuid"
		capacity = 1
	}
	scope := aiBotControlScopeSQL
	if filter.Filter != "" {
		scope = aiBotFilteredScopeSQL
	}
	rows, err := q.Query(ctx, `SELECT c.id,c.display_name,c.jid,gate.mode,c.last_message_at,ctl.suggestions,follow.items,
       encode(sha256(convert_to(concat_ws(':',p.id,p.device_id,c.id,c.jid,c.contact_id,c.binding_revision,c.state_version,
          gate.mode,h.revision,held.started_at,held.notice,stopped.handoff,stopped.restricted,staff.last_action,pending.inflight,agent_exclusion.changed_at),'UTF8')),'hex'),
       `+aiBotPeerSQL+`,c.contact_id,c.binding_revision,coalesce(h.revision,0),
       p.bot_id,p.id,coalesce(p.profile->>'name',''),CASE WHEN held.started_at IS NOT NULL THEN 'accepted' ELSE coalesce(last_turn.handoff_reason,'') END,coalesce(last_turn.reply_fallback,''),
       CASE WHEN held.started_at IS NOT NULL THEN
          CASE WHEN held.notice='notified' AND NOT EXISTS(SELECT FROM messages acknowledged
            WHERE acknowledged.account_id=held.account_id AND acknowledged.chat_id=held.chat_id AND acknowledged.id=held.outgoing_id
              AND acknowledged.is_from_me AND NOT acknowledged.is_revoked AND acknowledged.status<>'failed') THEN 'failed' ELSE held.notice END
          WHEN last_turn.state='uncertain' THEN 'uncertain'
          WHEN last_turn.state='handoff' AND last_turn.handoff_action IN ('notice','prompt') THEN
             CASE WHEN last_turn.outgoing_id IS NULL OR last_turn.status='failed' OR last_turn.revoked THEN 'failed' ELSE 'notified' END
          WHEN last_turn.state='handoff' THEN 'silent'
          WHEN last_turn.handoff_action='decline' THEN 'declined'
          WHEN last_turn.handoff_action IN ('prompt','offer') THEN
             CASE WHEN last_turn.state='provider_error' OR last_turn.status='failed' THEN 'failed'
                  WHEN last_turn.confirmation_expires_at>clock_timestamp() AND NOT last_turn.revoked
                    AND NOT EXISTS (SELECT FROM ai_agent_memory mem WHERE mem.account_id=p.account_id AND mem.bot_id=p.bot_id
                        AND mem.scope_digest=`+aiAgentScopeSQL+` AND mem.context_after>=last_turn.created_at) THEN 'confirming'
                  ELSE 'expired' END
          ELSE '' END,
       last_turn.confirmation_expires_at,
       EXISTS(SELECT FROM ai_bot_runs active_turn WHERE active_turn.account_id=p.account_id AND active_turn.chat_id=c.id
          AND active_turn.publication_id=p.id AND active_turn.contact_id=c.contact_id AND active_turn.binding_revision=c.binding_revision
          AND active_turn.state IN ('queued','processing','generating','sending') AND active_turn.created_at>now()-interval '6 minutes'),
       CASE gate.mode
         WHEN 'human' THEN greatest(staff.last_action,h.manual_at)
         WHEN 'paused' THEN h.updated_at
         WHEN 'handoff' THEN coalesce(held.started_at,stopped.handoff)
         WHEN 'protected' THEN stopped.restricted
         WHEN 'pending' THEN greatest(pending.inflight,h.manual_at)
         WHEN 'excluded' THEN agent_exclusion.changed_at
       END,
       CASE gate.mode
         WHEN 'human' THEN greatest(staff.last_action,h.manual_at)+interval '24 hours'
         WHEN 'handoff' THEN CASE WHEN held.started_at IS NULL THEN stopped.handoff+interval '24 hours' END
         WHEN 'protected' THEN stopped.restricted+interval '24 hours'
         WHEN 'pending' THEN greatest(pending.inflight+interval '24 hours',h.manual_at+interval '30 seconds')
       END
       FROM ai_bot_publications p
       JOIN (`+aiBotAdminSQL+`) viewer ON viewer.account_id=p.account_id AND viewer.user_id=$2
       JOIN (`+aiBotAdminSQL+`) publisher ON publisher.account_id=p.account_id AND publisher.user_id=p.activated_by
            AND publisher.membership=p.activated_membership
       JOIN (`+aiBotLinesSQL+`) d ON d.account_id=p.account_id AND d.id=p.device_id AND d.provider=p.provider
            AND d.binding=p.line_binding AND d.generation=p.line_generation AND d.phone=p.line_phone AND d.reason=''
       JOIN ai_bot_credentials k ON k.account_id=p.account_id AND k.revision=p.key_revision AND k.ciphertext IS NOT NULL
       CROSS JOIN LATERAL (
         SELECT c.id,c.account_id,c.contact_id,c.binding_revision,c.state_version,c.last_message_at,c.jid,
           coalesce(nullif(trim(ct.name),''),nullif(trim(c.name),''),'') display_name
         FROM chats c JOIN contacts ct ON ct.account_id=c.account_id AND ct.id=c.contact_id
         WHERE c.account_id=p.account_id AND c.device_id=p.device_id AND `+matchChat+`
           AND `+aiBotEligibleChatSQL+`
           AND NOT EXISTS(SELECT FROM contact_suppressions cs WHERE cs.account_id=c.account_id AND cs.active
               AND ((cs.identity_type='jid' AND cs.normalized_value=c.jid)
                 OR (cs.identity_type='phone' AND c.jid=cs.normalized_value||'@s.whatsapp.net')))
           AND ((p.provider='whatsapp_cloud_api' AND c.cloud_address_retired_at IS NULL
               AND c.binding_state<>'conflict' AND c.channel_key='whatsapp_cloud_api:'||p.device_id::text)
             OR (p.provider='whatsapp_web' AND c.binding_state='verified_continuity'
               AND c.channel_key='whatsapp_web_owner:'||c.whatsapp_owner_id::text AND EXISTS (
                    SELECT FROM whatsapp_device_owner_epochs e WHERE e.account_id=p.account_id AND e.device_id=p.device_id
                      AND e.owner_id=c.whatsapp_owner_id AND e.id::text=p.line_binding AND e.ended_at IS NULL)))
           AND ($5::text='' OR c.jid=$5::text||'@s.whatsapp.net')
           AND ($9::text='' OR ($10::text<>'' AND c.jid NOT LIKE '%@lid' AND strpos(split_part(c.jid,'@',1),$10)>0)
                OR strpos(lower(translate(coalesce(nullif(trim(ct.name),''),c.name,''),'ÁÉÍÓÚÜÑáéíóúüñ','AEIOUUNaeiouun')),
                          lower(translate($9,'ÁÉÍÓÚÜÑáéíóúüñ','AEIOUUNaeiouun')))>0)
           AND ($11::uuid IS NULL OR c.last_message_at < $12::timestamptz
                OR (c.last_message_at IS NULL AND $12::timestamptz IS NOT NULL)
                OR (c.last_message_at IS NOT DISTINCT FROM $12 AND c.id>$11))
         ORDER BY c.last_message_at DESC NULLS LAST,c.id LIMIT CASE WHEN $13::text='' THEN $14::int END
       ) c `+scope+followListSQL+`
       LEFT JOIN LATERAL (
         SELECT result.created_at,result.handoff_reason,result.reply_fallback,result.handoff_action,result.confirmation_expires_at,result.state,
            result.outgoing_id,sent.status,sent.created_at AS sent_created,sent.timestamp AS sent_at,(sent.id IS NULL OR coalesce(sent.is_revoked,false) OR coalesce(sent.is_edited,false)) AS revoked
         FROM ai_bot_runs result LEFT JOIN messages sent ON sent.account_id=result.account_id AND sent.chat_id=result.chat_id
            AND sent.id=result.outgoing_id AND sent.is_from_me AND sent.sender->>'origin'='ai_bot'
         WHERE result.account_id=p.account_id AND result.chat_id=c.id AND result.publication_id=p.id
            AND result.contact_id=c.contact_id AND result.binding_revision=c.binding_revision
            AND (result.state IN ('handoff','sent','uncertain') OR
                 (result.state='provider_error' AND result.handoff_action IN ('prompt','offer')))
            AND (ctl.context_after IS NULL OR result.created_at>ctl.context_after)
            AND (agent_exclusion.changed_at IS NULL OR result.created_at>agent_exclusion.changed_at)
            AND result.created_at>=now()-interval '24 hours'
         ORDER BY result.created_at DESC,result.id DESC LIMIT 1
       ) last_turn ON gate.mode IN ('automatic','protected','handoff')
          -- Match the live consent check even if the new message had no
          -- response. A superseded offer is no longer awaiting a decision.
          AND NOT (last_turn.state='sent' AND last_turn.handoff_action IN ('prompt','offer') AND EXISTS (
              SELECT FROM messages newer WHERE newer.account_id=p.account_id AND newer.chat_id=c.id
                AND newer.timestamp>=date_trunc('second',last_turn.sent_at)
                AND newer.created_at>last_turn.sent_created))
       WHERE p.account_id=$1 AND ((p.bot_id=$3 AND p.id=$4) OR ($8::boolean AND $6::uuid IS NOT NULL)) AND p.active AND `+aiPublishedModelSQL+` AND p.model=ANY($7::text[])
         AND ($13='' OR (gate.mode=$13 AND NOT ($13='automatic' AND ctl.suggestions)) OR ($13='suggestion' AND ctl.suggestions AND gate.mode='automatic') OR ($13='follow' AND follow.items IS NOT NULL) OR ($13='scheduled' AND follow.scheduled AND gate.mode='automatic') OR ($13='interested' AND follow.interested) OR ($13='silent' AND follow.silent) OR ($13='team' AND gate.mode IN ('human','paused','handoff'))
            OR ($13='review' AND gate.mode IN ('pending','protected')))
       ORDER BY c.last_message_at DESC NULLS LAST,c.id LIMIT $14`, actor.Account, actor.User, bot, publication, phone, chat, domain.AIBotModels(), bot == uuid.Nil && publication == uuid.Nil, search, number, before, stamp, filter.Filter, conversationPageSize+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]AIBotConversation, 0, capacity)
	for rows.Next() {
		var item AIBotConversation
		var jid string
		if err = rows.Scan(&item.ID, &item.Name, &jid, &item.State, &item.LastAt, &item.Suggestions, &item.Follows, &item.Version,
			&item.digest, &item.contact, &item.binding, &item.revision, &item.BotID, &item.PublicationID, &item.AgentName, &item.HandoffReason, &item.ReplyFallback, &item.HandoffStatus, &item.ConfirmationExpiresAt, &item.Processing, &item.ChangedAt, &item.PauseUntil); err != nil {
			return nil, err
		}
		if privateAIPeer.MatchString(jid) {
			item.PrivateJID = jid
			if item.Name == jid || item.Name == strings.TrimSuffix(jid, "@lid") {
				item.Name = ""
			}
		} else {
			item.Phone = strings.TrimSuffix(jid, "@s.whatsapp.net")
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

// Manual control persists until explicitly resumed. A temporary team pause
// can be extended or released, but safety holds are never user-overridable.
func canChangeAIConversation(state string, take bool) bool {
	switch state {
	case "automatic":
		return take
	case "paused":
		return !take
	case "human", "handoff":
		return true
	default:
		return false
	}
}

func (r *BotRepository) ControlAIConversation(ctx context.Context, actor AIBotActor, bot, publication, chat uuid.UUID, version string, take bool) error {
	return r.SetAIConversationMode(ctx, actor, bot, publication, chat, version, take, false)
}

func (r *BotRepository) SetAIConversationMode(ctx context.Context, actor AIBotActor, bot, publication, chat uuid.UUID, version string, take, suggest bool) error {
	if take && suggest {
		return ErrAIBotControl
	}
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
		switching := row.State == "automatic" && !take && row.Suggestions != suggest
		if !switching && !canChangeAIConversation(row.State, take) {
			return ErrAIBotControl
		}
		if !take {
			// The worker also checks alternate and legacy blocked addresses.
			blocked, err := aiRecipientSuppressed(ctx, tx, actor.Account, row.address())
			if err != nil {
				return err
			}
			if blocked {
				return ErrAIBotControl
			}
		}
		// The credential lock stops new sends from starting. A turn already
		// handed to the provider cannot be cancelled by changing this control.
		var sending bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM ai_bot_runs
		  WHERE account_id=$1 AND chat_id=$2 AND state='sending')`, actor.Account, chat).Scan(&sending); err != nil {
			return err
		}
		if sending {
			return ErrAIBotSending
		}
		if !take {
			if _, err = tx.Exec(ctx, `DELETE FROM ai_agent_handoffs WHERE account_id=$1 AND peer_digest=$2`, actor.Account, row.digest); err != nil {
				return err
			}
		}
		if take {
			if _, err = tx.Exec(ctx, cancelChatFollowSQL, actor.Account, chat); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, "DELETE FROM ai_agent_suggestions WHERE account_id=$1 AND chat_id=$2", actor.Account, chat); err != nil {
			return err
		}
		// The resume time excludes every already persisted incoming message.
		// It cannot clear provider uncertainty, a customer opt-out or a
		// subsequent human response. The key-row lock serializes bot sends.
		return aiChanged(tx.Exec(ctx, `INSERT INTO ai_bot_chat_controls
           (account_id,peer_digest,paused,publication_id,chat_id,contact_id,binding_revision,updated_by,resumed_at,updated_at,suggesting_since,context_after)
           SELECT $1,$2,$3,$4,$5,$6,$7,$8,CASE WHEN NOT $3 THEN stamp END,stamp,CASE WHEN $10::boolean THEN stamp END,
             CASE WHEN NOT $11::boolean AND (NOT $3 OR $10) THEN stamp END FROM (SELECT clock_timestamp() AS stamp) v WHERE true
           ON CONFLICT(account_id,peer_digest) DO UPDATE SET paused=EXCLUDED.paused,publication_id=EXCLUDED.publication_id,
             chat_id=EXCLUDED.chat_id,contact_id=EXCLUDED.contact_id,binding_revision=EXCLUDED.binding_revision,
             resumed_at=EXCLUDED.resumed_at,suggesting_since=EXCLUDED.suggesting_since,updated_by=EXCLUDED.updated_by,updated_at=clock_timestamp(),
             context_after=CASE WHEN $11 AND ai_bot_chat_controls.publication_id=EXCLUDED.publication_id
               AND ai_bot_chat_controls.chat_id=EXCLUDED.chat_id AND ai_bot_chat_controls.contact_id=EXCLUDED.contact_id
               AND ai_bot_chat_controls.binding_revision=EXCLUDED.binding_revision
               THEN ai_bot_chat_controls.context_after ELSE EXCLUDED.context_after END,
             revision=ai_bot_chat_controls.revision+1
           WHERE ai_bot_chat_controls.revision=$9`, actor.Account, row.digest, take || suggest, publication, chat, row.contact, row.binding, actor.User, row.revision, suggest, switching))
	})
}
