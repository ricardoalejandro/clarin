package whatsapp

import (
	"bytes"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

// A status belongs to a single authenticated WhatsApp companion, never the
// CRM. Keep only bounded metadata in memory, not messages or media bytes.
// Random handles prevent a delayed view from applying to a replacement line.
const (
	contactStatusTTL      = 24 * time.Hour
	maxContactStatuses    = 1024
	maxContactStatusBytes = 32 << 20
)

var ErrContactStatusGone = errors.New("contact status expired or unavailable")
var ErrContactStatusBusy = errors.New("contact status being opened")

type ContactStatus struct {
	ID         uuid.UUID `json:"id"`
	DeviceID   uuid.UUID `json:"device_id"`
	ChatID     uuid.UUID `json:"chat_id"`
	Kind       string    `json:"kind"`
	PostedAt   time.Time `json:"posted_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	Viewed     bool      `json:"viewed"`
	Text       string    `json:"text,omitempty"`
	Background string    `json:"background_color,omitempty"`
}

type statusSource struct {
	author    types.JID
	messageID string
}
type incomingStatus struct {
	ContactStatus
	source statusSource
	file   whatsmeow.DownloadableMessage
	size   uint64
}

// Revocations are retained separately so a late history batch cannot
// resurrect a deleted item. Receipts never extend an item's lifetime.
type contactStatusSet struct {
	mu         sync.Mutex
	session    string
	items      map[statusSource]*incomingStatus
	revoked    map[statusSource]time.Time
	viewing    map[uuid.UUID]bool
	expiry     *time.Timer
	nextExpiry time.Time
	notify     *time.Timer
}

func (s *contactStatusSet) resetLocked(session string) {
	if s.expiry != nil {
		s.expiry.Stop()
		s.expiry = nil
	}
	if s.notify != nil {
		s.notify.Stop()
		s.notify = nil
	}
	s.session = session
	s.nextExpiry = time.Time{}
	s.items = nil
	s.revoked = nil
	s.viewing = nil
}

func (s *contactStatusSet) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resetLocked("")
}

// One timer per nonempty companion, including while the UI is closed.
func (s *contactStatusSet) pruneLocked(now time.Time) {
	var earliest time.Time
	next := func(when time.Time) {
		if earliest.IsZero() || when.Before(earliest) {
			earliest = when
		}
	}
	for key, item := range s.items {
		if !item.ExpiresAt.After(now) {
			delete(s.items, key)
		} else {
			next(item.ExpiresAt)
		}
	}
	for key, until := range s.revoked {
		if !until.After(now) {
			delete(s.revoked, key)
		} else {
			next(until)
		}
	}
	if !earliest.IsZero() {
		s.scheduleExpiryLocked(now, earliest)
	}
}

// Ingesting a history burst should not rescan all items on every arrival.
// An earlier deadline can wake us unnecessarily, never after expiry.
func (s *contactStatusSet) scheduleExpiryLocked(now, deadline time.Time) {
	if s.expiry != nil {
		if !deadline.Before(s.nextExpiry) {
			return
		}
		s.expiry.Stop()
	}
	s.nextExpiry = deadline
	s.expiry = time.AfterFunc(deadline.Sub(now), func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.nextExpiry != deadline {
			return
		}
		s.expiry = nil
		s.pruneLocked(time.Now())
	})
}

func (s *contactStatusSet) update(session string, key statusSource, item *incomingStatus, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session != session {
		s.resetLocked(session)
	}
	if item == nil {
		if s.revoked == nil {
			s.revoked = map[statusSource]time.Time{}
		}
		if len(s.revoked) >= maxContactStatuses {
			var oldest statusSource
			var expiry time.Time
			for k, v := range s.revoked {
				if expiry.IsZero() || v.Before(expiry) {
					oldest, expiry = k, v
				}
			}
			delete(s.revoked, oldest)
		}
		s.revoked[key] = now.Add(contactStatusTTL)
		_, exists := s.items[key]
		delete(s.items, key)
		s.scheduleExpiryLocked(now, s.revoked[key])
		return exists
	}
	if s.revoked[key].After(now) || s.items[key] != nil || !item.ExpiresAt.After(now) {
		return false
	}
	if s.items == nil {
		s.items = map[statusSource]*incomingStatus{}
	}
	if len(s.items) >= maxContactStatuses {
		oldest := item
		for _, v := range s.items {
			if v.PostedAt.Before(oldest.PostedAt) {
				oldest = v
			}
		}
		if oldest == item {
			return false
		}
		delete(s.items, oldest.source)
	}
	s.items[key] = item
	s.scheduleExpiryLocked(now, item.ExpiresAt)
	return true
}

func (s *contactStatusSet) match(session string, peers map[string]uuid.UUID, id uuid.UUID, now time.Time) []incomingStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []incomingStatus{}
	if s.session != session {
		return out
	}
	for key, item := range s.items {
		chat := peers[key.author.String()]
		if chat == uuid.Nil || !item.ExpiresAt.After(now) || (id != uuid.Nil && id != item.ID) {
			continue
		}
		copyItem := *item
		copyItem.ChatID = chat
		out = append(out, copyItem)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].PostedAt.Equal(out[j].PostedAt) {
			return out[i].ID.String() < out[j].ID.String()
		}
		return out[i].PostedAt.Before(out[j].PostedAt)
	})
	return out
}

func (p *DevicePool) contactStatusEnabled(d *DeviceInstance) bool {
	if p == nil || d == nil || p.cfg == nil || !p.cfg.WhatsAppStatusEnabled || !p.cfg.WhatsAppStatusSyncEnabled {
		return false
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.ReceiveMessages && !d.retired && d.Status != domain.DeviceStatusLoggedOut
}

func (p *DevicePool) notifyContactStatus(d *DeviceInstance) {
	if p.hub == nil {
		return
	}
	s := &d.contactStatuses
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.notify != nil {
		return
	}
	// Coalesce history bursts. No contact identifiers or contents on the socket.
	s.notify = time.AfterFunc(200*time.Millisecond, func() {
		s.mu.Lock()
		s.notify = nil
		s.mu.Unlock()
		if p.GetDevice(d.ID) == d && p.contactStatusEnabled(d) {
			p.hub.BroadcastToAccountWithPermission(d.AccountID, domain.PermChats, "contact_status_changed", map[string]any{"device_id": d.ID})
		}
	})
}

func contactStatusAuthor(jid types.JID) bool {
	if jid.Server != types.DefaultUserServer && jid.Server != types.HiddenUserServer {
		return false
	}
	if len(jid.User) == 0 || len(jid.User) > 24 {
		return false
	}
	for _, r := range jid.User {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (p *DevicePool) observeContactStatus(d *DeviceInstance, e *events.Message) {
	if !p.contactStatusEnabled(d) || e == nil || e.Info.Chat != types.StatusBroadcastJID || e.Info.IsFromMe || e.IsViewOnce || e.IsSpoiler || !contactStatusAuthor(e.Info.Sender) {
		return
	}
	_, session := d.companionIdentity()
	if session == "" {
		return
	}
	source := statusSource{e.Info.Sender.ToNonAD(), e.Info.ID}
	now := time.Now()
	var item *incomingStatus
	if rev := e.Message.GetProtocolMessage(); rev != nil && rev.GetType() == waE2E.ProtocolMessage_REVOKE {
		source.messageID = rev.GetKey().GetID()
	} else {
		item = buildContactStatus(d.ID, source, e, now)
		if item == nil {
			return
		}
	}
	if source.messageID == "" || len(source.messageID) > 128 {
		return
	}
	// Serialize the final admission with SetReceiveMessages(false), which
	// empties this generation under the same lock.
	d.mu.RLock()
	changed := d.ReceiveMessages && !d.retired && d.Status != domain.DeviceStatusLoggedOut && d.contactStatuses.update(session, source, item, now)
	d.mu.RUnlock()
	if changed {
		p.notifyContactStatus(d)
	}
}

func buildContactStatus(device uuid.UUID, key statusSource, e *events.Message, now time.Time) *incomingStatus {
	if !canTriggerIncoming(e) || e.Message == nil || e.IsEdit || e.Info.Timestamp.After(now.Add(2*time.Minute)) {
		return nil
	}
	ts := e.Info.Timestamp.UTC()
	until := ts.Add(contactStatusTTL)
	if !until.After(now) {
		return nil
	}
	item := &incomingStatus{source: key, ContactStatus: ContactStatus{ID: uuid.New(), DeviceID: device, PostedAt: ts, ExpiresAt: until}}
	msg := e.Message
	// Keep only the SDK's minimal download envelope. In particular, do not
	// retain thumbnails, nested quotes, mentions, or unrelated message fields.
	switch {
	case msg.ImageMessage != nil:
		m := msg.ImageMessage
		item.Kind, item.Text, item.size = "image", m.GetCaption(), m.GetFileLength()
		item.file = &waE2E.ImageMessage{DirectPath: proto.String(m.GetDirectPath()), MediaKey: bytes.Clone(m.GetMediaKey()), FileSHA256: bytes.Clone(m.GetFileSHA256()), FileEncSHA256: bytes.Clone(m.GetFileEncSHA256())}
	case msg.VideoMessage != nil:
		m := msg.VideoMessage
		item.Kind, item.Text, item.size = "video", m.GetCaption(), m.GetFileLength()
		item.file = &waE2E.VideoMessage{DirectPath: proto.String(m.GetDirectPath()), MediaKey: bytes.Clone(m.GetMediaKey()), FileSHA256: bytes.Clone(m.GetFileSHA256()), FileEncSHA256: bytes.Clone(m.GetFileEncSHA256())}
	case msg.AudioMessage != nil:
		m := msg.AudioMessage
		item.Kind, item.size = "audio", m.GetFileLength()
		item.file = &waE2E.AudioMessage{DirectPath: proto.String(m.GetDirectPath()), MediaKey: bytes.Clone(m.GetMediaKey()), FileSHA256: bytes.Clone(m.GetFileSHA256()), FileEncSHA256: bytes.Clone(m.GetFileEncSHA256())}
	case msg.ExtendedTextMessage != nil:
		m := msg.ExtendedTextMessage
		item.Kind, item.Text = "text", m.GetText()
		if m.BackgroundArgb != nil {
			item.Background = fmt.Sprintf("#%06x", m.GetBackgroundArgb()&0xffffff)
		}
	default:
		item.Kind, item.Text = "text", msg.GetConversation()
	}
	if len(item.Text) > 4096 || (item.Kind == "text" && strings.TrimSpace(item.Text) == "") {
		return nil
	}
	if file := item.file; file != nil {
		if item.size == 0 || item.size > maxContactStatusBytes || !strings.HasPrefix(file.GetDirectPath(), "/") || len(file.GetDirectPath()) > 2048 || len(file.GetFileSHA256()) != 32 || len(file.GetMediaKey()) != 32 || len(file.GetFileEncSHA256()) != 32 {
			return nil
		}
	}
	return item
}

func (p *DevicePool) observeContactStatusReceipt(d *DeviceInstance, e *events.Receipt) {
	if !p.contactStatusEnabled(d) || e == nil || e.Chat != types.StatusBroadcastJID {
		return
	}
	// Don't confuse viewers of our own status with receipts from our other
	// devices. WhatsApp carries the remote author in the recipient attribute.
	author := e.BroadcastListOwner.ToNonAD()
	if author.IsEmpty() {
		author = e.MessageSender.ToNonAD()
	}
	if !contactStatusAuthor(author) {
		return
	}
	if e.Type != types.ReceiptTypeReadSelf && e.Type != types.ReceiptTypePlayedSelf && !(e.IsFromMe && (e.Type == types.ReceiptTypeRead || e.Type == types.ReceiptTypePlayed)) {
		return
	}
	_, session := d.companionIdentity()
	s := &d.contactStatuses
	changed := false
	s.mu.Lock()
	if session != "" && session == s.session {
		for _, id := range e.MessageIDs {
			item := s.items[statusSource{author, id}]
			if item != nil && !item.Viewed {
				item.Viewed = true
				changed = true
			}
		}
	}
	s.mu.Unlock()
	if changed {
		p.notifyContactStatus(d)
	}
}
