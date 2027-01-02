package aibot

import (
	"fmt"
	"github.com/naperu/clarin/internal/domain"
	"strings"
	"unicode/utf8"
)

// Only local codes, field names and measured sizes cross the boundary.
// Number refers to the original request snapshot. Never include row text.
type DesignIssue struct {
	Code   string `json:"code"`
	Field  string `json:"field,omitempty"`
	Number int    `json:"number,omitempty"`
	Actual int    `json:"actual,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

func (d *DesignIssue) Unwrap() error { return ErrUnsafe }
func (d *DesignIssue) Error() string {
	switch d.Code {
	case "list_full":
		return fmt.Sprintf("No caben más filas. El máximo es %d. Elige una para actualizarla.", d.Limit)
	case "field_limit", "total_limit":
		return fmt.Sprintf("La propuesta usaría %d caracteres. El máximo es %d. Tu borrador sigue intacto.", d.Actual, d.Limit)
	case "paused":
		return "La propuesta modifica una fila en pausa. Elige una fila activa."
	case "protected":
		return "La propuesta modifica un ajuste protegido. Tu borrador sigue intacto."
	case "refusal":
		return "El modelo no pudo atender esta petición. Puedes reformularla."
	case "model_mismatch":
		return "OpenAI devolvió otro modelo. No aplicamos cambios."
	case "unreadable":
		return "No pudimos interpretar la respuesta. Tu borrador sigue intacto."
	case "credential":
		return "Descartamos la respuesta por seguridad para proteger una credencial."
	case "row":
		return "La propuesta apunta a una fila inexistente o repetida. Revisa la selección."
	case "policy":
		return "Revisa los datos de la solicitud y las instrucciones vinculadas."
	case "duplicate":
		return "La propuesta repite contenido de otra fila. Elige qué fila quieres actualizar."
	}
	return "No pudimos validar la propuesta. Tu borrador sigue intacto."
}
func issue(code string) *DesignIssue { return &DesignIssue{Code: code} }
func rowIssue(code, field string, n int) *DesignIssue {
	return &DesignIssue{Code: code, Field: field, Number: n}
}
func chars(s string) int { return utf8.RuneCountInString(strings.TrimSpace(s)) }

type capacity struct {
	Rows    int   `json:"rows_available"`
	Text    int   `json:"characters_available"`
	PerRow  []int `json:"row_remaining"`
	Answers []int `json:"answer_remaining,omitempty"`
}

func designCapacity(p domain.AIBotProfile) map[string]any {
	rules := capacity{Rows: domain.AIBotMaxInstructions - len(p.Instructions), Text: domain.AIBotMaxInstructionSum}
	examples := capacity{Rows: 20 - len(p.Dialogues), Text: 8000}
	entries := capacity{Rows: 20 - len(p.KnowledgeEntries), Text: 8000}
	for _, r := range p.Instructions {
		n := chars(r.Text)
		rules.Text -= n
		rules.PerRow = append(rules.PerRow, domain.AIBotMaxInstructionText-n)
	}
	for _, r := range p.Dialogues {
		q, a := chars(r.Question), chars(r.Answer)
		examples.Text -= q + a
		examples.PerRow = append(examples.PerRow, 600-q)
		examples.Answers = append(examples.Answers, 1200-a)
	}
	for _, r := range p.KnowledgeEntries {
		n := chars(r.Text)
		entries.Text -= n
		entries.PerRow = append(entries.PerRow, 8000-n)
	}
	if p.Knowledge != "" {
		entries.Rows = 0
		entries.Text -= chars(p.Knowledge)
	}
	return map[string]any{"instructions": rules, "dialogues": examples, "knowledge_entries": entries, "personality": 1000 - chars(p.Personality), "topics": 1500 - chars(p.Topics), "boundaries": 1500 - chars(p.Boundaries)}
}

// Check the final candidate, not each edit against the former total. Two
// related edits can free and use the same capacity in either order.
func proposalIssue(base, p domain.AIBotProfile) *DesignIssue {
	for _, list := range []struct {
		field        string
		count, limit int
	}{{"instructions", len(p.Instructions), domain.AIBotMaxInstructions}, {"dialogues", len(p.Dialogues), 20}, {"knowledge_entries", len(p.KnowledgeEntries), 20}} {
		if list.count > list.limit {
			return &DesignIssue{"list_full", list.field, 0, list.count, list.limit}
		}
	}
	for _, field := range []struct {
		name, value string
		limit       int
	}{{"personality", p.Personality, 1000}, {"topics", p.Topics, 1500}, {"boundaries", p.Boundaries, 1500}, {"name", p.Name, 64}, {"knowledge", p.Knowledge, 8000}, {"handoff_prompt", p.HandoffPrompt, 500}, {"handoff_notice", p.HandoffNotice, 500}} {
		if n := chars(field.value); n > field.limit {
			return &DesignIssue{"field_limit", field.name, 0, n, field.limit}
		}
	}
	total := 0
	seen := map[string]bool{}
	for i, r := range p.Instructions {
		if i < len(base.Instructions) && base.Instructions[i].Disabled && r != base.Instructions[i] {
			return rowIssue("paused", "instructions", i+1)
		}
		n := chars(r.Text)
		if n > domain.AIBotMaxInstructionText {
			return &DesignIssue{"field_limit", "instructions", i + 1, n, domain.AIBotMaxInstructionText}
		}
		if seen[r.NormalizedText()] {
			return rowIssue("duplicate", "instructions", i+1)
		}
		seen[r.NormalizedText()] = true
		total += n
	}
	if total > domain.AIBotMaxInstructionSum {
		return &DesignIssue{"total_limit", "instructions", 0, total, domain.AIBotMaxInstructionSum}
	}
	total = 0
	clear(seen)
	for i, r := range p.Dialogues {
		if i < len(base.Dialogues) && base.Dialogues[i].Disabled && r != base.Dialogues[i] {
			return rowIssue("paused", "dialogues", i+1)
		}
		q, a := chars(r.Question), chars(r.Answer)
		if q > 600 {
			return &DesignIssue{"field_limit", "question", i + 1, q, 600}
		}
		if a > 1200 {
			return &DesignIssue{"field_limit", "answer", i + 1, a, 1200}
		}
		key := strings.ToLower(strings.Join(strings.Fields(r.Question), " "))
		if seen[key] {
			return rowIssue("duplicate", "dialogues", i+1)
		}
		seen[key] = true
		total += q + a
	}
	if total > 8000 {
		return &DesignIssue{"total_limit", "dialogues", 0, total, 8000}
	}
	total = 0
	for i, r := range p.KnowledgeEntries {
		if i < len(base.KnowledgeEntries) && base.KnowledgeEntries[i].Disabled && r != base.KnowledgeEntries[i] {
			return rowIssue("paused", "knowledge_entries", i+1)
		}
		if n := chars(r.Title); n > 100 {
			return &DesignIssue{"field_limit", "title", i + 1, n, 100}
		}
		total += chars(r.Text)
	}
	if total > 8000 {
		return &DesignIssue{"total_limit", "knowledge_entries", 0, total, 8000}
	}
	return nil
}
