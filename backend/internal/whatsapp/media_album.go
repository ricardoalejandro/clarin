package whatsapp

import (
	"regexp"

	"github.com/naperu/clarin/internal/domain"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
)

var albumParentID = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,157}$`)

// Only a provider's MEDIA_ALBUM association establishes a durable relationship.
// Keep it as opaque display metadata, never a lookup key or a quoted message.
func applyMediaAlbum(msg *domain.Message, evt *events.Message) {
	if msg == nil || evt == nil || evt.IsEdit || evt.IsViewOnce || msg.IsViewOnce || msg.IsRevoked ||
		msg.MessageType == nil || (*msg.MessageType != domain.MessageTypeImage && *msg.MessageType != domain.MessageTypeVideo) {
		return
	}
	association := evt.Message.GetMessageContextInfo().GetMessageAssociation()
	if association == nil {
		association = evt.RawMessage.GetMessageContextInfo().GetMessageAssociation()
	}
	id := association.GetParentMessageKey().GetID()
	if association.GetAssociationType() != waE2E.MessageAssociation_MEDIA_ALBUM || !albumParentID.MatchString(id) || id == msg.MessageID {
		return
	}
	key := "wa:" + id
	msg.AlbumID = &key
	if ordinal := association.MessageIndex; ordinal != nil && *ordinal >= 0 {
		value := *ordinal
		msg.AlbumIndex = &value
	}
}
