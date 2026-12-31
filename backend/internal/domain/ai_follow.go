package domain

import (
	"errors"
	"time"
)

// A zero policy (including all existing publications) never initiates a message.
type AIFollowSettings struct {
	Enabled      bool   `json:"enabled"`
	First        int    `json:"first"`
	Second       int    `json:"second"`
	Third        int    `json:"third"`
	Start        int    `json:"start"`
	End          int    `json:"end"`
	Days         int    `json:"days"` // bit zero is Sunday
	Instructions string `json:"instructions"`
}

type AIFollowSignal struct {
	Status   string `json:"status"`
	Session  int    `json:"session"`
	Evidence string `json:"evidence"`
	When     string `json:"when"`
}

func (s AIFollowSettings) validate() error {
	if s == (AIFollowSettings{}) {
		return nil
	}
	if s.First < 1 || s.First > 167 || s.Second < 0 || s.Second > 167 || s.Third < 0 || s.Third > 167 ||
		s.Second != 0 && s.Second <= s.First || s.Third != 0 && (s.Second == 0 || s.Third <= s.Second) ||
		s.Start < 0 || s.Start >= s.End || s.End > 24 || s.Days < 1 || s.Days > 127 || !SafeAIBotText(s.Instructions, 600) {
		return errors.New("Revisa los días, el horario y los intervalos crecientes del seguimiento. El máximo es una semana.")
	}
	return nil
}

var LimaFollowZone = time.FixedZone("Perú", -5*3600)

func (s AIFollowSettings) Open(at time.Time) bool {
	t := at.In(LimaFollowZone)
	return s.Enabled && s.Days&(1<<t.Weekday()) != 0 && t.Hour() >= s.Start && t.Hour() < s.End
}

// Hours are offsets from the last customer message. When quiet hours move
// two offsets into the same window, skip the missed one instead of catching up.
func (s AIFollowSettings) Next(origin, after, before time.Time, attempt int, requested time.Time) time.Time {
	if !s.Enabled || s.validate() != nil || attempt < 0 || attempt > 2 {
		return time.Time{}
	}
	for _, hours := range []int{s.First, s.Second, s.Third}[attempt:] {
		if hours == 0 {
			break
		}
		t := origin.Add(time.Duration(hours) * time.Hour)
		if !requested.IsZero() {
			t = requested
			if !t.After(after) {
				return time.Time{}
			}
		}
		if !t.After(after) {
			continue
		}
		t = t.In(LimaFollowZone)
		for !s.Open(t) && t.Before(before) {
			if t.Hour() >= s.Start {
				t = t.AddDate(0, 0, 1)
			}
			t = time.Date(t.Year(), t.Month(), t.Day(), s.Start, 0, 0, 0, LimaFollowZone)
		}
		if t.Before(before) && t.Before(origin.Add(168*time.Hour)) {
			return t.UTC()
		}
		break
	}
	return time.Time{}
}
