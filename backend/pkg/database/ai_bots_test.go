package database

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestVersionedAIBotsUpgrade(t *testing.T) {
	raw := os.Getenv("CLARIN_MIGRATION_TEST_DATABASE_URL")
	if raw == "" {
		raw = os.Getenv("CLARIN_BOTS_TEST_DATABASE_URL")
	}
	if raw == "" {
		t.Skip("isolated PostgreSQL required")
	}
	cfg, err := pgx.ParseConfig(raw)
	if err != nil || (cfg.Database != "clarin_bots_test" && cfg.Database != "clarin_migration_test") ||
		(cfg.Host != "127.0.0.1" && cfg.Host != "localhost") {
		t.Fatal("local disposable database required")
	}
	ctx := context.Background()
	db, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal("isolated database unavailable")
	}
	defer db.Close(ctx)
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	exec := func(sql string) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	valid := func(sql string, expected bool) {
		t.Helper()
		var ok bool
		if err := tx.QueryRow(ctx, sql).Scan(&ok); err != nil || ok != expected {
			t.Fatalf("unexpected contract %t (%v)", ok, err)
		}
	}
	schema := "ai_upgrade_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	exec("CREATE SCHEMA " + schema + "; SET LOCAL search_path=" + schema)
	exec(`CREATE TABLE accounts(id uuid PRIMARY KEY DEFAULT gen_random_uuid());
        INSERT INTO accounts SELECT gen_random_uuid() FROM generate_series(1,2);
        CREATE TABLE devices(account_id uuid,id uuid,UNIQUE(account_id,id));
        CREATE TABLE users(id uuid PRIMARY KEY,is_active boolean);
        CREATE TABLE user_accounts(id uuid PRIMARY KEY,account_id uuid,user_id uuid,role text);
        CREATE TABLE chat_send_operations(account_id uuid,provider_chat_id uuid,updated_at timestamptz,state text);
        INSERT INTO devices SELECT id,gen_random_uuid() FROM accounts;
        CREATE TABLE bot_flows(account_id uuid,graph jsonb);
        INSERT INTO bot_flows SELECT id,'{"nodes":[1]}'::jsonb FROM accounts;`)
	sql, err := migrationFiles.ReadFile("migrations/202701010002_ai_bots.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(sql))
	valid(aiBotsMigrationCheck, true)
	exec(`INSERT INTO ai_bot_runs(account_id,bot_id,actor_id,requested_at,state)
	SELECT id, gen_random_uuid(), gen_random_uuid(), now(), 'tested' FROM accounts`)
	handoff, err := migrationFiles.ReadFile("migrations/202701020001_ai_handoff.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(handoff))
	valid(aiHandoffMigrationCheck, true)
	valid(aiBotsMigrationCheck, true)
	valid(`SELECT count(*)=2 FROM ai_bot_runs WHERE handoff_reason='' AND handoff_action='' AND confirmation_expires_at IS NULL`, true)
	exec("SAVEPOINT before_handoff_drift; ALTER TABLE ai_bot_runs ALTER handoff_reason SET DEFAULT 'policy'")
	valid(aiHandoffMigrationCheck, false)
	exec("ROLLBACK TO before_handoff_drift; ALTER TABLE ai_bot_runs DROP CONSTRAINT ai_handoff_action")
	valid(aiHandoffMigrationCheck, false)
	exec("ROLLBACK TO before_handoff_drift")
	exec(`INSERT INTO accounts DEFAULT VALUES;`)
	valid(`SELECT (SELECT count(*)=2 FROM bot_flows WHERE graph='{"nodes":[1]}') AND (SELECT count(*)=3 FROM accounts)
        AND NOT EXISTS(SELECT FROM ai_bot_credentials) AND NOT EXISTS(SELECT FROM ai_bot_publications)`, true)
	exec(`INSERT INTO ai_bots(account_id,profile,updated_by) SELECT id,'{}',gen_random_uuid() FROM accounts; SAVEPOINT unrelated`)
	memory, err := migrationFiles.ReadFile("migrations/202701020002_ai_agent_memory.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(memory))
	valid(aiAgentMemoryMigrationCheck, true)
	valid(aiHandoffMigrationCheck, true)
	valid(aiBotsMigrationCheck, true)
	valid(`SELECT count(*)=2 AND NOT EXISTS(SELECT FROM ai_agent_memory) FROM ai_bot_runs WHERE knowledge_version=''`, true)
	exec("SAVEPOINT before_memory_drift; ALTER TABLE ai_bot_runs ALTER knowledge_version DROP DEFAULT")
	valid(aiAgentMemoryMigrationCheck, false)
	exec("ROLLBACK TO before_memory_drift; ALTER TABLE ai_agent_memory DROP CONSTRAINT ai_agent_memory_retention")
	valid(aiAgentMemoryMigrationCheck, false)
	exec("ROLLBACK TO before_memory_drift; ALTER TABLE ai_agent_memory DROP CONSTRAINT ai_agent_memory_language_check, ADD CONSTRAINT ai_agent_memory_language_check CHECK (language IS NOT NULL)")
	valid(aiAgentMemoryMigrationCheck, false)
	exec("ROLLBACK TO before_memory_drift; DROP INDEX ai_agent_memory_expiry; CREATE INDEX ai_agent_memory_expiry ON ai_agent_memory(version)")
	valid(aiAgentMemoryMigrationCheck, false)
	exec("ROLLBACK TO before_memory_drift")
	if _, err = tx.Exec(ctx, `INSERT INTO ai_agent_memory(account_id,bot_id,scope_digest,source,tone,updated_at,expires_at)
         SELECT a.id,b.id,sha256('test'::bytea),'team','formal',now(),now()+interval '1 day'
         FROM accounts a JOIN ai_bots b ON a.id<>b.account_id LIMIT 1`); err == nil {
		t.Fatal("foreign agent accepted")
	}
	exec("ROLLBACK TO before_memory_drift")
	if _, err = tx.Exec(ctx, `INSERT INTO ai_agent_memory(account_id,bot_id,scope_digest,source,tone,updated_at,expires_at)
         SELECT account_id,id,sha256('test'::bytea),'team','unexpected',now(),now()+interval '1 day'
         FROM ai_bots LIMIT 1`); err == nil {
		t.Fatal("arbitrary memory accepted")
	}
	exec("ROLLBACK TO before_memory_drift")
	exclusions, err := migrationFiles.ReadFile("migrations/202701030001_ai_agent_exclusions.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(exclusions))
	valid(aiAgentExclusionsMigrationCheck, true)
	valid(aiAgentMemoryMigrationCheck, true)
	valid(aiBotsMigrationCheck, true)
	valid(`SELECT NOT EXISTS(SELECT FROM ai_agent_exclusions) AND NOT EXISTS(SELECT FROM ai_bots WHERE exclusion_version IS NOT NULL)`, true)
	exec("SAVEPOINT before_exclusions_drift; ALTER TABLE ai_agent_exclusions DROP CONSTRAINT ai_agent_exclusions_phone_check")
	valid(aiAgentExclusionsMigrationCheck, false)
	exec("ROLLBACK TO before_exclusions_drift; DROP INDEX ai_agent_exclusion_expiry; CREATE INDEX ai_agent_exclusion_expiry ON ai_agent_exclusions(changed_at)")
	valid(aiAgentExclusionsMigrationCheck, false)
	exec("ROLLBACK TO before_exclusions_drift")
	if _, err = tx.Exec(ctx, `INSERT INTO ai_agent_exclusions(account_id,bot_id,phone,blocked)
        SELECT a.id,b.id,'51900000001',true FROM accounts a JOIN ai_bots b ON b.account_id<>a.id LIMIT 1`); err == nil {
		t.Fatal("foreign exclusion accepted")
	}
	exec("ROLLBACK TO before_exclusions_drift")
	images, err := migrationFiles.ReadFile("migrations/202701030002_ai_agent_images.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(`CREATE TABLE media_assets(account_id uuid,id uuid,UNIQUE(account_id,id));
   INSERT INTO media_assets SELECT id,gen_random_uuid() FROM accounts;
   CREATE FUNCTION clarin_storage_inventory_source_change() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RETURN NULL; END$$;`)
	exec(string(images))
	fallback, err := migrationFiles.ReadFile("migrations/202701030003_ai_agent_reply_fallback.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(fallback))
	valid(aiAgentReplyFallbackMigrationCheck, true)
	exec("SAVEPOINT before_fallback_drift; ALTER TABLE ai_bot_runs DROP CONSTRAINT ai_run_reply_fallback")
	valid(aiAgentReplyFallbackMigrationCheck, false)
	exec("ROLLBACK TO before_fallback_drift")
	valid(aiAgentImagesMigrationCheck, true)
	checkAIQualityUpgrade(t, tx, exec, valid)
	exec("SAVEPOINT before_image_drift; DROP TRIGGER clarin_storage_inventory_change ON ai_agent_images")
	valid(aiAgentImagesMigrationCheck, false)
	exec("ROLLBACK TO before_image_drift; ALTER TABLE ai_agent_images DROP CONSTRAINT ai_image_lifecycle")
	valid(aiAgentImagesMigrationCheck, false)
	exec("ROLLBACK TO before_image_drift; DROP INDEX ai_image_cleanup")
	valid(aiAgentImagesMigrationCheck, false)
	exec("ROLLBACK TO before_image_drift")
	if _, err = tx.Exec(ctx, `INSERT INTO ai_agent_images(id,account_id,user_id,media_asset_id,filename,extension,digest,thumbnail)
   SELECT gen_random_uuid(),a.id,gen_random_uuid(),ma.id,'demo.png','.png',sha256('fixture'::bytea),sha256('thumb'::bytea)
   FROM accounts a JOIN media_assets ma ON ma.account_id<>a.id LIMIT 1`); err == nil {
		t.Fatal("foreign library asset accepted")
	}
	exec("ROLLBACK TO before_image_drift")
	if _, err = tx.Exec(ctx, `INSERT INTO ai_bot_publications(account_id,bot_id,profile,revision,key_revision,device_id,provider,
        line_phone,line_binding,pilot_phones,daily_limit,activated_by,line_generation,model)
        SELECT b.account_id,b.id,'{}',1,1,d.id,'whatsapp_web','51900000001','fixture',ARRAY['51900000002'],10,gen_random_uuid(),'fixture','model'
          FROM ai_bots b JOIN devices d ON d.account_id<>b.account_id LIMIT 1`); err == nil {
		t.Fatal("foreign device accepted")
	}
	exec(`ROLLBACK TO unrelated; ALTER TABLE ai_bot_publications ALTER active SET DEFAULT true;`)
	valid(aiBotsMigrationCheck, false)
	exec(`ROLLBACK TO unrelated; DROP TRIGGER ai_bot_disable_operator ON users`)
	valid(aiBotsMigrationCheck, false)
	exec(`ROLLBACK TO unrelated; DROP INDEX ai_bot_active_line; CREATE INDEX ai_bot_active_line ON ai_bot_publications(account_id,line_phone)`)
	valid(aiBotsMigrationCheck, false)
}
