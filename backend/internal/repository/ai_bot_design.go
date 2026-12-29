package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Designing is an account-level private consultation. It works before a bot
// exists. The zero bot ID is reserved for these requests in the spending
// ledger. It can never be a publication, activate a bot or validate a draft.
func (r *BotRepository) ReserveAIDesign(ctx context.Context, actor AIBotActor, keyRevision int64) (*AIBotTrial, error) {
	trial := &AIBotTrial{Run: uuid.New()}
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
		_, err = tx.Exec(ctx, `INSERT INTO ai_bot_runs(account_id,id,bot_id,actor_id,requested_at,state)
            VALUES ($1,$2,$3,$4,clock_timestamp(),'generating')`, actor.Account, trial.Run, uuid.Nil, actor.User)
		return err
	})
	return trial, err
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
