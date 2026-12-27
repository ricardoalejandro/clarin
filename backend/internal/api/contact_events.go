package api

import (
	"encoding/json"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

// Mounted behind PermEvents. A participant ID, never a lead ID, is the write target.
func (s *Server) handleContactMemberships(c *fiber.Ctx) error {
	accountID := c.Locals("account_id").(uuid.UUID)
	contactID, err := uuid.Parse(c.Params("contactID"))
	offset := c.QueryInt("offset", 0)
	if err != nil || offset < 0 {
		return fiber.NewError(400, "Contacto o página inválidos")
	}
	const size = 25
	rows, err := s.repos.DB().Query(c.Context(), `
 SELECT e.id, ep.id, e.name, e.status, ep.stage_id, COALESCE((
   SELECT jsonb_agg(jsonb_build_object('id',st.id,'name',st.name,'color',st.color) ORDER BY st.position,st.created_at,st.id)
   FROM event_pipeline_stages st JOIN event_pipelines p ON p.id=st.pipeline_id
   WHERE p.account_id=e.account_id AND p.id=e.pipeline_id
 ),'[]'::jsonb)
 FROM event_participants ep JOIN events e ON e.id=ep.event_id
 JOIN contacts c ON c.id=ep.contact_id AND c.account_id=e.account_id
 WHERE e.account_id=$1 AND c.id=$2 AND ep.membership_state='active'
 ORDER BY (e.status='active') DESC, COALESCE(e.event_date,e.created_at) DESC, ep.id
 LIMIT $3 OFFSET $4`, accountID, contactID, size+1, offset)
	if err != nil {
		return fiber.NewError(500, "No se pudieron consultar las participaciones")
	}
	defer rows.Close()
	items := make([]fiber.Map, 0, size)
	for rows.Next() {
		var eventID, participantID uuid.UUID
		var stage *uuid.UUID
		var name, status string
		var stages json.RawMessage
		if err = rows.Scan(&eventID, &participantID, &name, &status, &stage, &stages); err != nil {
			return fiber.NewError(500, "No se pudo leer la participación")
		}
		items = append(items, fiber.Map{"event_id": eventID, "participant_id": participantID, "name": name, "status": status, "stage_id": stage, "stages": stages})
	}
	if rows.Err() != nil {
		return fiber.NewError(500, "No se pudieron consultar las participaciones")
	}
	return c.JSON(fiber.Map{"success": true, "memberships": items[:min(len(items), size)], "has_more": len(items) > size})
}

func (s *Server) handleReactivateEvent(c *fiber.Ctx) error {
	accountID, actor := c.Locals("account_id").(uuid.UUID), c.Locals("user_id").(uuid.UUID)
	id, err := uuid.Parse(c.Params("id"))
	var req struct {
		Expected *time.Time `json:"expected_updated_at"`
		Confirm  bool       `json:"confirm"`
	}
	if err != nil || c.BodyParser(&req) != nil || !req.Confirm || req.Expected == nil {
		return fiber.NewError(400, "Confirma la reactivación de esta versión del evento")
	}
	event, err := s.services.Event.GetByID(c.Context(), id)
	if err != nil || event == nil || event.AccountID != accountID {
		return fiber.NewError(404, "Evento no encontrado")
	}
	if event.Status != domain.EventStatusCompleted {
		return writeEventMembershipError(c, repository.ErrEventStatusConflict)
	}
	event.ExpectedUpdatedAt = req.Expected
	impact, err := s.repos.Event.ReactivateCompleted(c.Context(), event, &actor)
	if err != nil {
		return writeEventMembershipError(c, err)
	}
	s.invalidateEventsCache(accountID)
	if s.hub != nil {
		s.broadcastEventMembership(accountID, id, "event_activated_reconciled", impact)
		s.hub.BroadcastToAccount(accountID, "event_update", map[string]interface{}{"event_id": id.String(), "action": "configuration_updated", "updated_at": event.UpdatedAt})
	}
	return c.JSON(fiber.Map{"success": true, "event": event, "membership_impact": impact})
}
