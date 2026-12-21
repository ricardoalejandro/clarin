package api

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/service"
)

func TestManualVoiceNoteRejectsInvalidSendBeforeProvider(t *testing.T) {
	account, user, chat, device, op := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	s := &Server{}
	app := fiber.New()
	app.Post("/api/messages/send", func(c *fiber.Ctx) error {
		c.Locals("claims", &service.JWTClaims{UserID: user, AccountID: account, SessionID: "test"})
		c.Locals("auth_session", service.AuthSessionSnapshot{AccountID: account, Scope: "scope"})
		c.Locals("account_id", account)
		return c.Next()
	}, s.prepareManualSend, func(c *fiber.Ctx) error {
		actor := domain.MessageSendContext{
			AccountID: account, ChatID: chat, OperationID: &op,
			Sender: domain.MessageSender{UserID: &user, Origin: c.Get("Test-Origin", "manual")},
		}
		c.Context().SetUserValue(domain.MessageSendContextKey, actor)
		return c.Next()
	}, s.handleSendMessage)
	local := mediaProxyURLFromObjectKey(account.String() + "/uploads/voice.ogg")
	for _, tc := range []struct {
		name, field string
		value       any
		status      int
		code        string
	}{
		{"missing recording", "media_url", "", 422, "audio_voice_invalid"},
		{"text", "media_type", "text", 422, "audio_voice_invalid"},
		{"audio file as document", "media_type", "document", 422, "audio_voice_invalid"},
		{"caption", "body", "keep me", 422, "audio_caption_unsupported"},
		{"remote URL", "media_url", "https://example.invalid" + local, 422, "audio_voice_invalid"},
		{"foreign account", "media_url", strings.Replace(local, account.String(), uuid.NewString(), 1), 422, "audio_voice_invalid"},
		{"path traversal", "media_url", local + "/../another.ogg", 422, "audio_voice_invalid"},
		{"invalid type", "audio_ptt", "true", 400, "Invalid request"},
		{"missing operation", "client_operation_id", "", 400, ""},
		{"missing session", "header", "X-Chat-Session-Scope", 422, "audio_voice_invalid"},
		{"quick replies", "origin", "quick_reply", 422, "audio_voice_invalid"},
		{"local URL still requires publication grant", "media_url", local + "?media_preview=fake", 403, "media_access_denied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload := fiber.Map{"client_operation_id": op, "device_id": device, "chat_id": chat,
				"to": "51999000001@s.whatsapp.net", "media_url": local, "media_type": "audio", "audio_ptt": true}
			if tc.field != "header" && tc.field != "origin" {
				payload[tc.field] = tc.value
			}
			raw, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest("POST", "/api/messages/send", strings.NewReader(string(raw)))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Chat-Account-ID", account.String())
			req.Header.Set("X-Chat-User-ID", user.String())
			req.Header.Set("X-Chat-Session-Scope", "scope")
			if tc.field == "header" {
				req.Header.Del(tc.value.(string))
			}
			if tc.field == "origin" {
				req.Header.Set("Test-Origin", tc.value.(string))
			}
			resp, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != tc.status || !strings.Contains(string(body), tc.code) {
				t.Fatalf("got %d %s", resp.StatusCode, body)
			}
		})
	}
}
