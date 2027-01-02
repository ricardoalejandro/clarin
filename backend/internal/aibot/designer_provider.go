package aibot

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

// A design selection is independent of the agent's reply model. Never retry
// with a different model or a cheaper effort behind the operator's back.
type DesignEngine struct {
	Model  string `json:"model"`
	Effort string `json:"effort"`
}

func (m DesignEngine) Effective() (DesignEngine, bool) {
	if m == (DesignEngine{}) {
		return DesignEngine{"gpt-6.3-astra", "low"}, true
	}
	switch m.Model {
	case "gpt-6.3-astra":
		return m, m.Effort == "max" || m.Effort == "low"
	case "gpt-6.2-sol":
		return m, m.Effort == "low"
	case "gpt-6.1-terra", Model:
		return m, m.Effort == "none"
	}
	return DesignEngine{}, false
}

const (
	DesignTimeout = 240 * time.Second
	// Responses can include substantial opaque reasoning metadata even
	// when the user-visible proposal is short. Bound the envelope separately
	// from the final text, whose schema and field limits remain mandatory.
	designEnvelopeLimit = 2 << 20
	DesignMaxScreens    = 3
	DesignMaxBytes      = 8 << 20
	DesignMaxDecisions  = 12
	CheckRules          = "rules"
	CheckScenarios      = "scenarios"
	Synthesize          = "synthesis"
)

var (
	ErrDesignAccess     = errors.New("El proyecto de OpenAI no tiene acceso a este modelo. Elige otro modelo de diseño o revisa los permisos.")
	ErrDesignEffort     = errors.New("OpenAI no admite este nivel de razonamiento para el modelo. Puedes elegir otro en Configuración con IA.")
	ErrDesignIncomplete = errors.New("OpenAI devolvió una propuesta incompleta. Conservamos el borrador. Prueba a pedir menos cambios a la vez.")
	ErrDesignInput      = errors.New("OpenAI no aceptó la configuración o las capturas de esta consulta. Revisa los adjuntos y el modelo de diseño.")
)

// Decisions live only in one mounted editor and are scoped to the revision.
// Never promote them to system instructions or persist them with the agent.
type DesignDecision struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	Scope    string `json:"scope"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

func ValidDecisions(items []DesignDecision, revision int64) bool {
	if len(items) > DesignMaxDecisions {
		return false
	}
	seen := map[string]bool{}
	for _, d := range items {
		id, err := uuid.Parse(d.ID)
		if err != nil || id == uuid.Nil || id.String() != d.ID || seen[d.ID] || d.Revision != revision || !designText(d.Scope, 100) ||
			!designText(d.Question, MaxTurnLength) || !domain.SafeAIBotText(d.Answer, domain.AIBotMaxMessage) {
			return false
		}
		seen[d.ID] = true
	}
	return true
}

// The designer can consult active agenda rows but cannot update them. Only the
// repository constructs these public references, never the browser.
type DesignAgenda struct {
	Today string             `json:"today_lima"`
	Items []DesignAgendaItem `json:"items"`
}

type DesignAgendaItem struct {
	Number  int    `json:"number"`
	Kind    string `json:"kind"`
	Content string `json:"content"`
	Booking string `json:"booking,omitempty"`
}

// Scope booking facts to the resolved local sessions. A title, a CRM event
// or a previous proposal can never enable the account's reservation mode.
func (a *DesignAgenda) AddLocalSessions(draft domain.AIBotProfile) {
	policy, c := draft.EffectiveRequestPolicy(), draft.RuntimeConversation
	for _, s := range c.Sessions {
		if s.Disabled || strings.HasPrefix(s.ActivityID, "event/") {
			continue
		}
		booking := "Revisión manual"
		if enabled, reminder := automaticBooking(policy, c, s.ActivityID); enabled {
			booking = "Reserva automática activa. Sin aviso de recordatorio."
			if reminder {
				booking = "Reserva automática activa. Aviso de recordatorio habilitado para envío manual del equipo."
			}
		} else if s.AutoReserve {
			booking = "Reserva automática en pausa. Sin aviso de recordatorio."
		}
		a.Items = append(a.Items, DesignAgendaItem{
			Number: len(a.Items) + 1, Kind: "sesión", Booking: booking,
			Content: strings.TrimSpace(strings.Join([]string{s.Title, s.StartsAt, s.Location}, "\n")),
		})
	}
}

// DesignOptions are trusted request-scoped inputs set by the API. Raw images
// can only come from an authorized, short-lived, server-decoded attachment.
type DesignOptions struct {
	Engine    DesignEngine
	Agenda    *DesignAgenda
	Screens   [][]byte
	Decisions []DesignDecision
	Phase     string
	Findings  []Finding
	Missing   string
}
type optionsKey struct{}

func WithDesignOptions(ctx context.Context, o DesignOptions) context.Context {
	return context.WithValue(ctx, optionsKey{}, o)
}
func CurrentDesignOptions(ctx context.Context) DesignOptions {
	opts, _ := ctx.Value(optionsKey{}).(DesignOptions)
	return opts
}

func designPayload(profile domain.AIBotProfile, question string, history []domain.AIBotTurn) ([]byte, error) {
	return buildDesign(profile, question, history, DesignOptions{})
}

func buildDesign(profile domain.AIBotProfile, question string, history []domain.AIBotTurn, opts DesignOptions) ([]byte, error) {
	engine, ok := opts.Engine.Effective()
	if !ok || profile.ValidateDraft() != nil || !designText(question, domain.AIBotMaxMessage) || len(history) > MaxTurns ||
		len(opts.Screens) > DesignMaxScreens || len(opts.Decisions) > DesignMaxDecisions {
		return nil, ErrUnsafe
	}
	name, rules, schema, tokens := "assistant_draft", designRules, designSchema(), 12288
	switch opts.Phase {
	case CheckRules, CheckScenarios:
		// Max effort also bills reasoning tokens. Leave room for the
		// cited findings after a full review of a multi-rule profile.
		name, rules, schema, tokens = "design_review", reviewRules(opts.Phase), reviewSchema(), 10240
	case Synthesize:
		rules += synthesisRules
	case "":
	default:
		return nil, ErrUnsafe
	}
	if engine.Effort != "max" {
		tokens = 8192
	}
	// The snapshot is an untrusted user input, not part of the fixed instructions.
	// Keep the projection identical for individual design, both reviewers and synthesis.
	reference := designContext(profile)
	if opts.Agenda != nil {
		reference["agenda"] = opts.Agenda
	}
	if len(opts.Decisions) > 0 {
		choices := make([]map[string]string, 0, len(opts.Decisions))
		for _, d := range opts.Decisions {
			choices = append(choices, map[string]string{"scope": d.Scope, "question": d.Question, "answer": d.Answer})
		}
		reference["decisions"] = choices
	}
	if opts.Phase == Synthesize {
		reference["findings"] = opts.Findings
		reference["missing_reviewer"] = opts.Missing
	}
	config, err := json.Marshal(reference)
	if err != nil {
		return nil, ErrUnsafe
	}
	input := make([]any, 0, len(history)*2+2)
	input = append(input, turn{"user", string(config)})
	for _, previous := range history {
		if !domain.SafeAIBotText(previous.Question, MaxTurnLength) || !domain.SafeAIBotText(previous.Answer, MaxTurnLength) {
			return nil, ErrUnsafe
		}
		input = append(input, turn{"user", previous.Question}, turn{"assistant", previous.Answer})
	}
	if len(opts.Screens) == 0 {
		input = append(input, turn{"user", question})
	} else {
		parts := []map[string]string{{"type": "input_text", "text": question}}
		total := 0
		for _, img := range opts.Screens {
			mime := http.DetectContentType(img)
			total += len(img)
			if (mime != "image/png" && mime != "image/jpeg") || total > DesignMaxBytes || len(img) > domain.AIAgentImageBytes {
				return nil, ErrUnsafe
			}
			parts = append(parts, map[string]string{"type": "input_image", "image_url": "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(img), "detail": "high"})
		}
		input = append(input, map[string]any{"role": "user", "content": parts})
	}
	return json.Marshal(map[string]any{
		"model": engine.Model, "store": false, "max_output_tokens": tokens,
		"reasoning": map[string]string{"effort": engine.Effort},
		"tools":     []any{}, "tool_choice": "none", "instructions": rules, "input": input,
		"text": map[string]any{"format": map[string]any{
			"type": "json_schema", "name": name, "strict": true, "schema": schema,
		}},
	})
}

func Suggest(ctx context.Context, key string, current domain.AIBotProfile, question string, history []domain.AIBotTurn) (Design, error) {
	return suggest(ctx, nil, key, current, question, history)
}

func suggest(ctx context.Context, transport http.RoundTripper, key string, current domain.AIBotProfile, question string, history []domain.AIBotTurn) (Design, error) {
	if !domain.ValidAIBotKey(key) {
		return Design{}, ErrKey
	}
	opts := CurrentDesignOptions(ctx)
	body, err := buildDesign(current, question, history, opts)
	if err != nil {
		return Design{}, err
	}
	engine, _ := opts.Engine.Effective()
	wire := &designTransport{base: transport}
	data, err := request(ctx, wire, key, body, DesignTimeout, designEnvelopeLimit)
	if wire.failure != nil {
		return Design{}, wire.failure
	}
	if err != nil {
		return Design{}, err
	}
	var envelope struct {
		Model     string
		Status    string
		Reasoning struct{ Effort string }
	}
	if json.Unmarshal(data, &envelope) != nil || envelope.Model == "" {
		return Design{}, issue("unreadable")
	}
	if envelope.Model != engine.Model {
		return Design{}, issue("model_mismatch")
	}
	if envelope.Status == "incomplete" {
		return Design{}, ErrDesignIncomplete
	}
	if envelope.Reasoning.Effort != "" && envelope.Reasoning.Effort != engine.Effort {
		return Design{}, ErrDesignEffort
	}
	text, err := finalText(data, engine.Model)
	if err != nil {
		if errors.Is(err, errModelRefusal) {
			return Design{}, issue("refusal")
		}
		return Design{}, issue("unreadable")
	}
	if strings.Contains(text, key) {
		return Design{}, issue("credential")
	}
	if opts.Phase == CheckRules || opts.Phase == CheckScenarios {
		findings, err := parseReview(text, current, opts.Agenda)
		if err != nil {
			return Design{}, err
		}
		return Design{Findings: findings}, nil
	}
	if !completeDesignOutput(text) {
		var fields map[string]json.RawMessage
		if json.Unmarshal([]byte(text), &fields) != nil || fields == nil {
			return Design{}, issue("unreadable")
		}
		var ops []struct{ Field string }
		if json.Unmarshal(fields["changes"], &ops) == nil {
			for _, op := range ops {
				switch op.Field {
				case "model", "voice", "memory_enabled", "conversation_context", "follow_up", "sessions", "articles", "event_ids", "avatar":
					return Design{}, issue("protected")
				}
			}
		}
		for name := range designSchema()["properties"].(map[string]any) {
			if fields[name] == nil {
				return Design{}, ErrDesignIncomplete
			}
		}
		return Design{}, issue("unreadable")
	}
	return parseDesign(text, current)
}

// Keep the usual fixed URL, redirect policy, response cap and network error
// mapping. Classify only a small allowlist of provider metadata, never return
// untrusted error messages, headers, attachment contents or credentials.
type designTransport struct {
	base    http.RoundTripper
	failure error
}

func (t *designTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	inner := t.base
	if inner == nil {
		inner = http.DefaultTransport
	}
	res, err := inner.RoundTrip(req)
	if err != nil || res == nil {
		return res, err
	}
	switch res.StatusCode {
	case http.StatusForbidden, http.StatusNotFound:
		t.failure = ErrDesignAccess
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		if res.Body == nil {
			t.failure = ErrDesignInput
			return res, nil
		}
		data, _ := io.ReadAll(io.LimitReader(res.Body, 8192))
		_ = res.Body.Close()
		res.Body = io.NopCloser(bytes.NewReader(nil))
		var box struct{ Error struct{ Param, Code string } }
		_ = json.Unmarshal(data, &box)
		switch {
		case slices.Contains([]string{"reasoning", "reasoning.effort", "reasoning_effort"}, box.Error.Param):
			t.failure = ErrDesignEffort
		case box.Error.Param == "model" || box.Error.Code == "model_not_found":
			t.failure = ErrDesignAccess
		default:
			t.failure = ErrDesignInput
		}
	}
	return res, nil
}
