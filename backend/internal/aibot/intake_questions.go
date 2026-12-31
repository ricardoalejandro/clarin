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

func projectedQuestion(c domain.AIConversationContext) string {
	kind, _, _ := strings.Cut(c.LastQuestion, "/")
	switch kind {
	case "register", "share_email", "share_participation_date", "fields", "optional":
		return kind
	default:
		return ""
	}
}

// Only a list actually offered to one participant may be answered by
// position. The order, calendar, participant revision and line of the
// original outgoing question must still match on the next turn.
func offeredDates(c domain.AIConversationContext, key string) []domain.AIAgentSession {
	var slots []domain.AIAgentSession
	for _, s := range c.Sessions {
		if s.ActivityID == key && !s.Disabled {
			slots = append(slots, s)
		}
	}
	if len(slots) > 3 {
		return nil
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

func invitation(p *domain.AIRequestPolicy, c domain.AIConversationContext, o observation, question, body string) TurnPlan {
	if unsupportedReceipt.MatchString(body) || privateRecallDataInReply(body) || !domain.SafeAIBotText(body, 950) || len(o.Participants) > 1 {
		return clarifyIntake("¿Qué actividad te interesa?")
	}
	prompt := map[string]string{
		"event_interest": "¿Te gustaría dejar tu solicitud para participar?",
		"reservation":    "¿Te gustaría solicitar una reserva?",
		"quote":          "¿Te gustaría solicitar una cotización?",
		"inquiry":        "¿Te gustaría dejar tu consulta al equipo?",
	}[p.Purpose]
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
		_, label := sessionDetails(s)
		prompt = "¿Te gustaría dejar una solicitud para " + s.Title + " el " + strings.Replace(label, " · ", " a las ", 1) + "?"
		code = qKey("register", s)
	} else if o.Activity > 0 {
		if key, t, ok := activityFor(p, c, o); ok && key != p.Purpose {
			prompt = "¿Te gustaría dejar una solicitud para " + t + "?"
			code = qKey("register", key, t)
		} else {
			return clarifyIntake("¿Qué actividad te interesa?")
		}
	}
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
	return qKey("share_"+k, from, to, a.ID, b.ID, a.Revision, b.Revision, a.Activity, a.Session)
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
	if to < 0 || len(a.Fields) != 1 || !presentLiteral(c.Fragments, a.Input, a.Literal) {
		return invalid, true
	}
	f := a.Fields[0]
	from := lookupRef(f.SharedFrom, len(c.People))
	if from < 0 || from == to || !slices.Contains(p.SharedWhenExplicit, f.Field) || f.Declined || !presentLiteral(c.Fragments, f.Input, f.Literal) {
		return invalid, true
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
	}
	return TurnPlan{Reply: domain.AIBotReply{Text: msg}, Question: shareKey(f.Field, from, to, c.People), Intake: true}, true
}

func acceptShared(p *domain.AIRequestPolicy, c domain.AIConversationContext, o observation) (observation, bool) {
	if len(o.Participants) != 1 || !p.AllowCompanions || len(o.Participants[0].Fields) != 0 {
		return o, false
	}
	a := o.Participants[0]
	to := lookupRef(a.Ref, len(c.People))
	if to < 0 || a.Role != "companion" || !presentLiteral(c.Fragments, a.Input, a.Literal) || len(c.Fragments) != 1 || a.Literal != c.Fragments[0] {
		return o, false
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
