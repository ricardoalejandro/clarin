package api

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/whatsapp"
)

func contactStatusError(c *fiber.Ctx, err error) error {
	code, key, message := fiber.StatusBadGateway, "contact_status_unavailable", "No se pudo consultar WhatsApp. Inténtalo de nuevo."
	switch {
	case errors.Is(err, whatsapp.ErrContactStatusGone):
		code, key, message = fiber.StatusGone, "contact_status_gone", "Este estado ya no está disponible."
	case errors.Is(err, whatsapp.ErrDeviceDisconnected):
		code, key, message = fiber.StatusConflict, "contact_status_disconnected", "Esta línea ya no está disponible."
	case errors.Is(err, whatsapp.ErrContactStatusBusy):
		code, key, message = fiber.StatusTooManyRequests, "contact_status_busy", "Espera un momento y vuelve a intentarlo."
	case errors.Is(err, context.DeadlineExceeded):
		code, key, message = fiber.StatusGatewayTimeout, "contact_status_timeout", "WhatsApp tardó en responder. Inténtalo de nuevo."
	}
	return c.Status(code).JSON(fiber.Map{"success": false, "code": key, "error": message})
}

func (s *Server) authorizeContactStatuses(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store, max-age=0")
	c.Set("Vary", "Cookie, Authorization")
	c.Set("X-Content-Type-Options", "nosniff")
	if s.cfg == nil || !s.cfg.WhatsAppStatusEnabled || !s.cfg.WhatsAppStatusSyncEnabled || s.pool == nil {
		return contactStatusError(c, whatsapp.ErrContactStatusGone)
	}
	claims, _ := c.Locals("claims").(*service.JWTClaims)
	if claims == nil || claims.AccountID == uuid.Nil || claims.UserID == uuid.Nil || claims.AccountID != c.Locals("account_id") || claims.UserID != c.Locals("user_id") ||
		claims.SessionID == "" || c.Get("X-Chat-Session-Scope") == "" || !manualScopeMatches(c, claims.AccountID, claims.UserID) {
		return c.Status(409).JSON(fiber.Map{"success": false, "code": "session_scope_changed", "error": "La sesión cambió. Vuelve a abrir el chat."})
	}
	deviceID, err := uuid.Parse(c.Query("device_id"))
	if err != nil || deviceID == uuid.Nil {
		return fiber.ErrBadRequest
	}
	device, err := s.requireDeviceForAccount(c.Context(), claims.AccountID, deviceID)
	if err != nil {
		return contactStatusError(c, whatsapp.ErrDeviceDisconnected)
	}
	s.applyDeviceRuntimePolicy(device)
	if !device.RuntimeCapabilities.CanViewContactStatuses {
		return contactStatusError(c, whatsapp.ErrDeviceDisconnected)
	}
	c.Locals("contact_status_device", deviceID)
	c.Locals("contact_status_can_reply", device.RuntimeCapabilities.CanReplyContactStatus)
	return c.Next()
}

func contactStatusChatIDs(query string) ([]uuid.UUID, error) {
	parts := strings.SplitN(query, ",", 101)
	if len(parts) > 100 {
		return nil, fiber.ErrBadRequest
	}
	ids := make([]uuid.UUID, len(parts))
	for i, v := range parts {
		id, err := uuid.Parse(v)
		if err != nil || id == uuid.Nil {
			return nil, fiber.ErrBadRequest
		}
		ids[i] = id
	}
	return ids, nil
}

func (s *Server) handleContactStatusList(c *fiber.Ctx) error {
	ids, err := contactStatusChatIDs(c.Query("chat_ids"))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), 5*time.Second)
	defer cancel()
	list, err := s.pool.ContactStatuses(ctx, c.Locals("account_id").(uuid.UUID), c.Locals("contact_status_device").(uuid.UUID), ids, uuid.Nil)
	if err != nil {
		return contactStatusError(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "statuses": list})
}

type contactStatusRef struct{ account, device, chat, id uuid.UUID }

func parseContactStatusRef(c *fiber.Ctx) (contactStatusRef, error) {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil || id == uuid.Nil {
		return contactStatusRef{}, fiber.ErrBadRequest
	}
	chat, err := uuid.Parse(c.Query("chat_id"))
	if err != nil || chat == uuid.Nil {
		return contactStatusRef{}, fiber.ErrBadRequest
	}
	return contactStatusRef{c.Locals("account_id").(uuid.UUID), c.Locals("contact_status_device").(uuid.UUID), chat, id}, nil
}

func (s *Server) handleContactStatus(c *fiber.Ctx) error {
	ref, err := parseContactStatusRef(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), 5*time.Second)
	defer cancel()
	statuses, err := s.pool.ContactStatuses(ctx, ref.account, ref.device, []uuid.UUID{ref.chat}, ref.id)
	if err != nil {
		return contactStatusError(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "status": statuses[0]})
}

func (s *Server) handleContactStatusMedia(c *fiber.Ctx) error {
	ref, err := parseContactStatusRef(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), 30*time.Second)
	defer cancel()
	data, mime, err := s.pool.ContactStatusMedia(ctx, ref.account, ref.device, ref.chat, ref.id)
	if err != nil {
		return contactStatusError(c, err)
	}
	c.Set("Content-Type", mime)
	return c.Send(data)
}

func (s *Server) handleContactStatusView(c *fiber.Ctx) error {
	ref, err := parseContactStatusRef(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), 8*time.Second)
	defer cancel()
	if err = s.pool.ViewContactStatus(ctx, ref.account, ref.device, ref.chat, ref.id); err != nil {
		return contactStatusError(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "viewed": true})
}

// The URL holds the opaque status handle. The immutable manual-send body
// and headers must refer to that same chat and line before claiming a send.
func (s *Server) validateContactStatusReply(c *fiber.Ctx) error {
	if c.Locals("contact_status_can_reply") != true {
		return c.Status(409).JSON(fiber.Map{"success": false, "code": "status_reply_unsupported", "error": "Esta línea no admite respuestas a estados."})
	}
	ref, err := parseContactStatusRef(c)
	if err != nil {
		return err
	}
	m, _ := c.Locals("manual_send").(*manualSend)
	if m == nil || !m.queued || m.account != ref.account || m.device != ref.device || m.chat != ref.chat ||
		m.revision == nil || (!strings.HasSuffix(m.recipient, "@s.whatsapp.net") && !strings.HasSuffix(m.recipient, "@lid")) {
		return fiber.ErrBadRequest
	}
	var req struct {
		Body string `json:"body"`
	}
	if c.BodyParser(&req) != nil || strings.TrimSpace(req.Body) == "" || utf8.RuneCountInString(req.Body) > 4096 || strings.ContainsRune(req.Body, 0) {
		return c.Status(422).JSON(fiber.Map{"success": false, "code": "invalid_status_reply", "error": "Escribe una respuesta de hasta 4096 caracteres."})
	}
	c.Locals("contact_status_ref", ref)
	c.Locals("contact_status_text", strings.TrimSpace(req.Body))
	return c.Next()
}

func (s *Server) handleContactStatusReply(c *fiber.Ctx) error {
	ref := c.Locals("contact_status_ref").(contactStatusRef)
	m := c.Locals("manual_send").(*manualSend)
	ctx, cancel := context.WithTimeout(c.Context(), 35*time.Second)
	defer cancel()
	if err := s.ensureOutboundContactAllowed(ctx, ref.account, m.recipient); err != nil {
		if rejection, ok := err.(*fiber.Error); ok {
			return c.Status(rejection.Code).JSON(fiber.Map{"success": false, "code": "do_not_contact", "error": rejection.Message})
		}
		return fiber.ErrInternalServerError
	}
	message, err := s.pool.ReplyContactStatus(ctx, ref.account, ref.device, ref.chat, ref.id, c.Locals("contact_status_text").(string))
	if err != nil {
		if errors.Is(err, whatsapp.ErrOutboundSuppressed) {
			return c.Status(409).JSON(fiber.Map{"success": false, "code": "do_not_contact", "error": "Este contacto está marcado como No contactar."})
		}
		// The manual-send ledger owns uncertain results after handoff.
		return contactStatusError(c, err)
	}
	s.invalidateChatCaches(ref.account, &ref.chat)
	return manualSendSuccess(c, message)
}
