package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/naperu/clarin/internal/repository"
)

func TestWriteAdminAccountPurgeError(t *testing.T) {
	const privateDetail = "private purge detail"
	databaseErr := func(code string) error {
		return fmt.Errorf("purge account table survey_templates: %w", &pgconn.PgError{Code: code, Message: privateDetail})
	}
	for _, tc := range []struct {
		name   string
		err    error
		status int
		code   string
		action string
	}{
		{"confirmation changed", repository.ErrAccountPurgeConfirmation, 409, "account_changed", "revisa el nombre"},
		{"serialization conflict", databaseErr("40001"), 409, "account_purge_conflict", "vuelve a intentarlo"},
		{"deadlock", databaseErr("40P01"), 409, "account_purge_conflict", "vuelve a intentarlo"},
		{"unexpected database error", databaseErr("23503"), 500, "account_purge_failed", "Actualiza la lista"},
		{"unexpected error", errors.New(privateDetail), 500, "account_purge_failed", "Actualiza la lista"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := fiber.New()
			app.Delete("/", func(c *fiber.Ctx) error { return writeAdminAccountPurgeError(c, tc.err) })
			response, err := app.Test(httptest.NewRequest("DELETE", "/", nil), 5000)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			var body map[string]any
			if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			message, _ := body["error"].(string)
			if response.StatusCode != tc.status || body["success"] != false || body["code"] != tc.code ||
				len(body) != 3 || !strings.Contains(message, tc.action) ||
				strings.Contains(message, privateDetail) || strings.Contains(message, "survey_templates") {
				t.Fatalf("unexpected response: HTTP %d %#v", response.StatusCode, body)
			}
		})
	}
}
