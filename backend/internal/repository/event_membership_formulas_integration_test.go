package repository

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

func TestEventMembershipFormulas(t *testing.T) {
	pool := eventLogbookPool(t)
	repo := &EventRepository{db: pool}
	ctx := context.Background()
	for _, tc := range []struct {
		mode string
		want int
	}{{"AND", 1}, {"OR", 2}, {"advanced", 2}} {
		t.Run(tc.mode, func(t *testing.T) {
			f := eventLogbookFixture(t, pool)
			// The original event has two manual members and no rule. The same
			// contacts enter a second event only when its draft is activated.
			logbookExec(t, pool, `UPDATE event_participants SET membership_source='manual' WHERE event_id=$1`, f.event)
			var contact uuid.UUID
			if err := pool.QueryRow(ctx, `SELECT contact_id FROM event_participants WHERE event_id=$1 AND id=$2`, f.event, f.alpha).Scan(&contact); err != nil {
				t.Fatal(err)
			}
			one, two, blocked := uuid.New(), uuid.New(), uuid.New()
			logbookExec(t, pool, `INSERT INTO tags(id,account_id,name) VALUES ($1,$4,'Tarde'),($2,$4,'Curso'),($3,$4,'Baja')`, one, two, blocked, f.account)
			logbookExec(t, pool, `INSERT INTO contact_tags(contact_id,tag_id) SELECT contact_id,$1 FROM event_participants WHERE event_id=$2`, one, f.event)
			logbookExec(t, pool, `INSERT INTO contact_tags(contact_id,tag_id) VALUES($1,$2)`, contact, two)
			cfg := EventRuleConfig{FormulaMode: tc.mode, Includes: []uuid.UUID{one, two}, Excludes: []uuid.UUID{blocked}}
			if tc.mode == "advanced" {
				cfg = EventRuleConfig{FormulaType: "advanced", Formula: `("Tarde" OR "Curso") AND NOT "Baja"`}
			}
			event := &domain.Event{ID: uuid.New(), AccountID: f.account, Name: "Draft", PipelineID: &f.pipeline, Status: domain.EventStatusDraft}
			logbookExec(t, pool, `INSERT INTO events(id,account_id,name,pipeline_id,status) VALUES($1,$2,$3,$4,$5)`, event.ID, f.account, event.Name, f.pipeline, event.Status)
			save := func(id uuid.UUID, rule EventRuleConfig) EventMembershipImpact {
				t.Helper()
				preview, err := repo.PreviewEventRule(ctx, id, f.account, rule)
				if err != nil {
					t.Fatal(err)
				}
				saved, err := repo.SaveEventRule(ctx, id, f.account, rule, preview.RuleRevision, preview.Fingerprint, nil)
				if err != nil {
					t.Fatal(err)
				}
				return saved
			}
			if draft := save(event.ID, cfg); draft.Applied || draft.Matched != tc.want || draft.Created != 0 {
				t.Fatalf("draft changed pre-tagged contacts: %+v", draft)
			}
			active, err := repo.ActivateEventAndReconcile(ctx, event, nil)
			if err != nil || !active.Applied || active.Created != tc.want || active.EventStatus != domain.EventStatusActive {
				t.Fatalf("activation: %+v, %v", active, err)
			}
			var participant uuid.UUID
			if err := pool.QueryRow(ctx, `UPDATE event_participants SET stage_id=$3 WHERE event_id=$1 AND contact_id=$2 AND stage_id=$4 RETURNING id`,
				event.ID, contact, f.secondStage, f.firstStage).Scan(&participant); err != nil {
				t.Fatal(err)
			}
			for _, state := range []string{"inactive", "active", "inactive", "active"} {
				want := ContactMembershipImpact{EventID: event.ID}
				if state == "inactive" {
					logbookExec(t, pool, `INSERT INTO contact_tags(contact_id,tag_id) VALUES($1,$2)`, contact, blocked)
					want.Deactivated = 1
				} else {
					logbookExec(t, pool, `DELETE FROM contact_tags WHERE contact_id=$1 AND tag_id=$2`, contact, blocked)
					want.Reactivated = 1
				}
				changes, err := repo.ReconcileContactMembership(ctx, f.account, contact, "contact_tag_change")
				if err != nil || len(changes) != 1 || changes[0] != want {
					t.Fatalf("contact sync to %s: %+v, %v", state, changes, err)
				}
				full, err := repo.ReconcileCurrentEvent(ctx, event.ID, f.account, true, false, "worker", nil)
				if err != nil || !full.Applied || full.Unchanged != tc.want-want.Deactivated || full.Created+full.Activated+full.Deactivated != 0 {
					t.Fatalf("worker disagrees with contact sync: %+v, %v", full, err)
				}
				var current string
				if err := pool.QueryRow(ctx, `SELECT membership_state FROM event_participants WHERE event_id=$1 AND contact_id=$2 AND id=$3 AND stage_id=$4`,
					event.ID, contact, participant, f.secondStage).Scan(&current); err != nil || current != state {
					t.Fatalf("participant identity, stage or state changed unexpectedly: %s, %v", current, err)
				}
			}
			if empty := save(f.event, EventRuleConfig{}); empty.Applied || empty.HasRules || empty.Unchanged != 2 {
				t.Fatalf("empty rule affected manual members: %+v", empty)
			}
			var manual int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM event_participants WHERE event_id=$1 AND id IN ($2,$3)
				AND membership_state='active' AND membership_source='manual'`, f.event, f.alpha, f.beta).Scan(&manual); err != nil || manual != 2 {
				t.Fatalf("manual members: %d, %v", manual, err)
			}
		})
	}
}
