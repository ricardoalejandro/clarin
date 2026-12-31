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
	revised := firstReceipt(p.RequestPolicy, receipt.People[0], p.RuntimeConversation, true)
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
	wire, _ := json.Marshal(requestProjection(p.RequestPolicy, p.RuntimeConversation))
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
	// No explicit menu was printed with four sessions.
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
			out := statusFor(policy, c, 0)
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
	delete(r.Fields, "full_name")
	r.Fields["participation_date"] = "2027-01-09"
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
			info, _ := json.Marshal(requestProjection(changed.RequestPolicy, *ctx))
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
