package whatsapp

import (
	"github.com/naperu/clarin/internal/domain"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

// Inspect only the envelope of this message, never a quote. WhatsMeow unwraps
// known combinations before dispatch, but history and edits can retain wrappers
// in a different order. A malformed chain must never become downloadable.
type providerEnvelope struct {
	content                            *waE2E.Message
	once, spoiler, bot, edit           bool
	invoke, groupMention, audioSticker bool
}

func inspectEnvelope(message *waE2E.Message) providerEnvelope {
	var env providerEnvelope
	for depth := 0; message != nil && depth < 16; depth++ {
		env.once = env.once || message.GetImageMessage().GetViewOnce() || message.GetVideoMessage().GetViewOnce() ||
			message.GetAudioMessage().GetViewOnce() || message.GetExtendedTextMessage().GetViewOnce()
		switch {
		case message.ViewOnceMessage != nil:
			env.once, message = true, message.ViewOnceMessage.Message
		case message.ViewOnceMessageV2 != nil:
			env.once, message = true, message.ViewOnceMessageV2.Message
		case message.ViewOnceMessageV2Extension != nil:
			env.once, message = true, message.ViewOnceMessageV2Extension.Message
		case message.SpoilerMessage != nil:
			env.spoiler, message = true, message.SpoilerMessage.Message
		case message.BotForwardedMessage != nil:
			env.bot, message = true, message.BotForwardedMessage.Message
		case message.BotInvokeMessage != nil:
			env.invoke, message = true, message.BotInvokeMessage.Message
		case message.GroupMentionedMessage != nil:
			env.groupMention, message = true, message.GroupMentionedMessage.Message
		case message.AudioStickerMessage != nil:
			env.audioSticker, message = true, message.AudioStickerMessage.Message
		case message.LottieStickerMessage != nil:
			message = message.LottieStickerMessage.Message
		case message.DeviceSentMessage != nil:
			message = message.DeviceSentMessage.Message
		case message.EphemeralMessage != nil:
			message = message.EphemeralMessage.Message
		case message.EditedMessage != nil:
			env.edit, message = true, message.EditedMessage.Message
		case message.DocumentWithCaptionMessage != nil:
			message = message.DocumentWithCaptionMessage.Message
		default:
			env.content = message
			env.spoiler = env.spoiler || message.GetImageMessage().GetContextInfo().GetIsSpoiler() ||
				message.GetVideoMessage().GetContextInfo().GetIsSpoiler() || message.GetExtendedTextMessage().GetContextInfo().GetIsSpoiler() ||
				message.GetAudioMessage().GetContextInfo().GetIsSpoiler() || message.GetDocumentMessage().GetContextInfo().GetIsSpoiler() ||
				message.GetStickerMessage().GetContextInfo().GetIsSpoiler()
			return env
		}
	}
	if message != nil {
		env.spoiler = true
	}
	return env
}

func (env providerEnvelope) protected() bool { return env.once || env.spoiler }

const spoilerPlaceholder = "Contenido oculto · Ábrelo en WhatsApp"

func privatePlaceholder(message *waE2E.Message) messageContentResult {
	r := messageContentResult{IsViewOnce: true, MessageType: domain.MessageTypeImage}
	switch {
	case message.GetAudioMessage() != nil:
		r.MessageType = domain.MessageTypeAudio
	case message.GetVideoMessage() != nil:
		r.MessageType = domain.MessageTypeVideo
	case message.GetDocumentMessage() != nil:
		r.MessageType = domain.MessageTypeDocument
	}
	return r
}

// Project a local event before dispatching reactions, previews, CRM or storage.
// Only the media kind and voice-note distinction survive a view-once envelope.
func projectPrivateEvent(event *events.Message) *events.Message {
	if event == nil {
		return nil
	}
	env := inspectEnvelope(event.Message)
	raw := env
	if event.RawMessage != nil && event.RawMessage != event.Message {
		raw = inspectEnvelope(event.RawMessage)
	}
	once := event.IsViewOnce || event.IsViewOnceV2 || event.IsViewOnceV2Extension || env.once || raw.once
	spoiler := event.IsSpoiler || env.spoiler || raw.spoiler
	bot := event.IsBotForwarded || env.bot || raw.bot
	invoke := event.IsBotInvoke || env.invoke || raw.invoke
	groupMention := event.IsGroupMentioned || env.groupMention || raw.groupMention
	audioSticker := event.IsAudioSticker || env.audioSticker || raw.audioSticker
	if !once && !spoiler && bot == event.IsBotForwarded && invoke == event.IsBotInvoke &&
		groupMention == event.IsGroupMentioned && audioSticker == event.IsAudioSticker {
		return event
	}
	out := *event
	out.IsViewOnce, out.IsSpoiler, out.IsBotForwarded = once, spoiler, bot
	out.IsBotInvoke, out.IsGroupMentioned, out.IsAudioSticker = invoke, groupMention, audioSticker
	if once || spoiler {
		message := &waE2E.Message{}
		switch {
		case !once:
			message.Conversation = proto.String(spoilerPlaceholder)
		case env.content.GetAudioMessage() != nil:
			message.AudioMessage = &waE2E.AudioMessage{PTT: env.content.AudioMessage.PTT, ViewOnce: proto.Bool(true)}
		case env.content.GetVideoMessage() != nil:
			message.VideoMessage = &waE2E.VideoMessage{ViewOnce: proto.Bool(true)}
		default:
			message.ImageMessage = &waE2E.ImageMessage{ViewOnce: proto.Bool(true)}
		}
		out.Message, out.RawMessage = message, message
	}
	return &out
}

func canTriggerIncoming(evt *events.Message) bool {
	return evt != nil && !evt.IsViewOnce && !evt.IsViewOnceV2 && !evt.IsViewOnceV2Extension && !evt.IsSpoiler && !evt.IsBotForwarded && !evt.IsBotInvoke && !evt.IsGroupMentioned && !evt.IsAudioSticker && !evt.Info.Chat.IsBot() && !evt.Info.Sender.IsBot()
}
