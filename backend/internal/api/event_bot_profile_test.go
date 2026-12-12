package api

import (
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/service"
)

func TestEventBotProfileStrictBody(t *testing.T) {
	p, err := parseEventBotProfile([]byte(`{"revision":2,"enabled":true,"registration_open":true,"schedule_mode":"legacy","timezone":"UTC","sessions":[],"stage_map":{},"description":"Public"}`))
	if err != nil || p.Revision != 2 || !p.Enabled || !p.RegistrationOpen || p.Description != "Public" {
		t.Fatal("canonical profile", p, err)
	}
	for _, raw := range []string{`{}`, `null`, `{"revision":0} {}`, `{"revision":-1}`, `{"revision":0,"account_id":"foreign"}`, `{"revision":1,"sessions":[{"starts_at":"today"}]}`} {
		if _, err = parseEventBotProfile([]byte(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestEventBotScopePermissions(t *testing.T) {
	account, user, event := uuid.New(), uuid.New(), uuid.New()
	for _, test := range []struct {
		method      string
		permissions []string
		wrongScope  bool
		status      int
	}{
		{"GET", nil, false, 403},
		{"GET", []string{domain.PermEvents}, false, 200},
		{"PUT", []string{domain.PermEvents}, false, 403},
		{"PUT", []string{domain.PermBots}, false, 403},
		{"PUT", []string{domain.PermEvents, domain.PermBots}, false, 200},
		{"PUT", []string{domain.PermAll}, true, 401},
	} {
		app := fiber.New()
		app.All("/:id", func(c *fiber.Ctx) error {
			c.Locals("user_id", user)
			c.Locals("account_id", account)
			if test.wrongScope {
				c.Locals("account_id", uuid.New())
			}
			c.Locals("claims", &service.JWTClaims{UserID: user, AccountID: account, Permissions: test.permissions})
			scope, err := eventBotRequest(c)
			if err != nil {
				return eventBotError(c, err)
			}
			if scope.eventID != event || scope.canEdit != (test.method == "PUT") {
				return c.SendStatus(500)
			}
			return c.SendStatus(200)
		})
		res, err := app.Test(httptest.NewRequest(test.method, "/"+event.String(), nil))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != test.status {
			t.Errorf("expected %d, got %d for %s", test.status, res.StatusCode, test.method)
		}
	}
}
