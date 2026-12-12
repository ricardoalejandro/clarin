package repository

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

const eventBotProfileFields = `
    COALESCE(p.revision,0), COALESCE(p.enabled,FALSE), COALESCE(p.registration_open,FALSE),
    COALESCE(p.description,''), COALESCE(p.image_url,''), COALESCE(p.location,''), COALESCE(p.price,''),
    COALESCE(p.requirements,''), COALESCE(p.faq,''), COALESCE(p.timezone,'America/Lima'),
    COALESCE(p.schedule_mode,'legacy'), COALESCE(p.sessions,'[]'::jsonb)`

func eventBotFields(p *domain.EventBotProfile) []any {
	return []any{&p.Revision, &p.Enabled, &p.RegistrationOpen, &p.Description, &p.ImageURL, &p.Location, &p.Price,
		&p.Requirements, &p.FAQ, &p.Timezone, &p.ScheduleMode, &p.Sessions}
}

// This aggregate runs only over the selected event's live roster. An inactive
// historical participant does not consume a seat, nor does a mere inquiry.
const eventBotOccupancy = `(
    SELECT COALESCE(jsonb_object_agg(t.bucket,t.used),'{}'::jsonb)
    FROM (
        SELECT COALESCE(slot.id::text,'all') AS bucket, COUNT(*)::int AS used
        FROM event_participants ep
        LEFT JOIN event_bot_interests i ON i.account_id=e.account_id AND i.event_id=ep.event_id
          AND i.contact_id=ep.contact_id AND i.status='confirmed'
        LEFT JOIN LATERAL unnest(i.session_ids) AS slot(id) ON TRUE
        WHERE ep.event_id=e.id AND ep.membership_state='active' AND ep.status IN ('confirmed','attended')
        GROUP BY 1
    ) t
)`

const eventBotProfileFrom = ` FROM events e
    LEFT JOIN event_bot_profiles p ON p.account_id=e.account_id AND p.event_id=e.id
    WHERE e.account_id=$1 AND e.id=$2`

func (r *EventRepository) GetEventBotProfile(ctx context.Context, accountID, eventID uuid.UUID) (*domain.EventBotProfile, error) {
	var p domain.EventBotProfile
	row := r.db.QueryRow(ctx, "SELECT "+eventBotProfileFields+",COALESCE(p.stage_map,'{}'::jsonb)"+eventBotProfileFrom, accountID, eventID)
	if err := row.Scan(append(eventBotFields(&p), &p.StageMap)...); err != nil {
		return nil, err
	}
	return &p, nil
}

// SaveEventBotProfile and ApplyEventBotAction share the same events row lock as
// CRM. A concurrent confirmation and a reduction of capacity cannot both win.
func (r *EventRepository) SaveEventBotProfile(ctx context.Context, accountID, eventID, actorID uuid.UUID, p domain.EventBotProfile) (*domain.EventBotProfile, error) {
	if err := normalizeEventBotProfile(&p); err != nil {
		return nil, err
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var status string
	var start *time.Time
	err = tx.QueryRow(ctx, `SELECT status,event_date FROM events WHERE account_id=$1 AND id=$2 FOR UPDATE`, accountID, eventID).Scan(&status, &start)
	if err != nil {
		return nil, err
	}
	if status != domain.EventStatusDraft && status != domain.EventStatusActive {
		return nil, ErrEventMembershipFrozen
	}
	if p.ScheduleMode == "legacy" && start == nil && p.Enabled && p.RegistrationOpen {
		return nil, EventBotInputError("Guarda una fecha de inicio en Datos o configura la agenda antes de abrir inscripciones.")
	}
	var before domain.EventBotProfile
	var seats eventBotSeats
	row := tx.QueryRow(ctx, "SELECT "+eventBotProfileFields+","+eventBotOccupancy+eventBotProfileFrom, accountID, eventID)
	if err = row.Scan(append(eventBotFields(&before), &seats)...); err != nil {
		return nil, err
	}
	if p.Revision != before.Revision {
		return nil, ErrEventBotConflict
	}
	if err = checkEventBotReservations(before, p, seats); err != nil {
		return nil, err
	}
	if len(p.StageMap) > 0 {
		ids := make([]uuid.UUID, 0, len(p.StageMap))
		for _, id := range p.StageMap {
			ids = append(ids, id)
		}
		var valid []uuid.UUID
		err = tx.QueryRow(ctx, `SELECT ARRAY(
			SELECT s.id FROM events e JOIN event_pipelines pl ON pl.id=e.pipeline_id AND pl.account_id=e.account_id
			JOIN event_pipeline_stages s ON s.pipeline_id=pl.id AND s.id=ANY($3::uuid[])
			WHERE e.account_id=$1 AND e.id=$2)`, accountID, eventID, ids).Scan(&valid)
		if err != nil {
			return nil, err
		}
		for key, id := range p.StageMap {
			if !slices.Contains(valid, id) {
				if p.Enabled {
					return nil, EventBotInputError("Una etapa no pertenece al evento. Revisa las asignaciones del tablero.")
				}
				delete(p.StageMap, key)
			}
		}
	}
	err = tx.QueryRow(ctx, `INSERT INTO event_bot_profiles(account_id,event_id,enabled,registration_open,description,
        image_url,location,price,requirements,faq,timezone,schedule_mode,sessions,stage_map,updated_by)
        VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13::jsonb,$14::jsonb,$15)
        ON CONFLICT(account_id,event_id) DO UPDATE SET
          enabled=EXCLUDED.enabled,registration_open=EXCLUDED.registration_open,description=EXCLUDED.description,
          image_url=EXCLUDED.image_url,location=EXCLUDED.location,price=EXCLUDED.price,requirements=EXCLUDED.requirements,
          faq=EXCLUDED.faq,timezone=EXCLUDED.timezone,schedule_mode=EXCLUDED.schedule_mode,sessions=EXCLUDED.sessions,
          stage_map=EXCLUDED.stage_map,updated_by=EXCLUDED.updated_by,updated_at=clock_timestamp(),
          revision=event_bot_profiles.revision+1
        RETURNING revision`, accountID, eventID, p.Enabled, p.RegistrationOpen, p.Description, p.ImageURL, p.Location, p.Price,
		p.Requirements, p.FAQ, p.Timezone, p.ScheduleMode, p.Sessions, p.StageMap, actorID).Scan(&p.Revision)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO crm_audit_events(account_id,event_id,category,action,actor_type,actor_user_id,source,after_state)
        VALUES($1,$2,'event_bot','profile_saved','user',$3,'configuration',
        jsonb_build_object('revision',$4::bigint,'enabled',$5::boolean,'registration_open',$6::boolean))`,
		accountID, eventID, actorID, p.Revision, p.Enabled, p.RegistrationOpen)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *EventRepository) ListEventBotInterests(ctx context.Context, accountID, eventID uuid.UUID, limit, offset int) ([]domain.EventBotInterest, int, error) {
	page, err := r.EventBotInterestPage(ctx, accountID, eventID, EventBotInterestFilter{Limit: limit, Offset: offset})
	return page.Interests, page.Total, err
}

func (r *EventRepository) ListEventBotCatalog(ctx context.Context, accountID, botID uuid.UUID) ([]domain.EventBotCard, error) {
	return r.eventBotCatalog(ctx, accountID, botID, false)
}

// Preview still requires explicit association, publication, and active event.
func (r *EventRepository) PreviewEventBotCatalog(ctx context.Context, accountID, botID uuid.UUID) ([]domain.EventBotCard, error) {
	return r.eventBotCatalog(ctx, accountID, botID, true)
}

func (r *EventRepository) eventBotCatalog(ctx context.Context, accountID, botID uuid.UUID, preview bool) ([]domain.EventBotCard, error) {
	rows, err := r.db.Query(ctx, `SELECT `+eventBotProfileFields+`,e.id,e.name,e.event_date,e.event_end,a.can_register,`+eventBotOccupancy+`
        FROM bot_ai_configs b
        JOIN bot_ai_events a ON a.account_id=b.account_id AND a.bot_id=b.id
        JOIN events e ON e.account_id=a.account_id AND e.id=a.event_id
        JOIN event_bot_profiles p ON p.account_id=e.account_id AND p.event_id=e.id
        WHERE b.account_id=$1 AND b.id=$2 AND (b.enabled OR $3::boolean) AND e.status='active' AND p.enabled
        ORDER BY e.name,e.id`, accountID, botID, preview)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.EventBotCard{}
	now := time.Now()
	for rows.Next() {
		var p domain.EventBotProfile
		var eventID uuid.UUID
		var name string
		var start, end *time.Time
		var grant bool
		var seats eventBotSeats
		if err = rows.Scan(append(eventBotFields(&p), &eventID, &name, &start, &end, &grant, &seats)...); err != nil {
			return nil, err
		}
		if card, ok := publicEventBotCard(eventID, name, p, start, end, grant, seats, now); ok {
			result = append(result, card)
		}
	}
	return result, rows.Err()
}

// Stop replaying inaccessible, revoked or unmatched conversations. Never accept
// an arbitrary contact or a group even if the bot has access to the event.
func eventBotSender(ctx context.Context, tx pgx.Tx, a domain.EventBotAction) (bool, time.Time, error) {
	var grant bool
	var messageAt time.Time
	err := tx.QueryRow(ctx, `
      SELECT link.can_register,m.timestamp FROM bot_ai_configs b
      JOIN bot_ai_events link ON link.account_id=b.account_id AND link.bot_id=b.id
      JOIN bot_ai_lines l ON l.account_id=b.account_id AND l.bot_id=b.id
      JOIN devices d ON d.account_id=l.account_id AND d.id=l.device_id
        AND COALESCE(d.provider,'whatsapp_web')='whatsapp_web' AND d.delete_operation_id IS NULL
      JOIN chats ch ON ch.account_id=d.account_id AND ch.device_id=d.id AND ch.canonical_chat_id IS NULL
      JOIN messages m ON m.account_id=ch.account_id AND m.chat_id=ch.id AND m.device_id=ch.device_id
      JOIN contacts c ON c.account_id=ch.account_id AND c.id=ch.contact_id
      JOIN bot_ai_sessions sess ON sess.account_id=b.account_id AND sess.device_id=ch.device_id AND sess.bot_id=b.id
        AND sess.chat_id=ch.id AND sess.contact_id=c.id AND sess.last_message_id=m.id
        AND sess.config_at=b.updated_at AND NOT sess.paused
      WHERE b.account_id=$1 AND b.id=$2 AND b.enabled AND link.event_id=$3 AND ch.id=$4 AND c.id=$5 AND m.id=$6
        AND ch.jid NOT LIKE '%@g.us' AND NOT c.is_group AND NOT c.do_not_contact
        AND NOT m.is_from_me AND NOT COALESCE(m.is_edited,FALSE)
        AND NOT mcp_chat_message_hidden(m.account_id,m.id,m.is_revoked,m.is_view_once,m.mcp_hide_after)
        AND NOT EXISTS (SELECT FROM contact_suppressions cs WHERE cs.account_id=c.account_id AND cs.active
            AND cs.normalized_value IN (LOWER(BTRIM(c.jid)),LOWER(BTRIM(ch.jid)),REGEXP_REPLACE(COALESCE(c.phone,''),'[^0-9]','','g')))
      FOR SHARE OF b,l,d,link,ch,c,m,sess`, a.AccountID, a.BotID, a.EventID, a.ChatID, a.ContactID, a.MessageID).Scan(&grant, &messageAt)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrEventBotUnavailable
	}
	return grant, messageAt, err
}

// Follow the exact destinations chosen by the operator when the layout editor
// clones a shared pipeline or removes a stage. Never identify a stage by name.
func remapEventBotStagesTx(ctx context.Context, tx pgx.Tx, accountID, eventID uuid.UUID, mapping map[string]string, actorID *uuid.UUID) error {
	if len(mapping) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE event_bot_interests SET manual_stage_id=($3::jsonb->>manual_stage_id::text)::uuid,updated_at=clock_timestamp()
        WHERE account_id=$1 AND event_id=$2 AND has_manual_stage AND $3::jsonb ? manual_stage_id::text`, accountID, eventID, mapping); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
        UPDATE event_bot_profiles p SET stage_map=(
          SELECT jsonb_object_agg(k,COALESCE($3::jsonb->>v,v))
          FROM jsonb_each_text(p.stage_map) AS pair(k,v)
        ),revision=p.revision+1,updated_at=clock_timestamp(),updated_by=$4
        WHERE p.account_id=$1 AND p.event_id=$2
          AND EXISTS(SELECT FROM jsonb_each_text(p.stage_map) AS pair(k,v) WHERE $3::jsonb ? v AND ($3::jsonb->>v)<>v)`,
		accountID, eventID, mapping, actorID)
	return err
}
