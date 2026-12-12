package database

// EventBotMigrations belongs to Migrate, after the account-scoped event,
// contact and bot tables. No existing event becomes visible on upgrade.
func EventBotMigrations() []string {
	return []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_events_account_id ON events(account_id,id)`,
		`CREATE TABLE IF NOT EXISTS event_bot_profiles (
            account_id UUID NOT NULL,
            event_id UUID NOT NULL,
            revision BIGINT NOT NULL DEFAULT 1 CHECK (revision > 0),
            enabled BOOLEAN NOT NULL DEFAULT FALSE,
            registration_open BOOLEAN NOT NULL DEFAULT FALSE,
            description TEXT NOT NULL DEFAULT '',
            image_url TEXT NOT NULL DEFAULT '',
            location TEXT NOT NULL DEFAULT '',
            price TEXT NOT NULL DEFAULT '',
            requirements TEXT NOT NULL DEFAULT '',
            faq TEXT NOT NULL DEFAULT '',
            timezone TEXT NOT NULL DEFAULT 'America/Lima',
            schedule_mode TEXT NOT NULL DEFAULT 'legacy' CHECK (schedule_mode IN ('legacy','single','range','choice','series')),
            sessions JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(sessions)='array' AND jsonb_array_length(sessions)<=100),
            stage_map JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(stage_map)='object'),
            updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
            updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
            PRIMARY KEY(account_id,event_id),
            FOREIGN KEY(account_id,event_id) REFERENCES events(account_id,id) ON DELETE CASCADE,
            CHECK (NOT enabled OR length(btrim(description))>0)
        )`,
		// Interest alone does not create event_participants or reserve a seat.
		// Session ids live in the same event aggregate as the bounded schedule.
		// Its event row lock protects schedule edits and capacity checks together.
		`CREATE TABLE IF NOT EXISTS event_bot_interests (
            account_id UUID NOT NULL,
            event_id UUID NOT NULL,
            contact_id UUID NOT NULL,
            status TEXT NOT NULL,
            session_ids UUID[] NOT NULL DEFAULT '{}' CHECK (cardinality(session_ids)<=100),
            source_bot_id UUID NOT NULL,
            last_message_id UUID NOT NULL,
            last_message_at TIMESTAMPTZ NOT NULL,
            updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
            PRIMARY KEY(account_id,event_id,contact_id),
            FOREIGN KEY(account_id,event_id) REFERENCES event_bot_profiles(account_id,event_id) ON DELETE CASCADE,
            FOREIGN KEY(account_id,contact_id) REFERENCES contacts(account_id,id) ON DELETE CASCADE
        )`,
		`ALTER TABLE event_bot_interests ADD COLUMN IF NOT EXISTS summary TEXT NOT NULL DEFAULT '',
            ADD COLUMN IF NOT EXISTS has_manual_stage BOOLEAN NOT NULL DEFAULT FALSE,
            ADD COLUMN IF NOT EXISTS manual_stage_id UUID`,
		`DO $$ BEGIN
          IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid='event_bot_interests'::regclass AND conname='event_bot_interest_status_v2') THEN
            ALTER TABLE event_bot_interests DROP CONSTRAINT IF EXISTS event_bot_interests_status_check;
            ALTER TABLE event_bot_interests ADD CONSTRAINT event_bot_interest_status_v2
              CHECK (status IN ('interested','evaluating','registering','confirmed','declined'));
          END IF;
        END $$`,
		`CREATE INDEX IF NOT EXISTS idx_event_bot_interests_page ON event_bot_interests(account_id,event_id,updated_at DESC,contact_id)`,
		`CREATE INDEX IF NOT EXISTS idx_event_bot_interests_contact ON event_bot_interests(account_id,contact_id)`,
		// The inbound message ID is the idempotency key. Audit survives removal
		// of a WhatsApp message, its bot or an event membership.
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_event_bot_audit_message ON crm_audit_events(account_id,correlation_id)
          WHERE category='event_bot' AND source='event_bot'`,
	}
}
