package database

// BotAIRuntimeMigrations keeps consent and reminders tied to one exact
// conversation. A device change or a contact re-link cannot inherit them.
func BotAIRuntimeMigrations() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS bot_ai_sessions (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL,
			bot_id UUID NOT NULL,
			device_id UUID NOT NULL,
			chat_id UUID NOT NULL,
			contact_id UUID NOT NULL,
			last_message_id UUID NOT NULL,
			last_message_at TIMESTAMPTZ NOT NULL,
			config_at TIMESTAMPTZ NOT NULL,
			memory JSONB NOT NULL DEFAULT '{}'::jsonb,
			paused BOOLEAN NOT NULL DEFAULT FALSE,
			reason TEXT NOT NULL DEFAULT '',
			followup_at TIMESTAMPTZ,
			last_followup_at TIMESTAMPTZ,
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE (account_id,bot_id,device_id,chat_id,contact_id),
			FOREIGN KEY (account_id,bot_id) REFERENCES bot_ai_configs(account_id,id) ON DELETE CASCADE,
			FOREIGN KEY (account_id,device_id) REFERENCES devices(account_id,id) ON DELETE CASCADE,
			FOREIGN KEY (account_id,chat_id) REFERENCES chats(account_id,id) ON DELETE CASCADE,
			FOREIGN KEY (account_id,contact_id) REFERENCES contacts(account_id,id) ON DELETE CASCADE,
			CHECK (NOT paused OR followup_at IS NULL)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_bot_ai_sessions_due ON bot_ai_sessions(followup_at,id) WHERE followup_at IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_bot_ai_sessions_review ON bot_ai_sessions(account_id,bot_id,updated_at DESC,id) WHERE paused`,
		`CREATE INDEX IF NOT EXISTS idx_bot_ai_sessions_contact ON bot_ai_sessions(account_id,contact_id)`,
		`CREATE INDEX IF NOT EXISTS idx_bot_ai_sessions_chat ON bot_ai_sessions(account_id,chat_id)`,
		`CREATE INDEX IF NOT EXISTS idx_bot_ai_sessions_device ON bot_ai_sessions(account_id,device_id)`,
		// Both lines and bots share this rolling budget. Reserving an attempt
		// before the transport call also covers ambiguous delivery failures.
		`CREATE TABLE IF NOT EXISTS bot_ai_contact_followups (
			account_id UUID NOT NULL,
			contact_id UUID NOT NULL,
			previous_at TIMESTAMPTZ,
			latest_at TIMESTAMPTZ NOT NULL,
			PRIMARY KEY(account_id,contact_id),
			FOREIGN KEY(account_id,contact_id) REFERENCES contacts(account_id,id) ON DELETE CASCADE
		)`,
	}
}
