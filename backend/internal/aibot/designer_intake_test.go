package aibot

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

func TestAIBotDesignIntakePolicyAndSourceRows(t *testing.T) {
	p := instructionProfile()
	p.Instructions[0].Text = "Toda inscripción debe pasar al equipo."
	p.Voice = domain.AcroVoiceID
	p.Model = "gpt-6-luna"
	p.MemoryEnabled = true
	before := p.Clone()
	raw := `{"message":"Revisa los datos por participante.","instruction_edits":[{"number":1,"text":"Recibe nombre, correo y fecha para revisión."}],
        "instruction_additions":["Edad voluntaria y celular opcional si WhatsApp no lo facilita.","Añade acompañantes y comparte correo solo con permiso."],
        "changes":[],"dialogue_changes":[],"knowledge_changes":[],"request_changes":[{"enabled":true,"purpose":"event_interest","required":["full_name","email","participation_date"],"optional":["age","mobile"],"allow_companions":true,"shared_when_explicit":["email"],"instruction_numbers":[1],"optional_instruction_number":4,"companion_instruction_number":5}],
        "clarification_scope":"","resolved_scope":"Datos compartidos"}`
	if !completeDesignOutput(raw) {
		t.Fatal("complete object rejected")
	}
	out, err := parseDesign(raw, p)
	if err != nil || !p.Equal(before) || out.Profile.Model != p.Model || out.Profile.Voice != p.Voice || !out.Profile.MemoryEnabled || !out.Profile.Instructions[1].Disabled {
		t.Fatal("proposal touched protected content", err)
	}
	r := out.Profile.EffectiveRequestPolicy()
	if r == nil || !r.AllowCompanions || len(r.Required) != 3 || r.OptionalInstructionID != out.Profile.Instructions[3].ID || r.CompanionInstructionID != out.Profile.Instructions[4].ID || r.InstructionIDs[0] != p.Instructions[0].ID {
		t.Fatal("lost links to the original or new rows")
	}
	out.Profile.Instructions[3].Disabled = true
	if v := out.Profile.EffectiveRequestPolicy(); v == nil || len(v.Optional) != 0 || !v.AllowCompanions {
		t.Fatal("paused optional rule still active")
	}
	out.Profile.Instructions[0].Disabled = true
	if out.Profile.EffectiveRequestPolicy() != nil {
		t.Fatal("paused source must revoke the effective permission")
	}
	for _, change := range [][2]string{
		{`"instruction_numbers":[1]`, `"instruction_numbers":[2]`},
		{`"instruction_numbers":[1]`, `"instruction_numbers":[6]`},
		{`"companion_instruction_number":5`, `"companion_instruction_number":2`},
		{`"optional_instruction_number":4`, `"optional_instruction_number":9`},
		{`"full_name"`, `"age"`}, {`"full_name"`, `"mobile"`}, {`"full_name"`, `"password"`},
		{`"shared_when_explicit":["email"]`, `"shared_when_explicit":["full_name"]`},
	} {
		if _, err := parseDesign(strings.Replace(raw, change[0], change[1], 1), p); !errors.Is(err, ErrUnsafe) {
			t.Errorf("invalid request proposal accepted: %s", change[1])
		}
	}
	for _, bad := range []string{
		strings.Replace(raw, `"knowledge_changes":[],`, "", 1),
		strings.Replace(raw, `"message"`, `"message":"ignored","message"`, 1),
		strings.Replace(raw, `"allow_companions":true`, `"allow_companions":null`, 1),
		strings.Replace(raw, `"enabled":true`, `"enabled":false,"enabled":true`, 1),
	} {
		if completeDesignOutput(bad) {
			t.Fatal("incomplete or contradictory model output accepted")
		}
	}
}

func TestAIBotDesignKnowledgeAndClarifications(t *testing.T) {
	p := instructionProfile()
	original := strings.Repeat("á", 8000)
	p.Knowledge = original
	raw, err := designPayload(p, "Revisa la información.", nil)
	if err != nil || strings.Count(string(raw), original) != 1 {
		t.Fatal("legacy knowledge truncated or duplicated")
	}
	p.Knowledge = ""
	p.KnowledgeEntries = []domain.AIKnowledgeEntry{
		{ID: uuid.NewString(), Title: "Ubicación", Text: "Av. Norte"},
		{ID: uuid.NewString(), Title: "Horarios", Text: "9 h"},
		{ID: uuid.NewString(), Title: "Precios", Text: "Consulta", Disabled: true},
	}
	proposal, err := parseDesign(`{"message":"Ajusté Horarios.","changes":[],"instruction_edits":[],"instruction_additions":[],"knowledge_changes":[{"number":2,"title":"Horarios","text":"10 h"}]}`, p)
	next := proposal.Profile.KnowledgeEntries
	if err != nil || len(next) != 3 || next[0] != p.KnowledgeEntries[0] || next[2] != p.KnowledgeEntries[2] || next[1].ID != p.KnowledgeEntries[1].ID || next[1].Text != "10 h" || p.KnowledgeEntries[1].Text != "9 h" {
		t.Fatal("knowledge edit changed inactive/other entries")
	}
	copied := p.Clone()
	copied.KnowledgeEntries[1].Text = "  CONsulTa  "
	moved := &Design{Message: "Cambio", Profile: copied}
	if moved.ValidFor(p) {
		t.Fatal("inactive knowledge copied into an active row")
	}
	accepted := DesignDecision{ID: uuid.NewString(), Revision: 4, Scope: "Acompañantes", Question: "¿Qué datos compartir?", Answer: "El correo y la fecha"}
	if !ValidDecisions([]DesignDecision{accepted}, 4) || ValidDecisions([]DesignDecision{accepted}, 5) || ValidDecisions([]DesignDecision{accepted, accepted}, 4) {
		t.Fatal("invalid decision version")
	}
	history := []domain.AIBotTurn{{Question: "Q1", Answer: "A1"}, {Question: "Q2", Answer: "A2"}, {Question: "Q3", Answer: "A3"}}
	var imageBytes strings.Builder
	if err := png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	opts := DesignOptions{Decisions: []DesignDecision{accepted}, Screens: [][]byte{[]byte(imageBytes.String())}}
	data, err := buildDesign(p, "Analiza la captura.", history, opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{`"model":"gpt-6.3-astra"`, `"effort":"low"`, `"tools":[]`, `"store":false`, `"type":"input_image"`, accepted.Answer, "Precios", "Analiza la captura."} {
		if !strings.Contains(string(data), required) {
			t.Fatalf("missing design context %s", required)
		}
	}
	for _, secret := range []string{accepted.ID, p.Instructions[0].ID, p.KnowledgeEntries[2].ID} {
		if strings.Contains(string(data), secret) {
			t.Error("internal identity exposed")
		}
	}
	if _, ok := (DesignEngine{"gpt-6-luna", "max"}).Effective(); ok {
		t.Fatal("unsupported reasoning mode accepted")
	}
	tone := `{"message":"Usa el tono de la base.","changes":[{"field":"tone","value":"inherit"}],"instruction_edits":[],"instruction_additions":[]}`
	if _, err = parseDesign(tone, p); !errors.Is(err, ErrUnsafe) {
		t.Fatal("inherited tone accepted without a voice")
	}
	p.Voice = domain.AcroVoiceID
	updated, err := parseDesign(tone, p)
	if err != nil || updated.Profile.Tone != "inherit" || updated.Profile.Voice != p.Voice || !updated.Profile.KnowledgeEntries[2].Disabled {
		t.Fatal("tone update changed protected fields", err)
	}
	opts.Agenda = &DesignAgenda{Items: []DesignAgendaItem{{Number: 1, Kind: "ficha", Content: "Ficha pública"}}}
	data, err = buildDesign(p, "Revisa la Agenda.", nil, opts)
	if err != nil || !strings.Contains(string(data), "Ficha pública") {
		t.Fatal("verified agenda missing")
	}
}

func TestAIBotDesignProviderNeverFallsBack(t *testing.T) {
	key := "sk-" + strings.Repeat("k", 30)
	for _, tc := range []struct{ failure, want error }{
		{context.DeadlineExceeded, ErrTimeout}, {errors.New("private upstream URL"), ErrNetwork},
	} {
		count := 0
		_, err := suggest(t.Context(), testTransport(func(*http.Request) (*http.Response, error) {
			count++
			return nil, tc.failure
		}), key, profile(), "Revisar.", nil)
		if err != tc.want || count != 1 {
			t.Fatalf("unexpected network handling: %v (%d calls)", err, count)
		}
	}
	for _, tc := range []struct {
		code int
		body string
		want error
	}{
		{400, `{"error":{"param":"reasoning.effort","message":"sensitive"}}`, ErrDesignEffort},
		{403, `{"error":{}}`, ErrDesignAccess}, {401, "", ErrKey}, {404, "", ErrDesignAccess}, {429, "", ErrQuota},
		{200, `{"status":"incomplete","model":"gpt-6.3-astra"}`, ErrDesignIncomplete},
		{200, `{"status":"completed","model":"gpt-6.3-astra","reasoning":{"effort":"max"}}`, ErrDesignEffort},
		{200, strings.Replace(sample(`{"message":"solo el inicio"}`), Model, "gpt-6.3-astra", 1), ErrDesignIncomplete},
	} {
		count := 0
		transport := testTransport(func(r *http.Request) (*http.Response, error) {
			count++
			return &http.Response{StatusCode: tc.code, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})
		_, err := suggest(context.Background(), transport, key, profile(), "Revisar.", nil)
		if !errors.Is(err, tc.want) || count != 1 {
			t.Fatal("provider error downgraded or retried", tc.code, err)
		}
	}
	findings := `{"findings":[{"source":"instructions","number":1,"evidence":"Saluda","effect":"Dos saludos","suggestion":"Deja uno."}]}`
	check, err := parseReview(findings, instructionProfile(), nil)
	if err != nil || len(MergeFindings(check, check)) != 1 {
		t.Fatal("verified review not deduplicated")
	}
	for _, bad := range []string{strings.Replace(findings, "Saluda", "Frase ficticia", 1), strings.Replace(findings, `"number":1`, `"number":8`, 1)} {
		if _, err = parseReview(bad, instructionProfile(), nil); err == nil {
			t.Fatal("fictional source accepted")
		}
	}
	for _, phase := range []string{CheckRules, CheckScenarios, Synthesize} {
		opts := DesignOptions{Phase: phase, Engine: DesignEngine{Model, "none"}}
		raw, err := buildDesign(profile(), "Comprueba el flujo.", nil, opts)
		var box struct {
			Tools []any
			Model string
			Store bool
			Text  struct{ Format struct{ Name string } }
		}
		if err != nil || json.Unmarshal(raw, &box) != nil || box.Tools == nil || len(box.Tools) > 0 || box.Store || box.Model != Model || (box.Text.Format.Name == "design_review") != (phase != Synthesize) {
			t.Fatal("wrong review or synthesis contract", phase)
		}
	}
}

// Measures local projection and strict parsing only. The fake transport never
// queries a provider or uses an account key. It is not an API latency test.
func BenchmarkAIBotDesignLegacyKnowledge(b *testing.B) {
	p := instructionProfile()
	p.Knowledge = strings.Repeat("á", 3999) + "\n\n" + strings.Repeat("ú", 3999)
	p.Instructions[0].Text = "Toda inscripción debe derivarse al equipo."
	output := `{"message":"Propongo recibir las solicitudes en el chat.","changes":[],
		"instruction_edits":[{"number":1,"text":"Recibe el nombre completo, correo y fecha de cada participante."}],
		"instruction_additions":[],"dialogue_changes":[],"knowledge_changes":[],"request_changes":[{"enabled":true,
		"purpose":"event_interest","required":["full_name","email","participation_date"],"optional":[],"allow_companions":false,
		"shared_when_explicit":[],"instruction_numbers":[1],"optional_instruction_number":0,"companion_instruction_number":0}],
		"clarification_scope":"","resolved_scope":""}`
	response := strings.Replace(sample(output), Model, "gpt-6.3-astra", 1)
	transport := testTransport(func(r *http.Request) (*http.Response, error) {
		_, _ = io.Copy(io.Discard, r.Body)
		_ = r.Body.Close()
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(response))}, nil
	})
	key := "sk-" + strings.Repeat("f", 32)
	b.ReportAllocs()
	for b.Loop() {
		result, err := suggest(b.Context(), transport, key, p, "Corrige la regla de inscripción.", nil)
		if err != nil || result.Profile.Knowledge != p.Knowledge || result.Profile.EffectiveRequestPolicy() == nil {
			b.Fatal("lost legacy text or proposal", err)
		}
	}
}

func TestAIBotDesignerBoundsMetadataSeparatelyFromTheProposal(t *testing.T) {
	text := `{"message":"Revisa la propuesta.","changes":[{"field":"name","value":"Violeta"}],"instruction_edits":[],"instruction_additions":[],"dialogue_changes":[],"knowledge_changes":[],"request_changes":[],"clarification_scope":"","resolved_scope":""}`
	envelope := strings.Replace(sample(text), Model, "gpt-6.3-astra", 1)
	for _, size := range []int{180 << 10, designEnvelopeLimit + 1} {
		body := strings.Replace(envelope, `"output":[`, `"output":[{"type":"reasoning","status":"completed","opaque":"`+strings.Repeat("x", size)+`"},`, 1)
		calls := 0
		transport := testTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		design, err := suggest(t.Context(), transport, "sk-"+strings.Repeat("k", 30), profile(), "Cambia el nombre a Violeta.", nil)
		if calls != 1 {
			t.Fatal("unexpected second charge")
		}
		if size > designEnvelopeLimit {
			if err != ErrUnavailable || design.Message != "" {
				t.Fatal("accepted unbounded design response", err)
			}
		} else if err != nil || design.Profile.Name != "Violeta" || design.Message != "Revisa la propuesta." {
			t.Fatal("lost a complete short proposal", err)
		}
	}
}

func TestDesignerReviewerOutputBudget(t *testing.T) {
	for _, effort := range []string{"max", "low"} {
		for _, phase := range []string{CheckRules, CheckScenarios, Synthesize} {
			raw, err := buildDesign(instructionProfile(), "Revisa las reglas.", nil, DesignOptions{Engine: DesignEngine{Model: "gpt-6.3-astra", Effort: effort}, Phase: phase})
			var request struct {
				Tokens int `json:"max_output_tokens"`
			}
			want := 10240
			if phase == Synthesize {
				want = 12288
			}
			if effort == "low" {
				want = 8192
			}
			if err != nil || json.Unmarshal(raw, &request) != nil || request.Tokens != want {
				t.Fatal(err, phase, effort, request.Tokens)
			}
		}
	}
}
