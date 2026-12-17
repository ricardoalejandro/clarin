package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
)

func TestOAuthCallbackStateThroughLogin(t *testing.T) {
	const state = "opaque+/=%&?# state"
	path := "/oauth/authorize?" + url.Values{"state": {state}, "response_type": {"code"}}.Encode()
	res := httptest.NewRecorder()
	redirectOAuthLogin(res, httptest.NewRequest(http.MethodGet, path, nil))
	location, err := url.Parse(res.Header().Get("Location"))
	if err != nil || res.Code != http.StatusFound || location.Path != "/login" || location.Query().Get("next") != mcpPublicBaseURL+path {
		t.Fatal("login did not preserve the exact OAuth authorization request")
	}
}

func TestOAuthCallbackStateHTTP(t *testing.T) {
	if os.Getenv("MCP_TEST_DATABASE_URL") == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	h := newDotCompatibilityHarness(t, ctx, "https://qa.example.invalid", "synthetic-callback")
	callback := "https://chatgpt.com/connector/oauth/fixture-" + uuid.NewString()
	client, err := h.server.repos.MCP.CreateMessagingClient(ctx, h.account, h.user, "Callback QA", callback, nil, repository.MCPClientSettings{})
	if err != nil {
		t.Fatal("could not register callback fixture")
	}
	// Invoke the real consent handler directly. The QA origin adapter parses
	// and re-encodes the query, which would hide invalid percent escapes.
	handler := h.server.oauthConsentHandler(func(context.Context, string) (*service.JWTClaims, error) {
		return &service.JWTClaims{AccountID: h.account, UserID: h.user}, nil
	})
	query := url.Values{
		"client_id": {client.ID.String()}, "redirect_uri": {callback}, "response_type": {"code"},
		"resource": {mcpResourceURI}, "scope": {mcpOAuthScope}, "code_challenge_method": {"S256"},
		"code_challenge": {pkceChallenge(strings.Repeat("a", 50))},
	}
	request := func(suffix string, form url.Values, want int) *httptest.ResponseRecorder {
		t.Helper()
		method := http.MethodGet
		if form != nil {
			method = http.MethodPost
		}
		req := httptest.NewRequest(method, "/oauth/authorize?"+query.Encode()+suffix, strings.NewReader(form.Encode())).WithContext(ctx)
		req.AddCookie(&http.Cookie{Name: "auth-token", Value: h.cookie()})
		req.Header.Set("Origin", mcpPublicBaseURL)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != want || res.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("expected uncacheable HTTP %d, got %d", want, res.Code)
		}
		if want != http.StatusSeeOther && res.Header().Get("Location") != "" {
			t.Fatal("unexpected OAuth redirect")
		}
		return res
	}
	for _, invalid := range []string{"&state=", "&state=bad%XX", "&state=a&state=b", "&state=a&state=%XX"} {
		request(invalid, nil, http.StatusBadRequest)
	}
	const state = "opaque+/=%&?# state"
	suffix := "&state=" + url.QueryEscape(state)
	for _, decision := range []string{"deny", "allow"} {
		page := request(suffix, nil, http.StatusOK)
		proof := regexp.MustCompile(`name="consent" value="([^"]+)"`).FindStringSubmatch(page.Body.String())
		if len(proof) != 2 {
			t.Fatal("missing consent proof")
		}
		form := url.Values{"consent": {proof[1]}, "decision": {decision}}
		request("&state=changed", form, http.StatusForbidden)
		res := request(suffix, form, http.StatusSeeOther)
		locations := res.Header().Values("Location")
		if len(locations) != 1 || !strings.HasPrefix(locations[0], callback+"?") {
			t.Fatal("expected one redirect to the registered callback")
		}
		params, err := url.ParseQuery(strings.TrimPrefix(locations[0], callback+"?"))
		if err != nil || len(params) != 2 || len(params["state"]) != 1 || params.Get("state") != state {
			t.Fatal("OAuth callback lost or changed the caller state")
		}
		if decision == "deny" {
			if len(params["error"]) != 1 || params.Get("error") != "access_denied" {
				t.Fatal("denial did not return only the error and state")
			}
		} else if len(params["code"]) != 1 || params.Get("code") == "" {
			t.Fatal("approval did not return exactly one code")
		}
	}
}
