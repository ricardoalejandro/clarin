package aibot

import "github.com/naperu/clarin/internal/domain"

// Only an operator can enable a local reservation. Never infer it from a
// prompt, a price, a participant's message or an imported CRM event.
func automaticBooking(p *domain.AIRequestPolicy, c domain.AIConversationContext, activity string) (enabled, manualReminder bool) {
	if !datedRegistration(p) || activity == "" || c.Blocked {
		return false, false
	}
	for _, s := range c.Sessions {
		if s.ActivityID != activity || s.Disabled {
			continue
		}
		if !s.AutoReserve || (enabled && manualReminder != s.ManualReminder) {
			return false, false
		}
		enabled, manualReminder = true, s.ManualReminder
	}
	return enabled, manualReminder
}

func (style intakeStyle) bookingIntro(r domain.AIRequestPerson) string {
	subject := style.address("tu reserva", "su reserva")
	if r.Role == "companion" {
		subject = style.address("la reserva de tu acompañante", "la reserva de su acompañante")
	}
	return "Para completar " + subject + " en «" + r.Title + "», "
}

func (style intakeStyle) bookingStatus(p *domain.AIRequestPolicy, r domain.AIRequestPerson, c domain.AIConversationContext) string {
	date := currentRequestDate(p, r, c)
	if date == "" {
		return "La fecha de la reserva ya no coincide con la agenda vigente."
	}
	return "Reserva confirmada" + date + "."
}
