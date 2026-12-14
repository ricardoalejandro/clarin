package whatsapp

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store"
)

// Once the deletion has committed, remove the client from the ordinary pool.
// The worker can still send Logout over its authenticated socket. Expire the
// handoff if another process claims the job or the queue is backed up.
func (p *DevicePool) holdForLogout(operationID uuid.UUID, client *whatsmeow.Client) bool {
	if operationID == uuid.Nil || client == nil || client.Store == nil || !client.IsLoggedIn() {
		return false
	}
	if c, ok := client.Store.Container.(*activeDeviceContainer); !ok || c == nil || c.revocationRecorded() {
		return false
	}
	return p.queueLogoutClient(operationID, client)
}

func (p *DevicePool) queueLogoutClient(operationID uuid.UUID, client *whatsmeow.Client) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.shuttingDown || p.logoutClients[operationID] != nil {
		return false
	}
	if p.logoutClients == nil {
		p.logoutClients = make(map[uuid.UUID]*whatsmeow.Client)
	}
	p.logoutClients[operationID] = client
	time.AfterFunc(15*time.Second, func() {
		if unused := p.takeLogoutClient(operationID); unused != nil {
			unused.Disconnect()
		}
	})
	return true
}

func (p *DevicePool) takeLogoutClient(operationID uuid.UUID) *whatsmeow.Client {
	p.mu.Lock()
	defer p.mu.Unlock()
	client := p.logoutClients[operationID]
	delete(p.logoutClients, operationID)
	return client
}

// Whatsmeow passes the Logout context to Store.Delete after receiving the
// remove-companion-device ACK. Delegate just this callback to the worker's
// guarded store. Never swap the live client's container while it is running.
type liveLogoutKey struct{}

type liveLogout struct {
	container  *activeDeviceContainer
	device     *store.Device
	checkpoint *deletionCheckpointContainer
}

func (p *DevicePool) logoutLiveDevice(ctx context.Context, job *repository.DeviceDeletion, device *store.Device, checkpoint *deletionCheckpointContainer, logout func(context.Context) error) error {
	if job == nil || device == nil || device.ID == nil || checkpoint == nil || checkpoint.job != job ||
		job.Phase != "pending" || job.JID == "" || device.ID.String() != job.JID ||
		job.Fingerprint == "" || deviceSessionFingerprint(device) != job.Fingerprint {
		return repository.ErrDeviceSessionConflict
	}
	container, ok := device.Container.(*activeDeviceContainer)
	if !ok || container == nil || container.DeviceContainer == nil || container.pool != p || container.accountID != job.AccountID || container.deviceID != job.DeviceID {
		return repository.ErrDeviceSessionConflict
	}
	defer checkpoint.stop()
	if err := ctx.Err(); err != nil {
		return err
	}
	guarded := context.WithValue(ctx, liveLogoutKey{}, &liveLogout{container, device, checkpoint})
	if err := logout(guarded); err != nil {
		// Preserve a storage error if the request was already acknowledged.
		select {
		case storeErr := <-checkpoint.removed:
			return storeErr
		default:
			return errors.Join(errDeletionLogout, err)
		}
	}
	// A nil return alone is not evidence. The checkpoint must be durable.
	select {
	case err := <-checkpoint.removed:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
