package repository

import (
	"github.com/naperu/clarin/internal/domain"
	"time"
)

// Logbooks are per local calendar day, even when two slots start on the same
// day. In interval mode retain the pre-existing inclusive range contract.
func eventLogbookDates(start, end time.Time, slots []domain.EventSession) ([]time.Time, error) {
	dates := []time.Time{}
	day := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
	if len(slots) > 0 {
		for _, s := range slots {
			d := day(s.StartsAt.In(aiLima))
			if len(dates) == 0 || !d.Equal(dates[len(dates)-1]) {
				dates = append(dates, d)
			}
		}
		return dates, nil
	}
	if start.IsZero() || end.Before(start) || end.Sub(start) > 366*24*time.Hour {
		return nil, ErrLogbookInvalid
	}
	for d, last := day(start), day(end); !d.After(last); d = d.AddDate(0, 0, 1) {
		dates = append(dates, d)
	}
	return dates, nil
}
