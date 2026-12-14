package whatsapp

import (
	"context"
	"crypto/subtle"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/util/keys"
)

// Compare the exact companion under the repository's row locks. A phone number
// alone cannot establish which session the administrator has unlinked.
func matchesUnlinkedSession(rawJID, fingerprint string, registrationID uint32, noisePrivate, identityPrivate []byte) bool {
	jid, err := types.ParseJID(rawJID)
	if err != nil || jid.Server != types.DefaultUserServer || jid.Device == 0 || jid.User == "" || jid.String() != rawJID ||
		len(noisePrivate) != 32 || len(identityPrivate) != 32 || fingerprint == "" {
		return false
	}
	current := deviceSessionFingerprint(&store.Device{
		ID: &jid, RegistrationID: registrationID,
		NoiseKey:    keys.NewKeyPairFromPrivateKey([32]byte(noisePrivate)),
		IdentityKey: keys.NewKeyPairFromPrivateKey([32]byte(identityPrivate)),
	})
	return subtle.ConstantTimeCompare([]byte(current), []byte(fingerprint)) == 1
}

// ConfirmUnlinkedDevice reconciles an administrator's manual revocation on the
// phone. It is never called by the worker or as a fallback to a failed Logout.
func (p *DevicePool) ConfirmUnlinkedDevice(ctx context.Context, accountID, deviceID, operationID, actorID uuid.UUID, attempts int) (*domain.DeviceDeletionResult, error) {
	lock := p.deviceLifecycleLock(deviceID)
	if !lock.TryLock() {
		return nil, repository.ErrDeviceDeletionChanged
	}
	defer lock.Unlock()
	if p.GetDevice(deviceID) != nil {
		return nil, repository.ErrDeviceSessionConflict
	}
	result, err := p.repos.Device.ConfirmUnlinkedDevice(ctx, accountID, deviceID, operationID, actorID, attempts,
		func(jid, fingerprint string, registrationID uint32, noise, identity []byte) bool {
			return matchesUnlinkedSession(jid, fingerprint, registrationID, noise, identity) && !p.hasAvailableSession(jid)
		})
	if err != nil {
		return nil, err
	}
	p.broadcastDeviceDeletion(accountID, result)
	return result, nil
}
