package database

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/pkg/config"
)

// Run immediately after clean startup, before any restart or policy read can
// mask a missing policy on a new account.
func testEventMembershipDefaults(t *testing.T, db *pgxpool.Pool) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	repos := repository.NewRepositories(db)
	services := service.NewServices(repos, nil, nil)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	admin := &domain.Account{Name: "Admin event rules", Slug: "admin-events", Plan: "basic", MaxDevices: 5, IsActive: true}
	if err := services.Account.CreateWithSubscription(ctx, admin); err != nil {
		t.Fatal(err)
	}
	signup, err := services.Auth.RegisterAccount(ctx, service.RegisterAccountInput{
		AccountName: "Signup event rules", Email: "signup-events@test.invalid", Password: uuid.NewString(),
	})
	if err != nil {
		t.Fatal(err)
	}
	classic := &domain.Account{Name: "Classic event rules", Slug: "classic-events", Plan: "basic", MaxDevices: 5, IsActive: true}
	if err := repos.Account.Create(ctx, classic); err != nil {
		t.Fatal(err)
	}
	seed := &config.Config{AdminUser: "seed-events", AdminEmail: "seed-events@test.invalid", AdminPassword: uuid.NewString()}
	if err := SeedAdmin(db, seed); err != nil {
		t.Fatal(err)
	}
	var seededID uuid.UUID
	if err := db.QueryRow(ctx, `SELECT account_id FROM users WHERE username=$1`, seed.AdminUser).Scan(&seededID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{admin.ID, signup.Account.ID, classic.ID, seededID} {
		assertInt(t, db, `SELECT COUNT(*) FROM event_membership_policy_state
			WHERE account_id=$1 AND mode='strict' AND enabled_at IS NOT NULL
			AND audited_at IS NULL AND enabled_by IS NULL`, 1, id)
	}

	// Same tag name in two accounts. One account explicitly chooses preview only.
	if err := repos.Event.SetMembershipPolicy(ctx, signup.Account.ID, "audit_only", &signup.User.ID); err != nil {
		t.Fatal(err)
	}
	addRule := func(accountID uuid.UUID, mode string) (uuid.UUID, uuid.UUID) {
		t.Helper()
		eventID, tagID := uuid.New(), uuid.New()
		exec(`INSERT INTO events(id,account_id,name,status) VALUES($1,$2,'Afternoon','active')`, eventID, accountID)
		exec(`INSERT INTO tags(id,account_id,name) VALUES($1,$2,'Tarde')`, tagID, accountID)
		rule := repository.EventRuleConfig{FormulaType: "simple", FormulaMode: "OR", Includes: []uuid.UUID{tagID}}
		preview, err := repos.Event.PreviewEventRule(ctx, eventID, accountID, rule)
		if err != nil || preview.PolicyMode != mode || preview.Applied {
			t.Fatalf("preview: %+v, %v", preview, err)
		}
		saved, err := repos.Event.SaveEventRule(ctx, eventID, accountID, rule, preview.RuleRevision, preview.Fingerprint, nil)
		if err != nil || saved.PolicyMode != mode || saved.Applied != (mode == "strict") {
			t.Fatalf("save rule: %+v, %v", saved, err)
		}
		return eventID, tagID
	}
	tagContact := func(accountID, tagID uuid.UUID) uuid.UUID {
		t.Helper()
		contactID := uuid.New()
		exec(`INSERT INTO contacts(id,account_id,jid,name) VALUES($1,$2,$3,'Event contact')`,
			contactID, accountID, contactID.String()+"@test.invalid")
		if _, err := services.ContactProfile.Update(ctx, accountID, contactID, repository.ContactProfilePatch{
			TagIDsSet: true, TagIDs: []uuid.UUID{tagID},
		}); err != nil {
			t.Fatal(err)
		}
		return contactID
	}
	eventID, tagID := addRule(admin.ID, "strict")
	auditEvent, auditTag := addRule(signup.Account.ID, "audit_only")
	contactID := tagContact(admin.ID, tagID)
	auditContact := tagContact(signup.Account.ID, auditTag)
	if n, err := services.Event.ReconcileContactEventMembership(ctx, signup.Account.ID, auditContact); err != nil || n != 0 {
		t.Fatalf("preview-only reconciliation: %d, %v", n, err)
	}
	if n, err := services.Event.ReconcileContactEventMembership(ctx, admin.ID, auditContact); err != nil || n != 0 {
		t.Fatalf("cross-account reconciliation: %d, %v", n, err)
	}
	// Concurrent notifications for the same tag change must create one
	// membership, one audit record and one reported addition.
	type result struct {
		added int
		err   error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			n, err := services.Event.ReconcileContactEventMembership(ctx, admin.ID, contactID)
			results <- result{n, err}
		}()
	}
	first, second := <-results, <-results
	if first.err != nil || second.err != nil || first.added+second.added != 1 {
		t.Fatalf("duplicate tag notifications: %+v / %+v", first, second)
	}
	assertInt(t, db, `SELECT COUNT(*) FROM crm_audit_events WHERE account_id=$1 AND event_id=$2 AND contact_id=$3
		AND category='event_membership' AND action='created' AND source='contact_tag_change'`, 1, admin.ID, eventID, contactID)

	// A missed hook must be recovered by the periodic worker exactly once.
	missed := tagContact(admin.ID, tagID)
	for _, want := range []int{1, 0} {
		added, removed, err := services.Event.ReconcileEventParticipants(ctx, eventID, admin.ID, "OR", []uuid.UUID{tagID}, nil, nil)
		if err != nil || added != want || removed != 0 {
			t.Fatalf("worker added=%d (want %d), removed=%d, err=%v", added, want, removed, err)
		}
	}
	assertInt(t, db, `SELECT COUNT(*) FROM event_participants WHERE event_id=$1 AND membership_state='active'
		AND membership_source='rule' AND contact_id IN ($2,$3)`, 2, eventID, contactID, missed)
	if added, removed, err := services.Event.ReconcileEventParticipants(ctx, auditEvent, signup.Account.ID, "OR", []uuid.UUID{auditTag}, nil, nil); err != nil || added != 0 || removed != 0 {
		t.Fatalf("preview-only worker: %d added, %d removed, %v", added, removed, err)
	}
	assertInt(t, db, `SELECT COUNT(*) FROM event_participants WHERE event_id=$1`, 0, auditEvent)

	// An absent row on a real account uses the same read-only fallback before
	// restart. A missing account must never look like a strict account.
	exec(`DELETE FROM event_membership_policy_state WHERE account_id=$1`, classic.ID)
	if mode, err := repos.Event.GetMembershipPolicy(ctx, classic.ID); err != nil || mode != "strict" {
		t.Fatalf("policy gap: mode=%q, err=%v", mode, err)
	}
	assertInt(t, db, `SELECT COUNT(*) FROM event_membership_policy_state WHERE account_id=$1`, 0, classic.ID)
	if mode, err := repos.Event.GetMembershipPolicy(ctx, uuid.New()); err == nil || mode != "" {
		t.Fatalf("missing account: mode=%q, err=%v", mode, err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	assertInt(t, db, `SELECT COUNT(*) FROM event_membership_policy_state WHERE account_id=$1
		AND mode='strict' AND enabled_at IS NOT NULL`, 1, classic.ID)
	assertInt(t, db, `SELECT COUNT(*) FROM event_membership_policy_state WHERE account_id=$1
		AND mode='audit_only' AND audited_at IS NOT NULL AND enabled_at IS NULL`, 1, signup.Account.ID)
}
