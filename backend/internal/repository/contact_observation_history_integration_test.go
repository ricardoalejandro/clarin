package repository

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

func TestContactHistorySharedListsAndRemoval(t *testing.T) {
	db := programSurveyIntegrityPool(t)
	f, other := integrityProgram(t, db), integrityProgram(t, db)
	ctx := context.Background()
	repos := NewRepositories(db)
	profile, history := repos.ContactProfile, repos.Interaction
	l1, l2 := uuid.New(), uuid.New()
	event, participant, empty := uuid.New(), uuid.New(), uuid.New()
	pp := integrityParticipant(t, db, f)
	integrityExec(t, db, `INSERT INTO leads(id,account_id,contact_id,jid,title,status) VALUES
		($1,$3,$4,'one@test','Curso','open'),($2,$3,$4,'two@test','Plan','won')`, l1, l2, f.account, f.contact)
	integrityExec(t, db, `INSERT INTO events(id,account_id,name) VALUES($1,$2,'Taller')`, event, f.account)
	integrityExec(t, db, `INSERT INTO event_participants(id,event_id,contact_id,name) VALUES($1,$2,$3,'Persona'),($4,$2,NULL,'Sin ficha')`, participant, event, f.contact, empty)
	integrityExec(t, db, `UPDATE users SET display_name='Autor',account_id=$2 WHERE id=$1`, f.user, other.account)
	t.Cleanup(func() { integrityExec(t, db, `UPDATE users SET account_id=$2 WHERE id=$1`, f.user, f.account) })
	integrityExec(t, db, `INSERT INTO user_accounts(user_id,account_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, f.user, f.account)
	leadNote, err := profile.CreateObservation(ctx, f.account, f.user, f.contact, "lead", l1, "Nota compartida")
	if err != nil || leadNote.LeadID != nil || leadNote.SourceLabel != "Oportunidad · Curso" {
		t.Fatalf("lead note %+v: %v", leadNote, err)
	}
	if _, err := profile.PinObservation(ctx, f.account, f.contact, leadNote.ID, f.user, false, true); err != nil {
		t.Fatal(err)
	}
	eventNote, err := profile.CreateObservation(ctx, f.account, f.user, f.contact, "event_participant", participant, "Evento")
	if err != nil {
		t.Fatal(err)
	}
	academic := &domain.ProgramParticipantNote{AccountID: f.account, ProgramID: f.program, ParticipantID: pp, ContactID: f.contact, Note: "Seguimiento", CreatedBy: &f.user}
	if err := repos.Program.CreateParticipantNote(ctx, academic); err != nil {
		t.Fatal(err)
	}
	if _, err := profile.CreateObservation(ctx, f.account, f.user, f.contact, "program_participant", pp, "Programa"); err != nil {
		t.Fatal(err)
	}
	create := func(lead uuid.UUID, kind string) *domain.Interaction {
		t.Helper()
		body := "Nota histórica"
		item := &domain.Interaction{AccountID: f.account, LeadID: &lead, Type: kind, Notes: &body, CreatedBy: &f.user}
		if err := history.Create(ctx, item); err != nil {
			t.Fatal(err)
		}
		return item
	}
	legacy := create(l1, "note")
	call := create(l1, "call")
	unclaimed := &domain.Interaction{AccountID: f.account, ParticipantID: &empty, EventID: &event, Type: "note", CreatedBy: &f.user}
	if err := history.Create(ctx, unclaimed); err != nil {
		t.Fatal(err)
	}
	if legacy.LeadID != nil || legacy.ContactID == nil || *legacy.ContactID != f.contact || call.LeadID == nil || unclaimed.ContactID != nil || unclaimed.ParticipantID == nil {
		t.Fatal("legacy identity contract")
	}
	if err := history.Create(ctx, &domain.Interaction{AccountID: other.account, LeadID: &l1, Type: "note"}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("foreign lead accepted: %v", err)
	}
	if err := history.Delete(ctx, f.account, legacy.ID, other.user, false); !errors.Is(err, ErrContactProfileObservationForbidden) {
		t.Fatalf("non-author deleted: %v", err)
	}
	if err := history.Delete(ctx, other.account, legacy.ID, other.user, true); !errors.Is(err, ErrContactProfileObservationForbidden) {
		t.Fatalf("foreign admin deleted: %v", err)
	}
	if err := history.Delete(ctx, f.account, call.ID, f.user, true); !errors.Is(err, ErrContactProfileObservationForbidden) {
		t.Fatal("call deletion accepted")
	}
	assertHistory := func() {
		t.Helper()
		page, err := profile.ListObservationPage(ctx, f.account, f.contact, f.user, false, 50, 0, "", "contact")
		if err != nil || len(page.Observations) != 6 {
			t.Fatalf("unexpected history %+v: %v", page, err)
		}
		want := page.Observations
		if want[0].ID != leadNote.ID || !want[0].IsPinned {
			t.Fatal("pin order lost")
		}
		if total, err := profile.CountObservations(ctx, f.account, f.contact); err != nil || total != len(want) {
			t.Fatalf("count %d %v", total, err)
		}
		for _, item := range want {
			if item.CreatedByName == nil || *item.CreatedByName != "Autor" || item.SourceLabel == "" {
				t.Fatalf("lost author or source: %+v", item)
			}
			if item.ID == academic.ID && (item.CanEdit || item.CanPin || item.CanDelete || item.Type != "program_note" || item.ProgramParticipantID == nil || *item.ProgramParticipantID != pp) {
				t.Fatal("academic note unlocked or missing program link")
			}
		}
		assertRows := func(items []*domain.Interaction) {
			t.Helper()
			if len(items) != len(want) {
				t.Fatalf("got %d expected %d", len(items), len(want))
			}
			for k, item := range items {
				if item.ID != want[k].ID || item.CreatedByName == nil || *item.CreatedByName != "Autor" || item.SourceLabel != want[k].SourceLabel || item.ContactID == nil || *item.ContactID != f.contact {
					t.Errorf("row %d inconsistent %+v", k, item)
				}
			}
		}
		rows, err := history.GetByLeadID(ctx, f.account, l2, 30, 0)
		if err != nil {
			t.Fatal(err)
		}
		assertRows(rows)
		batch, err := history.BatchLeadObservations(ctx, f.account, []uuid.UUID{l1, l2}, 20)
		if err != nil {
			t.Fatal(err)
		}
		assertRows(batch[l2.String()])
		if first, ok := batch[l1.String()]; ok {
			assertRows(first)
		}
	}
	assertHistory()
	batch, err := history.BatchParticipantObservations(ctx, f.account, event, []uuid.UUID{participant, empty}, 20)
	if err != nil || len(batch) != 2 || len(batch[participant.String()]) != 6 || len(batch[empty.String()]) != 1 || batch[empty.String()][0].ID != unclaimed.ID || batch[participant.String()][0].ID != leadNote.ID {
		t.Fatalf("event list %+v %v", batch, err)
	}
	foreign, err := history.BatchLeadObservations(ctx, other.account, []uuid.UUID{l1}, 20)
	if err != nil || len(foreign) != 0 {
		t.Fatalf("foreign batch %+v %v", foreign, err)
	}
	if err := repos.Lead.Delete(ctx, f.account, l1); err != nil {
		t.Fatal(err)
	}
	if err := repos.Participant.Delete(ctx, f.account, participant); err != nil {
		t.Fatal(err)
	}
	linked := uuid.New()
	integrityExec(t, db, `INSERT INTO contacts(id,account_id,jid,name) VALUES($1,$2,'linked@test','Vinculado')`, linked, f.account)
	if err := repos.Participant.LinkContact(ctx, f.account, event, empty, linked); err != nil {
		t.Fatal(err)
	}
	if err := repos.Participant.LinkContact(ctx, f.account, event, empty, f.contact); err != nil {
		t.Fatal(err)
	}
	if err := repos.Event.Delete(ctx, f.account, event); err != nil {
		t.Fatal(err)
	}
	if item, err := profile.GetObservation(ctx, f.account, linked, unclaimed.ID, f.user, false); err != nil || item.SourceLabel != "Evento · Taller" {
		t.Fatalf("first owner lost orphan: %+v %v", item, err)
	}
	assertHistory()
	for id, label := range map[uuid.UUID]string{eventNote.ID: "Evento · Taller", call.ID: "Oportunidad · Curso"} {
		item, err := profile.GetObservation(ctx, f.account, f.contact, id, f.user, false)
		if err != nil || item.LeadID != nil || item.ParticipantID != nil || item.EventID != nil || item.SourceLabel != label {
			t.Fatalf("history after deletion %+v %v", item, err)
		}
	}
}
