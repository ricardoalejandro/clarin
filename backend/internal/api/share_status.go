package api

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/storage"
)

// A status has a new audience. Only a confirmed, unrestricted original on
// this line may seed the editor. Never resolve a retired line or a quote.
type statusSource struct {
	account, device, chat, message, operation, actor uuid.UUID
	login                                            string
	revision                                         int64
	kind, session, fingerprint, key                  string
}

var errStatusSourceChanged = errors.New("El mensaje o la línea cambiaron. Vuelve a abrir el mensaje para compartirlo.")

func (r statusSource) permits(m *domain.Message) bool {
	if m == nil || m.ID != r.message || m.AccountID != r.account || m.ChatID != r.chat || m.DeviceID == nil || *m.DeviceID != r.device ||
		m.IsViewOnce || m.IsRevoked || m.MediaDeleted || m.MediaRecoverable || m.MediaUnavailableReason != "" ||
		m.Forwarding.Normalize().State != domain.ForwardingNotForwarded || m.MCPHideAfter != nil ||
		(m.Status != nil && (*m.Status == "sending" || *m.Status == "failed")) ||
		(m.Provider != nil && *m.Provider != "" && *m.Provider != domain.DeviceProviderWhatsAppWeb) {
		return false
	}
	if limits := domain.EffectiveMessageSharingLimits(m); limits.MaxGroups != 5 || limits.MaxChats != 5 {
		return false
	}
	kind := "text"
	if m.MessageType != nil {
		kind = *m.MessageType
	}
	if kind != r.kind {
		return false
	}
	switch kind {
	case "text":
		return m.Body != nil && strings.TrimSpace(*m.Body) != "" && (m.MediaURL == nil || *m.MediaURL == "")
	case "image", "video":
		return m.MediaURL != nil && strings.TrimSpace(*m.MediaURL) != ""
	}
	return false
}

// Recheck the exact displayed source after preparations too. In particular,
// clearing a protected field in a browser cannot grant a new entitlement.
func (s *Server) checkStatusSource(ctx context.Context, r statusSource) (*domain.Message, error) {
	chat, err := s.repos.Chat.GetByID(ctx, r.chat)
	if err != nil || chat == nil || chat.ID != r.chat || !preparedChatMatches(chat, r.account, r.device, chat.JID, r.revision) ||
		(domain.IsGroupJID(chat.JID) && !s.pool.GroupsEnabledForAccount(r.account)) {
		return nil, errStatusSourceChanged
	}
	m, err := s.repos.Message.GetVisibleByReference(ctx, r.account, r.chat, r.message.String())
	if err != nil || !r.permits(m) || (r.fingerprint != "" && domain.MessageForwardFingerprint(m) != r.fingerprint) {
		return nil, errStatusSourceChanged
	}
	ok, err := s.repos.Message.MessageDeviceAllowed(ctx, r.account, r.chat, r.device, m)
	if err != nil || !ok {
		return nil, errStatusSourceChanged
	}
	var persistent bool
	err = s.repos.DB().QueryRow(ctx, `SELECT EXISTS(SELECT FROM messages WHERE account_id=$1 AND id=$2 AND device_id=$3 AND mcp_hide_after IS NULL)`, r.account, r.message, r.device).Scan(&persistent)
	if err != nil || !persistent {
		return nil, errStatusSourceChanged
	}
	return m, nil
}

func (s *Server) prepareStatusSource(c *fiber.Ctx, account, device uuid.UUID, kind string) (*statusSource, error) {
	claims, _ := c.Locals("claims").(*service.JWTClaims)
	if claims == nil || claims.AccountID != account || claims.UserID != c.Locals("user_id") || claims.SessionID == "" {
		return nil, errStatusSourceChanged
	}
	r := &statusSource{account: account, device: device, kind: kind, actor: claims.UserID, login: claims.SessionID}
	var err error
	if r.chat, err = uuid.Parse(c.FormValue("source_chat_id")); err != nil || r.chat == uuid.Nil {
		return nil, errStatusSourceChanged
	}
	if r.message, err = uuid.Parse(c.FormValue("source_message_id")); err != nil || r.message == uuid.Nil {
		return nil, errStatusSourceChanged
	}
	if r.revision, err = strconv.ParseInt(c.FormValue("source_revision"), 10, 64); err != nil || r.revision < 0 {
		return nil, errStatusSourceChanged
	}
	op, err := uuid.Parse(c.FormValue("operation_id"))
	actor, ok := c.Locals("user_id").(uuid.UUID)
	if err != nil || op == uuid.Nil || !ok || actor == uuid.Nil || s.pool == nil {
		return nil, errStatusSourceChanged
	}
	// The existing status PK doubles as a one-shot claim. A repeated HTTP
	// submission cannot publish again, even on two different server workers.
	r.operation = uuid.NewSHA1(account, []byte("share-status/"+actor.String()+"/"+op.String()))
	r.session, err = s.pool.DeviceIdentitySession(c.Context(), account, device)
	if err != nil || r.session == "" {
		return nil, errStatusSourceChanged
	}
	m, err := s.checkStatusSource(c.Context(), *r)
	if err != nil {
		return nil, err
	}
	if statusLineBreaks(stringValueOrEmpty(m.Body)) != statusLineBreaks(c.FormValue("source_body")) {
		return nil, errStatusSourceChanged
	}
	r.fingerprint = domain.MessageForwardFingerprint(m)
	if kind != "text" {
		key, ok := s.ordinaryObjectKeyFromURL(*m.MediaURL)
		if !ok || !strings.HasPrefix(key, account.String()+"/") || storage.IsProtectedMediaObjectKey(key) || storage.MediaProxyURL(key) != c.FormValue("source_media") {
			return nil, errStatusSourceChanged
		}
		r.key = key
	}
	return r, nil
}

// FormData uses CRLF on the wire, even if the message uses LF. Keep the
// stored body untouched for the second fingerprint check before sending.
func statusLineBreaks(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
}

func statusShareActorMatches(c *fiber.Ctx, account uuid.UUID) bool {
	user, ok := c.Locals("user_id").(uuid.UUID)
	return ok && account != uuid.Nil && user != uuid.Nil && c.Get("X-Chat-Session-Scope") != "" && manualScopeMatches(c, account, user)
}

func statusShareAlreadySubmitted(c *fiber.Ctx) error {
	return c.Status(fiber.StatusAccepted).JSON(fiber.Map{"success": false, "code": "status_already_submitted", "error": "Ya se recibió esta solicitud. Revisa Mis estados."})
}

// Final authorization happens after the upload and immediately before the
// provider send. Never keep a Fiber request or a mutable claims pointer here.
func (s *Server) reauthorizeStatusShare(ctx context.Context, r statusSource) error {
	if err := s.services.Auth.ValidateSessionReadOnly(ctx, r.login, r.actor, r.account); err != nil {
		return fiber.ErrUnauthorized
	}
	current := &service.JWTClaims{UserID: r.actor, AccountID: r.account}
	if err := s.hydrateAccountScopedClaims(ctx, current); err != nil || !hasModulePermission(current.Permissions, domain.PermChats) {
		return fiber.ErrForbidden
	}
	if _, err := s.requireManualDeviceForAccount(ctx, r.account, r.device); err != nil {
		return errStatusSourceChanged
	}
	_, err := s.checkStatusSource(ctx, r)
	return err
}
