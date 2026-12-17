package whatsapp

import (
	"context"
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"go.mau.fi/whatsmeow/types"
)

// WhatsMeow sets the delivery mode on the entire client. This flag makes
// delivery visible without advertising the account as online or marking read.
func (d *DeviceInstance) setDotReceiptsLocked(on bool) {
	if d.dotReceipts != on {
		d.Client.SetForceActiveDeliveryReceipts(on)
		d.dotReceipts = on
	}
}

func (d *DeviceInstance) applyDotReceipts(lines map[repository.DotDeliveryLine]bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, fingerprint := d.companionIdentity()
	line := repository.DotDeliveryLine{AccountID: d.AccountID, DeviceID: d.ID, Fingerprint: fingerprint}
	d.setDotReceiptsLocked(d.Status == domain.DeviceStatusConnected && !d.retired &&
		d.ReceiveMessages && fingerprint != "" && lines[line])
}

// RunDotDeliveryReceipts refreshes the client setting on connection and
// periodically for configuration changes, revocation and expiry. No query is
// performed on the incoming message path. Failed lookups restore the default.
func (p *DevicePool) RunDotDeliveryReceipts(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		p.mu.RLock()
		devices := make([]*DeviceInstance, 0, len(p.devices))
		accounts := make([]uuid.UUID, 0, len(p.devices))
		for _, d := range p.devices {
			devices = append(devices, d)
			accounts = append(accounts, d.AccountID)
		}
		p.mu.RUnlock()
		var lines map[repository.DotDeliveryLine]bool
		if len(devices) > 0 && ctx.Err() == nil {
			query, cancel := context.WithTimeout(ctx, time.Second)
			var err error
			lines, err = p.repos.MCP.DotDeliveryLines(query, accounts)
			cancel()
			if err != nil && ctx.Err() == nil {
				log.Print("[MCP Events] delivery receipt settings unavailable")
			}
		}
		for _, d := range devices {
			d.applyDotReceipts(lines)
		}
		if ctx.Err() != nil {
			return
		}
		select {
		case <-ctx.Done():
		case <-p.dotReceiptsWake:
		case <-ticker.C:
		}
	}
}

// SendDotSignal accepts a destination taken from a verified event. A nonempty
// message ID requests one read receipt, otherwise this is a typing update.
func (p *DevicePool) SendDotSignal(ctx context.Context, accountID, deviceID uuid.UUID, fingerprint, jid, messageID string, composing bool) error {
	recipient, err := types.ParseJID(jid)
	if err != nil || recipient.User == "" || recipient.ToNonAD().String() != jid ||
		(recipient.Server != types.DefaultUserServer && recipient.Server != types.HiddenUserServer && recipient.Server != types.GroupServer) {
		return ErrMCPDestinationUnverified
	}
	instance := p.GetDevice(deviceID)
	if instance == nil || instance.AccountID != accountID || accountID == uuid.Nil {
		return repository.ErrDeviceNotFound
	}
	work, finish, err := p.startSessionWork(ctx, instance)
	if err != nil {
		return err
	}
	defer finish()
	if err = p.requirePeerIdentitySession(instance, fingerprint); err != nil {
		return err
	}
	if !instance.authenticated() {
		return ErrDeviceDisconnected
	}
	if recipient.Server == types.GroupServer {
		chat, err := p.repos.Chat.FindByDeviceJID(work, accountID, deviceID, jid)
		if err != nil {
			return err
		}
		if chat == nil {
			return ErrMCPDestinationUnverified
		}
		work, err = p.PrepareGroupSend(work, accountID, deviceID, chat.ID, jid, nil, false)
		if err != nil {
			return err
		}
	}
	// Keep the original generation and the device lease through the native
	// operation. Both helpers reuse this lease and enforce the group binding.
	batch, release, err := p.retainSessionBatch(work, instance)
	if err != nil {
		return err
	}
	defer release()
	if messageID != "" {
		return p.SendReadReceipt(batch, deviceID, jid, "", []string{messageID})
	}
	return p.SendChatPresence(batch, deviceID, jid, composing, "")
}
