package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

func TestMCPEventIncomingRequiresExplicitLiveProviderContext(t *testing.T) {
	device := uuid.New()
	pn := "51900000001@s.whatsapp.net"
	msg := &domain.Message{DeviceID: &device, FromJID: &pn}
	plain := context.Background()
	marked := WithMCPEventIncoming(plain)
	live := WithMCPEventIncoming(WithCompanionSession(plain, "session-test"))
	for _, ctx := range []context.Context{plain, marked, WithCompanionSession(plain, "session-test"), WithMCPEventIncoming(WithCompanionSession(plain, ""))} {
		if eligibleMCPEventIncoming(ctx, msg) {
			t.Fatal("history or unverified session must not publish")
		}
	}
	if !eligibleMCPEventIncoming(live, msg) {
		t.Fatal("valid direct live message should reach sender filtering")
	}
	for _, alter := range []func(*domain.Message){
		func(m *domain.Message) { m.IsFromMe = true }, func(m *domain.Message) { m.IsRevoked = true }, func(m *domain.Message) { m.IsViewOnce = true },
		func(m *domain.Message) { m.DeviceID = nil }, func(m *domain.Message) { m.FromJID = nil },
		func(m *domain.Message) { v := "123@g.us"; m.FromJID = &v }, func(m *domain.Message) { v := "unknown@lid"; m.FromJID = &v },
		func(m *domain.Message) { v := "whatsapp_cloud"; m.Provider = &v }, func(m *domain.Message) { v := time.Now().Add(-time.Hour); m.MCPHideAfter = &v },
	} {
		copy := *msg
		alter(&copy)
		if eligibleMCPEventIncoming(live, &copy) {
			t.Fatal("ineligible message reached queue gate")
		}
	}
}
