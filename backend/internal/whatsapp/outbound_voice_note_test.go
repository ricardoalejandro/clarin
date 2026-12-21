package whatsapp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/storage"
	"go.mau.fi/whatsmeow"
)

func TestVoiceNoteEnvelopeAndReplyPersistence(t *testing.T) {
	for _, voice := range []bool{true, false} {
		media := &PreUploadedMedia{
			MediaType: domain.MessageTypeAudio, voiceNote: voice, FileLength: 6590,
			Audio: &preparedAudio{Mimetype: VoiceRecordingMIME, Seconds: 4, VoiceCompatible: true, Channels: 1},
		}
		for _, quote := range []*outboundMediaQuote{
			nil,
			{messageID: "group-quote", body: "hola", sender: "321@lid"},
			{messageID: "own-quote", body: "mensaje", sender: "123@s.whatsapp.net", isFromMe: true},
		} {
			msg, err := buildOutboundMediaMessage("", media)
			if err != nil {
				t.Fatal(err)
			}
			applyOutboundMediaQuote(msg, quote)
			var row domain.Message
			applyOutboundMediaDetails(&row, msg, quote)
			a := msg.GetAudioMessage()
			if a == nil || a.PTT == nil || a.GetPTT() != voice || a.GetMimetype() != VoiceRecordingMIME ||
				a.GetSeconds() != 4 || a.GetFileLength() != media.FileLength || msg.DocumentMessage != nil ||
				row.AudioPTT == nil || *row.AudioPTT != voice || row.MediaMimetype == nil || *row.MediaMimetype != a.GetMimetype() {
				t.Fatal("outgoing envelope and saved message disagree", voice)
			}
			info := a.GetContextInfo()
			if quote == nil {
				if info != nil || row.QuotedMessageID != nil {
					t.Fatal("unexpected quoted context")
				}
				continue
			}
			if info.GetStanzaID() != quote.messageID || info.GetParticipant() != quote.sender ||
				info.GetQuotedMessage().GetConversation() != quote.body ||
				row.QuotedMessageID == nil || *row.QuotedMessageID != quote.messageID ||
				row.QuotedSender == nil || *row.QuotedSender != quote.sender ||
				row.QuotedIsFromMe == nil || *row.QuotedIsFromMe != quote.isFromMe {
				t.Fatal("reply lost provider or local quote")
			}
		}
	}
}

func TestVoiceNoteSendRechecksStoredAudio(t *testing.T) {
	requireRecordingTools(t)
	ctx := t.Context()
	const tone = "sine=frequency=625:duration=0.25"
	stereo := syntheticRecording(t, tone, "-ac", "2", "-c:a", "libopus", "-f", "ogg")
	long := syntheticRecording(t, "anullsrc=r=8000:cl=mono", "-t", "603", "-c:a", "libopus", "-compression_level", "0", "-f", "ogg")
	mp3 := syntheticRecording(t, tone, "-c:a", "libmp3lame", "-f", "mp3")
	for _, tc := range []struct {
		data []byte
		code string
	}{
		{stereo, "audio_voice_invalid"},
		{long, "audio_too_long"},
		{mp3, "audio_voice_codec_unsupported"},
		{make([]byte, MaxVoiceRecordingBytes+1), "audio_too_large"},
		{[]byte("OggS fake OpusHead"), "audio_invalid"},
	} {
		_, err := prepareOutboundAudio(ctx, tc.data, uploadRecording)
		requireAudioCode(t, err, tc.code)
	}
	for _, data := range [][]byte{stereo, long} {
		if _, err := prepareOutboundAudio(ctx, data, uploadExistingVoice); err != nil {
			t.Fatal("capture restrictions leaked into historical forwards", err)
		}
	}
	if _, err := prepareOutboundAudio(ctx, mp3, uploadAttachment); err != nil {
		t.Fatal("normal attachment rejected", err)
	}
	_, err := prepareOutboundAudio(ctx, mp3, uploadExistingVoice)
	requireAudioCode(t, err, "audio_voice_codec_unsupported")
}

// Simulate object storage and stop at the real last-moment session guard.
// No WhatsApp upload or transport call can be issued by this fixture.
func TestVoiceNoteSendScopedHandoff(t *testing.T) {
	requireRecordingTools(t)
	account, user, device, chat, op := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	voice := syntheticRecording(t, "sine=frequency=625:duration=0.25", "-ac", "1", "-c:a", "libopus", "-f", "ogg")
	var downloads atomic.Int32
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("location") {
			fmt.Fprint(w, "<LocationConstraint>us-east-1</LocationConstraint>")
			return
		}
		if r.Method == "DELETE" {
			w.WriteHeader(204)
			return
		}
		if r.Method != "GET" || !strings.HasPrefix(r.URL.Path, "/synthetic/"+account.String()+"/uploads/") {
			return
		}
		downloads.Add(1)
		w.Header().Set("Content-Type", VoiceRecordingMIME)
		w.Header().Set("Last-Modified", "Mon, 01 Jun 2026 00:00:00 GMT")
		switch {
		case strings.HasSuffix(r.URL.Path, "too-large.ogg"):
			w.Header().Set("Content-Length", fmt.Sprint(MaxVoiceRecordingBytes+1))
		case strings.HasSuffix(r.URL.Path, "invalid.ogg"):
			fmt.Fprint(w, "not an audio")
		default:
			_, _ = w.Write(voice)
		}
	}))
	defer fake.Close()
	store, err := storage.New(storage.Config{Endpoint: strings.TrimPrefix(fake.URL, "http://"), Bucket: "synthetic", AccessKey: "synthetic", SecretKey: "synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	pool := DevicePool{storage: store, devices: map[uuid.UUID]*DeviceInstance{
		device: {ID: device, AccountID: account, Client: &whatsmeow.Client{}},
	}}
	held := context.WithValue(t.Context(), deviceLifecycleContextKey{}, device)
	handoffs := 0
	revoked := errors.New("synthetic logout before WhatsApp upload")
	revision := int64(9)
	actor := domain.MessageSendContext{
		AccountID: account, ChatID: chat, OperationID: &op, DeviceSessionFingerprint: "test-session", BindingRevision: &revision,
		Sender:                domain.MessageSender{UserID: &user, Origin: "manual"},
		BeforeProviderSend:    func(context.Context) error { handoffs++; return revoked },
		RecordProviderAttempt: func(context.Context, uuid.UUID, string) error { t.Fatal("unexpected delivery"); return revoked },
	}
	send := func(ctx context.Context, to, url string) error {
		t.Helper()
		msg, err := pool.SendVoiceNote(ctx, device, to, url, "quoted", "hello", "123@lid", false)
		if msg != nil || err == nil {
			t.Fatal("unconfirmed send published a message")
		}
		return err
	}
	direct, group := "123@s.whatsapp.net", "12345@g.us"
	base := mediaProxyPrefix + account.String() + "/uploads/"
	local := base + "voice.ogg"
	ctx := domain.WithMessageSendContext(held, actor)
	for _, url := range []string{"https://example.invalid" + local, local + "?media_preview=private",
		storage.MediaProxyURL(storage.PrivateObjectKey(account, "voice.ogg")),
		strings.Replace(local, account.String(), uuid.NewString(), 1)} {
		requireAudioCode(t, send(ctx, direct, url), "audio_voice_invalid")
	}
	for _, origin := range []string{"quick_reply", "campaign", "mcp", "whatsapp_external"} {
		other := actor
		other.Sender.Origin = origin
		requireAudioCode(t, send(domain.WithMessageSendContext(held, other), direct, local), "audio_voice_invalid")
	}
	requireAudioCode(t, send(ctx, "status@broadcast", local), "audio_voice_invalid")
	requireAudioCode(t, send(ctx, group, local), "audio_voice_invalid")
	grant := groupSendAuthorization{AccountID: account, DeviceID: device, ChatID: chat, JID: group, BindingRevision: revision}
	stale := grant
	stale.BindingRevision--
	requireAudioCode(t, send(context.WithValue(ctx, groupSendContextKey{}, stale), group, local), "audio_voice_invalid")
	if downloads.Load() != 0 {
		t.Fatal("unauthorized recording read from storage")
	}
	requireAudioCode(t, send(ctx, direct, base+"too-large.ogg"), "audio_voice_unavailable")
	requireAudioCode(t, send(ctx, direct, base+"invalid.ogg"), "audio_invalid")
	if handoffs != 0 {
		t.Fatal("invalid audio reached provider handoff")
	}
	for _, target := range []string{direct, "123@lid", group} {
		scoped := ctx
		if target == group {
			scoped = context.WithValue(ctx, groupSendContextKey{}, grant)
		}
		if err := send(scoped, target, local); !errors.Is(err, revoked) {
			t.Fatal("valid note did not reach final authorization", err)
		}
	}
	if handoffs != 3 || downloads.Load() != 5 {
		t.Fatal("expected one bounded download and one guard per valid recording", handoffs, downloads.Load())
	}
}
