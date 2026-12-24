package whatsapp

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
	"github.com/naperu/clarin/pkg/database"
	"go.mau.fi/whatsmeow/proto/waAdv"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
)

// No provider, network client, real account or app DATABASE_URL. This suite
// shares the disposable database guard with pkg/database/device_deletion_*.
func TestDeviceDeletionAttemptIsolation(t *testing.T) {
	if os.Getenv("CLARIN_RUN_DEVICE_DELETION_INTEGRATION") != "1" {
		t.Skip("isolated device deletion integration not enabled")
	}
	raw := os.Getenv("DEVICE_DELETION_TEST_DATABASE_URL")
	u, err := url.Parse(raw)
	if err != nil || u.Path != "/clarin_device_deletion_test" {
		t.Fatal("expected isolated device deletion database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatal("cannot open isolated device database")
	}
	defer db.Close()
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	repo := repository.NewRepositories(db).Device
	exec := func(t *testing.T, query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	seed := func(t *testing.T) (*repository.DeviceDeletion, uuid.UUID) {
		t.Helper()
		a, d, m := uuid.New(), uuid.New(), uuid.New()
		exec(t, "INSERT INTO accounts(id,name) VALUES($1,'Synthetic deletion')", a)
		t.Cleanup(func() { exec(t, "DELETE FROM accounts WHERE id=$1", a) })
		exec(t, "INSERT INTO devices(id,account_id,name,status) VALUES($1,$2,'Unpaired','disconnected')", d, a)
		exec(t, "INSERT INTO contacts(id,account_id,device_id,jid) VALUES($1,$2,$3,'synthetic@g.us')", m, a, d)
		exec(t, "INSERT INTO chats(id,account_id,device_id,contact_id,jid) VALUES($1,$2,$3,$1,'synthetic@g.us')", m, a, d)
		exec(t, "INSERT INTO messages(id,account_id,device_id,chat_id,message_id,body,message_type,timestamp) VALUES($1,$2,$3,$1,'synthetic','Synthetic history','text',NOW())", m, a, d)
		first, err := repo.BeginDeletion(ctx, a, d, "", "")
		if err != nil {
			t.Fatal(err)
		}
		job, err := repo.ClaimDeletion(ctx)
		if err != nil || job == nil || job.OperationID != first.OperationID || job.DeviceID != d {
			t.Fatalf("claim failed: %v", err)
		}
		return job, m
	}
	singleConnection := func(t *testing.T) *DevicePool {
		t.Helper()
		cfg := db.Config()
		cfg.MaxConns = 1
		one, err := pgxpool.NewWithConfig(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(one.Close)
		return &DevicePool{repos: repository.NewRepositories(one)}
	}
	t.Run("local cleanup uses its reserved connection", func(t *testing.T) {
		job, _ := seed(t)
		pool := singleConnection(t)
		attempt, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		done, err := pool.runDeletionAttempt(attempt, job, &deletionTiming{})
		if err != nil || done == nil || done.OperationID != job.OperationID || done.CleanupScope != "local" {
			t.Fatalf("reserved connection cleanup failed: %v", err)
		}
	})
	t.Run("resumed remote checkpoint requires no second repository connection", func(t *testing.T) {
		pool := singleConnection(t)
		shared, err := sqlstore.New(ctx, "pgx", raw, nil)
		if err != nil {
			t.Fatal("cannot initialize isolated WhatsApp store")
		}
		defer shared.Close()
		pool.store = shared
		a, d := uuid.New(), uuid.New()
		exec(t, "INSERT INTO accounts(id,name) VALUES($1,'Synthetic checkpoint')", a)
		t.Cleanup(func() { exec(t, "DELETE FROM accounts WHERE id=$1", a) })
		jid := types.NewADJID("synthetic"+uuid.NewString(), 0, 7)
		exec(t, "INSERT INTO devices(id,account_id,name,status,jid) VALUES($1,$2,'QA','connected',$3)", d, a, jid.String())
		device := shared.NewDevice()
		device.ID = &jid
		device.Account = &waAdv.ADVSignedDeviceIdentity{Details: []byte{1}, AccountSignature: make([]byte, 64), AccountSignatureKey: make([]byte, 32), DeviceSignature: make([]byte, 64)}
		if err = device.Save(ctx); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { exec(t, "DELETE FROM whatsmeow_device WHERE jid=$1", jid.String()) })
		first, err := repo.BeginDeletion(ctx, a, d, jid.String(), deviceSessionFingerprint(device))
		if err != nil {
			t.Fatal(err)
		}
		// Durable proof was saved before the simulated worker stopped.
		exec(t, "UPDATE devices SET delete_phase='remote_unlinked' WHERE id=$1", d)
		job, err := repo.ClaimDeletion(ctx)
		if err != nil || job == nil || job.Phase != "remote_unlinked" || job.OperationID != first.OperationID {
			t.Fatalf("unexpected remote checkpoint: %v", err)
		}
		attempt, stop := context.WithTimeout(ctx, time.Second)
		defer stop()
		done, err := pool.cleanupDeletedDevice(attempt, job)
		if err != nil || done == nil || done.CleanupScope != "remote" {
			t.Fatalf("remote checkpoint cleanup failed: %v", err)
		}
	})
	t.Run("blocked SQL retries same operation and a stale worker leaves the replacement alone", func(t *testing.T) {
		job, message := seed(t)
		block, err := db.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer block.Rollback(ctx)
		if _, err = block.Exec(ctx, "SELECT id FROM messages WHERE id=$1 FOR UPDATE", message); err != nil {
			t.Fatal(err)
		}
		cfg := db.Config()
		cfg.ConnConfig.RuntimeParams["lock_timeout"] = "120ms"
		workerDB, err := pgxpool.NewWithConfig(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer workerDB.Close()
		pool := &DevicePool{repos: repository.NewRepositories(workerDB)}
		var timing deletionTiming
		attempt, stop := context.WithTimeout(ctx, 3*time.Second)
		defer stop()
		_, err = pool.runDeletionAttempt(attempt, job, &timing)
		code := timing.failureCode(err)
		if err == nil || code != "whatsapp_cleanup_sql_lock" || timing.stage != "finalize" || job.DeleteSQLMS == 0 {
			t.Fatalf("finalization lost the DB lock diagnostic: %s %s %v", timing.stage, code, err)
		}
		if err = block.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
		if err = repo.RetryDeletion(ctx, job, time.Now().Add(-time.Second), code); err != nil {
			t.Fatal(err)
		}
		same, err := repo.BeginDeletion(ctx, job.AccountID, job.DeviceID, "", "")
		if err != nil || same == nil || same.OperationID != job.OperationID || same.ErrorCode == nil || *same.ErrorCode != code {
			t.Fatalf("repeat created a new operation or lost the reason: %v", err)
		}
		fresh, err := repo.ClaimDeletion(ctx)
		if err != nil || fresh == nil || fresh.OperationID != job.OperationID || fresh.Attempts != 2 {
			t.Fatalf("retry did not preserve operation: %v", err)
		}
		replacement := &DeviceInstance{ID: job.DeviceID, AccountID: uuid.New()}
		pool.devices = map[uuid.UUID]*DeviceInstance{job.DeviceID: replacement}
		if _, err = pool.cleanupDeletedDevice(ctx, job); !errors.Is(err, repository.ErrDeviceDeletionLeaseLost) || pool.devices[job.DeviceID] != replacement || replacement.retired {
			t.Fatalf("stale attempt affected a replacement: %v", err)
		}
		delete(pool.devices, job.DeviceID)
		if _, err = pool.cleanupDeletedDevice(ctx, fresh); err != nil {
			t.Fatal(err)
		}
		var kept bool
		if err = db.QueryRow(ctx, "SELECT device_id IS NULL AND body='Synthetic history' FROM messages WHERE id=$1", message).Scan(&kept); err != nil || !kept {
			t.Fatalf("message lost or changed: %v", err)
		}
	})
	t.Run("lease expires during final FK update", func(t *testing.T) {
		job, m := seed(t)
		block, err := db.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer block.Rollback(ctx)
		if _, err = block.Exec(ctx, "SELECT id FROM messages WHERE id=$1 FOR UPDATE", m); err != nil {
			t.Fatal(err)
		}
		exec(t, "UPDATE devices SET delete_lease_until=clock_timestamp()+interval '700 milliseconds' WHERE id=$1", job.DeviceID)
		pool := &DevicePool{repos: repository.NewRepositories(db)}
		result := make(chan error, 1)
		go func() { _, err := pool.runDeletionAttempt(ctx, job, &deletionTiming{}); result <- err }()
		// Observe the real blocked DELETE, then let the lease expire on the
		// server clock. Transaction NOW() is frozen before the wait.
		blocked := false
		for {
			var waiting, expired bool
			err = db.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND $1=ANY(pg_blocking_pids(pid))),delete_lease_until<=clock_timestamp() FROM devices WHERE id=$2", int32(block.Conn().PgConn().PID()), job.DeviceID).Scan(&waiting, &expired)
			if err != nil {
				t.Fatal(err)
			}
			blocked = blocked || waiting
			if expired {
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		if err = block.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
		err = <-result
		if !blocked || !errors.Is(err, repository.ErrDeviceDeletionLeaseLost) {
			t.Fatalf("waited on FK=%t, expired worker result=%v", blocked, err)
		}
		var retained bool
		if err = db.QueryRow(ctx, "SELECT device_id=$1 FROM messages WHERE id=$2", job.DeviceID, m).Scan(&retained); err != nil || !retained {
			t.Fatalf("stale write committed: %v", err)
		}
		fresh, err := repo.ClaimDeletion(ctx)
		if err != nil || fresh == nil || fresh.OperationID != job.OperationID || fresh.LeaseToken == job.LeaseToken {
			t.Fatalf("claim did not recover: %v", err)
		}
		if err = repo.RetryDeletion(ctx, job, time.Time{}, "stale"); !errors.Is(err, repository.ErrDeviceDeletionLeaseLost) {
			t.Fatalf("obsolete retry accepted: %v", err)
		}
		done, err := pool.runDeletionAttempt(ctx, fresh, &deletionTiming{})
		if err != nil || done == nil || done.OperationID != job.OperationID {
			t.Fatalf("restarted worker did not finish: %v", err)
		}
	})
}
