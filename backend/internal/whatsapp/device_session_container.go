package whatsapp

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
)

type deviceLifecycleContextKey struct{}
type resetLogoutKey struct{}
type companionSnapshot struct{ jid, fingerprint string }

// Normal clients also erase their store on confirmed remote revocation. They
// must not bypass a pending deletion's durable checkpoint after it commits.
type activeDeviceContainer struct {
	store.DeviceContainer
	pool                *DevicePool
	accountID, deviceID uuid.UUID
	device              *store.Device
	identity            atomic.Pointer[companionSnapshot]
	paired              atomic.Bool
	revocation          chan struct{}
	confirmed           sync.Once
}

func newActiveDeviceContainer(p *DevicePool, accountID, deviceID uuid.UUID, device *store.Device) *activeDeviceContainer {
	c := &activeDeviceContainer{DeviceContainer: device.Container, pool: p, accountID: accountID, deviceID: deviceID, device: device, revocation: make(chan struct{})}
	c.paired.Store(device.ID != nil)
	c.captureIdentity(device)
	device.LIDs = &scopedLIDs{session: c}
	return c
}

// Whatsmeow zeroes ID, LID and all sub-stores immediately after DeleteDevice.
// Never derive a late provider event's identity from those mutable fields.
func (c *activeDeviceContainer) captureIdentity(device *store.Device) {
	if fingerprint := deviceSessionFingerprint(device); fingerprint != "" {
		c.identity.CompareAndSwap(nil, &companionSnapshot{device.ID.String(), fingerprint})
	}
}

func (d *DeviceInstance) companionIdentity() (string, string) {
	if d == nil || d.Client == nil || d.Client.Store == nil {
		return "", ""
	}
	if c := d.sessionContainer; c != nil {
		if s := c.identity.Load(); s != nil && c.device == d.Client.Store && c.deviceID == d.ID && c.accountID == d.AccountID {
			return s.jid, s.fingerprint
		}
		return "", ""
	}
	// Only standalone clients without a managed SQLStore use this fallback.
	if fp := deviceSessionFingerprint(d.Client.Store); fp != "" {
		return d.Client.Store.ID.String(), fp
	}
	return "", ""
}

type pairedSessionRepository interface {
	WithSessionReservation(context.Context, uuid.UUID, uuid.UUID, string, func(context.Context) error) error
	RememberPairedSession(context.Context, uuid.UUID, uuid.UUID, string) error
}

func savePairedDevice(ctx context.Context, repo pairedSessionRepository, container store.DeviceContainer, accountID, deviceID uuid.UUID, device *store.Device) error {
	return repo.WithSessionReservation(ctx, accountID, deviceID, device.ID.String(), func(ctx context.Context) error {
		if err := repo.RememberPairedSession(ctx, accountID, deviceID, device.ID.String()); err != nil {
			return err
		}
		// During the first Save, SQLStore initializes the per-device stores
		// and installs its own container. Restore the guarded wrapper before
		// the reservation is released, even if the initial insert failed.
		if active, ok := device.Container.(*activeDeviceContainer); ok && !device.Initialized {
			defer func() {
				device.Container = active
				device.LIDs = &scopedLIDs{session: active}
				guardHistoryContacts(device)
			}()
		}
		return container.PutDevice(ctx, device)
	})
}

func (c *activeDeviceContainer) PutDevice(ctx context.Context, device *store.Device) error {
	if device == nil || c.revocationRecorded() {
		return repository.ErrDeviceSessionConflict
	}
	release, err := c.pool.acquireDeviceOperation(ctx, c.accountID, c.deviceID)
	if err != nil {
		return err
	}
	defer release()
	// A delayed scan from a canceled challenge must not bind the next attempt.
	current := c.pool.GetDevice(c.deviceID)
	if current == nil || current.AccountID != c.accountID || current.isRetired() || current.Client == nil || current.Client.Store != device || device.ID == nil {
		return repository.ErrDeviceSessionConflict
	}
	if err := savePairedDevice(ctx, c.pool.repos.Device, c.DeviceContainer, c.accountID, c.deviceID, device); err != nil {
		return err
	}
	c.captureIdentity(device)
	return nil
}

// SQLStore deletes by JID only. Check both keys and the registration before
// allowing a callback to erase anything, under the shared JID reservation.
func (c *activeDeviceContainer) withExactSession(ctx context.Context, s *companionSnapshot, action func(context.Context) error) error {
	jid, err := types.ParseJID(s.jid)
	if err != nil || jid.Device == 0 || s.fingerprint == "" {
		return repository.ErrDeviceSessionConflict
	}
	return c.pool.repos.Device.WithSessionReservation(ctx, c.accountID, c.deviceID, s.jid, func(ctx context.Context) error {
		current, err := c.pool.store.GetDevice(ctx, jid)
		if err != nil {
			return err
		}
		if deviceSessionFingerprint(current) != s.fingerprint {
			return repository.ErrDeviceSessionConflict
		}
		return action(ctx)
	})
}

func (c *activeDeviceContainer) DeleteDevice(ctx context.Context, device *store.Device) error {
	if live, ok := ctx.Value(liveLogoutKey{}).(*liveLogout); ok {
		if live.container != c || live.device != device || device == nil || device.Container != c {
			return repository.ErrDeviceSessionConflict
		}
		return live.checkpoint.DeleteDevice(ctx, device)
	}
	s := c.identity.Load()
	if s == nil || device == nil || device != c.device || device.Container != c {
		return repository.ErrDeviceSessionConflict
	}
	instance := c.pool.GetDevice(c.deviceID)
	if instance == nil || instance.sessionContainer != c || instance.AccountID != c.accountID {
		return repository.ErrDeviceSessionConflict
	}
	reset, _ := ctx.Value(resetLogoutKey{}).(*store.Device)
	if reset != device {
		c.pool.cancelSessionWork(instance)
		// On a paired socket, LoggedOut and Store.Delete arrive concurrently.
		// Only allow store removal after the matching event was persisted.
		// A failed initial pairing can roll back its own store, but constitutes
		// no evidence of remote logout (Whatsmeow pair.go).
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if c.paired.Load() {
			select {
			case <-c.revocation:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		gate := c.pool.deviceLifecycleLock(c.deviceID)
		if err := gate.lockContext(ctx); err != nil {
			return err
		}
		defer gate.Unlock()
	} else if held, _ := ctx.Value(deviceLifecycleContextKey{}).(uuid.UUID); held != c.deviceID {
		return repository.ErrDeviceSessionConflict
	}
	if c.pool.GetDevice(c.deviceID) != instance || deviceSessionFingerprint(device) != s.fingerprint {
		return repository.ErrDeviceSessionConflict
	}
	return c.withExactSession(ctx, s, func(ctx context.Context) error {
		if reset == device {
			if err := c.pool.repos.Device.RecordCompanionLogout(ctx, c.accountID, c.deviceID, s.jid, s.fingerprint); err != nil {
				return err
			}
		}
		return c.DeviceContainer.DeleteDevice(ctx, device)
	})
}
