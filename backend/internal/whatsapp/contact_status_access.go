package whatsapp

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"go.mau.fi/whatsmeow/types"
)

// Only contact-status downloads carry this context value. Bound the actual
// response even if the message understated its size, allowing wire overhead.
type statusWireLimit struct{}
type contactStatusTransport struct{ *http.Transport }

func (t contactStatusTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.Transport.RoundTrip(req)
	if err == nil && req.Context().Value(statusWireLimit{}) != nil {
		resp.Body = http.MaxBytesReader(nil, resp.Body, maxContactStatusBytes+1024)
	}
	return resp, err
}

var contactStatusDownloads = make(chan struct{}, 2)

func (p *DevicePool) contactStatusSession(ctx context.Context, account, device uuid.UUID) (context.Context, *DeviceInstance, func(), error) {
	d := p.GetDevice(device)
	if d == nil || d.AccountID != account || d.Client == nil || !p.contactStatusEnabled(d) || !d.authenticated() {
		return nil, nil, nil, ErrDeviceDisconnected
	}
	work, finish, err := p.startSessionWork(ctx, d)
	return work, d, finish, err
}

func (p *DevicePool) resolveContactStatuses(ctx context.Context, d *DeviceInstance, chats []uuid.UUID, id uuid.UUID) ([]incomingStatus, error) {
	if err := p.validateSessionWork(ctx, d); err != nil {
		return nil, err
	}
	_, session := d.companionIdentity()
	s := &d.contactStatuses
	s.mu.Lock()
	empty := s.session != session || len(s.items) == 0
	s.mu.Unlock()
	if empty {
		if id != uuid.Nil {
			return nil, ErrContactStatusGone
		}
		return nil, nil
	}
	peers, err := p.repos.Chat.ContactStatusPeers(ctx, d.AccountID, d.ID, session, chats)
	if err != nil {
		return nil, err
	}
	if !p.contactStatusEnabled(d) || !d.authenticated() || p.validateSessionWork(ctx, d) != nil {
		return nil, ErrDeviceDisconnected
	}
	items := d.contactStatuses.match(session, peers, id, time.Now())
	if id != uuid.Nil && len(items) != 1 {
		return nil, ErrContactStatusGone
	}
	return items, nil
}

// A list never includes contents, transport identities or a download URL.
func (p *DevicePool) ContactStatuses(ctx context.Context, account, device uuid.UUID, chats []uuid.UUID, id uuid.UUID) ([]ContactStatus, error) {
	work, d, finish, err := p.contactStatusSession(ctx, account, device)
	if err != nil {
		return nil, err
	}
	defer finish()
	items, err := p.resolveContactStatuses(work, d, chats, id)
	if err != nil {
		return nil, err
	}
	out := make([]ContactStatus, 0, len(items))
	for _, item := range items {
		dto := item.ContactStatus
		if id == uuid.Nil {
			dto.Text = ""
			dto.Background = ""
		}
		out = append(out, dto)
	}
	return out, nil
}

func contactStatusMIME(kind string, data []byte) string {
	mime := http.DetectContentType(data)
	switch kind {
	case "image":
		if mime == "image/jpeg" || mime == "image/png" || mime == "image/webp" {
			return mime
		}
	case "video":
		if mime == "video/mp4" || mime == "video/webm" {
			return mime
		}
	case "audio":
		if mime == "application/ogg" {
			return "audio/ogg"
		}
		if mime == "audio/mpeg" {
			return mime
		}
		if mime == "video/mp4" {
			return "audio/mp4"
		}
	}
	return ""
}

func (p *DevicePool) ContactStatusMedia(ctx context.Context, account, device, chat, id uuid.UUID) ([]byte, string, error) {
	if id == uuid.Nil {
		return nil, "", ErrContactStatusGone
	}
	work, d, finish, err := p.contactStatusSession(ctx, account, device)
	if err != nil {
		return nil, "", err
	}
	defer finish()
	items, err := p.resolveContactStatuses(work, d, []uuid.UUID{chat}, id)
	if err != nil {
		return nil, "", err
	}
	item := items[0]
	if item.file == nil {
		return nil, "", ErrContactStatusGone
	}
	select {
	case contactStatusDownloads <- struct{}{}:
		defer func() { <-contactStatusDownloads }()
	default:
		return nil, "", ErrContactStatusBusy
	}
	data, err := d.Client.Download(context.WithValue(work, statusWireLimit{}, true), item.file)
	if err != nil {
		return nil, "", err
	}
	mime := contactStatusMIME(item.Kind, data)
	if mime == "" || uint64(len(data)) != item.size {
		return nil, "", errors.New("invalid status media")
	}
	// A download can outlive an account change, revoke, chat deletion or pairing.
	if _, err = p.resolveContactStatuses(work, d, []uuid.UUID{chat}, id); err != nil {
		return nil, "", err
	}
	return data, mime, nil
}

func statusReceiptType(settings *types.PrivacySettings) (types.ReceiptType, error) {
	if settings != nil {
		switch settings.ReadReceipts {
		case types.PrivacySettingNone:
			return types.ReceiptTypeReadSelf, nil
		case types.PrivacySettingAll:
			return types.ReceiptTypeRead, nil
		}
	}
	return "", errors.New("unknown receipt privacy")
}

// beginView owns one in-flight receipt. Only a successful send can change
// the projection, and only if the exact status still exists in this session.
func (s *contactStatusSet) beginView(item incomingStatus) (func(bool) bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.items[item.source]
	if current == nil || current.ID != item.ID || !current.ExpiresAt.After(time.Now()) {
		return nil, ErrContactStatusGone
	}
	if current.Viewed {
		return nil, nil
	}
	if s.viewing[item.ID] {
		return nil, ErrContactStatusBusy
	}
	if s.viewing == nil {
		s.viewing = map[uuid.UUID]bool{}
	}
	s.viewing[item.ID] = true
	return func(sent bool) bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.viewing, item.ID)
		if !sent || s.items[item.source] != current || !current.ExpiresAt.After(time.Now()) {
			return false
		}
		current.Viewed = true
		return true
	}, nil
}

func (p *DevicePool) ViewContactStatus(ctx context.Context, account, device, chat, id uuid.UUID) error {
	if id == uuid.Nil {
		return ErrContactStatusGone
	}
	work, d, finish, err := p.contactStatusSession(ctx, account, device)
	if err != nil {
		return err
	}
	defer finish()
	items, err := p.resolveContactStatuses(work, d, []uuid.UUID{chat}, id)
	if err != nil {
		return err
	}
	if items[0].Viewed {
		return nil
	}
	// No privacy lookup or network receipt is triggered by listing, loading
	// or prefetching. Never use "played" for a voice/video status.
	privacy, err := d.Client.TryFetchPrivacySettings(work, false)
	if err != nil {
		return err
	}
	receipt, err := statusReceiptType(privacy)
	if err != nil {
		return err
	}
	handoff, release, err := p.retainSessionBatch(work, d)
	if err != nil {
		return err
	}
	defer release()
	if _, err = p.resolveContactStatuses(handoff, d, []uuid.UUID{chat}, id); err != nil {
		return err
	}
	item := items[0]
	done, err := d.contactStatuses.beginView(item)
	if err != nil || done == nil {
		return err
	}
	err = d.Client.MarkRead(handoff, []types.MessageID{item.source.messageID}, time.Now(), types.StatusBroadcastJID, item.source.author, receipt)
	recorded := done(err == nil && p.validateSessionWork(handoff, d) == nil)
	if err != nil {
		return err
	}
	if !recorded {
		return ErrContactStatusGone
	}
	p.notifyContactStatus(d)
	return nil
}
