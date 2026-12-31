package aibot

import (
	"slices"
	"strings"

	"github.com/naperu/clarin/internal/domain"
)

// Asking who wants to change dates has no effect on any participant. The
// outbound question binds the proposed session and the visible group. A
// reply needs fresh evidence of the chosen recipients. It cannot supply a
// different date, create a participant, or double as consent to transfer.
func dateScopeKey(p *domain.AIRequestPolicy, c domain.AIConversationContext, slot domain.AIAgentSession) string {
	if !p.AllowCompanions || !p.Allows("participation_date") || slot.Disabled || slot.ID == "" || c.Blocked {
		return ""
	}
	if day, _ := sessionDetails(slot); day == "" || day < c.Today {
		return ""
	}
	var members []any
	var group string
	primary := false
	for i, r := range c.People {
		if r.Activity != slot.ActivityID || r.State == "draft" || r.Kind == "cancellation" {
			continue
		}
		if len(members) == 0 {
			group = r.Group
		}
		if r.Group != group || !activeRequestSession(p, r, c) {
			return ""
		}
		if r.Role == "primary" {
			if primary {
				return ""
			}
			primary = true
		}
		members = append(members, []any{i, r.ID, r.Revision, r.State, r.Kind, r.Session})
	}
	if !primary || len(members) < 2 {
		return ""
	}
	return qKey("date_scope", slot, group, members)
}

func dateScopeText(slot domain.AIAgentSession) string {
	_, label := sessionDetails(slot)
	return "¿Para quién sería el cambio al " + strings.Replace(label, " · ", " a las ", 1) + "? Puedes indicar si es solo para ti o quiénes cambiarían de fecha."
}

// A date is not evidence of the person whose existing session should move.
// Both literals have already been validated against the original fragments.
// The model identifies the person. We only check that the spans are distinct.
func needsDateScope(c domain.AIConversationContext, idx int, a observedPerson, f observedField) bool {
	if idx >= len(c.People) || len(c.People) < 2 || a.Input != f.Input {
		return false
	}
	r := c.People[idx]
	if r.State == "draft" || r.Session == "" {
		return false
	}
	source := c.Fragments[f.Input]
	target, day := strings.Index(source, a.Literal), strings.Index(source, f.Literal)
	if target+len(a.Literal) <= day || day+len(f.Literal) <= target {
		return false
	}
	for other, member := range c.People {
		if other != idx && r.Group == member.Group && r.Activity == member.Activity && member.State != "draft" && member.Kind != "cancellation" {
			return true
		}
	}
	return false
}

func proposeDate(p *domain.AIRequestPolicy, c domain.AIConversationContext, o observation) TurnPlan {
	unclear := clarifyIntake("¿Quién desea cambiar de fecha y qué día prefiere?")
	if len(o.Participants) != 1 {
		return unclear
	}
	a := o.Participants[0]
	idx := lookupRef(a.Ref, len(c.People))
	if idx < 0 || a.Role != "primary" || c.People[idx].Role != a.Role || len(a.Fields) != 1 || !presentLiteral(c.Fragments, a.Input, a.Literal) {
		return unclear
	}
	f := a.Fields[0]
	if f.Field != "participation_date" || f.Declined || f.SharedFrom != "" || !presentLiteral(c.Fragments, f.Input, f.Literal) {
		return unclear
	}
	key, _, ok := activityFor(p, c, o)
	if !ok || key != c.People[idx].Activity {
		return unclear
	}
	slot, ok := observedSession(c, key, f)
	if !ok {
		return unclear
	}
	code := dateScopeKey(p, c, slot)
	if code == "" {
		return unclear
	}
	return TurnPlan{Intake: true, Question: code, Reply: domain.AIBotReply{Text: dateScopeText(slot)}}
}

func proposedDate(p *domain.AIRequestPolicy, c domain.AIConversationContext) (domain.AIAgentSession, int) {
	if strings.HasPrefix(c.LastQuestion, "date_scope/") {
		for _, slot := range c.Sessions {
			if c.LastQuestion == dateScopeKey(p, c, slot) {
				return slot, slices.Index(activityKeys(c.Sessions), slot.ActivityID) + 1
			}
		}
	}
	return domain.AIAgentSession{}, 0
}

func selectDate(p *domain.AIRequestPolicy, c domain.AIConversationContext, o observation) (observation, domain.AIAgentSession, bool) {
	slot, index := proposedDate(p, c)
	if index == 0 || o.Activity != 0 && o.Activity != index || len(o.Participants) == 0 || len(c.Fragments) != 1 {
		return o, slot, false
	}
	for _, a := range o.Participants {
		i := lookupRef(a.Ref, len(c.People))
		if i < 0 || a.Input != 0 || a.Literal != c.Fragments[0] || len(a.Fields) != 0 {
			return o, slot, false
		}
		r := c.People[i]
		if r.Role != a.Role || r.State == "draft" || r.Activity != slot.ActivityID || r.Kind == "cancellation" {
			return o, slot, false
		}
	}
	o.Operation, o.Activity = "correct", index
	return o, slot, true
}
