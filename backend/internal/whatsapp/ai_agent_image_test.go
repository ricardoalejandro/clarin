package whatsapp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

func TestAIAgentQRMediaBoundToDelivery(t *testing.T) {
	hash := sha256.Sum256([]byte("demo"))
	u := agentUpload{account: uuid.New(), device: uuid.New(), chat: uuid.New(), asset: uuid.New(),
		session: "test-session", recipient: "12025550122@s.whatsapp.net", url: "/api/media/file/demo.png", digest: hash}
	media := PreUploadedMedia{agent: &u, MediaType: domain.MessageTypeImage, OriginalURL: u.url, FileSHA256: hash[:], Mimetype: "image/png"}
	actor := domain.MessageSendContext{AccountID: u.account, ChatID: u.chat, Sender: domain.MessageSender{Origin: "ai_bot"},
		DeviceSessionFingerprint: u.session, BeforeProviderSend: func(context.Context) error { t.Fatal("validation consumed the one-shot grant"); return nil }}
	with := func(a domain.MessageSendContext) context.Context {
		return domain.WithMessageSendContext(context.Background(), a)
	}
	if !u.valid(with(actor), u.device, u.recipient, &media) {
		t.Fatal("valid upload refused")
	}
	caption := "El taller será el miércoles."
	wire, err := buildOutboundMediaMessage(caption, &media)
	if err != nil || wire.GetImageMessage().GetCaption() != caption || wire.GetImageMessage().GetMimetype() != "image/png" ||
		!bytes.Equal(wire.GetImageMessage().GetFileSHA256(), hash[:]) || wire.GetConversation() != "" {
		t.Fatal("agent caption and picture must travel in a single image message")
	}
	tests := map[string]func(*domain.MessageSendContext, *PreUploadedMedia){
		"account":        func(a *domain.MessageSendContext, _ *PreUploadedMedia) { a.AccountID = uuid.New() },
		"chat":           func(a *domain.MessageSendContext, _ *PreUploadedMedia) { a.ChatID = uuid.New() },
		"session":        func(a *domain.MessageSendContext, _ *PreUploadedMedia) { a.DeviceSessionFingerprint = "new-session" },
		"user":           func(a *domain.MessageSendContext, _ *PreUploadedMedia) { a.Sender.Origin = "user" },
		"missing grant":  func(a *domain.MessageSendContext, _ *PreUploadedMedia) { a.BeforeProviderSend = nil },
		"different file": func(_ *domain.MessageSendContext, m *PreUploadedMedia) { m.FileSHA256 = []byte("other") },
		"different URL":  func(_ *domain.MessageSendContext, m *PreUploadedMedia) { m.OriginalURL += "/other" },
		"document":       func(_ *domain.MessageSendContext, m *PreUploadedMedia) { m.MediaType = domain.MessageTypeDocument },
	}
	for name, replace := range tests {
		t.Run(name, func(t *testing.T) {
			a, m := actor, media
			replace(&a, &m)
			if _, err := new(DevicePool).SendPreUploadedMediaMessage(with(a), u.device, u.recipient, caption, &m); !errors.Is(err, repository.ErrChatBindingChanged) {
				t.Fatalf("expected refusal before touching device, got %v", err)
			}
		})
	}
	if u.valid(with(actor), uuid.New(), u.recipient, &media) || u.valid(with(actor), u.device, "12025550123@s.whatsapp.net", &media) || u.valid(context.Background(), u.device, u.recipient, &media) {
		t.Fatal("another device, recipient or unscoped request reused the upload")
	}
}
