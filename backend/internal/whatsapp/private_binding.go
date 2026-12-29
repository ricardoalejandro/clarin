package whatsapp

import (
	"context"
	"log"
	"sync"

	"github.com/naperu/clarin/internal/repository"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

// A private stanza can arrive while the login IQs preceding Connected are
// still in flight. Never wait for Connected on the provider's event loop.
const privateBindingLimit = 64

type privateBindingKey struct{}
type privateBindingMessage struct {
	ctx context.Context
	msg *events.Message
}

type privateBindingQueue struct {
	epoch       uint64
	fingerprint string
	ctx         context.Context
	cancel      context.CancelFunc
	deliver     func(context.Context, *DeviceInstance, *events.Message)
	serial      sync.Mutex
	pending     []privateBindingMessage
}

func (p *DevicePool) queuePrivateBinding(ctx context.Context, d *DeviceInstance, msg *events.Message) bool {
	if msg == nil || d.sessionContainer == nil || msg.Info.IsGroup ||
		!transportAddress(msg.Info.Chat.ToNonAD(), types.HiddenUserServer) ||
		(!msg.Info.IsFromMe && !privatePeerIsSender(msg.Info.MessageSource)) {
		return false
	}
	w := &d.work
	w.mu.Lock()
	epoch, waiting, idle := w.epoch, w.awaitingBinding, w.privateBinding == nil
	stopped := w.stopped
	w.mu.Unlock()
	if stopped || (waiting && epoch != 0 && !d.authenticated()) {
		return true
	}
	if !waiting && idle {
		return false
	}
	return p.enqueuePrivateBinding(d, epoch, privateBindingMessage{ctx, msg}, p.deliverPrivateBinding)
}

func (p *DevicePool) enqueuePrivateBinding(d *DeviceInstance, epoch uint64, next privateBindingMessage, deliver func(context.Context, *DeviceInstance, *events.Message)) bool {
	w := &d.work
	w.mu.Lock()
	if w.stopped || w.epoch != epoch {
		w.mu.Unlock()
		return true
	}
	q := w.privateBinding
	if q == nil {
		if !w.awaitingBinding {
			w.mu.Unlock()
			return false
		}
		_, fp := d.companionIdentity()
		q = &privateBindingQueue{epoch: epoch, fingerprint: fp, deliver: deliver}
		q.ctx, q.cancel = context.WithCancel(context.Background())
		w.privateBinding = q
	}
	w.mu.Unlock()

	// Serialize only this socket's FIFO. No lifecycle lease or session lock
	// is held while waiting for an older delivery to finish.
	q.serial.Lock()
	defer q.serial.Unlock()
	w.mu.Lock()
	stale, waiting := w.stopped || w.epoch != epoch, w.awaitingBinding
	w.mu.Unlock()
	if stale || p.requirePeerIdentitySession(d, q.fingerprint) != nil {
		return true
	}
	if !waiting {
		p.flushPrivateBinding(d, q)
		w.mu.Lock()
		stale = w.stopped || w.epoch != epoch
		w.mu.Unlock()
		return stale || p.requirePeerIdentitySession(d, q.fingerprint) != nil
	}
	if len(q.pending) == privateBindingLimit {
		// Keep the previous admission path for the oldest stanza under
		// pressure. It may use existing facts but must not issue login IQs.
		p.popPrivateBinding(d, q)
	}
	msg := *next.msg
	msg.Message = proto.CloneOf(msg.Message)
	if msg.RawMessage == next.msg.Message {
		msg.RawMessage = msg.Message
	} else {
		msg.RawMessage = proto.CloneOf(msg.RawMessage)
	}
	msg.SourceWebMsg = proto.CloneOf(msg.SourceWebMsg)
	next.msg = &msg
	q.pending = append(q.pending, next)
	return true
}

func (p *DevicePool) drainPrivateBinding(d *DeviceInstance, q *privateBindingQueue) {
	q.serial.Lock()
	defer q.serial.Unlock()
	p.flushPrivateBinding(d, q)
}

func (p *DevicePool) flushPrivateBinding(d *DeviceInstance, q *privateBindingQueue) {
	for len(q.pending) != 0 && q.ctx.Err() == nil {
		p.popPrivateBinding(d, q)
	}
	d.work.mu.Lock()
	if d.work.privateBinding == q {
		d.work.privateBinding = nil
		q.cancel()
	}
	d.work.mu.Unlock()
}

func (p *DevicePool) popPrivateBinding(d *DeviceInstance, q *privateBindingQueue) {
	next := q.pending[0]
	q.pending[0] = privateBindingMessage{}
	q.pending = q.pending[1:]
	defer func() {
		if recover() != nil {
			log.Printf("[PrivateMessage] interrupted during admission device=%s", d.ID)
		}
	}()
	ctx, cancel := context.WithCancel(context.WithValue(next.ctx, privateBindingKey{}, q))
	defer cancel()
	stop := context.AfterFunc(q.ctx, cancel)
	defer stop()
	if q.ctx.Err() == nil && ctx.Err() == nil && p.requirePeerIdentitySession(d, q.fingerprint) == nil {
		q.deliver(repository.WithCompanionSession(ctx, q.fingerprint), d, next.msg)
	}
}

func (p *DevicePool) privateBindingFallback(ctx context.Context, d *DeviceInstance) bool {
	q, _ := ctx.Value(privateBindingKey{}).(*privateBindingQueue)
	if q == nil || ctx.Err() != nil || p.requirePeerIdentitySession(d, q.fingerprint) != nil {
		return false
	}
	d.work.mu.Lock()
	defer d.work.mu.Unlock()
	return d.work.privateBinding == q && d.work.epoch == q.epoch && d.work.awaitingBinding && !d.work.stopped
}

func (p *DevicePool) deliverPrivateBinding(ctx context.Context, d *DeviceInstance, msg *events.Message) {
	q := ctx.Value(privateBindingKey{}).(*privateBindingQueue)
	batch, release, err := p.retainDeviceOperation(ctx, d.AccountID, d.ID)
	if err != nil {
		recordPeerIdentityPersistence(d, err)
		return
	}
	defer release()
	if q.ctx.Err() != nil || batch.Err() != nil || p.requirePeerIdentitySession(d, q.fingerprint) != nil {
		return
	}
	p.handleProviderMessage(batch, d, msg)
}

func (p *DevicePool) handleProviderMessage(ctx context.Context, d *DeviceInstance, evt *events.Message) {
	evt = sessionForMessages(d).project(projectPrivateEvent(evt))
	if evt.Info.Chat.Server != types.BroadcastServer {
		p.observePeerMessage(ctx, d, evt)
	}
	p.handleMessage(ctx, d, evt)
}
