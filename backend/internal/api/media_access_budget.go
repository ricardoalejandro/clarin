package api

import (
	"context"
	"errors"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Reserve the database for ordinary work. At most one expensive legacy
// inventory query per account and two per process can run. The first eligible
// waiter wins, so a busy tenant can't hold an unused slot or all queue space.
// No connection is held while waiting. Never share results or authorizations.
const (
	catalogParallel          = 2
	catalogPending           = 48
	catalogPendingPerAccount = 8
)

var errMediaCatalogBusy = errors.New("legacy media lookup busy")
var mediaCatalogBudget catalogBudget

type catalogWait struct {
	account uuid.UUID
	ready   chan struct{}
}
type catalogBudget struct {
	mu                    sync.Mutex
	active                map[uuid.UUID]bool
	queue                 []*catalogWait
	total, busy, failures atomic.Uint64
	lastLog               atomic.Int64
}

func (b *catalogBudget) dispatchLocked() {
	for i := 0; i < len(b.queue) && len(b.active) < catalogParallel; {
		w := b.queue[i]
		if b.active[w.account] {
			i++
			continue
		}
		b.active[w.account] = true
		b.removeLocked(i)
		close(w.ready)
	}
}

func (b *catalogBudget) removeLocked(i int) {
	copy(b.queue[i:], b.queue[i+1:])
	b.queue[len(b.queue)-1] = nil
	b.queue = b.queue[:len(b.queue)-1]
}
func (b *catalogBudget) release(account uuid.UUID) {
	b.mu.Lock()
	delete(b.active, account)
	b.dispatchLocked()
	b.mu.Unlock()
}
func (b *catalogBudget) acquire(ctx context.Context, account uuid.UUID) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b.mu.Lock()
	if b.active == nil {
		b.active = make(map[uuid.UUID]bool)
	}
	if len(b.active) < catalogParallel && !b.active[account] {
		b.active[account] = true
		b.mu.Unlock()
		return nil
	}
	count := 0
	for _, w := range b.queue {
		if w.account == account {
			count++
		}
	}
	if count >= catalogPendingPerAccount || len(b.queue) >= catalogPending {
		b.mu.Unlock()
		return errMediaCatalogBusy
	}
	w := &catalogWait{account: account, ready: make(chan struct{})}
	b.queue = append(b.queue, w)
	b.mu.Unlock()
	select {
	case <-w.ready:
		return nil
	case <-ctx.Done():
		b.mu.Lock()
		defer b.mu.Unlock()
		for i, v := range b.queue {
			if v == w {
				b.removeLocked(i)
				return ctx.Err()
			}
		}
		// A concurrent release already handed this slot to us.
		delete(b.active, account)
		b.dispatchLocked()
		return ctx.Err()
	}
}

func mediaLookupOutcome(err error) string {
	var pgErr *pgconn.PgError
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, errMediaCatalogBusy):
		return "busy"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.As(err, &pgErr) && pgErr.Code == "57P03":
		return "db_recovery"
	default:
		return "reference_lookup"
	}
}

func (s *Server) legacyMediaReferences(ctx context.Context, account uuid.UUID, key string) (refs []storageSelfServiceReference, err error) {
	b := &mediaCatalogBudget
	b.total.Add(1)
	started := time.Now()
	admission, cancel := context.WithTimeout(ctx, 2*time.Second)
	err = b.acquire(admission, account)
	cancel()
	admitted := time.Now()
	var poolWait time.Duration
	defer func() {
		elapsed := time.Since(started)
		if errors.Is(err, errMediaCatalogBusy) {
			b.busy.Add(1)
		} else if err != nil {
			b.failures.Add(1)
		}
		// Rate-limit even during an outage. No URL, tenant, key, query or token.
		if err != nil || elapsed >= 500*time.Millisecond {
			now, prev := time.Now().Unix(), b.lastLog.Load()
			if now-prev >= 10 && b.lastLog.CompareAndSwap(prev, now) {
				log.Printf("[MediaCatalog] outcome=%s elapsed_ms=%d queue_ms=%d pool_ms=%d requests=%d busy=%d failures=%d", mediaLookupOutcome(err), elapsed.Milliseconds(), admitted.Sub(started).Milliseconds(), poolWait.Milliseconds(), b.total.Load(), b.busy.Load(), b.failures.Load())
			}
		}
	}()
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			err = errMediaCatalogBusy
		}
		return nil, err
	}
	defer b.release(account)
	lookup, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	conn, err := s.repos.DB().Acquire(lookup)
	poolWait = time.Since(admitted)
	if err != nil {
		return nil, err
	}
	defer conn.Release()
	tx, err := conn.BeginTx(lookup, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(lookup)
	// The catalogue unions dozens of unrelated sources for a single key.
	// Avoid compiling hundreds of JIT functions per GET. SET LOCAL survives
	// neither commit nor rollback and cannot affect the rest of the pool.
	if _, err = tx.Exec(lookup, "SET LOCAL jit = off"); err != nil {
		return nil, err
	}
	refs, err = storageSelfServiceObjectReferences(lookup, tx, account, key, s.storage)
	if err != nil {
		return nil, err
	}
	return refs, tx.Commit(lookup)
}
