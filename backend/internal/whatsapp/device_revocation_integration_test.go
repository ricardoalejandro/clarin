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
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/pkg/database"
	"go.mau.fi/whatsmeow/proto/waAdv"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// Run serially with the deletion suite on its dedicated PostgreSQL database.
// The WhatsApp transport is never dialed. Only validated remote checkpoints
// are handed to cleanupDeletedDevice, using the actual SQLStore.
func TestDeviceRevocationPostgres(t *testing.T) {
	if os.Getenv("CLARIN_RUN_DEVICE_DELETION_INTEGRATION") != "1" {
		t.Skip("isolated device deletion integration not enabled")
	}
	raw := os.Getenv("DEVICE_DELETION_TEST_DATABASE_URL")
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Path != "/clarin_device_deletion_test" {
		t.Fatal("dedicated clarin_device_deletion_test database required")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	db, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatal("cannot open isolated device test database")
	}
	defer db.Close()
	if err = database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	shared, err := sqlstore.New(ctx, "pgx", raw, nil)
	if err != nil {
		t.Fatal("cannot initialize isolated WhatsApp store")
	}
	defer shared.Close()
	repos := repository.NewRepositories(db)
	repo := repos.Device
	p := &DevicePool{repos: repos, store: shared, devices: make(map[uuid.UUID]*DeviceInstance)}
	p.deletionOnce.Do(func() {}) // Tests explicitly claim work and never dial a provider.
	seed := func(t *testing.T) *DeviceInstance {
		t.Helper()
		account, id := uuid.New(), uuid.New()
		jid := types.NewADJID("revocation"+uuid.NewString(), 0, 7)
		if _, err := db.Exec(ctx, `INSERT INTO accounts(id,name) VALUES($1,'Revocation QA')`, account); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			delete(p.devices, id)
			_, _ = db.Exec(ctx, `DELETE FROM whatsmeow_device WHERE jid=$1`, jid.String())
			_, _ = db.Exec(ctx, `DELETE FROM accounts WHERE id=$1`, account)
		})
		if _, err := db.Exec(ctx, `INSERT INTO devices(id,account_id,name,jid,status) VALUES($1,$2,'Synthetic',$3,'connected')`, id, account, jid.String()); err != nil {
			t.Fatal(err)
		}
		paired := shared.NewDevice()
		paired.ID = &jid
		paired.Account = &waAdv.ADVSignedDeviceIdentity{Details: []byte{1}, AccountSignature: make([]byte, 64), AccountSignatureKey: make([]byte, 32), DeviceSignature: make([]byte, 64)}
		if err := paired.Save(ctx); err != nil {
			t.Fatal(err)
		}
		return installRevocationClient(p, account, id, paired)
	}
	finish := func(t *testing.T, d *DeviceInstance, operation uuid.UUID) {
		t.Helper()
		jid, fp := d.companionIdentity()
		job, err := repo.ClaimDeletion(ctx)
		if err != nil || job == nil || job.DeviceID != d.ID || job.AccountID != d.AccountID || job.OperationID != operation ||
			job.JID != jid || job.Fingerprint != fp || job.Phase != "remote_unlinked" {
			t.Fatalf("lost the exact remote proof on worker claim: %v", err)
		}
		result, err := p.cleanupDeletedDevice(ctx, job)
		if err != nil || result == nil || result.DeletionStatus != "completed" || result.CleanupScope != "remote" {
			t.Fatalf("could not finish confirmed revocation: %v", err)
		}
	}
	revoked := &events.LoggedOut{Reason: events.ConnectFailureLoggedOut}
	t.Run("expired_admission_has_no_late_delete", func(t *testing.T) {
		d := seed(t)
		gate := p.deviceLifecycleLock(d.ID)
		gate.RLock()
		limited, stop := context.WithTimeout(ctx, 500*time.Millisecond)
		defer stop()
		result, err := p.DeleteDevice(limited, d.AccountID, d.ID)
		gate.RUnlock()
		if !errors.Is(err, ErrDeviceLifecycleBusy) || result != nil {
			t.Fatalf("unexpected admission result %v", err)
		}
		gate.Lock()
		defer gate.Unlock()
		if err = repo.Active(ctx, d.AccountID, d.ID); err != nil || p.GetDevice(d.ID) != d {
			t.Fatal("timed out request performed a late deletion")
		}
		if _, finish, err := p.startSessionWork(ctx, d); err != nil {
			t.Fatal("work did not resume", err)
		} else {
			finish()
		}
	})

	t.Run("same_jid_replaced_keys", func(t *testing.T) {
		d := seed(t)
		jid := *d.Client.Store.ID
		if err := shared.DeleteDevice(ctx, d.Client.Store); err != nil {
			t.Fatal(err)
		}
		replacement := shared.NewDevice()
		replacement.ID, replacement.Account = &jid, d.Client.Store.Account
		if err := replacement.Save(ctx); err != nil {
			t.Fatal(err)
		}
		p.handleEvent(ctx, d, revoked)
		if d.sessionContainer.revocationRecorded() {
			t.Fatal("an event for old keys was accepted for a replacement")
		}
		current, err := shared.GetDevice(ctx, jid)
		if err != nil || deviceSessionFingerprint(current) != deviceSessionFingerprint(replacement) {
			t.Fatalf("replacement was removed: %v", err)
		}
		if _, err = p.DeleteDevice(ctx, d.AccountID, d.ID); !errors.Is(err, repository.ErrDeviceSessionConflict) {
			t.Fatalf("stale client started deletion of the replacement: %v", err)
		}
	})
	t.Run("pairing_rollback_is_not_logout", func(t *testing.T) {
		d := seed(t)
		d.sessionContainer.paired.Store(false)
		if err := d.Client.Store.Delete(ctx); err != nil {
			t.Fatal(err)
		}
		var proof bool
		if err := db.QueryRow(ctx, `SELECT status='logged_out' OR delete_session_fingerprint IS NOT NULL
			FROM devices WHERE account_id=$1 AND id=$2`, d.AccountID, d.ID).Scan(&proof); err != nil || proof {
			t.Fatalf("pairing rollback incorrectly supplied a logout checkpoint: %v", err)
		}
	})
	t.Run("explicit_reset_ack", func(t *testing.T) {
		d := seed(t)
		ack := context.WithValue(ctx, resetLogoutKey{}, d.Client.Store)
		if err := d.Client.Store.Delete(ack); !errors.Is(err, repository.ErrDeviceSessionConflict) {
			t.Fatal("reset without a device reservation was accepted")
		}
		release, err := p.beginDeviceChange(ctx, d.AccountID, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		if err := d.Client.Store.Delete(context.WithValue(ack, deviceLifecycleContextKey{}, d.ID)); err != nil || !d.Client.Store.Deleted {
			t.Fatalf("programmatic reset ACK did not erase the authenticated session: %v", err)
		}
	})
	t.Run("committed_before_local_handoff", func(t *testing.T) {
		d := seed(t)
		jid, fp := d.companionIdentity()
		result, err := repo.BeginDeletion(ctx, d.AccountID, d.ID, jid, fp)
		if err != nil {
			t.Fatal(err)
		}
		p.handleEvent(ctx, d, revoked)
		if p.GetDevice(d.ID) != nil {
			t.Fatal("lost COMMIT acknowledgment left the client in the active pool")
		}
		finish(t, d, result.OperationID)
	})
	t.Run("phone_first_with_concurrent_store_deletion", func(t *testing.T) {
		d := seed(t)
		jid, _ := d.companionIdentity()
		removed := make(chan error, 1)
		go func() { removed <- d.Client.Store.Delete(ctx) }()
		p.handleEvent(ctx, d, revoked)
		if err := <-removed; err != nil || !d.Client.Store.Deleted || !d.isRetired() || d.reconnecting || d.Status != domain.DeviceStatusLoggedOut {
			t.Fatalf("revocation did not terminate the correct session: %v", err)
		}
		p.handleEvent(ctx, d, revoked) // duplicate after Whatsmeow erased device.ID
		if _, err := repo.BeginDeletion(ctx, d.AccountID, d.ID, jid, "different-keys"); !errors.Is(err, repository.ErrDeviceSessionConflict) {
			t.Fatal("previous revocation could be applied to another session")
		}
		if p.hasAvailableSession(jid) {
			t.Fatal("revoked snapshot was mistaken for an available session")
		}
		result, err := repo.BeginDeletion(ctx, d.AccountID, d.ID, jid, "")
		if err != nil {
			t.Fatal(err)
		}
		p.suspendDeletedDevice(d.ID, result.OperationID)
		finish(t, d, result.OperationID)
	})
	t.Run("event_during_admission_with_worker_in_flight", func(t *testing.T) {
		d := seed(t)
		jid, fp := d.companionIdentity()
		work, release, err := p.startSessionWork(ctx, d)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		gate := p.deviceLifecycleLock(d.ID)
		gate.Lock()
		done := make(chan struct{})
		go func() { defer close(done); p.handleEvent(ctx, d, revoked) }()
		select {
		case <-work.Done():
		case <-time.After(time.Second):
			gate.Unlock()
			t.Fatal("revocation waited behind admission before stopping history")
		}
		result, err := repo.BeginDeletion(ctx, d.AccountID, d.ID, jid, fp)
		if err != nil {
			gate.Unlock()
			t.Fatal(err)
		}
		p.suspendDeletedDevice(d.ID, result.OperationID)
		job, err := repo.ClaimDeletion(ctx)
		if err != nil || job == nil || job.Phase != "pending" {
			gate.Unlock()
			t.Fatalf("missing in-flight worker: %v", err)
		}
		reservation, err := db.Begin(ctx)
		if err != nil {
			gate.Unlock()
			t.Fatal(err)
		}
		defer reservation.Rollback(ctx)
		_, err = reservation.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text,71127))`, jid)
		gate.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("phone callback waited on worker network reservation")
		}
		if err = repo.VerifyDeletion(ctx, job); !errors.Is(err, repository.ErrDeviceDeletionLeaseLost) {
			t.Fatalf("old provider attempt can proceed after external proof: %v", err)
		}
		if err = reservation.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
		if err = repo.RetryDeletion(ctx, job, time.Time{}, "whatsapp_cleanup_timeout"); err != nil {
			t.Fatal(err)
		}
		finish(t, d, result.OperationID)
	})
	t.Run("paused_deletion_exact_session_only", func(t *testing.T) {
		d := seed(t)
		jid, fp := d.companionIdentity()
		result, err := repo.BeginDeletion(ctx, d.AccountID, d.ID, jid, fp)
		if err != nil {
			t.Fatal(err)
		}
		p.suspendDeletedDevice(d.ID, result.OperationID)
		job, err := repo.ClaimDeletion(ctx)
		if err != nil || job == nil {
			t.Fatalf("claim: %v", err)
		}
		if err = repo.RetryDeletion(ctx, job, time.Time{}, "whatsapp_cleanup_provider"); err != nil {
			t.Fatal(err)
		}
		for _, candidate := range []struct {
			account, device, operation uuid.UUID
			jid, fp                    string
		}{
			{uuid.New(), d.ID, result.OperationID, jid, fp},
			{d.AccountID, uuid.New(), result.OperationID, jid, fp},
			{d.AccountID, d.ID, uuid.New(), jid, fp},
			{d.AccountID, d.ID, result.OperationID, d.Client.Store.ID.ToNonAD().String(), fp},
			{d.AccountID, d.ID, result.OperationID, jid, "replacement"},
		} {
			if err = repo.ReconcileDeletionRevocation(ctx, candidate.account, candidate.device, candidate.operation, candidate.jid, candidate.fp); !errors.Is(err, repository.ErrDeviceDeletionChanged) {
				t.Fatalf("incorrect session accepted: %v", err)
			}
		}
		if err = d.Client.Store.Delete(ctx); !errors.Is(err, repository.ErrDeviceSessionConflict) {
			t.Fatal("unguarded SQL store bypassed pending worker")
		}
		p.handleEvent(ctx, d, revoked)
		p.handleEvent(ctx, d, revoked)
		finish(t, d, result.OperationID)
	})
}
