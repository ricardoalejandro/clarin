package api

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

// Simulation has no Contact or Chat authority. Reconstruct a possible prior
// question from the caller's transcript only for this dry-run and never store
// it as proof of consent for a real conversation.
func botAISimulationMemory(messages []BotAIMessage, cards []domain.EventBotCard) botAIMemory {
	memory := botAIMemory{Messages: messages, Catalog: botAICatalogKey(cards)}
	if len(messages) == 0 || messages[len(messages)-1].Role != "assistant" {
		return memory
	}
	last := messages[len(messages)-1].Content
	for i := range cards {
		card := &cards[i]
		for j := range card.Sessions {
			var selected *uuid.UUID
			if card.ScheduleMode == "choice" {
				selected = &card.Sessions[j].ID
			}
			desc, ok := botAISelection(card, selected)
			question := strings.TrimPrefix(last, "¡Gracias! ")
			if fields, match := strings.CutPrefix(question, "Para inscribirte en "+desc+", ¿me compartes tu "); ok && match {
				profile := botAIProfile{HasName: !strings.Contains(fields, "nombre completo"), HasPhone: !strings.Contains(fields, "número de celular"),
					HasEmail: !strings.Contains(fields, "correo electrónico"), HasAge: !strings.Contains(fields, "edad")}
				if question == botAIDataQuestion(desc, botAIMissingFields(profile)) {
					if memory.Registration != nil {
						return botAIMemory{Messages: messages, Catalog: botAICatalogKey(cards)}
					}
					memory.Registration = &botAIConfirmation{EventID: card.EventID, SessionID: selected, ExpiresAt: time.Now().Add(botAIFollowupWindow)}
					memory.PreviewProfile = profile
				}
			}
			if ok && last == botAIQuestion(desc) {
				if memory.Pending != nil {
					memory.Pending = nil // ambiguous
					return memory
				}
				memory.Pending = &botAIConfirmation{EventID: card.EventID, SessionID: selected, ExpiresAt: time.Now().Add(botAIConfirmTTL)}
			}
			if selected == nil {
				break
			}
		}
	}
	return memory
}

func (s *Server) handleSimulateBotAI(c *fiber.Ctx) error {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return botConfigError(c, 400, "Selecciona un bot válido.")
	}
	var req struct {
		Messages []BotAIMessage `json:"messages"`
	}
	if len(c.Body()) > 128<<10 || c.BodyParser(&req) != nil || len(req.Messages) == 0 || req.Messages[len(req.Messages)-1].Role != "user" {
		return botConfigError(c, 400, "Escribe un mensaje de prueba.")
	}
	if n := len(req.Messages); n > botAIHistoryLimit {
		req.Messages = req.Messages[n-botAIHistoryLimit:]
	}
	for i := range req.Messages {
		msg := &req.Messages[i]
		msg.Content = strings.TrimSpace(msg.Content)
		if (msg.Role != "user" && msg.Role != "assistant") || msg.Content == "" || utf8.RuneCountInString(msg.Content) > 4096 {
			return botConfigError(c, 400, "Usa mensajes de prueba de hasta 4096 caracteres.")
		}
	}
	ctx, cancel := context.WithTimeout(c.Context(), 35*time.Second)
	defer cancel()
	accountID := c.Locals("account_id").(uuid.UUID)
	cfg, err := s.getBotAIConfig(ctx, accountID, id)
	if err != nil {
		return botConfigDBError(c, err)
	}
	cards, err := s.repos.Event.PreviewEventBotCatalog(ctx, accountID, id)
	if err != nil {
		return botConfigDBError(c, err)
	}
	last := len(req.Messages) - 1
	memory := botAISimulationMemory(req.Messages[:last], cards)
	plan, err := s.planBotAITurn(ctx, cfg, cards, memory, req.Messages[last].Content)
	if err != nil {
		return botConfigError(c, 422, botAIUserError(err))
	}
	plan = botAIPreviewData(plan, memory, req.Messages[last].Content)
	if when := botAIReminder(time.Now(), cfg, plan); when != nil {
		plan.Detail += " Sin respuesta, se programaría un seguimiento el " + when.Format("02/01 15:04") + " (" + cfg.Timezone + ")."
	}
	c.Set("Cache-Control", "no-store")
	return c.JSON(fiber.Map{"success": true, "reply": plan.Reply, "action": plan.Action, "detail": plan.Detail})
}

func (s *Server) handleListBotAIReviews(c *fiber.Ctx) error {
	id, err := uuid.Parse(c.Params("id"))
	offset := c.QueryInt("offset", 0)
	if err != nil || offset < 0 {
		return botConfigError(c, 400, "Revisa el bot o la página de revisiones.")
	}
	accountID := c.Locals("account_id").(uuid.UUID)
	const page = 50
	var total int
	var reviews json.RawMessage
	err = s.repos.DB().QueryRow(c.Context(), `
		WITH scope AS (
		 SELECT s.id,s.chat_id,s.contact_id,s.reason,s.updated_at,
		   COALESCE(NULLIF(BTRIM(ct.custom_name),''),NULLIF(BTRIM(ct.name),''),NULLIF(BTRIM(c.name),''),'Contacto') contact_name,
		   NOT ct.do_not_contact can_resume
		 FROM bot_ai_sessions s JOIN contacts ct ON ct.account_id=s.account_id AND ct.id=s.contact_id
		 JOIN chats c ON c.account_id=s.account_id AND c.id=s.chat_id
		   AND c.device_id=s.device_id AND c.contact_id=s.contact_id AND c.canonical_chat_id IS NULL
		 WHERE s.account_id=$1 AND s.bot_id=$2 AND s.paused AND NOT ct.is_group
		)
		SELECT (SELECT count(*) FROM scope),
		 COALESCE((SELECT jsonb_agg(t ORDER BY t.updated_at DESC,t.id)
		   FROM (SELECT * FROM scope ORDER BY updated_at DESC,id LIMIT $3 OFFSET $4) t),'[]'::jsonb)
		FROM bot_ai_configs b WHERE b.account_id=$1 AND b.id=$2`, accountID, id, page, offset).Scan(&total, &reviews)
	if err != nil {
		return botConfigDBError(c, err)
	}
	c.Set("Cache-Control", "no-store")
	return c.JSON(fiber.Map{"success": true, "reviews": reviews, "total": total, "has_more": offset+page < total})
}

func (s *Server) handleResumeBotAIReview(c *fiber.Ctx) error {
	id, err := uuid.Parse(c.Params("id"))
	session, errSession := uuid.Parse(c.Params("session"))
	var req struct {
		UpdatedAt time.Time `json:"updated_at"`
	}
	if err != nil || errSession != nil || c.BodyParser(&req) != nil || req.UpdatedAt.IsZero() {
		return botConfigError(c, 400, "Revisa los datos de la conversación.")
	}
	accountID := c.Locals("account_id").(uuid.UUID)
	// A resume is prospective only: no stale reminders, pending consents,
	// or customer messages are replayed.
	tag, err := s.repos.DB().Exec(c.Context(), `
		UPDATE bot_ai_sessions s SET paused=false,reason='',followup_at=NULL,memory='{}'::jsonb,updated_at=clock_timestamp()
		FROM contacts ct, chats c
		WHERE s.account_id=$1 AND s.bot_id=$2 AND s.id=$3 AND s.updated_at=$4 AND s.paused
		  AND ct.account_id=s.account_id AND ct.id=s.contact_id AND NOT ct.do_not_contact AND NOT ct.is_group
		  AND c.account_id=s.account_id AND c.id=s.chat_id AND c.contact_id=ct.id AND c.device_id=s.device_id
		  AND c.canonical_chat_id IS NULL`, accountID, id, session, req.UpdatedAt)
	if err != nil {
		return botConfigDBError(c, err)
	}
	if tag.RowsAffected() != 1 {
		return botConfigError(c, 409, "El chat cambió o tiene activo No contactar. Actualiza la lista antes de reanudarlo.")
	}
	return c.JSON(fiber.Map{"success": true})
}
