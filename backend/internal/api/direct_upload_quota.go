package api

import (
	"context"
	"errors"
	"sync"

	"github.com/google/uuid"
)

// Parallel direct uploads in one server can share a live MinIO scan, never
// an old usage estimate. Count all reservations made before the scan plus
// those admitted from this scan until their objects are stored. A write
// visible both to the scan and as a reservation may conservatively fail.
type uploadQuota struct {
	mu     sync.Mutex
	active map[uuid.UUID]*accountUploads
}
type accountUploads struct {
	reserved int64
	scan     *usageScan
}
type usageScan struct {
	done     chan struct{}
	requests []*uploadClaim
}
type uploadClaim struct {
	size, limit int64
	err         error
}

func (q *uploadQuota) reserve(id uuid.UUID, size, limit int64, usage func() (int64, error)) (func(), error) {
	if limit <= 0 || size <= 0 {
		return func() {}, nil
	}
	q.mu.Lock()
	if q.active == nil {
		q.active = make(map[uuid.UUID]*accountUploads)
	}
	a := q.active[id]
	if a == nil {
		a = &accountUploads{}
		q.active[id] = a
	}
	first := a.scan == nil
	if first {
		a.scan = &usageScan{done: make(chan struct{})}
	}
	scan := a.scan
	ticket := &uploadClaim{size: size, limit: limit}
	scan.requests = append(scan.requests, ticket)
	pending := a.reserved
	q.mu.Unlock()
	if first {
		used, err := usage()
		q.mu.Lock()
		for _, r := range scan.requests {
			if err != nil {
				r.err = err
				continue
			}
			if used < 0 || used > r.limit || pending > r.limit-used || r.size > r.limit-used-pending {
				r.err = errors.New("storage limit reached")
				continue
			}
			pending += r.size
			a.reserved += r.size
		}
		a.scan = nil
		if a.reserved == 0 {
			delete(q.active, id)
		}
		close(scan.done)
		q.mu.Unlock()
	} else {
		<-scan.done
	}
	if ticket.err != nil {
		return nil, ticket.err
	}
	return sync.OnceFunc(func() {
		q.mu.Lock()
		defer q.mu.Unlock()
		a.reserved -= size
		if a.reserved == 0 && a.scan == nil {
			delete(q.active, id)
		}
	}), nil
}

func (s *Server) reserveDirectUpload(ctx context.Context, accountID uuid.UUID, size int64) (func(), error) {
	account, err := s.services.Account.GetByID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if account == nil {
		return nil, errors.New("account unavailable")
	}
	return s.uploads.reserve(accountID, size, account.StorageLimitBytes, func() (int64, error) {
		used, _, err := s.accountStorageUsage(ctx, accountID)
		return used, err
	})
}
