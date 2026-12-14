package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
)

func TestConfirmUnlinkedRequiresAccountAdminAndExplicitConfirmation(t *testing.T) {
	account, actor, id, op := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	base := fmt.Sprintf(`{"operation_id":"%s","attempts":12,"confirmed_unlinked":true}`, op)
	for _, tc := range []struct {
		name, body string
		status     int
		fail       error
	}{
		{"confirmed", base, 200, nil},
		{"global_with_agent_role", base, 403, nil},
		{"another_account", base, 403, nil},
		{"no_claims", base, 403, nil},
		{"no_consent", strings.Replace(base, "true", "false", 1), 400, nil},
		{"omitted_consent", strings.Replace(base, `,"confirmed_unlinked":true`, "", 1), 400, nil},
		{"wrong_attempt", strings.Replace(base, `"attempts":12`, `"attempts":1`, 1), 400, nil},
		{"operation_required", strings.Replace(base, op.String(), uuid.Nil.String(), 1), 400, nil},
		{"missing_device", base, 404, repository.ErrDeviceNotFound},
		{"lease_changed", base, 409, repository.ErrDeviceDeletionChanged},
		{"different_session", base, 409, repository.ErrDeviceSessionConflict},
		{"database_error", base, 503, errors.New("private failure")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := fiber.New()
			calls := 0
			app.Post("/:id", func(c *fiber.Ctx) error {
				c.Locals("account_id", account)
				c.Locals("user_id", actor)
				claims := &service.JWTClaims{UserID: actor, AccountID: account, Role: domain.RoleAdmin, IsAdmin: true}
				if tc.name == "global_with_agent_role" {
					claims.Role = "agent"
					claims.IsSuperAdmin = true
				}
				if tc.name == "another_account" {
					claims.AccountID = uuid.New()
				}
				if tc.name != "no_claims" {
					c.Locals("claims", claims)
				}
				jid, code := "synthetic", "whatsapp_cleanup_connection"
				device := &domain.Device{AccountID: account, JID: &jid, Deletion: &domain.DeviceDeletionStatus{OperationID: op, Phase: "pending", State: "paused", Attempts: 12, ErrorCode: &code}}
				applyUnlinkConfirmationPolicy(c, device)
				if device.Deletion.CanConfirmUnlinked != (tc.status != 403) {
					t.Error("action visibility does not reflect membership")
				}
				code = "whatsapp_session_identity_conflict"
				applyUnlinkConfirmationPolicy(c, device)
				if device.Deletion.CanConfirmUnlinked {
					t.Error("offered confirmation for an identity conflict")
				}
				return confirmUnlinkedDevice(c, func(ctx context.Context, a, d, o, u uuid.UUID, attempt int) (*domain.DeviceDeletionResult, error) {
					calls++
					if a != account || d != id || o != op || u != actor || attempt != 12 {
						t.Error("wrong scope")
					}
					if _, ok := ctx.Deadline(); !ok {
						t.Error("no timeout")
					}
					return &domain.DeviceDeletionResult{DeviceID: id, OperationID: op, DeletionStatus: "completed", CleanupScope: "local"}, tc.fail
				})
			})
			req := httptest.NewRequest("POST", "/"+id.String(), strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json; charset=utf-8")
			res, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			var body map[string]any
			if err = json.NewDecoder(res.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if res.StatusCode != tc.status || body["success"] != (tc.status == 200) || strings.Contains(fmt.Sprint(body), "private failure") {
				t.Fatalf("status %d, body %v", res.StatusCode, body)
			}
			if (tc.status == 400 || tc.status == 403) && calls != 0 {
				t.Fatal("mutation before authorization")
			}
			if tc.status == 200 && (calls != 1 || body["cleanup_scope"] != "local" || body["operation_id"] != op.String() || body["device_id"] != id.String() || body["deletion_status"] != "completed") {
				t.Fatal("wrong completion response")
			}
		})
	}
}
