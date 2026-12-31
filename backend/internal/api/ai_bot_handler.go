package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/aibot"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

type aiBotResponder func(context.Context, string, domain.AIBotProfile, string, []domain.AIBotTurn) (domain.AIBotReply, error)

// Allow the full profile (including 8000 instruction characters) even with
// six-byte JSON escapes, row IDs and the surrounding request envelope.
const aiBotProfileBodyLimit = 320 << 10

func (s *Server) registerAIBotRoutes(protected fiber.Router) {
	s.registerAIBotProvider(protected, aibot.Respond, aibot.Suggest)
}

func (s *Server) registerAIBotProvider(protected fiber.Router, respond aiBotResponder, design aiBotDesigner) {
	bots := protected.Group("/ai-bots", s.requirePermission(domain.PermBots), s.requirePermission(domain.PermChats), s.requireAIBotAdmin)
	bots.Get("/", s.aiBotOverview)
	bots.Get("/conversation", s.getAIBotConversation)
	s.registerAIMemoryRoutes(bots)
	s.registerAIImageRoutes(bots)
	s.registerAIQualityRoutes(bots)
	s.registerAIDraftRoutes(bots)
	bots.Put("/openai", s.aiBotKey)
	bots.Put("/limits", s.setAIBotLimits)
	bots.Delete("/openai", s.aiBotKey)
	s.registerDesignRoutes(bots, design)
	bots.Post("/", s.saveAIBot)
	bots.Put("/:id", s.saveAIBot)
	bots.Delete("/:id", s.deleteAIBot)
	bots.Post("/:id/test", s.testAIBot(respond))
	bots.Post("/:id/activate", s.activateAIBot)
	bots.Post("/:id/pause", s.pauseAIBot)
	bots.Post("/:id/exclusions", s.aiAgentExclusions)
	bots.Post("/:id/followup", s.changeFollow)
	bots.Post("/:id/conversations", s.listAIBotConversations)
	bots.Post("/:id/conversations/:chat", s.controlAIBotConversation)
	bots.Post("/:id/conversations/:chat/suggestion", s.reviewAISuggestion)
}

func aiActor(c *fiber.Ctx) repository.AIBotActor {
	account, _ := c.Locals("account_id").(uuid.UUID)
	user, _ := c.Locals("user_id").(uuid.UUID)
	return repository.AIBotActor{Account: account, User: user}
}

func (s *Server) requireAIBotAdmin(c *fiber.Ctx) error {
	c.Set("Cache-Control", "no-store")
	actor := aiActor(c)
	if actor.Account == uuid.Nil || actor.User == uuid.Nil {
		return aiFailure(c, repository.ErrAIBotDenied)
	}
	if c.Get("X-Requested-With") != "Clarin-Bots-"+actor.Account.String()+"-"+actor.User.String() ||
		(c.Get("Origin") != "" && !s.isAllowedRequestOriginForRequest(c, c.Get("Origin"))) {
		return aiBad(c, 403, "Origen o cuenta no válidos. Actualiza la página.")
	}
	ok, err := s.repos.Bot.CanManageAI(c.Context(), actor)
	if err != nil {
		return aiFailure(c, err)
	}
	if !ok {
		return aiFailure(c, repository.ErrAIBotDenied)
	}
	return c.Next()
}

func aiBad(c *fiber.Ctx, status int, message string) error {
	return c.Status(status).JSON(fiber.Map{"success": false, "error": message})
}

func aiFailure(c *fiber.Ctx, err error) error {
	switch err {
	case repository.ErrAIBotDenied:
		return aiBad(c, 403, err.Error())
	case repository.ErrAILimitsConflict, repository.ErrAICatalogUnavailable:
		return aiBad(c, 409, err.Error())
	case repository.ErrAILimitsInvalid:
		return aiBad(c, 400, err.Error())
	case repository.ErrAIBotSending, repository.ErrAIImage, repository.ErrAIImageUsed, repository.ErrAIImageFull, repository.ErrAIImagePending, repository.ErrAIBotConflict, repository.ErrAIBotLine, repository.ErrAIBotCount, repository.ErrAIBotTest, repository.ErrAIBotControl:
		return aiBad(c, 409, err.Error())
	case repository.ErrAIPrivateRate:
		c.Set("Retry-After", "60")
		return aiBad(c, 429, err.Error())
	case repository.ErrAIPrivateDaily, repository.ErrAIBotLimit, aibot.ErrQuota:
		return aiBad(c, 429, err.Error())
	case aibot.ErrCertificate, aibot.ErrNetwork, aibot.ErrTimeout, aibot.ErrKey, aibot.ErrModel, aibot.ErrUnsafe:
		// Keep a specific dependency failure distinct from a gateway's
		// generic 502 page and from a Clarín authentication failure.
		return aiBad(c, fiber.StatusFailedDependency, err.Error())
	case aibot.ErrUnavailable:
		return aiBad(c, 502, err.Error())
	default:
		log.Printf("[AI bots] operation failed account=%s (%T)", aiActor(c).Account, err)
		return aiBad(c, 503, "No se pudo completar la operación. Actualiza los datos antes de volver a intentarlo.")
	}
}

func aiJSON(c *fiber.Ctx, body any, max int) bool {
	if len(c.Body()) > max || !c.Is("json") {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(c.Body()))
	d.DisallowUnknownFields()
	return d.Decode(body) == nil && d.Decode(&struct{}{}) == io.EOF
}

func aiKeyAAD(account uuid.UUID) []byte {
	return []byte("clarin:ai-bots:openai:v1:" + account.String())
}

func (s *Server) aiBotReady(ctx context.Context, account uuid.UUID, line domain.AIBotLine) bool {
	if line.Provider == domain.DeviceProviderWhatsAppWeb {
		if s.pool == nil {
			return false
		}
		live, err := s.pool.DeviceIdentitySession(ctx, account, line.DeviceID)
		return err == nil && live != "" && live == line.Session
	}
	if line.Provider == domain.DeviceProviderWhatsAppCloudAPI {
		_, err := s.cloudClient()
		return err == nil
	}
	return false
}

func (s *Server) aiBotState(ctx context.Context, actor repository.AIBotActor) (*repository.AIBotOverview, error) {
	state, err := s.repos.Bot.AIOverview(ctx, actor)
	if err != nil {
		return nil, err
	}
	for i := range state.Lines {
		line := &state.Lines[i]
		if line.Ready && !s.aiBotReady(ctx, actor.Account, *line) {
			line.Ready = false
			line.Reason = "Verifica la conexión en Dispositivos"
		}
		for j := range state.Bots {
			if p := state.Bots[j].Publication; p != nil && p.DeviceID == line.DeviceID && !line.Ready {
				p.Ready = false
			}
		}
	}
	return state, nil
}

func (s *Server) aiBotOverview(c *fiber.Ctx) error {
	state, err := s.aiBotState(c.Context(), aiActor(c))
	if err != nil {
		return aiFailure(c, err)
	}
	_, cipherErr := s.cloudTokenCipher()
	return c.JSON(fiber.Map{"success": true, "account_id": aiActor(c).Account, "state": state,
		"model": aibot.Model, "models": domain.AIBotModels(), "encryption_ready": cipherErr == nil,
		"account_limit": state.Limits.AccountDaily, "trial_limit": state.Limits.PrivateDaily,
		"limits": state.Limits, "max_bots": domain.AIBotMaxBots})
}

func (s *Server) setAIBotLimits(c *fiber.Ctx) error {
	var in struct {
		domain.AIBotLimits
		Agent     *domain.AIPublicationLimit `json:"agent"`
		Confirmed bool                       `json:"confirmed"`
	}
	// Revision zero is a real first configuration. Missing or null must
	// not be interpreted as approval of the first write.
	in.Revision = -1
	if !aiJSON(c, &in, 2048) || !in.Confirmed || !in.Valid(in.Agent) {
		return aiBad(c, 400, "Confirma límites enteros de 1 a 100000 por día y de 1 a 1000 por intervalo. Respeta los máximos de la cuenta.")
	}
	actor := aiActor(c)
	if err := s.repos.Bot.SetAILimits(c.Context(), actor, in.AIBotLimits, in.Agent); err != nil {
		return aiFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "account_id": actor.Account})
}

func (s *Server) aiBotKey(c *fiber.Ctx) error {
	var in struct {
		Key       string `json:"key"`
		Revision  *int64 `json:"key_revision"`
		Confirmed bool   `json:"confirmed"`
	}
	if !aiJSON(c, &in, 2048) || in.Revision == nil || *in.Revision < 0 || !in.Confirmed {
		return aiBad(c, 400, "Confirma el cambio de clave de esta cuenta.")
	}
	actor := aiActor(c)
	var ciphertext []byte
	if c.Method() == fiber.MethodPut {
		in.Key = strings.TrimSpace(in.Key)
		if !domain.ValidAIBotKey(in.Key) {
			return aiBad(c, 400, "Introduce una clave de API válida de OpenAI.")
		}
		cipher, err := s.cloudTokenCipher()
		if err != nil {
			return aiBad(c, 503, "El servidor todavía no tiene habilitado el cifrado de credenciales.")
		}
		ciphertext, err = cipher.Seal(in.Key, aiKeyAAD(actor.Account))
		if err != nil {
			return aiFailure(c, err)
		}
	} else if in.Key != "" {
		return aiBad(c, 400, "No incluyas una clave al desconectar.")
	}
	if err := s.repos.Bot.ReplaceAIKey(c.Context(), actor, *in.Revision, ciphertext); err != nil {
		return aiFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true})
}

type aiVersion struct {
	Revision      int64      `json:"revision"`
	KeyRevision   int64      `json:"key_revision"`
	PublicationID *uuid.UUID `json:"publication_id"`
}

func (v aiVersion) change(c *fiber.Ctx) (repository.AIBotChange, bool) {
	change := repository.AIBotChange{Revision: v.Revision, KeyRevision: v.KeyRevision, PublicationID: v.PublicationID}
	var err error
	change.ID, err = uuid.Parse(c.Params("id"))
	return change, err == nil && change.ID != uuid.Nil && change.Revision > 0
}

func (s *Server) saveAIBot(c *fiber.Ctx) error {
	var in struct {
		aiVersion
		Profile domain.AIBotProfile `json:"profile"`
	}
	if !aiJSON(c, &in, aiBotProfileBodyLimit) {
		return aiBad(c, 400, "Revisa los campos del asistente.")
	}
	change, valid := in.change(c)
	if c.Method() == fiber.MethodPut && !valid {
		return aiBad(c, 400, "Identificador o versión no válidos.")
	}
	// A form that omits the pinned style can retain the draft's inherited
	// tone. Only the repository can resolve that style under the write lock.
	if c.Method() != fiber.MethodPut || !in.Profile.NeedsPinnedVoice() {
		if err := in.Profile.Validate(false); err != nil {
			return aiBad(c, 400, err.Error())
		}
	}
	if c.Method() == fiber.MethodPut {
		// Legacy clients lack memory_enabled. An explicit false must still
		// disable the feature; omission preserves the saved choice.
		var raw struct{ Profile map[string]json.RawMessage }
		if err := json.Unmarshal(c.Body(), &raw); err != nil {
			return aiBad(c, 400, "Revisa la configuración del agente.")
		}
		_, present := raw.Profile["memory_enabled"]
		change.KeepMemoryEnabled = !present
	}
	id, err := s.repos.Bot.SaveAIProfile(c.Context(), aiActor(c), change, in.Profile)
	if err != nil {
		return aiFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "bot_id": id})
}

func (s *Server) deleteAIBot(c *fiber.Ctx) error {
	var in aiVersion
	if !aiJSON(c, &in, 512) {
		return aiBad(c, 400, "Falta la versión del asistente.")
	}
	change, valid := in.change(c)
	if !valid {
		return aiBad(c, 400, "Asistente no válido.")
	}
	if err := s.repos.Bot.DeleteAIProfile(c.Context(), aiActor(c), change); err != nil {
		return aiFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true})
}

func (s *Server) pauseAIBot(c *fiber.Ctx) error {
	var in aiVersion
	if !aiJSON(c, &in, 512) {
		return aiBad(c, 400, "Falta la versión de la publicación.")
	}
	change, valid := in.change(c)
	if !valid || change.PublicationID == nil {
		return aiBad(c, 400, "Publicación no válida.")
	}
	if err := s.repos.Bot.PauseAI(c.Context(), aiActor(c), change); err != nil {
		return aiFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true})
}

func (s *Server) activateAIBot(c *fiber.Ctx) error {
	var in struct {
		aiVersion
		LimitsRevision int64                  `json:"limits_revision"`
		Settings       domain.AIBotActivation `json:"settings"`
	}
	if !aiJSON(c, &in, 2048) || !in.Settings.Valid() || in.LimitsRevision < 0 {
		return aiBad(c, 400, "Confirma la línea, los destinatarios y el límite diario.")
	}
	change, valid := in.change(c)
	change.LimitsRevision = in.LimitsRevision
	if !valid {
		return aiBad(c, 400, "Asistente no válido.")
	}
	actor := aiActor(c)
	if _, err := s.cloudTokenCipher(); err != nil {
		return aiBad(c, 503, "El cifrado de credenciales no está disponible.")
	}
	view, err := s.aiBotState(c.Context(), actor)
	if err != nil {
		return aiFailure(c, err)
	}
	for _, line := range view.Lines {
		if line.DeviceID != in.Settings.DeviceID || !line.Ready {
			continue
		}
		if line.Provider == domain.DeviceProviderWhatsAppCloudAPI {
			if _, err = s.loadCloudAccessToken(c.Context(), actor.Account, line.DeviceID); err != nil {
				return aiFailure(c, repository.ErrAIBotLine)
			}
		}
		if err = s.repos.Bot.ActivateAI(c.Context(), actor, change, in.Settings, line); err != nil {
			return aiFailure(c, err)
		}
		return c.JSON(fiber.Map{"success": true})
	}
	return aiFailure(c, repository.ErrAIBotLine)
}

func (s *Server) testAIBot(respond aiBotResponder) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var in struct {
			aiVersion
			Question             string             `json:"question"`
			History              []domain.AIBotTurn `json:"history"`
			AwaitingConfirmation bool               `json:"awaiting_confirmation"`
			ConfirmationToken    string             `json:"confirmation_token"`
			ConversationToken    string             `json:"conversation_token"`
			PhoneState           string             `json:"phone_state"`
			KnowledgeVersion     string             `json:"knowledge_version"`
			QualityCase          bool               `json:"quality_case"`
		}
		// Bound the trial transcript before parsing or reserving budget. This
		// includes JSON escaping and the private continuation envelope.
		const trialBodyLimit = (96 << 10) + 6*aibot.MaxHistoryTurns*(aibot.MaxHistoryQuestion+aibot.MaxHistoryAnswer)
		if !aiJSON(c, &in, trialBodyLimit) || len(in.History) > aibot.MaxHistoryTurns {
			return aiBad(c, 400, "Conversación de prueba no válida.")
		}
		change, valid := in.change(c)
		in.Question = strings.TrimSpace(in.Question)
		if in.QualityCase {
			if len(in.History) != 0 || in.AwaitingConfirmation || in.ConfirmationToken != "" || in.KnowledgeVersion != "" || in.ConversationToken != "" || in.PhoneState != "" {
				return aiBad(c, 400, "Prueba el caso con una sola pregunta, sin historial.")
			}
			question, err := repository.NormalizeAIQualityQuestion(in.Question)
			if err != nil {
				return aiBad(c, 400, err.Error())
			}
			in.Question = question
		}
		if !valid || in.Question == "" || !domain.SafeAIBotText(in.Question, domain.AIBotMaxMessage) {
			return aiBad(c, 400, "Indica una pregunta de hasta 2000 caracteres sin incluir claves.")
		}
		for _, turn := range in.History {
			if turn.Day != "" || !domain.SafeAIBotText(turn.Question, aibot.MaxHistoryQuestion) || !domain.SafeAIBotText(turn.Answer, aibot.MaxHistoryAnswer) {
				return aiBad(c, 400, "Reinicia la conversación de prueba.")
			}
		}
		cipher, err := s.cloudTokenCipher()
		if err != nil {
			return aiBad(c, 503, "El cifrado de credenciales no está disponible.")
		}
		actor := aiActor(c)
		scope := trialSessionScope(c, aiTrialScope(actor, change))
		conversation, err := readTrialContext(cipher, trialContextScope(scope), in.ConversationToken, in.PhoneState, time.Now())
		if err != nil {
			return aiBad(c, 409, "El ensayo ya no está vigente. Reinicia la prueba para continuar.")
		}
		pending := in.AwaitingConfirmation && validTrialConfirmation(cipher, scope, in.ConfirmationToken, time.Now())
		if domain.AIBotHandoffNeeded(in.Question) {
			profile, err := s.repos.Bot.AITrialHandoffProfile(c.Context(), actor, change)
			if err != nil {
				return aiFailure(c, err)
			}
			if local, ok := profile.LocalHandoff(in.Question, in.AwaitingConfirmation); ok {
				// Trial-only state is never passed to live chat, charged against
				// the OpenAI budget or counted as a successful model test.
				conversation.Question = ""
				return aiTrialResponse(c, cipher, scope, local, true, "", in.QualityCase, &conversation)
			}
		}
		trial, err := s.repos.Bot.ReserveAITrial(c.Context(), actor, change)
		if err != nil {
			return aiFailure(c, err)
		}
		key, err := cipher.Open(trial.Ciphertext, aiKeyAAD(actor.Account))
		var answer domain.AIBotReply
		if err == nil {
			ctx, cancel := context.WithTimeout(c.Context(), 21*time.Second)
			if in.KnowledgeVersion != trial.KnowledgeVersion {
				in.History = nil
			}
			trial.Profile.RuntimeOfferPending = pending
			conversation.prepare(trial, in.Question)
			recent, summary := aibot.CompactHistory(trial.Profile, in.Question, in.History)
			trial.Profile.RuntimeConversation.Summary = summary
			answer, err = respond(ctx, key, trial.Profile, in.Question, recent)
			cancel()
			if err == nil && ((!answer.Handoff && !answer.AwaitingConfirmation && answer.Consent == "" && answer.Observation.Proposal == "" && strings.TrimSpace(answer.Text) == "") ||
				!domain.SafeAIBotText(answer.Text, domain.AIBotMaxReply) || strings.Contains(answer.Text, key)) {
				err = aibot.ErrUnsafe
			}
			if err == nil {
				plan := aibot.ResolveTurn(trial.Profile, answer, in.Question)
				answer = aibot.Present(trial.Profile, plan.Reply, answer.Observation.Neutral)
				conversation.advance(plan, answer)
			}
		} else {
			err = errors.New("credential unavailable")
		}
		complete := s.repos.Bot.CompleteAITrial
		if in.QualityCase {
			complete = s.repos.Bot.CompleteAIComparison
		}
		if finalErr := complete(c.Context(), actor, change, trial.Run, answer, err); finalErr != nil {
			return aiFailure(c, finalErr)
		}
		if err != nil {
			return aiFailure(c, err)
		}
		return aiTrialResponse(c, cipher, scope, answer, false, trial.KnowledgeVersion, in.QualityCase, &conversation)
	}
}

func (s *Server) getAIBotConversation(c *fiber.Ctx) error {
	id, err := uuid.Parse(c.Query("chat_id"))
	if err != nil || id == uuid.Nil {
		return aiBad(c, 400, "Selecciona un chat válido.")
	}
	actor := aiActor(c)
	ctx, cancel := context.WithTimeout(c.Context(), 5*time.Second)
	defer cancel()
	row, err := s.repos.Bot.AIConversation(ctx, actor, id)
	if err != nil {
		return aiFailure(c, err)
	}
	if row != nil && row.State == "automatic" && row.Suggestions && !row.Processing {
		cipher, err := s.cloudTokenCipher()
		if err != nil {
			return aiFailure(c, err)
		}
		if err = s.repos.Bot.AttachAISuggestion(ctx, cipher, actor, row); err != nil {
			return aiFailure(c, err)
		}
	}
	return c.JSON(fiber.Map{"success": true, "account_id": actor.Account, "conversation": row})
}

func (s *Server) listAIBotConversations(c *fiber.Ctx) error {
	var in struct {
		repository.AgentConversationFilter
		Publication uuid.UUID `json:"publication_id"`
		Phone       string    `json:"phone"`
	}
	id, err := uuid.Parse(c.Params("id"))
	if err != nil || id == uuid.Nil || !aiJSON(c, &in, 1024) || !in.Valid() || (in.Phone != "" && in.Search != "") || in.Publication == uuid.Nil || (in.Phone != "" && !domain.ValidAIBotPhone(in.Phone)) {
		return aiBad(c, 400, "Revisa la búsqueda, la línea y el estado de las conversaciones.")
	}
	actor := aiActor(c)
	ctx, cancel := context.WithTimeout(c.Context(), 5*time.Second)
	defer cancel()
	rows, next, err := s.repos.Bot.SearchAIConversations(ctx, actor, id, in.Publication, in.Phone, in.AgentConversationFilter)
	if err != nil {
		return aiFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "account_id": actor.Account, "publication_id": in.Publication, "conversations": rows, "next_cursor": next, "server_time": time.Now().UTC()})
}

func (s *Server) controlAIBotConversation(c *fiber.Ctx) error {
	var in struct {
		Publication uuid.UUID `json:"publication_id"`
		Version     string    `json:"version"`
		Action      string    `json:"action"`
		Confirmed   bool      `json:"confirmed"`
	}
	id, err := uuid.Parse(c.Params("id"))
	chat, e := uuid.Parse(c.Params("chat"))
	if err != nil || e != nil || id == uuid.Nil || chat == uuid.Nil || !aiJSON(c, &in, 512) || in.Publication == uuid.Nil ||
		len(in.Version) != 64 || strings.Trim(in.Version, "0123456789abcdef") != "" || (in.Action != "takeover" && in.Action != "resume" && in.Action != "suggest") || !in.Confirmed {
		return aiBad(c, 400, "Confirma la acción para esta conversación.")
	}
	actor := aiActor(c)
	ctx, cancel := context.WithTimeout(c.Context(), 8*time.Second)
	defer cancel()
	if err = s.repos.Bot.SetAIConversationMode(ctx, actor, id, in.Publication, chat, in.Version, in.Action == "takeover", in.Action == "suggest"); err != nil {
		return aiFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "account_id": actor.Account, "publication_id": in.Publication})
}
