package repository

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const noMergeStage = "__unassigned__"

type ReviewEventStage struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type ReviewEventChoice struct {
	EventID uuid.UUID          `json:"event_id"`
	Name    string             `json:"name"`
	Stages  []ReviewEventStage `json:"stages"`
}

// Only existing stages of active memberships can be selected. Unassigned
// is a real option, represented by SQL NULL when persisted.
func reviewEventChoices(ctx context.Context, tx pgx.Tx, accountID uuid.UUID, ids []uuid.UUID) ([]ReviewEventChoice, error) {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT e.id,e.name,COALESCE(ep.stage_id::text,$3::text),
			CASE WHEN ep.stage_id IS NULL THEN 'Sin etapa' ELSE s.name END
		FROM event_participants ep
		JOIN events e ON e.id=ep.event_id AND e.account_id=$1
		LEFT JOIN event_pipeline_stages s ON s.id=ep.stage_id AND s.pipeline_id=e.pipeline_id
		WHERE ep.contact_id=ANY($2::uuid[]) AND ep.membership_state='active' AND e.status='active'
		ORDER BY 1,3`, accountID, ids, noMergeStage)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []ReviewEventChoice{}
	var current ReviewEventChoice
	for rows.Next() {
		var eventID uuid.UUID
		var name, id string
		var stageName *string
		if err := rows.Scan(&eventID, &name, &id, &stageName); err != nil {
			return nil, err
		}
		if stageName == nil {
			return nil, reviewError("Hay una etapa que ya no corresponde al evento. Actualiza su configuración antes de combinar.")
		}
		if eventID != current.EventID {
			if len(current.Stages) > 1 {
				result = append(result, current)
			}
			current = ReviewEventChoice{EventID: eventID, Name: name}
		}
		current.Stages = append(current.Stages, ReviewEventStage{ID: id, Name: *stageName})
	}
	if len(current.Stages) > 1 {
		result = append(result, current)
	}
	return result, rows.Err()
}

func validateMergeStages(conflicts []ReviewEventChoice, choices map[string]string) error {
	if len(choices) != len(conflicts) {
		return reviewError("Revisa las etapas en conflicto antes de combinar.")
	}
	for _, event := range conflicts {
		selected := choices[event.EventID.String()]
		found := false
		for _, stage := range event.Stages {
			if selected == stage.ID {
				found = true
				break
			}
		}
		if !found {
			return reviewError("Selecciona una de las etapas disponibles para cada evento.")
		}
	}
	return nil
}

func (r *ContactRepository) mergeEventParticipants(ctx context.Context, tx pgx.Tx, accountID, keepID uuid.UUID, mergeIDs []uuid.UUID, choices map[string]string) error {
	ids := append([]uuid.UUID{keepID}, mergeIDs...)
	if _, err := tx.Exec(ctx, `SELECT ep.id FROM events e JOIN event_participants ep ON ep.event_id=e.id
		WHERE e.account_id=$1 AND ep.contact_id=ANY($2::uuid[]) ORDER BY e.id,ep.id FOR UPDATE OF e,ep`, accountID, ids); err != nil {
		return err
	}
	conflicts, err := reviewEventChoices(ctx, tx, accountID, ids)
	if err != nil {
		return err
	}
	if err := validateMergeStages(conflicts, choices); err != nil {
		return err
	}
	decision, err := json.Marshal(choices)
	if err != nil {
		return err
	}

	// All members are ranked together, including events with no participation
	// for the retained contact. Prefer the chosen active record, then keepID.
	if _, err := tx.Exec(ctx, `
		CREATE TEMP TABLE contact_merge_event_map ON COMMIT DROP AS
		WITH ranked AS (
			SELECT ep.id, e.id AS event_id, e.status AS event_status, ep.membership_state,ep.status,
				ep.stage_id,ep.lead_id,ep.next_action,ep.next_action_date,
				first_value(ep.id) OVER (PARTITION BY e.id ORDER BY
					(ep.membership_state='active') DESC,
					(COALESCE(ep.stage_id::text,$5::text)=($4::jsonb ->> e.id::text)) DESC NULLS LAST,
					(ep.contact_id=$2) DESC,ep.id) AS dst_id,
				count(*) OVER(PARTITION BY e.id) AS n
			FROM event_participants ep JOIN events e ON e.id=ep.event_id AND e.account_id=$1
			WHERE ep.contact_id=ANY($3::uuid[])
		)
		SELECT * FROM ranked WHERE n>1
	`, accountID, keepID, ids, decision, noMergeStage); err != nil {
		return err
	}

	var unsafe bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT FROM contact_merge_event_map m GROUP BY event_id,event_status
		HAVING event_status IS DISTINCT FROM 'active'
		    OR COUNT(DISTINCT status)>1
		    OR COUNT(DISTINCT lead_id)>1
		    OR COUNT(DISTINCT ROW(next_action,next_action_date)) FILTER (WHERE next_action IS NOT NULL OR next_action_date IS NOT NULL)>1
		    OR (BOOL_AND(membership_state<>'active') AND COUNT(DISTINCT COALESCE(stage_id::text,''))>1)
	)`).Scan(&unsafe); err != nil {
		return err
	}
	if unsafe {
		return reviewError("Hay participaciones de un evento cerrado o con estados, tareas o etapas incompatibles. Revisa sus datos antes de combinar.")
	}
	if _, err := tx.Exec(ctx, `SELECT le.id FROM event_logbook_entries le JOIN contact_merge_event_map m ON le.participant_id=m.id
		ORDER BY le.id FOR UPDATE OF le`); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT FROM event_logbook_entries le JOIN contact_merge_event_map m ON le.participant_id=m.id
		LEFT JOIN event_logbooks b ON b.id=le.logbook_id AND b.event_id=m.event_id AND b.account_id=$1
		GROUP BY le.logbook_id,m.dst_id
		HAVING BOOL_OR(b.id IS NULL) OR COUNT(DISTINCT ROW(le.capture_stage_key,le.stage_id,le.stage_name,le.stage_color,le.stage_position,le.notes))>1
	)`, accountID).Scan(&unsafe); err != nil {
		return err
	}
	if unsafe {
		return reviewError("Hay anotaciones o etapas distintas para la misma bitácora. Revisa esas participaciones antes de combinar.")
	}
	for _, query := range []string{
		`INSERT INTO participant_tags(participant_id,tag_id)
		 SELECT DISTINCT m.dst_id,pt.tag_id FROM participant_tags pt JOIN contact_merge_event_map m ON pt.participant_id=m.id
		 WHERE m.id<>m.dst_id ON CONFLICT DO NOTHING`,
		`WITH entries AS (
			SELECT le.id,row_number() OVER(PARTITION BY le.logbook_id,m.dst_id ORDER BY (m.id=m.dst_id) DESC,le.id) AS rn
			FROM event_logbook_entries le JOIN contact_merge_event_map m ON le.participant_id=m.id
		)
		DELETE FROM event_logbook_entries le USING entries x WHERE x.id=le.id AND x.rn>1`,
		`UPDATE event_logbook_entries le SET participant_id=m.dst_id FROM contact_merge_event_map m WHERE le.participant_id=m.id AND m.id<>m.dst_id`,
		`WITH summary AS (
			SELECT m.dst_id, string_agg(DISTINCT NULLIF(ep.notes,''),E'\n' ORDER BY NULLIF(ep.notes,'')) AS notes,
			      max(ep.next_action) AS next_action, max(ep.next_action_date) AS next_action_date,
			      min(ep.invited_at) AS invited_at,min(ep.confirmed_at) AS confirmed_at,min(ep.attended_at) AS attended_at,
			      (array_agg(ep.lead_id) FILTER (WHERE ep.lead_id IS NOT NULL))[1] AS lead_id
			FROM contact_merge_event_map m JOIN event_participants ep ON ep.id=m.id
			GROUP BY m.dst_id
		)
		UPDATE event_participants ep SET notes=COALESCE(s.notes,ep.notes),lead_id=s.lead_id,
		      next_action=s.next_action,next_action_date=s.next_action_date,invited_at=s.invited_at,
		      confirmed_at=s.confirmed_at,attended_at=s.attended_at,updated_at=NOW()
		FROM summary s WHERE ep.id=s.dst_id`,
	} {
		if _, err := tx.Exec(ctx, query); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE interactions i SET participant_id=m.dst_id,contact_id=COALESCE(i.contact_id,$2)
		FROM contact_merge_event_map m WHERE i.account_id=$1 AND i.participant_id=m.id AND m.id<>m.dst_id`, accountID, keepID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE crm_audit_events a SET participant_id=m.dst_id
		FROM contact_merge_event_map m WHERE a.account_id=$1 AND a.participant_id=m.id AND m.id<>m.dst_id`, accountID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM event_participants ep USING contact_merge_event_map m WHERE ep.id=m.id AND m.id<>m.dst_id`); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE event_participants ep SET contact_id=$2,updated_at=NOW()
		FROM events e WHERE e.id=ep.event_id AND e.account_id=$1 AND ep.contact_id=ANY($3::uuid[])`, accountID, keepID, mergeIDs)
	return err
}
