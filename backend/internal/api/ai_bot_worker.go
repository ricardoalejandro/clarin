package api

import (
	"context"
	"errors"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/aibot"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/whatsappcloud"
	"github.com/naperu/clarin/internal/ws"
)

// Only an authenticated live messages notification with the original,
// timestamped private text is eligible. Never turn a BSUID into a phone.
func (s *Server) enqueueCloudAIBot(ctx context.Context, device *domain.Device, chat *domain.Chat, db *domain.Message, m cloudWebhookMessage) {
	if !m.live || m.GroupID != "" || m.HistoryContext != nil || m.Edit != nil || m.Revoke != nil ||
		m.Image != nil || m.Video != nil || m.Sticker != nil || m.Document != nil || m.Audio != nil ||
		m.Interactive != nil || m.Button != nil || m.Reaction != nil ||
		(m.Context != nil && (m.Context.Forwarded || m.Context.FrequentlyForwarded)) ||
		m.Type != "text" || m.Text == nil || m.ID == "" || !domain.ValidAIBotPhone(m.From) ||
		device == nil || chat == nil || db == nil || !device.ReceiveMessages || chat.JID != m.From+"@s.whatsapp.net" ||
		device.ID == uuid.Nil || db.DeviceID == nil || device.ID != *db.DeviceID || db.AccountID != device.AccountID ||
		chat.AccountID != db.AccountID || db.ChatID != chat.ID || db.MessageID != m.ID || db.Body == nil || *db.Body != m.Text.Body ||
		db.Timestamp.Unix() <= 0 || strconv.FormatInt(db.Timestamp.Unix(), 10) != m.Timestamp || s.repos == nil || s.repos.Bot == nil {
		return
	}
	s.repos.Bot.EnqueueAI(ctx, db, domain.DeviceProviderWhatsAppCloudAPI, "")
}

type aiWorker struct {
	notifyRequests func(uuid.UUID, uuid.UUID, uuid.UUID)
	cleanupImages  func(context.Context)
	activity       func(context.Context, *repository.AIDelivery) func()
	repo           *repository.BotRepository
	cipher         *whatsappcloud.TokenCipher
	respond        aiBotResponder
	allowed        func(context.Context, uuid.UUID) (bool, error)
	ready          func(context.Context, uuid.UUID, domain.AIBotLine) bool
	send           func(context.Context, *repository.AIDelivery, string) (*domain.Message, error)
}

func (s *Server) startAIBotWorkers() {
	if s.repos == nil || s.repos.DB() == nil || s.repos.Bot == nil || s.services == nil || s.services.Subscription == nil {
		return
	}
	cipher, err := s.cloudTokenCipher()
	if err != nil {
		return
	}
	worker := &aiWorker{notifyRequests: s.notifyChatRequests, cleanupImages: s.cleanupAIImages, repo: s.repos.Bot, cipher: cipher, respond: aibot.Respond,
		allowed: s.services.ChatGrantAccessAllowed, ready: s.aiBotReady, send: s.sendAIText, activity: s.beginAIAgentActivity}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		followDone := make(chan struct{})
		go func() { defer close(followDone); worker.runFollows(ctx) }()
		worker.run(ctx)
		<-followDone
	}()
	s.app.Hooks().OnShutdown(func() error { cancel(); <-done; return nil })
}

// One bounded poller per server. No WhatsApp callback waits for OpenAI.
func (w *aiWorker) run(ctx context.Context) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	sweep := time.NewTicker(time.Minute)
	defer sweep.Stop()
	slots := make(chan struct{}, 3)
	var active sync.WaitGroup
	defer active.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case <-sweep.C:
			if w.cleanupImages != nil {
				active.Add(1)
				go func() {
					defer active.Done()
					cleanup, done := context.WithTimeout(ctx, 12*time.Second)
					defer done()
					w.cleanupImages(cleanup)
				}()
			}
			batch, cancel := context.WithTimeout(ctx, 4*time.Second)
			if err := w.repo.SweepFollows(batch); err != nil {
				log.Printf("[AI bots] follow-up maintenance unavailable (%T)", err)
			}
			if err := w.repo.SweepAI(batch); err != nil {
				log.Printf("[AI bots] maintenance unavailable (%T)", err)
			}
			cancel()
		case <-ticker.C:
			for len(slots) < cap(slots) {
				claim, cancel := context.WithTimeout(ctx, 2*time.Second)
				run, err := w.repo.ClaimAI(claim)
				cancel()
				if err != nil {
					log.Printf("[AI bots] queue read unavailable (%T)", err)
					break
				}
				if run == nil {
					break
				}
				slots <- struct{}{}
				active.Add(1)
				go func(job repository.AIRun) {
					defer active.Done()
					defer func() { <-slots }()
					w.process(ctx, job)
				}(*run)
			}
		}
	}
}

func (w *aiWorker) process(parent context.Context, run repository.AIRun) {
	ctx, cancel := context.WithTimeout(parent, 40*time.Second)
	defer cancel()
	attempted := false
	state := "skipped"
	var outgoing *uuid.UUID
	var decision domain.AIBotReply
	var notify func()
	defer func() {
		if recover() != nil {
			state = "provider_error"
			if attempted {
				state = "uncertain"
			}
			log.Printf("[AI bots] interrupted account=%s", run.Account)
		}
		clean, release := context.WithTimeout(context.WithoutCancel(parent), 3*time.Second)
		defer release()
		if err := w.repo.FinishAIDecision(clean, run, state, outgoing, decision); err != nil {
			log.Printf("[AI bots] settlement failed account=%s state=%s (%T)", run.Account, state, err)
		}
		if notify != nil {
			notify()
		}
	}()
	if ok, err := w.allowed(ctx, run.Account); err != nil || !ok {
		return
	}
	job, err := w.repo.ReserveAI(ctx, run)
	if err != nil {
		switch {
		case errors.Is(err, repository.ErrAIBotLimit):
			state = "limit"
		case errors.Is(err, repository.ErrAIBotOptOut):
			decision.HandoffReason = "opt_out"
			state = "handoff"
		case errors.Is(err, repository.ErrAIBotLoop):
			decision.HandoffReason = "loop"
			state = "skipped"
		case errors.Is(err, repository.ErrAIBotDenied), errors.Is(err, repository.ErrAIBotConflict):
		default:
			state = "provider_error"
			log.Printf("[AI bots] reservation unavailable account=%s (%T)", run.Account, err)
		}
		return
	}
	if !w.ready(ctx, run.Account, job.Line) {
		return
	}
	key, err := w.cipher.Open(job.Ciphertext, aiKeyAAD(run.Account))
	if err != nil {
		state = "provider_error"
		return
	}
	if w.activity != nil && !job.Suggestions {
		defer w.activity(ctx, job)()
	}
	// An exclusion may have changed during device checks or read receipts.
	// Check both local handoffs and questions about to reach the model.
	if err := w.repo.CheckAIExclusion(ctx, job); err != nil {
		return
	}
	if job.LocalReply != nil {
		decision = *job.LocalReply
	} else {
		generated, err := w.respond(ctx, key, job.Profile, job.Question, job.History)
		if err != nil && !aiRecoverableGeneration(err) {
			state = "provider_error"
			return
		}
		if err := w.repo.CheckAIExclusion(ctx, job); err != nil {
			return
		}
		if err != nil {
			decision = job.Profile.ModelFailure(job.PendingOffer != uuid.Nil)
		} else {
			decision = job.ApplyModelReply(generated)
		}
	}
	// A relay can vary the question while eliciting the same canned answer.
	// Offer a person once, never opt the customer in on their behalf.
	if !job.IntakeTurn() && decision.ReplyFallback == "" && decision.HandoffReason == "" && !decision.AwaitingConfirmation && job.RepeatsAnswer(decision.Text) {
		decision = job.Profile.HandoffReply("loop")
	}
	decision = job.FinalReply(decision)
	job.Decision = decision
	answer := decision
	if strings.TrimSpace(answer.Text) == "" || !domain.SafeAIBotText(answer.Text, domain.AIBotMaxReply) ||
		strings.Contains(answer.Text, key) {
		state = "provider_error"
		return
	}

	if job.Suggestions {
		if err := w.repo.SaveAISuggestion(ctx, w.cipher, job); err != nil {
			state = "provider_error"
		}
		// A proposed handoff is not a real handoff. No intake, consent or
		// outbound status is committed until an operator approves.
		decision = domain.AIBotReply{}
		return
	}
	state, outgoing, _ = w.deliver(ctx, job, func() { attempted = true }, &notify, true)
	decision = job.Decision
}

// Shared physical boundary. An approved draft and an automatic answer use
// the same identity, device, suppression, subscription and send checks.
func (w *aiWorker) deliver(ctx context.Context, job *repository.AIDelivery, authorized func(), notify *func(), allowReplacement bool) (string, *uuid.UUID, error) {
	run := job.Run
	attempted := false
	// The QR adapter and Cloud adapter both call this at the physical send
	// boundary. A retry (including PN -> LID fallback) fails closed.
	var gateErr error
	send := domain.MessageSendContext{
		AccountID: run.Account, ChatID: job.Chat, DeviceSessionFingerprint: job.Line.Session,
		BindingRevision: &job.BindingRevision, Sender: domain.MessageSender{Origin: "ai_bot", Name: job.Profile.Name},
		BeforeProviderSend: func(handoff context.Context) error {
			if attempted || gateErr != nil || !w.ready(handoff, run.Account, job.Line) {
				return repository.ErrAIBotLine
			}
			if ok, err := w.allowed(handoff, run.Account); err != nil || !ok {
				return repository.ErrAIBotDenied
			}
			if err := w.repo.BeginAISend(handoff, job); err != nil {
				gateErr = err
				return err
			}
			attempted = true
			authorized()
			if job.RequestsChanged() && w.notifyRequests != nil {
				*notify = func() { w.notifyRequests(run.Account, job.Chat, job.Line.DeviceID) }
				(*notify)()
			}
			return nil
		},
	}
	message, err := w.send(domain.WithMessageSendContext(ctx, send), job, job.Decision.Text)
	if allowReplacement && !attempted && job.PrepareRejectionNotice(gateErr) {
		// No call reached the provider. Only the fixed failure notice is
		// eligible, never a second attempt at saving or sending the receipt.
		gateErr = nil
		message, err = w.send(domain.WithMessageSendContext(ctx, send), job, job.Decision.Text)
	}
	if !attempted {
		if gateErr != nil {
			return "skipped", nil, gateErr
		}
		return "skipped", nil, repository.ErrAIBotLine
	}
	if err != nil || message == nil || message.ID == uuid.Nil || message.ChatID != job.Chat || message.AccountID != run.Account {
		return aiSendFailure(job.Line.Provider, err), nil, repository.ErrAIBotSending
	}
	return "sent", &message.ID, nil
}

// Only failures before any WhatsApp submission can take this path.
// Explicit credential revocations, certificate errors and local budget
// restrictions remain fail-closed. Private rehearsals show the real error.
func aiRecoverableGeneration(err error) bool {
	return errors.Is(err, aibot.ErrTimeout) || errors.Is(err, aibot.ErrNetwork) || errors.Is(err, aibot.ErrUnavailable) || errors.Is(err, aibot.ErrUnsafe) || errors.Is(err, aibot.ErrQuota)
}

// Neither outcome is retried. Only a definitive refusal from Meta can rule out
// delivery after handoff and let the next incoming turn proceed as usual.
func aiSendFailure(provider string, err error) string {
	if provider == domain.DeviceProviderWhatsAppCloudAPI && whatsappcloud.IsDefinitiveRejection(err) {
		return "provider_error"
	}
	return "uncertain"
}

type aiCloudSender func(context.Context, string, string, whatsappcloud.SendRequest) (*whatsappcloud.SendResult, error)

func (s *Server) sendAICloud(ctx context.Context, job *repository.AIDelivery, text, token string, send aiCloudSender) (*domain.Message, error) {
	return s.sendAICloudReply(ctx, job, text, token, send, nil)
}

func (s *Server) sendAICloudReply(ctx context.Context, job *repository.AIDelivery, text, token string, send aiCloudSender, attachment *aiCloudAttachment) (*domain.Message, error) {
	to, ok := strings.CutSuffix(job.JID, "@s.whatsapp.net")
	if !ok || !domain.ValidAIBotPhone(to) {
		return nil, repository.ErrAIBotLine
	}
	open, _, err := s.repos.WhatsAppAPI.CanSendFreeform(ctx, job.Run.Account, job.Chat)
	if err != nil || !open {
		return nil, repository.ErrAIBotLine
	}
	request := whatsappcloud.SendRequest{To: to, Text: text}
	if attachment != nil {
		if attachment.id == "" || attachment.image.Account != job.Run.Account || attachment.image.ID.String() != job.Decision.ImageID {
			return nil, repository.ErrAIImage
		}
		request.Text = ""
		request.Media = &whatsappcloud.OutboundMedia{Kind: "image", ID: attachment.id, Caption: text}
	}
	if err = domain.ValidateMessageSendAuthorization(ctx); err != nil {
		return nil, err
	}
	result, err := send(ctx, token, job.Line.Binding, request)
	if err != nil {
		return nil, err
	}
	if result == nil || result.MessageID == "" || (result.WAID != "" && result.WAID != to) {
		return nil, whatsappcloud.ErrSendOutcomeUnknown
	}
	now := time.Now()
	message := &domain.Message{
		AccountID: job.Run.Account, DeviceID: &job.Line.DeviceID, ChatID: job.Chat, MessageID: result.MessageID,
		FromJID: strPtr(job.Line.Phone + "@s.whatsapp.net"), FromName: &job.Profile.Name, Body: &text,
		MessageType: strPtr(domain.MessageTypeText), IsFromMe: true, IsRead: true, Status: strPtr("sent"),
		Provider: strPtr(domain.DeviceProviderWhatsAppCloudAPI), Timestamp: now,
	}
	if attachment != nil {
		image := attachment.image
		message.MessageType = strPtr(domain.MessageTypeImage)
		message.MediaURL = strPtr(mediaProxyURLFromObjectKey(image.ObjectKey()))
		message.MediaMimetype = strPtr(image.MIME())
		message.MediaSize = &image.Size
		message.MediaAssetID = &image.Asset
	}
	if err = s.repos.Message.Create(ctx, message); err != nil {
		return nil, domain.ErrSendOutcomePending
	}
	_ = s.repos.Chat.UpdateLastMessage(ctx, job.Run.Account, job.Chat, text, now, false)
	_ = s.repos.WhatsAppAPI.UpdateChatServiceWindow(ctx, job.Chat, job.Line.Provider, false, now)
	s.invalidateChatCaches(job.Run.Account, &job.Chat)
	if s.hub != nil {
		s.hub.BroadcastToAccountWithPermission(job.Run.Account, domain.PermChats, ws.EventNewMessage, map[string]any{
			"chat_id": job.Chat.String(), "message": message, "is_from_me": true,
		})
	}
	return message, nil
}

// Reserve the human turn before QR records its stanza or Cloud calls Meta.
// BeginAISend checks it under the same lock even across the two transports.
func (s *Server) noteAIBotManualSend(ctx context.Context, account, device, chat uuid.UUID) error {
	if s.repos == nil || s.repos.Bot == nil || s.repos.DB() == nil || account == uuid.Nil || device == uuid.Nil || chat == uuid.Nil {
		return repository.ErrAIBotControl
	}
	ctx, stop := context.WithTimeout(ctx, 750*time.Millisecond)
	defer stop()
	return s.repos.Bot.NoteAIManual(ctx, account, device, chat)
}
