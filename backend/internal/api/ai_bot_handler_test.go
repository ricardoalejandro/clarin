package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/naperu/clarin/internal/aibot"
)

func TestAIBotProviderDiagnostics(t *testing.T) {
	for _, test := range []struct {
		cause  error
		status int
	}{
		{aibot.ErrKey, http.StatusFailedDependency},
		{aibot.ErrCertificate, http.StatusFailedDependency},
		{aibot.ErrTimeout, http.StatusFailedDependency},
		{aibot.ErrNetwork, http.StatusFailedDependency},
		{aibot.ErrUnsafe, http.StatusFailedDependency},
		{aibot.ErrQuota, http.StatusTooManyRequests},
		{aibot.ErrUnavailable, http.StatusBadGateway},
	} {
		app := fiber.New()
		app.Post("/", func(c *fiber.Ctx) error { return aiFailure(c, test.cause) })
		res, err := app.Test(httptest.NewRequest(http.MethodPost, "/", nil))
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			Success *bool  `json:"success"`
			Error   string `json:"error"`
		}
		err = json.NewDecoder(res.Body).Decode(&result)
		res.Body.Close()
		if err != nil || res.StatusCode != test.status || result.Success == nil || *result.Success || result.Error != test.cause.Error() {
			t.Fatalf("missing or incorrect diagnostic for %v (status %d)", test.cause, res.StatusCode)
		}
	}
}
