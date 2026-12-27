package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/ws"
)

type kanbanSelection struct {
	ID      uuid.UUID       `json:"id"`
	StageID json.RawMessage `json:"stage_id"`
}
type kanbanRequest struct {
	Scope       string            `json:"scope"`
	Items       []kanbanSelection `json:"items"`
	Columns     []*uuid.UUID      `json:"columns"`
	Target      json.RawMessage   `json:"stage_id"`
	OperationID string            `json:"operation_id"`
	Reason      string            `json:"close_reason"`
	Review      string            `json:"review"`
}

func (req kanbanRequest) applyScope(m *repository.KanbanMove) error {
	alias := "l"
	if m.EventID != nil {
		alias = "p"
	}
	m.Scope = req.Scope
	switch req.Scope {
	case "selection":
		if len(req.Items) == 0 || len(req.Columns) != 0 {
			return fiber.ErrBadRequest
		}
		ids := make([]uuid.UUID, 0, len(req.Items))
		m.Selection = make(map[uuid.UUID]*uuid.UUID, len(req.Items))
		for _, item := range req.Items {
			from, err := parseCRMStageTarget(item.StageID)
			if err != nil || item.ID == uuid.Nil {
				return fiber.ErrBadRequest
			}
			if _, duplicate := m.Selection[item.ID]; duplicate {
				return fiber.ErrBadRequest
			}
			m.Selection[item.ID] = from
			ids = append(ids, item.ID)
		}
		m.Args = append(m.Args, ids)
		m.Where += fmt.Sprintf(" AND %s.id=ANY($%d::uuid[])", alias, len(m.Args))
	case "column", "filtered":
		if len(req.Items) > 0 || len(req.Columns) == 0 || req.Scope == "column" && len(req.Columns) != 1 {
			return fiber.ErrBadRequest
		}
		ids := make([]uuid.UUID, 0, len(req.Columns))
		withNull := false
		for _, id := range req.Columns {
			if id == nil {
				withNull = true
				continue
			}
			if *id == uuid.Nil {
				return fiber.ErrBadRequest
			}
			ids = append(ids, *id)
		}
		m.Args = append(m.Args, ids, withNull)
		m.Where += fmt.Sprintf(" AND (%s.stage_id=ANY($%d::uuid[]) OR ($%d::boolean AND %s.stage_id IS NULL))", alias, len(m.Args)-1, len(m.Args), alias)
	default:
		return fiber.ErrBadRequest
	}
	return nil
}

func validKanbanFilters(c *fiber.Ctx, participants bool) bool {
	for _, id := range c.Context().QueryArgs().PeekMulti("device_ids") {
		if _, err := uuid.Parse(string(id)); err != nil {
			return false
		}
	}
	if raw := c.Query("stage_ids"); raw != "" {
		if _, err := parseStrictUniqueUUIDs(strings.Split(raw, ",")); err != nil {
			return false
		}
	}
	fields := leadDateFields
	if participants {
		fields = participantDateFields
	}
	for _, key := range []string{"date_from", "date_to"} {
		if raw := c.Query(key); raw != "" {
			if _, err := time.Parse(time.RFC3339, raw); err != nil || !fields[c.Query("date_field")] {
				return false
			}
		}
	}
	return true
}

func (s *Server) handleKanbanMove(participants, preview bool) fiber.Handler {
	return func(c *fiber.Ctx) error {
		m := repository.KanbanMove{AccountID: c.Locals("account_id").(uuid.UUID), ActorID: c.Locals("user_id").(uuid.UUID), Preview: preview}
		var req kanbanRequest
		if err := c.BodyParser(&req); err != nil || !validKanbanFilters(c, participants) {
			return invalidKanbanFilter(c)
		}
		var err error
		m.OperationID, err = parseOptionalCRMOperationID(req.OperationID)
		if err != nil || m.OperationID == "" {
			return invalidKanbanFilter(c)
		}
		m.Target, err = parseCRMStageTarget(req.Target)
		if err != nil {
			return invalidKanbanFilter(c)
		}
		m.Reason = req.Reason
		m.Review = req.Review
		if participants {
			eventID, parseErr := uuid.Parse(c.Params("id"))
			if parseErr != nil {
				return invalidKanbanFilter(c)
			}
			m.EventID = &eventID
			m.Where, m.Args, err = participantBoardFilter(c, eventID)
		} else {
			pipeline, parseErr := uuid.Parse(c.Query("pipeline_id"))
			if parseErr != nil || normalizeLeadLifecycle(c.Query("lifecycle"), c.Query("status_filter")) == leadLifecycleTrash {
				return invalidKanbanFilter(c)
			}
			m.PipelineID = &pipeline
			m.Where, m.Args, err = leadBoardFilter(c, m.AccountID, false)
		}
		if err != nil || req.applyScope(&m) != nil {
			return invalidKanbanFilter(c)
		}
		result, err := s.repos.MoveKanban(c.Context(), m, []byte(s.cfg.JWTSecret))
		switch {
		case errors.Is(err, repository.ErrKanbanConflict):
			return c.Status(409).JSON(fiber.Map{"success": false, "error": "Cambió el conjunto de tarjetas o el destino. Revisa la selección y vuelve a intentarlo."})
		case errors.Is(err, repository.ErrEventMembershipFrozen), errors.Is(err, repository.ErrEventStageMismatch):
			return writeEventParticipantMutationError(c, err)
		case errors.Is(err, pgx.ErrNoRows), errors.Is(err, repository.ErrLostReasonRequired), errors.Is(err, repository.ErrLeadsDisabled), errors.Is(err, repository.ErrLeadPolicyConflict), errors.Is(err, repository.ErrLeadAutomationDisabled):
			return writeCRMError(c, err)
		case err != nil:
			return c.Status(500).JSON(fiber.Map{"success": false, "error": "No se pudo confirmar el movimiento. Actualiza el tablero antes de reintentar."})
		}
		if !preview {
			s.publishKanbanMove(c.Context(), m, result)
		}
		return c.JSON(fiber.Map{"success": true, "operation_id": m.OperationID, "result": result})
	}
}

// Send a bounded invalidation for the exact board. Each client reconciles
// its own loaded, filtered window; large batches need no unbounded WS payload.
func (s *Server) publishKanbanMove(ctx context.Context, m repository.KanbanMove, result repository.KanbanResult) {
	payload := fiber.Map{"action": "board_stage_changed", "operation_id": m.OperationID, "result": result}
	if result.Count <= 200 {
		payload["ids"] = result.IDs
	}
	if m.EventID != nil {
		payload["event_id"] = m.EventID.String()
		if s.hub != nil {
			s.hub.BroadcastToAccount(m.AccountID, ws.EventEventParticipantUpdate, payload)
		}
		return
	}
	s.invalidateLeadsCache(m.AccountID)
	if s.cache != nil {
		keys := make([]string, 0, 500)
		for _, id := range result.IDs {
			keys = append(keys, "lead_detail:"+id.String())
			if len(keys) == cap(keys) {
				_ = s.cache.Del(ctx, keys...)
				keys = keys[:0]
			}
		}
		if len(keys) > 0 {
			_ = s.cache.Del(ctx, keys...)
		}
	}
	payload["pipeline_id"] = m.PipelineID.String()
	if s.hub != nil {
		s.hub.BroadcastToAccount(m.AccountID, ws.EventLeadUpdate, payload)
	}
	if m.Target != nil && s.services != nil && s.services.Automation != nil {
		if activity, err := s.captureCommercialActivity(ctx, m.AccountID); err == nil {
			// One producer for this batch, never one goroutine per card.
			go func() {
				triggers, err := s.repos.Automation.GetByTrigger(activity, m.AccountID, domain.AutoTriggerLeadStageChanged)
				if err != nil || len(triggers) == 0 {
					return
				}
				for _, id := range result.IDs {
					s.services.Automation.TriggerLeadStageChanged(activity, m.AccountID, id, *m.Target)
				}
			}()
		}
	}
}
