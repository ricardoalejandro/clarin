package whatsapp

import (
	"context"
	"errors"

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
	p.wakePrivateHistory(ctx, instance)
	accountID := instance.AccountID
	ids, err := p.repos.Chat.ReconcileWhatsAppGroups(ctx, accountID, instance.ID, pn, lid)
	if err != nil {
		return err
	}
	return p.notifyChatContinuity(ctx, instance, ids, false)
}

func (p *DevicePool) notifyChatContinuity(ctx context.Context, instance *DeviceInstance, ids []uuid.UUID, retryable bool) error {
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
			cacheErr := errors.Join(
				p.cache.DelPattern(ctx, "messages:"+accountID.String()+":*"),
				p.cache.DelPattern(ctx, "chats:"+accountID.String()+":*"),
			)
			if retryable && cacheErr != nil {
				return cacheErr
			}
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
