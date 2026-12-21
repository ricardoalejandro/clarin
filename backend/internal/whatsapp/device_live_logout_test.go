package whatsapp

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store"
)

type liveLogoutFixture struct {
	pool       *DevicePool
	job        *repository.DeviceDeletion
	device     *store.Device
	active     *activeDeviceContainer
	checkpoint *deletionCheckpointContainer
	calls      []string
}

func newLiveLogoutFixture(ctx context.Context) *liveLogoutFixture {
	f := &liveLogoutFixture{pool: &DevicePool{}, device: deletionTestStore()}
	f.job = &repository.DeviceDeletion{
		AccountID: uuid.New(), DeviceID: uuid.New(), OperationID: uuid.New(), LeaseToken: uuid.New(),
		Phase: "pending", Attempts: 1, JID: f.device.ID.String(), Fingerprint: deviceSessionFingerprint(f.device),
	}
	local := &checkpointStoreFake{calls: &f.calls}
	f.active = &activeDeviceContainer{
		DeviceContainer: local, pool: f.pool, accountID: f.job.AccountID, deviceID: f.job.DeviceID,
	}
	f.device.Container = f.active
	f.checkpoint = &deletionCheckpointContainer{
		DeviceContainer: local, repo: checkpointRepositoryFake{calls: &f.calls}, ctx: ctx,
		job: f.job, removed: make(chan error, 1),
	}
	return f
}

func TestLiveDeviceLogoutUsesGuardedStoreAfterAcknowledgment(t *testing.T) {
	for _, tc := range []struct {
		name          string
		checkpointErr error
	}{
		{"acknowledged", nil},
		{"checkpoint_failed", errors.New("synthetic checkpoint failure")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			f := newLiveLogoutFixture(ctx)
			f.checkpoint.repo = checkpointRepositoryFake{calls: &f.calls, checkpointErr: tc.checkpointErr}
			err := f.pool.logoutLiveDevice(ctx, f.job, f.device, f.checkpoint, func(ack context.Context) error {
				if f.device.Container != f.active {
					t.Fatal("logout replaced the active store wrapper")
				}
				f.calls = append(f.calls, "ack")
				return f.device.Delete(ack) // whatsmeow calls this only after the remote ACK.
			})
			want := []string{"ack", "verify", "checkpoint"}
			if tc.checkpointErr == nil {
				want = append(want, "local_delete")
			}
			if !errors.Is(err, tc.checkpointErr) || !slices.Equal(f.calls, want) ||
				f.device.Deleted != (tc.checkpointErr == nil) {
				t.Fatalf("unexpected live logout sequence %v, error %v", f.calls, err)
			}
		})
	}
}

func TestLiveDeviceLogoutRequiresStoreCallbackAndRejectsLateDeletion(t *testing.T) {
	for _, tc := range []struct {
		name         string
		transportErr error
	}{
		{"transport_failure", errors.New("synthetic disconnect")},
		{"missing_callback", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				f := newLiveLogoutFixture(ctx)
				var late context.Context
				err := f.pool.logoutLiveDevice(ctx, f.job, f.device, f.checkpoint, func(attempt context.Context) error {
					late = attempt
					return tc.transportErr
				})
				if late == nil || err == nil {
					t.Fatal("missing confirmation was treated as successful")
				}
				if err := f.device.Delete(late); err == nil {
					t.Fatal("accepted a late deletion after logout failed")
				}
				if f.device.Deleted || deviceSessionFingerprint(f.device) != f.job.Fingerprint || len(f.calls) != 0 {
					t.Fatalf("unconfirmed logout mutated the session: %v", f.calls)
				}
			})
		})
	}
}

func TestLiveDeviceLogoutContextIsBoundToExactStore(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	f := newLiveLogoutFixture(ctx)
	err := f.pool.logoutLiveDevice(ctx, f.job, f.device, f.checkpoint, func(ack context.Context) error {
		// Even a second in-memory store holding identical keys cannot consume
		// the original client's confirmation or its one-shot checkpoint.
		other := *f.device
		if err := other.Delete(ack); err == nil || other.Deleted {
			t.Fatal("another store reused the logout context")
		}
		foreign := &activeDeviceContainer{
			DeviceContainer: f.active.DeviceContainer, pool: f.pool,
			deviceID: f.job.DeviceID, accountID: uuid.New(),
		}
		if err := foreign.DeleteDevice(ack, f.device); err == nil {
			t.Fatal("another account reused the logout context")
		}
		return f.device.Delete(ack)
	})
	if err != nil || !f.device.Deleted || !slices.Equal(f.calls, []string{"verify", "checkpoint", "local_delete"}) {
		t.Fatalf("wrong store consumed the checkpoint: %v, %v", f.calls, err)
	}
}

func TestLiveDeviceLogoutRefusesAmbiguousOwnershipBeforeProviderCall(t *testing.T) {
	for name, change := range map[string]func(*liveLogoutFixture){
		"foreign_account":     func(f *liveLogoutFixture) { f.active.accountID = uuid.New() },
		"wrong_device":        func(f *liveLogoutFixture) { f.active.deviceID = uuid.New() },
		"wrong_pool":          func(f *liveLogoutFixture) { f.active.pool = &DevicePool{} },
		"missing_guard":       func(f *liveLogoutFixture) { f.device.Container = f.active.DeviceContainer },
		"missing_store":       func(f *liveLogoutFixture) { f.active.DeviceContainer = nil },
		"bare_jid":            func(f *liveLogoutFixture) { f.job.JID = f.device.ID.ToNonAD().String() },
		"replacement_keys":    func(f *liveLogoutFixture) { f.device.NoiseKey = deletionTestStore().NoiseKey },
		"missing_fingerprint": func(f *liveLogoutFixture) { f.job.Fingerprint = "" },
		"already_unlinked":    func(f *liveLogoutFixture) { f.job.Phase = "remote_unlinked" },
		"stale_checkpoint": func(f *liveLogoutFixture) {
			stale := *f.job
			stale.LeaseToken = uuid.New()
			f.checkpoint.job = &stale
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			f := newLiveLogoutFixture(ctx)
			change(f)
			err := f.pool.logoutLiveDevice(ctx, f.job, f.device, f.checkpoint, func(context.Context) error {
				t.Fatal("provider called for a mismatched live session")
				return nil
			})
			if err == nil || f.device.Deleted || len(f.calls) != 0 {
				t.Fatal("accepted an ambiguous live session")
			}
		})
	}
}

type firstSaveReplacesContainer struct {
	store.DeviceContainer
	err error
}

func (c *firstSaveReplacesContainer) PutDevice(_ context.Context, device *store.Device) error {
	device.Container = c
	device.Initialized = true
	return c.err
}

func TestLiveDeviceLogoutPreservesGuardOnInitialPairing(t *testing.T) {
	for _, putErr := range []error{nil, errors.New("synthetic error")} {
		f := newLiveLogoutFixture(context.Background())
		container := &firstSaveReplacesContainer{DeviceContainer: f.active.DeviceContainer, err: putErr}
		f.active.DeviceContainer = container
		repo := &pairedSessionRepositoryFake{calls: &f.calls}
		err := savePairedDevice(context.Background(), repo, container, f.job.AccountID, f.job.DeviceID, f.device)
		if !errors.Is(err, putErr) || !f.device.Initialized || f.device.Container != f.active {
			t.Fatal("lost the guarded container during initial pairing")
		}
	}
}

func TestLiveDeviceLogoutHandoffIsExclusiveAndBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newLiveLogoutFixture(context.Background())
		client := whatsmeow.NewClient(f.device, nil)
		op := f.job.OperationID
		if f.pool.holdForLogout(op, client) {
			t.Fatal("retained an unauthenticated client")
		}
		if !f.pool.queueLogoutClient(op, client) || f.pool.queueLogoutClient(op, client) {
			t.Fatal("the handoff must be exclusive")
		}
		if f.pool.takeLogoutClient(uuid.New()) != nil || f.pool.takeLogoutClient(op) != client || f.pool.takeLogoutClient(op) != nil {
			t.Fatal("a different operation or second worker received the client")
		}
		expiring := uuid.New()
		if !f.pool.queueLogoutClient(expiring, client) {
			t.Fatal("failed to register an expiring handoff")
		}
		time.Sleep(16 * time.Second)
		synctest.Wait()
		if f.pool.takeLogoutClient(expiring) != nil {
			t.Fatal("unused client still held after handoff expired")
		}
		last := uuid.New()
		f.pool.queueLogoutClient(last, client)
		f.pool.Shutdown()
		if f.pool.takeLogoutClient(last) != nil || f.pool.queueLogoutClient(uuid.New(), client) {
			t.Fatal("shutdown retained or accepted a new client")
		}
	})
}
