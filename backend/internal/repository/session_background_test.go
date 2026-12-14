package repository

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestBackgroundSessionGuardsRequireIdentity(t *testing.T) {
	if err := lockAutomaticAvatarSession(context.Background(), nil, uuid.New(), uuid.New()); !errors.Is(err, ErrWhatsAppIdentitySessionChanged) {
		t.Fatal("automatic avatar must carry companion identity")
	}
	if err := lockCurrentWhatsAppOwner(WithCompanionSession(context.Background(), ""), nil, uuid.New(), uuid.New(), uuid.New()); !errors.Is(err, ErrWhatsAppIdentitySessionChanged) {
		t.Fatal("scoped but empty group identity must fail closed")
	}
}

func TestBackgroundSessionGuardsPostgres(t *testing.T) {
	raw := os.Getenv("DEVICE_DELETION_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("dedicated PostgreSQL 16 database required")
	}
	cfg, err := pgx.ParseConfig(raw)
	if err != nil || cfg.Database != "clarin_device_deletion_test" {
		t.Fatal("requires clarin_device_deletion_test")
	}
	cfg.RuntimeParams["search_path"] = "pg_temp,pg_catalog"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal("cannot connect to test database")
	}
	defer db.Close(context.Background())
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	id, account, owner := uuid.New(), uuid.New(), uuid.New()
	if _, err = tx.Exec(ctx, `CREATE TEMP TABLE devices AS SELECT $1::uuid AS account_id, $2::uuid AS id, 'connected'::text AS status, NULL::uuid AS delete_operation_id`, account, id); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `CREATE TEMP TABLE whatsapp_device_owner_epochs AS SELECT $1::uuid AS account_id,$2::uuid AS device_id,$3::uuid AS owner_id, NULL::timestamptz AS ended_at, 'new'::text AS session_fingerprint`, account, id, owner); err != nil {
		t.Fatal(err)
	}
	check := func(label string, a, d uuid.UUID, fingerprint string, want bool) {
		t.Helper()
		work := WithCompanionSession(ctx, fingerprint)
		avatar := lockAutomaticAvatarSession(work, tx, a, d)
		group := lockCurrentWhatsAppOwner(work, tx, a, d, owner)
		if want && (avatar != nil || group != nil) || !want && (!errors.Is(avatar, ErrWhatsAppIdentitySessionChanged) || !errors.Is(group, pgx.ErrNoRows)) {
			t.Fatalf("%s avatar=%v group=%v", label, avatar, group)
		}
	}
	check("active pairing", account, id, "new", true)
	check("stale pairing", account, id, "old", false)
	check("wrong account", uuid.New(), id, "new", false)
	check("wrong device", account, uuid.New(), "new", false)
	if _, err = tx.Exec(ctx, "UPDATE devices SET delete_operation_id=$1::uuid", uuid.New()); err != nil {
		t.Fatal(err)
	}
	check("pending removal", account, id, "new", false)
}
