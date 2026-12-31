package aibot

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

func instructionProfile() domain.AIBotProfile {
	p := profile()
	p.Instructions = []domain.AIBotInstruction{
		{ID: uuid.NewString(), Text: "Saluda en el primer mensaje."},
		{ID: uuid.NewString(), Text: "Emplea una lista.", Disabled: true},
		{ID: uuid.NewString(), Text: "Concluye con una pregunta."},
	}
	return p
}

func TestAIBotDesignerEditsByNumberAndAddsRows(t *testing.T) {
	base := instructionProfile()
	expected := base.Clone()
	expected.Instructions[1].Text = "Usa una lista numerada."
	expected.Instructions[2].Text = "Haz una pregunta de cierre breve."
	transport := testTransport(func(r *http.Request) (*http.Response, error) {
		var body struct {
			Instructions string
			Input        []turn
			Text         struct {
				Format struct {
					Schema struct{ Required []string }
				}
			}
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Instructions != designRules || len(body.Input) != 2 || body.Input[0].Role != "user" ||
			!slices.Equal(body.Text.Format.Schema.Required, []string{"message", "changes", "instruction_edits", "instruction_additions", "dialogue_changes", "knowledge_changes", "request_changes", "clarification_scope", "resolved_scope"}) {
			t.Fatal("missing structured instruction operations")
		}
		var input struct {
			Instructions                                         []numberedInstruction
			Knowledge, Boundaries, Examples, Personality, Topics string
		}
		if json.Unmarshal([]byte(body.Input[0].Content), &input) != nil ||
			len(input.Instructions) != len(base.Instructions) || input.Knowledge != base.Knowledge ||
			input.Personality != base.Personality || input.Topics != base.Topics || input.Examples != base.Examples ||
			input.Boundaries != base.Boundaries {
			t.Fatal("partial design context")
		}
		for i, row := range base.Instructions {
			got := input.Instructions[i]
			if got.Number != i+1 || got.Text != row.Text || got.Disabled != row.Disabled || strings.Contains(body.Input[0].Content, row.ID) {
				t.Fatal("missing row, changed order or internal ID exposed")
			}
		}
		output := `{"message":" Revisa los cambios. ","changes":[],
			"instruction_edits":[{"number":3,"text":"Haz una pregunta de cierre breve."},{"number":2,"text":" Usa una lista numerada. "}],
			"instruction_additions":[" Evita abreviaturas. "],"dialogue_changes":[],"knowledge_changes":[],"request_changes":[],"clarification_scope":"","resolved_scope":""}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(strings.Replace(sample(output), Model, "gpt-6.3-astra", 1)))}, nil
	})
	next, err := suggest(context.Background(), transport, "sk-"+strings.Repeat("a", 25), base, "Revisa mis instrucciones.", nil)
	if err != nil || next.Message != "Revisa los cambios." || len(next.Profile.Instructions) != 4 {
		t.Fatal("missing row operations")
	}
	added := next.Profile.Instructions[3]
	id, err := uuid.Parse(added.ID)
	if err != nil || id == uuid.Nil || id.String() != added.ID || id.Version() != 4 || added.Disabled || added.Text != "Evita abreviaturas." {
		t.Fatal("new instruction missing a server-generated ID")
	}
	expected.Instructions = append(expected.Instructions, added)
	if !next.Profile.Equal(expected) || base.Instructions[1].Text != "Emplea una lista." {
		t.Fatal("proposal modified unrelated data or aliased the original")
	}
	again, err := parseDesign(`{"message":"Listo","changes":[],"instruction_edits":[{"number":4,"text":"Escribe palabras completas."}],"instruction_additions":[]}`, next.Profile)
	if err != nil || len(again.Profile.Instructions) != 4 || again.Profile.Instructions[3].ID != added.ID ||
		again.Profile.Instructions[3].Text != "Escribe palabras completas." || !next.Profile.Equal(expected) {
		t.Fatal("a follow-up must update the same proposed row")
	}
}

func TestAIBotDesignerRejectsUnsafeInstructionOperationsAtomically(t *testing.T) {
	base := instructionProfile()
	before := base.Clone()
	for name, operations := range map[string]string{
		"missing":       `"instruction_edits":[]`,
		"null":          `"instruction_edits":null,"instruction_additions":[]`,
		"zero":          `"instruction_edits":[{"number":0,"text":"Otra"}],"instruction_additions":[]`,
		"new reference": `"instruction_edits":[{"number":4,"text":"Otra"}],"instruction_additions":["Más"]`,
		"repeated":      `"instruction_edits":[{"number":1,"text":"Una"},{"number":1,"text":"Otra"}],"instruction_additions":[]`,
		"empty":         `"instruction_edits":[{"number":1,"text":"  "}],"instruction_additions":[]`,
		"disable":       `"instruction_edits":[{"number":1,"text":"Otra","disabled":true}],"instruction_additions":[]`,
		"explicit id":   `"instruction_edits":[],"instruction_additions":[{"id":"inventado","text":"Otra"}]`,
		"delete":        `"instruction_edits":[],"instruction_additions":[],"delete":[1]`,
		"duplicate":     `"instruction_edits":[{"number":1,"text":"Otra"}],"instruction_additions":["  EMPLEA  una lista. "]`,
		"swap":          `"instruction_edits":[{"number":1,"text":"Emplea una lista."},{"number":2,"text":"Saluda en el primer mensaje."}],"instruction_additions":[]`,
		"secret":        `"instruction_edits":[{"number":1,"text":"Otra"}],"instruction_additions":["sk-` + strings.Repeat("a", 30) + `"]`,
		"too long":      `"instruction_edits":[],"instruction_additions":["` + strings.Repeat("ñ", 1001) + `"]`,
	} {
		t.Run(name, func(t *testing.T) {
			output := `{"message":"Cambio","changes":[{"field":"name","value":"Sol"}],` + operations + `}`
			proposal, err := parseDesign(output, base)
			if !errors.Is(err, ErrUnsafe) || proposal.Message != "" || !proposal.Profile.Equal(domain.AIBotProfile{}) || !base.Equal(before) {
				t.Fatal("invalid edit accepted or partially applied")
			}
		})
	}
}

func TestAIBotDesignerChecksReturnedProfile(t *testing.T) {
	base := instructionProfile()
	base.HandoffMode = "confirm"
	base.HandoffPrompt = "¿Quieres hablar con el equipo?"
	base.HandoffNotice = "Tu consulta quedó pendiente."
	for _, alter := range []func(*domain.AIBotProfile){
		func(p *domain.AIBotProfile) { p.HandoffMode = "direct" },
		func(p *domain.AIBotProfile) { p.HandoffPrompt = "" },
		func(p *domain.AIBotProfile) { p.HandoffNotice = "" },
		func(p *domain.AIBotProfile) { p.Instructions = p.Instructions[1:] },
		func(p *domain.AIBotProfile) { p.Instructions[1].Disabled = false },
		func(p *domain.AIBotProfile) { p.Instructions[1].ID = uuid.NewString() },
		func(p *domain.AIBotProfile) {
			p.Instructions[0], p.Instructions[1] = p.Instructions[1], p.Instructions[0]
		},
		func(p *domain.AIBotProfile) {
			p.Instructions = append(p.Instructions, domain.AIBotInstruction{ID: uuid.NewString(), Text: "Otra", Disabled: true})
		},
		func(p *domain.AIBotProfile) { p.Boundaries = "" },
		func(p *domain.AIBotProfile) { p.Model = "gpt-6.2-sol" },
	} {
		proposal := Design{Message: "Revisa los cambios.", Profile: base.Clone()}
		alter(&proposal.Profile)
		if proposal.ValidFor(base) {
			t.Fatal("untrusted proposal replaced protected state")
		}
	}
}

func TestAIBotModelsAndDesignContract(t *testing.T) {
	key := "sk-" + strings.Repeat("a", 34)
	q := "Configura un asesor de horarios"
	h := []domain.AIBotTurn{{Question: "Crea un asistente", Answer: "¿Para qué?"}}
	for _, model := range domain.AIBotModels() {
		t.Run(model, func(t *testing.T) {
			var calls int
			transport := testTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				var request struct {
					Model     string
					Store     *bool
					Reasoning struct{ Effort string }
					Input     []turn
					Tools     []any
					Budget    int `json:"max_output_tokens"`
					Text      struct {
						Format struct {
							Name   string
							Strict bool
						}
					}
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Fatal(err)
				}
				if request.Store == nil || *request.Store || request.Tools == nil || len(request.Tools) > 0 ||
					!request.Text.Format.Strict || r.URL.String() != endpoint || r.Header.Get("Authorization") != "Bearer "+key {
					t.Fatal("untrusted request")
				}
				expected := model
				var output string
				switch request.Text.Format.Name {
				case "assistant_draft":
					expected = "gpt-6.3-astra"
					if request.Model != expected || request.Reasoning.Effort != "max" || request.Budget < 8192 {
						t.Fatal("design model must be independent of the reply model")
					}
					if len(request.Input) != 4 || request.Input[3].Content != q || request.Input[2].Role != "assistant" {
						t.Fatal("missing follow-up context")
					}
					output = `{"instruction_edits":[],"instruction_additions":[],"message":"¿Qué horario?","changes":[{"field":"name","value":"Sol"},{"field":"topics","value":"Horarios"}],"dialogue_changes":[],"knowledge_changes":[],"request_changes":[],"clarification_scope":"Horario","resolved_scope":""}`
				case "whatsapp_reply":
					low := model == "gpt-6.2-sol" || model == "gpt-6.3-astra"
					if request.Model != model || low && (request.Reasoning.Effort != "low" || request.Budget < 1200) ||
						!low && request.Reasoning.Effort != "none" {
						t.Fatal("invalid reasoning budget")
					}
					output = `{"text":"De lunes a viernes.","safety":"clear","intent":"answer","media_index":0}`
				default:
					t.Fatal("unexpected output contract")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(strings.Replace(sample(output), Model, expected, 1)))}, nil
			})
			p := domain.AIBotProfile{Model: model, Tone: "friendly", Knowledge: "De lunes a viernes."}
			a, err := suggest(context.Background(), transport, key, p, q, h)
			if err != nil || a.Profile.Name != "Sol" || p.Name != "" || a.Profile.Model != model || a.Profile.Knowledge != p.Knowledge || calls != 1 {
				t.Fatal("proposal was lost or applied to the wrong fields")
			}
			p = profile()
			p.Model = model
			answer, err := respond(context.Background(), transport, key, p, "¿Cuándo abren?", nil)
			if err != nil || answer.Text != "De lunes a viernes." || calls != 2 {
				t.Fatal("model not used for replies")
			}
		})
	}
}

func TestAIBotDesignFailClosed(t *testing.T) {
	p := domain.AIBotProfile{Tone: "friendly", Model: "gpt-6.1-terra"}
	out, err := parseDesign(`{"instruction_edits":[],"instruction_additions":[],"message":"¿Cuándo abren?","changes":[]}`, p)
	if err != nil || !out.Profile.Equal(p) {
		t.Fatal("a clarifying question must not change the profile")
	}
	for _, s := range []string{
		`{"instruction_edits":[],"instruction_additions":[],"message":"a","changes":[{"field":"model","value":"gpt-6.3-astra"}]}`,
		`{"instruction_edits":[],"instruction_additions":[],"message":"a","changes":[{"field":"audience","value":"all"}]}`,
		`{"instruction_edits":[],"instruction_additions":[],"message":"a","changes":[{"field":"tone","value":"other"}]}`,
		`{"instruction_edits":[],"instruction_additions":[],"message":"a","changes":[{"field":"knowledge","value":"  "}]}`,
		`{"instruction_edits":[],"instruction_additions":[],"message":"a","changes":[{"field":"name","value":"a"},{"field":"name","value":"b"}]}`,
		`{"instruction_edits":[],"instruction_additions":[],"message":"a","changes":[{"field":"name","value":"a","extra":true}]}`,
		`{"instruction_edits":[],"instruction_additions":[],"message":"a","changes":[{"field":"name","value":"` + strings.Repeat("a", 65) + `"}]}`,
		`{"instruction_edits":[],"instruction_additions":[],"message":"a","changes":[{"field":"examples","value":"sk-xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"}]}`,
		`{"instruction_edits":[],"instruction_additions":[],"message":"sk-xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx","changes":[]}`,
		`{"instruction_edits":[],"instruction_additions":[],"message":"a","changes":null}`, `{"instruction_edits":[],"instruction_additions":[],"message":"a","changes":[]}{}`, `{"instruction_edits":[],"instruction_additions":[],"message":"a","changes":[],"devices":[]}`,
	} {
		if a, err := parseDesign(s, p); !errors.Is(err, ErrUnsafe) || a.Message != "" || !a.Profile.Equal(domain.AIBotProfile{}) {
			t.Fatal("unsafe or malformed proposal")
		}
	}
	key := "sk-" + strings.Repeat("x", 30)
	var calls int
	transport := testTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(sample(`{"instruction_edits":[],"instruction_additions":[],"message":"a","changes":[]}`)))}, nil
	})
	for _, q := range []string{"", "  ", key, strings.Repeat("a", 2001)} {
		if _, err := suggest(context.Background(), transport, key, p, q, nil); !errors.Is(err, ErrUnsafe) || calls != 0 {
			t.Fatal("invalid input reached provider")
		}
	}
	if _, err := suggest(context.Background(), transport, key, p, "Hola", nil); !errors.Is(err, ErrUnsafe) || calls != 1 {
		t.Fatal("wrong model accepted")
	}
	p.Model = "foreign"
	if _, err := suggest(context.Background(), transport, key, p, "Hola", nil); !errors.Is(err, ErrUnsafe) || calls != 1 {
		t.Fatal("arbitrary routing accepted")
	}
}
