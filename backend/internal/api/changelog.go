package api

import (
	_ "embed"

	"github.com/gofiber/fiber/v2"
	"github.com/naperu/clarin/internal/service"
)

// Keep reviewed product notes separate from the operator's technical history.
//
//go:embed novedades.txt
var productNotes string

func (s *Server) handleChangelog(c *fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "private, no-store")
	claims, _ := c.Locals("claims").(*service.JWTClaims)
	if claims == nil {
		return fiber.ErrUnauthorized
	}
	notes := productNotes
	if claims.IsSuperAdmin && s.changelog != "" {
		notes = s.changelog
	}
	return c.JSON(fiber.Map{"success": true, "changelog": notes})
}
