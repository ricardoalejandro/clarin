package whatsapp

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"log"
	"net"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	qrcode "github.com/skip2/go-qrcode"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

var (
	ErrDeviceConnectionFailed = errors.New("WhatsApp connection failed")
	ErrDeviceRelinkRequired   = errors.New("WhatsApp companion session unavailable")
)

type companionSource interface {
	GetDevice(context.Context, types.JID) (*store.Device, error)
	NewDevice() *store.Device
}

// A saved identity reserves this device. Only an explicit reset may clear it
// before a different companion can be registered against the same device.
func resolveCompanion(ctx context.Context, source companionSource, saved *string) (*store.Device, error) {
	if saved == nil || *saved == "" {
		return source.NewDevice(), nil
	}
	jid, err := types.ParseJID(*saved)
	if err != nil || jid.IsEmpty() {
		return nil, ErrDeviceRelinkRequired
	}
	device, err := source.GetDevice(ctx, jid)
	if err != nil {
		return nil, err // Storage failure is not proof of a missing session.
	}
	if device == nil || device.ID == nil {
		return nil, ErrDeviceRelinkRequired
	}
	return device, nil
}

func (instance *DeviceInstance) authenticated() bool {
	return instance.Client.IsLoggedIn() && instance.Client.IsConnected()
}

type deviceConnectionStore interface {
	UpdateStatus(context.Context, uuid.UUID, uuid.UUID, string) error
	UpdateQRCode(context.Context, uuid.UUID, uuid.UUID, string) error
}

func (instance *DeviceInstance) isRetired() bool {
	instance.mu.RLock()
	defer instance.mu.RUnlock()
	return instance.retired
}

func (instance *DeviceInstance) clearPairingLocked() {
	instance.QRCode = ""
	if instance.stopPairing != nil {
		close(instance.stopPairing)
		instance.stopPairing = nil
	}
}

// startDeviceConnection runs under the device lifecycle write lock. The QR
// listener and callbacks cannot race its publication or a failed dial's rollback.
func (p *DevicePool) startDeviceConnection(ctx context.Context, instance *DeviceInstance, repo deviceConnectionStore) error {
	p.mu.Lock()
	if p.shuttingDown {
		p.mu.Unlock()
		return ErrDeviceDisconnected
	}
	previous := p.devices[instance.ID]
	if previous != nil {
		previous.mu.Lock()
		previous.clearPairingLocked()
		previous.retired = true
		p.cancelSessionWork(previous)
		previous.Status = domain.DeviceStatusDisconnected
		previous.mu.Unlock()
	}
	p.devices[instance.ID] = instance
	p.mu.Unlock()
	if previous != nil {
		previous.Client.Disconnect()
	}

	err := repo.UpdateStatus(ctx, instance.AccountID, instance.ID, domain.DeviceStatusConnecting)
	if err == nil {
		p.hub.BroadcastDeviceStatus(instance.AccountID, instance.ID, domain.DeviceStatusConnecting, "")
		err = p.dialDevice(instance, repo)
	}
	if err == nil {
		return nil
	}

	// A request timeout must not leave either the persistent or visible state
	// stuck. Keep any previous paired session available for its next retry.
	_ = p.stopDeviceConnection(instance, repo)
	p.mu.Lock()
	if previous != nil {
		p.devices[instance.ID] = previous
	} else {
		delete(p.devices, instance.ID)
	}
	p.mu.Unlock()
	return err
}

func (p *DevicePool) dialDevice(instance *DeviceInstance, repo deviceConnectionStore) error {
	var qr <-chan whatsmeow.QRChannelItem
	var err error
	if instance.InitialPairing {
		qr, err = instance.Client.GetQRChannel(context.Background())
	}
	if err == nil {
		err = instance.Client.Connect()
	}
	if err != nil {
		// Avoid logging a provider URL, session contents or proxy credentials.
		class := "provider"
		var certificate *tls.CertificateVerificationError
		var network net.Error
		switch {
		case errors.As(err, &certificate):
			class = "tls"
		case errors.As(err, &network) && network.Timeout():
			class = "timeout"
		case errors.As(err, &network):
			class = "network"
		}
		log.Printf("[DevicePool] WhatsApp connection failed device=%s class=%s", instance.ID, class)
		return ErrDeviceConnectionFailed
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.shuttingDown {
		return ErrDeviceDisconnected
	}
	if qr != nil {
		done := make(chan struct{})
		instance.mu.Lock()
		instance.stopPairing = done
		instance.mu.Unlock()
		go p.handleQRChannel(instance, repo, qr, done)
	}
	return nil
}

// WhatsMeow suppresses Disconnected for permanent failures. Paired clients
// have no QR channel to catch them. Leave logout and recoverable network
// interruptions to their own handlers, preserving the companion on rejection.
func (p *DevicePool) handleTerminalConnectionEvent(instance *DeviceInstance, repo deviceConnectionStore, event any) bool {
	switch event.(type) {
	case *events.LoggedOut:
		return false
	case events.PermanentDisconnect:
	default:
		return false
	}
	lock := p.deviceLifecycleLock(instance.ID)
	lock.Lock()
	defer lock.Unlock()
	if p.GetDevice(instance.ID) != instance {
		return true
	}
	instance.mu.RLock()
	stopped := instance.retired || instance.Status == domain.DeviceStatusLoggedOut
	instance.mu.RUnlock()
	if !stopped {
		log.Printf("[DevicePool] WhatsApp connection stopped device=%s event=%T", instance.ID, event)
		_ = p.stopDeviceConnection(instance, repo)
	}
	return true
}

func (p *DevicePool) retireConnection(instance *DeviceInstance) {
	instance.mu.Lock()
	instance.clearPairingLocked()
	instance.Status = domain.DeviceStatusDisconnected
	instance.retired = true
	p.cancelSessionWork(instance)
	if instance.stopReconnect != nil {
		close(instance.stopReconnect)
		instance.stopReconnect = nil
	}
	instance.reconnecting = false
	instance.mu.Unlock()
}

func (p *DevicePool) stopDeviceConnection(instance *DeviceInstance, repo deviceConnectionStore) error {
	p.retireConnection(instance)
	instance.Client.Disconnect()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := repo.UpdateStatus(ctx, instance.AccountID, instance.ID, domain.DeviceStatusDisconnected)
	if err != nil {
		log.Printf("[DevicePool] Failed to persist disconnection device=%s", instance.ID)
	}
	p.hub.BroadcastDeviceStatus(instance.AccountID, instance.ID, domain.DeviceStatusDisconnected, "")
	return err
}

// WhatsMeow can close a channel without a final item, or stop producing
// events after a manual disconnect. Bound both the first QR and rotations.
func (p *DevicePool) handleQRChannel(instance *DeviceInstance, repo deviceConnectionStore, qr <-chan whatsmeow.QRChannelItem, done <-chan struct{}) {
	const wait = 30 * time.Second
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		var item whatsmeow.QRChannelItem
		select {
		case <-done:
			return
		case <-timer.C:
			item = whatsmeow.QRChannelTimeout
		case ev, ok := <-qr:
			if !ok {
				ev = whatsmeow.QRChannelTimeout
			}
			item = ev
		}
		if !p.applyPairingEvent(instance, repo, item) {
			return
		}
		switch item.Event {
		case whatsmeow.QRChannelEventCode:
			timer.Reset(item.Timeout + 5*time.Second)
		case "success":
			// PairSuccess precedes Connected. The QR has been consumed.
			qr = nil
			timer.Reset(wait)
		}
	}
}

func (p *DevicePool) applyPairingEvent(instance *DeviceInstance, repo deviceConnectionStore, item whatsmeow.QRChannelItem) bool {
	lock := p.deviceLifecycleLock(instance.ID)
	lock.Lock()
	defer lock.Unlock()
	if p.GetDevice(instance.ID) != instance {
		return false
	}
	instance.mu.RLock()
	pending := instance.stopPairing != nil && instance.Status == domain.DeviceStatusConnecting
	instance.mu.RUnlock()
	if !pending {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	switch item.Event {
	case whatsmeow.QRChannelEventCode:
		if qr, err := qrcode.Encode(item.Code, qrcode.Medium, 256); err == nil && item.Code != "" {
			code := "data:image/png;base64," + base64.StdEncoding.EncodeToString(qr)
			if err := repo.UpdateQRCode(ctx, instance.AccountID, instance.ID, code); err == nil {
				instance.mu.Lock()
				instance.QRCode = code
				instance.mu.Unlock()
				p.hub.BroadcastQRCode(instance.AccountID, instance.ID, code)
				return true
			}
		}
	case "success":
		if err := repo.UpdateStatus(ctx, instance.AccountID, instance.ID, domain.DeviceStatusConnecting); err == nil {
			instance.mu.Lock()
			instance.QRCode = ""
			instance.mu.Unlock()
			p.hub.BroadcastDeviceStatus(instance.AccountID, instance.ID, domain.DeviceStatusConnecting, "")
			return true
		}
	case "err-scanned-without-multidevice":
		return true // Nonterminal: WhatsMeow continues to offer the current QR.
	}
	// Timeouts, unsupported passkey requests and provider errors all require a
	// fresh attempt. Never persist or broadcast the raw provider payload.
	log.Printf("[QR] Pairing ended device=%s event=%q", instance.ID, item.Event)
	_ = p.stopDeviceConnection(instance, repo)
	return false
}
