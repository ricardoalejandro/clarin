package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

type AIFollowChange struct {
	ID          uuid.UUID  `json:"id"`
	Version     uuid.UUID  `json:"version"`
	Chat        uuid.UUID  `json:"chat_id"`
	Publication uuid.UUID  `json:"publication_id"`
	Action      string     `json:"action"`
	Confirmed   bool       `json:"confirmed"`
	At          *time.Time `json:"at,omitempty"`
}

func (c AIFollowChange) Valid() bool {
	if c.ID == uuid.Nil || c.Version == uuid.Nil || c.Publication == uuid.Nil || c.Chat == uuid.Nil || !c.Confirmed {
		return false
	}
	return c.Action == "cancel" && c.At == nil || c.Action == "authorize" && c.At == nil || c.Action == "reschedule" && c.At != nil
}

type AIFollowSummary struct {
	ID       uuid.UUID  `json:"id"`
	Version  uuid.UUID  `json:"version"`
	Title    string     `json:"title"`
	Status   string     `json:"status"`
	Reason   string     `json:"reason"`
	Attempts int        `json:"attempts"`
	Due      *time.Time `json:"due_at"`
	Expires  time.Time  `json:"expires_at"`
	Timeline []struct {
		At    time.Time `json:"at"`
		Event string    `json:"event"`
	} `json:"timeline"`
}

const followListSQL = ` LEFT JOIN LATERAL (
 SELECT jsonb_agg(jsonb_build_object('id',f.id,'version',f.version,'title',f.title,
  'status',f.status,'reason',f.reason,'attempts',f.attempts,'expires_at',f.expires_at,
  'due_at',f.due_at,'timeline',f.timeline) ORDER BY f.due_at NULLS LAST,f.updated_at DESC) AS items,
 bool_or(f.due_at IS NOT NULL OR f.worker_id IS NOT NULL) AS scheduled,
 bool_or(f.status IN('waiting','incomplete')) AS interested,
 bool_or(f.status='unanswered') AS silent
 FROM ai_agent_followups f JOIN ai_bot_runs src ON src.account_id=f.account_id AND src.id=f.run_id
 WHERE f.account_id=p.account_id AND f.publication_id=p.id AND f.chat_id=c.id AND f.expires_at>now()
 AND src.chat_id=c.id AND src.binding_revision=c.binding_revision AND src.contact_id=c.contact_id AND src.state='sent'
 AND src.publication_id=p.id AND src.bot_id=p.bot_id
 ) follow ON true `

func (r *BotRepository) ChangeFollow(ctx context.Context, actor AIBotActor, bot uuid.UUID, c AIFollowChange) error {
	if !c.Valid() || bot == uuid.Nil {
		return ErrAIBotControl
	}
	return r.aiWrite(ctx, actor, func(tx pgx.Tx) error {
		rows, err := aiConversations(ctx, tx, actor, bot, c.Publication, "", &c.Chat)
		if err != nil {
			return err
		}
		if len(rows) != 1 || rows[0].Processing || c.Action != "cancel" && rows[0].State != "automatic" {
			return ErrAIBotControl
		}
		var p domain.AIBotProfile
		var origin, expires, now time.Time
		var attempt int
		var exists bool
		var reason string
		err = tx.QueryRow(ctx, `SELECT p.profile,m.timestamp,f.expires_at,clock_timestamp(),f.attempts,f.due_at IS NOT NULL,f.reason
 FROM ai_agent_followups f JOIN ai_bot_runs r ON r.account_id=f.account_id AND r.id=f.run_id AND r.publication_id=f.publication_id
 JOIN ai_bot_publications p ON p.account_id=f.account_id AND p.id=r.publication_id AND p.bot_id=r.bot_id AND p.active
 JOIN messages m ON m.account_id=r.account_id AND m.id=r.incoming_id AND m.chat_id=r.chat_id
 WHERE f.account_id=$1 AND f.id=$2 AND f.version=$3 AND f.chat_id=$4 AND f.publication_id=$5 AND p.bot_id=$6
 AND r.contact_id=$7 AND r.binding_revision=$8 AND r.chat_id=f.chat_id AND f.worker_id IS NULL
 AND f.expires_at>now() AND r.state='sent' AND f.status IN('waiting','incomplete') FOR UPDATE OF f`,
			actor.Account, c.ID, c.Version, c.Chat, c.Publication, bot, rows[0].contact, rows[0].binding).Scan(&p, &origin, &expires, &now, &attempt, &exists, &reason)
		if err == pgx.ErrNoRows {
			return ErrAIBotControl
		}
		if err != nil {
			return err
		}
		var at *time.Time
		status := "closed"
		if c.Action != "cancel" {
			if !p.FollowUp.Enabled || p.Validate(true) != nil {
				return ErrAIBotControl
			}
			status = ""
			var t time.Time
			if c.Action == "reschedule" {
				if !exists || !p.FollowUp.Open(*c.At) || !c.At.Before(expires) || !c.At.After(now.Add(time.Minute)) {
					return ErrAIBotControl
				}
				t = c.At.UTC()
			} else {
				if exists || reason != "permission" {
					return ErrAIBotControl
				}
				t = p.FollowUp.Next(origin, now, expires, attempt, time.Time{})
				if t.IsZero() {
					return ErrAIBotControl
				}
			}
			at = &t
		}
		return aiChanged(tx.Exec(ctx, `UPDATE ai_agent_followups SET
 version=gen_random_uuid(),updated_at=now(),due_at=$4,status=coalesce(nullif($5,''),status),reason=$6,
 once_only=CASE WHEN $6='authorize' THEN false ELSE once_only END,authorized_by=CASE WHEN $6='authorize' THEN $7 ELSE authorized_by END,
 timeline=(CASE WHEN jsonb_array_length(timeline)>=12 THEN timeline-0 ELSE timeline END)
 ||jsonb_build_array(jsonb_build_object('at',now(),'event',$6::text))
 WHERE account_id=$1 AND id=$2 AND version=$3`, actor.Account, c.ID, c.Version, at, status, c.Action, actor.User))
	})
}

func (r *BotRepository) CheckFollow(ctx context.Context, f *AIFollowJob) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	return f.validate(ctx, tx, true)
}

const cancelChatFollowSQL = `UPDATE ai_agent_followups SET due_at=null,worker_id=null,reason='changed',
 updated_at=now(),version=gen_random_uuid() WHERE account_id=$1 AND chat_id=$2 AND (due_at IS NOT NULL OR worker_id IS NOT NULL OR reason='permission')`
