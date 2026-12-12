package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

const (
	botAIHistoryLimit = 12
	botAIConfirmTTL   = 30 * time.Minute
)

// All state here belongs to one conversation. Only messages exchanged with
// this bot are sent as history; notes, CRM fields and human chats stay private.
type botAIMemory struct {
	ProfileSources []uuid.UUID         `json:"profile_sources,omitempty"`
	ContactID      uuid.UUID           `json:"-"`
	Summary        string              `json:"summary,omitempty"`
	Registration   *botAIConfirmation  `json:"registration,omitempty"`
	Change         *botAIProfileChange `json:"change,omitempty"`
	SecondReminder bool                `json:"second_reminder,omitempty"`
	PreviewProfile botAIProfile        `json:"-"`
	Catalog        string              `json:"catalog,omitempty"`
	Sources        []uuid.UUID         `json:"sources,omitempty"`
	Messages       []BotAIMessage      `json:"-"` // hydrate only live, non-revoked messages
	Pending        *botAIConfirmation  `json:"pending,omitempty"`
	FollowupEvent  *uuid.UUID          `json:"followup_event,omitempty"`
}

type botAIConfirmation struct {
	EventID   uuid.UUID  `json:"event_id"`
	SessionID *uuid.UUID `json:"session_id,omitempty"`
	ExpiresAt time.Time  `json:"expires_at"`
}

type botAIPlan struct {
	Reply       string `json:"reply"`
	Action      string `json:"action"`
	Detail      string `json:"detail"`
	Summary     string `json:"-"`
	card        *domain.EventBotCard
	sessionID   *uuid.UUID
	contact     BotAIContactData
	change      *botAIProfileChange
	registering bool
	followup    string
}

func botAICatalogKey(cards []domain.EventBotCard) string {
	h := sha256.New()
	enc := json.NewEncoder(h)
	for _, card := range cards {
		_ = enc.Encode(card)
		_ = enc.Encode(card.Revision)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func botAIAppend(history []BotAIMessage, role, text string) []BotAIMessage {
	body := strings.TrimSpace(text)
	if body == "" {
		return history
	}
	history = append(history, BotAIMessage{Role: role, Content: body})
	if len(history) > botAIHistoryLimit {
		return history[len(history)-botAIHistoryLimit:]
	}
	return history
}

func botAIWords(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	v = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u").Replace(v)
	return strings.Join(strings.FieldsFunc(v, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(",.¡!;", r)
	}), " ")
}

func botAIExplicitYes(body string) bool {
	switch botAIWords(body) {
	case "si", "confirmo", "si confirmo", "si por favor", "si confirmo por favor", "si inscribeme", "si registrame", "confirmo mi inscripcion", "si confirmo mi inscripcion":
		return true
	}
	return false
}

// A global block is stronger than declining an event. The model alone never
// has authority to suppress a contact. Unclear requests go to human review.
func botAIExplicitStop(body string) bool {
	words := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(botAIWords(body), "por favor "), " por favor"))
	switch words {
	case "stop", "no contactar", "no me escribas", "no me escribas mas", "no me escriban", "no me escriban mas",
		"no me contactes", "no me contacten", "no me contactes mas", "no me contacten mas", "no quiero recibir mensajes",
		"no quiero recibir mas mensajes", "no me envies mas mensajes", "no me envien mas mensajes", "dejen de escribirme", "deja de escribirme",
		"no me manden mas mensajes", "no me mandes mas mensajes", "no deseo recibir mas mensajes", "deseo dejar de recibir mensajes":
		return true
	}
	return false
}

func botAICard(cards []domain.EventBotCard, id uuid.UUID) *domain.EventBotCard {
	for i := range cards {
		if cards[i].EventID == id {
			return &cards[i]
		}
	}
	return nil
}

// Build consent copy from current trusted fields rather than free-form model
// output. In particular, a single option and a whole series differ.
func botAISelection(card *domain.EventBotCard, slotID *uuid.UUID) (string, bool) {
	if card == nil || !card.CanRegister || len(card.Sessions) == 0 {
		return "", false
	}
	loc, err := time.LoadLocation(card.Timezone)
	if err != nil {
		return "", false
	}
	var dates []string
	for _, session := range card.Sessions {
		if card.ScheduleMode == "choice" && (slotID == nil || *slotID != session.ID) {
			continue
		}
		if !session.Available {
			return "", false
		}
		start := session.StartsAt.In(loc)
		date := start.Format("02/01/2006 15:04")
		if session.EndsAt != nil {
			end := session.EndsAt.In(loc)
			if start.Year() == end.Year() && start.YearDay() == end.YearDay() {
				date += " a " + end.Format("15:04")
			} else {
				date += " al " + end.Format("02/01/2006 15:04")
			}
		}
		if label := strings.TrimSpace(session.Label); label != "" {
			date += " (" + label + ")"
		}
		dates = append(dates, date)
	}
	if len(dates) == 0 {
		return "", false
	}
	desc := "«" + card.Name + "»"
	if card.ScheduleMode == "series" {
		desc += " (todas las sesiones)"
	}
	desc += " · " + strings.Join(dates, ", ") + " · " + card.Timezone
	if card.Price != "" {
		desc += " · " + card.Price
	}
	return desc, len([]rune(desc)) <= 3500
}

func botAIQuestion(desc string) string {
	return "¿Confirmas tu inscripción en " + desc + "? Responde «Sí, confirmo» para registrarte."
}

func botAIReview(reason string) botAIPlan {
	return botAIPlan{Action: "review", Detail: reason}
}

func botAIUnavailable() botAIPlan {
	return botAIPlan{Action: "answer", Reply: "No puedo asegurar esa disponibilidad ahora. ¿Quieres consultar otra fecha o hablar con el equipo?", Detail: "Sin inscripción. Es necesario comprobar la disponibilidad."}
}

func botAIIntent(d BotAIDecision, cards []domain.EventBotCard) botAIPlan {
	if d.Contact.ThirdParty {
		d.Action = "handoff"
	}
	p := botAIPlan{Action: d.Action, Reply: strings.TrimSpace(d.Reply), Summary: d.Summary, contact: d.Contact, followup: d.Followup}
	if d.Action == "inquiry" {
		d.Action = "answer"
		p.Action = "answer"
	}
	switch d.Action {
	case "ignore":
		return botAIPlan{Action: "ignore", Detail: "Fuera de los temas del bot. El chat quedaría sin respuesta automática."}
	case "review", "opt_out":
		return botAIReview("Se pausaría el bot para que una persona revise la conversación.")
	case "handoff":
		return botAIPlan{Action: "handoff", Reply: "Voy a dejar tu consulta al equipo para que pueda ayudarte personalmente.", Detail: "El chat pasaría al equipo y se pausarían las respuestas automáticas."}
	case "answer", "interested", "evaluating", "declined", "register":
	default:
		return botAIReview("La respuesta requiere revisión humana.")
	}
	if d.EventID != "" {
		id, err := uuid.Parse(d.EventID)
		if err != nil {
			return botAIUnavailable()
		}
		p.card = botAICard(cards, id)
		if p.card == nil {
			return botAIUnavailable()
		}
	}
	if p.card == nil && d.Action != "answer" {
		return botAIUnavailable()
	}
	if d.Action != "register" {
		// A provider can suggest conversational copy, never a receipt.
		words := botAIWords(p.Reply)
		for _, claim := range []string{"inscripcion confirmada", "inscripcion esta confirmada", "inscripcion ha sido confirmada", "quedaste inscrit", "ya estas inscrit", "ya estas registrad", "te he inscrito", "te he registrado", "reserva confirmada", "cupo reservado", "your registration is confirmed", "you are registered"} {
			if strings.Contains(words, claim) {
				return botAIReview("Se requiere revisión antes de comunicar una inscripción.")
			}
		}
	}
	switch d.Action {
	case "register":
		if p.card.ScheduleMode == "choice" {
			id, err := uuid.Parse(d.SessionID)
			if err != nil {
				p.Action = "interested"
				p.Reply = "¿Qué fecha prefieres para «" + p.card.Name + "»?"
				p.Detail = "El contacto quedaría interesado. Aún debe elegir un turno."
				return p
			}
			p.sessionID = &id
		}
		desc, ok := botAISelection(p.card, p.sessionID)
		if !ok {
			return botAIUnavailable()
		}
		p.Action = "confirm"
		p.Reply = botAIQuestion(desc)
		p.Detail = "Se pediría confirmación para " + p.card.Name + ". Aún no hay inscripción."
	case "interested":
		p.Detail = "Se anotaría interés en " + p.card.Name + ", sin ocupar una plaza."
	case "evaluating":
		p.Detail = "En evaluación para " + p.card.Name + "."
	case "declined":
		p.Detail = "Sin interés en " + p.card.Name + ". Se detendría su seguimiento."
	case "answer":
		p.Detail = "Respuesta informativa. No se inscribiría a nadie."
	}
	if p.Reply == "" || len([]rune(p.Reply)) > 4096 {
		return botAIReview("El equipo debería revisar la respuesta antes de enviarla.")
	}
	return p
}

// Returning a confirmed plan is not itself confirmation. The caller must
// commit the registration before using its reply. No provider action can
// author this plan, even if a message contains an instruction to do so.
func botAIPendingReply(memory botAIMemory, body string, cards []domain.EventBotCard, now time.Time) (botAIPlan, bool) {
	if botAIExplicitStop(body) {
		return botAIPlan{Action: "opt_out", Detail: "Se marcaría No contactar y se cancelarían los seguimientos."}, true
	}
	pending := memory.Pending
	if pending == nil || !botAIExplicitYes(body) {
		return botAIPlan{}, false
	}
	card := botAICard(cards, pending.EventID)
	desc, ok := botAISelection(card, pending.SessionID)
	if !ok || len(memory.Messages) == 0 || !now.Before(pending.ExpiresAt) || memory.Catalog != botAICatalogKey(cards) {
		return botAIUnavailable(), true
	}
	last := memory.Messages[len(memory.Messages)-1]
	if last.Role != "assistant" || last.Content != botAIQuestion(desc) {
		return botAIUnavailable(), true
	}
	return botAIPlan{Action: "confirmed", Reply: "¡Listo! Tu inscripción está confirmada para " + desc + ".", Detail: "Se confirmaría tu inscripción en " + card.Name + ".", Summary: "Confirmó su inscripción.", card: card, sessionID: pending.SessionID}, true
}

func (s *Server) planBotAITurn(ctx context.Context, cfg *botAIConfig, cards []domain.EventBotCard, memory botAIMemory, body string) (botAIPlan, error) {
	if botAIThirdParty(body) {
		return botAIIntent(BotAIDecision{Action: "handoff"}, nil), nil
	}
	if memory.Change != nil && botAIExplicitYes(body) {
		switch botAIWords(body) {
		case "si", "confirmo", "si confirmo", "si por favor", "si confirmo por favor":
			return botAIChangeReply(memory, cards, time.Now()), nil
		default:
			return botAIPlan{Action: "answer", Reply: "La inscripción y la actualización de datos se confirman por separado. ¿Qué dato deseas actualizar?"}, nil
		}
	}
	if p, done := botAIPendingReply(memory, body, cards, time.Now()); done {
		return p, nil
	}
	for i, id := range memory.Sources {
		if 2*i < len(memory.Messages) && slices.Contains(memory.ProfileSources, id) {
			memory.Messages[2*i].Content = "Compartió datos para su ficha."
		}
	}
	input, err := s.prepareBotAIInput(ctx, cfg, cards, memory, body)
	if err != nil {
		return botAIPlan{}, err
	}
	reg := memory.Registration
	if reg != nil && time.Now().Before(reg.ExpiresAt) && botAICard(input.Events, reg.EventID) != nil {
		input.Context += "\nInscripción propia en curso para el evento " + reg.EventID.String() + ". Si aporta datos, usa register para ese evento. Clarín pedirá los que falten."
		if reg.SessionID != nil {
			input.Context += " Turno elegido " + reg.SessionID.String() + "."
		}
	} else {
		reg = nil
	}
	d, err := s.decideBotAI(ctx, cfg.AccountID, input)
	if err != nil {
		return botAIPlan{}, err
	}
	if reg != nil && d.Contact != (BotAIContactData{}) && (d.EventID == "" || d.EventID == reg.EventID.String()) &&
		(d.Action == "register" || d.Action == "answer" || d.Action == "interested") {
		d.Action, d.EventID = "register", reg.EventID.String()
		if d.SessionID == "" && reg.SessionID != nil {
			d.SessionID = reg.SessionID.String()
		}
	}
	d.Followup = botAIFollowupRequest(body, d.Followup)
	return botAIIntent(d, input.Events), nil
}
