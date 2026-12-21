package whatsapp

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"go.mau.fi/whatsmeow"
)

func TestForwardUploadScopedToBatch(t *testing.T) {
	user, operation := uuid.New(), uuid.New()
	instance := &DeviceInstance{ID: uuid.New(), AccountID: uuid.New(), Client: whatsmeow.NewClient(deletionTestStore(), nil)}
	source := &domain.Message{ID: uuid.New(), AccountID: instance.AccountID, DeviceID: &instance.ID, ChatID: uuid.New()}
	actor := domain.MessageSendContext{AccountID: instance.AccountID, OperationID: &operation, Sender: domain.MessageSender{UserID: &user, Origin: "manual"}}
	var batch ForwardUpload
	calls := 0
	upload := func() (*PreUploadedMedia, error) {
		calls++
		return &PreUploadedMedia{URL: "https://invalid.example/synthetic", OriginalFilename: "shared"}, nil
	}
	prepare := func(actor domain.MessageSendContext, instance *DeviceInstance, source *domain.Message, mode, variant string) (*PreUploadedMedia, error) {
		ctx := domain.WithMessageSendContext(batch.WithContext(context.Background()), actor)
		return prepareForwardUpload(ctx, instance, source, mode, variant, upload)
	}
	for i := 0; i < 5; i++ {
		actor.ChatID = uuid.New()
		media, err := prepare(actor, instance, source, "copy", "original")
		if err != nil || media.OriginalFilename != "shared" {
			t.Fatalf("target %d: %v", i, err)
		}
		media.OriginalFilename = "only for one recipient"
	}
	if calls != 1 {
		t.Fatalf("uploads=%d", calls)
	}
	other := uuid.New()
	for _, tc := range []string{"session", "account", "device", "operation", "operator", "body", "variant", "mode", "no operation"} {
		t.Run(tc, func(t *testing.T) {
			a, s := actor, *source
			d := &DeviceInstance{ID: instance.ID, AccountID: instance.AccountID, Client: instance.Client}
			mode, variant := "copy", "original"
			switch tc {
			case "session":
				d.Client = whatsmeow.NewClient(deletionTestStore(), nil)
			case "account":
				d.AccountID = other
				a.AccountID = other
				s.AccountID = other
			case "device":
				d.ID = other
			case "operation":
				a.OperationID = &other
			case "operator":
				a.Sender.UserID = &other
			case "body":
				body := "changed"
				s.Body = &body
			case "variant":
				variant = "audio_document"
			case "mode":
				mode = "native"
			case "no operation":
				a.OperationID = nil
			}
			if media, err := prepare(a, d, &s, mode, variant); !errors.Is(err, errForwardUploadScope) || media != nil || calls != 1 {
				t.Fatal("invalid reuse", tc)
			}
		})
	}
	broken := errors.New("conversion failed")
	var failed ForwardUpload
	ctx := domain.WithMessageSendContext(failed.WithContext(context.Background()), actor)
	for i := 0; i < 5; i++ {
		if media, err := prepareForwardUpload(ctx, instance, source, "copy", "original", func() (*PreUploadedMedia, error) { calls++; return nil, broken }); media != nil || !errors.Is(err, broken) {
			t.Fatal("failure hidden")
		}
	}
	if calls != 2 {
		t.Fatal("multiplied retries after upload failed")
	}
}
