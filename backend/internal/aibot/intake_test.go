package aibot

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/naperu/clarin/internal/agentfile"
	"github.com/naperu/clarin/internal/domain"
)

// W01–W25 are the functional vectors supplied for this change. Each layer
// executes the cases it owns. All identities and sessions are synthetic.
func rehearsal(t *testing.T) domain.AIBotProfile {
	t.Helper()
	var world struct {
		Clock  string
		Events []struct {
			Key, Title string
			Sessions   []struct{ Key, Start string }
		}
	}
	file, err := os.ReadFile("testdata/acropolis/fixtures.json")
	if err != nil || json.Unmarshal(file, &world) != nil || len(world.Events) != 2 {
		t.Fatal("missing training fixtures")
	}
	p, _ := agentfile.CatalogDraft("Sede de prueba")
	p.Model = "gpt-6-luna"
	p.Knowledge = "La charla de la sede de prueba es gratuita."
	c := &p.RuntimeConversation
	c.Today = world.Clock[:10]
	c.Phone = "present"
	for _, event := range world.Events {
		for _, date := range event.Sessions {
			c.Sessions = append(c.Sessions, domain.AIAgentSession{ID: event.Key + date.Key, ActivityID: event.Key, Title: event.Title, StartsAt: date.Start})
		}
	}
	return p
}

func person(ref, lit string, fields ...observedField) observedPerson {
	role := "primary"
	if ref != "n1" && ref != "p1" {
		role = "companion"
	}
	if fields == nil {
		fields = []observedField{}
	}
	return observedPerson{Ref: ref, Role: role, Literal: lit, Fields: fields}
}

func field(k, v string) observedField { return observedField{Field: k, Literal: v} }
func dateField(text string, n int) observedField {
	return observedField{Field: "participation_date", Literal: text, Session: n}
}
func share(k, lit string) observedField {
	return observedField{Field: k, Literal: lit, SharedFrom: "p1"}
}
func child(lit string, fields ...observedField) observedPerson {
	a := person("n1", lit, fields...)
	a.Role = "companion"
	return a
}

func simulatedReply(t *testing.T, p domain.AIBotProfile, op, body string, actors ...observedPerson) domain.AIBotReply {
	t.Helper()
	intent := "request_update"
	if op == "invite" {
		intent = op
	}
	raw := map[string]any{"safety": "clear", "intent": intent, "text": body, "media_index": 0,
		"request": observation{Operation: op, Activity: 1, Participants: append([]observedPerson{}, actors...)}}
	if p.Voice != "" {
		raw["neutral"] = false
	}
	if p.RuntimeOfferPending {
		raw["evidence"] = ""
	}
	data, _ := json.Marshal(raw)
	r, err := parseAgentReply([]byte(sample(string(data))), p)
	if err != nil {
		t.Fatalf("parse %s: %v", op, err)
	}
	return r
}

// Compare before and after twice. The second resolution is what is done
// inside the transaction after re-reading the chat and all its participants.
func decide(t *testing.T, p *domain.AIBotProfile, in, op string, actors ...observedPerson) TurnPlan {
	t.Helper()
	x := simulatedReply(t, *p, op, "", actors...)
	before := p.RuntimeConversation.Clone()
	plan := ResolveTurn(*p, x, in)
	if !reflect.DeepEqual(before, p.RuntimeConversation) || !reflect.DeepEqual(plan, ResolveTurn(*p, x, in)) {
		t.Fatal("modified snapshot or unstable result")
	}
	if plan.Reply.Handoff || plan.Reply.AwaitingConfirmation {
		t.Fatal("registration led to a transfer")
	}
	if len(plan.Changes) > 0 {
		p.RuntimeConversation.People = plan.People
	}
	p.RuntimeConversation.LastQuestion = plan.Question
	p.RuntimeConversation.Presented = true
	return plan
}

func TestIntakeFunctionalVectors(t *testing.T) {
	var vectors []struct {
		ID    string
		Input struct {
			Phone       string `json:"phone_state"`
			Prior, Text string
		}
		Expect struct {
			Missing  []string `json:"required_missing"`
			Optional []string `json:"ask_optional"`
		}
	}
	raw, err := os.ReadFile("testdata/acropolis/cases.json")
	if err != nil || json.Unmarshal(raw, &vectors) != nil || len(vectors) != 25 {
		t.Fatal("incomplete case manifest")
	}
	for _, v := range vectors[4:10] {
		t.Run(v.ID, func(t *testing.T) {
			p := rehearsal(t)
			c := &p.RuntimeConversation
			c.Phone, c.LastQuestion = v.Input.Phone, v.Input.Prior
			switch v.ID {
			case "W05":
				for i, r := range p.Instructions {
					if r.ID == p.RequestPolicy.OptionalInstructionID {
						p.Instructions[i].Disabled = true
					}
				}
				plan := decide(t, &p, "quiero regisytrarme", "start", person("n1", "quiero regisytrarme"))
				if len(plan.People) != 1 || len(plan.People[0].Offered) != 0 || strings.Contains(plan.Reply.Text, "opcional") || p.Voice == "" {
					t.Fatal(plan)
				}
			case "W06":
				a := simulatedReply(t, p, "start", "", person("n1", v.Input.Text))
				for i, r := range p.Instructions {
					if r.ID == p.RequestPolicy.InstructionIDs[0] {
						p.Instructions[i].Disabled = true
					}
				}
				plan := ResolveTurn(p, a, v.Input.Text)
				if p.Voice == "" || len(plan.Changes) > 0 || strings.Contains(plan.Reply.Text, "correo") {
					t.Fatal(plan)
				}
			case "W07":
				r := domain.AIBotReply{Text: "¡Hola! 😊 La entrada es gratuita."}
				plan := ResolveTurn(p, r, v.Input.Text)
				reply := Present(p, plan.Reply, false)
				if !strings.Contains(reply.Text, "asistente virtual") || strings.Count(reply.Text, "Hola") != 1 || !strings.Contains(reply.Text, "gratuita") || len(plan.Changes) > 0 {
					t.Fatal(reply)
				}
				if neutral := Present(p, domain.AIBotReply{Text: "Siento lo ocurrido."}, true); strings.Contains(neutral.Text, "😊") || !strings.Contains(neutral.Text, "asistente virtual") {
					t.Fatal(neutral)
				}
				c.Presented = true
				if Present(p, r, false) != r {
					t.Fatal("second presentation")
				}
			default:
				plan := decide(t, &p, v.Input.Text, "accept", person("n1", v.Input.Text))
				if len(plan.People) != 1 || plan.People[0].State != "draft" || !slices.Equal(plan.People[0].Offered, v.Expect.Optional) || plan.Reply.Clarification {
					t.Fatal(plan)
				}
				if len(v.Expect.Missing) > 0 && !slices.Equal(missing(p.RequestPolicy, plan.People[0]), v.Expect.Missing) {
					t.Fatal(plan)
				}
				for _, k := range append(v.Expect.Missing, v.Expect.Optional...) {
					if !strings.Contains(plan.Reply.Text, fieldLabels[k]) {
						t.Fatal(plan.Reply)
					}
				}
				if strings.Contains(plan.Reply.Text, "celular") != (v.Input.Phone == "absent") {
					t.Fatal(plan.Reply)
				}
			}
		})
	}
}

func saveElena(t *testing.T, p *domain.AIBotProfile) TurnPlan {
	t.Helper()
	in := "Voy el sábado. Elena Prado, familia@example.invalid. Prefiero no dar edad ni celular."
	a := person("n1", in, field("full_name", "Elena Prado"), field("email", "familia@example.invalid"), dateField("sábado", 2),
		observedField{Field: "age", Declined: true, Literal: "Prefiero no dar edad ni celular"},
		observedField{Field: "mobile", Declined: true, Literal: "Prefiero no dar edad ni celular"})
	plan := decide(t, p, in, "start", a)
	if len(plan.People) != 1 || plan.People[0].State != "pending" || len(plan.People[0].Offered) != 0 || !strings.Contains(plan.Reply.Text, "revise") {
		t.Fatal(plan)
	}
	return plan
}

func TestIntakeParticipantsW11ToW16(t *testing.T) {
	p := rehearsal(t)
	p.RuntimeConversation.Phone = "absent"
	saveElena(t, &p)
	in := "También mi hijo, mismo correo y misma fecha"
	second := decide(t, &p, in, "add", child("mi hijo", share("email", "mismo correo"), share("participation_date", "misma fecha")))
	if len(second.People) != 2 || len(second.Changes) != 1 || second.People[1].State != "draft" || !slices.Equal(missing(p.RequestPolicy, second.People[1]), []string{"full_name"}) || !slices.Equal(second.People[1].Offered, []string{"age"}) {
		t.Fatal(second)
	}
	both := decide(t, &p, "Lucas Prado", "supply", person("p2", "Lucas Prado", field("full_name", "Lucas Prado")))
	if len(both.People) != 2 || both.People[0].State != "pending" || both.People[1].State != "pending" || strings.Contains(both.Reply.Text, "edad") || both.People[0].Session != both.People[1].Session {
		t.Fatal(both)
	}
	for i := range p.RuntimeConversation.People {
		p.RuntimeConversation.People[i].State = "reviewed"
	}
	check := decide(t, &p, "¿Ya tengo plaza?", "status", person("p1", "¿Ya tengo plaza?"))
	if len(check.Changes) > 0 || !strings.Contains(check.Reply.Text, "no confirma") {
		t.Fatal(check)
	}
	bad := decide(t, &p, "Lucas usa lucas@", "correct", person("p2", "Lucas", field("email", "lucas@")))
	if len(bad.Changes) > 0 || !bad.Reply.Clarification {
		t.Fatal(bad)
	}
	same := decide(t, &p, "Lucas usa familia@example.invalid", "correct", person("p2", "Lucas", field("email", "familia@example.invalid")))
	if len(same.Changes) > 0 || same.People[1].State != "reviewed" {
		t.Fatal(same)
	}
	changed := decide(t, &p, "Lucas usa lucas@example.invalid", "correct", person("p2", "Lucas", field("email", "lucas@example.invalid")))
	if len(changed.Changes) != 1 || changed.Changes[0].Slot != 1 || changed.People[0].State != "reviewed" || changed.People[1].State != "pending" || changed.People[0].Fields["email"] != "familia@example.invalid" || changed.People[1].Fields["email"] != "lucas@example.invalid" || changed.People[1].Kind != "change" {
		t.Fatal(changed)
	}
	cancel := decide(t, &p, "No asistiré", "cancel", person("p1", "No asistiré"))
	if len(cancel.Changes) != 1 || cancel.People[0].Kind != "cancellation" || cancel.People[0].State != "pending" || cancel.People[1].Kind != "change" || !strings.Contains(cancel.Reply.Text, "pendiente") {
		t.Fatal(cancel)
	}
}

func TestIntakeAffirmationFollowsTheQuestion(t *testing.T) {
	p := rehearsal(t)
	yes := person("n1", "si")
	for _, previous := range []string{"", "optional", "fields", "share_email/x", "register/old", "confirmation"} {
		p.RuntimeConversation.LastQuestion = previous
		plan := decide(t, &p, "si", "accept", yes)
		if len(plan.Changes) > 0 || !plan.Reply.Clarification {
			t.Fatal(previous, plan)
		}
	}
	p.RuntimeOfferPending = true
	p.RuntimeConversation.LastQuestion = "register"
	if plan := decide(t, &p, "si", "accept", yes); len(plan.Changes) > 0 {
		t.Fatal(plan)
	}
	if r := ResolveTurn(p, domain.AIBotReply{Consent: "accept", Evidence: "si"}, "si").Reply; !r.Handoff || r.HandoffReason != "accepted" {
		t.Fatal(r)
	}
	p.RuntimeOfferPending = false
	if r := ResolveTurn(p, domain.AIBotReply{Consent: "accept", Evidence: "si"}, "si").Reply; r.Handoff {
		t.Fatal("accepted expired handoff")
	}
	agenda := decide(t, &p, "Quiero saber del sábado", "invite", person("n1", "sábado", dateField("sábado", 2)))
	if len(agenda.Changes) > 0 || !strings.HasPrefix(agenda.Question, "register/") {
		t.Fatal(agenda)
	}
	changed := p.Clone()
	changed.RuntimeConversation.Sessions[1].StartsAt = "2027-01-09T18:00:00-05:00"
	if x := decide(t, &changed, "si", "accept", yes); len(x.Changes) > 0 {
		t.Fatal("changed event reused old invitation")
	}
	first := decide(t, &p, "si", "accept", yes)
	if len(first.People) != 1 || first.People[0].Session != "E1S" || strings.Contains(first.Reply.Text, "fecha") {
		t.Fatal(first)
	}
	details := "Elena Prado familia@example.invalid"
	decide(t, &p, details, "supply", person("p1", details, field("full_name", "Elena Prado"), field("email", "familia@example.invalid")))
	decide(t, &p, "con Lucas Prado", "add", child("Lucas Prado", field("full_name", "Lucas Prado")))
	ask := decide(t, &p, "Lucas no tiene correo", "offer_share", person("p2", "Lucas", share("email", "no tiene correo")))
	if len(ask.Changes) != 0 || !strings.HasPrefix(ask.Question, "share_email/") {
		t.Fatal(ask)
	}
	stale := p.Clone()
	stale.RuntimeConversation.People[0].Revision++
	if x := decide(t, &stale, "si", "accept_share", person("p2", "si")); len(x.Changes) > 0 {
		t.Fatal("accepted stale offer")
	}
	filled := decide(t, &p, "si", "accept_share", person("p2", "si"))
	if len(filled.Changes) != 1 || filled.People[1].Fields["email"] != "familia@example.invalid" || filled.People[1].Session != "" {
		t.Fatal(filled)
	}
	decide(t, &p, "¿También ese día para Lucas?", "offer_share", person("p2", "Lucas", share("participation_date", "ese día")))
	filled = decide(t, &p, "si", "accept_share", person("p2", "si"))
	if len(filled.Changes) != 1 || filled.People[1].Session != "E1S" || filled.People[1].State != "pending" {
		t.Fatal(filled)
	}
}

func TestIntakeDoesNotTrustClaimsInModelOutput(t *testing.T) {
	p := rehearsal(t)
	for _, claim := range []string{"Ya te registré.", "Tu plaza está confirmada", "Guardé tu solicitud", "Solicitud recibida", "Inscripción confirmada", "Te hemos inscrito", "¡Estás registrado!", "Ya te anotamos."} {
		d := ResolveTurn(p, domain.AIBotReply{Text: claim}, "quiero regisytrarme")
		if !d.Reply.Clarification || len(d.Changes) > 0 || strings.Contains(d.Reply.Text, claim) {
			t.Errorf("unsupported receipt: %q", claim)
		}
	}
	for _, invalid := range []string{
		`{"operation":"start","activity":1,"participants":[],"confirmed":true}`,
		`{"operation":"start","activity":1,"participants":[],"operation":"start"}`,
		`{"operation":"start","activity":1,"participants":[{"ref":"n1","role":"primary","literal":"si","input":0,"fields":null}]}`,
		`{"operation":"start","activity":1,"participants":[{"ref":"n1","role":"primary","literal":"si","input":0,"fields":[{"field":"dni","literal":"si","input":0,"session":0,"shared_from":"","declined":false}]}]}`,
		`{"operation":"invite","activity":1,"participants":[]}`,
	} {
		if _, err := readProposal(json.RawMessage(invalid), p.RequestPolicy, false); err == nil {
			t.Fatal("accepted invalid proposal", invalid)
		}
	}
	in := "quiero regisytrarme y ¿cuánto cuesta?"
	plan := ResolveTurn(p, simulatedReply(t, p, "start", "La charla es gratuita.", person("n1", in)), in)
	if len(plan.Changes) != 1 || !strings.Contains(plan.Reply.Text, "gratuita") || !strings.Contains(plan.Reply.Text, "nombre completo") {
		t.Fatal(plan)
	}
	for _, out := range []string{"Solicitud recibida", "Correo maria@example.invalid"} {
		plan = ResolveTurn(p, simulatedReply(t, p, "start", out, person("n1", in)), in)
		if len(plan.Changes) != 1 || strings.Contains(plan.Reply.Text, out) {
			t.Fatal(plan)
		}
	}
	for _, msg := range []string{"No me escribas.", "No escribí ese dato"} {
		plan = ResolveTurn(p, simulatedReply(t, p, "start", "", person("n1", in)), msg)
		if len(plan.Changes) > 0 {
			t.Fatal(plan)
		}
	}
}

func TestIntakeOneResponseCallNoToolsOrIdentifiers(t *testing.T) {
	p := rehearsal(t)
	saveElena(t, &p)
	p.RuntimeConversation.People[0].ID = "private-participant-id"
	p.RuntimeConversation.People[0].Group = "private-group-id"
	calls := 0
	answer := `{"intent":"answer","safety":"clear","text":"La charla es gratuita.","neutral":false,"media_index":0,"request":null}`
	rt := testTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		body, _ := io.ReadAll(req.Body)
		var config struct {
			Model        string
			Store        *bool
			Instructions string
			Tools        []any
		}
		if json.Unmarshal(body, &config) != nil || config.Model != p.Model || config.Store == nil || *config.Store || len(config.Tools) != 0 || !strings.Contains(config.Instructions, "quiero regisytrarme") {
			t.Fatal("missing agent rules")
		}
		for _, forbidden := range []string{"private-participant-id", "private-group-id", "familia@example.invalid", p.Instructions[0].ID, "E1J", "E1S", "E2S"} {
			if strings.Contains(string(body), forbidden) {
				t.Fatalf("internal identifier or private field in request: %s", forbidden)
			}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(sample(answer)))}, nil
	})
	reply, err := respond(context.Background(), rt, "sk-"+strings.Repeat("q", 32), p, "¿Cuánto cuesta?", nil)
	if err != nil || reply.Text != "La charla es gratuita." || calls != 1 {
		t.Fatal(err, calls, reply)
	}
}

func TestIntakeFieldsMustBePresentAndUnambiguous(t *testing.T) {
	p := rehearsal(t)
	for _, bad := range []struct{ full, literal string }{
		{"Elena Prado", "Elena Ortiz"}, {"mayor de 118", "18"}, {"x.casa@correo.test", "casa@correo.test"}, {"yo@example.invalid.mx", "yo@example.invalid"}, {"Elena Prado y Elena Prado", "Elena Prado"},
	} {
		if presentLiteral([]string{bad.full}, 0, bad.literal) {
			t.Fatal("accepted part or ambiguous repetition", bad)
		}
	}
	for _, s := range []string{"jueves", "7 de enero", "07/01/2027", "jueves 7 de enero a las 7 p. m.", "2027-01-07", "07-01-27"} {
		if _, ok := chosenSession(p.RuntimeConversation, "E1", 1, s); !ok {
			t.Errorf("lost %q", s)
		}
	}
	for _, s := range []string{"ayer", "8 de enero", "enero", "7 de enero de 2026", "jueves a las 18:30", "jueves o sábado", "sábado 7", "31/01", "enero de 2027"} {
		if _, ok := chosenSession(p.RuntimeConversation, "E1", 1, s); ok {
			t.Errorf("ambiguous %q", s)
		}
	}
	duplicate := p.RuntimeConversation.Sessions[0]
	duplicate.ID = "other"
	duplicate.StartsAt = "2027-01-07T20:00:00-05:00"
	p.RuntimeConversation.Sessions = append(p.RuntimeConversation.Sessions, duplicate)
	if _, ok := chosenSession(p.RuntimeConversation, "E1", 1, "jueves"); ok {
		t.Fatal("picked first of multiple dates")
	}
	p.RuntimeConversation.Fragments = []string{"Inscríbeme. Elena Prado", "familia@example.invalid", "el sábado"}
	parts := []observedField{field("full_name", "Elena Prado"), field("email", "familia@example.invalid"), dateField("sábado", 2)}
	for i := range parts {
		parts[i].Input = i
	}
	got := decide(t, &p, strings.Join(p.RuntimeConversation.Fragments, "\n"), "start", person("n1", "Inscríbeme", parts...))
	if len(got.Changes) != 1 || got.People[0].State != "pending" || got.Changes[0].Fields["email"] != 1 || got.Changes[0].Fields["participation_date"] != 2 {
		t.Fatal(got)
	}
	for k, list := range map[string][]string{"email": {"foo@", "bad @example.com", "a@-host.invalid"}, "mobile": {"@g123456789", "51999999999@lid"}, "full_name": {"Solo", "Ana Pérez 1"}, "age": {"155", "-2", "7 de enero"}} {
		for _, v := range list {
			if normalizedField(k, v) != "" {
				t.Fatal(k, v)
			}
		}
	}
}

func TestIntakeGroupStatusIsReadOnlyAndDoesNotExposeFields(t *testing.T) {
	p := rehearsal(t)
	p.RuntimeConversation.Phone = "absent"
	saveElena(t, &p)
	p.RuntimeConversation.People = append(p.RuntimeConversation.People,
		domain.AIRequestPerson{Role: "companion", State: "reviewed", Fields: map[string]string{"full_name": "Diego Prado"}},
		domain.AIRequestPerson{Role: "companion", State: "draft"})
	const q = "¿Cuántas solicitudes hay y en qué están?"
	status := decide(t, &p, q, "status")
	if !status.Intake || status.Reply.Clarification || len(status.Changes) > 0 || len(status.People) > 0 {
		t.Fatal(status)
	}
	for _, want := range []string{"3 solicitudes", "1 pendiente", "1 revisada", "1 con datos", "no confirma"} {
		if !strings.Contains(status.Reply.Text, want) {
			t.Fatal(status.Reply.Text)
		}
	}
	for _, s := range []string{"Prado", "Elena", "Diego", "@", "celular"} {
		if strings.Contains(status.Reply.Text, s) {
			t.Fatal(status.Reply.Text)
		}
	}
	for _, bad := range [][]observedPerson{
		{person("p1", q), person("p1", q)},
		{person("p1", q), person("p4", q)},
		{person("p1", q), person("p2", "otro texto")},
		{person("p1", q), person("p2", q, field("full_name", "Diego"))},
	} {
		plan := decide(t, &p, q, "status", bad...)
		if !plan.Reply.Clarification || len(plan.Changes) != 0 {
			t.Fatal(plan)
		}
	}
}
func TestIntakeIntroductionDoesNotDependOnRecentMessages(t *testing.T) {
	p := rehearsal(t)
	for _, introduced := range []bool{false, true} {
		p.RuntimeConversation.Presented = introduced
		d := map[string]any{}
		addConversationReference(d, p)
		if d["already_introduced"] != introduced || d["intro_handled_by_server"] != true || d["sesiones"] == nil {
			t.Fatal("incorrect identity or schedule")
		}
	}
	p.RuntimeConversation.Presented = false
	q := "quiero regisytrarme"
	plan := ResolveTurn(p, simulatedReply(t, p, "start", "", person("n1", q)), q)
	out := Present(p, plan.Reply, false)
	if strings.Count(out.Text, "😊") != 1 || !strings.Contains(out.Text, "asistente virtual") || !strings.Contains(out.Text, "correo") {
		t.Fatal(out.Text)
	}
	p.RuntimeConversation.Presented = true
	identity := domain.AIBotReply{Text: "Soy el asistente virtual de Nueva Acrópolis."}
	if Present(p, identity, false).Text != identity.Text {
		t.Fatal("a direct identity answer must be preserved")
	}
}
