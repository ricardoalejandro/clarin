package repository

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestContactMergeEventStagesAndHistoricalEntries(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	f := integrityProgram(t, pool)
	ctx := context.Background()
	r := NewRepositories(pool).Contact
	a := ReviewAccess{Account: f.account, Events: true, Programs: true, Leads: true, Chats: true}
	x := reviewSyntheticContact(t, pool, f.account, "QA A", "")
	y := reviewSyntheticContact(t, pool, f.account, "QA B", "")
	event, pipeline, stage, first, second, logbook, entry := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	integrityExec(t, pool, `INSERT INTO event_pipelines(id,account_id,name) VALUES($1,$2,'QA')`, pipeline, f.account)
	integrityExec(t, pool, `INSERT INTO event_pipeline_stages(id,pipeline_id,name) VALUES($1,$2,'Segunda')`, stage, pipeline)
	integrityExec(t, pool, `INSERT INTO events(id,account_id,pipeline_id,name) VALUES($1,$2,$3,'QA')`, event, f.account, pipeline)
	integrityExec(t, pool, `INSERT INTO event_participants(id,event_id,contact_id,name,notes,stage_id) VALUES($1,$2,$3,'A','Nota A',NULL),($4,$2,$5,'B','Nota B',$6)`, first, event, x, second, y, stage)
	integrityExec(t, pool, `INSERT INTO event_logbooks(id,account_id,event_id,date) VALUES($1,$2,$3,'2026-10-01')`, logbook, f.account, event)
	integrityExec(t, pool, `INSERT INTO event_logbook_entries(id,logbook_id,participant_id,notes,stage_name) VALUES($1,$2,$3,'Nota histórica','Original')`, entry, logbook, first)
	integrityExec(t, pool, `INSERT INTO crm_audit_events(account_id,category,action,contact_id,event_id,participant_id) VALUES($1,'event','joined',$2,$3,$4)`, f.account, x, event, first)
	q := ReviewRequest{Kind: "contacts", KeepID: f.contact, MergeIDs: []uuid.UUID{x, y}}
	plan, err := r.PreviewMergeContactsForActor(ctx, a, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Events) != 1 || plan.Events[0].EventID != event || len(plan.Events[0].Stages) != 2 {
		t.Fatal("missing stage conflict without primary membership")
	}
	q.Token = plan.Token
	for _, invalid := range []map[string]string{nil, {event.String(): uuid.NewString()}, {uuid.NewString(): stage.String()}} {
		q.EventStages = invalid
		if _, err = r.MergeContactsForActor(ctx, a, q); err == nil {
			t.Fatal("accepted missing or foreign stage")
		}
	}
	reviewCheck(t, pool, `SELECT count(*)=2 FROM event_participants WHERE event_id=$1`, event)
	q.EventStages = map[string]string{event.String(): stage.String()}
	if _, err = r.MergeContactsForActor(ctx, a, q); err != nil {
		t.Fatal(err)
	}
	reviewCheck(t, pool, `SELECT count(*)=1 AND bool_and(id=$2 AND contact_id=$3 AND stage_id=$4 AND notes=E'Nota A\nNota B') FROM event_participants WHERE event_id=$1`, event, second, f.contact, stage)
	reviewCheck(t, pool, `SELECT participant_id=$2 AND notes='Nota histórica' AND stage_name='Original' FROM event_logbook_entries WHERE id=$1`, entry, second)
	reviewCheck(t, pool, `SELECT participant_id=$2 AND contact_id=$3 FROM crm_audit_events WHERE event_id=$1`, event, second, f.contact)
}

func TestContactMergeProgramsAndAttendance(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	f := integrityProgram(t, pool)
	r := NewRepositories(pool).Contact
	x := reviewSyntheticContact(t, pool, f.account, "QA A", "")
	y := reviewSyntheticContact(t, pool, f.account, "QA B", "")
	p1, p2, session := uuid.New(), uuid.New(), uuid.New()
	integrityExec(t, pool, `INSERT INTO program_participants(id,program_id,contact_id,status,enrolled_at) VALUES($1,$2,$3,'active','2026-10-01'),($4,$2,$5,'active','2026-10-02')`, p1, f.program, x, p2, y)
	integrityExec(t, pool, `INSERT INTO program_sessions(id,account_id,program_id,date,title) VALUES($1,$2,$3,'2026-10-03','QA')`, session, f.account, f.program)
	integrityExec(t, pool, `INSERT INTO program_attendance(session_id,participant_id,status,notes,instructor_notes) VALUES($1,$2,'present','Nota A','Docente A'),($1,$3,'absent','Nota B','Docente B')`, session, p1, p2)
	integrityExec(t, pool, `INSERT INTO program_instructors(account_id,program_id,contact_id,position) VALUES($1,$2,$3,2),($1,$2,$4,1)`, f.account, f.program, x, y)
	integrityExec(t, pool, `INSERT INTO program_participant_notes(account_id,program_id,participant_id,contact_id,note) VALUES($1,$2,$3,$4,'Primera'),($1,$2,$5,$6,'Segunda')`, f.account, f.program, p1, x, p2, y)
	integrityExec(t, pool, `INSERT INTO interactions(account_id,contact_id,type,notes,program_id,program_session_id,program_participant_id) VALUES($1,$2,'attendance','A',$3,$4,$5),($1,$6,'attendance','B',$3,$4,$7)`, f.account, x, f.program, session, p1, y, p2)
	survey := integritySurvey(t, pool, f)
	// Only the enrollment that ranks second has a recipient, so both
	// the participant and contact FK must move during this operation.
	integrityExec(t, pool, `INSERT INTO survey_instance_recipients(account_id,survey_id,program_id,program_participant_id,contact_id,status)
		SELECT $1,$2,program_id,id,contact_id,'opened' FROM program_participants WHERE program_id=$3 ORDER BY id DESC LIMIT 1`, f.account, survey, f.program)
	merge := func() error {
		_, err := r.MergeContacts(context.Background(), f.account, f.contact, []uuid.UUID{x, y}, nil)
		return err
	}
	reject := func() {
		t.Helper()
		var denied reviewError
		if err := merge(); !errors.As(err, &denied) {
			t.Fatalf("expected review error, got %v", err)
		}
		reviewCheck(t, pool, `SELECT count(*)=2 FROM program_participants WHERE program_id=$1`, f.program)
		reviewCheck(t, pool, `SELECT count(*)=2 FROM program_attendance WHERE session_id=$1`, session)
		reviewCheck(t, pool, `SELECT count(*)=0 FROM contact_review_operations WHERE account_id=$1 AND applied_at IS NOT NULL`, f.account)
	}
	reject()
	integrityExec(t, pool, `UPDATE program_participants SET enrolled_at='2026-10-01' WHERE id=$1`, p2)
	reject()
	integrityExec(t, pool, `UPDATE program_attendance SET status='present' WHERE participant_id=$1`, p2)
	if err := merge(); err != nil {
		t.Fatal(err)
	}
	reviewCheck(t, pool, `SELECT count(*)=1 AND bool_and(contact_id=$2 AND enrolled_at='2026-10-01') FROM program_participants WHERE program_id=$1`, f.program, f.contact)
	reviewCheck(t, pool, `SELECT count(*)=1 AND bool_and(status='present' AND notes=E'Nota A\nNota B' AND instructor_notes=E'Docente A\nDocente B') FROM program_attendance WHERE session_id=$1`, session)
	reviewCheck(t, pool, `SELECT count(*)=1 AND bool_and(contact_id=$2 AND position=1) FROM program_instructors WHERE program_id=$1`, f.program, f.contact)
	reviewCheck(t, pool, `SELECT count(*)=2 AND count(DISTINCT participant_id)=1 AND bool_and(contact_id=$2) FROM program_participant_notes WHERE program_id=$1`, f.program, f.contact)
	reviewCheck(t, pool, `SELECT count(*)=2 AND count(DISTINCT program_participant_id)=1 AND bool_and(contact_id=$2) FROM interactions WHERE program_id=$1`, f.program, f.contact)
	reviewCheck(t, pool, `SELECT count(*)=1 AND bool_and(r.contact_id=$2 AND pp.contact_id=$2 AND r.status='opened') FROM survey_instance_recipients r JOIN program_participants pp ON pp.id=r.program_participant_id WHERE r.survey_id=$1`, survey, f.contact)
	reviewCheck(t, pool, `SELECT jsonb_array_length(recovery->'crm'->'attendance')=2 AND jsonb_array_length(recovery->'crm'->'instructors')=2 FROM contact_review_operations WHERE account_id=$1 AND applied_at IS NOT NULL`, f.account)
}

func TestContactMergePreservesOriginalIdentitiesAndSuppression(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	f := integrityProgram(t, pool)
	o := integrityProgram(t, pool)
	r := NewRepositories(pool).Contact
	x := reviewSyntheticContact(t, pool, f.account, "QA A", "987654321")
	y := reviewSyntheticContact(t, pool, f.account, "QA B", "")
	foreign := reviewSyntheticContact(t, pool, f.account, "QA C", "")
	integrityExec(t, pool, `INSERT INTO contact_external_refs(account_id,contact_id,source,external_id,source_version)
        VALUES ($1,$2,'origin','contact-1','v1'),($1,$3,'origin','contact-2','v2'),($4,$5,'origin','contact-1','other')`, f.account, x, y, o.account, o.contact)
	integrityExec(t, pool, `INSERT INTO interactions(account_id,contact_id,type,notes,external_source,external_id) VALUES($1,$2,'note','QA','origin','message-1')`, f.account, x)
	ancestor, field, dev := uuid.New(), uuid.New(), uuid.New()
	integrityExec(t, pool, `UPDATE contacts SET whatsapp_username='prueba_uno' WHERE id=$1`, x)
	integrityExec(t, pool, `UPDATE contacts SET whatsapp_username='prueba_dos' WHERE id=$1`, y)
	integrityExec(t, pool, `INSERT INTO devices(id,account_id,name,status) VALUES($1,$2,'QA','connected')`, dev, f.account)
	integrityExec(t, pool, `INSERT INTO contact_device_names(contact_id,device_id,name,push_name) VALUES($1,$2,'QA perfil',NULL),($3,$2,NULL,'QA push')`, x, dev, y)
	integrityExec(t, pool, `INSERT INTO contact_phones(contact_id,phone) VALUES ($1,'976-543-210'),($2,'+51 976543210')`, x, y)
	integrityExec(t, pool, `INSERT INTO contact_aliases(account_id,contact_id,alias_type,alias_value,normalized_value,source_contact_id)
		VALUES($1,$2,'jid','1743686933@lid','1743686933@lid',$3),
		      ($1,$4,'phone','987654321','51987654321',$4),
		      ($5,$6,'phone','987654321','51987654321',$6)`, f.account, x, ancestor, foreign, o.account, o.contact)
	integrityExec(t, pool, `INSERT INTO custom_field_definitions(id,account_id,name,slug,field_type) VALUES($1,$2,'QA','valor','number')`, field, f.account)
	integrityExec(t, pool, `INSERT INTO custom_field_values(field_id,contact_id,value_number,updated_at) VALUES($1,$2,1,'2026-10-01'),($1,$3,2,'2026-10-02')`, field, x, y)
	integrityExec(t, pool, `INSERT INTO contact_suppressions(account_id,contact_id,identity_type,normalized_value,reason) VALUES ($1,$2,'jid','1743686933@lid','Control')`, f.account, x)
	integrityExec(t, pool, `INSERT INTO whatsapp_opt_ins(account_id,contact_id,phone,source,consented_at,revoked_at) VALUES($1,$2,'51987654321','manual',NOW(),NOW())`, f.account, x)
	merge := func() error {
		_, err := r.MergeContacts(context.Background(), f.account, f.contact, []uuid.UUID{x, y}, nil)
		return err
	}
	var denied reviewError
	if err := merge(); !errors.As(err, &denied) {
		t.Fatalf("outside alias owner was not protected: %v", err)
	}
	reviewCheck(t, pool, `SELECT count(*)=1 FROM contact_aliases WHERE account_id=$1 AND contact_id=$2 AND normalized_value='51987654321'`, f.account, foreign)
	integrityExec(t, pool, `DELETE FROM contact_aliases WHERE account_id=$1 AND contact_id=$2`, f.account, foreign)
	if err := merge(); err != nil {
		t.Fatal(err)
	}
	reviewCheck(t, pool, `SELECT count(*)=1 FROM contact_aliases WHERE account_id=$1 AND contact_id=$2 AND normalized_value='51987654321'`, o.account, o.contact)
	reviewCheck(t, pool, `SELECT count(*)=2 AND bool_and(contact_id=$2) FROM contact_external_refs WHERE account_id=$1 AND source='origin'`, f.account, f.contact)
	reviewCheck(t, pool, `SELECT count(*)=1 FROM contact_external_refs WHERE account_id=$1 AND contact_id=$2 AND source_version='other'`, o.account, o.contact)
	reviewCheck(t, pool, `SELECT count(*)=1 FROM interactions WHERE account_id=$1 AND contact_id=$2 AND external_source='origin' AND external_id='message-1'`, f.account, f.contact)
	reviewCheck(t, pool, `SELECT do_not_contact AND do_not_contact_reason='Control' AND whatsapp_username IS NULL FROM contacts WHERE id=$1`, f.contact)
	reviewCheck(t, pool, `SELECT count(*)=1 FROM contact_device_names WHERE contact_id=$1 AND name='QA perfil' AND push_name='QA push'`, f.contact)
	reviewCheck(t, pool, `SELECT count(*)=1 FROM contact_phones WHERE contact_id=$1 AND clarin_peer_lookup_phone(phone)='51976543210'`, f.contact)
	reviewCheck(t, pool, `SELECT count(*)=1 FROM contact_aliases WHERE contact_id=$1 AND source_contact_id=$2 AND normalized_value='1743686933@lid'`, f.contact, ancestor)
	reviewCheck(t, pool, `SELECT count(*)=0 FROM contact_aliases WHERE contact_id=$1 AND alias_type='phone' AND normalized_value='1743686933'`, f.contact)
	reviewCheck(t, pool, `SELECT count(*)=1 FROM custom_field_values WHERE contact_id=$1 AND field_id=$2 AND value_number=2`, f.contact, field)
	reviewCheck(t, pool, `SELECT jsonb_array_length(recovery->'crm'->'custom_fields')=2 FROM contact_review_operations WHERE account_id=$1 AND applied_at IS NOT NULL`, f.account)
	reviewCheck(t, pool, `SELECT count(*)=3 FROM contact_suppressions WHERE contact_id=$1 AND active AND normalized_value IN ('51987654321','51976543210','1743686933@lid')`, f.contact)
	reviewCheck(t, pool, `SELECT count(*)=1 AND bool_and(phone='51987654321' AND revoked_at IS NOT NULL) FROM whatsapp_opt_ins WHERE contact_id=$1`, f.contact)
}

func TestContactMergeProtectsClosedEventsAndLogbookConflicts(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	f := integrityProgram(t, pool)
	ctx := context.Background()
	r := NewRepositories(pool).Contact
	x := reviewSyntheticContact(t, pool, f.account, "QA A", "")
	event, first, second, logbook := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	integrityExec(t, pool, `UPDATE contacts SET whatsapp_username='dato_local' WHERE id=$1`, x)
	integrityExec(t, pool, `INSERT INTO events(id,account_id,name,status) VALUES($1,$2,'QA','completed')`, event, f.account)
	integrityExec(t, pool, `INSERT INTO event_participants(id,event_id,contact_id,name) VALUES($1,$2,$3,'Original A'),($4,$2,$5,'Original B')`, first, event, x, second, f.contact)
	deny := func() {
		t.Helper()
		var blocked reviewError
		if _, err := r.MergeContacts(ctx, f.account, f.contact, []uuid.UUID{x}, nil); !errors.As(err, &blocked) {
			t.Fatalf("expected a blocked merge: %v", err)
		}
		reviewCheck(t, pool, `SELECT count(*)=2 AND count(DISTINCT contact_id)=2 FROM event_participants WHERE event_id=$1`, event)
	}
	deny()
	integrityExec(t, pool, `UPDATE events SET status='active' WHERE id=$1`, event)
	integrityExec(t, pool, `INSERT INTO event_logbooks(id,account_id,event_id,date) VALUES($1,$2,$3,'2026-10-01')`, logbook, f.account, event)
	integrityExec(t, pool, `INSERT INTO event_logbook_entries(logbook_id,participant_id,notes) VALUES($1,$2,'Nota histórica A'),($1,$3,'Nota histórica B')`, logbook, first, second)
	deny()
	reviewCheck(t, pool, `SELECT count(*)=2 AND count(DISTINCT notes)=2 FROM event_logbook_entries WHERE logbook_id=$1`, logbook)
	// With a single membership only the contact pointer moves. The closed
	// event retains the historical name and its logbook, with no reopening.
	integrityExec(t, pool, `DELETE FROM event_participants WHERE id=$1`, second)
	integrityExec(t, pool, `UPDATE events SET status='archived' WHERE id=$1`, event)
	device, campaign, otherCampaign := uuid.New(), uuid.New(), uuid.New()
	integrityExec(t, pool, `INSERT INTO devices(id,account_id,name,status) VALUES($1,$2,'QA','disconnected')`, device, f.account)
	integrityExec(t, pool, `INSERT INTO campaigns(id,account_id,device_id,name) VALUES($1,$2,$3,'QA')`, campaign, f.account, device)
	integrityExec(t, pool, `INSERT INTO campaign_recipients(campaign_id,contact_id,jid,name,phone,status)
	    VALUES($1,$2,'51933333333@s.whatsapp.net','Destinatario A','51933333333','pending'),
	          ($1,$3,'51922222222@s.whatsapp.net','Destinatario B','51922222222','sent')`, campaign, x, f.contact)
	var collision reviewError
	if _, err := r.MergeContacts(ctx, f.account, f.contact, []uuid.UUID{x}, nil); !errors.As(err, &collision) {
		t.Fatalf("unsafe campaign recipient collision %v", err)
	}
	reviewCheck(t, pool, `SELECT count(DISTINCT contact_id)=2 FROM campaign_recipients WHERE campaign_id=$1`, campaign)
	integrityExec(t, pool, `INSERT INTO campaigns(id,account_id,device_id,name) VALUES($1,$2,$3,'QA 2')`, otherCampaign, f.account, device)
	integrityExec(t, pool, `UPDATE campaign_recipients SET campaign_id=$2 WHERE campaign_id=$1 AND status='sent'`, campaign, otherCampaign)
	a := ReviewAccess{Account: f.account, Events: true, Programs: true, Leads: true, Chats: true}
	q := ReviewRequest{Kind: "contacts", KeepID: f.contact, MergeIDs: []uuid.UUID{x}}
	plan, err := r.PreviewMergeContactsForActor(ctx, a, q)
	if err != nil {
		t.Fatal(err)
	}
	q.Token = plan.Token
	q.Edits = map[string]string{"custom_name": "Nuevo perfil"}
	res, err := r.MergeContactsForActor(ctx, a, q)
	if err != nil {
		t.Fatal(err)
	}
	if res.Contact.WhatsAppUsername != "dato_local" {
		t.Fatal("username missing from merge response")
	}
	reviewCheck(t, pool, `SELECT count(*)=2 AND bool_and(contact_id=$2 AND (
	    (status='pending' AND jid='51933333333@s.whatsapp.net' AND name='Destinatario A' AND phone='51933333333') OR
	    (status='sent' AND jid='51922222222@s.whatsapp.net' AND name='Destinatario B' AND phone='51922222222')
	)) FROM campaign_recipients WHERE campaign_id IN ($1,$3)`, campaign, f.contact, otherCampaign)
	contact, err := r.GetByID(ctx, f.contact)
	if err != nil || contact == nil || contact.WhatsAppUsername != "dato_local" {
		t.Fatal("missing declared username")
	}
	reviewCheck(t, pool, `SELECT e.status='archived' AND ep.name='Original A' AND ep.contact_id=$2 AND le.notes='Nota histórica A' FROM events e JOIN event_participants ep ON ep.event_id=e.id JOIN event_logbook_entries le ON le.participant_id=ep.id WHERE e.id=$1`, event, f.contact)
}
