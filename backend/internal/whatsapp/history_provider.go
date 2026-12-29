package whatsapp

import (
	"context"
	"log"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

// The provider's automatic downloader runs storage in a detached goroutine
// with context.WithoutCancel. Keep its receipts, decoding, storage and media
// cleanup, but own the ordered notification queue and cancellation instead.
type historyNotification struct {
	epoch        uint64
	notification *waE2E.HistorySyncNotification
	target       *onDemandSyncTarget
}

func (w *sessionWork) wakeHistorySender() {
	if w.historySpace != nil {
		close(w.historySpace)
		w.historySpace = nil
	}
}

func (p *DevicePool) queueHistoryNotification(d *DeviceInstance, msg *events.Message) bool {
	if msg == nil || !msg.Info.IsFromMe || d.Client == nil || !d.Client.ManualHistorySyncDownload {
		return false
	}
	notif := msg.Message.GetProtocolMessage().GetHistorySyncNotification()
	if notif == nil {
		return false
	}
	w := &d.work
	w.mu.Lock()
	epoch := w.epoch
	reconnecting := w.awaitingBinding && epoch != 0
	w.mu.Unlock()
	if reconnecting && !d.authenticated() {
		return true // A late callback from the disconnected socket.
	}
	var target *onDemandSyncTarget
	if notif.GetSyncType() == waE2E.HistorySyncType_ON_DEMAND {
		p.mu.RLock()
		if current := p.onDemandSyncTargets[d.ID]; current.accepts(notif) {
			snapshot := *current
			target = &snapshot
		}
		p.mu.RUnlock()
		if target == nil {
			return true
		}
	}
	p.enqueueHistoryNotification(d, historyNotification{epoch, notif, target})
	return true
}

func (p *DevicePool) enqueueHistoryNotification(d *DeviceInstance, next historyNotification) {
	w := &d.work
	w.mu.Lock()
	defer w.mu.Unlock()
	// Match Whatsmeow's bounded buffer. Never wait with a device lease.
	for !w.stopped && next.epoch == w.epoch && len(w.notifications) >= 32 {
		if w.historySpace == nil {
			w.historySpace = make(chan struct{})
		}
		space := w.historySpace
		w.mu.Unlock()
		<-space
		w.mu.Lock()
	}
	if w.stopped || next.epoch != w.epoch {
		return
	}
	w.notifications = append(w.notifications, next)
	p.startHistoryDrainLocked(d)
}

// Whatsmeow can deliver notifications while its post-login IQs are still
// running. Start the consumer only after Connected has bound the owner in
// PostgreSQL. A concurrent logout must never reopen a retired session.
func (p *DevicePool) finishSessionBinding(d *DeviceInstance) bool {
	w := &d.work
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopped {
		return false
	}
	if w.awaitingBinding && w.privateBinding != nil {
		close(w.privateBinding.bound)
		go p.drainPrivateBinding(d, w.privateBinding)
	}
	w.awaitingBinding = false
	p.startHistoryDrainLocked(d)
	return true
}

func (p *DevicePool) startHistoryDrainLocked(d *DeviceInstance) {
	w := &d.work
	if !w.awaitingBinding && !w.downloading && len(w.notifications) != 0 {
		w.downloading = true
		go p.drainHistoryNotifications(d)
	}
}

func (p *DevicePool) drainHistoryNotifications(d *DeviceInstance) {
	w := &d.work
	for {
		w.mu.Lock()
		if w.awaitingBinding || len(w.notifications) == 0 {
			w.downloading = false
			if len(w.notifications) == 0 {
				w.notifications = nil
			}
			w.mu.Unlock()
			return
		}
		next := w.notifications[0]
		w.notifications[0] = historyNotification{}
		w.notifications = w.notifications[1:]
		w.wakeHistorySender()
		w.mu.Unlock()
		p.processNotification(d, next)
	}
}

func (p *DevicePool) processNotification(d *DeviceInstance, next historyNotification) {
	// This is a background consumer, outside Whatsmeow's callback recovery.
	// A malformed archive must not terminate the worker or the backend.
	target := next.target
	defer func() {
		if recover() != nil {
			log.Printf("[HistorySync] notification interrupted device=%s", d.ID)
			if target != nil {
				p.interruptHistoryTarget(target, errHistoryInterrupted.Error())
			}
		}
	}()
	n := next.notification
	onDemand := n.GetSyncType() == waE2E.HistorySyncType_ON_DEMAND
	p.withHistoryWork(context.Background(), d, next.epoch, onDemand, func(work context.Context) {
		if onDemand {
			current := p.historyTarget(work, d)
			if !target.matches(current) || target.Anchor != current.Anchor || !current.accepts(n) {
				return
			}
			work = context.WithValue(work, historyExpectedTargetKey{}, target)
		}
		payload, err := p.downloadHistory(work, d, n)
		if err != nil {
			if target != nil {
				p.interruptHistoryTarget(target, errHistoryInterrupted.Error())
			}
			if work.Err() == nil {
				log.Printf("[HistorySync] download unavailable device=%s", d.ID)
			}
			return
		}
		if onDemand != (payload.Data.GetSyncType() == waHistorySync.HistorySync_ON_DEMAND) {
			p.interruptHistoryTarget(target, errHistoryInterrupted.Error())
			return
		}
		if !p.handleHistorySync(work, d, payload) {
			return
		}
		if work.Err() == nil && n.GetDirectPath() != "" {
			cleanup, cancel := context.WithTimeout(work, 15*time.Second)
			defer cancel()
			if err = d.Client.DeleteMedia(cleanup, whatsmeow.MediaHistory, n.GetDirectPath(), n.GetFileEncSHA256(), n.GetEncHandle()); err != nil && work.Err() == nil {
				log.Printf("[HistorySync] media cleanup unavailable device=%s", d.ID)
			}
		}
	})
}

func (p *DevicePool) downloadHistory(work context.Context, d *DeviceInstance, n *waE2E.HistorySyncNotification) (*events.HistorySync, error) {
	// Fetch the encrypted file without any device lease. Give Whatsmeow the
	// already downloaded payload so its synchronous storage cannot outlive the
	// session or race Store.Delete. PostgreSQL sees the cancellable context.
	local := n
	if n.InitialHistBootstrapInlinePayload == nil {
		ctx, cancel := context.WithTimeout(work, 2*time.Minute)
		data, err := d.Client.Download(ctx, n)
		cancel()
		if err != nil {
			return nil, err
		}
		local = proto.Clone(n).(*waE2E.HistorySyncNotification)
		local.InitialHistBootstrapInlinePayload = data
	}
	batch, release, err := p.retainSessionBatch(work, d)
	if err != nil {
		return nil, err
	}
	defer release()
	data, err := d.Client.DownloadHistorySync(context.WithValue(batch, skipImplicitPairs{}, true), local, true)
	if err != nil {
		return nil, err
	}
	if err = p.validateSessionWork(work, d); err != nil {
		return nil, err
	}
	return &events.HistorySync{Data: data, Notification: n}, nil
}

// The library loops over every push name even after cancellation. A retired
// import must do no more SQL. Live contact updates keep their original errors.
type sessionContacts struct{ store.ContactStore }

func (s sessionContacts) PutPushName(ctx context.Context, jid types.JID, name string) (bool, string, error) {
	if ctx.Err() != nil && ctx.Value(workGenerationKey{}) != nil {
		return false, "", nil
	}
	return s.ContactStore.PutPushName(ctx, jid, name)
}
func guardHistoryContacts(d *store.Device) {
	if d.Contacts != nil {
		if _, ok := d.Contacts.(sessionContacts); !ok {
			d.Contacts = sessionContacts{d.Contacts}
		}
	}
}
