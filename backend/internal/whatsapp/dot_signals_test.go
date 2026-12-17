package whatsapp

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"go.mau.fi/whatsmeow"
)

func TestDotReceiptsRequireExactConnectedSession(t *testing.T) {
	p, d, _ := newPairingFixture()
	d.Client = whatsmeow.NewClient(deletionTestStore(), nil)
	d.Status = domain.DeviceStatusConnected
	d.ReceiveMessages = true
	_, fp := d.companionIdentity()
	line := repository.DotDeliveryLine{AccountID: d.AccountID, DeviceID: d.ID, Fingerprint: fp}
	active := map[repository.DotDeliveryLine]bool{line: true}
	for _, invalid := range []repository.DotDeliveryLine{
		{AccountID: uuid.New(), DeviceID: d.ID, Fingerprint: fp},
		{AccountID: d.AccountID, DeviceID: uuid.New(), Fingerprint: fp},
		{AccountID: d.AccountID, DeviceID: d.ID, Fingerprint: "previous"},
	} {
		d.applyDotReceipts(active)
		if !d.dotReceipts {
			t.Fatal("active subscription did not enable delivery")
		}
		d.applyDotReceipts(map[repository.DotDeliveryLine]bool{invalid: true})
		if d.dotReceipts {
			t.Fatal("another identity retained delivery")
		}
	}
	d.applyDotReceipts(active)
	d.applyDotReceipts(nil)
	if d.dotReceipts {
		t.Fatal("missing subscription retained delivery")
	}
	d.applyDotReceipts(active)
	p.SetReceiveMessages(d.ID, false)
	if d.dotReceipts {
		t.Fatal("receiving disabled but forced delivery remained active")
	}
	p.SetReceiveMessages(d.ID, true)
	d.Status = domain.DeviceStatusDisconnected
	d.applyDotReceipts(active)
	if d.dotReceipts {
		t.Fatal("disconnected line enabled delivery")
	}
	d.Status = domain.DeviceStatusConnected
	d.retired = true
	d.applyDotReceipts(active)
	if d.dotReceipts {
		t.Fatal("retired client enabled delivery")
	}
}

func TestDotSignalRejectsForeignSessionAndBroadcast(t *testing.T) {
	p, d, _ := newPairingFixture()
	d.Client = whatsmeow.NewClient(deletionTestStore(), nil)
	_, fp := d.companionIdentity()
	ctx := context.Background()
	for _, id := range []string{"", "read-one"} {
		if err := p.SendDotSignal(ctx, uuid.New(), d.ID, fp, "12345@lid", id, true); !errors.Is(err, repository.ErrDeviceNotFound) {
			t.Fatal("foreign account", err)
		}
		if err := p.SendDotSignal(ctx, d.AccountID, d.ID, "previous", "12345@lid", id, true); !errors.Is(err, repository.ErrWhatsAppIdentitySessionChanged) {
			t.Fatal("stale pairing", err)
		}
		if err := p.SendDotSignal(ctx, d.AccountID, d.ID, fp, "status@broadcast", id, true); !errors.Is(err, ErrMCPDestinationUnverified) {
			t.Fatal("broadcast destination", err)
		}
		if err := p.SendDotSignal(ctx, d.AccountID, d.ID, fp, "12345@lid", id, true); !errors.Is(err, ErrDeviceDisconnected) {
			t.Fatal("disconnected client", err)
		}
	}
}
