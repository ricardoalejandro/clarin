package aibot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"io"
	"net/http"
	"strings"
	"testing"
)

func fullDesignProfile(t *testing.T) domain.AIBotProfile {
	t.Helper()
	p := profile()
	p.Instructions = nil
	p.Personality = strings.Repeat("p", 970)
	for i := range 11 {
		size := 430
		if i == 9 {
			size = 438
		}
		if i == 10 {
			size = 995
		}
		p.Instructions = append(p.Instructions, domain.AIBotInstruction{ID: uuid.NewString(), Text: fmt.Sprintf("%02d", i) + strings.Repeat("ñ", size-2), Disabled: i == 1})
	}
	for i := range 20 {
		size := 366
		if i == 19 {
			size += 13
		}
		p.Dialogues = append(p.Dialogues, domain.AIAgentDialogue{ID: uuid.NewString(), Question: fmt.Sprintf("%02d", i), Answer: strings.Repeat("a", size), Disabled: i == 3})
	}
	if err := p.ValidateDraft(); err != nil {
		t.Fatal(err)
	}
	return p
}
func TestDesignerCapacityAndFullList(t *testing.T) {
	p := fullDesignProfile(t)
	for _, phase := range []string{"", CheckRules, CheckScenarios, Synthesize} {
		data, err := buildDesign(p, "Revisar", nil, DesignOptions{Phase: phase})
		var payload struct{ Input []turn }
		if err != nil || json.Unmarshal(data, &payload) != nil {
			t.Fatal(err)
		}
		var info struct {
			Remaining struct {
				Instructions, Dialogues capacity
				Personality             int
			}
		}
		if json.Unmarshal([]byte(payload.Input[0].Content), &info) != nil {
			t.Fatal("bad projection")
		}
		r := info.Remaining
		if r.Instructions.Rows != 9 || r.Instructions.Text != 2697 || r.Instructions.PerRow[10] != 5 || r.Personality != 30 || r.Dialogues.Rows != 0 || r.Dialogues.Text != 627 || strings.Contains(string(data), p.Dialogues[6].ID) {
			t.Fatal(phase, r)
		}
	}
	const prefix = `{"message":"Listo","changes":[],"instruction_edits":[],"instruction_additions":[],"dialogue_changes":`
	for _, n := range []int{0, 4, 7} {
		proposal, err := parseDesign(fmt.Sprintf(prefix+`[{"number":%d,"question":"Fecha","answer":"*Lunes*"}]}`, n), p)
		if n == 7 {
			want := p.Clone()
			want.Dialogues[6].Question = "Fecha"
			want.Dialogues[6].Answer = "*Lunes*"
			if err != nil || !proposal.Profile.Equal(want) {
				t.Fatal("edit lost identity", err)
			}
		} else {
			var issue *DesignIssue
			if !errors.As(err, &issue) || issue.Code != map[int]string{0: "list_full", 4: "paused"}[n] || proposal.Message != "" {
				t.Fatal(err)
			}
		}
	}
	for _, test := range []struct {
		name string
		edit func(*domain.AIBotProfile)
		code string
	}{
		{"unchanged", func(*domain.AIBotProfile) {}, ""},
		{"five", func(d *domain.AIBotProfile) { d.Instructions[10].Text += strings.Repeat("😊", 5) }, ""},
		{"six", func(d *domain.AIBotProfile) { d.Instructions[10].Text += strings.Repeat("😊", 6) }, "field_limit"},
		{"full", func(d *domain.AIBotProfile) { d.Dialogues[6].Answer += strings.Repeat("á", 627) }, ""},
		{"total", func(d *domain.AIBotProfile) { d.Dialogues[6].Answer += strings.Repeat("á", 628) }, "total_limit"},
		{"over", func(d *domain.AIBotProfile) { d.Dialogues[6].Answer = strings.Repeat("á", 1201) }, "field_limit"},
		{"paused", func(d *domain.AIBotProfile) { d.Instructions[1].Text = "privado" }, "paused"},
		{"protected", func(d *domain.AIBotProfile) { d.MemoryEnabled = !p.MemoryEnabled }, "protected"},
	} {
		t.Run(test.name, func(t *testing.T) {
			proposal := Design{Message: "Ya está configurado", Profile: p.Clone()}
			test.edit(&proposal.Profile)
			err := proposal.ValidateFor(p)
			if test.code == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var d *DesignIssue
			if !errors.As(err, &d) || d.Code != test.code || strings.Contains(err.Error(), "privado") {
				t.Fatal(err)
			}
			if test.name == "six" && (d.Number != 11 || d.Limit != 1000 || d.Actual != 1001) {
				t.Fatal(d)
			}
		})
	}
}

func TestDesignerRefusalAndUntrustedFailure(t *testing.T) {
	for code, data := range map[string]string{
		"refusal":        `{"status":"completed","model":"gpt-6.3-astra","output":[{"role":"assistant","status":"completed","type":"message","content":[{"type":"refusal","refusal":"privado"}]}]}`,
		"model_mismatch": `{"model":"different","status":"completed"}`,
		"unreadable":     `<html>privado</html>`,
	} {
		wire := testTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
		})
		_, err := suggest(context.Background(), wire, "sk-"+strings.Repeat("a", 30), profile(), "Revisa", nil)
		var d *DesignIssue
		if !errors.As(err, &d) || d.Code != code || strings.Contains(d.Error(), "privado") {
			t.Fatal(code, err)
		}
	}
}
