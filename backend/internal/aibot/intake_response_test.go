package aibot

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/naperu/clarin/internal/domain"
)

func TestIntakeModelWritesReservationInOneCall(t *testing.T) {
	const question = "Elena Prado elena@example.invalid"
	for _, copy := range []string{"*¡Tu reserva está lista!* 🤗\n🌟 Puedes invitar a tu familia.\nTe enviaremos un recordatorio 😉", "Su reserva está confirmada. Gracias por confiar en nosotros.", "¡Hecho! Guardamos tu sitio. Nos encantará verte allí."} {
		p := weekdayProfile(t, true)
		for i := range p.RuntimeConversation.Sessions {
			p.RuntimeConversation.Sessions[i].ManualReminder = true
		}
		p.Instructions[5].Text = copy
		c := &p.RuntimeConversation
		c.LastQuestion = qKey("register", c.Sessions[1])
		c.Fragments = []string{"si"}
		decide(t, &p, "si", "accept", person("n1", "si"))
		c.Fragments = []string{question}
		calls := 0
		mock := testTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			var wire struct {
				Instructions string
				Input        []turn
				Text         struct {
					Format struct {
						Schema struct {
							Required   []string
							Properties map[string]json.RawMessage
						}
					}
				}
			}
			if json.NewDecoder(req.Body).Decode(&wire) != nil || !strings.Contains(wire.Instructions, "when=reserved") ||
				len(wire.Input) == 0 || !strings.Contains(wire.Input[0].Content, `"manual_reminder":true`) ||
				!strings.Contains(wire.Input[0].Content, `"missing":["full_name","email"]`) || !strings.Contains(string(wire.Text.Format.Schema.Properties["presentation"]), "reserved") {
				t.Fatal("missing instructions, state or schema")
			}
			_, profileJSON, ok := strings.Cut(wire.Instructions, "Perfil de la cuenta en JSON:\n")
			var info struct{ Instructions []string }
			if !ok || json.Unmarshal([]byte(profileJSON), &info) != nil || len(info.Instructions) < 6 || info.Instructions[5] != copy {
				t.Fatal("wrong operator instruction")
			}
			result := map[string]any{"intent": "request_update", "text": "", "safety": "clear", "neutral": false, "media_index": 0,
				"request":      observation{Operation: "supply", Activity: 1, Participants: []observedPerson{person("p1", question, field("full_name", "Elena Prado"), field("email", "elena@example.invalid"))}},
				"presentation": domain.AIRequestPresentation{When: "reserved", Message: info.Instructions[5]},
			}
			raw, _ := json.Marshal(result)
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(sample(string(raw))))}, nil
		})
		reply, err := respond(context.Background(), mock, "sk-"+strings.Repeat("x", 32), p, question, nil)
		if err != nil || calls != 1 {
			t.Fatalf("expected one call: %d %v", calls, err)
		}
		plan := ResolveTurn(p, reply, question)
		if len(plan.Changes) != 1 || !plan.People[0].Reserved || plan.Question != "" || plan.Reply.Text != copy || plan.Reply.Observation.Presentation.Message != "" {
			t.Fatalf("model closure changed: %v", plan.Reply)
		}
	}
}

func TestIntakePresentationDoesNotControlFacts(t *testing.T) {
	for _, auto := range []bool{true, false} {
		p := weekdayProfile(t, auto)
		c := &p.RuntimeConversation
		c.Fragments = []string{"lunes"}
		r := simulatedReply(t, p, "invite", "", person("n1", "lunes", dateField("lunes", 2)))
		r.Observation.Presentation = domain.AIRequestPresentation{When: "invite", Message: "¿Te animas a participar el {fecha}?"}
		offer := ResolveTurn(p, r, "lunes")
		if offer.Question != qKey("register", c.Sessions[1]) || offer.Reply.Text != "¿Te animas a participar el lunes 11 de enero a las 20:00?" {
			t.Fatal(offer)
		}
		c.LastQuestion = offer.Question
		c.Fragments = []string{"si"}
		r = simulatedReply(t, p, "accept", "", person("n1", "si"))
		r.Observation.Presentation = domain.AIRequestPresentation{When: "reserved", Message: "¡Ya tienes tu lugar!"}
		early := ResolveTurn(p, r, "si")
		if len(early.People) != 1 || early.People[0].Reserved || strings.Contains(early.Reply.Text, "tu lugar") {
			t.Fatal("premature confirmation")
		}
		r.Observation.Presentation = domain.AIRequestPresentation{When: "collect", Message: "¡Qué alegría! ¿Me indicas {datos}?"}
		collect := ResolveTurn(p, r, "si")
		if !strings.Contains(collect.Reply.Text, "¡Qué alegría!") || strings.Contains(collect.Reply.Text, "fecha") || !strings.Contains(collect.Reply.Text, "correo") {
			t.Fatal(collect.Reply)
		}
		c.People, c.LastQuestion = collect.People, collect.Question
		q := "Ana Prueba ana@example.invalid"
		c.Fragments = []string{q}
		r = simulatedReply(t, p, "supply", "", person("p1", q, field("full_name", "Ana Prueba"), field("email", "ana@example.invalid")))
		for _, body := range []string{"¡Tu reserva está lista! 🤗", "Pendiente de revisión y por confirmar", "Reserva confirmada el sábado a las 18:30", "Tu reserva está lista. Te enviaremos un recordatorio", "Tu reserva está lista. ¿Podemos usar WhatsApp?", "Tu reserva está lista. ana@example.invalid", "Tu reserva está lista {desconocido}"} {
			r.Observation.Presentation = domain.AIRequestPresentation{When: "reserved", Message: body}
			plan := ResolveTurn(p, r, q)
			if len(plan.People) != 1 || plan.People[0].Reserved != auto || plan.People[0].ChannelConsent != nil || (plan.Reply.Text == body) != (auto && body == "¡Tu reserva está lista! 🤗") {
				t.Fatalf("unauthorized outcome %q %v", body, plan.Reply)
			}
		}
		if !auto {
			r.Observation.Presentation = domain.AIRequestPresentation{When: "received", Message: "Gracias, recibimos la solicitud de {actividad}."}
			plan := ResolveTurn(p, r, q)
			if !strings.HasPrefix(plan.Reply.Text, "Gracias, recibimos la solicitud de Conócete.") || plan.People[0].Reserved {
				t.Fatal(plan.Reply)
			}
		}
	}
}

func TestIntakeStrictPresentation(t *testing.T) {
	for _, bad := range []string{`null`, `{"when":"reserved","message":"ok","reserve":true}`, `{"when":"reserved","when":"collect","message":"ok"}`, `{"when":"sent","message":"ok"}`, `{"when":"reserved"}`} {
		if readPresentation([]byte(bad)) != (domain.AIRequestPresentation{}) {
			t.Fatal("accepted malformed presentation")
		}
	}
}
