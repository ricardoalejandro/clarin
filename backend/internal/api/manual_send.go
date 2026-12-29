package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/ws"
)

// A browser can switch accounts in another tab while media is being prepared.
// Headers are assertions about the original composer, never credentials.
type manualSend struct {
	account, user, device, chat uuid.UUID
	session, recipient          string
	revision                    *int64
	queued                      bool
	stanza                      string
	target                      *domain.Chat
	botProblem                  *cloudSendProblem
}

func manualScopeMatches(c *fiber.Ctx, account, user uuid.UUID) bool {
	a, u, scope := c.Get("X-Chat-Account-ID"), c.Get("X-Chat-User-ID"), c.Get("X-Chat-Session-Scope")
	if a == "" && u == "" && scope == "" {
		return true // legacy single-message clients
	}
	session, ok := c.Locals("auth_session").(service.AuthSessionSnapshot)
	return a == account.String() && u == user.String() && (scope == "" ||
		(ok && session.AccountID == account && session.Scope == scope))
}

func (s *Server) prepareManualSend(c *fiber.Ctx) error {
	claims, ok := c.Locals("claims").(*service.JWTClaims)
	if !ok || claims == nil || claims.SessionID == "" || claims.UserID == uuid.Nil || claims.AccountID == uuid.Nil {
		return fiber.ErrUnauthorized
	}
	if !manualScopeMatches(c, claims.AccountID, claims.UserID) {
		return c.Status(409).JSON(fiber.Map{"success": false, "code": "session_scope_changed", "error": "Cambió la sesión. Revisa la cuenta antes de enviar."})
	}
	var req struct {
		DeviceID  uuid.UUID `json:"device_id"`
		ChatID    string    `json:"chat_id"`
		To        string    `json:"to"`
		Operation string    `json:"client_operation_id"`
	}
	if c.BodyParser(&req) != nil || req.DeviceID == uuid.Nil || req.To == "" {
		return fiber.ErrBadRequest
	}
	m := &manualSend{account: claims.AccountID, user: claims.UserID, session: claims.SessionID, device: req.DeviceID, recipient: req.To, queued: c.Get("X-Chat-Account-ID") != ""}
	if req.ChatID != "" {
		id, err := uuid.Parse(req.ChatID)
		if err != nil || id == uuid.Nil {
			return fiber.ErrBadRequest
		}
		m.chat = id
	}
	if m.queued && (m.chat == uuid.Nil || req.Operation == "") {
		return fiber.ErrBadRequest
	}
	if c.Get("X-Chat-ID") != "" || c.Get("X-Chat-Binding-Revision") != "" {
		id, err := uuid.Parse(c.Get("X-Chat-ID"))
		revision, revErr := strconv.ParseInt(c.Get("X-Chat-Binding-Revision"), 10, 64)
		if err != nil || id == uuid.Nil || (m.chat != uuid.Nil && m.chat != id) || revErr != nil || revision < 0 {
			return c.Status(409).JSON(fiber.Map{"success": false, "code": "chat_binding_changed", "error": (&chatBindingError{}).Error()})
		}
		m.chat, m.revision = id, &revision
	}
	c.Locals("manual_send", m)
	return c.Next()
}

func manualRequestDigest(c *fiber.Ctx, payloadDigest string) string {
	// Include the immutable binding even though it travels outside the body.
	h := sha256.Sum256([]byte(payloadDigest + ":" + c.Get("X-Chat-ID") + ":" + c.Get("X-Chat-Binding-Revision") + ":" + c.Get("X-Chat-Session-Scope")))
	return "manual:v1:" + hex.EncodeToString(h[:])
}

// Recordings require the scoped, idempotent Chats queue. Never turn a remote
// URL, a quick reply or a different account's object into a voice note.
func (s *Server) manualVoiceNoteURL(c *fiber.Ctx, accountID uuid.UUID, kind, raw string) (string, bool) {
	m, _ := c.Locals("manual_send").(*manualSend)
	actor, ok := domain.MessageSendContextFrom(c.Context())
	if !ok || m == nil || !m.queued || c.Get("X-Chat-Session-Scope") == "" || kind != domain.MessageTypeAudio ||
		m.account != accountID || actor.AccountID != accountID || m.chat == uuid.Nil || actor.ChatID != m.chat ||
		actor.Sender.Origin != "manual" || actor.OperationID == nil || *actor.OperationID == uuid.Nil {
		return "", false
	}
	key, stored := s.ordinaryObjectKeyFromURL(raw)
	if owner, valid := ordinaryMediaKeyAccount(key); !stored || !valid || owner != accountID {
		return "", false
	}
	return mediaProxyURLFromObjectKey(key), true
}

// Called after the idempotency claim. A replay confirmed from the ledger
// never depends on the device still being online.
func (s *Server) authorizeManualSend(c *fiber.Ctx) error {
	m, _ := c.Locals("manual_send").(*manualSend)
	send, ok := domain.MessageSendContextFrom(c.Context())
	if !ok || m == nil || send.AccountID != m.account || send.Sender.UserID == nil || *send.Sender.UserID != m.user ||
		(m.queued && send.OperationID == nil) {
		return fiber.ErrUnauthorized
	}
	if m.chat != uuid.Nil && send.ChatID != m.chat {
		return &chatBindingError{}
	}
	if send.ChatID != uuid.Nil {
		chat := m.target
		if chat == nil || chat.ID != send.ChatID || chat.AccountID != m.account || chat.DeviceID == nil || *chat.DeviceID != m.device ||
			chat.BindingState == "pending" || chat.BindingState == "conflict" ||
			(m.revision != nil && !preparedChatMatches(chat, m.account, m.device, m.recipient, *m.revision)) ||
			(m.queued && (chat.JID != m.recipient || (chat.BindingRevision > 0 && m.revision == nil))) {
			return &chatBindingError{}
		}
		send.BindingRevision = &chat.BindingRevision
	}
	if _, err := s.requireManualDeviceForAccount(c.Context(), m.account, m.device); err != nil {
		if e, ok := err.(*fiber.Error); ok {
			return e
		}
		return fiber.ErrInternalServerError
	}
	fingerprint, err := s.pool.DeviceIdentitySession(c.Context(), m.account, m.device)
	if err != nil || fingerprint == "" {
		return c.Status(409).JSON(fiber.Map{"success": false, "code": "device_unavailable", "error": "La línea no está conectada. Revisa el dispositivo antes de enviar."})
	}
	send.DeviceSessionFingerprint = fingerprint
	send.BeforeProviderSend = func(ctx context.Context) error {
		if err := s.services.Auth.ValidateSessionReadOnly(ctx, m.session, m.user, m.account); err != nil {
			return fiber.ErrUnauthorized
		}
		current := &service.JWTClaims{UserID: m.user, AccountID: m.account}
		if err := s.hydrateAccountScopedClaims(ctx, current); err != nil || !hasModulePermission(current.Permissions, domain.PermChats) {
			return fiber.ErrForbidden
		}
		if _, err := s.requireManualDeviceForAccount(ctx, m.account, m.device); err != nil {
			return repository.ErrChatBindingChanged
		}
		return nil
	}
	if send.OperationID != nil && s.hub != nil {
		send.OnPersisted = func(message *domain.Message) {
			if ack := m.ack(*send.OperationID, message); ack != nil {
				s.hub.TryBroadcast(ack)
			}
		}
	}
	// A deployment without the shared cipher cannot start a bot worker.
	// Preserve its existing QR path without extra requests to PostgreSQL.
	if s.cfg != nil && s.cfg.WhatsAppCloudTokenEncryptionKey != "" {
		m.protectManualTurn(&send, s.noteAIBotManualSend)
	}
	c.Context().SetUserValue(domain.MessageSendContextKey, send)
	err = c.Next()
	if m.botProblem != nil {
		// The provider was never called. Even when an audio or file service
		// wrapped the error, this attempt is safe for a deliberate retry.
		return m.botProblem.respond(c)
	}
	return err
}

// For private Chats, take the same turn as a Cloud operator. This runs once
// after uploads, immediately before recording the stanza. The earlier
// BeforeProviderSend checks can also run while preparing or retrying media.
func (m *manualSend) protectManualTurn(send *domain.MessageSendContext, reserve func(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error) {
	if m.target == nil || send.ChatID == uuid.Nil || send.ChatID != m.target.ID {
		return
	}
	phone, direct := strings.CutSuffix(m.target.JID, "@s.whatsapp.net")
	if !direct || !domain.ValidAIBotPhone(phone) {
		return
	}
	record, chat := send.RecordProviderAttempt, send.ChatID
	send.RecordProviderAttempt = func(ctx context.Context, device uuid.UUID, stanza string) error {
		if device != m.device || stanza == "" || m.stanza != "" {
			return &chatBindingError{}
		}
		if err := reserve(ctx, m.account, device, chat); err != nil {
			m.botProblem = cloudManualReservationProblem(err)
			return repository.ErrAIBotControl
		}
		if record != nil {
			return record(ctx, device, stanza)
		}
		return nil
	}
}

func (s *Server) handleManualSendOutcome(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	account, user := c.Locals("account_id").(uuid.UUID), c.Locals("user_id").(uuid.UUID)
	id, err := uuid.Parse(c.Params("id"))
	if err != nil || id == uuid.Nil {
		return fiber.ErrBadRequest
	}
	if !manualScopeMatches(c, account, user) {
		return fiber.ErrNotFound
	}
	state, message, err := s.repos.Message.ManualSendOutcome(c.Context(), account, user, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return fiber.ErrNotFound
	}
	if err != nil {
		return fiber.ErrInternalServerError
	}
	result := fiber.Map{"success": true, "operation_id": id, "state": state}
	if message != nil {
		result["message"] = message
	}
	return c.JSON(result)
}

// Emit only IDs and only to the sender. General message events remain free of
// operation IDs. Missing the hint is safe: the read-only endpoint is canonical.
func (m *manualSend) ack(operation uuid.UUID, message *domain.Message) *ws.Message {
	if message == nil || !message.IsFromMe || message.ID == uuid.Nil || message.DeviceID == nil ||
		m.account != message.AccountID || m.device != *message.DeviceID || m.stanza == "" || m.stanza != message.MessageID ||
		(m.chat != uuid.Nil && m.chat != message.ChatID) || message.SendOperationID == nil || *message.SendOperationID != operation ||
		message.Sender == nil || message.Sender.UserID == nil || *message.Sender.UserID != m.user {
		return nil
	}
	return &ws.Message{
		Event: ws.EventMessageSendAck, AccountID: m.account.String(), DeviceID: m.device.String(),
		RequiredPermission: domain.PermChats, TargetUserIDs: []uuid.UUID{m.user},
		Data: fiber.Map{"operation_id": operation, "account_id": m.account, "user_id": m.user, "chat_id": message.ChatID,
			"device_id": m.device, "id": message.ID, "message_id": message.MessageID},
	}
}

// Queued files use the ordinary authenticated upload endpoint. Check the
// captured actor before accepting the file, even if another tab logged in.
func (s *Server) verifyManualUploadActor(c *fiber.Ctx) error {
	if c.Get("X-Chat-Account-ID") == "" && c.Get("X-Chat-User-ID") == "" && c.Get("X-Chat-Session-Scope") == "" {
		return c.Next()
	}
	claims, ok := c.Locals("claims").(*service.JWTClaims)
	if !ok || claims == nil || !manualScopeMatches(c, claims.AccountID, claims.UserID) {
		return c.Status(409).JSON(fiber.Map{"success": false, "code": "session_scope_changed", "error": "Cambió la sesión. Vuelve a preparar el archivo."})
	}
	return s.requirePermission(domain.PermChats)(c)
}

func manualSendSuccess(c *fiber.Ctx, message *domain.Message) error {
	result := fiber.Map{"success": true, "message": message}
	if send, ok := domain.MessageSendContextFrom(c.Context()); ok && send.OperationID != nil {
		if m, _ := c.Locals("manual_send").(*manualSend); m != nil && m.queued && m.ack(*send.OperationID, message) == nil {
			return c.Status(409).JSON(fiber.Map{"success": false, "code": "send_outcome_pending", "error": "No se pudo confirmar el mensaje."})
		}
		result["operation_id"] = *send.OperationID
	}
	return c.JSON(result)
}
