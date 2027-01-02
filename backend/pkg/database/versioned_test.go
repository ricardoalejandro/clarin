package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
)

func TestVersionedCheckCoverage(t *testing.T) {
	catalog := []MigrationInfo{{ID: "202612130010_example"}}
	for _, bad := range []map[string]string{nil, {"wrong": "SELECT true"}, {catalog[0].ID: " "}} {
		if checkCoverage(catalog, bad) == nil {
			t.Fatal("missing migration postcondition accepted")
		}
	}
}

func TestVersionedCatalog(t *testing.T) {
	catalog, err := MigrationCatalog()
	if err != nil || len(catalog) == 0 || catalog[0].ID != "202612130001_api_keys" ||
		catalog[0].Checksum != "380d3082f2a48a79048412e6c29687c6b739c68580b4b40199715dfd98879668" {
		t.Fatalf("missing or changed first migration: %v", err)
	}
	raw, err := json.Marshal(catalog[0])
	if err != nil || string(raw) != `{"id":"202612130001_api_keys","checksum":"`+catalog[0].Checksum+`"}` {
		t.Fatal("catalog must contain only migration identities")
	}
	const valid = "-- +goose Up\nSELECT 1;\n"
	files := fstest.MapFS{"migrations/202612130010_test.sql": {Data: []byte(valid)}}
	first, err := readCatalog(files)
	if err != nil {
		t.Fatal(err)
	}
	files["migrations/202612130010_test.sql"].Data = []byte(strings.ReplaceAll(valid, "\n", "\r\n"))
	second, err := readCatalog(files)
	if err != nil || !reflect.DeepEqual(first, second) {
		t.Fatal("line ending normalization failed")
	}
	for name, sql := range map[string]string{
		"bad.sql":                    valid,
		"202612130010_duplicate.sql": valid,
		"202612130011_missing.sql":   "SELECT 1;\n",
		"202612130011_unsafe.sql":    "-- +goose Up\n-- +goose NO TRANSACTION\nSELECT 1;\n",
	} {
		files["migrations/"+name] = &fstest.MapFile{Data: []byte(sql)}
		if _, err := readCatalog(files); err == nil {
			t.Errorf("accepted invalid file %s", name)
		}
		delete(files, "migrations/"+name)
	}
}

// The opt-in database is disposable. A unique schema isolates every run, even
// when multiple test jobs share the PostgreSQL instance.
func TestVersionedPostgres(t *testing.T) {
	raw := os.Getenv("CLARIN_MIGRATION_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("isolated PostgreSQL integration not enabled")
	}
	cfg, err := pgxpool.ParseConfig(raw)
	if err != nil || cfg.ConnConfig.Database != "clarin_migration_test" {
		t.Fatal("dedicated clarin_migration_test database required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	schema := "qa_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	cfg.MaxConns = 4
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("cannot open isolated database")
	}
	defer db.Close()
	var isolated bool
	if err := db.QueryRow(ctx, `SELECT current_database()='clarin_migration_test'
		AND current_setting('server_version_num')::integer >= 160000`).Scan(&isolated); err != nil || !isolated {
		t.Fatal("expected PostgreSQL 16+ on clarin_migration_test")
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatalf("test SQL failed: %v", err)
		}
	}
	check := func(query string) {
		t.Helper()
		var ok bool
		if err := db.QueryRow(ctx, query).Scan(&ok); err != nil || !ok {
			t.Fatalf("failed test invariant %s: %v", query, err)
		}
	}
	ident := pgx.Identifier{schema}.Sanitize()
	exec("CREATE SCHEMA " + ident)
	defer exec("DROP SCHEMA " + ident + " CASCADE")
	check(`SELECT current_schema()=current_setting('search_path')`)
	before, err := MigrationStatus(ctx, db)
	if err != nil || before[0].Status != "pending" {
		t.Fatalf("unexpected empty history: %v", err)
	}
	if MigratePending(ctx, db, "qa") == nil {
		t.Fatal("pending cannot initialize a blank database")
	}
	check(`SELECT to_regclass('goose_db_version') IS NULL AND to_regclass('schema_migrations') IS NULL`)
	exec(`CREATE TABLE accounts(id UUID PRIMARY KEY DEFAULT gen_random_uuid());
		INSERT INTO accounts DEFAULT VALUES;
		INSERT INTO accounts DEFAULT VALUES;
		-- Minimal pre-Goose media inventory contract. The full migration and
		-- trigger effects run against real media_assets in provider tests.
		CREATE TABLE media_assets(id uuid PRIMARY KEY, account_id uuid NOT NULL, UNIQUE(account_id,id));
		CREATE FUNCTION clarin_storage_inventory_source_change() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RETURN NULL; END; $$;
		CREATE TABLE users(is_admin boolean,id uuid PRIMARY KEY DEFAULT gen_random_uuid(),is_active boolean DEFAULT true);
		CREATE TABLE chat_send_operations(account_id uuid,provider_chat_id uuid,updated_at timestamptz,state text);
		INSERT INTO users VALUES(true);
		CREATE TABLE user_accounts(id uuid PRIMARY KEY DEFAULT gen_random_uuid(), user_id uuid, account_id uuid, role text, UNIQUE(user_id, account_id));
		CREATE TABLE mcp_clients(id uuid PRIMARY KEY DEFAULT gen_random_uuid(), account_id uuid REFERENCES accounts(id),
        events_enabled boolean NOT NULL DEFAULT false, send_only boolean NOT NULL DEFAULT false,
        events_revision bigint NOT NULL DEFAULT 0, sender_revision bigint NOT NULL DEFAULT 0,
        events_authorized_phone text NOT NULL DEFAULT '', sender_phone text);
        INSERT INTO mcp_clients(account_id,events_enabled,events_revision,events_authorized_phone,sender_phone)
            SELECT id,true,12,'+12025550101','+12025550102' FROM accounts;
        CREATE TABLE mcp_event_code_grants(id uuid);
        CREATE TABLE mcp_event_session_grants(id uuid);
        CREATE TABLE mcp_event_outbox(id uuid,account_id uuid);
        INSERT INTO mcp_event_outbox SELECT gen_random_uuid(),id FROM accounts;
        INSERT INTO mcp_event_code_grants VALUES(gen_random_uuid());
        INSERT INTO mcp_event_session_grants VALUES(gen_random_uuid());
        ALTER TABLE mcp_clients ADD COLUMN sender_device_id uuid, ADD COLUMN sender_epoch_id uuid,
          ADD COLUMN sender_owner_id uuid, ADD COLUMN status text DEFAULT 'active',
          ADD COLUMN read_device_id uuid, ADD COLUMN read_epoch_id uuid,
          ADD COLUMN read_owner_id uuid, ADD COLUMN read_phone text,
          ADD COLUMN allow_write boolean NOT NULL DEFAULT false,
          ADD COLUMN file_download_mode text NOT NULL DEFAULT 'restricted', ADD COLUMN file_origins text[];
        CREATE TABLE mcp_oauth_codes(id uuid, client_id uuid, scope text);
        CREATE TABLE mcp_sessions(id uuid PRIMARY KEY, client_id uuid, scope text);
        INSERT INTO mcp_sessions VALUES(gen_random_uuid());
        INSERT INTO mcp_oauth_codes VALUES(gen_random_uuid());
        CREATE TABLE mcp_direct_sends(id uuid,account_id uuid,client_id uuid,idempotency_key uuid);
        INSERT INTO mcp_direct_sends SELECT gen_random_uuid(),account_id,id,gen_random_uuid() FROM mcp_clients;
        CREATE TABLE contacts(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),account_id uuid,custom_name text, name text, last_name text, short_name text, push_name text, company text, UNIQUE(account_id,id));
        CREATE TABLE whatsapp_opt_ins(account_id uuid,phone varchar(30),UNIQUE(account_id,phone));
        -- Include the pre-existing Cloud routing fields used by cloud_guard_phone_insert.
        CREATE TABLE chats(canonical_chat_id uuid, contact_id uuid, binding_revision bigint, name text,id uuid, account_id uuid, device_id uuid,
            channel_key varchar(150) NOT NULL DEFAULT 'whatsapp_web', jid varchar(255) NOT NULL, UNIQUE(account_id,id));
        CREATE TABLE devices(account_id uuid,id uuid, waba_id varchar(100), UNIQUE(account_id,id));
        CREATE TABLE whatsapp_conversation_owners(account_id uuid,id uuid, UNIQUE(account_id,id));
        CREATE TABLE messages(id uuid,account_id uuid,timestamp timestamptz,body text,media_filename text,is_revoked boolean,is_view_once boolean);
        INSERT INTO messages(account_id,body) SELECT id,'¡Sí, Muñoz!' FROM accounts;
        CREATE TABLE api_keys (account_id UUID, key_hash TEXT)`)
	// Both indexes can be created on this incompatible legacy table. The
	// postcondition must roll them and both applied records back together.
	if MigratePending(ctx, db, "qa") == nil {
		t.Fatal("incompatible schema accepted")
	}
	check(`SELECT to_regclass('idx_api_keys_account_id') IS NULL AND to_regclass('idx_api_keys_key_hash') IS NULL
		AND NOT EXISTS(SELECT 1 FROM schema_migrations)
		AND NOT EXISTS(SELECT 1 FROM goose_db_version WHERE version_id>0)`)
	exec(`DROP TABLE api_keys;
        ALTER TABLE mcp_direct_sends ADD COLUMN event_reply_id uuid`)
	if MigratePending(ctx, db, "qa-first") == nil {
		t.Fatal("incompatible reply schema accepted")
	}
	check(`SELECT count(*)=1 FROM schema_migrations WHERE id='202612130001_api_keys'`)
	check(`SELECT NOT EXISTS(SELECT 1 FROM pg_attribute WHERE attrelid='mcp_clients'::regclass AND attname='events_authorized_phones')
        AND NOT EXISTS(SELECT FROM schema_migrations WHERE id='202612140001_mcp_event_phones')
        AND NOT EXISTS(SELECT FROM goose_db_version WHERE version_id=202612140001)`)
	// A conflicting function fails after the new column and constraint are
	// created. Goose must leave the previous release and both ledgers intact.
	exec(`ALTER TABLE mcp_direct_sends DROP COLUMN event_reply_id;
        CREATE FUNCTION mcp_require_owner_delivery() RETURNS trigger LANGUAGE plpgsql
        AS $$ BEGIN RETURN NEW; END $$`)
	if MigratePending(ctx, db, "qa-first") == nil {
		t.Fatal("conflicting owner delivery guard accepted")
	}
	check(`SELECT EXISTS(SELECT FROM schema_migrations WHERE id='202612150001_mcp_private_notices')
        AND NOT EXISTS(SELECT FROM pg_attribute WHERE attrelid='mcp_direct_sends'::regclass AND attname='owner_recipient_id')
        AND to_regclass('mcp_owner_delivery_key') IS NULL
        AND NOT EXISTS(SELECT FROM pg_constraint WHERE conrelid='mcp_direct_sends'::regclass AND conname='mcp_owner_delivery_exclusive')
        AND NOT EXISTS(SELECT FROM schema_migrations WHERE id='202612150002_mcp_owner_deliveries')
        AND NOT EXISTS(SELECT FROM goose_db_version WHERE version_id=202612150002)`)
	exec(`DROP FUNCTION mcp_require_owner_delivery();
        INSERT INTO mcp_notice_members(account_id,client_id,phone,name)
          SELECT account_id,id,events_authorized_phone,'Equipo' FROM mcp_clients;
        ALTER TABLE mcp_event_session_grants ADD COLUMN include_member_services text`)
	if MigratePending(ctx, db, "qa-first") == nil {
		t.Fatal("incompatible sender profile consent accepted")
	}
	check(`SELECT NOT EXISTS (SELECT FROM pg_attribute WHERE attrelid='mcp_notice_members'::regclass AND attname='email')
        AND NOT EXISTS (SELECT FROM pg_attribute WHERE attrelid='mcp_event_code_grants'::regclass AND attname='include_member_services')
        AND NOT EXISTS (SELECT FROM schema_migrations WHERE id='202612170001_mcp_member_email')
        AND NOT EXISTS (SELECT FROM goose_db_version WHERE version_id=202612170001)`)
	exec(`ALTER TABLE mcp_event_session_grants DROP COLUMN include_member_services`)
	exec(`ALTER TABLE mcp_event_code_grants ADD COLUMN reconnect_binding text`)
	if MigratePending(ctx, db, "qa-first") == nil {
		t.Fatal("accepted an incompatible subscription binding")
	}
	check(`SELECT EXISTS (SELECT FROM schema_migrations WHERE id='202612170003_mcp_task_status')
        AND NOT EXISTS (SELECT FROM schema_migrations WHERE id='202612170004_mcp_dot_reconnect')
        AND NOT EXISTS (SELECT FROM goose_db_version WHERE version_id=202612170004)`)
	exec(`ALTER TABLE mcp_event_code_grants DROP COLUMN reconnect_binding;
		CREATE TABLE account_trusted_session_policies(account_id integer)`)
	if MigratePending(ctx, db, "qa-first") == nil {
		t.Fatal("accepted a conflicting extended trusted policy")
	}
	check(`SELECT EXISTS (SELECT FROM schema_migrations WHERE id='202612190005_chat_message_album')
        AND NOT EXISTS (SELECT FROM schema_migrations WHERE id='202612200001_trusted_activity')
        AND NOT EXISTS (SELECT FROM goose_db_version WHERE version_id=202612200001)`)
	exec(`DROP TABLE account_trusted_session_policies;
		CREATE TABLE security_events(account_id uuid, type text, metadata jsonb);
		INSERT INTO accounts(id, trusted_session_idle_timeout_minutes) VALUES
			('00000000-0000-4000-8000-000000000068',0),
			('00000000-0000-4000-8000-000000000069',120),
			('00000000-0000-4000-8000-000000000070',10080);
		INSERT INTO security_events VALUES ('00000000-0000-4000-8000-000000000070',
			'account_session_policy_changed','{"previous_trusted_idle_timeout_minutes":120,"trusted_idle_timeout_minutes":10080}')`)
	exec(`ALTER TABLE users ADD COLUMN seen_product_release text`)
	if MigratePending(ctx, db, "qa-first") == nil {
		t.Fatal("accepted an incompatible product release column")
	}
	check(`SELECT EXISTS(SELECT FROM schema_migrations WHERE id='202612200001_trusted_activity')
        AND NOT EXISTS(SELECT FROM schema_migrations WHERE id='202612210001_product_release')
        AND NOT EXISTS(SELECT FROM goose_db_version WHERE version_id=202612210001)`)
	// Existing policies include a reviewed exception, an enabled account,
	// and the previous implicit default. Only the two missing rows may change.
	exec(`ALTER TABLE users DROP COLUMN seen_product_release;
		CREATE TABLE event_membership_policy_state (
			account_id uuid PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
			mode text NOT NULL DEFAULT 'audit_only' CHECK (mode IN ('audit_only','strict')),
			policy_version integer NOT NULL DEFAULT 1,
			audited_at timestamptz, enabled_at timestamptz, enabled_by uuid,
			updated_at timestamptz NOT NULL DEFAULT NOW()
		);
		INSERT INTO event_membership_policy_state(account_id,mode,audited_at,enabled_at) VALUES
			('00000000-0000-4000-8000-000000000068','audit_only','2026-01-01 UTC',NULL),
			('00000000-0000-4000-8000-000000000069','strict','2026-02-01 UTC','2026-02-02 UTC'),
			('00000000-0000-4000-8000-000000000070','audit_only',NULL,NULL);
		ALTER TABLE event_membership_policy_state ADD CONSTRAINT reject_backfill CHECK (false) NOT VALID`)
	if MigratePending(ctx, db, "qa-first") == nil {
		t.Fatal("expected event policy backfill to fail")
	}
	check(`SELECT EXISTS(SELECT FROM schema_migrations WHERE id='202612210001_product_release')
		AND NOT EXISTS(SELECT FROM schema_migrations WHERE id='202612220001_event_membership_defaults')
		AND NOT EXISTS(SELECT FROM goose_db_version WHERE version_id=202612220001)
		AND to_regprocedure('init_event_membership_policy()') IS NULL
		AND (SELECT count(*)=3 FROM event_membership_policy_state)
		AND EXISTS(SELECT FROM pg_attribute a JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
			WHERE a.attrelid='event_membership_policy_state'::regclass AND a.attname='mode'
			AND pg_get_expr(d.adbin,d.adrelid)='''audit_only''::text')`)
	exec(`ALTER TABLE event_membership_policy_state DROP CONSTRAINT reject_backfill`)
	exec(contactHistoryFixtureSQL)
	// A conflicting guard must leave the previous release usable. No part of
	// the new profile or either version record may survive the failed upgrade.
	exec(`CREATE FUNCTION mcp_enforce_contacts_only_scope() RETURNS trigger LANGUAGE plpgsql
            AS $$ BEGIN RETURN NEW; END $$`)
	if MigratePending(ctx, db, "qa-first") == nil {
		t.Fatal("conflicting contact scope guard accepted")
	}
	check(`SELECT EXISTS(SELECT FROM schema_migrations WHERE id='202612300002_mcp_contacts')
        AND NOT EXISTS(SELECT FROM pg_attribute WHERE attrelid='mcp_clients'::regclass AND attname='contacts_only')
        AND to_regprocedure('mcp_protect_contact_profile()') IS NULL
        AND NOT EXISTS(SELECT FROM schema_migrations WHERE id='202612310001_mcp_contacts_only')
        AND NOT EXISTS(SELECT FROM goose_db_version WHERE version_id=202612310001)`)
	exec(`DROP FUNCTION mcp_enforce_contacts_only_scope();
        INSERT INTO mcp_clients(account_id,contact_tools,contact_revision)
          SELECT id,ARRAY['search_contacts'],7 FROM accounts LIMIT 1;
        INSERT INTO mcp_sessions(id,client_id,scope,contact_revision)
          SELECT gen_random_uuid(),id,'mcp:read',contact_revision FROM mcp_clients WHERE contact_revision=7`)
	// The first ALTER and both ledgers must roll back if the second table
	// has an incompatible column. The prior deployment stays valid.
	exec(`CREATE TABLE program_session_observations(
		id uuid PRIMARY KEY DEFAULT gen_random_uuid(),account_id uuid NOT NULL,
		session_id uuid NOT NULL,notes text NOT NULL,formatted text);
		INSERT INTO program_session_observations(account_id,session_id,notes)
		SELECT DISTINCT account_id, account_id, '*literal* _test_' FROM contacts`)
	if MigratePending(ctx, db, "qa-first") == nil {
		t.Fatal("accepted incompatible session observation format")
	}
	check(`SELECT EXISTS(SELECT FROM schema_migrations WHERE id='202701050001_ai_agent_limits')
		AND NOT EXISTS(SELECT FROM pg_attribute WHERE attrelid='interactions'::regclass AND attname='formatted')
		AND NOT EXISTS(SELECT FROM schema_migrations WHERE id='202701060001_observation_format')
		AND NOT EXISTS(SELECT FROM goose_db_version WHERE version_id=202701060001)`)
	exec(`ALTER TABLE program_session_observations DROP COLUMN formatted`)
	exec(previousAgentData)
	// Exercise the previous catalogue with a manual pause and an earlier
	// resume. Fail after copying the boundary but before committing the
	// suggestion migration. Neither the columns nor its ledgers may leak.
	exec(`INSERT INTO ai_bot_chat_controls
 (account_id,peer_digest,paused,publication_id,chat_id,contact_id,binding_revision,updated_by,resumed_at)
 SELECT account_id,decode(repeat('ac',32),'hex'),false,publication_id,chat_id,contact_id,binding_revision,
 updated_by,'2026-12-01T16:00:00Z' FROM ai_bot_chat_controls WHERE peer_digest=decode(repeat('ab',32),'hex');
 CREATE TABLE ai_suggestion_costs(conflict boolean)`)
	if MigratePending(ctx, db, "qa-first") == nil {
		t.Fatal("accepted incompatible suggestion cost table")
	}
	check(`SELECT EXISTS(SELECT FROM schema_migrations WHERE id='202701080001_event_sessions')
 AND NOT EXISTS(SELECT FROM pg_attribute WHERE attrelid='ai_bot_chat_controls'::regclass AND attname='context_after')
 AND to_regclass('ai_agent_suggestions') IS NULL
 AND NOT EXISTS(SELECT FROM schema_migrations WHERE id='202701080003_ai_suggestions')
 AND NOT EXISTS(SELECT FROM goose_db_version WHERE version_id=202701080003)
 AND EXISTS(SELECT FROM ai_bot_chat_controls WHERE NOT paused AND resumed_at='2026-12-01T16:00:00Z')`)
	exec(`DROP TABLE ai_suggestion_costs`)
	done := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { done <- MigratePending(ctx, db, "qa-first") }()
	}
	first, second := <-done, <-done
	if first != nil || second != nil {
		t.Fatalf("concurrent Goose upgrade failed: %v / %v", first, second)
	}
	check(`SELECT count(*)=1 FROM schema_migrations WHERE id='202612130001_api_keys'`)
	check(`SELECT count(*)=1 FROM goose_db_version WHERE version_id=202612130001 AND is_applied`)
	check(`SELECT count(*)=1 FROM schema_migrations WHERE id='202612140001_mcp_event_phones'`)
	check(`SELECT count(*)=1 FROM goose_db_version WHERE version_id=202612140001 AND is_applied`)
	check(`SELECT count(*)=1 FROM schema_migrations WHERE id='202612150002_mcp_owner_deliveries'`)
	check(`SELECT count(*)=1 FROM goose_db_version WHERE version_id=202612150002 AND is_applied`)
	check(`SELECT count(*)=1 FROM schema_migrations WHERE id='202612170001_mcp_member_email'`)
	check(`SELECT count(*)=1 FROM goose_db_version WHERE version_id=202612170001 AND is_applied`)
	check(`SELECT count(*)=1 FROM schema_migrations WHERE id='202612170003_mcp_task_status'`)
	check(`SELECT count(*)=1 FROM goose_db_version WHERE version_id=202612170003 AND is_applied`)
	check(`SELECT count(*)=1 FROM schema_migrations WHERE id='202612170004_mcp_dot_reconnect'`)
	check(`SELECT count(*)=1 FROM schema_migrations WHERE id='202612190003_team_presence'`)
	check(`SELECT count(*)=1 FROM goose_db_version WHERE version_id=202612210001 AND is_applied`)
	check(`SELECT count(*)=1 FROM goose_db_version WHERE version_id=202612220001 AND is_applied`)
	check(`SELECT count(*)=1 FROM schema_migrations WHERE id='202612220001_event_membership_defaults'`)
	check(`SELECT count(*)=1 FROM goose_db_version WHERE version_id=202701050001 AND is_applied`)
	check(`SELECT count(*)=1 FROM schema_migrations WHERE id='202701050001_ai_agent_limits'`)
	check(aiAgentLimitsMigrationCheck)
	check(`SELECT count(*)=1 FROM goose_db_version WHERE version_id=202701060001 AND is_applied`)
	check(`SELECT count(*)=1 FROM schema_migrations WHERE id='202701060001_observation_format'`)
	check(migrationChecks["202701060001_observation_format"])
	check(aiChatRequestsMigrationCheck)
	check(migrationChecks["202701090001_ai_request_reservations"])
	check(`SELECT count(*)=1 FROM goose_db_version WHERE version_id=202701090001 AND is_applied`)
	exec(`ALTER TABLE ai_chat_requests ALTER COLUMN reserved SET DEFAULT true`)
	check("SELECT NOT (" + migrationChecks["202701090001_ai_request_reservations"] + ")")
	exec(`ALTER TABLE ai_chat_requests ALTER COLUMN reserved SET DEFAULT false`)
	check(aiAgentCatalogMigrationCheck)
	check(aiSuggestionsMigrationCheck)
	check(eventSessionsCheck)
	check(`SELECT count(*)=3 FROM goose_db_version WHERE version_id IN (202701080001,202701080003,202701080004) AND is_applied`)
	check(`SELECT NOT EXISTS(SELECT FROM events WHERE session_dates IS NOT NULL)
 AND NOT EXISTS(SELECT FROM ai_agent_followups) AND NOT EXISTS(SELECT FROM ai_agent_suggestions)
 AND NOT EXISTS(SELECT FROM ai_bot_chat_controls WHERE suggesting_since IS NOT NULL)`)
	check(`SELECT count(*)=1 AND bool_and(NOT paused AND suggesting_since IS NULL
 AND resumed_at='2026-12-01T16:00:00Z' AND context_after IS NOT DISTINCT FROM resumed_at)
 FROM ai_bot_chat_controls WHERE peer_digest=decode(repeat('ac',32),'hex')`)
	exec(`DELETE FROM ai_bot_chat_controls WHERE peer_digest=decode(repeat('ac',32),'hex')`)
	check(preservedAgentData)
	check(`SELECT count(*)=2 FROM goose_db_version WHERE version_id IN (202701070001,202701070002) AND is_applied`)
	check(`SELECT count(*)=2 FROM schema_migrations WHERE id IN ('202701070001_ai_chat_requests','202701070002_ai_agent_catalog')`)
	check(`SELECT NOT EXISTS(SELECT FROM accounts WHERE ai_nueva_acropolis_enabled)`)
	check(`SELECT NOT EXISTS(SELECT FROM ai_chat_requests)`)
	check(`SELECT count(*)=2 FROM goose_db_version WHERE version_id IN (202612240001,202612240002) AND is_applied`)
	check(`SELECT count(*)=2 FROM schema_migrations WHERE id IN ('202612240001_whatsapp_transport_identity','202612240002_whatsapp_private_history_jobs')`)
	check(`SELECT count(*)=0 FROM messages WHERE wa_inbound_lid IS NOT NULL`)
	check(`SELECT count(*)=1 FROM goose_db_version WHERE version_id=202612270001 AND is_applied`)
	check(`SELECT count(*)=1 FROM pg_trigger WHERE tgrelid='chats'::regclass
        AND tgname='cloud_guard_phone_insert' AND tgenabled='O' AND NOT tgisinternal`)
	checkContactHistoryUpgrade(check, exec)
	check(`SELECT count(*)=9 AND bool_and(NOT formatted) FROM interactions`)
	check(`SELECT count(DISTINCT account_id)=2 AND bool_and(NOT formatted AND notes='*literal* _test_')
		FROM program_session_observations`)
	// A previous binary can still insert literal notes. Opting in to
	// formatting affects only the explicit record in its own account.
	exec(`INSERT INTO interactions(account_id,type,notes)
		SELECT account_id,'note','*literal*' FROM program_session_observations;
		INSERT INTO program_session_observations(account_id,session_id,notes)
		SELECT account_id,session_id,'*literal*' FROM program_session_observations`)
	for _, table := range []string{"interactions", "program_session_observations"} {
		check("SELECT count(*)=2 AND bool_and(NOT formatted) FROM " + table + " WHERE notes='*literal*'")
		exec("UPDATE " + table + " SET formatted=true WHERE notes='*literal*' AND account_id='00000000-0000-4000-8000-000000000068'")
		exec("ALTER TABLE " + table + " ALTER COLUMN formatted SET DEFAULT true")
		if _, err := MigrationStatus(ctx, db); err == nil {
			t.Fatalf("unexpected format default accepted on %s", table)
		}
		exec("ALTER TABLE " + table + " ALTER COLUMN formatted SET DEFAULT false, ALTER COLUMN formatted DROP NOT NULL")
		if _, err := MigrationStatus(ctx, db); err == nil {
			t.Fatalf("nullable format accepted on %s", table)
		}
		exec("ALTER TABLE " + table + " ALTER COLUMN formatted SET NOT NULL")
	}
	// The combined WhatsApp and Contacts grant from the previous version
	// remains unchanged. Remove only this synthetic row before legacy checks.
	check(`SELECT count(*)=1 FROM mcp_clients c JOIN mcp_sessions s ON s.client_id=c.id
        WHERE NOT c.contacts_only AND c.contact_tools=ARRAY['search_contacts']
          AND c.contact_revision=7 AND s.scope='mcp:read' AND s.contact_revision=7`)
	exec(`DELETE FROM mcp_sessions WHERE contact_revision=7;
        DELETE FROM mcp_clients WHERE contact_revision=7`)
	check(`SELECT bool_and(contact_tools='{}'::text[] AND contact_revision=1) FROM mcp_clients`)
	check(`SELECT bool_and(contact_revision IS NULL) FROM mcp_sessions`)
	check(`SELECT bool_and(contact_revision IS NULL) FROM mcp_oauth_codes`)
	exec(`ALTER TABLE mcp_sessions ALTER COLUMN contact_revision SET DEFAULT 1`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("old sessions could inherit contact permissions")
	}
	exec(`ALTER TABLE mcp_sessions ALTER COLUMN contact_revision DROP DEFAULT`)
	exec(`INSERT INTO contacts(account_id,name,whatsapp_username) SELECT id,'Control','ejemplo.1' FROM accounts LIMIT 2`)
	check(`SELECT count(distinct account_id)=2 FROM contacts WHERE lower(whatsapp_username)='ejemplo.1'`)
	exec(`INSERT INTO contact_review_names(account_id,contact_id,label) SELECT account_id,id,'Perfil anterior' FROM contacts WHERE whatsapp_username='ejemplo.1'`)
	check(`SELECT count(distinct account_id)=2 FROM contact_review_names`)
	check(`SELECT NOT EXISTS (SELECT FROM contact_review_operations) AND NOT EXISTS (SELECT FROM contact_review_decisions)`)
	check(`SELECT NOT EXISTS(SELECT FROM whatsapp_transport_pairs) AND NOT EXISTS(SELECT FROM whatsapp_private_history_jobs)`)
	// The previous server's startup insert must preserve all existing choices.
	exec(`INSERT INTO event_membership_policy_state (account_id) SELECT id FROM accounts ON CONFLICT DO NOTHING`)
	check(`SELECT count(*)=5
		AND count(*) FILTER (WHERE mode='strict' AND enabled_at IS NOT NULL AND audited_at IS NULL)=2
		AND count(*) FILTER (WHERE account_id='00000000-0000-4000-8000-000000000068'
			AND mode='audit_only' AND audited_at='2026-01-01 UTC' AND enabled_at IS NULL)=1
		AND count(*) FILTER (WHERE account_id='00000000-0000-4000-8000-000000000069'
			AND mode='strict' AND audited_at='2026-02-01 UTC' AND enabled_at='2026-02-02 UTC')=1
		AND count(*) FILTER (WHERE account_id='00000000-0000-4000-8000-000000000070'
			AND mode='audit_only' AND audited_at IS NULL AND enabled_at IS NULL)=1
		FROM event_membership_policy_state`)
	exec(`ALTER TABLE accounts DISABLE TRIGGER init_event_membership_policy`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("disabled account event policy trigger accepted")
	}
	exec(`ALTER TABLE accounts ENABLE TRIGGER init_event_membership_policy;
		ALTER TABLE event_membership_policy_state ALTER COLUMN mode SET DEFAULT 'audit_only'`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("unexpected event membership default accepted")
	}
	exec(`ALTER TABLE event_membership_policy_state ALTER COLUMN mode SET DEFAULT 'strict'`)
	check(`SELECT count(*)=1 AND bool_and(seen_product_release=0) FROM users WHERE is_admin`)
	exec(`UPDATE users SET seen_product_release=70 WHERE is_admin;
		INSERT INTO users(is_admin) VALUES(false);
		ALTER TABLE users ALTER COLUMN seen_product_release SET DEFAULT 99`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("unexpected product release default accepted")
	}
	exec(`ALTER TABLE users ALTER COLUMN seen_product_release SET DEFAULT 0`)
	if err := MigratePending(ctx, db, "qa-repeat"); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"interactions", "program_session_observations"} {
		check("SELECT count(*)=2 AND bool_and(formatted=(account_id='00000000-0000-4000-8000-000000000068')) FROM " + table + " WHERE notes='*literal*'")
	}
	check(`SELECT count(*)=2 AND bool_and(seen_product_release=CASE WHEN is_admin THEN 70 ELSE 0 END) FROM users`)
	exec(`ALTER TABLE team_presence_days ALTER COLUMN active DROP NOT NULL`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("nullable team presence mask accepted")
	}
	exec(`ALTER TABLE team_presence_days ALTER COLUMN active SET NOT NULL`)
	check(`SELECT count(DISTINCT account_id)=2 FROM messages WHERE clarin_chat_key(body)='simunoz'`)
	check(`SELECT count(DISTINCT account_id)=2 AND bool_and(album_id IS NULL AND album_index IS NULL) FROM messages`)
	exec(`ALTER TABLE messages ALTER COLUMN album_id SET DEFAULT 'unexpected'`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("implicit album association accepted")
	}
	exec(`ALTER TABLE messages ALTER COLUMN album_id DROP DEFAULT`)
	exec(`ALTER INDEX idx_chat_search_messages RENAME TO missing_chat_search_messages`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("missing message search index accepted")
	}
	exec(`ALTER INDEX missing_chat_search_messages RENAME TO idx_chat_search_messages`)
	check(`SELECT count(*)=1 FROM goose_db_version WHERE version_id=202612170004 AND is_applied`)
	check(`SELECT count(*)=1 FROM schema_migrations WHERE id='202612200001_trusted_activity'`)
	check(`SELECT count(*)=1 FROM goose_db_version WHERE version_id=202612200001 AND is_applied`)
	check(`SELECT count(*) FILTER (WHERE trusted_session_idle_timeout_minutes=10080 AND p.account_id IS NULL)>=2
		AND count(*) FILTER (WHERE p.extended_idle_minutes=10080)=3
		AND bool_and(CASE id
			WHEN '00000000-0000-4000-8000-000000000068' THEN trusted_session_idle_timeout_minutes=0
			WHEN '00000000-0000-4000-8000-000000000069' THEN trusted_session_idle_timeout_minutes=120
			WHEN '00000000-0000-4000-8000-000000000070' THEN trusted_session_idle_timeout_minutes=10080 AND p.extended_idle_minutes=10080
			ELSE trusted_session_idle_timeout_minutes=10080 END)
		FROM accounts a LEFT JOIN account_trusted_session_policies p ON p.account_id=a.id`)
	exec(`ALTER TABLE account_trusted_session_policies ALTER COLUMN extended_idle_minutes SET DEFAULT 10080`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("unexpected trusted extension default accepted")
	}
	exec(`ALTER TABLE account_trusted_session_policies ALTER COLUMN extended_idle_minutes SET DEFAULT 43200`)
	for _, invalid := range []int{10079, 43201} {
		if _, err := db.Exec(ctx, `UPDATE account_trusted_session_policies SET extended_idle_minutes=$1`, invalid); err == nil {
			t.Fatal("out-of-range trusted extension accepted")
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO account_trusted_session_policies (account_id) VALUES (gen_random_uuid())`); err == nil {
		t.Fatal("extension accepted without an account")
	}
	exec(`INSERT INTO accounts(id) VALUES ('00000000-0000-4000-8000-000000000067')`)
	check(`SELECT mode='strict' AND enabled_at IS NOT NULL AND audited_at IS NULL AND enabled_by IS NULL
		FROM event_membership_policy_state WHERE account_id='00000000-0000-4000-8000-000000000067'`)
	check(`SELECT trusted_session_idle_timeout_minutes=10080 AND p.account_id IS NULL
		 FROM accounts a LEFT JOIN account_trusted_session_policies p ON p.account_id=a.id
		 WHERE id='00000000-0000-4000-8000-000000000067'`)
	exec(`INSERT INTO account_trusted_session_policies (account_id) VALUES ('00000000-0000-4000-8000-000000000067')`)
	check(`SELECT extended_idle_minutes=43200 FROM account_trusted_session_policies WHERE account_id='00000000-0000-4000-8000-000000000067'`)
	exec(`UPDATE accounts SET trusted_session_idle_timeout_minutes=0 WHERE id='00000000-0000-4000-8000-000000000067'`)
	check(`SELECT count(*) FILTER (WHERE trusted_session_idle_timeout_minutes=0)=2
		AND count(*) FILTER (WHERE trusted_session_idle_timeout_minutes=10080)>=2 FROM accounts`)
	if _, err := db.Exec(ctx, `UPDATE accounts SET trusted_session_idle_timeout_minutes=10081`); err == nil {
		t.Fatal("trusted timeout accepted more than seven days")
	}
	exec(`ALTER TABLE accounts ALTER COLUMN trusted_session_idle_timeout_minutes SET DEFAULT 0`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("unexpected trusted-device default accepted")
	}
	exec(`ALTER TABLE accounts ALTER COLUMN trusted_session_idle_timeout_minutes SET DEFAULT 10080`)
	check(preservedAgentData)
	exec(`DELETE FROM accounts WHERE id IN ('00000000-0000-4000-8000-000000000067', '00000000-0000-4000-8000-000000000068',
		'00000000-0000-4000-8000-000000000069', '00000000-0000-4000-8000-000000000070')`)
	check(`SELECT NOT EXISTS(SELECT FROM ai_bot_chat_controls)
		AND NOT EXISTS(SELECT FROM ai_bot_publications) AND NOT EXISTS(SELECT FROM ai_bots)`)
	check(`SELECT NOT EXISTS (SELECT FROM account_trusted_session_policies)`)
	check(`SELECT count(*)=2 AND bool_and(mode='strict') FROM event_membership_policy_state`)
	check(`SELECT reconnect_binding IS NULL FROM mcp_event_code_grants`)
	exec(`ALTER TABLE mcp_event_code_grants ALTER COLUMN reconnect_binding SET DEFAULT ''::bytea`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("implicit subscription binding accepted")
	}
	exec(`ALTER TABLE mcp_event_code_grants ALTER COLUMN reconnect_binding DROP DEFAULT`)
	check(`SELECT count(DISTINCT account_id)=2 AND bool_and(task_status IS NULL AND task_updated_at IS NULL AND task_read_at IS NULL)
        FROM mcp_event_outbox`)
	exec(`DROP INDEX mcp_dot_activity;
        CREATE INDEX mcp_dot_activity ON mcp_event_outbox(task_read_at) WHERE task_updated_at IS NOT NULL`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("wrong task activity index accepted")
	}
	exec(`DROP INDEX mcp_dot_activity;
        CREATE INDEX mcp_dot_activity ON mcp_event_outbox(task_updated_at) WHERE task_updated_at IS NOT NULL`)
	check(`SELECT count(DISTINCT account_id)=2 AND bool_and(email IS NULL AND name='Equipo') FROM mcp_notice_members`)
	check(`SELECT NOT include_member_services FROM mcp_event_code_grants`)
	check(`SELECT NOT include_member_services FROM mcp_event_session_grants`)
	exec(`ALTER TABLE mcp_event_session_grants ALTER COLUMN include_member_services SET DEFAULT true`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("sender profile disclosure by default accepted")
	}
	exec(`ALTER TABLE mcp_event_session_grants ALTER COLUMN include_member_services SET DEFAULT false`)
	check(`SELECT count(DISTINCT account_id)=2 AND bool_and(owner_recipient_id IS NULL) FROM mcp_direct_sends`)
	// A rollback image starts with the previous catalog and still verifies
	// its own triggers. Its read-only startup accepts only a newer suffix.
	checkPreviousStartup := func(t *testing.T, firstUnknown int64) {
		var prior []MigrationInfo
		for _, m := range before {
			if m.version < firstUnknown {
				prior = append(prior, m)
			}
		}
		conn := stdlib.OpenDBFromPool(db)
		defer conn.Close()
		tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if err = readHistory(ctx, tx, prior, true); err != nil {
			t.Fatal(err)
		}
		if prior[len(prior)-1].Status != "applied" {
			t.Fatal("previous release saw pending migrations")
		}
		if err = verifyInstalled(ctx, tx, prior); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("previous release startup", func(t *testing.T) { checkPreviousStartup(t, 202612170004) })
	t.Run("previous contacts release startup", func(t *testing.T) { checkPreviousStartup(t, 202612310001) })
	t.Run("previous agents release startup", func(t *testing.T) { checkPreviousStartup(t, 202701050001) })
	t.Run("previous limits release startup", func(t *testing.T) { checkPreviousStartup(t, 202701060001) })
	t.Run("previous observation release startup", func(t *testing.T) { checkPreviousStartup(t, 202701070001) })
	t.Run("previous catalog release startup", func(t *testing.T) { checkPreviousStartup(t, 202701080001) })
	exec(`ALTER INDEX ai_follow_due RENAME TO missing_follow`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("missing follow-up queue index accepted")
	}
	exec(`ALTER INDEX missing_follow RENAME TO ai_follow_due`)
	exec(`ALTER INDEX ai_chat_requests_pending RENAME TO missing_queue`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("absent pending request index accepted")
	}
	exec(`ALTER INDEX missing_queue RENAME TO ai_chat_requests_pending;
		ALTER TABLE accounts ALTER COLUMN ai_nueva_acropolis_enabled SET DEFAULT true`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("automatic access to the agent catalogue accepted")
	}
	exec(`ALTER TABLE accounts ALTER COLUMN ai_nueva_acropolis_enabled SET DEFAULT false`)
	exec(`ALTER TABLE mcp_direct_sends DISABLE TRIGGER mcp_require_owner_delivery`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("disabled owner delivery guard accepted")
	}
	exec(`ALTER TABLE mcp_direct_sends ENABLE TRIGGER mcp_require_owner_delivery;
        CREATE OR REPLACE TRIGGER mcp_require_event_reply BEFORE INSERT ON mcp_direct_sends
            FOR EACH ROW WHEN (NEW.notice_id IS NULL) EXECUTE FUNCTION mcp_require_event_reply()`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("wrong partition of event and owner guards accepted")
	}
	exec(`CREATE OR REPLACE TRIGGER mcp_require_event_reply BEFORE INSERT ON mcp_direct_sends
        FOR EACH ROW WHEN (NEW.notice_id IS NULL AND NEW.owner_recipient_id IS NULL)
        EXECUTE FUNCTION mcp_require_event_reply()`)
	check(`SELECT NOT include_sender_identity AND NOT event_replies_only FROM mcp_event_code_grants`)
	check(`SELECT NOT include_sender_identity FROM mcp_event_session_grants`)
	check(`SELECT count(DISTINCT account_id)=2 AND bool_and(events_enabled AND NOT events_group_mentions
        AND events_authorized_phones=ARRAY[events_authorized_phone] AND events_revision=12) FROM mcp_clients`)
	check(`SELECT count(*)=2 AND bool_and(NOT notice_team AND NOT notice_proactive AND NOT notice_delegated
        AND notice_revision=1) FROM mcp_clients`)
	check(`SELECT NOT EXISTS(SELECT FROM mcp_notice_grants)`)
	exec(`UPDATE mcp_clients SET notice_team=true,events_replies_only=true,send_only=true`)
	check(`SELECT bool_and(notice_revision=2) FROM mcp_clients`)
	if _, err := MigrationStatus(ctx, db); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE mcp_clients SET notice_team=false,events_replies_only=false,send_only=false`)
	exec(`ALTER TABLE mcp_direct_sends DISABLE TRIGGER mcp_require_notice`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("missing notice guard")
	}
	exec(`ALTER TABLE mcp_direct_sends ENABLE TRIGGER mcp_require_notice`)
	// An older binary may still change a single recipient without knowing the list field.
	exec(`UPDATE mcp_clients SET events_authorized_phone='+12025550103'`)
	check(`SELECT bool_and(events_authorized_phones=ARRAY['+12025550103'] AND events_phone_list IS NULL AND NOT events_replies_only) FROM mcp_clients`)
	exec(`INSERT INTO mcp_clients(account_id) SELECT id FROM accounts`)
	check(`SELECT count(*)=2 AND bool_and(events_authorized_phones='{}'::text[] AND NOT events_group_mentions)
        FROM mcp_clients WHERE NOT events_enabled`)
	checkMCPContactProfileUpgrade(t, ctx, db, exec, check)
	exec(`INSERT INTO api_keys(account_id,key_hash) SELECT id, 'synthetic' FROM accounts`)
	check(`SELECT count(DISTINCT account_id)=2 AND bool_and(name='' AND key_prefix='' AND permissions='read'
		AND is_active AND last_used_at IS NULL AND created_at IS NOT NULL AND updated_at IS NOT NULL) FROM api_keys`)
	if err := MigratePending(ctx, db, "qa-second"); err != nil {
		t.Fatal(err)
	}
	after, err := MigrationStatus(ctx, db)
	if err != nil || after[0].Status != "applied" || after[0].Revision != "qa-first" || after[0].AppliedAt == nil {
		t.Fatalf("applied metadata or first revision lost: %v", err)
	}
	check(`SELECT count(*)=2 FROM api_keys`)
	exec(`ALTER TABLE mcp_event_code_grants DISABLE TRIGGER mcp_require_event_profile`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("disabled event profile guard accepted")
	}
	exec(`ALTER TABLE mcp_event_code_grants ENABLE TRIGGER mcp_require_event_profile`)
	exec(`ALTER TABLE mcp_event_session_grants ALTER COLUMN include_sender_identity SET DEFAULT true`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("sender identity disclosure by default accepted")
	}
	exec(`ALTER TABLE mcp_event_session_grants ALTER COLUMN include_sender_identity SET DEFAULT false`)
	exec(`ALTER TABLE api_keys ALTER COLUMN permissions SET DEFAULT 'invalid'`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("default drift accepted")
	}
	exec(`ALTER TABLE api_keys ALTER COLUMN permissions SET DEFAULT 'read';
		UPDATE schema_migrations SET checksum=repeat('0',64) WHERE id='202612130001_api_keys'`)
	if err := MigratePending(ctx, db, "qa"); err == nil {
		t.Fatal("checksum drift accepted")
	}
	exec(`UPDATE schema_migrations SET checksum=$1 WHERE id=$2`, after[0].Checksum, after[0].ID)
	exec(`DELETE FROM goose_db_version WHERE version_id=202612130001`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("missing Goose record accepted")
	}
}
