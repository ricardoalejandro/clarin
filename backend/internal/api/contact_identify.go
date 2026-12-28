package api

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
)

// The identify contract is opt-in. A malformed or unsupported filter must
// never fall back to a larger result set, especially during exports.
func parseIdentifyOptions(c *fiber.Ctx) (repository.IdentifyOptions, error) {
	o := repository.IdentifyOptions{}
	seen := map[string]bool{}
	valid := true
	c.Context().QueryArgs().VisitAll(func(k, v []byte) {
		key, value := string(k), string(v)
		if seen[key] {
			valid = false
			return
		}
		seen[key] = true
		switch key {
		case "search_mode":
			valid = valid && value == "identify"
		case "search", "tags", "tag_names", "exclude_tag_names", "date_from", "date_to":
		case "tag_formula":
			o.TagFormula = value
		case "date_field":
			valid = valid && (value == "created_at" || value == "updated_at")
		case "sort_by":
			valid = valid && (value == "name" || value == "lead_count" || value == "created_at" || value == "relevance")
		case "sort_order":
			valid = valid && (strings.EqualFold(value, "asc") || strings.EqualFold(value, "desc"))
		case "tag_mode":
			valid = valid && (strings.EqualFold(value, "OR") || strings.EqualFold(value, "AND"))
		case "device_id", "chat_line_id", "tag_ids":
			for _, id := range strings.Split(value, ",") {
				parsed, err := uuid.Parse(strings.TrimSpace(id))
				if err != nil || parsed == uuid.Nil || key != "tag_ids" && (strings.Contains(value, ",") || value != strings.TrimSpace(value)) {
					valid = false
					return
				}
				if key == "chat_line_id" {
					o.ChatLineID = &parsed
				}
			}
		case "include_related", "missing_phone", "missing_name", "has_phone", "without_active_lead", "include_custom_fields", "is_group":
			valid = valid && (value == "false" || value == "true")
		case "limit", "offset", "related_limit", "related_offset":
			n, err := strconv.ParseInt(value, 10, 32)
			valid = valid && err == nil && n >= 0 && (!strings.HasSuffix(key, "limit") || n > 0)
		case "cf_filter":
			valid = valid && json.Unmarshal(v, &o.Fields) == nil && len(o.Fields) > 0
		default:
			valid = false
		}
	})
	if !valid || o.TagFormula != "" && (seen["tag_names"] || seen["exclude_tag_names"]) {
		return o, repository.ErrIdentifyQuery
	}
	o.IncludeRelated = c.QueryBool("include_related")
	o.MissingPhone = c.QueryBool("missing_phone")
	o.MissingName = c.QueryBool("missing_name")
	o.IncludeFields = c.QueryBool("include_custom_fields")
	o.RelatedOffset = c.QueryInt("related_offset")
	o.RelatedLimit = c.QueryInt("related_limit", 25)
	return o, nil
}

func (s *Server) handleIdentifyContacts(c *fiber.Ctx) error {
	a := reviewAccess(c)
	o, err := parseIdentifyOptions(c)
	if err != nil {
		return identifyContactError(c, err)
	}
	if s.cfg != nil {
		o.Origin = s.cfg.PublicURL
	}
	f, _, err := s.parseContactFilterMode(c, a.Account, true)
	if err != nil {
		return writeContactFilterError(c, err)
	}
	ctx, cancel := context.WithTimeout(c.UserContext(), 10*time.Second)
	defer cancel()
	page, err := s.repos.Contact.IdentifyContacts(ctx, a, f, o)
	if err != nil {
		return identifyContactError(c, err)
	}
	return c.JSON(page)
}

func identifyContactError(c *fiber.Ctx, err error) error {
	status, msg := fiber.StatusInternalServerError, "No se pudieron buscar los contactos. Vuelve a intentarlo."
	switch {
	case errors.Is(err, repository.ErrIdentifyID), errors.Is(err, repository.ErrIdentifyQuery), errors.Is(err, repository.ErrIdentifyLimit):
		status, msg = fiber.StatusBadRequest, err.Error()
	case errors.Is(err, repository.ErrIdentifyPermission):
		status, msg = fiber.StatusForbidden, repository.ErrIdentifyPermission.Error()
	}
	return c.Status(status).JSON(fiber.Map{"success": false, "error": msg})
}
