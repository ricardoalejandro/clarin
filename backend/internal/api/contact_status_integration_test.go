package api

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/whatsapp"
	"github.com/naperu/clarin/pkg/config"
)

func TestContactStatusSessionHTTPIntegration(t *testing.T) {
	pool := forwardingAPIPool(t)
	ctx := context.Background()
	account, foreign, user, device := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO accounts (id,name) VALUES($1,'Status test'),($2,'Other account')`, account, foreign); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM accounts WHERE id=$1 OR id=$2`, account, foreign) })
	if _, err := pool.Exec(ctx, `INSERT INTO devices(id,account_id,status) VALUES ($1,$2,'connected')`, device, account); err != nil {
		t.Fatal(err)
	}
	s := &Server{repos: repository.NewRepositories(pool), pool: &whatsapp.DevicePool{}, cfg: &config.Config{WhatsAppStatusEnabled: true, WhatsAppStatusSyncEnabled: true}}
	s.services = service.NewServices(s.repos, s.pool, nil)
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		id := account
		if c.Get("X-Chat-Account-ID") == foreign.String() {
			id = foreign
		}
		actor := &service.JWTClaims{UserID: user, AccountID: id, SessionID: "browser"}
		if c.Get("X-Test-Chats") != "" {
			actor.Permissions = []string{domain.PermChats}
		}
		c.Locals("claims", actor)
		c.Locals("user_id", user)
		c.Locals("account_id", id)
		c.Locals("auth_session", service.AuthSessionSnapshot{AccountID: id, Scope: "test-session"})
		return c.Next()
	}, s.requirePermission(domain.PermChats), s.authorizeContactStatuses)
	app.Post("/:id/view", s.handleContactStatusView)
	for _, tc := range []struct {
		name       string
		id         uuid.UUID
		permission bool
		want       int
	}{
		{"missing permission", account, false, 403},
		{"other account", foreign, true, 409},
		{"stale connected database flag", account, true, 409},
	} {
		req := httptest.NewRequest("POST", "/"+uuid.NewString()+"/view?device_id="+device.String()+"&chat_id="+uuid.NewString(), nil)
		req.Header.Set("X-Chat-User-ID", user.String())
		req.Header.Set("X-Chat-Account-ID", tc.id.String())
		req.Header.Set("X-Chat-Session-Scope", "test-session")
		if tc.permission {
			req.Header.Set("X-Test-Chats", "true")
		}
		res, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != tc.want {
			t.Fatalf("%s: got %d", tc.name, res.StatusCode)
		}
	}
}
