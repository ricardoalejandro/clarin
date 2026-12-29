package whatsapp

import (
	"strings"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// Reuse the live authorship and privacy projections. Never treat display
// text synthesized for polls, buttons, captions or repairs as a user turn.
func liveAIText(evt *events.Message) bool {
	if !canTriggerIncoming(evt) || evt.Message == nil || evt.SourceWebMsg != nil ||
		evt.UnavailableRequestID != "" || evt.IsEdit || evt.IsEphemeral || !peerAuthoredMessage(evt) ||
		(evt.Info.Chat.Server != types.DefaultUserServer && evt.Info.Chat.Server != types.HiddenUserServer) {
		return false
	}
	return strings.TrimSpace(evt.Message.GetConversation()) != "" || strings.TrimSpace(evt.Message.GetExtendedTextMessage().GetText()) != ""
}
