package repository

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/aibot"
	"github.com/naperu/clarin/internal/domain"
)

type AIAgentMemory struct {
	Enabled     bool               `json:"enabled"`
	Version     string             `json:"version"`
	Preferences AIAgentPreferences `json:"preferences"`
	Source      string             `json:"source,omitempty"`
	UpdatedAt   *time.Time         `json:"updated_at,omitempty"`
	ExpiresAt   *time.Time         `json:"expires_at,omitempty"`
	Events      []AIAgentEvent     `json:"events"`
	Turns       []domain.AIBotTurn `json:"turns"`
	Summary     []domain.AIBotTurn `json:"summary,omitempty"`
}

type aiMemoryRuntime struct {
	scope            []byte
	memoryVersion    uuid.UUID
	clearedAt        *time.Time
	historyAfter     *time.Time
	memory           AIAgentMemory
	knowledgeVersion string
	historyVersions  []string
	// Never export the relay guard or raw history candidates to the dashboard.
	relay         []domain.AIBotTurn
	historyInputs []uuid.UUID
}

func (j *AIDelivery) contextAfter() *time.Time {
	if j.clearedAt != nil && (j.historyAfter == nil || j.clearedAt.After(*j.historyAfter)) {
		return j.clearedAt
	}
	return j.historyAfter
}

// Keep unanswered fragments and signals on the current side of a mode
// change, even when earlier approved exchanges remain valid history.
func (j *AIDelivery) inputAfter() *time.Time {
	after := j.contextAfter()
	if j.ResumedAt != nil && (after == nil || j.ResumedAt.After(*after)) {
		return j.ResumedAt
	}
	return after
}

// Parameterized by the publication p and its verified private chat c.
const aiAgentScopeSQL = `sha256(convert_to(jsonb_build_array(p.account_id,p.bot_id,p.line_phone,
            p.provider,p.device_id,p.line_binding,p.line_generation,c.id,c.binding_revision,c.contact_id,c.jid)::text,'UTF8'))`

// Called after aiBotDeliverySQL or aiConversations has verified actor, line,
// publication, contact and chat. A republish can keep explicit preferences,
// but any identity or session change produces a different memory namespace.
func (j *AIDelivery) resolveMemoryBoundary(ctx context.Context, tx pgx.Tx) error {
	m := &j.memory
	m.Enabled = j.Profile.MemoryEnabled
	var fresh bool
	err := tx.QueryRow(ctx, `SELECT k.scope_digest,coalesce(m.version,'00000000-0000-0000-0000-000000000000'::uuid),
        greatest(m.context_after,x.changed_at,ctx.cleared_at,c.ai_recall_after),h.context_after,coalesce(m.language,''),coalesce(m.tone,''),coalesce(m.detail,''),coalesce(m.preferred_day,''),
        coalesce(m.event_id::text,''),coalesce(m.source,''),m.updated_at,least(m.expires_at,m.updated_at+interval '168 hours'),coalesce(least(m.expires_at,m.updated_at+interval '168 hours')>clock_timestamp(),false)
        FROM ai_bot_publications p
        JOIN chats c ON c.account_id=p.account_id AND c.device_id=p.device_id AND c.id=$3 AND c.binding_revision=$4 AND c.jid=$5
        CROSS JOIN LATERAL (SELECT `+aiAgentScopeSQL+` AS scope_digest) k
        LEFT JOIN ai_bot_chat_controls h ON h.account_id=p.account_id AND h.peer_digest=`+aiBotPeerSQL+`
            AND h.publication_id=p.id AND h.chat_id=c.id AND h.contact_id=c.contact_id AND h.binding_revision=c.binding_revision
        LEFT JOIN ai_agent_memory m ON m.account_id=p.account_id AND m.bot_id=p.bot_id AND m.scope_digest=k.scope_digest
        LEFT JOIN LATERAL (SELECT max(a.cleared_at) AS cleared_at FROM ai_agent_context a
             WHERE a.account_id=p.account_id AND a.bot_id=p.bot_id AND a.chat_id=c.id) ctx ON true
        LEFT JOIN ai_agent_exclusions x ON x.account_id=p.account_id AND x.bot_id=p.bot_id AND c.jid=x.phone||'@s.whatsapp.net'
        WHERE p.account_id=$1 AND p.bot_id=$2 AND p.active AND c.contact_id IS NOT NULL
            AND ($6::uuid IS NULL OR EXISTS (SELECT FROM ai_bot_runs r WHERE r.account_id=p.account_id AND r.id=$6
                AND r.publication_id=p.id AND r.chat_id=c.id AND r.contact_id=c.contact_id AND r.binding_revision=c.binding_revision
                AND ($7::uuid IS NULL OR greatest(m.context_after,ctx.cleared_at) IS NULL OR EXISTS (
                    SELECT FROM messages incoming WHERE incoming.account_id=r.account_id AND incoming.chat_id=c.id
                     AND incoming.id=$7 AND incoming.id=r.incoming_id AND incoming.created_at>greatest(m.context_after,ctx.cleared_at)
                     AND incoming.timestamp>greatest(m.context_after,ctx.cleared_at)))))`,
		j.Run.Account, j.Bot, j.Chat, j.BindingRevision, j.JID, optionalAgentID(j.Run.ID), optionalAgentID(j.Incoming)).Scan(&j.scope, &j.memoryVersion, &j.clearedAt, &j.historyAfter,
		&m.Preferences.Language, &m.Preferences.Tone, &m.Preferences.Detail, &m.Preferences.Day, &m.Preferences.EventID,
		&m.Source, &m.UpdatedAt, &m.ExpiresAt, &fresh)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrAIBotConflict
	}
	if err != nil {
		return err
	}
	if !fresh || !m.Enabled || m.Source == "" {
		m.Preferences = AIAgentPreferences{}
		m.Source = ""
		m.UpdatedAt = nil
		m.ExpiresAt = nil
	}
	return nil
}

func optionalAgentID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

func (j *AIDelivery) resolveAgentContext(ctx context.Context, tx pgx.Tx, expected *AIDelivery) error {
	m := &j.memory
	var err error
	m.Events, j.historyVersions, err = resolveAgentSnapshot(ctx, tx, j.Run.Account, &j.Profile, time.Now(), true)
	if err != nil {
		return err
	}
	j.knowledgeVersion = j.historyVersions[0]
	// Scope compaction to the same authenticated recipient, publication and
	// active knowledge, including reset and preference boundaries.
	owner, err := json.Marshal([]any{j.scope, j.publication, j.knowledgeVersion, j.memoryVersion, j.contextAfter(), j.Profile.ContextLimits()})
	if err != nil {
		return err
	}
	j.Profile.RuntimeConversation.ContextOwner = sha256.Sum256(owner)
	if m.Preferences.eventName(m.Events) == "" {
		m.Preferences.EventID = ""
	}
	if m.Preferences == (AIAgentPreferences{}) {
		m.Source = ""
		m.UpdatedAt = nil
		m.ExpiresAt = nil
	}
	if !m.Preferences.valid(m.Events) {
		return ErrAIBotConflict
	}
	next := m.Preferences
	if m.Enabled {
		next = next.withDeclaration(j.Question, m.Events)
		j.Profile.RuntimePreferences = next.forModel(m.Events)
	}
	if expected == nil {
		return nil
	}
	if j.knowledgeVersion != expected.knowledgeVersion || !bytes.Equal(j.scope, expected.scope) ||
		j.memoryVersion != expected.memoryVersion || j.Profile.RuntimePreferences != expected.Profile.RuntimePreferences {
		return ErrAIBotConflict
	}
	// Store only after the second authorization, never during a trial,
	// dashboard preview, failed generation or superseded customer turn.
	if next != m.Preferences && !expected.Decision.Handoff && expected.Decision.HandoffReason == "" {
		return j.writeMemory(ctx, tx, next, "customer", false)
	}
	return nil
}

// aiWrite and prepareAI serialize all changes under the same account lock.
// Clearing conversational context neither extends preferences nor resumes the
// agent. A permanent boundary is independent from the preferences' TTL.
func (j *AIDelivery) writeMemory(ctx context.Context, tx pgx.Tx, prefs AIAgentPreferences, source string, clear bool) error {
	if !prefs.valid(j.memory.Events) || (prefs != (AIAgentPreferences{}) && !j.memory.Enabled) {
		return ErrAIBotConflict
	}
	if prefs == (AIAgentPreferences{}) {
		source = ""
	}
	var event *uuid.UUID
	if prefs.EventID != "" {
		id, err := uuid.Parse(prefs.EventID)
		if err != nil {
			return ErrAIBotConflict
		}
		event = &id
	}
	var keepUpdated, keepExpiry *time.Time
	if clear && source != "" {
		keepUpdated, keepExpiry = j.memory.UpdatedAt, j.memory.ExpiresAt
	}
	if clear {
		if _, err := tx.Exec(ctx, `INSERT INTO ai_agent_context(account_id,bot_id,chat_id,scope_id,cleared_at)
			VALUES($1,$2,$3,$4,clock_timestamp())
			ON CONFLICT(account_id,scope_id) DO UPDATE SET cleared_at=clock_timestamp(),
				question='',question_at=NULL,revision=ai_agent_context.revision+1`, j.Run.Account, j.Bot, j.Chat, j.scope); err != nil {
			return err
		}
	}
	return aiChanged(tx.Exec(ctx, `INSERT INTO ai_agent_memory
        (account_id,bot_id,scope_digest,language,tone,detail,preferred_day,event_id,source,updated_at,expires_at,context_after)
        VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::text,
          CASE WHEN $9::text<>'' THEN coalesce($10::timestamptz,now()) END,
          CASE WHEN $9::text='' THEN now()+interval '1 hour' ELSE coalesce($11::timestamptz,now()+interval '168 hours') END,
          CASE WHEN $12::boolean THEN now() ELSE $13::timestamptz END)
        ON CONFLICT (account_id,bot_id,scope_digest) DO UPDATE SET version=gen_random_uuid(),
          language=EXCLUDED.language,tone=EXCLUDED.tone,detail=EXCLUDED.detail,preferred_day=EXCLUDED.preferred_day,
          event_id=EXCLUDED.event_id,source=EXCLUDED.source,updated_at=EXCLUDED.updated_at,expires_at=EXCLUDED.expires_at,
          context_after=EXCLUDED.context_after`, j.Run.Account, j.Bot, j.scope, prefs.Language, prefs.Tone, prefs.Detail, prefs.Day,
		event, source, keepUpdated, keepExpiry, clear, j.clearedAt))
}

func (r *BotRepository) sweepAIMemory(ctx context.Context) error {
	_, err := r.db.Exec(ctx, `WITH stale AS (
        SELECT account_id,bot_id,scope_digest FROM ai_agent_memory WHERE (expires_at<=now() OR updated_at<=now()-interval '168 hours')
          AND (context_after IS NULL OR context_after<now()-interval '30 minutes')
        ORDER BY expires_at LIMIT 500 FOR UPDATE SKIP LOCKED)
        DELETE FROM ai_agent_memory m USING stale s WHERE m.account_id=s.account_id
          AND m.bot_id=s.bot_id AND m.scope_digest=s.scope_digest`)
	return err
}

type AIMemoryCommand struct {
	PublicationID uuid.UUID           `json:"publication_id"`
	Action        string              `json:"action"`
	Version       string              `json:"version"`
	Confirmed     bool                `json:"confirmed"`
	Preferences   *AIAgentPreferences `json:"preferences"`
}

func (c AIMemoryCommand) Valid() bool {
	if c.PublicationID == uuid.Nil {
		return false
	}
	switch c.Action {
	case "view":
		return !c.Confirmed && c.Version == "" && c.Preferences == nil
	case "save":
		if c.Preferences == nil || *c.Preferences == (AIAgentPreferences{}) {
			return false
		}
	case "forget", "clear_context":
		if c.Preferences != nil {
			return false
		}
	default:
		return false
	}
	return c.Confirmed && len(c.Version) == 64
}

func loadAIMemory(ctx context.Context, tx pgx.Tx, actor AIBotActor, bot, publication, chat uuid.UUID) (*AIDelivery, error) {
	rows, err := aiConversations(ctx, tx, actor, bot, publication, "", &chat)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, ErrAIBotControl
	}
	row := rows[0]
	j := &AIDelivery{Run: AIRun{Account: actor.Account}, Bot: bot, Chat: chat, BindingRevision: row.binding, JID: row.address()}
	j.publication = publication
	err = tx.QueryRow(ctx, `SELECT p.profile, coalesce(ctl.resumed_at,ctl.suggesting_since),
        coalesce((SELECT r.id FROM ai_bot_runs r WHERE r.account_id=p.account_id AND r.publication_id=p.id AND r.chat_id=c.id
            AND r.contact_id=c.contact_id AND r.binding_revision=c.binding_revision AND r.state='sent'
            AND r.created_at>=now()-interval '7 days' ORDER BY r.created_at DESC,r.id DESC LIMIT 1),'00000000-0000-0000-0000-000000000000'::uuid)
        FROM ai_bot_publications p
        JOIN chats c ON c.account_id=p.account_id AND c.device_id=p.device_id AND c.id=$4 AND c.contact_id=$5 AND c.binding_revision=$6 AND c.jid=$7
        LEFT JOIN ai_bot_chat_controls ctl ON ctl.account_id=p.account_id AND ctl.peer_digest=$8 AND ctl.publication_id=p.id
            AND ctl.chat_id=c.id AND ctl.contact_id=c.contact_id AND ctl.binding_revision=c.binding_revision
        WHERE p.account_id=$1 AND p.bot_id=$2 AND p.id=$3 AND p.active`,
		actor.Account, bot, publication, chat, row.contact, row.binding, j.JID, row.digest).Scan(&j.Profile, &j.ResumedAt, &j.Run.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrAIBotControl
	}
	if err != nil {
		return nil, err
	}
	if err = j.resolveMemoryBoundary(ctx, tx); err != nil {
		return nil, err
	}
	if err = j.resolveAgentContext(ctx, tx, nil); err != nil {
		return nil, err
	}
	if j.Run.ID != uuid.Nil {
		if err = j.loadHistory(ctx, tx); err != nil {
			return nil, err
		}
	}
	j.memory.Turns, j.memory.Summary = aibot.PreviewMemory(j.Profile, j.History)
	if j.memory.Turns == nil {
		j.memory.Turns = []domain.AIBotTurn{}
	}
	// Bind destructive commands to the precise conversation and context
	// reviewed. A new answer or rescheduled event requires a fresh review.
	v, err := json.Marshal([]any{row.Version, j.scope, j.memoryVersion, j.knowledgeVersion, j.memory})
	if err != nil {
		return nil, err
	}
	j.memory.Version = aiDigest(v)
	return j, nil
}

func (r *BotRepository) AIAgentMemory(ctx context.Context, actor AIBotActor, bot, chat uuid.UUID, cmd AIMemoryCommand) (AIAgentMemory, error) {
	if bot == uuid.Nil || chat == uuid.Nil || !cmd.Valid() {
		return AIAgentMemory{}, ErrAIBotControl
	}
	read := func(tx pgx.Tx) (*AIDelivery, error) {
		return loadAIMemory(ctx, tx, actor, bot, cmd.PublicationID, chat)
	}
	if cmd.Action == "view" {
		tx, err := r.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
		if err != nil {
			return AIAgentMemory{}, err
		}
		defer tx.Rollback(ctx)
		j, err := read(tx)
		if err != nil {
			return AIAgentMemory{}, err
		}
		return j.memory, tx.Commit(ctx)
	}
	var result AIAgentMemory
	err := r.aiWrite(ctx, actor, func(tx pgx.Tx) error {
		j, err := read(tx)
		if err != nil {
			return err
		}
		if cmd.Version != j.memory.Version {
			return ErrAIBotControl
		}
		switch cmd.Action {
		case "save":
			if !j.memory.Enabled || !cmd.Preferences.valid(j.memory.Events) {
				return ErrAIBotControl
			}
			err = j.writeMemory(ctx, tx, *cmd.Preferences, "team", false)
		case "forget":
			err = j.writeMemory(ctx, tx, AIAgentPreferences{}, "", true)
		case "clear_context":
			err = j.writeMemory(ctx, tx, j.memory.Preferences, j.memory.Source, true)
		}
		if err != nil {
			return err
		}
		fresh, err := read(tx)
		if err != nil {
			return err
		}
		result = fresh.memory
		return nil
	})
	return result, err
}
