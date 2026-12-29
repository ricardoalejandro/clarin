package whatsapp

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"golang.org/x/sync/semaphore"
)

const DeviceAdmissionTimeout = 5 * time.Second

var ErrDeviceLifecycleBusy = errors.New("device lifecycle busy")

// A writer takes all permits. Weighted queues new readers behind a waiting
// writer, and removes a cancelled waiter synchronously, unlike a goroutine
// left behind in RWMutex.Lock. No global lock is held while a device is busy.
const devicePermits = 1 << 32

type deviceGate struct{ permits *semaphore.Weighted }

func (p *DevicePool) deviceLifecycleLock(id uuid.UUID) *deviceGate {
	if v, ok := p.lifecycleLocks.Load(id); ok {
		return v.(*deviceGate)
	}
	v, _ := p.lifecycleLocks.LoadOrStore(id, &deviceGate{semaphore.NewWeighted(devicePermits)})
	return v.(*deviceGate)
}
func (g *deviceGate) Lock() { _ = g.lockContext(context.Background()) }
func (g *deviceGate) lockContext(ctx context.Context) error {
	return g.permits.Acquire(ctx, devicePermits)
}
func (g *deviceGate) Unlock()  { g.permits.Release(devicePermits) }
func (g *deviceGate) RLock()   { _ = g.permits.Acquire(context.Background(), 1) }
func (g *deviceGate) RUnlock() { g.permits.Release(1) }

// A generation belongs to one instance, including when the same companion
// reconnects. Never identify a session by phone or by the database ID alone.
type workGeneration struct {
	instance       *DeviceInstance
	fingerprint    string
	ctx            context.Context
	cancel         context.CancelCauseFunc
	avatars        automaticAvatarQueue
	privateHistory privateHistoryWorker
	privateLinks   privateLinkLookups
}
type workGenerationKey struct{}
type sessionWork struct {
	notifications   []historyNotification
	historySpace    chan struct{}
	downloading     bool
	privateBinding  *privateBindingQueue
	mu              sync.Mutex
	current         *workGeneration
	stopped         bool
	awaitingBinding bool
	epoch           uint64
	changes         int
	resumed         chan struct{}
}

func (w *sessionWork) interruptLocked(cause error) {
	if w.current != nil {
		w.current.cancel(cause)
		w.current = nil
	}
}

func (p *DevicePool) cancelSessionWork(instance *DeviceInstance) {
	if instance == nil {
		return
	}
	instance.work.endSocket(false)
	instance.contactStatuses.clear()
}

// A transport cut permits a new authenticated socket on this instance. A
// logout, retirement or shutdown is final, even if Disconnected arrives late.
func (w *sessionWork) endSocket(reconnect bool) {
	w.mu.Lock()
	w.stopped = w.stopped || !reconnect
	w.awaitingBinding = !w.stopped
	w.epoch++
	w.notifications = nil
	if w.privateBinding != nil {
		w.privateBinding.cancel()
		w.privateBinding = nil
	}
	w.wakeHistorySender()
	w.interruptLocked(ErrDeviceDisconnected)
	w.mu.Unlock()
}

func (p *DevicePool) startSessionWork(ctx context.Context, d *DeviceInstance) (context.Context, func(), error) {
	if err := ctx.Err(); err != nil {
		return ctx, nil, err
	}
	if d == nil || p.GetDevice(d.ID) != d || d.Client == nil || d.Client.Store == nil {
		return ctx, nil, ErrDeviceDisconnected
	}
	d.mu.RLock()
	inactive := d.retired || d.Status == domain.DeviceStatusLoggedOut
	d.mu.RUnlock()
	if inactive {
		return ctx, nil, ErrDeviceDisconnected
	}
	w := &d.work
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopped || w.awaitingBinding {
		return ctx, nil, ErrDeviceDisconnected
	}
	if w.changes != 0 {
		return ctx, nil, ErrDeviceLifecycleBusy
	}
	_, fingerprint := d.companionIdentity()
	if fingerprint == "" {
		return ctx, nil, repository.ErrDeviceSessionConflict
	}
	if q, ok := ctx.Value(privateBindingKey{}).(*privateBindingQueue); ok &&
		(q != w.privateBinding || q.epoch != w.epoch || q.fingerprint != fingerprint) {
		return ctx, nil, ErrDeviceDisconnected
	}
	if parent, ok := ctx.Value(workGenerationKey{}).(*workGeneration); ok && parent != w.current {
		return ctx, nil, ErrDeviceDisconnected
	}
	if w.current == nil {
		root, cancel := context.WithCancelCause(context.Background())
		w.current = &workGeneration{instance: d, fingerprint: fingerprint, ctx: root, cancel: cancel}
	}
	gen := w.current
	if gen.fingerprint != fingerprint {
		return ctx, nil, repository.ErrDeviceSessionConflict
	}
	// Do not inherit the caller's claim to a lease it will have released when
	// this job runs. Each batch takes a fresh lease and checks Active again.
	ctx = context.WithValue(ctx, deviceLifecycleContextKey{}, uuid.Nil)
	ctx = repository.WithCompanionSession(ctx, fingerprint)
	ctx, cancel := context.WithCancelCause(context.WithValue(ctx, workGenerationKey{}, gen))
	stop := context.AfterFunc(gen.ctx, func() { cancel(context.Cause(gen.ctx)) })
	return ctx, func() { stop(); cancel(context.Canceled) }, nil
}

func (p *DevicePool) validateSessionWork(ctx context.Context, d *DeviceInstance) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	gen, _ := ctx.Value(workGenerationKey{}).(*workGeneration)
	if d == nil || gen == nil || gen.instance != d || gen.ctx.Err() != nil || p.GetDevice(d.ID) != d || d.isRetired() {
		return ErrDeviceDisconnected
	}
	if _, fp := d.companionIdentity(); fp != gen.fingerprint {
		return repository.ErrDeviceSessionConflict
	}
	return nil
}

func (p *DevicePool) retainSessionBatch(ctx context.Context, d *DeviceInstance) (context.Context, func(), error) {
	if err := p.validateSessionWork(ctx, d); err != nil {
		return ctx, nil, err
	}
	batch, release, err := p.retainDeviceOperation(ctx, d.AccountID, d.ID)
	if err != nil {
		return ctx, nil, err
	}
	if err = p.validateSessionWork(batch, d); err != nil {
		release()
		return ctx, nil, err
	}
	return batch, release, nil
}

// Interrupt slow I/O before waiting for exclusivity. Concurrent requests share
// a pause. A rejected change lets interrupted history restart on the same
// instance only; a committed retirement closes that generation permanently.
func (p *DevicePool) beginDeviceChange(ctx context.Context, accountID, id uuid.UUID) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	d := p.GetDevice(id)
	resume := func() {}
	if d != nil {
		if accountID != uuid.Nil && d.AccountID != accountID {
			return nil, repository.ErrDeviceNotFound
		}
		w := &d.work
		w.mu.Lock()
		if w.changes == 0 {
			w.resumed = make(chan struct{})
		}
		w.changes++
		w.interruptLocked(ErrDeviceLifecycleBusy)
		w.mu.Unlock()
		resume = func() {
			w.mu.Lock()
			w.changes--
			if w.changes == 0 {
				close(w.resumed)
				w.resumed = nil
			}
			w.mu.Unlock()
		}
	}
	lock := p.deviceLifecycleLock(id)
	if err := lock.lockContext(ctx); err != nil {
		resume()
		return nil, ErrDeviceLifecycleBusy
	}
	if current := p.GetDevice(id); current != nil && current != d {
		lock.Unlock()
		resume()
		return nil, repository.ErrDeviceSessionConflict
	}
	return func() { lock.Unlock(); resume() }, nil
}
