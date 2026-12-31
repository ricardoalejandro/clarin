package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/whatsappcloud"
)

func TestAIRequestTrialExpiry(t *testing.T) {
	cipher, err := whatsappcloud.NewTokenCipher(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	state := trialConversation{Phone: "unknown", Question: "register", Presented: true, People: []domain.AIRequestPerson{{Role: "primary", State: "draft", Fields: map[string]string{"full_name": "Ada Prueba"}}}}
	result := fiber.Map{}
	scope := trialContextScope([]byte("session-A"))
	if err := state.attach(cipher, scope, result, now); err != nil {
		t.Fatal(err)
	}
	token := result["conversation_token"].(string)
	for _, tc := range []struct {
		offset          time.Duration
		valid, question bool
	}{
		{-time.Second, false, false}, {0, true, true}, {599 * time.Second, true, true}, {10 * time.Minute, true, false}, {1799 * time.Second, true, false}, {30 * time.Minute, false, false},
	} {
		got, err := readTrialContext(cipher, scope, token, state.Phone, now.Add(tc.offset))
		if (err == nil) != tc.valid || (got.Question != "") != tc.question || tc.valid && (len(got.People) != 1 || got.People[0].Fields["full_name"] != "Ada Prueba") {
			t.Fatalf("%v: wrong validity window", tc.offset)
		}
	}
	for _, bad := range []string{token + "A", strings.Repeat("a", 56*1024+1), "not-a-token="} {
		if _, err := readTrialContext(cipher, scope, bad, state.Phone, now); err == nil {
			t.Fatal("accepted malformed trial context")
		}
	}
	if _, err := readTrialContext(cipher, []byte("session-A"), token, state.Phone, now); err == nil {
		t.Fatal("offer accepted as continuation")
	}
}

func TestAIRequestPrivateTrialPostgres(t *testing.T) {
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	l := newIntakeLab(t, pool, domain.DeviceProviderWhatsAppWeb, false)
	// Nine rehearsals in one isolated account, including three comparisons.
	l.exec("UPDATE ai_bot_credentials SET private_minute_limit=12 WHERE account_id=$1", l.actor.Account)
	app := fiber.New()
	app.Post("/test/:id", func(c *fiber.Ctx) error {
		c.Locals("account_id", l.actor.Account)
		c.Locals("user_id", l.actor.User)
		c.Locals("auth_session", service.AuthSessionSnapshot{AccountID: l.actor.Account, Scope: c.Get("Test-Session")})
		return c.Next()
	}, l.s.testAIBot(l.w.respond))
	type trialResult struct {
		Token        string                   `json:"conversation_token"`
		Version      string                   `json:"knowledge_version"`
		Confirmation string                   `json:"confirmation_token"`
		Reply        domain.AIBotReply        `json:"reply"`
		People       []domain.AIRequestPerson `json:"simulated_requests"`
		Protected    bool                     `json:"exclude_from_history"`
	}
	post := func(session string, body fiber.Map, want int) trialResult {
		t.Helper()
		body["key_revision"] = 1
		if body["revision"] == nil {
			body["revision"] = 1
		}
		raw, err := json.Marshal(body)
		l.check(err)
		req := httptest.NewRequest("POST", "/test/"+l.bot.String(), bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Test-Session", session)
		res, err := app.Test(req, 5000)
		l.check(err)
		defer res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("private trial status %d, wanted %d", res.StatusCode, want)
		}
		var out trialResult
		l.check(json.NewDecoder(res.Body).Decode(&out))
		if want != 200 && (out.Token != "" || len(out.People) > 0 || out.Confirmation != "") {
			t.Fatal("stale trial leaked context")
		}
		return out
	}
	for _, phone := range []string{"present", "absent", "unknown"} {
		question := "quiero regisytrarme"
		l.proposal = proposed("start", "n1", "primary", question)
		intro := post("A", fiber.Map{"question": question, "phone_state": phone}, 200)
		if !intro.Protected || intro.Token == "" || len(intro.People) != 1 || intro.People[0].State != "draft" || !strings.Contains(intro.Reply.Text, "asistente virtual") || strings.Contains(intro.Reply.Text, "celular") != (phone == "absent") || !strings.Contains(intro.Reply.Text, "edad") {
			t.Fatalf("intro (%s): %s", phone, intro.Reply.Text)
		}
		calls := l.calls
		for _, b := range []fiber.Map{
			{"question": "sí", "conversation_token": intro.Token, "phone_state": phone, "revision": 2},
			{"question": "sí", "conversation_token": intro.Token, "phone_state": "forged"},
			{"question": "sí", "conversation_token": intro.Token, "phone_state": map[string]string{"present": "absent", "unknown": "present", "absent": "unknown"}[phone]},
		} {
			post("A", b, 409)
		}
		post("B", fiber.Map{"question": "sí", "conversation_token": intro.Token, "phone_state": phone}, 409)
		post("A", fiber.Map{"question": "sí", "conversation_token": intro.Token, "quality_case": true}, 400)
		if l.calls != calls {
			t.Fatal("stale token reached model")
		}
		question = "Elena Prado, familia@example.invalid. El " + l.date
		l.proposal = proposed("supply", "p1", "primary", question, observed("full_name", "Elena Prado"), observed("email", "familia@example.invalid"), observed("participation_date", l.date))
		ready := post("A", fiber.Map{"question": question, "phone_state": phone, "conversation_token": intro.Token, "knowledge_version": intro.Version}, 200)
		if !ready.Protected || len(ready.People) != 1 || ready.People[0].State != "pending" || strings.Contains(ready.Reply.Text, "asistente virtual") || strings.Contains(ready.Reply.Text, "edad") || !strings.Contains(ready.Reply.Text, "revise") {
			t.Fatalf("trial was not continued (%s): %s", phone, ready.Reply.Text)
		}
		l.proposal = domain.AIBotReply{Text: "El ingreso es libre."}
		isolated := post("A", fiber.Map{"question": "¿Cuánto cuesta?", "quality_case": true}, 200)
		if len(l.last.People) != 0 || isolated.Token != "" || len(isolated.People) != 0 || isolated.Protected {
			t.Fatal("a quality comparison inherited or created a private conversation")
		}
	}
	if l.attempts != 0 || l.notifications != 0 || l.count("ai_chat_requests") != 0 || l.count("ai_agent_context") != 0 || l.count("ai_agent_handoffs") != 0 || l.count("messages") != 0 {
		t.Fatal("a private trial affected the inbox")
	}
}
