package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/aibot"
	"github.com/naperu/clarin/internal/domain"
)

// DesignAgenda resolves the same current, public facts used for replies,
// scoped to an active administrator. Do not expose identifiers, files, chat
// history, internal CRM descriptions or contacts to any of the reviewers.
func (r *BotRepository) DesignAgenda(ctx context.Context, actor AIBotActor, draft domain.AIBotProfile) (*aibot.DesignAgenda, error) {
	if len(draft.EventIDs)+len(draft.Sessions)+len(draft.Articles) == 0 {
		return nil, nil
	}
	if draft.ValidateDraft() != nil {
		return nil, ErrAIBotConflict
	}
	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var allowed bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (`+aiBotAdminSQL+` AND ua.account_id=$1 AND ua.user_id=$2)`, actor.Account, actor.User).Scan(&allowed); err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrAIBotDenied
	}
	if err := checkAgentEvents(ctx, tx, actor.Account, draft.EventIDs); err != nil {
		return nil, err
	}
	events, _, err := resolveAgentKnowledge(ctx, tx, actor.Account, &draft, time.Now())
	if err != nil {
		return nil, err
	}
	var agenda struct {
		Articles []struct {
			Title, Text string
			SendWhen    string `json:"send_when"`
		}
	}
	if err := json.Unmarshal([]byte(draft.RuntimeKnowledge), &agenda); err != nil {
		return nil, err
	}
	result := &aibot.DesignAgenda{Today: draft.RuntimeConversation.Today, Items: []aibot.DesignAgendaItem{}}
	add := func(kind string, facts ...string) {
		result.Items = append(result.Items, aibot.DesignAgendaItem{Number: len(result.Items) + 1, Kind: kind, Content: strings.TrimSpace(strings.Join(facts, "\n"))})
	}
	for _, a := range agenda.Articles {
		add("ficha", a.Title, a.Text, a.SendWhen)
	}
	for _, slot := range draft.RuntimeConversation.Sessions {
		if !strings.HasPrefix(slot.ActivityID, "event/") {
			add("sesión", slot.Title, slot.StartsAt, slot.Location)
		}
	}
	for _, event := range events {
		if len(event.Dates) > 0 {
			for _, d := range event.Dates {
				status := ""
				if event.Started && d.StartsAt.Equal(event.EventDate) {
					status = "En curso"
				}
				add("evento", event.Name, d.StartsAt.Format(time.RFC3339), event.Location, status)
			}
			continue
		}
		status := ""
		if event.Started {
			status = "En curso"
		}
		add("evento", event.Name, event.EventDate.Format(time.RFC3339), event.Location, status)
	}
	return result, nil
}

// Designing is an account-level private consultation. It works before a bot
// exists. The zero bot ID is reserved for these requests in the spending
// ledger. It can never be a publication, activate a bot or validate a draft.
func (r *BotRepository) ReserveAIDesign(ctx context.Context, actor AIBotActor, keyRevision int64, operation ...uuid.UUID) (*AIBotTrial, error) {
	trial := &AIBotTrial{Run: uuid.New()}
	if len(operation) == 1 && operation[0] != uuid.Nil {
		// Each phase gets a deterministic, server-derived reservation ID.
		// A duplicate POST after a restart cannot double-charge a completed
		// or uncertain call even when its ephemeral result has expired.
		trial.Run = operation[0]
	}
	err := r.aiWrite(ctx, actor, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT ciphertext FROM ai_bot_credentials
            WHERE account_id=$1 AND revision=$2 AND ciphertext IS NOT NULL`, actor.Account, keyRevision).Scan(&trial.Ciphertext)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrAIBotConflict
		}
		if err != nil {
			return err
		}
		if err = aiBudget(ctx, tx, actor.Account, uuid.Nil, nil, 0); err != nil {
			return err
		}
		return aiChanged(tx.Exec(ctx, `INSERT INTO ai_bot_runs(account_id,id,bot_id,actor_id,requested_at,state)
            VALUES ($1,$2,$3,$4,clock_timestamp(),'generating') ON CONFLICT (account_id,id) DO NOTHING`, actor.Account, trial.Run, uuid.Nil, actor.User))
	})
	return trial, err
}

// CheckAIDesign validates the exact local copy, including the immutable voice.
// Neither a draft from a different account nor an obsolete version can supply
// that context. A new blank agent can use the designer without any bot row.
func (r *BotRepository) CheckAIDesign(ctx context.Context, actor AIBotActor, keyRevision int64, bot uuid.UUID, revision int64, voice string) error {
	var ok bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM (`+aiBotAdminSQL+`) a
		JOIN ai_bot_credentials k ON k.account_id=a.account_id AND k.revision=$3 AND k.ciphertext IS NOT NULL
		WHERE a.account_id=$1 AND a.user_id=$2
		AND (($4::uuid=$7 AND $5::bigint=0 AND $6::text='') OR EXISTS (
			SELECT 1 FROM ai_bots b WHERE b.account_id=a.account_id AND b.id=$4
			AND b.revision=$5 AND coalesce(b.profile->>'voice','')=$6
		)))`, actor.Account, actor.User, keyRevision, bot, revision, voice, uuid.Nil).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return ErrAIBotConflict
	}
	return nil
}

// Settle the charge without touching tested_revision. Do not return generated
// content after loss of access or a key rotation during the provider call.
func (r *BotRepository) CompleteAIDesign(ctx context.Context, actor AIBotActor, keyRevision int64, run uuid.UUID, success bool) error {
	return r.aiWrite(ctx, actor, func(tx pgx.Tx) error {
		state := "provider_error"
		if success {
			state = "tested"
		}
		return aiChanged(tx.Exec(ctx, `UPDATE ai_bot_runs r SET state=$5
            FROM ai_bot_credentials k WHERE r.account_id=$1 AND r.id=$2 AND r.bot_id=$3 AND r.actor_id=$4
              AND r.publication_id IS NULL AND r.state='generating'
              AND k.account_id=r.account_id AND k.revision=$6 AND k.ciphertext IS NOT NULL`,
			actor.Account, run, uuid.Nil, actor.User, state, keyRevision))
	})
}
