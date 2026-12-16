package api

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/pkg/config"
)

func TestPublicVersionAndPrivateChangelogRoutes(t *testing.T) {
	s := &Server{app: fiber.New(), cfg: &config.Config{}, services: &service.Services{},
		version: "release-1", changelog: "internal notes"}
	s.setupRoutes()
	for _, tc := range []struct {
		path   string
		status int
	}{
		{"/api/version", 200}, {"/api/version?changelog=true", 200}, {"/api/changelog", 401},
	} {
		res, err := s.app.Test(httptest.NewRequest(http.MethodGet, tc.path, nil))
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != tc.status || strings.Contains(string(data), s.changelog) {
			t.Fatalf("unexpected response for %s: status %d, error %v", tc.path, res.StatusCode, err)
		}
		if tc.status == 200 && (string(data) != `{"version":"release-1"}` || res.Header.Get("Cache-Control") != "no-store") {
			t.Fatal("public polling must only return the current release")
		}
	}
}

func TestChangelogRequiresVerifiedClaimsAndSeparatesAudiences(t *testing.T) {
	for _, tc := range []struct {
		name            string
		claims          *service.JWTClaims
		technical, want string
	}{
		{"missing identity", nil, "private", ""},
		{"member", &service.JWTClaims{}, "private", productNotes},
		{"account admin", &service.JWTClaims{IsAdmin: true, Role: "admin"}, "private", productNotes},
		{"global admin", &service.JWTClaims{IsSuperAdmin: true}, "private", "private"},
		{"no archive", &service.JWTClaims{IsSuperAdmin: true}, "", productNotes},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &Server{changelog: tc.technical}
			app := fiber.New()
			app.Get("/api/changelog", func(c *fiber.Ctx) error {
				if tc.claims != nil {
					c.Locals("claims", tc.claims)
				}
				return s.handleChangelog(c)
			})
			res, err := app.Test(httptest.NewRequest(http.MethodGet, "/api/changelog", nil))
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if tc.claims == nil {
				if res.StatusCode != http.StatusUnauthorized {
					t.Fatal("missing claims must fail closed")
				}
				return
			}
			var body struct {
				Success   bool
				Changelog string
			}
			if res.StatusCode != 200 || res.Header.Get("Cache-Control") != "private, no-store" ||
				json.NewDecoder(res.Body).Decode(&body) != nil || !body.Success || body.Changelog == "" || body.Changelog != tc.want {
				t.Fatal("unexpected release note audience or caching policy")
			}
		})
	}
}

func TestHealthProbePreservesStatusAndLimitsDetailsToDirectMonitor(t *testing.T) {
	s := &Server{}
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.Get("/health", func(c *fiber.Ctx) error {
		if c.Query("fixture") == "degraded" {
			return s.writeHealth(c, 503, "degraded", false, true)
		}
		return s.writeHealth(c, 200, "healthy", true, true)
	})
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = app.Listener(ln) }()
	defer app.Shutdown()
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	for _, tc := range []struct {
		host, header string
		internal     bool
	}{
		{"", "", true}, {"example.test", "", false}, {"", "X-Forwarded-For", false}, {"", "Forwarded", false},
		{"", "X-Forwarded-Host", false}, {"", "X-Forwarded-Proto", false}, {"", "X-Real-IP", false},
	} {
		for code, state := range map[int]string{200: "healthy", 503: "degraded"} {
			req, err := http.NewRequest("GET", "http://"+ln.Addr().String()+"/health?fixture="+state, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.host != "" {
				req.Host = tc.host
			}
			if tc.header != "" {
				req.Header.Set(tc.header, "localhost")
			}
			res, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			var data map[string]any
			err = json.NewDecoder(res.Body).Decode(&data)
			res.Body.Close()
			if err != nil || res.StatusCode != code || data["status"] != state || res.Header.Get("Cache-Control") != "no-store" {
				t.Fatalf("invalid health result: %v, status %d", err, res.StatusCode)
			}
			if tc.internal {
				if data["dependencies"] == nil || data["whatsapp"] == nil || data["websocket"] == nil {
					t.Fatal("missing internal diagnostics")
				}
			} else if len(data) != 1 {
				t.Errorf("unexpected metadata for %q %q", tc.host, tc.header)
			}
		}
	}
}
