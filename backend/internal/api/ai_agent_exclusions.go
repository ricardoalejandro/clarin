package api

import (
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
)

func (s *Server) aiAgentExclusions(c *fiber.Ctx) error {
	var cmd repository.AIExclusionCommand
	bot, err := uuid.Parse(c.Params("id"))
	if err != nil || bot == uuid.Nil || !aiJSON(c, &cmd, 32<<10) {
		return aiBad(c, 400, "Revisa el agente y los números de WhatsApp.")
	}
	actor := aiActor(c)
	list, err := s.repos.Bot.AIAgentExclusions(c.Context(), actor, bot, cmd)
	switch err {
	case nil:
		return c.JSON(fiber.Map{"success": true, "account_id": actor.Account, "bot_id": bot, "phones": list.Phones, "version": list.Version, "limit": repository.AIAgentExclusionLimit})
	case repository.ErrAIExclusionInput, repository.ErrAIExclusionLimit:
		return aiBad(c, 400, err.Error())
	case repository.ErrAIExclusionChanged:
		return aiBad(c, 409, err.Error())
	default:
		return aiFailure(c, err)
	}
}
