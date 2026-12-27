package whatsapp

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

// Viewing a status is not proof that a line supports private status replies.
// Only explicitly verified lines may send outside a controlled local test.
func (p *DevicePool) ContactStatusRepliesEnabled(device uuid.UUID) bool {
	if p == nil || p.cfg == nil || device == uuid.Nil || !p.cfg.WhatsAppStatusEnabled || !p.cfg.WhatsAppStatusSyncEnabled {
		return false
	}
	allowed := strings.TrimSpace(p.cfg.WhatsAppStatusReplyDeviceIDs)
	if allowed == "*" {
		return p.cfg.Env == "test" || p.cfg.Env == "development"
	}
	for _, v := range strings.Split(allowed, ",") {
		if strings.TrimSpace(v) == device.String() {
			return true
		}
	}
	return false
}

// The broadcast JID identifies the source of the quote only. Its recipient
// is always the verified private author. Omit all original text, captions,
// thumbnails, media keys and paths, including from the SDK's retry buffer.
func privateStatusReply(item incomingStatus, body string, now time.Time) (types.JID, *waE2E.Message, error) {
	author := item.source.author
	if !contactStatusAuthor(author) || item.source.messageID == "" || !item.ExpiresAt.After(now) ||
		strings.TrimSpace(body) == "" || !utf8.ValidString(body) || utf8.RuneCountInString(body) > 4096 || strings.ContainsRune(body, 0) {
		return types.EmptyJID, nil, ErrContactStatusGone
	}
	quote := &waE2E.Message{}
	switch item.Kind {
	case "text":
		quote.ExtendedTextMessage = &waE2E.ExtendedTextMessage{Text: proto.String("")}
	case "image":
		quote.ImageMessage = &waE2E.ImageMessage{}
	case "video":
		quote.VideoMessage = &waE2E.VideoMessage{}
	case "audio":
		quote.AudioMessage = &waE2E.AudioMessage{}
	default:
		return types.EmptyJID, nil, ErrContactStatusGone
	}
	return author, &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
		Text: proto.String(body),
		ContextInfo: &waE2E.ContextInfo{
			StanzaID:      proto.String(item.source.messageID),
			Participant:   proto.String(author.String()),
			RemoteJID:     proto.String(types.StatusBroadcastJID.String()),
			QuotedMessage: quote,
		},
	}}, nil
}

func (p *DevicePool) ReplyContactStatus(ctx context.Context, account, device, chat, id uuid.UUID, body string) (*domain.Message, error) {
	actor, ok := domain.MessageSendContextFrom(ctx)
	if !ok || actor.AccountID != account || actor.ChatID != chat || chat == uuid.Nil || id == uuid.Nil ||
		actor.Sender.Origin != "manual" || actor.Sender.UserID == nil || actor.OperationID == nil || actor.BindingRevision == nil ||
		actor.RecordProviderAttempt == nil || actor.BeforeProviderSend == nil || !p.ContactStatusRepliesEnabled(device) {
		return nil, ErrContactStatusGone
	}
	work, d, finish, err := p.contactStatusSession(ctx, account, device)
	if err != nil {
		return nil, err
	}
	defer finish()
	handoff, release, err := p.retainSessionBatch(work, d)
	if err != nil {
		return nil, err
	}
	defer release()
	items, err := p.resolveContactStatuses(handoff, d, []uuid.UUID{chat}, id)
	if err != nil {
		return nil, err
	}
	item := items[0]
	to, msg, err := privateStatusReply(item, body, time.Now())
	if err != nil {
		return nil, err
	}

	// A status reply does not acknowledge unrelated unread chat messages.
	actor.DeferAttention = true
	actor.ThroughAt, actor.ThroughID = nil, nil
	authorize := actor.BeforeProviderSend
	actor.BeforeProviderSend = func(send context.Context) error {
		if err := authorize(send); err != nil {
			return err
		}
		// Also recheck before a transport retry via the verified LID.
		current, err := p.resolveContactStatuses(send, d, []uuid.UUID{chat}, id)
		if err != nil {
			return err
		}
		if current[0].source != item.source || !p.ContactStatusRepliesEnabled(device) {
			return ErrContactStatusGone
		}
		return nil
	}
	return p.sendTextMessage(domain.WithMessageSendContext(handoff, actor), d, to, body, msg)
}
