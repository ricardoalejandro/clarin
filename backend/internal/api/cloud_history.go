package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/ws"
)

type cloudHistory struct {
	Metadata struct {
		Progress int `json:"progress"`
	} `json:"metadata"`
	Threads []struct {
		ID       string                `json:"id"`
		Context  cloudWebhookContact   `json:"context"`
		Messages []cloudWebhookMessage `json:"messages"`
	} `json:"threads"`
	Errors []struct {
		Code int `json:"code"`
	} `json:"errors"`
}

type cloudStateSync struct {
	Type    string `json:"type"`
	Action  string `json:"action"`
	Contact struct {
		Name     string `json:"full_name"`
		First    string `json:"first_name"`
		Phone    string `json:"phone_number"`
		UserID   string `json:"user_id"`
		Username string `json:"username"`
	} `json:"contact"`
}

type cloudImportMessage struct {
	Phone, User, Name string
	Outgoing          bool
	Message           cloudWebhookMessage
}

type cloudBatch struct {
	Progress int
	Declined bool
	Skipped  int
	Receipt  *cloudWebhookStatus  `json:",omitempty"`
	Contacts []cloudStateSync     `json:",omitempty"`
	Messages []cloudImportMessage `json:",omitempty"`
}

var cloudUserID = regexp.MustCompile(`^[A-Z]{2}\.(?:ENT\.)?[0-9a-zA-Z]{1,128}$`)
var cloudNumber = regexp.MustCompile(`^\+?[1-9][0-9]{6,14}$`)

func cloudPhone(value string) string {
	if !cloudNumber.MatchString(value) {
		return ""
	}
	return strings.TrimPrefix(value, "+")
}

func opaqueCloudJID(account uuid.UUID, waba, user string) string {
	// Use letters only. Even legacy UI fallbacks which strip non-digits
	// must never interpret a business scoped ID as an international number.
	sum := sha256.Sum256([]byte(account.String() + ":" + waba + ":" + user))
	var out strings.Builder
	out.WriteString("cloud.")
	for _, b := range sum[:20] {
		out.WriteByte('a' + b/16)
		out.WriteByte('a' + b%16)
	}
	out.WriteString("@bsuid")
	return out.String()
}

var errCloudNoPeer = errors.New("WhatsApp no envió una identidad de destino válida")

func (s *Server) cloudPeer(ctx context.Context, d *domain.Device, phone, user string) (string, string, error) {
	phone = cloudPhone(phone)
	jid := ""
	if phone != "" {
		jid = phone + "@s.whatsapp.net"
		retired, err := s.cloudSync().PhoneRetired(ctx, d.AccountID, d.ID, jid)
		if err != nil {
			return "", "", err
		}
		if retired {
			return "", "", errCloudNoPeer
		}
	}
	if cloudUserID.MatchString(user) && validMetaObjectID(stringValueOrEmpty(d.WABAID)) {
		if jid == "" {
			jid = opaqueCloudJID(d.AccountID, *d.WABAID, user)
		}
		resolved, err := s.cloudSync().BindAddress(ctx, d.AccountID, d.ID, user, jid)
		if err != nil {
			return "", "", err
		}
		jid = resolved
		if strings.HasSuffix(jid, "@bsuid") {
			phone = ""
		}
	}
	if jid == "" {
		return "", "", errCloudNoPeer
	}
	return jid, phone, nil
}

func (s *Server) cloudDestination(ctx context.Context, d *domain.Device, jid string) (string, error) {
	if strings.HasSuffix(jid, "@bsuid") {
		id, err := s.cloudSync().PrivateAddress(ctx, d.AccountID, d.ID, jid)
		if err != nil || !cloudUserID.MatchString(id) {
			return "", errCloudNoPeer
		}
		return id, nil
	}
	if strings.HasSuffix(jid, "@s.whatsapp.net") {
		if phone := cloudPhone(strings.TrimSuffix(jid, "@s.whatsapp.net")); phone != "" {
			return phone, nil
		}
	}
	return "", errCloudNoPeer
}

func cloudMediaID(m cloudWebhookMessage) string {
	var id string
	switch {
	case m.Type == "image" && m.Image != nil:
		id = m.Image.ID
	case m.Type == "video" && m.Video != nil:
		id = m.Video.ID
	case m.Type == "audio" && m.Audio != nil:
		id = m.Audio.ID
	case m.Type == "sticker" && m.Sticker != nil:
		id = m.Sticker.ID
	case m.Type == "document" && m.Document != nil:
		id = m.Document.ID
	}
	if validMetaObjectID(id) {
		return id
	}
	return ""
}

func (s *Server) projectCloudMedia(ctx context.Context, d *domain.Device, chat uuid.UUID, messages []*domain.Message) error {
	candidates := map[uuid.UUID]*domain.Message{}
	ids := []uuid.UUID{}
	for _, m := range messages {
		if m == nil || m.IsRevoked || m.IsViewOnce || m.MediaDeleted || m.MessageType == nil {
			continue
		}
		switch *m.MessageType {
		case "image", "video", "audio", "sticker", "document":
			ids = append(ids, m.ID)
			candidates[m.ID] = m
		}
	}
	available, err := s.cloudSync().Available(ctx, d.AccountID, d.ID, chat, ids)
	if err != nil {
		return err
	}
	for _, id := range available {
		m := candidates[id]
		if m != nil {
			m.MediaURL = strPtr(fmt.Sprintf("/api/media/cloud/%s/%s", chat, id))
			m.MediaUnavailableReason = ""
		}
	}
	return nil
}

func (s *Server) processCloudLifecycle(ctx context.Context, entry cloudWebhookEntry, v cloudWebhookValue) error {
	waba := entry.ID
	state, status := "offboarded", domain.DeviceStatusDisconnected
	switch v.Event {
	case "PARTNER_REMOVED":
		if v.WABAInfo == nil {
			return nil
		}
		waba = v.WABAInfo.ID
	case "ACCOUNT_OFFBOARDED":
		// A device change temporarily removes the companion. The partner
		// subscription is retained until PARTNER_REMOVED or local disconnect.
		state = "reconnect"
	case "ACCOUNT_RECONNECTED":
		state, status = "connected", domain.DeviceStatusConnected
	default:
		return nil
	}
	seconds, err := entry.Time.Int64()
	if !validMetaObjectID(waba) || err != nil || seconds <= 0 || seconds > time.Now().Unix()+300 {
		return nil
	}
	lines, err := s.cloudSync().Lifecycle(ctx, waba, v.Metadata.PhoneNumberID, state, time.Unix(seconds, 0))
	for _, line := range lines {
		s.notifyCloudLine(line.Account, line.Device, status)
	}
	return err
}

// Commit a live correction before acknowledging the webhook. The bot checks
// the stored flags before both generation and delivery. Only a missing
// target needs to wait behind history imports in the durable queue.
func (s *Server) applyOrQueueCloudMutation(ctx context.Context, d *domain.Device, m cloudWebhookMessage, out bool) error {
	p, u := m.From, m.FromUserID
	if out {
		p, u = m.To, m.ToUserID
	}
	item := cloudImportMessage{Phone: p, User: u, Outgoing: out, Message: m}
	if err := s.importCloudItem(ctx, d, item, true); !errors.Is(err, repository.ErrCloudStaleMessage) {
		return err
	}
	return s.enqueueCloudBatch(ctx, d, "mutation", cloudBatch{Messages: []cloudImportMessage{item}})
}

func unsupportedCloudItem(err error) bool {
	return errors.Is(err, errCloudNoPeer) || errors.Is(err, repository.ErrContactIdentityConflict) || errors.Is(err, repository.ErrChatContactConflict)
}

// A signed snapshot is not a live conversation. Reduce the payload before
// persisting it, and split large imports so live inbox requests stay cheap.
func (s *Server) queueCloudSnapshot(ctx context.Context, d *domain.Device, c cloudWebhookChange) error {
	const chunk = 60
	v := c.Value
	if c.Field == "smb_app_state_sync" {
		contacts := v.StateSync
		for {
			n := min(len(contacts), chunk)
			if err := s.enqueueCloudBatch(ctx, d, c.Field, cloudBatch{Contacts: contacts[:n], Progress: 100}); err != nil {
				return err
			}
			contacts = contacts[n:]
			if len(contacts) == 0 {
				return nil
			}
		}
	}
	own := normalizeWhatsAppPhone(stringValueOrEmpty(d.APIDisplayPhone))
	if own == "" {
		own = normalizeWhatsAppPhone(stringValueOrEmpty(d.Phone))
	}
	if own == "" {
		own = normalizeWhatsAppPhone(v.Metadata.DisplayPhoneNumber)
	}
	b := cloudBatch{}
	flush := func() error { err := s.enqueueCloudBatch(ctx, d, c.Field, b); b = cloudBatch{}; return err }
	add := func(item cloudImportMessage) error {
		if len(b.Messages) >= chunk {
			if err := flush(); err != nil {
				return err
			}
		}
		b.Messages = append(b.Messages, item)
		return nil
	}
	for _, history := range v.History {
		for _, issue := range history.Errors {
			if issue.Code == 2593109 {
				b.Declined = true
			} else {
				b.Skipped++
			}
		}
		for _, t := range history.Threads {
			phone := cloudPhone(defaultString(t.Context.WAID, t.ID))
			for _, m := range t.Messages {
				out := own != "" && cloudPhone(m.From) == own
				user := t.Context.UserID
				if !out {
					if user == "" {
						user = m.FromUserID
					}
					if (phone != "" && m.From != "" && cloudPhone(m.From) != phone) || (user != "" && m.FromUserID != "" && user != m.FromUserID) ||
						(phone == "" && m.FromUserID == "") {
						b.Skipped++
						continue
					}
				} else if (m.To != "" && phone != "" && cloudPhone(m.To) != phone) || (user != "" && m.ToUserID != "" && m.ToUserID != user) {
					b.Skipped++
					continue
				}
				if err := add(cloudImportMessage{Phone: phone, User: user, Name: defaultString(t.Context.Profile.Username, t.Context.Username), Outgoing: out, Message: m}); err != nil {
					return err
				}
			}
		}
		b.Progress = min(max(0, history.Metadata.Progress), 100)
		if err := flush(); err != nil {
			return err
		}
	}
	for _, m := range v.Messages {
		if err := add(cloudImportMessage{Phone: m.From, User: m.FromUserID, Message: m}); err != nil {
			return err
		}
	}
	for _, m := range v.MessageEchoes {
		if err := add(cloudImportMessage{Phone: m.To, User: m.ToUserID, Outgoing: true, Message: m}); err != nil {
			return err
		}
	}
	if len(b.Messages) > 0 {
		return flush()
	}
	return nil
}

func (s *Server) importCloudBatch(ctx context.Context, j repository.CloudSyncJob) (repository.CloudImportStats, error) {
	var stats repository.CloudImportStats
	cipher, err := s.cloudTokenCipher()
	if err != nil {
		return stats, err
	}
	payload, err := cipher.Open(j.Payload, cloudBatchAAD(j.Account, j.Device, j.Fingerprint))
	if err != nil {
		return stats, err
	}
	var b cloudBatch
	if err = json.Unmarshal([]byte(payload), &b); err != nil {
		return stats, err
	}
	d, err := s.requireCloudDeviceForAccount(ctx, j.Account, j.Device)
	if err != nil {
		return stats, err
	}
	if j.Kind == "mutation" && b.Receipt != nil {
		if err = s.cloudSync().CheckReceiptLease(ctx, j); err != nil {
			return stats, err
		}
		return stats, s.storeCloudReceipt(ctx, d, *b.Receipt)
	}
	stats.Declined = b.Declined
	stats.Progress = b.Progress
	stats.Skipped = b.Skipped
	if b.Declined {
		return stats, nil
	}
	accept := func(e error) error {
		if unsupportedCloudItem(e) {
			stats.Skipped++
			return nil
		}
		if e != nil {
			return e
		}
		stats.Received++
		return nil
	}
	for _, item := range b.Contacts {
		if err := s.cloudSync().CheckLease(ctx, j); err != nil {
			return stats, err
		}
		// "remove" is a phone-book action, not permission to delete a CRM record.
		if item.Type != "contact" || item.Action != "add" {
			stats.Skipped++
			continue
		}
		c := item.Contact
		jid, phone, e := s.cloudPeer(ctx, d, c.Phone, c.UserID)
		if e == nil {
			var contact *domain.Contact
			contact, e = s.repos.Contact.GetOrCreate(ctx, d.AccountID, &d.ID, jid, phone, "", "", false)
			if e == nil && contact != nil {
				name := strings.TrimSpace(defaultString(c.Name, c.First))
				if name == "" && c.Username != "" {
					name = "@" + strings.TrimPrefix(c.Username, "@")
				}
				e = s.cloudSync().FillName(ctx, d.AccountID, contact.ID, phone, name)
			}
		}
		if e = accept(e); e != nil {
			return stats, e
		}
	}
	for _, item := range b.Messages {
		if err := s.cloudSync().CheckLease(ctx, j); err != nil {
			return stats, err
		}
		if err := accept(s.importCloudItem(ctx, d, item, j.Kind == "mutation")); err != nil {
			return stats, err
		}
	}
	return stats, nil
}

func (s *Server) importCloudItem(ctx context.Context, d *domain.Device, item cloudImportMessage, mutation bool) error {
	m := item.Message
	if mutation && m.Type == domain.MessageTypeReaction && validCloudEvent(m.ID, m.Timestamp) {
		return s.applyCloudReaction(ctx, d, m, item.Outgoing)
	}
	seconds, err := strconv.ParseInt(m.Timestamp, 10, 64)
	if err != nil || seconds <= 0 || seconds > time.Now().Unix()+300 || m.GroupID != "" || m.ID == "" || len(m.ID) > 255 ||
		m.Type == "" || len(m.Type) > 40 || m.Type == "reaction" || m.Type == "system" {
		return errCloudNoPeer
	}
	stamp := time.Unix(seconds, 0)
	jid, phone, err := s.cloudPeer(ctx, d, item.Phone, item.User)
	if err != nil {
		return err
	}
	if mutation || m.Type == "edit" || m.Type == "revoke" {
		original, body := "", ""
		switch {
		case m.Type == "edit" && m.Edit != nil && m.Edit.Message != nil:
			original = m.Edit.Original
			inner := *m.Edit.Message
			if inner.Text == nil && inner.Image == nil && inner.Video == nil && inner.Document == nil {
				return errCloudNoPeer
			}
			body, _, _, _ = cloudMessageBody(inner)
		case m.Type == "revoke" && m.Revoke != nil:
			original = m.Revoke.Original
		}
		if original == "" {
			return errCloudNoPeer
		}
		chat, err := s.cloudSync().Mutate(ctx, d.AccountID, d.ID, jid, original, item.Outgoing, m.Type == "revoke", stamp, body)
		if err != nil || chat == uuid.Nil {
			return err
		}
		s.invalidateChatCaches(d.AccountID, &chat)
		if s.hub != nil {
			event := ws.EventMessageRevoked
			payload := map[string]any{
				"account_id": d.AccountID, "device_id": d.ID, "provider": domain.DeviceProviderWhatsAppCloudAPI,
				"chat_id": chat, "chat_jid": jid, "message_id": original, "is_from_me": item.Outgoing,
				"cloud_mutation_at": stamp.UTC(),
			}
			if m.Type == "edit" {
				event = ws.EventMessageEdited
				payload["new_body"], payload["link_preview"] = body, nil
			}
			s.hub.BroadcastToAccountWithPermission(d.AccountID, domain.PermChats, event, payload)
		}
		return nil
	}
	name := phone
	if item.Name != "" {
		name = "@" + strings.TrimPrefix(item.Name, "@")
	}
	if name == "" {
		name = "Contacto de WhatsApp"
	}
	chat, err := s.repos.Chat.GetOrCreateFromMessage(ctx, d.AccountID, d.ID, jid, name)
	if err != nil {
		return err
	}
	body, kind, mime, filename := cloudMessageBody(m)
	provider, status := domain.DeviceProviderWhatsAppCloudAPI, "received"
	from, author := strPtr(jid), strPtr(name)
	if item.Outgoing {
		from, author = d.JID, d.Name
		status = "sent"
		if m.HistoryContext != nil {
			switch m.HistoryContext.Status {
			case "error", "failed":
				status = "failed"
			case "pending":
				status = "pending"
			case "delivered":
				status = "delivered"
			case "read", "played":
				status = "read"
			}
		}
	}
	msg := &domain.Message{
		AccountID: d.AccountID, DeviceID: &d.ID, ChatID: chat.ID, MessageID: m.ID, FromJID: from, FromName: author,
		Body: &body, MessageType: &kind, MediaMimetype: mime, MediaFilename: filename, IsFromMe: item.Outgoing, IsRead: true,
		Provider: &provider, Timestamp: stamp, Status: &status, Sender: &domain.MessageSender{Origin: "history"},
	}
	if m.Context != nil && m.Context.ID != "" {
		msg.QuotedMessageID = &m.Context.ID
	}
	inserted := s.repos.Message.Create(ctx, msg)
	if inserted != nil && !errors.Is(inserted, pgx.ErrNoRows) {
		return inserted
	}
	if err = s.cloudSync().LinkMedia(ctx, msg, cloudMediaID(m)); err != nil {
		return err
	}
	if inserted != nil {
		return nil
	}
	return s.repos.Chat.UpdateLastMessage(ctx, d.AccountID, chat.ID, body, stamp, false)
}
