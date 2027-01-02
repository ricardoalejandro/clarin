package aibot

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"

	"github.com/naperu/clarin/internal/domain"
)

// A question carries no transcript. Its fingerprint binds a proposed slot
// or one shared value to a versioned pair of people. The caller additionally
// checks the actual outgoing WhatsApp message, quote, expiry and publication.
func qKey(kind string, values ...any) string {
	raw, _ := json.Marshal(values)
	digest := sha256.Sum256(raw)
	return kind + "/" + hex.EncodeToString(digest[:])
}

// Intake messages are deliberately left out of the free-text history. Give
// the model the verified, still-current question *after* the older exchanges
// so a direct answer does not look like a reply to an earlier conversation.
// Rebuild it from fixed copy and validated indices, not from a transcript.
type intakeCue struct {
	kind, question string
	activity       int
	target         string
}

func currentIntakeCue(p *domain.AIRequestPolicy, c domain.AIConversationContext) intakeCue {
	if p == nil || c.Blocked || c.LastQuestion == "" {
		return intakeCue{}
	}
	kind, _, _ := strings.Cut(c.LastQuestion, "/")
	switch kind {
	case "channel":
		for i := range c.People {
			if key := channelKey(p, c, i); key != "" && key == c.LastQuestion {
				return intakeCue{kind: kind, target: ref(i), question: channelQuestion}
			}
		}
	case "update_email":
		for i := range c.People {
			if key, cue := emailChangeCue(p, c, i); key != "" && key == c.LastQuestion {
				return cue
			}
		}
	case "date_scope":
		if slot, activity := proposedDate(p, c); activity > 0 {
			return intakeCue{kind: kind, question: dateScopeText(slot), activity: activity}
		}
	case "register":
		offer, slot, ok := acceptedInvitation(c, observation{})
		if !ok {
			break
		}
		text := registrationQuestion(p)
		if offer.Activity > 0 && slot.ID == "" {
			key := activityKeys(c.Sessions)[offer.Activity-1]
			if enabled, _ := automaticBooking(p, c, key); enabled {
				text = "¿Te gustaría reservar un lugar?"
			}
		}
		if slot.ID != "" {
			_, label := sessionDetails(slot)
			text = "¿Te gustaría dejar tu solicitud para participar el " + strings.Replace(label, " · ", " a las ", 1) + "?"
			if enabled, _ := automaticBooking(p, c, slot.ActivityID); enabled {
				text = reserveQuestion(label, "", false)
			}
		}
		return intakeCue{kind: kind, question: text, activity: offer.Activity}
	case "share_email", "share_participation_date":
		k := strings.TrimPrefix(kind, "share_")
		if !p.AllowCompanions || !slices.Contains(p.SharedWhenExplicit, k) {
			break
		}
		if k == "email" {
			if key, activity := newCompanionOffer(p, c); key != "" && c.LastQuestion == key {
				return intakeCue{kind: kind, question: newCompanionQuestion, activity: activity, target: "n1"}
			}
		}
		for from, a := range c.People {
			if a.Role != "primary" || a.Fields[k] == "" || a.Kind == "cancellation" ||
				k == "participation_date" && !activeRequestSession(p, a, c) {
				continue
			}
			for to, b := range c.People {
				if b.Role != "companion" || b.State != "draft" || a.Activity != b.Activity || a.Group != b.Group ||
					b.Fields[k] != "" || c.LastQuestion != shareKey(k, from, to, c.People) {
					continue
				}
				text := "¿Quieres que usemos tu mismo correo para tu acompañante?"
				if k == "participation_date" {
					text = "¿Quieres que usemos tu misma fecha para tu acompañante?"
					if len(a.ExtraDates) > 0 {
						text = "¿Quieres que usemos todas tus fechas para tu acompañante?"
					}
				}
				return intakeCue{kind: kind, question: text, target: ref(to)}
			}
		}
	case "fields":
		var cue intakeCue
		for i, r := range c.People {
			if r.State != "draft" || r.Role == "companion" && !p.AllowCompanions || len(missing(p, r)) == 0 {
				continue
			}
			if c.LastQuestion != "fields" && c.LastQuestion != fieldsQuestion(p, c, i) {
				continue
			}
			if cue.kind != "" {
				return intakeCue{kind: kind} // multiple possible recipients
			}
			cue = intakeCue{kind: kind, target: ref(i), question: askMissing(p, r, c, false)}
		}
		return cue
	case "optional":
		if c.LastQuestion == kind && len(p.Optional) != 0 && len(c.People) != 0 {
			return intakeCue{kind: kind}
		}
	}
	return intakeCue{}
}

// An address on its own does not identify its owner. The question binds
// the target and the visible party. No previous address goes into the key,
// model context or the message sent to the customer.
func emailChangeCue(p *domain.AIRequestPolicy, c domain.AIConversationContext, i int) (string, intakeCue) {
	if p == nil || !p.Allows("email") || c.Blocked || i < 0 || i >= len(c.People) {
		return "", intakeCue{}
	}
	r := c.People[i]
	if r.Fields["email"] == "" || r.Kind == "cancellation" || (r.State != "pending" && r.State != "reviewed" && r.State != "draft") {
		return "", intakeCue{}
	}
	text := "¿Cuál es tu nuevo correo?"
	if r.Role == "companion" && p.AllowCompanions {
		text = "¿Qué correo quiere usar tu acompañante?"
		if fullName(r.Fields["full_name"]) && p.Allows("full_name") {
			text = "¿Qué correo quiere usar " + participantLabel(r, i) + "?"
		}
	} else if r.Role != "primary" {
		return "", intakeCue{}
	}
	target := ref(i)
	activity := slices.Index(activityKeys(c.Sessions), r.Activity) + 1
	key := qKey("update_email", target, r.Role, r.ID, r.Group, r.Activity, r.Revision, len(c.People))
	return key, intakeCue{kind: "update_email", target: target, question: text, activity: activity}
}

func askNewEmail(p *domain.AIRequestPolicy, c domain.AIConversationContext, o observation) TurnPlan {
	unclear := clarifyIntake("¿Para qué persona quieres actualizar el correo?")
	if len(o.Participants) != 1 || !p.Allows("email") {
		return unclear
	}
	a := o.Participants[0]
	i := lookupRef(a.Ref, len(c.People))
	key, cue := emailChangeCue(p, c, i)
	if key == "" || len(a.Fields) != 0 || a.Role != c.People[i].Role || !presentLiteral(c.Fragments, a.Input, a.Literal) ||
		o.Activity != 0 && o.Activity != cue.activity {
		return unclear
	}
	return TurnPlan{Intake: true, Question: key, Reply: domain.AIBotReply{Text: cue.question}}
}

// Only a list actually offered to one participant may be answered by
// position. The order, calendar, participant revision and line of the
// original outgoing question must still match on the next turn.
func offeredDates(c domain.AIConversationContext, key string) []domain.AIAgentSession {
	var slots []domain.AIAgentSession
	labels := map[string]bool{}
	for _, s := range c.Sessions {
		if s.ActivityID == key && !s.Disabled {
			_, label := sessionDetails(s)
			if labels[label] {
				return nil // Indistinguishable choices cannot be bound by position.
			}
			labels[label] = true
			slots = append(slots, s)
		}
	}
	if len(slots) > domain.MaxEventSessions {
		return slots[:domain.MaxEventSessions]
	}
	return slots
}

func fieldsQuestion(policy *domain.AIRequestPolicy, c domain.AIConversationContext, i int) string {
	r := c.People[i]
	if r.State == "draft" && slices.Contains(missing(policy, r), "participation_date") {
		if slots := offeredDates(c, r.Activity); len(slots) != 0 {
			return qKey("fields", ref(i), r.Revision, r.Role, r.Activity, slots)
		}
	}
	return "fields"
}

func priorDateList(policy *domain.AIRequestPolicy, c domain.AIConversationContext, i int) []domain.AIAgentSession {
	if i < 0 || i >= len(c.People) || !strings.HasPrefix(c.LastQuestion, "fields/") || c.LastQuestion != fieldsQuestion(policy, c, i) {
		return nil
	}
	return offeredDates(c, c.People[i].Activity)
}

func registrationQuestion(p *domain.AIRequestPolicy) string {
	return map[string]string{
		"event_interest": "¿Te gustaría dejar tu solicitud para participar?",
		"reservation":    "¿Te gustaría solicitar una reserva?",
		"quote":          "¿Te gustaría solicitar una cotización?",
		"inquiry":        "¿Te gustaría dejar tu consulta al equipo?",
	}[p.Purpose]
}

// A clarification can mention a session without carrying a structured
// invitation. Recover only an exact weekday value, never a phrase or a
// response to another pending question. The only effect is a yes/no prompt.
func weekdayInvitation(p *domain.AIRequestPolicy, c domain.AIConversationContext, question string, formal bool) (TurnPlan, bool) {
	if !datedRegistration(p) ||
		c.Blocked || !c.Presented || c.LastQuestion != "" || len(c.People) != 0 ||
		len(c.Fragments) > 1 || len(c.Fragments) == 1 && c.Fragments[0] != question ||
		len(activityKeys(c.Sessions)) != 1 {
		return TurnPlan{}, false
	}
	value := normalizeDate.Replace(strings.ToLower(strings.TrimSpace(question)))
	var slot domain.AIAgentSession
	for _, s := range c.Sessions {
		date, label := sessionDetails(s)
		if s.Disabled || s.ID == "" || date == "" || date < c.Today {
			continue
		}
		day, _, _ := strings.Cut(label, " ")
		if normalizeDate.Replace(day) != value {
			continue
		}
		if slot.ID != "" {
			return clarifyIntake((intakeStyle{formal: formal}).address("¿Qué fecha y hora prefieres?", "¿Qué fecha y hora prefiere?")), true
		}
		slot = s
	}
	if slot.ID == "" {
		return TurnPlan{}, false
	}
	return sessionInvitation(p, c, slot, "", formal), true
}

func reserveQuestion(label, title string, formal bool) string {
	if title != "" {
		title = "«" + title + "» "
	}
	return (intakeStyle{formal: formal}).address("¿Te reservo", "¿Le reservo") + " un lugar para " + title + "el " + strings.Replace(label, " · ", " a las ", 1) + "?"
}

func sessionInvitation(p *domain.AIRequestPolicy, c domain.AIConversationContext, s domain.AIAgentSession, body string, formal bool) TurnPlan {
	date, label := sessionDetails(s)
	if date == "" || date < c.Today || s.Disabled || s.ID == "" || c.Blocked {
		return clarifyIntake("¿Para qué fecha y hora te gustaría participar?")
	}
	prompt := "¿Te gustaría dejar una solicitud para " + s.Title + " el " + strings.Replace(label, " · ", " a las ", 1) + "?"
	if enabled, _ := automaticBooking(p, c, s.ActivityID); enabled {
		title := ""
		if len(activityKeys(c.Sessions)) > 1 {
			title = s.Title
		}
		prompt = reserveQuestion(label, title, formal)
	}
	return composeInvitation(body, prompt, qKey("register", s))
}

func invitation(p *domain.AIRequestPolicy, c domain.AIConversationContext, o observation, question, body string, formal bool) TurnPlan {
	if unsupportedReceipt.MatchString(body) || privateRecallDataInReply(body) || !domain.SafeAIBotText(body, 950) || len(o.Participants) > 1 {
		return clarifyIntake("¿Qué actividad te interesa?")
	}
	prompt := registrationQuestion(p)
	code := "register"
	if len(o.Participants) == 1 {
		if len(c.Fragments) == 0 {
			c.Fragments = []string{question}
		}
		a := o.Participants[0]
		if strings.Join(c.Fragments, "\n") != question || len(a.Fields) != 1 || a.Role != "primary" || a.Ref != "n1" ||
			!presentLiteral(c.Fragments, a.Input, a.Literal) || !p.Allows("participation_date") {
			return clarifyIntake("¿Qué fecha te interesa?")
		}
		f := a.Fields[0]
		key, _, ok := activityFor(p, c, o)
		s, match := observedSession(c, key, f)
		if !ok || !match || f.Field != "participation_date" || f.SharedFrom != "" || f.Declined || !presentLiteral(c.Fragments, f.Input, f.Literal) {
			return clarifyIntake("¿Para qué fecha y hora te gustaría participar?")
		}
		return sessionInvitation(p, c, s, body, formal)
	} else if o.Activity > 0 {
		if key, t, ok := activityFor(p, c, o); ok && key != p.Purpose {
			prompt = "¿Te gustaría dejar una solicitud para " + t + "?"
			if enabled, _ := automaticBooking(p, c, key); enabled {
				prompt = (intakeStyle{formal: formal}).address("¿Te gustaría", "¿Le gustaría") + " reservar un lugar para «" + t + "»?"
			}
			code = qKey("register", key, t)
		} else {
			return clarifyIntake("¿Qué actividad te interesa?")
		}
	}
	return composeInvitation(body, prompt, code)
}

func composeInvitation(body, prompt, code string) TurnPlan {
	if len([]rune(body+" "+prompt)) > 1100 {
		body = ""
	}
	return TurnPlan{Reply: domain.AIBotReply{Text: strings.TrimSpace(body + " " + prompt)}, Question: code, Intake: true}
}

// If the invitation named a particular, explicitly chosen session, a direct
// acceptance is evidence for that date. Never guess the first open session.
func acceptedInvitation(c domain.AIConversationContext, o observation) (observation, domain.AIAgentSession, bool) {
	var empty domain.AIAgentSession
	if c.LastQuestion == "register" {
		return o, empty, true
	}
	keys := activityKeys(c.Sessions)
	for _, session := range c.Sessions {
		if date, _ := sessionDetails(session); session.Disabled || date == "" || date < c.Today {
			continue
		}
		selected := c.LastQuestion == qKey("register", session)
		if selected || c.LastQuestion == qKey("register", session.ActivityID, session.Title) {
			index := slices.Index(keys, session.ActivityID) + 1
			if o.Activity > 0 && o.Activity != index {
				return o, empty, false
			}
			o.Activity = index
			if selected {
				return o, session, true
			}
			return o, empty, true
		}
	}
	return o, empty, false
}

func shareKey(k string, from, to int, people []domain.AIRequestPerson) string {
	a, b := people[from], people[to]
	if k == "participation_date" && len(a.ExtraDates) > 0 {
		return qKey("share_"+k, from, to, a.ID, b.ID, a.Revision, b.Revision, a.Activity, a.Session, a.ExtraDates)
	}
	return qKey("share_"+k, from, to, a.ID, b.ID, a.Revision, b.Revision, a.Activity, a.Session)
}

const newCompanionQuestion = "Si están de acuerdo, ¿quieres que empecemos una solicitud para tu acompañante con tu mismo correo?"

// Do not create a second person just because a visitor mentions a relative
// without an email address. An otherwise unambiguous pair may start a draft
// only after the visitor accepted this exact question on the next turn.
func newCompanionOffer(p *domain.AIRequestPolicy, c domain.AIConversationContext) (string, int) {
	if c.Blocked || len(c.People) != 1 || !p.AllowCompanions || !p.Allows("email") || !slices.Contains(p.SharedWhenExplicit, "email") {
		return "", 0
	}
	src := c.People[0]
	if src.Role != "primary" || src.Fields["email"] == "" || src.Kind == "cancellation" {
		return "", 0
	}
	activity := 0
	if p.Allows("participation_date") {
		activity = slices.Index(activityKeys(c.Sessions), src.Activity) + 1
		if activity == 0 || !activeRequestSession(p, src, c) {
			return "", 0
		}
	}
	return qKey("share_email", "n1", src.ID, src.Group, src.Revision, src.Activity, src.Session, src.State), activity
}

func sharedQuestion(p *domain.AIRequestPolicy, c domain.AIConversationContext, o observation) (TurnPlan, bool) {
	if o.Operation != "offer_share" {
		return TurnPlan{}, false
	}
	invalid := clarifyIntake("¿Qué dato te gustaría compartir y con quién?")
	if !p.AllowCompanions || len(o.Participants) != 1 {
		return invalid, true
	}
	a := o.Participants[0]
	to := lookupRef(a.Ref, len(c.People))
	if len(a.Fields) != 1 || !presentLiteral(c.Fragments, a.Input, a.Literal) {
		return invalid, true
	}
	f := a.Fields[0]
	from := lookupRef(f.SharedFrom, len(c.People))
	if from < 0 || from == to || !slices.Contains(p.SharedWhenExplicit, f.Field) || f.Declined || !presentLiteral(c.Fragments, f.Input, f.Literal) {
		return invalid, true
	}
	if to < 0 {
		key, activity := newCompanionOffer(p, c)
		if key == "" || a.Role != "companion" || a.Ref != "n1" || from != 0 || f.Field != "email" || f.Session != 0 ||
			o.Activity != 0 && o.Activity != activity {
			return invalid, true
		}
		return TurnPlan{Reply: domain.AIBotReply{Text: newCompanionQuestion}, Question: key, Intake: true}, true
	}
	src, dst := c.People[from], c.People[to]
	if a.Role != dst.Role || src.Role != "primary" || dst.Role != "companion" || src.Group != dst.Group || src.Activity != dst.Activity || src.Kind == "cancellation" ||
		dst.Kind == "cancellation" || src.Fields[f.Field] == "" || dst.Fields[f.Field] != "" || dst.State != "draft" {
		return invalid, true
	}
	name := participantLabel(dst, to)
	msg := "¿Quieres que usemos tu mismo correo para " + name + "?"
	if f.Field == "participation_date" {
		if !activeRequestSession(p, src, c) {
			return invalid, true
		}
		msg = "¿También el " + strings.Replace(src.SessionLabel, " · ", " a las ", 1) + " para " + name + "?"
		if len(src.ExtraDates) > 0 {
			msg = "¿Quieres usar todas estas fechas para " + name + "?\n• " + strings.ReplaceAll(src.DateLabels(), " / ", "\n• ")
		}
	}
	return TurnPlan{Reply: domain.AIBotReply{Text: msg}, Question: shareKey(f.Field, from, to, c.People), Intake: true}, true
}

func acceptShared(p *domain.AIRequestPolicy, c domain.AIConversationContext, o observation) (observation, bool) {
	if len(o.Participants) != 1 || !p.AllowCompanions || len(o.Participants[0].Fields) != 0 {
		return o, false
	}
	a := o.Participants[0]
	to := lookupRef(a.Ref, len(c.People))
	if a.Role != "companion" || !presentLiteral(c.Fragments, a.Input, a.Literal) || len(c.Fragments) != 1 || a.Literal != c.Fragments[0] {
		return o, false
	}
	if to < 0 {
		key, activity := newCompanionOffer(p, c)
		if key == "" || a.Ref != "n1" || c.LastQuestion != key || o.Activity != 0 && o.Activity != activity {
			return o, false
		}
		a.Fields = []observedField{{Field: "email", SharedFrom: "p1", Literal: a.Literal, Input: a.Input}}
		o.Operation, o.Activity, o.Participants = "add", activity, []observedPerson{a}
		return o, true
	}
	for i, src := range c.People {
		if src.Role != "primary" {
			continue
		}
		for _, key := range p.SharedWhenExplicit {
			if c.LastQuestion == shareKey(key, i, to, c.People) {
				o.Operation = "supply"
				o.Participants = slices.Clone(o.Participants)
				o.Participants[0].Fields = []observedField{{Field: key, SharedFrom: ref(i), Literal: a.Literal, Input: a.Input}}
				return o, true
			}
		}
	}
	return o, false
}
