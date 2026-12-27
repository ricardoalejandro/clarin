package domain

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

var ErrSendOutcomePending = errors.New("WhatsApp aceptó el envío. Pendiente de confirmar en el historial")

// MessageSender is an immutable attribution, never a name supplied by the composer.
type MessageSender struct {
	UserID         *uuid.UUID `json:"user_id,omitempty"`
	Name           string     `json:"name,omitempty"`
	Origin         string     `json:"origin"`
	WhatsAppAuthor string     `json:"whatsapp_author,omitempty"`
}

type MessageSendContext struct {
	// Local display metadata only. Each attachment is still an independent send.
	AlbumID    *string
	AlbumIndex *int32
	// The browser send ledger records the stanza before dispatch so a later echo
	// can prove delivery even if the local insert or HTTP response is lost.
	RecordProviderAttempt func(context.Context, uuid.UUID, string) error
	DeviceSessionFingerprint string
	// For the private sender receipt, after commit and before the shared event.
	OnPersisted func(*Message)
	// When present, check a short-lived external grant immediately before each provider attempt.
	BeforeProviderSend func(context.Context) error
	AccountID          uuid.UUID
	ChatID             uuid.UUID
	Sender             MessageSender
	ThroughAt          *time.Time
	ThroughID          *uuid.UUID
	DeferAttention     bool
	BindingRevision    *int64
	OperationID        *uuid.UUID
}

const MessageSendContextKey = "clarin.message-send-context"

func WithMessageSendContext(ctx context.Context, value MessageSendContext) context.Context {
	return context.WithValue(ctx, MessageSendContextKey, value)
}

func MessageSendContextFrom(ctx context.Context) (MessageSendContext, bool) {
	value, ok := ctx.Value(MessageSendContextKey).(MessageSendContext)
	return value, ok
}

type ChatState struct {
	LastIncomingMessageID *uuid.UUID `json:"last_incoming_message_id"`
	LastIncomingAt        *time.Time `json:"last_incoming_at"`
	ChatID                uuid.UUID  `json:"chat_id"`
	UnreadCount           int        `json:"unread_count"`
	WaitingSince          *time.Time `json:"waiting_since"`
	NeedsReply            bool       `json:"needs_reply"`
	Version               int64      `json:"state_version"`
}

type QuickReplyItem struct {
	ID           uuid.UUID  `json:"id"`
	Type         string     `json:"type"`
	Text         string     `json:"text,omitempty"`
	AttachmentID *uuid.UUID `json:"attachment_id,omitempty"`
}

func ValidateMessageSendAuthorization(ctx context.Context) error {
	if send, ok := MessageSendContextFrom(ctx); ok && send.BeforeProviderSend != nil {
		return send.BeforeProviderSend(ctx)
	}
	return nil
}
