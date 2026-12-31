package domain

import (
	"testing"
	"time"
)

func TestAIFollowWindow(t *testing.T) {
	s := AIFollowSettings{Enabled: true, First: 3, Second: 20, Third: 48, Days: 62, Start: 9, End: 20}
	friday := time.Date(2027, 1, 8, 18, 30, 0, 0, LimaFollowZone)
	end := friday.Add(168 * time.Hour)
	monday := friday.AddDate(0, 0, 3).Add(-9*time.Hour - 30*time.Minute)
	if !s.Next(friday, friday, end, 0, time.Time{}).Equal(monday) {
		t.Fatal("closed weekend")
	}
	if !s.Next(friday, friday, friday.Add(24*time.Hour), 0, time.Time{}).IsZero() {
		t.Fatal("cloud window")
	}
	if !s.Next(friday, monday, end, 1, time.Time{}).IsZero() {
		t.Fatal("catch-up burst")
	}
	if !s.Next(friday, friday, end, 0, end).IsZero() {
		t.Fatal("after expiry")
	}
	requested := friday.Add(15 * time.Minute)
	if !s.Next(friday, friday, end, 0, requested).Equal(requested) {
		t.Fatal("requested time")
	}
	for _, bad := range []AIFollowSettings{{Enabled: true}, {Enabled: true, First: 5, Second: 2, Days: 1, End: 20}, {First: 1, Third: 2, Days: 127, End: 24}, {First: 1, Days: 128, End: 24}, {First: 1, Days: 1, End: 9, Start: 9}} {
		if bad.validate() == nil || !bad.Next(friday, friday, end, 0, time.Time{}).IsZero() {
			t.Fatal("invalid schedule")
		}
	}
	var old AIBotProfile
	if old.FollowUp.Enabled || old.Equal(AIBotProfile{FollowUp: s}) {
		t.Fatal("publication change not isolated")
	}
}
