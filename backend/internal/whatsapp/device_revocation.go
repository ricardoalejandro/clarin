package whatsapp

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/ws"
	"go.mau.fi/whatsmeow/types/events"
)

// Accept only the two LoggedOut paths emitted by the pinned Whatsmeow
// client. A disconnect, a failed login or a Store.Delete alone is not proof.
func isCompanionRevocation(evt *events.LoggedOut) bool {
	return evt != nil && (evt.Reason == events.ConnectFailureLoggedOut || (evt.OnConnect && evt.Reason.IsLoggedOut()))
}

func (c *activeDeviceContainer) revocationRecorded() bool {
	if c == nil {
		return false
	}
	select {
	case <-c.revocation:
		return true
	default:
		return false
	}
}

func (d *DeviceInstance) stopRevokedSession() uuid.UUID {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.revocationOperationID == uuid.Nil {
		d.Status = domain.DeviceStatusLoggedOut
		d.JID = ""
	}
	d.retired = true
	d.clearPairingLocked()
	d.reconnecting = false
	if d.stopReconnect != nil {
		close(d.stopReconnect)
		d.stopReconnect = nil
	}
	return d.revocationOperationID
}

func (p *DevicePool) handleLoggedOut(ctx context.Context, d *DeviceInstance, evt *events.LoggedOut) {
	if !isCompanionRevocation(evt) || d == nil || d.sessionContainer == nil || d.sessionContainer.pool != p {
		return
	}
	c := d.sessionContainer
	jid, fp := d.companionIdentity()
	if jid == "" || fp == "" {
		return
	}
	// Stop only this generation, before waiting for a writer or a slow batch.
	p.cancelSessionWork(d)
	d.stopRevokedSession()
	gate := p.deviceLifecycleLock(d.ID)
	gate.Lock()
	defer gate.Unlock()
	current := p.GetDevice(d.ID)
	if current != nil && current != d {
		return // A replacement client cannot inherit the old event.
	}
	// A concurrent Connected callback may have completed while we waited.
	op := d.stopRevokedSession()
	p.cancelSessionWork(d)
	if current == nil && op == uuid.Nil {
		return // Retired without a deletion, e.g. by a reset.
	}
	if c.revocationRecorded() {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if op == uuid.Nil {
		// COMMIT can succeed even when the HTTP process did not get the
		// acknowledgment. Detect a committed operation before waiting for a
		// worker's JID reservation. The write below still compares all keys.
		pending, err := p.repos.Device.PendingDeletion(ctx, d.AccountID, d.ID)
		if err != nil {
			log.Printf("[Device] cannot check pending logout account=%s device=%s", d.AccountID, d.ID)
			return
		}
		if pending != nil {
			op = pending.OperationID
		}
	}
	var err error
	if op != uuid.Nil {
		err = p.repos.Device.ReconcileDeletionRevocation(ctx, d.AccountID, d.ID, op, jid, fp)
	} else {
		err = c.withExactSession(ctx, c.identity.Load(), func(ctx context.Context) error {
			return p.repos.Device.RecordCompanionLogout(ctx, d.AccountID, d.ID, jid, fp)
		})
	}
	if err != nil {
		if !errors.Is(err, repository.ErrDeviceDeletionChanged) {
			log.Printf("[Device] cannot persist remote logout account=%s device=%s", d.AccountID, d.ID)
		}
		return
	}
	// A pending deletion owns the local cleanup. The active store callback
	// rechecks membership after waking and cannot bypass the worker.
	c.confirmed.Do(func() { close(c.revocation) })
	if op != uuid.Nil && current == d {
		p.suspendDeletedDevice(d.ID, op)
	}
	if p.hub != nil {
		if op == uuid.Nil {
			p.hub.TryBroadcast(&ws.Message{AccountID: d.AccountID.String(), Event: ws.EventDeviceStatus, Data: map[string]any{"device_id": d.ID.String(), "status": domain.DeviceStatusLoggedOut, "qr_code": ""}})
		} else if pending, err := p.repos.Device.PendingDeletion(ctx, d.AccountID, d.ID); err == nil && pending != nil && pending.OperationID == op {
			p.broadcastDeviceDeletion(d.AccountID, pending)
		}
	}
}
