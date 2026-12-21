package whatsapp

import (
	"context"
	"errors"
	"sync"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

// ForwardUpload lives only for the duration of one new HTTP operation. It
// contains no source bytes, destination, caption, envelope or authorization.
// Every recipient still goes through the full preflight and handoff checks.
type ForwardUpload struct {
	once  sync.Once
	scope forwardUploadScope
	media PreUploadedMedia
	err   error
}

type forwardUploadKey struct{}

func (u *ForwardUpload) WithContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, forwardUploadKey{}, u)
}

type forwardUploadScope struct {
	account, device, user, operation uuid.UUID
	session, source, mode, variant   string
}

var errForwardUploadScope = errors.New("cambió el origen o la sesión del reenvío")

func prepareForwardUpload(ctx context.Context, instance *DeviceInstance, source *domain.Message, mode, variant string, upload func() (*PreUploadedMedia, error)) (*PreUploadedMedia, error) {
	batch, _ := ctx.Value(forwardUploadKey{}).(*ForwardUpload)
	if batch == nil {
		return upload()
	}
	if instance == nil || source == nil {
		return nil, errForwardUploadScope
	}
	actor, ok := domain.MessageSendContextFrom(ctx)
	_, session := instance.companionIdentity()
	if !ok || session == "" || actor.OperationID == nil || *actor.OperationID == uuid.Nil ||
		actor.AccountID != instance.AccountID || actor.Sender.UserID == nil || *actor.Sender.UserID == uuid.Nil ||
		actor.Sender.Origin != "manual" || source.AccountID != instance.AccountID {
		return nil, errForwardUploadScope
	}
	scope := forwardUploadScope{
		account: instance.AccountID, device: instance.ID, session: session, user: *actor.Sender.UserID, operation: *actor.OperationID,
		source: domain.MessageForwardFingerprint(source), mode: mode, variant: variant,
	}
	batch.once.Do(func() {
		batch.scope = scope
		media, err := upload()
		if err != nil {
			// One upload already includes bounded network retries. Do not multiply
			// a conversion failure or an outage by the destination count.
			batch.err = err
		} else if media == nil {
			batch.err = errors.New("archivo no disponible")
		} else {
			batch.media = *media
		}
	})
	if batch.scope != scope {
		return nil, errForwardUploadScope
	}
	if batch.err != nil {
		return nil, batch.err
	}
	// Filename and audio-document overrides are local to the new envelope.
	media := batch.media
	return &media, nil
}
