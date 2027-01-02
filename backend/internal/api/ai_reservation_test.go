package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
)

func openRegistration(p *domain.AIBotProfile) {
	for i := range p.Sessions {
		p.Sessions[i].AutoReserve = true
		p.Sessions[i].ManualReminder = true
		p.Sessions[i].Location = "Auditorio central"
	}
}

func modeledBooking(reply domain.AIBotReply) domain.AIBotReply {
	reply.Observation.Presentation = domain.AIRequestPresentation{
		When: "reserved", Message: "*¡Tu reserva está lista!* 🤗\n{actividad} · {fecha} · {lugar}\n🌟 Si lo deseas, puedes invitar a un amigo o familiar.\nTe enviaremos un recordatorio para que no te pierdas esta actividad gratuita 😉",
	}
	return reply
}

func assertReservation(t *testing.T, msg string) {
	t.Helper()
	for _, part := range []string{"*¡Tu reserva está lista!* 🤗", "Conócete a ti mismo", "17:00", "Auditorio central", "amigo o familiar", "recordatorio"} {
		if !strings.Contains(msg, part) {
			t.Errorf("missing %q in local receipt", part)
		}
	}
	for _, part := range []string{"revis", "equipo", "pendiente", "por confirmar", "¿", "correo", "WhatsApp", "edad", "@"} {
		if strings.Contains(msg, part) {
			t.Errorf("unexpected %q in local receipt", part)
		}
	}
}

func TestAIRequestReservationPostgres(t *testing.T) {
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	for _, provider := range []string{domain.DeviceProviderWhatsAppWeb, domain.DeviceProviderWhatsAppCloudAPI} {
		t.Run(provider, func(t *testing.T) {
			l := configuredIntakeLab(t, pool, provider, false, openRegistration, 2)
			l.turn(l.date, proposed("invite", "n1", "primary", l.date, observed("participation_date", l.date)))
			if !strings.Contains(l.lastAnswer, "reservo") || l.count("ai_chat_requests") != 0 {
				t.Fatal("a date may invite but never book by itself")
			}
			l.turn("sí", proposed("accept", "n1", "primary", "sí"))
			if !strings.Contains(l.lastAnswer, "correo") || strings.Contains(l.lastAnswer, "revis") || strings.Contains(l.lastAnswer, "fecha") {
				t.Fatal("missing or repeated field after acceptance")
			}
			l.turn("Ana Prueba", proposed("supply", "p1", "primary", "Ana Prueba", observed("full_name", "Ana Prueba")))
			l.pending(0)
			l.checkDuringSend = func(_ *repository.AIDelivery) {
				var saved bool
				l.check(pool.QueryRow(l.ctx, `SELECT reserved AND manual_reminder AND channel_consent IS NULL AND state='pending'
					FROM ai_chat_requests WHERE account_id=$1 AND chat_id=$2`, l.actor.Account, l.chat).Scan(&saved))
				if !saved {
					t.Fatal("premature acknowledgement or inferred consent")
				}
			}
			l.turn("ana@example.invalid", modeledBooking(proposed("supply", "p1", "primary", "ana@example.invalid", observed("email", "ana@example.invalid"))))
			l.checkDuringSend = nil
			assertReservation(t, l.lastAnswer)
			page, err := l.s.repos.Chat.ChatRequests(l.ctx, l.actor, repository.ChatRequestQuery{Chat: l.chat, Limit: 20})
			l.check(err)
			if len(page.Rows) != 1 || !page.Rows[0].Reserved || !page.Rows[0].ManualReminder || page.Rows[0].ChannelConsent != nil {
				t.Fatal("booking status lost in the team inbox")
			}
			row := page.Rows[0]
			result, err := l.s.repos.Chat.ReviewChatRequest(l.ctx, l.actor, l.chat, row.ID, uuid.New(), row.Revision)
			l.check(err)
			if !result.Row.Reserved || result.Row.State != "reviewed" {
				t.Fatal("the internal review must preserve the reservation")
			}
			l.turn("¿Está lista?", proposed("status", "p1", "primary", "¿Está lista?"))
			if !strings.Contains(l.lastAnswer, "Reserva confirmada") || l.count("ai_chat_requests") != 1 || l.count("leads") != 0 || l.count("ai_agent_followups") != 0 {
				t.Fatal("inconsistent status or unrequested effects")
			}
		})
	}
	t.Run("failed_write", func(t *testing.T) {
		l := configuredIntakeLab(t, pool, domain.DeviceProviderWhatsAppWeb, false, openRegistration)
		l.exec("ALTER TABLE ai_chat_requests ADD CONSTRAINT block_new_reservations CHECK (NOT reserved) NOT VALID")
		defer l.exec("ALTER TABLE ai_chat_requests DROP CONSTRAINT block_new_reservations")
		in, r := l.first()
		l.turn(in, modeledBooking(r))
		if !strings.Contains(l.lastAnswer, "No pude guardar") || l.count("ai_chat_requests") != 0 || l.attempts != 1 {
			t.Fatal("failed insert must not release the reservation receipt")
		}
	})
}

func TestAIRequestReservationPrivateTrialPostgres(t *testing.T) {
	l := configuredIntakeLab(t, providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL"), domain.DeviceProviderWhatsAppWeb, false, openRegistration)
	app := fiber.New()
	app.Post("/test/:id", func(c *fiber.Ctx) error {
		c.Locals("account_id", l.actor.Account)
		c.Locals("user_id", l.actor.User)
		c.Locals("auth_session", service.AuthSessionSnapshot{AccountID: l.actor.Account, Scope: "local-test"})
		return c.Next()
	}, l.s.testAIBot(l.w.respond))
	q, r := l.first()
	l.proposal = modeledBooking(r)
	raw, err := json.Marshal(fiber.Map{"question": q, "key_revision": 1, "revision": 1})
	l.check(err)
	req := httptest.NewRequest("POST", "/test/"+l.bot.String(), bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	res, err := app.Test(req, 5000)
	l.check(err)
	defer res.Body.Close()
	var data struct {
		Reply  domain.AIBotReply        `json:"reply"`
		People []domain.AIRequestPerson `json:"simulated_requests"`
	}
	l.check(json.NewDecoder(res.Body).Decode(&data))
	if res.StatusCode != 200 || len(data.People) != 1 || !data.People[0].Reserved || !data.People[0].ManualReminder || l.count("ai_chat_requests") != 0 || l.attempts != 0 {
		t.Fatalf("expected only a simulated reservation, HTTP %d", res.StatusCode)
	}
	assertReservation(t, data.Reply.Text)
}
