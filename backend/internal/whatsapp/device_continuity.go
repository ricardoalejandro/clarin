package whatsapp

import (
	"context"
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

// The database checks the active owner and exact companion inside each
// group transaction. The device gate protects only the initial snapshot.
func (p *DevicePool) reconcileDeviceChatContinuity(ctx context.Context, instance *DeviceInstance) error {
	_, release, err := p.retainSessionBatch(ctx, instance)
	if err != nil {
		return err
	}
	if instance.Client.Store.ID == nil {
		release()
		return repository.ErrWhatsAppIdentitySessionChanged
	}
	pn, lid := instance.Client.Store.ID.ToNonAD().String(), instance.Client.Store.LID.ToNonAD().String()
	release()
	accountID := instance.AccountID
	ids, err := p.repos.Chat.ReconcileWhatsAppGroups(ctx, accountID, instance.ID, pn, lid)
	if err != nil {
		return err
	}
	return p.notifyChatContinuity(ctx, instance, ids)
}

// Reconciliation is optional and local. Its failure cannot roll back a
// committed provider page, restart a transfer or trigger message delivery.
func (p *DevicePool) recoverPrivateHistories(ctx context.Context, instance *DeviceInstance, seen []uuid.UUID) {
	if len(seen) == 0 || p.repos == nil {
		return
	}
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	_, release, err := p.retainSessionBatch(ctx, instance)
	if err != nil {
		return
	}
	if instance.Client.Store.ID == nil || instance.Client.Store.LID.IsEmpty() {
		release()
		return
	}
	pn, lid := instance.Client.Store.ID.ToNonAD().String(), instance.Client.Store.LID.ToNonAD().String()
	release()
	ids, err := p.repos.Chat.PrivateHistoryCandidates(ctx, instance.AccountID, instance.ID, seen)
	changed := make([]uuid.UUID, 0, len(ids))
	counts := make(map[string]int)
	for _, id := range ids {
		if p.validateSessionWork(ctx, instance) != nil {
			break
		}
		var result string
		result, err = p.repos.Chat.RecoverPrivateHistory(ctx, instance.AccountID, instance.ID, id, pn, lid)
		if err != nil {
			break
		}
		counts[result]++
		if result == "recovered" {
			changed = append(changed, id)
		}
	}
	if len(ids) > 0 {
		log.Printf("[ChatContinuity] private account=%s device=%s candidates=%d recovered=%d insufficient=%d conflicts=%d ambiguous=%d empty=%d unmatched=%d",
			instance.AccountID, instance.ID, len(ids), len(changed), counts["insufficient"], counts["conflict"], counts["ambiguous"], counts["empty"], counts["no_candidate"])
	}
	if err != nil {
		log.Printf("[ChatContinuity] private history check unavailable account=%s device=%s", instance.AccountID, instance.ID)
	}
	if len(changed) > 0 {
		if err := p.notifyChatContinuity(parent, instance, changed); err != nil {
			log.Printf("[ChatContinuity] private projection refresh unavailable account=%s device=%s", instance.AccountID, instance.ID)
		}
	}
}

func (p *DevicePool) notifyChatContinuity(ctx context.Context, instance *DeviceInstance, ids []uuid.UUID) error {
	accountID := instance.AccountID
	if len(ids) > 0 {
		chats := make([]*domain.Chat, 0, len(ids))
		for _, id := range ids {
			chats = append(chats, &domain.Chat{ID: id, AccountID: accountID})
		}
		if err := p.repos.Chat.HydrateContinuity(ctx, accountID, chats); err != nil {
			return err
		}
		if p.cache != nil {
			_ = p.cache.DelPattern(ctx, "messages:"+accountID.String()+":*")
			_ = p.cache.DelPattern(ctx, "chats:"+accountID.String()+":*")
		}
		if p.hub != nil {
			for _, chat := range chats {
				if err := p.validateSessionWork(ctx, instance); err != nil {
					return err
				}
				p.hub.BroadcastToAccountWithPermission(accountID, domain.PermChats, "chat_continuity_reconciled", map[string]interface{}{"device_id": chat.DeviceID, "canonical_chat_id": chat.CanonicalChatID, "alias_chat_ids": chat.AliasChatIDs, "binding_revision": chat.BindingRevision, "binding_state": chat.BindingState})
			}
		}
	}
	return nil
}
