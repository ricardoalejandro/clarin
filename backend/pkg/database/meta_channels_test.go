package database

import (
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Upgrade a populated pre-feature schema, including a shared login with two
// accounts. No production credentials, provider traffic or permanent objects.
func TestVersionedMetaChannelsUpgrade(t *testing.T) {
	raw := os.Getenv("CLARIN_MIGRATION_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("isolated PostgreSQL required")
	}
	cfg, err := pgx.ParseConfig(raw)
	if err != nil || !strings.HasSuffix(cfg.Database, "_test") || (cfg.Host != "127.0.0.1" && cfg.Host != "localhost") || raw == os.Getenv("DATABASE_URL") {
		t.Fatal("local disposable database required")
	}
	ctx := t.Context()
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
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := tx.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	check := func(sql string, want bool) {
		t.Helper()
		var valid bool
		if err := tx.QueryRow(ctx, sql).Scan(&valid); err != nil || valid != want {
			t.Fatalf("migration contract expected %v got %v (%v)", want, valid, err)
		}
	}
	schema := "qa_channels_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	exec("CREATE SCHEMA " + schema + "; SET LOCAL search_path=" + schema)
	exec(`CREATE TABLE accounts(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),name text);
 CREATE TABLE devices(account_id uuid,id uuid,waba_id text DEFAULT '123',UNIQUE(account_id,id));
 CREATE TABLE chats(id uuid PRIMARY KEY DEFAULT gen_random_uuid(), account_id uuid,device_id uuid,channel_key text,jid text);
 CREATE TABLE messages(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),body text);
 CREATE TABLE user_accounts(user_id uuid,account_id uuid,UNIQUE(user_id,account_id));
 INSERT INTO accounts(name) VALUES('A'),('B');
 INSERT INTO devices SELECT id,gen_random_uuid() FROM accounts;
 INSERT INTO messages(body) VALUES('conservar');
 INSERT INTO user_accounts SELECT '10000000-0000-0000-0000-000000000001',id FROM accounts`)
	for _, file := range []string{"202701010001_cloud_coexistence", "202701010003_meta_studio"} {
		body, e := migrationFiles.ReadFile("migrations/" + file + ".sql")
		if e != nil {
			t.Fatal(e)
		}
		exec(string(body))
	}
	check(cloudCoexistenceCheck, true)
	check(metaStudioCheck, true)
	check(`SELECT count(*)=1 AND bool_and(body='conservar' AND cloud_media_id IS NULL AND cloud_mutation_at IS NULL) FROM messages`, true)
	check(`SELECT NOT EXISTS(SELECT FROM meta_studio_connections) AND NOT EXISTS(SELECT FROM cloud_coexistence)`, true)
	exec(`INSERT INTO cloud_coexistence(account_id,device_id) SELECT account_id,id FROM devices;
 INSERT INTO cloud_sync_requests(account_id,device_id,generation,kind) SELECT account_id,device_id,generation,'history' FROM cloud_coexistence;
 INSERT INTO cloud_sync_batches(account_id,device_id,generation,kind,fingerprint,payload) SELECT account_id,device_id,generation,'history','hash','encrypted' FROM cloud_coexistence;
 INSERT INTO cloud_peer_addresses(account_id,device_id,waba_id,bsuid,peer_jid) SELECT account_id,id,'123','PE.abc','cloud.opaque@bsuid' FROM devices;
 INSERT INTO cloud_retired_phones(account_id,device_id,waba_id,peer_jid,retired_at)
 SELECT account_id,id,'123','16505550197@s.whatsapp.net',now() FROM devices;
 DO $$ BEGIN
   INSERT INTO chats(account_id,device_id,channel_key,jid)
     SELECT account_id,id,'whatsapp_cloud_api:'||id::text,'16505550197@s.whatsapp.net' FROM devices;
   RAISE EXCEPTION 'retired cloud address was admitted';
 EXCEPTION WHEN check_violation THEN NULL; END $$;
 INSERT INTO chats(account_id,device_id,channel_key,jid)
   SELECT account_id,id,'whatsapp_web_owner:'||id::text,'16505550197@s.whatsapp.net' FROM devices;
 INSERT INTO chats(account_id,device_id,channel_key,jid)
   SELECT account_id,id,'whatsapp_cloud_api:'||id::text,'16505550198@s.whatsapp.net' FROM devices;
 INSERT INTO meta_studio_connections(user_id,account_id,provider,generation,connection_type,secret,catalog)
 SELECT user_id,account_id,'ads',gen_random_uuid(),'oauth','secret','catalog' FROM user_accounts;
 INSERT INTO meta_studio_operations(id,user_id,account_id,provider,action,mode,title,content)
 SELECT gen_random_uuid(),user_id,account_id,'social','publish','publish','draft','encrypted' FROM user_accounts;
 INSERT INTO meta_studio_logins(id,user_id,account_id,provider,session_hash,nonce_hash,sealed_login)
 SELECT gen_random_uuid(),user_id,account_id,'ads','scope',gen_random_uuid()::text,'encrypted' FROM user_accounts`)
	check(`SELECT count(*)=2 AND bool_and(NOT can_write) FROM meta_studio_connections`, true)
	check(`SELECT count(*)=2 AND bool_and(state='draft' AND due_at IS NULL AND lease IS NULL) FROM meta_studio_operations`, true)
	plans, err := migrationFiles.ReadFile("migrations/202701010006_meta_plans.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(plans))
	check(metaPlansCheck, true)
	check(`SELECT count(*)=2 AND bool_and(plan_id IS NULL AND state='draft') FROM meta_studio_operations`, true)
	exec(`INSERT INTO meta_studio_plans(id,user_id,account_id,brief)
 SELECT gen_random_uuid(),user_id,account_id,'encrypted' FROM user_accounts;
 DO $$ BEGIN
 BEGIN UPDATE meta_studio_operations o SET plan_id=p.id FROM meta_studio_plans p WHERE o.account_id<>p.account_id;
 RAISE EXCEPTION 'cross-account plan'; EXCEPTION WHEN foreign_key_violation THEN NULL; END;
 UPDATE meta_studio_operations o SET plan_id=p.id FROM meta_studio_plans p WHERE o.account_id=p.account_id;
 BEGIN DELETE FROM meta_studio_plans;
 RAISE EXCEPTION 'operation removed with plan'; EXCEPTION WHEN foreign_key_violation THEN NULL; END;
 BEGIN INSERT INTO cloud_coexistence(account_id,device_id) SELECT a.id,d.id FROM accounts a JOIN devices d ON d.account_id<>a.id;
 RAISE EXCEPTION 'cross-account device'; EXCEPTION WHEN foreign_key_violation THEN NULL; END;
 BEGIN UPDATE cloud_sync_batches SET state='done';
 RAISE EXCEPTION 'retained ciphertext'; EXCEPTION WHEN check_violation THEN NULL; END;
 BEGIN INSERT INTO cloud_sync_requests SELECT * FROM cloud_sync_requests;
 RAISE EXCEPTION 'replayed request'; EXCEPTION WHEN unique_violation THEN NULL; END;
 BEGIN UPDATE meta_studio_operations SET awaiting_confirmation=true;
 RAISE EXCEPTION 'draft waiting on provider'; EXCEPTION WHEN check_violation THEN NULL; END;
 BEGIN UPDATE meta_studio_operations SET state='queued',due_at=now();
 RAISE EXCEPTION 'unapproved operation'; EXCEPTION WHEN check_violation THEN NULL; END;
 BEGIN UPDATE meta_studio_connections SET user_id=gen_random_uuid();
 RAISE EXCEPTION 'credential assigned to a non-member'; EXCEPTION WHEN foreign_key_violation THEN NULL; END;
 END $$;
 DELETE FROM devices WHERE account_id=(SELECT id FROM accounts WHERE name='A');
 DELETE FROM user_accounts WHERE account_id=(SELECT id FROM accounts WHERE name='A')`)
	for _, name := range []string{"cloud_coexistence", "cloud_sync_batches", "cloud_sync_requests", "cloud_peer_addresses", "cloud_retired_phones", "meta_studio_connections", "meta_studio_logins", "meta_studio_operations", "meta_studio_plans"} {
		check("SELECT count(*)=1 AND bool_and(account_id=(SELECT id FROM accounts WHERE name='B')) FROM "+name, true)
	}
	check(`SELECT count(*)=4 FROM chats`, true)
	exec(`ALTER TABLE chats DISABLE TRIGGER cloud_guard_phone_insert`)
	check(cloudCoexistenceCheck, false)
	exec(`ALTER TABLE chats ENABLE TRIGGER cloud_guard_phone_insert`)
	check(cloudCoexistenceCheck, true)
	exec(`ALTER TABLE meta_studio_operations DROP CONSTRAINT meta_studio_operation_plan`)
	check(metaPlansCheck, false)
	exec(`ALTER TABLE meta_studio_operations ALTER COLUMN awaiting_confirmation DROP DEFAULT`)
	check(metaStudioCheck, false)
	exec(`ALTER TABLE meta_studio_operations ALTER COLUMN awaiting_confirmation SET DEFAULT false`)
	check(metaStudioCheck, true)
	exec(`ALTER TABLE cloud_coexistence ALTER COLUMN lifecycle DROP DEFAULT;
 ALTER TABLE meta_studio_connections ALTER COLUMN can_write SET DEFAULT true`)
	check(cloudCoexistenceCheck, false)
	check(metaStudioCheck, false)
}
