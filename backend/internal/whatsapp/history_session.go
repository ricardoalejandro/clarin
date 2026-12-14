package whatsapp

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/naperu/clarin/internal/domain"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/types/events"
)

func (p *DevicePool) runHistoryEvent(ctx context.Context, instance *DeviceInstance, evt *events.HistorySync) {
	if evt == nil || evt.Data == nil {
		return
	}
	// The provider may delete the remote blob when this callback returns.
	// If admission was rejected, replay idempotently from the same in-memory
	// event. A disconnect, logout or replacement must always end the replay.
	w := &instance.work
	w.mu.Lock()
	epoch := w.epoch
	w.mu.Unlock()
	p.withHistoryWork(ctx, instance, epoch, evt.Data.GetSyncType() == waHistorySync.HistorySync_ON_DEMAND, func(work context.Context) { p.handleHistorySync(work, instance, evt) })
}

func (p *DevicePool) withHistoryWork(ctx context.Context, instance *DeviceInstance, epoch uint64, onDemand bool, apply func(context.Context)) {
	w := &instance.work
	for ctx.Err() == nil {
		work, finish, err := p.startSessionWork(ctx, instance)
		if err == nil {
			gen := work.Value(workGenerationKey{}).(*workGeneration)
			w.mu.Lock()
			current := !w.stopped && epoch == w.epoch
			w.mu.Unlock()
			if !current {
				finish()
				return
			}
			func() { defer finish(); apply(work) }()
			err = context.Cause(gen.ctx)
		}
		if !errors.Is(err, ErrDeviceLifecycleBusy) || onDemand {
			return
		}
		w.mu.Lock()
		resumed := w.resumed
		w.mu.Unlock()
		if resumed != nil {
			select {
			case <-ctx.Done():
				return
			case <-resumed:
			}
		}
		w.mu.Lock()
		stopped := w.stopped || w.epoch != epoch
		w.mu.Unlock()
		if stopped {
			return
		}
	}
}

// Keep the unleased session context separate. Using the previous batch's
// context to acquire the next would skip the lifecycle lock and Active check.
type historyBatch struct {
	work      context.Context
	acquire   func(context.Context) (context.Context, func(), error)
	current   context.Context
	release   func()
	until     time.Time
	remaining int
}

const (
	historyBatchItems    = 16
	historyBatchDuration = 100 * time.Millisecond
)

func (p *DevicePool) newHistoryBatch(ctx context.Context, instance *DeviceInstance) *historyBatch {
	return &historyBatch{work: ctx, acquire: func(work context.Context) (context.Context, func(), error) {
		return p.retainSessionBatch(work, instance)
	}}
}

// The time budget is checked at item boundaries. Slow queries also receive
// session cancellation directly, without first waiting for the writer lock.
func (b *historyBatch) next() (context.Context, error) {
	if err := b.work.Err(); err != nil {
		b.close()
		return nil, err
	}
	if b.current == nil || b.remaining == 0 || !time.Now().Before(b.until) {
		b.close()
		ctx, release, err := b.acquire(b.work)
		if err != nil {
			return nil, err
		}
		b.current, b.release = ctx, release
		b.remaining = historyBatchItems
		b.until = time.Now().Add(historyBatchDuration)
	}
	if err := b.current.Err(); err != nil {
		b.close()
		return nil, err
	}
	b.remaining--
	return b.current, nil
}

func (b *historyBatch) close() {
	if b.release != nil {
		b.release()
		b.current, b.release = nil, nil
	}
}

// Whatsmeow may still be reading the same protobuf from its storage
// goroutine. Sort our own slice, keeping equal timestamps in provider order.
func orderedGroupHistory(messages []*waHistorySync.HistorySyncMsg) []*waHistorySync.HistorySyncMsg {
	ordered := slices.Clone(messages)
	slices.SortStableFunc(ordered, func(a, b *waHistorySync.HistorySyncMsg) int {
		x, y := a.GetMessage().GetMessageTimestamp(), b.GetMessage().GetMessageTimestamp()
		return cmp.Compare(x, y)
	})
	return ordered
}

func (p *DevicePool) observeHistoryIdentities(ctx context.Context, instance *DeviceInstance, data *waHistorySync.HistorySync) error {
	batch := make([]domain.WhatsAppPeerObservation, 0, 64)
	flush := func() error {
		if len(batch) == 0 {
			return ctx.Err()
		}
		leased, release, err := p.retainSessionBatch(ctx, instance)
		if err != nil {
			return err
		}
		defer release()
		gen := leased.Value(workGenerationKey{}).(*workGeneration)
		err = p.observePeerIdentitiesForSession(leased, instance, gen.fingerprint, batch)
		batch = batch[:0]
		return err
	}
	err := walkPeerHistory(ctx, data, func(row domain.WhatsAppPeerObservation) error {
		batch = append(batch, row)
		if len(batch) == cap(batch) {
			return flush()
		}
		return nil
	})
	if err != nil {
		return err
	}
	return flush()
}

var errHistoryInterrupted = errors.New("la recuperación del historial se interrumpió")
