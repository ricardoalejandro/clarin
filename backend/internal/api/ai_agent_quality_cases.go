package api

import (
	"context"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

func (s *Server) registerAIQualityRoutes(bots fiber.Router) {
	bots.Get("/:id/quality-cases", s.aiAgentQualityCases)
	bots.Post("/:id/quality-cases", s.aiAgentQualityCases)
	bots.Delete("/:id/quality-cases/:caseID", s.aiAgentQualityCases)
}

func (s *Server) aiAgentQualityCases(c *fiber.Ctx) error {
	bot, err := uuid.Parse(c.Params("id"))
	if err != nil || bot == uuid.Nil {
		return aiBad(c, 400, "Selecciona un agente válido.")
	}
	actor := aiActor(c)
	ctx, cancel := context.WithTimeout(c.Context(), 5*time.Second)
	defer cancel()
	var cases []domain.AIQualityCase
	switch c.Method() {
	case fiber.MethodGet, fiber.MethodHead:
		cases, err = s.repos.Bot.AIQualityCases(ctx, actor, bot)
	case fiber.MethodPost:
		var in repository.AIQualityInput
		if !aiJSON(c, &in, 8<<10) {
			return aiBad(c, 400, repository.ErrAIQualityInput.Error())
		}
		cases, err = s.repos.Bot.AddAIQualityCase(ctx, actor, bot, in)
	case fiber.MethodDelete:
		id, parseErr := uuid.Parse(c.Params("caseID"))
		if parseErr != nil || id == uuid.Nil {
			return aiBad(c, 400, "Selecciona un caso válido.")
		}
		cases, err = s.repos.Bot.RemoveAIQualityCase(ctx, actor, bot, id)
	default:
		return fiber.ErrMethodNotAllowed
	}
	switch err {
	case nil:
		return c.JSON(fiber.Map{"success": true, "account_id": actor.Account, "bot_id": bot,
			"cases": cases, "limit": repository.AIQualityLimit})
	case repository.ErrAIQualityInput, repository.ErrAIQualityPrivate:
		return aiBad(c, 400, err.Error())
	case repository.ErrAIQualityDuplicate, repository.ErrAIQualityFull, repository.ErrAIQualityChanged:
		return aiBad(c, 409, err.Error())
	default:
		return aiFailure(c, err)
	}
}
