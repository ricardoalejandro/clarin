package database

func mcpChatApprovalMigrations() []string {
	return []string{
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS mcp_hide_after TIMESTAMPTZ`,
		`CREATE OR REPLACE FUNCTION mcp_chat_message_hidden(ac UUID,mid UUID,revoked BOOLEAN,once_only BOOLEAN,hide_after TIMESTAMPTZ) RETURNS BOOLEAN LANGUAGE SQL STABLE AS $$
		SELECT COALESCE(revoked,false) OR COALESCE(once_only,false) OR COALESCE(hide_after<=NOW(),false) OR EXISTS(
			SELECT FROM whatsapp_message_aliases a JOIN messages m ON m.account_id=a.account_id AND m.id=a.alias_message_id
			WHERE a.account_id=ac AND a.canonical_message_id=mid AND (COALESCE(m.is_revoked,false) OR COALESCE(m.is_view_once,false) OR COALESCE(m.mcp_hide_after<=NOW(),false))) $$`,
		`CREATE TABLE IF NOT EXISTS mcp_chat_display_salt (singleton BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK(singleton), salt UUID NOT NULL DEFAULT gen_random_uuid())`,
		`INSERT INTO mcp_chat_display_salt(singleton) VALUES(true) ON CONFLICT DO NOTHING`,
		`CREATE OR REPLACE FUNCTION mcp_chat_participant_label(ac UUID,ch UUID,jid TEXT) RETURNS TEXT LANGUAGE SQL STABLE AS $$
		SELECT CASE WHEN NULLIF(jid,'') IS NULL THEN 'Participante sin identificar' ELSE 'Participante ' || substr(encode(sha256(uuid_send(salt)||uuid_send(ac)||uuid_send(ch)||convert_to(jid,'UTF8')),'hex'),1,16) END FROM mcp_chat_display_salt WHERE singleton $$`,
		`CREATE TABLE IF NOT EXISTS mcp_chat_approvals (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			session_id UUID NOT NULL REFERENCES mcp_sessions(id) ON DELETE CASCADE,
			client_id UUID NOT NULL REFERENCES mcp_clients(id) ON DELETE CASCADE,
			user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			chat_id UUID NOT NULL, device_id UUID NOT NULL, jid TEXT NOT NULL,
			binding_revision BIGINT NOT NULL, chat_name TEXT NOT NULL, device_name TEXT NOT NULL,
			idempotency_key UUID NOT NULL, request_hash BYTEA NOT NULL,
			body TEXT NOT NULL, state TEXT NOT NULL DEFAULT 'pending',
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), expires_at TIMESTAMPTZ NOT NULL DEFAULT NOW()+interval '10 minutes',
			claimed_at TIMESTAMPTZ, message_id UUID,
			FOREIGN KEY (account_id,chat_id) REFERENCES chats(account_id,id) ON DELETE CASCADE,
			UNIQUE(session_id,idempotency_key),
			CHECK (state IN ('pending','sending','cancelled','sent','failed','uncertain','expired'))
		)`,
		`ALTER TABLE mcp_chat_approvals ADD COLUMN IF NOT EXISTS reply_to_id UUID, ADD COLUMN IF NOT EXISTS reply_digest BYTEA`,
		`ALTER TABLE mcp_chat_approvals ADD COLUMN IF NOT EXISTS sender_owner_id UUID, ADD COLUMN IF NOT EXISTS sender_epoch_id UUID`,
		// Retire every browser approval without handing it to the direct sender.
		// Previously dispatched operations and their audit trail are preserved.
		`UPDATE mcp_chat_approvals SET state='cancelled',body='' WHERE state='pending'`,
		`CREATE INDEX IF NOT EXISTS idx_mcp_chat_approvals_expire ON mcp_chat_approvals(expires_at) WHERE state='pending'`,
		// Retain the quota and idempotency ledger when a device, chat or OAuth
		// connection is replaced. No message text or phone number is stored here.
		`CREATE TABLE IF NOT EXISTS mcp_direct_sends (
			id UUID PRIMARY KEY, account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			client_id UUID NOT NULL, user_id UUID NOT NULL, session_id UUID NOT NULL,
			idempotency_key UUID NOT NULL, request_hash BYTEA NOT NULL, chat_id UUID NOT NULL,
			device_id UUID NOT NULL, sender_epoch_id UUID NOT NULL, sender_revision BIGINT NOT NULL,
			reserved_at TIMESTAMPTZ NOT NULL, state TEXT NOT NULL CHECK(state IN ('sending','sent','uncertain')),
			message_id UUID, UNIQUE(account_id,client_id,user_id,idempotency_key)
		)`,
		`ALTER TABLE mcp_direct_sends ADD COLUMN IF NOT EXISTS recipient_hash BYTEA`,
		`CREATE INDEX IF NOT EXISTS idx_mcp_direct_sends_quota ON mcp_direct_sends(account_id,reserved_at DESC)`,
	}
}
