package api

import (
	"context"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
)

func (s *Server) reviewAISuggestion(c *fiber.Ctx) error {
	var in repository.AISuggestionAction
	bot, e1 := uuid.Parse(c.Params("id"))
	chat, e2 := uuid.Parse(c.Params("chat"))
	if e1 != nil || e2 != nil || !aiJSON(c, &in, 12<<10) {
		return aiBad(c, 400, "Comprueba la sugerencia y la conversación.")
	}
	actor := aiActor(c)
	ctx, cancel := context.WithTimeout(c.Context(), 35*time.Second)
	defer cancel()
	cipher, err := s.cloudTokenCipher()
	if err != nil {
		return aiFailure(c, err)
	}
	job, err := s.repos.Bot.ReviewAISuggestion(ctx, cipher, actor, bot, chat, in)
	if err != nil {
		return aiFailure(c, err)
	}
	if job != nil {
		if s.services == nil || s.services.Subscription == nil {
			return aiFailure(c, repository.ErrAIBotDenied)
		}
		worker := &aiWorker{repo: s.repos.Bot, allowed: s.services.ChatGrantAccessAllowed, ready: s.aiBotReady, send: s.sendAIText, notifyRequests: s.notifyChatRequests}
		if err = worker.approveSuggestion(ctx, job); err != nil {
			if err == repository.ErrAIBotSending {
				return aiBad(c, 502, "No se confirmó el envío. Comprueba el chat antes de volver a escribir.")
			}
			return aiFailure(c, err)
		}
	}
	return c.JSON(fiber.Map{"success": true, "account_id": actor.Account, "chat_id": chat, "publication_id": in.Publication, "id": in.ID})
}

func (w *aiWorker) approveSuggestion(ctx context.Context, job *repository.AIDelivery) (err error) {
	if !job.Suggestions || !w.ready(ctx, job.Run.Account, job.Line) {
		return repository.ErrAIBotLine
	}
	if ok, e := w.allowed(ctx, job.Run.Account); e != nil || !ok {
		return repository.ErrAIBotDenied
	}
	attempted := false
	state := "uncertain"
	var outgoing *uuid.UUID
	var notify func()
	defer func() {
		if recover() != nil {
			state = "uncertain"
			err = repository.ErrAIBotSending
		}
		// Another operator may have won the race. Only a successful
		// reservation at the physical boundary can settle this run.
		if !attempted {
			return
		}
		clean, release := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer release()
		if e := w.repo.FinishAIDecision(clean, job.Run, state, outgoing, job.Decision); e != nil {
			err = repository.ErrAIBotSending
		}
		if notify != nil {
			notify()
		}
	}()
	state, outgoing, err = w.deliver(ctx, job, func() { attempted = true }, &notify, false)
	return err
}
