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
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/whatsapp"
)

func TestDeviceDeletionRetryTargetsOnlyCurrentAccountOperation(t *testing.T) {
	account, device, op := uuid.New(), uuid.New(), uuid.New()
	valid := fmt.Sprintf(`{"operation_id":"%s","attempts":7,"account_id":"%s"}`, op, uuid.New())
	for _, tc := range []struct {
		name, body string
		err        error
		status     int
	}{
		{"queued", valid, nil, 202},
		{"missing_operation", `{"attempts":7}`, nil, 400},
		{"missing_attempt", fmt.Sprintf(`{"operation_id":"%s"}`, op), nil, 400},
		{"obsolete", valid, repository.ErrDeviceDeletionChanged, 409},
		{"foreign", valid, repository.ErrDeviceNotFound, 404},
		{"storage", valid, errors.New("private material"), 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := fiber.New()
			calls := 0
			app.Post("/:id/deletion/retry", func(c *fiber.Ctx) error {
				c.Locals("account_id", account)
				return retryDeviceDeletion(c, func(ctx context.Context, a, d, o uuid.UUID, attempts int) error {
					calls++
					if a != account || d != device || o != op || attempts != 7 {
						t.Error("incorrect operation")
					}
					if _, ok := ctx.Deadline(); !ok {
						t.Error("unbounded retry")
					}
					return tc.err
				})
			})
			req := httptest.NewRequest("POST", "/"+device.String()+"/deletion/retry", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			res, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			var body map[string]any
			if err = json.NewDecoder(res.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if res.StatusCode != tc.status || body["success"] != (tc.status == 202) || strings.Contains(fmt.Sprint(body), "private material") {
				t.Fatalf("status=%d body=%v", res.StatusCode, body)
			}
			if tc.status == 202 && (body["device_id"] != device.String() || body["operation_id"] != op.String() || body["deletion_status"] != "pending") {
				t.Fatalf("missing confirmation: %v", body)
			}
			if (tc.status == 400 && calls != 0) || (tc.status != 400 && calls != 1) {
				t.Fatalf("writes=%d", calls)
			}
		})
	}
}

func TestDeviceActionsExposeLifecycleConflictsWithoutProviderMaterial(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"busy", whatsapp.ErrDeviceLifecycleBusy, 503, "device_lifecycle_busy"},
		{"pending", fmt.Errorf("wrapped: %w", repository.ErrDeviceDeleting), 409, "device_deleting"},
		{"foreign_or_missing", repository.ErrDeviceNotFound, 404, "device_not_found"},
		{"identity_changed", repository.ErrDeviceSessionConflict, 409, "device_session_identity_conflict"},
		{"connection_failed", fmt.Errorf("private-material: %w", whatsapp.ErrDeviceConnectionFailed), 503, "whatsapp_connection_failed"},
		{"relink_required", fmt.Errorf("private-material: %w", whatsapp.ErrDeviceRelinkRequired), 409, "whatsapp_relink_required"},
		{"provider_failure", errors.New("provider session private-material"), 500, "device_action_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := fiber.New()
			app.Post("/device", func(c *fiber.Ctx) error { return deviceActionFailure(c, tc.err) })
			response, err := app.Test(httptest.NewRequest("POST", "/device", nil))
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			var body struct {
				Success bool   `json:"success"`
				Code    string `json:"code"`
				Error   string `json:"error"`
			}
			if err = json.NewDecoder(response.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if response.StatusCode != tc.status || body.Code != tc.code || body.Success {
				t.Fatalf("status=%d body=%+v", response.StatusCode, body)
			}
			if strings.Contains(body.Error, "private-material") {
				t.Fatal("provider error was exposed")
			}
		})
	}
}
