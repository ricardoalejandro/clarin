package whatsapp

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/ws"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/types"
)

// Allow for the primary phone's response and the bounded two-minute download.
// The deadline belongs to one page, never to a replacement request.
const HistoryPageTimeout = 3 * time.Minute

// Only a manual request can create a reservation. A delayed continuation
// cannot recreate one that a disconnect, deletion or newer request removed.
// Callers use snapshots; the mutable entry is only accessed under p.mu.
func (p *DevicePool) reserveHistoryTarget(ctx context.Context, instance *DeviceInstance, chatID, requestID uuid.UUID, chatJID string) (*onDemandSyncTarget, error) {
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
		if current.generation == gen {
			return nil, ErrHistorySyncInProgress
		}
		current.stop()
	}
	current := &onDemandSyncTarget{AccountID: instance.AccountID, DeviceID: instance.ID, ChatID: chatID, ChatJID: chatJID,
		RequestID: requestID, generation: gen}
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
	if t.timer != nil {
		t.timer.Stop()
	}
	if t.stopWatching != nil {
		t.stopWatching()
	}
}

func (t *onDemandSyncTarget) matches(other *onDemandSyncTarget) bool {
	return t != nil && other != nil && t.generation == other.generation && t.RequestID == other.RequestID &&
		t.AccountID == other.AccountID && t.DeviceID == other.DeviceID && t.ChatID == other.ChatID
}

func (t *onDemandSyncTarget) accepts(n *waE2E.HistorySyncNotification) bool {
	return t != nil && t.waiting && t.Anchor != nil && n.GetFullHistorySyncOnDemandRequestMetadata() == nil &&
		(n.GetOriginalMessageID() == "" || n.GetOriginalMessageID() == t.providerID)
}

// Some phones omit the request reference. In that case a notification may
// belong to an older request on this same device. Resolve PN/LID aliases
// through the verified account and session, never by phone digits alone.
func (p *DevicePool) requestedHistoryChat(ctx context.Context, target *onDemandSyncTarget, conversations []*waHistorySync.Conversation) (*domain.Chat, []*waHistorySync.Conversation, error) {
	var matched *domain.Chat
	var selected []*waHistorySync.Conversation
	for _, conv := range conversations {
		jid, err := types.ParseJID(conv.GetID())
		if err != nil || jid.IsEmpty() {
			return nil, nil, errHistoryInterrupted
		}
		chat, err := p.repos.Chat.FindByDeviceJID(ctx, target.AccountID, target.DeviceID, jid.ToNonAD().String())
		if err != nil {
			return nil, nil, err
		}
		if chat == nil || chat.ID != target.ChatID || chat.AccountID != target.AccountID {
			continue
		}
		if chat.DeviceID == nil || *chat.DeviceID != target.DeviceID || chat.BindingState == "conflict" || chat.BindingState == "pending" {
			return nil, nil, repository.ErrChatBindingChanged
		}
		matched = chat
		selected = append(selected, conv)
	}
	return matched, selected, nil
}

// A phone can explicitly report that older messages exist but may not
// be transferred. Never infer completeness from page size or from silence.
func historyPageBoundary(conversations []*waHistorySync.Conversation) (done, noAccess bool) {
	done = len(conversations) > 0
	for _, c := range conversations {
		switch c.GetEndOfHistoryTransferType() {
		case waHistorySync.Conversation_COMPLETE_ON_DEMAND_SYNC_WITH_MORE_MSG_ON_PRIMARY_BUT_NO_ACCESS:
			return true, true
		case waHistorySync.Conversation_COMPLETE_AND_NO_MORE_MESSAGE_REMAIN_ON_PRIMARY:
			continue
		default:
			done = false
		}
	}
	return done, false
}

// A delayed callback must not close a newer page. A page already writing
// to PostgreSQL owns its terminal accounting, including partial commits.
func (p *DevicePool) waitForHistoryPage(current *onDemandSyncTarget, providerID types.MessageID) {
	current.providerID = providerID
	current.waiting = true
	current.deadline = time.Now().Add(HistoryPageTimeout)
	key := *current
	current.timer = time.AfterFunc(HistoryPageTimeout, func() {
		p.interruptHistoryTarget(&key, "WhatsApp no respondió a tiempo. Comprueba la conexión del teléfono e inténtalo de nuevo.")
	})
}

func (p *DevicePool) claimHistoryPage(target *onDemandSyncTarget) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	current := p.onDemandSyncTargets[target.DeviceID]
	if !target.matches(current) || target.Anchor != current.Anchor || !current.waiting {
		return false
	}
	current.waiting = false
	current.processing = true
	if current.timer != nil {
		current.timer.Stop()
	}
	return true
}

func (p *DevicePool) removeHistoryTarget(target *onDemandSyncTarget) bool {
	if target == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	current := p.onDemandSyncTargets[target.DeviceID]
	if !target.matches(current) || current.processing || (target.Anchor != nil && target.Anchor != current.Anchor && current.Anchor != nil) {
		return false
	}
	*target = *current
	current.stop()
	delete(p.onDemandSyncTargets, target.DeviceID)
	return true
}

func (p *DevicePool) interruptHistoryTarget(target *onDemandSyncTarget, message string) {
	if !p.removeHistoryTarget(target) || p.hub == nil {
		return
	}
	p.hub.BroadcastToAccountWithPermission(target.AccountID, domain.PermChats, ws.EventHistorySyncComplete, target.event(true, message))
}

func (t *onDemandSyncTarget) event(finished bool, failure string) map[string]interface{} {
	data := map[string]interface{}{
		"account_id": t.AccountID.String(), "device_id": t.DeviceID.String(),
		"chat_id": t.ChatID.String(), "request_id": t.RequestID.String(), "finished": finished,
		"messages_saved": t.Saved, "quotes_hydrated": t.Hydrated, "messages_repaired": t.Repaired,
		"timeout_seconds": int(HistoryPageTimeout.Seconds()),
	}
	if failure != "" {
		data["error"] = failure
	}
	return data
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
	request, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	batch, release, err := p.retainSessionBatch(request, instance)
	if err != nil {
		return err
	}
	chat, err := p.repos.Chat.FindByDeviceJID(batch, target.AccountID, target.DeviceID, target.ChatJID)
	if err != nil || chat == nil || chat.ID != target.ChatID || chat.DeviceID == nil || *chat.DeviceID != target.DeviceID ||
		chat.BindingState == "pending" || chat.BindingState == "conflict" {
		release()
		return repository.ErrChatBindingChanged
	}
	own, _ := instance.companionIdentity()
	primary, err := types.ParseJID(own)
	if err != nil || primary.IsEmpty() {
		release()
		return ErrDeviceDisconnected
	}
	providerID := instance.Client.GenerateMessageID()
	p.mu.Lock()
	current := p.onDemandSyncTargets[target.DeviceID]
	ok := target.matches(current) && !current.waiting && !current.processing && (current.Anchor == nil || current.Anchor == target.Anchor)
	if ok {
		current.Anchor = target.Anchor
		p.waitForHistoryPage(current, providerID)
	}
	p.mu.Unlock()
	release()
	if !ok || target.generation.ctx.Err() != nil {
		return errHistoryInterrupted
	}
	msg := instance.Client.BuildHistorySyncRequest(target.Anchor, 50)
	// Use the same envelope as SendPeerMessage with an explicit ID so even a
	// notification arriving before the server ACK can be correlated.
	if _, err := instance.Client.SendMessage(request, primary.ToNonAD(), msg, whatsmeow.SendRequestExtra{Peer: true, ID: providerID}); err != nil {
		return errHistoryInterrupted
	}
	return nil
}

func (p *DevicePool) finishHistoryPage(ctx context.Context, target *onDemandSyncTarget, candidate *types.MessageInfo, saved, duplicates, hydrated, repaired int, complete bool) {
	p.mu.Lock()
	current := p.onDemandSyncTargets[target.DeviceID]
	if !target.matches(current) || current.Anchor != target.Anchor {
		p.mu.Unlock()
		return
	}
	current.Saved += saved
	current.Hydrated += hydrated
	current.Repaired += repaired
	current.processing = false
	progress := complete && !target.phoneDone && current.advance(candidate)
	failure := ""
	if !complete {
		failure = errHistoryInterrupted.Error()
	} else if target.noAccess {
		failure = "El teléfono conserva más mensajes, pero WhatsApp no permite transferirlos."
	}
	if progress {
		current.Anchor = candidate
	} else {
		current.stop()
		delete(p.onDemandSyncTargets, target.DeviceID)
	}
	snapshot := *current
	p.mu.Unlock()
	if complete && !progress && !target.noAccess && !domain.IsGroupJID(snapshot.ChatJID) {
		p.recoverPrivateHistories(ctx, snapshot.generation.instance, []uuid.UUID{snapshot.ChatID})
	}
	if p.hub != nil {
		data := snapshot.event(!progress, failure)
		data["batch_saved"], data["duplicates"] = saved, duplicates
		p.hub.BroadcastToAccountWithPermission(snapshot.AccountID, domain.PermChats, ws.EventHistorySyncComplete, data)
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
