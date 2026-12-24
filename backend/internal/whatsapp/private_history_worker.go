package whatsapp

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/google/uuid"
)

// A single, cancellable consumer per companion. The database owns the work,
// including any failed projections. An idle worker performs no queries.
type privateHistoryWorker struct {
	once sync.Once
	wake chan struct{}
}

func (p *DevicePool) recoverPrivateHistories(ctx context.Context, instance *DeviceInstance, seen []uuid.UUID) bool {
	if len(seen) == 0 || p.repos == nil {
		return true
	}
	op, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	leased, release, err := p.retainSessionBatch(op, instance)
	if err != nil {
		return false
	}
	defer release()
	if instance.Client.Store.ID == nil || instance.Client.Store.LID.IsEmpty() {
		return true
	}
	candidates, queued, err := p.repos.Chat.QueuePrivateHistory(leased, instance.AccountID, instance.ID, seen)
	if err != nil {
		log.Printf("[ChatContinuity] private handoff failed seen=%d", len(seen))
		return false
	}
	if candidates > 0 {
		log.Printf("[ChatContinuity] private handoff seen=%d candidates=%d queued=%d repeated=%d", len(seen), candidates, queued, candidates-queued)
		p.wakePrivateHistory(ctx, instance)
	}
	return true
}

func (p *DevicePool) wakePrivateHistory(ctx context.Context, instance *DeviceInstance) {
	if p.repos == nil || p.repos.Chat == nil || p.validateSessionWork(ctx, instance) != nil {
		return
	}
	gen := ctx.Value(workGenerationKey{}).(*workGeneration)
	worker := &gen.privateHistory
	worker.once.Do(func() {
		worker.wake = make(chan struct{}, 1)
		work, finish, err := p.startSessionWork(context.WithoutCancel(ctx), instance)
		go func() {
			if err == nil {
				defer finish()
				p.privateHistoryLoop(work, instance, worker.wake)
			}
			if errors.Is(context.Cause(gen.ctx), ErrDeviceLifecycleBusy) {
				p.resumePrivateHistory(gen)
			}
		}()
	})
	select {
	case worker.wake <- struct{}{}:
	default:
	}
}

// A rejected lifecycle operation cancels the in-memory generation, but
// does not reconnect the socket. Resume from durable work only if the same
// instance and companion survived. Never inherit the old worker's lease.
func (p *DevicePool) resumePrivateHistory(previous *workGeneration) {
	d := previous.instance
	d.work.mu.Lock()
	resumed := d.work.resumed
	d.work.mu.Unlock()
	if resumed != nil {
		<-resumed
	}
	work, finish, err := p.startSessionWork(context.Background(), d)
	if err != nil {
		return
	}
	defer finish()
	if work.Value(workGenerationKey{}).(*workGeneration).fingerprint == previous.fingerprint {
		p.wakePrivateHistory(work, d)
	}
}

func (p *DevicePool) privateHistoryLoop(ctx context.Context, d *DeviceInstance, wake <-chan struct{}) {
	var timer <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-timer:
		}
		timer = nil
		if p.validateSessionWork(ctx, d) != nil {
			return
		}
		delay, err := p.drainPrivateHistory(ctx, d)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Print("[ChatContinuity] private worker paused")
			delay = 15 * time.Second
		}
		if delay > 0 {
			timer = time.After(delay)
		}
	}
}

// Bound each individual decision rather than the whole provider page.
// Never re-download messages or repeat the link when publication fails.
func (p *DevicePool) drainPrivateHistory(ctx context.Context, d *DeviceInstance) (time.Duration, error) {
	_, release, err := p.retainSessionBatch(ctx, d)
	if err != nil {
		return 0, err
	}
	if d.Client.Store.ID == nil || d.Client.Store.LID.IsEmpty() {
		release()
		return 0, nil
	}
	pn, lid := d.Client.Store.ID.ToNonAD().String(), d.Client.Store.LID.ToNonAD().String()
	release()

	repo := p.repos.Chat
	counts := map[string]int{}
	defer func() {
		if len(counts) > 0 {
			log.Printf("[ChatContinuity] private worker outcomes=%v", counts)
		}
	}()
	for {
		if err = p.validateSessionWork(ctx, d); err != nil {
			return 0, err
		}
		// Refresh in batches. Also drain projections during large initial
		// transfers, so a long tail cannot starve an already linked chat.
		for n := 0; n < 32; n++ {
			op, cancel := context.WithTimeout(ctx, 5*time.Second)
			token, _, claimErr := repo.ClaimPrivateHistory(op, d.AccountID, d.ID, false)
			cancel()
			if claimErr != nil {
				return 0, claimErr
			}
			if token == uuid.Nil {
				break
			}
			op, cancel = context.WithTimeout(ctx, 15*time.Second)
			result, reviewErr := repo.RunPrivateHistory(op, d.AccountID, d.ID, token, pn, lid)
			cancel()
			if reviewErr != nil {
				counts["review_error"]++
				op, cancel = context.WithTimeout(ctx, 5*time.Second)
				err = repo.FinishPrivateHistory(op, d.AccountID, d.ID, token, reviewErr)
				cancel()
				if err != nil {
					return 0, err
				}
			} else {
				counts[result]++
			}
		}
		op, cancel := context.WithTimeout(ctx, 5*time.Second)
		token, ids, err := repo.ClaimPrivateHistory(op, d.AccountID, d.ID, true)
		cancel()
		if err != nil {
			return 0, err
		}
		if token != uuid.Nil {
			op, cancel = context.WithTimeout(ctx, 10*time.Second)
			notifyErr := p.notifyChatContinuity(op, d, ids, true)
			cancel()
			if notifyErr != nil {
				counts["projection_error"] += len(ids)
			} else {
				counts["notified"] += len(ids)
			}
			op, cancel = context.WithTimeout(ctx, 5*time.Second)
			err = repo.FinishPrivateHistory(op, d.AccountID, d.ID, token, notifyErr)
			cancel()
			if err != nil {
				return 0, err
			}
			continue
		}
		op, cancel = context.WithTimeout(ctx, 5*time.Second)
		delay, err := repo.PrivateHistoryDelay(op, d.AccountID, d.ID)
		cancel()
		return delay, err
	}
}
