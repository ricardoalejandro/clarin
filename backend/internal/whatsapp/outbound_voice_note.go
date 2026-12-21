package whatsapp

import (
	"context"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/storage"
	"go.mau.fi/whatsmeow/types"
)

// Only new microphone recordings have the capture limits. Existing voice
// notes may be longer or stereo and keep the original forward/copy rules.
type audioUploadMode uint8

const (
	uploadAttachment audioUploadMode = iota
	uploadExistingVoice
	uploadRecording
)

func (p *DevicePool) loadVoiceNote(ctx context.Context, accountID uuid.UUID, raw string) ([]byte, string, error) {
	key, stored, err := mediaStorageObjectKey(raw, "", "", "", accountID)
	actor, ok := domain.MessageSendContextFrom(ctx)
	if err != nil || !stored || !ok || actor.AccountID != accountID ||
		storage.IsProtectedMediaObjectKey(key) || storage.MediaProxyURL(key) != raw {
		return nil, "", audioPreparationError("audio_voice_invalid", "La grabación no corresponde a esta cuenta.")
	}
	data, mime, err := p.loadStoredMediaForUpload(ctx, key, MaxVoiceRecordingBytes)
	if err != nil {
		return nil, "", audioPreparationError("audio_voice_unavailable", "No se pudo leer la grabación. Verifica que esté disponible y no supere los 16 MB.")
	}
	return data, mime, nil
}

func prepareOutboundAudio(ctx context.Context, data []byte, mode audioUploadMode) (*preparedAudio, error) {
	if mode == uploadRecording && len(data) > MaxVoiceRecordingBytes {
		return nil, audioPreparationError("audio_too_large", "La nota de voz supera los 16 MB.")
	}
	audio, err := prepareAudioForUpload(ctx, data)
	if err != nil {
		return nil, err
	}
	if mode != uploadAttachment && !audio.VoiceCompatible {
		return nil, audioPreparationError("audio_voice_codec_unsupported", "Esta nota de voz no tiene un formato Opus compatible. Elige enviar una copia como archivo adjunto.")
	}
	if mode == uploadRecording && audio.Channels != 1 {
		return nil, audioPreparationError("audio_voice_invalid", "La grabación debe ser mono. Vuelve a grabar la nota de voz.")
	}
	if mode == uploadRecording && audio.Seconds > MaxVoiceRecordingSeconds {
		return nil, audioPreparationError("audio_too_long", "Las notas de voz pueden durar hasta 10 minutos.")
	}
	return audio, nil
}

// SendVoiceNote is reserved for the authenticated Chats queue. Reuse the
// ordinary media handoff, quote and receipt paths, including the single
// operation/stanza used to reconcile sends after a transport interruption.
func (p *DevicePool) SendVoiceNote(ctx context.Context, deviceID uuid.UUID, to, mediaURL, quotedID, quotedBody, quotedSender string, quotedIsFromMe bool) (*domain.Message, error) {
	actor, ok := domain.MessageSendContextFrom(ctx)
	recipient, err := types.ParseJID(to)
	if !ok || actor.Sender.Origin != "manual" || actor.Sender.UserID == nil || *actor.Sender.UserID == uuid.Nil ||
		actor.AccountID == uuid.Nil || actor.ChatID == uuid.Nil || actor.OperationID == nil || *actor.OperationID == uuid.Nil ||
		actor.BeforeProviderSend == nil || actor.RecordProviderAttempt == nil || actor.DeviceSessionFingerprint == "" ||
		err != nil || recipient.User == "" || (recipient.Server != types.DefaultUserServer && recipient.Server != types.HiddenUserServer && recipient.Server != types.GroupServer) {
		return nil, audioPreparationError("audio_voice_invalid", "Revisa la conversación antes de enviar la nota de voz.")
	}
	if recipient.Server == types.GroupServer {
		group, ok := ctx.Value(groupSendContextKey{}).(groupSendAuthorization)
		if !ok || group.AccountID != actor.AccountID || group.DeviceID != deviceID ||
			group.ChatID != actor.ChatID || group.JID != to || actor.BindingRevision == nil || group.BindingRevision != *actor.BindingRevision {
			return nil, audioPreparationError("audio_voice_invalid", "Revisa el grupo antes de enviar la nota de voz.")
		}
	}
	media, err := p.uploadMedia(ctx, deviceID, mediaURL, domain.MessageTypeAudio, uploadRecording)
	if err != nil {
		return nil, err
	}
	if quotedID != "" {
		return p.SendPreUploadedMediaReplyMessage(ctx, deviceID, to, "", media, quotedID, quotedBody, quotedSender, quotedIsFromMe)
	}
	return p.SendPreUploadedMediaMessage(ctx, deviceID, to, "", media)
}
