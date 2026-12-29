package api

import (
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/metastudio"
	"github.com/naperu/clarin/internal/repository"
)

func planCursor(c *fiber.Ctx) (time.Time, uuid.UUID, bool) {
	if c.Query("before") == "" && c.Query("id") == "" {
		return metaFuture, uuid.Nil, true
	}
	before, err := time.Parse(time.RFC3339Nano, c.Query("before"))
	id, e := uuid.Parse(c.Query("id"))
	return before, id, err == nil && e == nil && id != uuid.Nil
}

func (m *metaStudio) plans(c *fiber.Ctx) error {
	before, after, ok := planCursor(c)
	if !ok {
		return metaBad(c)
	}
	rows, err := m.store.Plans(c.Context(), metaCaller(c).MetaActor, metaLimit+1, before, after)
	if err != nil {
		return metaFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "plans": rows[:min(len(rows), metaLimit)], "has_more": len(rows) > metaLimit})
}

func (m *metaStudio) plan(c *fiber.Ctx) error {
	before, after, ok := planCursor(c)
	id, err := messagingID(c)
	if !ok || err != nil || id == uuid.Nil {
		return metaBad(c)
	}
	p, rows, err := m.store.PlanPage(c.Context(), metaCaller(c).MetaActor, id, metaLimit+1, before, after)
	if errors.Is(err, pgx.ErrNoRows) {
		return mcpFail(c, 404, "No se encontró la campaña en tu espacio de Clarín.")
	}
	if err != nil {
		return metaFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "plan": p, "operations": rows[:min(len(rows), metaLimit)], "has_more": len(rows) > metaLimit})
}

func validPlanChange(in *repository.MetaPlanChange) bool {
	if in.ID == uuid.Nil || in.Revision < 0 || (in.Action == "create") != (in.Revision == 0) {
		return false
	}
	switch in.Action {
	case "create", "edit":
		in.Name = strings.TrimSpace(in.Name)
		in.Goal = strings.TrimSpace(in.Goal)
		if !metastudio.ValidTitle(in.Name) || strings.IndexFunc(in.Name, unicode.IsControl) >= 0 ||
			(in.Goal != "" && (!metastudio.ValidTitle(in.Goal) || strings.IndexFunc(in.Goal, unicode.IsControl) >= 0)) {
			return false
		}
	case "add", "remove", "delete":
		if in.Name != "" || in.Goal != "" {
			return false
		}
	default:
		return false
	}
	if in.Action == "delete" || in.Action == "edit" {
		return len(in.Items) == 0
	}
	if len(in.Items) == 0 || len(in.Items) > 100 {
		return false
	}
	ids := map[uuid.UUID]bool{}
	for _, item := range in.Items {
		if item.ID == uuid.Nil || item.Revision < 1 || ids[item.ID] {
			return false
		}
		ids[item.ID] = true
	}
	return true
}

// Local organization is available even with read-only provider grants.
// There is no connection token, remote campaign ID, publish or spend here.
func (m *metaStudio) changePlan(c *fiber.Ctx) error {
	var in repository.MetaPlanChange
	if !metaJSON(c, &in, 16<<10) || !validPlanChange(&in) || m.store.Cipher == nil {
		return metaBad(c)
	}
	if err := m.store.ChangePlan(c.Context(), metaCaller(c).MetaActor, in); err != nil {
		if errors.Is(err, repository.ErrMetaConflict) {
			return mcpFail(c, 409, "La campaña o la selección cambió. Actualiza la actividad antes de continuar.")
		}
		return metaFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "id": in.ID})
}
