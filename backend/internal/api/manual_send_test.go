package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
)

func TestManualQRTurnBeforeRecordingStanza(t *testing.T) {
	ctx := context.Background()
	a, d, chat := uuid.New(), uuid.New(), uuid.New()
	for _, tc := range []struct {
		name, jid string
		busy      error
		code      string
		legacy    bool
		want      string
	}{
		{"bot sending", "51900000001@s.whatsapp.net", repository.ErrAIBotSending, "ai_bot_sending", false, "reserve"},
		{"timeout", "51900000001@s.whatsapp.net", context.DeadlineExceeded, "ai_bot_reservation_unavailable", false, "reserve"},
		{"manual", "51900000001@s.whatsapp.net", nil, "", false, "reserve,record"},
		{"legacy manual", "51900000001@s.whatsapp.net", nil, "", true, "reserve"},
		{"group", "51900000001@g.us", repository.ErrAIBotSending, "", false, "record"},
		{"private identifier", "51900000001@lid", repository.ErrAIBotSending, "", false, "record"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := manualSend{account: a, device: d, target: &domain.Chat{ID: chat, JID: tc.jid}}
			var events []string
			send := domain.MessageSendContext{ChatID: chat}
			if !tc.legacy {
				send.RecordProviderAttempt = func(_ context.Context, device uuid.UUID, stanza string) error {
					if device != d || stanza != "s1" {
						t.Fatal("rewrote the receipt")
					}
					events = append(events, "record")
					m.stanza = stanza
					return nil
				}
			}
			m.protectManualTurn(&send, func(_ context.Context, account, device, peer uuid.UUID) error {
				if account != a || device != d || peer != chat {
					t.Fatal("wrong account, line or peer")
				}
				events = append(events, "reserve")
				return tc.busy
			})
			if len(events) > 0 {
				t.Fatal("reserved during preparation")
			}
			err := send.RecordProviderAttempt(ctx, d, "s1")
			if strings.Join(events, ",") != tc.want {
				t.Fatalf("unexpected order %v", events)
			}
			if tc.code != "" {
				if !errors.Is(err, repository.ErrAIBotControl) || m.botProblem == nil || m.botProblem.status != 409 || m.botProblem.code != tc.code || m.stanza != "" {
					t.Fatalf("unsafe replay state: %v %+v", err, m.botProblem)
				}
			} else if err != nil || m.botProblem != nil {
				t.Fatalf("unexpected rejection: %v", err)
			}
		})
	}
}

func TestManualSendScopeAndBinding(t *testing.T) {
	s := &Server{}
	a, u, d, chat := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	app := fiber.New()
	app.Post("/send", func(c *fiber.Ctx) error {
		c.Locals("claims", &service.JWTClaims{UserID: u, AccountID: a, SessionID: "original"})
		c.Locals("auth_session", service.AuthSessionSnapshot{Scope: "scope", AccountID: a})
		return c.Next()
	}, s.prepareManualSend, func(c *fiber.Ctx) error { return c.SendStatus(204) })
	for _, tc := range []struct {
		name, header, value string
		want                int
	}{
		{"valid", "", "", 204},
		{"actor", "X-Chat-User-ID", uuid.NewString(), 409},
		{"account", "X-Chat-Account-ID", uuid.NewString(), 409},
		{"session", "X-Chat-Session-Scope", "replaced", 409},
		{"missing user", "X-Chat-User-ID", "", 409},
		{"different target", "X-Chat-ID", uuid.NewString(), 409},
		{"invalid revision", "X-Chat-Binding-Revision", "-1", 409},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload := fmt.Sprintf(`{"client_operation_id":%q,"device_id":%q,"chat_id":%q,"to":"test"}`, uuid.NewString(), d, chat)
			r := httptest.NewRequest("POST", "/send", strings.NewReader(payload))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-Chat-ID", chat.String())
			r.Header.Set("X-Chat-Binding-Revision", "4")
			r.Header.Set("X-Chat-Account-ID", a.String())
			r.Header.Set("X-Chat-User-ID", u.String())
			r.Header.Set("X-Chat-Session-Scope", "scope")
			if tc.header != "" {
				r.Header.Set(tc.header, tc.value)
			}
			res, err := app.Test(r)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != tc.want {
				t.Fatalf("status %d, want %d", res.StatusCode, tc.want)
			}
		})
	}
}

func TestManualSendAckIsPrivateAndExact(t *testing.T) {
	m := manualSend{account: uuid.New(), user: uuid.New(), device: uuid.New(), chat: uuid.New(), stanza: "provider"}
	op := uuid.New()
	msg := domain.Message{AccountID: m.account, DeviceID: &m.device, ChatID: m.chat, MessageID: m.stanza, Sender: &domain.MessageSender{UserID: &m.user, Origin: "manual"}, ID: uuid.New(), SendOperationID: &op, IsFromMe: true, Body: strPtr("private-body")}
	ack := m.ack(op, &msg)
	if ack == nil || ack.AccountID != m.account.String() || ack.DeviceID != m.device.String() || ack.RequiredPermission != domain.PermChats || len(ack.TargetUserIDs) != 1 || ack.TargetUserIDs[0] != m.user || ack.Event != "message_send_ack" {
		t.Fatal("wrong receipt audience")
	}
	out, err := json.Marshal(ack)
	if err != nil || strings.Contains(string(out), "private-body") || !strings.Contains(string(out), op.String()) {
		t.Fatal("receipt must only contain identifiers")
	}
	public, _ := json.Marshal(msg)
	if strings.Contains(string(public), op.String()) {
		t.Fatal("private operation leaked into public message")
	}
	other := uuid.New()
	for _, change := range []func(*domain.Message){
		func(v *domain.Message) { v.AccountID = other }, func(v *domain.Message) { v.DeviceID = &other }, func(v *domain.Message) { v.ChatID = other },
		func(v *domain.Message) { v.MessageID = "other" }, func(v *domain.Message) { v.SendOperationID = &other },
		func(v *domain.Message) { v.Sender = &domain.MessageSender{UserID: &other} }, func(v *domain.Message) { v.IsFromMe = false },
	} {
		copy := msg
		change(&copy)
		if m.ack(op, &copy) != nil {
			t.Fatal("unrelated confirmation accepted")
		}
	}
}

// Uses the disposable PostgreSQL database provisioned by TestChatAttentionIntegration.
func testManualSendLedger(t *testing.T, s *Server, chat *domain.Chat, actor, other, device uuid.UUID, source domain.Message) {
	app := fiber.New()
	account := chat.AccountID
	user := actor
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("claims", &service.JWTClaims{UserID: user, AccountID: account, SessionID: "test"})
		c.Locals("auth_session", service.AuthSessionSnapshot{Scope: "voice-scope", AccountID: account})
		c.Locals("account_id", account)
		c.Locals("user_id", user)
		return c.Next()
	})
	app.Get("/operations/:id", s.handleManualSendOutcome)
	dispatches := 0
	mode := "upload"
	stanza := "queue-stanza"
	app.Post("/send", s.prepareManualSend, s.messageActorMiddleware, func(c *fiber.Ctx) error {
		if mode == "upload" {
			return c.Status(503).JSON(fiber.Map{"success": false})
		}
		v, ok := domain.MessageSendContextFrom(c.Context())
		if !ok || v.OperationID == nil || v.RecordProviderAttempt == nil {
			return fiber.ErrInternalServerError
		}
		if err := v.RecordProviderAttempt(c.Context(), device, stanza); err != nil {
			return err
		}
		dispatches++
		if mode == "timeout" {
			return c.Status(502).JSON(fiber.Map{"success": false})
		}
		row := source
		row.ID = uuid.Nil
		row.MessageID = stanza
		if mode == "voice" {
			var req struct {
				AudioPTT bool   `json:"audio_ptt"`
				Kind     string `json:"media_type"`
				URL      string `json:"media_url"`
			}
			if c.BodyParser(&req) != nil || !req.AudioPTT {
				return fiber.ErrBadRequest
			}
			url, ok := s.manualVoiceNoteURL(c, account, req.Kind, req.URL)
			if !ok {
				return fiber.ErrBadRequest
			}
			row.MessageType, row.Body, row.MediaURL, row.AudioPTT = &req.Kind, strPtr(""), &url, &req.AudioPTT
			row.MediaMimetype = strPtr("audio/ogg; codecs=opus")
		}
		if err := s.repos.Message.Create(c.Context(), &row); err != nil {
			return err
		}
		return c.JSON(fiber.Map{"success": true, "message": row})
	})
	op := uuid.New()
	payload := func() string {
		return fmt.Sprintf(`{"chat_id":%q,"to":%q,"device_id":%q,"client_operation_id":%q,"body":"same"}`, chat.ID, chat.JID, device, op)
	}
	request := func(method, raw string, code int) []byte {
		t.Helper()
		path := "/send"
		if method == "GET" {
			path = "/operations/" + op.String()
		}
		r := httptest.NewRequest(method, path, strings.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Chat-Account-ID", account.String())
		r.Header.Set("X-Chat-User-ID", user.String())
		if mode == "voice" {
			r.Header.Set("X-Chat-Session-Scope", "voice-scope")
		}
		res, err := app.Test(r, 10000)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != code {
			t.Fatalf("%s %s: got %d want %d", method, mode, res.StatusCode, code)
		}
		if method == "GET" && !strings.Contains(res.Header.Get("Cache-Control"), "no-store") {
			t.Fatal("cacheable receipt")
		}
		rawBytes, _ := io.ReadAll(res.Body)
		return rawBytes
	}
	check := func(state string, confirmed bool) {
		t.Helper()
		var data struct {
			State     string          `json:"state"`
			Message   *domain.Message `json:"message"`
			Operation uuid.UUID       `json:"operation_id"`
		}
		if json.Unmarshal(request("GET", "", 200), &data) != nil || data.Operation != op || data.State != state || (data.Message != nil) != confirmed {
			t.Fatalf("expected %s, confirmed=%t, got %s", state, confirmed, data.State)
		}
		if confirmed && (data.Message.ChatID != chat.ID || data.Message.DeviceID == nil || *data.Message.DeviceID != device || data.Message.MessageID != stanza) {
			t.Fatal("wrong row returned")
		}
	}
	request("GET", "", 404)
	request("POST", payload(), 503)
	check("failed", false)
	mode = "timeout"
	request("POST", payload(), 409)
	check("uncertain", false)
	request("POST", payload(), 409)
	request("POST", strings.Replace(payload(), "same", "changed", 1), 409)
	if dispatches != 1 {
		t.Fatal("ambiguous operation re-dispatched")
	}
	account = other
	request("GET", "", 404)
	account = chat.AccountID
	user = uuid.New()
	request("GET", "", 404)
	user = actor
	echo := source
	echo.ID = uuid.Nil
	echo.Sender = &domain.MessageSender{Origin: "whatsapp_external"}
	echo.SendOperationID = nil
	echo.MessageID = stanza
	ctx := context.Background()
	if err := s.repos.Message.Create(ctx, &echo); err != nil {
		t.Fatal(err)
	}
	change := func(column string, id uuid.UUID) {
		t.Helper()
		if _, err := s.repos.DB().Exec(ctx, "UPDATE chat_send_operations SET "+column+"=$3 WHERE account_id=$1 AND id=$2", account, op, id); err != nil {
			t.Fatal(err)
		}
	}
	change("provider_device_id", uuid.New())
	check("uncertain", false)
	change("provider_device_id", device)
	change("provider_chat_id", uuid.New())
	check("uncertain", false)
	change("provider_chat_id", chat.ID)
	check("sent", true)
	request("POST", payload(), 200)
	if dispatches != 1 {
		t.Fatal("echo caused duplicate dispatch")
	}
	mode = "confirmed"
	stanza = "second-stanza"
	op = uuid.New()
	request("POST", payload(), 200)
	check("sent", true)
	request("POST", payload(), 200)
	if dispatches != 2 {
		t.Fatal("separate intentions with identical contents must each be sent once")
	}
	// A matching stanza on an incoming message cannot be claimed by a send.
	incoming := source
	incoming.ID, incoming.MessageID = uuid.Nil, "in-1"
	auth := domain.WithMessageSendContext(ctx, domain.MessageSendContext{
		AccountID: account, ChatID: chat.ID, DeviceSessionFingerprint: "synthetic",
		Sender: domain.MessageSender{Origin: "manual", UserID: &actor}, OperationID: &op,
	})
	if err := s.repos.Message.Create(auth, &incoming); err == nil {
		t.Fatal("outgoing operation captured an incoming message")
	}
	// A lost HTTP response must not dispatch a second recording. Changing
	// only its PTT flag must conflict, even when the media bytes are identical.
	mode, stanza, op = "voice", "voice-stanza", uuid.New()
	mediaURL := mediaProxyURLFromObjectKey(account.String() + "/uploads/voice.ogg")
	recording := fmt.Sprintf(`{"chat_id":%q,"to":%q,"device_id":%q,"client_operation_id":%q,"media_type":"audio","audio_ptt":true,"media_url":%q}`,
		chat.ID, chat.JID, device, op, mediaURL+"?media_preview=synthetic")
	request("POST", recording, 200)
	check("sent", true)
	for _, response := range [][]byte{request("GET", "", 200), request("POST", recording, 200)} {
		var replay struct {
			Message domain.Message `json:"message"`
		}
		if json.Unmarshal(response, &replay) != nil || replay.Message.AudioPTT == nil || !*replay.Message.AudioPTT ||
			replay.Message.MediaURL == nil || *replay.Message.MediaURL != mediaURL {
			t.Fatal("voice note did not survive canonical receipt and replay")
		}
	}
	request("POST", strings.Replace(recording, `"audio_ptt":true`, `"audio_ptt":false`, 1), 409)
	if dispatches != 3 {
		t.Fatal("voice note dispatched more than once")
	}
}

func TestManualSendUploadRequiresOriginalActor(t *testing.T) {
	s := &Server{}
	user, account := uuid.New(), uuid.New()
	app := fiber.New()
	app.Post("/upload", func(c *fiber.Ctx) error {
		c.Locals("claims", &service.JWTClaims{UserID: user, AccountID: account, Permissions: []string{domain.PermChats}})
		c.Locals("auth_session", service.AuthSessionSnapshot{Scope: "active", AccountID: account})
		return c.Next()
	}, s.verifyManualUploadActor, func(c *fiber.Ctx) error { return c.SendStatus(204) })
	for _, tc := range []struct {
		scope  string
		status int
	}{{"active", 204}, {"stale", 409}, {"", 204}} {
		r := httptest.NewRequest("POST", "/upload", nil)
		if tc.scope != "" {
			r.Header.Set("X-Chat-Account-ID", account.String())
			r.Header.Set("X-Chat-User-ID", user.String())
			r.Header.Set("X-Chat-Session-Scope", tc.scope)
		}
		res, err := app.Test(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != tc.status {
			t.Fatalf("upload status %d, want %d", res.StatusCode, tc.status)
		}
	}
}
