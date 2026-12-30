package domain

import (
	"strings"
	"testing"
)

func TestAIBotHumanRequestUsesConfiguredHandoff(t *testing.T) {
	confirm := AIBotProfile{Tone: "friendly", HandoffMode: "confirm", HandoffNotice: "  Responde el equipo.  ", HandoffPrompt: " ¿Hablo con el equipo? "}
	if err := confirm.ValidateDraft(); err != nil {
		t.Fatal(err)
	}
	for _, request := range []string{"Quiero hablar con un asesor", "Quiero hablar con el equipo", "Quiero hablar con un asesor humano", "Me comunicas con una persona de verdad", "asesora", "Me puede atender una persona?", "Quiero hablar\ncon una persona", "¿Puedo comunicarme con alguien?", "pásame con un humano", "Hola, quisiera una asesora, por favor."} {
		answer, ok := confirm.LocalHandoff(request, false)
		if !ok || answer.Handoff || answer.Text != "¿Hablo con el equipo?" || !answer.AwaitingConfirmation || answer.HandoffReason != "requested" {
			t.Errorf("missing confirmation for %q", request)
		}
	}
	for _, question := range []string{"no quiero un asesor", "Quiero un equipo para estudiar", "Si quiero hablar con una persona, ¿qué hago?", "¿Eres un agente virtual?", "¿Eres humano?", "¿Hay algún asesor a esta hora?", "Mi asesora es Ana", "Información sobre desarrollo humano", "¿Pueden recomendarme un representante?", "Necesito asesoría", "No me pasen con alguien", "¿Cuál es el horario del agente?", "Prefiero hablar contigo", "¿Hablas como un agente?", "sí", "no", "ok", "gracias", "No me gusta hablar con una persona"} {
		if answer, ok := confirm.LocalHandoff(question, false); ok {
			t.Errorf("false positive %q: %+v", question, answer)
		}
	}
	for _, question := range []string{"sí", "Sí, por favor", "Sí, quiero hablar con una persona", "Sí, porfavor", "si deseo", "Claro", "De acuerdo", "¡Sí, gracias!", "adelante", "ok"} {
		r, ok := confirm.LocalHandoff(question, true)
		if !ok || !r.Handoff || r.AwaitingConfirmation || r.Text != "Responde el equipo." || r.HandoffReason != "accepted" {
			t.Errorf("acceptance failed for %q", question)
		}
	}
	for _, question := range []string{"No", "No, gracias", "cancelar", "mejor no", "Ahora no", "Ya no, gracias", "No quiero un asesor"} {
		r, ok := confirm.LocalHandoff(question, true)
		if !ok || r.Handoff || r.AwaitingConfirmation || r.Text == "" || r.HandoffReason != "declined" {
			t.Errorf("decline failed for %q", question)
		}
	}
	for _, question := range []string{"sí pero no estoy seguro", "Si quiero hablar con una persona, ¿qué hago?", "Quiero horarios", "¿En qué horario atienden?"} {
		if _, ok := confirm.LocalHandoff(question, true); ok {
			t.Errorf("ambiguous transfer for %q", question)
		}
	}
	for _, question := range []string{"Quiero un asesor. STOP", "BAJA", "no me escriban", "sk-" + strings.Repeat("a", 25)} {
		r, ok := confirm.LocalHandoff(question, true)
		if !ok || !r.Handoff || r.Text != "" || r.AwaitingConfirmation {
			t.Errorf("unsafe question resulted in text")
		}
	}
	direct := AIBotProfile{Tone: "friendly", HandoffMode: "direct"}
	if r, ok := direct.LocalHandoff("Una asesora, por favor", false); !ok || r.Text != AIHandoffNotice || !r.Handoff {
		t.Fatal("missing direct transfer")
	}
	if r, ok := (AIBotProfile{}).LocalHandoff("Un agente", false); !ok || r.Text != "" || !r.Handoff {
		t.Fatal("legacy publication changed")
	}
	if r := confirm.ModelHandoff(AIBotReply{Handoff: true, HandoffReason: "accepted", Text: "Modelo"}, false); r.Handoff || !r.AwaitingConfirmation || r.Text != confirm.HandoffPrompt {
		t.Fatal("model bypassed consent")
	}
	if r := confirm.ModelHandoff(AIBotReply{Handoff: true, HandoffReason: "accepted", Text: "Modelo"}, true); !r.Handoff || r.Text != confirm.HandoffNotice {
		t.Fatal("approved text was not used")
	}
	if r := confirm.ModelHandoff(AIBotReply{Handoff: true, HandoffReason: "policy", Text: "Modelo"}, true); !r.Handoff || r.Text != "" {
		t.Fatal("safety handoff sent unapproved text")
	}
}

func TestAIBotHandoffValidation(t *testing.T) {
	for _, p := range []AIBotProfile{{Tone: "friendly", HandoffMode: "no"}, {Tone: "friendly", HandoffNotice: strings.Repeat("á", 501)}, {Tone: "friendly", HandoffPrompt: "sk-" + strings.Repeat("a", 29)}} {
		if p.ValidateDraft() == nil {
			t.Fatal("invalid handoff profile")
		}
		if p.Equal(AIBotProfile{Tone: "friendly"}) {
			t.Fatal("modified notice should require publication")
		}
	}
}
