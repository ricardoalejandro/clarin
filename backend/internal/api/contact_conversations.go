package api

import (
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

// The selected chat ID is the destination. Do not select by device ID alone:
// one Contact may have multiple conversations on the same line.
type contactChatOption struct {
	ID           string                            `json:"id"`
	Name         *string                           `json:"name,omitempty"`
	Phone        *string                           `json:"phone,omitempty"`
	Status       *string                           `json:"status,omitempty"`
	Provider     string                            `json:"provider"`
	Capabilities *domain.DeviceRuntimeCapabilities `json:"runtime_capabilities,omitempty"`
	ExistingChat *domain.Chat                      `json:"existing_chat,omitempty"`
	HistoryOnly  bool                              `json:"history_only,omitempty"`
}

func contactChatOptions(chats []*domain.Chat, devices []*domain.Device, allowNew bool) []contactChatOption {
	web := make(map[uuid.UUID]*domain.Device)
	for _, d := range devices {
		if getDeviceProvider(d) == domain.DeviceProviderWhatsAppWeb && d.Deletion == nil {
			web[d.ID] = d
		}
	}
	option := func(d *domain.Device) contactChatOption {
		return contactChatOption{ID: d.ID.String(), Name: d.Name, Phone: d.Phone, Status: d.Status,
			Provider: domain.DeviceProviderWhatsAppWeb, Capabilities: d.RuntimeCapabilities}
	}
	used := make(map[uuid.UUID]bool)
	options := make([]contactChatOption, 0, len(chats))
	for _, chat := range chats {
		entry := contactChatOption{Provider: domain.DeviceProviderWhatsAppWeb, HistoryOnly: true}
		if chat.DeviceID != nil {
			used[*chat.DeviceID] = true
			if d := web[*chat.DeviceID]; d != nil {
				entry = option(d)
				entry.HistoryOnly = !deviceCanSendManual(d) || chat.BindingState != "verified_continuity"
			}
		}
		entry.ExistingChat = chat
		options = append(options, entry)
	}
	if allowNew {
		for _, d := range devices {
			if !used[d.ID] && web[d.ID] != nil && deviceCanSendManual(d) && d.RuntimeCapabilities != nil &&
				d.RuntimeCapabilities.CanStartChat && d.RuntimeCapabilities.CanCheckWhatsApp {
				options = append(options, option(d))
			}
		}
	}
	return options
}

func (s *Server) resolveContactConversations(c *fiber.Ctx, accountID uuid.UUID, rawID, phone string) (bool, error) {
	contactID, err := uuid.Parse(rawID)
	if err != nil {
		return true, c.Status(400).JSON(fiber.Map{"success": false, "error": "Contacto inválido", "code": "invalid_contact_id"})
	}
	contact, err := s.services.Contact.GetByIDForAccount(c.Context(), accountID, contactID)
	if err != nil {
		return true, c.Status(500).JSON(fiber.Map{"success": false, "error": "No se pudo comprobar el contacto."})
	}
	if contact == nil || contact.IsGroup {
		return true, c.Status(404).JSON(fiber.Map{"success": false, "error": "Contacto no encontrado", "code": "contact_not_found"})
	}
	chats, err := s.repos.Chat.ContactWebConversations(c.Context(), accountID, contactID)
	if err != nil {
		return true, c.Status(500).JSON(fiber.Map{"success": false, "error": "No se pudieron consultar las conversaciones del contacto."})
	}
	if len(chats) == 0 {
		if validWhatsAppPhone(phone) {
			return false, nil // Preserve number validation and sender confirmation for new chats.
		}
		notice := "Aún no hay una conversación vinculada. Registra un teléfono o un usuario de WhatsApp en la ficha."
		if contact.DoNotContact {
			notice = "Este contacto está marcado como No contactar."
		} else if !s.contactAvatarCallerHasPermission(c, domain.PermContacts) {
			notice = "No hay una conversación vinculada. Para vincular un usuario de WhatsApp necesitas permiso de Contactos."
		}
		return true, c.JSON(fiber.Map{"success": true, "contact_id": contactID, "devices": []contactChatOption{},
			"mode": "no_device", "notice": notice})
	}
	devices, err := s.services.Device.GetByAccountID(c.Context(), accountID)
	if err != nil {
		return true, c.Status(500).JSON(fiber.Map{"success": false, "error": "No se pudieron comprobar las líneas de WhatsApp."})
	}
	for _, d := range devices {
		s.applyDeviceRuntimePolicy(d)
	}
	allowNew := validWhatsAppPhone(phone) && contact.Phone != nil && normalizeWhatsAppPhone(*contact.Phone) == phone
	options := contactChatOptions(chats, devices, allowNew)
	response := fiber.Map{"success": true, "contact_id": contactID, "devices": options, "mode": whatsAppChatResolutionMode(true, len(options))}
	if len(options) == 1 && options[0].HistoryOnly {
		response["mode"], response["chat"], response["devices"] = "read_only", options[0].ExistingChat, []contactChatOption{}
	}
	return true, c.JSON(response)
}
