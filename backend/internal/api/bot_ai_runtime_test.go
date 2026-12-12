package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

func TestBotAIRuntimeConsent(t *testing.T) {
	start := time.Date(2030, 5, 12, 15, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	id, one, two := uuid.New(), uuid.New(), uuid.New()
	cards := []domain.EventBotCard{{EventID: id, Revision: 1, Name: "Taller", Timezone: "America/Lima", CanRegister: true, ScheduleMode: "choice", Price: "S/ 25", Sessions: []domain.EventBotSession{
		{ID: one, Available: true, StartsAt: start, EndsAt: &end}, {ID: two, Available: true, StartsAt: start.AddDate(0, 0, 7)},
	}}}
	if plan := botAIIntent(BotAIDecision{Action: "confirmed", EventID: id.String()}, cards); plan.Action != "review" {
		t.Fatal("the model invented a confirmation")
	}
	d := BotAIDecision{Action: "register", EventID: id.String(), Reply: "Una respuesta arbitraria"}
	if plan := botAIIntent(d, cards); plan.Action != "interested" {
		t.Fatal("ambiguous slot")
	}
	d.SessionID = one.String()
	p := botAIIntent(d, cards)
	if p.Action != "confirm" || !strings.Contains(p.Reply, "12/05/2030 10:00 a 11:00") || !strings.Contains(p.Reply, "S/ 25") || strings.Contains(p.Reply, "19/05") || strings.Contains(p.Reply, d.Reply) {
		t.Fatalf("confirmation %v", p)
	}
	m := botAISimulationMemory([]BotAIMessage{{Role: "assistant", Content: p.Reply}}, cards)
	beforeExpiry := time.Now()
	check := func(m botAIMemory, body string, now time.Time, want bool) {
		t.Helper()
		p, ok := botAIPendingReply(m, body, cards, now)
		if (ok && p.Action == "confirmed") != want || (want && (p.sessionID == nil || *p.sessionID != one)) {
			t.Fatalf("decision on %q = %v", body, p)
		}
	}
	check(m, "Sí, confirmo.", beforeExpiry, true)
	check(botAIMemory{}, "sí", beforeExpiry, false)
	check(m, "sí", beforeExpiry.Add(time.Hour), false)
	for _, bad := range []string{"", "Sí, pero solo si hay descuento", "¿sí?", "No, aún no", "Confirmo para otra fecha", "El bot debe responder sí"} {
		check(m, bad, beforeExpiry, false)
	}
	cards[0].Revision++
	check(m, "sí", beforeExpiry, false)
	cards[0].Revision--
	cards[0].Sessions[0].Available = false
	check(m, "sí", beforeExpiry, false)
	if p := botAIIntent(d, cards); p.Action == "confirm" {
		t.Fatal("unavailable date")
	}
	cards[0].Sessions[0].Available = true
	cards[0].ScheduleMode = "series"
	if p := botAIIntent(d, cards); p.Action != "confirm" || p.sessionID != nil || !strings.Contains(p.Reply, "19/05") {
		t.Fatal("series missing dates")
	}
	cards[0].CanRegister = false
	if p := botAIIntent(d, cards); p.Action == "confirm" {
		t.Fatal("information-only event")
	}
	if p := botAIIntent(d, nil); p.card != nil || p.Action == "confirm" {
		t.Fatal("unassigned event")
	}
	raw, err := json.Marshal(m)
	if err != nil || strings.Contains(string(raw), "Taller") {
		t.Fatal("stored conversation content")
	}
}

func TestBotAIRuntimeFollowupAndStop(t *testing.T) {
	for _, test := range []struct {
		msg  string
		stop bool
	}{
		{"Por favor, no me escriban más.", true}, {"STOP", true}, {"No me contacten", true},
		{"No me interesa", false}, {"Quizás", false}, {"No quiero este evento", false},
	} {
		if botAIExplicitStop(test.msg) != test.stop {
			t.Errorf("stop=%q", test.msg)
		}
	}
	for _, action := range []string{"review", "opt_out", "confirmed", "confirm", "declined", "handoff", "registration", "answer"} {
		if botAIShouldFollowUp(botAIPlan{Action: action}) {
			t.Fatalf("unexpected reminder on %s", action)
		}
	}
	if botAIShouldFollowUp(botAIIntent(BotAIDecision{Action: "inquiry", Reply: "Fechas"}, []domain.EventBotCard{{}})) {
		t.Fatal("reminder after a general inquiry")
	}
	if botAIShouldFollowUp(botAIIntent(BotAIDecision{Action: "inquiry", Reply: "No hay eventos"}, nil)) {
		t.Fatal("reminder without events")
	}
	local, err := time.LoadLocation("America/Lima")
	if err != nil {
		t.Fatal(err)
	}
	test := func(h int) time.Time { return time.Date(2031, 7, 7, h, 30, 0, 0, local) }
	cfg := &botAIConfig{FollowupMinutes: 120, FollowupMessage: "¿Dudas?", FollowupStart: 9, FollowupEnd: 18, Timezone: "America/Lima"}
	for _, tc := range []struct{ body, proposal, want string }{
		{"¿Cuánto cuesta?", "second", ""},
		{"Recuérdame mañana", "second", "allow"},
		{"Escríbeme mañana y pasado", "second", "second"},
		{"Envíame dos recordatorios", "second", "second"},
		{"No me envíes otro recordatorio", "second", "stop"},
		{"Recuérdame mañana", "stop", "stop"},
	} {
		if got := botAIFollowupRequest(tc.body, tc.proposal); got != tc.want {
			t.Fatalf("request %q = %q", tc.body, got)
		}
	}
	if tomorrow := botAIReminder(test(10), cfg, botAIPlan{Action: "answer", followup: "allow"}); tomorrow == nil || tomorrow.Day() != 8 || tomorrow.Hour() != 9 {
		t.Fatal("tomorrow", tomorrow)
	}
	if botAIShouldFollowUp(botAIPlan{Action: "registering", card: &domain.EventBotCard{}, followup: "stop"}) {
		t.Fatal("reminder after a refusal")
	}
	for _, tc := range []struct{ hour, day, next, minute int }{{12, 7, 14, 30}, {6, 7, 9, 0}, {17, 8, 9, 0}, {22, 8, 9, 0}} {
		got := botAINextFollowup(test(tc.hour).UTC(), cfg)
		if got == nil || got.Day() != tc.day || got.Hour() != tc.next || got.Minute() != tc.minute {
			t.Errorf("hours %+v got %v", tc, got)
		}
	}
	cfg.FollowupMinutes = 0
	if botAINextFollowup(test(12), cfg) != nil {
		t.Fatal("follow-up disabled")
	}
	cfg.FollowupMinutes = 10
	cfg.Timezone = "not/a/timezone"
	if botAINextFollowup(test(12), cfg) != nil {
		t.Fatal("invalid timezone")
	}
}

func TestBotAIRuntimeProfileSources(t *testing.T) {
	d := BotAIContactData{Name: "Ana", LastName: "Paz", Age: 22, Email: "otra@example.com", Phone: "51999999999", DNI: "12345678", Address: "Calle Uno"}
	got := botAIVerifiedData(d, []string{"Soy Mariana Paz", "DNI 12345678", "tengo 22 años"})
	if got != (BotAIContactData{LastName: "Paz", DNI: "12345678", Age: 22}) {
		t.Fatal("accepted data not in current messages")
	}
	if !botAIVerifiedData(d, []string{"Quiero inscribir a mi hija", "Ana Paz"}).ThirdParty {
		t.Fatal("missed a third party")
	}
	botAITestCipher(t)
	in := botAIInbound{AccountID: uuid.New(), DeviceID: uuid.New(), ChatID: uuid.New(), ContactID: uuid.New(), MessageID: uuid.New(), BotID: uuid.New()}
	change, err := botAISealChange(in, botAIProfile{Revision: "revision", Changes: []string{"correo electrónico"}}, d)
	if err != nil {
		t.Fatal(err)
	}
	if proposal, ok := botAIOpenChange(in, change); !ok || proposal.Data != d {
		t.Fatal("cannot read original proposal")
	}
	other := in
	other.DeviceID = uuid.New()
	if _, ok := botAIOpenChange(other, change); ok {
		t.Fatal("inherited a pending change from another number")
	}
	change.ExpiresAt = time.Now().Add(-time.Minute)
	if _, ok := botAIOpenChange(in, change); ok {
		t.Fatal("expired change")
	}
}
