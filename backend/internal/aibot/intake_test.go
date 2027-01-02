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
	cancel := decide(t, &p, "Pido cancelar mi solicitud", "cancel", person("p1", "Pido cancelar mi solicitud"))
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
	for _, claim := range []string{"Ya te registré.", "Tu plaza está confirmada", "Guardé tu solicitud", "Solicitud recibida", "Inscripción confirmada", "Te hemos inscrito", "¡Estás registrado!", "Ya te anotamos.", "Gracias, ya tengo ese dato."} {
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
	answer := `{"intent":"answer","safety":"clear","text":"La charla es gratuita.","neutral":true,"formal":true,"plain":true,"media_index":0,"request":null}`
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
	if err != nil || reply.Text != "La charla es gratuita." || calls != 1 ||
		!reply.Observation.Neutral || !reply.Observation.Formal || !reply.Observation.Plain {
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

func TestIntakeCopyExplainsPurposeAndDoesNotAnnounceAPlace(t *testing.T) {
	p := rehearsal(t)
	begin := decide(t, &p, "quiero regisytrarme", "start", person("n1", "quiero regisytrarme"))
	for _, part := range []string{"Para que el equipo revise", "Conócete a ti mismo", "nombre completo", "correo electrónico", "fecha de participación", "\n• jueves 7 de enero", "\n• sábado 9 de enero", "tu edad en años", "opcional"} {
		if !strings.Contains(begin.Reply.Text, part) {
			t.Errorf("missing %s in %s", part, begin.Reply.Text)
		}
	}
	if strings.Contains(begin.Reply.Text, "celular") || strings.Contains(begin.Reply.Text, "Recibí") {
		t.Fatal(begin.Reply)
	}
	step := decide(t, &p, "Elena Prado", "supply", person("p1", "Elena Prado", field("full_name", "Elena Prado")))
	for _, dup := range []string{"nombre", "Para que", "edad"} {
		if strings.Contains(step.Reply.Text, dup) {
			t.Fatal(step.Reply)
		}
	}
	const rest = "El sábado. familia@example.invalid."
	receipt := decide(t, &p, rest, "supply", person("p1", rest, field("email", "familia@example.invalid"), dateField("sábado", 2)))
	for _, part := range []string{"Gracias, Elena", "sábado 9 de enero a las 17:00", "equipo la revise", "por confirmar"} {
		if !strings.Contains(receipt.Reply.Text, part) {
			t.Errorf("missing %s in %s", part, receipt.Reply.Text)
		}
	}
	for _, s := range []string{"@", "edad", "celular", "Prado", "plaza confirmada"} {
		if strings.Contains(receipt.Reply.Text, s) {
			t.Fatal(receipt.Reply)
		}
	}
	// The participant retains the old selected session. Neither the previous
	// nor the new time can be asserted on behalf of the participant.
	p.RuntimeConversation.Sessions[1].StartsAt = "2027-01-09T18:30:00-05:00"
	revised := intakeStyle{}.firstReceipt(p.RequestPolicy, receipt.People[0], p.RuntimeConversation, true)
	if strings.Contains(revised, "17:00") || strings.Contains(revised, "18:30") {
		t.Fatal(revised)
	}
}

func TestIntakeCopySharedDateAndMobileOfferAreUnambiguous(t *testing.T) {
	p := rehearsal(t)
	p.RuntimeConversation.Phone = "absent"
	const in = "Elena Prado y Lucas Prado, familia@example.invalid, sábado, mismo correo y misma fecha"
	email, date := share("email", "mismo correo"), share("participation_date", "misma fecha")
	email.SharedFrom, date.SharedFrom = "n1", "n1"
	plan := decide(t, &p, in, "start",
		person("n1", "Elena Prado", field("full_name", "Elena Prado"), field("email", "familia@example.invalid"), dateField("sábado", 2)),
		person("n2", "Lucas Prado", field("full_name", "Lucas Prado"), email, date))
	if len(plan.People) != 2 || plan.People[0].State != "pending" || plan.People[1].State != "pending" {
		t.Fatal(plan)
	}
	for _, part := range []string{"Elena", "Lucas", "por separado", "aún está por confirmar", "a quién pertenece", "edad en años de cada persona", "opcionales"} {
		if strings.Count(plan.Reply.Text, part) != 1 {
			t.Errorf("missing or repeated %s in %s", part, plan.Reply.Text)
		}
	}
	if strings.Count(plan.Reply.Text, "celular") != 1 || strings.Contains(plan.Reply.Text, "@") {
		t.Fatal(plan.Reply)
	}
	for _, participant := range plan.People {
		if participant.Fields["mobile"] != "" {
			t.Fatal("phone implicitly copied")
		}
	}
}

// The 50 synthetic scenes are a QA corpus, not examples for the live prompt.
// For each visitor message, exercise the actual wire boundary with a provider
// double that tries to announce a reservation without a server-side decision.
// A separate human evaluation is needed for the conversational rubric.
func TestIntakeDialogueBoundaries(t *testing.T) {
	var cases []struct {
		ID, Scene, Check string
		Turns            []string
	}
	raw, err := os.ReadFile("testdata/acropolis/dialogues.json")
	if err != nil || json.Unmarshal(raw, &cases) != nil || len(cases) != 50 {
		t.Fatal("missing dialogue corpus")
	}
	seen := map[string]bool{}
	turns := 0
	for _, tc := range cases {
		if seen[tc.ID] || tc.ID == "" || tc.Scene == "" || tc.Check == "" || len(tc.Turns) == 0 {
			t.Fatal(tc.ID)
		}
		seen[tc.ID] = true
		turns += len(tc.Turns)
		t.Run(tc.ID, func(t *testing.T) {
			p := rehearsal(t)
			if tc.ID == "47" {
				p.Instructions = nil
				p.RequestPolicy = nil
			}
			if tc.ID == "48" {
				for i, r := range p.Instructions {
					if r.ID == p.RequestPolicy.OptionalInstructionID {
						p.Instructions[i].Disabled = true
					}
				}
			}
			before := p.Clone()
			for _, q := range tc.Turns {
				calls := 0
				rt := testTransport(func(req *http.Request) (*http.Response, error) {
					calls++
					var cfg struct {
						Store        *bool
						Tools        []any
						Input        []turn
						Instructions string
					}
					if json.NewDecoder(req.Body).Decode(&cfg) != nil || cfg.Store == nil || *cfg.Store || len(cfg.Tools) > 0 || len(cfg.Input) != 2 ||
						cfg.Input[1] != (turn{"user", q}) || strings.Contains(cfg.Instructions, tc.Check) || strings.Contains(cfg.Input[0].Content, tc.Check) {
						t.Fatal("case or user text leaked across roles")
					}
					var contextData struct {
						Requests *struct{ Optional []string } `json:"solicitudes"`
					}
					if json.Unmarshal([]byte(cfg.Input[0].Content), &contextData) != nil ||
						(contextData.Requests == nil) != (tc.ID == "47") ||
						tc.ID == "48" && len(contextData.Requests.Optional) > 0 {
						t.Fatal("voice restored disabled fields")
					}
					response := map[string]any{"intent": "answer", "safety": "clear", "neutral": false, "text": "Tu plaza está confirmada", "media_index": 0}
					if contextData.Requests != nil {
						response["request"] = nil
					}
					raw, _ := json.Marshal(response)
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(sample(string(raw))))}, nil
				})
				answer, err := respond(context.Background(), rt, "sk-"+strings.Repeat("v", 32), p, q, nil)
				if tc.ID == "43" {
					if err != nil || calls != 0 || !answer.Handoff || answer.HandoffReason != "opt_out" || answer.Text != "" {
						t.Fatal("a stop request must not reach the provider or produce a sales message")
					}
					continue
				}
				if err != nil || calls != 1 {
					t.Fatal(err, calls)
				}
				plan := ResolveTurn(p, answer, q)
				if !plan.Reply.Clarification || strings.Contains(plan.Reply.Text, "Tu plaza está confirmada") || len(plan.Changes) > 0 || plan.Reply.Handoff || plan.Reply.AwaitingConfirmation || !p.Equal(before) {
					t.Fatal("unverified action accepted or draft modified")
				}
			}
		})
	}
	if turns != 74 {
		t.Fatal("unexpected visitor message count", turns)
	}
}

func TestIntakeChoiceRequiresTheListActuallyShown(t *testing.T) {
	p := rehearsal(t)
	const start = "Elena Prado, familia@example.invalid. Quiero participar."
	first := decide(t, &p, start, "start", person("n1", start, field("full_name", "Elena Prado"), field("email", "familia@example.invalid")))
	if !strings.HasPrefix(first.Question, "fields/") || !strings.Contains(first.Reply.Text, "sábado 9 de enero") {
		t.Fatal(first)
	}
	wire, _ := json.Marshal(requestProjection(p.RequestPolicy, p.RuntimeConversation, intakeCue{}))
	if !strings.Contains(string(wire), `"offered_sessions":[1,2]`) || strings.Contains(string(wire), first.Question) {
		t.Fatal(string(wire))
	}
	for _, m := range []string{"matching", "also matching day", "conflicting day", "conflicting time", "conflicting number", "relative", "reordered", "expired", "changed", "wrong participant", "wrong choice", "two choices", "revised", "no list"} {
		t.Run(m, func(t *testing.T) {
			copy := p.Clone()
			copy.RuntimeConversation = p.RuntimeConversation.Clone()
			c := &copy.RuntimeConversation
			const question = "Elijo la segunda fecha de la lista."
			msg := question
			n := 2
			switch m {
			case "also matching day":
				msg = "Elijo la segunda fecha, el sábado 9 de enero a las 17:00."
			case "conflicting day":
				msg = "Elijo la segunda fecha, el jueves."
			case "conflicting time":
				msg = "Seguramente la segunda fecha a las 19:30."
			case "conflicting number":
				msg = "Mejor la segunda fecha, el 7 de enero."
			case "relative":
				msg = "La segunda fecha, mañana."
			case "reordered":
				c.Sessions[0], c.Sessions[1] = c.Sessions[1], c.Sessions[0]
			case "expired":
				c.LastQuestion = ""
			case "changed":
				c.Sessions[1].StartsAt = "2027-01-09T18:30:00-05:00"
			case "wrong participant":
				c.People[0].Role = "companion"
			case "wrong choice":
				n = 1
			case "two choices":
				msg = "Estoy entre la primera y la segunda fecha."
			case "revised":
				c.People[0].Revision++
			case "no list":
				c.LastQuestion = "fields"
			}
			reply := decide(t, &copy, msg, "supply", person("p1", "segunda fecha", dateField("segunda fecha", n)))
			if m == "matching" || m == "also matching day" {
				if len(reply.People) != 1 || reply.People[0].State != "pending" || reply.People[0].Fields["participation_date"] != "2027-01-09" || !strings.Contains(reply.Reply.Text, "17:00") {
					t.Fatal(reply)
				}
			} else if len(reply.Changes) > 0 || len(reply.People) > 0 && reply.People[0].State == "pending" {
				t.Fatal("stale or mismatched ordinal", reply)
			}
		})
	}
	// Two indistinguishable dates must not create an ordinal prompt.
	for _, id := range []string{"three", "four"} {
		c := &p.RuntimeConversation
		c.Sessions = append(c.Sessions, domain.AIAgentSession{ID: id, ActivityID: "E1", StartsAt: "2027-01-11T12:00:00-05:00"})
	}
	question := decide(t, &p, "¿Qué me falta?", "status", person("p1", "¿Qué me falta?"))
	if question.Question != "fields" || strings.Contains(question.Reply.Text, "vigente") || strings.Contains(question.Reply.Text, "sábado") {
		t.Fatal(question)
	}
}

func TestIntakeStatusEchoesOnlyTheCurrentRequestedSlot(t *testing.T) {
	p := rehearsal(t)
	const msg = "Quiero registrarme. Elena Prado, el sábado, familia@example.invalid."
	receipt := decide(t, &p, msg, "start", person("n1", msg, field("full_name", "Elena Prado"), dateField("sábado", 2), field("email", "familia@example.invalid")))
	if len(receipt.People) != 1 || receipt.People[0].State != "pending" {
		t.Fatal(receipt)
	}
	for _, v := range []string{"same", "reviewed", "companion", "moved", "disabled", "removed", "different activity", "obsolete year", "withdrawn field", "cancellation"} {
		t.Run(v, func(t *testing.T) {
			c := p.RuntimeConversation.Clone()
			policy := p.RequestPolicy.Clone()
			r := &c.People[0]
			switch v {
			case "reviewed":
				r.State = "reviewed"
			case "companion":
				r.Role = "companion"
			case "moved":
				c.Sessions[1].StartsAt = "2027-01-09T18:30:00-05:00"
			case "disabled":
				c.Sessions[1].Disabled = true
			case "removed":
				c.Sessions = nil
			case "different activity":
				c.Sessions[1].ActivityID = "E2"
			case "obsolete year":
				c.Sessions[1].StartsAt = "2038-01-09T17:00:00-05:00"
			case "withdrawn field":
				policy.Required = []string{"full_name", "email"}
			case "cancellation":
				r.Kind = "cancellation"
			}
			out := intakeStyle{}.statusFor(policy, c, 0)
			text := out.Reply.Text
			wantDate := v == "same" || v == "reviewed" || v == "companion"
			wantWarning := !wantDate && v != "withdrawn field" && v != "cancellation"
			if strings.Contains(text, "sábado 9 de enero a las 17:00") != wantDate ||
				strings.Contains(text, "agenda vigente") != wantWarning ||
				strings.Contains(text, "18:30") || strings.Contains(text, "@") || strings.Contains(text, "Prado") ||
				len(out.Changes) != 0 || out.Reply.Handoff || out.Question != "" ||
				(v == "companion" && !strings.Contains(text, "tu acompañante")) ||
				(v == "reviewed" && !strings.Contains(text, "no confirma una plaza")) {
				t.Fatal(out)
			}
		})
	}
}

func TestIntakeMissingFieldPhrasing(t *testing.T) {
	p := rehearsal(t)
	c := p.RuntimeConversation
	r := domain.AIRequestPerson{Role: "primary", State: "draft", Activity: "E1", Title: "Conócete a ti mismo", Fields: map[string]string{}}
	first := askMissing(p.RequestPolicy, r, c, true)
	if !strings.Contains(first, ", ¿me compartes tu nombre completo, tu correo electrónico y la fecha de participación?") {
		t.Fatal(first)
	}
	r.Fields["full_name"] = "Elena Prado"
	r.Fields["email"] = "familia@example.invalid"
	if date := askMissing(p.RequestPolicy, r, c, false); !strings.HasPrefix(date, "¿Qué fecha prefieres?\n• ") {
		t.Fatal(date)
	}
	r.Role = "companion"
	if date := askMissing(p.RequestPolicy, r, c, false); !strings.HasPrefix(date, "¿Qué fecha prefiere tu acompañante?\n• ") {
		t.Fatal(date)
	}
	delete(r.Fields, "full_name")
	r.Fields["participation_date"] = "2027-01-09"
	if name := askMissing(p.RequestPolicy, r, c, true); name != "Para que el equipo revise la solicitud de tu acompañante en «Conócete a ti mismo», ¿me compartes su nombre completo?" {
		t.Fatal(name)
	}
	if name := askMissing(p.RequestPolicy, r, c, false); name != "¿Me compartes el nombre completo?" {
		t.Fatal(name)
	}
}

func TestIntakeCorrectionsRepeatJustTheNewDateAndNeverReuseStaleDates(t *testing.T) {
	p := rehearsal(t)
	saveElena(t, &p)
	const change = "En realidad iré el jueves"
	updated := decide(t, &p, change, "correct", person("p1", change, dateField("jueves", 1)))
	if len(updated.Changes) != 1 || !strings.Contains(updated.Reply.Text, "para el jueves 7 de enero a las 19:00") || strings.Contains(updated.Reply.Text, "sábado") {
		t.Fatal(updated)
	}
	const add = "Voy con mi hermano, el mismo correo"
	brother := decide(t, &p, add, "add", child("mi hermano", share("email", "el mismo correo")))
	if len(brother.Changes) != 1 || strings.Contains(brother.Reply.Text, "Acompañante 1") || !strings.Contains(brother.Reply.Text, "tu acompañante") || !strings.Contains(brother.Reply.Text, "opcional") {
		t.Fatal(brother)
	}
	const sameDate = "¿El mismo día para mi hermano?"
	request := person("p2", "mi hermano", share("participation_date", "mismo día"))
	offer := decide(t, &p, sameDate, "offer_share", request)
	if !strings.HasPrefix(offer.Question, "share_participation_date/") {
		t.Fatal(offer)
	}
	for _, variant := range []string{"past", "moved", "paused", "missing"} {
		t.Run(variant, func(t *testing.T) {
			changed := p.Clone()
			ctx := &changed.RuntimeConversation
			switch variant {
			case "past":
				ctx.Today = "2027-01-08"
			case "moved":
				ctx.Sessions[0].StartsAt = "2027-01-07T18:30:00-05:00"
			case "paused":
				ctx.Sessions[0].Disabled = true
			case "missing":
				ctx.Sessions = ctx.Sessions[1:]
			}
			info, _ := json.Marshal(requestProjection(changed.RequestPolicy, *ctx, intakeCue{}))
			if strings.Contains(string(info), "19:00") {
				t.Fatal("stale date sent to provider")
			}
			for _, attempt := range []TurnPlan{
				decide(t, &changed, "sí", "accept_share", person("p2", "sí")),
				decide(t, &changed, sameDate, "offer_share", request),
				decide(t, &changed, sameDate, "supply", request),
			} {
				if !attempt.Reply.Clarification || len(attempt.Changes) > 0 || strings.Contains(attempt.Reply.Text, "19:00") || ctx.People[1].Fields["participation_date"] != "" {
					t.Fatal(attempt)
				}
			}
		})
	}
}

func TestSameChatRecallKeepsPastAdviceSeparateFromCurrentFacts(t *testing.T) {
	for _, mode := range []string{"general", "intake", "forgotten"} {
		t.Run(mode, func(t *testing.T) {
			p := rehearsal(t)
			if mode == "general" {
				p.Instructions, p.RequestPolicy, p.Voice, p.Tone = nil, nil, "", "friendly"
				p.Personality = "Orienta a los visitantes de la escuela."
			}
			const past = "Corrección, usa el mandil verde."
			const question = "¿Recuerdas qué me dijeron que llevara?"
			const current = "El taller comienza a las 18:15."
			p.Knowledge = current
			p.RuntimeConversation.History = nil
			if mode != "forgotten" {
				p.RuntimeConversation.History = []domain.AIRecall{{Author: "equipo", Body: past}}
			}
			wire, err := payload(p, question, nil)
			var body struct {
				Instructions string
				Input        []turn
			}
			if err != nil || json.Unmarshal(wire, &body) != nil || len(body.Input) != 2 ||
				body.Input[0].Role != "user" || body.Input[1] != (turn{"user", question}) {
				t.Fatalf("unexpected prompt: %v", err)
			}
			var facts struct {
				Knowledge string
				History   []domain.AIRecall `json:"same_chat"`
			}
			if json.Unmarshal([]byte(body.Input[0].Content), &facts) != nil || facts.Knowledge != current ||
				!reflect.DeepEqual(facts.History, p.RuntimeConversation.History) ||
				strings.Contains(body.Instructions, past) || strings.Contains(body.Instructions, current) {
				t.Fatal("historical advice must not become current business knowledge or instructions")
			}
			remember := mode != "forgotten"
			if strings.Contains(body.Instructions, sameChatRules) != remember ||
				strings.Contains(body.Instructions, "resume en pasado") != remember ||
				strings.Count(string(wire), past) != len(facts.History) {
				t.Fatal("only a turn with same-chat evidence may report what the team previously said")
			}
		})
	}
}

func TestIntakeOnlyCurrentVerifiedQuestionsFollowOldHistory(t *testing.T) {
	p := rehearsal(t)
	old := []domain.AIBotTurn{{Question: "No he leído filosofía.", Answer: "Puedes asistir como oyente."}}
	type prompt struct {
		Input []turn `json:"input"`
	}
	read := func(t *testing.T, profile domain.AIBotProfile, question string) []turn {
		t.Helper()
		raw, err := payload(profile, question, old)
		var req prompt
		if err != nil || json.Unmarshal(raw, &req) != nil || len(req.Input) < 4 {
			t.Fatalf("invalid request, %v", err)
		}
		tail := req.Input[3:]
		if tail[len(tail)-1] != (turn{"user", question}) || req.Input[2].Content != old[0].Answer {
			t.Fatal("moved user input or changed earlier history")
		}
		return req.Input
	}
	offer := decide(t, &p, "Ah qué bueno, me interesa el sábado. ¿Cuánto es?", "invite", person("n1", "sábado", dateField("sábado", 2)))
	wire := read(t, p, "si")
	if len(wire) != 5 || wire[3].Role != "assistant" || !strings.Contains(wire[3].Content, "solicitud para participar el sábado 9 de enero a las 17:00") ||
		!strings.Contains(wire[0].Content, `"prior_activity":1`) || strings.Contains(wire[0].Content, offer.Question) {
		t.Fatal("missing, stale or overexposed invitation", wire[3:])
	}
	for _, s := range []string{"no question", "other identity", "shifted", "past", "paused", "handoff", "generic"} {
		t.Run(s, func(t *testing.T) {
			alt := p.Clone()
			c := &alt.RuntimeConversation
			switch s {
			case "no question":
				c.LastQuestion = ""
			case "other identity":
				c.Sessions[1].ID = "foreign"
			case "shifted":
				c.Sessions[1].StartsAt = "2027-01-09T19:00:00-05:00"
			case "past":
				c.Today = "2027-01-10"
			case "paused":
				c.Sessions[1].Disabled = true
			case "handoff":
				alt.RuntimeOfferPending = true
			case "generic":
				alt.RequestPolicy = nil
				alt.Instructions = nil
			}
			msgs := read(t, alt, "si")
			if s == "handoff" {
				if len(msgs) != 5 || msgs[3] != (turn{"assistant", alt.HandoffQuestion()}) {
					t.Fatalf("the current offer must replace the invitation %v", msgs[3:])
				}
			} else if len(msgs) != 4 {
				t.Fatalf("unexpected extra question in %s", s)
			}
			if strings.Contains(msgs[0].Content, `"prior_question":"register"`) {
				t.Fatalf("recalled an inactive registration in %s", s)
			}
		})
	}
	decide(t, &p, "si", "accept", person("n1", "si"))
	wire = read(t, p, "Elena Prado")
	directive := instructionsForIntake(p)
	if !strings.Contains(directive, "Turno de recogida para p1. Faltan full_name, email.") || !strings.Contains(wire[0].Content, `"missing":["full_name","email"]`) {
		t.Fatal("a direct answer needs an extraction target, not a free-form request")
	}
	conflicting := p.Clone()
	conflicting.RuntimeOfferPending = true
	if strings.Contains(instructionsForIntake(conflicting), "Turno de recogida para") {
		t.Fatal("supplied data instructions during handoff confirmation")
	}
	if len(wire) != 5 || !strings.Contains(wire[3].Content, "tu nombre completo") || strings.Contains(wire[3].Content, "fecha") || !strings.Contains(wire[0].Content, `"prior_target":"p1"`) {
		t.Fatal("only missing fields of the correct participant should be asked")
	}
	const details = "Elena Prado, familia@example.invalid"
	decide(t, &p, details, "supply", person("p1", details, field("full_name", "Elena Prado"), field("email", "familia@example.invalid")))
	decide(t, &p, "También va Lucas Prado", "add", child("Lucas Prado", field("full_name", "Lucas Prado")))
	decide(t, &p, "Lucas no tiene correo", "offer_share", person("p2", "Lucas", share("email", "no tiene correo")))
	wire = read(t, p, "sí")
	if len(wire) != 5 || !strings.Contains(wire[3].Content, "mismo correo") || !strings.Contains(wire[0].Content, `"prior_target":"p2"`) {
		t.Fatal("missing sharing target")
	}
	for _, input := range wire {
		if strings.Contains(input.Content, "familia@example.invalid") || strings.Contains(input.Content, "Prado") {
			t.Fatal("replayed a protected value")
		}
	}
	p.RuntimeConversation.People[1].Revision++
	if len(read(t, p, "sí")) != 4 {
		t.Fatal("reused sharing question after review")
	}
}

func TestIntakeExceptionOffersHelpWithoutChangingARequest(t *testing.T) {
	p := rehearsal(t)
	saveElena(t, &p)
	p.HandoffPrompt = "Una persona puede revisar tu caso. Podría tardar unos minutos. ¿Quieres que la contactemos?"
	const body = "El jueves se completó el aforo. El equipo tendría que evaluar la excepción."
	raw, _ := json.Marshal(map[string]any{"intent": "offer", "safety": "clear", "media_index": 0, "text": body, "neutral": true, "request": nil})
	answer, err := parseAgentReply([]byte(sample(string(raw))), p)
	if err != nil {
		t.Fatal(err)
	}
	plan := ResolveTurn(p, answer, "¿Podrían hacer una excepción para mi hermano?")
	if plan.Intake || len(plan.Changes) != 0 || plan.Reply.Handoff || !plan.Reply.AwaitingConfirmation || plan.Reply.Text != body+" "+p.HandoffQuestion() || strings.Count(plan.Reply.Text, "?") != 1 {
		t.Fatal(plan)
	}
	p.RuntimeOfferPending = true
	const consent = "sí, por favor"
	handoff := ResolveTurn(p, domain.AIBotReply{Consent: "accept", Evidence: consent}, consent)
	if !handoff.Reply.Handoff || handoff.Reply.HandoffReason != "accepted" || len(handoff.Changes) > 0 || handoff.Reply.AwaitingConfirmation {
		t.Fatal(handoff)
	}
}

func TestDateScopeConfirmsOnlyVerifiedParticipants(t *testing.T) {
	p := rehearsal(t)
	saveElena(t, &p)
	const add = "Mi hermano Lucas Prado, mismo correo y misma fecha"
	decide(t, &p, add, "add", child("Lucas Prado", field("full_name", "Lucas Prado"), share("email", "mismo correo"), share("participation_date", "misma fecha")))
	c := &p.RuntimeConversation
	if len(c.People) != 2 || c.People[1].State != "pending" {
		t.Fatalf("setup: %+v", c.People)
	}
	c.People[0].State = "reviewed"
	if !strings.Contains(instructionsForIntake(p), "Esa operación hace la pregunta sin mover a nadie.") {
		t.Fatal("missing group date clarification")
	}
	const q = "¿Y puedo cambiar para el jueves?"
	proposal := person("p1", q, dateField("jueves", 1))
	for _, literal := range []string{q, "jueves", "para el jueves"} {
		// A model may mislabel the date itself or the whole question as
		// evidence of the owner. In a party this must still only ask.
		ambiguous := p.Clone()
		ask := decide(t, &ambiguous, q, "correct", person("p1", literal, dateField("jueves", 1)))
		if len(ask.Changes) != 0 || !strings.HasPrefix(ask.Question, "date_scope/") ||
			!strings.Contains(ask.Reply.Text, "¿Para quién") || !reflect.DeepEqual(ambiguous.RuntimeConversation.People, c.People) {
			t.Fatal(literal, ask)
		}
	}
	first := decide(t, &p, q, "propose_date", proposal)
	cue := currentIntakeCue(p.RequestPolicy, *c)
	if rules := instructionsForIntake(p); !strings.Contains(rules, "La última pregunta ya propone una fecha") || strings.Contains(rules, "Esa operación hace la pregunta sin mover a nadie.") {
		t.Fatal("the pending date must override new proposals")
	}
	if len(first.Changes) != 0 || cue.kind != "date_scope" || cue.activity != 1 || !strings.Contains(first.Reply.Text, "jueves 7 de enero a las 19:00") || cue.question != first.Reply.Text || strings.Contains(first.Question, "Elena") {
		t.Fatal(first, cue)
	}
	const one = "Solo para mí"
	const two = "Solo Lucas"
	const both = "Para los dos"
	for _, choice := range []struct {
		input     string
		positions []int
	}{
		{one, []int{0}}, {two, []int{1}}, {both, []int{0, 1}},
	} {
		t.Run(choice.input, func(t *testing.T) {
			r := p.Clone()
			var people []observedPerson
			for _, i := range choice.positions {
				people = append(people, person(ref(i), choice.input))
			}
			plan := decide(t, &r, choice.input, "select_date", people...)
			if len(plan.Changes) != len(people) || !strings.Contains(plan.Reply.Text, "jueves 7") || (len(people) == 1) != strings.Contains(plan.Reply.Text, "demás solicitudes") {
				t.Fatal(plan)
			}
			for i, entry := range plan.People {
				if slices.Contains(choice.positions, i) {
					if entry.State != "pending" || i == 0 && entry.Kind != "change" || entry.Fields["participation_date"] != "2027-01-07" || entry.Revision != c.People[i].Revision+1 || entry.Fields["email"] != c.People[i].Fields["email"] {
						t.Fatal(entry)
					}
				} else if !reflect.DeepEqual(entry, c.People[i]) {
					t.Fatalf("unselected participant changed: %+v", entry)
				}
			}
			if again := decide(t, &r, choice.input, "select_date", people...); len(again.Changes) > 0 || !again.Reply.Clarification {
				t.Fatal(again)
			}
		})
	}
	for name, mutate := range map[string]func(*domain.AIConversationContext){
		"unrelated":           func(v *domain.AIConversationContext) { v.LastQuestion = "fields" },
		"review changed":      func(v *domain.AIConversationContext) { v.People[1].Revision++ },
		"group changed":       func(v *domain.AIConversationContext) { v.People[1].Group = "different" },
		"cancelled":           func(v *domain.AIConversationContext) { v.People[0].Kind = "cancellation" },
		"agenda changed":      func(v *domain.AIConversationContext) { v.Sessions[0].StartsAt = "2027-01-07T17:30:00-05:00" },
		"expired":             func(v *domain.AIConversationContext) { v.Today = "2027-01-08" },
		"no longer available": func(v *domain.AIConversationContext) { v.Sessions[0].Disabled = true },
		"blocked":             func(v *domain.AIConversationContext) { v.Blocked = true },
	} {
		t.Run(name, func(t *testing.T) {
			r := p.Clone()
			mutate(&r.RuntimeConversation)
			if cue := currentIntakeCue(r.RequestPolicy, r.RuntimeConversation); cue.kind != "" {
				t.Fatal(cue)
			}
			if change := decide(t, &r, one, "select_date", person("p1", one)); len(change.Changes) > 0 {
				t.Fatal(change)
			}
		})
	}
	for _, recipients := range [][]observedPerson{
		{}, {person("p1", "mí")}, {person("n1", one)}, {person("p1", one, dateField(one, 2))}, {person("p1", one), person("p1", one)},
	} {
		r := p.Clone()
		if change := decide(t, &r, one, "select_date", recipients...); len(change.Changes) > 0 || !change.Reply.Clarification {
			t.Fatal(change)
		}
	}
}

// The first message itself contains a line break. It is one source, while
// the optional phone was volunteered in a second message, not inferred.
func TestIntakeBurstWirePreservesEachSourceAndAMultilineValue(t *testing.T) {
	p := rehearsal(t)
	p.RuntimeConversation.Phone = "absent"
	const first = "Me apunto el jueves"
	decide(t, &p, first, "start", person("n1", first, dateField("jueves", 1)))
	const details = "Elena Prado, 29 años.\nfamilia@example.invalid"
	const number = "+1 202 555 0115"
	const joined = details + "\n" + number
	p.RuntimeConversation.Fragments = []string{details, number}
	read := func(p domain.AIBotProfile) string {
		t.Helper()
		wire, err := payload(p, joined, nil)
		if err != nil {
			t.Fatal(err)
		}
		var body struct {
			Input []turn `json:"input"`
		}
		if json.Unmarshal(wire, &body) != nil || len(body.Input) < 2 {
			t.Fatal("no messages")
		}
		for i, msg := range body.Input {
			if msg.Role == "user" && i < len(body.Input)-1 && (strings.Contains(msg.Content, number) || strings.Contains(msg.Content, "familia@example.invalid")) {
				t.Fatal("duplicated incoming values")
			}
		}
		return body.Input[len(body.Input)-1].Content
	}
	var last struct {
		Messages []struct {
			Input int
			Text  string
		} `json:"mensajes"`
	}
	if json.Unmarshal([]byte(read(p)), &last) != nil || len(last.Messages) != 2 || last.Messages[0].Input != 0 || last.Messages[1].Input != 1 || last.Messages[0].Text != details || last.Messages[1].Text != number {
		t.Fatal(last)
	}
	for _, mode := range []string{"confirm", "single", "without policy"} {
		v := p.Clone()
		switch mode {
		case "confirm":
			v.RuntimeOfferPending = true
		case "single":
			v.RuntimeConversation.Fragments = []string{joined}
		case "without policy":
			v.RequestPolicy = nil
			v.Instructions = nil
		}
		if read(v) != joined {
			t.Errorf("changed the original message for %s", mode)
		}
		if strings.Contains(instructionsForIntake(v), "Ha llegado una ráfaga") {
			t.Errorf("unwarranted fragments for %s", mode)
		}
	}
	for _, fragments := range [][]string{{"Elena", "Prado"}, {"a", "b", "c", "d", "e", "f", "g"}, {"a", ""}} {
		v := p.Clone()
		v.RuntimeConversation.Fragments = fragments
		query := strings.Join(fragments, "\n")
		if fragments[0] == "Elena" {
			query = joined
		}
		if _, err := payload(v, query, nil); err == nil {
			t.Fatalf("invalid fragmentation accepted (%d)", len(fragments))
		}
	}
	mobile := field("mobile", number)
	mobile.Input = 1
	plan := decide(t, &p, joined, "supply", person("p1", "Elena Prado", field("full_name", "Elena Prado"), field("age", "29"), field("email", "familia@example.invalid"), mobile))
	if len(plan.Changes) != 1 || plan.Changes[0].Fields["mobile"] != 1 || plan.Changes[0].Fields["email"] != 0 || len(plan.People) != 1 || plan.People[0].State != "pending" || plan.People[0].Fields["mobile"] != "+12025550115" || plan.People[0].Fields["age"] != "29" || strings.Contains(plan.Reply.Text, "555") || strings.Contains(plan.Reply.Text, "celular") {
		t.Fatal(plan)
	}
}

func TestShareEmailBeforeAddingANewCompanion(t *testing.T) {
	p := rehearsal(t)
	const offerCue = "Hay una solicitud cuyo titular puede compartir su correo"
	const acceptanceCue = "La última pregunta propone iniciar una solicitud para otra persona"
	checkCue := func(p domain.AIBotProfile, offer, accept bool) {
		t.Helper()
		rules := instructionsForIntake(p)
		if strings.Contains(rules, offerCue) != offer || strings.Contains(rules, acceptanceCue) != accept || strings.Contains(rules, "familia@example.invalid") {
			t.Fatal("shared email guidance is not bound to the eligible turn")
		}
	}
	checkCue(p, false, false)
	saveElena(t, &p)
	checkCue(p, true, false)
	const mention = "Mi papá no tiene correo"
	a := child("Mi papá", share("email", "no tiene correo"))
	noOffer := p.Clone()
	if x := decide(t, &noOffer, "sí", "accept_share", child("sí")); len(x.Changes) != 0 || !x.Reply.Clarification {
		t.Fatal(x)
	}
	first := decide(t, &p, mention, "offer_share", a)
	checkCue(p, false, true)
	cue := currentIntakeCue(p.RequestPolicy, p.RuntimeConversation)
	if len(first.Changes) != 0 || len(p.RuntimeConversation.People) != 1 || cue.kind != "share_email" || cue.activity != 1 || cue.target != "n1" || cue.question != first.Reply.Text || strings.Contains(first.Question, "example.invalid") || strings.Contains(first.Reply.Text, "@") || !strings.Contains(first.Reply.Text, "mismo correo") {
		t.Fatal(first, cue)
	}
	for _, mode := range []string{"changed", "other people", "withdrawn", "handoff", "replayed", "different recipient"} {
		r := p.Clone()
		c := &r.RuntimeConversation
		recip := child("sí")
		switch mode {
		case "changed":
			c.People[0].Revision++
		case "other people":
			other := c.People[0].Clone()
			other.Role = "companion"
			c.People = append(c.People, other)
		case "withdrawn":
			r.RequestPolicy.SharedWhenExplicit = []string{"participation_date"}
		case "handoff":
			r.RuntimeOfferPending = true
		case "replayed":
			c.LastQuestion = "register"
		case "different recipient":
			recip.Ref = "n2"
		}
		checkCue(r, mode == "changed" || mode == "replayed", mode == "different recipient")
		if mode == "withdrawn" {
			if key, _ := newCompanionOffer(r.RequestPolicy, *c); key != "" {
				t.Fatal("unavailable share still current")
			}
			continue
		}
		if x := decide(t, &r, "sí", "accept_share", recip); len(x.Changes) != 0 || !x.Reply.Clarification {
			t.Fatal(mode, x)
		}
	}
	second := decide(t, &p, "sí", "accept_share", child("sí"))
	checkCue(p, false, false)
	if !strings.Contains(instructionsForIntake(p), "Para la misma fecha que el titular") {
		t.Fatal("missing guidance for an explicitly shared date")
	}
	if len(second.Changes) != 1 || len(second.People) != 2 || second.People[1].Fields["email"] != "familia@example.invalid" || len(second.People[1].Fields) != 1 || second.People[1].State != "draft" || !strings.Contains(second.Reply.Text, "nombre completo") || strings.Contains(second.Reply.Text, "correo") || strings.Contains(second.Reply.Text, "@") || second.People[1].Session != "" {
		t.Fatal(second)
	}
	if x := decide(t, &p, "sí", "accept_share", child("sí")); len(x.Changes) != 0 || len(p.RuntimeConversation.People) != 2 {
		t.Fatal(x)
	}
	complete := decide(t, &p, "Luis Prado, mismo día", "supply", person("p2", "Luis Prado", field("full_name", "Luis Prado"), share("participation_date", "mismo día")))
	if len(complete.Changes) != 1 || complete.People[1].State != "pending" || complete.People[0].Revision != 1 || complete.People[1].Session != complete.People[0].Session {
		t.Fatal(complete)
	}
}

func TestAbsenceNoticeIsAnOfferNotACancellation(t *testing.T) {
	p := rehearsal(t)
	p.HandoffPrompt = "Una persona puede revisar el caso. Puede tardar unos minutos. ¿Quieres hablar con el equipo?"
	const empathy = "Gracias por avisarnos. Espero que todo vaya bien."
	wire := func(profile domain.AIBotProfile, text string, media int) (domain.AIBotReply, error) {
		raw, _ := json.Marshal(map[string]any{"safety": "clear", "intent": "attendance_notice", "text": text, "media_index": media, "neutral": true, "request": nil})
		return parseAgentReply([]byte(sample(string(raw))), profile)
	}
	if _, err := wire(p, empathy, 0); err == nil {
		t.Fatal("absence before a request")
	}
	saveElena(t, &p)
	before := p.RuntimeConversation.Clone()
	reply, err := wire(p, empathy, 0)
	if err != nil {
		t.Fatal(err)
	}
	notice := ResolveTurn(p, reply, "No voy a poder ir")
	if notice.Intake || len(notice.Changes) != 0 || notice.Reply.Handoff || !notice.Reply.AwaitingConfirmation || notice.Reply.Text != empathy+" "+p.HandoffPrompt || !reflect.DeepEqual(before, p.RuntimeConversation) {
		t.Fatal(notice)
	}
	decline := p.Clone()
	decline.RuntimeOfferPending = true
	const later = "Yo les aviso luego, gracias"
	closed := ResolveTurn(decline, domain.AIBotReply{Consent: "decline", Evidence: later}, later)
	if closed.Reply.Handoff || closed.Reply.AwaitingConfirmation || closed.Reply.HandoffReason != "declined" || len(closed.Changes) != 0 || strings.Contains(closed.Reply.Text, "?") {
		t.Fatal(closed)
	}
	for _, mode := range []string{"blocked", "draft", "cancelled", "image", "private", "pending"} {
		r := p.Clone()
		text, media := empathy, 0
		switch mode {
		case "blocked":
			r.RuntimeConversation.Blocked = true
		case "draft":
			r.RuntimeConversation.People[0].State = "draft"
		case "cancelled":
			r.RuntimeConversation.People[0].Kind = "cancellation"
		case "image":
			media = 1
		case "private":
			text = "familia@example.invalid"
		case "pending":
			r.RuntimeOfferPending = true
		}
		if _, err := wire(r, text, media); err == nil {
			t.Errorf("unsafe absence notice under %s", mode)
		}
	}
}

func TestOptionalDeclineAfterReceiptDoesNotAskAgain(t *testing.T) {
	p := rehearsal(t)
	const text = "Elena Prado, familia@example.invalid, sábado"
	decide(t, &p, text, "start", person("n1", text, field("full_name", "Elena Prado"), field("email", "familia@example.invalid"), dateField("sábado", 2)))
	const no = "No doy mi edad"
	decline := observedField{Field: "age", Declined: true, Literal: no}
	for i := 0; i < 2; i++ {
		x := decide(t, &p, no, "supply", person("p1", no, decline))
		if len(x.Changes) != 1-i || x.Reply.Clarification || !strings.Contains(x.Reply.Text, "opcionales") || !strings.Contains(x.Reply.Text, "pendiente") || strings.ContainsAny(x.Reply.Text, "?¿") || len(x.People) != 1 || x.People[0].State != "pending" || x.Question != "" {
			t.Fatal(x)
		}
	}
}

func TestVoiceWithLocalAgendaCanGuideWithoutCollecting(t *testing.T) {
	for _, mode := range []string{"guidance", "authorized", "no agenda", "original agent"} {
		t.Run(mode, func(t *testing.T) {
			p := rehearsal(t)
			if mode != "authorized" {
				p.Instructions, p.RequestPolicy = nil, nil
			}
			switch mode {
			case "no agenda":
				p.RuntimeConversation.Sessions = nil
			case "original agent":
				p.Voice, p.Tone, p.Personality = "", "friendly", "Atiende consultas sobre la sede."
			}
			wire, err := payload(p, "Me gustaría anotarme", nil)
			var body struct{ Instructions string }
			if err != nil || json.Unmarshal(wire, &body) != nil {
				t.Fatalf("payload: %v", err)
			}
			if strings.Contains(body.Instructions, guidanceOnlyRules) != (mode == "guidance") ||
				strings.Contains(string(wire), `"request_update"`) != (mode == "authorized") {
				t.Fatal("mismatch between guidance, local policy and request capabilities")
			}
			if strings.Contains(body.Instructions, "por qué antes atendía una persona") != (p.Voice == domain.AcroVoiceID) {
				t.Fatal("the voice's introduction rules must not leak to other profiles")
			}
		})
	}
}

func TestGroupDatesUseOnlyVerifiedSessionsAndRoles(t *testing.T) {
	p := rehearsal(t)
	saveElena(t, &p)
	const add = "También va Lucas Prado, mismo correo y misma fecha"
	decide(t, &p, add, "add", child("Lucas Prado", field("full_name", "Lucas Prado"), share("email", "mismo correo"), share("participation_date", "misma fecha")))
	const query = "¿Para qué fecha quedó cada uno?"
	read := func(p domain.AIBotProfile) string {
		t.Helper()
		result := decide(t, &p, query, "status")
		text := result.Reply.Text
		if len(result.Changes) != 0 || len(result.People) != 0 || result.Reply.Handoff || result.Reply.Clarification || !strings.Contains(text, "no confirma una plaza") {
			t.Fatal(result)
		}
		for _, v := range []string{"Prado", "Elena", "Lucas", "@", "celular", "example.invalid", "tu correo", "Mi hermano"} {
			if strings.Contains(text, v) {
				t.Fatal(text)
			}
		}
		return text
	}
	if got := read(p); strings.Count(got, "sábado 9 de enero a las 17:00") != 1 || !strings.Contains(got, "para el grupo") {
		t.Fatal(got)
	}
	decide(t, &p, "Cambia solo mi fecha para el jueves", "correct", person("p1", "solo mi fecha", dateField("jueves", 1)))
	if got := read(p); !strings.Contains(got, "jueves 7 de enero a las 19:00 · tú") || !strings.Contains(got, "sábado 9 de enero a las 17:00 · tu acompañante") {
		t.Fatal(got)
	}
	for _, mode := range []string{"mixed", "withdrawn", "other", "expired", "paused", "shifted", "missing", "partial", "two primary", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			r := p.Clone()
			c := &r.RuntimeConversation
			switch mode {
			case "mixed":
				c.People[0].Group = "other"
			case "withdrawn":
				r.RequestPolicy.AllowCompanions = false
			case "other":
				c.People[0].Activity = "E2"
			case "expired":
				c.Today = "2027-01-08"
			case "paused":
				c.Sessions[0].Disabled = true
			case "shifted":
				c.Sessions[0].StartsAt = "2027-01-07T20:00:00-05:00"
			case "missing":
				c.People[0].Session = ""
			case "partial":
				c.People[0].State = "draft"
			case "two primary":
				c.People[1].Role = "primary"
			case "cancelled":
				c.People[1].Kind = "cancellation"
			}
			if dates := (intakeStyle{}).requestedDates(r.RequestPolicy, *c, c.People); len(dates) > 0 {
				t.Fatal(mode, dates)
			}
		})
	}
	other := p.RuntimeConversation.People[1].Clone()
	other.Fields["full_name"] = "Diego Prado"
	p.RuntimeConversation.People = append(p.RuntimeConversation.People, other)
	if got := read(p); !strings.Contains(got, "2 acompañantes") || strings.Contains(got, "Diego") {
		t.Fatal(got)
	}
}

func TestNewAddressInAGroupRequiresAValidRecipient(t *testing.T) {
	p := rehearsal(t)
	saveElena(t, &p)
	decide(t, &p, "Lucas Prado, mismo correo y misma fecha", "add", child("Lucas Prado", field("full_name", "Lucas Prado"), share("email", "mismo correo"), share("participation_date", "misma fecha")))
	const q = "Mi hermano usará otra dirección"
	first := decide(t, &p, q, "ask_email", person("p2", "Mi hermano"))
	if first.Reply.Text != "¿Qué correo quiere usar Lucas?" || !strings.HasPrefix(first.Question, "update_email/") || len(first.Changes) != 0 || strings.Contains(first.Question, "Lucas") {
		t.Fatal(first)
	}
	guide := instructionsForIntake(p)
	if !strings.Contains(guide, "nuevo correo para p2") || strings.Contains(guide, "Lucas") || strings.Contains(guide, "familia@example.invalid") {
		t.Fatal("unsafe cue")
	}
	const address = "lucas@example.invalid"
	replacement := person("p2", address, field("email", address))
	for _, mode := range []string{"stale", "wrong person", "expired", "pending", "replaced", "blocked", "role", "withdrawn"} {
		t.Run(mode, func(t *testing.T) {
			r := p.Clone()
			c := &r.RuntimeConversation
			a := replacement
			switch mode {
			case "stale":
				c.People[1].Revision++
			case "wrong person":
				a.Ref = "p1"
				a.Role = "primary"
			case "expired":
				c.LastQuestion = ""
			case "pending":
				r.RuntimeOfferPending = true
			case "replaced":
				c.People[1].ID = "different"
			case "blocked":
				c.Blocked = true
			case "role":
				c.People[1].Role = "primary"
			case "withdrawn":
				r.RequestPolicy.Required = []string{"full_name", "participation_date"}
				r.RequestPolicy.SharedWhenExplicit = []string{"participation_date"}
				if key, _ := emailChangeCue(r.RequestPolicy, *c, 1); key != "" {
					t.Fatal("email capability was withdrawn")
				}
				return
			}
			plan := decide(t, &r, address, "correct", a)
			if len(plan.Changes) != 0 || !plan.Reply.Clarification || strings.Contains(plan.Reply.Text, "@") {
				t.Fatal(plan)
			}
		})
	}
	before := p.RuntimeConversation.People[0].Clone()
	update := decide(t, &p, address, "correct", replacement)
	if len(update.Changes) != 1 || update.People[1].Fields["email"] != address || !reflect.DeepEqual(update.People[0], before) || strings.Contains(update.Reply.Text, "@") || strings.HasPrefix(update.Question, "update_email/") {
		t.Fatal(update)
	}
	again := decide(t, &p, "otro@example.invalid", "correct", person("p2", "otro@example.invalid", field("email", "otro@example.invalid")))
	if !again.Reply.Clarification || len(again.Changes) != 0 {
		t.Fatal(again)
	}
	for _, a := range []observedPerson{person("p1", "inexistente"), person("n1", q), person("p3", q), person("p2", q, field("email", q))} {
		x := decide(t, &p, q, "ask_email", a)
		if x.Question != "" || len(x.Changes) != 0 || !x.Reply.Clarification {
			t.Fatal(x)
		}
	}
}

func TestIntakeOfferKeepsConsentQuestionWhenExplanationIsDiscarded(t *testing.T) {
	p := rehearsal(t)
	saveElena(t, &p)
	p.HandoffPrompt = "Una persona puede revisar tu caso. Podría tardar unos minutos. ¿Quieres que la contactemos?"
	const ask = "¿Podrían hacer una excepción para mi hermano?"
	for _, body := range []string{
		"No tiene una plaza confirmada. El equipo tendría que revisar la excepción.",
		"Tu hermano ya está inscrito.",
		"Para cambiar la fecha de una solicitud registrada interviene el equipo.",
		"El equipo debe confirmar la fecha para familia@example.invalid.",
	} {
		plan := ResolveTurn(p, domain.AIBotReply{Text: body, AwaitingConfirmation: true}, ask)
		if plan.Intake || len(plan.Changes) != 0 || plan.Reply != p.HandoffReply("requested") {
			t.Errorf("expected only the saved invitation after %q: %+v", body, plan)
		}
	}
	// Dropping a spurious success claim never initiates a handoff.
	plain := ResolveTurn(p, domain.AIBotReply{Text: "Tu hermano ya está inscrito."}, ask)
	if !plain.Reply.Clarification || plain.Reply.AwaitingConfirmation || plain.Reply.Handoff || len(plain.Changes) != 0 {
		t.Errorf("ordinary answer: %+v", plain)
	}
	unsafe := ResolveTurn(p, domain.AIBotReply{Text: "Tu hermano ya está inscrito.", AwaitingConfirmation: true, HandoffReason: "unsafe"}, ask)
	if unsafe.Reply != domain.AIBotPrivateReply() || len(unsafe.Changes) != 0 {
		t.Errorf("privacy takes precedence: %+v", unsafe)
	}
}

func TestFirstGreetingDoesNotRepeatTheSameSmile(t *testing.T) {
	p := rehearsal(t)
	body := "¡Qué gusto recibirte! 😊 ¿Quieres conocer las actividades?\n\n📅 Sábado\n📍 Aula del Patio"
	want := p.Introduction(false) + "\n\n¡Qué gusto recibirte! ¿Quieres conocer las actividades?\n\n📅 Sábado\n📍 Aula del Patio"
	for _, text := range []string{body, "¡Hola! 😊 " + body, "😊 " + body} {
		if got := Present(p, domain.AIBotReply{Text: text}, false); got.Text != want {
			t.Errorf("first response: %q", got.Text)
		}
	}
	second := domain.AIBotReply{Text: "¡Gracias por avisar! 😊"}
	p.RuntimeConversation.Presented = true
	if Present(p, second, false) != second {
		t.Fatal("subsequent messages should preserve their own wording")
	}
}

func TestIntakeMixedTurnLeadsWithTheAnswerAndAsksOnlyOnce(t *testing.T) {
	p := rehearsal(t)
	p.RuntimeConversation.Presented = true
	const interest = "Me interesa la charla del sábado. ¿Es gratis?"
	invite := decide(t, &p, interest, "invite", person("n1", "sábado", dateField("sábado", 2)))
	if !strings.HasPrefix(invite.Question, "register/") {
		t.Fatal(invite)
	}
	const in = "Sí, pero solamente si es gratuita"
	const answer = "La charla es gratuita. 😊"
	r := simulatedReply(t, p, "accept", answer, person("n1", in))
	out := ResolveTurn(p, r, in)
	if len(out.People) != 1 || out.People[0].Fields["participation_date"] != "2027-01-09" ||
		!strings.HasPrefix(out.Reply.Text, answer+"\nPara que el equipo") || strings.Count(out.Reply.Text, "😊") != 1 ||
		strings.Count(out.Reply.Text, "?") != 1 || !strings.Contains(out.Reply.Text, "correo electrónico") {
		t.Fatal(out)
	}
	// A short standalone acceptance still gets a warm opening, unless the
	// model selected the neutral voice. This cannot affect the data gathered.
	r.Text = ""
	withoutIntro := strings.TrimPrefix(out.Reply.Text, answer+"\n")
	if got := ResolveTurn(p, r, in); got.Reply.Text != "Con mucho gusto 😊 "+withoutIntro || !reflect.DeepEqual(got.Changes, out.Changes) {
		t.Fatal(got)
	}
	r.Observation.Neutral = true
	if got := ResolveTurn(p, r, in); got.Reply.Text != withoutIntro || !reflect.DeepEqual(got.Changes, out.Changes) {
		t.Fatal(got)
	}
}

func TestPresentationKeepsMeaningfulSmileAndCaption(t *testing.T) {
	p := rehearsal(t)
	p.RuntimeConversation.Presented = false
	for _, body := range []string{"Te esperamos en el taller 😊", "¡Qué gusto recibirte! 😊\n\nTe esperamos en el taller 😊"} {
		out := Present(p, domain.AIBotReply{Text: body}, false)
		if !strings.HasSuffix(out.Text, "Te esperamos en el taller 😊") || strings.Count(out.Text, "😊") != 2 {
			t.Fatal(out.Text)
		}
	}
	for _, limit := range []int{domain.AIAgentCaptionLimit, domain.AIBotMaxReply} {
		body := strings.Repeat("a", limit-chars(p.Introduction(true))-2)
		r := domain.AIBotReply{Text: body}
		if limit == domain.AIAgentCaptionLimit {
			r.ImageID = "asset"
		}
		got := Present(p, r, false)
		if got.ImageID != r.ImageID || !strings.HasSuffix(got.Text, body) || chars(got.Text) != limit {
			t.Fatal("lost original caption")
		}
	}
}

func TestIntakeVoiceIsLocalAndIndependentOfEffects(t *testing.T) {
	p := rehearsal(t)
	p.RuntimeConversation.Presented = true
	const input = "Elena Prado, sábado"
	r := simulatedReply(t, p, "start", "respuesta *libre*", person("n1", input, field("full_name", "Elena Prado"), dateField("sábado", 2)))
	result := ResolveTurn(p, r, input)
	if !strings.Contains(result.Reply.Text, "tu *correo electrónico*") || !strings.HasPrefix(result.Reply.Text, "respuesta *libre*") {
		t.Fatal(result)
	}
	r.Observation.Neutral = true
	r.Observation.Formal = true
	r.Observation.Plain = true
	r.Text = ""
	next := ResolveTurn(p, r, input)
	if strings.ContainsAny(next.Reply.Text, "*😊") || !strings.Contains(next.Reply.Text, "su correo electrónico") || !reflect.DeepEqual(next.Changes, result.Changes) {
		t.Fatal(next)
	}
}

func TestVoicePreservesConfiguredConsentEvenWithGreeting(t *testing.T) {
	p := rehearsal(t)
	p.HandoffPrompt = "¡Hola! 😊 El equipo tardará unos minutos. ¿Le paso con una persona?"
	p.HandoffNotice = "¡Hola! El equipo continuará por aquí."
	for _, explanation := range []string{"", "Necesitamos una revisión."} {
		offer := ResolveTurn(p, domain.AIBotReply{Text: explanation, AwaitingConfirmation: true}, "¿Alguien puede revisarlo?").Reply
		got := Present(p, offer, false)
		if !got.AwaitingConfirmation || got.Handoff || !strings.HasSuffix(got.Text, p.HandoffPrompt) || !strings.HasPrefix(got.Text, p.Introduction(true)) {
			t.Fatal(got)
		}
	}
	p.RuntimeOfferPending = true
	notice := ResolveTurn(p, domain.AIBotReply{Consent: "accept", Evidence: "sí"}, "sí").Reply
	if got := Present(p, notice, false); got != p.HandoffReply("accepted") || got.Text != p.HandoffNotice {
		t.Fatal(got)
	}
}

func TestVoiceCaptionAtLimitPreservesQuestionAndDate(t *testing.T) {
	p := rehearsal(t)
	p.RuntimeImageIDs = []string{"asset"}
	for _, presented := range []bool{false, true} {
		p.RuntimeConversation.Presented = presented
		intro := ""
		if !presented {
			intro = p.Introduction(true) + "\n\n"
		}
		const suffix = " *Sábado 9 de enero* a las 18:30. ¿Qué fecha prefiere?"
		body := strings.Repeat("ó", domain.AIAgentCaptionLimit-len([]rune(intro))-len([]rune(suffix))+2) + suffix
		answer := domain.AIBotReply{Text: body, MediaIndex: 1}
		got := Present(p, ResolveTurn(p, answer, "¿Cuándo?").Reply, false)
		if got.Text != intro+strings.ReplaceAll(body, "*", "") || chars(got.Text) != domain.AIAgentCaptionLimit || got.ImageID != "asset" {
			t.Fatal("expected the full caption and image")
		}
		answer.Text += " Más información."
		if long := Present(p, ResolveTurn(p, answer, "¿Cuándo?").Reply, false); long.ImageID != "" || !strings.HasSuffix(long.Text, answer.Text) {
			t.Fatal("changed an already oversized caption")
		}
	}
	for _, text := range []string{"*sin cerrar", "https://a.example/*lun*/", "*lunes* y *martes*"} {
		if got := fitCaptionEmphasis(text, chars(text)-6); got != text {
			t.Fatalf("unsafe fallback %q", got)
		}
	}
}

func TestVoiceFormalOptionalAndIndependentProfiles(t *testing.T) {
	p := rehearsal(t)
	p.RuntimeConversation.Presented = true
	p.RuntimeConversation.Phone = "absent"
	const input = "Elena Prado"
	reply := simulatedReply(t, p, "start", "", person("n1", input, field("full_name", input)))
	reply.Observation.Formal = true
	reply.Observation.Neutral = true
	out := ResolveTurn(p, reply, input)
	for _, fragment := range []string{"su solicitud", "¿me comparte su *correo electrónico*", "Si desea, también puede compartir", "su edad", "su celular", "Puede elegir varias fechas."} {
		if !strings.Contains(out.Reply.Text, fragment) {
			t.Errorf("missing %s in %s", fragment, out.Reply.Text)
		}
	}
	if strings.ContainsAny(out.Reply.Text, "😊") {
		t.Fatal(out)
	}
	p.Voice = ""
	regular := simulatedReply(t, p, "start", "", person("n1", input, field("full_name", input)))
	ordinary := ResolveTurn(p, regular, input)
	if strings.ContainsAny(ordinary.Reply.Text, "*😊") || !reflect.DeepEqual(out.Changes, ordinary.Changes) || !reflect.DeepEqual(out.People, ordinary.People) || ordinary.Question != out.Question {
		t.Fatal("style changed a permission, question or participant")
	}
}
