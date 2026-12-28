package api

import (
	"errors"
	"strconv"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Server) handleReviewDetail(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	unavailable := func() error { return c.Status(404).JSON(fiber.Map{"success": false, "error": "Ficha no disponible."}) }
	id, err := uuid.Parse(c.Params("id"))
	if err != nil || id == uuid.Nil {
		return unavailable()
	}
	offset, err := strconv.ParseInt(c.Query("offset", "0"), 10, 32)
	if err != nil || offset < 0 || offset != 0 && c.Query("section") == "" {
		return invalidReview(c)
	}
	detail, err := s.repos.Contact.ReviewDetail(c.Context(), reviewAccess(c), id, c.Query("section"), int(offset))
	if errors.Is(err, pgx.ErrNoRows) {
		return unavailable()
	}
	if err != nil {
		return reviewFailed(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "detail": detail})
}
