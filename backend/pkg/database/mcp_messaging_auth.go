package database

// Old connections intentionally have no owning account. Never copy a legacy allowlist
// into this column: each administrator must explicitly create a new chat connection.
func mcpMessagingAuthMigrations() []string {
	return []string{
		`ALTER TABLE mcp_clients ADD COLUMN IF NOT EXISTS account_id UUID REFERENCES accounts(id) ON DELETE CASCADE`,
		`ALTER TABLE mcp_clients ADD COLUMN IF NOT EXISTS allow_write BOOLEAN NOT NULL DEFAULT FALSE`,
		`CREATE INDEX IF NOT EXISTS idx_mcp_clients_owner ON mcp_clients(account_id,created_at DESC)`,
		`ALTER TABLE mcp_sessions ADD COLUMN IF NOT EXISTS user_id UUID REFERENCES users(id) ON DELETE CASCADE,
		   ADD COLUMN IF NOT EXISTS scope TEXT NOT NULL DEFAULT '', ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ`,
		`ALTER TABLE mcp_oauth_tokens ADD COLUMN IF NOT EXISTS session_id UUID REFERENCES mcp_sessions(id) ON DELETE CASCADE`,
		`ALTER TABLE mcp_oauth_refresh_tokens ADD COLUMN IF NOT EXISTS session_id UUID REFERENCES mcp_sessions(id) ON DELETE CASCADE`,
		`ALTER TABLE mcp_oauth_codes ADD COLUMN IF NOT EXISTS consent_hash TEXT`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_mcp_codes_consent ON mcp_oauth_codes(consent_hash) WHERE consent_hash IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_mcp_access_session ON mcp_oauth_tokens(session_id)`,
		`CREATE INDEX IF NOT EXISTS idx_mcp_refresh_session ON mcp_oauth_refresh_tokens(session_id)`,
		`DO $cutover$
		 BEGIN
		   PERFORM pg_advisory_xact_lock(hashtext('mcp_messaging_oauth_cutover_v1'));
		   IF NOT EXISTS(SELECT 1 FROM app_data_migrations WHERE key='mcp_messaging_oauth_cutover_v1') THEN
		     INSERT INTO mcp_audit_events(client_id,event_type) SELECT id,'legacy_connection_retired' FROM mcp_clients WHERE account_id IS NULL;
		     UPDATE mcp_clients SET status='revoked',token_hash='retired:'||id::text,token_prefix='',updated_at=NOW() WHERE account_id IS NULL;
		     UPDATE mcp_sessions s SET status='closed',disconnected_at=NOW() FROM mcp_clients c WHERE c.id=s.client_id AND c.account_id IS NULL;
		     UPDATE mcp_oauth_codes t SET consumed_at=NOW() FROM mcp_clients c WHERE c.id=t.client_id AND c.account_id IS NULL AND t.consumed_at IS NULL;
		     UPDATE mcp_oauth_tokens t SET revoked_at=NOW() FROM mcp_clients c WHERE c.id=t.client_id AND c.account_id IS NULL AND t.revoked_at IS NULL;
		     UPDATE mcp_oauth_refresh_tokens t SET revoked_at=NOW() FROM mcp_clients c WHERE c.id=t.client_id AND c.account_id IS NULL AND t.revoked_at IS NULL;
		     DELETE FROM mcp_client_accounts ca USING mcp_clients c WHERE c.id=ca.client_id AND c.account_id IS NULL;
		     INSERT INTO app_data_migrations(key) VALUES('mcp_messaging_oauth_cutover_v1');
		   END IF;
		 END $cutover$`,
		// Once authority ends, restoring a role or account requires fresh consent.
		`CREATE OR REPLACE FUNCTION retire_mcp_actor_grants(who uuid, tenant uuid) RETURNS void LANGUAGE plpgsql AS $$
		  BEGIN
		    UPDATE mcp_oauth_codes oc SET consumed_at=NOW() FROM mcp_clients c WHERE c.id=oc.client_id AND c.account_id IS NOT NULL
		     AND (who IS NULL OR oc.user_id=who) AND (tenant IS NULL OR c.account_id=tenant) AND oc.consumed_at IS NULL;
		    UPDATE mcp_sessions s SET status='closed',disconnected_at=NOW() FROM mcp_clients c WHERE c.id=s.client_id AND c.account_id IS NOT NULL
		     AND (who IS NULL OR s.user_id=who) AND (tenant IS NULL OR c.account_id=tenant) AND s.status='active';
		  END $$`,
		`CREATE OR REPLACE FUNCTION retire_mcp_membership() RETURNS trigger LANGUAGE plpgsql AS $$
		  BEGIN
		    IF TG_OP='DELETE' THEN PERFORM retire_mcp_actor_grants(OLD.user_id,OLD.account_id); RETURN OLD; END IF;
		    IF NEW.account_id<>OLD.account_id OR NEW.user_id<>OLD.user_id OR (OLD.role IN ('admin','super_admin') AND COALESCE(NEW.role,'') NOT IN ('admin','super_admin')) THEN
		      PERFORM retire_mcp_actor_grants(OLD.user_id,OLD.account_id);
		    END IF; RETURN NEW;
		  END $$`,
		`CREATE OR REPLACE TRIGGER mcp_membership_end AFTER UPDATE OF role,account_id,user_id OR DELETE ON user_accounts FOR EACH ROW EXECUTE FUNCTION retire_mcp_membership()`,
		`CREATE OR REPLACE FUNCTION retire_mcp_user_authority() RETURNS trigger LANGUAGE plpgsql AS $$
		  BEGIN IF NEW.is_active IS NOT TRUE THEN PERFORM retire_mcp_actor_grants(OLD.id,NULL); END IF; RETURN NEW; END $$`,
		`CREATE OR REPLACE TRIGGER mcp_user_authority_end AFTER UPDATE OF is_active ON users FOR EACH ROW EXECUTE FUNCTION retire_mcp_user_authority()`,
		`CREATE OR REPLACE FUNCTION retire_mcp_account_authority() RETURNS trigger LANGUAGE plpgsql AS $$
		  BEGIN IF NEW.is_active IS NOT TRUE THEN PERFORM retire_mcp_actor_grants(NULL,OLD.id); END IF; RETURN NEW; END $$`,
		`CREATE OR REPLACE TRIGGER mcp_account_authority_end AFTER UPDATE OF is_active ON accounts FOR EACH ROW EXECUTE FUNCTION retire_mcp_account_authority()`,
		// Deliberately require a current account administrator membership for every grant.
		`CREATE OR REPLACE VIEW mcp_chat_account_admins AS
		   SELECT ua.account_id,ua.user_id FROM user_accounts ua JOIN accounts a ON a.id=ua.account_id AND a.is_active
		   JOIN users u ON u.id=ua.user_id AND u.is_active
		   WHERE ua.role IN ('admin','super_admin')`,
		`CREATE OR REPLACE VIEW mcp_active_chat_grants AS
		   SELECT s.id AS session_id,c.account_id,s.user_id,c.id AS client_id,s.scope
		   FROM mcp_clients c JOIN mcp_sessions s ON s.client_id=c.id
		   JOIN mcp_chat_account_admins a ON a.account_id=c.account_id AND a.user_id=s.user_id
		   WHERE c.status='active' AND s.status='active' AND s.expires_at>NOW()
		   AND (s.scope='mcp:read' OR (s.scope='mcp:read mcp:write' AND c.allow_write))`,
	}
}
