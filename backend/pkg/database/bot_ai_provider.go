package database

// BotAIProviderMigrations keeps the account credential independent of both
// Eros and the WhatsApp connection. Removing a key never resets its budget.
func BotAIProviderMigrations() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS bot_ai_providers (
			account_id UUID PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
			encrypted_key BYTEA,
			model TEXT NOT NULL,
			enabled BOOLEAN NOT NULL DEFAULT FALSE,
			monthly_token_limit BIGINT NOT NULL CHECK (monthly_token_limit BETWEEN 10000 AND 100000000),
			revision BIGINT NOT NULL DEFAULT 1 CHECK (revision > 0),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
			CHECK (NOT enabled OR encrypted_key IS NOT NULL)
		)`,
		`CREATE TABLE IF NOT EXISTS bot_ai_monthly_usage (
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			period DATE NOT NULL,
			used_tokens BIGINT NOT NULL DEFAULT 0 CHECK (used_tokens >= 0),
			PRIMARY KEY (account_id, period)
		)`,
		`ALTER TABLE bot_ai_providers
			ADD COLUMN IF NOT EXISTS monthly_bot_token_limit BIGINT NOT NULL DEFAULT 100000 CHECK (monthly_bot_token_limit BETWEEN 10000 AND 100000000),
			ADD COLUMN IF NOT EXISTS daily_contact_token_limit BIGINT NOT NULL DEFAULT 30000 CHECK (daily_contact_token_limit BETWEEN 10000 AND 100000000),
			ADD COLUMN IF NOT EXISTS input_usd_per_million NUMERIC(11,6) NOT NULL DEFAULT 0.40 CHECK (input_usd_per_million BETWEEN 0 AND 10000),
			ADD COLUMN IF NOT EXISTS output_usd_per_million NUMERIC(11,6) NOT NULL DEFAULT 1.60 CHECK (output_usd_per_million BETWEEN 0 AND 10000)`,
		`ALTER TABLE bot_ai_monthly_usage
			ADD COLUMN IF NOT EXISTS input_tokens BIGINT NOT NULL DEFAULT 0 CHECK (input_tokens>=0),
			ADD COLUMN IF NOT EXISTS output_tokens BIGINT NOT NULL DEFAULT 0 CHECK (output_tokens>=0),
			ADD COLUMN IF NOT EXISTS estimated_usd NUMERIC(24,12) NOT NULL DEFAULT 0 CHECK (estimated_usd>=0)`,
		`ALTER TABLE bot_ai_configs ADD COLUMN IF NOT EXISTS token_limit_override BIGINT NOT NULL DEFAULT 0
			CHECK (token_limit_override=0 OR token_limit_override BETWEEN 10000 AND 100000000)`,
		`CREATE TABLE IF NOT EXISTS bot_ai_bot_monthly_usage (
			account_id UUID NOT NULL, bot_id UUID NOT NULL, period DATE NOT NULL,
			used_tokens BIGINT NOT NULL DEFAULT 0 CHECK (used_tokens>=0),
			input_tokens BIGINT NOT NULL DEFAULT 0 CHECK (input_tokens>=0),
			output_tokens BIGINT NOT NULL DEFAULT 0 CHECK (output_tokens>=0),
			estimated_usd NUMERIC(24,12) NOT NULL DEFAULT 0 CHECK (estimated_usd>=0),
			PRIMARY KEY (account_id,bot_id,period),
			FOREIGN KEY (account_id,bot_id) REFERENCES bot_ai_configs(account_id,id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS bot_ai_contact_daily_usage (
			account_id UUID NOT NULL, contact_id UUID NOT NULL, period DATE NOT NULL,
			used_tokens BIGINT NOT NULL DEFAULT 0 CHECK (used_tokens>=0),
			hit_limit BOOLEAN NOT NULL DEFAULT FALSE,
			PRIMARY KEY (account_id,contact_id,period),
			FOREIGN KEY (account_id,contact_id) REFERENCES contacts(account_id,id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_bot_ai_contact_daily_usage_account_day ON bot_ai_contact_daily_usage(account_id,period)`,
	}
}
