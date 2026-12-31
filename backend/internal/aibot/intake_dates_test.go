package aibot

import (
	"strings"
	"testing"

	"github.com/naperu/clarin/internal/domain"
)

func fourOfferedDates(t *testing.T) domain.AIBotProfile {
	t.Helper()
	p := rehearsal(t)
	c := &p.RuntimeConversation
	c.Sessions = append(c.Sessions[:2:2], domain.AIAgentSession{ID: "three", ActivityID: "E1", Title: c.Sessions[0].Title, StartsAt: "2027-01-11T12:00:00-05:00"}, domain.AIAgentSession{ID: "four", ActivityID: "E1", Title: c.Sessions[0].Title, StartsAt: "2027-01-12T12:00:00-05:00"})
	const q = "Quiero registrarme. Elena Prado, familia@example.invalid"
	plan := decide(t, &p, q, "start", person("n1", q, field("full_name", "Elena Prado"), field("email", "familia@example.invalid")))
	if !strings.HasPrefix(plan.Question, "fields/") || strings.Count(plan.Reply.Text, "• ") != 4 || !strings.Contains(plan.Reply.Text, "varias fechas") {
		t.Fatal(plan)
	}
	return p
}

func TestIntakeSeveralDatesOneParticipant(t *testing.T) {
	p := fourOfferedDates(t)
	const msg = "La primera y la cuarta"
	plan := decide(t, &p, msg, "supply", person("p1", msg, dateField("primera", 1), dateField("cuarta", 4)))
	if len(plan.People) != 1 || plan.People[0].State != "pending" || len(plan.People[0].ExtraDates) != 1 || plan.People[0].ExtraDates[0].ID != "four" || plan.People[0].Fields["participation_date"] != "2027-01-07" || !strings.Contains(plan.Reply.Text, "martes") {
		t.Fatal(plan)
	}
	if !plan.People[0].CurrentDates(p.RuntimeConversation.Sessions) {
		t.Fatal("dates not current")
	}
	p.RuntimeConversation.Sessions[3].StartsAt = "2027-01-12T13:00:00-05:00"
	if plan.People[0].CurrentDates(p.RuntimeConversation.Sessions) {
		t.Fatal("time changed silently")
	}
}

func TestIntakeAllOfferedDatesConsentAndRefusal(t *testing.T) {
	for _, v := range []struct {
		msg, op string
		allow   bool
	}{{"Sí, pueden escribirme", "allow_channel", true}, {"Prefiero que no", "decline_channel", false}} {
		t.Run(v.op, func(t *testing.T) {
			p := fourOfferedDates(t)
			plan := decide(t, &p, "Todas", "all_dates", person("p1", "Todas"))
			if len(plan.People) != 1 || len(plan.People[0].ExtraDates) != 3 || !strings.Contains(plan.Reply.Text, channelQuestion) || !strings.HasPrefix(plan.Question, "channel/") {
				t.Fatal(plan)
			}
			answer := decide(t, &p, v.msg, v.op, person("p1", v.msg))
			if len(answer.Changes) != 1 || answer.People[0].ChannelConsent == nil || *answer.People[0].ChannelConsent != v.allow || answer.People[0].Fields["mobile"] != "" {
				t.Fatal(answer)
			}
			replay := decide(t, &p, v.msg, v.op, person("p1", v.msg))
			if len(replay.Changes) != 0 {
				t.Fatal("replayed decision")
			}
		})
	}
}

func TestIntakeSeveralDatesFailClosed(t *testing.T) {
	for _, code := range []string{"revised", "expired", "mismatch", "duplicate", "partial", "missing_phone"} {
		t.Run(code, func(t *testing.T) {
			p := fourOfferedDates(t)
			c := &p.RuntimeConversation
			const msg = "La primera y la cuarta"
			var plan TurnPlan
			switch code {
			case "revised":
				c.People[0].Revision++
			case "expired":
				c.Sessions[3].Disabled = true
			case "mismatch":
				plan = decide(t, &p, msg, "supply", person("p1", msg, dateField("primera", 1), dateField("cuarta", 3)))
			case "duplicate":
				plan = decide(t, &p, msg, "supply", person("p1", msg, dateField("primera", 1), dateField("primera", 1)))
			case "partial":
				plan = decide(t, &p, msg, "supply", person("p1", msg, dateField("primera", 1)))
			case "missing_phone":
				c.Phone = "hidden"
				plan = decide(t, &p, "Todas", "all_dates", person("p1", "Todas"))
				if strings.Contains(plan.Reply.Text, channelQuestion) {
					t.Fatal(plan)
				}
				plan = decide(t, &p, "Sí", "allow_channel", person("p1", "Sí"))
			}
			if code == "revised" || code == "expired" {
				plan = decide(t, &p, "Todas", "all_dates", person("p1", "Todas"))
			}
			if len(plan.Changes) > 0 {
				t.Fatal(plan)
			}
		})
	}
}

func TestIntakeSeveralDatesOnlyForIntendedPerson(t *testing.T) {
	p := fourOfferedDates(t)
	decide(t, &p, "Todas", "all_dates", person("p1", "Todas"))
	decide(t, &p, "Sí", "allow_channel", person("p1", "Sí"))
	plan := decide(t, &p, "También mi hijo, mismo correo y mismas fechas", "add", child("mi hijo", share("email", "mismo correo"), share("participation_date", "mismas fechas")))
	if len(plan.People) != 2 || len(plan.People[1].ExtraDates) != 3 || plan.People[1].ChannelConsent != nil {
		t.Fatal(plan)
	}
	plan.People[1].ExtraDates[0].Label = "changed"
	if plan.People[0].ExtraDates[0].Label == "changed" {
		t.Fatal("participants share mutable data")
	}
}

func TestIntakeSharedDatesConfirmEntireList(t *testing.T) {
	p := fourOfferedDates(t)
	decide(t, &p, "Todas", "all_dates", person("p1", "Todas"))
	const msg = "Va mi hijo Lucas Prado, mismo correo"
	decide(t, &p, msg, "add", child("mi hijo", field("full_name", "Lucas Prado"), share("email", "mismo correo")))
	const asked = "¿Podría ir conmigo?"
	offer := decide(t, &p, asked, "offer_share", person("p2", asked, share("participation_date", asked)))
	if strings.Count(offer.Reply.Text, "• ") != 4 {
		t.Fatal(offer)
	}
	confirmed := decide(t, &p, "Sí", "accept_share", person("p2", "Sí"))
	if len(confirmed.People) != 2 || len(confirmed.People[1].ExtraDates) != 3 || confirmed.People[1].State != "pending" {
		t.Fatal(confirmed)
	}
}

// Once the first session starts, the live agenda no longer contains it.
// Both the model and the local receipt should see only the remaining choices.
func TestIntakeReadRemainingDatesPreservesHistory(t *testing.T) {
	for _, state := range []string{"pending", "reviewed"} {
		t.Run(state, func(t *testing.T) {
			p := fourOfferedDates(t)
			decide(t, &p, "Todas", "all_dates", person("p1", "Todas"))
			c := &p.RuntimeConversation
			c.People[0].State = state
			original := c.People[0].Clone()
			c.Sessions = c.Sessions[1:]
			// Also simulate an edited start, which must not silently replace the old one.
			c.Sessions[1].StartsAt = "2027-01-11T13:00:00-05:00"
			view, ok := PartialRequestView(*c, c.People[0])
			if !ok || view.Session != c.Sessions[0].ID || len(view.ExtraDates) != 1 || view.ExtraDates[0].ID != "four" {
				t.Fatal(view)
			}
			plan := decide(t, &p, "¿Qué fechas tengo?", "status", person("p1", "¿Qué fechas tengo?"))
			text := plan.Reply.Text
			if len(plan.Changes) != 0 || !strings.Contains(text, "sábado 9") || !strings.Contains(text, "martes 12") || strings.Contains(text, "jueves 7") || strings.Contains(text, "lunes 11") {
				t.Fatal(text)
			}
			if c.People[0].DateLabels() != original.DateLabels() || c.People[0].Fields["participation_date"] != original.Fields["participation_date"] || c.People[0].Session != original.Session {
				t.Fatal("history overwritten")
			}
			if activeRequestSession(p.RequestPolicy, c.People[0], *c) {
				t.Fatal("partial list used for automatic sharing")
			}
			c.Sessions = nil
			if _, ok = PartialRequestView(*c, c.People[0]); ok {
				t.Fatal("stale dates still available")
			}
		})
	}
}
