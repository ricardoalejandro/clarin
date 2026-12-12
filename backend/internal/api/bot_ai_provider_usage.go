package api

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

var (
	errBotAIBotLimit     = errors.New("El bot no tiene saldo mensual suficiente para esta consulta.")
	errBotAIContactLimit = errors.New("El contacto no tiene saldo diario suficiente para esta consulta.")
)

// Editable estimates per million text tokens, not a billing source. Each
// completed call retains the rate in effect when it reserved its budget.
func defaultBotAIPrices(model string) (float64, float64) {
	switch model {
	case "gpt-4.1":
		return 2, 8
	case "gpt-4.1-nano":
		return .10, .40
	case "gpt-4o-mini":
		return .15, .60
	default:
		return .40, 1.60
	}
}

func (req botAIProviderRequest) validSpendSettings() bool {
	for _, limit := range []*int64{req.MonthlyTokenLimit, req.MonthlyBotTokenLimit, req.DailyContactTokenLimit} {
		if limit != nil && (*limit < 10000 || *limit > 100000000) {
			return false
		}
	}
	for _, rate := range []*float64{req.InputUSDPerMillion, req.OutputUSDPerMillion} {
		if rate != nil && (*rate < 0 || *rate > 10000 || math.Abs(*rate*1e6-math.Round(*rate*1e6)) > 1e-5) {
			return false
		}
	}
	for id, limit := range req.BotLimits {
		if id == uuid.Nil || (limit != 0 && (limit < 10000 || limit > 100000000)) {
			return false
		}
	}
	return true
}

func (req botAIProviderRequest) applySpendSettings(v *domain.BotAIProviderStatus) {
	if req.Model != v.Model {
		v.InputUSDPerMillion, v.OutputUSDPerMillion = defaultBotAIPrices(req.Model)
	}
	if req.MonthlyTokenLimit != nil {
		v.MonthlyTokenLimit = *req.MonthlyTokenLimit
	}
	if req.MonthlyBotTokenLimit != nil {
		v.MonthlyBotTokenLimit = *req.MonthlyBotTokenLimit
	}
	if req.DailyContactTokenLimit != nil {
		v.DailyContactTokenLimit = *req.DailyContactTokenLimit
	}
	if req.InputUSDPerMillion != nil {
		v.InputUSDPerMillion = *req.InputUSDPerMillion
	}
	if req.OutputUSDPerMillion != nil {
		v.OutputUSDPerMillion = *req.OutputUSDPerMillion
	}
}

func loadBotAIUsage(ctx context.Context, tx pgx.Tx, v *domain.BotAIProviderStatus) error {
	v.UnconfirmedTokens = v.UsedTokens - v.UsedInputTokens - v.UsedOutputTokens
	v.UsageByBot = []domain.BotAIBotUsage{}
	rows, err := tx.Query(ctx, `
		SELECT b.id,b.name,b.token_limit_override,COALESCE(u.used_tokens,0),COALESCE(u.input_tokens,0),
			   COALESCE(u.output_tokens,0),COALESCE(u.estimated_usd,0)::float8
		FROM bot_ai_configs b LEFT JOIN bot_ai_bot_monthly_usage u
		  ON u.account_id=b.account_id AND u.bot_id=b.id AND u.period=`+botAIUsagePeriod+`
		WHERE b.account_id=$1 ORDER BY COALESCE(u.used_tokens,0) DESC,b.name,b.id`, v.AccountID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var b domain.BotAIBotUsage
		if err := rows.Scan(&b.BotID, &b.Name, &b.MonthlyTokenLimit, &b.UsedTokens, &b.UsedInputTokens, &b.UsedOutputTokens, &b.EstimatedUSD); err != nil {
			return err
		}
		b.UnconfirmedTokens = b.UsedTokens - b.UsedInputTokens - b.UsedOutputTokens
		v.UsageByBot = append(v.UsageByBot, b)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return tx.QueryRow(ctx, `SELECT count(*) FILTER(WHERE hit_limit OR used_tokens>=$2::bigint),
		count(*) FILTER(WHERE NOT hit_limit AND used_tokens<$2::bigint AND used_tokens*5 >= $2::bigint*4)
		FROM bot_ai_contact_daily_usage WHERE account_id=$1 AND period=(now() AT TIME ZONE 'UTC')::date`,
		v.AccountID, v.DailyContactTokenLimit).Scan(&v.ContactsAtDailyLimit, &v.ContactsNearDailyLimit)
}

type botAITokenUsage struct {
	Total  int64 `json:"total_tokens"`
	Input  int64 `json:"prompt_tokens"`
	Output int64 `json:"completion_tokens"`
}

type botAIReservation struct {
	AccountID, BotID, ContactID uuid.UUID
	Revision, Amount            int64
	Day, Month                  time.Time
	InputRate, OutputRate       float64
}

// Take all three reservations in a single transaction, always in the same
// order. Simulations have no contact, but still consume bot/account budget.
func (s *Server) reserveBotAITokens(ctx context.Context, v domain.BotAIProviderStatus, bot, contact uuid.UUID, amount int64) (botAIReservation, error) {
	var r botAIReservation
	if bot == uuid.Nil || amount <= 0 {
		return r, errBotAIUnavailable
	}
	tx, err := s.repos.DB().Begin(ctx)
	if err != nil {
		return r, errBotAIUnavailable
	}
	defer tx.Rollback(ctx)
	var accountLimit, botLimit, contactLimit int64
	r.AccountID, r.BotID, r.ContactID, r.Revision, r.Amount = v.AccountID, bot, contact, v.Revision, amount
	err = tx.QueryRow(ctx, `SELECT p.monthly_token_limit,COALESCE(NULLIF(b.token_limit_override,0),p.monthly_bot_token_limit),
		p.daily_contact_token_limit,p.input_usd_per_million::float8,p.output_usd_per_million::float8,
		(now() AT TIME ZONE 'UTC')::date,`+botAIUsagePeriod+`
		FROM bot_ai_providers p JOIN bot_ai_configs b ON b.account_id=p.account_id
		WHERE p.account_id=$1 AND p.revision=$2 AND p.enabled AND b.id=$3 FOR SHARE OF p`, r.AccountID, v.Revision, bot).
		Scan(&accountLimit, &botLimit, &contactLimit, &r.InputRate, &r.OutputRate, &r.Day, &r.Month)
	if err != nil {
		return r, errBotAIUnavailable
	}
	if amount > accountLimit {
		return r, errBotAIBudget
	}
	if amount > botLimit {
		return r, errBotAIBotLimit
	}
	if contact != uuid.Nil {
		// Recording a blocked attempt must not charge any of the three scopes.
		tag, err := tx.Exec(ctx, `INSERT INTO bot_ai_contact_daily_usage(account_id,contact_id,period,used_tokens)
			SELECT account_id,id,$3::date,$4::bigint FROM contacts
			WHERE account_id=$1 AND id=$2 AND NOT is_group AND $4::bigint<=$5::bigint
			ON CONFLICT(account_id,contact_id,period) DO UPDATE
			SET used_tokens=bot_ai_contact_daily_usage.used_tokens+EXCLUDED.used_tokens
			WHERE bot_ai_contact_daily_usage.used_tokens+EXCLUDED.used_tokens<=$5::bigint`,
			r.AccountID, contact, r.Day, amount, contactLimit)
		if err != nil {
			return r, errBotAIUnavailable
		}
		if tag.RowsAffected() == 0 {
			tag, err = tx.Exec(ctx, `INSERT INTO bot_ai_contact_daily_usage(account_id,contact_id,period,hit_limit)
				SELECT account_id,id,$3::date,true FROM contacts WHERE account_id=$1 AND id=$2 AND NOT is_group
				ON CONFLICT(account_id,contact_id,period) DO UPDATE SET hit_limit=true`, r.AccountID, contact, r.Day)
			if err != nil || tag.RowsAffected() != 1 || tx.Commit(ctx) != nil {
				return r, errBotAIUnavailable
			}
			return r, errBotAIContactLimit
		}
	}
	tag, err := tx.Exec(ctx, `INSERT INTO bot_ai_bot_monthly_usage(account_id,bot_id,period,used_tokens)
		VALUES($1,$2,$3,$4)
		ON CONFLICT(account_id,bot_id,period) DO UPDATE SET used_tokens=bot_ai_bot_monthly_usage.used_tokens+EXCLUDED.used_tokens
		WHERE bot_ai_bot_monthly_usage.used_tokens+EXCLUDED.used_tokens<=$5`, r.AccountID, bot, r.Month, amount, botLimit)
	if err != nil {
		return r, errBotAIUnavailable
	}
	if tag.RowsAffected() != 1 {
		return r, errBotAIBotLimit
	}
	tag, err = tx.Exec(ctx, `INSERT INTO bot_ai_monthly_usage(account_id,period,used_tokens)
		VALUES($1,$2,$3)
		ON CONFLICT(account_id,period) DO UPDATE SET used_tokens=bot_ai_monthly_usage.used_tokens+EXCLUDED.used_tokens
		WHERE bot_ai_monthly_usage.used_tokens+EXCLUDED.used_tokens<=$4`, r.AccountID, r.Month, amount, accountLimit)
	if err != nil {
		return r, errBotAIUnavailable
	}
	if tag.RowsAffected() != 1 {
		return r, errBotAIBudget
	}
	if tx.Commit(ctx) != nil {
		return r, errBotAIUnavailable
	}
	return r, nil
}

// Reconcile the original UTC day and month even when the call is cancelled,
// the model changes or a credential is revoked while the request is in flight.
func (s *Server) settleBotAITokens(ctx context.Context, r botAIReservation, u botAITokenUsage) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if u.Total < 0 {
		return errBotAIUnavailable
	}
	if u.Input < 0 || u.Output < 0 || u.Input > u.Total || u.Output != u.Total-u.Input {
		u.Input, u.Output = 0, 0
	}
	cost := (float64(u.Input)*r.InputRate + float64(u.Output)*r.OutputRate) / 1e6
	delta := u.Total - r.Amount
	tx, err := s.repos.DB().Begin(ctx)
	if err != nil {
		return errBotAIUnavailable
	}
	defer tx.Rollback(ctx)
	if r.ContactID != uuid.Nil {
		if _, err := tx.Exec(ctx, `UPDATE bot_ai_contact_daily_usage SET used_tokens=used_tokens+$4
			WHERE account_id=$1 AND contact_id=$2 AND period=$3`, r.AccountID, r.ContactID, r.Day, delta); err != nil {
			return errBotAIUnavailable
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE bot_ai_bot_monthly_usage SET used_tokens=used_tokens+$4,
		input_tokens=input_tokens+$5,output_tokens=output_tokens+$6,estimated_usd=estimated_usd+$7::float8::numeric
		WHERE account_id=$1 AND bot_id=$2 AND period=$3`, r.AccountID, r.BotID, r.Month, delta, u.Input, u.Output, cost); err != nil {
		return errBotAIUnavailable
	}
	var current bool
	err = tx.QueryRow(ctx, `UPDATE bot_ai_monthly_usage SET used_tokens=used_tokens+$3,
		input_tokens=input_tokens+$4,output_tokens=output_tokens+$5,estimated_usd=estimated_usd+$6::float8::numeric
		WHERE account_id=$1::uuid AND period=$2
		RETURNING EXISTS(SELECT 1 FROM bot_ai_providers WHERE account_id=$1::uuid AND revision=$7 AND enabled)`,
		r.AccountID, r.Month, delta, u.Input, u.Output, cost, r.Revision).Scan(&current)
	if err != nil || tx.Commit(ctx) != nil || !current {
		return errBotAIUnavailable
	}
	return nil
}
