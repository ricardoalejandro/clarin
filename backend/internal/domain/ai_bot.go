package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	AIBotMaxMessage         = 2000
	AIBotMaxReply           = 1200
	AIBotMaxDaily           = 100000
	AIBotMaxRate            = 1000
	AIBotAccountDaily       = 1000
	AIBotTrialsDaily        = 1000
	AIBotMaxBots            = 20
	AIBotMaxInstructions    = 20
	AIBotMaxInstructionText = 1000
	AIBotMaxInstructionSum  = 8000
	DefaultAIBotModel       = "gpt-6-luna"
)

// Only models with a tested Responses contract and a bounded inference budget.
func AIBotModels() []string {
	return []string{DefaultAIBotModel, "gpt-6.1-terra", "gpt-6.2-sol", "gpt-6.3-astra"}
}

type AIBotInstruction struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Disabled bool   `json:"disabled,omitempty"`
}

func (i AIBotInstruction) NormalizedText() string {
	return strings.ToLower(strings.Join(strings.Fields(i.Text), " "))
}

type AIBotInstructions []AIBotInstruction

// A missing list is a legacy update. Reject null lists and null flags:
// encoding/json otherwise silently turns a null disabled flag into false.
func (list *AIBotInstructions) UnmarshalJSON(data []byte) error {
	var rows []struct {
		ID       string          `json:"id"`
		Text     string          `json:"text"`
		Disabled json.RawMessage `json:"disabled"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if !utf8.Valid(data) || decoder.Decode(&rows) != nil || rows == nil {
		return errors.New("Revisa la lista de instrucciones.")
	}
	next := make(AIBotInstructions, len(rows))
	for i, row := range rows {
		next[i] = AIBotInstruction{ID: row.ID, Text: row.Text}
		switch string(row.Disabled) {
		case "", "false":
		case "true":
			next[i].Disabled = true
		default:
			return errors.New("Revisa el estado de las instrucciones.")
		}
	}
	*list = next
	return nil
}

type AIBotProfile struct {
	FollowUp            AIFollowSettings   `json:"follow_up,omitzero"`
	ConversationContext AIContextLimits    `json:"conversation_context,omitzero"`
	Voice               string             `json:"voice,omitempty"`
	RequestPolicy       *AIRequestPolicy   `json:"request_policy,omitempty"`
	KnowledgeEntries    []AIKnowledgeEntry `json:"knowledge_entries,omitzero"`
	Sessions            []AIAgentSession   `json:"sessions,omitzero"`
	// Private, scoped snapshots used for a single generation. Never part of
	// drafts, public previews, exports or user-editable JSON.
	RuntimeConversation AIConversationContext `json:"-"`
	RuntimeOfferPending bool                  `json:"-"`
	HandoffMode         string                `json:"handoff_mode,omitempty"`
	HandoffPrompt       string                `json:"handoff_prompt"`
	HandoffNotice       string                `json:"handoff_notice"`
	Avatar              string                `json:"avatar,omitempty"`
	MemoryEnabled       bool                  `json:"memory_enabled"`
	EventIDs            []string              `json:"event_ids,omitzero"`
	Articles            []AIAgentArticle      `json:"articles,omitzero"`
	Dialogues           []AIAgentDialogue     `json:"dialogues,omitzero"`
	RuntimeImageIDs     []string              `json:"-"`
	RuntimeKnowledge    string                `json:"-"`
	RuntimePreferences  string                `json:"-"`
	Model               string                `json:"model,omitempty"`
	Name                string                `json:"name"`
	Tone                string                `json:"tone"`
	Personality         string                `json:"personality"`
	Topics              string                `json:"topics"`
	Boundaries          string                `json:"boundaries"`
	Knowledge           string                `json:"knowledge"`
	Examples            string                `json:"examples"`
	// Omission preserves existing rows on a legacy update. An explicit [] clears them.
	Instructions AIBotInstructions `json:"instructions,omitzero"`
}

func (p AIBotProfile) Clone() AIBotProfile {
	p.RuntimeConversation = p.RuntimeConversation.Clone()
	p.RequestPolicy = p.RequestPolicy.Clone()
	p.KnowledgeEntries = slices.Clone(p.KnowledgeEntries)
	p.Sessions = slices.Clone(p.Sessions)
	p.Articles = slices.Clone(p.Articles)
	p.EventIDs = slices.Clone(p.EventIDs)
	p.Dialogues = slices.Clone(p.Dialogues)
	p.Instructions = slices.Clone(p.Instructions)
	return p
}

func (p AIBotProfile) Equal(other AIBotProfile) bool {
	return p.FollowUp == other.FollowUp && p.ContextLimits() == other.ContextLimits() && p.Voice == other.Voice && p.RequestPolicy.Equal(other.RequestPolicy) &&
		slices.Equal(p.KnowledgeEntries, other.KnowledgeEntries) && slices.Equal(p.Sessions, other.Sessions) &&
		p.Avatar == other.Avatar && p.MemoryEnabled == other.MemoryEnabled && slices.Equal(p.Articles, other.Articles) &&
		slices.Equal(p.EventIDs, other.EventIDs) && slices.Equal(p.Dialogues, other.Dialogues) && p.Model == other.Model && p.Name == other.Name && p.Tone == other.Tone &&
		p.Personality == other.Personality && p.Topics == other.Topics &&
		p.HandoffMode == other.HandoffMode && p.HandoffPrompt == other.HandoffPrompt && p.HandoffNotice == other.HandoffNotice &&
		p.Boundaries == other.Boundaries && p.Knowledge == other.Knowledge &&
		p.Examples == other.Examples && slices.Equal(p.Instructions, other.Instructions)
}

// Profiles written before model selection always run with their original model.
func (p AIBotProfile) EffectiveModel() string {
	if p.Model == "" {
		return DefaultAIBotModel
	}
	return p.Model
}

type AIBotPublication struct {
	AllowPrivateIDs bool      `json:"allow_private_ids,omitempty"`
	Model           string    `json:"model"`
	ID              uuid.UUID `json:"id"`
	Name            string    `json:"name"`
	Revision        int64     `json:"revision"`
	Active          bool      `json:"active"`
	DeviceID        uuid.UUID `json:"device_id"`
	Provider        string    `json:"provider"`
	Phone           string    `json:"phone"`
	Audience        string    `json:"audience"`
	PilotPhones     []string  `json:"pilot_phones"`
	DailyLimit      int       `json:"daily_limit"`
	Ready           bool      `json:"ready"`
	ActivatedAt     time.Time `json:"activated_at"`
}

type AIBot struct {
	ID          uuid.UUID         `json:"id"`
	Profile     AIBotProfile      `json:"profile"`
	Revision    int64             `json:"revision"`
	Tested      bool              `json:"tested"`
	UpdatedAt   time.Time         `json:"updated_at"`
	Publication *AIBotPublication `json:"publication"`
	Usage       AIBotUsage        `json:"usage"`
}

type AIBotUsage struct {
	Requests  int        `json:"requests"`
	Sent      int        `json:"sent"`
	Handoffs  int        `json:"handoffs"`
	Incidents int        `json:"incidents"`
	LastState string     `json:"last_state"`
	LastAt    *time.Time `json:"last_at"`
}

type AIBotLine struct {
	DeviceID uuid.UUID `json:"device_id"`
	Name     string    `json:"name"`
	Provider string    `json:"provider"`
	Phone    string    `json:"phone"`
	Ready    bool      `json:"ready"`
	Reason   string    `json:"reason,omitempty"`
	// A current QR companion epoch or Cloud number ID, never client-supplied.
	Binding     string     `json:"-"`
	Session     string     `json:"-"`
	Generation  string     `json:"-"`
	ActiveBotID *uuid.UUID `json:"active_bot_id,omitempty"`
}

type AIBotActivation struct {
	AllowPrivateIDs bool      `json:"allow_private_ids,omitempty"`
	DeviceID        uuid.UUID `json:"device_id"`
	Provider        string    `json:"provider"`
	Phone           string    `json:"phone"`
	Audience        string    `json:"audience"`
	PilotPhones     []string  `json:"pilot_phones"`
	DailyLimit      int       `json:"daily_limit"`
	Confirmed       bool      `json:"confirmed"`
}

type AIBotTurn struct {
	// Only for earlier calendar days. Assigned by the server in Lima time.
	Day      string `json:"day,omitempty"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

type AIBotReply struct {
	// Canonical, immutable observations. Parsed separately from the
	// comparable message. Cleared before consent verification or sending.
	Observation AIObservation `json:"-"`
	// Ephemeral, structured observations. Only a verified pending offer can
	// make them actionable. Never persist or return the echoed customer text.
	Consent              string `json:"-"`
	Evidence             string `json:"-"`
	Clarification        bool   `json:"-"`
	ReplyFallback        string `json:"-"`
	MediaIndex           int    `json:"-"`
	ImageID              string `json:"image_id,omitempty"`
	HandoffReason        string `json:"handoff_reason,omitempty"`
	AwaitingConfirmation bool   `json:"awaiting_confirmation,omitempty"`
	Text                 string `json:"text"`
	Handoff              bool   `json:"handoff"`
}

var (
	aiBotPhone  = regexp.MustCompile(`^[1-9][0-9]{6,14}$`)
	aiBotSecret = regexp.MustCompile(`(?i)(sk-[a-z0-9_-]{14,}|EAA[a-z0-9_-]{28,}|(?:access_token|api[_-]?key|client_secret|appsecret_proof)[ \t]*[:=][ \t]*[a-z0-9_./+-]{8,}|bearer[ \t]+[a-z0-9_./+-]{14,})`)
	aiBotKey    = regexp.MustCompile(`^sk-[a-zA-Z0-9_-]{16,509}$`)
	// A stop command has a lasting effect. "baja" inside an ordinary
	// sentence (a floor, a season or a price) is not a command.
	aiBotStopCommand = regexp.MustCompile(`(?i)(?:^|[\n\r.!?;,¡¿:])[^\pL\pN\r\n]*(?:(?:por favor|porfa|please)\s+)?(?:baja|stop|unsubscribe)(?:[ \t]+(?:por favor|porfa|please|gracias|ahora|ya))?[^\pL\pN\r\n]*(?:$|[\n\r.!?;,:])`)
	aiBotOptOut      = regexp.MustCompile(`(?i)(^|[^\pL\pN])(?:stop|unsubscribe|` +
		`(?:dar(?:me|nos|lo|la|se)?|d[eé]n?me|dad?me|quiero|deseo|solicito)\s+(?:la\s+|de\s+)?baja|b[aá]ja(?:me|nos)|` +
		`no\s+me\s+(?:escriba[ns]?|contacte[ns]?|env[ií]e[ns]?)|no\s+(?:quiero|deseo)\s+(?:m[aá]s\s+)?(?:mensajes|recibir)|` +
		`cancelar\s+(?:mi\s+|la\s+)?suscripci[oó]n)([^\pL\pN]|$)`)
)

func ValidAIBotKey(key string) bool     { return aiBotKey.MatchString(key) }
func ValidAIBotPhone(phone string) bool { return aiBotPhone.MatchString(phone) }

func SafeAIBotText(s string, limit int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= limit &&
		!aiBotSecret.MatchString(s) && !wrappedAISecret(s) && strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsControl(r) && r != '\t' && r != '\r' && r != '\n'
	}) < 0
}

// A credential pasted across lines or a burst of messages must not
// leave the server through either the current turn or earlier context.
func wrappedAISecret(s string) bool {
	if !strings.ContainsAny(s, "\r\n") {
		return false
	}
	return aiBotSecret.MatchString(strings.Join(strings.Fields(s), "")) ||
		aiBotSecret.MatchString(strings.Join(strings.Fields(s), " "))
}

func AIBotHandoffNeeded(s string) bool {
	return AIHandoffReason(s) != ""
}

func AIBotOptOut(s string) bool {
	return aiBotStopCommand.MatchString(s) || aiBotOptOut.MatchString(s)
}

func (p *AIBotProfile) Validate(ready bool) error {
	if err := p.ValidateDraft(); err != nil {
		return err
	}
	if p.Name == "" {
		return errors.New("Escribe un nombre de una sola línea.")
	}
	if ready && ((p.Personality == "" && p.Voice == "") || p.Topics == "" || p.Boundaries == "" || !p.HasKnowledge()) {
		return errors.New("Completa personalidad, temas, límites y conocimientos antes de probar.")
	}
	return nil
}

// A conversation can start before the administrator chooses a name.
func (p *AIBotProfile) ValidateDraft() error {
	if err := p.FollowUp.validate(); err != nil {
		return err
	}
	if !p.ContextLimits().valid() {
		return errAIContextLimits
	}
	if p.HandoffMode != "" && p.HandoffMode != "confirm" && p.HandoffMode != "direct" {
		return errors.New("Elige cómo ofrecer atención humana.")
	}
	if err := p.validateAgentFields(); err != nil {
		return err
	}
	if !slices.Contains(AIBotModels(), p.EffectiveModel()) {
		return errors.New("Elige un modelo compatible de OpenAI.")
	}
	for _, field := range []struct {
		value *string
		max   int
	}{{&p.Name, 64}, {&p.Personality, 1000}, {&p.Topics, 1500}, {&p.Boundaries, 1500},
		{&p.HandoffPrompt, 500}, {&p.HandoffNotice, 500}, {&p.Knowledge, 8000}, {&p.Examples, 2000}} {
		*field.value = strings.TrimSpace(*field.value)
		if !SafeAIBotText(*field.value, field.max) {
			return errors.New("Respeta la extensión indicada y evita incluir claves en el asistente.")
		}
	}
	if strings.ContainsAny(p.Name, "\r\n\t") {
		return errors.New("Escribe un nombre de una sola línea.")
	}
	switch p.Tone {
	case "inherit":
		if p.Voice == "" {
			return errors.New("Elige un tono o añade una voz para poder heredarlo.")
		}
	case "friendly", "professional", "concise":
	default:
		return errors.New("Elige un tono disponible.")
	}
	if err := p.validateInstructions(); err != nil {
		return err
	}
	return p.validateLocalPolicy()
}

func (p *AIBotProfile) validateInstructions() error {
	if len(p.Instructions) > AIBotMaxInstructions {
		return errors.New("Puedes añadir hasta 20 instrucciones por asistente.")
	}
	// Trimming a copy must never change another draft sharing its backing array.
	rows := slices.Clone(p.Instructions)
	ids, texts := map[string]bool{}, map[string]bool{}
	total := 0
	for index := range rows {
		row := &rows[index]
		id, err := uuid.Parse(row.ID)
		if err != nil || id == uuid.Nil || id.String() != row.ID || ids[row.ID] {
			return errors.New("Cada instrucción debe tener un identificador válido y único.")
		}
		ids[row.ID] = true
		row.Text = strings.TrimSpace(row.Text)
		if row.Text == "" || !SafeAIBotText(row.Text, AIBotMaxInstructionText) {
			return errors.New("Escribe entre 1 y 1000 caracteres por instrucción y evita incluir claves.")
		}
		total += utf8.RuneCountInString(row.Text)
		if total > AIBotMaxInstructionSum {
			return errors.New("Las instrucciones pueden sumar hasta 8000 caracteres.")
		}
		text := row.NormalizedText()
		if texts[text] {
			return errors.New("Quita las instrucciones repetidas, incluidas las desactivadas.")
		}
		texts[text] = true
	}
	p.Instructions = rows
	return nil
}

func (a AIBotActivation) Valid() bool {
	if a.AllowPrivateIDs && (a.Provider != DeviceProviderWhatsAppWeb || a.Audience != "all") {
		return false
	}
	if !a.Confirmed || a.DeviceID == uuid.Nil || !ValidAIBotPhone(a.Phone) ||
		(a.Provider != DeviceProviderWhatsAppWeb && a.Provider != DeviceProviderWhatsAppCloudAPI) ||
		a.DailyLimit < 1 || a.DailyLimit > AIBotMaxDaily {
		return false
	}
	if a.Audience == "all" {
		return len(a.PilotPhones) == 0
	}
	if a.Audience != "pilot" || len(a.PilotPhones) < 1 || len(a.PilotPhones) > 10 {
		return false
	}
	seen := map[string]bool{a.Phone: true}
	for _, phone := range a.PilotPhones {
		if !ValidAIBotPhone(phone) || seen[phone] {
			return false
		}
		seen[phone] = true
	}
	return true
}

// Repeated relays between two auto-responders must not keep buying turns.
// Compare only this publication's short, already authorized context.
func normalizeAgentText(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

// Never reply to a reflection of the agent's own last answer. A customer's
// repeated question can receive one invitation instead.
func AIBotReflected(question string, history []AIBotTurn) bool {
	if len(history) == 0 {
		return false
	}
	incoming := normalizeAgentText(question)
	return incoming != "" && incoming == normalizeAgentText(history[len(history)-1].Answer)
}

func AIBotLoop(question string, history []AIBotTurn) bool {
	incoming := normalizeAgentText(question)
	duplicate := 0
	for _, turn := range history {
		if incoming == normalizeAgentText(turn.Question) {
			duplicate++
		}
	}
	return duplicate >= 2 || AIBotReflected(question, history)
}
