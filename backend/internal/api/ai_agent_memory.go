package api

import (
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

func (s *Server) registerAIMemoryRoutes(bots fiber.Router) {
	bots.Post("/events", s.requirePermission(domain.PermEvents), s.aiAgentEvents)
	bots.Post("/:id/conversations/:chat/memory", s.aiAgentMemory)
}

func (s *Server) aiAgentEvents(c *fiber.Ctx) error {
	var in struct {
		Search string   `json:"search"`
		IDs    []string `json:"ids"`
	}
	if !aiJSON(c, &in, 4096) || !domain.SafeAIBotText(in.Search, 120) || len(in.IDs) > 12 || (len(in.IDs) > 0 && strings.TrimSpace(in.Search) != "") {
		return aiBad(c, 400, "Revisa la búsqueda de eventos.")
	}
	actor := aiActor(c)
	events, err := s.repos.Bot.AIAgentEvents(c.Context(), actor, in.Search, in.IDs)
	if err != nil {
		return aiFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "account_id": actor.Account, "events": events})
}

func (s *Server) aiAgentMemory(c *fiber.Ctx) error {
	var in repository.AIMemoryCommand
	bot, e1 := uuid.Parse(c.Params("id"))
	chat, e2 := uuid.Parse(c.Params("chat"))
	if e1 != nil || e2 != nil || !aiJSON(c, &in, 4096) || !in.Valid() {
		return aiBad(c, 400, "Revisa la conversación y confirma el cambio de memoria.")
	}
	actor := aiActor(c)
	memory, err := s.repos.Bot.AIAgentMemory(c.Context(), actor, bot, chat, in)
	if err != nil {
		return aiFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "account_id": actor.Account, "publication_id": in.PublicationID, "chat_id": chat, "memory": memory})
}
