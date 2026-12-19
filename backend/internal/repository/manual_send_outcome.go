package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

// ManualSendOutcome never claims an operation or dispatches a message. A
// provider echo may arrive without send_operation_id. It must nevertheless
// match the exact Web stanza recorded before dispatch, on the original line
// and physical chat. Other workflows can reuse the same operation UUID.
func (r *MessageRepository) ManualSendOutcome(ctx context.Context, accountID, userID, operationID uuid.UUID) (string, *domain.Message, error) {
	var state string
	var rowID, chatID, deviceID *uuid.UUID
	var stanza *string
	err := r.db.QueryRow(ctx, `
		SELECT o.state,m.id,m.chat_id,m.device_id,m.message_id
		FROM chat_send_operations o
		LEFT JOIN messages m ON m.account_id=o.account_id AND m.chat_id=o.provider_chat_id
		 AND m.device_id=o.provider_device_id AND m.message_id=o.provider_message_id
		 AND m.is_from_me AND m.provider='whatsapp_web'
		 AND (m.send_operation_id IS NULL OR m.send_operation_id=o.id)
		 AND (m.sender->>'user_id' IS NULL OR m.sender->>'user_id'=o.user_id::text)
		WHERE o.account_id=$1 AND o.user_id=$2 AND o.id=$3 AND o.request_hash LIKE 'manual:v1:%'
	`, accountID, userID, operationID).Scan(&state, &rowID, &chatID, &deviceID, &stanza)
	if err != nil || rowID == nil {
		return state, nil, err
	}
	// Resolve by local UUID, never by text/time or an unscoped provider ID.
	// Read the live message instead of serving a cached body after revocation.
	message, err := r.GetVisibleByReference(ctx, accountID, *chatID, rowID.String())
	if errors.Is(err, pgx.ErrNoRows) {
		return "sent", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	if message.AccountID != accountID || message.DeviceID == nil || *message.DeviceID != *deviceID ||
		!message.IsFromMe || message.MessageID != *stanza || message.Provider == nil || *message.Provider != domain.DeviceProviderWhatsAppWeb {
		return "sent", nil, nil
	}
	return "sent", message, nil
}
