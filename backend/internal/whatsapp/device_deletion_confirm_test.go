package whatsapp

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"go.mau.fi/whatsmeow/types"
)

func TestConfirmUnlinkedRequiresMatchingCompanion(t *testing.T) {
	d := deletionTestStore()
	raw, fp := d.ID.String(), deviceSessionFingerprint(d)
	n, k := d.NoiseKey.Priv[:], d.IdentityKey.Priv[:]
	other := deletionTestStore()
	if !matchesUnlinkedSession(raw, fp, d.RegistrationID, n, k) {
		t.Fatal("refused original companion")
	}
	if matchesUnlinkedSession(raw, "", d.RegistrationID, n, k) ||
		matchesUnlinkedSession(raw, fp, d.RegistrationID+1, n, k) ||
		matchesUnlinkedSession(raw, fp, d.RegistrationID, n, other.IdentityKey.Priv[:]) ||
		matchesUnlinkedSession(raw, fp, d.RegistrationID, other.NoiseKey.Priv[:], k) ||
		matchesUnlinkedSession(raw, fp, d.RegistrationID, n[:30], k) ||
		matchesUnlinkedSession(raw, fp, d.RegistrationID, n, nil) ||
		matchesUnlinkedSession(types.NewADJID(d.ID.User, 0, 8).String(), fp, d.RegistrationID, n, k) ||
		matchesUnlinkedSession(d.ID.ToNonAD().String(), fp, d.RegistrationID, n, k) {
		t.Fatal("accepted an incomplete or different session")
	}
}

func TestConfirmUnlinkedRefusesBusyOrInMemoryDevice(t *testing.T) {
	id := uuid.New()
	p := &DevicePool{devices: map[uuid.UUID]*DeviceInstance{id: {ID: id}}}
	confirm := func() error {
		_, err := p.ConfirmUnlinkedDevice(context.Background(), uuid.New(), id, uuid.New(), uuid.New(), domain.MaxAutomaticDeletionAttempts)
		return err
	}
	if !errors.Is(confirm(), repository.ErrDeviceSessionConflict) {
		t.Fatal("accepted live device")
	}
	lock := p.deviceLifecycleLock(id)
	lock.Lock()
	defer lock.Unlock()
	if !errors.Is(confirm(), repository.ErrDeviceDeletionChanged) {
		t.Fatal("did not refuse busy device")
	}
}
