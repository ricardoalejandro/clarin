package database

// Old connections intentionally have no owning account. Never copy a legacy allowlist
// into this column: each administrator must explicitly create a new chat connection.
func mcpMessagingAuthMigrations() []string {
	return []string{
		`ALTER TABLE mcp_clients ADD COLUMN IF NOT EXISTS account_id UUID REFERENCES accounts(id) ON DELETE CASCADE`,
		`ALTER TABLE mcp_clients ADD COLUMN IF NOT EXISTS allow_write BOOLEAN NOT NULL DEFAULT FALSE`,
		`ALTER TABLE mcp_clients ADD COLUMN IF NOT EXISTS send_only BOOLEAN NOT NULL DEFAULT FALSE,
		 ADD COLUMN IF NOT EXISTS file_download_mode TEXT NOT NULL DEFAULT 'restricted' CHECK (file_download_mode IN ('restricted','trusted')),
		 ADD COLUMN IF NOT EXISTS file_origins TEXT[] CHECK (cardinality(file_origins)<=32)`,
		// Bind the sender to an authenticated WhatsApp owner epoch. Keep its snapshot when
		// a device is unlinked so an administrator can see and replace the unavailable line.
		`ALTER TABLE mcp_clients ADD COLUMN IF NOT EXISTS sender_device_id UUID,
		 ADD COLUMN IF NOT EXISTS sender_owner_id UUID, ADD COLUMN IF NOT EXISTS sender_epoch_id UUID,
		 ADD COLUMN IF NOT EXISTS sender_phone TEXT, ADD COLUMN IF NOT EXISTS sender_revision BIGINT NOT NULL DEFAULT 0`,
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
		// Old consent authorized approval drafts only. Keep existing readers working while
		// ensuring old tokens, refreshes and codes can never become direct send grants.
		`DO $direct$
		 BEGIN
		  PERFORM pg_advisory_xact_lock(hashtext('mcp_direct_send_cutover_v1'));
		  IF NOT EXISTS(SELECT 1 FROM app_data_migrations WHERE key='mcp_direct_send_cutover_v1') THEN
		    UPDATE mcp_clients SET allow_write=FALSE WHERE allow_write;
		    UPDATE mcp_sessions SET scope='mcp:read' WHERE scope='mcp:read mcp:write';
		    UPDATE mcp_oauth_tokens SET scope='mcp:read' WHERE scope='mcp:read mcp:write';
		    UPDATE mcp_oauth_refresh_tokens SET scope='mcp:read' WHERE scope='mcp:read mcp:write';
		    UPDATE mcp_oauth_codes SET consumed_at=NOW() WHERE scope='mcp:read mcp:write' AND consumed_at IS NULL;
		    INSERT INTO app_data_migrations(key) VALUES('mcp_direct_send_cutover_v1');
		  END IF;
		 END $direct$`,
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
		// A previous worker recreates its original view on startup. New callers
		// use a separate name; the old view cannot consume send-only grants.
		`CREATE OR REPLACE VIEW mcp_active_direct_chat_grants AS
		   SELECT s.id AS session_id,c.account_id,s.user_id,c.id AS client_id,s.scope
		   FROM mcp_clients c JOIN mcp_sessions s ON s.client_id=c.id
		   JOIN mcp_chat_account_admins a ON a.account_id=c.account_id AND a.user_id=s.user_id
		   WHERE c.status='active' AND s.status='active' AND s.expires_at>NOW() AND NOT c.send_only
		   AND c.file_download_mode='restricted' AND c.file_origins IS NULL
		   AND (s.scope='mcp:read' OR (s.scope='mcp:read mcp:send' AND c.sender_device_id IS NOT NULL))`,
		`CREATE OR REPLACE VIEW mcp_active_chat_grants_v2 AS
		   SELECT s.id AS session_id,c.account_id,s.user_id,c.id AS client_id,s.scope
		   FROM mcp_clients c JOIN mcp_sessions s ON s.client_id=c.id
		   JOIN mcp_chat_account_admins a ON a.account_id=c.account_id AND a.user_id=s.user_id
		   WHERE c.status='active' AND s.status='active' AND s.expires_at>NOW()
		   AND ((NOT c.send_only AND s.scope='mcp:read') OR (c.sender_device_id IS NOT NULL AND
		    (s.scope='mcp:send' OR (NOT c.send_only AND s.scope='mcp:read mcp:send'))))`,
		// Even a previous binary that does not understand send_only cannot issue
		// a read grant on that client. Serialize with profile edits.
		`CREATE OR REPLACE FUNCTION mcp_enforce_profile_scope() RETURNS trigger LANGUAGE plpgsql AS $$
		 DECLARE minimal boolean;
		 BEGIN
		  SELECT send_only INTO minimal FROM mcp_clients WHERE id=NEW.client_id FOR SHARE;
		  IF minimal AND NEW.scope<>'mcp:send' THEN RAISE EXCEPTION 'MCP client scope exceeds configured permissions' USING ERRCODE='23514'; END IF;
		  RETURN NEW;
		 END $$`,
		`CREATE OR REPLACE TRIGGER mcp_profile_code_scope BEFORE INSERT OR UPDATE OF scope,client_id ON mcp_oauth_codes FOR EACH ROW EXECUTE FUNCTION mcp_enforce_profile_scope()`,
		`CREATE OR REPLACE TRIGGER mcp_profile_session_scope BEFORE INSERT OR UPDATE OF scope,client_id ON mcp_sessions FOR EACH ROW EXECUTE FUNCTION mcp_enforce_profile_scope()`,
		// Removing a sender using either a new or an old admin worker must
		// permanently retire its exclusive send grants.
		`CREATE OR REPLACE FUNCTION mcp_retire_send_only_sender() RETURNS trigger LANGUAGE plpgsql AS $$
		 BEGIN
		  UPDATE mcp_oauth_codes SET consumed_at=NOW() WHERE client_id=NEW.id AND scope='mcp:send' AND consumed_at IS NULL;
		  UPDATE mcp_sessions SET status='closed',disconnected_at=NOW() WHERE client_id=NEW.id AND scope='mcp:send' AND status='active';
		  RETURN NEW;
		 END $$`,
		`CREATE OR REPLACE TRIGGER mcp_send_only_sender_removed AFTER UPDATE OF sender_device_id ON mcp_clients FOR EACH ROW
		 WHEN (OLD.sender_device_id IS NOT NULL AND NEW.sender_device_id IS NULL) EXECUTE FUNCTION mcp_retire_send_only_sender()`,
	}
}

// Sender fields remain the authority for direct sends, including on older workers.
// An existing sender doubles as the selected chat line. A read-only connection
// stores its selection separately and never acquires a sender through this migration.
func mcpMessagingLineMigrations() []string {
	return []string{
		`ALTER TABLE mcp_clients ADD COLUMN IF NOT EXISTS read_device_id UUID,
		 ADD COLUMN IF NOT EXISTS read_owner_id UUID, ADD COLUMN IF NOT EXISTS read_epoch_id UUID,
		 ADD COLUMN IF NOT EXISTS read_phone TEXT, ADD COLUMN IF NOT EXISTS line_revision BIGINT NOT NULL DEFAULT 0`,
		`CREATE OR REPLACE FUNCTION mcp_track_line_revision() RETURNS trigger LANGUAGE plpgsql AS $$
		 BEGIN
		   -- A sender written by an older worker also replaces any prior read-only selection.
		   IF NEW.sender_device_id IS NOT NULL THEN
		     NEW.read_device_id := NULL;
		     NEW.read_epoch_id := NULL;
		     NEW.read_owner_id := NULL;
		     NEW.read_phone := NULL;
		   END IF;
		   IF (COALESCE(NEW.sender_device_id,NEW.read_device_id), COALESCE(NEW.sender_epoch_id,NEW.read_epoch_id),
		       COALESCE(NEW.sender_owner_id,NEW.read_owner_id), COALESCE(NEW.sender_phone,NEW.read_phone))
		   IS DISTINCT FROM
		      (COALESCE(OLD.sender_device_id,OLD.read_device_id), COALESCE(OLD.sender_epoch_id,OLD.read_epoch_id),
		       COALESCE(OLD.sender_owner_id,OLD.read_owner_id), COALESCE(OLD.sender_phone,OLD.read_phone)) THEN
		     NEW.line_revision := OLD.line_revision + 1;
		   END IF;
		   RETURN NEW;
		 END $$`,
		`CREATE OR REPLACE TRIGGER mcp_line_revision BEFORE UPDATE OF
		   sender_device_id,sender_epoch_id,sender_owner_id,sender_phone,read_device_id,read_epoch_id,read_owner_id,read_phone
		   ON mcp_clients FOR EACH ROW EXECUTE FUNCTION mcp_track_line_revision()`,
		`CREATE OR REPLACE VIEW mcp_verified_chat_lines AS
		  SELECT d.account_id,d.id AS device_id,COALESCE(d.name,'') AS name,'+'||split_part(o.own_pn,'@',1) AS phone,
		         o.id AS owner_id,e.id AS epoch_id,e.session_fingerprint,d.status AS device_status
		  FROM devices d
		  JOIN whatsapp_device_owner_epochs e ON e.account_id=d.account_id AND e.device_id=d.id AND e.ended_at IS NULL AND e.session_fingerprint<>''
		  JOIN whatsapp_conversation_owners o ON o.account_id=e.account_id AND o.id=e.owner_id
		  WHERE d.delete_operation_id IS NULL AND COALESCE(NULLIF(d.provider,''),'whatsapp_web')='whatsapp_web'
		    AND o.own_pn ~ '^[1-9][0-9]{0,14}@s[.]whatsapp[.]net$'`,
		`CREATE OR REPLACE VIEW mcp_selected_chat_lines AS
		  SELECT c.account_id,c.id AS client_id,s.device_id,s.owner_id,s.epoch_id,s.phone,c.line_revision
		  FROM mcp_clients c JOIN mcp_verified_chat_lines s ON s.account_id=c.account_id
		    AND s.device_id=COALESCE(c.sender_device_id,c.read_device_id)
		    AND s.epoch_id=COALESCE(c.sender_epoch_id,c.read_epoch_id)
		    AND s.owner_id=COALESCE(c.sender_owner_id,c.read_owner_id)
		    AND s.phone=COALESCE(c.sender_phone,c.read_phone)`,
	}
}
