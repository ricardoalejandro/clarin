package repository

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

// A read of a new account must not create a credential. Keep these fallback
// values aligned with the database defaults and DefaultAIBotLimits.
const aiLimitsColumns = `coalesce(k.limits_revision,0),
	coalesce(k.account_daily_limit,1000),coalesce(k.private_daily_limit,1000),
	coalesce(k.account_minute_limit,20),coalesce(k.private_minute_limit,5),coalesce(k.chat_ten_minutes_limit,8)`

// aiWrite serializes these edits with reservations and activations. Never
// rotate the key or the publication to change a spending limit: doing so
// would invalidate tests, in-flight messages and conversation controls.
func (r *BotRepository) SetAILimits(ctx context.Context, actor AIBotActor, limits domain.AIBotLimits, agent *domain.AIPublicationLimit) error {
	if !limits.Valid(agent) {
		return ErrAILimitsInvalid
	}
	return r.aiWrite(ctx, actor, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE ai_bot_credentials
			SET limits_revision=limits_revision+1,account_daily_limit=$3,private_daily_limit=$4,
				account_minute_limit=$5,private_minute_limit=$6,chat_ten_minutes_limit=$7,
				updated_at=now(),updated_by=$8
			WHERE account_id=$1 AND limits_revision=$2`,
			actor.Account, limits.Revision, limits.AccountDaily, limits.PrivateDaily,
			limits.AccountMinute, limits.PrivateMinute, limits.ChatTenMinutes, actor.User)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrAILimitsConflict
		}
		if agent == nil {
			return nil
		}
		tag, err = tx.Exec(ctx, `UPDATE ai_bot_publications SET daily_limit=$5
			WHERE account_id=$1 AND bot_id=$2 AND id=$3 AND daily_limit=$4`,
			actor.Account, agent.BotID, agent.PublicationID, agent.Previous, agent.Daily)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrAILimitsConflict
		}
		return nil
	})
}
