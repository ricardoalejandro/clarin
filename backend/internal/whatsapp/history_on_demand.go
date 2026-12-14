package whatsapp

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/ws"
	"go.mau.fi/whatsmeow/types"
)

// Only a manual request can create a reservation. A delayed continuation
// cannot recreate one that a disconnect, deletion or newer request removed.
// Callers use snapshots; the mutable entry is only accessed under p.mu.
func (p *DevicePool) reserveHistoryTarget(ctx context.Context, instance *DeviceInstance, chatID uuid.UUID, chatJID string) (*onDemandSyncTarget, error) {
	_, release, err := p.retainSessionBatch(ctx, instance)
	if err != nil {
		return nil, err
	}
	defer release()
	instance.mu.RLock()
	receive := instance.ReceiveMessages
	instance.mu.RUnlock()
	if !receive {
		return nil, ErrHistorySyncReceiveDisabled
	}
	gen := ctx.Value(workGenerationKey{}).(*workGeneration)
	p.mu.Lock()
	defer p.mu.Unlock()
	if current := p.onDemandSyncTargets[instance.ID]; current != nil {
		if current.generation == gen && time.Since(current.StartedAt) < 5*time.Minute {
			return nil, ErrHistorySyncInProgress
		}
		current.stop()
	}
	current := &onDemandSyncTarget{AccountID: instance.AccountID, DeviceID: instance.ID, ChatID: chatID, ChatJID: chatJID,
		RequestID: uuid.New(), StartedAt: time.Now(), generation: gen}
	// The phone might never answer. Release the reservation and the old
	// instance even when cancellation occurs between two provider events.
	key := *current
	current.stopWatching = context.AfterFunc(gen.ctx, func() {
		p.interruptHistoryTarget(&key, errHistoryInterrupted.Error())
	})
	p.onDemandSyncTargets[instance.ID] = current
	snapshot := *current
	return &snapshot, nil
}

type historyExpectedTargetKey struct{}

func (p *DevicePool) historyTarget(ctx context.Context, instance *DeviceInstance) *onDemandSyncTarget {
	gen, _ := ctx.Value(workGenerationKey{}).(*workGeneration)
	p.mu.RLock()
	defer p.mu.RUnlock()
	current := p.onDemandSyncTargets[instance.ID]
	if expected, ok := ctx.Value(historyExpectedTargetKey{}).(*onDemandSyncTarget); ok && (!expected.matches(current) || expected.Anchor != current.Anchor) {
		return nil
	}
	if current == nil || gen == nil || current.generation != gen || current.AccountID != instance.AccountID || current.Anchor == nil {
		return nil
	}
	snapshot := *current
	return &snapshot
}

func (t *onDemandSyncTarget) stop() {
	if t.stopWatching != nil {
		t.stopWatching()
	}
}

func (t *onDemandSyncTarget) matches(other *onDemandSyncTarget) bool {
	return t != nil && other != nil && t.generation == other.generation && t.RequestID == other.RequestID &&
		t.AccountID == other.AccountID && t.DeviceID == other.DeviceID && t.ChatID == other.ChatID
}

func (p *DevicePool) removeHistoryTarget(target *onDemandSyncTarget) bool {
	if target == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	current := p.onDemandSyncTargets[target.DeviceID]
	if !target.matches(current) {
		return false
	}
	target.Saved = current.Saved
	current.stop()
	delete(p.onDemandSyncTargets, target.DeviceID)
	return true
}

func (p *DevicePool) interruptHistoryTarget(target *onDemandSyncTarget, message string) {
	if !p.removeHistoryTarget(target) || p.hub == nil {
		return
	}
	p.hub.BroadcastToAccountWithPermission(target.AccountID, domain.PermChats, ws.EventHistorySyncComplete, map[string]interface{}{
		"device_id": target.DeviceID.String(), "chat_id": target.ChatID.String(), "request_id": target.RequestID.String(),
		"messages_saved": target.Saved, "finished": true, "error": message,
	})
}

func (p *DevicePool) sendHistoryPage(ctx context.Context, target *onDemandSyncTarget) error {
	instance := target.generation.instance
	if !instance.Client.IsConnected() {
		return ErrDeviceDisconnected
	}
	instance.mu.RLock()
	receive := instance.ReceiveMessages
	instance.mu.RUnlock()
	if !receive {
		return ErrHistorySyncReceiveDisabled
	}
	// A manual request may have spent time resolving a database anchor. The
	// provider call uses a cancellable session context and holds no read lease.
	_, release, err := p.retainSessionBatch(ctx, instance)
	if err != nil {
		return err
	}
	p.mu.Lock()
	current := p.onDemandSyncTargets[target.DeviceID]
	ok := target.matches(current) && (current.Anchor == nil || current.Anchor == target.Anchor)
	if ok {
		current.Anchor = target.Anchor
	}
	p.mu.Unlock()
	release()
	if !ok || target.generation.ctx.Err() != nil {
		return errHistoryInterrupted
	}
	request, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	msg := instance.Client.BuildHistorySyncRequest(target.Anchor, 50)
	if _, err := instance.Client.SendPeerMessage(request, msg); err != nil {
		return errHistoryInterrupted
	}
	return nil
}

func (p *DevicePool) completeHistoryPage(ctx context.Context, target *onDemandSyncTarget, candidate *types.MessageInfo, saved, duplicates, hydrated, repaired int) {
	progress := historyAnchorAdvances(target.Anchor, candidate)
	p.mu.Lock()
	current := p.onDemandSyncTargets[target.DeviceID]
	if !target.matches(current) || current.Anchor != target.Anchor {
		p.mu.Unlock()
		return
	}
	current.Saved += saved
	current.StartedAt = time.Now()
	if progress {
		current.Anchor = candidate
	} else {
		current.stop()
		delete(p.onDemandSyncTargets, target.DeviceID)
	}
	snapshot := *current
	p.mu.Unlock()
	if p.hub != nil {
		p.hub.BroadcastToAccountWithPermission(snapshot.AccountID, domain.PermChats, ws.EventHistorySyncComplete, map[string]interface{}{
			"account_id": snapshot.AccountID.String(), "device_id": snapshot.DeviceID.String(),
			"chat_id": snapshot.ChatID.String(), "request_id": snapshot.RequestID.String(), "messages_saved": snapshot.Saved,
			"batch_saved": saved, "duplicates": duplicates, "quotes_hydrated": hydrated, "messages_repaired": repaired, "finished": !progress,
		})
	}
	if !progress {
		return
	}
	// Outlive just this callback, never the generation it belongs to.
	chain, finish, err := p.startSessionWork(context.WithoutCancel(ctx), snapshot.generation.instance)
	if err != nil {
		p.interruptHistoryTarget(&snapshot, errHistoryInterrupted.Error())
		return
	}
	go func() {
		defer finish()
		timer := time.NewTimer(3 * time.Second)
		defer timer.Stop()
		select {
		case <-chain.Done():
		case <-timer.C:
			if p.sendHistoryPage(chain, &snapshot) == nil {
				return
			}
		}
		p.interruptHistoryTarget(&snapshot, errHistoryInterrupted.Error())
	}()
}
