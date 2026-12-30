package database

import (
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestVersionedMetaAssetsIsolation(t *testing.T) {
	raw := os.Getenv("CLARIN_META_TEST_DATABASE_URL")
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
	exec := func(sql string) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	check := func(sql string, want bool) {
		t.Helper()
		var got bool
		if err := tx.QueryRow(ctx, sql).Scan(&got); err != nil || got != want {
			t.Fatalf("unexpected contract %t (%v)", got, err)
		}
	}
	schema := "meta_assets_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	exec("CREATE SCHEMA " + schema + "; SET LOCAL search_path=" + schema)
	exec(`CREATE TABLE accounts(id uuid PRIMARY KEY);
        CREATE TABLE user_accounts(id uuid PRIMARY KEY);
        CREATE TABLE media_assets(id uuid PRIMARY KEY,account_id uuid NOT NULL,UNIQUE(account_id,id));
        CREATE FUNCTION clarin_storage_inventory_source_change() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NULL; END $$;
        INSERT INTO accounts SELECT gen_random_uuid() FROM generate_series(1,2);
        INSERT INTO user_accounts VALUES(gen_random_uuid());
        INSERT INTO media_assets SELECT gen_random_uuid(),id FROM accounts LIMIT 1;`)
	migration, err := migrationFiles.ReadFile("migrations/202701010004_meta_assets.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(migration))
	check(metaAssetsMigrationCheck, true)
	exec(`INSERT INTO meta_studio_assets(id,account_id,user_id,membership_id,media_asset_id,filename,extension,digest)
        SELECT gen_random_uuid(),m.account_id,gen_random_uuid(),u.id,m.id,'fixture.jpg','.jpg',decode(repeat('a0',32),'hex')
        FROM media_assets m CROSS JOIN user_accounts u;`)
	check(`SELECT status='uploading' AND cleanup_after=now()+interval '1 hour' AND etag='' FROM meta_studio_assets`, true)
	exec(`DO $$ BEGIN
        BEGIN UPDATE meta_studio_assets SET status='ready'; RAISE EXCEPTION 'missing activation guard';
        EXCEPTION WHEN check_violation THEN NULL; END;
        BEGIN UPDATE meta_studio_assets a SET account_id=(SELECT id FROM accounts WHERE id<>a.account_id);
        RAISE EXCEPTION 'cross-account inventory accepted'; EXCEPTION WHEN foreign_key_violation THEN NULL; END;
      END $$;
      DELETE FROM user_accounts;`)
	check(`SELECT membership_id IS NULL AND status='uploading' FROM meta_studio_assets`, true)
	for _, change := range []string{
		"ALTER TABLE meta_studio_assets DISABLE TRIGGER clarin_storage_inventory_change",
		"ALTER TABLE meta_studio_assets ALTER COLUMN status SET DEFAULT 'ready'",
		"ALTER TABLE meta_studio_assets DROP CONSTRAINT meta_asset_lifecycle",
		"DROP INDEX meta_asset_cleanup",
	} {
		exec("SAVEPOINT drift")
		exec(change)
		check(metaAssetsMigrationCheck, false)
		exec("ROLLBACK TO SAVEPOINT drift")
	}
}
