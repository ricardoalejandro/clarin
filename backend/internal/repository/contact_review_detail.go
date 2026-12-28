package repository

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// This is a projection of one contact, never a merge plan. Explicit allow-lists
// exclude provider identifiers, message bodies, Google resources and audit data.
type ReviewDetail struct {
	Contact  json.RawMessage `json:"contact"`
	Phones   []string        `json:"phones"`
	Tags     json.RawMessage `json:"tags"`
	Fields   json.RawMessage `json:"fields"`
	Sections []ReviewSection `json:"sections"`
}
type ReviewSection struct {
	Key   string          `json:"key"`
	Title string          `json:"title"`
	Total int             `json:"total"`
	Items json.RawMessage `json:"items"`
}

const reviewFieldSQL = `
 SELECT d.id,d.name,d.sort_order,CASE
 WHEN d.field_type IN ('text','phone','email','url') THEN v.value_text
 WHEN d.field_type IN ('number','currency') THEN v.value_number::text
 WHEN d.field_type='checkbox' THEN CASE v.value_bool WHEN true THEN 'Sí' WHEN false THEN 'No' END
 WHEN d.field_type='date' THEN v.value_date::date::text
 WHEN d.field_type IN ('select','multi_select') THEN (
   SELECT string_agg(COALESCE(
     (SELECT opt->>'label' FROM jsonb_array_elements(
       CASE WHEN jsonb_typeof(d.config->'options')='array' THEN d.config->'options' ELSE '[]'::jsonb END
     ) opt WHERE opt->>'value'=s.val LIMIT 1), s.val), ', ' ORDER BY s.n)
   FROM jsonb_array_elements_text(CASE
     WHEN d.field_type='select' THEN jsonb_build_array(v.value_text)
     WHEN jsonb_typeof(v.value_json)='array' THEN jsonb_path_query_array(v.value_json,'$[*] ? (@.type() == "string")')
     ELSE '[]'::jsonb END) WITH ORDINALITY s(val,n))
 END value FROM custom_field_definitions d JOIN custom_field_values v ON v.field_id=d.id
 WHERE d.account_id=c.account_id AND v.contact_id=c.id`

func reviewDetailSQL(chats bool) string {
	observed := "NULL::text"
	if chats {
		observed = contactObservedUsernameSQL
	}
	return `SELECT jsonb_strip_nulls(jsonb_build_object(
 'id',c.id,'name',c.name,'short_name',c.short_name,'custom_name',c.custom_name,'push_name',c.push_name,'last_name',c.last_name,
 'phone',CASE WHEN ` + identifyOwnPhone + ` THEN c.phone END,'whatsapp_username',c.whatsapp_username,'observed_whatsapp_username',` + observed + `,
 'email',c.email,'dni',c.dni,'address',c.address,'distrito',c.distrito,'company',c.company,'ocupacion',c.ocupacion,
 'age',c.age,'birth_date',c.birth_date,'source',c.source,'created_at',c.created_at,'updated_at',c.updated_at,
 'do_not_contact',c.do_not_contact,'google_sync',c.google_sync,'notes',c.notes)),
 ARRAY(SELECT cp.phone FROM contact_phones cp WHERE cp.contact_id=c.id AND ` + validExtraPhoneSQL + ` ORDER BY cp.id),
 COALESCE((SELECT jsonb_agg(jsonb_build_object('name',t.name,'color',t.color) ORDER BY t.name,t.id) FROM tags t
 JOIN contact_tags ct ON ct.tag_id=t.id WHERE ct.contact_id=c.id AND t.account_id=c.account_id),'[]'),
 COALESCE((SELECT jsonb_agg(jsonb_build_object('name',f.name,'value',f.value) ORDER BY f.sort_order,f.id)
 FROM (` + reviewFieldSQL + `) f WHERE btrim(f.value)<>''),'[]')
 FROM contacts c WHERE c.account_id=$1 AND c.id=$2 AND NOT c.is_group
 AND c.jid NOT LIKE '%@g.us' AND c.jid NOT LIKE '%@broadcast' AND c.jid NOT LIKE '%@newsletter'`
}

// A section is chosen from fixed queries, never from an arbitrary client
// expression. Separate counts also handle a last page emptied by another user.
func (r *ContactRepository) ReviewDetail(ctx context.Context, a ReviewAccess, id uuid.UUID, section string, offset int) (*ReviewDetail, error) {
	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	d := &ReviewDetail{}
	if err = tx.QueryRow(ctx, reviewDetailSQL(a.Chats), a.Account, id).Scan(&d.Contact, &d.Phones, &d.Tags, &d.Fields); err != nil {
		return nil, err
	}
	if err = a.applyLeadPolicy(ctx, tx); err != nil {
		return nil, err
	}
	batch := &pgx.Batch{}
	add := func(allowed bool, key, title, sql string, params ...any) {
		if !allowed || section != "" && key != section {
			return
		}
		d.Sections = append(d.Sections, ReviewSection{Key: key, Title: title})
		args := append([]any{a.Account, id, offset}, params...)
		batch.Queue(`WITH records(id,label,hint,stamp) AS (`+sql+`),
    page AS (SELECT * FROM records ORDER BY stamp DESC NULLS LAST,id LIMIT 10 OFFSET $3)
    SELECT (SELECT count(*) FROM records),
     COALESCE(jsonb_agg(jsonb_strip_nulls(jsonb_build_object('id',id,'label',label,'hint',hint)) ORDER BY stamp DESC NULLS LAST,id),'[]')
    FROM page`, args...)
	}
	add(a.Chats, "chats", "Conversaciones", `SELECT ch.id,COALESCE(NULLIF(btrim(d.name),''),'Sin dispositivo') ||
   CASE WHEN EXISTS(SELECT FROM devices other WHERE other.account_id=d.account_id AND other.id<>d.id
      AND other.delete_operation_id IS NULL AND btrim(other.name)=btrim(d.name)) THEN ' · '||left(d.id::text,8) ELSE '' END,
   CASE WHEN ch.jid ~ '^[0-9]+@s[.]whatsapp[.]net$' THEN 'Número de WhatsApp · termina en '||right(split_part(ch.jid,'@',1),4)
   WHEN ch.jid LIKE '%@lid' THEN 'Perfil sin número' ELSE 'Conversación' END,ch.last_message_at FROM chats ch
   LEFT JOIN devices d ON d.id=ch.device_id AND d.account_id=ch.account_id AND d.delete_operation_id IS NULL
   WHERE ch.account_id=$1 AND ch.contact_id=$2 AND ch.canonical_chat_id IS NULL`)
	add(a.Leads, "leads", "Oportunidades", `SELECT l.id,COALESCE(NULLIF(l.title,''),'Oportunidad'),concat_ws(' · ',p.name,s.name),l.created_at
   FROM leads l LEFT JOIN pipelines p ON p.account_id=l.account_id AND p.id=l.pipeline_id
   LEFT JOIN pipeline_stages s ON s.id=l.stage_id AND s.pipeline_id=p.id
   WHERE l.account_id=$1 AND l.contact_id=$2 AND l.deleted_at IS NULL`)
	add(a.Events, "events", "Eventos", `SELECT ep.id,e.name,s.name,ep.created_at FROM event_participants ep
   JOIN events e ON e.id=ep.event_id LEFT JOIN pipeline_stages s ON s.id=ep.stage_id AND s.pipeline_id=e.pipeline_id
   WHERE e.account_id=$1 AND ep.contact_id=$2 AND ep.membership_state='active'`)
	add(a.Programs, "programs", "Programas", `SELECT pp.id,p.name,s.name,pp.enrolled_at FROM program_participants pp
   JOIN programs p ON p.id=pp.program_id LEFT JOIN pipeline_stages s ON s.id=pp.stage_id AND s.pipeline_id=p.pipeline_id
   WHERE p.account_id=$1 AND pp.contact_id=$2`)
	add(a.Tasks, "tasks", "Tareas", `SELECT task.id,task.title,CASE WHEN task.completed_at IS NOT NULL THEN 'Completada' END,task.created_at
   FROM tasks task JOIN task_lists task_list ON task_list.account_id=task.account_id AND task_list.id=task.list_id
   WHERE task.account_id=$1 AND task.contact_id=$2 AND task.deleted_at IS NULL AND `+taskActorCanViewSQL("task", "task_list", "$4"), a.Actor)
	add(true, "observations", "Observaciones", `SELECT i.id,i.notes,to_char(i.created_at AT TIME ZONE 'America/Lima','DD/MM/YYYY'),i.created_at
   FROM `+ContactObservationRowsSQL+` i WHERE i.account_id=$1 AND i.contact_id=$2 AND btrim(i.notes)<>''
   AND (i.type='note' OR (i.type='program_note' AND $4))`, a.Programs)
	if batch.Len() == 0 {
		return nil, pgx.ErrNoRows
	}
	results := tx.SendBatch(ctx, batch)
	defer results.Close()
	for i := range d.Sections {
		s := &d.Sections[i]
		if err = results.QueryRow().Scan(&s.Total, &s.Items); err != nil {
			return nil, err
		}
	}
	if err = results.Close(); err != nil {
		return nil, err
	}
	return d, nil
}
