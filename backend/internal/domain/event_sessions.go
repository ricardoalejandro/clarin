package domain

import (
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
)

// Explicit dates are alternatives within one CRM event, never enrollments.
// With no explicit dates the original EventDate/EventEnd interval is authoritative.
const MaxEventSessions = 8

type EventSession struct {
	ID       uuid.UUID  `json:"id"`
	StartsAt time.Time  `json:"starts_at"`
	EndsAt   *time.Time `json:"ends_at,omitempty"`
}

// SetSessions accepts only issued IDs belonging to this event. Converting an
// existing start keeps the ID used by active requests. Moving a slot keeps its
// ID but intentionally invalidates an earlier choice of date or time.
func (e *Event) SetSessions(rows []EventSession) error {
	if len(rows) == 0 {
		e.SessionDates = nil
		return nil
	}
	if len(rows) > MaxEventSessions {
		return errors.New("Puedes incluir hasta ocho fechas en el evento.")
	}
	rows = slices.Clone(rows)
	slices.SortFunc(rows, func(a, b EventSession) int { return a.StartsAt.Compare(b.StartsAt) })
	ids := map[uuid.UUID]bool{}
	for i := range rows {
		d := &rows[i]
		if d.StartsAt.Year() < 2000 || d.StartsAt.Year() > 2150 || d.StartsAt.Second() != 0 || d.StartsAt.Nanosecond() != 0 ||
			d.EndsAt != nil && (!d.EndsAt.After(d.StartsAt) || d.EndsAt.Year() > 2150 || d.EndsAt.Second() != 0 || d.EndsAt.Nanosecond() != 0) {
			return errors.New("Revisa el inicio y el fin de cada fecha.")
		}
		d.StartsAt = d.StartsAt.UTC()
		if d.EndsAt != nil {
			end := d.EndsAt.UTC()
			d.EndsAt = &end
		}
		if i > 0 && (d.StartsAt.Equal(rows[i-1].StartsAt) || rows[i-1].EndsAt != nil && rows[i-1].EndsAt.After(d.StartsAt)) {
			return errors.New("Las fechas no pueden coincidir ni superponerse.")
		}
		if d.ID == uuid.Nil {
			if e.ID != uuid.Nil && len(e.SessionDates) == 0 && e.EventDate != nil && d.StartsAt.Equal(e.EventDate.Truncate(time.Minute)) {
				d.ID = e.ID
			} else {
				d.ID = uuid.New()
			}
		} else if !slices.ContainsFunc(e.SessionDates, func(prev EventSession) bool { return d.ID == prev.ID }) {
			return errors.New("La fecha no pertenece a este evento. Actualiza la configuración.")
		}
		if ids[d.ID] {
			return errors.New("Revisa las fechas repetidas del evento.")
		}
		ids[d.ID] = true
	}
	e.SessionDates = rows
	e.EventDate = &rows[0].StartsAt
	last := rows[len(rows)-1]
	e.EventEnd = last.EndsAt
	if len(rows) > 1 && e.EventEnd == nil {
		e.EventEnd = &last.StartsAt
	}
	return nil
}
