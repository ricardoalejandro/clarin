package domain

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestAIBotLimitsAndEscalation(t *testing.T) {
	for _, question := range []string{"¿Un asesor, por favor?", "asesora", "Quiero hablar con una persona", "No me escriban", "No quiero más mensajes", "Quiero hablar con alguien", "Quiero una persona", "STOP", "operadora", "Un agente", "sk-" + strings.Repeat("a", 20), strings.Repeat("ñ", AIBotMaxMessage+1)} {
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
	for _, invalid := range []func(*AIBotActivation){
		func(a *AIBotActivation) { a.Confirmed = false }, func(a *AIBotActivation) { a.PilotPhones = nil },
		func(a *AIBotActivation) { a.Provider = "other" }, func(a *AIBotActivation) { a.Audience = "all" },
		func(a *AIBotActivation) { a.PilotPhones = []string{a.Phone} },
		func(a *AIBotActivation) { a.PilotPhones = []string{"51900000001", "51900000001"} },
		func(a *AIBotActivation) { a.PilotPhones = []string{"51900000001@lid"} }, func(a *AIBotActivation) { a.DailyLimit = 0 },
		func(a *AIBotActivation) { a.DailyLimit = 501 }, func(a *AIBotActivation) { a.Audience = "" }} {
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

func TestAIBotLoopAndOptOut(t *testing.T) {
	history := []AIBotTurn{{Question: "Horario", Answer: "De 9 a 17."}, {Question: "horario", Answer: "De 9 a 17."}}
	if !AIBotLoop(" DE 9 a   17. ", history) || !AIBotLoop("Horario", history) || AIBotLoop("¿El martes?", history) || AIBotLoop("Horario", nil) {
		t.Fatal("echo or repetitive relay guard")
	}
	if !AIBotOptOut("¡No me escriban!") || AIBotOptOut("Quisiera hablar con una asesora") || !AIBotHandoffNeeded("Una asesora") {
		t.Fatal("opt-out must remain distinct from ordinary handoff")
	}
}

func TestAIBotSpanishOptOut(t *testing.T) {
	for _, question := range []string{
		"¿Tienen habitaciones en temporada baja?", "¿Cuándo baja el precio?",
		"Tarifas en baja temporada", "¿Ese producto baja de precio?",
	} {
		if AIBotHandoffNeeded(question) || AIBotOptOut(question) {
			t.Errorf("ordinary question blocked: %q", question)
		}
	}
	for _, request := range []string{
		"BAJA", "Dar de baja", "¡No me escribas!", "No me escriba", "No me escriban",
		"no me contacten", "No me contactes", "No me  envíes más mensajes",
		"En temporada baja, no me escribas", "BAJA. En temporada baja", "Baja el precio. STOP",
		"Es temporada baja, quiero darme de baja", "NO ME\nESCRIBAS", "BAJA\nEl precio es muy alto",
	} {
		if !AIBotOptOut(request) || !AIBotHandoffNeeded(request) {
			t.Errorf("opt-out missed: %q", request)
		}
	}
}
