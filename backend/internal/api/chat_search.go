package api

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

// An invalid or removed selection must never silently turn into "all".
func chatFilterIDs(c *fiber.Ctx, key string) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	for _, raw := range c.Context().QueryArgs().PeekMulti(key) {
		for _, item := range strings.Split(string(raw), ",") {
			id, err := uuid.Parse(strings.TrimSpace(item))
			if err != nil || id == uuid.Nil || len(ids) >= 200 {
				return nil, fiber.ErrBadRequest
			}
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func validChatSearchText(query string) bool {
	return utf8.ValidString(query) && utf8.RuneCountInString(query) <= 100 && !strings.ContainsRune(query, 0)
}

func validateChatFilters(c *fiber.Ctx, filter *domain.ChatFilter) error {
	args := c.Context().QueryArgs()
	// Singular keys or conflicting scalar values cannot be ignored. Doing so
	// could return unfiltered history despite a requested line or view.
	if args.Has("device_id") || args.Has("tag_id") {
		return fiber.ErrBadRequest
	}
	for _, key := range []string{"kind", "search", "reaction_from_me", "reaction_since", "reaction_until", "cursor"} {
		if len(args.PeekMulti(key)) > 1 {
			return fiber.ErrBadRequest
		}
	}
	var err error
	if filter.DeviceIDs, err = chatFilterIDs(c, "device_ids"); err != nil {
		return err
	}
	if filter.TagIDs, err = chatFilterIDs(c, "tag_ids"); err != nil {
		return err
	}
	for _, key := range []string{"without_device", "unread_only", "pending_only", "requests_only", "has_reaction", "archived"} {
		values := c.Context().QueryArgs().PeekMulti(key)
		if len(values) > 1 {
			return fiber.ErrBadRequest
		}
		if len(values) == 1 {
			switch string(values[0]) {
			case "true", "false", "0", "1":
			default:
				return fiber.ErrBadRequest
			}
		}
	}
	filter.WithoutDevice = c.QueryBool("without_device")
	filter.RequestsOnly = c.QueryBool("requests_only")
	if filter.WithoutDevice && len(filter.DeviceIDs) > 0 {
		return fiber.ErrBadRequest
	}
	if !validChatSearchText(filter.Search) {
		return fiber.ErrBadRequest
	}
	return nil
}

func (s *Server) handleInboxMessageSearch(c *fiber.Ctx) error {
	return s.handleInboxPage(c, domain.DeviceProviderWhatsAppWeb, true)
}

func (s *Server) inboxMessagePage(c *fiber.Ctx, accountID uuid.UUID, filter domain.ChatFilter, scope string) error {
	if utf8.RuneCountInString(repository.ChatSearchKey(filter.Search)) < 3 || filter.ListCursor != nil && (filter.ListCursor.Pinned || filter.ListCursor.SortAt == nil) {
		return fiber.ErrBadRequest
	}
	if !s.pool.GroupsEnabledForAccount(accountID) {
		if filter.Kind == "group" {
			return c.JSON(fiber.Map{"success": true, "account_id": accountID, "messages": []repository.ChatMessageHit{}})
		}
		filter.Kind = "direct"
	}
	ctx, cancel := context.WithTimeout(c.Context(), 5*time.Second)
	defer cancel()
	hits, more, err := s.repos.Message.SearchInboxMessages(ctx, accountID, filter)
	if err != nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"success": false, "error": "No se pudo buscar en los mensajes. Vuelve a intentarlo."})
	}
	result := fiber.Map{"success": true, "account_id": accountID, "messages": hits}
	if more {
		last := hits[len(hits)-1]
		result["next_cursor"] = encodeChatListCursor(&domain.Chat{ID: last.ID, LastMessageAt: &last.Timestamp}, scope)
	}
	return c.JSON(result)
}
