package aibot

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/naperu/clarin/internal/domain"
)

func weekdayProfile(t *testing.T, auto bool) domain.AIBotProfile {
	t.Helper()
	p := rehearsal(t)
	p.RuntimeConversation.Presented = true
	p.RuntimeConversation.Sessions = []domain.AIAgentSession{
		{ID: "sat", ActivityID: "talk", Title: "Conócete", StartsAt: "2027-01-09T18:30:00-05:00", AutoReserve: auto},
		{ID: "mon", ActivityID: "talk", Title: "Conócete", StartsAt: "2027-01-11T20:00:00-05:00", AutoReserve: auto},
	}
	return p
}

func TestIntakeWeekdayInvitationCarriesDateOnlyAfterAcceptance(t *testing.T) {
	for _, mode := range []string{"invite", "empty invite", "clarify", "manual"} {
		t.Run(mode, func(t *testing.T) {
			p := weekdayProfile(t, mode != "manual")
			c := &p.RuntimeConversation
			c.Fragments = []string{"lunes"}
			reply := simulatedReply(t, p, "invite", "", person("n1", "lunes", dateField("lunes", 2)))
			switch mode {
			case "empty invite":
				reply = simulatedReply(t, p, "invite", "")
			case "clarify", "manual":
				var err error
				reply, err = parseAgentReply([]byte(sample(`{"intent":"clarify","safety":"clear","neutral":false,"text":"¿Te gustaría asistir o necesitas más información?","media_index":0,"request":null}`)), p)
				if err != nil {
					t.Fatal(err)
				}
			}
			offer := ResolveTurn(p, reply, "lunes")
			if !offer.Intake || offer.Question != qKey("register", c.Sessions[1]) || len(offer.Changes)+len(offer.People) != 0 ||
				strings.Contains(offer.Reply.Text, "o necesitas") || strings.Count(offer.Reply.Text, "?") != 1 ||
				!strings.Contains(offer.Reply.Text, "lunes 11 de enero a las 20:00") || strings.Contains(offer.Reply.Text, "Te reservo") != (mode != "manual") {
				t.Fatal(offer)
			}
			c.LastQuestion, c.Fragments = offer.Question, []string{"si"}
			wire, err := payload(p, "si", nil)
			var req struct {
				Input        []turn
				Instructions string
			}
			if err != nil || json.Unmarshal(wire, &req) != nil || len(req.Input) != 3 ||
				!strings.Contains(req.Input[0].Content, `"prior_question":"register"`) ||
				!strings.Contains(req.Input[1].Content, "lunes 11 de enero a las 20:00") ||
				strings.Contains(req.Input[0].Content, `"auto_reserve":true`) != (mode != "manual") ||
				strings.Contains(req.Instructions, "auto_reserve=true") != (mode != "manual") {
				t.Fatalf("invitation context missing or inconsistent: %v", err)
			}
			plan := decide(t, &p, "si", "accept", person("n1", "si"))
			if len(plan.People) != 1 || plan.People[0].Session != "mon" || plan.People[0].Reserved ||
				!slices.Equal(missing(p.RequestPolicy, plan.People[0]), []string{"full_name", "email"}) ||
				strings.Contains(plan.Reply.Text, "fecha") || strings.Contains(plan.Reply.Text, "verificar") {
				t.Fatal(plan)
			}
			const input = "Elena Prado\nelena@example.invalid"
			c.Fragments = []string{input}
			generated := simulatedReply(t, p, "supply", "", person("p1", input, field("full_name", "Elena Prado"), field("email", "elena@example.invalid")))
			generated.Observation.Presentation = domain.AIRequestPresentation{When: "reserved", Message: "Tu reserva está lista 🤗 Nos vemos el {fecha}."}
			plan = ResolveTurn(p, generated, input)
			if len(plan.People) != 1 || plan.People[0].Session != "mon" || len(missing(p.RequestPolicy, plan.People[0])) != 0 || strings.Contains(plan.Reply.Text, "Qué fecha") {
				t.Fatal(plan)
			}
			if mode == "manual" {
				if plan.People[0].Reserved || !strings.Contains(plan.Reply.Text, "por confirmar") {
					t.Fatal("manual review became an automatic booking", plan)
				}
			} else if !plan.People[0].Reserved || !strings.Contains(plan.Reply.Text, "Tu reserva está lista") ||
				strings.ContainsAny(plan.Reply.Text, "¿?") || strings.Contains(plan.Reply.Text, "equipo") ||
				!strings.Contains(plan.Reply.Text, "lunes 11 de enero") {
				t.Fatal("confirmed date or receipt lost", plan)
			}
		})
	}
}

func TestIntakeWeekdayOfferStaleAfterBookingPolicyChange(t *testing.T) {
	p := weekdayProfile(t, true)
	offer := ResolveTurn(p, domain.AIBotReply{Clarification: true, Text: "¿Qué día?", Observation: domain.AIObservation{Formal: true}}, " LUNES ")
	if !strings.Contains(offer.Reply.Text, "¿Le reservo") {
		t.Fatal(offer)
	}
	p.RuntimeConversation.LastQuestion = offer.Question
	for i := range p.RuntimeConversation.Sessions {
		p.RuntimeConversation.Sessions[i].AutoReserve = false
	}
	if got := decide(t, &p, "sí", "accept", person("n1", "sí")); len(got.Changes) != 0 {
		t.Fatal("reused stale invitation", got)
	}
}

func TestIntakeWeekdayInvitationForAnActivityDoesNotChooseASession(t *testing.T) {
	p := weekdayProfile(t, true)
	plan := decide(t, &p, "¿Cómo me inscribo?", "invite")
	if !strings.Contains(plan.Reply.Text, "reservar un lugar") || len(plan.Changes) != 0 {
		t.Fatal(plan)
	}
	cue := currentIntakeCue(p.RequestPolicy, p.RuntimeConversation)
	if cue.kind != "register" || !strings.Contains(cue.question, "reservar un lugar") {
		t.Fatal(cue)
	}
	plan = decide(t, &p, "sí", "accept", person("n1", "sí"))
	if len(plan.People) != 1 || plan.People[0].Session != "" || !strings.Contains(plan.Reply.Text, "fecha") {
		t.Fatal(plan)
	}
}

func TestIntakeWeekdayClarificationDoesNotStartRegistration(t *testing.T) {
	for _, scenario := range []string{"info", "question", "negative", "ambiguous", "different activities", "paused", "expired", "prior", "handoff", "disabled", "first turn", "burst", "other purpose", "no contract", "protected"} {
		t.Run(scenario, func(t *testing.T) {
			p := weekdayProfile(t, true)
			c := &p.RuntimeConversation
			q := "lunes"
			reply := domain.AIBotReply{Clarification: true, Text: "¿Te gustaría saber más?"}
			switch scenario {
			case "info":
				reply = domain.AIBotReply{Text: "La charla es el lunes."}
			case "question":
				q = "¿lunes?"
			case "negative":
				q = "el lunes no puedo"
			case "ambiguous":
				c.Sessions[0].StartsAt = "2027-01-11T18:00:00-05:00"
			case "different activities":
				c.Sessions[0].ActivityID = "other"
			case "paused":
				c.Sessions[1].Disabled = true
			case "expired":
				c.Today = "2027-01-12"
			case "prior":
				c.LastQuestion = "fields"
			case "handoff":
				p.RuntimeOfferPending = true
			case "disabled":
				c.Blocked = true
			case "first turn":
				c.Presented = false
			case "burst":
				c.Fragments = []string{"informes", "lunes"}
			case "other purpose":
				p.RequestPolicy.Purpose = "quote"
			case "no contract":
				p.RequestPolicy = nil
			case "protected":
				reply = domain.AIBotPrivateReply()
			}
			plan := ResolveTurn(p, reply, q)
			if plan.Question != "" || len(plan.Changes) != 0 || len(plan.People) != 0 || strings.Contains(plan.Reply.Text, "reservo") {
				t.Fatal(plan)
			}
			c.LastQuestion, c.Fragments = plan.Question, nil
			if p.RequestPolicy != nil && !p.RuntimeOfferPending {
				if got := decide(t, &p, "si", "accept", person("n1", "si")); len(got.Changes) != 0 {
					t.Fatal("unbound acceptance", got)
				}
			}
		})
	}
}

func TestIntakeWeekdayProjectionAndReceiptAuthority(t *testing.T) {
	p := weekdayProfile(t, true)
	c := &p.RuntimeConversation
	date, label := sessionDetails(c.Sessions[1])
	c.People = []domain.AIRequestPerson{{Role: "primary", State: "pending", Kind: "registration", Activity: "talk", Session: "mon", SessionLabel: label, Fields: map[string]string{"participation_date": date}, Reserved: true}}
	state := func() string {
		data := requestProjection(p.RequestPolicy, *c, intakeCue{})
		return data["people"].([]map[string]any)[0]["state"].(string)
	}
	if state() != "reserved" || c.People[0].State != "pending" {
		t.Fatal("project customer reservation without changing internal state")
	}
	c.People[0].Kind = "cancellation"
	if state() == "reserved" {
		t.Fatal("cancellation shown as reservation")
	}
	c.People[0].Kind = "registration"
	c.Sessions[1].Disabled = true
	if state() == "reserved" {
		t.Fatal("unavailable date presented as an active reservation")
	}
	for _, claim := range []string{"*Tu reserva está lista 🤗*", "Tu *reserva* ya está *lista*.", "Reservas confirmadas"} {
		if plan := ResolveTurn(p, domain.AIBotReply{Text: claim}, "¿Qué pasó con mi solicitud?"); !plan.Reply.Clarification || strings.Contains(plan.Reply.Text, claim) {
			t.Fatalf("unsupported receipt %q", claim)
		}
	}
}
