package api

import (
	"context"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/naperu/clarin/internal/aibot"
	"github.com/naperu/clarin/internal/domain"
)

type aiBotDesigner func(context.Context, string, domain.AIBotProfile, string, []domain.AIBotTurn) (aibot.Design, error)

func (s *Server) designAIBot(design aiBotDesigner) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var in struct {
			KeyRevision int64               `json:"key_revision"`
			Profile     domain.AIBotProfile `json:"profile"`
			Question    string              `json:"question"`
			History     []domain.AIBotTurn  `json:"history"`
		}
		if !aiJSON(c, &in, 96<<10) || in.KeyRevision <= 0 || len(in.History) > aibot.MaxTurns {
			return aiBad(c, 400, "Revisa el borrador y el estado de la clave de esta cuenta.")
		}
		in.Question = strings.TrimSpace(in.Question)
		if in.Question == "" || !domain.SafeAIBotText(in.Question, domain.AIBotMaxMessage) {
			return aiBad(c, 400, "Describe el asistente en hasta 2000 caracteres, sin incluir claves.")
		}
		if err := in.Profile.ValidateDraft(); err != nil {
			return aiBad(c, 400, err.Error())
		}
		for _, turn := range in.History {
			if !domain.SafeAIBotText(turn.Question, aibot.MaxTurnLength) || !domain.SafeAIBotText(turn.Answer, aibot.MaxTurnLength) {
				return aiBad(c, 400, "Reinicia el chat de configuración.")
			}
		}
		actor := aiActor(c)
		cipher, err := s.cloudTokenCipher()
		if err != nil {
			return aiBad(c, 503, "El cifrado de credenciales no está disponible.")
		}
		trial, err := s.repos.Bot.ReserveAIDesign(c.Context(), actor, in.KeyRevision)
		if err != nil {
			return aiFailure(c, err)
		}
		key, err := cipher.Open(trial.Ciphertext, aiKeyAAD(actor.Account))
		var proposal aibot.Design
		if err == nil {
			ctx, cancel := context.WithTimeout(c.Context(), 31*time.Second)
			proposal, err = design(ctx, key, in.Profile, in.Question, in.History)
			cancel()
			if err == nil && (proposal.Profile.ValidateDraft() != nil || proposal.Profile.Model != in.Profile.Model ||
				strings.TrimSpace(proposal.Message) == "" || !domain.SafeAIBotText(proposal.Message, aibot.MaxTurnLength)) {
				err = aibot.ErrUnsafe
			}
		}
		if finalErr := s.repos.Bot.CompleteAIDesign(c.Context(), actor, in.KeyRevision, trial.Run, err == nil); finalErr != nil {
			return aiFailure(c, finalErr)
		}
		if err != nil {
			return aiFailure(c, err)
		}
		return c.JSON(fiber.Map{"success": true, "proposal": proposal})
	}
}
