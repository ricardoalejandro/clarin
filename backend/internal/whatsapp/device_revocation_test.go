package whatsapp

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types/events"
)

func installRevocationClient(p *DevicePool, account, id uuid.UUID, device *store.Device) *DeviceInstance {
	c := newActiveDeviceContainer(p, account, id, device)
	device.Container = c
	d := &DeviceInstance{ID: id, AccountID: account, sessionContainer: c, Client: whatsmeow.NewClient(device, nil),
		JID: device.ID.String(), Status: domain.DeviceStatusConnected, reconnecting: true, stopReconnect: make(chan struct{})}
	p.devices[id] = d
	return d
}

func TestDeviceRevocationRequiresProviderEvidence(t *testing.T) {
	for _, tc := range []struct {
		event *events.LoggedOut
		want  bool
	}{
		{nil, false}, {&events.LoggedOut{}, false},
		{&events.LoggedOut{Reason: events.ConnectFailureLoggedOut}, true},
		{&events.LoggedOut{OnConnect: true, Reason: events.ConnectFailureLoggedOut}, true},
		{&events.LoggedOut{OnConnect: true, Reason: events.ConnectFailureServiceUnavailable}, false},
		{&events.LoggedOut{OnConnect: true, Reason: events.ConnectFailureTempBanned}, false},
	} {
		if got := isCompanionRevocation(tc.event); got != tc.want {
			t.Fatalf("unexpected revocation classification for %+v", tc.event)
		}
	}
	synctest.Test(t, func(t *testing.T) {
		p := &DevicePool{devices: make(map[uuid.UUID]*DeviceInstance)}
		d := installRevocationClient(p, uuid.New(), uuid.New(), deletionTestStore())
		p.handleLoggedOut(t.Context(), d, &events.LoggedOut{OnConnect: true, Reason: events.ConnectFailureServiceUnavailable})
		if d.isRetired() || d.sessionContainer.revocationRecorded() {
			t.Fatal("a transient outage revoked the device")
		}
		start := time.Now()
		if err := d.Client.Store.Delete(t.Context()); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
			t.Fatalf("standalone store removal was accepted or unbounded: %v", err)
		}
		if d.Client.Store.Deleted || d.sessionContainer.revocationRecorded() {
			t.Fatal("store removal alone became a remote checkpoint")
		}
	})
}

func TestDeviceRevocationOldEventCannotAffectNewGeneration(t *testing.T) {
	p := &DevicePool{devices: make(map[uuid.UUID]*DeviceInstance)}
	account, id := uuid.New(), uuid.New()
	old := installRevocationClient(p, account, id, deletionTestStore())
	originalJID, originalFP := old.companionIdentity()
	old.Client.Store.ID = nil // Simulate Whatsmeow wiping the store before dispatch.
	if jid, fp := old.companionIdentity(); jid == "" || fp == "" || jid != originalJID || fp != originalFP {
		t.Fatal("immutable companion identity was lost")
	}
	next := installRevocationClient(p, account, id, deletionTestStore())
	work, release, err := p.startSessionWork(t.Context(), next)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	p.handleLoggedOut(t.Context(), old, &events.LoggedOut{Reason: events.ConnectFailureLoggedOut})
	if !old.isRetired() || old.reconnecting || next.isRetired() || !next.reconnecting || next.Status != domain.DeviceStatusConnected || work.Err() != nil {
		t.Fatal("a late revocation affected the replacement or allowed the old client to reconnect")
	}
	if err = old.sessionContainer.DeleteDevice(t.Context(), old.Client.Store); !errors.Is(err, repository.ErrDeviceSessionConflict) {
		t.Fatal("a stale callback could erase a replacement store")
	}
}
