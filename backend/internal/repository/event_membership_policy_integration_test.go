package repository

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

func TestEventMembershipPolicyAndContactSync(t *testing.T) {
	pool := eventLogbookPool(t)
	ctx := context.Background()
	f := eventLogbookFixture(t, pool)
	repo := &EventRepository{db: pool}
	logbookExec(t, pool, `DELETE FROM event_participants WHERE event_id=$1`, f.event)
	logbookExec(t, pool, `DELETE FROM event_membership_policy_state WHERE account_id=$1`, f.account)
	if mode, err := repo.GetMembershipPolicy(ctx, f.account); err != nil || mode != "strict" {
		t.Fatalf("missing policy fallback: %q, %v", mode, err)
	}
	if mode, err := repo.GetMembershipPolicy(ctx, uuid.New()); !errors.Is(err, pgx.ErrNoRows) || mode != "" {
		t.Fatalf("missing account granted a mode: %q, %v", mode, err)
	}
	tag, contact := uuid.New(), uuid.New()
	logbookExec(t, pool, `INSERT INTO tags(id,account_id,name,color) VALUES($1,$2,'Synthetic','#aabbcc')`, tag, f.account)
	logbookExec(t, pool, `INSERT INTO contacts(id,account_id,jid,name) VALUES($1,$2,'synthetic@test.invalid','Test')`, contact, f.account)
	cfg := EventRuleConfig{Includes: []uuid.UUID{tag}}
	preview, err := repo.PreviewEventRule(ctx, f.event, f.account, cfg)
	if err != nil || preview.PolicyMode != "strict" || preview.EventStatus != "active" || preview.Applied {
		t.Fatalf("new account preview: %+v, %v", preview, err)
	}
	if _, err := repo.PreviewEventRule(ctx, f.event, uuid.New(), cfg); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("event preview escaped account: %v", err)
	}
	saved, err := repo.SaveEventRule(ctx, f.event, f.account, cfg, preview.RuleRevision, preview.Fingerprint, nil)
	if err != nil || !saved.Applied || saved.Created != 0 {
		t.Fatalf("save before tag: %+v, %v", saved, err)
	}
	logbookExec(t, pool, `INSERT INTO contact_tags(contact_id,tag_id) VALUES($1,$2)`, contact, tag)
	changes, err := repo.ReconcileContactMembership(ctx, f.account, contact, "contact_tag_change")
	if err != nil || len(changes) != 1 || changes[0].Created != 1 || changes[0].EventID != f.event {
		t.Fatalf("tag assignment: %+v, %v", changes, err)
	}
	repeated, err := repo.ReconcileCurrentEvent(ctx, f.event, f.account, true, false, "worker", nil)
	if err != nil || !repeated.Applied || repeated.Created+repeated.Activated+repeated.Deactivated != 0 || repeated.Unchanged != 1 {
		t.Fatalf("worker duplicated assignment: %+v, %v", repeated, err)
	}
	logbookExec(t, pool, `DELETE FROM contact_tags WHERE contact_id=$1 AND tag_id=$2`, contact, tag)
	removed, err := repo.ReconcileCurrentEvent(ctx, f.event, f.account, true, false, "worker", nil)
	if err != nil || removed.Deactivated != 1 {
		t.Fatalf("worker removal: %+v, %v", removed, err)
	}
	preview, err = repo.PreviewEventRule(ctx, f.event, f.account, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err = repo.SetMembershipPolicy(ctx, f.account, "audit_only", nil); err != nil {
		t.Fatal(err)
	}
	if _, err = repo.SaveEventRule(ctx, f.event, f.account, cfg, preview.RuleRevision, preview.Fingerprint, nil); !errors.Is(err, ErrEventRulePreviewStale) {
		t.Fatalf("mode changed but preview remained valid: %v", err)
	}
	logbookExec(t, pool, `INSERT INTO contact_tags(contact_id,tag_id) VALUES($1,$2)`, contact, tag)
	preview, err = repo.PreviewEventRule(ctx, f.event, f.account, cfg)
	if err != nil || preview.Activated != 1 || preview.PolicyMode != "audit_only" {
		t.Fatalf("audit preview: %+v, %v", preview, err)
	}
	saved, err = repo.SaveEventRule(ctx, f.event, f.account, cfg, preview.RuleRevision, preview.Fingerprint, nil)
	if err != nil || saved.Applied || saved.Activated != 0 || saved.Matched != 1 {
		t.Fatalf("audit save: %+v, %v", saved, err)
	}
	if changes, err = repo.ReconcileContactMembership(ctx, f.account, contact, "contact_tag_change"); err != nil || len(changes) != 0 {
		t.Fatalf("audit assignment: %+v, %v", changes, err)
	}
	if _, err = repo.ReconcileCurrentEvent(ctx, f.event, f.account, true, false, "worker", nil); !errors.Is(err, ErrEventMembershipAuditOnly) {
		t.Fatalf("worker failed to preserve audit policy: %v", err)
	}
	restored, err := repo.ReconcileCurrentEvent(ctx, f.event, f.account, true, true, "manual_reconcile", nil)
	if err != nil || restored.Activated != 1 || restored.Created != 0 || !restored.Applied {
		t.Fatalf("reactivation: %+v, %v", restored, err)
	}
	var participants, history int
	if err = pool.QueryRow(ctx, `SELECT COUNT(DISTINCT participant_id), COUNT(*) FROM crm_audit_events
		WHERE account_id=$1 AND event_id=$2 AND contact_id=$3 AND category='event_membership'`, f.account, f.event, contact).Scan(&participants, &history); err != nil || participants != 1 || history != 3 {
		t.Fatalf("membership audit: %d participants, %d entries, %v", participants, history, err)
	}
}

func TestEventMembershipPreviewLifecycleAndSwappedRoster(t *testing.T) {
	pool := eventLogbookPool(t)
	ctx := context.Background()
	f := eventLogbookFixture(t, pool)
	repo := &EventRepository{db: pool}
	tag := uuid.New()
	logbookExec(t, pool, `INSERT INTO tags(id,account_id,name,color) VALUES($1,$2,'Synthetic','#aabbcc')`, tag, f.account)
	logbookExec(t, pool, `UPDATE events SET status='draft' WHERE account_id=$1 AND id=$2`, f.account, f.event)
	logbookExec(t, pool, `UPDATE event_participants SET membership_state='inactive' WHERE event_id=$1 AND id=$2`, f.event, f.alpha)
	cfg := EventRuleConfig{Includes: []uuid.UUID{tag}}
	preview, err := repo.PreviewEventRule(ctx, f.event, f.account, cfg)
	if err != nil || preview.EventStatus != domain.EventStatusDraft || preview.Deactivated != 1 {
		t.Fatalf("draft preview: %+v, %v", preview, err)
	}
	saved, err := repo.SaveEventRule(ctx, f.event, f.account, cfg, preview.RuleRevision, preview.Fingerprint, nil)
	if err != nil || saved.Applied || saved.Deactivated != 0 {
		t.Fatalf("draft save changed participants: %+v, %v", saved, err)
	}
	if _, err := repo.ReconcileCurrentEvent(ctx, f.event, f.account, true, true, "manual_reconcile", nil); !errors.Is(err, ErrEventStatusConflict) {
		t.Fatalf("draft reconciliation accepted: %v", err)
	}
	preview, err = repo.PreviewEventRule(ctx, f.event, f.account, cfg)
	if err != nil {
		t.Fatal(err)
	}
	logbookExec(t, pool, `UPDATE events SET status='active' WHERE account_id=$1 AND id=$2`, f.account, f.event)
	if _, err = repo.SaveEventRule(ctx, f.event, f.account, cfg, preview.RuleRevision, preview.Fingerprint, nil); !errors.Is(err, ErrEventRulePreviewStale) {
		t.Fatalf("draft preview accepted after activation: %v", err)
	}
	preview, err = repo.PreviewEventRule(ctx, f.event, f.account, cfg)
	if err != nil {
		t.Fatal(err)
	}
	logbookExec(t, pool, `UPDATE event_participants SET membership_state=CASE WHEN id=$2 THEN 'active' ELSE 'inactive' END WHERE event_id=$1`, f.event, f.alpha)
	if _, err = repo.SaveEventRule(ctx, f.event, f.account, cfg, preview.RuleRevision, preview.Fingerprint, nil); !errors.Is(err, ErrEventRulePreviewStale) {
		t.Fatalf("participants changed with equal counts: %v", err)
	}
	for _, status := range []string{"completed", "cancelled"} {
		logbookExec(t, pool, `UPDATE events SET status=$3 WHERE account_id=$1 AND id=$2`, f.account, f.event, status)
		if _, err = repo.ReconcileCurrentEvent(ctx, f.event, f.account, true, true, "manual_reconcile", nil); !errors.Is(err, ErrEventMembershipFrozen) {
			t.Fatalf("closed event %s was reconciled: %v", status, err)
		}
	}
}

func TestCompletedEventReactivationReconcilesOnlyOnConfirmation(t *testing.T) {
	pool := eventLogbookPool(t)
	ctx := context.Background()
	f := eventLogbookFixture(t, pool)
	repo := &EventRepository{db: pool}
	tag := uuid.New()
	logbookExec(t, pool, "INSERT INTO tags(id,account_id,name,color) VALUES($1,$2,'Tarde','#123456')", tag, f.account)
	logbookExec(t, pool, "INSERT INTO event_tags(event_id,tag_id,negate) VALUES($1,$2,false)", f.event, tag)
	logbookExec(t, pool, "UPDATE events SET status='completed' WHERE id=$1", f.event)
	logbookExec(t, pool, "UPDATE event_participants SET stage_id=$1 WHERE id=$2", f.secondStage, f.alpha)
	var first uuid.UUID
	if err := pool.QueryRow(ctx, "SELECT contact_id FROM event_participants WHERE id=$1", f.alpha).Scan(&first); err != nil {
		t.Fatal(err)
	}
	added := uuid.New()
	logbookExec(t, pool, "INSERT INTO contacts(id,account_id,jid,name) VALUES($1,$2,'new@test.invalid','New')", added, f.account)
	logbookExec(t, pool, "INSERT INTO contact_tags(contact_id,tag_id) VALUES($1,$3),($2,$3)", first, added, tag)
	if updates, err := repo.ReconcileContactMembership(ctx, f.account, added, "contact_tag_change"); err != nil || len(updates) > 0 {
		t.Fatalf("closed event was modified: %+v %v", updates, err)
	}
	event, err := repo.GetByID(ctx, f.event)
	if err != nil {
		t.Fatal(err)
	}
	stale := event.UpdatedAt.Add(-1000000000)
	event.ExpectedUpdatedAt = &stale
	if _, err = repo.ReactivateCompleted(ctx, event, nil); !errors.Is(err, ErrEventConfigurationConflict) {
		t.Fatalf("stale reactivation: %v", err)
	}
	expected := event.UpdatedAt
	event.ExpectedUpdatedAt = &expected
	impact, err := repo.ReactivateCompleted(ctx, event, nil)
	if err != nil || !impact.Applied || impact.Created != 1 || impact.Deactivated != 1 {
		t.Fatalf("reactivation: %+v %v", impact, err)
	}
	for contact, want := range map[uuid.UUID]uuid.UUID{first: f.secondStage, added: f.firstStage} {
		var actual uuid.UUID
		err = pool.QueryRow(ctx, "SELECT stage_id FROM event_participants WHERE event_id=$1 AND contact_id=$2 AND membership_state='active'", f.event, contact).Scan(&actual)
		if err != nil || actual != want {
			t.Fatalf("stage = %v, want %v: %v", actual, want, err)
		}
	}
	if _, err = repo.ReactivateCompleted(ctx, event, nil); !errors.Is(err, ErrEventStatusConflict) {
		t.Fatalf("duplicate reactivation: %v", err)
	}
}
