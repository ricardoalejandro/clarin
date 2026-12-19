package api

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestParallelUploadReservations(t *testing.T) {
	var q uploadQuota
	a, b := uuid.New(), uuid.New()
	var calls atomic.Int32
	start, finish := make(chan struct{}), make(chan struct{})
	var open [3]func()
	var errs [3]error
	done := make(chan struct{}, 3)
	reserve := func(i int) {
		open[i], errs[i] = q.reserve(a, 20, 100, func() (int64, error) {
			if calls.Add(1) == 1 {
				close(start)
			}
			<-finish
			return 60, nil
		})
		done <- struct{}{}
	}
	go reserve(0)
	<-start
	go reserve(1)
	go reserve(2)
	// Account B can upload without waiting for A's outstanding scan.
	release, err := q.reserve(b, 100, 100, func() (int64, error) { return 0, nil })
	if err != nil {
		t.Fatal(err)
	}
	release()
	deadline := time.Now().Add(2 * time.Second)
	for {
		q.mu.Lock()
		n := len(q.active[a].scan.requests)
		q.mu.Unlock()
		if n == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("stalled")
		}
		time.Sleep(time.Millisecond)
	}
	close(finish)
	for range 3 {
		<-done
	}
	admitted := 0
	for i := range open {
		if errs[i] == nil {
			admitted++
		}
	}
	if admitted != 2 || calls.Load() != 1 {
		t.Fatal(admitted, calls.Load())
	}
	if _, err = q.reserve(a, 1, 100, func() (int64, error) { return 60, nil }); err == nil {
		t.Fatal("ignored pending bytes")
	}
	for _, closeFn := range open {
		if closeFn != nil {
			closeFn()
			closeFn()
		}
	}
	if _, err = q.reserve(a, 1, 100, func() (int64, error) { return 0, errors.New("offline") }); err == nil {
		t.Fatal("fail open")
	}
	if len(q.active) != 0 {
		t.Fatal("leaked reservations")
	}
}
