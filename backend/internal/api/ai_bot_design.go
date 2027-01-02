package api

import (
	"context"
	"crypto/sha256"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/aibot"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
)

type aiBotDesigner func(context.Context, string, domain.AIBotProfile, string, []domain.AIBotTurn) (aibot.Design, error)

type designInput struct {
	KeyRevision int64                  `json:"key_revision"`
	Profile     domain.AIBotProfile    `json:"profile"`
	Question    string                 `json:"question"`
	History     []domain.AIBotTurn     `json:"history"`
	Bot         uuid.UUID              `json:"bot_id"`
	Revision    int64                  `json:"revision"`
	Engine      aibot.DesignEngine     `json:"engine"`
	Decisions   []aibot.DesignDecision `json:"decisions"`
	Attachments []uuid.UUID            `json:"attachments"`
	ID          uuid.UUID              `json:"operation_id"`
	Confirmed   bool                   `json:"deep_review_confirmed"`
}

func (s *Server) registerDesignRoutes(bots fiber.Router, design aiBotDesigner) {
	bots.Post("/design", s.designAIBot(design, false))
	bots.Post("/design/attachments", s.uploadDesignImage)
	bots.Delete("/design/attachments/:image", s.removeDesignImage)
	bots.Post("/design/reviews", s.designAIBot(design, true))
	bots.Get("/design/reviews/:id", s.designProgress)
	bots.Delete("/design/reviews/:id", s.designProgress)
}

func (s *Server) designProgress(c *fiber.Ctx) error {
	owner, ok := designCaller(c)
	id, err := uuid.Parse(c.Params("id"))
	job := s.designJobs.lookup(id, owner)
	if err != nil || !ok || job == nil {
		return aiBad(c, 404, "La consulta ya no está disponible en esta sesión.")
	}
	if c.Method() == fiber.MethodDelete {
		s.designJobs.stop(job, "cancelled")
	}
	if err := s.repos.Bot.CheckAIDesign(c.Context(), owner.actor, job.keyRevision, job.bot, job.revision, job.voice); err != nil {
		if err != repository.ErrAIBotConflict {
			return aiFailure(c, err)
		}
		s.designJobs.stop(job, "stale")
	}
	return c.JSON(s.designJobs.view(job))
}

func (s *Server) designAIBot(design aiBotDesigner, deep bool) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var in designInput
		if !aiJSON(c, &in, aiBotProfileBodyLimit+(112<<10)) || in.KeyRevision <= 0 || len(in.History) > aibot.MaxTurns ||
			in.Revision < 0 || (in.Bot == uuid.Nil) != (in.Revision == 0) || deep != in.Confirmed ||
			len(in.Attachments) > aibot.DesignMaxScreens || in.ID == uuid.Nil && (deep || len(in.Attachments) > 0) {
			return aiBad(c, 400, "Revisa el borrador y el estado de la clave de esta cuenta.")
		}
		var ok bool
		in.Engine, ok = in.Engine.Effective()
		if !ok {
			return aiBad(c, 400, "Elige un modelo y razonamiento válidos para la configuración.")
		}
		in.Question = strings.TrimSpace(in.Question)
		if in.Question == "" || !domain.SafeAIBotText(in.Question, domain.AIBotMaxMessage) {
			return aiBad(c, 400, "Describe el asistente en hasta 2000 caracteres, sin incluir claves.")
		}
		if err := in.Profile.ValidateDraft(); err != nil {
			return aiBad(c, 400, err.Error())
		}
		if !aibot.ValidDecisions(in.Decisions, in.Revision) {
			return aiBad(c, 400, "Las aclaraciones no corresponden a esta versión. Reinicia la configuración por chat.")
		}
		for _, turn := range in.History {
			if turn.Day != "" || !domain.SafeAIBotText(turn.Question, aibot.MaxTurnLength) || !domain.SafeAIBotText(turn.Answer, aibot.MaxTurnLength) {
				return aiBad(c, 400, "Reinicia el chat de configuración.")
			}
		}
		owner, session := designCaller(c)
		if in.ID != uuid.Nil && !session {
			return aiBad(c, 401, "Abre la configuración desde tu sesión de Clarín.")
		}
		if err := s.repos.Bot.CheckAIDesign(c.Context(), owner.actor, in.KeyRevision, in.Bot, in.Revision, in.Profile.Voice); err != nil {
			return aiFailure(c, err)
		}
		agenda, err := s.repos.Bot.DesignAgenda(c.Context(), owner.actor, in.Profile)
		if err != nil {
			return aiFailure(c, err)
		}
		cipher, err := s.cloudTokenCipher()
		if err != nil {
			return aiBad(c, 503, "El cifrado de credenciales no está disponible.")
		}
		// Copy only a stable session handle, never the request, raw token or
		// Fiber context. Each phase re-checks a still-authorized actor and key.
		sessionID := ""
		if claims, ok := c.Locals("claims").(*service.JWTClaims); ok && claims != nil {
			sessionID = strings.Clone(claims.SessionID)
		}
		call := func(ctx context.Context, opts aibot.DesignOptions) (aibot.Design, error) {
			if err := ctx.Err(); err != nil {
				return aibot.Design{}, err
			}
			if sessionID != "" && s.services != nil && s.services.Auth != nil {
				snapshot, err := s.services.Auth.SessionSnapshot(ctx, sessionID, owner.actor.User, owner.actor.Account)
				if err != nil || sha256.Sum256([]byte(snapshot.Scope)) != owner.scope {
					return aibot.Design{}, repository.ErrAIBotDenied
				}
			}
			if err := s.repos.Bot.CheckAIDesign(ctx, owner.actor, in.KeyRevision, in.Bot, in.Revision, in.Profile.Voice); err != nil {
				return aibot.Design{}, err
			}
			run := uuid.Nil
			if in.ID != uuid.Nil {
				run = uuid.NewSHA1(in.ID, []byte("clarin:design:"+owner.actor.Account.String()+":"+owner.actor.User.String()+":"+opts.Phase))
			}
			trial, err := s.repos.Bot.ReserveAIDesign(ctx, owner.actor, in.KeyRevision, run)
			if err != nil {
				return aibot.Design{}, err
			}
			key, err := cipher.Open(trial.Ciphertext, aiKeyAAD(owner.actor.Account))
			var proposal aibot.Design
			if err == nil && ctx.Err() == nil {
				provider, cancel := context.WithTimeout(ctx, aibot.DesignTimeout)
				proposal, err = design(aibot.WithDesignOptions(provider, opts), key, in.Profile.Clone(), in.Question, in.History)
				cancel()
				if err == nil {
					if opts.Phase == aibot.CheckRules || opts.Phase == aibot.CheckScenarios {
						if !aibot.ValidFindings(proposal.Findings, in.Profile, opts.Agenda) {
							err = aibot.ErrUnsafe
						}
					} else {
						err = proposal.ValidateFor(in.Profile)
					}
				}
			}
			if err == nil {
				err = ctx.Err()
			}
			settle, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if finalErr := s.repos.Bot.CompleteAIDesign(settle, owner.actor, in.KeyRevision, trial.Run, err == nil); finalErr != nil {
				return aibot.Design{}, finalErr
			}
			if err != nil {
				return aibot.Design{}, err
			}
			if err = s.repos.Bot.CheckAIDesign(ctx, owner.actor, in.KeyRevision, in.Bot, in.Revision, in.Profile.Voice); err != nil {
				return aibot.Design{}, err
			}
			return proposal, nil
		}
		opts := aibot.DesignOptions{Engine: in.Engine, Decisions: in.Decisions, Agenda: agenda}
		if in.ID == uuid.Nil {
			// Compatible one-shot route for older clients. The studio always
			// supplies an operation ID, avoiding a long-lived gateway request.
			proposal, err := call(c.Context(), opts)
			if e, ok := err.(*aibot.DesignIssue); ok {
				return aiBad(c, 422, e.Error())
			}
			switch err {
			case nil:
				return c.JSON(fiber.Map{"success": true, "proposal": proposal, "engine": in.Engine})
			case aibot.ErrDesignAccess, aibot.ErrDesignEffort, aibot.ErrDesignIncomplete, aibot.ErrDesignInput:
				return aiBad(c, 424, err.Error())
			default:
				return aiFailure(c, err)
			}
		}
		job, ctx, screens, err := s.designJobs.claim(owner, in, deep)
		switch err {
		case errDesignBusy:
			return aiBad(c, 429, err.Error())
		case errDesignReplay:
			return aiBad(c, 409, err.Error())
		case errDesignScreens:
			return aiBad(c, 422, err.Error())
		case nil:
		default:
			return aiFailure(c, err)
		}
		if ctx != nil {
			if deep {
				if err := s.repos.Bot.CheckReviewBudget(ctx, owner.actor); err != nil {
					for _, screen := range screens {
						clear(screen)
					}
					if err == repository.ErrAIPrivateDaily {
						err = errReviewBudget
					}
					s.designJobs.finish(job, aibot.Design{}, err)
					return c.Status(202).JSON(s.designJobs.view(job))
				}
			}
			opts.Screens = screens
			go s.designJobs.execute(ctx, job, opts, deep, call)
		}
		return c.Status(202).JSON(s.designJobs.view(job))
	}
}
