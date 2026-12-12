package domain

import "github.com/google/uuid"

// BotAIProviderStatus is the only connection data exposed to the dashboard.
// The encrypted credential is kept separate even from administrative responses.
type BotAIProviderStatus struct {
	AccountID              uuid.UUID       `json:"account_id"`
	Configured             bool            `json:"configured"`
	Enabled                bool            `json:"enabled"`
	CanManage              bool            `json:"can_manage"`
	EncryptionReady        bool            `json:"encryption_ready"`
	CredentialError        bool            `json:"credential_error"`
	Model                  string          `json:"model"`
	MonthlyTokenLimit      int64           `json:"monthly_token_limit"`
	MonthlyBotTokenLimit   int64           `json:"monthly_bot_token_limit"`
	DailyContactTokenLimit int64           `json:"daily_contact_token_limit"`
	InputUSDPerMillion     float64         `json:"input_usd_per_million"`
	OutputUSDPerMillion    float64         `json:"output_usd_per_million"`
	ContactsAtDailyLimit   int64           `json:"contacts_at_daily_limit"`
	ContactsNearDailyLimit int64           `json:"contacts_near_daily_limit"`
	UsageByBot             []BotAIBotUsage `json:"usage_by_bot"`
	BotAIUsage
	Revision int64 `json:"revision"`
}

type BotAIUsage struct {
	UsedTokens        int64   `json:"used_tokens"`
	UsedInputTokens   int64   `json:"used_input_tokens"`
	UsedOutputTokens  int64   `json:"used_output_tokens"`
	UnconfirmedTokens int64   `json:"unconfirmed_tokens"`
	EstimatedUSD      float64 `json:"estimated_usd"`
}

type BotAIBotUsage struct {
	BotID             uuid.UUID `json:"bot_id"`
	Name              string    `json:"name"`
	MonthlyTokenLimit int64     `json:"monthly_token_limit"`
	BotAIUsage
}
