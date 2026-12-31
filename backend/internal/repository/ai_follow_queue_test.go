package repository

import (
	"context"
	"errors"
	"testing"
)

func TestNextDueFollow(t *testing.T) {
	want := new(AIFollowJob)
	failure := errors.New("commit failed")
	for _, tc := range []struct {
		name     string
		discards int
		job      *AIFollowJob
		err      error
		calls    int
	}{
		{"expired items followed by valid job", 3, want, nil, 4},
		{"empty or locked queue", 0, nil, nil, 1},
		{"failure after discard", 1, nil, failure, 2},
		{"bounded backlog", followCandidateLimit + 1, nil, nil, followCandidateLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			job, err := nextDueFollow(context.Background(), func(context.Context) (*AIFollowJob, bool, error) {
				calls++
				if calls <= tc.discards {
					return nil, true, nil
				}
				return tc.job, false, tc.err
			})
			if calls != tc.calls || job != tc.job || !errors.Is(err, tc.err) {
				t.Fatalf("unexpected poll result after %d calls, err=%v", calls, err)
			}
		})
	}
	t.Run("cancelled during backlog", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		calls := 0
		job, err := nextDueFollow(ctx, func(context.Context) (*AIFollowJob, bool, error) {
			calls++
			cancel()
			return nil, true, nil
		})
		if calls != 1 || job != nil || !errors.Is(err, context.Canceled) {
			t.Fatal("continued polling after cancellation")
		}
	})
}
