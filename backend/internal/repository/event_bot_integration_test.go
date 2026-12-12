package repository

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
)

type botEventFixture struct {
	logbookFixture
	db                 *pgxpool.Pool
	actor, device, bot uuid.UUID
	repo               *EventRepository
}

func newBotEventFixture(t *testing.T) botEventFixture {
	t.Helper()
	pool := eventLogbookPool(t)
	f := botEventFixture{eventLogbookFixture(t, pool), pool, uuid.New(), uuid.New(), uuid.New(), &EventRepository{db: pool}}
	logbookExec(t, pool, `INSERT INTO users(id,account_id,username,email,password_hash) VALUES($1,$2,$3,$4,'synthetic')`, f.actor, f.account, f.actor.String(), f.actor.String()+"@example.invalid")
	logbookExec(t, pool, `INSERT INTO devices(id,account_id,status) VALUES($1,$2,'connected')`, f.device, f.account)
	logbookExec(t, pool, `INSERT INTO bot_ai_configs(id,account_id,device_id,name,enabled) VALUES($1,$2,$3,'QA',TRUE)`, f.bot, f.account, f.device)
	logbookExec(t, pool, `INSERT INTO bot_ai_events(account_id,bot_id,event_id,can_register) VALUES($1,$2,$3,TRUE)`, f.account, f.bot, f.event)
	logbookExec(t, pool, `UPDATE events SET description='Internal',location='Private',event_date=now()+interval '1 week' WHERE id=$1`, f.event)
	return f
}

func (f botEventFixture) message(t *testing.T, a domain.EventBotAction) domain.EventBotAction {
	t.Helper()
	a.MessageID = uuid.New()
	logbookExec(t, f.db, `INSERT INTO messages(id,account_id,device_id,chat_id,message_id,body,timestamp)
        VALUES($1,$2,$3,$4,$5,'Synthetic',clock_timestamp())`, a.MessageID, f.account, f.device, a.ChatID, a.MessageID.String())
	logbookExec(t, f.db, `INSERT INTO bot_ai_sessions(account_id,bot_id,device_id,chat_id,contact_id,last_message_id,last_message_at,config_at)
       SELECT account_id,id,device_id,$2,$3,$4,clock_timestamp(),updated_at FROM bot_ai_configs WHERE id=$1
       ON CONFLICT(account_id,bot_id,device_id,chat_id,contact_id) DO UPDATE SET
       last_message_id=EXCLUDED.last_message_id,last_message_at=EXCLUDED.last_message_at,config_at=EXCLUDED.config_at`,
		f.bot, a.ChatID, a.ContactID, a.MessageID)
	return a
}

func (f botEventFixture) inbound(t *testing.T) domain.EventBotAction {
	t.Helper()
	c, ch := uuid.New(), uuid.New()
	jid := c.String() + "@test.invalid"
	logbookExec(t, f.db, `INSERT INTO contacts(id,account_id,jid,name) VALUES($1,$2,$3,'Synthetic')`, c, f.account, jid)
	logbookExec(t, f.db, `INSERT INTO chats(id,account_id,device_id,contact_id,jid) VALUES($1,$2,$3,$4,$5)`, ch, f.account, f.device, c, jid)
	return f.message(t, domain.EventBotAction{AccountID: f.account, EventID: f.event, BotID: f.bot, ContactID: c, ChatID: ch, Status: "interested", ExpectedRevision: 1})
}

func (f botEventFixture) publish(t *testing.T) *domain.EventBotProfile {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	p, err := f.repo.SaveEventBotProfile(context.Background(), f.account, f.event, f.actor, domain.EventBotProfile{
		Enabled: true, RegistrationOpen: true, Description: "Public", Timezone: "America/Lima", ScheduleMode: "choice",
		StageMap: map[string]uuid.UUID{"interested": f.firstStage, "confirmed": f.secondStage},
		Sessions: []domain.EventBotSession{{StartsAt: now.Add(2 * time.Hour), Capacity: 1}, {StartsAt: now.Add(time.Hour), Capacity: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestEventBotProfileAndCatalogIsolation(t *testing.T) {
	ctx := context.Background()
	f := newBotEventFixture(t)
	profile, err := f.repo.GetEventBotProfile(ctx, f.account, f.event)
	if err != nil || profile.Revision != 0 || profile.Enabled || profile.Description != "" || profile.Location != "" || profile.Sessions == nil || profile.StageMap == nil {
		t.Fatalf("private defaults: %+v %v", profile, err)
	}
	if _, err = f.repo.GetEventBotProfile(ctx, uuid.New(), f.event); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("foreign read", err)
	}
	if _, err = f.repo.SaveEventBotProfile(ctx, uuid.New(), f.event, f.actor, *profile); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("foreign write", err)
	}
	if cards, err := f.repo.ListEventBotCatalog(ctx, f.account, f.bot); err != nil || len(cards) != 0 {
		t.Fatal("unpublished event", err)
	}
	p := f.publish(t)
	if _, err = f.repo.SaveEventBotProfile(ctx, f.account, f.event, f.actor, *profile); !errors.Is(err, ErrEventBotConflict) {
		t.Fatal("stale revision", err)
	}
	cards, err := f.repo.ListEventBotCatalog(ctx, f.account, f.bot)
	if err != nil || len(cards) != 1 || !cards[0].CanRegister || cards[0].Description != "Public" || cards[0].Location != "" || cards[0].Sessions[0].ID != p.Sessions[0].ID {
		t.Fatalf("public catalog: %+v %v", cards, err)
	}
	if other, err := f.repo.ListEventBotCatalog(ctx, uuid.New(), f.bot); err != nil || len(other) != 0 {
		t.Fatal("foreign bot", err)
	}
	logbookExec(t, f.db, `UPDATE bot_ai_configs SET enabled=FALSE WHERE id=$1`, f.bot)
	if list, err := f.repo.ListEventBotCatalog(ctx, f.account, f.bot); err != nil || len(list) != 0 {
		t.Fatal("inactive bot", err)
	}
	if list, err := f.repo.PreviewEventBotCatalog(ctx, f.account, f.bot); err != nil || len(list) != 1 {
		t.Fatal("inactive preview", err)
	}
	logbookExec(t, f.db, `INSERT INTO events(account_id,pipeline_id,name,status) VALUES($1,$2,'Internal','active')`, f.account, f.pipeline)
	stages, err := (&EventPipelineRepository{db: f.db}).SaveEventStageLayout(ctx, f.account, f.event, fixtureStageLayout(f.logbookFixture))
	if err != nil {
		t.Fatal(err)
	}
	modified, err := f.repo.GetEventBotProfile(ctx, f.account, f.event)
	if err != nil || modified.Revision != 2 || modified.StageMap["confirmed"].String() != stages.StageIDMap[f.secondStage.String()] {
		t.Fatal("stage remapping", modified, err)
	}
	logbookExec(t, f.db, `UPDATE events SET status='completed' WHERE id=$1`, f.event)
	if list, err := f.repo.PreviewEventBotCatalog(ctx, f.account, f.bot); err != nil || len(list) != 0 {
		t.Fatal("closed event", err)
	}
	if _, err = f.repo.SaveEventBotProfile(ctx, f.account, f.event, f.actor, *modified); !errors.Is(err, ErrEventMembershipFrozen) {
		t.Fatal("closed write", err)
	}
}

func TestEventBotInterestRegistrationAtomic(t *testing.T) {
	ctx := context.Background()
	f := newBotEventFixture(t)
	p := f.publish(t)
	a := f.inbound(t)
	receipt, err := f.repo.ApplyEventBotAction(ctx, a)
	if err != nil || receipt.ParticipantID != nil || !receipt.Changed {
		t.Fatalf("interest: %+v %v", receipt, err)
	}
	page, total, err := f.repo.ListEventBotInterests(ctx, f.account, f.event, 50, 0)
	if err != nil || total != 1 || len(page) != 1 || page[0].ParticipantID != nil || page[0].Name != "Synthetic" {
		t.Fatal("interest inflated roster", page, total, err)
	}
	page, total, err = f.repo.ListEventBotInterests(ctx, f.account, f.event, 50, 1)
	if err != nil || total != 1 || len(page) != 0 || page == nil {
		t.Fatal("empty final page", page, total, err)
	}
	a = f.message(t, a)
	a.Status = "confirmed"
	if _, err = f.repo.ApplyEventBotAction(ctx, a); !errors.Is(err, ErrEventBotUnavailable) {
		t.Fatal("missing consent", err)
	}
	a.ExplicitConfirmation = true
	if _, err = f.repo.ApplyEventBotAction(ctx, a); !errors.Is(err, ErrEventBotSession) {
		t.Fatal("missing date", err)
	}
	a.SessionID = &p.Sessions[0].ID
	spoof := a
	spoof.ContactID = uuid.New()
	if _, err = f.repo.ApplyEventBotAction(ctx, spoof); !errors.Is(err, ErrEventBotUnavailable) {
		t.Fatal("contact spoof", err)
	}
	tag := uuid.New()
	logbookExec(t, f.db, `INSERT INTO tags(id,account_id,name) VALUES($1,$2,'Eligible')`, tag, f.account)
	logbookExec(t, f.db, `INSERT INTO event_tags(event_id,tag_id) VALUES($1,$2)`, f.event, tag)
	if _, err = f.repo.ApplyEventBotAction(ctx, a); !errors.Is(err, ErrEventBotRules) {
		t.Fatal("rules bypass", err)
	}
	logbookExec(t, f.db, `INSERT INTO contact_tags(contact_id,tag_id) VALUES($1,$2)`, a.ContactID, tag)
	receipt, err = f.repo.ApplyEventBotAction(ctx, a)
	if err != nil || receipt.ParticipantID == nil || !receipt.Changed || !slices.Equal(receipt.SessionIDs, []uuid.UUID{*a.SessionID}) {
		t.Fatal("registration", receipt, err)
	}
	replay, err := f.repo.ApplyEventBotAction(ctx, a)
	if err != nil || replay.Changed || *replay.ParticipantID != *receipt.ParticipantID {
		t.Fatal("receipt replay", replay, err)
	}
	var count int
	err = f.db.QueryRow(ctx, `SELECT COUNT(*) FROM event_participants WHERE event_id=$1 AND contact_id=$2 AND stage_id=$3 AND status='confirmed' AND confirmed_at IS NOT NULL AND membership_source='bot'`, f.event, a.ContactID, f.secondStage).Scan(&count)
	if err != nil || count != 1 {
		t.Fatal("membership", count, err)
	}
	err = f.db.QueryRow(ctx, `SELECT COUNT(*) FROM crm_audit_events WHERE account_id=$1 AND correlation_id=$2 AND source='event_bot'`, f.account, a.MessageID).Scan(&count)
	if err != nil || count != 2 {
		t.Fatal("audit", count, err)
	}
	cards, err := f.repo.ListEventBotCatalog(ctx, f.account, f.bot)
	if err != nil || cards[0].Sessions[0].Available || !cards[0].Sessions[1].Available {
		t.Fatal("capacity", cards, err)
	}
	p.Sessions[0].StartsAt = p.Sessions[0].StartsAt.Add(time.Minute)
	if _, err = f.repo.SaveEventBotProfile(ctx, f.account, f.event, f.actor, *p); err == nil {
		t.Fatal("reserved session moved")
	}
	a = f.message(t, a)
	a.Status = "declined"
	if prior, err := f.repo.ApplyEventBotAction(ctx, a); err != nil || prior.Changed || prior.Status != "confirmed" {
		t.Fatal("AI downgraded a confirmed contact", err)
	}
}

func TestEventBotConcurrentLastSeat(t *testing.T) {
	ctx := context.Background()
	f := newBotEventFixture(t)
	p := f.publish(t)
	var wg sync.WaitGroup
	outcomes := make(chan error, 2)
	for range 2 {
		a := f.inbound(t)
		a.Status = "confirmed"
		a.SessionID = &p.Sessions[0].ID
		a.ExplicitConfirmation = true
		wg.Add(1)
		go func() { defer wg.Done(); _, err := f.repo.ApplyEventBotAction(ctx, a); outcomes <- err }()
	}
	wg.Wait()
	close(outcomes)
	ok, full := 0, 0
	for err := range outcomes {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ErrEventBotFull):
			full++
		default:
			t.Fatal(err)
		}
	}
	if ok != 1 || full != 1 {
		t.Fatal("oversold", ok, full)
	}
	_, total, err := f.repo.ListEventBotInterests(ctx, f.account, f.event, 50, 0)
	if err != nil || total != 1 {
		t.Fatal("partial write", total, err)
	}
}

func TestEventBotExistingParticipantAndAccess(t *testing.T) {
	ctx := context.Background()
	f := newBotEventFixture(t)
	p := f.publish(t)
	a := f.inbound(t)
	id := uuid.New()
	logbookExec(t, f.db, `INSERT INTO event_participants(id,event_id,contact_id,name,stage_id,status)
        VALUES($1,$2,$3,'Synthetic',$4,'invited')`, id, f.event, a.ContactID, f.firstStage)
	logbookExec(t, f.db, `UPDATE bot_ai_events SET can_register=FALSE WHERE event_id=$1`, f.event)
	a.Status = "evaluating"
	result, err := f.repo.ApplyEventBotAction(ctx, a)
	if err != nil || result.ParticipantID != nil {
		t.Fatal("informational grant changed participant", result, err)
	}
	a = f.message(t, a)
	a.Status = "confirmed"
	a.ExplicitConfirmation = true
	a.SessionID = &p.Sessions[1].ID
	denied := func(reason string) {
		t.Helper()
		if _, err := f.repo.ApplyEventBotAction(ctx, a); !errors.Is(err, ErrEventBotUnavailable) {
			t.Fatal(reason, err)
		}
	}
	denied("read-only grant")
	logbookExec(t, f.db, `UPDATE bot_ai_events SET can_register=TRUE WHERE event_id=$1`, f.event)
	logbookExec(t, f.db, `UPDATE contacts SET do_not_contact=TRUE WHERE id=$1`, a.ContactID)
	denied("do not contact")
	logbookExec(t, f.db, `UPDATE contacts SET do_not_contact=FALSE,is_group=TRUE WHERE id=$1`, a.ContactID)
	denied("group contact")
	logbookExec(t, f.db, `UPDATE contacts SET is_group=FALSE WHERE id=$1`, a.ContactID)
	logbookExec(t, f.db, `UPDATE bot_ai_sessions SET paused=TRUE WHERE chat_id=$1`, a.ChatID)
	denied("paused by operator")
	logbookExec(t, f.db, `UPDATE bot_ai_sessions SET paused=FALSE WHERE chat_id=$1`, a.ChatID)
	logbookExec(t, f.db, `UPDATE events SET status='draft' WHERE id=$1`, f.event)
	denied("draft event")
	logbookExec(t, f.db, `UPDATE events SET status='active' WHERE id=$1`, f.event)
	result, err = f.repo.ApplyEventBotAction(ctx, a)
	if err != nil || result.ParticipantID == nil || *result.ParticipantID != id {
		t.Fatal("existing membership", result, err)
	}
	var count int
	err = f.db.QueryRow(ctx, `SELECT COUNT(*) FROM event_participants WHERE event_id=$1 AND contact_id=$2
        AND status='confirmed' AND stage_id=$3 AND confirmed_at IS NOT NULL`, f.event, a.ContactID, f.secondStage).Scan(&count)
	if err != nil || count != 1 {
		t.Fatal("existing status", count, err)
	}
}

func TestEventBotBoardAndOperator(t *testing.T) {
	ctx := context.Background()
	f := newBotEventFixture(t)
	p := f.publish(t)
	a := f.inbound(t)
	a.Summary = "Consultó las modalidades de inscripción."
	if _, err := f.repo.ApplyEventBotAction(ctx, a); err != nil {
		t.Fatal(err)
	}
	scope := EventBotInterestFilter{Board: true, Chats: true, Bots: true, Limit: 10}
	page := func(filter EventBotInterestFilter) EventBotInterestPage {
		t.Helper()
		rows, err := f.repo.EventBotInterestPage(ctx, f.account, f.event, filter)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	first := page(scope)
	if first.Total != 1 || first.StageCounts[f.firstStage.String()] != 1 || first.Interests[0].Summary != a.Summary ||
		first.Interests[0].ChatID == nil || !first.Interests[0].CanManage || !first.Interests[0].CanConfirm {
		t.Fatal("first card", first)
	}
	restricted := page(EventBotInterestFilter{Limit: 10, Board: true})
	if restricted.Interests[0].CanManage || restricted.Interests[0].ChatID != nil || restricted.Interests[0].Summary == a.Summary {
		t.Fatal("chat permission leak", restricted)
	}
	a = f.message(t, a)
	a.Status = "registering"
	a.SessionID = &p.Sessions[0].ID
	a.Summary = "DNI 12345678"
	if _, err := f.repo.ApplyEventBotAction(ctx, a); err != nil {
		t.Fatal(err)
	}
	logbookExec(t, f.db, `UPDATE bot_ai_sessions SET followup_at=clock_timestamp()+interval '2 hours' WHERE chat_id=$1`, a.ChatID)
	scope.Stage = "none"
	scope.Status = "registering"
	scope.Search = "synthetic"
	progress := page(scope)
	if progress.Total != 1 || progress.Counts["registering"] != 1 || progress.Interests[0].FollowupAt == nil || progress.Interests[0].Summary == a.Summary {
		t.Fatal("registration in progress", progress)
	}
	cards, err := f.repo.ListEventBotCatalog(ctx, f.account, f.bot)
	if err != nil || !cards[0].Sessions[0].Available {
		t.Fatal("registration without consent reserved a seat", err)
	}
	edit := func(input EventBotBoardEdit, shouldFail bool) *domain.EventBotInterest {
		t.Helper()
		row, err := f.repo.EditEventBotInterest(ctx, f.account, f.event, f.actor, a.ContactID, input)
		if (err != nil) != shouldFail {
			t.Fatal("edit", input.Action, row, err)
		}
		return row
	}
	action := EventBotBoardEdit{Action: "review", ExpectedUpdatedAt: progress.Interests[0].UpdatedAt}
	edit(action, true)
	action.Chats = true
	action.Bots = true
	row := edit(action, false)
	if !row.NeedsReview || !row.Paused || row.FollowupAt != nil || !row.CanResume || page(scope).Total != 0 {
		t.Fatal("review pause", row)
	}
	scope.Status = "review"
	if group := page(scope); group.Total != 1 || group.Counts["review"] != 1 {
		t.Fatal("review counts", group)
	}
	edit(action, true) // stale request
	action.Action = "takeover"
	action.ExpectedUpdatedAt = row.UpdatedAt
	row = edit(action, false)
	if !row.Paused || row.NeedsReview {
		t.Fatal("human takeover", row)
	}
	action.Action = "resume"
	action.ExpectedUpdatedAt = row.UpdatedAt
	action.Bots = false
	edit(action, true)
	action.Bots = true
	row = edit(action, false)
	if row.Paused || row.FollowupAt != nil {
		t.Fatal("unsafe resume", row)
	}
	action.Action = "stage"
	action.ExpectedUpdatedAt = row.UpdatedAt
	action.StageID = &f.secondStage
	row = edit(action, false)
	if row.StageID == nil || *row.StageID != f.secondStage || row.Status != "registering" {
		t.Fatal("stage override", row)
	}
	action.Action = "status"
	action.ExpectedUpdatedAt = row.UpdatedAt
	action.Status = "confirmed"
	action.StageID = nil
	edit(action, true)
	action.Status = "evaluating"
	row = edit(action, false)
	if row.StageID != nil || row.Status != "evaluating" {
		t.Fatal("return to virtual stage", row)
	}
	action = EventBotBoardEdit{Action: "confirm", ExpectedUpdatedAt: row.UpdatedAt, ExpectedRevision: p.Revision}
	edit(action, true)
	action.ExplicitConfirmation = true
	edit(action, true) // choice requires an actual session
	action.SessionID = &p.Sessions[0].ID
	row = edit(action, false)
	if row.ParticipantID == nil || row.Status != "confirmed" || row.StageID == nil || *row.StageID != f.secondStage {
		t.Fatal("operator confirmation", row)
	}
	edit(action, true)
	if all := page(EventBotInterestFilter{Board: true, Limit: 10}); all.Total != 0 || len(all.Interests) != 0 {
		t.Fatal("duplicate virtual card", all)
	}
	if real := page(EventBotInterestFilter{ContactIDs: []uuid.UUID{a.ContactID}, Limit: 10}); real.Total != 1 || real.Interests[0].ParticipantID == nil {
		t.Fatal("participant context", real)
	}
	cards, err = f.repo.ListEventBotCatalog(ctx, f.account, f.bot)
	if err != nil || cards[0].Sessions[0].Available {
		t.Fatal("operator confirmation did not take a seat", err)
	}
}

func TestEventBotSecondaryWebLine(t *testing.T) {
	ctx := context.Background()
	f := newBotEventFixture(t)
	f.publish(t)
	f.device = uuid.New()
	logbookExec(t, f.db, `INSERT INTO devices(account_id,id,status,provider) VALUES($1,$2,'connected','whatsapp_web')`, f.account, f.device)
	logbookExec(t, f.db, `INSERT INTO bot_ai_lines(account_id,bot_id,device_id) VALUES($1,$2,$3)`, f.account, f.bot, f.device)
	a := f.inbound(t)
	logbookExec(t, f.db, `UPDATE bot_ai_sessions SET device_id=$1 WHERE chat_id=$2`, f.device, a.ChatID)
	if _, err := f.repo.ApplyEventBotAction(ctx, a); err != nil {
		t.Fatal("linked secondary line", err)
	}
	logbookExec(t, f.db, `DELETE FROM bot_ai_lines WHERE account_id=$1 AND device_id=$2`, f.account, f.device)
	if _, err := f.repo.ApplyEventBotAction(ctx, a); !errors.Is(err, ErrEventBotUnavailable) {
		t.Fatal("unlinked secondary line", err)
	}
}
