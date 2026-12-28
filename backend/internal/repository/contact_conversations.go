package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

// ContactWebConversations returns only canonical private conversations already
// linked to this Contact. A LID is a route, never a number to look up. Detached
// or unverified lines retain their history without gaining send permissions.
func (r *ChatRepository) ContactWebConversations(ctx context.Context, accountID, contactID uuid.UUID) ([]*domain.Chat, error) {
	rows, err := r.db.Query(ctx, `
		SELECT c.id,c.account_id,c.contact_id,c.device_id,c.jid,c.name,c.last_message_at,c.binding_revision,
			CASE WHEN c.binding_state='conflict' OR `+reviewedChatInvalidSQL+` THEN 'conflict'
			     WHEN c.channel_key='whatsapp_web_owner:'||c.whatsapp_owner_id::text
			      AND c.channel_key=clarin_device_chat_channel(c.account_id,c.device_id)
			     THEN c.binding_state ELSE 'pending' END
		FROM chats c
		JOIN contacts ct ON ct.id=c.contact_id AND ct.account_id=c.account_id AND NOT ct.is_group
		WHERE c.account_id=$1 AND c.contact_id=$2 AND c.canonical_chat_id IS NULL
		  AND (c.jid LIKE '%@s.whatsapp.net' OR c.jid LIKE '%@lid')
		  AND (c.channel_key='whatsapp_web' OR starts_with(c.channel_key,'whatsapp_web_owner:')
		       OR starts_with(c.channel_key,'whatsapp_web_device:'))
		ORDER BY c.last_message_at DESC NULLS LAST, c.id`, accountID, contactID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var conversations []*domain.Chat
	for rows.Next() {
		chat := &domain.Chat{}
		if err = rows.Scan(&chat.ID, &chat.AccountID, &chat.ContactID, &chat.DeviceID, &chat.JID,
			&chat.Name, &chat.LastMessageAt, &chat.BindingRevision, &chat.BindingState); err != nil {
			return nil, err
		}
		setChatIdentityState(chat)
		conversations = append(conversations, chat)
	}
	return conversations, rows.Err()
}
