package repository

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestEventMembershipRollout(t *testing.T) {
	db := eventLogbookPool(t)
	ctx := context.Background()
	r := NewRepositories(db).Event
	a := uuid.New()
	logbookExec(t, db, "INSERT INTO accounts(id,name) VALUES ($1,'Empty QA')", a)
	t.Cleanup(func() { logbookExec(t, db, "DELETE FROM accounts WHERE id=$1", a) })
	f := eventLogbookFixture(t, db)
	for _, id := range []uuid.UUID{a, f.account} {
		if err := r.SetMembershipPolicy(ctx, id, "audit_only", nil); err != nil {
			t.Fatal(err)
		}
	}
	preview := func(id uuid.UUID) MembershipRollout {
		t.Helper()
		p, err := r.EnableAutomaticMembership(ctx, id, "")
		if err != nil || p.Mode != "audit_only" || p.Enabled || len(p.Fingerprint) != 64 {
			t.Fatalf("invalid preview %+v: %v", p, err)
		}
		return p
	}
	empty := preview(a)
	manual := preview(f.account)
	if len(empty.Events)+len(manual.Events) != 0 {
		t.Fatal("a manual event must never be reconciled")
	}
	if _, err := r.EnableAutomaticMembership(ctx, f.account, empty.Fingerprint); !errors.Is(err, ErrEventRulePreviewStale) {
		t.Fatal("accepted another account's review")
	}
	t.Run("concurrent writer", func(t *testing.T) {
		lock, err := db.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Rollback(ctx)
		logbookExec(t, lock, "SELECT pg_advisory_xact_lock(hashtext($1::text))", a)
		if _, err := r.EnableAutomaticMembership(ctx, a, empty.Fingerprint); !errors.Is(err, ErrEventRulePreviewStale) {
			t.Fatal("expected another review after concurrent writes")
		}
	})
	for i := range 2 {
		res, err := r.EnableAutomaticMembership(ctx, a, empty.Fingerprint)
		if err != nil || res.Mode != "strict" || res.Enabled != (i == 0) {
			t.Fatalf("empty account attempt %d: %+v, %v", i, res, err)
		}
	}
	var audits int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM crm_audit_events WHERE account_id=$1 AND category='event_membership_policy'", a).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("wanted a single activation, got %d: %v", audits, err)
	}
	tag := uuid.New()
	logbookExec(t, db, "INSERT INTO tags(id,account_id,name) VALUES($1,$2,'Afternoon')", tag, f.account)
	logbookExec(t, db, "INSERT INTO event_tags(event_id,tag_id) VALUES($1,$2)", f.event, tag)
	if _, err := r.EnableAutomaticMembership(ctx, f.account, manual.Fingerprint); !errors.Is(err, ErrEventRulePreviewStale) {
		t.Fatal("accepted a review made before a rule was added")
	}
	unsafe := preview(f.account)
	if len(unsafe.Events) != 1 || unsafe.Events[0].Deactivated != 2 {
		t.Fatal("must detect affected participants")
	}
	if _, err := r.EnableAutomaticMembership(ctx, f.account, unsafe.Fingerprint); !errors.Is(err, ErrUnsafeMembershipRollout) {
		t.Fatal("automatic rollout was allowed to remove participants")
	}
	logbookExec(t, db, "INSERT INTO contact_tags(contact_id,tag_id) SELECT id,$1 FROM contacts WHERE account_id=$2", tag, f.account)
	safe := preview(f.account)
	logbookExec(t, db, "INSERT INTO contacts(account_id,jid,name) VALUES($1,'unmatched@test.invalid','New')", f.account)
	logbookExec(t, db, "INSERT INTO contact_tags(contact_id,tag_id) SELECT id,$1 FROM contacts WHERE account_id=$2 AND jid='unmatched@test.invalid'", tag, f.account)
	if _, err := r.EnableAutomaticMembership(ctx, f.account, safe.Fingerprint); !errors.Is(err, ErrEventRulePreviewStale) {
		t.Fatal("stale matches accepted")
	}
	final := preview(f.account)
	if result, err := r.EnableAutomaticMembership(ctx, f.account, final.Fingerprint); err != nil || !result.Enabled || result.Events[0].Created != 1 {
		t.Fatalf("safe rollout: %+v, %v", result, err)
	}
	for _, want := range []int{1, 0} {
		result, err := r.ReconcileCurrentEvent(ctx, f.event, f.account, true, false, "worker", nil)
		if err != nil || result.Created != want || result.Activated != 0 || result.Deactivated != 0 {
			t.Fatalf("worker recovery: %+v, %v", result, err)
		}
	}
}
