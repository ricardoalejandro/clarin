package whatsapp

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func TestPrivateAudioReception(t *testing.T) {
	if audioMessagePreview(nil) != "🎵 Audio" {
		t.Fatal("unknown PTT must not be presented as a voice note")
	}
	for _, test := range []struct {
		name         string
		ptt          bool
		downloadFail bool
		preview      string
	}{
		{"voice note", true, false, "🎙️ Nota de voz"},
		{"audio attachment", false, false, "🎵 Audio"},
		{"unavailable voice note", true, true, "🎙️ Nota de voz"},
	} {
		t.Run(test.name, func(t *testing.T) {
			audio := &waE2E.AudioMessage{
				PTT: proto.Bool(test.ptt), Mimetype: proto.String("audio/ogg; codecs=opus"),
				Seconds: proto.Uint32(3), FileLength: proto.Uint64(4096),
				// Privacy on the quoted note must not block a new, ordinary reply.
				ContextInfo: &waE2E.ContextInfo{QuotedMessage: &waE2E.Message{
					AudioMessage: &waE2E.AudioMessage{ViewOnce: proto.Bool(true)},
				}},
			}
			event := (&events.Message{RawMessage: &waE2E.Message{AudioMessage: audio}}).UnwrapRaw()
			asset := uuid.New()
			item := &storedMediaResult{AssetID: &asset, URL: "/api/media/file/test/voice.ogg", SizeBytes: 4096}
			calls := 0
			received, stored := receivePrivateAudio(event, func() (*storedMediaResult, error) {
				calls++
				if test.downloadFail {
					return item, errors.New("download incomplete")
				}
				return item, nil
			})
			if calls != 1 || received.IsViewOnce || received.Message.GetAudioMessage() != audio {
				t.Fatal("ordinary audio was blocked or changed")
			}
			if (!test.downloadFail && stored != item) || (test.downloadFail && stored != nil) {
				t.Fatal("stored media does not match download outcome")
			}
			msg := &domain.Message{}
			applyProviderEventForwarding(msg, received)
			if msg.AudioPTT == nil || *msg.AudioPTT != test.ptt {
				t.Fatal("voice and attachment semantics were lost on receipt")
			}
			if got := audioMessagePreview(msg.AudioPTT); got != test.preview {
				t.Fatalf("unexpected inbox preview %q", got)
			}
		})
	}
}

func TestPrivateAudioListenOnceNeverDownloads(t *testing.T) {
	inner := &waE2E.Message{AudioMessage: &waE2E.AudioMessage{
		PTT: proto.Bool(true), Mimetype: proto.String("audio/ogg; codecs=opus"),
		FileLength: proto.Uint64(4096), DirectPath: proto.String("/synthetic-voice"),
	}}
	wrap := &waE2E.FutureProofMessage{Message: inner}
	extension := &waE2E.Message{ViewOnceMessageV2Extension: wrap}
	for name, event := range map[string]*events.Message{
		"v1":                  (&events.Message{RawMessage: &waE2E.Message{ViewOnceMessage: wrap}}).UnwrapRaw(),
		"v2":                  (&events.Message{RawMessage: &waE2E.Message{ViewOnceMessageV2: wrap}}).UnwrapRaw(),
		"v2 extension":        (&events.Message{RawMessage: extension}).UnwrapRaw(),
		"v1 flag only":        {Message: inner, IsViewOnce: true},
		"v2 flag only":        {Message: inner, IsViewOnceV2: true},
		"extension flag only": {Message: inner, IsViewOnceV2Extension: true},
		"raw wrapper only": {Message: inner, RawMessage: &waE2E.Message{
			DeviceSentMessage: &waE2E.DeviceSentMessage{Message: extension},
		}},
		"audio flag only": {Message: &waE2E.Message{AudioMessage: &waE2E.AudioMessage{
			PTT: proto.Bool(true), ViewOnce: proto.Bool(true),
		}}},
		"raw audio flag only": {Message: inner, RawMessage: &waE2E.Message{AudioMessage: &waE2E.AudioMessage{
			PTT: proto.Bool(true), ViewOnce: proto.Bool(true),
		}}},
	} {
		t.Run(name, func(t *testing.T) {
			before := event.IsViewOnce
			received, stored := receivePrivateAudio(event, func() (*storedMediaResult, error) {
				t.Fatal("listen-once audio reached the provider or storage")
				return nil, nil
			})
			if stored != nil || !received.IsViewOnce || event.IsViewOnce != before {
				t.Fatal("expected a private placeholder without altering the shared event")
			}
			msg := &domain.Message{IsViewOnce: received.IsViewOnce}
			applyProviderEventForwarding(msg, received)
			if !msg.IsViewOnce || msg.AudioPTT == nil || !*msg.AudioPTT {
				t.Fatal("listen-once voice classification was lost")
			}
			if got := audioMessagePreview(msg.AudioPTT); got != "🎙️ Nota de voz" {
				t.Fatalf("listen-once preview must be generic, got %q", got)
			}
		})
	}
}
