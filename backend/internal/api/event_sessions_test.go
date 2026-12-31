package api

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

func TestEventSessionsPostgres(t *testing.T) {
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	l := newIntakeLab(t, pool, domain.DeviceProviderWhatsAppWeb, false)
	ctx, repo, logs, bots := l.ctx, l.s.repos.Event, l.s.repos.Logbook, l.s.repos.Bot
	first := time.Date(time.Now().Year()+2, 1, 9, 20, 0, 0, 0, time.FixedZone("Lima", -5*3600))
	last := first.Add(48 * time.Hour)
	e := &domain.Event{AccountID: l.actor.Account, Name: "Agenda de prueba"}
	l.check(e.SetSessions([]domain.EventSession{{StartsAt: first.Add(-time.Hour)}, {StartsAt: first}, {StartsAt: last}}))
	l.check(repo.Create(ctx, e))
	got, err := repo.GetByID(ctx, e.ID)
	l.check(err)
	if len(got.SessionDates) != 3 || got.SessionDates[1].ID != e.SessionDates[1].ID || !got.EventEnd.Equal(last) {
		t.Fatal("slots changed on read")
	}
	for day, want := range []int{1, 0, 1} {
		from := first.AddDate(0, 0, day).Add(-20 * time.Hour)
		to := from.Add(24*time.Hour - time.Second)
		rows, total, err := repo.GetByAccountID(ctx, e.AccountID, domain.EventFilter{DateFrom: &from, DateTo: &to, Limit: 5})
		l.check(err)
		if len(rows) != want || total != want || want == 1 && len(rows[0].SessionDates) != 3 {
			t.Fatalf("wrong date filter, offset %d, total %d", day, total)
		}
	}
	events, err := bots.AIAgentEvents(ctx, l.actor, "", []string{e.ID.String()})
	l.check(err)
	if len(events) != 1 || len(events[0].Dates) != 3 || events[0].Dates[1].ID != e.SessionDates[1].ID.String() || events[0].Dates[1].StartsAt.Hour() != 20 {
		t.Fatal("activation did not project the correct slots")
	}
	other := newIntakeLab(t, pool, domain.DeviceProviderWhatsAppWeb, false)
	foreign, _ := bots.AIAgentEvents(ctx, other.actor, "", []string{e.ID.String()})
	if len(foreign) > 0 {
		t.Fatal("foreign dates leaked")
	}
	preview, err := logs.AutoCreatePreview(ctx, e.AccountID, e.ID, *got.EventDate, *got.EventEnd, got.SessionDates...)
	l.check(err)
	if !slices.Equal(preview["dates"].([]string), []string{first.Format(time.DateOnly), last.Format(time.DateOnly)}) {
		t.Fatal(preview)
	}
	for _, n := range []int{2, 0} {
		rows, err := logs.CreateForSchedule(ctx, got, *got.EventEnd, nil)
		l.check(err)
		if len(rows) != n {
			t.Fatalf("created %d logbooks, expected %d", len(rows), n)
		}
	}
	l.exec("UPDATE events SET updated_at=updated_at+interval '1 minute' WHERE id=$1", e.ID)
	if _, err := logs.CreateForSchedule(ctx, got, *got.EventEnd, nil); !errors.Is(err, repository.ErrLogbookVersion) {
		t.Fatal("stale preview must not be applied", err)
	}
	l.exec("UPDATE events SET status='completed' WHERE id=$1", e.ID)
	events, err = bots.AIAgentEvents(ctx, l.actor, "", []string{e.ID.String()})
	l.check(err)
	if len(events) > 0 {
		t.Fatal("completed event visible in schedule")
	}
	legacy := &domain.Event{AccountID: l.actor.Account, Name: "Intervalo", EventDate: &first, EventEnd: &last}
	l.check(repo.Create(ctx, legacy))
	preview, err = logs.AutoCreatePreview(ctx, e.AccountID, legacy.ID, first, last)
	l.check(err)
	if preview["total"] != 3 {
		t.Fatal("legacy interval changed", preview)
	}
}

// Drive the worker with synthetic provider replies, then query and review
// the same request through the operator path. No enrollment is created.
func TestAIRequestSeveralDatesPostgres(t *testing.T) {
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	l := newIntakeLab(t, pool, domain.DeviceProviderWhatsAppWeb, false, 2, 4, 6)
	const q = "Quiero participar. Elena Prado, familia@example.invalid."
	l.turn(q, proposed("start", "n1", "primary", q, observed("full_name", "Elena Prado"), observed("email", "familia@example.invalid")))
	if strings.Count(l.lastAnswer, "• ") != 4 {
		t.Fatal(l.lastAnswer)
	}
	const msg = "La primera y la cuarta"
	fourth := observed("participation_date", "cuarta")
	fourth["session"] = 4
	l.turn(msg, proposed("supply", "p1", "primary", msg, observed("participation_date", "primera"), fourth))
	l.pending(1)
	if !strings.Contains(l.lastAnswer, "este WhatsApp") {
		t.Fatal(l.lastAnswer)
	}
	l.turn("Sí", proposed("allow_channel", "p1", "primary", "Sí"))
	l.pending(1)
	expected := []string{l.date, l.shift(6)}
	for _, day := range append(slices.Clone(expected), l.shift(2)) {
		page, err := l.s.repos.Chat.ChatRequests(l.ctx, l.actor, repository.ChatRequestQuery{Date: day, Limit: 20})
		l.check(err)
		if !slices.Contains(expected, day) {
			if page.Total != 0 {
				t.Fatal("unselected date matched")
			}
			continue
		}
		if page.Total != 1 || len(page.Rows) != 1 {
			t.Fatal(page.Total)
		}
		r := page.Rows[0]
		if !slices.Equal(r.Dates, expected) || r.ChannelConsent == nil || !*r.ChannelConsent || r.Fields.Mobile != "" {
			t.Fatal(r)
		}
	}
	page, err := l.s.repos.Chat.ChatRequests(l.ctx, l.actor, repository.ChatRequestQuery{Chat: l.chat, Limit: 20})
	l.check(err)
	if len(page.Rows) != 1 {
		t.Fatal("participant duplicated")
	}
	r := page.Rows[0]
	_, err = l.s.repos.Chat.ReviewChatRequest(l.ctx, l.actor, l.chat, r.ID, uuid.New(), r.Revision)
	l.check(err)
	l.pending(0)
	var enrolled int
	l.check(pool.QueryRow(l.ctx, "SELECT count(*) FROM event_participants p JOIN events e ON e.id=p.event_id WHERE e.account_id=$1", l.actor.Account).Scan(&enrolled))
	if l.count("ai_chat_requests") != 1 || enrolled != 0 {
		t.Fatal("unexpected side effect")
	}
}

func TestAIRequestChangedDatesNeedNewSelection(t *testing.T) {
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	l := newIntakeLab(t, pool, domain.DeviceProviderWhatsAppWeb, false, 2)
	second := observed("participation_date", l.shift(2))
	second["session"] = 2
	q := "Me gustaría participar el " + l.date + " y el " + l.shift(2)
	l.turn(q, proposed("start", "n1", "primary", q, observed("participation_date", l.date), second))
	// The second slot has moved since the draft was started. Keep the
	// person's other data and ask for an explicit, current selection.
	l.exec("UPDATE ai_chat_requests SET extra_dates=jsonb_set(extra_dates,'{0,label}',to_jsonb('Horario anterior'::text)) WHERE account_id=$1 AND state='draft'", l.actor.Account)
	const name = "Elena Prado"
	l.turn(name, proposed("supply", "p1", "primary", name, observed("full_name", name)))
	var nameOnly bool
	l.check(pool.QueryRow(l.ctx, `SELECT state='draft' AND session_id='' AND extra_dates IS NULL AND NOT fields?'participation_date'
        AND fields->>'full_name'=$2 FROM ai_chat_requests WHERE account_id=$1`, l.actor.Account, name).Scan(&nameOnly))
	if !nameOnly {
		t.Fatal("an incomplete selection survived a schedule change")
	}
	const email = "familia@example.invalid"
	l.turn(email, proposed("supply", "p1", "primary", email, observed("email", email)))
	l.pending(0)
	if strings.Count(l.lastAnswer, "• ") != 2 {
		t.Fatal(l.lastAnswer)
	}
}
