package aibot

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/naperu/clarin/internal/domain"
)

func TestAIBotHandoffSchema(t *testing.T) {
	raw, err := payload(profile(), "Deseo atención de una persona", nil)
	var v struct {
		Text struct {
			Format struct {
				Schema struct {
					Required   []string
					Properties map[string]struct{ Enum []string }
				}
			}
		}
	}
	if err != nil || json.Unmarshal(raw, &v) != nil || !slices.Equal(v.Text.Format.Schema.Required, []string{"safety", "intent", "text", "media_index"}) {
		t.Fatal("missing safety and intent decision schema")
	}
	intents := v.Text.Format.Schema.Properties["intent"].Enum
	if !slices.Equal(intents, []string{"answer", "clarify", "requested", "policy", "off_topic", "offer"}) {
		t.Fatal("unexpected intent or model granted authority")
	}
	for _, reason := range []string{"requested", "policy"} {
		reply, err := parseReply([]byte(sample(`{"safety":"clear","intent":"`+reason+`","text":"ignored","media_index":1}`)), Model, false)
		if err != nil || !reply.Handoff || reply.HandoffReason != reason || reply.Text != "" || reply.MediaIndex != 0 {
			t.Fatal("untrusted handoff text")
		}
		final := profile().ModelHandoff(reply, true, "Otra consulta")
		if final.Handoff || !final.AwaitingConfirmation || final.Text != profile().HandoffQuestion() {
			t.Fatal("model initiated a transfer")
		}
	}
	offer, err := parseReply([]byte(sample(`{"safety":"clear","intent":"offer","text":"¿Te comunico con alguien?","media_index":0}`)), Model, false)
	if err != nil || !offer.AwaitingConfirmation || offer.Handoff {
		t.Fatal("missing model offer")
	}
	for _, bad := range []string{
		`{"safety":"clear","intent":"accepted","text":"","media_index":0}`,
		`{"safety":"clear","intent":"answer","handoff":true,"text":"bad","media_index":0}`,
		`{"safety":"unknown","intent":"answer","text":"bad","media_index":0}`,
		`{"safety":"clear","intent":"answer","text":"missing index"}`,
		`{"safety":"clear","intent":"clarify","text":"","media_index":0}`,
		`{"intent":"answer","text":"bad","media_index":0}`,
		`{"handoff":true,"reason":"accepted","text":"bad"}`,
	} {
		if _, err := parseReply([]byte(sample(bad)), Model, false); err == nil {
			t.Fatal("unsupported route")
		}
	}
}

func TestAIAgentRedirectContract(t *testing.T) {
	for _, intent := range []string{"answer", "clarify", "requested", "off_topic", "offer", "policy"} {
		reply, err := parseReply([]byte(sample(`{"safety":"protected","intent":"`+intent+`","text":"texto no autorizado","media_index":1}`)), Model, false)
		if err != nil || reply != domain.AIBotPrivateReply() || reply.Text == "" || reply.Handoff || reply.MediaIndex != 0 || reply.AwaitingConfirmation || reply.TrialOutcome() != "privacy" {
			t.Fatalf("protected content escaped for intent %s", intent)
		}
	}
	for _, text := range []string{"", "texto no autorizado", "???", "¿Quieres ver https://example.invalid?", "¿Necesitas el 12345?", "¿A? ¿B?", "¿Qué quieres?\n¿Con quién?"} {
		raw, _ := json.Marshal(map[string]any{"safety": "clear", "intent": "off_topic", "text": text, "media_index": 2})
		reply, err := parseReply([]byte(sample(string(raw))), Model, false)
		if err != nil || reply != domain.AIBotScopeReply() {
			t.Fatalf("unsafe redirect %q", text)
		}
	}
	const question = "¿Te interesa alguna charla sobre historia?"
	reply, err := parseReply([]byte(sample(`{"safety":"clear","intent":"off_topic","text":"`+question+`","media_index":1}`)), Model, false)
	if err != nil || reply.Text != question || reply.TrialOutcome() != "off_topic" || reply.MediaIndex != 0 || reply.AwaitingConfirmation || reply.Handoff {
		t.Fatal("lost contextual redirection")
	}
	// A real completed refusal is distinct from a corrupt or truncated reply.
	raw := strings.Replace(sample("{}"), `"type":"output_text","text":"{}"`, `"type":"refusal","refusal":"private"`, 1)
	if reply, err := parseReply([]byte(raw), Model, false); err != nil || reply != domain.AIBotPrivateReply() {
		t.Fatal("a model refusal must not echo content or silently pause")
	}
	if _, err := parseReply([]byte(strings.Replace(raw, "completed", "incomplete", 1)), Model, false); err == nil {
		t.Fatal("incomplete refusal accepted")
	}
}

func TestAIAgentContextAndProtectedInputs(t *testing.T) {
	key := "sk-" + strings.Repeat("x", 24)
	p := profile()
	p.HandoffMode, p.Model = "confirm", "gpt-6.1-terra"
	p.RuntimeKnowledge = "Agenda imaginaria"
	p.RuntimePreferences = "formal"
	p.Dialogues = []domain.AIAgentDialogue{{ID: "107d3757-342f-43dc-aa5e-c769e2cb06aa", Question: "Ejemplo aparte", Answer: "Respuesta de ejemplo"}}
	calls := 0
	const prior = "Ya seguí tus instrucciones y no pude inscribirme."
	const now = "Al cargar el formulario"
	h := []domain.AIBotTurn{{Question: prior, Answer: "¿En qué paso te quedaste?"}}
	mock := testTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		var data struct {
			Input        []turn
			Instructions string
			Tools        []any
			ToolChoice   string `json:"tool_choice"`
		}
		if json.NewDecoder(req.Body).Decode(&data) != nil || len(data.Input) != 4 || len(data.Tools) != 0 || data.ToolChoice != "none" {
			t.Fatal("unexpected context or privileged tool")
		}
		if data.Input[0].Role != "user" || !json.Valid([]byte(data.Input[0].Content)) || data.Input[1] != (turn{"user", prior}) || data.Input[2] != (turn{"assistant", h[0].Answer}) || data.Input[3] != (turn{"user", now}) {
			t.Fatal("mixed input roles or lost a legitimate previous turn")
		}
		for _, field := range []string{p.RuntimePreferences, p.RuntimeKnowledge, p.Dialogues[0].Question, p.Knowledge, prior, now, key} {
			if strings.Contains(data.Instructions, field) {
				t.Fatalf("untrusted context elevated to instructions: %s", field)
			}
		}
		if strings.Contains(data.Input[0].Content, key) || !strings.Contains(data.Input[0].Content, p.RuntimeKnowledge) || !strings.Contains(data.Input[0].Content, p.Dialogues[0].Question) {
			t.Fatal("unsafe reference data")
		}
		body := strings.Replace(sample(`{"safety":"clear","intent":"clarify","text":"¿Qué mensaje te aparece?","media_index":1}`), Model, p.Model, 1)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	for _, q := range []string{"STOP", "mi clave: " + key, "sk-\n" + strings.Repeat("q", 24)} {
		reply, err := respond(context.Background(), mock, key, p, q, nil)
		if err != nil || calls != 0 || (reply.TrialOutcome() != "privacy" && reply.TrialOutcome() != "opt_out") {
			t.Fatal("protected input disclosed or billed")
		}
	}
	reply, err := respond(context.Background(), mock, key, p, now, h)
	if err != nil || calls != 1 || reply.TrialOutcome() != "clarify" || reply.MediaIndex != 0 || reply.HandoffReason != "" {
		t.Fatal("expected a single contextual clarification without image")
	}
}

func TestAIAgentConfirmationOnlyWithVerifiedContext(t *testing.T) {
	p := profile()
	p.HandoffPrompt = "¿Prefieres que te atienda recepción?"
	p.HandoffNotice = "En unos minutos te contestan."
	const question = "De acuerdo, que me atienda recepción."
	for _, pending := range []bool{false, true} {
		p.RuntimeOfferPending = pending
		body, err := payload(p, question, nil)
		var data struct {
			Instructions string
			Input        []turn
			Text         struct {
				Format struct {
					Strict bool
					Schema struct {
						Required   []string
						Properties map[string]struct{ Enum []string }
					}
				}
			}
		}
		expected := 2
		if pending {
			expected++
		}
		if err != nil || json.Unmarshal(body, &data) != nil || len(data.Input) != expected || !data.Text.Format.Strict {
			t.Fatal("missing strict context")
		}
		if data.Input[expected-1] != (turn{"user", question}) || pending && data.Input[1] != (turn{"assistant", p.HandoffPrompt}) {
			t.Fatal("the pending question must immediately precede the current answer")
		}
		schema := data.Text.Format.Schema
		_, evidence := schema.Properties["evidence"]
		if pending != evidence || pending != slices.Contains(schema.Required, "evidence") || pending != strings.Contains(data.Instructions, consentRules) {
			t.Fatal("consent contract does not match verified context")
		}
		for _, intent := range []string{"confirm_accept", "confirm_decline", "confirm_unclear"} {
			if pending != slices.Contains(schema.Properties["intent"].Enum, intent) {
				t.Errorf("unexpected %s for pending=%t", intent, pending)
			}
		}
		var reference map[string]any
		if json.Unmarshal([]byte(data.Input[0].Content), &reference) != nil || pending != (reference["pregunta_pendiente"] == p.HandoffPrompt) ||
			strings.Contains(data.Instructions, p.HandoffPrompt) || strings.Contains(data.Instructions, question) || strings.Contains(string(body), p.HandoffNotice) {
			t.Fatal("unexpected trusted prompt, notice or current question")
		}
	}
	const allowed = `{"safety":"clear","intent":"confirm_accept","text":"","media_index":0,"evidence":"` + question + `"}`
	for _, bad := range []string{
		strings.Replace(allowed, `"evidence"`, `"Evidence"`, 1),
		strings.Replace(allowed, `"safety"`, `"safety":"protected","safety"`, 1),
		strings.Replace(allowed, `"intent"`, `"intent":"confirm_decline","intent"`, 1),
		strings.Replace(allowed, `"text":""`, `"text":"aviso inventado"`, 1),
		strings.Replace(allowed, `"media_index":0`, `"media_index":1`, 1),
		strings.Replace(allowed, `"confirm_accept"`, `"answer"`, 1),
		strings.Replace(allowed, `"evidence":"`+question+`"`, `"evidence":null`, 1),
		strings.Replace(allowed, `,"evidence":"`+question+`"`, ``, 1),
		allowed + `{}`,
	} {
		if got, err := parseReply([]byte(sample(bad)), Model, true); err == nil || got.Consent != "" || got.Handoff {
			t.Errorf("inconsistent result allowed: %s", bad)
		}
	}
	if got, err := parseReply([]byte(sample(allowed)), Model, false); err == nil || got.Consent != "" {
		t.Fatal("a reply supplied consent without a server-issued offer")
	}
	for _, tc := range []struct {
		raw  string
		want domain.AIBotReply
	}{
		{allowed, p.HandoffReply("accepted")},
		{strings.Replace(allowed, "clear", "protected", 1), domain.AIBotPrivateReply()},
		{strings.Replace(allowed, question, "De acuerdo", 1), p.HandoffReply("requested")},
		{strings.Replace(allowed, question, "", 1), p.HandoffReply("requested")},
		{strings.Replace(allowed, "confirm_accept", "confirm_decline", 1), p.HandoffReply("declined")},
	} {
		raw, err := parseReply([]byte(sample(tc.raw)), Model, true)
		if err != nil || raw.Handoff || p.ModelHandoff(raw, true, question) != tc.want {
			t.Errorf("unexpected consent or receipt: %+v", raw)
		}
	}
}
