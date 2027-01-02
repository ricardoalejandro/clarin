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

type intakeStyle struct {
	presentation                          domain.AIRequestPresentation
	institutional, formal, plain, neutral bool
}

// Only select between local phrases. Never rewrite the operator's text,
// participant names, agenda titles or the model's free-form answer.
func (s intakeStyle) address(familiar, formal string) string {
	if s.formal {
		return formal
	}
	return familiar
}

func (s intakeStyle) emphasis(value string) string {
	if !s.institutional || s.plain || strings.ContainsAny(value, "*\n") || value == "" {
		return value
	}
	return "*" + value + "*"
}

func askMissing(p *domain.AIRequestPolicy, r domain.AIRequestPerson, c domain.AIConversationContext, first bool) string {
	return askMissingStyled(p, r, c, first, intakeStyle{})
}

func askMissingStyled(p *domain.AIRequestPolicy, r domain.AIRequestPerson, c domain.AIConversationContext, first bool, style intakeStyle) string {
	var pending, available []string
	fields := missing(p, r)
	for _, k := range fields {
		if k == "participation_date" {
			for _, s := range offeredDates(c, r.Activity) {
				_, label := sessionDetails(s)
				if date, hour, ok := strings.Cut(label, " · "); ok {
					label = date + " · " + style.emphasis(hour)
				} else {
					label = style.emphasis(label)
				}
				available = append(available, label)
			}
		}
		article := "el "
		switch k {
		case "participation_date", "age", "city", "quantity":
			article = "la "
		}
		if k == "full_name" || k == "email" || k == "mobile" || k == "city" {
			if r.Role == "primary" {
				article = style.address("tu ", "su ")
			} else if first && r.Role == "companion" {
				article = "su "
			}
		}
		field := fieldLabels[k]
		if len(fields) <= 2 {
			field = style.emphasis(field)
		}
		pending = append(pending, article+field)
	}
	intro, question := "", style.address("¿Me compartes ", "¿Me comparte ")
	if first {
		intro, question = style.intakePurpose(p, r), style.address("¿me compartes ", "¿me comparte ")
		if automatic, _ := automaticBooking(p, c, r.Activity); automatic {
			intro = style.bookingIntro(r)
		}
	}
	msg := intro + question + humanList(pending) + "?"
	if len(fields) == 1 && fields[0] == "participation_date" && len(available) > 1 {
		verb := style.address("prefieres", "prefiere")
		if r.Role == "companion" {
			verb = "prefiere"
			if !first {
				verb += style.address(" tu acompañante", " su acompañante")
			}
		}
		msg = intro + "¿Qué fecha " + verb + "?"
		if first {
			msg = intro + "¿qué fecha " + verb + "?"
		}
	}
	if text := approvedCopy(style.presentation, "collect", r, c, humanList(pending)); text != "" {
		msg = text
	}
	if len(available) > 0 && len(available) <= domain.MaxEventSessions {
		marker := "\n• "
		msg += marker + strings.Join(available, marker)
		if len(available) > 1 {
			msg += style.address("\nPuedes elegir varias fechas.", "\nPuede elegir varias fechas.")
		}
	}
	if len(available) == 0 && slices.Contains(fields, "participation_date") && !slices.ContainsFunc(c.Sessions, func(s domain.AIAgentSession) bool { return s.ActivityID == r.Activity && !s.Disabled }) {
		msg += " Aún no tengo una sesión vigente para validar la fecha."
	}
	return msg
}

// These fragments use the validated participant and agenda, never a model
// assertion of success. The worker releases the composed text only on commit.
func (style intakeStyle) intakePurpose(p *domain.AIRequestPolicy, r domain.AIRequestPerson) string {
	subject := style.address("tu solicitud", "su solicitud")
	if r.Role == "companion" {
		subject = style.address("la solicitud de tu acompañante", "la solicitud de su acompañante")
	}
	switch p.Purpose {
	case "event_interest":
		if r.Activity != p.Purpose && r.Title != "" {
			return "Para que el equipo revise " + subject + " en «" + r.Title + "», "
		}
		return "Para que el equipo revise " + subject + ", "
	case "quote":
		return "Para que el equipo prepare la cotización, "
	case "reservation":
		return "Para que el equipo revise la solicitud de reserva, "
	default:
		return "Para que el equipo revise la consulta, "
	}
}

// A stored date is historical evidence, not a promise that the original
// session is still offered. Compare the current snapshot before quoting it.
func activeRequestSession(p *domain.AIRequestPolicy, r domain.AIRequestPerson, c domain.AIConversationContext) bool {
	if !p.Allows("participation_date") || r.Session == "" {
		return false
	}
	for _, s := range c.Sessions {
		if s.ID == r.Session && s.ActivityID == r.Activity && !s.Disabled {
			date, label := sessionDetails(s)
			return date != "" && date >= c.Today && date == r.Fields["participation_date"] && label == r.SessionLabel && r.CurrentDates(c.Sessions)
		}
	}
	return false
}

// PartialRequestView projects only the remaining exact choices for a read.
// Preserve the full participant snapshot for writes, corrections and sharing:
// a status question must never discard or implicitly reassign earlier dates.
func PartialRequestView(c domain.AIConversationContext, r domain.AIRequestPerson) (domain.AIRequestPerson, bool) {
	if (r.State != "pending" && r.State != "reviewed") || len(r.ExtraDates) == 0 || r.Session == "" || r.Fields["participation_date"] == "" {
		return r, false
	}
	selected := []domain.AIRequestDate{{ID: r.Session, Date: r.Fields["participation_date"], Label: r.SessionLabel}}
	selected = append(selected, r.ExtraDates...)
	remaining := make([]domain.AIRequestDate, 0, len(selected))
	for _, d := range selected {
		for _, slot := range c.Sessions {
			if slot.ID != d.ID || slot.ActivityID != r.Activity || slot.Disabled {
				continue
			}
			date, label := sessionDetails(slot)
			if date != "" && date >= c.Today && date == d.Date && label == d.Label {
				remaining = append(remaining, d)
				r.Title = slot.Title
			}
			break
		}
	}
	if len(remaining) == 0 || len(remaining) == len(selected) {
		return r, false
	}
	r = r.Clone()
	r.Session, r.SessionLabel = remaining[0].ID, remaining[0].Label
	r.Fields["participation_date"] = remaining[0].Date
	r.ExtraDates = remaining[1:]
	return r, true
}

func currentRequestDate(p *domain.AIRequestPolicy, r domain.AIRequestPerson, c domain.AIConversationContext) string {
	r, _ = PartialRequestView(c, r)
	if !activeRequestSession(p, r, c) {
		return ""
	}
	return " para el " + strings.ReplaceAll(strings.ReplaceAll(r.DateLabels(), " / ", " y el "), " · ", " a las ")
}

func (style intakeStyle) firstReceipt(p *domain.AIRequestPolicy, r domain.AIRequestPerson, c domain.AIConversationContext, single bool) string {
	if msg := approvedCopy(style.presentation, "received", r, c, ""); single && !r.Reserved && msg != "" {
		return msg
	}
	if p.Purpose != "event_interest" {
		return "Recibí la solicitud para que el equipo la revise."
	}
	thanks := "Gracias. "
	subject := "la solicitud"
	if single {
		if r.Role == "primary" {
			subject = style.address("tu solicitud", "su solicitud")
		}
		if first := strings.Fields(r.Fields["full_name"]); len(first) > 0 && fullName(r.Fields["full_name"]) {
			if r.Role == "primary" {
				thanks = "Gracias, " + first[0] + ". "
			} else {
				subject += " de " + first[0]
			}
		}
	}
	when := currentRequestDate(p, r, c)
	if when != "" && style.institutional {
		when = " para el " + style.emphasis(strings.TrimPrefix(when, " para el "))
	}
	if !single {
		return "Solicitud recibida" + when + "."
	}
	return thanks + "Recibí " + subject + when + ". Falta que el equipo la revise. La participación aún está " + style.emphasis("por confirmar") + "."
}

func (style intakeStyle) optionalPrompt(policy *domain.AIRequestPolicy, offers map[string][]int, people []domain.AIRequestPerson, targets []int) string {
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
				label = style.address("tu ", "su ") + fieldLabels[k]
			} else if len(targets) == 1 && people[ids[0]].Fields["full_name"] == "" {
				label += style.address(" de tu acompañante", " de su acompañante")
			} else {
				label += " de " + participantLabel(people[ids[0]], ids[0])
			}
		} else if k == "age" || k == "mobile" {
			label = style.address("tu ", "su ") + fieldLabels[k]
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
	return style.address("Si deseas, también puedes compartir ", "Si desea, también puede compartir ") + humanList(labels) + ". " + suffix
}

// Only quote public hours from the current agenda. Group the people by
// session so that no names, contact information or private IDs are needed.
func (style intakeStyle) requestedDates(p *domain.AIRequestPolicy, c domain.AIConversationContext, people []domain.AIRequestPerson) []string {
	if c.Blocked || !p.AllowCompanions || p.Purpose != "event_interest" || len(people) < 2 {
		return nil
	}
	type party struct {
		primary    bool
		companions int
	}
	slots := map[string]party{}
	day := map[string]string{}
	var order []string
	primary := false
	for _, r := range people {
		r, _ = PartialRequestView(c, r)
		if r.Activity != people[0].Activity || r.Group != people[0].Group || r.Kind == "cancellation" ||
			(r.State != "pending" && r.State != "reviewed") || !activeRequestSession(p, r, c) {
			return nil
		}
		hour := strings.ReplaceAll(strings.ReplaceAll(r.DateLabels(), " / ", " y el "), " · ", " a las ")
		group, found := slots[hour]
		if found && day[hour] != r.Fields["participation_date"] {
			return nil // same display label from two different years
		}
		if !found {
			day[hour] = r.Fields["participation_date"]
			order = append(order, hour)
		}
		switch r.Role {
		case "primary":
			if primary {
				return nil
			}
			group.primary, primary = true, true
		case "companion":
			group.companions++
		default:
			return nil
		}
		slots[hour] = group
	}
	if len(order) == 1 {
		return []string{"Fecha solicitada para el grupo · " + order[0]}
	}
	var dates []string
	for _, hour := range order {
		group := slots[hour]
		var labels []string
		if group.primary {
			labels = append(labels, style.address("tú", "usted"))
		}
		if group.companions == 1 {
			label := "un acompañante"
			if primary && len(people) == 2 && len(c.People) == 2 {
				label = style.address("tu acompañante", "su acompañante")
			}
			labels = append(labels, label)
		} else if group.companions > 1 {
			labels = append(labels, strconv.Itoa(group.companions)+" acompañantes")
		}
		dates = append(dates, "• "+hour+" · "+humanList(labels))
	}
	return dates
}

func (style intakeStyle) groupStatus(p *domain.AIRequestPolicy, c domain.AIConversationContext, people []domain.AIRequestPerson) TurnPlan {
	var pending, reviewed, incomplete, reserved int
	for _, r := range people {
		if r.Reserved && r.Kind != "cancellation" && currentRequestDate(p, r, c) != "" {
			reserved++
			continue
		}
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
		{reserved, "reserva confirmada", "reservas confirmadas"},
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
	const note = "La revisión no confirma una plaza."
	if dates := style.requestedDates(p, c, people); len(dates) > 0 {
		full := append(slices.Clone(lines), dates...)
		if domain.SafeAIBotText(strings.Join(full, "\n")+"\n"+note, 1000) {
			lines = full
		}
	}
	if reserved == 0 {
		lines = append(lines, note)
	}
	return TurnPlan{Intake: true, Reply: domain.AIBotReply{Text: strings.Join(lines, "\n")}}
}

func (style intakeStyle) statusFor(p *domain.AIRequestPolicy, c domain.AIConversationContext, idx int) TurnPlan {
	r := c.People[idx]
	out := TurnPlan{Intake: true}
	subject := style.address("Tu solicitud", "Su solicitud")
	if r.Role == "companion" {
		subject = style.address("La solicitud de tu acompañante", "La solicitud de su acompañante")
	}
	date := currentRequestDate(p, r, c)
	switch {
	case r.State == "draft":
		out.Question = fieldsQuestion(p, c, idx)
		out.Reply.Text = askMissingStyled(p, r, c, false, style)
	case r.Kind == "cancellation" && r.State == "reviewed":
		out.Reply.Text = style.address("El equipo revisó tu pedido de cancelación. Puedo ayudarte a consultar el resultado.", "El equipo revisó su pedido de cancelación. Puedo ayudarle a consultar el resultado.")
	case r.Kind == "cancellation":
		out.Reply.Text = "El pedido de cancelación sigue pendiente de revisión por el equipo."
	case r.Reserved:
		// A status read must not make a new promise of a reminder.
		r.ManualReminder = false
		if activeRequestSession(p, r, c) {
			out.Reply.Text = approvedCopy(style.presentation, "reserved", r, c, "")
		}
		if out.Reply.Text == "" {
			out.Reply.Text = style.bookingStatus(p, r, c)
		}
		return out
	case r.State == "reviewed":
		out.Reply.Text = "El equipo revisó la solicitud" + date + ". Esto no confirma una plaza."
	default:
		out.Reply.Text = subject + date + " está pendiente de revisión por el equipo. Eso no confirma una plaza."
	}
	if r.State != "draft" && r.Kind != "cancellation" && date == "" && r.Session != "" && p.Allows("participation_date") {
		out.Reply.Text += style.address(" La sesión que elegiste ya no coincide con la agenda vigente.", " La sesión que eligió ya no coincide con la agenda vigente.")
	}
	return out
}
