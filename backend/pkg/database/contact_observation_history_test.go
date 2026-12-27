package database

// The isolated Goose fixture deliberately includes invalid legacy links.
const contactHistoryFixtureSQL = `
CREATE TABLE leads(id uuid PRIMARY KEY,account_id uuid,contact_id uuid,title text);
CREATE TABLE events(id uuid PRIMARY KEY,account_id uuid,name text);
CREATE TABLE event_participants(id uuid PRIMARY KEY,event_id uuid,contact_id uuid);
CREATE TABLE programs(id uuid PRIMARY KEY,account_id uuid,name text);
CREATE TABLE program_participants(id uuid PRIMARY KEY,program_id uuid,contact_id uuid);
CREATE TABLE program_participant_notes(id uuid PRIMARY KEY,account_id uuid,contact_id uuid,created_at timestamptz);
CREATE TABLE interactions(
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),account_id uuid,contact_id uuid,
    lead_id uuid REFERENCES leads ON DELETE SET NULL,event_id uuid,
    participant_id uuid REFERENCES event_participants ON DELETE SET NULL,
    program_id uuid,program_participant_id uuid,program_session_id uuid,
    source_label text DEFAULT '',type varchar(50),notes text,kommo_call_slot integer,
    created_at timestamptz DEFAULT '2023-04-02 10:15:00+00',created_by uuid DEFAULT gen_random_uuid(),
    is_pinned boolean DEFAULT false,pinned_at timestamptz
);
INSERT INTO contacts(account_id,name) VALUES
 ('00000000-0000-4000-8000-000000000068','A'),
 ('00000000-0000-4000-8000-000000000068','B'),
 ('00000000-0000-4000-8000-000000000069','Other');
INSERT INTO leads SELECT gen_random_uuid(),account_id,id,name FROM contacts;
INSERT INTO events SELECT gen_random_uuid(),account_id,'Taller' FROM contacts WHERE name='A';
INSERT INTO event_participants SELECT gen_random_uuid(),e.id,c.id FROM contacts c,events e WHERE c.name='A';
INSERT INTO programs SELECT gen_random_uuid(),account_id,'Curso' FROM contacts WHERE name='A';
INSERT INTO program_participants SELECT gen_random_uuid(),p.id,c.id FROM contacts c,programs p WHERE c.name='A';
INSERT INTO interactions(account_id,type,lead_id,notes,kommo_call_slot,source_label)
 SELECT account_id,t,id,body,slot,label FROM leads CROSS JOIN
    (VALUES ('note','lead',NULL,''), ('call','local',NULL,''), ('call','slot',2,'Kommo')) x(t,body,slot,label)
 WHERE title='A';
INSERT INTO interactions(account_id,type,participant_id,notes,is_pinned,pinned_at)
 SELECT e.account_id,'note',ep.id,'event',TRUE,now() FROM event_participants ep,events e;
INSERT INTO interactions(account_id,type,program_participant_id,program_id,program_session_id,notes)
 SELECT p.account_id,'attendance',pp.id,p.id,gen_random_uuid(),'class' FROM program_participants pp,programs p;
INSERT INTO interactions(account_id,type,participant_id,lead_id,notes)
 SELECT e.account_id,'note',ep.id,l.id,'ambiguous' FROM events e,event_participants ep,leads l WHERE l.title='B';
INSERT INTO interactions(account_id,type,lead_id,notes)
 SELECT e.account_id,'note',l.id,'foreign' FROM events e,leads l WHERE l.title='Other';
INSERT INTO interactions(account_id,type,notes) SELECT account_id,'note','orphan' FROM events;
INSERT INTO interactions(account_id,type,lead_id,contact_id,notes,source_label)
 SELECT c.account_id,'note',l.id,c.id,'original','Original' FROM contacts c,leads l WHERE c.name='B' AND l.title='A';
CREATE TABLE old_history AS SELECT * FROM interactions;
`

func checkContactHistoryUpgrade(check func(string), exec func(string, ...any)) {
	check(`SELECT count(*)=1 FROM schema_migrations WHERE id='202612280001_contact_observation_history'`)
	check(`SELECT count(*)=9 AND bool_and((i.notes,i.created_by,i.created_at,i.is_pinned,i.pinned_at,
            i.program_participant_id,i.program_id,i.program_session_id,i.participant_id,i.kommo_call_slot) IS NOT DISTINCT FROM
            (o.notes,o.created_by,o.created_at,o.is_pinned,o.pinned_at,
            o.program_participant_id,o.program_id,o.program_session_id,o.participant_id,o.kommo_call_slot))
            FROM interactions i JOIN old_history o USING(id)`)
	check(`SELECT count(*)=5 FROM interactions i JOIN contacts c ON c.id=i.contact_id WHERE c.name='A'`)
	check(`SELECT count(*)=3 FROM interactions WHERE notes IN ('ambiguous','foreign','orphan') AND contact_id IS NULL`)
	check(`SELECT source_label='' AND lead_id IS NOT NULL FROM interactions WHERE notes='foreign'`)
	check(`SELECT lead_id IS NULL AND source_label='Original' AND c.name='B' FROM interactions i JOIN contacts c ON c.id=i.contact_id WHERE notes='original'`)
	check(`SELECT lead_id IS NULL AND source_label='Oportunidad · A' FROM interactions WHERE notes='lead'`)
	check(`SELECT count(*)=2 FROM interactions WHERE type='call' AND lead_id IS NOT NULL`)
	exec(`DELETE FROM leads WHERE title='A'; DELETE FROM event_participants`)
	check(`SELECT count(*)=5 FROM interactions i JOIN contacts c ON c.id=i.contact_id WHERE c.name='A'
         AND i.lead_id IS NULL AND i.participant_id IS NULL AND i.source_label=CASE i.notes
           WHEN 'slot' THEN 'Kommo' WHEN 'class' THEN 'Programa · Curso' WHEN 'event' THEN 'Evento · Taller'
           ELSE 'Oportunidad · A' END`)
}
