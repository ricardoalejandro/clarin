package database

func botAILibraryMigrations() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS bot_ai_articles (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 120),
			content TEXT NOT NULL CHECK (length(trim(content)) BETWEEN 1 AND 12000),
			created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			UNIQUE (account_id,id)
		)`,
		`CREATE TABLE IF NOT EXISTS bot_ai_knowledge (
			account_id UUID NOT NULL, bot_id UUID NOT NULL, article_id UUID NOT NULL,
			PRIMARY KEY (account_id,bot_id,article_id),
			FOREIGN KEY (account_id,bot_id) REFERENCES bot_ai_configs(account_id,id) ON DELETE CASCADE,
			FOREIGN KEY (account_id,article_id) REFERENCES bot_ai_articles(account_id,id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS bot_ai_knowledge_article ON bot_ai_knowledge(account_id,article_id)`,
		`CREATE TABLE IF NOT EXISTS bot_ai_profile_updates (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL, contact_id UUID NOT NULL, bot_id UUID NOT NULL, message_id UUID NOT NULL,
			fields TEXT[] NOT NULL, confirmed BOOLEAN NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE (account_id,message_id),
			FOREIGN KEY (account_id,contact_id) REFERENCES contacts(account_id,id) ON DELETE CASCADE,
			FOREIGN KEY (account_id,bot_id) REFERENCES bot_ai_configs(account_id,id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS bot_ai_profile_updates_contact ON bot_ai_profile_updates(account_id,contact_id,created_at DESC)`,
	}
}
