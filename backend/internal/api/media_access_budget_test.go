package api

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestLegacyMediaBudgetIsolationAndCancellation(t *testing.T) {
	var b catalogBudget
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	a, c, d := uuid.New(), uuid.New(), uuid.New()
	for _, account := range []uuid.UUID{a, c} {
		if err := b.acquire(ctx, account); err != nil {
			t.Fatal(err)
		}
	}
	queued, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, catalogPendingPerAccount)
	waitFor := func(want int) {
		t.Helper()
		for ctx.Err() == nil {
			b.mu.Lock()
			n := len(b.queue)
			b.mu.Unlock()
			if n == want {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("queue did not reach %d", want)
	}
	for range catalogPendingPerAccount {
		go func() { done <- b.acquire(queued, a) }()
	}
	waitFor(catalogPendingPerAccount)
	if !errors.Is(b.acquire(ctx, a), errMediaCatalogBusy) {
		t.Fatal("no per-account bound")
	}
	next := make(chan error, 1)
	go func() { next <- b.acquire(ctx, d) }()
	waitFor(catalogPendingPerAccount + 1)
	b.release(c)
	if err := <-next; err != nil {
		t.Fatalf("eligible tenant starved: %v", err)
	}
	b.release(d)
	stop()
	for range catalogPendingPerAccount {
		if !errors.Is(<-done, context.Canceled) {
			t.Fatal("cancelled waiter took a slot")
		}
	}
	b.release(a)
	if len(b.active)+len(b.queue) != 0 {
		t.Fatal("leaked account or queue")
	}
}

func TestLegacyMediaBudgetConcurrentHandoff(t *testing.T) {
	var b catalogBudget
	var wg sync.WaitGroup
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var mu sync.Mutex
	inFlight := map[uuid.UUID]bool{}
	for range 12 {
		id := uuid.New()
		for range 7 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for range 40 {
					work, stop := context.WithCancel(ctx)
					go stop()
					err := b.acquire(work, id)
					if err == nil {
						mu.Lock()
						if inFlight[id] || len(inFlight) >= catalogParallel {
							t.Error("admission exceeded")
						}
						inFlight[id] = true
						mu.Unlock()
						mu.Lock()
						delete(inFlight, id)
						mu.Unlock()
						b.release(id)
					} else if !errors.Is(err, context.Canceled) && !errors.Is(err, errMediaCatalogBusy) {
						t.Error(err)
					}
				}
			}()
		}
	}
	wg.Wait()
	if len(b.active)+len(b.queue) != 0 {
		t.Fatal("slot leaked on simultaneous cancel and release")
	}
}
func TestMediaCatalogOutcomes(t *testing.T) {
	for err, want := range map[error]string{nil: "ok", errMediaCatalogBusy: "busy", context.DeadlineExceeded: "timeout", context.Canceled: "cancelled", &pgconn.PgError{Code: "57P03"}: "db_recovery", errors.New("other"): "reference_lookup"} {
		if got := mediaLookupOutcome(err); got != want {
			t.Errorf("got %s want %s", got, want)
		}
	}
}
