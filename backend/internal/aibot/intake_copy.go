package aibot

import (
	"slices"
	"strconv"
	"strings"

	"github.com/naperu/clarin/internal/domain"
)

func missing(p *domain.AIRequestPolicy, r domain.AIRequestPerson) []string {
	var fields []string
	for _, f := range p.Required {
		if r.Fields[f] == "" {
			fields = append(fields, f)
		}
	}
	return fields
}

func participantLabel(r domain.AIRequestPerson, i int) string {
	if name := strings.Fields(r.Fields["full_name"]); len(name) > 0 {
		return name[0]
	}
	if r.Role == "primary" {
		return "Tu solicitud"
	}
	return "Acompañante " + strconv.Itoa(max(i, 1))
}

func askMissing(p *domain.AIRequestPolicy, r domain.AIRequestPerson, c domain.AIConversationContext) string {
	var pending, available []string
	for _, k := range missing(p, r) {
		if k == "participation_date" {
			for _, s := range c.Sessions {
				if s.ActivityID == r.Activity {
					_, label := sessionDetails(s)
					available = append(available, label)
				}
			}
		}
		pending = append(pending, fieldLabels[k])
	}
	msg := "¿Me compartes " + humanList(pending) + "?"
	if len(available) > 0 && len(available) <= 3 {
		msg += "\n" + strings.Join(available, "  /  ")
	}
	if len(available) == 0 && slices.Contains(missing(p, r), "participation_date") {
		msg += " Aún no tengo una sesión vigente para validar la fecha."
	}
	return msg
}

func optionalPrompt(policy *domain.AIRequestPolicy, offers map[string][]int, people []domain.AIRequestPerson, targets []int) string {
	var labels []string
	for _, k := range policy.Optional {
		ids := offers[k]
		if len(ids) == 0 {
			continue
		}
		label := "el " + fieldLabels[k]
		if k == "age" {
			label = "la edad en años"
		}
		if k == "city" {
			label = "la ciudad"
		}
		if k == "quantity" {
			label = "la cantidad"
		}
		if k == "participation_date" {
			label = "la fecha de participación"
		}
		if k == "full_name" {
			label = "el nombre completo"
		}
		if len(ids) > 1 {
			label += " de cada persona"
		} else if len(targets) > 1 || people[ids[0]].Role != "primary" {
			label += " de " + participantLabel(people[ids[0]], ids[0])
		}
		labels = append(labels, label)
	}
	if len(labels) == 0 {
		return ""
	}
	return "Si deseas, también puedes compartir " + humanList(labels) + ". Es opcional."
}

func statusFor(p *domain.AIRequestPolicy, c domain.AIConversationContext, r domain.AIRequestPerson) TurnPlan {
	out := TurnPlan{Intake: true}
	switch {
	case r.State == "draft":
		out.Question = "fields"
		out.Reply.Text = askMissing(p, r, c)
	case r.Kind == "cancellation" && r.State == "reviewed":
		out.Reply.Text = "El equipo revisó tu pedido de cancelación. Puedo ayudarte a consultar el resultado."
	case r.Kind == "cancellation":
		out.Reply.Text = "El pedido de cancelación sigue pendiente de revisión por el equipo."
	case r.State == "reviewed":
		out.Reply.Text = "El equipo revisó la solicitud. Esto no confirma una plaza."
	default:
		out.Reply.Text = "Tu solicitud está pendiente de revisión por el equipo."
	}
	return out
}
