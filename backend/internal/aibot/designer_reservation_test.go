package aibot

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/naperu/clarin/internal/domain"
)

func TestDesignReservationContextAllPhases(t *testing.T) {
	p := rehearsal(t)
	c := &p.RuntimeConversation
	for i := range c.Sessions[:2] {
		c.Sessions[i].AutoReserve, c.Sessions[i].ManualReminder = true, true
	}
	c.Sessions[2].Location = "Sala de prueba"
	c.Sessions = append(c.Sessions,
		domain.AIAgentSession{ActivityID: "event/internal", Title: "No duplicar CRM"},
		domain.AIAgentSession{Disabled: true, Title: "No mostrar sesión pausada"},
	)
	before := p.Clone()
	a := &DesignAgenda{Today: c.Today, Items: []DesignAgendaItem{{Number: 1, Kind: "ficha", Content: "Información"}}}
	a.AddLocalSessions(p)
	if !reflect.DeepEqual(p, before) || len(a.Items) != 4 || a.Items[0].Booking != "" ||
		a.Items[1].Number != 2 || !strings.Contains(a.Items[1].Booking, "Aviso de recordatorio habilitado") ||
		a.Items[2].Booking != a.Items[1].Booking || a.Items[3].Number != 4 || a.Items[3].Booking != "Revisión manual" ||
		!strings.Contains(a.Items[3].Content, "Sala de prueba") {
		t.Fatal("designer must distinguish active local sessions without changing the draft", a.Items)
	}
	f := Finding{Source: "agenda", Number: 2, Evidence: "Reserva automática activa", Effect: "El cierre anuncia una revisión.", Suggestion: "Ajustar el cierre a cada modalidad."}
	if !ValidFindings([]Finding{f}, p, a) {
		t.Fatal("review cannot cite the verified booking mode")
	}
	f.Number = 4
	if ValidFindings([]Finding{f}, p, a) {
		t.Fatal("review attributed a booking to a manual session")
	}
	for _, phase := range []string{"", CheckRules, CheckScenarios, Synthesize} {
		raw, err := buildDesign(p, "¿Cuándo se confirma?", nil, DesignOptions{Phase: phase, Agenda: a})
		var wire struct {
			Instructions string
			Input        []turn
		}
		var first struct{ Agenda DesignAgenda }
		if err != nil || json.Unmarshal(raw, &wire) != nil || len(wire.Input) != 2 ||
			json.Unmarshal([]byte(wire.Input[0].Content), &first) != nil || !reflect.DeepEqual(first.Agenda, *a) ||
			strings.Contains(wire.Input[0].Content, c.Sessions[0].ID) || strings.Contains(wire.Instructions, "Sala de prueba") ||
			!strings.Contains(wire.Instructions, "El campo booking") || !strings.Contains(wire.Instructions, "revisión en Chats es interna") ||
			strings.Contains(wire.Instructions, "El acuse solo procede al guardar para revisión") {
			t.Fatalf("phase %q changed authority, evidence or agenda privacy: %v", phase, err)
		}
	}
}

func TestDesignReservationContextRespectsTheEffectivePolicy(t *testing.T) {
	for _, mode := range []string{"auto", "paused rule", "missing date", "other purpose", "no policy", "blocked"} {
		t.Run(mode, func(t *testing.T) {
			p := rehearsal(t)
			c := &p.RuntimeConversation
			c.Sessions = c.Sessions[:1]
			c.Sessions[0].AutoReserve = true
			switch mode {
			case "paused rule":
				for i := range p.Instructions {
					if p.Instructions[i].ID == p.RequestPolicy.InstructionIDs[0] {
						p.Instructions[i].Disabled = true
					}
				}
			case "missing date":
				p.RequestPolicy.Required = []string{"full_name", "email"}
				p.RequestPolicy.SharedWhenExplicit = nil
			case "other purpose":
				p.RequestPolicy.Purpose = "inquiry"
			case "no policy":
				p.RequestPolicy = nil
			case "blocked":
				c.Blocked = true
			}
			a := &DesignAgenda{}
			a.AddLocalSessions(p)
			want := "Reserva automática en pausa. Sin aviso de recordatorio."
			if mode == "auto" {
				want = "Reserva automática activa. Sin aviso de recordatorio."
			}
			if len(a.Items) != 1 || a.Items[0].Booking != want {
				t.Fatal("the draft and live intake disagree", a.Items)
			}
		})
	}
}
