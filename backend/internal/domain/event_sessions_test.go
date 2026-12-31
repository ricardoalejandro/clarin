package domain

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestEventSessionsLegacyAndRescheduled(t *testing.T) {
	first := time.Date(2030, 1, 7, 19, 0, 0, 0, time.FixedZone("Lima", -5*3600))
	last := first.Add(72 * time.Hour)
	e := Event{ID: uuid.New(), EventDate: &first}
	if err := e.SetSessions([]EventSession{{StartsAt: last}, {StartsAt: first}}); err != nil {
		t.Fatal(err)
	}
	if e.SessionDates[0].ID != e.ID || !e.EventDate.Equal(first) || !e.EventEnd.Equal(last) {
		t.Fatal("interval or original slot lost")
	}
	later := e.SessionDates[1]
	later.StartsAt = first.Add(-time.Hour)
	if err := e.SetSessions([]EventSession{e.SessionDates[0], later}); err != nil {
		t.Fatal(err)
	}
	if e.SessionDates[0].ID != later.ID || !e.EventDate.Equal(later.StartsAt) {
		t.Fatal("rescheduling changed the ID")
	}
	if err := e.SetSessions(nil); err != nil || e.SessionDates != nil {
		t.Fatal("interval mode not restored")
	}
}

func TestEventSessionsInvalidChangesAreAtomic(t *testing.T) {
	first := time.Date(2030, 1, 7, 19, 0, 0, 0, time.UTC)
	last := first.Add(2 * time.Hour)
	e := Event{ID: uuid.New(), EventDate: &first}
	if err := e.SetSessions([]EventSession{{StartsAt: first}}); err != nil {
		t.Fatal(err)
	}
	for code, rows := range map[string][]EventSession{
		"foreign":       {{ID: uuid.New(), StartsAt: first}},
		"same start":    {{StartsAt: first}, {StartsAt: first}},
		"same identity": {{ID: e.ID, StartsAt: first}, {ID: e.ID, StartsAt: last}},
		"empty slot":    {{}},
		"backwards":     {{StartsAt: last, EndsAt: &first}},
		"overlap":       {{StartsAt: first, EndsAt: &last}, {StartsAt: first.Add(time.Hour)}},
		"limit":         make([]EventSession, MaxEventSessions+1),
	} {
		if e.SetSessions(rows) == nil || len(e.SessionDates) != 1 || e.SessionDates[0].ID != e.ID || !e.EventDate.Equal(first) {
			t.Errorf("accepted %s", code)
		}
	}
}
