package domain

import (
	"strings"
	"time"
)

// Keep the original date projection for clients that know only one choice.
// Additional dates are part of the same participant, review and revision.
type AIRequestDate struct {
	ID    string `json:"id"`
	Date  string `json:"date"`
	Label string `json:"label"`
}

func (r AIRequestPerson) DateLabels() string {
	labels := []string{r.SessionLabel}
	for _, d := range r.ExtraDates {
		labels = append(labels, d.Label)
	}
	return strings.Join(labels, " / ")
}

func (r AIRequestPerson) CurrentDates(sessions []AIAgentSession) bool {
	for _, d := range r.ExtraDates {
		found := false
		for _, s := range sessions {
			if s.ID != d.ID || s.ActivityID != r.Activity || s.Disabled {
				continue
			}
			t, err := time.Parse(time.RFC3339, s.StartsAt)
			if err == nil && t.Format(time.DateOnly) == d.Date && strings.HasSuffix(d.Label, t.Format("15:04")) {
				found = true
			}
			break
		}
		if !found {
			return false
		}
	}
	return true
}
