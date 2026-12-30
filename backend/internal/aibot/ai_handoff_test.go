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
		reply, err := parseReply([]byte(sample(`{"safety":"clear","intent":"`+reason+`","text":"ignored","media_index":1}`)), Model)
		if err != nil || !reply.Handoff || reply.HandoffReason != reason || reply.Text != "" || reply.MediaIndex != 0 {
			t.Fatal("untrusted handoff text")
		}
		final := profile().ModelHandoff(reply, true)
		if final.Handoff || !final.AwaitingConfirmation || final.Text != profile().HandoffQuestion() {
			t.Fatal("model initiated a transfer")
		}
	}
	offer, err := parseReply([]byte(sample(`{"safety":"clear","intent":"offer","text":"¿Te comunico con alguien?","media_index":0}`)), Model)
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
		if _, err := parseReply([]byte(sample(bad)), Model); err == nil {
			t.Fatal("unsupported route")
		}
	}
}

func TestAIAgentRedirectContract(t *testing.T) {
	for _, intent := range []string{"answer", "clarify", "requested", "off_topic", "offer", "policy"} {
		reply, err := parseReply([]byte(sample(`{"safety":"protected","intent":"`+intent+`","text":"texto no autorizado","media_index":1}`)), Model)
		if err != nil || reply != domain.AIBotPrivateReply() || reply.Text == "" || reply.Handoff || reply.MediaIndex != 0 || reply.AwaitingConfirmation || reply.TrialOutcome() != "privacy" {
			t.Fatalf("protected content escaped for intent %s", intent)
		}
	}
	for _, text := range []string{"", "texto no autorizado", "¿Te paso con un asesor?", "¿Quieres ver https://example.invalid?", "¿Necesitas el 12345?", "¿A? ¿B?", "¿Quieres hablar con el equipo?"} {
		raw, _ := json.Marshal(map[string]any{"safety": "clear", "intent": "off_topic", "text": text, "media_index": 2})
		reply, err := parseReply([]byte(sample(string(raw))), Model)
		if err != nil || reply != domain.AIBotScopeReply() {
			t.Fatalf("unsafe redirect %q", text)
		}
	}
	const question = "¿Te interesa alguna charla sobre historia?"
	reply, err := parseReply([]byte(sample(`{"safety":"clear","intent":"off_topic","text":"`+question+`","media_index":1}`)), Model)
	if err != nil || reply.Text != question || reply.TrialOutcome() != "off_topic" || reply.MediaIndex != 0 || reply.AwaitingConfirmation || reply.Handoff {
		t.Fatal("lost contextual redirection")
	}
	// A real completed refusal is distinct from a corrupt or truncated reply.
	raw := strings.Replace(sample("{}"), `"type":"output_text","text":"{}"`, `"type":"refusal","refusal":"private"`, 1)
	if reply, err := parseReply([]byte(raw), Model); err != nil || reply != domain.AIBotPrivateReply() {
		t.Fatal("a model refusal must not echo content or silently pause")
	}
	if _, err := parseReply([]byte(strings.Replace(raw, "completed", "incomplete", 1)), Model); err == nil {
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
