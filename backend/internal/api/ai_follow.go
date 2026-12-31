package api

import (
	"context"
	"log"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/aibot"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

// Dedicated poller, so a slow follow-up cannot consume an inbound worker.
func (w *aiWorker) runFollows(ctx context.Context) {
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			for i := 0; i < 10 && ctx.Err() == nil; i++ {
				batch, done := context.WithTimeout(ctx, 4*time.Second)
				f, err := w.repo.ClaimFollow(batch)
				done()
				if err != nil {
					log.Printf("[AI bots] follow-up queue unavailable (%T)", err)
					break
				}
				if f == nil {
					break
				}
				w.processFollow(ctx, f, aibot.ReviewFollow)
			}
		}
	}
}

func (w *aiWorker) processFollow(parent context.Context, f *repository.AIFollowJob, review func(context.Context, string, domain.AIBotProfile, aibot.FollowReview) (string, error)) {
	ctx, cancel := context.WithTimeout(parent, 35*time.Second)
	defer cancel()
	attempted := false
	state, reason := "skipped", "changed"
	var outgoing *uuid.UUID
	defer func() {
		if recover() != nil {
			state, reason = "provider_error", "error"
			if attempted {
				state, reason = "uncertain", "uncertain"
			}
		}
		clean, done := context.WithTimeout(context.WithoutCancel(parent), 3*time.Second)
		defer done()
		if err := w.repo.FinishFollow(clean, f, state, reason, outgoing); err != nil {
			log.Printf("[AI bots] follow-up settlement failed (%T)", err)
		}
	}()
	j := f.Delivery
	account := j.Run.Account
	eligible := func(c context.Context) bool {
		ok, err := w.allowed(c, account)
		return err == nil && ok && w.ready(c, account, j.Line)
	}
	if !eligible(ctx) || w.repo.CheckFollow(ctx, f) != nil {
		return
	}
	key, err := w.cipher.Open(j.Ciphertext, aiKeyAAD(account))
	if err != nil {
		state, reason = "provider_error", "error"
		return
	}
	answer, err := review(ctx, key, j.Profile, f.Review)
	if err != nil || strings.Contains(answer, key) || !domain.SafeAIBotText(answer, 350) {
		state, reason = "provider_error", "error"
		return
	}
	if strings.TrimSpace(answer) == "" {
		reason = "closed"
		return
	}
	checked := false
	send := domain.MessageSendContext{AccountID: account, ChatID: j.Chat, DeviceSessionFingerprint: j.Line.Session, BindingRevision: &j.BindingRevision,
		Sender: domain.MessageSender{Origin: "ai_bot", Name: j.Profile.Name},
		BeforeProviderSend: func(handoff context.Context) error {
			if checked {
				return repository.ErrAIBotDenied
			}
			checked = true
			if !eligible(handoff) {
				return repository.ErrAIBotDenied
			}
			if err := w.repo.BeginFollow(handoff, f); err != nil {
				return err
			}
			attempted = true
			return nil
		}}
	j.Decision.Text = answer
	message, err := w.send(domain.WithMessageSendContext(ctx, send), j, answer)
	if !attempted {
		return
	}
	if err != nil || message == nil || message.ID == uuid.Nil || message.AccountID != account || message.ChatID != j.Chat {
		state = aiSendFailure(j.Line.Provider, err)
		reason = state
		return
	}
	state, reason, outgoing = "sent", "sent", &message.ID
}

func (s *Server) changeFollow(c *fiber.Ctx) error {
	var change repository.AIFollowChange
	bot, err := uuid.Parse(c.Params("id"))
	if err != nil || bot == uuid.Nil || !aiJSON(c, &change, 1024) || !change.Valid() {
		return aiBad(c, 400, "Revisa el seguimiento y confirma la acción.")
	}
	actor := aiActor(c)
	ctx, done := context.WithTimeout(c.Context(), 6*time.Second)
	defer done()
	if err = s.repos.Bot.ChangeFollow(ctx, actor, bot, change); err != nil {
		return aiFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "account_id": actor.Account, "publication_id": change.Publication})
}
