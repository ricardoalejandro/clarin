package mcp

import (
	"context"
	"fmt"
	"html"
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

// Exercise the real consent handler, including the database-backed event revision.
// A stale browser tab must never approve a list it has not displayed.
func TestMCPSharedDotConsentTracksEveryRecipient(t *testing.T) {
	if os.Getenv("MCP_TEST_DATABASE_URL") == "" {
		t.Skip("requires MCP_TEST_DATABASE_URL pointing to disposable PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	h := newDotCompatibilityHarness(t, ctx, "https://qa.example.invalid", "synthetic-shared-dot-consent-key")
	callback := "https://chatgpt.com/connector/oauth/shared-" + uuid.NewString()
	phones := make([]string, 20)
	for i := range phones {
		phones[i] = fmt.Sprintf("+120255501%02d", i+1)
	}
	yes := true
	repo := h.server.repos.MCP
	client, err := repo.CreateMessagingClient(ctx, h.account, h.user, "Dot QA", callback,
		&repository.MCPSenderSelection{DeviceID: h.device, EpochID: h.epoch},
		repository.MCPClientSettings{SendOnly: &yes, EventsEnabled: &yes, EventsGroupMentions: &yes, EventsAuthorizedPhones: &phones})
	if err != nil {
		t.Fatal(err)
	}
	authorize := h.server.oauthConsentHandler(func(context.Context, string) (*service.JWTClaims, error) {
		return &service.JWTClaims{AccountID: h.account, UserID: h.user}, nil
	})
	request := func(scope, proof string) *httptest.ResponseRecorder {
		t.Helper()
		params := url.Values{"client_id": {client.ID.String()}, "redirect_uri": {callback}, "response_type": {"code"},
			"scope": {scope}, "resource": {mcpResourceURI}, "code_challenge_method": {"S256"},
			"code_challenge": {pkceChallenge(strings.Repeat("z", 50))}}
		method := http.MethodGet
		form := url.Values{}
		if proof != "" {
			method = http.MethodPost
			form.Set("decision", "allow")
			form.Set("consent", proof)
		}
		req := httptest.NewRequest(method, "/oauth/authorize?"+params.Encode(), strings.NewReader(form.Encode())).WithContext(ctx)
		req.AddCookie(&http.Cookie{Name: "auth-token", Value: "synthetic-browser"})
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", mcpPublicBaseURL)
		rec := httptest.NewRecorder()
		authorize.ServeHTTP(rec, req)
		return rec
	}
	page := func(scope string) string {
		t.Helper()
		res := request(scope, "")
		if res.Code != http.StatusOK {
			t.Fatalf("consent status %d", res.Code)
		}
		body := html.UnescapeString(res.Body.String())
		if !strings.Contains(body, "únicamente al chat") || strings.Contains(body, "Enviar mensajes y archivos directamente") || strings.Contains(body, "Leer mensajes individuales") {
			t.Fatal("shared consent promised broader capabilities than reply-only")
		}
		return body
	}
	limited := page("mcp:send")
	const scope = "mcp:send mcp:events"
	full := page(scope)
	for _, notice := range []string{"número verificado del autor", "identificador propio", "su nombre y correo electrónico", "Todo el grupo podrá ver la respuesta"} {
		if strings.Contains(limited, notice) || !strings.Contains(full, notice) {
			t.Fatal("incorrect event consent disclosure")
		}
	}
	for _, phone := range phones {
		if strings.Contains(limited, phone) || !strings.Contains(full, phone) {
			t.Fatal("consent disclosed the wrong recipient list")
		}
	}
	proof := func(body string) string {
		t.Helper()
		match := regexp.MustCompile(`name="consent" value="([^"]+)"`).FindStringSubmatch(body)
		if len(match) != 2 {
			t.Fatal("missing consent proof")
		}
		return match[1]
	}
	unchanged := proof(full)
	phones[19] = "+12025550198"
	if err := repo.ChangeMessagingClient(ctx, h.account, h.user, client.ID, "", "", nil, repository.MCPClientSettings{EventsAuthorizedPhones: &phones}); err != nil {
		t.Fatal(err)
	}
	if res := request(scope, unchanged); res.Code != http.StatusForbidden {
		t.Fatalf("stale consent accepted (%d)", res.Code)
	}
	updated := page(scope)
	if strings.Contains(updated, "+12025550120") || !strings.Contains(updated, phones[19]) {
		t.Fatal("list was not refreshed")
	}
	if res := request(scope, proof(updated)); res.Code != http.StatusSeeOther {
		t.Fatalf("fresh consent rejected (%d)", res.Code)
	}
}
