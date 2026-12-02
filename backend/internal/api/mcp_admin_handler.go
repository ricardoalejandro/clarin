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
)

func messagingAccount(c *fiber.Ctx) uuid.UUID { v, _ := c.Locals("account_id").(uuid.UUID); return v }
func messagingUser(c *fiber.Ctx) uuid.UUID    { v, _ := c.Locals("user_id").(uuid.UUID); return v }
func mcpFail(c *fiber.Ctx, status int, msg string) error {
	return c.Status(status).JSON(fiber.Map{"success": false, "error": msg})
}
func mcpDBFailure(c *fiber.Ctx, err error) error {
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
	if len(c.Body()) > 4096 {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(c.Body()))
	d.DisallowUnknownFields()
	return d.Decode(v) == nil && d.Decode(&struct{}{}) == io.EOF
}
func messagingID(c *fiber.Ctx) (uuid.UUID, error) { return uuid.Parse(c.Params("id")) }
func (s *Server) handleMessagingClients(c *fiber.Ctx) error {
	x, err := s.repos.MCP.ListMessagingClients(c.Context(), messagingAccount(c))
	if err != nil {
		return mcpDBFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "clients": x})
}
func (s *Server) handleMessagingClient(c *fiber.Ctx) error {
	id, err := messagingID(c)
	if err != nil {
		return mcpFail(c, 404, "Conexión no encontrada.")
	}
	x, err := s.repos.MCP.GetMessagingClient(c.Context(), messagingAccount(c), id)
	if err != nil {
		return mcpDBFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "client": x})
}
func (s *Server) handleMessagingClientCreate(c *fiber.Ctx) error {
	var req struct {
		Name       string `json:"name"`
		Redirect   string `json:"oauth_redirect_uri"`
		AllowWrite bool   `json:"allow_write"`
	}
	if !decodeMessagingJSON(c, &req) {
		return mcpFail(c, 400, "Configuración de conexión no válida.")
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Redirect = strings.TrimSpace(req.Redirect)
	if req.Name == "" || utf8.RuneCountInString(req.Name) > 100 || !domain.ValidMCPChatGPTRedirect(req.Redirect) {
		return mcpFail(c, 400, "Indica un nombre y la URL de retorno OAuth exacta que muestra ChatGPT.")
	}
	x, err := s.repos.MCP.CreateMessagingClient(c.Context(), messagingAccount(c), messagingUser(c), req.Name, req.Redirect, req.AllowWrite)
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
	}
	if !decodeMessagingJSON(c, &req) || (req.Status != "" && req.Status != "active" && req.Status != "blocked") || (req.Status == "" && req.Name == nil) {
		return mcpFail(c, 400, "Cambio de conexión no válido.")
	}
	name := ""
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
		if name == "" || utf8.RuneCountInString(name) > 100 {
			return mcpFail(c, 400, "Nombre no válido.")
		}
	}
	if err = s.repos.MCP.ChangeMessagingClient(c.Context(), messagingAccount(c), messagingUser(c), id, req.Status, name); err != nil {
		return mcpDBFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true})
}
func (s *Server) handleMessagingClientRevoke(c *fiber.Ctx) error {
	id, err := messagingID(c)
	if err != nil {
		return mcpFail(c, 404, "Conexión no encontrada.")
	}
	if err = s.repos.MCP.ChangeMessagingClient(c.Context(), messagingAccount(c), messagingUser(c), id, "revoked", ""); err != nil {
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
