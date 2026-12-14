package database

import (
	"context"
	"errors"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/repository"
)

// Reproduce a linked device scheduled for its eighth attempt by an older
// version. No client or worker is started, all provider facts are synthetic.
func TestDeviceDeletionRetryResumesOneOperation(t *testing.T) {
	if os.Getenv("CLARIN_RUN_DEVICE_DELETION_INTEGRATION") != "1" {
		t.Skip("isolated device deletion integration not enabled")
	}
	raw := os.Getenv("DEVICE_DELETION_TEST_DATABASE_URL")
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Path != "/clarin_device_deletion_test" {
		t.Fatal("DEVICE_DELETION_TEST_DATABASE_URL must target clarin_device_deletion_test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatal("cannot open disposable device database")
	}
	defer db.Close()
	if err = Migrate(db); err != nil {
		t.Fatal(err)
	}
	account, id := uuid.New(), uuid.New()
	if _, err = db.Exec(ctx, `INSERT INTO accounts(id,name) VALUES($1,'Synthetic retry')`, account); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(ctx, `DELETE FROM accounts WHERE id=$1`, account)
	jid := "51999000777:7@s.whatsapp.net"
	if _, err = db.Exec(ctx, `INSERT INTO devices(id,account_id,name,jid,status) VALUES($1,$2,'Synthetic linked device',$3,'connected')`, id, account, jid); err != nil {
		t.Fatal(err)
	}
	repo := repository.NewRepositories(db).Device
	initial, err := repo.BeginDeletion(ctx, account, id, jid, "synthetic")
	if err != nil {
		t.Fatal(err)
	}
	op := initial.OperationID
	if _, err = db.Exec(ctx, `UPDATE devices SET delete_attempts=7,delete_last_error_code='whatsapp_cleanup_retry',delete_next_attempt_at=NOW()-INTERVAL '1 hour' WHERE account_id=$1 AND id=$2`, account, id); err != nil {
		t.Fatal(err)
	}
	check := func(state string, attempts int, canRetry bool) {
		t.Helper()
		devs, err := repo.GetByAccountID(ctx, account)
		if err != nil || len(devs) != 1 || devs[0].Deletion == nil {
			t.Fatalf("device snapshot: %v", err)
		}
		d := devs[0].Deletion
		if d.OperationID != op || d.State != state || d.CanRetry != canRetry || d.Attempts != attempts || d.RequestedAt == nil || d.NextRetryAt != nil {
			t.Fatalf("wrong state for %s: %+v", state, d)
		}
	}
	unclaimable := func() {
		t.Helper()
		if second, err := repo.ClaimDeletion(ctx); err != nil || second != nil {
			t.Fatalf("unexpected automatic attempt: %v", err)
		}
	}
	check("paused", 7, true)
	unclaimable()
	if err = repo.RequestDeletionRetry(ctx, uuid.New(), id, op, 7); !errors.Is(err, repository.ErrDeviceNotFound) {
		t.Fatalf("foreign retry: %v", err)
	}
	if err = repo.RequestDeletionRetry(ctx, account, id, uuid.New(), 7); !errors.Is(err, repository.ErrDeviceDeletionChanged) {
		t.Fatalf("stale operation: %v", err)
	}
	unclaimable()
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- repo.RequestDeletionRetry(ctx, account, id, op, 7) }()
	}
	for range 2 {
		if err = <-results; err != nil {
			t.Fatal(err)
		}
	}
	check("queued", 7, false)
	job, err := repo.ClaimDeletion(ctx)
	if err != nil || job == nil || job.OperationID != op || job.Fingerprint != "synthetic" || job.Attempts != 8 {
		t.Fatalf("retry claim: %v", err)
	}
	check("working", 8, false)
	if err = repo.RequestDeletionRetry(ctx, account, id, op, 7); err != nil {
		t.Fatal(err)
	}
	unclaimable()
	if _, err = repo.FinishDeletion(ctx, job); !errors.Is(err, repository.ErrDeviceDeletionLeaseLost) {
		t.Fatal("accepted unconfirmed logout")
	}
	if err = repo.RetryDeletion(ctx, job, time.Time{}, "whatsapp_cleanup_timeout"); err != nil {
		t.Fatal(err)
	}
	check("paused", 8, true)
	if err = repo.RequestDeletionRetry(ctx, account, id, op, 7); !errors.Is(err, repository.ErrDeviceDeletionChanged) {
		t.Fatalf("stale attempt: %v", err)
	}
	unclaimable()
	if err = repo.RequestDeletionRetry(ctx, account, id, op, 8); err != nil {
		t.Fatal(err)
	}
	next, err := repo.ClaimDeletion(ctx)
	if err != nil || next == nil || next.Attempts != 9 || next.OperationID != op {
		t.Fatalf("resumed claim: %v", err)
	}
	if err = repo.RetryDeletion(ctx, job, time.Time{}, "whatsapp_cleanup_timeout"); !errors.Is(err, repository.ErrDeviceDeletionLeaseLost) {
		t.Fatalf("old worker paused new attempt: %v", err)
	}
	if err = repo.CheckpointUnlinked(ctx, next); err != nil {
		t.Fatal(err)
	}
	if err = repo.RetryDeletion(ctx, next, time.Time{}, "whatsapp_cleanup_storage"); err != nil {
		t.Fatal(err)
	}
	check("paused", 9, true)
	if err = repo.RequestDeletionRetry(ctx, account, id, op, 9); err != nil {
		t.Fatal(err)
	}
	last, err := repo.ClaimDeletion(ctx)
	if err != nil || last == nil || last.Phase != "remote_unlinked" {
		t.Fatalf("lost remote checkpoint: %v", err)
	}
	done, err := repo.FinishDeletion(ctx, last)
	if err != nil || done.DeletionStatus != "completed" || done.DevicesTotal != 0 {
		t.Fatalf("did not release quota: %v", err)
	}
	if err = repo.RequestDeletionRetry(ctx, account, id, op, 9); !errors.Is(err, repository.ErrDeviceNotFound) {
		t.Fatalf("resurrected completed operation: %v", err)
	}
}
