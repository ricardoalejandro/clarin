package mcp

import (
	"archive/zip"
	"bytes"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestDotCompatibilityLoginPreservesBrowserOriginAndRejectsCrossSite(t *testing.T) {
	origin := "https://qa.example.invalid"
	h := &dotCompatibilityHarness{origin: origin, setupKey: strings.Repeat("synthetic-", 4)}
	page := httptest.NewRecorder()
	h.setupHandler(page, httptest.NewRequest(http.MethodGet, origin+"/qa/", nil))
	if page.Header().Get("Referrer-Policy") != "same-origin" {
		t.Fatal("browser form policy must preserve same-origin Origin for CSRF validation")
	}
	for _, test := range []struct {
		name, requestOrigin, key string
		status                   int
	}{
		{"same origin login", origin, h.setupKey, http.StatusSeeOther},
		{"wrong key", origin, "incorrect", http.StatusForbidden},
		{"cross site", "https://other.example.invalid", h.setupKey, http.StatusForbidden},
		{"opaque origin", "null", h.setupKey, http.StatusForbidden},
		{"missing origin", "", h.setupKey, http.StatusForbidden},
	} {
		t.Run(test.name, func(t *testing.T) {
			form := url.Values{"key": {test.key}}
			req := httptest.NewRequest(http.MethodPost, origin+"/qa/login", strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Origin", test.requestOrigin)
			rec := httptest.NewRecorder()
			h.setupHandler(rec, req)
			if rec.Code != test.status {
				t.Fatalf("login status = %d, want %d", rec.Code, test.status)
			}
			cookies := rec.Result().Cookies()
			if test.status == http.StatusSeeOther {
				if len(cookies) != 1 || cookies[0].Value != h.cookie() || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
					t.Fatal("successful QA login must create the protected session cookie")
				}
			} else if len(cookies) != 0 {
				t.Fatal("rejected QA login created a session")
			}
		})
	}
}

func TestDotCompatibilityListenerRequiresExplicitContainerIsolation(t *testing.T) {
	for _, test := range []struct {
		listen                                 string
		requested, dockerEnvironment, accepted bool
	}{
		{"127.0.0.1:18091", false, false, true},
		{"[::1]:18091", false, false, true},
		{"0.0.0.0:18091", false, false, false},
		{"0.0.0.0:18091", true, false, false},
		{"0.0.0.0:18091", false, true, false},
		{"0.0.0.0:18091", true, true, true},
		{":18091", true, true, false},
		{"[::]:18091", true, true, false},
		{"192.0.2.10:18091", true, true, false},
		{"localhost:18091", true, true, false},
		{"127.0.0.1", true, true, false},
		{"127.0.0.1:", true, true, false},
	} {
		if got := validDotCompatibilityListen(test.listen, test.requested, test.dockerEnvironment); got != test.accepted {
			t.Fatalf("listener %q requested=%t Docker=%t accepted=%t", test.listen, test.requested, test.dockerEnvironment, got)
		}
	}
}

func TestDotCompatibilityOriginTranslationIsTestOnlyAndPreservesPKCE(t *testing.T) {
	origin := "https://qa.example.invalid"
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/qa/" {
			if r.Header.Get("Origin") != origin {
				t.Fatal("setup origin should not be rewritten")
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.URL.Query().Get("resource") != mcpResourceURI || r.URL.Query().Get("code_challenge") != "unchanged-challenge" || r.Header.Get("Origin") != mcpPublicBaseURL {
			t.Fatal("QA translation did not preserve internal OAuth proof inputs")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+mcpPublicBaseURL+`/.well-known/oauth-protected-resource"`)
		w.Header().Set("Location", "https://chatgpt.com/connector/oauth/exact?code=synthetic")
		_, _ = io.WriteString(w, `{"issuer":"`+mcpPublicBaseURL+`"}`)
	})
	q := url.Values{"resource": {origin + "/mcp"}, "code_challenge": {"unchanged-challenge"}}
	req := httptest.NewRequest(http.MethodGet, "/.well-known/oauth-authorization-server?"+q.Encode(), nil)
	req.Header.Set("Origin", origin)
	rec := httptest.NewRecorder()
	dotCompatibilityOriginAdapter(origin, next).ServeHTTP(rec, req)
	if rec.Body.String() != `{"issuer":"`+origin+`"}` || strings.Contains(rec.Header().Get("WWW-Authenticate"), mcpPublicBaseURL) || rec.Header().Get("Location") != "https://chatgpt.com/connector/oauth/exact?code=synthetic" {
		t.Fatal("QA metadata was not isolated or ChatGPT callback changed")
	}
	setup := httptest.NewRequest(http.MethodPost, "/qa/", nil)
	setup.Header.Set("Origin", origin)
	dotCompatibilityOriginAdapter(origin, next).ServeHTTP(httptest.NewRecorder(), setup)
}

func TestDotCompatibilityTokenResourceTranslationPreservesVerifier(t *testing.T) {
	origin := "https://qa.example.invalid"
	form := url.Values{"resource": {origin + "/mcp"}, "code_verifier": {"unchanged-verifier"}, "code": {"unchanged-code"}, "redirect_uri": {"https://chatgpt.com/connector/oauth/exact"}}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ParseForm() != nil || r.PostForm.Get("resource") != mcpResourceURI || r.PostForm.Get("code_verifier") != "unchanged-verifier" || r.PostForm.Get("code") != "unchanged-code" || r.PostForm.Get("redirect_uri") != form.Get("redirect_uri") {
			t.Fatal("QA resource translation corrupted OAuth token inputs")
		}
		w.WriteHeader(http.StatusNoContent)
	})
	req := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	dotCompatibilityOriginAdapter(origin, next).ServeHTTP(httptest.NewRecorder(), req)
}

func TestDotCompatibilityGeneratedFixturesHaveRealOriginalFormats(t *testing.T) {
	t.Setenv("MCP_EVENTS_COMPAT_FIXTURES_DIR", "")
	fixtures := dotCompatibilityFixtures(t)
	if len(fixtures) != 6 {
		t.Fatal("missing compatibility scenario")
	}
	for _, fixture := range fixtures {
		switch fixture.Kind {
		case "image":
			img, err := png.Decode(bytes.NewReader(fixture.Data))
			if err != nil || img.Bounds().Dx() != 160 || img.Bounds().Dy() != 80 {
				t.Fatal("invalid original PNG fixture")
			}
		case "pdf":
			if !bytes.HasPrefix(fixture.Data, []byte("%PDF-1.4")) || !bytes.Contains(fixture.Data, []byte("CLARIN-PDF-4729")) || !bytes.HasSuffix(fixture.Data, []byte("%%EOF\n")) {
				t.Fatal("invalid original PDF fixture")
			}
		case "docx":
			archive, err := zip.NewReader(bytes.NewReader(fixture.Data), int64(len(fixture.Data)))
			if err != nil {
				t.Fatal("invalid original DOCX fixture")
			}
			found := false
			for _, file := range archive.File {
				if file.Name == "word/document.xml" {
					source, _ := file.Open()
					data, _ := io.ReadAll(source)
					source.Close()
					found = bytes.Contains(data, []byte("CLARIN-DOCX-8136"))
				}
			}
			if !found {
				t.Fatal("missing original DOCX text")
			}
		case "audio", "video":
			if len(fixture.Data) != 0 {
				t.Fatal("missing external fixtures must remain explicitly unavailable")
			}
		}
	}
}
