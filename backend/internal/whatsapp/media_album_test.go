package whatsapp

import (
	"testing"

	"github.com/naperu/clarin/internal/domain"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func TestMediaAlbumFromProvider(t *testing.T) {
	for _, kind := range []string{domain.MessageTypeImage, domain.MessageTypeVideo} {
		association := &waE2E.MessageAssociation{
			AssociationType:  waE2E.MessageAssociation_MEDIA_ALBUM.Enum(),
			ParentMessageKey: &waCommon.MessageKey{ID: proto.String("Album-1")},
			MessageIndex:     proto.Int32(0),
		}
		content := &waE2E.Message{MessageContextInfo: &waE2E.MessageContextInfo{MessageAssociation: association}}
		for _, evt := range []*events.Message{{Message: content}, {RawMessage: content}} {
			msg := &domain.Message{MessageID: "child", MessageType: &kind}
			applyMediaAlbum(msg, evt)
			if msg.AlbumID == nil || *msg.AlbumID != "wa:Album-1" || msg.AlbumIndex == nil || *msg.AlbumIndex != 0 || msg.QuotedMessageID != nil {
				t.Fatal("missing association or inferred a reply")
			}
		}
		ignored := &domain.Message{MessageType: &kind, MessageID: "child"}
		applyMediaAlbum(ignored, nil)
		applyMediaAlbum(ignored, &events.Message{})
		applyMediaAlbum(ignored, &events.Message{Message: content, IsViewOnce: true})
		applyMediaAlbum(ignored, &events.Message{Message: content, IsEdit: true})
		association.AssociationType = nil
		applyMediaAlbum(ignored, &events.Message{Message: content})
		association.AssociationType = waE2E.MessageAssociation_MEDIA_ALBUM.Enum()
		for _, id := range []string{"child", "", "space id", "local:other", "outside/path"} {
			association.ParentMessageKey.ID = proto.String(id)
			applyMediaAlbum(ignored, &events.Message{Message: content})
		}
		if ignored.AlbumID != nil || ignored.AlbumIndex != nil {
			t.Fatal("accepted invalid album")
		}
	}
}
