package api

import (
	"context"
	"errors"
	"log"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
)

func (s *Server) registerChatRequestRoutes(chats fiber.Router) {
	// All routes inherit the chat permission and precede GET /:id.
	chats.Get("/requests", s.requireChatRequestAccess, s.listChatRequests)
	chats.Get("/requests/filters", s.requireChatRequestAccess, s.chatRequestChoices)
	chats.Get("/requests/summary", s.requireChatRequestAccess, s.chatRequestSummary)
	chats.Get("/:id/requests", s.requireChatRequestAccess, s.listChatRequests)
	chats.Post("/:id/requests/:request_id/review", s.requireChatRequestAccess, s.reviewChatRequest)
}

// Invalidate only. No participant fields, names, state changes or deltas on
// the socket. The client must re-authorize every snapshot it displays.
func (s *Server) notifyChatRequests(account, chat, device uuid.UUID) {
	if s.hub == nil || account == uuid.Nil {
		return
	}
	s.hub.BroadcastToAccountWithPermission(account, domain.PermChats, "chat_requests_changed", fiber.Map{
		"account_id": account, "chat_id": chat, "device_id": device,
	})
}

func (s *Server) requireChatRequestAccess(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	c.Set("Vary", "Cookie, Authorization")
	c.Set("X-Content-Type-Options", "nosniff")
	claims, _ := c.Locals("claims").(*service.JWTClaims)
	actor := aiActor(c)
	// Reject even a valid session if the dashboard changed actors/accounts
	// between opening this row and sending its review.
	if actor.Account == uuid.Nil || actor.User == uuid.Nil ||
		claims == nil || claims.UserID != actor.User || claims.AccountID != actor.Account || claims.SessionID == "" ||
		c.Get("X-Chat-Session-Scope") == "" || !manualScopeMatches(c, actor.Account, actor.User) ||
		!s.isAllowedRequestOriginForRequest(c, c.Get("Origin")) {
		return aiBad(c, 403, "Actualiza la sesión antes de consultar las solicitudes.")
	}
	ctx, cancel := context.WithTimeout(c.UserContext(), 5*time.Second)
	defer cancel()
	allowed, err := s.repos.Chat.CanReviewChatRequests(ctx, actor)
	if err != nil {
		return chatRequestFailure(c, err)
	}
	if !allowed {
		return aiBad(c, 403, "Ya no tienes acceso a las solicitudes de esta cuenta.")
	}
	return c.Next()
}

func chatRequestFailure(c *fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, repository.ErrChatRequestConflict):
		return aiBad(c, 409, repository.ErrChatRequestConflict.Error())
	case errors.Is(err, repository.ErrChatRequestMissing):
		return aiBad(c, 404, repository.ErrChatRequestMissing.Error())
	default:
		log.Printf("[chat requests] operation failed (%T)", err)
		return aiBad(c, 503, "No pudimos actualizar las solicitudes. Vuelve a intentarlo.")
	}
}

func chatRequestReply(c *fiber.Ctx, data any) error {
	actor := aiActor(c)
	return c.JSON(fiber.Map{"success": true, "account_id": actor.Account, "user_id": actor.User, "data": data})
}

// Never widen an invalid line, state or cursor into the whole account.
func validRequestParameters(c *fiber.Ctx, keys ...string) bool {
	args := c.Context().QueryArgs()
	matched := 0
	for _, key := range keys {
		if args.Has(key) {
			if len(args.Peek(key)) == 0 {
				return false
			}
			matched++
		}
	}
	// A duplicate or unknown key cannot contribute a second match.
	return matched == args.Len()
}

func parseChatRequestQuery(c *fiber.Ctx) (q repository.ChatRequestQuery, ok bool) {
	var err error
	if id := c.Params("id"); id != "" {
		if !validRequestParameters(c, "limit", "cursor") {
			return q, false
		}
		if q.Chat, err = uuid.Parse(id); err != nil || q.Chat == uuid.Nil {
			return q, false
		}
	} else {
		if !validRequestParameters(c, "limit", "cursor", "state", "kind", "activity", "date", "device_id", "bot_id") {
			return q, false
		}
		q.State = c.Query("state", "pending")
		if q.State != "pending" && q.State != "reviewed" && q.State != "all" {
			return q, false
		}
		q.Kind = c.Query("kind")
		if q.Kind != "" && q.Kind != "registration" && q.Kind != "change" && q.Kind != "cancellation" {
			return q, false
		}
		q.Activity = c.Query("activity")
		if !utf8.ValidString(q.Activity) || utf8.RuneCountInString(q.Activity) > 200 || strings.ContainsRune(q.Activity, 0) {
			return q, false
		}
		if q.Date = c.Query("date"); q.Date != "" {
			if _, err = time.Parse(time.DateOnly, q.Date); err != nil {
				return q, false
			}
		}
		if id := c.Query("device_id"); id != "" {
			if q.Device, err = uuid.Parse(id); err != nil || q.Device == uuid.Nil {
				return q, false
			}
		}
		if id := c.Query("bot_id"); id != "" {
			if q.Bot, err = uuid.Parse(id); err != nil || q.Bot == uuid.Nil {
				return q, false
			}
		}
	}
	if q.Limit, err = strconv.Atoi(c.Query("limit", "40")); err != nil || q.Limit < 1 || q.Limit > 80 {
		return q, false
	}
	if cursor := c.Query("cursor"); cursor != "" {
		stamp, id, found := strings.Cut(cursor, "|")
		if !found {
			return q, false
		}
		if q.After, err = time.Parse(time.RFC3339Nano, stamp); err != nil {
			return q, false
		}
		if q.AfterID, err = uuid.Parse(id); err != nil || q.AfterID == uuid.Nil {
			return q, false
		}
	}
	return q, true
}

func (s *Server) listChatRequests(c *fiber.Ctx) error {
	q, ok := parseChatRequestQuery(c)
	if !ok {
		return aiBad(c, 400, "Revisa los filtros de las solicitudes.")
	}
	ctx, cancel := context.WithTimeout(c.UserContext(), 8*time.Second)
	defer cancel()
	page, err := s.repos.Chat.ChatRequests(ctx, aiActor(c), q)
	if err != nil {
		return chatRequestFailure(c, err)
	}
	return chatRequestReply(c, page)
}

func (s *Server) chatRequestChoices(c *fiber.Ctx) error {
	if !validRequestParameters(c) {
		return aiBad(c, 400, "Revisa los filtros de las solicitudes.")
	}
	ctx, cancel := context.WithTimeout(c.UserContext(), 8*time.Second)
	defer cancel()
	choices, err := s.repos.Chat.ChatRequestChoices(ctx, aiActor(c))
	if err != nil {
		return chatRequestFailure(c, err)
	}
	return chatRequestReply(c, choices)
}

func (s *Server) chatRequestSummary(c *fiber.Ctx) error {
	provider := c.Query("provider", domain.DeviceProviderWhatsAppWeb)
	devices, deviceErr := chatFilterIDs(c, "device_ids")
	visible, visibleErr := chatFilterIDs(c, "chat_ids")
	if !validRequestParameters(c, "provider", "device_ids", "chat_ids") || deviceErr != nil || visibleErr != nil ||
		(provider != domain.DeviceProviderWhatsAppWeb && provider != domain.DeviceProviderWhatsAppCloudAPI) {
		return aiBad(c, 400, "Revisa las líneas y conversaciones seleccionadas.")
	}
	ctx, cancel := context.WithTimeout(c.UserContext(), 5*time.Second)
	defer cancel()
	summary, err := s.repos.Chat.ChatRequestSummary(ctx, aiActor(c), provider, devices, visible)
	if err != nil {
		return chatRequestFailure(c, err)
	}
	return chatRequestReply(c, summary)
}

func (s *Server) reviewChatRequest(c *fiber.Ctx) error {
	chat, chatErr := uuid.Parse(c.Params("id"))
	item, itemErr := uuid.Parse(c.Params("request_id"))
	var change struct {
		Revision  int64     `json:"expected_revision"`
		Operation uuid.UUID `json:"operation_id"`
	}
	if chatErr != nil || itemErr != nil || chat == uuid.Nil || item == uuid.Nil || !aiJSON(c, &change, 512) ||
		change.Revision < 1 || change.Operation == uuid.Nil || !validRequestParameters(c) {
		return aiBad(c, 400, "Revisa la solicitud y la versión antes de continuar.")
	}
	ctx, cancel := context.WithTimeout(c.UserContext(), 8*time.Second)
	defer cancel()
	actor := aiActor(c)
	result, err := s.repos.Chat.ReviewChatRequest(ctx, actor, chat, item, change.Operation, change.Revision)
	if err != nil {
		return chatRequestFailure(c, err)
	}
	if !result.Replayed {
		s.notifyChatRequests(actor.Account, chat, result.Row.DeviceID)
	}
	return chatRequestReply(c, result)
}
