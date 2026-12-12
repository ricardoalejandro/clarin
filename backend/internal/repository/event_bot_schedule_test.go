package repository

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

func TestEventBotPublicProfileValidation(t *testing.T) {
	start := time.Date(2030, 1, 1, 23, 0, 0, 0, time.UTC)
	sameDay := start.Add(time.Hour * 2) // different UTC day, still the same day in Lima
	nextDay := start.Add(time.Hour * 7)
	valid := func() domain.EventBotProfile {
		return domain.EventBotProfile{Enabled: true, Description: " Public ", Timezone: "America/Lima", ScheduleMode: "single",
			ImageURL: "https://cdn.example.org/cover.png", Sessions: []domain.EventBotSession{{StartsAt: start, EndsAt: &sameDay, Available: true}}}
	}
	p := valid()
	if err := normalizeEventBotProfile(&p); err != nil || p.Description != "Public" || p.Sessions[0].ID == uuid.Nil || p.Sessions[0].Available {
		t.Fatal("normalize", err, p)
	}
	for _, url := range []string{"http://example.org/a", "https://localhost:443/a", "https://127.0.0.1/x", "https://[::1]/x", "https://cdn.example.org/x?key=1", "https://u@cdn.example.org/x", "https://foo.local/x", "https://127.1", "https://0x7f.0x1"} {
		if eventBotImageURL(url) {
			t.Errorf("unsafe link %q", url)
		}
	}
	for _, edit := range []func(*domain.EventBotProfile){
		func(p *domain.EventBotProfile) { p.Description = " " },
		func(p *domain.EventBotProfile) { p.Timezone = "Not/Real" },
		func(p *domain.EventBotProfile) { p.Sessions[0].EndsAt = &nextDay },
		func(p *domain.EventBotProfile) { p.Sessions[0].Capacity = -1 },
		func(p *domain.EventBotProfile) { p.ScheduleMode = "range"; p.Sessions[0].EndsAt = nil },
		func(p *domain.EventBotProfile) { p.ScheduleMode = "choice" },
		func(p *domain.EventBotProfile) {
			p.ScheduleMode = "series"
			p.Sessions = append(p.Sessions, domain.EventBotSession{StartsAt: start.Add(time.Hour)})
		},
		func(p *domain.EventBotProfile) {
			p.ScheduleMode = "choice"
			p.Sessions = append(p.Sessions, p.Sessions[0])
		},
		func(p *domain.EventBotProfile) { p.StageMap = map[string]uuid.UUID{"delete": uuid.New()} },
	} {
		p = valid()
		edit(&p)
		if err := normalizeEventBotProfile(&p); err == nil {
			t.Errorf("invalid profile accepted: %+v", p)
		}
	}
}

func TestEventBotRegistrationDateRules(t *testing.T) {
	now := time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)
	start, end := now.Add(time.Hour), now.Add(4*time.Hour)
	id := uuid.New()
	p := domain.EventBotProfile{Enabled: true, RegistrationOpen: true, Description: "Public", Timezone: "America/Lima", ScheduleMode: "legacy"}
	card, ok := publicEventBotCard(id, "Event", p, &start, &end, true, nil, now)
	if !ok || !card.CanRegister || len(card.Sessions) != 1 || card.Sessions[0].StartsAt.Hour() != 8 {
		t.Fatal("legacy interval in event timezone", card)
	}
	if slots, err := eventBotSelection(card, nil); err != nil || len(slots) != 0 {
		t.Fatal("legacy reservation", slots, err)
	}
	card, ok = publicEventBotCard(id, "Event", p, &start, &end, true, nil, start)
	if !ok || card.CanRegister {
		t.Fatal("ongoing events are information only")
	}
	if _, ok = publicEventBotCard(id, "Event", p, &start, &end, true, nil, end); ok {
		t.Fatal("ended event is still visible")
	}
	if card, ok = publicEventBotCard(id, "Event", p, nil, nil, true, nil, now); !ok || card.CanRegister {
		t.Fatal("undated event cannot be booked")
	}
	p.ScheduleMode = "series"
	first, last := uuid.New(), uuid.New()
	p.Sessions = []domain.EventBotSession{{ID: first, StartsAt: start, Capacity: 1}, {ID: last, StartsAt: end, Capacity: 2}}
	seats := eventBotSeats{first.String(): 1}
	card, ok = publicEventBotCard(id, "Event", p, nil, nil, true, seats, now)
	if !ok || card.CanRegister || card.Sessions[1].Available {
		t.Fatal("partial series offered")
	}
	card, _ = publicEventBotCard(id, "Event", p, nil, nil, true, nil, now)
	if slots, err := eventBotSelection(card, nil); err != nil || !slices.Equal(slots, []uuid.UUID{first, last}) {
		t.Fatal("series selection", slots, err)
	}
	p.ScheduleMode = "choice"
	card, _ = publicEventBotCard(id, "Event", p, nil, nil, true, seats, now)
	if !card.CanRegister {
		t.Fatal("a free seat should remain bookable")
	}
	if _, err := eventBotSelection(card, &first); !errors.Is(err, ErrEventBotFull) {
		t.Fatal("full slot", err)
	}
	if slots, err := eventBotSelection(card, &last); err != nil || !slices.Equal(slots, []uuid.UUID{last}) {
		t.Fatal("choice", slots, err)
	}
	if _, err := eventBotSelection(card, nil); !errors.Is(err, ErrEventBotSession) {
		t.Fatal("choice without slot", err)
	}
	if card, _ = publicEventBotCard(id, "Event", p, nil, nil, false, nil, now); card.CanRegister || card.Sessions[0].Available {
		t.Fatal("read-only grant")
	}
}

func TestEventBotPrivacyCanAlwaysCloseRegistration(t *testing.T) {
	s := domain.EventBotSession{ID: uuid.New(), StartsAt: time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC), Capacity: 1}
	p := domain.EventBotProfile{Revision: 1, Enabled: true, RegistrationOpen: true, ScheduleMode: "single", Sessions: []domain.EventBotSession{s}}
	seats := eventBotSeats{"all": 2}
	if checkEventBotReservations(p, p, seats) == nil {
		t.Fatal("over capacity accepted")
	}
	closed := p
	closed.RegistrationOpen = false
	if err := checkEventBotReservations(p, closed, seats); err != nil {
		t.Fatal("closing must remain possible", err)
	}
	hidden := p
	hidden.Enabled = false
	if err := checkEventBotReservations(p, hidden, seats); err != nil {
		t.Fatal("unpublishing must remain possible", err)
	}
}
