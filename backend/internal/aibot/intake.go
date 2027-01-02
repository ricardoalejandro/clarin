package aibot

import (
	"encoding/json"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/naperu/clarin/internal/domain"
)

// A plan is never an authorization. The repository verifies the full
// snapshot and regenerates the plan before committing it and the send gate.
type TurnPlan struct {
	Reply    domain.AIBotReply
	Question string
	Changes  []PersonChange
	People   []domain.AIRequestPerson
	Intake   bool
}

type PersonChange struct {
	Slot       int
	Fields     map[string]int
	SharedFrom map[string]int
	Input      int
	Progress   bool
}

var titles = map[string]string{"event_interest": "Actividad", "reservation": "Reserva", "inquiry": "Consulta", "quote": "Cotización"}
var fieldLabels = map[string]string{
	"full_name": "nombre completo", "email": "correo electrónico", "participation_date": "fecha de participación",
	"age": "edad en años", "mobile": "celular", "service": "servicio", "city": "ciudad", "quantity": "cantidad",
}

func humanList(values []string) string {
	if len(values) == 0 {
		return ""
	}
	if len(values) == 1 {
		return values[0]
	}
	return strings.Join(values[:len(values)-1], ", ") + " y " + values[len(values)-1]
}

// Client intent is never derived from keywords in the backend. This final
// output check rejects unsupported success claims even in an ordinary
// free-form answer. Only the server can acknowledge persistent operations.
var unsupportedReceipt = regexp.MustCompile(`(?i)\b(?:` +
	`(?:inscrib[ií](?:mos)?|registr[eé]|reserv[eé]|agend[eé]|anot[eé]|cancel[eé]|guard[eé]|recib[ií]) (?:a|tu|su|sus|los|tus|la|el|tú)` +
	`|(?:est[aá]s?|qued(?:as|a|aste|ó|aron)|fuiste|han sido|ya|plaza|cupo|vacante|inscripci[oó]n|reserva) (?:ya )?(?:reservad|confirmad|asegurad|inscrit|registrad|garantizad|agendad|guardad|anotad|cancelad)[oa]s?` +
	`|(?:te|los|les|la|lo) (?:he |hemos |acabo de )?(?:inscrit[oa]s?|inscrib[ií](?:mos)?|registr[eé]|registramos|registrad[oa]s?|anot[eé]|anotamos)` +
	`|reservas?[\s*_~]+(?:ya[\s*_~]+)?(?:(?:est[aá]n?|qued(?:a|ó|aron))[\s*_~]+)?(?:listas?|confirmadas?)` +
	`|ya (?:tengo|tenemos) (?:ese dato|esos datos|tus datos|tu correo|tu nombre)` +
	`|(?:datos|solicitud) (?:recibid[ao]s?|registrad[ao]s?|guardad[ao]s?))(?:$|[^\pL\pN_])`)

var replyContactData = regexp.MustCompile(`(?i)(?:[0-9][ .()-]*){7,}|[\pL0-9.+_-]+@[\pL0-9._-]+`)

func privateRecallDataInReply(body string) bool { return replyContactData.MatchString(body) }

func ResolveTurn(p domain.AIBotProfile, generated domain.AIBotReply, question string) TurnPlan {
	obs := generated.Observation
	generated.Observation = domain.AIObservation{}
	if obs.Proposal != "" {
		if generated.HandoffReason == "unsafe" {
			return TurnPlan{Reply: domain.AIBotPrivateReply()}
		}
		policy := p.EffectiveRequestPolicy()
		if policy == nil || generated.Handoff || generated.Consent != "" || generated.Evidence != "" || generated.MediaIndex != 0 || generated.HandoffReason != "" || generated.AwaitingConfirmation {
			return clarifyIntake("¿Qué te gustaría consultar?")
		}
		var o observation
		if obs.Proposal == "invite" {
			o.Operation = "invite"
		} else if json.Unmarshal([]byte(obs.Proposal), &o) != nil {
			return clarifyIntake("¿Podrías precisar qué deseas solicitar?")
		}
		if o.Operation == "invite" {
			if !p.RuntimeOfferPending && len(o.Participants) == 0 && o.Activity <= 1 {
				if plan, ok := weekdayInvitation(policy, p.RuntimeConversation, question, obs.Formal); ok {
					return modelInvitation(plan, obs.Presentation, p.RuntimeConversation, "")
				}
			}
			return modelInvitation(invitation(policy, p.RuntimeConversation, o, question, generated.Text, obs.Formal), obs.Presentation, p.RuntimeConversation, generated.Text)
		}
		body := strings.TrimSpace(generated.Text)
		// When the visitor also asked a question, the answer already opens
		// the message. Go straight to the missing fields after that.
		style := intakeStyle{institutional: p.Voice == domain.AcroVoiceID, formal: obs.Formal, plain: obs.Plain, neutral: obs.Neutral}
		if o.Operation == "status" || len(o.Participants) == 1 && o.Participants[0].Role == "primary" && (o.Operation == "start" || o.Operation == "accept" || o.Operation == "supply" || o.Operation == "all_dates") {
			style.presentation = obs.Presentation
		}
		warmOpening := style.institutional && body == "" && !obs.Neutral && !obs.Plain
		plan := resolveObservation(policy, p.RuntimeConversation, question, p.RuntimeOfferPending, o, warmOpening, style)
		safeBody := body != "" && !unsupportedReceipt.MatchString(body) && !privateRecallDataInReply(body)
		if safeBody && (bookingClaim.MatchString(body) || reminderClaim.MatchString(body) || incompatibleBooking.MatchString(body)) {
			for _, change := range plan.Changes {
				if plan.People[change.Slot].Reserved {
					safeBody = false
					break
				}
			}
		}
		if safeBody && !plan.Reply.Clarification && !domain.SafeAIBotText(body+"\n"+plan.Reply.Text, 1100) && style.institutional && !style.plain {
			// Recompose without decoration before giving up the public answer.
			style.plain = true
			plan = resolveObservation(policy, p.RuntimeConversation, question, p.RuntimeOfferPending, o, false, style)
		}
		if !plan.Reply.Clarification && safeBody && domain.SafeAIBotText(body+"\n"+plan.Reply.Text, 1100) {
			plan.Reply.Text = body + "\n" + plan.Reply.Text
		}
		return plan
	}
	decision := p.ModelHandoff(generated, p.RuntimeOfferPending, question)
	if p.Voice == domain.AcroVoiceID && decision.MediaIndex > 0 && decision.MediaIndex <= len(p.RuntimeImageIDs) &&
		utf8.RuneCountInString(decision.Text) > domain.AIAgentCaptionLimit {
		limit := domain.AIAgentCaptionLimit
		if !p.RuntimeConversation.Presented {
			limit -= utf8.RuneCountInString(p.Introduction(true)) + 2
		}
		decision.Text = fitCaptionEmphasis(decision.Text, limit)
	}
	decision = p.AttachReplyImage(decision)
	// The optional explanation is model text. Discard a suspect explanation
	// without dropping the operator's question or accepting on the user's
	// behalf. Apply the usual receipt check to the remaining prompt too.
	if decision.AwaitingConfirmation && (unsupportedReceipt.MatchString(generated.Text) || privateRecallDataInReply(generated.Text)) {
		decision = p.HandoffReply("requested")
	}
	if decision.HandoffReason == "" && !decision.Handoff && unsupportedReceipt.MatchString(decision.Text) {
		return clarifyIntake("No puedo confirmar una gestión ni garantizar una plaza. ¿Qué te gustaría consultar?")
	}
	if decision.Clarification && !p.RuntimeOfferPending && decision.HandoffReason == "" && !decision.AwaitingConfirmation {
		if plan, ok := weekdayInvitation(p.EffectiveRequestPolicy(), p.RuntimeConversation, question, obs.Formal); ok {
			return plan
		}
	}
	return TurnPlan{Reply: decision}
}

// Only for a generated image caption before review. If space is tight,
// prefer removing a pair of emphasis markers to dropping the image. Never
// truncate words, rewrite links or code, or modify an already approved text.
var captionEmphasis = regexp.MustCompile(`(?:^|\s)\*([\pL\pN][\pL\pN :-]{0,96}[\pL\pN])\*(?:[.,!?;]|\s|$)`)

func fitCaptionEmphasis(body string, limit int) string {
	over := utf8.RuneCountInString(body) - limit
	if over <= 0 || strings.ContainsRune(body, '`') || !strings.Contains(body, "*") {
		return body
	}
	pairs := captionEmphasis.FindAllStringSubmatchIndex(body, (over+1)/2)
	if len(pairs)*2 < over {
		return body
	}
	var out strings.Builder
	start := 0
	for _, pair := range pairs {
		out.WriteString(body[start : pair[2]-1])
		out.WriteString(body[pair[2]:pair[3]])
		start = pair[3] + 1
	}
	out.WriteString(body[start:])
	return out.String()
}

func clarifyIntake(text string) TurnPlan {
	return TurnPlan{Intake: true, Reply: domain.AIBotReply{Text: text, Clarification: true}}
}

// Presentation is composed last, including when the reply was replaced by
// the consent protocol. Never truncate the answer or the consent question.
func Present(p domain.AIBotProfile, r domain.AIBotReply, neutral bool) domain.AIBotReply {
	if p.Voice == "" || p.RuntimeConversation.Presented || r.Text == "" || r.HandoffReason == "opt_out" || r.HandoffReason == "accepted" {
		return r
	}
	neutral = neutral || r.HandoffReason != "" || r.AwaitingConfirmation || r.ReplyFallback != ""
	intro := p.Introduction(neutral)
	if intro == "" {
		return r
	}
	body := r.Text
	// A configured prompt may itself start with "¡Hola!". It is an
	// authorization control and must survive verbatim.
	if !r.AwaitingConfirmation || body != p.HandoffQuestion() {
		for _, hello := range []string{p.Introduction(false), p.Introduction(true), "¡Hola! 😊", "¡Hola!", "Hola 😊", "Hola, ", "Hola. "} {
			if hello != "" && strings.HasPrefix(body, hello) {
				body = strings.TrimSpace(strings.TrimPrefix(body, hello))
				break
			}
		}
	}
	// The welcome already supplies this gesture. Leave the paragraph
	// breaks and the agenda's date and location markers intact.
	if strings.Contains(intro, "😊") {
		body = strings.TrimSpace(strings.TrimPrefix(body, "😊"))
		for _, welcome := range []string{"¡Qué gusto recibirte!", "¡Qué gusto recibirle!", "¡Bienvenido!", "¡Bienvenida!"} {
			if tail, ok := strings.CutPrefix(body, welcome+" 😊"); ok {
				body = welcome + tail
				break
			}
		}
	}
	combined := strings.TrimSpace(intro + "\n\n" + body)
	limit := domain.AIBotMaxReply
	if r.ImageID != "" {
		limit = domain.AIAgentCaptionLimit
	}
	if !domain.SafeAIBotText(combined, limit) {
		// Keep the identity and prefer a shorter greeting to losing the caption.
		short := p.Introduction(true) + "\n\n"
		if r.ImageID != "" {
			body = fitCaptionEmphasis(body, limit-utf8.RuneCountInString(short))
		}
		combined = strings.TrimSpace(short + body)
	}
	if !domain.SafeAIBotText(combined, domain.AIBotMaxReply) {
		if r.AwaitingConfirmation {
			combined = intro + "\n\n" + p.HandoffQuestion()
		} else {
			combined = intro + "\n\n¿Podrías precisar qué dato te interesa primero? Así puedo orientarte mejor."
			r.Clarification = true
		}
		r.ImageID = ""
	}
	if r.ImageID != "" && !domain.SafeAIBotText(combined, domain.AIAgentCaptionLimit) {
		r.ImageID = ""
	}
	r.Text = combined
	return r
}

func lookupRef(ref string, n int) int {
	i, err := strconv.Atoi(strings.TrimPrefix(ref, "p"))
	if err != nil || i < 1 || i > n || ref != "p"+strconv.Itoa(i) {
		return -1
	}
	return i - 1
}

func activityFor(p *domain.AIRequestPolicy, c domain.AIConversationContext, o observation) (string, string, bool) {
	if !p.Allows("participation_date") {
		return p.Purpose, titles[p.Purpose], o.Activity == 0
	}
	keys := activityKeys(c.Sessions)
	if o.Activity < 0 || o.Activity > len(keys) {
		return "", "", false
	}
	var key, title string
	if o.Activity > 0 {
		key = keys[o.Activity-1]
	}
	for _, row := range o.Participants {
		if idx := lookupRef(row.Ref, len(c.People)); idx >= 0 {
			a := c.People[idx].Activity
			if a != "" && a != p.Purpose {
				if key != "" && key != a {
					return "", "", false
				}
				key = a
			}
		}
		for _, f := range row.Fields {
			if f.Field == "participation_date" && f.Session > 0 && f.Session <= len(c.Sessions) {
				a := c.Sessions[f.Session-1].ActivityID
				if key != "" && key != a {
					return "", "", false
				}
				key = a
			}
		}
	}
	if key == "" {
		if len(keys) > 1 {
			return "", "", false
		}
		if len(keys) == 1 {
			key = keys[0]
		} else {
			return p.Purpose, titles[p.Purpose], true
		}
	}
	for _, s := range c.Sessions {
		if s.ActivityID == key {
			title = s.Title
			break
		}
	}
	return key, title, title != ""
}

func resolveObservation(policy *domain.AIRequestPolicy, c domain.AIConversationContext, question string, pending bool, o observation, warmOpening bool, style intakeStyle) TurnPlan {
	original := o // some operations expand to new observations bound to the current turn
	uncertain := clarifyIntake("¿A qué persona y actividad te refieres? Así puedo ayudarte con la solicitud correcta.")
	if c.Blocked {
		return clarifyIntake("No puedo verificar los datos de la solicitud en este momento. Puedo orientarte sobre las actividades o ayudarte a contactar con el equipo.")
	}
	if len(c.Fragments) == 0 {
		c.Fragments = []string{question}
	}
	if question == "" || strings.Join(c.Fragments, "\n") != question || domain.AIHandoffReason(question) != "" {
		return uncertain
	}
	if len(o.Participants) > maxIntakePeople || len(c.People) > maxIntakePeople {
		return uncertain
	}
	if plan, matched := sharedQuestion(policy, c, o); matched {
		return plan
	}
	var selected domain.AIAgentSession
	var allowed bool
	assignDate := o.Operation == "select_date"
	switch o.Operation {
	case "allow_channel", "decline_channel":
		if pending {
			return uncertain
		}
		return channelDecision(policy, c, o)
	case "all_dates":
		o, allowed = chooseOfferedDates(policy, c, o)
		if !allowed || pending {
			return uncertain
		}
	case "ask_email":
		if pending || !policy.Allows("email") {
			return uncertain
		}
		return askNewEmail(policy, c, o)
	case "propose_date":
		if pending {
			return uncertain
		}
		return proposeDate(policy, c, o)
	case "select_date":
		o, selected, allowed = selectDate(policy, c, o)
		if !allowed || pending {
			return uncertain
		}
	case "accept":
		o, selected, allowed = acceptedInvitation(c, o)
		if !allowed || pending {
			return clarifyIntake("¿Qué te gustaría hacer?")
		}
	case "accept_share":
		if pending {
			return uncertain
		}
		o, allowed = acceptShared(policy, c, o)
		if !allowed {
			return uncertain
		}
	case "start", "supply", "add", "status", "correct", "cancel":
	default:
		return uncertain
	}
	if o.Operation == "status" {
		if len(c.People) == 0 {
			return clarifyIntake("No encuentro una solicitud vigente en esta conversación. ¿Qué actividad te interesa?")
		}
		var idx int
		if len(o.Participants) > 1 || len(o.Participants) == 0 && len(c.People) > 1 {
			// A read-only group query can be answered without choosing a
			// participant or exposing the personal information of anyone.
			people := c.People
			if len(o.Participants) > 1 {
				people = nil
				seen := make(map[int]bool)
				for _, a := range o.Participants {
					idx := lookupRef(a.Ref, len(c.People))
					if idx < 0 || seen[idx] || len(a.Fields) > 0 || !presentLiteral(c.Fragments, a.Input, a.Literal) {
						return uncertain
					}
					seen[idx] = true
					people = append(people, c.People[idx])
				}
			}
			return style.groupStatus(policy, c, people)
		}
		if len(o.Participants) == 1 {
			a := o.Participants[0]
			idx = lookupRef(a.Ref, len(c.People))
			if idx < 0 || len(a.Fields) > 0 || !presentLiteral(c.Fragments, a.Input, a.Literal) {
				return uncertain
			}
		}
		return style.statusFor(policy, c, idx)
	}
	if len(o.Participants) == 0 {
		return uncertain
	}
	key, title, ok := activityFor(policy, c, o)
	if !ok {
		return clarifyIntake("¿Para qué actividad te gustaría dejar la solicitud?")
	}
	work := c.Clone()
	var group string
	primary := -1
	for i, v := range work.People {
		if v.Activity != key && v.Activity != policy.Purpose {
			continue
		}
		if v.Role == "primary" {
			if primary >= 0 {
				return uncertain
			}
			primary = i
			group = v.Group
		}
	}
	refs := map[string]int{}
	existing := len(work.People)
	for i := range work.People {
		refs[ref(i)] = i
	}
	seen := map[int]bool{}
	newCount := 0
	var positions []int
	for _, a := range o.Participants {
		if !presentLiteral(c.Fragments, a.Input, a.Literal) || (a.Role != "primary" && (a.Role != "companion" || !policy.AllowCompanions)) {
			return uncertain
		}
		idx := lookupRef(a.Ref, existing)
		if idx == -1 {
			newCount++
			if a.Ref != "n"+strconv.Itoa(newCount) || !slices.Contains([]string{"start", "accept", "add"}, o.Operation) {
				return uncertain
			}
			if a.Role == "primary" && primary >= 0 {
				if o.Operation == "add" {
					return uncertain
				}
				idx = primary
			} else {
				if len(work.People) >= maxIntakePeople || a.Role == "companion" && primary < 0 || a.Role == "primary" && o.Operation == "add" {
					return uncertain
				}
				idx = len(work.People)
				if a.Role == "primary" {
					primary = idx
				}
				work.People = append(work.People, domain.AIRequestPerson{Group: group, Role: a.Role, Fields: map[string]string{}, Kind: "registration", State: "draft", Activity: key, Title: title})
			}
			refs[a.Ref] = idx
		}
		r := work.People[idx]
		if seen[idx] || r.Role != a.Role || r.Group != group || r.Kind == "cancellation" && o.Operation != "cancel" ||
			r.Activity != key && r.Activity != policy.Purpose {
			return uncertain
		}
		if o.Operation == "cancel" && (idx >= existing || len(a.Fields) > 0) {
			return uncertain
		}
		seen[idx] = true
		positions = append(positions, idx)
	}
	if primary < 0 {
		return uncertain
	}
	changes := make([]PersonChange, len(positions))
	invalid := make(map[int][]string)
	for i, idx := range positions {
		person := o.Participants[i]
		r := &work.People[idx]
		if r.Fields == nil {
			r.Fields = map[string]string{}
		}
		changes[i] = PersonChange{Slot: idx, Fields: map[string]int{}, SharedFrom: map[string]int{}, Input: person.Input}
		r.Activity, r.Title = key, title
		if selected.ID != "" && policy.Allows("participation_date") && (assignDate ||
			r.Role == "primary" && r.Fields["participation_date"] == "" && !slices.ContainsFunc(person.Fields, func(f observedField) bool { return f.Field == "participation_date" })) {
			r.ExtraDates = nil
			r.Session = selected.ID
			r.Fields["participation_date"], r.SessionLabel = sessionDetails(selected)
			changes[i].Fields["participation_date"] = person.Input
		}
		extra, validSet := dateSet(policy, c, o, idx, key, person)
		if !validSet {
			return clarifyIntake("¿Qué fechas y horarios prefieres para cada persona? Necesito confirmar todas las opciones antes de guardar la solicitud.")
		}
		for _, field := range person.Fields {
			name := field.Field
			if _, already := changes[i].Fields[name]; already && name == "participation_date" && len(extra) > 0 {
				continue
			}
			if _, dup := changes[i].Fields[name]; dup || !policy.Allows(name) || !presentLiteral(c.Fragments, field.Input, field.Literal) ||
				name != "participation_date" && field.Session != 0 {
				return uncertain
			}
			changes[i].Fields[name] = field.Input
			if o.Operation == "correct" && name == "email" && field.SharedFrom == "" && !field.Declined &&
				len(c.People) > 1 && len(c.Fragments) == 1 && strings.TrimSpace(c.Fragments[0]) == field.Literal {
				cue := currentIntakeCue(policy, c)
				if pending || cue.kind != "update_email" || cue.target != person.Ref {
					return clarifyIntake("¿A quién corresponde ese correo?")
				}
			}
			if o.Operation == "correct" && name == "participation_date" && needsDateScope(c, idx, person, field) {
				if pending {
					return uncertain
				}
				return proposeDate(policy, c, o)
			}
			if field.SharedFrom != "" {
				if field.Declined || !slices.Contains(policy.SharedWhenExplicit, name) || !policy.AllowCompanions {
					return uncertain
				}
				continue
			}
			if field.Declined {
				if !slices.Contains(policy.Optional, name) {
					return uncertain
				}
				if !slices.Contains(r.Declined, name) {
					r.Declined = append(r.Declined, name)
				}
				continue
			}
			var value string
			var session domain.AIAgentSession
			if name == "participation_date" {
				if slot, valid := suppliedSession(policy, c, o, idx, key, field); valid {
					session = slot
					value, _ = sessionDetails(slot)
				}
			} else {
				value = normalizedField(name, field.Literal)
			}
			if value == "" {
				delete(changes[i].Fields, name)
				if slices.Contains(policy.Required, name) || o.Operation == "correct" {
					invalid[idx] = append(invalid[idx], name)
				}
				continue
			}
			if before := r.Fields[name]; before != "" && (before != value || name == "participation_date" && (session.ID != r.Session || !slices.Equal(r.ExtraDates, extra))) && o.Operation != "correct" {
				return uncertain
			}
			if name == "participation_date" {
				r.ExtraDates = extra
				r.Session = session.ID
				_, r.SessionLabel = sessionDetails(session)
			}
			r.Fields[name] = value
			if n := slices.Index(r.Declined, name); n >= 0 {
				r.Declined = slices.Delete(r.Declined, n, n+1)
			}
		}
	}
	// Apply sharing after direct evidence so the source can be in either
	// position. A copied field must never be used as a new source in a chain.
	for i, idx := range positions {
		r := &work.People[idx]
		for _, f := range o.Participants[i].Fields {
			if f.SharedFrom == "" {
				continue
			}
			from, ok := refs[f.SharedFrom]
			if !ok || from == idx || work.People[from].Group != r.Group || work.People[from].Activity != r.Activity || work.People[from].Kind == "cancellation" {
				return uncertain
			}
			for j, s := range positions {
				if s == from {
					for _, direct := range o.Participants[j].Fields {
						if direct.Field == f.Field && direct.SharedFrom != "" {
							return uncertain
						}
					}
				}
			}
			value := work.People[from].Fields[f.Field]
			if value == "" || slices.Contains(invalid[from], f.Field) {
				return uncertain
			}
			if before := r.Fields[f.Field]; before != "" && (before != value || f.Field == "participation_date" && (r.Session != work.People[from].Session || !slices.Equal(r.ExtraDates, work.People[from].ExtraDates))) && o.Operation != "correct" {
				return uncertain
			}
			changes[i].SharedFrom[f.Field] = from
			if f.Field == "participation_date" {
				src := work.People[from]
				if !activeRequestSession(policy, src, c) {
					return clarifyIntake("La fecha anterior ya no coincide con la agenda. ¿Qué fecha prefieres para tu acompañante?")
				}
				if f.Session != 0 && (f.Session < 1 || f.Session > len(c.Sessions) || c.Sessions[f.Session-1].ID != src.Session) {
					return uncertain
				}
				r.ExtraDates = slices.Clone(src.ExtraDates)
				r.Session, r.SessionLabel = src.Session, src.SessionLabel
			}
			r.Fields[f.Field] = value
		}
	}
	plan := TurnPlan{Intake: true}
	var parts []string
	newReceipts := 0
	booking, manualReminder := automaticBooking(policy, c, key)
	offers := map[string][]int{}
	mobileAlreadyOffered := slices.ContainsFunc(c.People, func(v domain.AIRequestPerson) bool {
		return (v.Activity == key || v.Activity == policy.Purpose) && (slices.Contains(v.Offered, "mobile") || slices.Contains(v.Declined, "mobile") || v.Fields["mobile"] != "")
	})
	for i, idx := range positions {
		r := &work.People[idx]
		var before domain.AIRequestPerson
		if idx < existing {
			before = c.People[idx]
		}
		if len(invalid[idx]) > 0 && (o.Operation == "correct" || before.State == "reviewed" || before.State == "pending") {
			return clarifyIntake("No pude validar el dato nuevo. Conservé la información anterior. ¿Podrías revisar " + fieldLabels[invalid[idx][0]] + "?")
		}
		if r.Role == "companion" && idx >= existing && o.Operation != "add" {
			for x := 0; x < existing; x++ {
				other := work.People[x]
				if other.Group == r.Group && other.Activity == r.Activity && other.Role == "companion" &&
					(r.Fields["full_name"] == "" || strings.EqualFold(other.Fields["full_name"], r.Fields["full_name"])) {
					return uncertain
				}
			}
		}
		progress := idx >= existing || !maps.Equal(before.Fields, r.Fields) || before.Session != r.Session || !slices.Equal(before.ExtraDates, r.ExtraDates) || before.Activity != r.Activity
		changes[i].Progress = progress
		if o.Operation == "cancel" {
			if r.State == "draft" {
				return clarifyIntake("Esa solicitud aún está incompleta. No necesitas facilitar más datos para dejarla en pausa.")
			}
			if r.Kind != "cancellation" {
				r.Kind, r.State = "cancellation", "pending"
				r.ManualReminder = false
				changes[i].Progress = true
			}
		} else if len(missing(policy, *r)) == 0 && progress {
			if before.State == "reviewed" {
				r.Kind = "change"
			}
			r.State = "pending"
			// A policy change alone must never turn a previous request into
			// a reservation. A date correction has to qualify independently.
			if before.State == "" || before.State == "draft" || before.Session != r.Session || !slices.Equal(before.ExtraDates, r.ExtraDates) {
				r.Reserved = booking && r.Kind != "cancellation" && activeRequestSession(policy, *r, c)
				r.ManualReminder = r.Reserved && manualReminder && (r.ChannelConsent == nil || *r.ChannelConsent)
			}
		}
		if r.Kind != "cancellation" && !r.Reserved && !booking {
			for _, k := range policy.Optional {
				if r.Fields[k] != "" || slices.Contains(r.Offered, k) || slices.Contains(r.Declined, k) || k == "mobile" && (c.Phone != "absent" || mobileAlreadyOffered) {
					continue
				}
				r.Offered = append(r.Offered, k)
				offers[k] = append(offers[k], idx)
			}
		}
		if idx >= existing || !reflect.DeepEqual(before, *r) {
			r.Revision++
			plan.Changes = append(plan.Changes, changes[i])
		}
		label := ""
		if len(positions) > 1 || r.Role == "companion" {
			label = participantLabel(*r, idx) + " · "
		}
		switch {
		case r.State == "draft":
			if len(positions) == 1 && idx >= existing && r.Role == "companion" && policy.Purpose == "event_interest" {
				label = "" // the first question already identifies the companion
			}
			text := askMissingStyled(policy, *r, c, idx >= existing && i == 0, style)
			if len(invalid[idx]) > 0 {
				text = "Hay un dato que necesito verificar. " + text
			}
			parts = append(parts, label+text)
			plan.Question = "fields"
		case r.Kind == "cancellation" && r.State == "pending":
			parts = append(parts, label+style.address("Tu", "Su")+" pedido de cancelación queda pendiente de revisión por el equipo.")
		case r.Reserved && r.Kind != "cancellation":
			if msg := approvedCopy(style.presentation, "reserved", *r, c, ""); len(positions) == 1 && r.Role == "primary" && !before.Reserved && msg != "" && activeRequestSession(policy, *r, c) {
				parts = append(parts, msg)
			} else {
				parts = append(parts, label+style.bookingStatus(policy, *r, c))
			}
		case r.State == "reviewed":
			parts = append(parts, label+"El equipo ya revisó la solicitud. La revisión no confirma una plaza.")
		case before.State == "pending" && !progress:
			if len(positions) == 1 && slices.ContainsFunc(o.Participants[i].Fields, func(f observedField) bool { return f.Declined }) {
				parts = append(parts, label+style.address("Está bien, puedes omitir los datos opcionales.", "Está bien, puede omitir los datos opcionales.")+" La solicitud sigue pendiente de revisión.")
			} else {
				parts = append(parts, label+"La solicitud ya está pendiente de revisión.")
			}
		case before.State == "reviewed" || before.State == "pending":
			when := ""
			if before.Session != r.Session || !slices.Equal(before.ExtraDates, r.ExtraDates) || before.SessionLabel != r.SessionLabel {
				when = currentRequestDate(policy, *r, c)
			}
			parts = append(parts, label+"Actualicé la solicitud"+when+". Queda pendiente de revisión por el equipo.")
		default:
			newReceipts++
			if len(positions) == 1 && policy.Purpose == "event_interest" {
				label = ""
			}
			parts = append(parts, label+style.firstReceipt(policy, *r, c, len(positions) == 1))
		}
	}
	plan.People = work.People
	if assignDate && len(positions) == 1 {
		parts = append(parts, "Las demás solicitudes siguen igual.")
	}
	if len(positions) == 1 && plan.Question == "fields" {
		plan.Question = fieldsQuestion(policy, work, positions[0])
	}
	if policy.Purpose == "event_interest" && len(positions) > 1 && newReceipts > 0 {
		text := "Falta que el equipo revise la solicitud recibida."
		if newReceipts > 1 {
			text = "Falta que el equipo revise cada solicitud por separado."
		}
		parts = append(parts, text+" La participación aún está por confirmar.")
	}
	if len(offers) > 0 {
		optional := style.optionalPrompt(policy, offers, work.People, positions)
		if optional != "" {
			parts = append(parts, optional)
		}
		if plan.Question == "" {
			plan.Question = "optional"
		}
	}
	if (plan.Question == "" || plan.Question == "optional") && slices.Contains(positions, primary) && (primary >= existing || c.People[primary].State == "draft") {
		if key := channelKey(policy, work, primary); key != "" {
			parts = append(parts, channelQuestion)
			plan.Question = key
		}
	}
	msg := strings.Join(parts, "\n")
	if warmOpening && style.presentation.When != "collect" && c.Presented && len(c.People) == 0 && len(positions) == 1 && strings.HasPrefix(plan.Question, "fields") {
		if style.formal {
			msg = "Con mucho gusto. " + msg
		} else {
			msg = "Con mucho gusto 😊 " + msg
		}
	}
	if !domain.SafeAIBotText(msg, 1090) {
		if style.presentation.Message != "" {
			style.presentation = domain.AIRequestPresentation{}
			return resolveObservation(policy, c, question, pending, original, false, style)
		}
		if warmOpening || (style.institutional && !style.plain) {
			style.plain = true
			return resolveObservation(policy, c, question, pending, original, false, style)
		}
		return clarifyIntake("Para revisar bien cada solicitud, ¿podrías enviarme los datos de una persona a la vez?")
	}
	plan.Reply = domain.AIBotReply{Text: msg}
	return plan
}
