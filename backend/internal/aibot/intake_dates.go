package aibot

import (
	"slices"
	"strings"

	"github.com/naperu/clarin/internal/domain"
)

// A single participant can choose more than one occurrence. Preserve a single
// receipt and contact, and reject the entire set if any part is ambiguous.
// The source message is common to all choices, so revoking it removes the
// evidence for the entire set.
func dateSet(p *domain.AIRequestPolicy, c domain.AIConversationContext, o observation, idx int, key string, person observedPerson) ([]domain.AIRequestDate, bool) {
	var dates []observedField
	for _, f := range person.Fields {
		if f.Field == "participation_date" {
			dates = append(dates, f)
		}
	}
	if len(dates) < 2 {
		return nil, true
	}
	if len(dates) > domain.MaxEventSessions || !p.Allows("participation_date") {
		return nil, false
	}
	var choices []domain.AIRequestDate
	for _, f := range dates {
		if f.Input != dates[0].Input || f.SharedFrom != "" || f.Declined || !presentLiteral(c.Fragments, f.Input, f.Literal) ||
			(o.Operation == "correct" && needsDateScope(c, idx, person, f)) {
			return nil, false
		}
		slot, ok := suppliedSession(p, c, o, idx, key, f)
		if !ok || slices.ContainsFunc(choices, func(d domain.AIRequestDate) bool { return d.ID == slot.ID }) {
			return nil, false
		}
		date, label := sessionDetails(slot)
		choices = append(choices, domain.AIRequestDate{ID: slot.ID, Date: date, Label: label})
	}
	return choices[1:], true
}

func multiOrdinalCount(person observedPerson, input int) int {
	n := 0
	for _, f := range person.Fields {
		if f.Field == "participation_date" && f.Input == input && datePosition.MatchString(strings.ToLower(f.Literal)) {
			n++
		}
	}
	return n
}

// A collective choice ("ambas", "todas") is only valid for the precise list
// just shown to this person. The model supplies intent, never synthetic dates.
func chooseOfferedDates(p *domain.AIRequestPolicy, c domain.AIConversationContext, o observation) (observation, bool) {
	if len(o.Participants) != 1 || len(c.Fragments) != 1 {
		return o, false
	}
	a := o.Participants[0]
	i := lookupRef(a.Ref, len(c.People))
	if i < 0 || c.People[i].Role != a.Role || len(a.Fields) > 0 || a.Input != 0 || a.Literal != c.Fragments[0] {
		return o, false
	}
	slots := priorDateList(p, c, i)
	if len(slots) < 2 || len(slots) > domain.MaxEventSessions {
		return o, false
	}
	// Never accept "all" against a partial list.
	for _, slot := range c.Sessions {
		if !slot.Disabled && slot.ActivityID == c.People[i].Activity && !slices.Contains(slots, slot) {
			return o, false
		}
	}
	for _, slot := range slots {
		a.Fields = append(a.Fields, observedField{Field: "participation_date", Literal: a.Literal, Session: slices.Index(c.Sessions, slot) + 1})
	}
	o.Participants = []observedPerson{a}
	return o, true
}

const channelQuestion = "¿Podemos usar este WhatsApp para contactarte sobre tu solicitud?"

func channelKey(p *domain.AIRequestPolicy, c domain.AIConversationContext, i int) string {
	if c.Phone != "present" || !p.Allows("mobile") || i < 0 || i >= len(c.People) {
		return ""
	}
	r := c.People[i]
	if r.Reserved || r.Role != "primary" || r.State != "pending" || r.ChannelConsent != nil || r.Kind == "cancellation" || r.Fields["mobile"] != "" || slices.Contains(r.Declined, "mobile") {
		return ""
	}
	return qKey("channel", i, r.Activity, r.Revision, r.Session, r.ExtraDates)
}

func channelDecision(p *domain.AIRequestPolicy, c domain.AIConversationContext, o observation) TurnPlan {
	unclear := clarifyIntake("¿Cómo te gustaría que el equipo se comunique contigo?")
	if len(o.Participants) != 1 || len(c.Fragments) != 1 {
		return unclear
	}
	a := o.Participants[0]
	idx := lookupRef(a.Ref, len(c.People))
	if key := channelKey(p, c, idx); key == "" || key != c.LastQuestion || a.Role != "primary" || a.Input != 0 || a.Literal != c.Fragments[0] || len(a.Fields) > 0 {
		return unclear
	}
	if _, _, ok := activityFor(p, c, o); !ok {
		return unclear
	}
	approved := o.Operation == "allow_channel"
	copy := c.Clone()
	copy.People[idx].ChannelConsent = &approved
	copy.People[idx].Revision++
	text := "Entendido. Dejé indicado que prefieres que no te contacten por este WhatsApp."
	if approved {
		text = "Gracias. Dejé indicado que el equipo puede contactarte por este WhatsApp sobre tu solicitud."
	}
	return TurnPlan{Intake: true, People: copy.People, Changes: []PersonChange{{Slot: idx, Input: 0, Progress: true, Fields: map[string]int{"channel_consent": 0}}}, Reply: domain.AIBotReply{Text: text}}
}
