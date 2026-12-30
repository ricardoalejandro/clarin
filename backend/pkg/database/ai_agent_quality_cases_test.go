package database

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

// Exercise the additive upgrade with the same existing bots and accounts used
// by TestVersionedAIBotsUpgrade. The pre-upgrade profile remains authoritative.
func checkAIQualityUpgrade(t *testing.T, tx pgx.Tx, exec func(string), valid func(string, bool)) {
	t.Helper()
	sql, err := migrationFiles.ReadFile("migrations/202701040001_ai_agent_quality_cases.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec("SAVEPOINT before_quality")
	exec(string(sql))
	valid(aiAgentQualityCasesMigrationCheck, true)
	valid(aiBotsMigrationCheck, true)
	valid(`SELECT NOT EXISTS(SELECT FROM ai_agent_quality_cases) AND
	    (SELECT count(*)=3 FROM ai_bots WHERE profile='{}' AND revision=1)`, true)
	exec(`INSERT INTO ai_agent_quality_cases(account_id,bot_id,question,expected)
	    SELECT account_id,id,'Pregunta de prueba','answer' FROM ai_bots`)
	valid("SELECT count(*)=3 FROM ai_agent_quality_cases", true)
	checkAIAgentLimitsUpgrade(t, tx, exec, valid)
	exec("SAVEPOINT quality")
	for _, drift := range []string{
		"ALTER TABLE ai_agent_quality_cases ALTER id DROP DEFAULT",
		"ALTER TABLE ai_agent_quality_cases ALTER expected DROP NOT NULL",
		"ALTER TABLE ai_agent_quality_cases DROP CONSTRAINT ai_quality_expected",
		"ALTER TABLE ai_agent_quality_cases DROP CONSTRAINT ai_quality_question",
		"ALTER TABLE ai_agent_quality_cases DROP CONSTRAINT ai_agent_quality_cases_account_id_bot_id_fkey",
		"DROP INDEX ai_quality_question_once; CREATE UNIQUE INDEX ai_quality_question_once ON ai_agent_quality_cases(account_id,bot_id,question)",
	} {
		exec(drift)
		valid(aiAgentQualityCasesMigrationCheck, false)
		exec("ROLLBACK TO quality")
	}
	for _, rejected := range []string{
		"SELECT a.id,b.id,'Cross account','answer' FROM accounts a JOIN ai_bots b ON a.id<>b.account_id LIMIT 1",
		"SELECT account_id,id,'PREGUNTA   de prueba','offer' FROM ai_bots",
		"SELECT account_id,id,'','answer' FROM ai_bots",
		"SELECT account_id,id,repeat('x',601),'answer' FROM ai_bots",
		"SELECT account_id,id,'Prueba','accepted' FROM ai_bots",
	} {
		if _, err = tx.Exec(t.Context(), "INSERT INTO ai_agent_quality_cases(account_id,bot_id,question,expected) "+rejected); err == nil {
			t.Fatal("invalid case accepted")
		}
		exec("ROLLBACK TO quality")
	}
	exec("DELETE FROM ai_bots WHERE account_id=(SELECT account_id FROM ai_agent_quality_cases LIMIT 1)")
	valid("SELECT count(*)=2 FROM ai_agent_quality_cases", true)
	exec("ROLLBACK TO before_quality")
	valid("SELECT to_regclass('ai_agent_quality_cases') IS NULL AND (SELECT count(*)=3 FROM ai_bots)", true)
}
