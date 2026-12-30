package domain

import (
	"strings"
	"unicode/utf8"
)

const (
	AIAgentMaxImages    = 8
	AIAgentLibraryLimit = 40
	AIAgentImageBytes   = 5 << 20
	AIAgentCaptionLimit = 1024
)

// Only the server maps a position in this turn's active knowledge to a
// library id. Never accept an id, file path or URL supplied by the model.
func (p AIBotProfile) AttachReplyImage(reply AIBotReply) AIBotReply {
	index := reply.MediaIndex
	reply.MediaIndex = 0
	reply.ImageID = ""
	if reply.Handoff || reply.HandoffReason != "" || reply.AwaitingConfirmation || reply.Clarification ||
		index < 1 || index > len(p.RuntimeImageIDs) || index > AIAgentMaxImages ||
		strings.TrimSpace(reply.Text) == "" || !SafeAIBotText(reply.Text, AIBotMaxReply) {
		return reply
	}
	reply.ImageID = p.RuntimeImageIDs[index-1]
	// Cloud and QR share the Cloud caption limit. Do not silently cut off
	// detailed instructions or links. A long answer goes out as text only.
	if utf8.RuneCountInString(reply.Text) > AIAgentCaptionLimit {
		reply.ImageID = ""
	}
	return reply
}
