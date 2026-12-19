package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/naperu/clarin/pkg/config"
)

func TestLoginTurnstileRequirementPreservesDefaultsAndExplicitOverrides(t *testing.T) {
	for _, test := range []struct {
		name       string
		env        string
		override   *bool
		configured bool
		required   bool
		status     int
	}{
		{name: "production default remains fail closed", env: "production", required: true, status: http.StatusServiceUnavailable},
		{name: "development default without integration", env: "development", status: http.StatusNoContent},
		{name: "configured development retains challenge", env: "development", configured: true, required: true, status: http.StatusBadRequest},
		{name: "validation opt out without integration", env: "production", override: loginSecurityBool(false), status: http.StatusNoContent},
		{name: "explicit opt out overrides configured integration", env: "production", override: loginSecurityBool(false), configured: true, status: http.StatusNoContent},
		{name: "explicit requirement outside production", env: "development", override: loginSecurityBool(true), required: true, status: http.StatusServiceUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg := &config.Config{Env: test.env, LoginTurnstileRequired: test.override}
			if test.configured {
				cfg.TurnstileSiteKey = "synthetic-site-key"
				cfg.TurnstileSecretKey = "synthetic-secret-key"
			}
			server := &Server{cfg: cfg}
			if server.turnstileRequired() != test.required {
				t.Fatal("unexpected challenge requirement")
			}
			app := fiber.New()
			app.Get("/security", server.handlePublicSecurityConfig)
			app.Post("/validate", func(c *fiber.Ctx) error {
				if err := server.validateTurnstileLogin(c, "synthetic-user", ""); err != nil {
					return err
				}
				return c.SendStatus(fiber.StatusNoContent)
			})
			response, err := app.Test(httptest.NewRequest(http.MethodGet, "/security", nil))
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			var payload struct {
				Success  bool `json:"success"`
				Enabled  bool `json:"login_enabled"`
				Required bool `json:"login_turnstile_required"`
			}
			if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if response.StatusCode != http.StatusOK || !payload.Success || payload.Required != test.required || payload.Enabled != (!test.required || test.configured) {
				t.Fatal("public login configuration disagrees with challenge enforcement")
			}
			validation, err := app.Test(httptest.NewRequest(http.MethodPost, "/validate", nil))
			if err != nil {
				t.Fatal(err)
			}
			defer validation.Body.Close()
			if validation.StatusCode != test.status {
				t.Fatalf("validation status = %d, want %d", validation.StatusCode, test.status)
			}
		})
	}
}

func TestValidationTurnstileOptOutDoesNotChangeProductionCookies(t *testing.T) {
	server := &Server{cfg: &config.Config{Env: "production", LoginTurnstileRequired: loginSecurityBool(false)}}
	// A nil context is safe only if the explicit opt out returns before any
	// request inspection or outbound verification can happen.
	if err := server.validateTurnstileLogin(nil, "synthetic-user", ""); err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	app.Get("/cookies", func(c *fiber.Ctx) error {
		server.setAuthCookies(c, "synthetic-access", "synthetic-refresh", time.Now().Add(24*time.Hour))
		return c.SendStatus(fiber.StatusNoContent)
	})
	response, err := app.Test(httptest.NewRequest(http.MethodGet, "/cookies", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if !server.cfg.IsProduction() || len(response.Cookies()) != 3 {
		t.Fatal("validation override changed production configuration or auth cookie set")
	}
	for _, cookie := range response.Cookies() {
		if !cookie.Secure || !cookie.HttpOnly {
			t.Fatal("validation override weakened production cookie security")
		}
	}
}

func loginSecurityBool(value bool) *bool { return &value }

func TestTrustedSessionCookiesKeepPathsAndAbsoluteDeadline(t *testing.T) {
	server := &Server{cfg: &config.Config{Env: "production"}}
	deadline := time.Now().UTC().Truncate(time.Second).Add(17 * 24 * time.Hour)
	app := fiber.New()
	app.Post("/api/auth/refresh", func(c *fiber.Ctx) error {
		server.setAuthCookies(c, "synthetic-access", "synthetic-refresh", deadline)
		return c.SendStatus(fiber.StatusNoContent)
	})
	res, err := app.Test(httptest.NewRequest(http.MethodPost, "/api/auth/refresh", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	paths := map[string]string{"auth-token": "/", "refresh-token": "/api/auth", whiteboardSessionCookieName: "/api/whiteboards"}
	for _, cookie := range res.Cookies() {
		if !cookie.Secure || !cookie.HttpOnly || cookie.Path != paths[cookie.Name] {
			t.Fatal("cookie scope changed")
		}
		if cookie.Name == "auth-token" {
			if cookie.Expires.After(time.Now().Add(time.Hour)) {
				t.Fatal("expanded access cookie duration")
			}
		} else if !cookie.Expires.Equal(deadline) || cookie.SameSite != http.SameSiteStrictMode {
			t.Fatal("refresh cookie not bound to original deadline and SameSite")
		}
		delete(paths, cookie.Name)
	}
	if len(paths) > 0 {
		t.Fatal("missing cookies")
	}
}
