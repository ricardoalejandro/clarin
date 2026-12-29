package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

func messagingAccount(c *fiber.Ctx) uuid.UUID { v, _ := c.Locals("account_id").(uuid.UUID); return v }
func messagingUser(c *fiber.Ctx) uuid.UUID    { v, _ := c.Locals("user_id").(uuid.UUID); return v }
func mcpFail(c *fiber.Ctx, status int, msg string) error {
	return c.Status(status).JSON(fiber.Map{"success": false, "error": msg})
}
func mcpDBFailure(c *fiber.Ctx, err error) error {
	if errors.Is(err, domain.ErrMCPContactTools) || errors.Is(err, repository.ErrMCPClientSettings) || errors.Is(err, domain.ErrMCPNoticeMembers) ||
		errors.Is(err, domain.ErrMCPNoticeConsent) || errors.Is(err, domain.ErrMCPNoticeName) || errors.Is(err, domain.ErrMCPNoticeProfile) ||
		errors.Is(err, domain.ErrMCPNoticeEmail) {
		return mcpFail(c, 400, err.Error())
	}
	if errors.Is(err, repository.ErrMCPContactRevision) || errors.Is(err, repository.ErrMCPEventSettingsConflict) {
		return mcpFail(c, 409, err.Error())
	}
	if errors.Is(err, domain.ErrMCPEventPhone) || errors.Is(err, domain.ErrMCPEventPhoneLimit) ||
		errors.Is(err, domain.ErrMCPEventPhoneDuplicate) || errors.Is(err, domain.ErrMCPEventPhoneList) ||
		errors.Is(err, repository.ErrMCPEventSender) || errors.Is(err, repository.ErrMCPEventSharedProfile) {
		return mcpFail(c, 400, err.Error())
	}
	if errors.Is(err, repository.ErrMCPSenderUnavailable) {
		return mcpFail(c, 409, "La línea seleccionada ya no está disponible. Actualiza las líneas de WhatsApp.")
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return mcpFail(c, 404, "No se encontró la conexión o sesión en esta cuenta.")
	}
	return mcpFail(c, 500, "No se pudo completar la operación MCP.")
}
func (s *Server) messagingAdminMiddleware(c *fiber.Ctx) error {
	if messagingAccount(c) == uuid.Nil || messagingUser(c) == uuid.Nil {
		return mcpFail(c, 401, "Se requiere iniciar sesión.")
	}
	ok, err := s.repos.MCP.IsMessagingAdmin(c.Context(), messagingAccount(c), messagingUser(c))
	if err != nil {
		return mcpDBFailure(c, err)
	}
	if !ok {
		return mcpFail(c, 403, "Solo un administrador de esta cuenta puede gestionar conexiones MCP.")
	}
	switch c.Method() {
	case "POST", "PATCH", "DELETE":
		if c.Get("X-Requested-With") != "Clarin-MCP" || (c.Get("Origin") != "" && !s.isAllowedRequestOriginForRequest(c, c.Get("Origin"))) {
			return mcpFail(c, 403, "Origen de la solicitud no válido.")
		}
	}
	c.Set("Cache-Control", "no-store")
	return c.Next()
}

func decodeMessagingJSON(c *fiber.Ctx, v any) bool {
	if len(c.Body()) > 16384 {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(c.Body()))
	d.DisallowUnknownFields()
	return d.Decode(v) == nil && d.Decode(&struct{}{}) == io.EOF
}
func messagingID(c *fiber.Ctx) (uuid.UUID, error) { return uuid.Parse(c.Params("id")) }

type messagingSenderConfig struct {
	ContactTools           json.RawMessage `json:"contact_tools"`
	ContactRevision        *int64          `json:"contact_revision"`
	EventsEnabled          *bool           `json:"events_enabled"`
	EventsGroupMentions    *bool           `json:"events_group_mentions"`
	EventsAuthorizedPhone  *string         `json:"events_authorized_phone"`
	EventsAuthorizedPhones json.RawMessage `json:"events_authorized_phones"`
	EventsRevision         *int64          `json:"events_revision"`
	NoticeRevision         *int64          `json:"notice_revision"`
	NoticeMembersRevision  *int64          `json:"notice_members_revision"`
	NoticeMembers          json.RawMessage `json:"notice_members"`
	NoticeConsent          *bool           `json:"notice_consent"`
	NoticeProactive        *bool           `json:"notice_proactive"`
	NoticeDelegated        *bool           `json:"notice_delegated"`
	NoticeTeam             *bool           `json:"notice_team"`
	SendOnly               *bool           `json:"send_only"`
	FileDownloadMode       *string         `json:"file_download_mode"`
	FileOrigins            json.RawMessage `json:"file_origins"`
	AllowSend              *bool           `json:"allow_send"`
	SenderDeviceID         *uuid.UUID      `json:"sender_device_id"`
	SenderEpochID          *uuid.UUID      `json:"sender_epoch_id"`
	LineDeviceID           *uuid.UUID      `json:"line_device_id"`
	LineEpochID            *uuid.UUID      `json:"line_epoch_id"`
}

func (cfg messagingSenderConfig) editsNotices() bool {
	return cfg.NoticeMembers != nil || cfg.NoticeProactive != nil || cfg.NoticeDelegated != nil || cfg.NoticeTeam != nil
}

func (cfg messagingSenderConfig) settings() (repository.MCPClientSettings, error) {
	settings := repository.MCPClientSettings{
		SendOnly: cfg.SendOnly, Mode: cfg.FileDownloadMode, EventsEnabled: cfg.EventsEnabled,
		EventsGroupMentions: cfg.EventsGroupMentions, EventsAuthorizedPhone: cfg.EventsAuthorizedPhone, EventsRevision: cfg.EventsRevision,
		NoticeConsent: cfg.NoticeConsent, NoticeRevision: cfg.NoticeRevision, NoticeMembersRevision: cfg.NoticeMembersRevision,
		NoticeProactive: cfg.NoticeProactive, NoticeDelegated: cfg.NoticeDelegated, NoticeTeam: cfg.NoticeTeam,
	}
	if cfg.ContactTools != nil {
		var raw []string
		if json.Unmarshal(cfg.ContactTools, &raw) != nil {
			return settings, domain.ErrMCPContactTools
		}
		normalized, err := domain.NormalizeMCPContactTools(raw)
		if err != nil {
			return settings, err
		}
		settings.ContactTools = &normalized
		settings.ContactRevision = cfg.ContactRevision
	}
	if cfg.NoticeMembers != nil {
		var raw []domain.MCPNoticeMember
		d := json.NewDecoder(bytes.NewReader(cfg.NoticeMembers))
		d.DisallowUnknownFields()
		if d.Decode(&raw) != nil || raw == nil || len(raw) > domain.MaxMCPEventPhones {
			return settings, domain.ErrMCPNoticeMembers
		}
		settings.NoticeMembers = &raw
	}
	if cfg.EventsAuthorizedPhones != nil {
		var raw []string
		if cfg.EventsAuthorizedPhone != nil || json.Unmarshal(cfg.EventsAuthorizedPhones, &raw) != nil || raw == nil {
			return settings, domain.ErrMCPEventPhoneList
		}
		phones, err := domain.NormalizeMCPEventPhones(raw)
		if err != nil {
			return settings, err
		}
		if cfg.EventsEnabled != nil && *cfg.EventsEnabled && len(phones) == 0 {
			return settings, domain.ErrMCPEventPhone
		}
		settings.EventsAuthorizedPhones = &phones
	}
	if cfg.EventsAuthorizedPhone != nil {
		phone, err := domain.NormalizeMCPEventPhone(*cfg.EventsAuthorizedPhone)
		if err != nil {
			return settings, err
		}
		settings.EventsAuthorizedPhone = &phone
	}
	if cfg.EventsEnabled != nil && *cfg.EventsEnabled && cfg.EventsAuthorizedPhone != nil && *settings.EventsAuthorizedPhone == "" {
		return settings, domain.ErrMCPEventPhone
	}
	if cfg.FileDownloadMode != nil && *cfg.FileDownloadMode != domain.MCPFileModeRestricted && *cfg.FileDownloadMode != domain.MCPFileModeTrusted {
		return settings, repository.ErrMCPClientSettings
	}
	if cfg.FileOrigins != nil {
		var entries []string
		if err := json.Unmarshal(cfg.FileOrigins, &entries); err != nil {
			return settings, domain.ErrMCPFileOrigin
		}
		origins, err := domain.NormalizeMCPFileOrigins(entries)
		if err != nil {
			return settings, err
		}
		settings.Origins = &origins
	}
	return settings, nil
}

// A nil selection preserves the binding. An empty selection clears the line and direct sends.
func (cfg messagingSenderConfig) selection() (*repository.MCPSenderSelection, bool) {
	device, epoch := cfg.LineDeviceID, cfg.LineEpochID
	if cfg.SenderDeviceID != nil || cfg.SenderEpochID != nil {
		if cfg.AllowSend == nil || !*cfg.AllowSend || device != nil || epoch != nil {
			return nil, false
		}
		device, epoch = cfg.SenderDeviceID, cfg.SenderEpochID
	}
	if cfg.AllowSend == nil {
		return nil, device == nil && epoch == nil
	}
	if !*cfg.AllowSend && device == nil && epoch == nil {
		return &repository.MCPSenderSelection{}, true
	}
	if device == nil || epoch == nil || *device == uuid.Nil || *epoch == uuid.Nil {
		return nil, false
	}
	return &repository.MCPSenderSelection{DeviceID: *device, EpochID: *epoch, ReadOnly: !*cfg.AllowSend}, true
}
func (s *Server) liveMessagingSender(id uuid.UUID) bool {
	return s.pool != nil && s.pool.IsDeviceConnected(id)
}
func (s *Server) handleMessagingDeviceImpact(c *fiber.Ctx) error {
	var device *uuid.UUID
	if raw := c.Query("device_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			return mcpFail(c, 400, "Dispositivo no válido.")
		}
		device = &id
	}
	impact, err := s.repos.MCP.MessagingDeviceImpact(c.Context(), messagingAccount(c), device)
	if err != nil {
		return mcpDBFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "connections": impact})
}

func (s *Server) handleMessagingSenders(c *fiber.Ctx) error {
	senders, err := s.repos.MCP.ListMessagingSenders(c.Context(), messagingAccount(c))
	if err != nil {
		return mcpDBFailure(c, err)
	}
	available := senders[:0]
	for _, sender := range senders {
		if s.liveMessagingSender(sender.ID) {
			available = append(available, sender)
		}
	}
	return c.JSON(fiber.Map{"success": true, "senders": available})
}

// The pool may already have lost a transport still marked connected in
// storage. A local check can downgrade readiness but cannot grant access.
func (s *Server) checkLiveMessagingSender(account uuid.UUID, client *domain.MCPClient) {
	if client.EventsCheck == nil || client.EventsCheck.State != "active" {
		return
	}
	device := client.SenderDeviceID
	if device != nil && s.liveMessagingSender(*device) {
		if status, _ := s.pool.DeviceConnectionState(account, *device); status == domain.DeviceStatusConnected {
			return
		}
	}
	client.EventsCheck.State, client.EventsStatus = "offline", "pending"
}

func (s *Server) handleMessagingClients(c *fiber.Ctx) error {
	account := messagingAccount(c)
	x, err := s.repos.MCP.ListMessagingClients(c.Context(), account)
	if err != nil {
		return mcpDBFailure(c, err)
	}
	for _, client := range x {
		s.checkLiveMessagingSender(account, client)
	}
	defaults := []string{}
	if s.cfg != nil {
		for _, raw := range s.cfg.MCPFileOrigins {
			if origin, e := domain.NormalizeMCPFileOrigin(raw); e == nil {
				defaults = append(defaults, origin)
			}
		}
	}
	return c.JSON(fiber.Map{"success": true, "clients": x, "default_file_origins": defaults})
}
func (s *Server) handleMessagingClient(c *fiber.Ctx) error {
	id, err := messagingID(c)
	if err != nil {
		return mcpFail(c, 404, "Conexión no encontrada.")
	}
	account := messagingAccount(c)
	x, err := s.repos.MCP.GetMessagingClientWithCheck(c.Context(), account, id)
	if err != nil {
		return mcpDBFailure(c, err)
	}
	s.checkLiveMessagingSender(account, x)
	return c.JSON(fiber.Map{"success": true, "client": x})
}
func (s *Server) handleMessagingClientCreate(c *fiber.Ctx) error {
	var req struct {
		ContactsOnly bool   `json:"contacts_only"`
		Name         string `json:"name"`
		Redirect     string `json:"oauth_redirect_uri"`
		messagingSenderConfig
	}
	if !decodeMessagingJSON(c, &req) || req.ContactRevision != nil || req.EventsRevision != nil || req.NoticeRevision != nil || req.NoticeMembersRevision != nil {
		return mcpFail(c, 400, "Configuración de conexión no válida.")
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Redirect = strings.TrimSpace(req.Redirect)
	if req.Name == "" || utf8.RuneCountInString(req.Name) > 100 || !domain.ValidMCPChatGPTRedirect(req.Redirect) {
		return mcpFail(c, 400, "Indica un nombre y la URL de retorno OAuth exacta que muestra ChatGPT.")
	}
	sender, valid := req.selection()
	if !valid {
		return mcpFail(c, 400, "Revisa los permisos y la línea de WhatsApp seleccionada.")
	}
	if sender != nil && sender.DeviceID != uuid.Nil && !s.liveMessagingSender(sender.DeviceID) {
		return mcpDBFailure(c, repository.ErrMCPSenderUnavailable)
	}
	settings, err := req.settings()
	if err != nil {
		return mcpFail(c, 400, err.Error())
	}
	settings.ContactsOnly = req.ContactsOnly
	x, err := s.repos.MCP.CreateMessagingClient(c.Context(), messagingAccount(c), messagingUser(c), req.Name, req.Redirect, sender, settings)
	if err != nil {
		return mcpDBFailure(c, err)
	}
	return c.Status(201).JSON(fiber.Map{"success": true, "client": x})
}
func (s *Server) handleMessagingClientUpdate(c *fiber.Ctx) error {
	id, err := messagingID(c)
	if err != nil {
		return mcpFail(c, 404, "Conexión no encontrada.")
	}
	var req struct {
		Status string  `json:"status"`
		Name   *string `json:"name"`
		messagingSenderConfig
	}
	if !decodeMessagingJSON(c, &req) || (req.Status != "" && req.Status != "active" && req.Status != "blocked") || (req.Status == "" && req.Name == nil && req.AllowSend == nil && req.SendOnly == nil && req.FileDownloadMode == nil && req.FileOrigins == nil && req.EventsEnabled == nil && req.EventsGroupMentions == nil && req.EventsAuthorizedPhone == nil && req.EventsAuthorizedPhones == nil && req.ContactTools == nil && !req.editsNotices()) {
		return mcpFail(c, 400, "Cambio de conexión no válido.")
	}
	if (req.ContactTools == nil) != (req.ContactRevision == nil) {
		return mcpDBFailure(c, repository.ErrMCPContactRevision)
	}
	if req.editsNotices() && (req.EventsRevision == nil || req.NoticeRevision == nil || (req.NoticeMembers != nil && req.NoticeMembersRevision == nil)) {
		return mcpDBFailure(c, repository.ErrMCPEventSettingsConflict)
	}
	name := ""
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
		if name == "" || utf8.RuneCountInString(name) > 100 {
			return mcpFail(c, 400, "Nombre no válido.")
		}
	}
	sender, valid := req.selection()
	if !valid {
		return mcpFail(c, 400, "Revisa los permisos y la línea de WhatsApp seleccionada.")
	}
	if sender != nil && sender.DeviceID != uuid.Nil && !s.liveMessagingSender(sender.DeviceID) {
		return mcpDBFailure(c, repository.ErrMCPSenderUnavailable)
	}
	settings, err := req.settings()
	if err != nil {
		return mcpFail(c, 400, err.Error())
	}
	if err = s.repos.MCP.ChangeMessagingClient(c.Context(), messagingAccount(c), messagingUser(c), id, req.Status, name, sender, settings); err != nil {
		return mcpDBFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true})
}
func (s *Server) handleMessagingClientRevoke(c *fiber.Ctx) error {
	id, err := messagingID(c)
	if err != nil {
		return mcpFail(c, 404, "Conexión no encontrada.")
	}
	if err = s.repos.MCP.ChangeMessagingClient(c.Context(), messagingAccount(c), messagingUser(c), id, "revoked", "", nil, repository.MCPClientSettings{}); err != nil {
		return mcpDBFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true})
}
func (s *Server) handleMessagingSessions(c *fiber.Ctx) error {
	x, err := s.repos.MCP.ListMessagingSessions(c.Context(), messagingAccount(c))
	if err != nil {
		return mcpDBFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "sessions": x})
}
func (s *Server) handleMessagingSessionClose(c *fiber.Ctx) error {
	id, err := messagingID(c)
	if err != nil {
		return mcpFail(c, 404, "Sesión no encontrada.")
	}
	var req struct {
		Status string `json:"status"`
	}
	if !decodeMessagingJSON(c, &req) || (req.Status != "closed" && req.Status != "blocked") {
		return mcpFail(c, 400, "Estado de sesión no válido.")
	}
	if err = s.repos.MCP.CloseMessagingSession(c.Context(), messagingAccount(c), messagingUser(c), id); err != nil {
		return mcpDBFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true})
}
func (s *Server) handleMessagingAudit(c *fiber.Ctx) error {
	x, err := s.repos.MCP.ListMessagingAudit(c.Context(), messagingAccount(c))
	if err != nil {
		return mcpDBFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "events": x})
}
