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
	fields := missing(p, r)
	for _, k := range fields {
		if k == "participation_date" {
			for _, s := range offeredDates(c, r.Activity) {
				_, label := sessionDetails(s)
				available = append(available, label)
			}
		}
		pending = append(pending, fieldLabels[k])
	}
	msg := "¿Me compartes " + humanList(pending) + "?"
	if len(available) > 0 && len(available) <= 3 {
		msg += "\n• " + strings.Join(available, "\n• ")
	}
	if len(available) == 0 && slices.Contains(fields, "participation_date") && !slices.ContainsFunc(c.Sessions, func(s domain.AIAgentSession) bool { return s.ActivityID == r.Activity && !s.Disabled }) {
		msg += " Aún no tengo una sesión vigente para validar la fecha."
	}
	return msg
}

// These fragments use the validated participant and agenda, never a model
// assertion of success. The worker releases the composed text only on commit.
func intakePurpose(p *domain.AIRequestPolicy, r domain.AIRequestPerson) string {
	switch p.Purpose {
	case "event_interest":
		if r.Activity != p.Purpose && r.Title != "" {
			return "Para que el equipo revise la solicitud de participación en «" + r.Title + "», "
		}
		return "Para que el equipo revise la solicitud de participación, "
	case "quote":
		return "Para que el equipo prepare la cotización, "
	case "reservation":
		return "Para que el equipo revise la solicitud de reserva, "
	default:
		return "Para que el equipo revise la consulta, "
	}
}

func firstReceipt(p *domain.AIRequestPolicy, r domain.AIRequestPerson, c domain.AIConversationContext, single bool) string {
	if p.Purpose != "event_interest" {
		return "Recibí la solicitud para que el equipo la revise."
	}
	thanks := "Gracias. "
	subject := "la solicitud"
	if single {
		if r.Role == "primary" {
			subject = "tu solicitud"
		}
		if first := strings.Fields(r.Fields["full_name"]); len(first) > 0 && fullName(r.Fields["full_name"]) {
			if r.Role == "primary" {
				thanks = "Gracias, " + first[0] + ". "
			} else {
				subject += " de " + first[0]
			}
		}
	}
	when := ""
	for _, s := range c.Sessions {
		if s.ID == r.Session && s.ActivityID == r.Activity && !s.Disabled {
			date, label := sessionDetails(s)
			if date != "" && date == r.Fields["participation_date"] && label == r.SessionLabel {
				when = " para el " + strings.Replace(label, " · ", " a las ", 1)
			}
			break
		}
	}
	if !single {
		return "Solicitud recibida" + when + "."
	}
	return thanks + "Recibí " + subject + when + ". Falta que el equipo la revise. La participación aún está por confirmar."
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
		if k == "mobile" && len(ids) > 1 {
			label = "un celular de contacto indicando a quién pertenece"
		} else if len(ids) > 1 {
			label += " de cada persona"
		} else if len(targets) > 1 || people[ids[0]].Role != "primary" {
			if people[ids[0]].Role == "primary" {
				label = "tu " + fieldLabels[k]
			} else {
				label += " de " + participantLabel(people[ids[0]], ids[0])
			}
		} else if k == "age" || k == "mobile" {
			label = "tu " + fieldLabels[k]
		}
		labels = append(labels, label)
	}
	if len(labels) == 0 {
		return ""
	}
	suffix := "Es opcional."
	if len(labels) > 1 {
		suffix = "Ambos datos son opcionales."
		if len(labels) > 2 {
			suffix = "Estos datos son opcionales."
		}
	}
	return "Si deseas, también puedes compartir " + humanList(labels) + ". " + suffix
}

func groupStatus(people []domain.AIRequestPerson) TurnPlan {
	var pending, reviewed, incomplete int
	for _, r := range people {
		switch r.State {
		case "pending":
			pending++
		case "reviewed":
			reviewed++
		case "draft":
			incomplete++
		default:
			return clarifyIntake("¿De qué solicitud te gustaría conocer el estado?")
		}
	}
	lines := []string{"Hay " + strconv.Itoa(len(people)) + " solicitudes en esta conversación."}
	for _, state := range []struct {
		count     int
		one, many string
	}{
		{pending, "pendiente de revisión", "pendientes de revisión"},
		{reviewed, "revisada por el equipo", "revisadas por el equipo"},
		{incomplete, "con datos por completar", "con datos por completar"},
	} {
		if state.count == 0 {
			continue
		}
		label := state.many
		if state.count == 1 {
			label = state.one
		}
		lines = append(lines, "• "+strconv.Itoa(state.count)+" "+label)
	}
	lines = append(lines, "La revisión no confirma una plaza.")
	return TurnPlan{Intake: true, Reply: domain.AIBotReply{Text: strings.Join(lines, "\n")}}
}

func statusFor(p *domain.AIRequestPolicy, c domain.AIConversationContext, idx int) TurnPlan {
	r := c.People[idx]
	out := TurnPlan{Intake: true}
	switch {
	case r.State == "draft":
		out.Question = fieldsQuestion(p, c, idx)
		out.Reply.Text = askMissing(p, r, c)
	case r.Kind == "cancellation" && r.State == "reviewed":
		out.Reply.Text = "El equipo revisó tu pedido de cancelación. Puedo ayudarte a consultar el resultado."
	case r.Kind == "cancellation":
		out.Reply.Text = "El pedido de cancelación sigue pendiente de revisión por el equipo."
	case r.State == "reviewed":
		out.Reply.Text = "El equipo revisó la solicitud. Esto no confirma una plaza."
	default:
		out.Reply.Text = "Tu solicitud está pendiente de revisión por el equipo. Eso no confirma una plaza."
	}
	return out
}
