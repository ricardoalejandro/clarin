package api

import (
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

type botAIInbound = repository.BotAIInbound

// Bounded workers share durable claims across backend replicas. No database
// transaction is kept open while a provider is generating or sending text.
func (s *Server) RunBotAIDelivery(ctx context.Context) {
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			for ctx.Err() == nil {
				job, err := s.repos.Bot.ClaimAIJob(ctx)
				if err == nil && job != nil {
					s.runBotAIJob(ctx, job)
					continue
				}
				delay := time.Second
				if err != nil {
					if ctx.Err() != nil {
						return
					}
					log.Printf("[BOT] no se pudo consultar la cola (%T)", err)
					delay = 10 * time.Second
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(delay):
				}
			}
		})
	}
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	defer wg.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.processBotAIFollowups(ctx)
		}
	}
}

func (s *Server) runBotAIJob(ctx context.Context, job *repository.BotAIJob) {
	work, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	state := "failed"
	if job.Attempts <= 3 {
		ok, err := s.repos.Bot.LoadAIJob(work, job)
		switch {
		case err != nil:
			log.Printf("[BOT] lectura fallida cuenta=%s tarea=%s (%T)", job.AccountID, job.ID, err)
		case !ok:
			state = "ignored"
		default:
			if err = s.processBotAIInbound(work, job.BotAIInbound); err == nil {
				state = "done"
			} else {
				log.Printf("[BOT] atención no completada cuenta=%s tarea=%s (%T)", job.AccountID, job.ID, err)
			}
		}
	}
	end, cancelEnd := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancelEnd()
	if err := s.repos.Bot.FinishAIJob(end, job, state); err != nil {
		log.Printf("[BOT] cierre fallido cuenta=%s tarea=%s (%T)", job.AccountID, job.ID, err)
	}
}

func (s *Server) currentBotAIInbound(ctx context.Context, in botAIInbound) bool {
	if in.Human {
		return false
	}
	target, err := s.repos.Bot.AITarget(ctx, in)
	return err == nil && target != nil && s.ensureOutboundContactAllowed(ctx, in.AccountID, target.JID) == nil
}

func botAIText(body string) (string, error) {
	body = strings.TrimSpace(body)
	if body == "" || !utf8.ValidString(body) || utf8.RuneCountInString(body) > 4096 || strings.ContainsRune(body, 0) {
		return "", errors.New("el mensaje debe tener entre 1 y 4096 caracteres")
	}
	return body, nil
}

func (s *Server) sendBotAIText(ctx context.Context, in botAIInbound, body string) error {
	body, err := botAIText(body)
	if err != nil {
		return err
	}
	target, err := s.repos.Bot.AITarget(ctx, in)
	if err != nil {
		return err
	}
	if target == nil || in.ID == uuid.Nil || in.Human {
		return repository.ErrChatBindingChanged
	}
	if err = s.ensureOutboundContactAllowed(ctx, in.AccountID, target.JID); err != nil {
		return err
	}
	if target.Provider != domain.DeviceProviderWhatsAppWeb {
		return repository.ErrChatBindingChanged
	}
	actor := botAIActor(in, *target)
	// The pool creates the WhatsApp stanza ID before the final provider
	// check. Reserve that exact ID, even if the echo races local persistence.
	var providerID string
	actor.RecordProviderAttempt = func(_ context.Context, device uuid.UUID, id string) error {
		if device != in.DeviceID || id == "" {
			return repository.ErrChatBindingChanged
		}
		providerID = id
		return nil
	}
	actor.BeforeProviderSend = func(sendCtx context.Context) error {
		if providerID == "" {
			return repository.ErrChatBindingChanged
		}
		return s.repos.Bot.ReserveAIDelivery(sendCtx, in, *target, providerID)
	}
	_, err = s.services.Chat.SendMessage(domain.WithMessageSendContext(ctx, actor), in.DeviceID, target.JID, body)
	return err
}

func botAIActor(in botAIInbound, target repository.BotAITarget) domain.MessageSendContext {
	return domain.MessageSendContext{
		AccountID: in.AccountID, ChatID: in.ChatID, OperationID: &in.ID, BindingRevision: &target.BindingRevision,
		Sender: domain.MessageSender{Origin: "bot_ai", Name: "Bot IA · " + target.Name},
	}
}

func (s *Server) acknowledgeBotAIReply(ctx context.Context, in botAIInbound) error {
	changed, err := s.repos.Bot.AcknowledgeAIReply(ctx, in)
	if err == nil && changed {
		s.invalidateChatCaches(in.AccountID, &in.ChatID)
	}
	return err
}
