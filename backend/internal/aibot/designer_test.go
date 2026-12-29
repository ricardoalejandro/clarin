package aibot

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/naperu/clarin/internal/domain"
)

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
				if request.Store == nil || *request.Store || request.Model != model || request.Tools == nil || len(request.Tools) > 0 ||
					!request.Text.Format.Strict || r.URL.String() != endpoint || r.Header.Get("Authorization") != "Bearer "+key {
					t.Fatal("untrusted request")
				}
				low := model == "gpt-6.2-sol" || model == "gpt-6.3-astra"
				if low && (request.Reasoning.Effort != "low" || request.Budget < 1200) ||
					!low && request.Reasoning.Effort != "none" {
					t.Fatal("invalid reasoning budget")
				}
				var output string
				switch request.Text.Format.Name {
				case "assistant_draft":
					if len(request.Input) != 3 || request.Input[2].Content != q || request.Input[1].Role != "assistant" {
						t.Fatal("missing follow-up context")
					}
					output = `{"message":"¿Qué horario?","changes":[{"field":"name","value":"Sol"},{"field":"topics","value":"Horarios"}]}`
				case "whatsapp_reply":
					output = `{"text":"De lunes a viernes.","handoff":false}`
				default:
					t.Fatal("unexpected output contract")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(strings.Replace(sample(output), Model, model, 1)))}, nil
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
	out, err := parseDesign(`{"message":"¿Cuándo abren?","changes":[]}`, p)
	if err != nil || out.Profile != p {
		t.Fatal("a clarifying question must not change the profile")
	}
	for _, s := range []string{
		`{"message":"a","changes":[{"field":"model","value":"gpt-6.3-astra"}]}`,
		`{"message":"a","changes":[{"field":"audience","value":"all"}]}`,
		`{"message":"a","changes":[{"field":"tone","value":"other"}]}`,
		`{"message":"a","changes":[{"field":"knowledge","value":"  "}]}`,
		`{"message":"a","changes":[{"field":"name","value":"a"},{"field":"name","value":"b"}]}`,
		`{"message":"a","changes":[{"field":"name","value":"a","extra":true}]}`,
		`{"message":"a","changes":[{"field":"name","value":"` + strings.Repeat("a", 65) + `"}]}`,
		`{"message":"a","changes":[{"field":"examples","value":"sk-xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"}]}`,
		`{"message":"sk-xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx","changes":[]}`,
		`{"message":"a","changes":null}`, `{"message":"a","changes":[]}{}`, `{"message":"a","changes":[],"devices":[]}`,
	} {
		if a, err := parseDesign(s, p); !errors.Is(err, ErrUnsafe) || a != (Design{}) {
			t.Fatal("unsafe or malformed proposal")
		}
	}
	key := "sk-" + strings.Repeat("x", 30)
	var calls int
	transport := testTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(sample(`{"message":"a","changes":[]}`)))}, nil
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
