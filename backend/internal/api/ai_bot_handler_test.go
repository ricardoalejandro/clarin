package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/aibot"
	"github.com/naperu/clarin/internal/repository"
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
		{repository.ErrAIPrivateRate, http.StatusTooManyRequests},
		{repository.ErrAIBotSending, http.StatusConflict},
		{repository.ErrAIPrivateDaily, http.StatusTooManyRequests},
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
		retryAfter := ""
		if test.cause == repository.ErrAIPrivateRate {
			retryAfter = "60"
		}
		if got := res.Header.Get("Retry-After"); got != retryAfter {
			t.Fatalf("Retry-After for %v = %q, want %q", test.cause, got, retryAfter)
		}
	}
}

func TestAIBotConversationRejectsInvalidControlBeforeAccess(t *testing.T) {
	app := fiber.New()
	s := &Server{}
	app.Post("/:id/conversations/:chat", s.controlAIBotConversation)
	for _, tc := range []struct {
		field   string
		invalid any
	}{{"confirmed", false}, {"action", "activate"}, {"version", strings.Repeat("z", 64)}, {"version", strings.Repeat("f", 63)}, {"publication_id", uuid.Nil}, {"account_id", uuid.New()}} {
		data := map[string]any{"confirmed": true, "action": "resume", "version": strings.Repeat("f", 64), "publication_id": uuid.New()}
		data[tc.field] = tc.invalid
		encoded, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "/"+uuid.NewString()+"/conversations/"+uuid.NewString(), bytes.NewReader(encoded))
		req.Header.Set("Content-Type", "application/json")
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: status %d", tc.field, res.StatusCode)
		}
	}
}
