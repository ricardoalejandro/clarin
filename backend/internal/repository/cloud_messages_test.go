package repository

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

func TestCloudInboundScope(t *testing.T) {
	device, other := uuid.New(), uuid.New()
	provider, qr := domain.DeviceProviderWhatsAppCloudAPI, domain.DeviceProviderWhatsAppWeb
	phone := "16505550198"
	chat := domain.Chat{ID: uuid.New(), AccountID: uuid.New(), DeviceID: &device, JID: phone + "@s.whatsapp.net"}
	base := domain.Message{AccountID: chat.AccountID, ChatID: chat.ID, DeviceID: &device, FromJID: &chat.JID, Provider: &provider}
	for _, tc := range []struct {
		name   string
		change func(*domain.Message)
	}{
		{"history", func(m *domain.Message) { m.Sender = &domain.MessageSender{Origin: "history"} }},
		{"echo", func(m *domain.Message) { m.IsFromMe = true }},
		{"account", func(m *domain.Message) { m.AccountID = other }},
		{"line", func(m *domain.Message) { m.DeviceID = &other }},
		{"chat", func(m *domain.Message) { m.ChatID = other }},
		{"provider", func(m *domain.Message) { m.Provider = &qr }},
		{"peer", func(m *domain.Message) { m.FromJID = &phone }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			msg := base
			tc.change(&msg)
			if err := (&MessageRepository{}).CreateCloudInbound(t.Context(), &msg, &chat, phone, ""); !errors.Is(err, ErrChatBindingChanged) {
				t.Fatalf("expected scope rejection, got %v", err)
			}
		})
	}
}
