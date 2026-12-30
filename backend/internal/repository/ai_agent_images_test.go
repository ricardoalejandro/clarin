package repository

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

func TestAIAgentImageWindows(t *testing.T) {
	active, late := uuid.NewString(), uuid.NewString()
	p := domain.AIBotProfile{Tone: "friendly", Articles: []domain.AIAgentArticle{
		{ID: uuid.NewString(), ImageID: uuid.NewString(), Title: "Pasado", Text: "Retirada", Until: "2027-01-01"},
		{ID: uuid.NewString(), ImageID: uuid.NewString(), Title: "Pausa", Text: "Ignorar", Disabled: true},
		{ID: uuid.NewString(), ImageID: active, Title: "Enero", Text: "Vigente", Until: "2027-01-02", SendWhen: " Ejemplo de solicitud "},
		{ID: uuid.NewString(), ImageID: late, Title: "Febrero", Text: "Próxima", From: "2027-01-03"},
	}}
	if err := p.ValidateDraft(); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 1, 3, 4, 59, 59, 0, time.UTC)
	_, ver, err := resolveAgentKnowledge(t.Context(), nil, uuid.New(), &p, now)
	if err != nil || len(p.RuntimeImageIDs) != 1 || p.RuntimeImageIDs[0] != active || strings.Contains(p.RuntimeKnowledge, active) ||
		strings.Contains(p.RuntimeKnowledge, "Pasado") || strings.Contains(p.RuntimeKnowledge, "Pausa") || strings.Contains(p.RuntimeKnowledge, "Febrero") ||
		!strings.Contains(p.RuntimeKnowledge, `"media_index":1,"send_when":"Ejemplo de solicitud"`) {
		t.Fatal("wrong resource projection")
	}
	replacement := p.Clone()
	replacement.Articles[2].ImageID = uuid.NewString()
	_, changed, err := resolveAgentKnowledge(t.Context(), nil, uuid.New(), &replacement, now)
	if err != nil || changed == ver || replacement.RuntimeKnowledge != p.RuntimeKnowledge {
		t.Fatal("image identity exposed or knowledge not invalidated")
	}
	normal := domain.AIBotReply{MediaIndex: 1, Text: "Clases a las 6."}
	selected := p.AttachReplyImage(normal)
	if selected.ImageID != active || selected.MediaIndex != 0 {
		t.Fatal("missing selection")
	}
	raw, _ := json.Marshal(selected)
	if strings.Contains(string(raw), "media_index") {
		t.Fatal("position escaped server")
	}
	for _, row := range []domain.AIBotReply{
		{MediaIndex: 0, ImageID: active, Text: "Hola"}, {MediaIndex: 2, Text: "Hola"}, {MediaIndex: 1, Handoff: true, Text: "Ok"},
		{MediaIndex: 1, AwaitingConfirmation: true, Text: "¿Sí?"}, {MediaIndex: 1, HandoffReason: "unsafe", Text: "Hola"},
		{MediaIndex: 1, Text: strings.Repeat("Á", 1025)}, {MediaIndex: 1, Text: " "},
	} {
		if p.AttachReplyImage(row).ImageID != "" {
			t.Fatal("unsafe attachment")
		}
	}
	_, newVer, err := resolveAgentKnowledge(t.Context(), nil, uuid.New(), &p, now.Add(time.Second))
	if err != nil || ver == newVer || p.AttachReplyImage(normal).ImageID != late || strings.Contains(p.RuntimeKnowledge, "Vigente") {
		t.Fatal("stale attachment")
	}
	p.Articles = nil
	_, _, err = resolveAgentKnowledge(t.Context(), nil, uuid.New(), &p, now)
	if err != nil || p.AttachReplyImage(normal).ImageID != "" {
		t.Fatal("image persisted outside knowledge window")
	}
}

func TestAIAgentImageDraftValidation(t *testing.T) {
	p := domain.AIBotProfile{Tone: "professional"}
	for i := 0; i <= domain.AIAgentMaxImages; i++ {
		p.Articles = append(p.Articles, domain.AIAgentArticle{ID: uuid.NewString(), ImageID: uuid.NewString(), Title: "Ficha", Text: "Horario"})
		if (p.ValidateDraft() != nil) != (i == domain.AIAgentMaxImages) {
			t.Fatal("invalid image count", i)
		}
	}
	p.Articles = p.Articles[:2]
	for _, id := range []string{p.Articles[0].ImageID, "not-an-id", "../image.png", "https://example.invalid", ""} {
		p.Articles[1].ImageID = id
		p.Articles[1].SendWhen = "Ejemplo"
		if p.ValidateDraft() == nil {
			t.Fatal("bad image reference accepted", id)
		}
	}
	p.Articles[1].ImageID = uuid.NewString()
	p.Articles[1].SendWhen = strings.Repeat("ñ", 301)
	if p.ValidateDraft() == nil {
		t.Fatal("excessive send condition")
	}
}
