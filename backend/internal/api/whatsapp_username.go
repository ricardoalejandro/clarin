package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/whatsapp"
	"github.com/naperu/clarin/internal/ws"
)

type usernameRequest struct {
	Device   uuid.UUID  `json:"device_id"`
	Contact  *uuid.UUID `json:"contact_id"`
	Username string     `json:"username"`
	Key      string     `json:"key"`
	Proof    string     `json:"proof"`
	Expires  int64      `json:"expires"`
}

// The web client never supplies a transport address. A result is only good
// for this operator, session, line and (optionally) explicitly selected record.
func (r usernameRequest) proof(secret string, account, actor uuid.UUID, match whatsapp.UsernameMatch) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "wa-username-v1|%s|%s|%s|%v|%s|%s|%s|%d", account, actor, r.Device, r.Contact, match.Session, match.LID.String(), strings.ToLower(r.Username), r.Expires)
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) handleResolveUsername(c *fiber.Ctx) error { return s.usernameAction(c, false) }
func (s *Server) handleOpenUsername(c *fiber.Ctx) error    { return s.usernameAction(c, true) }

func (s *Server) usernameAction(c *fiber.Ctx, open bool) error {
	c.Set("Cache-Control", "no-store")
	account := c.Locals("account_id").(uuid.UUID)
	actor := c.Locals("user_id").(uuid.UUID)
	fail := func(status int, code, msg string) error {
		return c.Status(status).JSON(fiber.Map{"success": false, "code": code, "error": msg})
	}
	var r usernameRequest
	if len(c.Body()) > 1024 || c.BodyParser(&r) != nil || r.Device == uuid.Nil || !whatsapp.ValidUsernameKey(r.Key) {
		return fail(400, "invalid_request", "Revisa el usuario, la línea y la clave de contacto.")
	}
	handle, err := domain.NormalizeWhatsAppUsername(r.Username)
	if err != nil {
		return fail(400, "invalid_username", err.Error())
	}
	r.Username = handle
	if r.Contact != nil && !s.contactAvatarCallerHasPermission(c, domain.PermContacts) {
		return fail(403, "forbidden", "Se requiere acceso a Contactos.")
	}
	conflict := func() error {
		return fail(409, "lookup_changed", "La identidad o la sesión ha cambiado. Vuelve a buscar el usuario.")
	}
	if open && (len(r.Proof) != 64 || r.Expires <= time.Now().Unix() || r.Expires > time.Now().Add(90*time.Second).Unix()) {
		return conflict()
	}
	if r.Contact != nil {
		err := s.repos.Chat.CheckUsernameContact(c.Context(), account, *r.Contact, handle)
		switch {
		case errors.Is(err, repository.ErrUsernameContactBlocked):
			return fail(409, "do_not_contact", "Este contacto está marcado como No contactar.")
		case errors.Is(err, repository.ErrContactIdentityConflict):
			return fail(409, "contact_conflict", "La ficha cambió o no admite este vínculo. Actualiza el contacto antes de continuar.")
		case err != nil:
			return fail(500, "contact_error", "No se pudo verificar la ficha del contacto.")
		}
	}
	device, err := s.requireManualDeviceForAccount(c.Context(), account, r.Device)
	if err != nil || getDeviceProvider(device) != domain.DeviceProviderWhatsAppWeb || s.pool == nil {
		return fail(409, "device_unavailable", "Elige una línea de WhatsApp Web conectada.")
	}
	limits := []abuseLimit{
		{Key: "abuse:username:device:" + r.Device.String(), Max: 24, Window: time.Minute},
		{Key: "abuse:username:actor:" + account.String() + ":" + actor.String(), Max: 120, Window: time.Hour},
	}
	if r.Key != "" {
		limits = append(limits, abuseLimit{Key: "abuse:username:key:" + r.Device.String(), Max: 6, Window: time.Minute})
	}
	if err = s.checkAbuseLimits(c, "username_rate_limited", r.Device.String(), limits); err != nil {
		return err
	}
	match, err := s.pool.LookupUsername(c.Context(), account, r.Device, handle, r.Key)
	if err != nil {
		switch {
		case errors.Is(err, whatsapp.ErrUsernameNotFound):
			return fail(404, "username_not_found", "WhatsApp no encontró este usuario.")
		case errors.Is(err, whatsapp.ErrUsernameKey):
			if r.Key != "" {
				return fail(422, "username_key", "WhatsApp no confirmó la identidad con esta clave. Compruébala con el contacto.")
			}
			return fail(422, "username_key", "WhatsApp no confirmó la identidad. Es posible que este usuario requiera una clave de contacto.")
		case errors.Is(err, whatsapp.ErrUsernameLimit):
			return fail(429, "username_limited", "WhatsApp limitó las consultas. Intenta más tarde.")
		default:
			return fail(503, "username_unavailable", "Esta línea no pudo consultar usuarios en WhatsApp. Intenta más tarde.")
		}
	}
	if !open {
		r.Expires = time.Now().Add(90 * time.Second).Unix()
		return c.JSON(fiber.Map{"success": true, "username": handle, "expires": r.Expires, "proof": r.proof(s.cfg.JWTSecret, account, actor, match)})
	}
	if r.Expires <= time.Now().Unix() || !hmac.Equal([]byte(r.Proof), []byte(r.proof(s.cfg.JWTSecret, account, actor, match))) {
		return conflict()
	}
	if err = s.ensureOutboundContactAllowed(c.Context(), account, match.LID.String()); err != nil {
		return err
	}
	if err = s.pool.RecordOpenedUsername(c.Context(), account, r.Device, match, handle); err != nil {
		return conflict()
	}
	chat, err := s.repos.Chat.OpenUsernameChat(c.Context(), account, r.Device, match.LID.String(), match.Session, handle, r.Contact)
	if errors.Is(err, repository.ErrWhatsAppIdentitySessionChanged) {
		return conflict()
	}
	if errors.Is(err, repository.ErrUsernameContactBlocked) {
		return fail(409, "do_not_contact", "Este contacto está marcado como No contactar.")
	}
	if errors.Is(err, repository.ErrChatContactConflict) || errors.Is(err, repository.ErrContactIdentityConflict) {
		return fail(409, "contact_conflict", "Hay otra ficha o línea vinculada a esta conversación. Revísala en Chats.")
	}
	if err != nil {
		return fail(500, "chat_error", "No se pudo abrir la conversación.")
	}
	s.invalidateContactTreeCaches(account)
	s.invalidateChatsCache(account)
	if s.hub != nil {
		s.hub.BroadcastToAccountWithPermission(account, domain.PermChats, ws.EventChatUpdate, fiber.Map{
			"action": "updated", "chat_id": chat.ID, "device_id": r.Device, "contact_id": chat.ContactID,
		})
	}
	return c.JSON(fiber.Map{"success": true, "chat_id": chat.ID})
}

type usernameTargets map[uuid.UUID][]*domain.WhatsAppHandle

func (t usernameTargets) leads(rows []*domain.Lead) {
	for _, row := range rows {
		if row != nil && row.ContactID != nil {
			t[*row.ContactID] = append(t[*row.ContactID], &row.WhatsAppHandle)
		}
	}
}
func (t usernameTargets) participants(rows []*domain.EventParticipant) {
	for _, row := range rows {
		if row != nil && row.ContactID != nil {
			t[*row.ContactID] = append(t[*row.ContactID], &row.WhatsAppHandle)
		}
	}
}
func (s *Server) loadUsernames(c *fiber.Ctx, t usernameTargets) error {
	if err := s.repos.ContactProfile.LoadUsernames(c.Context(), c.Locals("account_id").(uuid.UUID), t); err != nil {
		return fiber.NewError(500, "No se pudieron leer los usuarios de WhatsApp.")
	}
	return nil
}
