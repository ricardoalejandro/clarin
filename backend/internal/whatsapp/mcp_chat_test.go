package whatsapp

import (
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
	"testing"
	"time"
)

func TestMCPTextSendRechecksPreparedBindingRevision(t *testing.T) {
	account, device, id := uuid.New(), uuid.New(), uuid.New()
	r := int64(7)
	chat := &domain.Chat{ID: id, AccountID: account, DeviceID: &device, JID: "qa@lid", BindingRevision: r}
	send := domain.MessageSendContext{AccountID: account, ChatID: id, BindingRevision: &r}
	if !validOutgoingChatContext(send, chat, account, device, chat.JID, "") {
		t.Fatal("valid chat rejected")
	}
	chat.BindingRevision++
	if validOutgoingChatContext(send, chat, account, device, chat.JID, "") {
		t.Fatal("rebound chat authorized")
	}
}

func TestMCPDisappearingProjection(t *testing.T) {
	at := time.Now().UTC().Truncate(time.Second)
	for _, tc := range []struct {
		evt  *events.Message
		want *time.Time
	}{
		{&events.Message{}, nil},
		{&events.Message{IsEphemeral: true}, func() *time.Time { x := time.Unix(0, 0).UTC(); return &x }()},
		{&events.Message{Message: &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{ContextInfo: &waE2E.ContextInfo{Expiration: proto.Uint32(60)}}}}, func() *time.Time { x := at.Add(time.Minute); return &x }()},
	} {
		tc.evt.Info.Timestamp = at
		m := &domain.Message{}
		markMCPDisappearing(m, tc.evt)
		if (m.MCPHideAfter == nil) != (tc.want == nil) || (tc.want != nil && !m.MCPHideAfter.Equal(*tc.want)) {
			t.Fatal("unreliable disappearing projection")
		}
	}
}
