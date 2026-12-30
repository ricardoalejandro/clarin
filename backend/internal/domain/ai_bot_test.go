package domain

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestAIBotInstructionJSONAndIsolation(t *testing.T) {
	const row = `{"id":"aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee","text":"Saluda."`
	for _, invalid := range []string{
		`null`, `{}`, `[` + row + `,"disabled":null}]`, `[` + row + `,"disabled":"false"}]`,
		`[` + row + `,"enabled":true}]`, `[` + row + `,"disabled":0}]`,
	} {
		var p AIBotProfile
		if json.Unmarshal([]byte(`{"tone":"friendly","instructions":`+invalid+`}`), &p) == nil {
			t.Fatal("malformed list or activation state accepted")
		}
	}
	for _, tc := range []struct {
		fragment string
		empty    bool
	}{
		{"", false},
		{`,"instructions":[]`, true},
	} {
		var p AIBotProfile
		if err := json.Unmarshal([]byte(`{"tone":"friendly"`+tc.fragment+`}`), &p); err != nil || p.ValidateDraft() != nil {
			t.Fatal("expected a valid empty draft")
		}
		body, err := json.Marshal(p)
		if err != nil || (p.Instructions != nil) != tc.empty || strings.Contains(string(body), `"instructions":[]`) != tc.empty ||
			strings.Contains(string(body), `"instructions":null`) {
			t.Fatal("lost distinction between a legacy profile and an explicit clear")
		}
	}
	p := AIBotProfile{Tone: "friendly", Instructions: []AIBotInstruction{
		{ID: uuid.NewString(), Text: "  Saluda\ncon calidez.  "},
		{ID: uuid.NewString(), Text: "Usa viñetas.", Disabled: true},
	}}
	copy := p
	if copy.ValidateDraft() != nil || copy.Instructions[0].Text != "Saluda\ncon calidez." || p.Instructions[0].Text != "  Saluda\ncon calidez.  " {
		t.Fatal("validation did not trim a private copy")
	}
	data, err := json.Marshal(copy)
	var roundTrip AIBotProfile
	if err != nil || strings.Contains(string(data), `"disabled":false`) || json.Unmarshal(data, &roundTrip) != nil || !copy.Equal(roundTrip) {
		t.Fatal("lost instructions, order or disabled state")
	}
	for _, change := range []func([]AIBotInstruction){
		func(rows []AIBotInstruction) { rows[0].ID = uuid.NewString() },
		func(rows []AIBotInstruction) { rows[0].Text = "Saluda." },
		func(rows []AIBotInstruction) { rows[0].Disabled = true },
		func(rows []AIBotInstruction) { rows[0], rows[1] = rows[1], rows[0] },
	} {
		updated := copy.Clone()
		change(updated.Instructions)
		if updated.Equal(copy) || !copy.Equal(roundTrip) {
			t.Fatal("instruction edits must remain isolated and invalidate equality")
		}
	}
}

func TestAIBotInstructionValidation(t *testing.T) {
	const id = "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	first := AIBotInstruction{ID: id, Text: "Saluda con calidez."}
	for name, row := range map[string]AIBotInstruction{
		"missing":       {Text: "Otra"},
		"nil":           {ID: uuid.Nil.String(), Text: "Otra"},
		"uppercase":     {ID: strings.ToUpper(id), Text: "Otra"},
		"short":         {ID: strings.ReplaceAll(id, "-", ""), Text: "Otra"},
		"same id":       {ID: id, Text: "Otra"},
		"same text":     {ID: uuid.NewString(), Text: "  SALUDA\tcon\n calidez. ", Disabled: true},
		"blank":         {ID: uuid.NewString(), Text: "\t\n  "},
		"secret":        {ID: uuid.NewString(), Text: "sk-" + strings.Repeat("x", 30), Disabled: true},
		"control":       {ID: uuid.NewString(), Text: "a\x00b"},
		"invalid UTF-8": {ID: uuid.NewString(), Text: "\xff"},
		"too long":      {ID: uuid.NewString(), Text: strings.Repeat("🟢", 1001)},
	} {
		t.Run(name, func(t *testing.T) {
			p := AIBotProfile{Tone: "friendly", Instructions: []AIBotInstruction{first, row}}
			if p.ValidateDraft() == nil {
				t.Fatal("invalid instruction accepted")
			}
		})
	}
	for _, size := range []int{1, 1000} {
		p := AIBotProfile{Tone: "friendly"}
		count := min(AIBotMaxInstructions, AIBotMaxInstructionSum/size)
		for i := range count {
			p.Instructions = append(p.Instructions, AIBotInstruction{
				ID: uuid.NewString(), Text: string(rune('a'+i)) + strings.Repeat("🟢", size-1), Disabled: i%2 == 0,
			})
		}
		if p.ValidateDraft() != nil {
			t.Fatal("valid Unicode or row limit rejected")
		}
		p.Instructions = append(p.Instructions, first)
		if p.ValidateDraft() == nil {
			t.Fatal("row or total character limit bypassed")
		}
	}
}

func TestAIBotLimitsAndEscalation(t *testing.T) {
	for _, question := range []string{"No me escriban", "No quiero más mensajes", "STOP", "sk-" + strings.Repeat("a", 20), strings.Repeat("ñ", AIBotMaxMessage+1)} {
		if !AIBotHandoffNeeded(question) {
			t.Fatal("expected handoff")
		}
	}
	if AIBotHandoffNeeded("Necesito asesoría sobre horarios") {
		t.Fatal("partial word triggered")
	}
	profile := AIBotProfile{Name: " Atenta ", Tone: "friendly"}
	if profile.Validate(false) != nil || profile.Name != "Atenta" || profile.Validate(true) == nil {
		t.Fatal("incomplete profile was not treated as draft")
	}
	for _, malformed := range []string{"EAA" + strings.Repeat("x", 35), "api_key=" + strings.Repeat("q", 20), "a\x1bb"} {
		if SafeAIBotText(malformed, 500) {
			t.Fatal("sensitive value should not enter instructions or replies")
		}
	}
	profile.Knowledge = "sk-" + strings.Repeat("b", 32)
	if profile.Validate(false) == nil || ValidAIBotKey(profile.Knowledge+"\nvalue") {
		t.Fatal("unsafe key allowed")
	}
}

func TestAIBotScopeIsExplicit(t *testing.T) {
	activation := AIBotActivation{DeviceID: uuid.New(), Provider: DeviceProviderWhatsAppCloudAPI, Phone: "51900000000", Audience: "pilot", PilotPhones: []string{"51900000001"}, DailyLimit: 50, Confirmed: true}
	if !activation.Valid() {
		t.Fatal("pilot rejected")
	}
	for _, n := range []int{1, 501, 5000, AIBotMaxDaily} {
		activation.DailyLimit = n
		if !activation.Valid() {
			t.Fatalf("pilot rejected allowance %d", n)
		}
	}
	for _, invalid := range []func(*AIBotActivation){
		func(a *AIBotActivation) { a.Confirmed = false }, func(a *AIBotActivation) { a.PilotPhones = nil },
		func(a *AIBotActivation) { a.Provider = "other" }, func(a *AIBotActivation) { a.Audience = "all" },
		func(a *AIBotActivation) { a.PilotPhones = []string{a.Phone} },
		func(a *AIBotActivation) { a.PilotPhones = []string{"51900000001", "51900000001"} },
		func(a *AIBotActivation) { a.PilotPhones = []string{"51900000001@lid"} }, func(a *AIBotActivation) { a.DailyLimit = 0 },
		func(a *AIBotActivation) { a.DailyLimit = AIBotMaxDaily + 1 }, func(a *AIBotActivation) { a.Audience = "" }} {
		copy := activation
		invalid(&copy)
		if copy.Valid() {
			t.Fatal("invalid publication accepted")
		}
	}
	activation.Audience = "all"
	activation.PilotPhones = nil
	if !activation.Valid() {
		t.Fatal("confirmed private audience rejected")
	}
}

func TestAIBotLimitBounds(t *testing.T) {
	l := DefaultAIBotLimits()
	agent := AIPublicationLimit{BotID: uuid.New(), PublicationID: uuid.New(), Previous: 500, Daily: 5000}
	if !l.Valid(nil) || l.Valid(&agent) {
		t.Fatal("agent exceeded default total")
	}
	l.AccountDaily = 5000
	if !l.Valid(&agent) {
		t.Fatal("5000 should be allowed")
	}
	for i, change := range []func(*AIBotLimits, *AIPublicationLimit){
		func(l *AIBotLimits, _ *AIPublicationLimit) { l.Revision = -1 },
		func(l *AIBotLimits, _ *AIPublicationLimit) { l.AccountDaily = AIBotMaxDaily + 1 },
		func(l *AIBotLimits, _ *AIPublicationLimit) { l.PrivateDaily = 5001 },
		func(l *AIBotLimits, _ *AIPublicationLimit) { l.PrivateDaily = 0 },
		func(l *AIBotLimits, _ *AIPublicationLimit) { l.AccountMinute = AIBotMaxRate + 1 },
		func(l *AIBotLimits, _ *AIPublicationLimit) { l.PrivateMinute = 0 },
		func(l *AIBotLimits, _ *AIPublicationLimit) { l.PrivateMinute = l.AccountMinute + 1 },
		func(l *AIBotLimits, _ *AIPublicationLimit) { l.ChatTenMinutes = 0 },
		func(l *AIBotLimits, _ *AIPublicationLimit) { l.ChatTenMinutes = AIBotMaxRate + 1 },
		func(_ *AIBotLimits, a *AIPublicationLimit) { a.Daily = 0 },
		func(_ *AIBotLimits, a *AIPublicationLimit) { a.Previous = 0 },
		func(_ *AIBotLimits, a *AIPublicationLimit) { a.BotID = uuid.Nil },
		func(_ *AIBotLimits, a *AIPublicationLimit) { a.PublicationID = uuid.Nil },
	} {
		x, y := l, agent
		change(&x, &y)
		if x.Valid(&y) {
			t.Errorf("invalid limit accepted at %d", i)
		}
	}
}

func TestAIBotLoopAndOptOut(t *testing.T) {
	history := []AIBotTurn{{Question: "Horario", Answer: "De 9 a 17."}, {Question: "horario", Answer: "De 9 a 17."}}
	if !AIBotReflected(" DE 9 a   17. ", history) || AIBotReflected("Horario", history) || AIBotReflected("", nil) {
		t.Fatal("a repeated question is not an echo")
	}
	if !AIBotLoop(" DE 9 a   17. ", history) || !AIBotLoop("Horario", history) || AIBotLoop("¿El martes?", history) || AIBotLoop("Horario", nil) {
		t.Fatal("echo or repetitive relay guard")
	}
	if !AIBotOptOut("¡No me escriban!") || AIBotOptOut("Quisiera hablar con una asesora") || AIBotHandoffNeeded("Una asesora, por favor") {
		t.Fatal("opt-out must remain distinct from ordinary handoff")
	}
}

func TestAIBotSpanishOptOut(t *testing.T) {
	for _, question := range []string{
		"¿Tienen habitaciones en temporada baja?", "¿Cuándo baja el precio?",
		"¿La charla es en la planta baja?", "¿Se puede entrar por la parte baja de la calle?", "¿Hay descuentos si la asistencia baja en junio?", "Tarifas en baja temporada", "¿Ese producto baja de precio?",
	} {
		if AIBotHandoffNeeded(question) || AIBotOptOut(question) {
			t.Errorf("ordinary question blocked: %q", question)
		}
	}
	for _, request := range []string{
		"BAJA", "Baja, por favor", "Deseo la baja", "Quiero darme de baja", "Dénme de baja", "No deseo recibir más mensajes", "Cancelar mi suscripción", "Por favor, baja", "Dar de baja", "Por favor darme de baja", "Ya no deseo recibir mensajes. Baja", "¡No me escribas!", "No me escriba", "No me escriban",
		"no me contacten", "No me contactes", "No me  envíes más mensajes",
		"En temporada baja, no me escribas", "BAJA. En temporada baja", "Baja el precio. STOP",
		"Es temporada baja, quiero darme de baja", "NO ME\nESCRIBAS", "BAJA\nEl precio es muy alto",
	} {
		if !AIBotOptOut(request) || !AIBotHandoffNeeded(request) {
			t.Errorf("opt-out missed: %q", request)
		}
	}
}
