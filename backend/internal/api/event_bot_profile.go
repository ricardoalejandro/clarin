package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/ws"
)

type eventBotScope struct {
	accountID, actorID, eventID uuid.UUID
	canEdit, canChat            bool
}

func eventBotRequest(c *fiber.Ctx) (eventBotScope, error) {
	claims, ok := c.Locals("claims").(*service.JWTClaims)
	if !ok || claims == nil || claims.AccountID == uuid.Nil || claims.UserID == uuid.Nil ||
		claims.AccountID != c.Locals("account_id") || claims.UserID != c.Locals("user_id") {
		return eventBotScope{}, fiber.ErrUnauthorized
	}
	write := dashboardHasPermission(claims, domain.PermBots)
	if !dashboardHasPermission(claims, domain.PermEvents) || (c.Method() == fiber.MethodPut && !write) {
		return eventBotScope{}, fiber.ErrForbidden
	}
	eventID, err := uuid.Parse(c.Params("id"))
	if err != nil || eventID == uuid.Nil {
		return eventBotScope{}, fiber.ErrBadRequest
	}
	return eventBotScope{accountID: claims.AccountID, actorID: claims.UserID, eventID: eventID, canEdit: write, canChat: dashboardHasPermission(claims, domain.PermChats)}, nil
}

func eventBotError(c *fiber.Ctx, err error) error {
	var input repository.EventBotInputError
	reject := func(status int, code, message string) error {
		return c.Status(status).JSON(fiber.Map{"success": false, "code": code, "error": message})
	}
	switch {
	case errors.Is(err, fiber.ErrUnauthorized):
		return reject(401, "UNAUTHORIZED", "Inicia sesión para consultar el evento.")
	case errors.Is(err, fiber.ErrForbidden):
		return reject(403, "FORBIDDEN", "No tienes permiso para esta acción.")
	case errors.Is(err, fiber.ErrBadRequest):
		return reject(400, "EVENT_BOT_REQUEST", "Revisa los datos de la solicitud.")
	case errors.Is(err, pgx.ErrNoRows):
		return reject(404, "EVENT_NOT_FOUND", "Evento no disponible.")
	case errors.Is(err, repository.ErrEventMembershipFrozen):
		return reject(409, "EVENT_CLOSED", "El evento está cerrado. Se conserva el historial.")
	case errors.Is(err, repository.ErrEventBotConflict):
		return reject(409, "EVENT_BOT_CONFLICT", repository.ErrEventBotConflict.Error())
	case errors.Is(err, repository.ErrEventBotUnavailable), errors.Is(err, repository.ErrEventBotFull), errors.Is(err, repository.ErrEventBotSession), errors.Is(err, repository.ErrEventBotRules):
		return reject(422, "EVENT_BOT_REGISTRATION", err.Error())
	case errors.Is(err, repository.ErrEventStageMismatch):
		return reject(422, "EVENT_STAGE_INVALID", "La etapa ya no pertenece a este evento.")
	case errors.As(err, &input):
		return reject(422, "EVENT_BOT_INVALID", input.Error())
	default:
		var dbErr *pgconn.PgError
		if errors.As(err, &dbErr) {
			log.Printf("[EVENT_BOT] profile SQLSTATE %s", dbErr.Code)
		} else {
			log.Printf("[EVENT_BOT] profile failed (%T)", err)
		}
		return reject(500, "EVENT_BOT_ERROR", "No se pudo procesar la ficha del evento. Vuelve a intentarlo.")
	}
}

func (s *Server) handleGetEventBotProfile(c *fiber.Ctx) error {
	scope, err := eventBotRequest(c)
	if err != nil {
		return eventBotError(c, err)
	}
	p, err := s.repos.Event.GetEventBotProfile(c.Context(), scope.accountID, scope.eventID)
	if err != nil {
		return eventBotError(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "profile": p, "can_edit": scope.canEdit})
}

func parseEventBotProfile(data []byte) (domain.EventBotProfile, error) {
	var input struct {
		domain.EventBotProfile
		Revision *int64 `json:"revision"`
	}
	if len(data) > 192*1024 {
		return domain.EventBotProfile{}, fiber.ErrBadRequest
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || input.Revision == nil || *input.Revision < 0 || decoder.Decode(new(any)) != io.EOF {
		return domain.EventBotProfile{}, fiber.ErrBadRequest
	}
	input.EventBotProfile.Revision = *input.Revision
	return input.EventBotProfile, nil
}

func (s *Server) handlePutEventBotProfile(c *fiber.Ctx) error {
	scope, err := eventBotRequest(c)
	if err != nil {
		return eventBotError(c, err)
	}
	input, err := parseEventBotProfile(c.Body())
	if err != nil {
		return eventBotError(c, err)
	}
	p, err := s.repos.Event.SaveEventBotProfile(c.Context(), scope.accountID, scope.eventID, scope.actorID, input)
	if err != nil {
		return eventBotError(c, err)
	}
	if s.hub != nil {
		s.hub.BroadcastToAccountWithPermission(scope.accountID, domain.PermEvents, "event_update", fiber.Map{
			"event_id": scope.eventID, "action": "bot_profile", "revision": p.Revision,
		})
	}
	return c.JSON(fiber.Map{"success": true, "profile": p, "can_edit": scope.canEdit})
}

func (s *Server) handleGetEventBotInterests(c *fiber.Ctx) error {
	scope, err := eventBotRequest(c)
	if err != nil {
		return eventBotError(c, err)
	}
	limit, e1 := strconv.Atoi(c.Query("limit", "50"))
	offset, e2 := strconv.Atoi(c.Query("offset", "0"))
	if e1 != nil || e2 != nil {
		return eventBotError(c, fiber.ErrBadRequest)
	}
	board, err := strconv.ParseBool(c.Query("board", "false"))
	if err != nil {
		return eventBotError(c, fiber.ErrBadRequest)
	}
	filter := repository.EventBotInterestFilter{Board: board, Limit: limit, Offset: offset, Status: c.Query("status"), Stage: c.Query("stage_id"),
		Search: c.Query("search"), Chats: scope.canChat, Bots: scope.canEdit}
	if ids := c.Query("contact_ids"); ids != "" {
		parts := strings.Split(ids, ",")
		if len(parts) > 200 {
			return eventBotError(c, fiber.ErrBadRequest)
		}
		filter.ContactIDs, err = parseStrictUniqueUUIDs(parts)
		if err != nil {
			return eventBotError(c, fiber.ErrBadRequest)
		}
		if c.Query("limit") == "" {
			filter.Limit = 200
		}
	}
	page, err := s.repos.Event.EventBotInterestPage(c.Context(), scope.accountID, scope.eventID, filter)
	if err != nil {
		return eventBotError(c, err)
	}
	c.Set("Cache-Control", "no-store")
	return c.JSON(fiber.Map{"success": true, "interests": page.Interests, "total": page.Total, "counts": page.Counts, "stage_counts": page.StageCounts})
}

func (s *Server) handlePatchEventBotInterest(c *fiber.Ctx) error {
	scope, err := eventBotRequest(c)
	if err != nil {
		return eventBotError(c, err)
	}
	id, err := uuid.Parse(c.Params("contactId"))
	if err != nil || id == uuid.Nil || len(c.Body()) > 4096 {
		return eventBotError(c, fiber.ErrBadRequest)
	}
	var edit repository.EventBotBoardEdit
	decoder := json.NewDecoder(bytes.NewReader(c.Body()))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&edit); err != nil || decoder.Decode(new(any)) != io.EOF {
		return eventBotError(c, fiber.ErrBadRequest)
	}
	if edit.Action == "stage" {
		var supplied map[string]json.RawMessage
		if json.Unmarshal(c.Body(), &supplied) != nil || supplied["stage_id"] == nil {
			return eventBotError(c, fiber.ErrBadRequest)
		}
	}
	if (edit.Action == "review" || edit.Action == "takeover" || edit.Action == "resume") && !scope.canChat ||
		edit.Action == "resume" && !scope.canEdit {
		return eventBotError(c, fiber.ErrForbidden)
	}
	edit.Chats, edit.Bots = scope.canChat, scope.canEdit
	interest, err := s.repos.Event.EditEventBotInterest(c.Context(), scope.accountID, scope.eventID, scope.actorID, id, edit)
	if err != nil {
		return eventBotError(c, err)
	}
	if edit.Action == "confirm" {
		s.invalidateEventsCache(scope.accountID)
	}
	if s.hub != nil {
		s.hub.BroadcastToAccountWithPermission(scope.accountID, domain.PermEvents, "event_update", fiber.Map{"event_id": scope.eventID, "action": "bot_interest", "contact_id": id})
		if edit.Action == "confirm" && interest.ParticipantID != nil {
			s.hub.BroadcastToAccountWithPermission(scope.accountID, domain.PermEvents, ws.EventEventParticipantUpdate,
				fiber.Map{"event_id": scope.eventID, "action": "updated", "participant_id": *interest.ParticipantID})
		}
	}
	c.Set("Cache-Control", "no-store")
	return c.JSON(fiber.Map{"success": true, "interest": interest})
}
