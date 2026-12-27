package api

import (
	"fmt"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/formula"
	"github.com/naperu/clarin/internal/repository"
)

func invalidKanbanFilter(c *fiber.Ctx) error {
	return c.Status(400).JSON(fiber.Map{"success": false, "error": "Revisa los filtros del tablero."})
}

// The visible board, preview and commit share the exact same predicates.
// Invalid formulae fail closed so they cannot silently broaden a batch.
func leadBoardFilter(c *fiber.Ctx, accountID uuid.UUID, allStatuses bool) (string, []any, error) {
	// Parse query params
	pipelineID := c.Query("pipeline_id")
	search := strings.TrimSpace(c.Query("search"))
	tagNamesRaw := c.Query("tag_names")
	tagMode := strings.ToUpper(c.Query("tag_mode", "OR"))
	excludeTagNamesRaw := c.Query("exclude_tag_names")
	tagFormulaRaw := c.Query("tag_formula")
	stageIDsRaw := c.Query("stage_ids")
	// Parse device_ids
	deviceIDs := c.Context().QueryArgs().PeekMulti("device_ids")
	var deviceUUIDs []uuid.UUID
	for _, did := range deviceIDs {
		if id, err := uuid.Parse(string(did)); err == nil {
			deviceUUIDs = append(deviceUUIDs, id)
		}
	}

	// Parse tag names
	var tagNames []string
	if tagNamesRaw != "" {
		tagNames = strings.Split(tagNamesRaw, ",")
	}
	var excludeTagNames []string
	if excludeTagNamesRaw != "" {
		excludeTagNames = strings.Split(excludeTagNamesRaw, ",")
	}

	// Parse stage_ids filter
	var stageIDs []string
	if stageIDsRaw != "" {
		stageIDs = strings.Split(stageIDsRaw, ",")
	}

	// Build WHERE clause dynamically
	args := []interface{}{accountID}
	argIdx := 2
	whereClauses := leadBaseWhereClauses("$1")
	if !allStatuses {
		whereClauses = leadWhereClauses("$1", c.Query("lifecycle"), c.Query("status_filter", "active"))
	}

	addLeadPipelineWhere(pipelineID, &whereClauses, &args, &argIdx)

	if search != "" {
		searchPattern := "%" + strings.ToLower(search) + "%"
		whereClauses = append(whereClauses, repository.CRMUsernamePredicate(search, canonicalLeadSearchClause(argIdx, true), argIdx, false))
		args = append(args, searchPattern)
		argIdx++
	}

	if len(deviceUUIDs) > 0 {
		whereClauses = append(whereClauses, fmt.Sprintf("l.jid IN (SELECT DISTINCT jid FROM chats WHERE account_id=$1 AND device_id = ANY($%d))", argIdx))
		args = append(args, deviceUUIDs)
		argIdx++
	}

	if tagFormulaRaw != "" {
		fSQL, newArgs, newIdx, fErr := buildAdvancedFormulaSQLAll(tagFormulaRaw, accountID, args, argIdx)
		if fErr != nil {
			return "", nil, fErr
		} else if fSQL == "" {
			return "", nil, fiber.ErrBadRequest
		} else {
			whereClauses = append(whereClauses, fSQL)
			args = newArgs
			argIdx = newIdx
		}
	} else if len(tagNames) > 0 || len(excludeTagNames) > 0 {
		tagSQL, newArgs, newIdx := buildTagFormulaSQL(tagNames, excludeTagNames, tagMode, accountID, args, argIdx)
		if tagSQL != "" {
			whereClauses = append(whereClauses, tagSQL)
			args = newArgs
			argIdx = newIdx
		}
	}

	if len(stageIDs) > 0 {
		var validStageUUIDs []uuid.UUID
		for _, sid := range stageIDs {
			if id, err := uuid.Parse(strings.TrimSpace(sid)); err == nil {
				validStageUUIDs = append(validStageUUIDs, id)
			}
		}
		if len(validStageUUIDs) > 0 {
			whereClauses = append(whereClauses, fmt.Sprintf("l.stage_id = ANY($%d)", argIdx))
			args = append(args, validStageUUIDs)
			argIdx++
		}
	}

	addDateFilter(c, "l", leadDateFields, &whereClauses, &args, &argIdx)
	addKommoSyncFilter(c.Query("kommo_sync", "all"), &whereClauses)

	return strings.Join(whereClauses, " AND "), args, nil

}

func participantBoardFilter(c *fiber.Ctx, eventID uuid.UUID) (string, []any, error) {
	search := strings.TrimSpace(c.Query("search"))
	tagNamesRaw := c.Query("tag_names")
	tagMode := strings.ToUpper(c.Query("tag_mode", "OR"))
	excludeTagNamesRaw := c.Query("exclude_tag_names")
	tagFormulaRaw := c.Query("tag_formula")
	stageIDsRaw := c.Query("stage_ids")
	var hasPhone *bool
	if hp := c.Query("has_phone"); hp == "true" {
		t := true
		hasPhone = &t
	}

	// Build WHERE clause for participants
	args := []interface{}{eventID}
	argIdx := 2
	whereClauses := []string{"p.event_id = $1", "p.membership_state = 'active'"}

	if search != "" {
		searchPattern := "%" + strings.ToLower(search) + "%"
		whereClauses = append(whereClauses, repository.CRMUsernamePredicate(search, canonicalParticipantSearchClause(argIdx), argIdx, true))
		args = append(args, searchPattern)
		argIdx++
	}

	var tagNames []string
	if tagNamesRaw != "" {
		tagNames = strings.Split(tagNamesRaw, ",")
	}
	var excludeTagNames []string
	if excludeTagNamesRaw != "" {
		excludeTagNames = strings.Split(excludeTagNamesRaw, ",")
	}

	if tagFormulaRaw != "" {
		ast, parseErr := formula.Parse(tagFormulaRaw)
		if parseErr != nil || ast == nil {
			return "", nil, fiber.ErrBadRequest
		}
		innerSQL, innerArgs, buildErr := formula.BuildSQLForParticipants(ast, eventID)
		if buildErr != nil || innerSQL == "" {
			return "", nil, fiber.ErrBadRequest
		}
		remappedSQL := formula.RemapSQLParams(innerSQL, len(innerArgs), argIdx)
		whereClauses = append(whereClauses, fmt.Sprintf("p.id IN (%s)", remappedSQL))
		args = append(args, innerArgs...)
		argIdx += len(innerArgs)
	} else if len(tagNames) > 0 || len(excludeTagNames) > 0 {
		if len(tagNames) > 0 {
			if tagMode == "AND" {
				whereClauses = append(whereClauses, fmt.Sprintf(
					"p.id IN (SELECT p2.id FROM event_participants p2 LEFT JOIN leads ll ON ll.id = p2.lead_id JOIN contact_tags ct ON ct.contact_id = COALESCE(p2.contact_id, ll.contact_id) JOIN tags t ON t.id = ct.tag_id WHERE p2.event_id = $1 AND t.name = ANY($%d) GROUP BY p2.id HAVING COUNT(DISTINCT t.name) = $%d)",
					argIdx, argIdx+1,
				))
				args = append(args, tagNames, len(tagNames))
				argIdx += 2
			} else {
				whereClauses = append(whereClauses, fmt.Sprintf(
					"p.id IN (SELECT p2.id FROM event_participants p2 LEFT JOIN leads ll ON ll.id = p2.lead_id JOIN contact_tags ct ON ct.contact_id = COALESCE(p2.contact_id, ll.contact_id) JOIN tags t ON t.id = ct.tag_id WHERE p2.event_id = $1 AND t.name = ANY($%d))",
					argIdx,
				))
				args = append(args, tagNames)
				argIdx++
			}
		}
		if len(excludeTagNames) > 0 {
			whereClauses = append(whereClauses, fmt.Sprintf(
				"p.id NOT IN (SELECT p2.id FROM event_participants p2 LEFT JOIN leads ll ON ll.id = p2.lead_id JOIN contact_tags ct ON ct.contact_id = COALESCE(p2.contact_id, ll.contact_id) JOIN tags t ON t.id = ct.tag_id WHERE p2.event_id = $1 AND t.name = ANY($%d))",
				argIdx,
			))
			args = append(args, excludeTagNames)
			argIdx++
		}
	}

	if hasPhone != nil && *hasPhone {
		whereClauses = append(whereClauses, "NULLIF(BTRIM("+canonicalParticipantPhoneExpr+"),'') IS NOT NULL")
	}

	if stageIDsRaw != "" {
		var validStageIDs []uuid.UUID
		for _, sid := range strings.Split(stageIDsRaw, ",") {
			if id, err := uuid.Parse(strings.TrimSpace(sid)); err == nil {
				validStageIDs = append(validStageIDs, id)
			}
		}
		if len(validStageIDs) > 0 {
			whereClauses = append(whereClauses, fmt.Sprintf("p.stage_id = ANY($%d)", argIdx))
			args = append(args, validStageIDs)
			argIdx++
		}
	}

	addDateFilter(c, "p", participantDateFields, &whereClauses, &args, &argIdx)

	return strings.Join(whereClauses, " AND "), args, nil

}
