package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/ws"
)

type cloudWebhookPayload struct {
	Object string              `json:"object"`
	Entry  []cloudWebhookEntry `json:"entry"`
}

type cloudWebhookEntry struct {
	Time    json.Number          `json:"time,omitempty"`
	ID      string               `json:"id"`
	Changes []cloudWebhookChange `json:"changes"`
}

type cloudWebhookChange struct {
	Field string            `json:"field"`
	Value cloudWebhookValue `json:"value"`
}

type cloudWebhookValue struct {
	Event    string `json:"event,omitempty"`
	WABAInfo *struct {
		ID string `json:"waba_id"`
	} `json:"waba_info,omitempty"`
	UserPreferences  []cloudMarketingPreference `json:"user_preferences,omitempty"`
	History          []cloudHistory             `json:"history,omitempty"`
	StateSync        []cloudStateSync           `json:"state_sync,omitempty"`
	MessagingProduct string                     `json:"messaging_product"`
	Metadata         cloudWebhookMetadata       `json:"metadata"`
	Contacts         []cloudWebhookContact      `json:"contacts"`
	Messages         []cloudWebhookMessage      `json:"messages"`
	MessageEchoes    []cloudWebhookMessage      `json:"message_echoes"`
	Statuses         []cloudWebhookStatus       `json:"statuses"`
	Errors           []map[string]interface{}   `json:"errors"`
}

type cloudWebhookMetadata struct {
	DisplayPhoneNumber string `json:"display_phone_number"`
	PhoneNumberID      string `json:"phone_number_id"`
}

type cloudWebhookContact struct {
	UserID   string `json:"user_id,omitempty"`
	Username string `json:"username,omitempty"`
	WAID     string `json:"wa_id"`
	Profile  struct {
		Name     string `json:"name"`
		Username string `json:"username"`
	} `json:"profile"`
}

// Keep only human-readable selections. Payloads, option IDs, third-party
// cards and vCards must not be copied into an imported transcript.
type cloudReplyTitle struct {
	Title string `json:"title"`
}

type cloudSharedCard struct {
	Origin string `json:"origin,omitempty"`
	Phones []struct {
		Phone string `json:"phone"`
	} `json:"phones,omitempty"`
}

func (card *cloudSharedCard) UnmarshalJSON(raw []byte) error {
	type wire cloudSharedCard
	var data wire
	*card = cloudSharedCard{}
	if json.Unmarshal(raw, &data) == nil && data.Origin == "contact_request" && len(data.Phones) == 1 {
		phone := strings.NewReplacer(" ", "", "(", "", ")", "", "-", "").Replace(data.Phones[0].Phone)
		if number := cloudPhone(phone); number != "" {
			data.Phones[0].Phone = number
			*card = cloudSharedCard(data)
		}
	}
	return nil
}

type cloudWebhookMessage struct {
	Errors []struct {
		Code int `json:"code"`
	} `json:"errors,omitempty"`
	System *struct {
		Type           string `json:"type"`
		WAID           string `json:"wa_id"`
		UserID         string `json:"user_id"`
		PreviousUserID string `json:"previous_user_id"`
	} `json:"system,omitempty"`
	live       bool   // Set only by the signed, current messages webhook, never during Coexistence replay.
	GroupID    string `json:"group_id,omitempty"`
	FromUserID string `json:"from_user_id,omitempty"`
	ToUserID   string `json:"to_user_id,omitempty"`
	Context    *struct {
		Forwarded           bool   `json:"forwarded"`
		FrequentlyForwarded bool   `json:"frequently_forwarded"`
		ID                  string `json:"id"`
	} `json:"context,omitempty"`
	HistoryContext *struct {
		Status string `json:"status"`
	} `json:"history_context,omitempty"`
	Sticker *struct {
		ID       string `json:"id"`
		MimeType string `json:"mime_type"`
	} `json:"sticker,omitempty"`
	Edit *struct {
		Original string               `json:"original_message_id"`
		Message  *cloudWebhookMessage `json:"message"`
	} `json:"edit,omitempty"`
	Revoke *struct {
		Original string `json:"original_message_id"`
	} `json:"revoke,omitempty"`
	ID        string `json:"id"`
	From      string `json:"from"`
	To        string `json:"to"`
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Text      *struct {
		Body string `json:"body"`
	} `json:"text"`
	Image *struct {
		Caption  string `json:"caption"`
		MimeType string `json:"mime_type"`
		ID       string `json:"id"`
	} `json:"image"`
	Video *struct {
		Caption  string `json:"caption"`
		MimeType string `json:"mime_type"`
		ID       string `json:"id"`
	} `json:"video"`
	Document *struct {
		Caption  string `json:"caption"`
		MimeType string `json:"mime_type"`
		Filename string `json:"filename"`
		ID       string `json:"id"`
	} `json:"document"`
	Audio *struct {
		MimeType string `json:"mime_type"`
		ID       string `json:"id"`
	} `json:"audio"`
	Contacts    []cloudSharedCard `json:"contacts,omitempty"`
	Interactive *struct {
		Type   string           `json:"type"`
		Button *cloudReplyTitle `json:"button_reply,omitempty"`
		List   *cloudReplyTitle `json:"list_reply,omitempty"`
	} `json:"interactive"`
	Button *struct {
		Text string `json:"text"`
	} `json:"button"`
	Reaction *struct {
		MessageID string `json:"message_id"`
		Emoji     string `json:"emoji"`
	} `json:"reaction"`
}

type cloudWebhookStatus struct {
	ID              string `json:"id"`
	Status          string `json:"status"`
	Timestamp       string `json:"timestamp"`
	RecipientID     string `json:"recipient_id,omitempty"`
	RecipientUserID string `json:"recipient_user_id,omitempty"`
}

func (s *Server) handleWhatsAppCloudVerify(c *fiber.Ctx) error {
	mode := c.Query("hub.mode")
	token := c.Query("hub.verify_token")
	challenge := c.Query("hub.challenge")
	expected := ""
	if s.cfg != nil {
		expected = strings.TrimSpace(s.cfg.WhatsAppCloudVerifyToken)
	}
	if expected == "" {
		return c.Status(fiber.StatusForbidden).SendString("verify token is not configured")
	}
	if mode == "subscribe" && subtle.ConstantTimeCompare([]byte(token), []byte(expected)) == 1 {
		return c.SendString(challenge)
	}
	return c.SendStatus(fiber.StatusForbidden)
}

func (s *Server) handleWhatsAppCloudWebhook(c *fiber.Ctx) error {
	raw := append([]byte(nil), c.Body()...)
	if len(raw) == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "error": "empty webhook payload"})
	}

	appSecret := ""
	if s.cfg != nil {
		appSecret = strings.TrimSpace(s.cfg.WhatsAppCloudAppSecret)
	}
	if appSecret == "" {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
			"success": false,
			"error":   "webhook authentication is not configured",
		})
	}
	if !validWhatsAppCloudSignature(appSecret, c.Get("X-Hub-Signature-256"), raw) {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"success": false,
			"error":   "invalid webhook signature",
		})
	}

	var payload cloudWebhookPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		log.Print("[WHATSAPP_API] invalid webhook payload")
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "error": "invalid webhook payload"})
	}
	if payload.Object != "whatsapp_business_account" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "error": "invalid webhook object"})
	}

	if err := s.processWhatsAppCloudWebhook(c.Context(), payload); err != nil {
		log.Print("[WHATSAPP_API] webhook pendiente de reintento")
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "error": "webhook processing failed"})
	}
	return c.JSON(fiber.Map{"success": true})
}

func validWhatsAppCloudSignature(appSecret, signatureHeader string, payload []byte) bool {
	const prefix = "sha256="
	if appSecret == "" || !strings.HasPrefix(signatureHeader, prefix) {
		return false
	}
	provided, err := hex.DecodeString(strings.TrimPrefix(signatureHeader, prefix))
	if err != nil || len(provided) != sha256.Size {
		return false
	}
	mac := hmac.New(sha256.New, []byte(appSecret))
	_, _ = mac.Write(payload)
	return hmac.Equal(provided, mac.Sum(nil))
}

func (s *Server) processWhatsAppCloudWebhook(ctx context.Context, payload cloudWebhookPayload) error {
	var retry bool
	for _, entry := range payload.Entry {
		for _, change := range entry.Changes {
			phoneNumberID := change.Value.Metadata.PhoneNumberID
			if change.Field == "account_update" {
				if err := s.processCloudLifecycle(ctx, entry, change.Value); err != nil {
					return err
				}
				continue
			}
			if !validMetaObjectID(phoneNumberID) {
				continue
			}

			device, err := s.repos.WhatsAppAPI.GetCloudDeviceByPhoneNumberID(ctx, phoneNumberID)
			if err != nil {
				return err
			}

			// Never audit another WABA's payload or ingest data after a local disconnect.
			if device == nil || stringValueOrEmpty(device.WABAID) != entry.ID {
				continue
			}
			// A pause does not cancel a customer's request to stop promotions.
			// An authenticated preference changes no contacts or chat windows.
			if change.Field == "user_preferences" {
				if err := s.recordCloudPreferences(ctx, device, change.Value.UserPreferences); err != nil {
					return err
				}
				continue
			}
			enabled, err := s.cloudSync().Enabled(ctx, device.AccountID, device.ID)
			if err != nil {
				return err
			}
			if !enabled {
				continue
			}
			if change.Field == "history" || change.Field == "smb_app_state_sync" {
				if device.ReceiveMessages {
					if err := s.queueCloudSnapshot(ctx, device, change); err != nil {
						return err
					}
				}
				continue
			}
			if change.Field != "messages" && change.Field != "smb_message_echoes" {
				continue
			}
			// Distinguish provider retries from unsupported input. Keep the
			// audit trail small: event metadata only, not a copy of the chat.
			webhookStatusUpdated := false
			deliver := func(id, kind string, handle func() error) error {
				if len(id) > 255 || strings.ContainsRune(id, 0) {
					id = cloudFallbackEventID("oversize", phoneNumberID, kind, id)
				}
				event := &domain.WhatsAppWebhookEvent{
					AccountID: &device.AccountID, DeviceID: &device.ID, PhoneNumberID: phoneNumberID,
					EventID: id, EventType: kind,
				}
				claimed, err := s.repos.WhatsAppAPI.ClaimWebhookEvent(ctx, event)
				if errors.Is(err, repository.ErrWebhookInProgress) {
					retry = true
					return nil
				}
				if err != nil || !claimed {
					return err
				}
				if !webhookStatusUpdated {
					_ = s.repos.WhatsAppAPI.UpdateDeviceWebhookStatus(ctx, device.ID, "receiving")
					webhookStatusUpdated = true
				}
				event.Processed = true
				if !device.ReceiveMessages && (kind == "message_received" || kind == "message_echoed") {
					event.ErrorMessage = strPtr("receive_messages disabled for channel")
				} else if err = handle(); err != nil {
					switch {
					case errors.Is(err, errCloudNoPeer), errors.Is(err, repository.ErrContactIdentityConflict), errors.Is(err, repository.ErrChatContactConflict):
						event.ErrorMessage = strPtr("unsupported message or identity")
					default:
						retry = true
						event.Processed = false
						event.ErrorMessage = strPtr("retry")
					}
				}
				return s.repos.WhatsAppAPI.CompleteWebhookEvent(ctx, event.ID, event.Processed, event.ErrorMessage)
			}
			v := change.Value
			contactNames := map[string]string{}
			for _, contact := range v.Contacts {
				name := strings.TrimSpace(contact.Profile.Name)
				if username := defaultString(contact.Profile.Username, contact.Username); name == "" && username != "" {
					name = "@" + strings.TrimPrefix(username, "@")
				}
				if phone := cloudPhone(contact.WAID); phone != "" {
					contactNames[phone] = name
				}
				if contact.UserID != "" {
					contactNames[contact.UserID] = name
				}
			}
			if len(v.Messages) == 0 && len(v.MessageEchoes) == 0 && len(v.Statuses) == 0 {
				data, _ := json.Marshal(v)
				if err = deliver(cloudChangeEventID(entry.ID, phoneNumberID, change.Field, data), change.Field, func() error { return nil }); err != nil {
					return err
				}
			}
			handle := func(m cloudWebhookMessage, out bool) error {
				if m.GroupID != "" || (!out && change.Field != "messages") || (out && change.Field != "smb_message_echoes") {
					return nil
				}
				id, kind := cloudMessageEventID(phoneNumberID, m), "message_received"
				if out {
					id, kind = cloudEchoEventID(phoneNumberID, m), "message_echoed"
				}
				if m.Type == "system" || m.System != nil {
					if out || m.Type != "system" || m.System == nil || !validCloudEvent(m.ID, m.Timestamp) {
						return nil
					}
					return deliver(id, "address_change", func() error { return s.cloudAddressChange(ctx, device, m) })
				}
				if m.Type == "edit" || m.Type == "revoke" {
					if !device.ReceiveMessages {
						return nil
					}
					return s.queueCloudMutation(ctx, device, m, out)
				}
				return deliver(id, kind, func() error {
					if !validCloudEvent(m.ID, m.Timestamp) || m.Type == "" || len(m.Type) > 40 {
						return errCloudNoPeer
					}
					if m.Type == domain.MessageTypeReaction {
						e := s.applyCloudReaction(ctx, device, m, out)
						if errors.Is(e, repository.ErrCloudStaleMessage) {
							return s.queueCloudMutation(ctx, device, m, out)
						}
						return e
					}
					if out {
						return s.processCloudAPIMessageEcho(ctx, device, m)
					}
					m.live = v.MessagingProduct == "whatsapp" && (m.Context == nil || (!m.Context.Forwarded && !m.Context.FrequentlyForwarded))
					name := defaultString(contactNames[cloudPhone(m.From)], contactNames[m.FromUserID])
					return s.processCloudAPIMessage(ctx, device, name, m)
				})
			}
			for _, m := range v.Messages {
				if err := handle(m, false); err != nil {
					return err
				}
			}
			for _, m := range v.MessageEchoes {
				if err := handle(m, true); err != nil {
					return err
				}
			}
			for _, status := range v.Statuses {
				switch status.Status {
				case "sent", "delivered", "read", "failed", "played":
				default:
					continue
				}
				if err = deliver(cloudStatusEventID(phoneNumberID, status), "message_status_"+status.Status, func() error {
					if !validCloudEvent(status.ID, status.Timestamp) {
						return errCloudNoPeer
					}
					// When the signed receipt contains both identifiers we may
					// resolve a future masked opt-out, but only for the original
					// outbound phone destination and this exact line.
					status.RecipientID = cloudPhone(status.RecipientID)
					if status.RecipientID == "" || status.Status == "failed" || !cloudUserID.MatchString(status.RecipientUserID) {
						status.RecipientID, status.RecipientUserID = "", ""
					}
					if status.Status == "played" {
						status.Status = "read"
					}
					e := s.storeCloudReceipt(ctx, device, status)
					if errors.Is(e, pgx.ErrNoRows) {
						return s.enqueueCloudBatch(ctx, device, "mutation", cloudBatch{Receipt: &status})
					}
					return e
				}); err != nil {
					return err
				}
			}
		}
	}
	if retry {
		return errors.New("cloud webhook pending")
	}
	return nil
}

func validCloudEvent(id, timestamp string) bool {
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	return strings.TrimSpace(id) != "" && len(id) <= 255 && err == nil && seconds > 0 && seconds <= time.Now().Unix()+300
}

func (s *Server) storeCloudReceipt(ctx context.Context, d *domain.Device, status cloudWebhookStatus) error {
	at := parseCloudTimestamp(status.Timestamp)
	chat, current, err := s.repos.WhatsAppAPI.UpdateCloudMessageStatus(ctx, d.AccountID, d.ID, status.ID, status.Status, at)
	if err != nil {
		return err
	}
	if status.RecipientID != "" && status.RecipientUserID != "" {
		if err := s.cloudSync().BindReceipt(ctx, d.AccountID, d.ID, chat, status.RecipientUserID, status.RecipientID); err != nil {
			return err
		}
	}
	s.invalidateChatCaches(d.AccountID, &chat)
	if s.hub != nil {
		s.hub.BroadcastToAccountWithPermission(d.AccountID, domain.PermChats, ws.EventMessageStatus, map[string]any{
			"message_id": status.ID, "status": current, "chat_id": chat, "device_id": d.ID, "timestamp": at, "provider": domain.DeviceProviderWhatsAppCloudAPI,
		})
	}
	return nil
}

func cloudChangeEventID(entryID, phoneNumberID, field string, payload []byte) string {
	return cloudFallbackEventID("change", entryID, phoneNumberID, field, string(payload))
}

func cloudMessageEventID(phoneNumberID string, message cloudWebhookMessage) string {
	if strings.TrimSpace(message.ID) != "" {
		// Preserve the historical event ID format so pre-upgrade rows continue
		// deduplicating provider retries after deployment.
		return strings.TrimSpace(message.ID)
	}
	return cloudFallbackEventID("message", phoneNumberID, message.From, message.Timestamp, message.Type)
}

func cloudStatusEventID(phoneNumberID string, status cloudWebhookStatus) string {
	if strings.TrimSpace(status.ID) != "" {
		return fmt.Sprintf("%s:%s", strings.TrimSpace(status.ID), defaultString(status.Status, "status"))
	}
	return cloudFallbackEventID("status", phoneNumberID, status.RecipientID, status.Timestamp, status.Status)
}

func cloudEchoEventID(phoneNumberID string, message cloudWebhookMessage) string {
	if strings.TrimSpace(message.ID) != "" {
		return "echo:" + strings.TrimSpace(message.ID)
	}
	return cloudFallbackEventID("echo", phoneNumberID, message.From, message.To, message.Timestamp, message.Type)
}

func cloudFallbackEventID(kind string, parts ...string) string {
	hash := sha256.New()
	for _, part := range parts {
		_, _ = hash.Write([]byte(strconv.Itoa(len(part))))
		_, _ = hash.Write([]byte{':'})
		_, _ = hash.Write([]byte(part))
		_, _ = hash.Write([]byte{'|'})
	}
	return kind + ":" + hex.EncodeToString(hash.Sum(nil))
}

// System messages arrive on the messages subscription. Never treat an
// identity change as an inbound conversation, a lead or a new opt-in.
func (s *Server) cloudAddressChange(ctx context.Context, device *domain.Device, m cloudWebhookMessage) error {
	change := m.System
	if change == nil || (change.Type != "user_changed_number" && change.Type != "user_changed_user_id") {
		return nil
	}
	var previous, opaque, oldJID string
	if cloudUserID.MatchString(change.PreviousUserID) && change.PreviousUserID != change.UserID {
		previous = change.PreviousUserID
		opaque = opaqueCloudJID(device.AccountID, stringValueOrEmpty(device.WABAID), previous)
	}
	if old := cloudPhone(m.From); change.Type == "user_changed_number" && old != "" && old != cloudPhone(change.WAID) {
		oldJID = old + "@s.whatsapp.net"
	}
	if previous == "" && oldJID == "" {
		return nil
	}
	if err := s.cloudSync().RetireAddress(ctx, device.AccountID, device.ID, previous, opaque, oldJID, parseCloudTimestamp(m.Timestamp)); err != nil {
		return err
	}
	s.invalidateChatsCache(device.AccountID)
	if s.hub != nil {
		s.hub.BroadcastToAccountWithPermission(device.AccountID, domain.PermChats, ws.EventChatUpdate, map[string]any{"provider": domain.DeviceProviderWhatsAppCloudAPI, "device_id": device.ID, "cloud_address_retired": true})
	}
	return nil
}

func (s *Server) processCloudAPIMessage(ctx context.Context, device *domain.Device, contactName string, message cloudWebhookMessage) error {
	leadPolicy, leadPolicyErr := s.repos.Account.GetLeadPolicy(ctx, device.AccountID)
	jid, phone, err := s.cloudPeer(ctx, device, message.From, message.FromUserID)
	if err != nil {
		return err
	}
	if contactName == "" {
		contactName = defaultString(phone, "Contacto de WhatsApp")
	}
	chat, err := s.repos.Chat.GetOrCreateFromMessage(ctx, device.AccountID, device.ID, jid, contactName)
	if err != nil {
		return fmt.Errorf("failed to get/create chat: %w", err)
	}
	if chat.ContactID != nil {
		_ = s.repos.Contact.SyncToLead(ctx, &domain.Contact{ID: *chat.ContactID, AccountID: device.AccountID})
	}

	body, msgType, mediaMimetype, mediaFilename := cloudMessageBody(message)
	timestamp := parseCloudTimestamp(message.Timestamp)
	contactID := chat.ContactID
	if phone != "" {
		if err := s.repos.WhatsAppAPI.RecordInboundOptIn(ctx, device.AccountID, contactID, phone, "Mensaje iniciado por el contacto: "+message.ID, timestamp); err != nil {
			return fmt.Errorf("failed to record inbound opt-in: %w", err)
		}
	}
	provider := domain.DeviceProviderWhatsAppCloudAPI
	status := "received"
	dbMessage := &domain.Message{
		AccountID:     device.AccountID,
		DeviceID:      &device.ID,
		ChatID:        chat.ID,
		MessageID:     message.ID,
		FromJID:       strPtr(jid),
		FromName:      strPtr(contactName),
		Body:          strPtr(body),
		MessageType:   strPtr(msgType),
		MediaMimetype: mediaMimetype,
		MediaFilename: mediaFilename,
		IsFromMe:      false,
		Status:        &status,
		Provider:      &provider,
		Timestamp:     timestamp,
	}
	if message.Context != nil && message.Context.ID != "" {
		dbMessage.QuotedMessageID = &message.Context.ID
	}
	insertErr := s.repos.Message.Create(ctx, dbMessage)
	if err := insertErr; err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("failed to save message: %w", err)
	}
	if err := s.cloudSync().LinkMedia(ctx, dbMessage, cloudMediaID(message)); err != nil {
		return err
	}
	if insertErr == nil {
		_ = s.repos.Chat.UpdateLastMessage(ctx, device.AccountID, chat.ID, body, timestamp, true)
	}
	if err = s.repos.WhatsAppAPI.UpdateChatServiceWindow(ctx, chat.ID, provider, true, timestamp); err != nil {
		return fmt.Errorf("failed to update service window: %w", err)
	}
	if insertErr != nil {
		return nil
	}
	if msgType == domain.MessageTypeText && len(message.Contacts) == 0 && message.live && phone != "" && !dbMessage.IsRevoked && !strings.HasSuffix(jid, "@bsuid") {
		s.enqueueCloudAIBot(ctx, device, chat, dbMessage, message)
	}

	if leadPolicyErr == nil && leadPolicy.AllowsAutomaticEvent(leadPolicy.Version, timestamp) && contactID != nil {
		newLead := &domain.Lead{AccountID: device.AccountID, ContactID: contactID, JID: jid, Source: strPtr("whatsapp_api")}
		if pipelineID, stageID, err := s.repos.Pipeline.ResolveIncomingLeadDestination(ctx, device.AccountID); err == nil {
			newLead.PipelineID = pipelineID
			newLead.StageID = stageID
		}
		created, err := s.repos.Lead.EnsureAutomaticLead(ctx, newLead, leadPolicy.Version, timestamp)
		if err != nil {
			log.Print("[WhatsApp Cloud] Automatic opportunity skipped")
		}
		if created {
			s.invalidateLeadsCache(device.AccountID)
			s.broadcastLeadDelta(device.AccountID, "created", newLead)
		}
	}

	s.invalidateChatsCache(device.AccountID)
	if s.hub != nil {
		s.hub.BroadcastToAccountWithPermission(device.AccountID, domain.PermChats, ws.EventNewMessage, map[string]interface{}{
			"chat_id": chat.ID.String(),
			"message": dbMessage,
		})
		s.hub.BroadcastToAccountWithPermission(device.AccountID, domain.PermChats, ws.EventChatUpdate, map[string]interface{}{
			"chat_id": chat.ID.String(),
		})
	}
	return nil
}

func (s *Server) processCloudAPIMessageEcho(ctx context.Context, device *domain.Device, message cloudWebhookMessage) error {
	jid, phone, err := s.cloudPeer(ctx, device, message.To, message.ToUserID)
	if err != nil {
		return err
	}
	chat, err := s.repos.Chat.GetOrCreateFromMessage(ctx, device.AccountID, device.ID, jid, defaultString(phone, "Contacto de WhatsApp"))
	if err != nil {
		return fmt.Errorf("failed to get/create echo chat: %w", err)
	}
	body, msgType, mediaMimetype, mediaFilename := cloudMessageBody(message)
	timestamp := parseCloudTimestamp(message.Timestamp)
	provider := domain.DeviceProviderWhatsAppCloudAPI
	status := "sent"
	dbMessage := &domain.Message{
		AccountID:     device.AccountID,
		DeviceID:      &device.ID,
		ChatID:        chat.ID,
		MessageID:     message.ID,
		FromJID:       device.JID,
		FromName:      device.Name,
		Body:          strPtr(body),
		MessageType:   strPtr(msgType),
		MediaMimetype: mediaMimetype,
		MediaFilename: mediaFilename,
		IsFromMe:      true,
		IsRead:        true,
		Sender:        &domain.MessageSender{Origin: "whatsapp_external"},
		Status:        &status,
		Provider:      &provider,
		Timestamp:     timestamp,
	}
	if message.Context != nil && message.Context.ID != "" {
		dbMessage.QuotedMessageID = &message.Context.ID
	}
	dbMessage.AttentionThroughAt, dbMessage.AttentionThroughID, err = s.cloudSync().EchoBoundary(ctx, device.AccountID, device.ID, chat.ID, timestamp)
	if err != nil {
		return err
	}
	insertErr := s.repos.Message.Create(ctx, dbMessage)
	if err := insertErr; err != nil && err != pgx.ErrNoRows {
		return fmt.Errorf("failed to save echoed message: %w", err)
	}
	if err := s.cloudSync().LinkMedia(ctx, dbMessage, cloudMediaID(message)); err != nil {
		return err
	}
	if errors.Is(insertErr, pgx.ErrNoRows) {
		return nil
	}
	_ = s.repos.Chat.UpdateLastMessage(ctx, device.AccountID, chat.ID, body, timestamp, false)
	_ = s.repos.WhatsAppAPI.UpdateChatServiceWindow(ctx, chat.ID, provider, false, timestamp)
	s.invalidateChatCaches(device.AccountID, &chat.ID)
	if s.hub != nil {
		s.hub.BroadcastToAccountWithPermission(device.AccountID, domain.PermChats, ws.EventNewMessage, map[string]interface{}{
			"chat_id":    chat.ID.String(),
			"is_from_me": true,
			"message":    dbMessage,
		})
		s.hub.BroadcastToAccountWithPermission(device.AccountID, domain.PermChats, ws.EventChatUpdate, map[string]interface{}{"chat_id": chat.ID.String()})
	}
	return nil
}

// Never create a contact or a blank conversation for an orphan reaction.
func (s *Server) applyCloudReaction(ctx context.Context, d *domain.Device, m cloudWebhookMessage, out bool) error {
	if m.Reaction == nil || strings.TrimSpace(m.Reaction.MessageID) == "" {
		return errCloudNoPeer
	}
	phone, user := m.From, m.FromUserID
	if out {
		phone, user = m.To, m.ToUserID
	}
	jid, _, err := s.cloudPeer(ctx, d, phone, user)
	if err != nil {
		return err
	}
	chat, err := s.repos.Chat.FindByDeviceJID(ctx, d.AccountID, d.ID, jid)
	if err != nil {
		return err
	}
	if chat == nil {
		return repository.ErrCloudStaleMessage
	}
	if chat.AccountID != d.AccountID || chat.DeviceID == nil || *chat.DeviceID != d.ID || chat.JID != jid {
		return errCloudNoPeer
	}
	sender, name := jid, stringValueOrEmpty(chat.Name)
	if out {
		sender = defaultString(stringValueOrEmpty(d.JID), "cloud-device:"+d.ID.String())
		name = "Tú"
	}
	return s.processCloudAPIReaction(ctx, d, chat, m, sender, name, out)
}

func (s *Server) processCloudAPIReaction(ctx context.Context, device *domain.Device, chat *domain.Chat, message cloudWebhookMessage, senderJID, senderName string, isFromMe bool) error {
	if message.Reaction == nil || strings.TrimSpace(message.Reaction.MessageID) == "" {
		return errCloudNoPeer
	}
	emoji, valid := normalizeReactionEmoji(message.Reaction.Emoji)
	if !valid {
		return errCloudNoPeer
	}
	targetMessageID := strings.TrimSpace(message.Reaction.MessageID)
	target, err := s.services.Chat.GetMessageByID(ctx, chat.ID, targetMessageID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && target == nil) {
		return repository.ErrCloudStaleMessage
	}
	if err != nil {
		return err
	}
	if !messageBelongsToChatAccount(target, chat.ID, device.AccountID) || target.DeviceID == nil || *target.DeviceID != device.ID || target.IsRevoked {
		return errCloudNoPeer
	}
	timestamp := parseCloudTimestamp(message.Timestamp)
	changed := false
	if emoji == "" {
		changed, err = s.repos.Reaction.Delete(ctx, device.AccountID, chat.ID, targetMessageID, senderJID, timestamp)
	} else {
		changed, err = s.repos.Reaction.Upsert(ctx, &domain.MessageReaction{
			AccountID: device.AccountID, ChatID: chat.ID, TargetMessageID: targetMessageID,
			SenderJID: senderJID, SenderName: strPtr(senderName), Emoji: emoji,
			IsFromMe: isFromMe, Timestamp: timestamp,
		})
	}
	if err != nil {
		return fmt.Errorf("failed to persist cloud reaction: %w", err)
	}
	if !changed {
		return nil
	}
	s.invalidateMessagesCache(device.AccountID, &chat.ID)
	if s.hub != nil {
		s.hub.BroadcastToAccountWithPermission(device.AccountID, domain.PermChats, ws.EventMessageReaction, map[string]interface{}{
			"chat_id": chat.ID.String(), "target_message_id": targetMessageID,
			"sender_jid": senderJID, "sender_name": senderName, "emoji": emoji,
			"is_from_me": isFromMe, "removed": emoji == "", "timestamp": timestamp,
			"provider": domain.DeviceProviderWhatsAppCloudAPI,
		})
	}
	return nil
}

func (s *Server) handleWhatsAppAPIOverview(c *fiber.Ctx) error {
	accountID := c.Locals("account_id").(uuid.UUID)
	overview, err := s.repos.WhatsAppAPI.GetOverview(c.Context(), accountID)
	if err != nil {
		return mcpFail(c, 500, "No se pudo completar la operación de WhatsApp.")
	}
	return c.JSON(fiber.Map{"success": true, "overview": overview})
}

func (s *Server) handleListWhatsAppTemplates(c *fiber.Ctx) error {
	accountID := c.Locals("account_id").(uuid.UUID)
	templates, err := s.repos.WhatsAppAPI.ListTemplates(c.Context(), accountID)
	if err != nil {
		return mcpFail(c, 500, "No se pudo completar la operación de WhatsApp.")
	}
	if templates == nil {
		templates = []*domain.WhatsAppMessageTemplate{}
	}
	return c.JSON(fiber.Map{"success": true, "templates": templates})
}

func (s *Server) handleCreateWhatsAppTemplate(c *fiber.Ctx) error {
	accountID := c.Locals("account_id").(uuid.UUID)
	var req struct {
		DeviceID   *string     `json:"device_id"`
		Name       string      `json:"name"`
		Language   string      `json:"language"`
		Category   string      `json:"category"`
		Status     string      `json:"status"`
		Components interface{} `json:"components"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Invalid request"})
	}
	if req.Status != "" && req.Status != domain.WhatsAppTemplateStatusDraft {
		return mcpFail(c, 400, "Solo Meta puede aprobar una plantilla.")
	}
	if strings.TrimSpace(req.Name) == "" {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "name is required"})
	}
	deviceID, err := parseOptionalUUID(req.DeviceID)
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Invalid device_id"})
	}
	if deviceID != nil {
		device, err := s.services.Device.GetByID(c.Context(), *deviceID)
		if err != nil || device == nil || device.AccountID != accountID {
			return c.Status(404).JSON(fiber.Map{"success": false, "error": "Device not found"})
		}
	}
	components := marshalJSONDefault(req.Components, "[]")
	template := &domain.WhatsAppMessageTemplate{
		AccountID:  accountID,
		DeviceID:   deviceID,
		Name:       strings.TrimSpace(req.Name),
		Language:   defaultString(req.Language, "es"),
		Category:   defaultString(req.Category, "UTILITY"),
		Status:     defaultString(req.Status, domain.WhatsAppTemplateStatusDraft),
		Components: components,
	}
	if err := s.repos.WhatsAppAPI.CreateTemplate(c.Context(), template); err != nil {
		return mcpFail(c, 500, "No se pudo completar la operación de WhatsApp.")
	}
	return c.Status(201).JSON(fiber.Map{"success": true, "template": template})
}

func (s *Server) handleUpdateWhatsAppTemplate(c *fiber.Ctx) error {
	accountID := c.Locals("account_id").(uuid.UUID)
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Invalid template ID"})
	}
	existing, err := s.repos.WhatsAppAPI.GetTemplateByID(c.Context(), id, accountID)
	if err != nil || existing == nil {
		return c.Status(404).JSON(fiber.Map{"success": false, "error": "Template not found"})
	}
	if existing.MetaTemplateID != nil || existing.Status == "unknown" || existing.Status == "submitting" {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"success": false, "error": "Las plantillas sincronizadas solo se modifican en Meta"})
	}
	var req struct {
		DeviceID   *string     `json:"device_id"`
		Name       string      `json:"name"`
		Language   string      `json:"language"`
		Category   string      `json:"category"`
		Status     string      `json:"status"`
		Components interface{} `json:"components"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Invalid request"})
	}
	deviceID, err := parseOptionalUUID(req.DeviceID)
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Invalid device_id"})
	}
	if deviceID != nil {
		device, err := s.services.Device.GetByID(c.Context(), *deviceID)
		if err != nil || device == nil || device.AccountID != accountID {
			return c.Status(404).JSON(fiber.Map{"success": false, "error": "Device not found"})
		}
	}
	if req.Status != "" && req.Status != domain.WhatsAppTemplateStatusDraft {
		return mcpFail(c, 400, "Solo Meta puede aprobar una plantilla.")
	}
	existing.DeviceID = deviceID
	existing.Name = strings.TrimSpace(req.Name)
	existing.Language = defaultString(req.Language, existing.Language)
	existing.Category = defaultString(req.Category, existing.Category)
	existing.Status = domain.WhatsAppTemplateStatusDraft
	existing.Components = marshalJSONDefault(req.Components, string(existing.Components))
	if existing.Name == "" {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "name is required"})
	}
	if err := s.repos.WhatsAppAPI.UpdateTemplate(c.Context(), existing); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return mcpFail(c, 409, "La plantilla ha cambiado. Actualiza la lista.")
		}
		return mcpFail(c, 500, "No se pudo cambiar la plantilla.")
	}
	return c.JSON(fiber.Map{"success": true, "template": existing})
}

func (s *Server) handleDeleteWhatsAppTemplate(c *fiber.Ctx) error {
	accountID := c.Locals("account_id").(uuid.UUID)
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Invalid template ID"})
	}
	template, err := s.repos.WhatsAppAPI.GetTemplateByID(c.Context(), id, accountID)
	if err != nil || template == nil {
		return c.Status(404).JSON(fiber.Map{"success": false, "error": "Template not found"})
	}
	if template.MetaTemplateID != nil || template.Status == "unknown" || template.Status == "submitting" {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"success": false, "error": "Las plantillas sincronizadas solo se eliminan en Meta"})
	}
	if err := s.repos.WhatsAppAPI.DeleteTemplate(c.Context(), id, accountID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return mcpFail(c, 409, "La plantilla ha cambiado. Actualiza la lista.")
		}
		return mcpFail(c, 500, "No se pudo cambiar la plantilla.")
	}
	return c.JSON(fiber.Map{"success": true})
}

func (s *Server) handleListWhatsAppWebhookEvents(c *fiber.Ctx) error {
	accountID := c.Locals("account_id").(uuid.UUID)
	events, err := s.repos.WhatsAppAPI.ListWebhookEvents(c.Context(), accountID, c.QueryInt("limit", 50))
	if err != nil {
		return mcpFail(c, 500, "No se pudo completar la operación de WhatsApp.")
	}
	if events == nil {
		events = []*domain.WhatsAppWebhookEvent{}
	}
	return c.JSON(fiber.Map{"success": true, "events": events})
}

func (s *Server) handleListWhatsAppWindows(c *fiber.Ctx) error {
	accountID := c.Locals("account_id").(uuid.UUID)
	windows, err := s.repos.WhatsAppAPI.ListConversationWindows(c.Context(), accountID, c.QueryInt("limit", 50))
	if err != nil {
		return mcpFail(c, 500, "No se pudo completar la operación de WhatsApp.")
	}
	if windows == nil {
		windows = []*domain.WhatsAppConversationWindow{}
	}
	return c.JSON(fiber.Map{"success": true, "windows": windows})
}

func parseOptionalUUID(raw *string) (*uuid.UUID, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil, nil
	}
	id, err := uuid.Parse(strings.TrimSpace(*raw))
	if err != nil {
		return nil, err
	}
	return &id, nil
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return strings.TrimSpace(value)
}

func marshalJSONDefault(value interface{}, fallback string) json.RawMessage {
	if value == nil {
		return json.RawMessage(fallback)
	}
	raw, err := json.Marshal(value)
	if err != nil || string(raw) == "null" {
		return json.RawMessage(fallback)
	}
	return raw
}

func parseCloudTimestamp(value string) time.Time {
	if value == "" {
		return time.Now()
	}
	seconds, err := strconv.ParseInt(value, 10, 64)
	if err != nil || seconds <= 0 {
		return time.Now()
	}
	return time.Unix(seconds, 0)
}

func cloudMessageBody(message cloudWebhookMessage) (string, string, *string, *string) {
	msgType := message.Type
	if msgType == "" {
		msgType = domain.MessageTypeText
	}
	for _, detail := range message.Errors {
		if detail.Code == 131060 {
			return "Consulta este mensaje en la aplicación de WhatsApp Business.", "unsupported", nil, nil
		}
	}
	switch msgType {
	case "contacts":
		if len(message.Contacts) == 1 {
			card := message.Contacts[0]
			if card.Origin == "contact_request" && len(card.Phones) == 1 {
				if phone := cloudPhone(card.Phones[0].Phone); phone != "" {
					return "Número compartido · +" + phone, msgType, nil, nil
				}
			}
		}
		return "Contacto compartido. Consúltalo en WhatsApp Business.", msgType, nil, nil
	case "button", "interactive":
		var selection string
		if msgType == "button" && message.Button != nil {
			selection = message.Button.Text
		} else if reply := message.Interactive; msgType == "interactive" && reply != nil {
			switch {
			case reply.Type == "button_reply" && reply.Button != nil:
				selection = reply.Button.Title
			case reply.Type == "list_reply" && reply.List != nil:
				selection = reply.List.Title
			}
		}
		selection = strings.TrimSpace(selection)
		if selection != "" && utf8.RuneCountInString(selection) <= 256 && strings.IndexFunc(selection, func(r rune) bool {
			return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
		}) < 0 {
			return selection, msgType, nil, nil
		}
		return "Respuesta interactiva. Consúltala en WhatsApp Business.", msgType, nil, nil
	}
	var body string
	var mimetype *string
	var filename *string
	if message.Text != nil {
		body = message.Text.Body
	}
	if message.Image != nil {
		body = message.Image.Caption
		mimetype = strPtr(message.Image.MimeType)
	}
	if message.Video != nil {
		body = message.Video.Caption
		mimetype = strPtr(message.Video.MimeType)
	}
	if message.Document != nil {
		body = message.Document.Caption
		mimetype = strPtr(message.Document.MimeType)
		filename = strPtr(message.Document.Filename)
	}
	if message.Audio != nil {
		mimetype = strPtr(message.Audio.MimeType)
	}
	if message.Sticker != nil {
		mimetype = strPtr(message.Sticker.MimeType)
	}
	if body == "" && msgType != domain.MessageTypeText {
		body = fmt.Sprintf("[%s]", msgType)
	}
	return body, msgType, mimetype, filename
}
