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

type eventBotPrevious struct {
	ID, StageID                             *uuid.UUID
	Membership, ParticipantStatus, Interest string
	SessionIDs                              []uuid.UUID
	LastMessageAt                           *time.Time
}

func eventBotPreviousTx(ctx context.Context, tx pgx.Tx, a domain.EventBotAction) (eventBotPrevious, error) {
	var prev eventBotPrevious
	err := tx.QueryRow(ctx, `SELECT ep.id,ep.stage_id,COALESCE(ep.membership_state,''),COALESCE(ep.status,''),
        COALESCE(i.status,''),COALESCE(i.session_ids,'{}'::uuid[]),i.last_message_at
        FROM events e
        LEFT JOIN event_participants ep ON ep.event_id=e.id AND ep.contact_id=$3
        LEFT JOIN event_bot_interests i ON i.account_id=e.account_id AND i.event_id=e.id AND i.contact_id=$3
        WHERE e.account_id=$1 AND e.id=$2`, a.AccountID, a.EventID, a.ContactID).
		Scan(&prev.ID, &prev.StageID, &prev.Membership, &prev.ParticipantStatus, &prev.Interest, &prev.SessionIDs, &prev.LastMessageAt)
	return prev, err
}

// Revalidate the current tag formula under the same account and event locks
// used by AddStrict. A pre-existing active row is not proof of eligibility.
func eventBotEligibleTx(ctx context.Context, tx pgx.Tx, a domain.EventBotAction, state eventRuleState) error {
	if !state.Config.HasRules() {
		return nil
	}
	facts, err := loadContactRuleFactsTx(ctx, tx, a.AccountID, []uuid.UUID{a.ContactID})
	if err != nil {
		return err
	}
	matches, err := contactMatchesRuleFacts(state.Config, facts[a.ContactID])
	if err != nil {
		return err
	}
	if !matches {
		return ErrEventBotRules
	}
	return nil
}

func eventBotMutationTx(ctx context.Context, tx pgx.Tx, a domain.EventBotAction, state eventRuleState,
	prev eventBotPrevious, stageID, actorID *uuid.UUID) (*uuid.UUID, error) {
	if stageID != nil {
		if err := ensureEventStageTx(ctx, tx, a.AccountID, a.EventID, *stageID); err != nil {
			return nil, err
		}
	}
	if a.Status != "confirmed" {
		if prev.ID == nil || prev.Membership != "active" {
			return nil, nil
		}
		// Only change an existing participant. A request for information alone
		// never inserts someone in the roster or reactivates an old membership.
		status := domain.ParticipantStatusContacted
		if a.Status == "declined" {
			status = domain.ParticipantStatusDeclined
		}
		_, err := tx.Exec(ctx, `UPDATE event_participants p SET status=$1,stage_id=COALESCE($2::uuid,p.stage_id),updated_at=clock_timestamp()
            FROM events e WHERE e.account_id=$3 AND p.event_id=e.id AND e.id=$4 AND p.id=$5 AND p.contact_id=$6 AND p.membership_state='active'`,
			status, stageID, a.AccountID, a.EventID, *prev.ID, a.ContactID)
		return prev.ID, err
	}
	if err := eventBotEligibleTx(ctx, tx, a, state); err != nil {
		return nil, err
	}
	if stageID == nil {
		stageID = prev.StageID
	}
	if stageID == nil && prev.ID == nil {
		var err error
		stageID, err = defaultEventStageTx(ctx, tx, state.PipelineID)
		if err != nil {
			return nil, err
		}
	}
	source := "bot"
	if actorID != nil {
		source = "manual"
	}
	var id uuid.UUID
	err := tx.QueryRow(ctx, `INSERT INTO event_participants AS ep (
        event_id,contact_id,stage_id,name,last_name,short_name,phone,email,age,company,dni,birth_date,address,distrito,ocupacion,
        status,confirmed_at,auto_tag_sync,membership_state,membership_source,membership_changed_at)
        SELECT e.id,c.id,$4,COALESCE(NULLIF(c.custom_name,''),NULLIF(c.name,''),NULLIF(c.push_name,''),c.phone,c.jid),
            c.last_name,c.short_name,c.phone,c.email,c.age,c.company,c.dni,c.birth_date,c.address,c.distrito,c.ocupacion,
            'confirmed',clock_timestamp(),$5,'active',$6,clock_timestamp()
        FROM events e JOIN contacts c ON c.account_id=e.account_id
        WHERE e.id=$2 AND e.account_id=$1 AND c.id=$3 AND e.status='active' AND c.is_group=FALSE AND c.do_not_contact=FALSE
        ON CONFLICT (event_id,contact_id) WHERE contact_id IS NOT NULL DO UPDATE SET
            stage_id=COALESCE(EXCLUDED.stage_id,ep.stage_id),status='confirmed',
            confirmed_at=CASE WHEN ep.status='confirmed' AND ep.membership_state='active' THEN COALESCE(ep.confirmed_at,clock_timestamp()) ELSE clock_timestamp() END,
            membership_source=CASE WHEN ep.membership_state='active' THEN ep.membership_source ELSE EXCLUDED.membership_source END,
            membership_changed_at=CASE WHEN ep.membership_state='active' THEN ep.membership_changed_at ELSE clock_timestamp() END,
            auto_tag_sync=CASE WHEN ep.membership_state='active' THEN ep.auto_tag_sync ELSE EXCLUDED.auto_tag_sync END,
            membership_state='active',membership_reason='',updated_at=clock_timestamp()
        WHERE ep.status NOT IN ('attended','no_show') RETURNING id`,
		a.AccountID, a.EventID, a.ContactID, stageID, strictAddAutoTagSync(state.Config), source).Scan(&id)
	if err != nil {
		return nil, err
	}
	if prev.Membership != "active" {
		action := "created"
		if prev.ID != nil {
			action = "reactivated"
		}
		if err = insertMembershipAudit(ctx, tx, a.AccountID, a.EventID, id, &a.ContactID, action, "event_bot", state.RuleRevision,
			actorID, `{}`, `{"membership_state":"active","status":"confirmed"}`, `{}`, a.MessageID); err != nil {
			return nil, err
		}
	}
	return &id, nil
}

func persistEventBotReceipt(ctx context.Context, tx pgx.Tx, a domain.EventBotAction, receipt *domain.EventBotReceipt,
	prior eventBotPrevious, messageAt time.Time) error {
	_, err := tx.Exec(ctx, `INSERT INTO event_bot_interests(account_id,event_id,contact_id,status,session_ids,source_bot_id,last_message_id,last_message_at,summary)
        VALUES($1,$2,$3,$4,$5::uuid[],$6,$7,$8,$9) ON CONFLICT(account_id,event_id,contact_id) DO UPDATE SET
        summary=EXCLUDED.summary,has_manual_stage=event_bot_interests.has_manual_stage AND event_bot_interests.status=EXCLUDED.status,
        manual_stage_id=CASE WHEN event_bot_interests.status=EXCLUDED.status THEN event_bot_interests.manual_stage_id ELSE NULL END,
        status=EXCLUDED.status,session_ids=EXCLUDED.session_ids,source_bot_id=EXCLUDED.source_bot_id,
        last_message_id=EXCLUDED.last_message_id,last_message_at=EXCLUDED.last_message_at,updated_at=clock_timestamp()`,
		a.AccountID, a.EventID, a.ContactID, a.Status, receipt.SessionIDs, a.BotID, a.MessageID, messageAt, safeEventBotSummary(a.Summary))
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO crm_audit_events
        (account_id,category,action,event_id,participant_id,contact_id,actor_type,source,correlation_id,before_state,after_state,metadata)
        VALUES($1,'event_bot',$2,$3,$4,$5,'bot','event_bot',$6,$7::jsonb,$8::jsonb,$9::jsonb)`,
		a.AccountID, a.Status, a.EventID, receipt.ParticipantID, a.ContactID, a.MessageID,
		map[string]any{"status": prior.Interest, "participant_status": prior.ParticipantStatus, "stage_id": prior.StageID, "session_ids": prior.SessionIDs},
		receipt, map[string]any{"bot_id": a.BotID, "chat_id": a.ChatID, "profile_revision": a.ExpectedRevision, "explicit_confirmation": a.ExplicitConfirmation})
	return err
}

// ApplyEventBotAction is the sole event write path for the chat worker.
// No LLM-provided contact, direct participant edit, or blind AddStrict call.
func (r *EventRepository) ApplyEventBotAction(ctx context.Context, a domain.EventBotAction) (*domain.EventBotReceipt, error) {
	if !validEventBotState(a.Status) || (a.Status == "confirmed" && !a.ExplicitConfirmation) ||
		a.AccountID == uuid.Nil || a.BotID == uuid.Nil || a.ChatID == uuid.Nil || a.EventID == uuid.Nil || a.ContactID == uuid.Nil || a.MessageID == uuid.Nil {
		return nil, ErrEventBotUnavailable
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1::text))`, a.AccountID); err != nil {
		return nil, err
	}
	grant, msgAt, err := eventBotSender(ctx, tx, a)
	if err != nil {
		return nil, err
	}
	state, err := loadEventRuleStateTx(ctx, tx, a.EventID, a.AccountID, true)
	if err != nil {
		return nil, err
	}
	if state.Status != domain.EventStatusActive {
		return nil, ErrEventBotUnavailable
	}
	var p domain.EventBotProfile
	var start, end *time.Time
	var seats eventBotSeats
	row := tx.QueryRow(ctx, `SELECT `+eventBotProfileFields+`,p.stage_map,e.event_date,e.event_end,`+eventBotOccupancy+eventBotProfileFrom+` AND p.enabled`, a.AccountID, a.EventID)
	err = row.Scan(append(eventBotFields(&p), &p.StageMap, &start, &end, &seats)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrEventBotUnavailable
	}
	if err != nil {
		return nil, err
	}
	if a.ExpectedRevision != p.Revision {
		return nil, ErrEventBotConflict
	}
	if (a.Status == "confirmed" || a.Status == "registering") && (!grant || !p.RegistrationOpen) {
		return nil, ErrEventBotUnavailable
	}

	var previousReceipt domain.EventBotReceipt
	var same bool
	err = tx.QueryRow(ctx, `SELECT after_state,COALESCE(event_id=$3 AND contact_id=$4 AND action=$5 AND metadata->>'bot_id'=$6::text,FALSE)
        FROM crm_audit_events WHERE account_id=$1 AND category='event_bot' AND source='event_bot' AND correlation_id=$2`,
		a.AccountID, a.MessageID, a.EventID, a.ContactID, a.Status, a.BotID.String()).Scan(&previousReceipt, &same)
	if err == nil {
		if !same || (a.SessionID != nil && p.ScheduleMode == "choice" && !slices.Contains(previousReceipt.SessionIDs, *a.SessionID)) {
			return nil, ErrEventBotConflict
		}
		previousReceipt.Changed = false
		return &previousReceipt, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	prev, err := eventBotPreviousTx(ctx, tx, a)
	if err != nil {
		return nil, err
	}
	if prev.LastMessageAt != nil && msgAt.Before(*prev.LastMessageAt) {
		return nil, ErrEventBotConflict
	}
	if prev.ParticipantStatus == "attended" || prev.ParticipantStatus == "no_show" {
		return nil, ErrEventBotRules
	}
	alreadyConfirmed := prev.ParticipantStatus == "confirmed" && prev.Membership == "active"
	if alreadyConfirmed {
		// Permit a retry by the same person when their seat was the last one.
		if prev.Interest == "confirmed" && len(prev.SessionIDs) > 0 {
			for _, id := range prev.SessionIDs {
				seats[id.String()]--
			}
		} else {
			seats["all"]--
		}
	}
	now := time.Now()
	card, ok := publicEventBotCard(a.EventID, "", p, start, end, grant, seats, now)
	if !ok {
		return nil, ErrEventBotUnavailable
	}
	if alreadyConfirmed && a.Status != "confirmed" {
		return &domain.EventBotReceipt{Status: "confirmed", ParticipantID: prev.ID, SessionIDs: prev.SessionIDs}, nil
	}
	receipt := &domain.EventBotReceipt{Status: a.Status, Changed: true, SessionIDs: []uuid.UUID{}}
	if a.Status == "confirmed" {
		for _, slot := range card.Sessions {
			if (card.ScheduleMode != "choice" || a.SessionID != nil && *a.SessionID == slot.ID) && !slot.StartsAt.After(now) {
				return nil, ErrEventBotUnavailable
			}
		}
		receipt.SessionIDs, err = eventBotSelection(card, a.SessionID)
		if err != nil {
			return nil, err
		}
		if alreadyConfirmed && prev.Interest == "confirmed" && !slices.Equal(receipt.SessionIDs, prev.SessionIDs) {
			return nil, ErrEventBotRules // moving a real booking needs human review
		}
	} else if a.SessionID != nil && a.Status != "declined" && p.ScheduleMode == "choice" {
		// A preference is useful to the team while awaiting explicit consent.
		// It never contributes to the occupancy aggregate.
		if !slices.ContainsFunc(card.Sessions, func(s domain.EventBotSession) bool { return s.ID == *a.SessionID }) {
			return nil, ErrEventBotSession
		}
		receipt.SessionIDs = []uuid.UUID{*a.SessionID}
	}
	if grant {
		var stage *uuid.UUID
		if id, ok := p.StageMap[a.Status]; ok {
			stage = &id
		}
		receipt.ParticipantID, err = eventBotMutationTx(ctx, tx, a, state, prev, stage, nil)
		if err != nil {
			return nil, err
		}
	}
	if err = persistEventBotReceipt(ctx, tx, a, receipt, prev, msgAt); err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return receipt, nil
}
