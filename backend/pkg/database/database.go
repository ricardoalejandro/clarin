package database

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/pkg/config"
	"golang.org/x/crypto/bcrypt"
)

const programAttendanceStatusConstraintMigration = `DO $$
	BEGIN
		IF NOT EXISTS (
			SELECT 1
			FROM pg_constraint
			WHERE conname = 'program_attendance_status_v2_check'
			  AND conrelid = 'program_attendance'::regclass
		) THEN
			ALTER TABLE program_attendance
				DROP CONSTRAINT IF EXISTS program_attendance_status_check;
			ALTER TABLE program_attendance
				ADD CONSTRAINT program_attendance_status_v2_check
				CHECK (status IS NULL OR status IN ('confirmed', 'present', 'absent', 'late'));
		END IF;
	END $$`

func Connect(databaseURL string) (*pgxpool.Pool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse database URL: %w", err)
	}

	poolConfig.MaxConns = 50
	poolConfig.MinConns = 10
	poolConfig.MaxConnLifetime = time.Hour
	poolConfig.MaxConnIdleTime = 30 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to create connection pool: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	return pool, nil
}

func Migrate(db *pgxpool.Pool) error {
	ctx := context.Background()
	const (
		beginEventContactDataMigration = "__BEGIN_EVENT_CONTACT_DATA_MIGRATION_V1__"
		endEventContactDataMigration   = "__END_EVENT_CONTACT_DATA_MIGRATION_V1__"
		eventContactDataMigrationKey   = "crm_event_contact_v1"
		beginContactProfileMigration   = "__BEGIN_CONTACT_PROFILE_DATA_MIGRATION_V1__"
		endContactProfileMigration     = "__END_CONTACT_PROFILE_DATA_MIGRATION_V1__"
		contactProfileMigrationKey     = "contact_profile_canonical_v1"
	)

	migrations := []string{
		// Accounts table (multi-tenant)
		`CREATE TABLE IF NOT EXISTS accounts (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			name VARCHAR(255) NOT NULL,
			plan VARCHAR(50) DEFAULT 'free',
			max_devices INT DEFAULT 5,
			max_users_override INT NULL,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,

		// Users table
		leadPolicyMigration,
		`CREATE TABLE IF NOT EXISTS users (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			username VARCHAR(255) UNIQUE NOT NULL,
			email VARCHAR(255) UNIQUE NOT NULL,
			password_hash VARCHAR(255) NOT NULL,
			display_name VARCHAR(255),
			is_admin BOOLEAN DEFAULT FALSE,
			is_active BOOLEAN DEFAULT TRUE,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,

		// Devices table (WhatsApp connections)
		`CREATE TABLE IF NOT EXISTS devices (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			name VARCHAR(255),
			phone VARCHAR(50),
			jid VARCHAR(255),
			status VARCHAR(50) DEFAULT 'disconnected',
			qr_code TEXT,
			last_seen_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,

		// Contacts table
		`ALTER TABLE devices ADD COLUMN IF NOT EXISTS delete_operation_id UUID`,
		`ALTER TABLE devices ADD COLUMN IF NOT EXISTS delete_phase TEXT`,
		`ALTER TABLE devices ADD COLUMN IF NOT EXISTS delete_requested_at TIMESTAMPTZ`,
		`ALTER TABLE devices ADD COLUMN IF NOT EXISTS delete_session_fingerprint TEXT`,
		`ALTER TABLE devices ADD COLUMN IF NOT EXISTS delete_attempts INT NOT NULL DEFAULT 0`,
		`ALTER TABLE devices ADD COLUMN IF NOT EXISTS delete_next_attempt_at TIMESTAMPTZ`,
		`ALTER TABLE devices ADD COLUMN IF NOT EXISTS delete_lease_token UUID`,
		`ALTER TABLE devices ADD COLUMN IF NOT EXISTS delete_lease_until TIMESTAMPTZ`,
		`ALTER TABLE devices ADD COLUMN IF NOT EXISTS delete_last_error_code TEXT`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_devices_delete_operation ON devices(delete_operation_id) WHERE delete_operation_id IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_devices_delete_due ON devices(delete_next_attempt_at, delete_lease_until) WHERE delete_operation_id IS NOT NULL`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_devices_delete_session ON devices(jid) WHERE delete_operation_id IS NOT NULL AND COALESCE(jid,'')<>''`,

		`CREATE TABLE IF NOT EXISTS contacts (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			device_id UUID REFERENCES devices(id) ON DELETE SET NULL,
			jid VARCHAR(255) NOT NULL,
			phone VARCHAR(50),
			name VARCHAR(255),
			push_name VARCHAR(255),
			avatar_url TEXT,
			avatar_checked_at TIMESTAMPTZ,
			is_group BOOLEAN DEFAULT FALSE,
			do_not_contact BOOLEAN NOT NULL DEFAULT FALSE,
			do_not_contact_at TIMESTAMPTZ,
			do_not_contact_by UUID REFERENCES users(id) ON DELETE SET NULL,
			do_not_contact_reason TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW(),
			UNIQUE(account_id, jid)
		)`,

		// Chats table
		`CREATE TABLE IF NOT EXISTS chats (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			device_id UUID REFERENCES devices(id) ON DELETE SET NULL,
			contact_id UUID REFERENCES contacts(id) ON DELETE SET NULL,
			jid VARCHAR(255) NOT NULL,
			name VARCHAR(255),
			last_message TEXT,
			last_message_at TIMESTAMPTZ,
			unread_count INT DEFAULT 0,
			is_archived BOOLEAN DEFAULT FALSE,
			is_pinned BOOLEAN DEFAULT FALSE,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW(),
			UNIQUE(account_id, jid)
		)`,

		// Messages table
		`CREATE TABLE IF NOT EXISTS messages (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			device_id UUID REFERENCES devices(id) ON DELETE SET NULL,
			chat_id UUID NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
			message_id VARCHAR(255) NOT NULL,
			from_jid VARCHAR(255),
			from_name VARCHAR(255),
			body TEXT,
			message_type VARCHAR(50) DEFAULT 'text',
			media_url TEXT,
			media_mimetype VARCHAR(100),
			media_filename VARCHAR(255),
			media_size BIGINT,
			is_from_me BOOLEAN DEFAULT FALSE,
			is_read BOOLEAN DEFAULT FALSE,
			status VARCHAR(50) DEFAULT 'sent',
			timestamp TIMESTAMPTZ NOT NULL,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			UNIQUE(account_id, device_id, message_id)
		)`,

		// Leads table
		`CREATE TABLE IF NOT EXISTS leads (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			contact_id UUID REFERENCES contacts(id) ON DELETE SET NULL,
			title TEXT NOT NULL DEFAULT 'Oportunidad',
			jid VARCHAR(255) NOT NULL,
			name VARCHAR(255),
			phone VARCHAR(50),
			email VARCHAR(255),
			status VARCHAR(50) NOT NULL DEFAULT 'open',
			source VARCHAR(100),
			notes TEXT,
			tags TEXT[],
			custom_fields JSONB DEFAULT '{}',
			assigned_to UUID REFERENCES users(id) ON DELETE SET NULL,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,

		// Pipelines table
		`CREATE TABLE IF NOT EXISTS pipelines (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			name VARCHAR(255) NOT NULL,
			description TEXT,
			is_default BOOLEAN DEFAULT FALSE,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,

		// Pipeline stages table
		`CREATE TABLE IF NOT EXISTS pipeline_stages (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			pipeline_id UUID NOT NULL REFERENCES pipelines(id) ON DELETE CASCADE,
			name VARCHAR(255) NOT NULL,
			color VARCHAR(50) DEFAULT '#6366f1',
			position INT DEFAULT 0,
			stage_type VARCHAR(20) NOT NULL DEFAULT 'active',
			created_at TIMESTAMPTZ DEFAULT NOW()
		)`,

		// Lead pipeline assignments
		`CREATE TABLE IF NOT EXISTS lead_stages (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			lead_id UUID NOT NULL REFERENCES leads(id) ON DELETE CASCADE,
			stage_id UUID NOT NULL REFERENCES pipeline_stages(id) ON DELETE CASCADE,
			entered_at TIMESTAMPTZ DEFAULT NOW(),
			UNIQUE(lead_id, stage_id)
		)`,

		// Contact device names table (per-device contact names)
		`CREATE TABLE IF NOT EXISTS contact_device_names (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			contact_id UUID NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
			device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
			name VARCHAR(255),
			push_name VARCHAR(255),
			business_name VARCHAR(255),
			synced_at TIMESTAMPTZ DEFAULT NOW(),
			UNIQUE(contact_id, device_id)
		)`,

		// Add new columns to contacts table
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS custom_name VARCHAR(255)`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS email VARCHAR(255)`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS company VARCHAR(255)`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS tags TEXT[]`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS notes TEXT`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS source VARCHAR(100) DEFAULT 'whatsapp'`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS last_name VARCHAR(255)`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS short_name VARCHAR(100)`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS age INTEGER`,

		// Indexes for performance
		`CREATE INDEX IF NOT EXISTS idx_users_account ON users(account_id)`,
		// Login identifiers are global and case-insensitive. The original column
		// UNIQUE constraints remain for compatibility; these expression indexes
		// close variants such as "Nino"/"nino" and trim-only duplicates.
		`CREATE UNIQUE INDEX IF NOT EXISTS users_username_normalized_key ON users ((LOWER(BTRIM(username))))`,
		`CREATE UNIQUE INDEX IF NOT EXISTS users_email_normalized_key ON users ((LOWER(BTRIM(email))))`,
		`CREATE INDEX IF NOT EXISTS idx_devices_account ON devices(account_id)`,
		`CREATE INDEX IF NOT EXISTS idx_contacts_account ON contacts(account_id)`,
		`CREATE INDEX IF NOT EXISTS idx_contacts_phone ON contacts(phone)`,
		`CREATE INDEX IF NOT EXISTS idx_contacts_name ON contacts(name)`,
		`CREATE INDEX IF NOT EXISTS idx_contact_device_names_contact ON contact_device_names(contact_id)`,
		`CREATE INDEX IF NOT EXISTS idx_contact_device_names_device ON contact_device_names(device_id)`,
		`CREATE INDEX IF NOT EXISTS idx_chats_account ON chats(account_id)`,
		`CREATE INDEX IF NOT EXISTS idx_messages_chat ON messages(chat_id)`,
		`CREATE INDEX IF NOT EXISTS idx_messages_timestamp ON messages(timestamp DESC)`,
		// Enforce provider-message idempotency at the conversation boundary. Historical
		// duplicates are merged only inside the same account/chat; cross-account
		// corruption remains visible as an index creation failure instead of being deleted.
		`DO $message_identity_migration$
		BEGIN
			IF to_regclass('messages_chat_id_message_id_key') IS NULL THEN
				LOCK TABLE messages IN SHARE ROW EXCLUSIVE MODE;

				WITH ranked AS (
					SELECT
						id,
						ROW_NUMBER() OVER (
							PARTITION BY account_id, chat_id, message_id
							ORDER BY timestamp DESC, created_at DESC NULLS LAST, id DESC
						) AS row_number
					FROM messages
				)
				DELETE FROM messages m
				USING ranked
				WHERE m.id = ranked.id
				  AND ranked.row_number > 1;

				CREATE UNIQUE INDEX messages_chat_id_message_id_key
					ON messages(chat_id, message_id);
			END IF;
			IF EXISTS (
				SELECT 1
				FROM pg_constraint
				WHERE conname = 'messages_account_id_device_id_message_id_key'
				  AND conrelid = 'messages'::regclass
			) THEN
				ALTER TABLE messages
					DROP CONSTRAINT messages_account_id_device_id_message_id_key;
			END IF;
			IF to_regclass('messages_account_id_device_id_message_id_key') IS NOT NULL THEN
				DROP INDEX messages_account_id_device_id_message_id_key;
			END IF;
		END
		$message_identity_migration$`,
		`CREATE INDEX IF NOT EXISTS idx_leads_account ON leads(account_id)`,
		`CREATE INDEX IF NOT EXISTS idx_leads_status ON leads(status)`,

		// Tags system
		`CREATE TABLE IF NOT EXISTS tags (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			name VARCHAR(100) NOT NULL,
			color VARCHAR(20) DEFAULT '#6366f1',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW(),
			UNIQUE(account_id, name)
		)`,
		`CREATE TABLE IF NOT EXISTS contact_tags (
			contact_id UUID NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
			tag_id UUID NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
			PRIMARY KEY (contact_id, tag_id)
		)`,
		`CREATE TABLE IF NOT EXISTS chat_tags (
			chat_id UUID NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
			tag_id UUID NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
			PRIMARY KEY (chat_id, tag_id)
		)`,

		// Campaigns (mass messaging)
		`CREATE TABLE IF NOT EXISTS campaigns (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
			name VARCHAR(255) NOT NULL,
			message_template TEXT NOT NULL DEFAULT '',
			media_url TEXT,
			media_type VARCHAR(50),
			status VARCHAR(50) DEFAULT 'draft',
			scheduled_at TIMESTAMPTZ,
			started_at TIMESTAMPTZ,
			completed_at TIMESTAMPTZ,
			total_recipients INT DEFAULT 0,
			sent_count INT DEFAULT 0,
			failed_count INT DEFAULT 0,
			settings JSONB DEFAULT '{}',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE TABLE IF NOT EXISTS campaign_recipients (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			campaign_id UUID NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
			contact_id UUID REFERENCES contacts(id) ON DELETE SET NULL,
			jid VARCHAR(255) NOT NULL,
			name VARCHAR(255),
			phone VARCHAR(50),
			status VARCHAR(50) DEFAULT 'pending',
			sent_at TIMESTAMPTZ,
			error_message TEXT
		)`,
		`CREATE INDEX IF NOT EXISTS idx_tags_account ON tags(account_id)`,
		`CREATE INDEX IF NOT EXISTS idx_campaigns_account ON campaigns(account_id)`,
		`CREATE INDEX IF NOT EXISTS idx_campaigns_status ON campaigns(status)`,
		`CREATE INDEX IF NOT EXISTS idx_campaign_recipients_campaign ON campaign_recipients(campaign_id)`,
		`CREATE INDEX IF NOT EXISTS idx_campaign_recipients_status ON campaign_recipients(status)`,

		// Events system (contact interaction tracking)
		`CREATE TABLE IF NOT EXISTS events (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			name VARCHAR(255) NOT NULL,
			description TEXT,
			event_date TIMESTAMPTZ,
			event_end TIMESTAMPTZ,
			location VARCHAR(500),
			status VARCHAR(50) DEFAULT 'active',
			color VARCHAR(20) DEFAULT '#3b82f6',
			created_by UUID REFERENCES users(id) ON DELETE SET NULL,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE TABLE IF NOT EXISTS event_participants (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			event_id UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
			contact_id UUID REFERENCES contacts(id) ON DELETE SET NULL,
			name VARCHAR(255) NOT NULL,
			last_name VARCHAR(255),
			phone VARCHAR(50),
			email VARCHAR(255),
			age INT,
			status VARCHAR(50) DEFAULT 'invited',
			notes TEXT,
			next_action TEXT,
			next_action_date TIMESTAMPTZ,
			invited_at TIMESTAMPTZ DEFAULT NOW(),
			confirmed_at TIMESTAMPTZ,
			attended_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE TABLE IF NOT EXISTS interactions (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			contact_id UUID REFERENCES contacts(id) ON DELETE SET NULL,
			event_id UUID REFERENCES events(id) ON DELETE SET NULL,
			participant_id UUID REFERENCES event_participants(id) ON DELETE SET NULL,
			type VARCHAR(50) NOT NULL,
			direction VARCHAR(20),
			outcome VARCHAR(50),
			notes TEXT,
			next_action TEXT,
			next_action_date TIMESTAMPTZ,
			created_by UUID REFERENCES users(id) ON DELETE SET NULL,
			created_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_events_account ON events(account_id)`,
		`CREATE INDEX IF NOT EXISTS idx_events_status ON events(status)`,
		`CREATE INDEX IF NOT EXISTS idx_events_date ON events(event_date)`,
		`CREATE INDEX IF NOT EXISTS idx_event_participants_event ON event_participants(event_id)`,
		`CREATE INDEX IF NOT EXISTS idx_event_participants_contact ON event_participants(contact_id)`,
		`CREATE INDEX IF NOT EXISTS idx_event_participants_status ON event_participants(status)`,
		`CREATE INDEX IF NOT EXISTS idx_event_participants_next_action ON event_participants(next_action_date)`,
		`ALTER TABLE interactions ADD COLUMN IF NOT EXISTS lead_id UUID REFERENCES leads(id) ON DELETE SET NULL`,
		`CREATE INDEX IF NOT EXISTS idx_interactions_account ON interactions(account_id)`,
		`CREATE INDEX IF NOT EXISTS idx_interactions_contact ON interactions(contact_id)`,
		`CREATE INDEX IF NOT EXISTS idx_interactions_event ON interactions(event_id)`,
		`CREATE INDEX IF NOT EXISTS idx_interactions_participant ON interactions(participant_id)`,
		`CREATE INDEX IF NOT EXISTS idx_interactions_lead ON interactions(lead_id)`,
		`CREATE INDEX IF NOT EXISTS idx_interactions_created ON interactions(created_at DESC)`,

		// Participant tags
		`CREATE TABLE IF NOT EXISTS participant_tags (
			participant_id UUID NOT NULL REFERENCES event_participants(id) ON DELETE CASCADE,
			tag_id UUID NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
			PRIMARY KEY (participant_id, tag_id)
		)`,

		// Campaign source tracking
		// Quoted/reply message fields
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS quoted_message_id VARCHAR(255)`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS quoted_body TEXT`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS quoted_sender VARCHAR(255)`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS quoted_is_from_me BOOLEAN`,

		`ALTER TABLE campaigns ADD COLUMN IF NOT EXISTS event_id UUID REFERENCES events(id) ON DELETE SET NULL`,
		`ALTER TABLE campaigns ADD COLUMN IF NOT EXISTS source VARCHAR(50)`,
		`ALTER TABLE event_participants ADD COLUMN IF NOT EXISTS short_name VARCHAR(100)`,
		`DROP INDEX IF EXISTS idx_event_participants_unique_phone`,
		`DROP INDEX IF EXISTS idx_event_participants_unique_email`,
		// The event/contact uniqueness guard is created after the legacy identity
		// backfill and duplicate consolidation below. Creating it here would make
		// upgrades with historical duplicates fail before they can be repaired.

		// Saved stickers
		`CREATE TABLE IF NOT EXISTS saved_stickers (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			media_url TEXT NOT NULL,
			created_at TIMESTAMP WITH TIME ZONE DEFAULT NOW()
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_saved_stickers_unique ON saved_stickers(account_id, media_url)`,

		// Multi-tenant management columns
		`ALTER TABLE users ADD COLUMN IF NOT EXISTS is_super_admin BOOLEAN DEFAULT FALSE`,
		`ALTER TABLE users ADD COLUMN IF NOT EXISTS role VARCHAR(50) DEFAULT 'admin'`,
		`ALTER TABLE accounts ADD COLUMN IF NOT EXISTS is_active BOOLEAN DEFAULT TRUE`,
		`ALTER TABLE accounts ADD COLUMN IF NOT EXISTS slug VARCHAR(255)`,
		`ALTER TABLE accounts ADD COLUMN IF NOT EXISTS max_users_override INT NULL`,
		`ALTER TABLE accounts ADD COLUMN IF NOT EXISTS session_idle_timeout_minutes INT NOT NULL DEFAULT 30
			CHECK (session_idle_timeout_minutes BETWEEN 5 AND 1440)`,
		`UPDATE users SET is_super_admin = TRUE, role = 'super_admin' WHERE is_admin = TRUE AND account_id = (SELECT id FROM accounts ORDER BY created_at LIMIT 1) AND is_super_admin = FALSE`,

		// Multi-account user assignments (user can belong to many accounts)
		`CREATE TABLE IF NOT EXISTS user_accounts (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			role VARCHAR(50) DEFAULT 'agent',
			is_default BOOLEAN DEFAULT FALSE,
			created_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_user_accounts_unique ON user_accounts(user_id, account_id)`,
		`CREATE INDEX IF NOT EXISTS idx_user_accounts_user ON user_accounts(user_id)`,
		`CREATE INDEX IF NOT EXISTS idx_user_accounts_account ON user_accounts(account_id)`,
		`ALTER TABLE user_accounts ADD COLUMN IF NOT EXISTS last_selected_at TIMESTAMPTZ`,
		`CREATE INDEX IF NOT EXISTS idx_user_accounts_user_last_selected ON user_accounts(user_id, last_selected_at DESC, account_id)`,

		// Programs (Courses, Workshops, etc.)
		`CREATE TABLE IF NOT EXISTS programs (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			name VARCHAR(255) NOT NULL,
			description TEXT,
			status VARCHAR(50) DEFAULT 'active',
			color VARCHAR(20) DEFAULT '#10b981',
			created_by UUID REFERENCES users(id) ON DELETE SET NULL,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_programs_account ON programs(account_id)`,
		`CREATE INDEX IF NOT EXISTS idx_programs_status ON programs(status)`,
		`ALTER TABLE programs ADD COLUMN IF NOT EXISTS health_view_columns TEXT[] NOT NULL DEFAULT ARRAY['health','attendance','signals']::TEXT[]`,
		`ALTER TABLE programs ALTER COLUMN health_view_columns SET DEFAULT ARRAY['health','attendance','signals']::TEXT[]`,
		`UPDATE programs
			 SET health_view_columns = ARRAY['health','attendance','signals']::TEXT[]
			 WHERE health_view_columns IS NULL
			    OR NOT (health_view_columns <@ ARRAY['health','attendance','signals','enrolled_at','tenure']::TEXT[])`,
		`ALTER TABLE programs ALTER COLUMN health_view_columns SET NOT NULL`,
		`DO $program_health_view_columns$
			BEGIN
				IF NOT EXISTS (
					SELECT 1
					FROM pg_constraint
					WHERE conname = 'programs_health_view_columns_valid'
					  AND conrelid = 'programs'::regclass
				) THEN
					ALTER TABLE programs
						ADD CONSTRAINT programs_health_view_columns_valid
						CHECK (health_view_columns <@ ARRAY['health','attendance','signals','enrolled_at','tenure']::TEXT[]);
				END IF;
			END
			$program_health_view_columns$`,

		// Program Participants
		`CREATE TABLE IF NOT EXISTS program_participants (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			program_id UUID NOT NULL REFERENCES programs(id) ON DELETE CASCADE,
			contact_id UUID NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
			status VARCHAR(50) DEFAULT 'enrolled',
			enrolled_at DATE DEFAULT ((CURRENT_TIMESTAMP AT TIME ZONE 'America/Lima')::date),
			UNIQUE(program_id, contact_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_program_participants_program ON program_participants(program_id)`,
		`CREATE INDEX IF NOT EXISTS idx_program_participants_contact ON program_participants(contact_id)`,

		// Program Sessions (Classes)
		`CREATE TABLE IF NOT EXISTS program_sessions (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			program_id UUID NOT NULL REFERENCES programs(id) ON DELETE CASCADE,
			date DATE NOT NULL,
			title VARCHAR(255),
			topic VARCHAR(255),
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_program_sessions_program ON program_sessions(program_id)`,
		`CREATE INDEX IF NOT EXISTS idx_program_sessions_date ON program_sessions(date)`,

		// Program Attendance
		`CREATE TABLE IF NOT EXISTS program_attendance (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			session_id UUID NOT NULL REFERENCES program_sessions(id) ON DELETE CASCADE,
			participant_id UUID NOT NULL REFERENCES program_participants(id) ON DELETE CASCADE,
			status VARCHAR(50) NOT NULL, -- present, absent, late, excused
			notes TEXT,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW(),
			UNIQUE(session_id, participant_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_program_attendance_session ON program_attendance(session_id)`,
		`CREATE INDEX IF NOT EXISTS idx_program_attendance_participant ON program_attendance(participant_id)`,
		// Seed existing user-account relationships into junction table
		`INSERT INTO user_accounts (user_id, account_id, role, is_default)
		 SELECT id, account_id, role, TRUE FROM users
		 WHERE NOT EXISTS (
		 	SELECT 1 FROM user_accounts existing WHERE existing.user_id = users.id
		 )
		 ON CONFLICT (user_id, account_id) DO NOTHING`,
		// Normalize user-account assignments so every user has one default and
		// the legacy users.account_id mirrors that default assignment.
		`INSERT INTO user_accounts (user_id, account_id, role, is_default)
		 SELECT id, account_id, COALESCE(NULLIF(role, ''), 'agent'), TRUE
		 FROM users
		 WHERE account_id IS NOT NULL
		   AND NOT EXISTS (
		   	SELECT 1 FROM user_accounts existing WHERE existing.user_id = users.id
		   )
		 ON CONFLICT (user_id, account_id) DO NOTHING`,
		`WITH ranked AS (
			SELECT ua.id,
			       ROW_NUMBER() OVER (
			         PARTITION BY ua.user_id
			         ORDER BY ua.is_default DESC, (ua.account_id = u.account_id) DESC, ua.created_at ASC, ua.id ASC
			       ) AS rn
			FROM user_accounts ua
			JOIN users u ON u.id = ua.user_id
		)
		UPDATE user_accounts ua
		SET is_default = (ranked.rn = 1)
		FROM ranked
		WHERE ua.id = ranked.id`,
		`WITH chosen AS (
			SELECT DISTINCT ON (ua.user_id)
			       ua.user_id,
			       ua.account_id,
			       COALESCE(NULLIF(ua.role, ''), 'agent') AS role
			FROM user_accounts ua
			WHERE ua.is_default = TRUE
			ORDER BY ua.user_id, ua.created_at ASC, ua.id ASC
		)
		UPDATE users u
		SET account_id = chosen.account_id,
		    role = chosen.role,
		    is_admin = CASE
		      WHEN u.is_super_admin THEN TRUE
		      ELSE chosen.role IN ('admin', 'super_admin')
		    END,
		    is_super_admin = CASE
		      WHEN chosen.role = 'super_admin' THEN TRUE
		      ELSE u.is_super_admin
		    END,
		    updated_at = NOW()
		FROM chosen
		WHERE u.id = chosen.user_id`,

		// Allow saving attendance notes without a status
		`ALTER TABLE program_attendance ALTER COLUMN status DROP NOT NULL`,

		// Campaign recipient timing tracking
		`ALTER TABLE campaign_recipients ADD COLUMN IF NOT EXISTS wait_time_ms INT`,

		// Message reactions table
		`CREATE TABLE IF NOT EXISTS message_reactions (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			chat_id UUID NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
			target_message_id VARCHAR(255) NOT NULL,
			sender_jid VARCHAR(255) NOT NULL,
			sender_name VARCHAR(255),
			emoji VARCHAR(50) NOT NULL,
			is_from_me BOOLEAN DEFAULT FALSE,
			timestamp TIMESTAMPTZ NOT NULL,
			created_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_message_reactions_chat ON message_reactions(chat_id)`,
		`CREATE INDEX IF NOT EXISTS idx_message_reactions_target ON message_reactions(target_message_id)`,
		`CREATE INDEX IF NOT EXISTS idx_message_reactions_filter ON message_reactions(account_id, chat_id, is_from_me, timestamp DESC)`,
		// WhatsApp AD-JIDs identify a linked device, not a different reaction actor.
		// Under one table lock, group only exact numeric AD-JID/canonical equivalents
		// within the same account/chat/message, keep the newest row deterministically,
		// normalize survivors, and replace the legacy unscoped uniqueness.
		`DO $reaction_sender_migration$
		BEGIN
			IF to_regclass('uq_message_reactions_account_chat_target_sender') IS NULL
			   OR to_regclass('message_reactions_chat_id_target_message_id_sender_jid_key') IS NOT NULL
			   OR NOT EXISTS (
					SELECT 1
					FROM pg_constraint
					WHERE conname = 'message_reactions_sender_jid_canonical_check'
					  AND conrelid = 'message_reactions'::regclass
			   ) THEN
				LOCK TABLE message_reactions IN SHARE ROW EXCLUSIVE MODE;

				WITH candidate_keys AS (
				SELECT DISTINCT
					account_id,
					chat_id,
					target_message_id,
					regexp_replace(sender_jid, '^([0-9]+)(\.[0-9]+)?:[0-9]+@(s\.whatsapp\.net)$', '\1@\3') AS canonical_sender_jid
				FROM message_reactions
				WHERE sender_jid ~ '^([0-9]+)(\.[0-9]+)?:[0-9]+@s\.whatsapp\.net$'
				), ranked AS (
				SELECT
					mr.id,
					ROW_NUMBER() OVER (
						PARTITION BY
							mr.account_id,
							mr.chat_id,
							mr.target_message_id,
							regexp_replace(mr.sender_jid, '^([0-9]+)(\.[0-9]+)?:[0-9]+@(s\.whatsapp\.net)$', '\1@\3')
						ORDER BY mr.timestamp DESC, mr.created_at DESC, mr.id DESC
					) AS row_number
				FROM message_reactions mr
				JOIN candidate_keys ck
				  ON ck.account_id = mr.account_id
				 AND ck.chat_id = mr.chat_id
				 AND ck.target_message_id = mr.target_message_id
				 AND ck.canonical_sender_jid = regexp_replace(mr.sender_jid, '^([0-9]+)(\.[0-9]+)?:[0-9]+@(s\.whatsapp\.net)$', '\1@\3')
				)
				DELETE FROM message_reactions mr
				USING ranked
				WHERE mr.id = ranked.id
				  AND ranked.row_number > 1;

				UPDATE message_reactions
				SET sender_jid = regexp_replace(sender_jid, '^([0-9]+)(\.[0-9]+)?:[0-9]+@(s\.whatsapp\.net)$', '\1@\3')
				WHERE sender_jid ~ '^([0-9]+)(\.[0-9]+)?:[0-9]+@s\.whatsapp\.net$';

				IF NOT EXISTS (
				SELECT 1
				FROM pg_constraint
				WHERE conname = 'message_reactions_sender_jid_canonical_check'
				  AND conrelid = 'message_reactions'::regclass
				) THEN
					ALTER TABLE message_reactions
						ADD CONSTRAINT message_reactions_sender_jid_canonical_check
						CHECK (sender_jid !~ '^([0-9]+)(\.[0-9]+)?:[0-9]+@s\.whatsapp\.net$');
				END IF;

				ALTER TABLE message_reactions
					DROP CONSTRAINT IF EXISTS message_reactions_chat_id_target_message_id_sender_jid_key;
				DROP INDEX IF EXISTS message_reactions_chat_id_target_message_id_sender_jid_key;
				CREATE UNIQUE INDEX IF NOT EXISTS uq_message_reactions_account_chat_target_sender
					ON message_reactions(account_id, chat_id, target_message_id, sender_jid);
			END IF;
		END
		$reaction_sender_migration$`,

		// Poll options table
		`CREATE TABLE IF NOT EXISTS poll_options (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			message_id UUID NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
			name VARCHAR(255) NOT NULL,
			vote_count INT DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS idx_poll_options_message ON poll_options(message_id)`,

		// Poll votes table
		`CREATE TABLE IF NOT EXISTS poll_votes (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			message_id UUID NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
			voter_jid VARCHAR(255) NOT NULL,
			selected_names TEXT[] NOT NULL DEFAULT '{}',
			timestamp TIMESTAMPTZ NOT NULL,
			UNIQUE(message_id, voter_jid)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_poll_votes_message ON poll_votes(message_id)`,

		// Poll metadata on messages
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS poll_question TEXT`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS poll_max_selections INT DEFAULT 1`,

		// Campaign recipient metadata for custom variables
		`ALTER TABLE campaign_recipients ADD COLUMN IF NOT EXISTS metadata JSONB DEFAULT '{}'`,

		// Lead contact fields sync
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS last_name VARCHAR(255)`,
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS short_name VARCHAR(100)`,
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS company VARCHAR(255)`,
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS age INTEGER`,

		// Campaign attachments (multi-file support)
		`CREATE TABLE IF NOT EXISTS campaign_attachments (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			campaign_id UUID NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
			media_url TEXT NOT NULL,
			media_type VARCHAR(50) NOT NULL,
			caption TEXT DEFAULT '',
			file_name VARCHAR(255) DEFAULT '',
			file_size BIGINT DEFAULT 0,
			position INT NOT NULL DEFAULT 0,
			created_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_campaign_attachments_campaign ON campaign_attachments(campaign_id)`,

		// Quick replies (canned responses)
		`CREATE TABLE IF NOT EXISTS quick_replies (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			shortcut VARCHAR(100) NOT NULL,
			title VARCHAR(255) NOT NULL,
			body TEXT NOT NULL,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_quick_replies_account ON quick_replies(account_id)`,

		// Quick replies media support
		`ALTER TABLE quick_replies ADD COLUMN IF NOT EXISTS media_url TEXT DEFAULT ''`,
		`ALTER TABLE quick_replies ADD COLUMN IF NOT EXISTS media_type VARCHAR(50) DEFAULT ''`,
		`ALTER TABLE quick_replies ADD COLUMN IF NOT EXISTS media_filename VARCHAR(255) DEFAULT ''`,

		// Quick reply attachments (multi-attachment support)
		`CREATE TABLE IF NOT EXISTS quick_reply_attachments (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			quick_reply_id UUID NOT NULL REFERENCES quick_replies(id) ON DELETE CASCADE,
			media_url TEXT NOT NULL,
			media_type VARCHAR(50) NOT NULL DEFAULT 'document',
			media_filename VARCHAR(255) NOT NULL DEFAULT '',
			caption TEXT NOT NULL DEFAULT '',
			position INTEGER NOT NULL DEFAULT 0,
			CONSTRAINT quick_reply_attachments_max_5 CHECK (position >= 0 AND position < 5)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_quick_reply_attachments_qr ON quick_reply_attachments(quick_reply_id)`,
		`ALTER TABLE quick_reply_attachments ADD COLUMN IF NOT EXISTS account_id UUID`,
		`ALTER TABLE quick_reply_attachments ADD COLUMN IF NOT EXISTS media_asset_id UUID`,
		`UPDATE quick_reply_attachments attachment
		 SET account_id = reply.account_id
		 FROM quick_replies reply
		 WHERE attachment.quick_reply_id = reply.id
		   AND attachment.account_id IS NULL`,
		`WITH migrated AS (
			INSERT INTO quick_reply_attachments (
			id, quick_reply_id, account_id, media_url, media_type, media_filename, caption, position
			)
			SELECT gen_random_uuid(), reply.id, reply.account_id, reply.media_url,
			COALESCE(NULLIF(reply.media_type, ''), 'document'), COALESCE(reply.media_filename, ''),
			CASE WHEN COALESCE(reply.body, '') <> '' THEN reply.body ELSE '' END,
			COALESCE((SELECT MAX(existing.position) + 1 FROM quick_reply_attachments existing WHERE existing.quick_reply_id = reply.id), 0)
			FROM quick_replies reply
			WHERE COALESCE(reply.media_url, '') <> ''
			  AND (SELECT COUNT(*) FROM quick_reply_attachments existing WHERE existing.quick_reply_id = reply.id) = 0
			RETURNING quick_reply_id
		)
		UPDATE quick_replies reply
		SET body = ''
		WHERE reply.id IN (SELECT quick_reply_id FROM migrated)`,
		`ALTER TABLE quick_reply_attachments ALTER COLUMN account_id SET NOT NULL`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_quick_replies_account_shortcut_ci
		 ON quick_replies(account_id, LOWER(BTRIM(shortcut)))`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_quick_replies_id_account ON quick_replies(id, account_id)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_quick_reply_attachments_position
		 ON quick_reply_attachments(quick_reply_id, position)`,
		`CREATE INDEX IF NOT EXISTS idx_quick_reply_attachments_account_asset
		 ON quick_reply_attachments(account_id, media_asset_id) WHERE media_asset_id IS NOT NULL`,
		`DO $$
		BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'quick_reply_attachments_reply_account_fkey') THEN
				ALTER TABLE quick_reply_attachments
				ADD CONSTRAINT quick_reply_attachments_reply_account_fkey
				FOREIGN KEY (quick_reply_id, account_id)
				REFERENCES quick_replies(id, account_id) ON DELETE CASCADE;
			END IF;
		END $$`,

		// Lead pipeline linkage
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS pipeline_id UUID REFERENCES pipelines(id) ON DELETE SET NULL`,
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS stage_id UUID REFERENCES pipeline_stages(id) ON DELETE SET NULL`,
		`CREATE INDEX IF NOT EXISTS idx_leads_pipeline ON leads(pipeline_id)`,
		`CREATE INDEX IF NOT EXISTS idx_leads_stage ON leads(stage_id)`,

		// Kommo CRM integration
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS kommo_id BIGINT`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS kommo_id BIGINT`,
		`ALTER TABLE pipelines ADD COLUMN IF NOT EXISTS kommo_id BIGINT`,
		`ALTER TABLE pipeline_stages ADD COLUMN IF NOT EXISTS kommo_id BIGINT`,
		`ALTER TABLE tags ADD COLUMN IF NOT EXISTS kommo_id BIGINT`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_leads_kommo_id ON leads(account_id, kommo_id) WHERE kommo_id IS NOT NULL`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_contacts_kommo_id ON contacts(account_id, kommo_id) WHERE kommo_id IS NOT NULL`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_pipelines_kommo_id ON pipelines(account_id, kommo_id) WHERE kommo_id IS NOT NULL`,
		`DROP INDEX IF EXISTS idx_pipeline_stages_kommo_id`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_pipeline_stages_pipeline_kommo_id ON pipeline_stages(pipeline_id, kommo_id) WHERE kommo_id IS NOT NULL`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_tags_kommo_id ON tags(account_id, kommo_id) WHERE kommo_id IS NOT NULL`,

		// Kommo connected pipelines (real-time sync tracking)
		`CREATE TABLE IF NOT EXISTS kommo_connected_pipelines (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			kommo_pipeline_id BIGINT NOT NULL,
			pipeline_id UUID REFERENCES pipelines(id) ON DELETE SET NULL,
			enabled BOOLEAN DEFAULT TRUE,
			last_synced_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			UNIQUE(account_id, kommo_pipeline_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_kommo_connected_pipelines_account ON kommo_connected_pipelines(account_id)`,

		// Integration framework: global, multi-account and per-account instances.
		`CREATE TABLE IF NOT EXISTS integration_instances (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			provider VARCHAR(50) NOT NULL,
			scope VARCHAR(50) NOT NULL DEFAULT 'account',
			name VARCHAR(255) NOT NULL,
			status VARCHAR(50) NOT NULL DEFAULT 'active',
			is_active BOOLEAN NOT NULL DEFAULT TRUE,
			subdomain VARCHAR(255) NOT NULL DEFAULT '',
			client_id TEXT NOT NULL DEFAULT '',
			client_secret TEXT NOT NULL DEFAULT '',
			access_token TEXT NOT NULL DEFAULT '',
			refresh_token TEXT NOT NULL DEFAULT '',
			redirect_uri TEXT NOT NULL DEFAULT '',
			webhook_secret TEXT NOT NULL DEFAULT '',
			config JSONB NOT NULL DEFAULT '{}'::jsonb,
			last_sync_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(provider, name)
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_integration_instances_provider_name ON integration_instances(provider, name)`,
		`CREATE INDEX IF NOT EXISTS idx_integration_instances_provider_active ON integration_instances(provider, is_active)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_integration_instances_webhook_secret ON integration_instances(provider, webhook_secret) WHERE webhook_secret <> ''`,
		`CREATE TABLE IF NOT EXISTS integration_instance_accounts (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			integration_instance_id UUID NOT NULL REFERENCES integration_instances(id) ON DELETE CASCADE,
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			enabled BOOLEAN NOT NULL DEFAULT TRUE,
			last_synced_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(integration_instance_id, account_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_integration_instance_accounts_account ON integration_instance_accounts(account_id, enabled)`,
		`CREATE INDEX IF NOT EXISTS idx_integration_instance_accounts_instance ON integration_instance_accounts(integration_instance_id, enabled)`,
		`ALTER TABLE kommo_connected_pipelines ADD COLUMN IF NOT EXISTS integration_instance_id UUID REFERENCES integration_instances(id) ON DELETE SET NULL`,
		`CREATE INDEX IF NOT EXISTS idx_kommo_connected_pipelines_instance ON kommo_connected_pipelines(integration_instance_id) WHERE integration_instance_id IS NOT NULL`,
		`ALTER TABLE kommo_connected_pipelines DROP CONSTRAINT IF EXISTS kommo_connected_pipelines_account_id_kommo_pipeline_id_key`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_kommo_connected_pipelines_instance_account_pipeline ON kommo_connected_pipelines(COALESCE(integration_instance_id, '00000000-0000-0000-0000-000000000000'::uuid), account_id, kommo_pipeline_id)`,

		// Anti-loop: track last push timestamp to detect echoes from Kommo poller
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS kommo_last_pushed_at BIGINT DEFAULT 0`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS kommo_last_pushed_at BIGINT DEFAULT 0`,

		// Kommo call slot tracking on interactions (for dedup during sync)
		`ALTER TABLE interactions ADD COLUMN IF NOT EXISTS kommo_call_slot INT`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_interactions_kommo_call_slot ON interactions(lead_id, kommo_call_slot) WHERE kommo_call_slot IS NOT NULL`,

		// Account settings: default incoming stage for new leads
		`ALTER TABLE accounts ADD COLUMN IF NOT EXISTS default_incoming_stage_id UUID REFERENCES pipeline_stages(id) ON DELETE SET NULL`,

		// Performance indexes for chat listing
		`CREATE INDEX IF NOT EXISTS idx_chats_account_lastmsg ON chats(account_id, last_message_at DESC NULLS LAST) WHERE jid NOT LIKE '%@g.us' AND jid NOT LIKE '%@newsletter' AND jid NOT LIKE '%@broadcast' AND jid NOT LIKE '%@lid'`,
		`CREATE INDEX IF NOT EXISTS idx_chats_account_lastmsg_direct ON chats(account_id, last_message_at DESC NULLS LAST) WHERE jid NOT LIKE '%@g.us' AND jid NOT LIKE '%@newsletter' AND jid NOT LIKE '%@broadcast'`,
		`CREATE INDEX IF NOT EXISTS idx_chats_device_id ON chats(device_id)`,
		`CREATE INDEX IF NOT EXISTS idx_chats_account_contact ON chats(account_id, contact_id) WHERE contact_id IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_messages_chat_timestamp ON messages(chat_id, timestamp DESC, id DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_contacts_jid ON contacts(jid)`,
		`CREATE INDEX IF NOT EXISTS idx_leads_jid ON leads(account_id, jid)`,

		// Composite index for leads ordered listing (covers GetByAccountID ORDER BY)
		`CREATE INDEX IF NOT EXISTS idx_leads_account_created ON leads(account_id, created_at DESC)`,
		// Composite index for stage-based pagination (infinite scroll per column)
		`CREATE INDEX IF NOT EXISTS idx_leads_stage_created ON leads(stage_id, created_at DESC)`,
		// Composite index for pipeline + account filtering
		`CREATE INDEX IF NOT EXISTS idx_leads_pipeline_account ON leads(account_id, pipeline_id)`,
		`CREATE INDEX IF NOT EXISTS idx_campaign_recipients_contact ON campaign_recipients(contact_id) WHERE contact_id IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_interactions_account_lead_created ON interactions(account_id, lead_id, created_at DESC) WHERE lead_id IS NOT NULL`,

		// participant_tags is legacy history only. contact_tags is the sole source
		// of truth; never copy current contact tags back into historical snapshots.

		// Program schedule fields
		`ALTER TABLE programs ADD COLUMN IF NOT EXISTS schedule_start_date TIMESTAMPTZ`,
		`ALTER TABLE programs ADD COLUMN IF NOT EXISTS schedule_end_date TIMESTAMPTZ`,
		`ALTER TABLE programs ADD COLUMN IF NOT EXISTS schedule_days INT[] DEFAULT '{}'`,
		`ALTER TABLE programs ADD COLUMN IF NOT EXISTS schedule_start_time VARCHAR(10)`,
		`ALTER TABLE programs ADD COLUMN IF NOT EXISTS schedule_end_time VARCHAR(10)`,

		// Program session time/location fields
		`ALTER TABLE program_sessions ADD COLUMN IF NOT EXISTS start_time VARCHAR(10)`,
		`ALTER TABLE program_sessions ADD COLUMN IF NOT EXISTS end_time VARCHAR(10)`,
		`ALTER TABLE program_sessions ADD COLUMN IF NOT EXISTS location TEXT`,

		// Program participants: track which lead was used to add the participant
		`ALTER TABLE program_participants ADD COLUMN IF NOT EXISTS lead_id UUID REFERENCES leads(id) ON DELETE SET NULL`,
		`CREATE INDEX IF NOT EXISTS idx_program_participants_lead ON program_participants(lead_id) WHERE lead_id IS NOT NULL`,

		// RBAC: Custom roles with granular module permissions
		`CREATE TABLE IF NOT EXISTS roles (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			name VARCHAR(255) UNIQUE NOT NULL,
			description TEXT DEFAULT '',
			is_system BOOLEAN DEFAULT FALSE,
			permissions TEXT[] DEFAULT '{}',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,

		// Link user_accounts to a role
		`ALTER TABLE user_accounts ADD COLUMN IF NOT EXISTS role_id UUID REFERENCES roles(id) ON DELETE SET NULL`,

		// Seed system roles (idempotent)
		`INSERT INTO roles (name, description, is_system, permissions) VALUES
			('Administrador', 'Acceso total a todos los módulos', TRUE, ARRAY['chats','contacts','programs','devices','leads','events','broadcasts','tags','settings','integrations'])
		 ON CONFLICT (name) DO NOTHING`,
		// Ensure existing 'Administrador' role gets the new 'integrations' permission
		`UPDATE roles SET permissions = array_append(permissions, 'integrations') WHERE name = 'Administrador' AND NOT ('integrations' = ANY(permissions))`,
		`UPDATE roles SET permissions = array_append(permissions, 'reports') WHERE name = 'Administrador' AND NOT ('reports' = ANY(permissions))`,
		`INSERT INTO roles (name, description, is_system, permissions) VALUES
			('Supervisor', 'Acceso a chats, leads, contactos y eventos', TRUE, ARRAY['chats','contacts','leads','events','tags'])
		 ON CONFLICT (name) DO NOTHING`,
		`INSERT INTO roles (name, description, is_system, permissions) VALUES
			('Agente Básico', 'Acceso solo a chats y contactos', TRUE, ARRAY['chats','contacts','tags'])
		 ON CONFLICT (name) DO NOTHING`,
		// Backfill newly split module permissions only for the platform admin.
		// Custom roles must preserve the exact permissions saved by admins.
		`UPDATE roles SET permissions = array_append(permissions, 'automations') WHERE name = 'Administrador' AND NOT ('automations' = ANY(permissions))`,
		`UPDATE roles SET permissions = array_append(permissions, 'bots') WHERE name = 'Administrador' AND NOT ('bots' = ANY(permissions))`,
		`CREATE TABLE IF NOT EXISTS migration_flags (
			key TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`DO $$
		BEGIN
			IF NOT EXISTS (SELECT 1 FROM migration_flags WHERE key = 'quick_reply_manage_permission_20260905') THEN
				UPDATE roles
				SET permissions = array_append(permissions, 'quick_replies_manage')
				WHERE 'chats' = ANY(permissions)
				  AND NOT ('quick_replies_manage' = ANY(permissions));

				INSERT INTO migration_flags (key)
				VALUES ('quick_reply_manage_permission_20260905')
				ON CONFLICT (key) DO NOTHING;
			END IF;
		END $$`,
		// One-time repair for roles affected by the previous Leads backfill.
		// After this marker is set, admins can grant these permissions normally.
		`DO $$
		BEGIN
			IF NOT EXISTS (SELECT 1 FROM migration_flags WHERE key = 'repair_role_permissions_leads_backfill_20260510') THEN
				UPDATE roles
				SET permissions = array_remove(array_remove(permissions, 'automations'), 'bots')
				WHERE name <> 'Administrador'
				  AND 'leads' = ANY(permissions)
				  AND ('automations' = ANY(permissions) OR 'bots' = ANY(permissions));

				INSERT INTO migration_flags (key)
				VALUES ('repair_role_permissions_leads_backfill_20260510')
				ON CONFLICT (key) DO NOTHING;
			END IF;
		END $$`,

		// Event folders – Windows Explorer style folder organisation
		`CREATE TABLE IF NOT EXISTS event_folders (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			parent_id UUID REFERENCES event_folders(id) ON DELETE CASCADE,
			name VARCHAR(255) NOT NULL,
			color VARCHAR(20) DEFAULT '#3b82f6',
			icon VARCHAR(50) DEFAULT '📁',
			position INT DEFAULT 0,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`ALTER TABLE events ADD COLUMN IF NOT EXISTS folder_id UUID REFERENCES event_folders(id) ON DELETE SET NULL`,

		// WhatsApp extended message fields
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS is_revoked BOOLEAN DEFAULT FALSE`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS is_view_once BOOLEAN DEFAULT FALSE`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS media_deleted BOOLEAN DEFAULT FALSE`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS media_deleted_at TIMESTAMPTZ`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS latitude DOUBLE PRECISION`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS longitude DOUBLE PRECISION`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS contact_name VARCHAR(255)`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS contact_phone VARCHAR(100)`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS contact_vcard TEXT`,

		// Message editing support
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS is_edited BOOLEAN DEFAULT FALSE`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS delivered_at TIMESTAMPTZ`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS read_at TIMESTAMPTZ`,

		// DNI and BirthDate on leads (mirrors contacts)
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS dni VARCHAR(50)`,
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS birth_date TIMESTAMPTZ`,

		// Event pipelines (dynamic stages for events, replacing hardcoded statuses)
		`CREATE TABLE IF NOT EXISTS event_pipelines (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			name VARCHAR(255) NOT NULL,
			description TEXT,
			is_default BOOLEAN DEFAULT FALSE,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_event_pipelines_account ON event_pipelines(account_id)`,

		// Event pipeline stages
		`CREATE TABLE IF NOT EXISTS event_pipeline_stages (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			pipeline_id UUID NOT NULL REFERENCES event_pipelines(id) ON DELETE CASCADE,
			name VARCHAR(255) NOT NULL,
			color VARCHAR(50) DEFAULT '#6366f1',
			position INT DEFAULT 0,
			created_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_event_pipeline_stages_pipeline ON event_pipeline_stages(pipeline_id)`,

		// Link events to event pipelines
		`ALTER TABLE events ADD COLUMN IF NOT EXISTS pipeline_id UUID REFERENCES event_pipelines(id) ON DELETE SET NULL`,

		// Link event participants to pipeline stages and leads
		`ALTER TABLE event_participants ADD COLUMN IF NOT EXISTS stage_id UUID REFERENCES event_pipeline_stages(id) ON DELETE SET NULL`,
		`ALTER TABLE event_participants ADD COLUMN IF NOT EXISTS lead_id UUID REFERENCES leads(id) ON DELETE SET NULL`,
		`CREATE INDEX IF NOT EXISTS idx_event_participants_stage ON event_participants(stage_id)`,
		`CREATE INDEX IF NOT EXISTS idx_event_participants_lead ON event_participants(lead_id)`,

		// Option 3: allow multiple leads per phone (JID) per account.
		// Each Kommo lead is unique by kommo_id (partial unique index already exists).
		// The (account_id, jid) unique constraint is dropped so leads sharing a phone
		// (e.g. archived + active) can both sync correctly.
		`ALTER TABLE leads DROP CONSTRAINT IF EXISTS leads_account_id_jid_key`,

		// Event tag auto-sync: junction table linking events to tags
		`CREATE TABLE IF NOT EXISTS event_tags (
			event_id UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
			tag_id UUID NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			PRIMARY KEY (event_id, tag_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_event_tags_tag_id ON event_tags(tag_id)`,
		`CREATE INDEX IF NOT EXISTS idx_event_tags_event_id ON event_tags(event_id)`,

		// Mark participants created by tag auto-sync (manual participants won't be auto-removed)
		`ALTER TABLE event_participants ADD COLUMN IF NOT EXISTS auto_tag_sync BOOLEAN DEFAULT FALSE`,
		// Index for fast lookup of auto-synced participants by lead_id
		`CREATE INDEX IF NOT EXISTS idx_event_participants_auto_sync ON event_participants(event_id, lead_id) WHERE auto_tag_sync = TRUE`,

		// Formula mode for event tag matching (AND = all tags required, OR = any tag matches)
		`ALTER TABLE events ADD COLUMN IF NOT EXISTS tag_formula_mode TEXT NOT NULL DEFAULT 'OR'`,

		// Negate flag for event_tags (TRUE = exclude leads with this tag)
		`ALTER TABLE event_tags ADD COLUMN IF NOT EXISTS negate BOOLEAN NOT NULL DEFAULT FALSE`,

		// Advanced formula: text-based boolean expression and type selector
		`ALTER TABLE events ADD COLUMN IF NOT EXISTS tag_formula TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE events ADD COLUMN IF NOT EXISTS tag_formula_type TEXT NOT NULL DEFAULT 'simple'`,

		// Campaign tracking: who created / who started
		`ALTER TABLE campaigns ADD COLUMN IF NOT EXISTS created_by UUID REFERENCES users(id)`,
		`ALTER TABLE campaigns ADD COLUMN IF NOT EXISTS started_by UUID REFERENCES users(id)`,

		// ── Event Logbooks (Bitácora) ──────────────────────────────────
		`CREATE TABLE IF NOT EXISTS event_logbooks (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			event_id UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			date DATE NOT NULL,
			title VARCHAR(255) NOT NULL DEFAULT '',
			status VARCHAR(50) NOT NULL DEFAULT 'pending',
			general_notes TEXT NOT NULL DEFAULT '',
			stage_snapshot JSONB DEFAULT '{}',
			total_participants INT NOT NULL DEFAULT 0,
			captured_at TIMESTAMPTZ,
			created_by UUID REFERENCES users(id) ON DELETE SET NULL,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW(),
			UNIQUE(event_id, date)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_event_logbooks_event ON event_logbooks(event_id)`,
		`CREATE INDEX IF NOT EXISTS idx_event_logbooks_account ON event_logbooks(account_id)`,

		// Event Logbook Entries (per-participant snapshot)
		`CREATE TABLE IF NOT EXISTS event_logbook_entries (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			logbook_id UUID NOT NULL REFERENCES event_logbooks(id) ON DELETE CASCADE,
			participant_id UUID NOT NULL REFERENCES event_participants(id) ON DELETE CASCADE,
			stage_id UUID REFERENCES event_pipeline_stages(id) ON DELETE SET NULL,
			stage_name VARCHAR(255) NOT NULL DEFAULT '',
			stage_color VARCHAR(50) NOT NULL DEFAULT '',
			notes TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			UNIQUE(logbook_id, participant_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_event_logbook_entries_logbook ON event_logbook_entries(logbook_id)`,
		`CREATE INDEX IF NOT EXISTS idx_event_logbook_entries_participant ON event_logbook_entries(participant_id)`,

		// Eros AI conversation persistence
		`ALTER TABLE users ADD COLUMN IF NOT EXISTS eros_enabled BOOLEAN NOT NULL DEFAULT FALSE`,
		`CREATE TABLE IF NOT EXISTS eros_conversations (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			title TEXT NOT NULL DEFAULT '',
			provider TEXT NOT NULL DEFAULT 'codex_bridge',
			codex_thread_id TEXT NOT NULL DEFAULT '',
			last_status TEXT NOT NULL DEFAULT '',
			last_error TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`ALTER TABLE eros_conversations ADD COLUMN IF NOT EXISTS provider TEXT NOT NULL DEFAULT 'codex_bridge'`,
		`ALTER TABLE eros_conversations ADD COLUMN IF NOT EXISTS codex_thread_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE eros_conversations ADD COLUMN IF NOT EXISTS last_status TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE eros_conversations ADD COLUMN IF NOT EXISTS last_error TEXT NOT NULL DEFAULT ''`,
		`CREATE INDEX IF NOT EXISTS idx_eros_conversations_user ON eros_conversations (user_id, updated_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_eros_conversations_codex_thread ON eros_conversations (codex_thread_id) WHERE codex_thread_id <> ''`,
		`CREATE TABLE IF NOT EXISTS eros_runs (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			conversation_id UUID NOT NULL REFERENCES eros_conversations(id) ON DELETE CASCADE,
			kind TEXT NOT NULL CHECK (kind IN ('chat','quick_task')),
			task_key TEXT NOT NULL DEFAULT '',
			parameters JSONB NOT NULL DEFAULT '{}'::jsonb,
			permissions TEXT[] NOT NULL DEFAULT ARRAY[]::TEXT[],
			status TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','starting','running','completed','failed','cancelled')),
			phase TEXT NOT NULL DEFAULT 'queued',
			idempotency_key TEXT NOT NULL,
			codex_thread_id TEXT NOT NULL DEFAULT '',
			codex_turn_id TEXT NOT NULL DEFAULT '',
			attempt_count INT NOT NULL DEFAULT 0,
			max_attempts INT NOT NULL DEFAULT 2,
			next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			locked_at TIMESTAMPTZ,
			heartbeat_at TIMESTAMPTZ,
			cancel_requested BOOLEAN NOT NULL DEFAULT FALSE,
			error_code TEXT NOT NULL DEFAULT '',
			safe_error TEXT NOT NULL DEFAULT '',
			result JSONB NOT NULL DEFAULT '{}'::jsonb,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			started_at TIMESTAMPTZ,
			completed_at TIMESTAMPTZ,
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(account_id, user_id, idempotency_key)
		)`,
		`ALTER TABLE eros_runs ADD COLUMN IF NOT EXISTS parent_run_id UUID REFERENCES eros_runs(id) ON DELETE SET NULL`,
		`DO $$ BEGIN
			ALTER TABLE eros_runs DROP CONSTRAINT IF EXISTS eros_runs_status_check;
			ALTER TABLE eros_runs ADD CONSTRAINT eros_runs_status_check CHECK (status IN ('queued','starting','running','waiting_for_input','completed','failed','cancelled'));
		EXCEPTION WHEN duplicate_object THEN NULL; END $$`,
		`CREATE INDEX IF NOT EXISTS idx_eros_runs_queue ON eros_runs (status, next_attempt_at, created_at) WHERE status = 'queued'`,
		`CREATE INDEX IF NOT EXISTS idx_eros_runs_user_created ON eros_runs (account_id, user_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_eros_runs_conversation ON eros_runs (conversation_id, created_at DESC)`,
		`DO $$ BEGIN
			IF EXISTS (SELECT 1 FROM pg_indexes WHERE schemaname=current_schema() AND indexname='uq_eros_runs_active_conversation' AND indexdef NOT ILIKE '%waiting_for_input%') THEN
				DROP INDEX uq_eros_runs_active_conversation;
			END IF;
		END $$`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_eros_runs_active_conversation ON eros_runs (conversation_id) WHERE status IN ('queued','starting','running','waiting_for_input')`,
		`CREATE INDEX IF NOT EXISTS idx_eros_runs_parent ON eros_runs (parent_run_id) WHERE parent_run_id IS NOT NULL`,
		`CREATE TABLE IF NOT EXISTS eros_result_sets (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			conversation_id UUID NOT NULL REFERENCES eros_conversations(id) ON DELETE CASCADE,
			run_id UUID NOT NULL REFERENCES eros_runs(id) ON DELETE CASCADE,
			entity_type TEXT NOT NULL,
			source_tool TEXT NOT NULL DEFAULT '',
			fields TEXT[] NOT NULL DEFAULT ARRAY[]::TEXT[],
			filters JSONB NOT NULL DEFAULT '{}'::jsonb,
			returned_count INT NOT NULL DEFAULT 0,
			has_more BOOLEAN NOT NULL DEFAULT FALSE,
			next_cursor TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_eros_result_sets_context ON eros_result_sets (account_id,user_id,conversation_id,created_at DESC)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_eros_result_sets_run_tool ON eros_result_sets (run_id,source_tool)`,
		`CREATE TABLE IF NOT EXISTS eros_result_set_items (
			result_set_id UUID NOT NULL REFERENCES eros_result_sets(id) ON DELETE CASCADE,
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			entity_id UUID NOT NULL,
			position INT NOT NULL,
			PRIMARY KEY (result_set_id,entity_id),
			UNIQUE (result_set_id,position)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_eros_result_set_items_account_entity ON eros_result_set_items (account_id,entity_id)`,
		`CREATE TABLE IF NOT EXISTS eros_context_grants (
			id UUID PRIMARY KEY,
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			expires_at TIMESTAMPTZ NOT NULL,
			revoked_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_eros_context_grants_expiry ON eros_context_grants (expires_at) WHERE revoked_at IS NULL`,
		`CREATE TABLE IF NOT EXISTS eros_messages (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			conversation_id UUID NOT NULL REFERENCES eros_conversations(id) ON DELETE CASCADE,
			role TEXT NOT NULL CHECK (role IN ('user', 'assistant')),
			content TEXT NOT NULL DEFAULT '',
			codex_model TEXT NOT NULL DEFAULT '',
			reasoning_effort TEXT NOT NULL DEFAULT '',
			duration_ms INTEGER NOT NULL DEFAULT 0,
			metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
			tool_calls JSONB NOT NULL DEFAULT '[]'::jsonb,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`ALTER TABLE eros_messages ADD COLUMN IF NOT EXISTS codex_model TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE eros_messages ADD COLUMN IF NOT EXISTS reasoning_effort TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE eros_messages ADD COLUMN IF NOT EXISTS duration_ms INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE eros_messages ADD COLUMN IF NOT EXISTS metadata JSONB NOT NULL DEFAULT '{}'::jsonb`,
		`ALTER TABLE eros_messages ADD COLUMN IF NOT EXISTS tool_calls JSONB NOT NULL DEFAULT '[]'::jsonb`,
		`ALTER TABLE eros_messages ADD COLUMN IF NOT EXISTS run_id UUID REFERENCES eros_runs(id) ON DELETE SET NULL`,
		`CREATE INDEX IF NOT EXISTS idx_eros_messages_conv ON eros_messages (conversation_id, created_at ASC)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_eros_messages_run_role ON eros_messages (run_id, role) WHERE run_id IS NOT NULL`,
		`CREATE TABLE IF NOT EXISTS eros_files (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			conversation_id UUID NOT NULL REFERENCES eros_conversations(id) ON DELETE CASCADE,
			message_id UUID NOT NULL REFERENCES eros_messages(id) ON DELETE CASCADE,
			filename TEXT NOT NULL DEFAULT '',
			format TEXT NOT NULL DEFAULT 'txt',
			content_type TEXT NOT NULL DEFAULT 'text/plain; charset=utf-8',
			status TEXT NOT NULL DEFAULT 'ready',
			size_bytes BIGINT NOT NULL DEFAULT 0,
			checksum TEXT NOT NULL DEFAULT '',
			generation_spec JSONB NOT NULL DEFAULT '{}'::jsonb,
			expires_at TIMESTAMPTZ NOT NULL DEFAULT NOW() + INTERVAL '4 hours',
			delivered_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`ALTER TABLE eros_files ADD COLUMN IF NOT EXISTS size_bytes BIGINT NOT NULL DEFAULT 0`,
		`ALTER TABLE eros_files ADD COLUMN IF NOT EXISTS checksum TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE eros_files ADD COLUMN IF NOT EXISTS generation_spec JSONB NOT NULL DEFAULT '{}'::jsonb`,
		`CREATE INDEX IF NOT EXISTS idx_eros_files_user_expires ON eros_files (account_id, user_id, expires_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_eros_files_message ON eros_files (message_id)`,

		// Durable, account-scoped runs for the hybrid lead intelligence report.
		`CREATE TABLE IF NOT EXISTS lead_intelligence_report_runs (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			report_type TEXT NOT NULL DEFAULT 'lead_intelligence',
			parameters JSONB NOT NULL DEFAULT '{}'::jsonb,
			status TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','completed','completed_with_warnings','failed','cancelled')),
			phase TEXT NOT NULL DEFAULT 'queued',
			selected_reasoning TEXT NOT NULL DEFAULT 'high',
			recommended_reasoning TEXT NOT NULL DEFAULT 'high',
			total_items INT NOT NULL DEFAULT 0,
			processed_items INT NOT NULL DEFAULT 0,
			ai_candidate_count INT NOT NULL DEFAULT 0,
			ai_processed_count INT NOT NULL DEFAULT 0,
			warnings JSONB NOT NULL DEFAULT '[]'::jsonb,
			summary JSONB NOT NULL DEFAULT '{}'::jsonb,
			idempotency_key UUID NOT NULL,
			cancel_requested BOOLEAN NOT NULL DEFAULT FALSE,
			error_code TEXT NOT NULL DEFAULT '',
			safe_error TEXT NOT NULL DEFAULT '',
			attempt_count INT NOT NULL DEFAULT 0,
			heartbeat_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			started_at TIMESTAMPTZ,
			completed_at TIMESTAMPTZ,
			expires_at TIMESTAMPTZ NOT NULL DEFAULT NOW() + INTERVAL '7 days',
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(account_id,user_id,idempotency_key),
			UNIQUE(id,account_id)
		)`,
		`CREATE TABLE IF NOT EXISTS lead_intelligence_report_items (
			run_id UUID NOT NULL,
			account_id UUID NOT NULL,
			lead_id UUID NOT NULL,
			position INT NOT NULL,
			ai_analyzed BOOLEAN NOT NULL DEFAULT FALSE,
			row_data JSONB NOT NULL DEFAULT '{}'::jsonb,
			PRIMARY KEY (run_id,lead_id),
			UNIQUE(run_id,position),
			FOREIGN KEY (run_id,account_id) REFERENCES lead_intelligence_report_runs(id,account_id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_lead_intelligence_runs_queue ON lead_intelligence_report_runs(status,created_at) WHERE status='queued'`,
		`CREATE INDEX IF NOT EXISTS idx_lead_intelligence_runs_user ON lead_intelligence_report_runs(account_id,user_id,created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_lead_intelligence_runs_expiry ON lead_intelligence_report_runs(expires_at)`,
		`CREATE INDEX IF NOT EXISTS idx_lead_intelligence_items_account_lead ON lead_intelligence_report_items(account_id,lead_id)`,
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_interactions_account_lead_manual ON interactions(account_id, lead_id, type) WHERE lead_id IS NOT NULL AND type IN ('note','call')`,
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_interactions_account_contact_manual ON interactions(account_id, contact_id, type) WHERE contact_id IS NOT NULL AND type IN ('note','call')`,
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_messages_account_chat_direction_time ON messages(account_id, chat_id, is_from_me, timestamp DESC) WHERE NOT COALESCE(is_revoked,false)`,
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_leads_account_created_id ON leads(account_id, created_at DESC, id DESC)`,
		// Shared browser was retired after its production data was backed up.
		`UPDATE roles SET permissions=array_remove(permissions,'shared_browser') WHERE 'shared_browser'=ANY(permissions)`,
		`DROP TABLE IF EXISTS shared_browser_audit_events`,
		`DROP TABLE IF EXISTS shared_browser_sessions`,
		`DROP TABLE IF EXISTS shared_browser_allowed_domains`,
		`CREATE TABLE IF NOT EXISTS eros_settings (
			id INT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
			enabled BOOLEAN NOT NULL DEFAULT TRUE,
			provider TEXT NOT NULL DEFAULT 'codex_bridge',
			bridge_url TEXT NOT NULL DEFAULT '',
			auth_mode TEXT NOT NULL DEFAULT 'chatgpt_subscription',
			mcp_base_url TEXT NOT NULL DEFAULT '',
			codex_model TEXT NOT NULL DEFAULT 'gpt-5.4-mini',
			default_reasoning_effort TEXT NOT NULL DEFAULT 'medium',
			allowed_reasoning_efforts TEXT[] NOT NULL DEFAULT ARRAY['low','medium','high','xhigh']::TEXT[],
			allow_user_reasoning_override BOOLEAN NOT NULL DEFAULT TRUE,
			global_instructions TEXT NOT NULL DEFAULT '',
			max_history_messages INT NOT NULL DEFAULT 20,
			updated_by_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`ALTER TABLE eros_settings ADD COLUMN IF NOT EXISTS codex_model TEXT NOT NULL DEFAULT 'gpt-5.4-mini'`,
		`ALTER TABLE eros_settings ADD COLUMN IF NOT EXISTS default_reasoning_effort TEXT NOT NULL DEFAULT 'medium'`,
		`ALTER TABLE eros_settings ADD COLUMN IF NOT EXISTS allowed_reasoning_efforts TEXT[] NOT NULL DEFAULT ARRAY['low','medium','high','xhigh']::TEXT[]`,
		`ALTER TABLE eros_settings ADD COLUMN IF NOT EXISTS allow_user_reasoning_override BOOLEAN NOT NULL DEFAULT TRUE`,
		`INSERT INTO eros_settings (id) VALUES (1) ON CONFLICT (id) DO NOTHING`,

		// ─── Surveys / Forms ──────────────────────────────────────────────────────
		`CREATE TABLE IF NOT EXISTS surveys (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			slug TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'draft',
			welcome_title TEXT NOT NULL DEFAULT '',
			welcome_description TEXT NOT NULL DEFAULT '',
			thank_you_title TEXT NOT NULL DEFAULT '',
			thank_you_message TEXT NOT NULL DEFAULT '',
			thank_you_redirect_url TEXT NOT NULL DEFAULT '',
			branding JSONB NOT NULL DEFAULT '{}',
			created_by UUID REFERENCES users(id) ON DELETE SET NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			CONSTRAINT uq_surveys_slug UNIQUE (slug)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_surveys_account ON surveys(account_id)`,
		`CREATE INDEX IF NOT EXISTS idx_surveys_slug ON surveys(slug)`,
		`CREATE TABLE IF NOT EXISTS survey_questions (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			survey_id UUID NOT NULL REFERENCES surveys(id) ON DELETE CASCADE,
			order_index INTEGER NOT NULL DEFAULT 0,
			type TEXT NOT NULL,
			title TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			required BOOLEAN NOT NULL DEFAULT FALSE,
			config JSONB NOT NULL DEFAULT '{}',
			logic_rules JSONB NOT NULL DEFAULT '[]',
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_survey_questions_survey ON survey_questions(survey_id, order_index)`,
		`CREATE TABLE IF NOT EXISTS survey_responses (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			survey_id UUID NOT NULL REFERENCES surveys(id) ON DELETE CASCADE,
			account_id UUID NOT NULL,
			respondent_token TEXT NOT NULL DEFAULT '',
			lead_id UUID REFERENCES leads(id) ON DELETE SET NULL,
			source TEXT NOT NULL DEFAULT 'direct',
			ip_address TEXT NOT NULL DEFAULT '',
			user_agent TEXT NOT NULL DEFAULT '',
			started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			completed_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_survey_responses_survey ON survey_responses(survey_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_survey_responses_account ON survey_responses(account_id)`,
		`CREATE INDEX IF NOT EXISTS idx_survey_responses_lead ON survey_responses(lead_id) WHERE lead_id IS NOT NULL`,
		`CREATE TABLE IF NOT EXISTS survey_answers (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			response_id UUID NOT NULL REFERENCES survey_responses(id) ON DELETE CASCADE,
			question_id UUID NOT NULL REFERENCES survey_questions(id) ON DELETE CASCADE,
			value TEXT NOT NULL DEFAULT '',
			file_url TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_survey_answers_response ON survey_answers(response_id)`,
		`CREATE INDEX IF NOT EXISTS idx_survey_answers_question ON survey_answers(question_id)`,

		// Add surveys permission to Administrador role
		`UPDATE roles SET permissions = array_append(permissions, 'surveys') WHERE name = 'Administrador' AND NOT ('surveys' = ANY(permissions))`,

		// Add is_template column to surveys
		`ALTER TABLE surveys ADD COLUMN IF NOT EXISTS is_template BOOLEAN NOT NULL DEFAULT FALSE`,

		// Lead archive & block system
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS is_archived BOOLEAN NOT NULL DEFAULT FALSE`,
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS archived_at TIMESTAMPTZ`,
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS is_blocked BOOLEAN NOT NULL DEFAULT FALSE`,
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS blocked_at TIMESTAMPTZ`,
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS block_reason TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS archive_reason TEXT NOT NULL DEFAULT ''`,
		`CREATE INDEX IF NOT EXISTS idx_leads_archived ON leads(account_id) WHERE is_archived = true`,
		`CREATE INDEX IF NOT EXISTS idx_leads_blocked ON leads(account_id) WHERE is_blocked = true`,

		// Kommo deletion tracking
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS kommo_deleted_at TIMESTAMPTZ`,

		// CRM opportunity lifecycle. Contacts remain the parent/person; a lead is
		// an independently closable commercial opportunity.
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS title TEXT`,
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS closed_at TIMESTAMPTZ`,
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS closed_by UUID REFERENCES users(id) ON DELETE SET NULL`,
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS close_reason TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ`,
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS deleted_by UUID REFERENCES users(id) ON DELETE SET NULL`,
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS delete_reason TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS do_not_contact BOOLEAN NOT NULL DEFAULT FALSE`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS do_not_contact_at TIMESTAMPTZ`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS do_not_contact_by UUID REFERENCES users(id) ON DELETE SET NULL`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS do_not_contact_reason TEXT NOT NULL DEFAULT ''`,
		// Durable outbound suppression is intentionally independent from the
		// Contact row. A destructive contact deletion must never make a blocked
		// phone/JID eligible for messaging again.
		`CREATE TABLE IF NOT EXISTS contact_suppressions (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			contact_id UUID REFERENCES contacts(id) ON DELETE SET NULL,
			identity_type VARCHAR(16) NOT NULL,
			normalized_value TEXT NOT NULL,
			reason TEXT NOT NULL DEFAULT '',
			created_by UUID REFERENCES users(id) ON DELETE SET NULL,
			active BOOLEAN NOT NULL DEFAULT TRUE,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			released_at TIMESTAMPTZ,
			released_by UUID REFERENCES users(id) ON DELETE SET NULL,
			CONSTRAINT contact_suppressions_identity_type_check CHECK (identity_type IN ('jid','phone')),
			CONSTRAINT contact_suppressions_value_check CHECK (BTRIM(normalized_value) <> ''),
			UNIQUE(account_id, identity_type, normalized_value)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_contact_suppressions_active_lookup ON contact_suppressions(account_id, identity_type, normalized_value) WHERE active=TRUE`,
		`ALTER TABLE pipeline_stages ADD COLUMN IF NOT EXISTS stage_type VARCHAR(20) NOT NULL DEFAULT 'active'`,
		`UPDATE leads l
		 SET title = COALESCE(NULLIF(BTRIM(l.title), ''),
			CASE WHEN p.name IS NOT NULL AND BTRIM(p.name) <> '' THEN 'Oportunidad · ' || BTRIM(p.name) ELSE 'Oportunidad' END)
		 FROM pipelines p
		 WHERE p.id = l.pipeline_id AND (l.title IS NULL OR BTRIM(l.title) = '')`,
		`UPDATE leads SET title = 'Oportunidad' WHERE title IS NULL OR BTRIM(title) = ''`,
		`ALTER TABLE leads ALTER COLUMN title SET DEFAULT 'Oportunidad'`,
		`ALTER TABLE leads ALTER COLUMN title SET NOT NULL`,
		`UPDATE pipeline_stages terminal SET stage_type='active'
		 WHERE terminal.stage_type='won' AND terminal.kommo_id IS DISTINCT FROM 142
		   AND EXISTS (SELECT 1 FROM pipeline_stages kommo_stage WHERE kommo_stage.pipeline_id=terminal.pipeline_id AND kommo_stage.kommo_id=142)`,
		`UPDATE pipeline_stages SET stage_type='won' WHERE kommo_id=142 AND stage_type<>'won'`,
		`UPDATE pipeline_stages terminal SET stage_type='active'
		 WHERE terminal.stage_type='lost' AND terminal.kommo_id IS DISTINCT FROM 143
		   AND EXISTS (SELECT 1 FROM pipeline_stages kommo_stage WHERE kommo_stage.pipeline_id=terminal.pipeline_id AND kommo_stage.kommo_id=143)`,
		`UPDATE pipeline_stages SET stage_type='lost' WHERE kommo_id=143 AND stage_type<>'lost'`,
		`UPDATE pipeline_stages candidate SET stage_type='won'
		 WHERE candidate.stage_type='active' AND LOWER(BTRIM(candidate.name)) IN ('ganado','ganada','closed-won','closed won')
		   AND NOT EXISTS (SELECT 1 FROM pipeline_stages terminal WHERE terminal.pipeline_id=candidate.pipeline_id AND terminal.stage_type='won')`,
		`UPDATE pipeline_stages candidate SET stage_type='lost'
		 WHERE candidate.stage_type='active' AND LOWER(BTRIM(candidate.name)) IN ('perdido','perdida','closed-lost','closed lost')
		   AND NOT EXISTS (SELECT 1 FROM pipeline_stages terminal WHERE terminal.pipeline_id=candidate.pipeline_id AND terminal.stage_type='lost')`,
		`WITH ranked AS (
			SELECT id, ROW_NUMBER() OVER (PARTITION BY pipeline_id, stage_type ORDER BY position, created_at, id) AS rn
			FROM pipeline_stages WHERE stage_type IN ('won','lost')
		 )
		 UPDATE pipeline_stages ps SET stage_type = 'active'
		 FROM ranked r WHERE ps.id = r.id AND r.rn > 1`,
		`INSERT INTO pipeline_stages (pipeline_id, name, color, position, stage_type)
		 SELECT p.id, 'Ganado', '#10b981', COALESCE(MAX(ps.position), -1) + 1, 'won'
		 FROM pipelines p JOIN pipeline_stages ps ON ps.pipeline_id = p.id
		 GROUP BY p.id
		 HAVING NOT EXISTS (SELECT 1 FROM pipeline_stages w WHERE w.pipeline_id = p.id AND w.stage_type = 'won')`,
		`INSERT INTO pipeline_stages (pipeline_id, name, color, position, stage_type)
		 SELECT p.id, 'Perdido', '#ef4444', COALESCE(MAX(ps.position), -1) + 1, 'lost'
		 FROM pipelines p JOIN pipeline_stages ps ON ps.pipeline_id = p.id
		 GROUP BY p.id
		 HAVING NOT EXISTS (SELECT 1 FROM pipeline_stages x WHERE x.pipeline_id = p.id AND x.stage_type = 'lost')`,
		`WITH duplicate_names AS (
			SELECT id, ROW_NUMBER() OVER (
				PARTITION BY pipeline_id, LOWER(REGEXP_REPLACE(BTRIM(name), '\s+', ' ', 'g'))
				ORDER BY position, created_at, id
			) AS rn
			FROM pipeline_stages
		 )
		 UPDATE pipeline_stages ps
		 SET name = BTRIM(ps.name) || ' · ' || SUBSTRING(ps.id::text, 1, 8)
		 FROM duplicate_names d WHERE ps.id = d.id AND d.rn > 1`,
		`WITH ordered AS (
			SELECT id, ROW_NUMBER() OVER (
				PARTITION BY pipeline_id
				ORDER BY CASE stage_type WHEN 'active' THEN 0 WHEN 'won' THEN 1 ELSE 2 END, position, created_at, id
			) - 1 AS new_position
			FROM pipeline_stages
		 )
		 UPDATE pipeline_stages ps SET position = ordered.new_position
		 FROM ordered WHERE ps.id = ordered.id`,
		`DO $crm_stage_constraints$
		BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'pipeline_stages_stage_type_check') THEN
				ALTER TABLE pipeline_stages ADD CONSTRAINT pipeline_stages_stage_type_check CHECK (stage_type IN ('active','won','lost'));
			END IF;
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'pipeline_stages_pipeline_position_key') THEN
				ALTER TABLE pipeline_stages ADD CONSTRAINT pipeline_stages_pipeline_position_key UNIQUE (pipeline_id, position) DEFERRABLE INITIALLY DEFERRED;
			END IF;
		END $crm_stage_constraints$`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_pipeline_stages_won ON pipeline_stages(pipeline_id) WHERE stage_type = 'won'`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_pipeline_stages_lost ON pipeline_stages(pipeline_id) WHERE stage_type = 'lost'`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_pipeline_stages_normalized_name ON pipeline_stages(pipeline_id, LOWER(REGEXP_REPLACE(BTRIM(name), '\s+', ' ', 'g')))`,
		`UPDATE leads l SET stage_id=NULL, pipeline_id=NULL, status='open', closed_at=NULL, closed_by=NULL, close_reason=''
		 WHERE (l.stage_id IS NOT NULL AND NOT EXISTS (
			SELECT 1 FROM pipeline_stages ps JOIN pipelines p ON p.id=ps.pipeline_id
			WHERE ps.id=l.stage_id AND p.account_id=l.account_id
		 )) OR (l.stage_id IS NULL AND l.pipeline_id IS NOT NULL AND NOT EXISTS (
			SELECT 1 FROM pipelines p WHERE p.id=l.pipeline_id AND p.account_id=l.account_id
		 ))`,
		`UPDATE leads l SET pipeline_id = ps.pipeline_id
		 FROM pipeline_stages ps JOIN pipelines p ON p.id=ps.pipeline_id
		 WHERE l.stage_id = ps.id AND p.account_id=l.account_id AND l.pipeline_id IS DISTINCT FROM ps.pipeline_id`,
		`UPDATE leads l
		 SET status = CASE ps.stage_type WHEN 'won' THEN 'won' WHEN 'lost' THEN 'lost' ELSE 'open' END,
			closed_at = CASE WHEN ps.stage_type IN ('won','lost') THEN COALESCE(l.closed_at, l.updated_at, NOW()) ELSE NULL END,
			close_reason = CASE WHEN ps.stage_type = 'lost' AND BTRIM(l.close_reason) = '' THEN 'Migrado desde etapa perdida' WHEN ps.stage_type = 'active' THEN '' ELSE l.close_reason END,
			closed_by = CASE WHEN ps.stage_type = 'active' THEN NULL ELSE l.closed_by END
		 FROM pipeline_stages ps WHERE l.stage_id = ps.id`,
		`UPDATE leads SET status = 'open', closed_at = NULL, closed_by = NULL, close_reason = '' WHERE stage_id IS NULL`,
		`UPDATE leads l
		 SET status = 'won', closed_at = COALESCE(l.closed_at, l.updated_at, NOW()), close_reason = COALESCE(NULLIF(l.close_reason,''), 'Ganado en Kommo'),
			is_blocked = FALSE, blocked_at = NULL, block_reason = ''
		 WHERE l.is_blocked = TRUE AND LOWER(l.block_reason) LIKE '%ganad%' AND LOWER(l.block_reason) LIKE '%kommo%'`,
		`UPDATE leads l
		 SET status = 'lost', closed_at = COALESCE(l.closed_at, l.updated_at, NOW()), close_reason = COALESCE(NULLIF(l.close_reason,''), 'Perdido en Kommo'),
			is_blocked = FALSE, blocked_at = NULL, block_reason = ''
		 WHERE l.is_blocked = TRUE AND LOWER(l.block_reason) LIKE '%perdid%' AND LOWER(l.block_reason) LIKE '%kommo%'`,
		`UPDATE leads l
		 SET status = 'lost', closed_at = COALESCE(l.closed_at, l.updated_at, NOW()), close_reason = COALESCE(NULLIF(l.close_reason,''), 'No está interesado'),
			is_blocked = FALSE, blocked_at = NULL, block_reason = ''
		 WHERE l.is_blocked = TRUE AND LOWER(TRANSLATE(l.block_reason, 'áéíóú', 'aeiou')) LIKE '%no esta interesado%'`,
		`UPDATE leads l SET stage_id = ps.id
		 FROM pipeline_stages ps
		 WHERE ps.pipeline_id = l.pipeline_id AND ps.stage_type = l.status
		   AND l.status IN ('won','lost')
		   AND (l.stage_id IS NULL OR NOT EXISTS (SELECT 1 FROM pipeline_stages current_stage WHERE current_stage.id = l.stage_id AND current_stage.stage_type = l.status))`,
		`UPDATE contacts c
		 SET do_not_contact = TRUE,
			do_not_contact_at = COALESCE(c.do_not_contact_at, l.blocked_at, NOW()),
			do_not_contact_reason = COALESCE(NULLIF(c.do_not_contact_reason,''), NULLIF(l.block_reason,''), 'Migrado desde bloqueo de lead')
		 FROM leads l
		 WHERE l.contact_id = c.id AND l.account_id = c.account_id AND l.is_blocked = TRUE`,
		`UPDATE leads l SET is_blocked=FALSE, blocked_at=NULL, block_reason=''
		 WHERE l.is_blocked=TRUE
		   AND EXISTS (SELECT 1 FROM contacts c WHERE c.id=l.contact_id AND c.account_id=l.account_id AND c.do_not_contact=TRUE)`,
		`INSERT INTO contact_suppressions (account_id, contact_id, identity_type, normalized_value, reason, created_by)
		 SELECT c.account_id, c.id, 'jid', LOWER(BTRIM(c.jid)), COALESCE(NULLIF(c.do_not_contact_reason,''),'Migrado desde DNC de contacto'), c.do_not_contact_by
		 FROM contacts c WHERE c.do_not_contact=TRUE AND NULLIF(BTRIM(c.jid),'') IS NOT NULL
		 ON CONFLICT (account_id, identity_type, normalized_value) DO UPDATE SET
			contact_id=EXCLUDED.contact_id, reason=EXCLUDED.reason, active=TRUE, updated_at=NOW(), released_at=NULL, released_by=NULL`,
		`INSERT INTO contact_suppressions (account_id, contact_id, identity_type, normalized_value, reason, created_by)
		 SELECT c.account_id, c.id, 'phone', REGEXP_REPLACE(c.phone, '[^0-9]', '', 'g'), COALESCE(NULLIF(c.do_not_contact_reason,''),'Migrado desde DNC de contacto'), c.do_not_contact_by
		 FROM contacts c WHERE c.do_not_contact=TRUE AND REGEXP_REPLACE(COALESCE(c.phone,''), '[^0-9]', '', 'g') <> ''
		 ON CONFLICT (account_id, identity_type, normalized_value) DO UPDATE SET
			contact_id=EXCLUDED.contact_id, reason=EXCLUDED.reason, active=TRUE, updated_at=NOW(), released_at=NULL, released_by=NULL`,
		`UPDATE leads SET status = 'open' WHERE status IS NULL OR status NOT IN ('open','won','lost')`,
		`ALTER TABLE leads ALTER COLUMN status SET DEFAULT 'open'`,
		`ALTER TABLE leads ALTER COLUMN status SET NOT NULL`,
		`DO $crm_lead_status_constraint$
		BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'leads_status_check') THEN
				ALTER TABLE leads ADD CONSTRAINT leads_status_check CHECK (status IN ('open','won','lost'));
			END IF;
		END $crm_lead_status_constraint$`,
		`UPDATE accounts a SET default_incoming_stage_id=NULL
		 WHERE a.default_incoming_stage_id IS NOT NULL AND NOT EXISTS (
			SELECT 1 FROM pipeline_stages ps JOIN pipelines p ON p.id=ps.pipeline_id
			WHERE ps.id=a.default_incoming_stage_id AND ps.stage_type='active' AND p.account_id=a.id
		 )`,
		`WITH replacements AS (
			SELECT a.id AS account_id, (
				SELECT ps.id FROM pipeline_stages ps JOIN pipelines p ON p.id = ps.pipeline_id
				WHERE p.account_id = a.id AND ps.stage_type = 'active'
				ORDER BY p.is_default DESC, p.created_at, ps.position LIMIT 1
			) AS stage_id
			FROM accounts a
			WHERE a.default_incoming_stage_id IS NULL
			   OR NOT EXISTS (SELECT 1 FROM pipeline_stages current_stage JOIN pipelines current_pipeline ON current_pipeline.id=current_stage.pipeline_id WHERE current_stage.id = a.default_incoming_stage_id AND current_stage.stage_type = 'active' AND current_pipeline.account_id=a.id)
		 )
		 UPDATE accounts a SET default_incoming_stage_id = replacements.stage_id
		 FROM replacements WHERE a.id = replacements.account_id AND replacements.stage_id IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_leads_lifecycle ON leads(account_id, status, pipeline_id, stage_id) WHERE deleted_at IS NULL`,
		`CREATE INDEX IF NOT EXISTS idx_leads_trash ON leads(account_id, deleted_at DESC) WHERE deleted_at IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_leads_open_duplicate ON leads(account_id, contact_id, LOWER(REGEXP_REPLACE(BTRIM(title), '\s+', ' ', 'g'))) WHERE status = 'open' AND deleted_at IS NULL`,
		`CREATE INDEX IF NOT EXISTS idx_contacts_do_not_contact ON contacts(account_id) WHERE do_not_contact = TRUE`,
		`WITH ranked AS (
			SELECT cr.id, ROW_NUMBER() OVER (
				PARTITION BY cr.campaign_id, cr.contact_id
				ORDER BY CASE cr.status WHEN 'delivered' THEN 0 WHEN 'sent' THEN 1 WHEN 'pending' THEN 2 WHEN 'failed' THEN 3 ELSE 4 END,
					cr.sent_at DESC NULLS LAST, cr.id
			) AS rn
			FROM campaign_recipients cr WHERE cr.contact_id IS NOT NULL
		 )
		 DELETE FROM campaign_recipients cr USING ranked r WHERE cr.id=r.id AND r.rn>1`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_campaign_recipients_contact ON campaign_recipients(campaign_id, contact_id) WHERE contact_id IS NOT NULL`,

		// Address field on contacts and leads (must be before data unification)
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS address TEXT`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS dni VARCHAR(50)`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS birth_date TIMESTAMPTZ`,
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS address TEXT`,

		// Distrito and Ocupacion fields on contacts and leads
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS distrito VARCHAR(255) DEFAULT ''`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS ocupacion VARCHAR(255) DEFAULT ''`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS avatar_checked_at TIMESTAMPTZ`,
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS distrito VARCHAR(255) DEFAULT ''`,
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS ocupacion VARCHAR(255) DEFAULT ''`,

		// Per-account Kommo integration flag
		`ALTER TABLE accounts ADD COLUMN IF NOT EXISTS kommo_enabled BOOLEAN DEFAULT FALSE`,
		`ALTER TABLE accounts ADD COLUMN IF NOT EXISTS storage_limit_bytes BIGINT NOT NULL DEFAULT 0`,

		// Storage inventory/audit. V1 uses this as a deletion/audit ledger while
		// live usage is measured from MinIO to avoid drift on legacy objects.
		`CREATE TABLE IF NOT EXISTS storage_objects (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			object_key TEXT NOT NULL,
			media_type VARCHAR(50) NOT NULL DEFAULT 'other',
			content_type VARCHAR(255) NOT NULL DEFAULT '',
			filename TEXT NOT NULL DEFAULT '',
			size_bytes BIGINT NOT NULL DEFAULT 0,
			source VARCHAR(50) NOT NULL DEFAULT 'unknown',
			status VARCHAR(50) NOT NULL DEFAULT 'active',
			deleted_at TIMESTAMPTZ,
			deleted_by UUID REFERENCES users(id) ON DELETE SET NULL,
			delete_token UUID,
			delete_attempts INT NOT NULL DEFAULT 0,
			delete_error TEXT NOT NULL DEFAULT '',
			next_delete_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(account_id, object_key)
		)`,
		`ALTER TABLE storage_objects ADD COLUMN IF NOT EXISTS delete_token UUID`,
		`ALTER TABLE storage_objects ADD COLUMN IF NOT EXISTS delete_attempts INT NOT NULL DEFAULT 0`,
		`ALTER TABLE storage_objects ADD COLUMN IF NOT EXISTS delete_error TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE storage_objects ADD COLUMN IF NOT EXISTS next_delete_at TIMESTAMPTZ`,
		`CREATE INDEX IF NOT EXISTS idx_storage_objects_account_status ON storage_objects(account_id, status)`,
		`CREATE INDEX IF NOT EXISTS idx_storage_objects_account_type ON storage_objects(account_id, media_type)`,
		`CREATE INDEX IF NOT EXISTS idx_storage_objects_status_gc
			ON storage_objects(status, next_delete_at, updated_at)
			WHERE source='whatsapp_status' AND status IN ('status_gc_pending','status_gc_deleting')`,
		`CREATE INDEX IF NOT EXISTS idx_storage_objects_status_gc_due
			ON storage_objects((COALESCE(next_delete_at,updated_at)), id)
			WHERE source='whatsapp_status' AND status IN ('status_gc_pending','status_gc_deleting')`,
		`CREATE INDEX IF NOT EXISTS idx_messages_account_media_url ON messages(account_id, media_url) WHERE media_url IS NOT NULL AND media_url <> ''`,
		`CREATE TABLE IF NOT EXISTS media_assets (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			content_hash TEXT NOT NULL,
			object_key TEXT NOT NULL,
			media_type VARCHAR(50) NOT NULL DEFAULT 'other',
			content_type VARCHAR(255) NOT NULL DEFAULT '',
			filename TEXT NOT NULL DEFAULT '',
			size_bytes BIGINT NOT NULL DEFAULT 0,
			status VARCHAR(50) NOT NULL DEFAULT 'active',
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			deleted_at TIMESTAMPTZ,
			UNIQUE(account_id, content_hash)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_media_assets_account_status ON media_assets(account_id, status)`,
		`CREATE INDEX IF NOT EXISTS idx_media_assets_object_key ON media_assets(object_key)`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS media_asset_id UUID REFERENCES media_assets(id) ON DELETE SET NULL`,
		`CREATE INDEX IF NOT EXISTS idx_messages_media_asset ON messages(media_asset_id) WHERE media_asset_id IS NOT NULL`,

		// Contact owns the single canonical person photo. Legacy avatar_url stays
		// readable while each photo is lazily migrated on refresh or upload.
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS avatar_media_asset_id UUID`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS avatar_source VARCHAR(20)`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS avatar_updated_at TIMESTAMPTZ`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS avatar_revision BIGINT NOT NULL DEFAULT 0`,
		// Only contacts that predate this column need the legacy auto-fetch
		// backfill. A later startup must preserve a current Contact's NULL value.
		`DO $$ BEGIN
		 PERFORM pg_advisory_xact_lock(hashtext('contact_avatar_auto_fetch_backfill_v1'));
		 IF NOT EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid='contacts'::regclass AND attname='avatar_auto_fetched_at' AND NOT attisdropped) THEN
		   ALTER TABLE contacts ADD COLUMN avatar_auto_fetched_at TIMESTAMPTZ;
		   UPDATE contacts SET avatar_auto_fetched_at=COALESCE(avatar_checked_at,NOW())
		   WHERE avatar_auto_fetched_at IS NULL AND created_at < NOW()-INTERVAL '5 minutes';
		 END IF;
		END $$`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS avatar_whatsapp_checked_at TIMESTAMPTZ`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS avatar_whatsapp_check_error TEXT`,
		`UPDATE contacts SET avatar_source='legacy', avatar_updated_at=COALESCE(avatar_updated_at,updated_at)
		 WHERE avatar_url IS NOT NULL AND BTRIM(avatar_url)<>'' AND avatar_source IS NULL`,
		`CREATE INDEX IF NOT EXISTS idx_contacts_account_avatar_asset ON contacts(account_id,avatar_media_asset_id)
		 WHERE avatar_media_asset_id IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_storage_objects_avatar_gc
		 ON storage_objects(status,next_delete_at,updated_at)
		 WHERE source='contact_avatar' AND status IN ('avatar_gc_pending','avatar_gc_deleting')`,

		// Own WhatsApp statuses. This is intentionally separate from chats and
		// messages so status broadcasts never create CRM conversations.
		`CREATE TABLE IF NOT EXISTS whatsapp_statuses (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
			whatsapp_message_id VARCHAR(255),
			source VARCHAR(30) NOT NULL DEFAULT 'clarin',
			kind VARCHAR(20) NOT NULL,
			text TEXT,
			caption TEXT,
			background_argb BIGINT,
			font_style INT,
			media_url TEXT,
			media_mimetype VARCHAR(100),
			media_size BIGINT,
			media_asset_id UUID REFERENCES media_assets(id) ON DELETE SET NULL,
			status VARCHAR(30) NOT NULL DEFAULT 'pending',
			error_message TEXT,
			privacy VARCHAR(50),
			sent_at TIMESTAMPTZ,
			expires_at TIMESTAMPTZ NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			CHECK (source IN ('clarin', 'device')),
			CHECK (kind IN ('text', 'image', 'video')),
			CHECK (status IN ('pending', 'sent', 'failed', 'expired'))
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_whatsapp_statuses_message_unique
			ON whatsapp_statuses(account_id, device_id, whatsapp_message_id)
			WHERE whatsapp_message_id IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_whatsapp_statuses_account_device_active
			ON whatsapp_statuses(account_id, device_id, expires_at DESC)
			WHERE status <> 'expired'`,
		`CREATE INDEX IF NOT EXISTS idx_whatsapp_statuses_expiry
			ON whatsapp_statuses(expires_at) WHERE status <> 'expired'`,
		`CREATE INDEX IF NOT EXISTS idx_whatsapp_statuses_media_asset
			ON whatsapp_statuses(media_asset_id) WHERE media_asset_id IS NOT NULL`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_whatsapp_statuses_account_device_id
			ON whatsapp_statuses(account_id,device_id,id)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_contacts_account_id ON contacts(account_id,id)`,
		// WhatsApp reports status viewers as read/played receipts. These records
		// remain children of an own status and are deleted with it after 24 hours.
		`CREATE TABLE IF NOT EXISTS whatsapp_status_views (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			device_id UUID NOT NULL,
			status_id UUID NOT NULL,
			viewer_jid VARCHAR(255) NOT NULL,
			contact_id UUID,
			receipt_type VARCHAR(20) NOT NULL DEFAULT 'read',
			viewed_at TIMESTAMPTZ NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			CONSTRAINT whatsapp_status_views_status_fkey
				FOREIGN KEY (account_id,device_id,status_id)
				REFERENCES whatsapp_statuses(account_id,device_id,id) ON DELETE CASCADE,
			CONSTRAINT whatsapp_status_views_contact_fkey
				FOREIGN KEY (account_id,contact_id)
				REFERENCES contacts(account_id,id) ON DELETE SET NULL (contact_id),
			CONSTRAINT whatsapp_status_views_receipt_type_check
				CHECK (receipt_type IN ('read','played')),
			UNIQUE(account_id,device_id,status_id,viewer_jid)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_whatsapp_status_views_status_time
			ON whatsapp_status_views(account_id,status_id,viewed_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_whatsapp_status_views_contact
			ON whatsapp_status_views(account_id,contact_id) WHERE contact_id IS NOT NULL`,
		// These identity tables also appear in the legacy migration section below.
		// Create them here as well so tenant-FK repair can resolve a Contact by any
		// known phone/JID instead of creating a duplicate from the chat snapshot.
		`CREATE TABLE IF NOT EXISTS contact_phones (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			contact_id UUID NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
			phone TEXT NOT NULL,
			label TEXT DEFAULT 'mobile',
			created_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_contact_phones_contact_id ON contact_phones(contact_id)`,
		`CREATE TABLE IF NOT EXISTS contact_aliases (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			contact_id UUID NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
			alias_type VARCHAR(32) NOT NULL,
			alias_value TEXT NOT NULL,
			normalized_value TEXT NOT NULL,
			source_contact_id UUID,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(account_id, alias_type, normalized_value)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_contact_aliases_contact ON contact_aliases(contact_id)`,
		`CREATE INDEX IF NOT EXISTS idx_contact_aliases_lookup ON contact_aliases(account_id, alias_type, normalized_value)`,
		// Preserve tenant isolation at the database boundary as well as in the
		// API. The repair statements only remove impossible cross-account links
		// created before the composite constraints existed.
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_devices_account_id ON devices(account_id, id)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_contacts_account_id ON contacts(account_id, id)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_chats_account_id ON chats(account_id, id)`,
		`UPDATE contacts c
		 SET device_id=NULL, updated_at=NOW()
		 WHERE c.device_id IS NOT NULL
		   AND NOT EXISTS (
			SELECT 1 FROM devices d WHERE d.id=c.device_id AND d.account_id=c.account_id
		   )`,
		`UPDATE chats c
		 SET device_id=NULL, updated_at=NOW()
		 WHERE c.device_id IS NOT NULL
		   AND NOT EXISTS (
			SELECT 1 FROM devices d WHERE d.id=c.device_id AND d.account_id=c.account_id
		   )`,
		`WITH invalid_chats AS (
			SELECT ch.id, ch.account_id, ch.jid,
			       REGEXP_REPLACE(SPLIT_PART(ch.jid,'@',1), '[^0-9]', '', 'g') AS phone
			FROM chats ch
			WHERE NOT EXISTS (
				SELECT 1 FROM contacts current_contact
				WHERE current_contact.id=ch.contact_id AND current_contact.account_id=ch.account_id
			)
		), matches AS (
			SELECT DISTINCT ON (invalid.id) invalid.id AS chat_id, contact.id AS contact_id
			FROM invalid_chats invalid
			JOIN contacts contact ON contact.account_id=invalid.account_id
			 AND invalid.phone<>''
			 AND (
				LOWER(BTRIM(contact.jid))=LOWER(BTRIM(invalid.jid))
				OR REGEXP_REPLACE(COALESCE(NULLIF(contact.phone,''),SPLIT_PART(contact.jid,'@',1)), '[^0-9]', '', 'g')=invalid.phone
				OR EXISTS (
					SELECT 1 FROM contact_phones cp
					WHERE cp.contact_id=contact.id
					  AND REGEXP_REPLACE(COALESCE(cp.phone,''), '[^0-9]', '', 'g')=invalid.phone
				)
				OR EXISTS (
					SELECT 1 FROM contact_aliases ca
					WHERE ca.account_id=invalid.account_id AND ca.contact_id=contact.id
					  AND (
						(LOWER(ca.alias_type)='phone' AND ca.normalized_value=invalid.phone)
						OR (LOWER(ca.alias_type)='jid' AND LOWER(BTRIM(ca.alias_value))=LOWER(BTRIM(invalid.jid)))
					  )
				)
			 )
			ORDER BY invalid.id,
				CASE
					WHEN LOWER(BTRIM(contact.jid))=LOWER(BTRIM(invalid.jid)) THEN 0
					WHEN REGEXP_REPLACE(COALESCE(NULLIF(contact.phone,''),SPLIT_PART(contact.jid,'@',1)), '[^0-9]', '', 'g')=invalid.phone THEN 1
					ELSE 2
				END,
				contact.updated_at DESC, contact.id
		)
		UPDATE chats ch
		SET contact_id=matches.contact_id, updated_at=NOW()
		FROM matches
		WHERE ch.id=matches.chat_id`,
		`INSERT INTO contacts (account_id,device_id,jid,phone,name,push_name,is_group)
		 SELECT ch.account_id, ch.device_id, ch.jid,
		        NULLIF(REGEXP_REPLACE(SPLIT_PART(ch.jid,'@',1), '[^0-9]', '', 'g'),''),
		        ch.name, ch.name, ch.jid LIKE '%@g.us'
		 FROM chats ch
		 WHERE NOT EXISTS (
			SELECT 1 FROM contacts current_contact
			WHERE current_contact.id=ch.contact_id AND current_contact.account_id=ch.account_id
		 )
		 ON CONFLICT (account_id,jid) DO UPDATE SET
			device_id=COALESCE(contacts.device_id,EXCLUDED.device_id),
			phone=COALESCE(NULLIF(contacts.phone,''),EXCLUDED.phone),
			name=COALESCE(NULLIF(contacts.name,''),EXCLUDED.name),
			push_name=COALESCE(NULLIF(contacts.push_name,''),EXCLUDED.push_name),
			updated_at=NOW()`,
		`UPDATE chats ch
		 SET contact_id=contact.id, updated_at=NOW()
		 FROM contacts contact
		 WHERE contact.account_id=ch.account_id AND contact.jid=ch.jid
		   AND NOT EXISTS (
			SELECT 1 FROM contacts current_contact
			WHERE current_contact.id=ch.contact_id AND current_contact.account_id=ch.account_id
		   )`,
		`DO $$ BEGIN
			IF EXISTS (SELECT 1 FROM pg_constraint WHERE conname='contacts_account_device_fkey' AND conrelid='contacts'::regclass AND (confdeltype<>'n' OR confdelsetcols IS DISTINCT FROM ARRAY[(SELECT attnum FROM pg_attribute WHERE attrelid='contacts'::regclass AND attname='device_id')]::smallint[])) THEN
				ALTER TABLE contacts DROP CONSTRAINT contacts_account_device_fkey;
			END IF;
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='contacts_account_device_fkey' AND conrelid='contacts'::regclass) THEN
				ALTER TABLE contacts
				ADD CONSTRAINT contacts_account_device_fkey
				FOREIGN KEY (account_id, device_id) REFERENCES devices(account_id, id) ON DELETE SET NULL (device_id) NOT VALID;
			END IF;
		END $$`,
		`ALTER TABLE contacts VALIDATE CONSTRAINT contacts_account_device_fkey`,
		`DO $$ BEGIN
			IF EXISTS (SELECT 1 FROM pg_constraint WHERE conname='chats_account_device_fkey' AND conrelid='chats'::regclass AND (confdeltype<>'n' OR confdelsetcols IS DISTINCT FROM ARRAY[(SELECT attnum FROM pg_attribute WHERE attrelid='chats'::regclass AND attname='device_id')]::smallint[])) THEN
				ALTER TABLE chats DROP CONSTRAINT chats_account_device_fkey;
			END IF;
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='chats_account_device_fkey' AND conrelid='chats'::regclass) THEN
				ALTER TABLE chats
				ADD CONSTRAINT chats_account_device_fkey
				FOREIGN KEY (account_id, device_id) REFERENCES devices(account_id, id) ON DELETE SET NULL (device_id) NOT VALID;
			END IF;
		END $$`,
		`ALTER TABLE chats VALIDATE CONSTRAINT chats_account_device_fkey`,
		// A tombstone retains its device row until remote cleanup completes.
		// FKs alone therefore cannot prevent a stale worker from reattaching it.
		`CREATE OR REPLACE FUNCTION clarin_active_device_reference() RETURNS trigger LANGUAGE plpgsql AS $$
		 BEGIN
		   IF NEW.device_id IS NOT NULL THEN
		     PERFORM 1 FROM devices WHERE id=NEW.device_id AND account_id=NEW.account_id AND delete_operation_id IS NULL FOR KEY SHARE;
		     IF NOT FOUND THEN RAISE EXCEPTION 'device unavailable for account' USING ERRCODE='55000'; END IF;
		   END IF;
		   RETURN NEW;
		 END $$`,
		`DO $$ DECLARE target TEXT; BEGIN
		 FOREACH target IN ARRAY ARRAY['contacts','chats','messages'] LOOP
		   IF NOT EXISTS(SELECT 1 FROM pg_trigger WHERE tgname='clarin_active_device_reference' AND tgrelid=target::regclass) THEN
		     EXECUTE format('CREATE TRIGGER clarin_active_device_reference BEFORE INSERT OR UPDATE OF device_id,account_id ON %I FOR EACH ROW EXECUTE FUNCTION clarin_active_device_reference()',target);
		   END IF;
		 END LOOP;
		 END $$`,
		`DO $$ BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='chats_account_contact_fkey' AND conrelid='chats'::regclass) THEN
				ALTER TABLE chats
				ADD CONSTRAINT chats_account_contact_fkey
				FOREIGN KEY (account_id, contact_id) REFERENCES contacts(account_id, id) NOT VALID;
			END IF;
		END $$`,
		`ALTER TABLE chats VALIDATE CONSTRAINT chats_account_contact_fkey`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_media_assets_account_id ON media_assets(account_id, id)`,
		`UPDATE quick_reply_attachments attachment
		 SET media_asset_id = asset.id
		 FROM media_assets asset
		 WHERE attachment.media_asset_id IS NULL
		   AND asset.account_id = attachment.account_id
		   AND asset.object_key = CASE
			WHEN POSITION('/api/media/file/' IN attachment.media_url) > 0
				THEN SPLIT_PART(attachment.media_url, '/api/media/file/', 2)
			WHEN POSITION('/clarin-media/' IN attachment.media_url) > 0
				THEN SPLIT_PART(attachment.media_url, '/clarin-media/', 2)
			ELSE ''
		   END`,
		`DO $$ BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='quick_reply_attachments_account_asset_fkey' AND conrelid='quick_reply_attachments'::regclass) THEN
				ALTER TABLE quick_reply_attachments
				ADD CONSTRAINT quick_reply_attachments_account_asset_fkey
				FOREIGN KEY (account_id, media_asset_id) REFERENCES media_assets(account_id, id) NOT VALID;
			END IF;
		END $$`,
		`ALTER TABLE quick_reply_attachments VALIDATE CONSTRAINT quick_reply_attachments_account_asset_fkey`,
		`UPDATE contacts c SET avatar_media_asset_id=NULL
		 WHERE avatar_media_asset_id IS NOT NULL AND NOT EXISTS (
			SELECT 1 FROM media_assets ma WHERE ma.id=c.avatar_media_asset_id AND ma.account_id=c.account_id
		 )`,
		`DO $$ BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='contacts_account_avatar_asset_fkey' AND conrelid='contacts'::regclass) THEN
				ALTER TABLE contacts ADD CONSTRAINT contacts_account_avatar_asset_fkey
				FOREIGN KEY (account_id,avatar_media_asset_id) REFERENCES media_assets(account_id,id) NOT VALID;
			END IF;
		END $$`,
		`ALTER TABLE contacts VALIDATE CONSTRAINT contacts_account_avatar_asset_fkey`,
		`DO $$ BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='contacts_avatar_source_check' AND conrelid='contacts'::regclass) THEN
				ALTER TABLE contacts ADD CONSTRAINT contacts_avatar_source_check
				CHECK (avatar_source IS NULL OR avatar_source IN ('legacy','whatsapp','manual')) NOT VALID;
			END IF;
		END $$`,
		`ALTER TABLE contacts VALIDATE CONSTRAINT contacts_avatar_source_check`,
		`CREATE OR REPLACE FUNCTION schedule_deleted_contact_avatar_gc() RETURNS TRIGGER AS $$
		BEGIN
			IF OLD.avatar_media_asset_id IS NOT NULL THEN
                -- Match attachment and GC workers: wait for the asset lock,
                -- then inspect references in a fresh statement snapshot.
                PERFORM 1 FROM media_assets WHERE account_id=OLD.account_id AND id=OLD.avatar_media_asset_id FOR UPDATE;
                IF NOT EXISTS (
				SELECT 1 FROM contacts c
				WHERE c.account_id=OLD.account_id AND c.avatar_media_asset_id=OLD.avatar_media_asset_id
			) THEN
				UPDATE media_assets SET status='avatar_gc_pending',updated_at=NOW()
				WHERE id=OLD.avatar_media_asset_id AND account_id=OLD.account_id
				  AND content_hash LIKE 'contact_avatar:%' AND status NOT IN ('deleted','avatar_gc_deleting');
				UPDATE storage_objects so SET status='avatar_gc_pending',next_delete_at=NOW(),delete_error='',updated_at=NOW()
				WHERE so.account_id=OLD.account_id AND EXISTS (
					SELECT 1 FROM media_assets ma WHERE ma.id=OLD.avatar_media_asset_id
					  AND ma.account_id=OLD.account_id AND ma.object_key=so.object_key
					  AND ma.status='avatar_gc_pending'
				);
                END IF;
			END IF;
			RETURN OLD;
		END;
		$$ LANGUAGE plpgsql`,
		`DROP TRIGGER IF EXISTS trg_schedule_deleted_contact_avatar_gc ON contacts`,
		`CREATE TRIGGER trg_schedule_deleted_contact_avatar_gc AFTER DELETE ON contacts
		 FOR EACH ROW EXECUTE FUNCTION schedule_deleted_contact_avatar_gc()`,
		`DELETE FROM whatsapp_statuses ws
		 WHERE NOT EXISTS (
			SELECT 1 FROM devices d WHERE d.id=ws.device_id AND d.account_id=ws.account_id
		 )`,
		`UPDATE whatsapp_statuses ws
		 SET media_asset_id=NULL, media_url=NULL, media_mimetype=NULL, media_size=NULL, updated_at=NOW()
		 WHERE ws.media_asset_id IS NOT NULL
		   AND NOT EXISTS (
			SELECT 1 FROM media_assets ma WHERE ma.id=ws.media_asset_id AND ma.account_id=ws.account_id
		   )`,
		`DO $$ BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='whatsapp_statuses_account_device_fkey' AND conrelid='whatsapp_statuses'::regclass) THEN
				ALTER TABLE whatsapp_statuses
				ADD CONSTRAINT whatsapp_statuses_account_device_fkey
				FOREIGN KEY (account_id, device_id) REFERENCES devices(account_id, id) ON DELETE CASCADE NOT VALID;
			END IF;
		END $$`,
		`ALTER TABLE whatsapp_statuses VALIDATE CONSTRAINT whatsapp_statuses_account_device_fkey`,
		`DO $$ BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='whatsapp_statuses_account_media_asset_fkey' AND conrelid='whatsapp_statuses'::regclass) THEN
				ALTER TABLE whatsapp_statuses
				ADD CONSTRAINT whatsapp_statuses_account_media_asset_fkey
				FOREIGN KEY (account_id, media_asset_id) REFERENCES media_assets(account_id, id) NOT VALID;
			END IF;
		END $$`,
		`ALTER TABLE whatsapp_statuses VALIDATE CONSTRAINT whatsapp_statuses_account_media_asset_fkey`,
		`CREATE TABLE IF NOT EXISTS storage_dedupe_jobs (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			status VARCHAR(50) NOT NULL DEFAULT 'queued',
			total_objects BIGINT NOT NULL DEFAULT 0,
			processed_objects BIGINT NOT NULL DEFAULT 0,
			duplicates_found BIGINT NOT NULL DEFAULT 0,
			duplicates_deleted BIGINT NOT NULL DEFAULT 0,
			bytes_freed BIGINT NOT NULL DEFAULT 0,
			error TEXT NOT NULL DEFAULT '',
			started_at TIMESTAMPTZ,
			completed_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_storage_dedupe_jobs_account_created ON storage_dedupe_jobs(account_id, created_at DESC)`,

		// ─── Data Unification: Contact = source of truth ───────────────────

		// Index on leads.contact_id for JOIN performance
		`CREATE INDEX IF NOT EXISTS idx_leads_contact_id ON leads(contact_id) WHERE contact_id IS NOT NULL`,

		// Auto-create contacts for manual leads (no phone) that lack a contact_id
		`INSERT INTO contacts (id, account_id, jid, name, last_name, short_name, phone, email, company, age, dni, birth_date, address, distrito, ocupacion, notes, source, is_group, created_at, updated_at)
		 SELECT gen_random_uuid(), l.account_id, l.jid, l.name, l.last_name, l.short_name, l.phone, l.email, l.company, l.age, l.dni, l.birth_date, l.address, l.distrito, l.ocupacion, l.notes, l.source, false, l.created_at, NOW()
		 FROM leads l
		 WHERE l.contact_id IS NULL
		   AND NOT EXISTS (SELECT 1 FROM contacts c WHERE c.account_id = l.account_id AND c.jid = l.jid)
		 ON CONFLICT DO NOTHING`,

		// Link leads to their contacts (for newly created and pre-existing contacts)
		`UPDATE leads SET contact_id = c.id
		 FROM contacts c
		 WHERE leads.contact_id IS NULL
		   AND leads.account_id = c.account_id
		   AND leads.jid = c.jid`,

		// Personal lead snapshots are promoted by the conflict-aware canonical
		// backfill at the end of this migration list. Do not select an arbitrary
		// Lead here before Event snapshots have also been compared.

		// (lead_tags migration removed — table dropped, data already in contact_tags)

		// The participant_tags -> contact_tags conversion is intentionally absent
		// here. It belongs only to the guarded legacy data migration below; running
		// it on every startup resurrects tags users already removed.

		// Index on contact_tags for frequent JOINs
		`CREATE INDEX IF NOT EXISTS idx_contact_tags_contact ON contact_tags(contact_id)`,
		`CREATE INDEX IF NOT EXISTS idx_contact_tags_tag ON contact_tags(tag_id)`,

		// Backfill contact_id on campaign_recipients via JID match
		`UPDATE campaign_recipients cr
		 SET contact_id = c.id
		 FROM campaigns campaign, contacts c
		 WHERE cr.contact_id IS NULL
		   AND campaign.id = cr.campaign_id
		   AND c.account_id = campaign.account_id
		   AND c.jid = cr.jid`,

		// Run the legacy block conversion again after lead→contact linking. On the
		// first migration pass some historical blocked leads did not yet have a
		// contact_id; fail closed for unknown legacy reasons and clear the obsolete
		// lead flags only after the Contact has inherited the restriction.
		`UPDATE contacts c
		 SET do_not_contact = TRUE,
			do_not_contact_at = COALESCE(c.do_not_contact_at, l.blocked_at, NOW()),
			do_not_contact_reason = COALESCE(NULLIF(c.do_not_contact_reason,''), NULLIF(l.block_reason,''), 'Migrado desde bloqueo histórico de lead')
		 FROM leads l
		 WHERE l.contact_id = c.id AND l.account_id = c.account_id AND l.is_blocked = TRUE`,
		`UPDATE leads l SET is_blocked=FALSE, blocked_at=NULL, block_reason=''
		 WHERE l.is_blocked=TRUE
		   AND EXISTS (SELECT 1 FROM contacts c WHERE c.id=l.contact_id AND c.account_id=l.account_id AND c.do_not_contact=TRUE)`,

		// Drop obsolete lead_tags table (all tags now in contact_tags)
		`DROP TABLE IF EXISTS lead_tags`,

		// Linked Lead snapshots are cleared only after the conflict-aware Contact
		// promotion below, so they can participate in comparison but never remain
		// as a second profile source afterward.

		// Program folders – organise programs in folders
		`CREATE TABLE IF NOT EXISTS program_folders (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			parent_id UUID REFERENCES program_folders(id) ON DELETE CASCADE,
			name VARCHAR(255) NOT NULL,
			color VARCHAR(20) DEFAULT '#10b981',
			icon VARCHAR(50) DEFAULT '📁',
			position INT DEFAULT 0,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`ALTER TABLE programs ADD COLUMN IF NOT EXISTS folder_id UUID REFERENCES program_folders(id) ON DELETE SET NULL`,
		`ALTER TABLE devices ADD COLUMN IF NOT EXISTS receive_messages BOOLEAN NOT NULL DEFAULT TRUE`,
		`ALTER TABLE devices ADD COLUMN IF NOT EXISTS provider VARCHAR(50) NOT NULL DEFAULT 'whatsapp_web'`,
		`ALTER TABLE devices ADD COLUMN IF NOT EXISTS waba_id VARCHAR(100)`,
		`ALTER TABLE devices ADD COLUMN IF NOT EXISTS phone_number_id VARCHAR(100)`,
		`ALTER TABLE devices ADD COLUMN IF NOT EXISTS api_display_phone VARCHAR(50)`,
		`ALTER TABLE devices ADD COLUMN IF NOT EXISTS api_webhook_status VARCHAR(50) NOT NULL DEFAULT 'not_configured'`,
		`ALTER TABLE devices ADD COLUMN IF NOT EXISTS api_billing_status VARCHAR(50) NOT NULL DEFAULT 'not_configured'`,
		`ALTER TABLE devices ADD COLUMN IF NOT EXISTS api_sending_enabled BOOLEAN NOT NULL DEFAULT FALSE`,
		`ALTER TABLE devices ADD COLUMN IF NOT EXISTS api_templates_enabled BOOLEAN NOT NULL DEFAULT FALSE`,
		`ALTER TABLE devices ADD COLUMN IF NOT EXISTS capabilities JSONB NOT NULL DEFAULT '[]'::jsonb`,
		`UPDATE devices SET provider = 'whatsapp_web' WHERE provider IS NULL`,
		`CREATE INDEX IF NOT EXISTS idx_devices_account_provider ON devices(account_id, provider)`,
		`CREATE INDEX IF NOT EXISTS idx_devices_phone_number_id ON devices(phone_number_id) WHERE phone_number_id IS NOT NULL`,
		`CREATE TABLE IF NOT EXISTS app_data_migrations (
			key TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,

		// Backfill contact_id for event_participants that have lead_id but missing contact_id
		beginEventContactDataMigration,
		// Temporarily remove the uniqueness guard so every deterministic legacy
		// identity can be linked first. Duplicate event/contact rows are then
		// consolidated with their dependent records before the guard is restored.
		`DROP INDEX IF EXISTS idx_event_participants_unique_contact`,
		`UPDATE event_participants ep SET contact_id = l.contact_id
		 FROM events e, leads l
		 WHERE ep.event_id=e.id AND ep.lead_id=l.id AND l.account_id=e.account_id
		   AND ep.contact_id IS NULL AND l.contact_id IS NOT NULL`,
		`WITH phone_candidates AS (
			SELECT ep.id AS participant_id, (ARRAY_AGG(c.id ORDER BY c.id))[1] AS contact_id
			FROM event_participants ep
			JOIN events e ON e.id = ep.event_id
			JOIN contacts c ON c.account_id = e.account_id
			 AND REGEXP_REPLACE(COALESCE(c.phone,''), '[^0-9]', '', 'g') = REGEXP_REPLACE(COALESCE(ep.phone,''), '[^0-9]', '', 'g')
			WHERE ep.contact_id IS NULL AND REGEXP_REPLACE(COALESCE(ep.phone,''), '[^0-9]', '', 'g') <> ''
			GROUP BY ep.id HAVING COUNT(*) = 1
		 )
		 UPDATE event_participants ep SET contact_id = pc.contact_id
		 FROM phone_candidates pc WHERE ep.id = pc.participant_id`,
		`WITH email_candidates AS (
			SELECT ep.id AS participant_id, (ARRAY_AGG(c.id ORDER BY c.id))[1] AS contact_id
			FROM event_participants ep
			JOIN events e ON e.id = ep.event_id
			JOIN contacts c ON c.account_id = e.account_id AND LOWER(BTRIM(c.email)) = LOWER(BTRIM(ep.email))
			WHERE ep.contact_id IS NULL AND NULLIF(BTRIM(ep.email),'') IS NOT NULL
			GROUP BY ep.id HAVING COUNT(*) = 1
		 )
		 UPDATE event_participants ep SET contact_id = ec.contact_id
		 FROM email_candidates ec WHERE ep.id = ec.participant_id`,

		// Consolidate duplicate event/contact memberships. The canonical row is
		// the most progressed participant (then oldest for deterministic ties).
		`WITH ranked AS (
			SELECT ep.id, ep.event_id, ep.contact_id,
				FIRST_VALUE(ep.id) OVER (
					PARTITION BY ep.event_id, ep.contact_id
					ORDER BY CASE ep.status WHEN 'attended' THEN 6 WHEN 'confirmed' THEN 5 WHEN 'contacted' THEN 4 WHEN 'invited' THEN 3 WHEN 'no_show' THEN 2 WHEN 'declined' THEN 1 ELSE 0 END DESC,
						ep.created_at, ep.id
				) AS keep_id,
				ROW_NUMBER() OVER (
					PARTITION BY ep.event_id, ep.contact_id
					ORDER BY CASE ep.status WHEN 'attended' THEN 6 WHEN 'confirmed' THEN 5 WHEN 'contacted' THEN 4 WHEN 'invited' THEN 3 WHEN 'no_show' THEN 2 WHEN 'declined' THEN 1 ELSE 0 END DESC,
						ep.created_at, ep.id
				) AS rn
			FROM event_participants ep WHERE ep.contact_id IS NOT NULL
		 )
		 INSERT INTO participant_tags (participant_id, tag_id)
		 SELECT DISTINCT r.keep_id, pt.tag_id
		 FROM ranked r JOIN participant_tags pt ON pt.participant_id=r.id
		 WHERE r.rn > 1 ON CONFLICT DO NOTHING`,
		`WITH ranked AS (
			SELECT ep.id,
				FIRST_VALUE(ep.id) OVER (PARTITION BY ep.event_id, ep.contact_id ORDER BY CASE ep.status WHEN 'attended' THEN 6 WHEN 'confirmed' THEN 5 WHEN 'contacted' THEN 4 WHEN 'invited' THEN 3 WHEN 'no_show' THEN 2 WHEN 'declined' THEN 1 ELSE 0 END DESC, ep.created_at, ep.id) AS keep_id,
				ROW_NUMBER() OVER (PARTITION BY ep.event_id, ep.contact_id ORDER BY CASE ep.status WHEN 'attended' THEN 6 WHEN 'confirmed' THEN 5 WHEN 'contacted' THEN 4 WHEN 'invited' THEN 3 WHEN 'no_show' THEN 2 WHEN 'declined' THEN 1 ELSE 0 END DESC, ep.created_at, ep.id) AS rn
			FROM event_participants ep WHERE ep.contact_id IS NOT NULL
		 )
		 UPDATE interactions i SET participant_id=r.keep_id
		 FROM ranked r WHERE i.participant_id=r.id AND r.rn > 1`,
		`WITH ranked AS (
			SELECT ep.id,
				FIRST_VALUE(ep.id) OVER (PARTITION BY ep.event_id, ep.contact_id ORDER BY CASE ep.status WHEN 'attended' THEN 6 WHEN 'confirmed' THEN 5 WHEN 'contacted' THEN 4 WHEN 'invited' THEN 3 WHEN 'no_show' THEN 2 WHEN 'declined' THEN 1 ELSE 0 END DESC, ep.created_at, ep.id) AS keep_id
			FROM event_participants ep WHERE ep.contact_id IS NOT NULL
		 ), entry_ranked AS (
			SELECT ele.id, ele.logbook_id, r.keep_id,
				ROW_NUMBER() OVER (PARTITION BY ele.logbook_id, r.keep_id ORDER BY (ele.participant_id=r.keep_id) DESC, ele.created_at, ele.id) AS rn
			FROM event_logbook_entries ele JOIN ranked r ON r.id=ele.participant_id
		 ), merged AS (
			SELECT ele.logbook_id, r.keep_id,
				STRING_AGG(NULLIF(BTRIM(ele.notes),''), E'\n\n' ORDER BY ele.created_at, ele.id) AS merged_notes
			FROM event_logbook_entries ele JOIN ranked r ON r.id=ele.participant_id
			GROUP BY ele.logbook_id, r.keep_id
		 )
		 UPDATE event_logbook_entries ele SET notes=COALESCE(m.merged_notes,'')
		 FROM entry_ranked er JOIN merged m ON m.logbook_id=er.logbook_id AND m.keep_id=er.keep_id
		 WHERE ele.id=er.id AND er.rn=1`,
		`WITH ranked AS (
			SELECT ep.id, FIRST_VALUE(ep.id) OVER (PARTITION BY ep.event_id, ep.contact_id ORDER BY CASE ep.status WHEN 'attended' THEN 6 WHEN 'confirmed' THEN 5 WHEN 'contacted' THEN 4 WHEN 'invited' THEN 3 WHEN 'no_show' THEN 2 WHEN 'declined' THEN 1 ELSE 0 END DESC, ep.created_at, ep.id) AS keep_id
			FROM event_participants ep WHERE ep.contact_id IS NOT NULL
		 ), entry_ranked AS (
			SELECT ele.id, ROW_NUMBER() OVER (PARTITION BY ele.logbook_id, r.keep_id ORDER BY (ele.participant_id=r.keep_id) DESC, ele.created_at, ele.id) AS rn
			FROM event_logbook_entries ele JOIN ranked r ON r.id=ele.participant_id
		 )
		 DELETE FROM event_logbook_entries ele USING entry_ranked er WHERE ele.id=er.id AND er.rn>1`,
		`WITH ranked AS (
			SELECT ep.id, FIRST_VALUE(ep.id) OVER (PARTITION BY ep.event_id, ep.contact_id ORDER BY CASE ep.status WHEN 'attended' THEN 6 WHEN 'confirmed' THEN 5 WHEN 'contacted' THEN 4 WHEN 'invited' THEN 3 WHEN 'no_show' THEN 2 WHEN 'declined' THEN 1 ELSE 0 END DESC, ep.created_at, ep.id) AS keep_id
			FROM event_participants ep WHERE ep.contact_id IS NOT NULL
		 )
		 UPDATE event_logbook_entries ele SET participant_id=r.keep_id
		 FROM ranked r WHERE ele.participant_id=r.id AND r.id<>r.keep_id`,
		`WITH ranked AS (
			SELECT ep.*,
				FIRST_VALUE(ep.id) OVER (PARTITION BY ep.event_id, ep.contact_id ORDER BY CASE ep.status WHEN 'attended' THEN 6 WHEN 'confirmed' THEN 5 WHEN 'contacted' THEN 4 WHEN 'invited' THEN 3 WHEN 'no_show' THEN 2 WHEN 'declined' THEN 1 ELSE 0 END DESC, ep.created_at, ep.id) AS keep_id,
				ROW_NUMBER() OVER (PARTITION BY ep.event_id, ep.contact_id ORDER BY CASE ep.status WHEN 'attended' THEN 6 WHEN 'confirmed' THEN 5 WHEN 'contacted' THEN 4 WHEN 'invited' THEN 3 WHEN 'no_show' THEN 2 WHEN 'declined' THEN 1 ELSE 0 END DESC, ep.created_at, ep.id) AS rn
			FROM event_participants ep WHERE ep.contact_id IS NOT NULL
		 ), merged AS (
			SELECT keep_id,
				STRING_AGG(NULLIF(BTRIM(notes),''), E'\n\n' ORDER BY created_at, id) FILTER (WHERE rn>1) AS duplicate_notes,
				(ARRAY_AGG(next_action ORDER BY (next_action IS NULL), updated_at DESC, id))[1] AS next_action,
				(ARRAY_AGG(next_action_date ORDER BY (next_action_date IS NULL), next_action_date, id))[1] AS next_action_date,
				(ARRAY_AGG(lead_id ORDER BY (lead_id IS NULL), updated_at DESC, id))[1] AS lead_id,
				(ARRAY_AGG(stage_id ORDER BY (stage_id IS NULL), updated_at DESC, id))[1] AS stage_id,
				BOOL_OR(auto_tag_sync) AS auto_tag_sync,
				MIN(invited_at) AS invited_at, MIN(confirmed_at) AS confirmed_at, MIN(attended_at) AS attended_at,
				MIN(created_at) AS created_at, MAX(updated_at) AS updated_at
			FROM ranked GROUP BY keep_id
		 )
		 UPDATE event_participants ep SET
			notes=CASE WHEN m.duplicate_notes IS NULL THEN ep.notes ELSE NULLIF(CONCAT_WS(E'\n\n',NULLIF(BTRIM(ep.notes),''),m.duplicate_notes),'') END,
			next_action=COALESCE(ep.next_action,m.next_action), next_action_date=COALESCE(ep.next_action_date,m.next_action_date),
			lead_id=COALESCE(ep.lead_id,m.lead_id), stage_id=COALESCE(ep.stage_id,m.stage_id), auto_tag_sync=m.auto_tag_sync,
			invited_at=COALESCE(m.invited_at,ep.invited_at), confirmed_at=COALESCE(m.confirmed_at,ep.confirmed_at), attended_at=COALESCE(m.attended_at,ep.attended_at),
			created_at=m.created_at, updated_at=m.updated_at
		 FROM merged m WHERE ep.id=m.keep_id`,
		`WITH ranked AS (
			SELECT ep.id, ROW_NUMBER() OVER (PARTITION BY ep.event_id, ep.contact_id ORDER BY CASE ep.status WHEN 'attended' THEN 6 WHEN 'confirmed' THEN 5 WHEN 'contacted' THEN 4 WHEN 'invited' THEN 3 WHEN 'no_show' THEN 2 WHEN 'declined' THEN 1 ELSE 0 END DESC, ep.created_at, ep.id) AS rn
			FROM event_participants ep WHERE ep.contact_id IS NOT NULL
		 )
		 DELETE FROM event_participants ep USING ranked r WHERE ep.id=r.id AND r.rn>1`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_event_participants_unique_contact ON event_participants(event_id, contact_id) WHERE contact_id IS NOT NULL`,

		// Repair historical participants assigned to a stage from another event
		// pipeline. Prefer the first stage of the event's own pipeline; otherwise
		// leave the participant explicitly unassigned.
		`WITH replacements AS (
			SELECT ep.id, (
				SELECT eps.id FROM event_pipeline_stages eps
				WHERE eps.pipeline_id=e.pipeline_id ORDER BY eps.position, eps.created_at, eps.id LIMIT 1
			) AS stage_id
			FROM event_participants ep JOIN events e ON e.id=ep.event_id
			WHERE ep.stage_id IS NOT NULL AND NOT EXISTS (
				SELECT 1 FROM event_pipeline_stages current_stage WHERE current_stage.id=ep.stage_id AND current_stage.pipeline_id=e.pipeline_id
			)
		 )
		 UPDATE event_participants ep SET stage_id=r.stage_id, updated_at=NOW()
		 FROM replacements r WHERE ep.id=r.id`,
		`INSERT INTO contacts (id, account_id, jid, phone, name, custom_name, email, source, is_group, created_at, updated_at)
		 SELECT gen_random_uuid(), e.account_id, 'event_' || REPLACE(ep.id::text, '-', '') || '@clarin.local',
			ep.phone, NULLIF(BTRIM(ep.name),''), NULLIF(BTRIM(ep.name),''), ep.email, 'event_migration', FALSE, NOW(), NOW()
		 FROM event_participants ep JOIN events e ON e.id = ep.event_id
		 WHERE ep.contact_id IS NULL
		 ON CONFLICT (account_id, jid) DO NOTHING`,
		`UPDATE event_participants ep SET contact_id = c.id
		 FROM events e JOIN contacts c ON c.account_id = e.account_id
		 WHERE e.id = ep.event_id AND ep.contact_id IS NULL
		   AND c.jid = 'event_' || REPLACE(ep.id::text, '-', '') || '@clarin.local'`,
		// Repeat participant tag migration after participant identities have been
		// linked/consolidated. The earlier pass cannot see legacy rows whose
		// contact_id was NULL. Account correlation prevents historical junction
		// corruption from crossing tenant boundaries.
		`INSERT INTO contact_tags (contact_id, tag_id)
		 SELECT DISTINCT ep.contact_id, pt.tag_id
		 FROM participant_tags pt
		 JOIN event_participants ep ON ep.id=pt.participant_id
		 JOIN events e ON e.id=ep.event_id
		 JOIN contacts c ON c.id=ep.contact_id AND c.account_id=e.account_id
		 JOIN tags t ON t.id=pt.tag_id AND t.account_id=e.account_id
		 WHERE ep.contact_id IS NOT NULL
		 ON CONFLICT DO NOTHING`,
		`DELETE FROM contact_tags ct USING contacts c, tags t
		 WHERE ct.contact_id=c.id AND ct.tag_id=t.id AND c.account_id<>t.account_id`,
		`DELETE FROM participant_tags pt USING event_participants ep, events e, tags t
		 WHERE pt.participant_id=ep.id AND ep.event_id=e.id AND pt.tag_id=t.id AND e.account_id<>t.account_id`,
		`DELETE FROM event_tags et USING events e, tags t
		 WHERE et.event_id=e.id AND et.tag_id=t.id AND e.account_id<>t.account_id`,
		`DELETE FROM chat_tags cht USING chats ch, tags t
		 WHERE cht.chat_id=ch.id AND cht.tag_id=t.id AND ch.account_id<>t.account_id`,
		endEventContactDataMigration,

		// Event membership is participant/contact based. Preserve interaction
		// history on the contact before retiring legacy lead provenance from every
		// participant row. The nullable column remains temporarily for rolling
		// compatibility, but active code never writes it.
		`UPDATE interactions i SET contact_id=ep.contact_id
		 FROM event_participants ep JOIN events e ON e.id=ep.event_id
		 WHERE i.participant_id=ep.id AND i.account_id=e.account_id
		   AND i.contact_id IS NULL AND ep.contact_id IS NOT NULL`,
		`UPDATE event_participants SET lead_id=NULL WHERE lead_id IS NOT NULL`,
		`DROP INDEX IF EXISTS idx_event_participants_auto_sync`,
		`DROP INDEX IF EXISTS idx_event_participants_lead`,
		`CREATE INDEX IF NOT EXISTS idx_event_participants_auto_sync_contact
		 ON event_participants(event_id, contact_id) WHERE auto_tag_sync=TRUE AND contact_id IS NOT NULL`,

		// ─── Dynamics (Interactive Activities) ─────────────────────────────

		`CREATE TABLE IF NOT EXISTS dynamics (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			type TEXT NOT NULL DEFAULT 'scratch_card',
			name TEXT NOT NULL,
			slug TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			config JSONB NOT NULL DEFAULT '{}',
			is_active BOOLEAN NOT NULL DEFAULT FALSE,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			CONSTRAINT uq_dynamics_slug UNIQUE (slug)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_dynamics_account ON dynamics(account_id)`,
		`CREATE INDEX IF NOT EXISTS idx_dynamics_slug ON dynamics(slug)`,

		`CREATE TABLE IF NOT EXISTS dynamic_items (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			dynamic_id UUID NOT NULL REFERENCES dynamics(id) ON DELETE CASCADE,
			image_url TEXT NOT NULL DEFAULT '',
			thought_text TEXT NOT NULL DEFAULT '',
			author TEXT NOT NULL DEFAULT '',
			sort_order INTEGER NOT NULL DEFAULT 0,
			is_active BOOLEAN NOT NULL DEFAULT TRUE,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_dynamic_items_dynamic ON dynamic_items(dynamic_id, sort_order)`,

		// Migrate v1/v2 columns
		`DO $$ BEGIN
			IF EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name='dynamic_items' AND column_name='content') THEN
				ALTER TABLE dynamic_items DROP COLUMN content;
			END IF;
			IF EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name='dynamic_items' AND column_name='caption') THEN
				ALTER TABLE dynamic_items RENAME COLUMN caption TO thought_text;
			END IF;
			IF NOT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name='dynamic_items' AND column_name='thought_text') THEN
				ALTER TABLE dynamic_items ADD COLUMN thought_text TEXT NOT NULL DEFAULT '';
			END IF;
			IF NOT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name='dynamic_items' AND column_name='author') THEN
				ALTER TABLE dynamic_items ADD COLUMN author TEXT NOT NULL DEFAULT '';
			END IF;
		END $$`,

		// Add file_size column to dynamic_items
		`ALTER TABLE dynamic_items ADD COLUMN IF NOT EXISTS file_size BIGINT NOT NULL DEFAULT 0`,

		// Add dynamics permission to Administrador role
		`UPDATE roles SET permissions = array_append(permissions, 'dynamics') WHERE name = 'Administrador' AND NOT ('dynamics' = ANY(permissions))`,

		// ─── Dynamic Options (categories for scratch card items) ──────────
		`CREATE TABLE IF NOT EXISTS dynamic_options (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			dynamic_id UUID NOT NULL REFERENCES dynamics(id) ON DELETE CASCADE,
			name TEXT NOT NULL DEFAULT '',
			emoji TEXT NOT NULL DEFAULT '',
			sort_order INTEGER NOT NULL DEFAULT 0,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_dynamic_options_dynamic ON dynamic_options(dynamic_id, sort_order)`,

		// ─── Dynamic Links (multiple public URLs per dynamic) ─────────────
		`CREATE TABLE IF NOT EXISTS dynamic_links (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			dynamic_id UUID NOT NULL REFERENCES dynamics(id) ON DELETE CASCADE,
			slug TEXT NOT NULL,
			whatsapp_enabled BOOLEAN NOT NULL DEFAULT FALSE,
			whatsapp_message TEXT NOT NULL DEFAULT '',
			is_active BOOLEAN NOT NULL DEFAULT TRUE,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			CONSTRAINT uq_dynamic_links_slug UNIQUE (slug)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_dynamic_links_dynamic ON dynamic_links(dynamic_id)`,
		`CREATE INDEX IF NOT EXISTS idx_dynamic_links_slug ON dynamic_links(slug)`,

		// ─── Dynamic WhatsApp Queue (persistent queue for sending images) ─
		`CREATE TABLE IF NOT EXISTS dynamic_whatsapp_queue (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			dynamic_id UUID NOT NULL REFERENCES dynamics(id) ON DELETE CASCADE,
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			link_id UUID NOT NULL REFERENCES dynamic_links(id) ON DELETE CASCADE,
			phone TEXT NOT NULL,
			item_id UUID NOT NULL REFERENCES dynamic_items(id) ON DELETE CASCADE,
			image_url TEXT NOT NULL DEFAULT '',
			caption TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'pending',
			error_msg TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			sent_at TIMESTAMPTZ
		)`,
		`CREATE INDEX IF NOT EXISTS idx_dynamic_wa_queue_status ON dynamic_whatsapp_queue(status, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_dynamic_wa_queue_account ON dynamic_whatsapp_queue(account_id, status)`,

		// Add option_id column to dynamic_items (nullable FK) — legacy, kept for migration
		`ALTER TABLE dynamic_items ADD COLUMN IF NOT EXISTS option_id UUID REFERENCES dynamic_options(id) ON DELETE SET NULL`,

		// ─── Many-to-many: items ↔ options junction table ───────────────
		`CREATE TABLE IF NOT EXISTS dynamic_item_options (
			item_id UUID NOT NULL REFERENCES dynamic_items(id) ON DELETE CASCADE,
			option_id UUID NOT NULL REFERENCES dynamic_options(id) ON DELETE CASCADE,
			PRIMARY KEY (item_id, option_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_dynamic_item_options_option ON dynamic_item_options(option_id)`,

		// Migrate data from legacy option_id column into junction table
		`INSERT INTO dynamic_item_options (item_id, option_id)
		 SELECT id, option_id FROM dynamic_items WHERE option_id IS NOT NULL
		 ON CONFLICT DO NOTHING`,

		// Add tipo column to dynamic_items
		`ALTER TABLE dynamic_items ADD COLUMN IF NOT EXISTS tipo TEXT NOT NULL DEFAULT ''`,

		// Add extra message fields to dynamic_links
		`ALTER TABLE dynamic_links ADD COLUMN IF NOT EXISTS extra_message_text TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE dynamic_links ADD COLUMN IF NOT EXISTS extra_message_media_url TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE dynamic_links ADD COLUMN IF NOT EXISTS extra_message_media_type TEXT NOT NULL DEFAULT ''`,

		// Add extra message fields to dynamic_whatsapp_queue
		`ALTER TABLE dynamic_whatsapp_queue ADD COLUMN IF NOT EXISTS extra_text TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE dynamic_whatsapp_queue ADD COLUMN IF NOT EXISTS extra_media_url TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE dynamic_whatsapp_queue ADD COLUMN IF NOT EXISTS extra_media_type TEXT NOT NULL DEFAULT ''`,

		// Add start/end dates to dynamic_links
		`ALTER TABLE dynamic_links ADD COLUMN IF NOT EXISTS starts_at TIMESTAMPTZ`,
		`ALTER TABLE dynamic_links ADD COLUMN IF NOT EXISTS ends_at TIMESTAMPTZ`,

		// ─── Dynamic Link Registrations ─────────────────────────────────
		`CREATE TABLE IF NOT EXISTS dynamic_link_registrations (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			link_id UUID NOT NULL REFERENCES dynamic_links(id) ON DELETE CASCADE,
			full_name TEXT NOT NULL,
			phone TEXT NOT NULL,
			age INTEGER NOT NULL DEFAULT 0,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			CONSTRAINT uq_link_phone UNIQUE (link_id, phone)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_dynamic_link_registrations_link ON dynamic_link_registrations(link_id, created_at)`,

		// ─── Dynamic Link: multi-image extras + registration tracking (2026-04) ─
		// Make age nullable (no longer required)
		`ALTER TABLE dynamic_link_registrations ALTER COLUMN age DROP NOT NULL`,
		`ALTER TABLE dynamic_link_registrations ALTER COLUMN age DROP DEFAULT`,
		// Link registrations to global contact/lead + track WA send status
		`ALTER TABLE dynamic_link_registrations ADD COLUMN IF NOT EXISTS contact_id UUID REFERENCES contacts(id) ON DELETE SET NULL`,
		`ALTER TABLE dynamic_link_registrations ADD COLUMN IF NOT EXISTS lead_id UUID REFERENCES leads(id) ON DELETE SET NULL`,
		`CREATE INDEX IF NOT EXISTS idx_dynamic_link_registrations_contact ON dynamic_link_registrations(contact_id) WHERE contact_id IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_dynamic_link_registrations_lead ON dynamic_link_registrations(lead_id) WHERE lead_id IS NOT NULL`,
		`ALTER TABLE dynamic_link_registrations ADD COLUMN IF NOT EXISTS whatsapp_status TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE dynamic_link_registrations ADD COLUMN IF NOT EXISTS whatsapp_error TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE dynamic_link_registrations ADD COLUMN IF NOT EXISTS session_token TEXT`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_dynamic_link_reg_session_token ON dynamic_link_registrations(session_token) WHERE session_token IS NOT NULL`,

		// ─── Share feature (2026-04) ───────────────────────────────────
		// When set, the registration was created as a "share" by another
		// registration (the sharer). NULL = self-registration.
		`ALTER TABLE dynamic_link_registrations ADD COLUMN IF NOT EXISTS shared_by_registration_id UUID REFERENCES dynamic_link_registrations(id) ON DELETE SET NULL`,
		`CREATE INDEX IF NOT EXISTS idx_dynamic_link_reg_shared_by ON dynamic_link_registrations(shared_by_registration_id) WHERE shared_by_registration_id IS NOT NULL`,
		// Replace the strict (link_id, phone) unique constraint with a partial
		// one that only applies to self-registrations. This allows the same
		// phone to receive multiple shared messages.
		`ALTER TABLE dynamic_link_registrations DROP CONSTRAINT IF EXISTS uq_link_phone`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_link_phone_self ON dynamic_link_registrations(link_id, phone) WHERE shared_by_registration_id IS NULL`,

		// Multi-image extras per link (up to 10, each with optional caption)
		`CREATE TABLE IF NOT EXISTS dynamic_link_extra_media (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			link_id UUID NOT NULL REFERENCES dynamic_links(id) ON DELETE CASCADE,
			url TEXT NOT NULL,
			media_type TEXT NOT NULL DEFAULT 'image',
			caption TEXT NOT NULL DEFAULT '',
			sort_order INTEGER NOT NULL DEFAULT 0,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_dynamic_link_extra_media_link ON dynamic_link_extra_media(link_id, sort_order)`,

		// One-shot migration of legacy single-slot extra to the new table
		`INSERT INTO dynamic_link_extra_media (link_id, url, media_type, caption, sort_order)
		 SELECT dl.id, dl.extra_message_media_url,
		        COALESCE(NULLIF(dl.extra_message_media_type,''), 'image'),
		        COALESCE(dl.extra_message_text,''), 0
		 FROM dynamic_links dl
		 WHERE dl.extra_message_media_url <> ''
		   AND NOT EXISTS (
		     SELECT 1 FROM dynamic_link_extra_media dlem WHERE dlem.link_id = dl.id
		   )`,

		// Migrate existing dynamics: create a dynamic_link for each dynamic using its slug
		`INSERT INTO dynamic_links (dynamic_id, slug, is_active)
		 SELECT d.id, d.slug, d.is_active FROM dynamics d
		 WHERE NOT EXISTS (SELECT 1 FROM dynamic_links dl WHERE dl.dynamic_id = d.id)`,

		// ─── Backfill: link orphaned interactions to their lead's contact ──
		`UPDATE interactions i SET contact_id = l.contact_id
		 FROM leads l
		 WHERE i.lead_id = l.id
		   AND i.contact_id IS NULL
		   AND l.contact_id IS NOT NULL`,

		// ─── Google Contacts integration ──
		`ALTER TABLE accounts ADD COLUMN IF NOT EXISTS google_email TEXT`,
		`ALTER TABLE accounts ADD COLUMN IF NOT EXISTS google_access_token TEXT`,
		`ALTER TABLE accounts ADD COLUMN IF NOT EXISTS google_refresh_token TEXT`,
		`ALTER TABLE accounts ADD COLUMN IF NOT EXISTS google_contact_group_id TEXT`,
		`ALTER TABLE accounts ADD COLUMN IF NOT EXISTS google_connected_at TIMESTAMPTZ`,
		`ALTER TABLE accounts ADD COLUMN IF NOT EXISTS google_sync_limit INT DEFAULT 20000`,

		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS google_sync BOOLEAN DEFAULT FALSE`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS google_resource_name TEXT`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS google_synced_at TIMESTAMPTZ`,
		`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS google_sync_error TEXT`,
		`CREATE INDEX IF NOT EXISTS idx_contacts_google_sync ON contacts(account_id) WHERE google_sync = TRUE`,

		`CREATE TABLE IF NOT EXISTS contact_phones (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			contact_id UUID NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
			phone TEXT NOT NULL,
			label TEXT DEFAULT 'mobile',
			created_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_contact_phones_contact_id ON contact_phones(contact_id)`,

		// Contact merge aliases keep old JIDs/phones resolvable after a manual unification.
		`CREATE TABLE IF NOT EXISTS contact_aliases (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			contact_id UUID NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
			alias_type VARCHAR(32) NOT NULL,
			alias_value TEXT NOT NULL,
			normalized_value TEXT NOT NULL,
			source_contact_id UUID,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(account_id, alias_type, normalized_value)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_contact_aliases_contact ON contact_aliases(contact_id)`,
		`CREATE INDEX IF NOT EXISTS idx_contact_aliases_lookup ON contact_aliases(account_id, alias_type, normalized_value)`,
		// Capture every known identity for already-blocked contacts. These rows
		// survive future Contact deletion and are the final outbound safety net.
		`INSERT INTO contact_suppressions (account_id, contact_id, identity_type, normalized_value, reason, created_by)
		 SELECT c.account_id, c.id, 'phone', REGEXP_REPLACE(cp.phone, '[^0-9]', '', 'g'), COALESCE(NULLIF(c.do_not_contact_reason,''),'Migrado desde DNC de contacto'), c.do_not_contact_by
		 FROM contacts c JOIN contact_phones cp ON cp.contact_id=c.id
		 WHERE c.do_not_contact=TRUE AND REGEXP_REPLACE(COALESCE(cp.phone,''), '[^0-9]', '', 'g') <> ''
		 ON CONFLICT (account_id, identity_type, normalized_value) DO UPDATE SET
			contact_id=EXCLUDED.contact_id, reason=EXCLUDED.reason, active=TRUE, updated_at=NOW(), released_at=NULL, released_by=NULL`,
		`INSERT INTO contact_suppressions (account_id, contact_id, identity_type, normalized_value, reason, created_by)
		 SELECT c.account_id, c.id,
			CASE WHEN LOWER(ca.alias_type)='jid' OR ca.alias_value LIKE '%@%' THEN 'jid' ELSE 'phone' END,
			CASE WHEN LOWER(ca.alias_type)='jid' OR ca.alias_value LIKE '%@%' THEN LOWER(BTRIM(ca.alias_value)) ELSE REGEXP_REPLACE(ca.alias_value, '[^0-9]', '', 'g') END,
			COALESCE(NULLIF(c.do_not_contact_reason,''),'Migrado desde DNC de contacto'), c.do_not_contact_by
		 FROM contacts c JOIN contact_aliases ca ON ca.contact_id=c.id
		 WHERE c.do_not_contact=TRUE
		   AND CASE WHEN LOWER(ca.alias_type)='jid' OR ca.alias_value LIKE '%@%' THEN BTRIM(ca.alias_value) <> '' ELSE REGEXP_REPLACE(ca.alias_value, '[^0-9]', '', 'g') <> '' END
		 ON CONFLICT (account_id, identity_type, normalized_value) DO UPDATE SET
			contact_id=EXCLUDED.contact_id, reason=EXCLUDED.reason, active=TRUE, updated_at=NOW(), released_at=NULL, released_by=NULL`,
		`CREATE TABLE IF NOT EXISTS contact_merge_audit (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			keep_contact_id UUID NOT NULL REFERENCES contacts(id) ON DELETE RESTRICT,
			merged_contact_ids UUID[] NOT NULL DEFAULT '{}',
			merged_by UUID REFERENCES users(id) ON DELETE SET NULL,
			summary JSONB NOT NULL DEFAULT '{}',
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_contact_merge_audit_account_created ON contact_merge_audit(account_id, created_at DESC)`,

		// ─── Tasks & Reminders ──
		`CREATE TABLE IF NOT EXISTS tasks (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			created_by UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			assigned_to UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			title TEXT NOT NULL,
			description TEXT DEFAULT '',
			type TEXT NOT NULL DEFAULT 'reminder',
			due_at TIMESTAMPTZ NOT NULL,
			due_end_at TIMESTAMPTZ,
			priority TEXT NOT NULL DEFAULT 'medium',
			status TEXT NOT NULL DEFAULT 'pending',
			completed_at TIMESTAMPTZ,
			completed_by UUID REFERENCES users(id),
			lead_id UUID REFERENCES leads(id) ON DELETE SET NULL,
			event_id UUID REFERENCES events(id) ON DELETE SET NULL,
			program_id UUID REFERENCES programs(id) ON DELETE SET NULL,
			contact_id UUID REFERENCES contacts(id) ON DELETE SET NULL,
			recurrence_rule TEXT DEFAULT '',
			recurrence_parent_id UUID REFERENCES tasks(id) ON DELETE SET NULL,
			reminder_minutes INT,
			notes TEXT DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_tasks_account_assigned_status ON tasks(account_id, assigned_to, status)`,
		`CREATE INDEX IF NOT EXISTS idx_tasks_account_due_at ON tasks(account_id, due_at)`,
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_tasks_account_lead_pending_due ON tasks(account_id, lead_id, due_at) WHERE lead_id IS NOT NULL AND status='pending'`,
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_tasks_account_contact_pending_due ON tasks(account_id, contact_id, due_at) WHERE lead_id IS NULL AND contact_id IS NOT NULL AND status='pending'`,
		`CREATE INDEX IF NOT EXISTS idx_tasks_lead_id ON tasks(lead_id) WHERE lead_id IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_tasks_event_id ON tasks(event_id) WHERE event_id IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_tasks_program_id ON tasks(program_id) WHERE program_id IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_tasks_contact_id ON tasks(contact_id) WHERE contact_id IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_tasks_recurrence_parent ON tasks(recurrence_parent_id) WHERE recurrence_parent_id IS NOT NULL`,

		`CREATE TABLE IF NOT EXISTS task_reminders (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			task_id UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			assigned_to UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			reminder_at TIMESTAMPTZ NOT NULL,
			delivered BOOLEAN DEFAULT FALSE,
			delivered_at TIMESTAMPTZ
		)`,
		`CREATE INDEX IF NOT EXISTS idx_task_reminders_pending ON task_reminders(reminder_at) WHERE delivered = FALSE`,

		// ─── Make due_at optional ──
		`ALTER TABLE tasks ALTER COLUMN due_at DROP NOT NULL`,

		// ─── Subtasks ──
		`CREATE TABLE IF NOT EXISTS subtasks (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			task_id UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			title TEXT NOT NULL DEFAULT '',
			completed BOOLEAN DEFAULT FALSE,
			completed_at TIMESTAMPTZ,
			sort_order INT DEFAULT 0,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_subtasks_task_id ON subtasks(task_id)`,

		// ─── Performance indexes ──
		`CREATE INDEX IF NOT EXISTS idx_tasks_account ON tasks(account_id)`,
		`CREATE INDEX IF NOT EXISTS idx_tasks_lead ON tasks(lead_id) WHERE lead_id IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_tasks_contact ON tasks(contact_id) WHERE contact_id IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_events_account ON events(account_id)`,
		`CREATE INDEX IF NOT EXISTS idx_event_tags_event ON event_tags(event_id)`,
		`CREATE INDEX IF NOT EXISTS idx_contact_tags_contact ON contact_tags(contact_id)`,
		`CREATE INDEX IF NOT EXISTS idx_pipeline_stages_pipeline ON pipeline_stages(pipeline_id)`,

		// ─── Backfill: auto-link contact_id for tasks with lead_id ──
		`UPDATE tasks SET contact_id = l.contact_id FROM leads l WHERE tasks.lead_id = l.id AND tasks.contact_id IS NULL AND l.contact_id IS NOT NULL`,

		// ─── Document Templates ──
		`CREATE TABLE IF NOT EXISTS document_templates (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			canvas_json JSONB NOT NULL DEFAULT '{}',
			thumbnail_url TEXT NOT NULL DEFAULT '',
			page_width DOUBLE PRECISION NOT NULL DEFAULT 210,
			page_height DOUBLE PRECISION NOT NULL DEFAULT 297,
			page_orientation TEXT NOT NULL DEFAULT 'portrait',
			fields_used TEXT[] NOT NULL DEFAULT '{}',
			created_by UUID REFERENCES users(id) ON DELETE SET NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_document_templates_account ON document_templates(account_id)`,
		// Sync monitor: persistent log entries (24h retention, auto-cleanup)
		`CREATE TABLE IF NOT EXISTS sync_monitor_entries (
			id BIGSERIAL PRIMARY KEY,
			source TEXT NOT NULL,
			message TEXT NOT NULL,
			level TEXT NOT NULL DEFAULT 'info',
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`ALTER TABLE sync_monitor_entries ADD COLUMN IF NOT EXISTS integration_instance_id UUID REFERENCES integration_instances(id) ON DELETE SET NULL`,
		`ALTER TABLE sync_monitor_entries ADD COLUMN IF NOT EXISTS account_id UUID REFERENCES accounts(id) ON DELETE SET NULL`,
		`ALTER TABLE sync_monitor_entries ADD COLUMN IF NOT EXISTS entity_type TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE sync_monitor_entries ADD COLUMN IF NOT EXISTS entity_id UUID`,
		`ALTER TABLE sync_monitor_entries ADD COLUMN IF NOT EXISTS kommo_entity_id BIGINT`,
		`ALTER TABLE sync_monitor_entries ADD COLUMN IF NOT EXISTS operation TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE sync_monitor_entries ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE sync_monitor_entries ADD COLUMN IF NOT EXISTS direction TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE sync_monitor_entries ADD COLUMN IF NOT EXISTS duration_ms BIGINT NOT NULL DEFAULT 0`,
		`ALTER TABLE sync_monitor_entries ADD COLUMN IF NOT EXISTS request_count INT NOT NULL DEFAULT 0`,
		`ALTER TABLE sync_monitor_entries ADD COLUMN IF NOT EXISTS batch_size INT NOT NULL DEFAULT 0`,
		`ALTER TABLE sync_monitor_entries ADD COLUMN IF NOT EXISTS details JSONB NOT NULL DEFAULT '{}'::jsonb`,
		`CREATE INDEX IF NOT EXISTS idx_sync_monitor_created_at ON sync_monitor_entries(created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_sync_monitor_source ON sync_monitor_entries(source)`,
		`CREATE INDEX IF NOT EXISTS idx_sync_monitor_instance_created ON sync_monitor_entries(integration_instance_id, created_at DESC) WHERE integration_instance_id IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_sync_monitor_instance_source_created ON sync_monitor_entries(integration_instance_id, source, created_at DESC) WHERE integration_instance_id IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_sync_monitor_account_created ON sync_monitor_entries(account_id, created_at DESC) WHERE account_id IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_sync_monitor_status_created ON sync_monitor_entries(status, created_at DESC) WHERE status <> ''`,
		`CREATE INDEX IF NOT EXISTS idx_sync_monitor_details_gin ON sync_monitor_entries USING GIN(details)`,

		`CREATE TABLE IF NOT EXISTS csv_import_logs (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			uploaded_by UUID,
			import_type VARCHAR(32) NOT NULL DEFAULT 'leads',
			source VARCHAR(50) NOT NULL DEFAULT 'csv',
			file_name TEXT NOT NULL DEFAULT '',
			total_rows INT NOT NULL DEFAULT 0,
			created_count INT NOT NULL DEFAULT 0,
			updated_count INT NOT NULL DEFAULT 0,
			existing_count INT NOT NULL DEFAULT 0,
			skipped_count INT NOT NULL DEFAULT 0,
			duplicate_count INT NOT NULL DEFAULT 0,
			error_count INT NOT NULL DEFAULT 0,
			new_contacts_count INT NOT NULL DEFAULT 0,
			details JSONB NOT NULL DEFAULT '{}'::jsonb,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_csv_import_logs_account_created ON csv_import_logs(account_id, created_at DESC)`,

		// Three-way merge baseline for tag sync (Clarin ↔ Kommo)
		`ALTER TABLE leads ADD COLUMN IF NOT EXISTS kommo_synced_tags TEXT[] DEFAULT '{}'`,
		// Bootstrap: initialize baseline from current tags for existing Kommo-linked leads
		`UPDATE leads SET kommo_synced_tags = COALESCE(tags, '{}') WHERE kommo_id IS NOT NULL AND (kommo_synced_tags IS NULL OR kommo_synced_tags = '{}')`,

		// ── Event participant personal data fields ─────────────────────
		`ALTER TABLE event_participants ADD COLUMN IF NOT EXISTS company VARCHAR(255)`,
		`ALTER TABLE event_participants ADD COLUMN IF NOT EXISTS dni VARCHAR(50)`,
		`ALTER TABLE event_participants ADD COLUMN IF NOT EXISTS birth_date DATE`,
		`ALTER TABLE event_participants ADD COLUMN IF NOT EXISTS address TEXT`,
		`ALTER TABLE event_participants ADD COLUMN IF NOT EXISTS distrito VARCHAR(255)`,
		`ALTER TABLE event_participants ADD COLUMN IF NOT EXISTS ocupacion VARCHAR(255)`,

		// ── Custom field definitions ─────────────────────
		`CREATE TABLE IF NOT EXISTS custom_field_definitions (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			name VARCHAR(255) NOT NULL,
			slug VARCHAR(255) NOT NULL,
			field_type VARCHAR(50) NOT NULL CHECK(field_type IN ('text','number','date','select','multi_select','checkbox','email','phone','url','currency')),
			config JSONB NOT NULL DEFAULT '{}',
			is_required BOOLEAN NOT NULL DEFAULT FALSE,
			default_value TEXT,
			sort_order INTEGER NOT NULL DEFAULT 0,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(account_id, slug)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_cfd_account ON custom_field_definitions(account_id, sort_order)`,

		// ── Custom field values ─────────────────────
		`CREATE TABLE IF NOT EXISTS custom_field_values (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			field_id UUID NOT NULL REFERENCES custom_field_definitions(id) ON DELETE CASCADE,
			contact_id UUID NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
			value_text TEXT,
			value_number NUMERIC(18,4),
			value_date TIMESTAMPTZ,
			value_bool BOOLEAN,
			value_json JSONB,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(field_id, contact_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_cfv_contact ON custom_field_values(contact_id)`,
		`CREATE INDEX IF NOT EXISTS idx_cfv_field ON custom_field_values(field_id)`,
		`CREATE INDEX IF NOT EXISTS idx_cfv_text ON custom_field_values(field_id, value_text) WHERE value_text IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_cfv_number ON custom_field_values(field_id, value_number) WHERE value_number IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_cfv_date ON custom_field_values(field_id, value_date) WHERE value_date IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_cfv_bool ON custom_field_values(field_id, value_bool) WHERE value_bool IS NOT NULL`,

		// ─── Programs: dual type (course | event) ──────────────────────────
		`ALTER TABLE programs ADD COLUMN IF NOT EXISTS type VARCHAR(20) NOT NULL DEFAULT 'course'`,
		`ALTER TABLE programs ADD COLUMN IF NOT EXISTS pipeline_id UUID REFERENCES event_pipelines(id) ON DELETE SET NULL`,
		`ALTER TABLE programs ADD COLUMN IF NOT EXISTS tag_formula TEXT DEFAULT ''`,
		`ALTER TABLE programs ADD COLUMN IF NOT EXISTS tag_formula_mode VARCHAR(10) DEFAULT 'OR'`,
		`ALTER TABLE programs ADD COLUMN IF NOT EXISTS tag_formula_type VARCHAR(20) DEFAULT 'simple'`,
		`ALTER TABLE programs ADD COLUMN IF NOT EXISTS event_date TIMESTAMPTZ`,
		`ALTER TABLE programs ADD COLUMN IF NOT EXISTS event_end TIMESTAMPTZ`,
		`ALTER TABLE programs ADD COLUMN IF NOT EXISTS location TEXT`,
		`CREATE INDEX IF NOT EXISTS idx_programs_type ON programs(type)`,
		`ALTER TABLE program_participants ADD COLUMN IF NOT EXISTS stage_id UUID REFERENCES event_pipeline_stages(id) ON DELETE SET NULL`,
		`ALTER TABLE program_participants ADD COLUMN IF NOT EXISTS auto_tag_sync BOOLEAN DEFAULT FALSE`,
		`CREATE INDEX IF NOT EXISTS idx_program_participants_stage ON program_participants(stage_id)`,

		// ─── Programs: course health, goals, transfer and bitacora ─────────
		`ALTER TABLE program_participants ADD COLUMN IF NOT EXISTS dropped_at DATE`,
		`ALTER TABLE program_participants ALTER COLUMN status SET DEFAULT 'active'`,
		`UPDATE program_participants SET status = 'active' WHERE status IS NULL OR status IN ('', 'enrolled')`,
		`ALTER TABLE program_participants ADD COLUMN IF NOT EXISTS drop_reason TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE program_participants ADD COLUMN IF NOT EXISTS drop_notes TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE program_participants ADD COLUMN IF NOT EXISTS completed_at DATE`,
		`ALTER TABLE program_participants ADD COLUMN IF NOT EXISTS transferred_to_level TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE program_participants ADD COLUMN IF NOT EXISTS transferred_at TIMESTAMPTZ`,
		`CREATE INDEX IF NOT EXISTS idx_program_participants_status ON program_participants(program_id, status)`,
		`CREATE INDEX IF NOT EXISTS idx_program_participants_roster_window ON program_participants(program_id, status, enrolled_at, dropped_at, completed_at, id)`,
		`CREATE INDEX IF NOT EXISTS idx_program_participants_transfer ON program_participants(program_id) WHERE transferred_to_level <> ''`,
		// Enrollment is a business calendar day in Lima, not an instant. Historical
		// automatic values are converted through Lima; explicit UTC-midnight date
		// corrections retain their written day.
		`DO $$
		DECLARE current_type TEXT;
		BEGIN
			SELECT data_type INTO current_type
			FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = 'program_participants' AND column_name = 'enrolled_at';
			IF current_type IS NOT NULL AND current_type <> 'date' THEN
				ALTER TABLE program_participants ALTER COLUMN enrolled_at DROP DEFAULT;
				ALTER TABLE program_participants ALTER COLUMN enrolled_at TYPE DATE USING (
					CASE
						WHEN (enrolled_at AT TIME ZONE 'UTC')::time = TIME '00:00:00' THEN (enrolled_at AT TIME ZONE 'UTC')::date
						ELSE (enrolled_at AT TIME ZONE 'America/Lima')::date
					END
				);
			END IF;
			ALTER TABLE program_participants ALTER COLUMN enrolled_at
				SET DEFAULT ((CURRENT_TIMESTAMP AT TIME ZONE 'America/Lima')::date);
		END $$`,
		// Withdrawal and completion are the first calendar day outside the
		// participation window. Preserve the Lima calendar day from historical
		// timestamps while removing the obsolete time component.
		`DO $$
		DECLARE dropped_type TEXT;
		DECLARE completed_type TEXT;
		BEGIN
			SELECT data_type INTO dropped_type
			FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = 'program_participants' AND column_name = 'dropped_at';
			IF dropped_type IS NOT NULL AND dropped_type <> 'date' THEN
				ALTER TABLE program_participants ALTER COLUMN dropped_at TYPE DATE
				USING ((dropped_at AT TIME ZONE 'America/Lima')::date);
			END IF;

			SELECT data_type INTO completed_type
			FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = 'program_participants' AND column_name = 'completed_at';
			IF completed_type IS NOT NULL AND completed_type <> 'date' THEN
				ALTER TABLE program_participants ALTER COLUMN completed_at TYPE DATE
				USING ((completed_at AT TIME ZONE 'America/Lima')::date);
			END IF;
		END $$`,
		`ALTER TABLE interactions ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ`,
		`UPDATE interactions SET updated_at = created_at WHERE updated_at IS NULL`,
		`ALTER TABLE interactions ALTER COLUMN updated_at SET DEFAULT NOW()`,
		`ALTER TABLE interactions ALTER COLUMN updated_at SET NOT NULL`,
		`ALTER TABLE interactions ADD COLUMN IF NOT EXISTS updated_by UUID REFERENCES users(id) ON DELETE SET NULL`,
		`ALTER TABLE interactions ADD COLUMN IF NOT EXISTS is_pinned BOOLEAN NOT NULL DEFAULT FALSE`,
		`ALTER TABLE interactions ADD COLUMN IF NOT EXISTS pinned_at TIMESTAMPTZ`,
		`ALTER TABLE interactions ADD COLUMN IF NOT EXISTS pinned_by UUID REFERENCES users(id) ON DELETE SET NULL`,
		`CREATE INDEX IF NOT EXISTS idx_interactions_contact_pinned ON interactions(account_id, contact_id, is_pinned DESC, pinned_at DESC, created_at DESC)`,
		`ALTER TABLE program_sessions ADD COLUMN IF NOT EXISTS session_type TEXT NOT NULL DEFAULT 'regular'`,
		`CREATE INDEX IF NOT EXISTS idx_program_sessions_type ON program_sessions(program_id, session_type)`,

		// ─── Programs: reusable class plans, ordered topics and instructors ──
		// Every association carries account_id and uses composite foreign keys so
		// globally valid IDs can never be joined across cuentas.
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_programs_account_id ON programs(account_id, id)`,
		`CREATE TABLE IF NOT EXISTS courses (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			name VARCHAR(255) NOT NULL,
			description TEXT,
			status VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_courses_account_id ON courses(account_id, id)`,
		`CREATE INDEX IF NOT EXISTS idx_courses_account_status_name ON courses(account_id, status, name)`,
		`CREATE TABLE IF NOT EXISTS course_topics (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			course_id UUID NOT NULL,
			title VARCHAR(255) NOT NULL,
			description TEXT,
			status VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),
			position INT NOT NULL DEFAULT 0,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			CONSTRAINT course_topics_account_course_fkey FOREIGN KEY (account_id, course_id)
				REFERENCES courses(account_id, id) ON DELETE CASCADE
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_course_topics_account_id ON course_topics(account_id, id)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_course_topics_account_course_id ON course_topics(account_id, course_id, id)`,
		`CREATE INDEX IF NOT EXISTS idx_course_topics_course_order ON course_topics(account_id, course_id, status, position)`,
		`CREATE TABLE IF NOT EXISTS program_courses (
			account_id UUID NOT NULL,
			program_id UUID NOT NULL,
			course_id UUID NOT NULL,
			position INT NOT NULL DEFAULT 0,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (account_id, program_id, course_id),
			CONSTRAINT program_courses_account_program_fkey FOREIGN KEY (account_id, program_id)
				REFERENCES programs(account_id, id) ON DELETE CASCADE,
			CONSTRAINT program_courses_account_course_fkey FOREIGN KEY (account_id, course_id)
				REFERENCES courses(account_id, id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_program_courses_program_order ON program_courses(account_id, program_id, position)`,
		`CREATE INDEX IF NOT EXISTS idx_program_courses_course ON program_courses(account_id, course_id)`,
		`CREATE TABLE IF NOT EXISTS program_instructors (
			account_id UUID NOT NULL,
			program_id UUID NOT NULL,
			contact_id UUID NOT NULL,
			position INT NOT NULL DEFAULT 0,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (account_id, program_id, contact_id),
			CONSTRAINT program_instructors_account_program_fkey FOREIGN KEY (account_id, program_id)
				REFERENCES programs(account_id, id) ON DELETE CASCADE,
			CONSTRAINT program_instructors_account_contact_fkey FOREIGN KEY (account_id, contact_id)
				REFERENCES contacts(account_id, id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_program_instructors_program_order ON program_instructors(account_id, program_id, position)`,
		`CREATE INDEX IF NOT EXISTS idx_program_instructors_contact ON program_instructors(account_id, contact_id)`,
		`ALTER TABLE program_sessions ADD COLUMN IF NOT EXISTS account_id UUID`,
		`UPDATE program_sessions ps
		 SET account_id = p.account_id
		 FROM programs p
		 WHERE ps.program_id = p.id AND ps.account_id IS NULL`,
		`ALTER TABLE program_sessions ALTER COLUMN account_id SET NOT NULL`,
		`ALTER TABLE program_sessions ADD COLUMN IF NOT EXISTS course_topic_id UUID`,
		`DO $$ BEGIN
			IF NOT EXISTS (
				SELECT 1 FROM pg_constraint
				WHERE conname = 'program_sessions_account_program_fkey'
				  AND conrelid = 'program_sessions'::regclass
			) THEN
				ALTER TABLE program_sessions
					ADD CONSTRAINT program_sessions_account_program_fkey
					FOREIGN KEY (account_id, program_id) REFERENCES programs(account_id, id) ON DELETE CASCADE;
			END IF;
		END $$`,
		`DO $$ BEGIN
			IF EXISTS (
				SELECT 1 FROM pg_constraint
				WHERE conname = 'program_sessions_course_topic_fkey'
				  AND conrelid = 'program_sessions'::regclass
				  AND pg_get_constraintdef(oid) NOT LIKE 'FOREIGN KEY (account_id, course_topic_id)%'
			) THEN
				ALTER TABLE program_sessions DROP CONSTRAINT program_sessions_course_topic_fkey;
			END IF;
			IF NOT EXISTS (
				SELECT 1 FROM pg_constraint
				WHERE conname = 'program_sessions_course_topic_fkey'
				  AND conrelid = 'program_sessions'::regclass
			) THEN
				ALTER TABLE program_sessions
					ADD CONSTRAINT program_sessions_course_topic_fkey
					FOREIGN KEY (account_id, course_topic_id) REFERENCES course_topics(account_id, id)
					ON DELETE SET NULL (course_topic_id);
			END IF;
		END $$`,
		`CREATE INDEX IF NOT EXISTS idx_program_sessions_course_topic ON program_sessions(course_topic_id, account_id) WHERE course_topic_id IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_program_sessions_account_program_date ON program_sessions(account_id, program_id, date, start_time, created_at, id)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_program_sessions_account_id ON program_sessions(account_id, id)`,
		`CREATE TABLE IF NOT EXISTS program_session_observations (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			session_id UUID NOT NULL,
			notes TEXT NOT NULL,
			created_by UUID REFERENCES users(id) ON DELETE SET NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
			is_pinned BOOLEAN NOT NULL DEFAULT FALSE,
			pinned_at TIMESTAMPTZ,
			pinned_by UUID REFERENCES users(id) ON DELETE SET NULL,
			CONSTRAINT program_session_observations_account_session_fkey
				FOREIGN KEY (account_id, session_id) REFERENCES program_sessions(account_id, id) ON DELETE CASCADE,
			CONSTRAINT program_session_observations_notes_check
				CHECK (char_length(BTRIM(notes)) BETWEEN 1 AND 4000)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_program_session_observations_order
			ON program_session_observations(account_id, session_id, is_pinned DESC, pinned_at DESC, created_at DESC, id DESC)`,
		`CREATE TABLE IF NOT EXISTS program_session_topics (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			session_id UUID NOT NULL,
			kind TEXT NOT NULL CHECK (kind IN ('course', 'free')),
			course_id UUID,
			course_topic_id UUID,
			course_name_snapshot TEXT,
			topic_title_snapshot VARCHAR(255) NOT NULL,
			position INT NOT NULL DEFAULT 0,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			CONSTRAINT program_session_topics_shape_check CHECK (
				(kind = 'course' AND course_id IS NOT NULL AND course_topic_id IS NOT NULL)
				OR (kind = 'free' AND course_id IS NULL AND course_topic_id IS NULL)
			),
			CONSTRAINT program_session_topics_account_session_fkey
				FOREIGN KEY (account_id, session_id) REFERENCES program_sessions(account_id, id) ON DELETE CASCADE,
			CONSTRAINT program_session_topics_account_course_fkey
				FOREIGN KEY (account_id, course_id) REFERENCES courses(account_id, id),
			CONSTRAINT program_session_topics_account_course_topic_fkey
				FOREIGN KEY (account_id, course_id, course_topic_id)
				REFERENCES course_topics(account_id, course_id, id)
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_program_session_topics_course ON program_session_topics(account_id, session_id, course_id) WHERE kind = 'course'`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_program_session_topics_free ON program_session_topics(account_id, session_id) WHERE kind = 'free'`,
		`CREATE INDEX IF NOT EXISTS idx_program_session_topics_topic ON program_session_topics(account_id, course_topic_id) WHERE course_topic_id IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_program_session_topics_session_order ON program_session_topics(account_id, session_id, position)`,
		`INSERT INTO program_session_topics (
			account_id, session_id, kind, course_id, course_topic_id,
			course_name_snapshot, topic_title_snapshot, position, created_at
		)
		SELECT ps.account_id, ps.id,
		       CASE WHEN ps.course_topic_id IS NULL THEN 'free' ELSE 'course' END,
		       ct.course_id, ps.course_topic_id, c.name,
		       COALESCE(NULLIF(BTRIM(ps.topic), ''), ct.title), 0, ps.created_at
		FROM program_sessions ps
		LEFT JOIN course_topics ct ON ct.account_id = ps.account_id AND ct.id = ps.course_topic_id
		LEFT JOIN courses c ON c.account_id = ps.account_id AND c.id = ct.course_id
		WHERE COALESCE(NULLIF(BTRIM(ps.topic), ''), ct.title) IS NOT NULL
		  AND NOT EXISTS (
			SELECT 1 FROM program_session_topics existing
			WHERE existing.account_id = ps.account_id AND existing.session_id = ps.id
		  )
		ON CONFLICT DO NOTHING`,
		`ALTER TABLE program_sessions ADD COLUMN IF NOT EXISTS title VARCHAR(255)`,
		`WITH ranked_sessions AS (
			SELECT id,
			       ROW_NUMBER() OVER (
				PARTITION BY program_id
				ORDER BY date ASC,
				         NULLIF(BTRIM(start_time), '') ASC NULLS LAST,
				         created_at ASC NULLS LAST,
				         id ASC
			       ) AS ordinal
			FROM program_sessions
		)
		UPDATE program_sessions ps
		SET title = LEFT(
			COALESCE(
				NULLIF(BTRIM((
					SELECT pst.topic_title_snapshot
					FROM program_session_topics pst
					WHERE pst.account_id = ps.account_id
					  AND pst.session_id = ps.id
					  AND pst.position = 0
					ORDER BY pst.created_at ASC, pst.id ASC
					LIMIT 1
				)), ''),
				NULLIF(BTRIM(ps.topic), ''),
				'Sesión ' || ranked.ordinal::text
			),
			255
		)
		FROM ranked_sessions ranked
		WHERE ranked.id = ps.id
		  AND (ps.title IS NULL OR BTRIM(ps.title) = '')`,
		`ALTER TABLE program_sessions ALTER COLUMN title SET NOT NULL`,
		`DO $$ BEGIN
			IF NOT EXISTS (
				SELECT 1 FROM pg_constraint
				WHERE conname = 'program_sessions_title_length_check'
				  AND conrelid = 'program_sessions'::regclass
			) THEN
				ALTER TABLE program_sessions
					ADD CONSTRAINT program_sessions_title_length_check
					CHECK (char_length(BTRIM(title)) BETWEEN 1 AND 255);
			END IF;
		END $$`,
		`ALTER TABLE program_attendance ADD COLUMN IF NOT EXISTS instructor_status TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE program_attendance ADD COLUMN IF NOT EXISTS instructor_notes TEXT NOT NULL DEFAULT ''`,
		`CREATE INDEX IF NOT EXISTS idx_program_attendance_status ON program_attendance(session_id, status)`,
		`DROP INDEX IF EXISTS idx_program_attendance_instructor_status`,
		// Session dates represent calendar days. Existing values were written at
		// UTC midnight, so preserve their UTC day while removing timezone math.
		`DO $$ BEGIN
			IF EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'program_sessions' AND column_name = 'date' AND data_type <> 'date') THEN
				ALTER TABLE program_sessions ALTER COLUMN date TYPE DATE USING (date AT TIME ZONE 'UTC')::date;
			END IF;
		END $$`,
		`CREATE TABLE IF NOT EXISTS program_goals (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			program_id UUID REFERENCES programs(id) ON DELETE CASCADE,
			attendance_goal_percent INT NOT NULL DEFAULT 80,
			transfer_goal_percent INT NOT NULL DEFAULT 70,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_program_goals_global ON program_goals(account_id) WHERE program_id IS NULL`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_program_goals_program ON program_goals(account_id, program_id) WHERE program_id IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_program_goals_program ON program_goals(program_id) WHERE program_id IS NOT NULL`,
		`CREATE TABLE IF NOT EXISTS program_participant_notes (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			program_id UUID NOT NULL REFERENCES programs(id) ON DELETE CASCADE,
			participant_id UUID NOT NULL REFERENCES program_participants(id) ON DELETE CASCADE,
			contact_id UUID NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
			session_id UUID REFERENCES program_sessions(id) ON DELETE SET NULL,
			type TEXT NOT NULL DEFAULT 'note',
			note TEXT NOT NULL DEFAULT '',
			outcome TEXT NOT NULL DEFAULT '',
			follow_up_at TIMESTAMPTZ,
			created_by UUID REFERENCES users(id) ON DELETE SET NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_program_notes_account_created ON program_participant_notes(account_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_program_notes_program_created ON program_participant_notes(program_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_program_notes_participant_created ON program_participant_notes(participant_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_program_notes_session ON program_participant_notes(session_id) WHERE session_id IS NOT NULL`,

		// Attendance observations are contact interactions with a structured,
		// account-scoped source. The source IDs allow idempotent upserts while
		// source_label preserves the origin if a program is later removed.
		`ALTER TABLE interactions ADD COLUMN IF NOT EXISTS program_id UUID REFERENCES programs(id) ON DELETE SET NULL`,
		`ALTER TABLE interactions ADD COLUMN IF NOT EXISTS program_session_id UUID REFERENCES program_sessions(id) ON DELETE SET NULL`,
		`ALTER TABLE interactions ADD COLUMN IF NOT EXISTS program_participant_id UUID REFERENCES program_participants(id) ON DELETE SET NULL`,
		`ALTER TABLE interactions ADD COLUMN IF NOT EXISTS source_label TEXT NOT NULL DEFAULT ''`,
		`DROP INDEX IF EXISTS uq_interactions_program_attendance`,
		`DROP INDEX IF EXISTS idx_interactions_program_source`,
		`CREATE INDEX IF NOT EXISTS idx_interactions_program_source ON interactions(account_id, program_id, program_session_id, program_participant_id, created_at DESC) WHERE type = 'attendance'`,
		`INSERT INTO interactions (account_id, contact_id, type, notes, program_id, program_session_id, program_participant_id, source_label, created_at)
		 SELECT p.account_id, pp.contact_id, 'attendance', BTRIM(pa.notes), p.id, ps.id, pp.id,
		        CONCAT(p.name, ' · ', ps.title, ' · ', TO_CHAR(ps.date, 'DD/MM/YYYY')),
		        COALESCE(pa.updated_at, pa.created_at, NOW())
		 FROM program_attendance pa
		 JOIN program_sessions ps ON ps.id = pa.session_id
		 JOIN programs p ON p.id = ps.program_id AND p.account_id = ps.account_id
		 JOIN program_participants pp ON pp.id = pa.participant_id AND pp.program_id = p.id
		 WHERE BTRIM(COALESCE(pa.notes, '')) <> ''
		   AND NOT EXISTS (
			SELECT 1 FROM interactions existing
			WHERE existing.account_id = p.account_id
			  AND existing.type = 'attendance'
			  AND existing.program_session_id = ps.id
			  AND existing.program_participant_id = pp.id
		   )`,
		`UPDATE program_attendance SET status = 'absent' WHERE status = 'excused'`,
		programAttendanceStatusConstraintMigration,

		// ─── Kommo Push Outbox: batched, coalesced push worker ─────────────
		// Enables bulk PATCH to Kommo (up to 250 items/req) with coalescing
		// by (entity_id, operation) via unique partial index.
		`CREATE TABLE IF NOT EXISTS kommo_push_outbox (
			id UUID PRIMARY KEY,
			integration_instance_id UUID REFERENCES integration_instances(id) ON DELETE SET NULL,
			account_id UUID NOT NULL,
			operation TEXT NOT NULL,
			entity_id UUID NOT NULL,
			kommo_entity_id BIGINT NOT NULL,
			payload JSONB NOT NULL DEFAULT '{}'::jsonb,
			enqueued_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			processing_started_at TIMESTAMPTZ,
			attempts INT NOT NULL DEFAULT 0,
			last_error TEXT
		)`,
		`ALTER TABLE kommo_push_outbox ADD COLUMN IF NOT EXISTS integration_instance_id UUID REFERENCES integration_instances(id) ON DELETE SET NULL`,
		`DROP INDEX IF EXISTS uq_kommo_outbox_pending`,
		`CREATE INDEX IF NOT EXISTS idx_kommo_outbox_instance_pending ON kommo_push_outbox(integration_instance_id, operation, enqueued_at) WHERE processing_started_at IS NULL`,
		`CREATE INDEX IF NOT EXISTS idx_kommo_outbox_pending ON kommo_push_outbox(operation, enqueued_at) WHERE processing_started_at IS NULL`,
		`CREATE INDEX IF NOT EXISTS idx_kommo_outbox_processing ON kommo_push_outbox(processing_started_at) WHERE processing_started_at IS NOT NULL`,

		// ─── WhatsApp Cloud API: safe infrastructure, no paid sends by default ──
		`ALTER TABLE chats ADD COLUMN IF NOT EXISTS last_inbound_at TIMESTAMPTZ`,
		`ALTER TABLE chats ADD COLUMN IF NOT EXISTS last_outbound_at TIMESTAMPTZ`,
		`ALTER TABLE chats ADD COLUMN IF NOT EXISTS customer_service_window_expires_at TIMESTAMPTZ`,
		`ALTER TABLE chats ADD COLUMN IF NOT EXISTS last_message_provider VARCHAR(50) NOT NULL DEFAULT 'whatsapp_web'`,
		// Chats predating Cloud API keep the historical account-wide WhatsApp Web
		// identity. Each official Cloud number receives its own channel key so the
		// same Contact can have one QR chat and one API chat without either row
		// stealing the other's device_id.
		`ALTER TABLE chats ADD COLUMN IF NOT EXISTS channel_key VARCHAR(150) NOT NULL DEFAULT 'whatsapp_web'`,
		`UPDATE chats c
		 SET channel_key = CASE
		   WHEN d.provider = 'whatsapp_cloud_api' THEN 'whatsapp_cloud_api:' || d.id::text
		   ELSE 'whatsapp_web'
		 END
		 FROM devices d
		 WHERE c.device_id = d.id
		   AND c.channel_key = 'whatsapp_web'
		   AND d.provider = 'whatsapp_cloud_api'`,
		`ALTER TABLE chats DROP CONSTRAINT IF EXISTS chats_account_id_jid_key`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_chats_account_channel_jid ON chats(account_id, channel_key, jid)`,
		`CREATE INDEX IF NOT EXISTS idx_chats_account_channel_activity ON chats(account_id, channel_key, last_message_at DESC)`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS provider VARCHAR(50) NOT NULL DEFAULT 'whatsapp_web'`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS template_name VARCHAR(255)`,
		`CREATE INDEX IF NOT EXISTS idx_chats_service_window ON chats(account_id, customer_service_window_expires_at) WHERE customer_service_window_expires_at IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_messages_provider ON messages(account_id, provider)`,

		`CREATE TABLE IF NOT EXISTS whatsapp_message_templates (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			device_id UUID REFERENCES devices(id) ON DELETE SET NULL,
			name VARCHAR(255) NOT NULL,
			language VARCHAR(20) NOT NULL DEFAULT 'es',
			category VARCHAR(50) NOT NULL DEFAULT 'UTILITY',
			status VARCHAR(50) NOT NULL DEFAULT 'draft',
			components JSONB NOT NULL DEFAULT '[]'::jsonb,
			meta_template_id VARCHAR(255),
			rejection_reason TEXT,
			last_synced_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(account_id, name, language)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_whatsapp_templates_account_status ON whatsapp_message_templates(account_id, status)`,
		`CREATE INDEX IF NOT EXISTS idx_whatsapp_templates_device ON whatsapp_message_templates(device_id) WHERE device_id IS NOT NULL`,
		`ALTER TABLE whatsapp_message_templates DROP CONSTRAINT IF EXISTS whatsapp_message_templates_account_id_name_language_key`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_whatsapp_templates_channel_name_language
		 ON whatsapp_message_templates(account_id, device_id, name, language)
		 WHERE device_id IS NOT NULL`,

		`CREATE TABLE IF NOT EXISTS whatsapp_webhook_events (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID REFERENCES accounts(id) ON DELETE SET NULL,
			device_id UUID REFERENCES devices(id) ON DELETE SET NULL,
			phone_number_id VARCHAR(100) NOT NULL DEFAULT '',
			event_id VARCHAR(255) NOT NULL,
			event_type VARCHAR(100) NOT NULL,
			payload JSONB NOT NULL DEFAULT '{}'::jsonb,
			processed BOOLEAN NOT NULL DEFAULT FALSE,
			error_message TEXT,
			received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(event_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_whatsapp_webhook_events_account ON whatsapp_webhook_events(account_id, received_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_whatsapp_webhook_events_device ON whatsapp_webhook_events(device_id, received_at DESC) WHERE device_id IS NOT NULL`,

		// One encrypted business token per official channel. The encryption key is
		// runtime configuration and never stored in PostgreSQL.
		`CREATE TABLE IF NOT EXISTS whatsapp_cloud_credentials (
			device_id UUID PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			access_token_encrypted BYTEA NOT NULL,
			token_expires_at TIMESTAMPTZ,
			granted_scopes TEXT[] NOT NULL DEFAULT ARRAY[]::TEXT[],
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			CONSTRAINT whatsapp_cloud_credentials_account_device_fkey
				FOREIGN KEY (account_id, device_id) REFERENCES devices(account_id, id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_whatsapp_cloud_credentials_account ON whatsapp_cloud_credentials(account_id)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_devices_cloud_phone_number_id
		 ON devices(phone_number_id)
		 WHERE provider = 'whatsapp_cloud_api' AND phone_number_id IS NOT NULL`,

		`CREATE TABLE IF NOT EXISTS whatsapp_opt_ins (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			contact_id UUID,
			phone VARCHAR(30) NOT NULL,
			source VARCHAR(50) NOT NULL,
			proof_note TEXT NOT NULL DEFAULT '',
			consented_at TIMESTAMPTZ NOT NULL,
			revoked_at TIMESTAMPTZ,
			created_by UUID REFERENCES users(id) ON DELETE SET NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			CONSTRAINT whatsapp_opt_ins_contact_fkey
				FOREIGN KEY (account_id, contact_id)
				REFERENCES contacts(account_id, id) ON DELETE SET NULL (contact_id),
			UNIQUE(account_id, phone)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_whatsapp_opt_ins_active
		 ON whatsapp_opt_ins(account_id, phone) WHERE revoked_at IS NULL`,

		`CREATE TABLE IF NOT EXISTS bot_flows (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			name VARCHAR(255) NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			channel VARCHAR(50) NOT NULL DEFAULT 'whatsapp',
			trigger_type VARCHAR(100) NOT NULL DEFAULT 'message_received',
			trigger_config JSONB NOT NULL DEFAULT '{}'::jsonb,
			graph JSONB NOT NULL DEFAULT '{"nodes":[],"edges":[]}'::jsonb,
			is_active BOOLEAN NOT NULL DEFAULT FALSE,
			is_published BOOLEAN NOT NULL DEFAULT FALSE,
			draft_version INT NOT NULL DEFAULT 1,
			published_version INT NOT NULL DEFAULT 0,
			execution_count INT NOT NULL DEFAULT 0,
			last_triggered_at TIMESTAMPTZ,
			published_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_bot_flows_account ON bot_flows(account_id, updated_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_bot_flows_active ON bot_flows(account_id, channel, trigger_type) WHERE is_active = TRUE AND is_published = TRUE`,

		`CREATE TABLE IF NOT EXISTS bot_flow_versions (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			flow_id UUID NOT NULL REFERENCES bot_flows(id) ON DELETE CASCADE,
			version INT NOT NULL,
			graph JSONB NOT NULL DEFAULT '{}'::jsonb,
			created_by UUID REFERENCES users(id) ON DELETE SET NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(flow_id, version)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_bot_flow_versions_flow ON bot_flow_versions(flow_id, version DESC)`,

		`CREATE TABLE IF NOT EXISTS bot_sessions (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			flow_id UUID NOT NULL REFERENCES bot_flows(id) ON DELETE CASCADE,
			chat_id UUID REFERENCES chats(id) ON DELETE SET NULL,
			contact_id UUID REFERENCES contacts(id) ON DELETE SET NULL,
			lead_id UUID REFERENCES leads(id) ON DELETE SET NULL,
			status VARCHAR(50) NOT NULL DEFAULT 'active',
			current_node_id VARCHAR(255) NOT NULL DEFAULT '',
			context_data JSONB NOT NULL DEFAULT '{}'::jsonb,
			started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			ended_at TIMESTAMPTZ
		)`,
		`CREATE INDEX IF NOT EXISTS idx_bot_sessions_account_status ON bot_sessions(account_id, status, updated_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_bot_sessions_chat ON bot_sessions(chat_id) WHERE chat_id IS NOT NULL`,

		`CREATE TABLE IF NOT EXISTS bot_execution_logs (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			flow_id UUID NOT NULL REFERENCES bot_flows(id) ON DELETE CASCADE,
			session_id UUID REFERENCES bot_sessions(id) ON DELETE SET NULL,
			node_id VARCHAR(255) NOT NULL DEFAULT '',
			node_type VARCHAR(100) NOT NULL DEFAULT '',
			status VARCHAR(50) NOT NULL DEFAULT 'success',
			input JSONB NOT NULL DEFAULT '{}'::jsonb,
			output JSONB NOT NULL DEFAULT '{}'::jsonb,
			error TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_bot_execution_logs_flow ON bot_execution_logs(flow_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_bot_execution_logs_account ON bot_execution_logs(account_id, created_at DESC)`,

		`CREATE TABLE IF NOT EXISTS plans (
			code VARCHAR(50) PRIMARY KEY,
			name VARCHAR(120) NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			trial_days INT NOT NULL DEFAULT 0,
			is_public BOOLEAN NOT NULL DEFAULT TRUE,
			sort_order INT NOT NULL DEFAULT 0,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE TABLE IF NOT EXISTS plan_entitlements (
			plan_code VARCHAR(50) NOT NULL REFERENCES plans(code) ON DELETE CASCADE,
			key VARCHAR(100) NOT NULL,
			value_json JSONB NOT NULL DEFAULT 'null'::jsonb,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (plan_code, key)
		)`,
		`CREATE TABLE IF NOT EXISTS subscriptions (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			plan_code VARCHAR(50) NOT NULL REFERENCES plans(code),
			status VARCHAR(40) NOT NULL DEFAULT 'active',
			trial_started_at TIMESTAMPTZ,
			trial_ends_at TIMESTAMPTZ,
			current_period_start TIMESTAMPTZ,
			current_period_end TIMESTAMPTZ,
			grace_ends_at TIMESTAMPTZ,
			canceled_at TIMESTAMPTZ,
			suspended_at TIMESTAMPTZ,
			billing_provider VARCHAR(50) NOT NULL DEFAULT '',
			provider_customer_id VARCHAR(255) NOT NULL DEFAULT '',
			provider_subscription_id VARCHAR(255) NOT NULL DEFAULT '',
			metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(account_id),
			CHECK (status IN ('trialing', 'active', 'past_due', 'grace', 'suspended', 'canceled', 'incomplete'))
		)`,
		`CREATE INDEX IF NOT EXISTS idx_subscriptions_status ON subscriptions(status)`,
		`CREATE INDEX IF NOT EXISTS idx_subscriptions_period_end ON subscriptions(current_period_end) WHERE current_period_end IS NOT NULL`,
		`CREATE TABLE IF NOT EXISTS security_events (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			type VARCHAR(80) NOT NULL,
			account_id UUID REFERENCES accounts(id) ON DELETE SET NULL,
			user_id UUID REFERENCES users(id) ON DELETE SET NULL,
			subject_hash VARCHAR(64) NOT NULL DEFAULT '',
			ip_hash VARCHAR(64) NOT NULL DEFAULT '',
			user_agent_hash VARCHAR(64) NOT NULL DEFAULT '',
			metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_security_events_account_created ON security_events(account_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_security_events_user_created ON security_events(user_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_security_events_type_created ON security_events(type, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_security_events_ip_created ON security_events(ip_hash, created_at DESC)`,
		`INSERT INTO plans (code, name, description, trial_days, is_public, sort_order)
		VALUES
			('free', 'Free', 'Plan gratuito interno para pruebas controladas.', 0, FALSE, 5),
			('trial', 'Trial', 'Prueba comercial para cuentas nuevas.', 14, TRUE, 10),
			('basic', 'Basic', 'Operación inicial con límites controlados.', 0, TRUE, 20),
			('starter', 'Starter', 'Plan de entrada para equipos pequeños.', 14, TRUE, 30),
			('pro', 'Pro', 'Plan para equipos en crecimiento.', 14, TRUE, 40),
			('business', 'Business', 'Plan avanzado con más capacidad operativa.', 14, TRUE, 50),
			('enterprise', 'Enterprise', 'Plan corporativo con límites amplios y soporte prioritario.', 0, TRUE, 60),
			('internal', 'Internal', 'Plan administrativo para cuentas existentes o especiales.', 0, FALSE, 70)
		ON CONFLICT (code) DO UPDATE SET
			name = EXCLUDED.name,
			description = EXCLUDED.description,
			trial_days = EXCLUDED.trial_days,
			is_public = EXCLUDED.is_public,
			sort_order = EXCLUDED.sort_order,
			updated_at = NOW()`,
		`INSERT INTO plan_entitlements (plan_code, key, value_json)
		VALUES
			('free', 'max_users', '1'::jsonb), ('free', 'max_devices', '1'::jsonb), ('free', 'max_contacts', '500'::jsonb), ('free', 'kommo_sync', 'false'::jsonb), ('free', 'google_contacts', 'false'::jsonb),
			('trial', 'max_users', '3'::jsonb), ('trial', 'max_devices', '2'::jsonb), ('trial', 'max_contacts', '2000'::jsonb), ('trial', 'kommo_sync', 'true'::jsonb), ('trial', 'google_contacts', 'true'::jsonb),
			('basic', 'max_users', '3'::jsonb), ('basic', 'max_devices', '2'::jsonb), ('basic', 'max_contacts', '5000'::jsonb), ('basic', 'kommo_sync', 'true'::jsonb), ('basic', 'google_contacts', 'true'::jsonb),
			('starter', 'max_users', '5'::jsonb), ('starter', 'max_devices', '3'::jsonb), ('starter', 'max_contacts', '10000'::jsonb), ('starter', 'kommo_sync', 'true'::jsonb), ('starter', 'google_contacts', 'true'::jsonb),
			('pro', 'max_users', '12'::jsonb), ('pro', 'max_devices', '8'::jsonb), ('pro', 'max_contacts', '50000'::jsonb), ('pro', 'kommo_sync', 'true'::jsonb), ('pro', 'google_contacts', 'true'::jsonb), ('pro', 'broadcasts', 'true'::jsonb),
			('business', 'max_users', '30'::jsonb), ('business', 'max_devices', '20'::jsonb), ('business', 'max_contacts', '150000'::jsonb), ('business', 'kommo_sync', 'true'::jsonb), ('business', 'google_contacts', 'true'::jsonb), ('business', 'broadcasts', 'true'::jsonb), ('business', 'automations', 'true'::jsonb),
			('enterprise', 'max_users', '250'::jsonb), ('enterprise', 'max_devices', '100'::jsonb), ('enterprise', 'max_contacts', '1000000'::jsonb), ('enterprise', 'kommo_sync', 'true'::jsonb), ('enterprise', 'google_contacts', 'true'::jsonb), ('enterprise', 'broadcasts', 'true'::jsonb), ('enterprise', 'automations', 'true'::jsonb), ('enterprise', 'priority_support', 'true'::jsonb),
			('internal', 'max_users', '1000'::jsonb), ('internal', 'max_devices', '1000'::jsonb), ('internal', 'max_contacts', '10000000'::jsonb), ('internal', 'kommo_sync', 'true'::jsonb), ('internal', 'google_contacts', 'true'::jsonb), ('internal', 'broadcasts', 'true'::jsonb), ('internal', 'automations', 'true'::jsonb)
		ON CONFLICT (plan_code, key) DO UPDATE SET value_json = EXCLUDED.value_json, updated_at = NOW()`,
		`WITH orphan_chats AS (
			SELECT ch.id AS chat_id, ch.account_id,
			       regexp_replace(split_part(ch.jid, '@', 1), '[^0-9]', '', 'g') AS phone
			FROM chats ch
			LEFT JOIN contacts current_contact ON current_contact.id = ch.contact_id AND current_contact.account_id = ch.account_id
			WHERE ch.contact_id IS NULL OR current_contact.id IS NULL
		), contact_matches AS (
			SELECT DISTINCT ON (oc.chat_id)
			       oc.chat_id, c.id AS contact_id
			FROM orphan_chats oc
			JOIN contacts c ON c.account_id = oc.account_id
			 AND regexp_replace(COALESCE(NULLIF(c.phone, ''), split_part(c.jid, '@', 1)), '[^0-9]', '', 'g') = oc.phone
			WHERE oc.phone <> ''
			ORDER BY oc.chat_id, c.updated_at DESC
		)
		UPDATE chats ch
		SET contact_id = cm.contact_id,
		    updated_at = NOW()
		FROM contact_matches cm
		WHERE ch.id = cm.chat_id`,
		`WITH orphan_chats AS (
			SELECT ch.id AS chat_id, ch.account_id,
			       regexp_replace(split_part(ch.jid, '@', 1), '[^0-9]', '', 'g') AS phone
			FROM chats ch
			LEFT JOIN contacts current_contact ON current_contact.id = ch.contact_id AND current_contact.account_id = ch.account_id
			WHERE ch.contact_id IS NULL OR current_contact.id IS NULL
		), unmatched AS (
			SELECT oc.chat_id
			FROM orphan_chats oc
			WHERE oc.phone = ''
			   OR NOT EXISTS (
				SELECT 1
				FROM contacts c
				WHERE c.account_id = oc.account_id
				  AND regexp_replace(COALESCE(NULLIF(c.phone, ''), split_part(c.jid, '@', 1)), '[^0-9]', '', 'g') = oc.phone
			   )
		)
		DELETE FROM chats ch
		USING unmatched u
		WHERE ch.id = u.chat_id`,
		`WITH orphan_leads AS (
			SELECT l.id AS lead_id, l.account_id,
			       regexp_replace(COALESCE(NULLIF(l.phone, ''), split_part(l.jid, '@', 1)), '[^0-9]', '', 'g') AS phone
			FROM leads l
			LEFT JOIN contacts current_contact ON current_contact.id = l.contact_id AND current_contact.account_id = l.account_id
			WHERE l.contact_id IS NULL OR current_contact.id IS NULL
		), contact_matches AS (
			SELECT DISTINCT ON (ol.lead_id)
			       ol.lead_id, c.id AS contact_id
			FROM orphan_leads ol
			JOIN contacts c ON c.account_id = ol.account_id
			 AND regexp_replace(COALESCE(NULLIF(c.phone, ''), split_part(c.jid, '@', 1)), '[^0-9]', '', 'g') = ol.phone
			WHERE ol.phone <> ''
			ORDER BY ol.lead_id, c.updated_at DESC
		)
		UPDATE leads l
		SET contact_id = cm.contact_id,
		    updated_at = NOW()
		FROM contact_matches cm
		WHERE l.id = cm.lead_id`,
		`WITH orphan_leads AS (
			SELECT l.id AS lead_id, l.account_id,
			       regexp_replace(COALESCE(NULLIF(l.phone, ''), split_part(l.jid, '@', 1)), '[^0-9]', '', 'g') AS phone
			FROM leads l
			LEFT JOIN contacts current_contact ON current_contact.id = l.contact_id AND current_contact.account_id = l.account_id
			WHERE l.contact_id IS NULL OR current_contact.id IS NULL
		), unmatched AS (
			SELECT ol.lead_id
			FROM orphan_leads ol
			WHERE ol.phone = ''
			   OR NOT EXISTS (
				SELECT 1
				FROM contacts c
				WHERE c.account_id = ol.account_id
				  AND regexp_replace(COALESCE(NULLIF(c.phone, ''), split_part(c.jid, '@', 1)), '[^0-9]', '', 'g') = ol.phone
			   )
		)
		DELETE FROM leads l
		USING unmatched u
		WHERE l.id = u.lead_id`,
		`ALTER TABLE chats DROP CONSTRAINT IF EXISTS chats_contact_id_fkey`,
		`ALTER TABLE leads DROP CONSTRAINT IF EXISTS leads_contact_id_fkey`,
		`ALTER TABLE chats ALTER COLUMN contact_id SET NOT NULL`,
		`ALTER TABLE leads ALTER COLUMN contact_id SET NOT NULL`,
		`ALTER TABLE chats ADD CONSTRAINT chats_contact_id_fkey FOREIGN KEY (contact_id) REFERENCES contacts(id) ON DELETE RESTRICT`,
		`ALTER TABLE leads ADD CONSTRAINT leads_contact_id_fkey FOREIGN KEY (contact_id) REFERENCES contacts(id) ON DELETE RESTRICT`,
		`INSERT INTO subscriptions (account_id, plan_code, status, current_period_start, current_period_end, metadata)
			SELECT
				a.id,
				CASE
					WHEN COALESCE(NULLIF(a.plan, ''), 'enterprise') IN ('free', 'trial', 'basic', 'starter', 'pro', 'business', 'enterprise', 'internal') THEN COALESCE(NULLIF(a.plan, ''), 'enterprise')
					ELSE 'enterprise'
				END,
				'active',
				COALESCE(a.created_at, NOW()),
				NOW() + INTERVAL '100 years',
				jsonb_build_object('source', 'legacy_backfill', 'preserve_existing_integrations', true)
			FROM accounts a
			ON CONFLICT (account_id) DO NOTHING`,
		`CREATE TABLE IF NOT EXISTS mcp_clients (
				id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
				name TEXT NOT NULL DEFAULT '',
				client_kind TEXT NOT NULL DEFAULT 'chatgpt',
				scope_type TEXT NOT NULL DEFAULT 'selected_accounts',
				status TEXT NOT NULL DEFAULT 'active',
				token_hash TEXT NOT NULL,
				token_prefix TEXT NOT NULL DEFAULT '',
				oauth_redirect_uri TEXT NOT NULL DEFAULT '',
				created_by_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
				created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
				updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
				activated_at TIMESTAMPTZ,
				last_seen_at TIMESTAMPTZ,
				blocked_at TIMESTAMPTZ,
				blocked_reason TEXT NOT NULL DEFAULT ''
			)`,
		`ALTER TABLE mcp_clients ADD COLUMN IF NOT EXISTS oauth_redirect_uri TEXT NOT NULL DEFAULT ''`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_mcp_clients_token_hash ON mcp_clients(token_hash)`,
		`CREATE INDEX IF NOT EXISTS idx_mcp_clients_status ON mcp_clients(status)`,
		`UPDATE mcp_clients SET scope_type = 'selected_accounts' WHERE scope_type = 'global_all_accounts'`,
		`CREATE TABLE IF NOT EXISTS mcp_client_accounts (
				client_id UUID NOT NULL REFERENCES mcp_clients(id) ON DELETE CASCADE,
				account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
				created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
				PRIMARY KEY (client_id, account_id)
			)`,
		`CREATE INDEX IF NOT EXISTS idx_mcp_client_accounts_account ON mcp_client_accounts(account_id)`,
		`CREATE TABLE IF NOT EXISTS mcp_sessions (
				id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
				client_id UUID NOT NULL REFERENCES mcp_clients(id) ON DELETE CASCADE,
				transport TEXT NOT NULL DEFAULT 'streamable_http',
				session_key_hash TEXT NOT NULL,
				ip_hash TEXT NOT NULL DEFAULT '',
				user_agent_hash TEXT NOT NULL DEFAULT '',
				origin_hash TEXT NOT NULL DEFAULT '',
				status TEXT NOT NULL DEFAULT 'active',
				block_reason TEXT NOT NULL DEFAULT '',
				first_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
				last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
				disconnected_at TIMESTAMPTZ,
				UNIQUE (client_id, session_key_hash)
			)`,
		`CREATE INDEX IF NOT EXISTS idx_mcp_sessions_client ON mcp_sessions(client_id)`,
		`CREATE INDEX IF NOT EXISTS idx_mcp_sessions_status ON mcp_sessions(status)`,
		`CREATE INDEX IF NOT EXISTS idx_mcp_sessions_last_seen ON mcp_sessions(last_seen_at DESC)`,
		`CREATE TABLE IF NOT EXISTS mcp_audit_events (
				id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
				client_id UUID REFERENCES mcp_clients(id) ON DELETE SET NULL,
				session_id UUID REFERENCES mcp_sessions(id) ON DELETE SET NULL,
				event_type TEXT NOT NULL,
				tool_name TEXT NOT NULL DEFAULT '',
				account_ids TEXT[] NOT NULL DEFAULT '{}',
				result_count INTEGER NOT NULL DEFAULT 0,
				ip_hash TEXT NOT NULL DEFAULT '',
				user_agent_hash TEXT NOT NULL DEFAULT '',
				metadata JSONB NOT NULL DEFAULT '{}',
				created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
			)`,
		`CREATE INDEX IF NOT EXISTS idx_mcp_audit_client ON mcp_audit_events(client_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_mcp_audit_type ON mcp_audit_events(event_type, created_at DESC)`,
		`CREATE TABLE IF NOT EXISTS mcp_oauth_codes (
				id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
				code_hash TEXT NOT NULL UNIQUE,
				client_id UUID NOT NULL REFERENCES mcp_clients(id) ON DELETE CASCADE,
				redirect_uri TEXT NOT NULL,
				code_challenge TEXT NOT NULL,
				code_challenge_method TEXT NOT NULL DEFAULT 'S256',
				resource TEXT NOT NULL,
				scope TEXT NOT NULL DEFAULT 'mcp:read',
				user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
				expires_at TIMESTAMPTZ NOT NULL,
				consumed_at TIMESTAMPTZ,
				ip_hash TEXT NOT NULL DEFAULT '',
				user_agent_hash TEXT NOT NULL DEFAULT '',
				created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
			)`,
		`CREATE INDEX IF NOT EXISTS idx_mcp_oauth_codes_client ON mcp_oauth_codes(client_id, expires_at DESC)`,
		`CREATE TABLE IF NOT EXISTS mcp_oauth_tokens (
				id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
				token_hash TEXT NOT NULL UNIQUE,
				client_id UUID NOT NULL REFERENCES mcp_clients(id) ON DELETE CASCADE,
				resource TEXT NOT NULL,
				scope TEXT NOT NULL DEFAULT 'mcp:read',
				expires_at TIMESTAMPTZ NOT NULL,
				revoked_at TIMESTAMPTZ,
				created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
				last_used_at TIMESTAMPTZ
			)`,
		`CREATE INDEX IF NOT EXISTS idx_mcp_oauth_tokens_client ON mcp_oauth_tokens(client_id, expires_at DESC)`,
		`CREATE TABLE IF NOT EXISTS mcp_oauth_refresh_tokens (
				id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
				token_hash TEXT NOT NULL UNIQUE,
				client_id UUID NOT NULL REFERENCES mcp_clients(id) ON DELETE CASCADE,
				resource TEXT NOT NULL,
				scope TEXT NOT NULL DEFAULT 'mcp:read',
				expires_at TIMESTAMPTZ NOT NULL,
				revoked_at TIMESTAMPTZ,
				created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
				last_used_at TIMESTAMPTZ
			)`,
		`CREATE INDEX IF NOT EXISTS idx_mcp_oauth_refresh_tokens_client ON mcp_oauth_refresh_tokens(client_id, expires_at DESC)`,

		// Authoritative, auditable event membership. Existing rows start active;
		// strict reconciliation is enabled per account after a dry-run.
		`ALTER TABLE events ADD COLUMN IF NOT EXISTS rule_revision BIGINT NOT NULL DEFAULT 0`,
		`ALTER TABLE event_participants ADD COLUMN IF NOT EXISTS membership_state TEXT NOT NULL DEFAULT 'active'`,
		`ALTER TABLE event_participants ADD COLUMN IF NOT EXISTS membership_reason TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE event_participants ADD COLUMN IF NOT EXISTS membership_source TEXT NOT NULL DEFAULT 'legacy'`,
		`ALTER TABLE event_participants ADD COLUMN IF NOT EXISTS membership_changed_at TIMESTAMPTZ NOT NULL DEFAULT NOW()`,
		`UPDATE event_participants SET membership_source=CASE WHEN auto_tag_sync THEN 'rule' ELSE 'legacy' END WHERE membership_source='legacy'`,
		`DO $$ BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='chk_event_participant_membership_state' AND conrelid='event_participants'::regclass) THEN
				ALTER TABLE event_participants ADD CONSTRAINT chk_event_participant_membership_state CHECK (membership_state IN ('active','inactive'));
			END IF;
		END $$`,
		`CREATE INDEX IF NOT EXISTS idx_event_participants_active_event ON event_participants(event_id, stage_id) WHERE membership_state='active'`,
		`CREATE INDEX IF NOT EXISTS idx_event_participants_active_contact ON event_participants(contact_id, event_id) WHERE membership_state='active'`,
		`CREATE OR REPLACE VIEW active_event_participants AS SELECT * FROM event_participants WHERE membership_state='active'`,
		`CREATE TABLE IF NOT EXISTS event_membership_policy_state (
			account_id UUID PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
			mode TEXT NOT NULL DEFAULT 'audit_only' CHECK (mode IN ('audit_only','strict')),
			policy_version INTEGER NOT NULL DEFAULT 1,
			audited_at TIMESTAMPTZ,
			enabled_at TIMESTAMPTZ,
			enabled_by UUID REFERENCES users(id) ON DELETE SET NULL,
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`INSERT INTO event_membership_policy_state (account_id) SELECT id FROM accounts ON CONFLICT DO NOTHING`,
		`CREATE TABLE IF NOT EXISTS crm_audit_events (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			category TEXT NOT NULL,
			action TEXT NOT NULL,
			event_id UUID REFERENCES events(id) ON DELETE SET NULL,
			participant_id UUID REFERENCES event_participants(id) ON DELETE SET NULL,
			contact_id UUID REFERENCES contacts(id) ON DELETE SET NULL,
			tag_id UUID REFERENCES tags(id) ON DELETE SET NULL,
			actor_type TEXT NOT NULL DEFAULT 'system',
			actor_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
			source TEXT NOT NULL DEFAULT '',
			correlation_id UUID NOT NULL DEFAULT gen_random_uuid(),
			rule_revision BIGINT NOT NULL DEFAULT 0,
			before_state JSONB NOT NULL DEFAULT '{}'::jsonb,
			after_state JSONB NOT NULL DEFAULT '{}'::jsonb,
			metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_crm_audit_account_created ON crm_audit_events(account_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_crm_audit_event_created ON crm_audit_events(event_id, created_at DESC) WHERE event_id IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_crm_audit_contact_created ON crm_audit_events(contact_id, created_at DESC) WHERE contact_id IS NOT NULL`,
		`CREATE TABLE IF NOT EXISTS contact_profile_migration_conflicts (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL,
			contact_id UUID NOT NULL,
			field_name TEXT NOT NULL CHECK (field_name IN ('name','last_name','short_name','phone','email','company','age','dni','birth_date','address','distrito','ocupacion')),
			candidate_values JSONB NOT NULL DEFAULT '[]'::jsonb,
			first_detected_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			last_detected_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			resolved_at TIMESTAMPTZ,
			CONSTRAINT contact_profile_migration_conflicts_contact_fkey
				FOREIGN KEY (account_id,contact_id) REFERENCES contacts(account_id,id) ON DELETE CASCADE,
			UNIQUE (account_id,contact_id,field_name)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_contact_profile_migration_conflicts_open
			ON contact_profile_migration_conflicts(account_id,contact_id,field_name) WHERE resolved_at IS NULL`,

		// Contact is the canonical identity owner. Promote a historical value only
		// when all same-account snapshots agree; never choose between conflicts.
		beginContactProfileMigration,
		`WITH historical AS (
			SELECT l.account_id,l.contact_id,
			       NULLIF(BTRIM(l.name::text),'') AS name,NULLIF(BTRIM(l.last_name::text),'') AS last_name,
			       NULLIF(BTRIM(l.short_name::text),'') AS short_name,NULLIF(BTRIM(l.phone::text),'') AS phone,
			       NULLIF(BTRIM(l.email::text),'') AS email,NULLIF(BTRIM(l.company::text),'') AS company,
			       l.age,NULLIF(BTRIM(l.dni::text),'') AS dni,l.birth_date,
			       NULLIF(BTRIM(l.address::text),'') AS address,NULLIF(BTRIM(l.distrito::text),'') AS distrito,
			       NULLIF(BTRIM(l.ocupacion::text),'') AS ocupacion
			FROM leads l JOIN contacts c ON c.id=l.contact_id AND c.account_id=l.account_id
			WHERE l.contact_id IS NOT NULL
			UNION ALL
			SELECT e.account_id,COALESCE(ep.contact_id,l.contact_id),
			       NULLIF(BTRIM(ep.name::text),''),NULLIF(BTRIM(ep.last_name::text),''),
			       NULLIF(BTRIM(ep.short_name::text),''),NULLIF(BTRIM(ep.phone::text),''),
			       NULLIF(BTRIM(ep.email::text),''),NULLIF(BTRIM(ep.company::text),''),
			       ep.age,NULLIF(BTRIM(ep.dni::text),''),ep.birth_date,
			       NULLIF(BTRIM(ep.address::text),''),NULLIF(BTRIM(ep.distrito::text),''),
			       NULLIF(BTRIM(ep.ocupacion::text),'')
			FROM event_participants ep
			JOIN events e ON e.id=ep.event_id
			LEFT JOIN leads l ON l.id=ep.lead_id AND l.account_id=e.account_id
			JOIN contacts c ON c.id=COALESCE(ep.contact_id,l.contact_id) AND c.account_id=e.account_id
			WHERE COALESCE(ep.contact_id,l.contact_id) IS NOT NULL
		), field_values AS (
			SELECT h.account_id,h.contact_id,field.key AS field_name,field.value
			FROM historical h
			CROSS JOIN LATERAL jsonb_each_text(jsonb_strip_nulls(jsonb_build_object(
				'name',h.name,'last_name',h.last_name,'short_name',h.short_name,'phone',h.phone,
				'email',h.email,'company',h.company,'age',h.age,'dni',h.dni,'birth_date',h.birth_date,
				'address',h.address,'distrito',h.distrito,'ocupacion',h.ocupacion
			))) field
			UNION ALL
			SELECT c.account_id,c.id,field.key,field.value
			FROM contacts c
			CROSS JOIN LATERAL jsonb_each_text(jsonb_strip_nulls(jsonb_build_object(
				'name',COALESCE(NULLIF(BTRIM(c.custom_name),''),NULLIF(BTRIM(c.name),'')),
				'last_name',NULLIF(BTRIM(c.last_name),''),'short_name',NULLIF(BTRIM(c.short_name),''),
				'phone',NULLIF(BTRIM(c.phone),''),'email',NULLIF(BTRIM(c.email),''),
				'company',NULLIF(BTRIM(c.company),''),'age',c.age,'dni',NULLIF(BTRIM(c.dni),''),
				'birth_date',c.birth_date,'address',NULLIF(BTRIM(c.address),''),
				'distrito',NULLIF(BTRIM(c.distrito),''),'ocupacion',NULLIF(BTRIM(c.ocupacion),'')
			))) field
			WHERE EXISTS (
				SELECT 1 FROM historical h WHERE h.account_id=c.account_id AND h.contact_id=c.id
			)
		), distinct_field_values AS (
			SELECT DISTINCT account_id,contact_id,field_name,value FROM field_values
		), conflicts AS (
			SELECT account_id,contact_id,field_name,
			       jsonb_agg(to_jsonb(value) ORDER BY value) AS candidate_values
			FROM distinct_field_values
			GROUP BY account_id,contact_id,field_name
			HAVING COUNT(*) > 1
		), recorded_conflicts AS (
			INSERT INTO contact_profile_migration_conflicts (
				account_id,contact_id,field_name,candidate_values,first_detected_at,last_detected_at,resolved_at
			)
			SELECT account_id,contact_id,field_name,candidate_values,NOW(),NOW(),NULL FROM conflicts
			ON CONFLICT (account_id,contact_id,field_name) DO UPDATE SET
				candidate_values=EXCLUDED.candidate_values,last_detected_at=NOW(),resolved_at=NULL
			RETURNING 1
		), candidates AS (
			SELECT account_id,contact_id,
			       MIN(name) AS name_value,COUNT(DISTINCT name) AS name_count,
			       MIN(last_name) AS last_name_value,COUNT(DISTINCT last_name) AS last_name_count,
			       MIN(short_name) AS short_name_value,COUNT(DISTINCT short_name) AS short_name_count,
			       MIN(phone) AS phone_value,COUNT(DISTINCT phone) AS phone_count,
			       MIN(email) AS email_value,COUNT(DISTINCT email) AS email_count,
			       MIN(company) AS company_value,COUNT(DISTINCT company) AS company_count,
			       MIN(age) AS age_value,COUNT(DISTINCT age) AS age_count,
			       MIN(dni) AS dni_value,COUNT(DISTINCT dni) AS dni_count,
			       MIN(birth_date) AS birth_date_value,COUNT(DISTINCT birth_date) AS birth_date_count,
			       MIN(address) AS address_value,COUNT(DISTINCT address) AS address_count,
			       MIN(distrito) AS distrito_value,COUNT(DISTINCT distrito) AS distrito_count,
			       MIN(ocupacion) AS ocupacion_value,COUNT(DISTINCT ocupacion) AS ocupacion_count
			FROM historical GROUP BY account_id,contact_id
		)
		UPDATE contacts c SET
			custom_name=CASE WHEN NULLIF(BTRIM(COALESCE(c.custom_name,'')),'') IS NULL AND NULLIF(BTRIM(COALESCE(c.name,'')),'') IS NULL AND x.name_count=1 THEN x.name_value ELSE c.custom_name END,
			last_name=CASE WHEN NULLIF(BTRIM(COALESCE(c.last_name,'')),'') IS NULL AND x.last_name_count=1 THEN x.last_name_value ELSE c.last_name END,
			short_name=CASE WHEN NULLIF(BTRIM(COALESCE(c.short_name,'')),'') IS NULL AND x.short_name_count=1 THEN x.short_name_value ELSE c.short_name END,
			phone=CASE WHEN NULLIF(BTRIM(COALESCE(c.phone,'')),'') IS NULL AND x.phone_count=1 THEN x.phone_value ELSE c.phone END,
			email=CASE WHEN NULLIF(BTRIM(COALESCE(c.email,'')),'') IS NULL AND x.email_count=1 THEN x.email_value ELSE c.email END,
			company=CASE WHEN NULLIF(BTRIM(COALESCE(c.company,'')),'') IS NULL AND x.company_count=1 THEN x.company_value ELSE c.company END,
			age=CASE WHEN c.age IS NULL AND x.age_count=1 THEN x.age_value ELSE c.age END,
			dni=CASE WHEN NULLIF(BTRIM(COALESCE(c.dni,'')),'') IS NULL AND x.dni_count=1 THEN x.dni_value ELSE c.dni END,
			birth_date=CASE WHEN c.birth_date IS NULL AND x.birth_date_count=1 THEN x.birth_date_value ELSE c.birth_date END,
			address=CASE WHEN NULLIF(BTRIM(COALESCE(c.address,'')),'') IS NULL AND x.address_count=1 THEN x.address_value ELSE c.address END,
			distrito=CASE WHEN NULLIF(BTRIM(COALESCE(c.distrito,'')),'') IS NULL AND x.distrito_count=1 THEN x.distrito_value ELSE c.distrito END,
			ocupacion=CASE WHEN NULLIF(BTRIM(COALESCE(c.ocupacion,'')),'') IS NULL AND x.ocupacion_count=1 THEN x.ocupacion_value ELSE c.ocupacion END,
			updated_at=NOW()
		FROM candidates x
		WHERE c.account_id=x.account_id AND c.id=x.contact_id AND (
			(NULLIF(BTRIM(COALESCE(c.custom_name,'')),'') IS NULL AND NULLIF(BTRIM(COALESCE(c.name,'')),'') IS NULL AND x.name_count=1) OR
			(NULLIF(BTRIM(COALESCE(c.last_name,'')),'') IS NULL AND x.last_name_count=1) OR
			(NULLIF(BTRIM(COALESCE(c.short_name,'')),'') IS NULL AND x.short_name_count=1) OR
			(NULLIF(BTRIM(COALESCE(c.phone,'')),'') IS NULL AND x.phone_count=1) OR
			(NULLIF(BTRIM(COALESCE(c.email,'')),'') IS NULL AND x.email_count=1) OR
			(NULLIF(BTRIM(COALESCE(c.company,'')),'') IS NULL AND x.company_count=1) OR
			(c.age IS NULL AND x.age_count=1) OR (NULLIF(BTRIM(COALESCE(c.dni,'')),'') IS NULL AND x.dni_count=1) OR
			(c.birth_date IS NULL AND x.birth_date_count=1) OR
			(NULLIF(BTRIM(COALESCE(c.address,'')),'') IS NULL AND x.address_count=1) OR
			(NULLIF(BTRIM(COALESCE(c.distrito,'')),'') IS NULL AND x.distrito_count=1) OR
			(NULLIF(BTRIM(COALESCE(c.ocupacion,'')),'') IS NULL AND x.ocupacion_count=1)
		)`,
		`WITH canonical AS (
			SELECT ep.id AS participant_id,
			       COALESCE(NULLIF(BTRIM(c.custom_name),''),NULLIF(BTRIM(c.name),''),NULLIF(BTRIM(c.push_name),''),NULLIF(BTRIM(c.phone),''),c.jid) AS display_name,
			       c.last_name,c.short_name,c.phone,c.email,c.age,c.company,c.dni,c.birth_date,c.address,c.distrito,c.ocupacion
			FROM event_participants ep
			JOIN events e ON e.id=ep.event_id
			LEFT JOIN leads l ON l.id=ep.lead_id AND l.account_id=e.account_id
			JOIN contacts c ON c.id=COALESCE(ep.contact_id,l.contact_id) AND c.account_id=e.account_id
		)
		UPDATE event_participants ep SET
			name=x.display_name,last_name=x.last_name,short_name=x.short_name,
			phone=x.phone,email=x.email,age=x.age,company=x.company,dni=x.dni,birth_date=x.birth_date,
			address=x.address,distrito=x.distrito,ocupacion=x.ocupacion,updated_at=NOW()
		FROM canonical x
		WHERE ep.id=x.participant_id AND ROW(ep.name,ep.last_name,ep.short_name,ep.phone,ep.email,ep.age,ep.company,ep.dni,ep.birth_date,ep.address,ep.distrito,ep.ocupacion)
		IS DISTINCT FROM ROW(x.display_name,x.last_name,x.short_name,x.phone,x.email,x.age,x.company,x.dni,x.birth_date,x.address,x.distrito,x.ocupacion)`,
		`UPDATE campaign_recipients cr SET
			name=COALESCE(NULLIF(BTRIM(c.custom_name),''),NULLIF(BTRIM(c.name),''),NULLIF(BTRIM(c.push_name),''),NULLIF(BTRIM(c.phone),''),c.jid),
			phone=c.phone,jid=COALESCE(NULLIF(c.jid,''),cr.jid)
		FROM campaigns campaign,contacts c
		WHERE campaign.id=cr.campaign_id AND c.id=cr.contact_id AND c.account_id=campaign.account_id
		AND ROW(cr.name,cr.phone,cr.jid) IS DISTINCT FROM ROW(
			COALESCE(NULLIF(BTRIM(c.custom_name),''),NULLIF(BTRIM(c.name),''),NULLIF(BTRIM(c.push_name),''),NULLIF(BTRIM(c.phone),''),c.jid),
			c.phone,COALESCE(NULLIF(c.jid,''),cr.jid)
		)`,
		`UPDATE leads l SET
			name=NULL,last_name=NULL,short_name=NULL,phone=NULL,email=NULL,company=NULL,age=NULL,
			dni=NULL,birth_date=NULL,address=NULL,distrito=NULL,ocupacion=NULL,
			updated_at=NOW()
		FROM contacts c
		WHERE l.account_id=c.account_id AND l.contact_id=c.id AND (
			l.name IS NOT NULL OR l.last_name IS NOT NULL OR l.short_name IS NOT NULL OR l.phone IS NOT NULL OR
			l.email IS NOT NULL OR l.company IS NOT NULL OR l.age IS NOT NULL OR l.dni IS NOT NULL OR
			l.birth_date IS NOT NULL OR l.address IS NOT NULL OR l.distrito IS NOT NULL OR l.ocupacion IS NOT NULL
		)`,
		endContactProfileMigration,

		// Keep compatibility projections synchronized after every canonical Contact
		// identity mutation, including direct WhatsApp/Google repository writes.
		// The trigger runs in the writer's transaction, scopes every projection by
		// account, and updates all matching rows set-wise (including Event rows that
		// still expose their Contact through a legacy Lead link).
		`CREATE OR REPLACE FUNCTION sync_contact_identity_snapshots()
		RETURNS TRIGGER
		LANGUAGE plpgsql
		AS $$
		DECLARE
			canonical_name TEXT;
		BEGIN
			IF COALESCE(NEW.is_group,FALSE) OR NEW.jid LIKE '%@g.us' THEN RETURN NEW; END IF;
			canonical_name := COALESCE(
				NULLIF(BTRIM(NEW.custom_name),''),
				NULLIF(BTRIM(NEW.name),''),
				NULLIF(BTRIM(NEW.push_name),''),
				NULLIF(BTRIM(NEW.phone),''),
				NEW.jid
			);

			UPDATE event_participants ep SET
				name=canonical_name,last_name=NEW.last_name,short_name=NEW.short_name,
				phone=NEW.phone,email=NEW.email,age=NEW.age,company=NEW.company,
				dni=NEW.dni,birth_date=NEW.birth_date,address=NEW.address,
				distrito=NEW.distrito,ocupacion=NEW.ocupacion,updated_at=NOW()
			FROM events e
			WHERE e.id=ep.event_id AND e.account_id=NEW.account_id
			  AND (
				ep.contact_id=NEW.id OR EXISTS (
					SELECT 1 FROM leads l
					WHERE l.account_id=NEW.account_id AND l.id=ep.lead_id AND l.contact_id=NEW.id
				)
			  )
			  AND ROW(ep.name,ep.last_name,ep.short_name,ep.phone,ep.email,ep.age,ep.company,
			          ep.dni,ep.birth_date,ep.address,ep.distrito,ep.ocupacion)
			      IS DISTINCT FROM
			      ROW(canonical_name,NEW.last_name,NEW.short_name,NEW.phone,NEW.email,NEW.age,NEW.company,
			          NEW.dni,NEW.birth_date,NEW.address,NEW.distrito,NEW.ocupacion);

			UPDATE campaign_recipients cr SET
				name=canonical_name,
				phone=NEW.phone,
				jid=COALESCE(NULLIF(NEW.jid,''),cr.jid)
			FROM campaigns campaign
			WHERE campaign.id=cr.campaign_id AND campaign.account_id=NEW.account_id
			  AND cr.contact_id=NEW.id
			  AND ROW(cr.name,cr.phone,cr.jid) IS DISTINCT FROM
			      ROW(canonical_name,NEW.phone,COALESCE(NULLIF(NEW.jid,''),cr.jid));

			UPDATE leads l SET
				name=NULL,last_name=NULL,short_name=NULL,phone=NULL,email=NULL,company=NULL,age=NULL,
				dni=NULL,birth_date=NULL,address=NULL,distrito=NULL,ocupacion=NULL,updated_at=NOW()
			WHERE l.account_id=NEW.account_id AND l.contact_id=NEW.id AND (
				l.name IS NOT NULL OR l.last_name IS NOT NULL OR l.short_name IS NOT NULL OR
				l.phone IS NOT NULL OR l.email IS NOT NULL OR l.company IS NOT NULL OR l.age IS NOT NULL OR
				l.dni IS NOT NULL OR l.birth_date IS NOT NULL OR l.address IS NOT NULL OR
				l.distrito IS NOT NULL OR l.ocupacion IS NOT NULL
			);

			RETURN NEW;
		END
		$$`,
		`CREATE OR REPLACE TRIGGER trg_contacts_sync_identity_snapshots
		AFTER UPDATE OF jid,phone,name,last_name,short_name,custom_name,push_name,email,company,age,dni,birth_date,address,distrito,ocupacion
		ON contacts
		FOR EACH ROW
		WHEN (
			OLD.jid IS DISTINCT FROM NEW.jid OR OLD.phone IS DISTINCT FROM NEW.phone OR
			OLD.name IS DISTINCT FROM NEW.name OR OLD.last_name IS DISTINCT FROM NEW.last_name OR
			OLD.short_name IS DISTINCT FROM NEW.short_name OR OLD.custom_name IS DISTINCT FROM NEW.custom_name OR
			OLD.push_name IS DISTINCT FROM NEW.push_name OR OLD.email IS DISTINCT FROM NEW.email OR
			OLD.company IS DISTINCT FROM NEW.company OR OLD.age IS DISTINCT FROM NEW.age OR
			OLD.dni IS DISTINCT FROM NEW.dni OR OLD.birth_date IS DISTINCT FROM NEW.birth_date OR
			OLD.address IS DISTINCT FROM NEW.address OR OLD.distrito IS DISTINCT FROM NEW.distrito OR
			OLD.ocupacion IS DISTINCT FROM NEW.ocupacion
		)
			EXECUTE FUNCTION sync_contact_identity_snapshots()`,
	}
	migrations = append(migrations, normalizedRoleNameMigrations()...)
	migrations = append(migrations, surveyTemplateInstanceMigrations()...)
	migrations = append(migrations, surveyPublicSlugReservationMigrations()...)
	migrations = append(migrations, chatAttentionMigrations()...)
	migrations = append(migrations, chatGroupMigrations()...)
	migrations = append(migrations, mcpMessagingAuthMigrations()...)
	migrations = append(migrations, whatsappContinuityMigrations()...)
	migrations = append(migrations, mcpMessagingLineMigrations()...)
	migrations = append(migrations, mcpChatApprovalMigrations()...)
	migrations = append(migrations, mcpTimeQueryMigrations()...)
	migrations = append(migrations, whatsappPeerIdentityMigration)
	migrations = append(migrations, MessageForwardingMigrations()...)
	migrations = append(migrations, MessageSharingMigrations()...)
	migrations = append(migrations, mcpEventMigrations()...)
	migrations = append(migrations, IdentityRecoveryMigrations()...)
	migrations = append(migrations, chatPreferencesMigrations()...)
	migrations = append(migrations, messageLinkPreviewMigrations()...)
	migrations = append(migrations, documentTemplateRevisionMigrations()...)
	migrations = append(migrations, programExperienceMigrations()...)
	migrations = append(migrations, programTransferMigrations()...)
	migrations = append(migrations, storageSelfServiceMigrations()...)
	migrations = append(migrations, storageRemovedReferencesMigrations()...)
	migrations = append(migrations, storageUploadOwnershipMigrations()...)
	migrations = append(migrations, storageAdminCleanupMigrations()...)
	migrations = append(migrations, automationRuntimeMigration)
	migrations = append(migrations, eventParticipantSelectionMigrations()...)
	migrations = append(migrations, PrivateChatChannelFunctionSQL, PrivateChatBindingTriggerSQL, privateLineHistorySQL)
	migrations = append(migrations, botAIConfigMigrations()...)
	migrations = append(migrations, botAILibraryMigrations()...)
	migrations = append(migrations, BotAIProviderMigrations()...)
	migrations = append(migrations, EventBotMigrations()...)
	migrations = append(migrations, BotAIRuntimeMigrations()...)
	migrations = append(migrations, botAIDeliveryMigrations()...)

	var dataTx pgx.Tx
	var dataMigrationKey string
	skipDataMigration := false
	for _, migration := range migrations {
		switch migration {
		case beginEventContactDataMigration, beginContactProfileMigration:
			dataMigrationKey = eventContactDataMigrationKey
			if migration == beginContactProfileMigration {
				dataMigrationKey = contactProfileMigrationKey
			}
			tx, err := db.Begin(ctx)
			if err != nil {
				return fmt.Errorf("begin %s data migration: %w", dataMigrationKey, err)
			}
			dataTx = tx
			// Serialize startup across replicas and keep every destructive repair
			// (including the temporary index drop) in one rollback-safe tx.
			if _, err := dataTx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, dataMigrationKey); err != nil {
				_ = dataTx.Rollback(ctx)
				return fmt.Errorf("lock %s data migration: %w", dataMigrationKey, err)
			}
			if err := dataTx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM app_data_migrations WHERE key=$1)`, dataMigrationKey).Scan(&skipDataMigration); err != nil {
				_ = dataTx.Rollback(ctx)
				return fmt.Errorf("check %s data migration: %w", dataMigrationKey, err)
			}
			if !skipDataMigration && dataMigrationKey == contactProfileMigrationKey {
				// Earlier releases installed this trigger only after the complete
				// profile backfill. Record that completed installation without
				// replaying historical values over current Contact-owned fields.
				if err := dataTx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_trigger WHERE tgrelid='contacts'::regclass AND tgname='trg_contacts_sync_identity_snapshots' AND NOT tgisinternal)`).Scan(&skipDataMigration); err != nil {
					_ = dataTx.Rollback(ctx)
					return fmt.Errorf("check completed contact profile installation: %w", err)
				}
				if skipDataMigration {
					if _, err := dataTx.Exec(ctx, `INSERT INTO app_data_migrations (key) VALUES ($1)`, dataMigrationKey); err != nil {
						_ = dataTx.Rollback(ctx)
						return fmt.Errorf("record completed contact profile installation: %w", err)
					}
				}
			}
			continue
		case endEventContactDataMigration, endContactProfileMigration:
			if dataTx == nil {
				return fmt.Errorf("data migration end without begin")
			}
			if !skipDataMigration {
				if _, err := dataTx.Exec(ctx, `INSERT INTO app_data_migrations (key) VALUES ($1)`, dataMigrationKey); err != nil {
					_ = dataTx.Rollback(ctx)
					return fmt.Errorf("record %s data migration: %w", dataMigrationKey, err)
				}
			}
			if err := dataTx.Commit(ctx); err != nil {
				return fmt.Errorf("commit %s data migration: %w", dataMigrationKey, err)
			}
			dataTx = nil
			skipDataMigration = false
			continue
		}
		if dataTx != nil {
			if skipDataMigration {
				continue
			}
			if _, err := dataTx.Exec(ctx, migration); err != nil {
				_ = dataTx.Rollback(ctx)
				return fmt.Errorf("%s data migration failed: %w\nSQL: %s", dataMigrationKey, err, migration)
			}
			continue
		}
		if _, err := db.Exec(ctx, migration); err != nil {
			return fmt.Errorf("migration failed: %w\nSQL: %s", err, migration)
		}
	}
	if dataTx != nil {
		_ = dataTx.Rollback(ctx)
		return fmt.Errorf("%s data migration was not closed", dataMigrationKey)
	}
	if err := MigrateEventStageLayout(db); err != nil {
		return err
	}
	if err := MigrateEventLogbookWorkspace(db); err != nil {
		return err
	}
	if err := migrateLegacyProgramEvents(ctx, db); err != nil {
		return fmt.Errorf("program event retirement migration failed: %w", err)
	}
	if err := migrateTaskWork(ctx, db); err != nil {
		return err
	}
	if err := migrateTaskCreateReceipts(ctx, db); err != nil {
		return err
	}
	if err := migrateTaskEnvironments(ctx, db); err != nil {
		return err
	}
	if err := migrateTaskMyWork(ctx, db); err != nil {
		return err
	}
	if err := migrateTaskContainerLifecycle(ctx, db); err != nil {
		return err
	}
	if err := migrateTaskEvents(ctx, db); err != nil {
		return err
	}
	if err := migrateWhiteboards(ctx, db); err != nil {
		return err
	}
	if err := migrateOfflineTerminals(ctx, db); err != nil {
		return err
	}
	if err := migrateOfflineSyncV2(ctx, db); err != nil {
		return err
	}
	if err := migrateOfflineEnrollmentRequests(ctx, db); err != nil {
		return err
	}
	if err := migrateOfflineCertificateFree(ctx, db); err != nil {
		return err
	}
	if err := migrateOfflineDevicePosture(ctx, db); err != nil {
		return err
	}
	if err := migrateTaskLocationViews(ctx, db); err != nil {
		return err
	}
	if err := migrateTaskContainerRemoval(ctx, db); err != nil {
		return err
	}
	if err := migrateOfflineV3(ctx, db); err != nil {
		return err
	}
	if err := migrateOfflineV4(ctx, db); err != nil {
		return err
	}
	if err := migrateOfflineV5(ctx, db); err != nil {
		return err
	}

	if err := migrateProgramFolderIntegrity(ctx, db); err != nil {
		return err
	}
	if err := migrateUtilities(ctx, db); err != nil {
		return err
	}
	// Storage reference guards depend on all business modules, including Work
	// and whiteboards; install them only after those startup migrations.
	for _, migration := range storagePrivateMediaMigrations() {
		if _, err := db.Exec(ctx, migration); err != nil {
			return fmt.Errorf("storage private media migration: %w", err)
		}
	}
	for _, migration := range storageSelfServiceReferenceGuardMigrations() {
		if _, err := db.Exec(ctx, migration); err != nil {
			return fmt.Errorf("storage reference guard migration: %w", err)
		}
	}
	for _, migration := range storageContactAvatarRecoveryGCMigrations() {
		if _, err := db.Exec(ctx, migration); err != nil {
			return fmt.Errorf("contact avatar recovery GC migration: %w", err)
		}
	}
	for _, migration := range StorageInventoryMigrations() {
		if _, err := db.Exec(ctx, migration); err != nil {
			return fmt.Errorf("storage inventory migration: %w", err)
		}
	}
	return nil
}

func SeedAdmin(db *pgxpool.Pool, cfg *config.Config) error {
	ctx := context.Background()

	// Check if admin exists
	var count int
	err := db.QueryRow(ctx, "SELECT COUNT(*) FROM users WHERE username = $1", cfg.AdminUser).Scan(&count)
	if err != nil {
		return fmt.Errorf("failed to check admin existence: %w", err)
	}

	if count > 0 {
		return nil // Admin already exists
	}

	// Create default account
	var accountID string
	err = db.QueryRow(ctx, `
		INSERT INTO accounts (name, plan, max_devices)
		VALUES ('Default Account', 'enterprise', 200)
		ON CONFLICT DO NOTHING
		RETURNING id
	`).Scan(&accountID)
	if err != nil {
		// Try to get existing account
		err = db.QueryRow(ctx, "SELECT id FROM accounts WHERE name = 'Default Account'").Scan(&accountID)
		if err != nil {
			return fmt.Errorf("failed to create/get default account: %w", err)
		}
	}

	// Hash password
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(cfg.AdminPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("failed to hash password: %w", err)
	}

	// Create or update admin user (super_admin)
	_, err = db.Exec(ctx, `
		INSERT INTO users (account_id, username, email, password_hash, display_name, is_admin, is_super_admin, role)
		VALUES ($1, $2, $3, $4, 'Administrador', TRUE, TRUE, 'super_admin')
		ON CONFLICT (email) DO UPDATE SET password_hash = EXCLUDED.password_hash, account_id = EXCLUDED.account_id, is_super_admin = TRUE, role = 'super_admin'
	`, accountID, cfg.AdminUser, cfg.AdminEmail, string(hashedPassword))
	if err != nil {
		return fmt.Errorf("failed to create admin user: %w", err)
	}

	// Create default pipeline (idempotent)
	var pipelineID string
	err = db.QueryRow(ctx, `
		SELECT id FROM pipelines WHERE account_id = $1 AND is_default = TRUE LIMIT 1
	`, accountID).Scan(&pipelineID)
	if err != nil {
		// No default pipeline exists, create one
		err = db.QueryRow(ctx, `
			INSERT INTO pipelines (account_id, name, description, is_default)
			VALUES ($1, 'Pipeline Principal', 'Pipeline por defecto para leads', TRUE)
			RETURNING id
		`, accountID).Scan(&pipelineID)
		if err != nil {
			return fmt.Errorf("failed to create default pipeline: %w", err)
		}

		// Create default stages
		stages := []struct {
			name  string
			color string
		}{
			{"Nuevo", "#6366f1"},
			{"Contactado", "#f59e0b"},
			{"En Negociación", "#3b82f6"},
			{"Propuesta", "#8b5cf6"},
			{"Cerrado", "#10b981"},
			{"Perdido", "#ef4444"},
		}

		for i, stage := range stages {
			_, err = db.Exec(ctx, `
				INSERT INTO pipeline_stages (pipeline_id, name, color, position)
				VALUES ($1, $2, $3, $4)
			`, pipelineID, stage.name, stage.color, i)
			if err != nil {
				return fmt.Errorf("failed to create stage %s: %w", stage.name, err)
			}
		}
	}

	// Assign existing leads without pipeline to the default pipeline's first stage
	var firstStageID string
	err = db.QueryRow(ctx, `
		SELECT id FROM pipeline_stages WHERE pipeline_id = $1 ORDER BY position LIMIT 1
	`, pipelineID).Scan(&firstStageID)
	if err == nil {
		_, _ = db.Exec(ctx, `
			UPDATE leads SET pipeline_id = $1, stage_id = $2
			WHERE account_id = $3 AND pipeline_id IS NULL
		`, pipelineID, firstStageID, accountID)
	}

	// ─── API Keys table for MCP / external integrations ───
	_, _ = db.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS api_keys (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			name TEXT NOT NULL DEFAULT '',
			key_hash TEXT NOT NULL,
			key_prefix TEXT NOT NULL DEFAULT '',
			permissions TEXT NOT NULL DEFAULT 'read',
			is_active BOOLEAN NOT NULL DEFAULT true,
			last_used_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)
	`)
	_, _ = db.Exec(ctx, `CREATE INDEX IF NOT EXISTS idx_api_keys_account_id ON api_keys(account_id)`)
	_, _ = db.Exec(ctx, `CREATE INDEX IF NOT EXISTS idx_api_keys_key_hash ON api_keys(key_hash)`)

	// ─── Global MCP clients, sessions and audit trail ───
	_, _ = db.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS mcp_clients (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			name TEXT NOT NULL DEFAULT '',
			client_kind TEXT NOT NULL DEFAULT 'chatgpt',
			scope_type TEXT NOT NULL DEFAULT 'selected_accounts',
			status TEXT NOT NULL DEFAULT 'active',
			token_hash TEXT NOT NULL,
			token_prefix TEXT NOT NULL DEFAULT '',
			oauth_redirect_uri TEXT NOT NULL DEFAULT '',
			created_by_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			activated_at TIMESTAMPTZ,
			last_seen_at TIMESTAMPTZ,
			blocked_at TIMESTAMPTZ,
			blocked_reason TEXT NOT NULL DEFAULT ''
		)
		`)
	_, _ = db.Exec(ctx, `ALTER TABLE mcp_clients ADD COLUMN IF NOT EXISTS oauth_redirect_uri TEXT NOT NULL DEFAULT ''`)
	_, _ = db.Exec(ctx, `CREATE UNIQUE INDEX IF NOT EXISTS idx_mcp_clients_token_hash ON mcp_clients(token_hash)`)
	_, _ = db.Exec(ctx, `CREATE INDEX IF NOT EXISTS idx_mcp_clients_status ON mcp_clients(status)`)
	_, _ = db.Exec(ctx, `UPDATE mcp_clients SET scope_type = 'selected_accounts' WHERE scope_type = 'global_all_accounts'`)

	_, _ = db.Exec(ctx, `
			CREATE TABLE IF NOT EXISTS mcp_client_accounts (
				client_id UUID NOT NULL REFERENCES mcp_clients(id) ON DELETE CASCADE,
				account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
				created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
				PRIMARY KEY (client_id, account_id)
			)
		`)
	_, _ = db.Exec(ctx, `CREATE INDEX IF NOT EXISTS idx_mcp_client_accounts_account ON mcp_client_accounts(account_id)`)

	_, _ = db.Exec(ctx, `
			CREATE TABLE IF NOT EXISTS mcp_sessions (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			client_id UUID NOT NULL REFERENCES mcp_clients(id) ON DELETE CASCADE,
			transport TEXT NOT NULL DEFAULT 'streamable_http',
			session_key_hash TEXT NOT NULL,
			ip_hash TEXT NOT NULL DEFAULT '',
			user_agent_hash TEXT NOT NULL DEFAULT '',
			origin_hash TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'active',
			block_reason TEXT NOT NULL DEFAULT '',
			first_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			disconnected_at TIMESTAMPTZ,
			UNIQUE (client_id, session_key_hash)
		)
	`)
	_, _ = db.Exec(ctx, `CREATE INDEX IF NOT EXISTS idx_mcp_sessions_client ON mcp_sessions(client_id)`)
	_, _ = db.Exec(ctx, `CREATE INDEX IF NOT EXISTS idx_mcp_sessions_status ON mcp_sessions(status)`)
	_, _ = db.Exec(ctx, `CREATE INDEX IF NOT EXISTS idx_mcp_sessions_last_seen ON mcp_sessions(last_seen_at DESC)`)

	_, _ = db.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS mcp_audit_events (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			client_id UUID REFERENCES mcp_clients(id) ON DELETE SET NULL,
			session_id UUID REFERENCES mcp_sessions(id) ON DELETE SET NULL,
			event_type TEXT NOT NULL,
			tool_name TEXT NOT NULL DEFAULT '',
			account_ids TEXT[] NOT NULL DEFAULT '{}',
			result_count INTEGER NOT NULL DEFAULT 0,
			ip_hash TEXT NOT NULL DEFAULT '',
			user_agent_hash TEXT NOT NULL DEFAULT '',
			metadata JSONB NOT NULL DEFAULT '{}',
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)
	`)
	_, _ = db.Exec(ctx, `CREATE INDEX IF NOT EXISTS idx_mcp_audit_client ON mcp_audit_events(client_id, created_at DESC)`)
	_, _ = db.Exec(ctx, `CREATE INDEX IF NOT EXISTS idx_mcp_audit_type ON mcp_audit_events(event_type, created_at DESC)`)
	_, _ = db.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS mcp_oauth_codes (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			code_hash TEXT NOT NULL UNIQUE,
			client_id UUID NOT NULL REFERENCES mcp_clients(id) ON DELETE CASCADE,
			redirect_uri TEXT NOT NULL,
			code_challenge TEXT NOT NULL,
			code_challenge_method TEXT NOT NULL DEFAULT 'S256',
			resource TEXT NOT NULL,
			scope TEXT NOT NULL DEFAULT 'mcp:read',
			user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			expires_at TIMESTAMPTZ NOT NULL,
			consumed_at TIMESTAMPTZ,
			ip_hash TEXT NOT NULL DEFAULT '',
			user_agent_hash TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)
	`)
	_, _ = db.Exec(ctx, `CREATE INDEX IF NOT EXISTS idx_mcp_oauth_codes_client ON mcp_oauth_codes(client_id, expires_at DESC)`)
	_, _ = db.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS mcp_oauth_tokens (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			token_hash TEXT NOT NULL UNIQUE,
			client_id UUID NOT NULL REFERENCES mcp_clients(id) ON DELETE CASCADE,
			resource TEXT NOT NULL,
			scope TEXT NOT NULL DEFAULT 'mcp:read',
			expires_at TIMESTAMPTZ NOT NULL,
			revoked_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			last_used_at TIMESTAMPTZ
		)
	`)
	_, _ = db.Exec(ctx, `CREATE INDEX IF NOT EXISTS idx_mcp_oauth_tokens_client ON mcp_oauth_tokens(client_id, expires_at DESC)`)
	_, _ = db.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS mcp_oauth_refresh_tokens (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			token_hash TEXT NOT NULL UNIQUE,
			client_id UUID NOT NULL REFERENCES mcp_clients(id) ON DELETE CASCADE,
			resource TEXT NOT NULL,
			scope TEXT NOT NULL DEFAULT 'mcp:read',
			expires_at TIMESTAMPTZ NOT NULL,
			revoked_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			last_used_at TIMESTAMPTZ
		)
	`)
	_, _ = db.Exec(ctx, `CREATE INDEX IF NOT EXISTS idx_mcp_oauth_refresh_tokens_client ON mcp_oauth_refresh_tokens(client_id, expires_at DESC)`)

	// Automation schema belongs to Migrate, independently of administrator seeding.
	// ── Task Lists ──
	_, _ = db.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS task_lists (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			name TEXT NOT NULL,
			color TEXT DEFAULT '',
			sort_order INT DEFAULT 0,
			created_by UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)
	`)
	_, _ = db.Exec(ctx, `CREATE INDEX IF NOT EXISTS idx_task_lists_account_id ON task_lists(account_id)`)
	_, _ = db.Exec(ctx, `ALTER TABLE tasks ADD COLUMN IF NOT EXISTS list_id UUID REFERENCES task_lists(id) ON DELETE SET NULL`)
	_, _ = db.Exec(ctx, `CREATE INDEX IF NOT EXISTS idx_tasks_list_id ON tasks(list_id) WHERE list_id IS NOT NULL`)

	// ── Task starred + sort_order ──
	_, _ = db.Exec(ctx, `ALTER TABLE tasks ADD COLUMN IF NOT EXISTS starred BOOLEAN DEFAULT FALSE`)
	_, _ = db.Exec(ctx, `ALTER TABLE tasks ADD COLUMN IF NOT EXISTS sort_order INT DEFAULT 0`)
	_, _ = db.Exec(ctx, `CREATE INDEX IF NOT EXISTS idx_tasks_starred ON tasks(account_id, starred) WHERE starred = TRUE`)

	return nil
}

// MigrateEventPipelines ensures every account has a default event pipeline with
// the canonical stages, then assigns existing events that still have no pipeline.
func MigrateEventPipelines(db *pgxpool.Pool) error {
	ctx := context.Background()

	rows, err := db.Query(ctx, `SELECT id FROM accounts`)
	if err != nil {
		return fmt.Errorf("failed to list accounts for event pipelines: %w", err)
	}
	defer rows.Close()

	var accountIDs []string
	for rows.Next() {
		var aid string
		if err := rows.Scan(&aid); err != nil {
			return err
		}
		accountIDs = append(accountIDs, aid)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	defaultStages := []struct {
		name  string
		color string
	}{
		{"Registrados", "#3b82f6"},
		{"Confirmados", "#10b981"},
		{"Asistentes", "#059669"},
		{"Interesados", "#8b5cf6"},
		{"Contactados", "#eab308"},
		{"Declinados", "#ef4444"},
		{"Pre inscritos", "#f59e0b"},
		{"Inscrito", "#6366f1"},
	}
	statusStageNames := map[string]string{
		"invited":   "Registrados",
		"confirmed": "Confirmados",
		"attended":  "Asistentes",
		"contacted": "Contactados",
		"declined":  "Declinados",
	}

	for _, aid := range accountIDs {
		var pipelineID string
		err := db.QueryRow(ctx, `SELECT id FROM event_pipelines WHERE account_id = $1 AND is_default = TRUE LIMIT 1`, aid).Scan(&pipelineID)
		if err != nil {
			err = db.QueryRow(ctx, `
				INSERT INTO event_pipelines (account_id, name, description, is_default)
				VALUES ($1, 'Pipeline por Defecto', 'Pipeline por defecto para eventos', TRUE)
				RETURNING id
			`, aid).Scan(&pipelineID)
			if err != nil {
				log.Printf("[MIGRATE] Warning: failed to create event pipeline for account %s: %v", aid, err)
				continue
			}
		}

		_, _ = db.Exec(ctx, `UPDATE event_pipeline_stages SET name = 'Pre inscritos' WHERE pipeline_id = $1 AND name = 'Pre inscrito'`, pipelineID)

		stageIDs := make(map[string]string)
		var maxPos int
		_ = db.QueryRow(ctx, `SELECT COALESCE(MAX(position), -1) FROM event_pipeline_stages WHERE pipeline_id = $1`, pipelineID).Scan(&maxPos)
		for i, stage := range defaultStages {
			var stageID string
			err := db.QueryRow(ctx, `
				SELECT id FROM event_pipeline_stages
				WHERE pipeline_id = $1 AND LOWER(name) = LOWER($2)
				LIMIT 1
			`, pipelineID, stage.name).Scan(&stageID)
			if err != nil {
				position := i
				if maxPos >= i {
					maxPos++
					position = maxPos
				}
				err = db.QueryRow(ctx, `
					INSERT INTO event_pipeline_stages (pipeline_id, name, color, position)
					VALUES ($1, $2, $3, $4)
					RETURNING id
				`, pipelineID, stage.name, stage.color, position).Scan(&stageID)
				if err != nil {
					log.Printf("[MIGRATE] Warning: failed to create event stage %s for account %s: %v", stage.name, aid, err)
					continue
				}
			}
			stageIDs[stage.name] = stageID
		}

		_, _ = db.Exec(ctx, `UPDATE events SET pipeline_id = $1 WHERE account_id = $2 AND pipeline_id IS NULL`, pipelineID, aid)

		for status, stageName := range statusStageNames {
			stageID := stageIDs[stageName]
			if stageID == "" {
				continue
			}
			_, _ = db.Exec(ctx, `
				UPDATE event_participants SET stage_id = $1
				WHERE event_id IN (SELECT id FROM events WHERE account_id = $2)
				AND status = $3 AND stage_id IS NULL
			`, stageID, aid, status)
		}
	}

	// Per-user Groq API key for Eros AI assistant
	_, _ = db.Exec(ctx, `ALTER TABLE users ADD COLUMN IF NOT EXISTS groq_api_key TEXT DEFAULT ''`)

	// Eros AI customization per user
	_, _ = db.Exec(ctx, `ALTER TABLE users ADD COLUMN IF NOT EXISTS eros_model TEXT DEFAULT ''`)
	_, _ = db.Exec(ctx, `ALTER TABLE users ADD COLUMN IF NOT EXISTS eros_role TEXT DEFAULT ''`)
	_, _ = db.Exec(ctx, `ALTER TABLE users ADD COLUMN IF NOT EXISTS eros_instructions TEXT DEFAULT ''`)

	// Saved filter for pending logbooks (bitácoras)
	_, _ = db.Exec(ctx, `ALTER TABLE event_logbooks ADD COLUMN IF NOT EXISTS saved_filter JSONB DEFAULT NULL`)

	// AI Token Usage logs
	_, _ = db.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS ai_token_logs (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			api_key_preview TEXT NOT NULL,
			model TEXT NOT NULL,
			input_tokens INT NOT NULL DEFAULT 0,
			output_tokens INT NOT NULL DEFAULT 0,
			total_tokens INT NOT NULL DEFAULT 0,
			created_at TIMESTAMP WITH TIME ZONE DEFAULT NOW()
		)
	`)

	// ── Add missing event pipeline stages to ALL existing default pipelines ──
	// Adds: Interesados, Pre inscritos, Inscrito (if not present)
	// Renames: "Pre inscrito" → "Pre inscritos" (plural consistency)
	{
		_, _ = db.Exec(ctx, `UPDATE event_pipeline_stages SET name = 'Pre inscritos' WHERE name = 'Pre inscrito'`)
		_, _ = db.Exec(ctx, `DELETE FROM event_pipeline_stages WHERE name = 'No asistieron'`)

		newStages := []struct {
			name  string
			color string
		}{
			{"Interesados", "#8b5cf6"},
			{"Contactados", "#eab308"},
			{"Declinados", "#ef4444"},
			{"Pre inscritos", "#f59e0b"},
			{"Inscrito", "#6366f1"},
		}

		pipelineRows, err := db.Query(ctx, `SELECT id FROM event_pipelines WHERE is_default = TRUE`)
		if err == nil {
			var pipelineIDs []string
			for pipelineRows.Next() {
				var pid string
				if err := pipelineRows.Scan(&pid); err == nil {
					pipelineIDs = append(pipelineIDs, pid)
				}
			}
			pipelineRows.Close()

			for _, pid := range pipelineIDs {
				var maxPos int
				_ = db.QueryRow(ctx, `SELECT COALESCE(MAX(position), -1) FROM event_pipeline_stages WHERE pipeline_id = $1`, pid).Scan(&maxPos)

				for _, stage := range newStages {
					var exists bool
					_ = db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM event_pipeline_stages WHERE pipeline_id = $1 AND name = $2)`, pid, stage.name).Scan(&exists)
					if !exists {
						maxPos++
						_, _ = db.Exec(ctx, `INSERT INTO event_pipeline_stages (pipeline_id, name, color, position) VALUES ($1, $2, $3, $4)`, pid, stage.name, stage.color, maxPos)
						log.Printf("[MIGRATE] Added stage '%s' to pipeline %s at position %d", stage.name, pid, maxPos)
					}
				}
			}
		}
	}

	// ── Task Lists ──
	// (Moved to Migrate function)

	return nil
}

// SeedTemplateSurveys ensures all accounts have the three canonical built-in
// templates. It is safe on every startup and never creates an answerable survey.
func SeedTemplateSurveys(db *pgxpool.Pool) error {
	ctx := context.Background()

	rows, err := db.Query(ctx, `SELECT id FROM accounts`)
	if err != nil {
		return fmt.Errorf("[SEED] failed to list accounts: %w", err)
	}
	defer rows.Close()

	var accountIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		accountIDs = append(accountIDs, id)
	}

	for _, accountID := range accountIDs {
		if err := seedTemplateSurveysForAccount(ctx, db, accountID); err != nil {
			log.Printf("[SEED] Warning: failed to seed templates for account %s: %v", accountID, err)
		}
	}
	return nil
}

// SeedTemplateSurveysForAccount seeds the 3 template surveys for a single account.
func SeedTemplateSurveysForAccount(db *pgxpool.Pool, accountID string) error {
	return seedTemplateSurveysForAccount(context.Background(), db, accountID)
}

func seedTemplateSurveysForAccount(ctx context.Context, db *pgxpool.Pool, accountID string) error {
	templates := []builtInSurveyTemplateSeed{
		{
			slugSuffix:  "motivaciones",
			name:        "Motivaciones para Estudiar en Nueva Acrópolis",
			description: "Descubre qué inspira a nuestros estudiantes a iniciar y continuar su camino en la filosofía práctica.",
			welcomeT:    "¿Qué te inspiró a estudiar filosofía?",
			welcomeD:    "Queremos conocer tu historia. Esta breve encuesta nos ayuda a entender qué te motivó a dar el primer paso y qué te impulsa a seguir creciendo con nosotros.",
			thankT:      "¡Gracias por compartir tu experiencia!",
			thankM:      "Tu historia nos inspira a seguir creando espacios de crecimiento. Cada respuesta nos ayuda a mejorar y llegar a más personas que buscan lo mismo que tú encontraste aquí.",
			branding:    `{"bg_color":"#0f172a","accent_color":"#f59e0b","font_family":"Playfair Display","title_size":"lg","text_color":"#f8fafc","button_style":"pill","bg_overlay":"0","question_align":"center"}`,
			questions: []builtInSurveyQuestionSeed{
				{0, "single_choice", "¿Cómo conociste Nueva Acrópolis?", "Selecciona la opción que mejor describa cómo llegaste a nosotros.", true, `{"options":["Recomendación de un amigo o familiar","Redes sociales (Facebook, Instagram, TikTok)","Búsqueda en internet","Pasé por la sede y me llamó la atención","Un evento o charla abierta","Publicidad (volantes, afiches, anuncios)","Otro"]}`},
				{1, "multiple_choice", "¿Qué te motivó a inscribirte por primera vez?", "Puedes seleccionar más de una opción.", true, `{"options":["Interés por la filosofía y el autoconocimiento","Buscar un propósito o sentido de vida","Desarrollar habilidades de liderazgo","Conocer personas con intereses similares","Superar una etapa difícil en mi vida","Curiosidad por las culturas antiguas","Crecimiento personal y espiritual","El voluntariado y la acción social"]}`},
				{2, "likert", "¿Qué tan importante fue cada factor en tu decisión de inscribirte?", "Valora del 1 (nada importante) al 5 (muy importante).", true, `{"likert_scale":5,"likert_min":"Nada importante","likert_max":"Muy importante"}`},
				{3, "single_choice", "¿Cuánto tiempo llevas estudiando en Nueva Acrópolis?", "", true, `{"options":["Menos de 3 meses","3 a 6 meses","6 meses a 1 año","1 a 2 años","2 a 5 años","Más de 5 años"]}`},
				{4, "multiple_choice", "¿Qué es lo que más valoras de tu experiencia en Nueva Acrópolis?", "Selecciona todas las que apliquen.", true, `{"options":["Las enseñanzas filosóficas y su aplicación práctica","La comunidad y los lazos de amistad","Las actividades de voluntariado","El desarrollo de disciplina y constancia","Los retiros y actividades especiales","Los profesores y mentores","El ambiente de respeto y crecimiento","Las artes marciales o actividades físicas"]}`},
				{5, "rating", "¿Qué tan probable es que recomiendes Nueva Acrópolis a un amigo o familiar?", `Donde 1 es "Nada probable" y 10 es "Totalmente probable".`, true, `{"max_rating":10}`},
				{6, "single_choice", "¿Qué te impulsa a continuar estudiando?", "", true, `{"options":["Siento que sigo creciendo como persona","La comunidad se ha vuelto parte de mi vida","Quiero profundizar más en las enseñanzas","Me motiva contribuir al mundo a través del voluntariado","Encuentro respuestas a mis preguntas de vida","El compromiso con mi propio desarrollo"]}`},
				{7, "long_text", "¿Hay alguna experiencia o momento en Nueva Acrópolis que haya sido especialmente significativo para ti?", "Comparte libremente. Tu historia puede inspirar a otros.", false, `{"placeholder":"Cuéntanos ese momento que marcó la diferencia..."}`},
			},
		},
		{
			slugSuffix:  "perfil",
			name:        "Conoce a Nuestros Estudiantes",
			description: "Perfil de intereses, edades y preocupaciones de los estudiantes para diseñar mejores programas.",
			welcomeT:    "Queremos conocerte mejor",
			welcomeD:    "Ayúdanos a entender quiénes somos como comunidad. Tus respuestas nos permiten crear programas que realmente respondan a lo que necesitas.",
			thankT:      "¡Tu voz cuenta!",
			thankM:      "Gracias por tomarte el tiempo de responder. Con esta información diseñaremos experiencias más significativas para ti y para quienes vendrán después.",
			branding:    `{"bg_color":"#1e293b","accent_color":"#10b981","font_family":"Poppins","title_size":"lg","text_color":"#e2e8f0","button_style":"rounded","bg_overlay":"0","question_align":"center"}`,
			questions: []builtInSurveyQuestionSeed{
				{0, "single_choice", "¿En qué rango de edad te encuentras?", "", true, `{"options":["15 a 20 años","21 a 25 años","26 a 30 años","31 a 40 años","41 a 50 años","51 a 60 años","Más de 60 años"]}`},
				{1, "single_choice", "¿Cuál es tu ocupación principal?", "", true, `{"options":["Estudiante universitario","Profesional independiente","Empleado en empresa privada","Funcionario público","Emprendedor / empresario","Jubilado / retirado","Ama de casa","Artista / creativo","Otro"]}`},
				{2, "multiple_choice", "¿Cuáles de estos temas te interesan más?", "Selecciona todos los que despierten tu curiosidad.", true, `{"options":["Filosofía práctica y ética","Psicología y autoconocimiento","Historia de las civilizaciones antiguas","Liderazgo y trabajo en equipo","Meditación y vida interior","Ecología y cuidado del planeta","Arte y expresión creativa","Ciencia y cosmovisión","Oratoria y comunicación","Artes marciales y disciplina corporal"]}`},
				{3, "multiple_choice", "¿Cuáles son tus principales preocupaciones en la vida actualmente?", "Selecciona hasta 3 opciones que resuenen contigo.", true, `{"options":["Encontrar mi vocación o propósito de vida","Estrés laboral o académico","Relaciones personales y comunicación","Estabilidad económica","Salud física y mental","Sentirme parte de una comunidad con valores","Incertidumbre sobre el futuro","Falta de motivación o inspiración","El estado del mundo y la sociedad","Quiero contribuir más a la sociedad"]}`},
				{4, "single_choice", "¿Qué buscas principalmente al estudiar en Nueva Acrópolis?", "", true, `{"options":["Herramientas para enfrentar la vida con más claridad","Una comunidad con la que comparta valores","Conocimiento que no encuentro en la educación tradicional","Desarrollar mi carácter y disciplina","Aportar algo al mundo desde el voluntariado","Un espacio de paz y reflexión"]}`},
				{5, "rating", "¿Qué tan satisfecho estás con tu experiencia hasta ahora?", `Donde 1 es "Nada satisfecho" y 5 es "Muy satisfecho".`, true, `{"max_rating":5}`},
				{6, "likert", "¿Qué tan de acuerdo estás con la siguiente afirmación?", `"Nueva Acrópolis me ha ayudado a crecer como persona."`, true, `{"likert_scale":5,"likert_min":"Totalmente en desacuerdo","likert_max":"Totalmente de acuerdo"}`},
				{7, "single_choice", "¿Con qué frecuencia participas en actividades de Nueva Acrópolis?", "", true, `{"options":["Varias veces por semana","Una vez por semana","Cada dos semanas","Una vez al mes","Esporádicamente"]}`},
				{8, "long_text", "¿Qué programa, taller o actividad te gustaría que ofreciéramos?", "Tus sugerencias son valiosas para nosotros.", false, `{"placeholder":"Comparte tus ideas..."}`},
			},
		},
		{
			slugSuffix:  "habitos",
			name:        "Hábitos y Medios de Comunicación",
			description: "Análisis de consumo de medios y hábitos digitales para optimizar la difusión de nuestras actividades.",
			welcomeT:    "¿Cómo te conectas con el mundo?",
			welcomeD:    "Queremos saber cómo consumes información y en qué inviertes tu tiempo libre. Esto nos ayuda a llegar a más personas que, como tú, buscan algo diferente.",
			thankT:      "¡Gracias por ayudarnos a crecer!",
			thankM:      "Con tus respuestas podremos llevar nuestro mensaje a más personas que buscan filosofía, crecimiento y comunidad. Eres parte fundamental de este esfuerzo.",
			branding:    `{"bg_color":"#0c0a09","accent_color":"#8b5cf6","font_family":"Space Grotesk","title_size":"lg","text_color":"#fafaf9","button_style":"pill","bg_overlay":"0","question_align":"center"}`,
			questions: []builtInSurveyQuestionSeed{
				{0, "multiple_choice", "¿Qué redes sociales usas con más frecuencia?", "Selecciona todas las que uses al menos una vez por semana.", true, `{"options":["Instagram","Facebook","TikTok","YouTube","X (Twitter)","LinkedIn","WhatsApp (grupos y canales)","Telegram","Pinterest","Reddit","Ninguna"]}`},
				{1, "single_choice", "¿Cuántas horas al día pasas en redes sociales?", "", true, `{"options":["Menos de 1 hora","1 a 2 horas","2 a 3 horas","3 a 5 horas","Más de 5 horas"]}`},
				{2, "multiple_choice", "¿Qué tipo de contenido consumes principalmente en internet?", "Selecciona todos los que apliquen.", true, `{"options":["Noticias y actualidad","Entretenimiento y humor","Desarrollo personal y motivación","Educación y cursos online","Filosofía y espiritualidad","Ciencia y tecnología","Podcasts y entrevistas","Música y arte","Fitness y salud","Viajes y cultura"]}`},
				{3, "single_choice", "¿Cuál es tu formato de contenido preferido?", "", true, `{"options":["Videos cortos (Reels, TikTok, Shorts)","Videos largos (YouTube, documentales)","Artículos y blogs","Podcasts y audio","Imágenes e infografías","Historias efímeras (Stories)","Transmisiones en vivo"]}`},
				{4, "multiple_choice", "¿En qué actividades inviertes más tu tiempo libre?", "Selecciona las 3 principales.", true, `{"options":["Navegar redes sociales","Leer libros o artículos","Hacer ejercicio o deporte","Ver series o películas","Estar con familia o amigos","Meditar o actividades introspectivas","Videojuegos","Aprender algo nuevo (cursos, tutoriales)","Voluntariado o actividades comunitarias","Escuchar música o podcasts","Actividades artísticas o creativas"]}`},
				{5, "single_choice", "¿En qué horario sueles estar más activo en redes sociales?", "", true, `{"options":["Mañana (6am - 12pm)","Tarde (12pm - 6pm)","Noche (6pm - 10pm)","Madrugada (10pm - 6am)","Todo el día por igual"]}`},
				{6, "single_choice", "¿Cómo prefieres enterarte de eventos y actividades?", "", true, `{"options":["WhatsApp (mensaje directo)","Instagram (publicaciones o historias)","Facebook (eventos o publicaciones)","Correo electrónico","Boca a boca (amigos, familia)","Afiches o volantes físicos","Página web"]}`},
				{7, "single_choice", "¿Escuchas podcasts regularmente?", "", true, `{"options":["Sí, todos los días","Sí, varias veces por semana","Ocasionalmente (1-2 veces al mes)","Casi nunca","No escucho podcasts"]}`},
				{8, "rating", "¿Qué tanto influyen las redes sociales en tus decisiones de asistir a eventos o actividades?", `Donde 1 es "No influyen nada" y 5 es "Influyen mucho".`, true, `{"max_rating":5}`},
				{9, "long_text", "¿Hay algún creador de contenido, canal o podcast sobre filosofía, desarrollo personal o espiritualidad que nos recomiendes?", "Nos encantaría conocer tus referencias favoritas.", false, `{"placeholder":"Comparte aquí tus recomendaciones..."}`},
			},
		},
	}

	return seedCanonicalSurveyTemplatesForAccount(ctx, db, accountID, templates)
}
