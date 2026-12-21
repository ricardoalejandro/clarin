package api

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/whatsapp"
	"github.com/naperu/clarin/pkg/config"
)

func TestContactStatusBoundedList(t *testing.T) {
	id := uuid.NewString()
	hundred := strings.Repeat(id+",", 99) + id
	for _, value := range []string{"", uuid.Nil.String(), id + ",", hundred + "," + id, "x", id + ",x"} {
		if _, err := contactStatusChatIDs(value); err == nil {
			t.Fatal("invalid or excessive list accepted")
		}
	}
	if ids, err := contactStatusChatIDs(hundred); err != nil || len(ids) != 100 {
		t.Fatal("boundary rejected")
	}
}

func TestContactStatusRuntimePolicy(t *testing.T) {
	cfg := &config.Config{WhatsAppStatusEnabled: true, WhatsAppStatusSyncEnabled: true}
	s := &Server{cfg: cfg}
	connected, offline := domain.DeviceStatusConnected, domain.DeviceStatusDisconnected
	cloud := domain.DeviceProviderWhatsAppCloudAPI
	for _, tc := range []struct {
		name          string
		device        domain.Device
		sync, allowed bool
	}{
		{"connected", domain.Device{Status: &connected, ReceiveMessages: true}, true, true},
		{"disabled", domain.Device{Status: &connected, ReceiveMessages: true}, false, false},
		{"not receiving", domain.Device{Status: &connected}, true, false},
		{"cloud", domain.Device{Status: &connected, Provider: &cloud, ReceiveMessages: true}, true, false},
		{"retired", domain.Device{Status: &connected, ReceiveMessages: true, Deletion: &domain.DeviceDeletionStatus{}}, true, false},
		{"offline", domain.Device{Status: &offline, ReceiveMessages: true}, true, false},
	} {
		cfg.WhatsAppStatusSyncEnabled = tc.sync
		s.applyDeviceRuntimePolicy(&tc.device)
		if tc.device.RuntimeCapabilities.CanViewContactStatuses != tc.allowed {
			t.Fatal(tc.name)
		}
	}
}

func TestContactStatusDenyUnboundActor(t *testing.T) {
	cfg := &config.Config{WhatsAppStatusEnabled: true, WhatsAppStatusSyncEnabled: true}
	s := &Server{cfg: cfg, pool: &whatsapp.DevicePool{}}
	actor := &service.JWTClaims{AccountID: uuid.New(), UserID: uuid.New(), SessionID: "browser", Permissions: []string{domain.PermChats}}
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("account_id", actor.AccountID)
		c.Locals("user_id", actor.UserID)
		c.Locals("auth_session", service.AuthSessionSnapshot{Scope: "here", AccountID: actor.AccountID})
		if c.Get("X-Synthetic-No-Auth") == "" {
			c.Locals("claims", actor)
		}
		return c.Next()
	}, s.requirePermission(domain.PermChats), s.authorizeContactStatuses)
	app.Post("/item/view", func(c *fiber.Ctx) error { return c.SendStatus(fiber.StatusNoContent) })
	for _, tc := range []struct {
		name, key, value string
		want             int
	}{
		{"no scope", "X-Chat-Session-Scope", "", 409},
		{"other session", "X-Chat-Session-Scope", "switched", 409},
		{"other account", "X-Chat-Account-ID", uuid.NewString(), 409},
		{"other user", "X-Chat-User-ID", uuid.NewString(), 409},
		{"missing device", "", "", 400},
		{"disabled", "", "", 410},
		{"signed out", "X-Synthetic-No-Auth", "true", 401},
	} {
		if tc.name == "disabled" {
			cfg.WhatsAppStatusSyncEnabled = false
		}

		req := httptest.NewRequest("POST", "/item/view", nil)
		req.Header.Set("X-Chat-Account-ID", actor.AccountID.String())
		req.Header.Set("X-Chat-User-ID", actor.UserID.String())
		req.Header.Set("X-Chat-Session-Scope", "here")
		if tc.key != "" {
			req.Header.Set(tc.key, tc.value)
		}
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != tc.want {
			t.Fatalf("%s got %d", tc.name, resp.StatusCode)
		}
		if tc.want == 409 && !strings.Contains(resp.Header.Get("Cache-Control"), "no-store") {
			t.Fatal("private response exposed to HTTP caches")
		}
	}
}
