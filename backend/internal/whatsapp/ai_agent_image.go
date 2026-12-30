package whatsapp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"net/http"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"go.mau.fi/whatsmeow"
)

// Unlike campaign media, an agent upload is valid for exactly one bound
// conversation and session. Uploading bytes must not consume the one-shot
// provider send authorization. The normal send path uses it at the stanza.
type agentUpload struct {
	account, device, chat, asset uuid.UUID
	session, recipient, url      string
	digest                       [32]byte
}

func (u *agentUpload) valid(ctx context.Context, device uuid.UUID, recipient string, media *PreUploadedMedia) bool {
	actor, ok := domain.MessageSendContextFrom(ctx)
	return ok && actor.Sender.Origin == "ai_bot" && actor.BeforeProviderSend != nil &&
		u.account == actor.AccountID && u.device == device && u.chat == actor.ChatID && u.recipient == recipient &&
		u.session != "" && u.session == actor.DeviceSessionFingerprint && u.asset != uuid.Nil &&
		u.url == media.OriginalURL && media.MediaType == domain.MessageTypeImage && bytes.Equal(u.digest[:], media.FileSHA256)
}

func (p *DevicePool) UploadAgentImage(ctx context.Context, device uuid.UUID, recipient string, image repository.AIImage, url string, data []byte) (*PreUploadedMedia, error) {
	actor, ok := domain.MessageSendContextFrom(ctx)
	digest := sha256.Sum256(data)
	if !ok || actor.Sender.Origin != "ai_bot" || actor.BeforeProviderSend == nil || actor.ChatID == uuid.Nil || actor.AccountID != image.Account ||
		image.Asset == uuid.Nil || actor.DeviceSessionFingerprint == "" || url != "/api/media/file/"+image.ObjectKey() ||
		recipient == "" || len(data) == 0 || len(data) > domain.AIAgentImageBytes || int64(len(data)) != image.Size || http.DetectContentType(data) != image.MIME() || !bytes.Equal(digest[:], image.Digest) {
		return nil, repository.ErrChatBindingChanged
	}
	release, err := p.acquireDeviceOperation(ctx, actor.AccountID, device)
	if err != nil {
		return nil, err
	}
	defer release()
	p.mu.RLock()
	instance := p.devices[device]
	p.mu.RUnlock()
	if instance == nil || instance.Client == nil || instance.AccountID != actor.AccountID ||
		!instance.authenticated() || p.requirePeerIdentitySession(instance, actor.DeviceSessionFingerprint) != nil {
		return nil, repository.ErrChatBindingChanged
	}
	uploaded, err := instance.Client.Upload(ctx, data, whatsmeow.MediaImage)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(digest[:], uploaded.FileSHA256) {
		return nil, repository.ErrChatBindingChanged
	}
	return &PreUploadedMedia{
		URL: uploaded.URL, DirectPath: uploaded.DirectPath, MediaKey: uploaded.MediaKey,
		FileEncSHA256: uploaded.FileEncSHA256, FileSHA256: uploaded.FileSHA256, FileLength: uint64(len(data)),
		Mimetype: image.MIME(), MediaType: domain.MessageTypeImage, OriginalURL: url, OriginalMimetype: image.MIME(),
		agent: &agentUpload{account: actor.AccountID, device: device, chat: actor.ChatID, asset: image.Asset,
			session: actor.DeviceSessionFingerprint, recipient: recipient, url: url, digest: digest},
	}, nil
}
