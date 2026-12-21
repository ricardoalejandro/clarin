package api

import (
	_ "embed"
	"regexp"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/service"
)

// Keep reviewed product notes separate from the operator's technical history.
//
//go:embed novedades.txt
var productNotes string

type productRelease struct {
	version string
	ordinal int64
	notes   string
}

var releaseHeader = regexp.MustCompile(`^## [0-9]{4}-[0-9]{2}-[0-9]{2} · v([0-9]+\.[0-9]+\.([1-9][0-9]*))$`)
var latestProductRelease = readProductRelease(productNotes)

// The last number is the PR. An amended entry keeps its ordinal, so fixes
// appear in the archive without interrupting those who saw it already.
func readProductRelease(notes string) productRelease {
	latest, _, _ := strings.Cut(strings.ReplaceAll(notes, "\r\n", "\n"), "\n## ")
	title, _, _ := strings.Cut(latest, "\n")
	matches := releaseHeader.FindStringSubmatch(title)
	if len(matches) != 3 || !strings.Contains(latest, "\n### ") || !strings.Contains(latest, "\n- ") {
		return productRelease{}
	}
	number, err := strconv.ParseInt(matches[2], 10, 64)
	if err != nil {
		return productRelease{}
	}
	return productRelease{version: matches[1], ordinal: number, notes: strings.TrimSpace(latest)}
}

func (s *Server) handleChangelog(c *fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "private, no-store")
	claims, _ := c.Locals("claims").(*service.JWTClaims)
	if claims == nil {
		return fiber.ErrUnauthorized
	}
	result := fiber.Map{"success": true, "version": latestProductRelease.version, "changelog": productNotes}
	if claims.IsSuperAdmin && s.changelog != "" {
		// Existing clients still read the technical archive from changelog.
		result["changelog"] = s.changelog
		result["product_notes"] = productNotes
	}
	return c.JSON(result)
}

// A visible dashboard claims the current summary only after /me has supplied
// its exact build and owner. This route cannot acknowledge a future release.
func (s *Server) handleClaimChangelog(c *fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "private, no-store")
	claims, _ := c.Locals("claims").(*service.JWTClaims)
	if claims == nil || claims.UserID == uuid.Nil || claims.AccountID == uuid.Nil {
		return fiber.ErrUnauthorized
	}
	var req struct {
		Version   string    `json:"version"`
		Build     string    `json:"build"`
		UserID    uuid.UUID `json:"user_id"`
		AccountID uuid.UUID `json:"account_id"`
	}
	if err := c.BodyParser(&req); err != nil {
		return fiber.ErrBadRequest
	}
	r := latestProductRelease
	if req.UserID != claims.UserID || req.AccountID != claims.AccountID || req.Version != r.version || r.ordinal == 0 || req.Build != s.version {
		return fiber.ErrConflict
	}
	won, err := s.repos.User.ClaimProductRelease(c.Context(), claims.AccountID, claims.UserID, r.ordinal)
	if err != nil {
		return fiber.ErrServiceUnavailable
	}
	if !won {
		return c.JSON(fiber.Map{"success": true, "show": false})
	}
	return c.JSON(fiber.Map{"success": true, "show": true, "version": r.version, "changelog": r.notes})
}
