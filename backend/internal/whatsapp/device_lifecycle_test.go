package whatsapp

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
	"go.mau.fi/whatsmeow"
)

func workFixture() (*DevicePool, *DeviceInstance) {
	d := &DeviceInstance{ID: uuid.New(), AccountID: uuid.New(), Client: whatsmeow.NewClient(deletionTestStore(), nil)}
	return &DevicePool{devices: map[uuid.UUID]*DeviceInstance{d.ID: d}}, d
}

func TestDeviceAdmissionTimeoutLeavesNoQueuedWriter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, d := workFixture()
		gate := p.deviceLifecycleLock(d.ID)
		gate.RLock()
		ctx, cancel := context.WithTimeout(context.Background(), DeviceAdmissionTimeout)
		defer cancel()
		done := make(chan error, 1)
		go func() {
			release, err := p.beginDeviceChange(ctx, d.AccountID, d.ID)
			if err == nil {
				release()
			}
			done <- err
		}()
		synctest.Wait()
		if _, _, err := p.startSessionWork(context.Background(), d); !errors.Is(err, ErrDeviceLifecycleBusy) {
			t.Fatalf("started during pause: %v", err)
		}
		if err := <-done; !errors.Is(err, ErrDeviceLifecycleBusy) {
			t.Fatalf("timeout: %v", err)
		}
		gate.RUnlock()
		if !gate.permits.TryAcquire(devicePermits) {
			t.Fatal("expired writer still queued")
		}
		gate.Unlock()
		work, end, err := p.startSessionWork(context.Background(), d)
		if err != nil {
			t.Fatal(err)
		}
		defer end()
		if err = p.validateSessionWork(work, d); err != nil {
			t.Fatal(err)
		}
	})
}

func TestSessionWorkFencesReplacementAndAccount(t *testing.T) {
	p, d := workFixture()
	inherited := context.WithValue(context.Background(), deviceLifecycleContextKey{}, d.ID)
	ctx, finish, err := p.startSessionWork(inherited, d)
	if err != nil {
		t.Fatal(err)
	}
	defer finish()
	if id, _ := ctx.Value(deviceLifecycleContextKey{}).(uuid.UUID); id == d.ID {
		t.Fatal("job retained caller's lease")
	}
	if _, err = p.beginDeviceChange(context.Background(), uuid.New(), d.ID); !errors.Is(err, repository.ErrDeviceNotFound) || ctx.Err() != nil {
		t.Fatal("other account interrupted session")
	}
	replacement := &DeviceInstance{ID: d.ID, AccountID: d.AccountID, Client: d.Client}
	p.devices[d.ID] = replacement
	if p.validateSessionWork(ctx, d) == nil || p.validateSessionWork(ctx, replacement) == nil {
		t.Fatal("stale work accepted")
	}
	fresh, stop, err := p.startSessionWork(context.Background(), replacement)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	p.cancelSessionWork(d)
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("stale context still live")
	}
	if err = p.validateSessionWork(fresh, replacement); err != nil {
		t.Fatal("late cancellation retired new session")
	}
}

func TestMultipleDeviceChangesDoNotReopenRetiredSession(t *testing.T) {
	p, d := workFixture()
	ctx, finish, err := p.startSessionWork(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	defer finish()
	release, err := p.beginDeviceChange(context.Background(), d.AccountID, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	p.cancelSessionWork(d)
	release()
	if p.validateSessionWork(ctx, d) == nil {
		t.Fatal("stale work still valid")
	}
	if _, _, err = p.startSessionWork(context.Background(), d); !errors.Is(err, ErrDeviceDisconnected) {
		t.Fatal("retired generation reopened")
	}
}
