package repository

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"strings"
	"testing"
)

// Reproduce J01 before adding peer proof. If either link exists when creating
// the contacts, normal identity resolution may correctly reuse one record.
type reviewFixture struct {
	db                                         *pgxpool.Pool
	ctx                                        context.Context
	account, north, south, a, b, first, second uuid.UUID
	pn, lid                                    string
}

func reviewTwoLines(t *testing.T) reviewFixture {
	t.Helper()
	p := programSurveyIntegrityPool(t)
	account, north := privatePeerFixture(t, p)
	south := uuid.New()
	r := NewRepositories(p)
	const session = "synthetic-private-session"
	ctx := WithCompanionSession(context.Background(), session)
	integrityExec(t, p, `UPDATE devices SET name='Línea Norte' WHERE account_id=$1 AND id=$2`, account, north)
	integrityExec(t, p, `INSERT INTO devices(id,account_id,name,status) VALUES($1,$2,'Línea Sur','connected')`, south, account)
	bind := func(id uuid.UUID, pn, lid string) {
		t.Helper()
		if _, err := r.Chat.BindWhatsAppOwner(ctx, account, id, pn, lid, session); err != nil {
			t.Fatal(err)
		}
	}
	bind(north, "51900000117@s.whatsapp.net", "745217@lid")
	bind(south, "51900000118@s.whatsapp.net", "745218@lid")
	const pn, lid = "51900000003@s.whatsapp.net", "7003@lid"
	one, err := r.Chat.GetOrCreate(ctx, account, north, pn, "Jaime Prueba")
	if err != nil {
		t.Fatal(err)
	}
	two, err := r.Chat.GetOrCreate(ctx, account, south, lid, "")
	if err != nil {
		t.Fatal(err)
	}
	if one.ContactID == nil || two.ContactID == nil || *one.ContactID == *two.ContactID || one.ID == two.ID {
		t.Fatal("expected split origin")
	}
	a, b := *one.ContactID, *two.ContactID
	integrityExec(t, p, `UPDATE contacts SET name='Jaime Prueba',phone='51900000003' WHERE account_id=$1 AND id=$2`, account, a)
	integrityExec(t, p, `UPDATE contacts SET name=NULL,custom_name=NULL,last_name=NULL,short_name=NULL,push_name=NULL,phone=NULL,whatsapp_username=NULL,email=NULL WHERE account_id=$1 AND id=$2`, account, b)
	privatePeerProof(t, p, account, north, pn, lid)
	privatePeerProof(t, p, account, south, pn, lid)
	privatePeerCounts(t, p, account, 2, 2, 0)
	reviewCheck(t, p, `SELECT count(*)=0 FROM messages WHERE account_id=$1`, account)
	reviewCheck(t, p, `SELECT count(*)=0 FROM contact_phones WHERE contact_id=$1`, b)
	return reviewFixture{p, ctx, account, north, south, a, b, one.ID, two.ID, pn, lid}
}

func TestReviewJ01UnnamedTwoLines(t *testing.T) {
	f := reviewTwoLines(t)
	r := NewRepositories(f.db).Contact
	access := ReviewAccess{Account: f.account, Leads: true, Chats: true}
	page, err := r.ContactReviews(f.ctx, access, "all", 0, 100)
	if err != nil || len(page.Groups) != 1 || page.Groups[0].Confidence != "high" {
		t.Fatalf("unexpected suggestion: %v", err)
	}
	req := ReviewRequest{Kind: "contacts", KeepID: f.a, MergeIDs: []uuid.UUID{f.b}}
	plan, err := r.PreviewMergeContactsForActor(f.ctx, access, req)
	if err != nil || plan.Conflict != "" || plan.Token == uuid.Nil || len(plan.Conversations) != 2 {
		t.Fatalf("two separate roots: %v", err)
	}
	seen := map[uuid.UUID]bool{}
	for _, ch := range plan.Conversations {
		if len(ch.Origins) != 1 || ch.Origins[0].ChatID != ch.RootID || ch.Origins[0].ContactID != map[uuid.UUID]uuid.UUID{f.first: f.a, f.second: f.b}[ch.RootID] {
			t.Fatal("incorrect chat owner")
		}
		if ch.Sources != 1 || ch.Visible != 0 || ch.Verified || seen[ch.RootID] {
			t.Fatal("cross-line consolidation")
		}
		seen[ch.RootID] = true
	}
	if !seen[f.first] || !seen[f.second] {
		t.Fatal("wrong roots")
	}
	raw, _ := json.Marshal(plan)
	if plan.ExpiresAt == nil || len(plan.IdentityEvidence) != 1 || len(plan.IdentityEvidence[0].VerifiedLines) != 2 || plan.IdentityEvidence[0].Kind != "whatsapp_pair_current" || len(plan.WhatsAppPhones) > 0 {
		t.Fatalf("wrong evidence: %+v", plan.IdentityEvidence)
	}
	if !strings.Contains(string(raw), f.b.String()) || strings.Contains(string(raw), "@lid") {
		t.Fatal("missing contact reference")
	}
	privatePeerCounts(t, f.db, f.account, 2, 2, 0)
	reviewCheck(t, f.db, `SELECT count(*)=0 FROM contact_review_operations WHERE account_id=$1 AND applied_at IS NOT NULL`, f.account)
}

func (f reviewFixture) related(t *testing.T) []uuid.UUID {
	t.Helper()
	tx, err := f.db.BeginTx(f.ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(f.ctx)
	ids, err := NewRepositories(f.db).Contact.IdentifyRelatedContactIDs(f.ctx, tx, f.account, "51900000003")
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func TestReviewDetailReadOnlyAndScoped(t *testing.T) {
	f := reviewTwoLines(t)
	r := NewRepositories(f.db).Contact
	access := ReviewAccess{Account: f.account, Chats: true, Leads: true, Tasks: true, Programs: true, Events: true}
	if ids := f.related(t); len(ids) != 1 || ids[0] != f.b {
		t.Fatal("missing authorized related result")
	}
	req := ReviewRequest{Kind: "contacts", KeepID: f.b, MergeIDs: []uuid.UUID{f.a}}
	plan, err := r.PreviewMergeContactsForActor(f.ctx, access, req)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		d, err := r.ReviewDetail(f.ctx, access, f.b, "", 0)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(d)
		if len(d.Sections) != 6 || d.Sections[0].Total != 1 || !strings.Contains(string(raw), "Línea Sur") || strings.Contains(string(raw), "Línea Norte") || strings.Contains(string(raw), "@lid") || strings.Contains(string(raw), "51900000003") {
			t.Fatalf("incorrect detail: %s", raw)
		}
	}
	restricted := ReviewAccess{Account: f.account}
	for _, view := range []string{"count", "all"} {
		page, err := r.ContactReviews(f.ctx, restricted, view, 0, 10)
		if err != nil || page.Count != 0 || len(page.Groups) > 0 {
			t.Fatalf("leaked private pair for %s: %v", view, err)
		}
	}
	detail, err := r.ReviewDetail(f.ctx, restricted, f.b, "", 0)
	if err != nil || len(detail.Sections) != 1 || detail.Sections[0].Key != "observations" {
		t.Fatalf("module access: %v", err)
	}
	if _, err = r.ReviewDetail(f.ctx, restricted, f.b, "chats", 0); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("unexpected chat access")
	}
	if _, err = r.ReviewDetail(f.ctx, ReviewAccess{Account: uuid.New()}, f.b, "", 0); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("unexpected foreign access")
	}
	reviewCheck(t, f.db, `SELECT count(*)=1 AND bool_and(applied_at IS NULL) FROM contact_review_operations WHERE account_id=$1`, f.account)
	req.Token = plan.Token
	if _, err = r.MergeContactsForActor(f.ctx, access, req); err != nil {
		t.Fatal(err)
	}
	privatePeerCounts(t, f.db, f.account, 1, 2, 0)
	if _, err = r.ReviewDetail(f.ctx, access, f.a, "", 0); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("redirected absorbed contact")
	}
	if ids := f.related(t); len(ids) != 0 {
		t.Fatal("self reference")
	}
}

func TestReviewRelatedSuppression(t *testing.T) {
	f := reviewTwoLines(t)
	r := NewRepositories(f.db).Contact
	a := ReviewAccess{Account: f.account, Chats: true}
	key := f.a.String() + ":" + f.b.String()
	if err := r.ReviewDecision(f.ctx, a, key, "dismiss"); err != nil {
		t.Fatal(err)
	}
	if len(f.related(t)) != 0 {
		t.Fatal("dismissed contact suggested")
	}
	if err := r.ReviewDecision(f.ctx, a, key, "restore"); err != nil {
		t.Fatal(err)
	}
	if len(f.related(t)) != 1 {
		t.Fatal("not restored")
	}
	integrityExec(t, f.db, `UPDATE devices SET name='Central' WHERE account_id=$1`, f.account)
	plan, err := r.PreviewMergeContactsForActor(f.ctx, a, ReviewRequest{Kind: "contacts", KeepID: f.a, MergeIDs: []uuid.UUID{f.b}})
	if err != nil || len(plan.Conversations) != 2 || plan.Conversations[0].Line == plan.Conversations[1].Line {
		t.Fatal("ambiguous device names")
	}
	integrityExec(t, f.db, `DELETE FROM whatsapp_transport_pairs WHERE account_id=$1`, f.account)
	if len(f.related(t)) != 0 {
		t.Fatal("historical contact suggested")
	}
}

func TestReviewDetailPagingAndContactData(t *testing.T) {
	f := reviewTwoLines(t)
	a := ReviewAccess{Account: f.account, Leads: true}
	r := NewRepositories(f.db).Contact
	integrityExec(t, f.db, `INSERT INTO interactions(account_id,contact_id,type,notes,created_at)
 SELECT $1,$2,'note','Observación '||i,now()-i*interval '1 hour' FROM generate_series(1,12) i`, f.account, f.a)
	integrityExec(t, f.db, `UPDATE accounts SET leads_enabled=false,lead_automation_enabled=false WHERE id=$1`, f.account)
	integrityExec(t, f.db, `INSERT INTO contact_phones(contact_id,phone) VALUES($1,'51900000008')`, f.b)
	field := uuid.New()
	integrityExec(t, f.db, `INSERT INTO custom_field_definitions(id,account_id,name,slug,field_type,config)
 VALUES($1,$2,'Cohorte','cohorte','multi_select','{"options":[{"label":"Azul","value":"color-1"}]}')`, field, f.account)
	integrityExec(t, f.db, `INSERT INTO custom_field_values(contact_id,field_id,value_text,value_json)
 VALUES($1,$2,'old-value','["color-1",{"unexpected":"other-value"}]')`, f.b, field)
	d, err := r.ReviewDetail(f.ctx, a, f.a, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Sections) != 1 || d.Sections[0].Total != 12 {
		t.Fatalf("unexpected sections: %+v", d.Sections)
	}
	var first, last []struct {
		ID    uuid.UUID
		Label string
	}
	if err = json.Unmarshal(d.Sections[0].Items, &first); err != nil || len(first) != 10 || first[0].Label != "Observación 1" {
		t.Fatal("first page")
	}
	d, err = r.ReviewDetail(f.ctx, a, f.a, "observations", 10)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(d.Sections[0].Items, &last); err != nil || len(last) != 2 || last[0].Label != "Observación 11" {
		t.Fatal("second page")
	}
	d, err = r.ReviewDetail(f.ctx, a, f.b, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Phones) != 1 || d.Phones[0] != "51900000008" || !strings.Contains(string(d.Fields), "Azul") || strings.Contains(string(d.Fields), "-value") {
		t.Fatalf("fields: %s", d.Fields)
	}
	if _, err = r.ReviewDetail(f.ctx, a, f.a, "leads", 0); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("disabled module")
	}
	a.Chats = true
	plan, err := r.PreviewMergeContactsForActor(f.ctx, a, ReviewRequest{Kind: "contacts", KeepID: f.a, MergeIDs: []uuid.UUID{f.b}})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Contacts[1].HasExtraPhone == nil || !*plan.Contacts[1].HasExtraPhone {
		t.Fatal("missing extra number")
	}
}
