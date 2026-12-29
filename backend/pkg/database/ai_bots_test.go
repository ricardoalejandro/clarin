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
	exec(`INSERT INTO accounts DEFAULT VALUES;`)
	valid(`SELECT (SELECT count(*)=2 FROM bot_flows WHERE graph='{"nodes":[1]}') AND (SELECT count(*)=3 FROM accounts)
        AND NOT EXISTS(SELECT FROM ai_bot_credentials) AND NOT EXISTS(SELECT FROM ai_bot_publications)`, true)
	exec(`INSERT INTO ai_bots(account_id,profile,updated_by) SELECT id,'{}',gen_random_uuid() FROM accounts; SAVEPOINT unrelated`)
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
