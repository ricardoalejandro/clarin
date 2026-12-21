package api

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/service"
)

func TestStatusShareProtectsAudience(t *testing.T) {
	s := statusSource{account: uuid.New(), chat: uuid.New(), device: uuid.New(), message: uuid.New(), kind: "image"}
	url := "/api/media/file/" + s.account.String() + "/foo.jpg"
	source := domain.Message{AccountID: s.account, DeviceID: &s.device, MessageType: &s.kind, ID: s.message, ChatID: s.chat, MediaURL: &url, Forwarding: domain.MessageForwarding{State: domain.ForwardingNotForwarded}}
	if !s.permits(&source) {
		t.Fatal("unrestricted original was rejected")
	}
	for name, mutate := range map[string]func(*domain.Message){
		"line":      func(m *domain.Message) { d := uuid.New(); m.DeviceID = &d },
		"account":   func(m *domain.Message) { m.AccountID = uuid.New() },
		"chat":      func(m *domain.Message) { m.ChatID = uuid.New() },
		"other":     func(m *domain.Message) { m.ID = uuid.New() },
		"once":      func(m *domain.Message) { m.IsViewOnce = true },
		"temporary": func(m *domain.Message) { n := time.Now().Add(time.Hour); m.MCPHideAfter = &n },
		"revoked":   func(m *domain.Message) { m.IsRevoked = true },
		"deleted":   func(m *domain.Message) { m.MediaDeleted = true },
		"no file":   func(m *domain.Message) { m.MediaURL = nil },
		"unknown":   func(m *domain.Message) { m.Forwarding = domain.MessageForwarding{} },
		"forwarded": func(m *domain.Message) { m.Forwarding.State = domain.ForwardingForwarded },
		"limited":   func(m *domain.Message) { m.SharingLimits = &domain.MessageSharingLimits{MaxChats: 1, MaxGroups: 1} },
		"type":      func(m *domain.Message) { x := "audio"; m.MessageType = &x },
		"failed":    func(m *domain.Message) { x := "failed"; m.Status = &x },
	} {
		t.Run(name, func(t *testing.T) {
			bad := source
			mutate(&bad)
			if s.permits(&bad) {
				t.Error("not eligible")
			}
		})
	}
}

func TestDisabledWhatsAppStatusesStopBeforeHandler(t *testing.T) {
	s := &Server{}
	app := fiber.New()
	group := app.Group("/whatsapp/statuses", s.ensureWhatsAppStatusFeature)
	group.Post("/", s.handlePublishOwnWhatsAppStatus)
	group.Get("/:id/media", s.handleGetOwnWhatsAppStatusMedia)
	for _, route := range []struct{ method, path string }{{"POST", "/whatsapp/statuses"}, {"GET", "/whatsapp/statuses/id/media"}} {
		res, err := app.Test(httptest.NewRequest(route.method, route.path, nil))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 503 {
			t.Fatalf("expected disabled statuses, got %d", res.StatusCode)
		}
	}
}

func TestStatusShareRequiresOriginalSession(t *testing.T) {
	account, user := uuid.New(), uuid.New()
	app := fiber.New()
	app.Post("/", func(c *fiber.Ctx) error {
		c.Locals("user_id", user)
		c.Locals("auth_session", service.AuthSessionSnapshot{AccountID: account, Scope: "live"})
		if !statusShareActorMatches(c, account) {
			return c.SendStatus(409)
		}
		return c.SendStatus(204)
	})
	for _, tc := range []struct {
		account, user uuid.UUID
		scope         string
		want          int
	}{
		{account, user, "live", 204}, {account, user, "old", 409}, {account, user, "", 409},
		{uuid.New(), user, "live", 409}, {account, uuid.New(), "live", 409},
	} {
		req := httptest.NewRequest("POST", "/", nil)
		req.Header.Set("X-Chat-Account-ID", tc.account.String())
		req.Header.Set("X-Chat-User-ID", tc.user.String())
		req.Header.Set("X-Chat-Session-Scope", tc.scope)
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != tc.want {
			t.Errorf("got %d, want %d", res.StatusCode, tc.want)
		}
	}
}

func TestStatusShareFormLineBreaks(t *testing.T) {
	if statusLineBreaks("A\r\nB\rC\nD") != "A\nB\nC\nD" {
		t.Fatal("multipart changed the source")
	}
}
