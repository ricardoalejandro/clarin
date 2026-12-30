package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

// Keep a result per requested row, even when several rows share one contact.
// An unlinked row can only show its own unclaimed history.
func (r *InteractionRepository) BatchLeadObservations(ctx context.Context, accountID uuid.UUID, ids []uuid.UUID, limit int) (map[string][]*domain.Interaction, error) {
	return r.batchObservations(ctx, accountID, ids, limit, nil)
}

func (r *InteractionRepository) BatchParticipantObservations(ctx context.Context, accountID, eventID uuid.UUID, ids []uuid.UUID, limit int) (map[string][]*domain.Interaction, error) {
	return r.batchObservations(ctx, accountID, ids, limit, &eventID)
}

func (r *InteractionRepository) batchObservations(ctx context.Context, accountID uuid.UUID, ids []uuid.UUID, limit int, eventID *uuid.UUID) (map[string][]*domain.Interaction, error) {
	if limit <= 0 {
		limit = 5
	}
	if limit > 20 {
		limit = 20
	}
	args := []any{accountID, ids, limit}
	targets := `SELECT l.id,l.contact_id FROM leads l WHERE l.account_id=$1 AND l.id=ANY($2::uuid[])`
	orphanSource := "i.lead_id"
	if eventID != nil {
		targets = `SELECT ep.id,COALESCE(ep.contact_id,l.contact_id) AS contact_id
		FROM event_participants ep JOIN events e ON e.id=ep.event_id AND e.account_id=$1
		LEFT JOIN leads l ON l.id=ep.lead_id AND l.account_id=e.account_id
		WHERE ep.id=ANY($2::uuid[]) AND e.id=$4`
		orphanSource = "i.participant_id"
		args = append(args, *eventID)
	}
	// Separate, disjoint paths let PostgreSQL stop at the first N rows of
	// the contact index. Do not partition by a source or by the entire account.
	const fields = `i.id,i.contact_id,i.type,i.direction,i.outcome,i.notes,i.formatted,i.created_by,i.transfer_author_name,
		i.source_label,i.created_at,i.is_pinned,i.pinned_at`
	rows, err := r.db.Query(ctx, `WITH targets AS (`+targets+`)
		SELECT t.id,i.id,i.contact_id,COALESCE(i.type,''),i.direction,i.outcome,i.notes,COALESCE(i.formatted,FALSE),i.created_by,
			COALESCE(NULLIF(BTRIM(u.display_name),''),NULLIF(BTRIM(u.username),''),NULLIF(BTRIM(u.email),''),i.transfer_author_name),
			COALESCE(i.source_label,''),COALESCE(i.created_at,now()),COALESCE(i.is_pinned,FALSE),i.pinned_at
		FROM targets t
		LEFT JOIN LATERAL (
			SELECT * FROM (
				SELECT `+fields+` FROM `+ContactObservationRowsSQL+` i
				WHERE i.account_id=$1 AND i.contact_id=t.contact_id
				UNION ALL
				SELECT `+fields+` FROM interactions i
				WHERE i.account_id=$1 AND t.contact_id IS NULL AND i.contact_id IS NULL AND `+orphanSource+`=t.id
			) i `+observationOrderSQL+` LIMIT $3
		) i ON TRUE
		LEFT JOIN users u ON u.id=i.created_by
		ORDER BY t.id, (i.type='note' AND i.is_pinned) DESC,i.pinned_at DESC NULLS LAST,i.created_at DESC,i.id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string][]*domain.Interaction, len(ids))
	for rows.Next() {
		var targetID uuid.UUID
		var id *uuid.UUID
		item := &domain.Interaction{AccountID: accountID}
		if err := rows.Scan(&targetID, &id, &item.ContactID, &item.Type, &item.Direction, &item.Outcome, &item.Notes, &item.Formatted, &item.CreatedBy,
			&item.CreatedByName, &item.SourceLabel, &item.CreatedAt, &item.IsPinned, &item.PinnedAt); err != nil {
			return nil, err
		}
		key := targetID.String()
		if id == nil {
			result[key] = []*domain.Interaction{}
			continue
		}
		item.ID = *id
		result[key] = append(result[key], item)
	}
	return result, rows.Err()
}
