package repository

import (
	"context"
	"testing"
	"time"
)

func TestTeamPresencePostgres(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	r := NewRepositories(pool)
	ctx := context.Background()
	primary, other := integrityProgram(t, pool), integrityProgram(t, pool)
	for _, account := range []integrityProgramFixture{primary, other} {
		integrityExec(t, pool, `INSERT INTO user_accounts(user_id,account_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, primary.user, account.account)
	}
	midnight := time.Date(2026, 12, 19, 5, 0, 0, 0, time.UTC)
	record := func(f integrityProgramFixture, at, activity time.Time, active bool) {
		t.Helper()
		err := r.RecordTeamPresence(ctx, TeamPresenceSample{AccountID: f.account, UserID: primary.user, ObservedAt: at, LastActivityAt: activity, Active: active})
		if err != nil {
			t.Fatal(err)
		}
	}
	record(primary, midnight.Add(-time.Second), midnight.Add(-time.Minute), true)
	record(primary, midnight, midnight.Add(-time.Hour), false)
	last := midnight.Add(45 * time.Second)
	record(primary, last, last, true)
	record(primary, last, last, true)
	record(primary, midnight, midnight.Add(-time.Hour), false)
	record(primary, last.Add(10*time.Minute), last, false)
	record(primary, last.AddDate(0, 0, -7), last.AddDate(0, 0, -7), true)
	record(other, midnight, midnight, false)
	check := func(f integrityProgramFixture, days, connected, active int, wantLast time.Time) {
		t.Helper()
		rows, err := r.TeamPresenceReport(ctx, f.account, last.Add(time.Hour), days)
		if err != nil || len(rows) != 1 || rows[0].ConnectedMinutes != connected || rows[0].ActiveMinutes != active || !rows[0].LastActivityAt.Equal(wantLast) || rows[0].UserID != primary.user {
			t.Fatalf("days=%d rows=%+v, err=%v", days, rows, err)
		}
	}
	check(primary, 1, 2, 1, last)
	check(primary, 7, 3, 2, last)
	check(other, 7, 1, 0, midnight)
	for _, f := range []integrityProgramFixture{primary, other} {
		want := last
		if f.account == other.account {
			want = midnight
		}
		previous, err := r.TeamLastInteractions(ctx, f.account)
		if err != nil || len(previous) != 1 || previous[0].UserID != primary.user || !previous[0].LastActivityAt.Equal(want) {
			t.Fatalf("incorrect last interaction %+v %v", previous, err)
		}
	}
	integrityExec(t, pool, `DELETE FROM user_accounts WHERE account_id=$1 AND user_id=$2`, other.account, primary.user)
	record(other, last, last, true)
	if previous, err := r.TeamLastInteractions(ctx, other.account); err != nil || len(previous) != 0 {
		t.Fatal("revoked user remained in roster", previous, err)
	}
	if rows, err := r.TeamPresenceReport(ctx, other.account, last, 7); err != nil || len(rows) != 0 {
		t.Fatalf("revoked membership: %+v %v", rows, err)
	}
	check(primary, 7, 3, 2, last)
}
