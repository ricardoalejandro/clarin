package database

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Exercise the last installed schema, including two accounts with active
// pilot publications and a third account that has never configured a key.
func checkAIAgentLimitsUpgrade(t *testing.T, tx pgx.Tx, exec func(string), valid func(string, bool)) {
	t.Helper()
	sql, err := migrationFiles.ReadFile("migrations/202701050001_ai_agent_limits.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(`SAVEPOINT before_limits;
	    INSERT INTO ai_bot_credentials(account_id,revision,ciphertext,updated_by)
	    SELECT account_id,3,repeat('x',64)::bytea,gen_random_uuid() FROM devices;
	    INSERT INTO ai_bot_publications(account_id,bot_id,profile,revision,key_revision,device_id,provider,
	        line_phone,line_binding,pilot_phones,daily_limit,active,activated_by,line_generation,model)
	    SELECT b.account_id,b.id,b.profile,1,3,d.id,'whatsapp_web','51900000001','fixture',
	        ARRAY['51900000002'],500,true,b.updated_by,'fixture','model'
	    FROM ai_bots b JOIN devices d USING (account_id);
	    CREATE TEMP TABLE prior_publications AS SELECT * FROM ai_bot_publications;
	    SAVEPOINT with_pilots`)
	// The second ALTER must fail closed on unexpected legacy definitions.
	exec("ALTER TABLE ai_bot_publications RENAME CONSTRAINT ai_bot_publications_daily_limit_check TO unexpected_limit")
	if _, err := tx.Exec(t.Context(), string(sql)); err == nil {
		t.Fatal("accepted an unexpected prior publication limit")
	}
	exec("ROLLBACK TO with_pilots")
	valid(`SELECT NOT EXISTS(SELECT FROM pg_attribute WHERE attrelid='ai_bot_credentials'::regclass
	    AND attname='limits_revision')`, true)
	exec(string(sql))
	valid(aiAgentLimitsMigrationCheck, true)
	valid(aiBotsMigrationCheck, true)
	valid(aiAgentQualityCasesMigrationCheck, true)
	valid(`SELECT count(*)=2 AND bool_and(to_jsonb(p)=to_jsonb(old))
	    FROM ai_bot_publications p JOIN prior_publications old USING(account_id,bot_id)`, true)
	valid(`SELECT count(*)=2 AND bool_and(revision=3 AND ciphertext=repeat('x',64)::bytea) FROM ai_bot_credentials`, true)
	valid(`SELECT count(*)=2 FROM ai_bot_runs WHERE state='tested'`, true)
	// Both the existing account without a credential and a future account
	// use the unchanged INSERT from the previous binary.
	exec(`INSERT INTO accounts DEFAULT VALUES;
	    INSERT INTO ai_bot_credentials(account_id,updated_by)
	    SELECT id,gen_random_uuid() FROM accounts ON CONFLICT DO NOTHING`)
	valid(`SELECT count(*)=4 AND bool_and(limits_revision=0 AND account_daily_limit=1000 AND private_daily_limit=1000
	    AND account_minute_limit=20 AND private_minute_limit=5 AND chat_ten_minutes_limit=8) FROM ai_bot_credentials`, true)
	exec(`UPDATE ai_bot_credentials SET limits_revision=1,account_daily_limit=5000
	        WHERE account_id=(SELECT account_id FROM prior_publications LIMIT 1);
	    UPDATE ai_bot_publications SET daily_limit=5000 WHERE account_id IN (
	        SELECT account_id FROM ai_bot_credentials WHERE limits_revision=1)`)
	valid(`SELECT count(*)=2 AND count(*) FILTER(WHERE daily_limit=5000 AND account_daily_limit=5000)=1
	    AND count(*) FILTER(WHERE daily_limit=500 AND account_daily_limit=1000)=1
	    FROM ai_bot_publications p JOIN ai_bot_credentials k USING (account_id)
	    WHERE p.active AND p.audience='pilot' AND p.key_revision=k.revision AND k.private_daily_limit=1000`, true)
	exec(`SAVEPOINT limits_ready;
	    UPDATE ai_bot_publications SET daily_limit=100000;
	    UPDATE ai_bot_credentials SET account_daily_limit=100000, private_daily_limit=100000,
	        account_minute_limit=1000, private_minute_limit=1000, chat_ten_minutes_limit=1000;
	    UPDATE ai_bot_publications SET daily_limit=1;
	    UPDATE ai_bot_credentials SET account_daily_limit=1, private_daily_limit=1,
	        account_minute_limit=1, private_minute_limit=1, chat_ten_minutes_limit=1;
	    ROLLBACK TO limits_ready`)
	for _, update := range []string{
		"ai_bot_publications SET daily_limit=0", "ai_bot_publications SET daily_limit=100001",
		"ai_bot_credentials SET limits_revision=-1", "ai_bot_credentials SET account_daily_limit=100001",
		"ai_bot_credentials SET private_daily_limit=0", "ai_bot_credentials SET private_daily_limit=account_daily_limit+1",
		"ai_bot_credentials SET account_minute_limit=1001", "ai_bot_credentials SET private_minute_limit=0",
		"ai_bot_credentials SET private_minute_limit=account_minute_limit+1",
		"ai_bot_credentials SET chat_ten_minutes_limit=0", "ai_bot_credentials SET chat_ten_minutes_limit=1001",
	} {
		_, err = tx.Exec(t.Context(), "UPDATE "+update)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "23514" {
			t.Fatalf("expected a limit check violation for %q, got %v", update, err)
		}
		exec("ROLLBACK TO limits_ready")
	}
	for _, drift := range []string{
		"ALTER TABLE ai_bot_credentials ALTER limits_revision DROP DEFAULT",
		"ALTER TABLE ai_bot_credentials ALTER private_daily_limit SET DEFAULT 500",
		"ALTER TABLE ai_bot_credentials ALTER chat_ten_minutes_limit DROP NOT NULL",
		"ALTER TABLE ai_bot_credentials DROP CONSTRAINT ai_limits_shared_minute",
		"ALTER TABLE ai_bot_credentials DROP CONSTRAINT ai_limits_account_daily, ADD CONSTRAINT ai_limits_account_daily CHECK (account_daily_limit > 0)",
		"ALTER TABLE ai_bot_publications DROP CONSTRAINT ai_limits_publication_daily",
		"ALTER TABLE ai_bot_publications ADD CONSTRAINT ai_bot_publications_daily_limit_check CHECK (daily_limit <= 500) NOT VALID",
	} {
		exec(drift)
		valid(aiAgentLimitsMigrationCheck, false)
		exec("ROLLBACK TO limits_ready")
	}
	exec("ROLLBACK TO before_limits")
	valid(aiAgentLimitsMigrationCheck, false)
	valid(aiAgentQualityCasesMigrationCheck, true)
}
