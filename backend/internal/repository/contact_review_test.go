package repository

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
)

func TestReviewRejectsUntrustedCoordinates(t *testing.T) {
	for _, bad := range []string{"51900000003@lid", "123456789@g.us", "0987654321@newsletter", "ABC988776655", "111-abc", "123456", "00000000", ""} {
		if reviewPhone(bad) != "" {
			t.Errorf("parsed non phone %q", bad)
		}
	}
	if reviewPhone("987 654 321") != "51987654321" || reviewPhone("+1 415-555-0123") != "14155550123" {
		t.Fatal("phone normalization")
	}
	if reviewFold("  José  PÉREZ ") != "jose perez" || validReviewDNI("11111111") || !validReviewDNI("01235678") {
		t.Fatal("invalid matching keys")
	}
	x, y := uuid.New(), uuid.New()
	for _, q := range []ReviewRequest{{Kind: "contacts", KeepID: x}, {Kind: "contacts", KeepID: x, MergeIDs: []uuid.UUID{x}}, {Kind: "contacts", KeepID: x, MergeIDs: []uuid.UUID{y, y}}, {Kind: "chats", KeepID: x, MergeIDs: []uuid.UUID{y}}, {Kind: "contacts", KeepID: x, MergeIDs: []uuid.UUID{uuid.Nil}}} {
		if _, err := q.members(); err == nil {
			t.Fatalf("unsafe selection %+v", q)
		}
	}
}
func reviewSyntheticContact(t *testing.T, p *pgxpool.Pool, account uuid.UUID, name, phone string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	integrityExec(t, p, `INSERT INTO contacts(account_id,id,jid,name,phone) VALUES($1,$2,$3,$4,NULLIF($5,''))`, account, id, id.String()+"@manual", name, phone)
	return id
}
func reviewCheck(t *testing.T, p *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	var ok bool
	if err := p.QueryRow(context.Background(), sql, args...).Scan(&ok); err != nil || !ok {
		t.Fatalf("review invariant: %s (%v)", sql, err)
	}
}
func TestReviewManualSeveralContactsPreservesHistoryAndRetry(t *testing.T) {
	p := programSurveyIntegrityPool(t)
	account, _ := privatePeerFixture(t, p)
	a := ReviewAccess{Account: account, Leads: true, Chats: true, Events: true, Programs: true}
	ctx := context.Background()
	r := NewRepositories(p).Contact
	x := reviewSyntheticContact(t, p, account, "Original A", "987654321")
	y := reviewSyntheticContact(t, p, account, "Original B", "51976543210")
	z := reviewSyntheticContact(t, p, account, "Original C", "")
	tag := uuid.New()
	integrityExec(t, p, `INSERT INTO tags(id,account_id,name,color) VALUES($1,$2,'QA label','#001133')`, tag, account)
	integrityExec(t, p, `INSERT INTO contact_tags(contact_id,tag_id) VALUES ($1,$2)`, y, tag)
	integrityExec(t, p, `UPDATE contacts SET google_resource_name='people/qaA',google_sync=true WHERE id=$1`, x)
	integrityExec(t, p, `UPDATE contacts SET google_resource_name='people/qaB',google_sync=true,do_not_contact=true,whatsapp_username='perfil_qa_83' WHERE id=$1`, y)
	integrityExec(t, p, `INSERT INTO leads(account_id,contact_id,jid,title) SELECT account_id,id,jid,name FROM contacts WHERE account_id=$1`, account)
	req := ReviewRequest{Kind: "contacts", KeepID: x, MergeIDs: []uuid.UUID{y, z}}
	plan, err := r.PreviewMergeContactsForActor(ctx, a, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.GoogleIDs) != 2 || len(plan.Tags) != 1 || len(plan.Leads) != 3 || len(plan.Phones) != 2 || plan.Conflict != "" {
		t.Fatal("incomplete review")
	}
	if _, err = r.MergeContactsForActor(ctx, a, req); err == nil {
		t.Fatal("confirmation without preview")
	}
	req.Token = plan.Token
	if _, err = r.MergeContactsForActor(ctx, a, req); err == nil {
		t.Fatal("missing Google choice")
	}
	req.GoogleID = y
	req.Edits = map[string]string{"custom_name": "Unified QA", "phone": "51976543210", "email": "qa@example.invalid", "notes": "Synthetic"}
	req.TagIDs = []uuid.UUID{tag}
	result, err := r.MergeContactsForActor(ctx, a, req)
	if err != nil {
		t.Fatal(err)
	}
	if result.Replayed || result.Contact.ID != x || cleanStringPtr(result.Contact.CustomName) != "Unified QA" {
		t.Fatal("wrong resolved contact")
	}
	got, err := r.MergeContactsForActor(ctx, a, req)
	if err != nil || !got.Replayed {
		t.Fatalf("lost response: %v", err)
	}
	req.Edits["custom_name"] = "changed"
	if _, err = r.MergeContactsForActor(ctx, a, req); err == nil {
		t.Fatal("reused key with different edits")
	}
	reviewCheck(t, p, `SELECT do_not_contact AND google_resource_name='people/qaB' AND whatsapp_username='perfil_qa_83' AND phone='51976543210' FROM contacts WHERE id=$1`, x)
	reviewCheck(t, p, `SELECT count(*)=1 FROM contact_phones WHERE contact_id=$1 AND clarin_peer_lookup_phone(phone)='51987654321'`, x)
	reviewCheck(t, p, `SELECT count(*)=3 FROM leads WHERE contact_id=$1`, x)
	reviewCheck(t, p, `SELECT count(*)=1 FROM contact_tags WHERE contact_id=$1 AND tag_id=$2`, x, tag)
	reviewCheck(t, p, `SELECT count(*)=1 AND bool_and(recovery IS NOT NULL) FROM contact_review_operations WHERE account_id=$1 AND applied_at IS NOT NULL`, account)
	later := reviewSyntheticContact(t, p, account, "Final QA", "")
	if _, err = r.MergeContacts(ctx, account, later, []uuid.UUID{x}, nil); err != nil {
		t.Fatal(err)
	}
	req.Edits["custom_name"] = "Unified QA"
	if _, err = r.MergeContactsForActor(ctx, a, req); err == nil || !strings.Contains(ReviewFailure(err), "ya se guardó") {
		t.Fatalf("retry after a subsequent merge did not direct to history: %v", err)
	}
	page, err := r.ContactReviews(ctx, a, "history", 0, 10)
	if err != nil || page.Total != 2 || len(page.History) != 2 {
		t.Fatalf("missing audit %v", err)
	}
	rows, total, err := r.GetByAccountIDWithFilters(ctx, account, domain.ContactFilter{Search: "Original B", Limit: 10})
	if err != nil || total != 1 || len(rows) != 1 || rows[0].ID != later {
		t.Fatalf("search after repeated merge %d %v", total, err)
	}
}

func TestReviewDetectionDismissalAndIsolation(t *testing.T) {
	p := programSurveyIntegrityPool(t)
	account, _ := privatePeerFixture(t, p)
	other, _ := privatePeerFixture(t, p)
	ctx := context.Background()
	r := NewRepositories(p).Contact
	a := ReviewAccess{Account: account}
	x := reviewSyntheticContact(t, p, account, "José Pérez", "987654321")
	y := reviewSyntheticContact(t, p, account, "Jose Perez", "51987654321")
	stranger := reviewSyntheticContact(t, p, other, "Jose Perez", "51987654321")
	req := ReviewRequest{Kind: "contacts", KeepID: x, MergeIDs: []uuid.UUID{stranger}}
	if _, err := r.PreviewMergeContactsForActor(ctx, a, req); err == nil {
		t.Fatal("cross-account selection accepted")
	}
	page, err := r.ContactReviews(ctx, a, "pending", 0, 20)
	if err != nil || page.Count != 1 || len(page.Groups) != 1 {
		t.Fatalf("normalization or isolation: %+v %v", page, err)
	}
	group := page.Groups[0]
	if len(group.Contacts) != 2 || slices.ContainsFunc(group.Contacts, func(c *domain.ContactDuplicateCandidate) bool { return c.Contact.ID == stranger }) {
		t.Fatal("unexpected group")
	}
	if err = r.ReviewDecision(ctx, a, group.GroupKey, "dismiss"); err != nil {
		t.Fatal(err)
	}
	integrityExec(t, p, `UPDATE contacts SET updated_at=now(),tags=ARRAY['changes'] WHERE id=$1`, x)
	page, err = r.ContactReviews(ctx, a, "dismissed", 0, 1)
	if err != nil || len(page.Groups) != 1 || page.Count != 0 {
		t.Fatalf("dismissal lost %v", err)
	}
	integrityExec(t, p, `UPDATE contacts SET dni='01235678' WHERE account_id=$1`, account)
	page, err = r.ContactReviews(ctx, a, "pending", 0, 10)
	if err != nil || page.Count != 1 || page.Groups[0].Confidence != "high" {
		t.Fatalf("new evidence not surfaced %v", err)
	}
	req.MergeIDs = []uuid.UUID{y}
	plan, err := r.PreviewMergeContactsForActor(ctx, a, req)
	if err != nil {
		t.Fatal(err)
	}
	req.Token = plan.Token
	integrityExec(t, p, `UPDATE contacts SET name='Changed after preview' WHERE id=$1`, y)
	if _, err = r.MergeContactsForActor(ctx, a, req); !errors.Is(err, reviewStale) {
		t.Fatalf("stale plan accepted %v", err)
	}
	reviewCheck(t, p, `SELECT count(*)=2 FROM contacts WHERE account_id=$1`, account)
	reviewCheck(t, p, `SELECT count(*)=1 FROM contacts WHERE account_id=$1`, other)
}
func TestReviewConcurrentOverlappingConfirmations(t *testing.T) {
	p := programSurveyIntegrityPool(t)
	account, _ := privatePeerFixture(t, p)
	ctx := context.Background()
	r := NewRepositories(p).Contact
	a := ReviewAccess{Account: account}
	middle := reviewSyntheticContact(t, p, account, "Middle", "")
	var requests []ReviewRequest
	for _, n := range []string{"First", "Last"} {
		requests = append(requests, ReviewRequest{Kind: "contacts", KeepID: reviewSyntheticContact(t, p, account, n, ""), MergeIDs: []uuid.UUID{middle}})
	}
	for i := range requests {
		plan, err := r.PreviewMergeContactsForActor(ctx, a, requests[i])
		if err != nil {
			t.Fatal(err)
		}
		requests[i].Token = plan.Token
	}
	var wg sync.WaitGroup
	out := make(chan error, 2)
	for _, req := range requests {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := r.MergeContactsForActor(ctx, a, req); out <- err }()
	}
	wg.Wait()
	close(out)
	ok := 0
	for e := range out {
		if e == nil {
			ok++
		} else if !errors.Is(e, reviewStale) {
			t.Fatal(e)
		}
	}
	if ok != 1 {
		t.Fatalf("expected one success, got %d", ok)
	}
	reviewCheck(t, p, `SELECT count(*)=2 FROM contacts WHERE account_id=$1`, account)
}

func TestReviewWhatsAppContract(t *testing.T) {
	for _, scenario := range []string{"A01", "A10", "B01"} {
		t.Run(scenario, func(t *testing.T) {
			p := programSurveyIntegrityPool(t)
			account, device := privatePeerFixture(t, p)
			r := NewRepositories(p)
			a := ReviewAccess{Account: account, Leads: true, Chats: true}
			const session = "synthetic-private-session"
			ctx := WithCompanionSession(context.Background(), session)
			bind := func(id uuid.UUID, ownPN, ownLID string) {
				if _, err := r.Chat.BindWhatsAppOwner(ctx, account, id, ownPN, ownLID, session); err != nil {
					t.Fatal(err)
				}
			}
			bind(device, "51900000117@s.whatsapp.net", "745217@lid")
			pn, lid := "51900000003@s.whatsapp.net", "7003@lid"
			primary, err := r.Chat.GetOrCreate(ctx, account, device, pn, "Cliente Final QA")
			if err != nil {
				t.Fatal(err)
			}
			otherDevice := device
			if scenario == "B01" {
				otherDevice = uuid.New()
				integrityExec(t, p, `INSERT INTO devices(id,account_id,name,status) VALUES($1,$2,'QA Línea 2','connected')`, otherDevice, account)
				bind(otherDevice, "51900000118@s.whatsapp.net", "745218@lid")
			}
			profile, err := r.Chat.GetOrCreate(ctx, account, otherDevice, lid, "perfil_qa_83")
			if err != nil {
				t.Fatal(err)
			}
			if primary.ID == profile.ID || *primary.ContactID == *profile.ContactID {
				t.Fatal("fixture did not split")
			}
			for i, ch := range []*domain.Chat{primary, profile} {
				n, offset := []int{332, 63}[i], i*332
				if scenario == "A10" {
					n = 19
					offset = 0
				}
				integrityExec(t, p, `INSERT INTO messages(account_id,device_id,chat_id,message_id,from_jid,body,timestamp,message_type,is_from_me,is_read,provider)
    SELECT $1,$2,$3,'synthetic-'||(idx+$6::int)::text,$4,'Synthetic','2026-12-02 12:00:00+00'::timestamptz+ (idx+$6::int)*interval '5 seconds','text',false,true,'whatsapp_web' FROM generate_series(1,$5::int) idx`, account, ch.DeviceID, ch.ID, ch.JID, n, offset)
				integrityExec(t, p, `INSERT INTO leads(account_id,contact_id,jid,title) VALUES($1,$2,$3,'QA opportunity')`, account, ch.ContactID, ch.JID)
			}
			target := lid
			if scenario == "A10" {
				target = "7004@lid"
			}
			privatePeerProof(t, p, account, device, pn, target)
			privatePeerCounts(t, p, account, 2, 2, 2)
			req := ReviewRequest{Kind: "contacts", KeepID: *primary.ContactID, MergeIDs: []uuid.UUID{*profile.ContactID}}
			page, err := r.Contact.ContactReviews(ctx, a, "all", 0, 100)
			if err != nil {
				t.Fatal(err)
			}
			if len(page.Groups) != 1 {
				t.Errorf("expected detection in %s, got %d", scenario, len(page.Groups))
			}
			plan, err := r.Contact.PreviewMergeContactsForActor(ctx, a, req)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "A10" {
				if plan.Conflict == "" || plan.Token != uuid.Nil {
					t.Fatal("reassigned PN must override all 19 copies")
				}
				privatePeerCounts(t, p, account, 2, 2, 2)
				return
			}
			expected := 1
			if scenario == "B01" {
				expected = 2
			}
			if len(plan.Conversations) != expected || plan.Conflict != "" {
				t.Fatalf("unexpected plan: %+v %s", plan.Conversations, plan.Conflict)
			}
			req.Token = plan.Token
			if _, err = r.Contact.MergeContactsForActor(ctx, a, req); err != nil {
				t.Fatal(err)
			}
			privatePeerCounts(t, p, account, 1, 2, 2)
			reviewCheck(t, p, `SELECT count(*)=$2 FROM chats WHERE account_id=$1 AND canonical_chat_id IS NULL`, account, expected)
			reviewCheck(t, p, `SELECT count(*)=395 FROM messages WHERE account_id=$1`, account)
			if scenario == "B01" {
				return
			}
			ids := map[uuid.UUID]bool{}
			for offset := 0; offset < 395; offset += 50 {
				batch, err := r.Message.GetByChatID(ctx, primary.ID, 50, offset)
				if err != nil {
					t.Fatal(err)
				}
				for _, m := range batch {
					if ids[m.ID] {
						t.Fatal("repeat during pagination")
					}
					ids[m.ID] = true
				}
			}
			if len(ids) != 395 {
				t.Fatalf("expected 395 visible got %d", len(ids))
			}
			for _, jid := range []string{lid, pn} {
				chat, err := r.Chat.GetOrCreate(ctx, account, device, jid, "")
				if err != nil || chat.ID != primary.ID {
					t.Fatalf("stale route %s %v", jid, err)
				}
			}
			privatePeerCounts(t, p, account, 1, 2, 2)
		})
	}
}

func TestReviewTenLinesOneVerifiedContact(t *testing.T) {
	p := programSurveyIntegrityPool(t)
	account, first := privatePeerFixture(t, p)
	ctx := WithCompanionSession(context.Background(), "synthetic-private-session")
	r := NewRepositories(p)
	const pn, lid = "51900000003@s.whatsapp.net", "7003@lid"
	var lines [10]uuid.UUID
	for i := range lines {
		line := first
		if i > 0 {
			line = uuid.New()
			integrityExec(t, p, `INSERT INTO devices(id,account_id,name,status) VALUES($1,$2,'QA line','connected')`, line, account)
		}
		lines[i] = line
		if _, err := r.Chat.BindWhatsAppOwner(ctx, account, line, fmt.Sprintf("519000001%02d@s.whatsapp.net", i), fmt.Sprintf("9041%d@lid", i), "synthetic-private-session"); err != nil {
			t.Fatal(err)
		}
		privatePeerProof(t, p, account, line, pn, lid)
	}
	start := make(chan struct{})
	type result struct {
		contact, chat, device uuid.UUID
		err                   error
	}
	out := make(chan result, 40)
	for i, device := range lines {
		for n := 0; n < 4; n++ {
			go func() {
				<-start
				address := pn
				if (i+n)%2 == 1 {
					address = lid
				}
				res := result{device: device}
				if n < 2 {
					c, err := r.Contact.GetOrCreate(ctx, account, &device, address, "", "QA", "", false)
					res.err = err
					if c != nil {
						res.contact = c.ID
					}
				} else {
					ch, err := r.Chat.GetOrCreateFromMessage(ctx, account, device, address, "QA")
					res.err = err
					if ch != nil && ch.ContactID != nil {
						res.chat = ch.ID
						res.contact = *ch.ContactID
					}
				}
				out <- res
			}()
		}
	}
	close(start)
	contacts := map[uuid.UUID]bool{}
	chats := map[uuid.UUID]uuid.UUID{}
	for range 40 {
		got := <-out
		if got.err != nil {
			t.Error(got.err)
			continue
		}
		if got.contact == uuid.Nil {
			t.Error("missing parent")
		}
		contacts[got.contact] = true
		if got.chat != uuid.Nil {
			if prior, ok := chats[got.device]; ok && prior != got.chat {
				t.Error("two chats on one line")
			}
			chats[got.device] = got.chat
		}
	}
	if len(contacts) != 1 || len(chats) != 10 {
		t.Fatalf("contacts=%d chats=%d", len(contacts), len(chats))
	}
	privatePeerCounts(t, p, account, 1, 10, 0)
	page, err := r.Contact.ContactReviews(ctx, ReviewAccess{Account: account, Chats: true}, "all", 0, 100)
	if err != nil || len(page.Groups) != 0 {
		t.Fatalf("false match on ten lines: %v %d", err, len(page.Groups))
	}
}

func TestReviewDismissalOnlyReopensWithNewSignals(t *testing.T) {
	old := (&reviewSignal{Keys: []string{"phone:p", "email:e", "wa:pair"}}).fingerprint()
	for _, keys := range [][]string{nil, {"name:n"}, {"email:e", "phone:p"}, {"history:pair", "name:n"}} {
		if (&reviewSignal{Keys: keys}).hasNewEvidence(old) {
			t.Error("removing a signal or reverting to historical evidence reopened a dismissal")
		}
	}
	if !(&reviewSignal{Keys: []string{"dni:new"}}).hasNewEvidence(old) {
		t.Error("new evidence lost")
	}
}

func TestReviewRequiresSameActorWithinDeadline(t *testing.T) {
	p := programSurveyIntegrityPool(t)
	account, _ := privatePeerFixture(t, p)
	ctx := context.Background()
	r := NewRepositories(p).Contact
	a := ReviewAccess{Account: account, Actor: uuid.New()}
	x := reviewSyntheticContact(t, p, account, "Ficha nueva", "")
	y := reviewSyntheticContact(t, p, account, "Sin referencia", "")
	q := ReviewRequest{Kind: "contacts", KeepID: x, MergeIDs: []uuid.UUID{y}}
	plan, err := r.PreviewMergeContactsForActor(ctx, a, q)
	if err != nil {
		t.Fatal(err)
	}
	q.Token = plan.Token
	other := a
	other.Actor = uuid.New()
	if _, err = r.MergeContactsForActor(ctx, other, q); !errors.Is(err, reviewStale) {
		t.Errorf("another actor: %v", err)
	}
	q.Edits = map[string]string{"phone": "51900000008"}
	if _, err = r.MergeContactsForActor(ctx, a, q); err == nil {
		t.Error("accepted a phone outside the preview")
	}
	q.Edits = nil
	integrityExec(t, p, "UPDATE contact_review_operations SET issued_at=now()-interval '16 minutes' WHERE account_id=$1 AND id=$2", account, q.Token)
	if _, err = r.MergeContactsForActor(ctx, a, q); !errors.Is(err, reviewStale) {
		t.Errorf("expired preview: %v", err)
	}
	reviewCheck(t, p, "SELECT count(*)=2 FROM contacts WHERE account_id=$1", account)
}
