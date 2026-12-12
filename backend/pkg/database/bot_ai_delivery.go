package database

// Only identifiers are queued. A revoked or expired message must never survive
// in a second copy of the conversation or be sent to an AI provider later.
func botAIDeliveryMigrations() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS bot_ai_inbox (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			seq BIGINT GENERATED ALWAYS AS IDENTITY,
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			bot_id UUID NOT NULL, device_id UUID NOT NULL, chat_id UUID NOT NULL,
			contact_id UUID NOT NULL, binding_revision BIGINT NOT NULL,
			message_id UUID NOT NULL, provider_id TEXT NOT NULL,
			human BOOLEAN NOT NULL, state TEXT NOT NULL DEFAULT 'pending'
				CHECK(state IN ('pending','processing','done','failed','ignored')),
			attempts INT NOT NULL DEFAULT 0, lease_id UUID,
			available_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
			UNIQUE(account_id,message_id), UNIQUE(account_id,device_id,provider_id),
			FOREIGN KEY(account_id,bot_id) REFERENCES bot_ai_configs(account_id,id) ON DELETE CASCADE,
			FOREIGN KEY(account_id,device_id) REFERENCES devices(account_id,id) ON DELETE CASCADE,
			FOREIGN KEY(account_id,chat_id) REFERENCES chats(account_id,id) ON DELETE CASCADE,
			FOREIGN KEY(account_id,contact_id) REFERENCES contacts(account_id,id) ON DELETE CASCADE,
			FOREIGN KEY(account_id,message_id) REFERENCES messages(account_id,id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_bot_ai_inbox_due ON bot_ai_inbox(available_at,seq) WHERE state IN ('pending','processing')`,
		`CREATE INDEX IF NOT EXISTS idx_bot_ai_inbox_chat ON bot_ai_inbox(account_id,chat_id,seq DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_bot_ai_inbox_bot ON bot_ai_inbox(account_id,bot_id)`,
		`CREATE INDEX IF NOT EXISTS idx_bot_ai_inbox_contact_seq ON bot_ai_inbox(account_id,contact_id,seq DESC)`,
		// Reserve an operation before contacting WhatsApp. A lost response or
		// crashed process must never cause an automatic second provider call.
		`CREATE TABLE IF NOT EXISTS bot_ai_deliveries (
			account_id UUID NOT NULL, operation_id UUID NOT NULL, source_id UUID NOT NULL,
			device_id UUID NOT NULL, provider_id TEXT,
			state TEXT NOT NULL DEFAULT 'uncertain' CHECK(state IN ('uncertain','sent','failed')),
			created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
			PRIMARY KEY(account_id,operation_id), UNIQUE(account_id,device_id,provider_id),
			FOREIGN KEY(account_id,source_id) REFERENCES bot_ai_inbox(account_id,message_id) ON DELETE CASCADE,
			FOREIGN KEY(account_id,device_id) REFERENCES devices(account_id,id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_bot_ai_deliveries_source ON bot_ai_deliveries(account_id,source_id)`,
	}
}
