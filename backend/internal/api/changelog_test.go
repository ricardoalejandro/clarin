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
	"github.com/google/uuid"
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
				Success      bool
				Changelog    string
				ProductNotes string `json:"product_notes"`
				Version      string
			}
			if res.StatusCode != 200 || res.Header.Get("Cache-Control") != "private, no-store" ||
				json.NewDecoder(res.Body).Decode(&body) != nil || !body.Success || body.Changelog == "" || body.Changelog != tc.want {
				t.Fatal("unexpected release note audience or caching policy")
			}
			if body.Version != latestProductRelease.version || tc.want != productNotes && body.ProductNotes != productNotes {
				t.Fatal("missing functional notes for this audience")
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

func TestProductReleaseCatalog(t *testing.T) {
	if latestProductRelease.ordinal < 1 || latestProductRelease.version == "" || latestProductRelease.notes == "" {
		t.Fatal("first entry must include its release number and user-facing notes")
	}
	// Every later amendment belongs under the same header. Duplicating a
	// header would hide part of the summary or move a user's cursor backwards.
	previous := int64(0)
	for _, entry := range strings.Split(strings.ReplaceAll(productNotes, "\r\n", "\n"), "\n## ") {
		title, _, _ := strings.Cut(entry, "\n")
		if !strings.Contains(title, " · v") {
			continue // Historical notes predating product versioning.
		}
		r := readProductRelease("## " + strings.TrimPrefix(entry, "## "))
		if r.ordinal == 0 || previous > 0 && r.ordinal >= previous {
			t.Fatalf("check release order and duplicate PR numbers near %q", title)
		}
		previous = r.ordinal
	}
	notes := "## 2026-12-21 · v1.0.100\r\n### Chats\r\n- Elige un chat\r\n## 2026-12-20 · v1.0.99\r\n### Otra\r\n- Anterior"
	release := readProductRelease(notes)
	if release.ordinal != 100 || release.version != "1.0.100" || strings.Contains(release.notes, "Anterior") {
		t.Fatal("first release must be isolated")
	}
	for _, malformed := range []string{"", "## 2026-10-09\n### Old\n- item", "## 2026-10-09 · v1.0.0\n### New\n- item", "## 2026-10-09 · v1.0.1\n### No items"} {
		if readProductRelease(malformed).ordinal != 0 {
			t.Fatal("accepted invalid release")
		}
	}
}

func TestProductReleaseClaimRejectsStaleContexts(t *testing.T) {
	claims := &service.JWTClaims{AccountID: uuid.New(), UserID: uuid.New()}
	s := &Server{version: "current-build"}
	app := fiber.New()
	app.Post("/claim", func(c *fiber.Ctx) error {
		if c.Get("Test-Member") != "" {
			c.Locals("claims", claims)
		}
		return s.handleClaimChangelog(c)
	})
	for _, key := range []string{"authorization", "version", "build", "user_id", "account_id"} {
		payload := map[string]string{"version": latestProductRelease.version, "build": s.version, "user_id": claims.UserID.String(), "account_id": claims.AccountID.String()}
		if key != "authorization" {
			payload[key] = uuid.NewString()
		}
		body, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/claim", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		expected := 409
		if key == "authorization" {
			expected = 401
		} else {
			req.Header.Set("Test-Member", "1")
		}
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != expected || res.Header.Get("Cache-Control") != "private, no-store" {
			t.Errorf("%s got %d", key, res.StatusCode)
		}
	}
}
