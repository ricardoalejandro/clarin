package aibot

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

func TestAgentTrainingProjection(t *testing.T) {
	p := profile()
	p.MemoryEnabled = true
	p.Avatar = "panda"
	p.RuntimePreferences = "formal"
	p.RuntimeKnowledge = "agenda actual"
	p.EventIDs = []string{uuid.NewString()}
	p.Articles = []domain.AIAgentArticle{{ID: uuid.NewString(), Title: "Cerrado", Text: "dato archivado", Until: "2020-01-01"}}
	p.Dialogues = []domain.AIAgentDialogue{{ID: uuid.NewString(), Question: "¿Hay más?", Answer: "¿Qué buscas?"}, {ID: uuid.NewString(), Question: "pausa", Answer: "sin compartir", Disabled: true}}
	raw, err := payload(p, "prueba", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"dato archivado", "sin compartir", p.EventIDs[0], p.Dialogues[0].ID, p.Avatar} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("leaked internal or expired content")
		}
	}
	for _, value := range []string{p.RuntimeKnowledge, p.RuntimePreferences, p.Dialogues[0].Question} {
		if !strings.Contains(string(raw), value) {
			t.Fatal("projection missing context")
		}
	}
	data, err := json.Marshal(p)
	if err != nil || strings.Contains(string(data), p.RuntimeKnowledge) || strings.Contains(string(data), p.RuntimePreferences) {
		t.Fatal("runtime fields persisted")
	}
	raw, err = designPayload(p, "otro ejemplo", nil)
	if err != nil || !strings.Contains(string(raw), "sin compartir") || strings.Contains(string(raw), p.RuntimeKnowledge) || strings.Contains(string(raw), p.Dialogues[1].ID) {
		t.Fatal("designer context invalid")
	}
}

func TestAgentDesignerExamples(t *testing.T) {
	base := profile()
	base.Dialogues = []domain.AIAgentDialogue{{ID: uuid.NewString(), Question: "Hola", Answer: "Saludos", Disabled: true}}
	text := `{"message":"Propuesta","changes":[{"field":"handoff_mode","value":"confirm"},{"field":"handoff_prompt","value":"¿Deseas continuar?"}],"instruction_edits":[],"instruction_additions":[],"dialogue_changes":[{"number":1,"question":"Hola","answer":"Buenas"},{"number":0,"question":"¿Hay turnos?","answer":"Dime qué día."}]}`
	d, err := parseDesign(text, base)
	if err != nil || len(d.Profile.Dialogues) != 2 || d.Profile.Dialogues[0].ID != base.Dialogues[0].ID || !d.Profile.Dialogues[0].Disabled || base.Dialogues[0].Answer != "Saludos" || d.Profile.HandoffMode != "confirm" || base.Equal(d.Profile) {
		t.Fatal("proposal lost identity or changed original")
	}
	for _, bad := range []string{strings.Replace(text, "¿Hay turnos?", " hola ", 1), strings.Replace(text, "confirm", "bad", 1), strings.Replace(text, "confirm", "direct", 1), strings.Replace(text, "handoff_prompt", "memory_enabled", 1), strings.Replace(text, "number\":1", "number\":2", 1)} {
		if _, err = parseDesign(bad, base); err == nil {
			t.Fatal("invalid proposal accepted")
		}
	}
	for _, mutate := range []func(*domain.AIBotProfile){
		func(p *domain.AIBotProfile) { p.Avatar = "html" },
		func(p *domain.AIBotProfile) { p.Dialogues[0].Question = " " },
		func(p *domain.AIBotProfile) { p.EventIDs = []string{"foo"} },
		func(p *domain.AIBotProfile) {
			p.Articles = []domain.AIAgentArticle{{ID: uuid.NewString(), Title: "A", Text: "Texto", From: "2027-02-29"}}
		},
		func(p *domain.AIBotProfile) {
			p.Articles = []domain.AIAgentArticle{{ID: uuid.NewString(), Title: "A", Text: "Texto", From: "2027-05-05", Until: "2027-05-04"}}
		},
	} {
		p := base.Clone()
		mutate(&p)
		if p.ValidateDraft() == nil {
			t.Fatal("invalid fields accepted")
		}
	}
}
