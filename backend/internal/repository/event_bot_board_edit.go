package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

// Board edits never synthesize a Lead or use a stage name as consent.
type EventBotBoardEdit struct {
	Action               string     `json:"action"`
	ExpectedUpdatedAt    time.Time  `json:"expected_updated_at"`
	ExpectedRevision     int64      `json:"expected_revision"`
	Status               string     `json:"status"`
	StageID              *uuid.UUID `json:"stage_id"`
	SessionID            *uuid.UUID `json:"session_id"`
	ExplicitConfirmation bool       `json:"explicit_confirmation"`
	Chats                bool       `json:"-"`
	Bots                 bool       `json:"-"`
}

func (r *EventRepository) EditEventBotInterest(ctx context.Context, accountID, eventID, actorID, contactID uuid.UUID,
	edit EventBotBoardEdit) (*domain.EventBotInterest, error) {
	if actorID == uuid.Nil || contactID == uuid.Nil || edit.ExpectedUpdatedAt.IsZero() {
		return nil, ErrEventBotConflict
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1::text))`, accountID); err != nil {
		return nil, err
	}
	state, err := loadEventRuleStateTx(ctx, tx, eventID, accountID, true)
	if err != nil {
		return nil, err
	}
	if state.Status != domain.EventStatusActive {
		return nil, ErrEventMembershipFrozen
	}
	filter := EventBotInterestFilter{ContactIDs: []uuid.UUID{contactID}, Limit: 1, Chats: edit.Chats, Bots: edit.Bots}
	var blocked bool
	err = tx.QueryRow(ctx, `SELECT c.do_not_contact FROM event_bot_interests i
        JOIN contacts c ON c.id=i.contact_id AND c.account_id=i.account_id
        WHERE i.account_id=$1 AND i.event_id=$2 AND i.contact_id=$3 AND NOT c.is_group FOR UPDATE OF i,c`, accountID, eventID, contactID).Scan(&blocked)
	if err != nil {
		return nil, err
	}
	read := func() (*domain.EventBotInterest, error) {
		page, err := eventBotInterestPageTx(ctx, tx, accountID, eventID, filter)
		if err != nil {
			return nil, err
		}
		if len(page.Interests) != 1 {
			return nil, pgx.ErrNoRows
		}
		return &page.Interests[0], nil
	}
	before, err := read()
	if err != nil {
		return nil, err
	}
	if !before.UpdatedAt.Equal(edit.ExpectedUpdatedAt) {
		return nil, ErrEventBotConflict
	}
	status, slots := before.Status, before.SessionIDs
	switch edit.Action {
	case "status", "stage":
		if before.ParticipantID != nil || before.Status == "confirmed" {
			return nil, ErrEventBotConflict
		}
		if edit.Action == "status" {
			if !validEventBotState(edit.Status) || edit.Status == "confirmed" {
				return nil, EventBotInputError("Para confirmar, revisa la fecha y la inscripción.")
			}
			status = edit.Status
			if status == "declined" {
				slots = []uuid.UUID{}
			}
		} else if edit.StageID != nil {
			if err = ensureEventStageTx(ctx, tx, accountID, eventID, *edit.StageID); err != nil {
				return nil, err
			}
		}
	case "review", "takeover", "resume":
		if blocked || !before.CanManage || (edit.Action == "resume" && !before.CanResume) {
			return nil, ErrEventBotConflict
		}
	case "confirm":
		if !edit.ExplicitConfirmation || blocked {
			return nil, EventBotInputError("Revisa el contacto y confirma expresamente la inscripción.")
		}
		if !before.CanConfirm {
			return nil, ErrEventBotUnavailable
		}
		slots, err = confirmEventBotByOperator(ctx, tx, accountID, eventID, actorID, contactID, state, edit)
		if err != nil {
			return nil, err
		}
		status = "confirmed"
	default:
		return nil, EventBotInputError("La acción no es válida.")
	}
	if edit.Action == "review" || edit.Action == "takeover" || edit.Action == "resume" {
		reason := map[string]string{"review": "review", "takeover": "human", "resume": ""}[edit.Action]
		// A chat takeover or resume is prospective: never replay past
		// messages or send follow-ups that were pending on the previous turn.
		tag, err := tx.Exec(ctx, `UPDATE bot_ai_sessions s SET paused=$5,reason=$6,followup_at=NULL,memory='{}'::jsonb,updated_at=clock_timestamp()
            FROM event_bot_interests i, chats ch,bot_ai_lines l
            WHERE i.account_id=$1 AND i.event_id=$2 AND i.contact_id=$3
              AND ch.account_id=i.account_id AND ch.id=$4 AND ch.contact_id=i.contact_id AND ch.canonical_chat_id IS NULL
              AND l.account_id=i.account_id AND l.bot_id=i.source_bot_id AND l.device_id=ch.device_id
              AND s.account_id=l.account_id AND s.bot_id=l.bot_id AND s.device_id=l.device_id
              AND s.chat_id=ch.id AND s.contact_id=i.contact_id AND s.reason<>'opt_out' AND s.updated_at<=$7`,
			accountID, eventID, contactID, before.ChatID, edit.Action != "resume", reason, edit.ExpectedUpdatedAt)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() != 1 {
			return nil, ErrEventBotConflict
		}
	} else if edit.Action == "confirm" || edit.Action == "status" {
		_, err = tx.Exec(ctx, `UPDATE bot_ai_sessions s SET followup_at=NULL,memory='{}'::jsonb,updated_at=clock_timestamp()
            FROM event_bot_interests i
            WHERE i.account_id=$1 AND i.event_id=$2 AND i.contact_id=$3
            AND s.account_id=i.account_id AND s.bot_id=i.source_bot_id AND s.contact_id=i.contact_id
            AND s.last_message_id=i.last_message_id AND s.updated_at<=$4`, accountID, eventID, contactID, edit.ExpectedUpdatedAt)
		if err != nil {
			return nil, err
		}
	}
	var manual *uuid.UUID
	if edit.Action == "stage" {
		manual = edit.StageID
	}
	_, err = tx.Exec(ctx, `UPDATE event_bot_interests SET status=$4,session_ids=$5,
        has_manual_stage=CASE WHEN $6::text='stage' THEN TRUE WHEN $6::text IN ('status','confirm') THEN FALSE ELSE has_manual_stage END,
        manual_stage_id=CASE WHEN $6::text='stage' THEN $7::uuid WHEN $6::text IN ('status','confirm') THEN NULL ELSE manual_stage_id END,
        updated_at=clock_timestamp()
        WHERE account_id=$1 AND event_id=$2 AND contact_id=$3`, accountID, eventID, contactID, status, slots, edit.Action, manual)
	if err != nil {
		return nil, err
	}
	after, err := read()
	if err != nil {
		return nil, err
	}
	audit := func(i *domain.EventBotInterest) any {
		return map[string]any{"stage_id": i.StageID, "status": i.Status, "paused": i.Paused, "needs_review": i.NeedsReview, "session_ids": i.SessionIDs}
	}
	_, err = tx.Exec(ctx, `INSERT INTO crm_audit_events(account_id,category,action,event_id,participant_id,contact_id,actor_type,actor_user_id,source,before_state,after_state)
        VALUES($1,'event_bot',$2,$3,$4,$5,'user',$6,'event_board',$7::jsonb,$8::jsonb)`, accountID, edit.Action, eventID, after.ParticipantID,
		contactID, actorID, audit(before), audit(after))
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return after, nil
}

// Both humans and the bot lock the event, validate its schedule and tag
// eligibility, then update the same unique (event, contact) membership.
func confirmEventBotByOperator(ctx context.Context, tx pgx.Tx, accountID, eventID, actorID, contactID uuid.UUID, state eventRuleState, edit EventBotBoardEdit) ([]uuid.UUID, error) {
	var p domain.EventBotProfile
	var start, end *time.Time
	var seats eventBotSeats
	row := tx.QueryRow(ctx, `SELECT `+eventBotProfileFields+`,p.stage_map,e.event_date,e.event_end,`+eventBotOccupancy+eventBotProfileFrom+` AND p.enabled`, accountID, eventID)
	if err := row.Scan(append(eventBotFields(&p), &p.StageMap, &start, &end, &seats)...); err != nil {
		return nil, err
	}
	if p.Revision != edit.ExpectedRevision {
		return nil, ErrEventBotConflict
	}
	card, ok := publicEventBotCard(eventID, "", p, start, end, true, seats, time.Now())
	if !ok || !p.RegistrationOpen {
		return nil, ErrEventBotUnavailable
	}
	ids, err := eventBotSelection(card, edit.SessionID)
	if err != nil {
		return nil, err
	}
	a := domain.EventBotAction{AccountID: accountID, EventID: eventID, ContactID: contactID, MessageID: uuid.New(), Status: "confirmed", ExplicitConfirmation: true}
	prior, err := eventBotPreviousTx(ctx, tx, a)
	if err != nil {
		return nil, err
	}
	var stage *uuid.UUID
	if id, ok := p.StageMap["confirmed"]; ok {
		stage = &id
	}
	if _, err = eventBotMutationTx(ctx, tx, a, state, prior, stage, &actorID); err != nil {
		return nil, err
	}
	return ids, nil
}
