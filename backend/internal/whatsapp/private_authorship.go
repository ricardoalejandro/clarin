package whatsapp

import (
	"github.com/naperu/clarin/internal/domain"
	"go.mau.fi/whatsmeow/proto/waAICommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// Chat is the conversation, not necessarily the author. In particular,
// whatsmeow can route a bot stanza into a different person's private chat.
func privatePeerIsSender(s types.MessageSource) bool {
	if s.IsFromMe || s.IsGroup || s.Sender.IsEmpty() || s.Sender.IsBot() {
		return false
	}
	chat, sender := normalizePeerWireJID(s.Chat), normalizePeerWireJID(s.Sender)
	return chat == sender || (chat.Server != sender.Server && chat == normalizePeerWireJID(s.SenderAlt))
}

func acceptProfileEvent(jid types.JID, info *types.MessageInfo) bool {
	if info == nil || info.Chat.Server == types.GroupServer {
		return true
	}
	return info.DeviceSentMeta == nil && privatePeerIsSender(info.MessageSource) && normalizePeerWireJID(jid) == normalizePeerWireJID(info.Sender)
}

type privateSession struct{ pn, lid types.JID }

func sessionForMessages(instance *DeviceInstance) privateSession {
	if instance == nil || instance.Client == nil || instance.Client.Store == nil {
		return privateSession{}
	}
	dev := instance.Client.Store
	return privateSession{dev.GetJID().ToNonAD(), dev.GetLID().ToNonAD()}
}

func (s privateSession) owns(jid types.JID) bool {
	jid = normalizePeerWireJID(jid)
	return (transportAddress(jid, types.DefaultUserServer) && jid == s.pn) ||
		(transportAddress(jid, types.HiddenUserServer) && jid == s.lid)
}

func routedBot(info types.MessageInfo) bool {
	chat := info.Chat.ToNonAD()
	return info.Sender.IsBot() && !chat.IsBot() && info.MsgMetaInfo.TargetChat.ToNonAD() == chat &&
		(transportAddress(chat, types.DefaultUserServer) || transportAddress(chat, types.HiddenUserServer))
}

// AI_INITIATED is also the protobuf default. Check presence and only inspect
// the message's own context, never the quoted conversation.
func aiInitiated(msg *waE2E.Message) bool {
	for _, origin := range msg.GetMessageContextInfo().GetBotMetadata().GetBotMessageOriginMetadata().GetOrigins() {
		if origin != nil && origin.Type != nil && origin.GetType() == waAICommon.BotMessageOrigin_BOT_MESSAGE_ORIGIN_TYPE_AI_INITIATED {
			return true
		}
	}
	return false
}

func agentSignal(evt *events.Message) bool {
	return !evt.IsBotForwarded && !evt.IsBotInvoke &&
		(routedBot(evt.Info) || evt.SourceWebMsg.GetIs1PBizBotMessage() || aiInitiated(evt.Message))
}

// Project a copy, before either CRM observation or message handling. A bot
// marker, target message, forwarded text or profile name alone cannot prove
// ownership. History synthesizes Sender from Chat when FromMe is false.
func (s privateSession) project(evt *events.Message) *events.Message {
	if evt == nil || evt.Info.IsGroup {
		return evt
	}
	chat := evt.Info.Chat.ToNonAD()
	if (!transportAddress(chat, types.DefaultUserServer) && !transportAddress(chat, types.HiddenUserServer)) ||
		chat.IsBot() || s.owns(chat) {
		return evt
	}
	if evt.Info.IsFromMe {
		if !s.owns(evt.Info.RecipientAlt) {
			return evt
		}
		out := *evt
		out.Info.RecipientAlt = types.EmptyJID
		return &out
	}
	web := evt.SourceWebMsg
	author := evt.Info.Sender
	own := s.owns(author)
	routed := routedBot(evt.Info)
	if web != nil {
		key := web.GetKey()
		remote, _ := types.ParseJID(key.GetRemoteJID())
		original, _ := types.ParseJID(web.GetOriginalSelfAuthorUserJIDString())
		own = key.GetID() != "" && key.GetID() == evt.Info.ID && remote.ToNonAD() == chat && s.owns(original)
		if own {
			author = original
		}
	} else if routed {
		invoker, _ := types.ParseJID(evt.Message.GetMessageContextInfo().GetBotMetadata().GetInvokerJID())
		own = s.owns(invoker) && !evt.IsBotForwarded && !evt.IsBotInvoke
	}
	if !own && peerAuthoredMessage(evt) {
		if s.owns(evt.Info.SenderAlt) {
			out := *evt
			out.Info.SenderAlt = types.EmptyJID
			return &out
		}
		return evt
	}

	out := *evt
	out.Info.IsFromMe = own
	out.Info.Sender = author
	// Never pair the bot's or our own alternate address with a customer's.
	out.Info.SenderAlt = types.EmptyJID
	if !own {
		out.Info.PushName = ""
	}
	return &out
}

func peerAuthoredMessage(evt *events.Message) bool {
	return evt.Info.DeviceSentMeta == nil && privatePeerIsSender(evt.Info.MessageSource) &&
		!agentSignal(evt) && !evt.SourceWebMsg.GetIs1PBizBotMessage() && evt.SourceWebMsg.GetOriginalSelfAuthorUserJIDString() == ""
}

func privateMessageSender(evt *events.Message, origin string) *domain.MessageSender {
	sender := &domain.MessageSender{Origin: origin}
	if evt.Info.Chat.Server == types.GroupServer || evt.Info.Chat.IsBot() {
		return sender
	}
	if evt.Info.IsFromMe && agentSignal(evt) {
		sender.Name = "Agente de WhatsApp"
		sender.WhatsAppAuthor = "agent"
	} else if !evt.Info.IsFromMe && !peerAuthoredMessage(evt) {
		sender.WhatsAppAuthor = "unverified"
	}
	return sender
}
