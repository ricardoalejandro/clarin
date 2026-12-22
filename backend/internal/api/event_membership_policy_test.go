package api

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
)

func TestEventMembershipCSVChanges(t *testing.T) {
	for _, summary := range []csvImportSummary{{Created: 1}, {Updated: 1}, {Created: 1, Updated: 1}} {
		if !summary.hasChanges() {
			t.Fatal("a CSV with new or updated records must trigger event reconciliation")
		}
	}
	if (csvImportSummary{Skipped: 1, Duplicates: 1}).hasChanges() {
		t.Fatal("skipped rows alone must not trigger reconciliation")
	}
}

func TestEventMembershipEnableStrictRequiresActiveAccountAdmin(t *testing.T) {
	account, user := uuid.New(), uuid.New()
	for _, claims := range []*service.JWTClaims{
		{AccountID: account, UserID: user, Permissions: []string{domain.PermEvents}, IsAdmin: true},
		{AccountID: uuid.New(), UserID: user, Role: domain.RoleAdmin},
		{AccountID: account, UserID: uuid.New(), Role: domain.RoleAdmin},
	} {
		app := fiber.New()
		server := &Server{}
		app.Post("/events/:id/reconcile", func(c *fiber.Ctx) error {
			c.Locals("account_id", account)
			c.Locals("user_id", user)
			c.Locals("claims", claims)
			return server.handleReconcileEventMembership(c)
		})
		req := httptest.NewRequest(http.MethodPost, "/events/"+uuid.NewString()+"/reconcile", strings.NewReader(`{"apply":true,"enable_strict":true}`))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("unexpected status for unauthorized policy change: %d", resp.StatusCode)
		}
	}
}

func TestEventMembershipErrorsDoNotExposeStorageDetails(t *testing.T) {
	for _, test := range []struct {
		err    error
		status int
		want   string
	}{
		{errors.New("private SQL detail"), 500, "No se pudo completar"},
		{repository.ErrEventRulePreviewStale, 409, "EVENT_RULE_VERSION_CONFLICT"},
		{repository.ErrEventMembershipAuditOnly, 409, "EVENT_MEMBERSHIP_AUDIT_ONLY"},
	} {
		app := fiber.New()
		app.Get("/", func(c *fiber.Ctx) error { return writeEventMembershipError(c, test.err) })
		resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/", nil))
		if err != nil {
			t.Fatal(err)
		}
		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil || resp.StatusCode != test.status || !strings.Contains(string(body), test.want) || strings.Contains(string(body), "private SQL detail") {
			t.Fatalf("unexpected membership error: %d %q, %v", resp.StatusCode, body, readErr)
		}
	}
}
