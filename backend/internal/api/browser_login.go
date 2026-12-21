package api

import (
	"errors"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/service"
)

func writeLoginSelectionError(c *fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, service.ErrLoginTicketExpired):
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"success": false, "code": "login_ticket_expired", "error": err.Error()})
	case errors.Is(err, service.ErrLoginAccountUnavailable):
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"success": false, "code": "account_unavailable", "error": err.Error()})
	case errors.Is(err, errInvalidAccountOptionsPage):
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "error": "Selección de cuenta no válida."})
	default:
		return writeAuthValidationFailure(c, service.ErrAuthSessionUnavailable)
	}
}

func (s *Server) handleLoginAccounts(c *fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "no-store")
	var req struct {
		Ticket string `json:"login_ticket"`
		Query  string `json:"query"`
		Cursor string `json:"cursor"`
		Limit  *int   `json:"limit"`
	}
	if !c.Is("json") || c.BodyParser(&req) != nil {
		return writeLoginSelectionError(c, errInvalidAccountOptionsPage)
	}
	userID, preferredID, err := s.services.Auth.LoginSelectionScope(c.Context(), req.Ticket)
	if err != nil {
		return writeLoginSelectionError(c, err)
	}
	limit := ""
	if req.Limit != nil {
		limit = strconv.Itoa(*req.Limit)
	}
	page, err := s.listMyAccountOptions(c.Context(), userID, preferredID, req.Query, req.Cursor, limit)
	if err != nil {
		return writeLoginSelectionError(c, err)
	}
	return c.JSON(page)
}

func (s *Server) handleLoginSelect(c *fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "no-store")
	var req struct {
		Ticket    string    `json:"login_ticket"`
		AccountID uuid.UUID `json:"account_id"`
		Incognito bool      `json:"incognito"`
	}
	if !c.Is("json") || c.BodyParser(&req) != nil || req.AccountID == uuid.Nil {
		return writeLoginSelectionError(c, errInvalidAccountOptionsPage)
	}
	result, err := s.services.Auth.SelectLoginAccount(c.Context(), req.Ticket, req.AccountID, req.Incognito, s.cfg.JWTSecret)
	if err != nil {
		return writeLoginSelectionError(c, err)
	}
	return s.writeBrowserLogin(c, result)
}

func (s *Server) writeBrowserLogin(c *fiber.Ctx, result service.BrowserLoginResult) error {
	c.Set(fiber.HeaderCacheControl, "no-store")
	if selection := result.Selection; selection != nil {
		page, err := s.listMyAccountOptions(c.Context(), selection.UserID, selection.PreferredAccountID, "", "", "")
		if err != nil {
			return writeLoginSelectionError(c, err)
		}
		page["code"] = "login_selection_required"
		page["requires_account_selection"] = true
		page["login_ticket"] = selection.Ticket
		page["preferred_account_id"] = selection.PreferredAccountID
		page["expires_in"] = int(service.LoginTicketLifetime / time.Second)
		return c.JSON(page)
	}

	user, session := result.User, result.Session
	s.recordSecurityEventWithRefs(c.Context(), "login_success", user.Username, c, &user.AccountID, &user.ID, map[string]interface{}{
		"account_name": user.AccountName,
	})
	s.setAuthCookies(c, result.Token, result.RefreshToken, session.AbsoluteExpiresAt)
	session.ServerNow = time.Now().UTC()
	return c.JSON(fiber.Map{
		"success": true,
		"user": fiber.Map{
			"id":             user.ID,
			"username":       user.Username,
			"email":          user.Email,
			"display_name":   user.DisplayName,
			"is_admin":       domain.HasAccountAdminAuthority(user.Role, user.IsSuperAdmin),
			"is_super_admin": user.IsSuperAdmin,
			"role":           user.Role,
			"account_id":     user.AccountID,
			"account_name":   user.AccountName,
			"permissions":    result.Permissions,
		},
		"account_count": result.AccountCount,
		"session":       session,
	})
}
