package domain

import (
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

type AIAgentArticle struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Text     string `json:"text"`
	ImageID  string `json:"image_id,omitempty"`
	SendWhen string `json:"send_when,omitempty"`
	From     string `json:"from,omitempty"`
	Until    string `json:"until,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
}

type AIAgentDialogue struct {
	ID       string `json:"id"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
	Disabled bool   `json:"disabled,omitempty"`
}

func (p *AIBotProfile) validateAgentFields() error {
	switch p.Avatar {
	case "", "initials", "fox", "panda", "penguin", "cat", "owl", "robot", "bunny", "axolotl", "dragon":
	default:
		return errors.New("Elige un avatar de la galería.")
	}
	if len(p.EventIDs) > 12 || len(p.Articles) > 12 || len(p.Dialogues) > 20 {
		return errors.New("El máximo por agente es de 12 eventos, 12 fichas y 20 ejemplos.")
	}
	used := map[string]bool{}
	unique := func(raw string) bool {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil || id.String() != raw || used[raw] {
			return false
		}
		used[raw] = true
		return true
	}
	for _, id := range p.EventIDs {
		if !unique(id) {
			return errors.New("Revisa la selección de eventos.")
		}
	}
	articles := slices.Clone(p.Articles)
	total := 0
	imageCount := 0
	for i := range articles {
		a := &articles[i]
		a.Title = strings.TrimSpace(a.Title)
		a.Text = strings.TrimSpace(a.Text)
		a.SendWhen = strings.TrimSpace(a.SendWhen)
		if a.ImageID != "" {
			imageCount++
			if imageCount > AIAgentMaxImages || !unique(a.ImageID) || !SafeAIBotText(a.SendWhen, 300) {
				return errors.New("Usa hasta 8 imágenes distintas por agente. Cada condición de envío admite 300 caracteres.")
			}
		} else if a.SendWhen != "" {
			return errors.New("Elige una imagen antes de definir cuándo enviarla.")
		}
		total += utf8.RuneCountInString(a.Title) + utf8.RuneCountInString(a.Text)
		if !unique(a.ID) || a.Title == "" || a.Text == "" || !SafeAIBotText(a.Title, 100) || !SafeAIBotText(a.Text, 3000) || strings.ContainsAny(a.Title, "\r\n\t") || total > 6000 {
			return errors.New("Completa cada ficha y revisa sus datos. Los títulos y textos juntos admiten hasta 6000 caracteres.")
		}
		for _, date := range []string{a.From, a.Until} {
			if date != "" {
				if _, err := time.Parse(time.DateOnly, date); err != nil {
					return errors.New("Revisa la fecha de vigencia de la ficha.")
				}
			}
		}
		if a.Until != "" && a.From > a.Until {
			return errors.New("La fecha final debe ser igual o posterior al inicio.")
		}
	}
	examples := slices.Clone(p.Dialogues)
	questions := map[string]bool{}
	total = 0
	for i := range examples {
		e := &examples[i]
		e.Question = strings.TrimSpace(e.Question)
		e.Answer = strings.TrimSpace(e.Answer)
		total += utf8.RuneCountInString(e.Question) + utf8.RuneCountInString(e.Answer)
		key := strings.ToLower(strings.Join(strings.Fields(e.Question), " "))
		if !unique(e.ID) || key == "" || e.Answer == "" || !SafeAIBotText(e.Question, 600) || !SafeAIBotText(e.Answer, 1200) || total > 8000 {
			return errors.New("Completa la pregunta y respuesta de cada ejemplo. El máximo total es de 8000 caracteres.")
		}
		if questions[key] {
			return errors.New("Revisa las preguntas repetidas en Ejemplos.")
		}
		questions[key] = true
	}
	p.Articles = articles
	p.Dialogues = examples
	return nil
}
