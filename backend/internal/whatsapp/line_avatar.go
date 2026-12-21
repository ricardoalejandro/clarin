package whatsapp

import (
	"context"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
)

func lineAvatarJID(companion, fingerprint, ownPN, expected string) (types.JID, error) {
	jid, err := types.ParseJID(companion)
	if err != nil || jid.User == "" || jid.Server != types.DefaultUserServer || jid.ToNonAD().String() != ownPN || expected == "" || fingerprint != expected {
		return types.EmptyJID, repository.ErrWhatsAppIdentitySessionChanged
	}
	return jid.ToNonAD(), nil
}

// LineAvatarPreview shares a single thumbnail across visible outgoing voice
// notes on this companion. The session itself determines the lookup target.
func (p *DevicePool) LineAvatarPreview(ctx context.Context, accountID, deviceID uuid.UUID, ownPN, expected string) ([]byte, error) {
	instance, err := p.reportDevice(accountID, deviceID)
	if err != nil {
		return nil, ErrDeviceDisconnected
	}
	work, finish, err := p.startSessionWork(ctx, instance)
	if err != nil {
		return nil, err
	}
	defer finish()
	companion, fingerprint := instance.companionIdentity()
	jid, err := lineAvatarJID(companion, fingerprint, ownPN, expected)
	if err != nil {
		return nil, err
	}
	key := "line|" + accountID.String() + "|" + deviceID.String() + "|" + ownPN + "|" + fingerprint
	data, err := groupMemberPhotos.load(work, key, true, func() ([]byte, error) {
		if err := p.validateSessionWork(work, instance); err != nil {
			return nil, err
		}
		data, err := fetchProfilePhoto(work, instance, jid, whatsmeow.GetProfilePictureParams{Preview: true})
		if changed := p.validateSessionWork(work, instance); changed != nil {
			return nil, changed
		}
		return data, err
	})
	if current, check := p.reportDevice(accountID, deviceID); check != nil || current != instance {
		return nil, ErrDeviceDisconnected
	}
	if changed := p.validateSessionWork(work, instance); changed != nil {
		return nil, changed
	}
	return data, err
}
