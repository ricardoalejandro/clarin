package repository

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

type EventBotInterestFilter struct {
	Limit, Offset         int
	Board, Chats, Bots    bool
	Stage, Status, Search string
	ContactIDs            []uuid.UUID
}

type EventBotInterestPage struct {
	Interests   []domain.EventBotInterest `json:"interests"`
	Counts      map[string]int            `json:"counts"`
	StageCounts map[string]int            `json:"stage_counts"`
	Total       int                       `json:"total"`
}

var eventBotPrivateSummary = regexp.MustCompile(`(?i)@|https?://|www\.|[0-9]{5}|([0-9][ .()+-]*){7}|\b(dni|domicilio|dirección|celular|correo|teléfono|contraseña|clave|password|token|edad)\b`)

// Only a short provider-filtered intent summary can cross into Eventos.
// Never fall back to storing the WhatsApp message body.
func safeEventBotSummary(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) > 350 || strings.ContainsRune(text, 0) || eventBotPrivateSummary.MatchString(text) {
		return ""
	}
	return text
}

func eventBotNextAction(i domain.EventBotInterest, blocked, active bool) string {
	switch {
	case !active:
		return "Consultar historial"
	case blocked:
		return "No contactar"
	case i.NeedsReview:
		return "Revisar la conversación"
	case i.Paused:
		return "Continuar la atención personal"
	case i.Status == "confirmed":
		return "Inscripción confirmada"
	case i.Status == "declined":
		return "Cerrar sin seguimiento"
	case i.FollowupAt != nil:
		return "Seguimiento programado"
	case i.Status == "registering":
		return "Completar la inscripción"
	case i.Status == "evaluating":
		return "Esperar su decisión"
	default:
		return "Resolver consultas"
	}
}

// A virtual card is projected only until the same contact has a live CRM
// participation. Historical confirmations are not resurrected after removal.
const eventBotBoardScope = `
    FROM event_bot_interests i
    JOIN events e ON e.account_id=i.account_id AND e.id=i.event_id
    JOIN event_bot_profiles p ON p.account_id=i.account_id AND p.event_id=i.event_id
    JOIN contacts c ON c.account_id=i.account_id AND c.id=i.contact_id AND NOT c.is_group
    LEFT JOIN event_participants ep ON ep.event_id=i.event_id AND ep.contact_id=i.contact_id AND ep.membership_state='active'
    LEFT JOIN event_pipeline_stages st ON st.pipeline_id=e.pipeline_id AND st.id=CASE
        WHEN ep.id IS NOT NULL THEN ep.stage_id
        WHEN i.has_manual_stage THEN i.manual_stage_id ELSE (p.stage_map->>i.status)::uuid END
    LEFT JOIN messages m ON m.account_id=i.account_id AND m.id=i.last_message_id
    LEFT JOIN chats ch ON ch.account_id=i.account_id AND ch.id=m.chat_id AND ch.contact_id=c.id
        AND ch.device_id=m.device_id AND ch.jid NOT LIKE '%@g.us' AND ch.canonical_chat_id IS NULL
    LEFT JOIN bot_ai_sessions s ON s.account_id=i.account_id AND s.bot_id=i.source_bot_id
        AND s.chat_id=ch.id AND s.contact_id=c.id AND s.device_id=ch.device_id
    LEFT JOIN bot_ai_lines l ON l.account_id=s.account_id AND l.bot_id=s.bot_id AND l.device_id=s.device_id
    LEFT JOIN bot_ai_configs b ON b.account_id=l.account_id AND b.id=l.bot_id
    CROSS JOIN LATERAL (SELECT CASE WHEN s.paused AND s.reason NOT IN ('human','opt_out') THEN 'review' ELSE i.status END AS bucket) z
    WHERE i.account_id=$1 AND i.event_id=$2
        AND (NOT $3::boolean OR (ep.id IS NULL AND i.status<>'confirmed'))
        AND ($4::text='' OR strpos(lower(concat_ws(' ',c.custom_name,c.name,c.push_name,c.last_name,c.short_name,c.phone,c.email)),lower($4::text))>0)
        AND ($5::uuid[] IS NULL OR i.contact_id=ANY($5::uuid[]))`

const eventBotBoardFilter = `($6::text='' OR COALESCE(st.id::text,'none')=$6::text)
        AND ($7::text='' OR z.bucket=$7::text)`

func (r *EventRepository) EventBotInterestPage(ctx context.Context, accountID, eventID uuid.UUID, f EventBotInterestFilter) (EventBotInterestPage, error) {
	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return EventBotInterestPage{}, err
	}
	defer tx.Rollback(ctx)
	page, err := eventBotInterestPageTx(ctx, tx, accountID, eventID, f)
	if err != nil {
		return EventBotInterestPage{}, err
	}
	return page, tx.Commit(ctx)
}

func eventBotInterestPageTx(ctx context.Context, tx pgx.Tx, accountID, eventID uuid.UUID, f EventBotInterestFilter) (EventBotInterestPage, error) {
	result := EventBotInterestPage{Interests: []domain.EventBotInterest{}, Counts: map[string]int{}, StageCounts: map[string]int{}}
	if f.Limit < 1 || f.Limit > 200 || f.Offset < 0 || len(f.Search) > 512 || len(f.ContactIDs) > 200 ||
		f.Status != "" && f.Status != "review" && !validEventBotState(f.Status) {
		return result, EventBotInputError("Revisa la búsqueda, el estado o la paginación.")
	}
	if f.Stage != "" && f.Stage != "none" {
		id, err := uuid.Parse(f.Stage)
		if err != nil || id == uuid.Nil {
			return result, EventBotInputError("La etapa no es válida.")
		}
		f.Stage = id.String()
	}
	var p domain.EventBotProfile
	var status string
	var start, end *time.Time
	var seats eventBotSeats
	row := tx.QueryRow(ctx, "SELECT "+eventBotProfileFields+",e.status,e.event_date,e.event_end,"+eventBotOccupancy+eventBotProfileFrom, accountID, eventID)
	if err := row.Scan(append(eventBotFields(&p), &status, &start, &end, &seats)...); err != nil {
		return result, err
	}
	active := status == domain.EventStatusActive
	card, _ := publicEventBotCard(eventID, "", p, start, end, true, seats, time.Now())
	args := []any{accountID, eventID, f.Board, strings.TrimSpace(f.Search), f.ContactIDs, f.Stage, f.Status}
	rows, err := tx.Query(ctx, `SELECT st.id,z.bucket,count(*),count(*) FILTER (WHERE `+eventBotBoardFilter+`)`+eventBotBoardScope+`
        GROUP BY st.id,z.bucket`, args...)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var stage *uuid.UUID
		var bucket string
		var count, total int
		if err = rows.Scan(&stage, &bucket, &count, &total); err != nil {
			return result, err
		}
		if stage == nil {
			result.Counts[bucket] += count
		} else {
			result.StageCounts[stage.String()] += count
		}
		result.Total += total
	}
	if err = rows.Err(); err != nil {
		return result, err
	}
	if f.Offset >= result.Total {
		return result, nil
	}
	rows, err = tx.Query(ctx, `SELECT i.contact_id,
        COALESCE(NULLIF(BTRIM(c.custom_name),''),NULLIF(BTRIM(c.name),''),NULLIF(BTRIM(c.push_name),''),
            NULLIF(BTRIM(c.phone),''),NULLIF(BTRIM(c.email),''),'Sin nombre'),
        ep.id,i.status,i.session_ids,GREATEST(i.updated_at,s.updated_at),st.id,
        COALESCE(c.phone,''),c.do_not_contact,COALESCE(ep.status,''),
        CASE WHEN $10::boolean AND ch.id IS NOT NULL AND NOT COALESCE(m.is_edited,FALSE)
            AND NOT mcp_chat_message_hidden(m.account_id,m.id,m.is_revoked,m.is_view_once,m.mcp_hide_after) THEN i.summary ELSE '' END,
        CASE WHEN $10::boolean THEN ch.id END,COALESCE(s.paused,FALSE),z.bucket='review',
        CASE WHEN NOT c.do_not_contact AND b.enabled AND s.config_at=b.updated_at AND s.last_message_id=i.last_message_id AND NOT s.paused
            THEN s.followup_at END,
        s.id IS NOT NULL AND l.bot_id IS NOT NULL AND s.reason<>'opt_out'
        `+eventBotBoardScope+` AND `+eventBotBoardFilter+`
        ORDER BY i.updated_at DESC,i.contact_id LIMIT $8 OFFSET $9`, append(args, f.Limit, f.Offset, f.Chats)...)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var i domain.EventBotInterest
		var blocked, canManage bool
		var participantStatus string
		if err = rows.Scan(&i.ContactID, &i.Name, &i.ParticipantID, &i.Status, &i.SessionIDs, &i.UpdatedAt,
			&i.StageID, &i.Phone, &blocked, &participantStatus, &i.Summary, &i.ChatID, &i.Paused, &i.NeedsReview, &i.FollowupAt, &canManage); err != nil {
			return result, err
		}
		i.CanManage = active && f.Chats && canManage && !blocked
		i.CanResume = i.CanManage && i.Paused && f.Bots
		i.CanConfirm = active && !blocked && card.CanRegister && i.Status != "declined" && i.Status != "confirmed" &&
			participantStatus != "attended" && participantStatus != "no_show" && participantStatus != "confirmed"
		if !active || i.Status == "confirmed" || i.Status == "declined" {
			i.FollowupAt = nil
		}
		i.NextAction = eventBotNextAction(i, blocked, active)
		if i.Summary == "" {
			i.Summary = map[string]string{"interested": "Solicitó información del evento.", "evaluating": "Está considerando participar.",
				"registering": "Inició su inscripción. Falta confirmar.", "confirmed": "Confirmó su participación.", "declined": "Declinó participar."}[i.Status]
		}
		result.Interests = append(result.Interests, i)
	}
	return result, rows.Err()
}
