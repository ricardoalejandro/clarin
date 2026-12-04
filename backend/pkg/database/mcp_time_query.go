package database

func mcpTimeQueryMigrations() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS mcp_time_queries (
			id UUID PRIMARY KEY, account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			client_id UUID NOT NULL REFERENCES mcp_clients(id) ON DELETE CASCADE,
			session_id UUID NOT NULL REFERENCES mcp_sessions(id) ON DELETE CASCADE,
			user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			device_id UUID NOT NULL, owner_id UUID NOT NULL, epoch_id UUID NOT NULL, line_revision BIGINT NOT NULL,
			from_rfc3339 TEXT NOT NULL, to_at TIMESTAMPTZ NOT NULL, expires_at TIMESTAMPTZ NOT NULL,
			page_size INT NOT NULL CHECK (page_size BETWEEN 1 AND 50),
			total_messages BIGINT NOT NULL DEFAULT 0, included_chat_ids UUID[] NOT NULL DEFAULT '{}',
			UNIQUE(account_id,id)
		)`,
		// The next creation for this tenant can seek directly to its expired rows.
		`CREATE INDEX IF NOT EXISTS idx_mcp_time_queries_expiry ON mcp_time_queries(account_id,expires_at)`,
		// Do not reference live message/chat rows by FK. Deletion must never move
		// a subsequent page or cause redacted message data to be copied here.
		`CREATE TABLE IF NOT EXISTS mcp_time_query_items (
			account_id UUID NOT NULL, query_id UUID NOT NULL, ordinal BIGINT NOT NULL,
			message_id UUID NOT NULL, chat_id UUID NOT NULL, message_time TIMESTAMPTZ NOT NULL,
			PRIMARY KEY(account_id,query_id,ordinal),
			FOREIGN KEY(account_id,query_id) REFERENCES mcp_time_queries(account_id,id) ON DELETE CASCADE
		)`,
	}
}
