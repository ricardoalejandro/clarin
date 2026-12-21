package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
)

func TestUtilityBrowserPreflightAndVersionExposure(t *testing.T) {
	app := fiber.New()
	app.Use(cors.New(browserCORSConfig("https://clarin.test")))
	app.Put("/content", func(c *fiber.Ctx) error { c.Set("X-Content-Version", "7"); return c.SendString("saved") })
	preflight := httptest.NewRequest(http.MethodOptions, "/content", nil)
	preflight.Header.Set("Origin", "https://clarin.test")
	preflight.Header.Set("Access-Control-Request-Method", "PUT")
	preflight.Header.Set("Access-Control-Request-Headers", "Content-Type,If-Match,X-Operation-Id")
	response, err := app.Test(preflight)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 204 || response.Header.Get("Access-Control-Allow-Origin") != "https://clarin.test" {
		t.Fatal("authorized utility preflight rejected")
	}
	for _, header := range []string{"if-match", "x-operation-id"} {
		if !strings.Contains(strings.ToLower(response.Header.Get("Access-Control-Allow-Headers")), header) {
			t.Fatalf("missing %s", header)
		}
	}
	for _, origin := range []string{"https://clarin.test", "https://untrusted.test"} {
		request := httptest.NewRequest(http.MethodPut, "/content", strings.NewReader("saved"))
		request.Header.Set("Origin", origin)
		response, err = app.Test(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if origin == "https://clarin.test" {
			if !strings.Contains(strings.ToLower(response.Header.Get("Access-Control-Expose-Headers")), "x-content-version") || response.Header.Get("X-Content-Version") != "7" {
				t.Fatal("content version not exposed")
			}
		} else if response.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Fatal("untrusted origin admitted")
		}
	}
}

func TestManualSendCORSPreflight(t *testing.T) {
	app := fiber.New()
	app.Use(cors.New(browserCORSConfig("https://clarin.test")))
	headers := []string{"X-Chat-ID", "X-Chat-Binding-Revision", "X-Chat-Account-ID", "X-Chat-User-ID", "X-Chat-Session-Scope"}
	req := httptest.NewRequest(http.MethodOptions, "/api/messages/send", nil)
	req.Header.Set("Origin", "https://clarin.test")
	req.Header.Set("Access-Control-Request-Method", "POST")
	req.Header.Set("Access-Control-Request-Headers", strings.Join(headers, ","))
	res, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 204 {
		t.Fatalf("preflight %d", res.StatusCode)
	}
	for _, header := range headers {
		if !strings.Contains(strings.ToLower(res.Header.Get("Access-Control-Allow-Headers")), strings.ToLower(header)) {
			t.Fatalf("missing %s", header)
		}
	}
}

func TestOnlyAllowedBrowserOriginCanVerifySessionDenial(t *testing.T) {
	app := fiber.New()
	app.Use(cors.New(browserCORSConfig("https://clarin.test")))
	app.Get("/auth/me", func(c *fiber.Ctx) error {
		c.Set("X-Clarin-Response", "1")
		return c.SendStatus(http.StatusUnauthorized)
	})
	for _, origin := range []string{"https://clarin.test", "https://other.test"} {
		req := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
		req.Header.Set("Origin", origin)
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		visible := res.Header.Get("Access-Control-Allow-Origin") == origin && strings.Contains(strings.ToLower(res.Header.Get("Access-Control-Expose-Headers")), "x-clarin-response")
		if res.StatusCode != 401 || visible != (origin == "https://clarin.test") {
			t.Fatal("unexpected origin/response marker", origin)
		}
	}
}
