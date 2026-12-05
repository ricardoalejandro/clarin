package database

// Events are an additional consent, deliberately separate from the persisted
// read/send scope. Older workers and rollback images keep the base grant intact.
func mcpEventMigrations() []string {
	return []string{
		`ALTER TABLE mcp_clients ADD COLUMN IF NOT EXISTS events_enabled BOOLEAN NOT NULL DEFAULT FALSE,
		 ADD COLUMN IF NOT EXISTS events_authorized_phone TEXT NOT NULL DEFAULT '',
		 ADD COLUMN IF NOT EXISTS events_revision BIGINT NOT NULL DEFAULT 0`,
		`CREATE TABLE IF NOT EXISTS mcp_event_code_grants (
		 code_id UUID PRIMARY KEY REFERENCES mcp_oauth_codes(id) ON DELETE CASCADE,
		 account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
		 client_id UUID NOT NULL REFERENCES mcp_clients(id) ON DELETE CASCADE,
		 user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		 events_revision BIGINT NOT NULL,device_id UUID NOT NULL,epoch_id UUID NOT NULL,
		 revoked_at TIMESTAMPTZ,created_at TIMESTAMPTZ NOT NULL DEFAULT NOW())`,
		`CREATE TABLE IF NOT EXISTS mcp_event_session_grants (
		 session_id UUID PRIMARY KEY REFERENCES mcp_sessions(id) ON DELETE CASCADE,
		 account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
		 client_id UUID NOT NULL REFERENCES mcp_clients(id) ON DELETE CASCADE,
		 user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		 events_revision BIGINT NOT NULL,device_id UUID NOT NULL,epoch_id UUID NOT NULL,
		 revoked_at TIMESTAMPTZ,created_at TIMESTAMPTZ NOT NULL DEFAULT NOW())`,
		`CREATE TABLE IF NOT EXISTS mcp_event_subscriptions (
		 id TEXT PRIMARY KEY,account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
		 client_id UUID NOT NULL REFERENCES mcp_clients(id) ON DELETE CASCADE,
		 user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		 session_id UUID NOT NULL REFERENCES mcp_event_session_grants(session_id) ON DELETE CASCADE,
		 events_revision BIGINT NOT NULL,event_name TEXT NOT NULL,
		 callback_url TEXT NOT NULL,secret_ciphertext TEXT NOT NULL,
		 previous_secret_ciphertext TEXT NOT NULL DEFAULT '',secret_rotated_at TIMESTAMPTZ,
		 status TEXT NOT NULL DEFAULT 'active' CHECK(status IN ('active','closed','error')),
		 expires_at TIMESTAMPTZ NOT NULL,created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		 updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),last_delivered_at TIMESTAMPTZ,
		 last_error TEXT NOT NULL DEFAULT '')`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_mcp_event_subscription_active ON mcp_event_subscriptions(client_id) WHERE status='active'`,
		`CREATE INDEX IF NOT EXISTS idx_mcp_event_subscription_account ON mcp_event_subscriptions(account_id,client_id)`,
		`CREATE TABLE IF NOT EXISTS mcp_event_outbox (
		 id UUID PRIMARY KEY DEFAULT gen_random_uuid(),event_id TEXT NOT NULL UNIQUE,
		 account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
		 subscription_id TEXT NOT NULL REFERENCES mcp_event_subscriptions(id) ON DELETE CASCADE,
		 message_id UUID NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
		 grant_session_id UUID NOT NULL REFERENCES mcp_event_session_grants(session_id) ON DELETE CASCADE,
		 events_revision BIGINT NOT NULL,
		 source_fingerprint TEXT NOT NULL,
		 status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','sending','delivered','retry','failed','cancelled')),
		 attempts INTEGER NOT NULL DEFAULT 0,next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		 lease_until TIMESTAMPTZ,lease_id UUID,last_error TEXT NOT NULL DEFAULT '',
		 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),delivered_at TIMESTAMPTZ,
		 UNIQUE(subscription_id,message_id))`,
		`CREATE INDEX IF NOT EXISTS idx_mcp_event_outbox_due ON mcp_event_outbox(next_attempt_at,created_at) WHERE status IN ('pending','retry','sending')`,
		`CREATE INDEX IF NOT EXISTS idx_mcp_event_outbox_subscription ON mcp_event_outbox(subscription_id,status)`,
		// Consent and the selected WhatsApp identity survive a temporary
		// disconnect. Only the active projection authorizes reads/delivery.
		`CREATE OR REPLACE VIEW mcp_authorized_event_grants AS
		 SELECT b.account_id,b.client_id,b.user_id,b.session_id,c.events_revision,c.events_authorized_phone,
		 line.device_id,line.epoch_id,line.owner_id,line.session_fingerprint,line.device_status
		 FROM mcp_active_chat_grants_v2 b
		 JOIN mcp_clients c ON c.id=b.client_id AND c.account_id=b.account_id
		 JOIN mcp_event_session_grants g ON g.session_id=b.session_id AND g.client_id=b.client_id AND g.account_id=b.account_id AND g.user_id=b.user_id
		 JOIN mcp_verified_chat_lines line ON line.account_id=c.account_id AND line.device_id=c.sender_device_id AND line.epoch_id=c.sender_epoch_id AND line.owner_id=c.sender_owner_id AND line.phone=c.sender_phone
		 WHERE 'mcp:send'=ANY(string_to_array(b.scope,' ')) AND c.events_enabled
		 AND c.events_authorized_phone ~ '^\+[1-9][0-9]{6,14}$'
		 AND g.revoked_at IS NULL AND g.events_revision=c.events_revision
		 AND g.device_id=line.device_id AND g.epoch_id=line.epoch_id`,
		`CREATE OR REPLACE VIEW mcp_active_event_grants AS
		 SELECT account_id,client_id,user_id,session_id,events_revision,events_authorized_phone,
		 device_id,epoch_id,owner_id,session_fingerprint
		 FROM mcp_authorized_event_grants WHERE device_status='connected'`,
		`CREATE OR REPLACE FUNCTION mcp_track_events_configuration() RETURNS trigger LANGUAGE plpgsql AS $$
		 BEGIN
		  IF TG_OP='UPDATE' THEN
		   IF OLD.events_enabled AND NEW.sender_device_id IS NULL THEN NEW.events_enabled:=false; END IF;
		   IF (NEW.events_enabled,NEW.events_authorized_phone,NEW.sender_device_id,NEW.sender_epoch_id,NEW.sender_owner_id,NEW.sender_phone)
		   IS DISTINCT FROM (OLD.events_enabled,OLD.events_authorized_phone,OLD.sender_device_id,OLD.sender_epoch_id,OLD.sender_owner_id,OLD.sender_phone)
		   THEN NEW.events_revision:=OLD.events_revision+1; ELSE NEW.events_revision:=OLD.events_revision; END IF;
		  END IF;
		  IF NEW.events_enabled AND (NEW.sender_device_id IS NULL OR NEW.sender_epoch_id IS NULL OR NEW.events_authorized_phone !~ '^\+[1-9][0-9]{6,14}$' OR NEW.events_authorized_phone=NEW.sender_phone)
		  THEN RAISE EXCEPTION 'MCP event configuration is invalid' USING ERRCODE='23514'; END IF;
		  RETURN NEW;
		 END $$`,
		`CREATE OR REPLACE TRIGGER mcp_events_configuration BEFORE INSERT OR UPDATE ON mcp_clients FOR EACH ROW EXECUTE FUNCTION mcp_track_events_configuration()`,
		`CREATE OR REPLACE FUNCTION mcp_retire_events_configuration() RETURNS trigger LANGUAGE plpgsql AS $$
		 BEGIN
		  IF OLD.events_revision IS DISTINCT FROM NEW.events_revision OR NEW.status<>'active' THEN
		   UPDATE mcp_event_code_grants SET revoked_at=COALESCE(revoked_at,NOW()) WHERE client_id=NEW.id;
		   UPDATE mcp_event_session_grants SET revoked_at=COALESCE(revoked_at,NOW()) WHERE client_id=NEW.id;
		   UPDATE mcp_event_subscriptions SET status='closed',updated_at=NOW() WHERE client_id=NEW.id AND status<>'closed';
		   UPDATE mcp_event_outbox o SET status='cancelled',lease_until=NULL,last_error='authorization_revoked'
		   FROM mcp_event_subscriptions s WHERE o.subscription_id=s.id AND s.client_id=NEW.id AND o.status IN ('pending','retry','sending');
		  END IF;
		  RETURN NEW;
		 END $$`,
		`CREATE OR REPLACE TRIGGER mcp_events_configuration_retired AFTER UPDATE ON mcp_clients FOR EACH ROW EXECUTE FUNCTION mcp_retire_events_configuration()`,
		`CREATE OR REPLACE FUNCTION mcp_retire_events_session() RETURNS trigger LANGUAGE plpgsql AS $$
		 BEGIN
		  IF NEW.status<>'active' THEN
		   UPDATE mcp_event_session_grants SET revoked_at=COALESCE(revoked_at,NOW()) WHERE session_id=NEW.id;
		   UPDATE mcp_event_subscriptions SET status='closed',updated_at=NOW() WHERE session_id=NEW.id;
		   UPDATE mcp_event_outbox o SET status='cancelled',lease_until=NULL,last_error='authorization_revoked'
		   FROM mcp_event_subscriptions s WHERE o.subscription_id=s.id AND s.session_id=NEW.id AND o.status IN ('pending','retry','sending');
		  END IF;
		  RETURN NEW;
		 END $$`,
		`CREATE OR REPLACE TRIGGER mcp_events_session_retired AFTER UPDATE OF status ON mcp_sessions FOR EACH ROW EXECUTE FUNCTION mcp_retire_events_session()`,
		`CREATE OR REPLACE FUNCTION mcp_event_client_status(cid UUID) RETURNS TEXT LANGUAGE SQL STABLE AS $$
		 SELECT CASE WHEN NOT c.events_enabled THEN 'disabled'
		 WHEN EXISTS(SELECT FROM mcp_event_subscriptions s JOIN mcp_active_event_grants g ON g.account_id=s.account_id AND g.client_id=s.client_id AND g.user_id=s.user_id AND g.session_id=s.session_id AND g.events_revision=s.events_revision WHERE s.client_id=c.id AND s.status='active' AND s.expires_at>NOW()) THEN 'active'
		 WHEN EXISTS(SELECT FROM mcp_event_subscriptions s WHERE s.client_id=c.id AND s.events_revision=c.events_revision AND s.status='error') THEN 'error'
		 ELSE 'pending' END FROM mcp_clients c WHERE c.id=cid $$`,
	}
}
