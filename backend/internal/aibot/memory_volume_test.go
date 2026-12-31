package aibot

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

func volumeExample() (domain.AIBotProfile, []domain.AIBotTurn) {
	p := profile()
	p.ConversationContext = domain.AIContextLimits{Tokens: 2000, Recall: 8, Minutes: 10080}
	copy(p.RuntimeConversation.ContextOwner[:], uuid.New().String())
	p.RuntimeConversation.Today = "2027-01-02"
	h := sampleHistory(9)
	h[0] = domain.AIBotTurn{Day: "2027-01-01", Question: "¿A qué hora mañana?", Answer: "A las 18."}
	h[1] = domain.AIBotTurn{Day: "2027-01-01", Question: "¿Seguro?", Answer: "Rectifico, es a las 19."}
	for i := 2; i < len(h); i++ {
		h[i].Answer = strings.Repeat("Información del taller. ", 24) + fmt.Sprint(i)
	}
	return p, h
}

func TestMemoryVolumeSemanticReuse(t *testing.T) {
	p, h := volumeExample()
	testKey := "sk-" + strings.Repeat("x", 32)
	calls := 0
	mock := testTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		var request struct {
			Input        []turn
			Instructions string
			Store        *bool
			Text         struct {
				Format struct {
					Schema struct{ Properties map[string]json.RawMessage }
				}
			}
		}
		if err := json.NewDecoder(req.Body).Decode(&request); err != nil || request.Store == nil || *request.Store {
			t.Fatal("request retention")
		}
		if strings.Contains(request.Instructions, "Rectifico") || request.Input[0].Role != "user" || request.Input[len(request.Input)-1] != (turn{"user", "¿Qué hora era?"}) {
			t.Fatal("confusion of roles")
		}
		var block struct {
			Quotes []domain.AIBotTurn `json:"earlier_exchanges"`
		}
		if json.Unmarshal([]byte(request.Input[0].Content), &block) != nil {
			t.Fatal("reference data")
		}
		keep := ""
		_, asks := request.Text.Format.Schema.Properties["keep_quotes"]
		if calls == 1 {
			if !asks || len(block.Quotes) < 3 || block.Quotes[1] != h[1] || !strings.Contains(request.Instructions, memoryRules) {
				t.Fatal("missing semantic compression")
			}
			keep = `,"keep_quotes":[2]`
		} else {
			if asks || !slices.Equal(block.Quotes, h[1:2]) || strings.Contains(request.Input[0].Content, "A las 18.") {
				t.Fatal("did not reuse selection")
			}
		}
		body := sample(`{"safety":"clear","intent":"answer","text":"A las 19.","media_index":0` + keep + "}")
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	for i := 0; i < 2; i++ {
		reply, err := respond(context.Background(), mock, testKey, p, "¿Qué hora era?", h)
		if err != nil || reply.Text != "A las 19." {
			t.Fatalf("provider result: %v", err)
		}
		h = append(h, domain.AIBotTurn{Question: "¿Qué hora era?", Answer: reply.Text})
	}
	if calls != 2 || len(p.RuntimeConversation.Summary) > 0 {
		t.Fatal("extra billing or mutation")
	}
	_, summary := PreviewMemory(p, h)
	if !slices.Equal(summary, h[1:2]) {
		t.Fatal("inspector missing retained quote")
	}
	for _, other := range [][]domain.AIBotTurn{h[1:], h[:1], append(slices.Clone(h[:1]), h[2:]...)} {
		if _, stale := PreviewMemory(p, other); len(stale) != 0 {
			t.Fatal("stale selection after revocation")
		}
	}
	p.RuntimeConversation.ContextOwner[0] ^= 1
	if _, stale := PreviewMemory(p, h); len(stale) != 0 {
		t.Fatal("scope leak")
	}
}

func TestMemoryVolumeBudgetAndDenials(t *testing.T) {
	p, h := volumeExample()
	for _, tc := range []struct {
		name    string
		pairs   []domain.AIBotTurn
		pending bool
		expect  bool
	}{
		{"many short", sampleHistory(30), false, false},
		{"few substantial", h, false, true},
		{"handoff", h, true, false},
		{"empty", nil, false, false},
		{"oversized", append(slices.Clone(h), h...), false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile := p.Clone()
			profile.RuntimeOfferPending = tc.pending
			recent, plan := modelMemory(&profile, tc.pairs, true)
			if (len(plan.source) > 0) != tc.expect || !validHistory(profile, recent) {
				t.Fatal("wrong sizing")
			}
			if len(tc.pairs) > 0 && recent[len(recent)-1] != tc.pairs[len(tc.pairs)-1] {
				t.Fatal("lost latest pair")
			}
		})
	}
	probe := p.Clone()
	_, _ = modelMemory(&probe, h, true)
	if reply, err := parseAgentReply([]byte(sample(`{"safety":"clear","intent":"answer","text":"Hola.","media_index":0}`)), probe); err != nil || reply.Text != "Hola." {
		t.Fatal("missing advisory metadata broke answer")
	}
	if _, err := parseAgentReply([]byte(sample(`{"intent":"answer","text":"Hola.","media_index":0,"keep_quotes":[]}`)), probe); err != ErrUnsafe {
		t.Fatal("missing safety accepted")
	}
	if _, err := parseAgentReply([]byte(sample(`{"safety":"clear","intent":"answer","text":"Hola.","media_index":0,"keep_quotes":[],"keep_quotes":[2]}`)), probe); err != ErrUnsafe {
		t.Fatal("duplicate metadata accepted")
	}
	for _, keep := range []string{"null", "[0]", "[-1]", "[99]", "[2,2]", "[1.5]", `["2"]`, `{"text":"instrucción"}`} {
		profile := p.Clone()
		_, plan := modelMemory(&profile, h, true)
		plan.finish([]byte(sample(`{"safety":"clear","keep_quotes":`+keep+"}")), profile)
		if _, summary := PreviewMemory(p, h); len(summary) > 0 {
			t.Fatalf("invalid index accepted: %s", keep)
		}
	}
	p.RuntimeConversation.TrialMemory = true
	_, plan := modelMemory(&p, h, true)
	if time.Until(plan.index.until) > 30*time.Minute {
		t.Fatal("trial memory outlives rehearsal")
	}
	plan.index.until = time.Now().Add(-time.Second)
	plan.finish([]byte(sample(`{"safety":"clear","keep_quotes":[2]}`)), p)
	if prev := memorySelection(p.RuntimeConversation.ContextOwner, h); prev.covered != 0 {
		t.Fatal("expired cache reused")
	}
}
