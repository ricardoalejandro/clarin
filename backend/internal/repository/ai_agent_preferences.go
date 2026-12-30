package repository

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/naperu/clarin/internal/domain"
)

// Values are closed enums. Even administrative edits cannot put a transcript,
// a prompt, a name, a phone or an arbitrary commercial claim in long memory.
type AIAgentPreferences struct {
	Language string `json:"language,omitempty"`
	Tone     string `json:"tone,omitempty"`
	Detail   string `json:"detail,omitempty"`
	Day      string `json:"day,omitempty"`
	EventID  string `json:"event_id,omitempty"`
}

func (p AIAgentPreferences) eventName(events []AIAgentEvent) string {
	for _, e := range events {
		if e.ID != "" && p.EventID == e.ID {
			return e.Name
		}
	}
	return ""
}

func (p AIAgentPreferences) valid(events []AIAgentEvent) bool {
	return slices.Contains([]string{"", "es", "en", "pt", "fr"}, p.Language) &&
		slices.Contains([]string{"", "formal", "informal"}, p.Tone) &&
		slices.Contains([]string{"", "brief", "detailed"}, p.Detail) &&
		slices.Contains([]string{"", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}, p.Day) &&
		(p.EventID == "" || p.eventName(events) != "")
}

func (p AIAgentPreferences) forModel(events []AIAgentEvent) string {
	if p == (AIAgentPreferences{}) || !p.valid(events) {
		return ""
	}
	// Never send internal identifiers to the model.
	name := p.eventName(events)
	p.EventID = ""
	raw, _ := json.Marshal(struct {
		AIAgentPreferences
		Event string `json:"event,omitempty"`
	}{p, name})
	return string(raw)
}

var prefNormalize = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ç", "c", "ê", "e", "ã", "a", "â", "a")

func preferenceWords(s string) string {
	x := strings.ToLower(strings.Join(strings.Fields(s), " "))
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(strings.TrimRight(prefNormalize.Replace(x), ".!"), " por favor"), ","))
}

// Only explicit, complete declarations count. Never infer a customer's
// language from a greeting, interest from a question or availability from a
// date. Matching is deterministic, costs no model call and ignores quotations,
// negations and arbitrary appended text.
func (p AIAgentPreferences) withDeclaration(question string, events []AIAgentEvent) AIAgentPreferences {
	if !domain.SafeAIBotText(question, domain.AIBotMaxMessage) || domain.AIBotOptOut(question) {
		return p
	}
	for _, part := range strings.Split(question, "\n") {
		s := preferenceWords(part)
		switch s {
		case "prefiero español", "prefiero el español", "prefiero hablar en español", "prefiero que me respondas en español", "respondeme en español", "hablame en español", "i prefer spanish":
			p.Language = "es"
		case "prefiero ingles", "prefiero el ingles", "prefiero hablar en ingles", "prefiero que me respondas en ingles", "respondeme en ingles", "hablame en ingles", "i prefer english", "please reply in english":
			p.Language = "en"
		case "prefiero portugues", "prefiero el portugues", "prefiero hablar en portugues", "prefiero que me respondas en portugues", "respondeme en portugues", "hablame en portugues", "prefiro portugues":
			p.Language = "pt"
		case "prefiero frances", "prefiero el frances", "prefiero hablar en frances", "prefiero que me respondas en frances", "respondeme en frances", "hablame en frances", "je prefere le francais":
			p.Language = "fr"
		case "prefiero un trato formal", "prefiero un tono formal", "tratame de usted", "hablame de usted":
			p.Tone = "formal"
		case "prefiero un trato informal", "prefiero un tono informal", "tratame de tu", "hablame de tu", "tuteame", "puedes tutearme":
			p.Tone = "informal"
		case "prefiero respuestas cortas", "prefiero respuestas breves", "prefiero respuestas concisas", "i prefer short replies":
			p.Detail = "brief"
		case "prefiero respuestas largas", "prefiero respuestas detalladas", "prefiero respuestas con detalle", "i prefer detailed replies":
			p.Detail = "detailed"
		default:
			if day, ok := strings.CutPrefix(s, "prefiero "); ok {
				day = strings.TrimPrefix(strings.TrimPrefix(day, "los "), "el ")
				if english, found := map[string]string{"lunes": "monday", "martes": "tuesday", "miercoles": "wednesday", "jueves": "thursday", "viernes": "friday", "sabado": "saturday", "sabados": "saturday", "domingo": "sunday", "domingos": "sunday"}[day]; found {
					p.Day = english
				}
			}
			if interest, ok := strings.CutPrefix(s, "me interesa "); ok {
				var match string
				for _, event := range events {
					name := preferenceWords(event.Name)
					if name != "" && (interest == name || interest == "la charla "+name || interest == "el evento "+name) {
						// Ambiguous titles must not silently select a date.
						if match != "" {
							match = ""
							break
						}
						match = event.ID
					}
				}
				if match != "" {
					p.EventID = match
				}
			}
		}
	}
	return p
}
