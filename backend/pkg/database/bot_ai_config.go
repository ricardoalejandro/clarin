package database

// A draft reserves its selected lines even while paused. The legacy device_id
// mirrors a primary line, but only bot_ai_lines grants access during dispatch.
func botAIConfigMigrations() []string {
	return []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_events_account_id ON events(account_id,id)`,
		`CREATE TABLE IF NOT EXISTS bot_ai_configs (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			device_id UUID,
			name TEXT NOT NULL,
			instructions TEXT NOT NULL DEFAULT '',
			tone TEXT NOT NULL DEFAULT 'cercano',
			enabled BOOLEAN NOT NULL DEFAULT false,
			followup_minutes INTEGER NOT NULL DEFAULT 0 CHECK (followup_minutes BETWEEN 0 AND 1440),
			followup_start INTEGER NOT NULL DEFAULT 9 CHECK (followup_start BETWEEN 0 AND 23),
			followup_end INTEGER NOT NULL DEFAULT 19 CHECK (followup_end BETWEEN 1 AND 24),
			timezone TEXT NOT NULL DEFAULT 'America/Lima',
			followup_message TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			UNIQUE(account_id,id),
			FOREIGN KEY (account_id,device_id) REFERENCES devices(account_id,id) ON DELETE SET NULL (device_id),
			CHECK (followup_start < followup_end AND (NOT enabled OR device_id IS NOT NULL))
		)`,
		`ALTER TABLE bot_ai_configs ADD COLUMN IF NOT EXISTS personality JSONB NOT NULL DEFAULT '{}'::jsonb`,
		`CREATE TABLE IF NOT EXISTS bot_ai_lines (
			account_id UUID NOT NULL, bot_id UUID NOT NULL, device_id UUID NOT NULL,
			PRIMARY KEY (account_id,bot_id,device_id),
			CONSTRAINT bot_ai_one_per_line UNIQUE(account_id,device_id),
			FOREIGN KEY (account_id,bot_id) REFERENCES bot_ai_configs(account_id,id) ON DELETE CASCADE,
			FOREIGN KEY (account_id,device_id) REFERENCES devices(account_id,id) ON DELETE CASCADE
		)`,
		`CREATE OR REPLACE FUNCTION require_ai_bot_web_line() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
				IF NOT EXISTS (SELECT FROM devices d WHERE d.account_id=NEW.account_id
				   AND d.id=NEW.device_id AND d.provider='whatsapp_web') THEN
					RAISE EXCEPTION 'Invalid bot line' USING ERRCODE='23503';
				END IF;
				RETURN NEW;
			END $$`,
		`CREATE OR REPLACE TRIGGER trg_require_ai_bot_web_line BEFORE INSERT OR UPDATE ON bot_ai_lines
			FOR EACH ROW EXECUTE FUNCTION require_ai_bot_web_line()`,
		// Resolve legacy duplicate drafts once, preferring the enabled one.
		// An incompatible or unassigned draft cannot silently gain access.
		`INSERT INTO bot_ai_lines(account_id,bot_id,device_id)
			SELECT DISTINCT ON (b.account_id,b.device_id) b.account_id,b.id,b.device_id
			FROM bot_ai_configs b JOIN devices d ON d.account_id=b.account_id AND d.id=b.device_id
			WHERE d.provider='whatsapp_web' AND NOT EXISTS (
			 SELECT FROM bot_ai_lines l WHERE l.account_id=b.account_id AND l.device_id=b.device_id)
			ORDER BY b.account_id,b.device_id,b.enabled DESC,b.updated_at DESC,b.id ON CONFLICT DO NOTHING`,
		`UPDATE bot_ai_configs b SET device_id=NULL,enabled=false,updated_at=clock_timestamp()
			WHERE b.device_id IS NOT NULL AND NOT EXISTS (
			 SELECT FROM bot_ai_lines l WHERE l.account_id=b.account_id AND l.bot_id=b.id AND l.device_id=b.device_id)`,
		`CREATE OR REPLACE FUNCTION pause_ai_bot_without_line() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
				IF NEW.device_id IS NULL THEN
					-- During ON DELETE SET NULL, choose a surviving line. An explicit
					-- unlink from the editor must be honored even if other lines exist.
					IF OLD.device_id IS NOT NULL AND NOT EXISTS (
					 SELECT FROM devices WHERE account_id=OLD.account_id AND id=OLD.device_id) THEN
						NEW.device_id := (SELECT l.device_id FROM bot_ai_lines l
						 JOIN devices d ON d.id=l.device_id AND d.account_id=l.account_id
						 WHERE l.account_id=NEW.account_id AND l.bot_id=NEW.id AND d.provider='whatsapp_web'
						 ORDER BY l.device_id LIMIT 1);
					END IF;
					IF NEW.device_id IS NULL THEN NEW.enabled := false; END IF;
					NEW.updated_at := clock_timestamp();
				END IF;
				RETURN NEW;
			END $$`,
		`CREATE OR REPLACE TRIGGER trg_pause_bot_without_line BEFORE UPDATE OF device_id ON bot_ai_configs
			FOR EACH ROW EXECUTE FUNCTION pause_ai_bot_without_line()`,
		// Preserve single-line writers and fixtures. A different bot's unique
		// reservation must raise 23505 even for a paused configuration.
		`CREATE OR REPLACE FUNCTION sync_ai_bot_primary_line() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
				IF TG_OP='UPDATE' AND OLD.device_id IS DISTINCT FROM NEW.device_id THEN
					DELETE FROM bot_ai_lines WHERE account_id=OLD.account_id AND bot_id=OLD.id AND device_id=OLD.device_id;
				END IF;
				IF NEW.device_id IS NOT NULL THEN
					INSERT INTO bot_ai_lines(account_id,bot_id,device_id) VALUES(NEW.account_id,NEW.id,NEW.device_id)
					ON CONFLICT (account_id,bot_id,device_id) DO NOTHING;
				END IF;
				RETURN NEW;
			END $$`,
		`CREATE OR REPLACE TRIGGER trg_sync_ai_bot_primary_line AFTER INSERT OR UPDATE OF device_id ON bot_ai_configs
			FOR EACH ROW EXECUTE FUNCTION sync_ai_bot_primary_line()`,
		`CREATE TABLE IF NOT EXISTS bot_ai_events (
			account_id UUID NOT NULL, bot_id UUID NOT NULL, event_id UUID NOT NULL, can_register BOOLEAN NOT NULL DEFAULT false,
			PRIMARY KEY (account_id,bot_id,event_id),
			FOREIGN KEY (account_id,bot_id) REFERENCES bot_ai_configs(account_id,id) ON DELETE CASCADE,
			FOREIGN KEY (account_id,event_id) REFERENCES events(account_id,id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS bot_ai_events_by_event ON bot_ai_events(account_id,event_id)`,
	}
}
