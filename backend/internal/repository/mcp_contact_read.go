package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Only project CRM fields. In particular, never serialize the raw Contact
// (transport addresses, Google resource IDs, provider errors and lead data).
const mcpIdentitySummary = `jsonb_build_object('contact_id',c.id,'name',c.name,'custom_name',c.custom_name,
 'last_name',c.last_name,'phone',c.phone,'email',c.email,'whatsapp_username',c.whatsapp_username,
 'observed_whatsapp_username',NULLIF(` + contactObservedUsernameSQL + `,''),'updated_at',c.updated_at)`

func mcpContactPage(ctx context.Context, tx pgx.Tx, field, query string, args []any, in MCPContactInput) (contactResult, error) {
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	if err != nil {
		return nil, err
	}
	result := contactResult{}
	if len(items) > in.Limit {
		items = items[:in.Limit]
		result["next_offset"] = in.Offset + len(items)
	}
	if items == nil {
		items = []json.RawMessage{}
	}
	result[field] = items
	return result, nil
}

func (r *ContactProfileRepository) readMCPContacts(ctx context.Context, tx pgx.Tx, account uuid.UUID, tool string, in MCPContactInput) (contactResult, error) {
	switch tool {
	case "lookup_contacts":
		if len(in.Identities) == 0 || len(in.Identities) > 100 {
			return nil, invalidContactInput
		}
		for i := range in.Identities {
			v := &in.Identities[i]
			if err := v.normalize(); err != nil {
				return nil, err
			}
			if !v.hasKey() || v.Source != "" && v.ExternalID == "" {
				return nil, invalidContactInput
			}
		}
		matches, err := mcpMatchContacts(ctx, tx, account, in.Identities)
		if err != nil {
			return nil, err
		}
		items := make([]contactResult, len(matches))
		counts := map[string]int{"not_found": 0, "matched": 0, "needs_review": 0}
		for i, match := range matches {
			ids := match.ids
			status := "not_found"
			if len(ids) > 0 {
				status = "matched"
			}
			if match.privateConflict || len(ids) > 1 || len(ids) == 1 && !match.direct {
				status = "needs_review"
			}
			counts[status]++
			items[i] = contactResult{"index": i, "status": status, "contact_ids": ids}
			// A matching phone or mailbox alone is not a checkpoint. Only
			// report the version owned by this exact source and reference.
			if status == "matched" && match.version != nil {
				items[i]["source_version"] = *match.version
			}
		}
		return contactResult{"results": items, "summary": counts}, nil
	case "list_contact_tags":
		return mcpContactPage(ctx, tx, "tags", `SELECT jsonb_build_object('tag_id',id,'name',name,'color',color)
   FROM tags WHERE account_id=$1 AND strpos(lower(name),lower($2::text))>0 ORDER BY lower(name),id LIMIT $3 OFFSET $4`,
			[]any{account, strings.TrimSpace(in.Query), in.Limit + 1, in.Offset}, in)
	case "search_contacts":
		terms, err := identifyTerms(in.Query, "")
		if err != nil {
			return nil, invalidContactInput
		}
		for _, term := range terms {
			if term.mode == "linea" {
				return nil, invalidContactInput
			}
		}
		b := identifySQL{args: []any{account}}
		join, rank := "", ""
		if len(terms) > 0 {
			join = b.candidates(terms, true, nil)
			rank = "m.rank,"
		}
		where := " WHERE c.account_id=$1 AND NOT c.is_group"
		if in.Source != "" {
			where += " AND EXISTS(SELECT FROM contact_external_refs x WHERE x.account_id=c.account_id AND x.contact_id=c.id AND x.source=" + b.bind(in.Source) + " AND x.external_id=" + b.bind(in.ExternalID) + ")"
		}
		if in.UpdatedSince != nil {
			where += " AND c.updated_at>=" + b.bind(*in.UpdatedSince)
		}
		query := "SELECT " + mcpIdentitySummary + " FROM contacts c " + join + where + " ORDER BY " + rank + "c.updated_at DESC,c.id LIMIT " + b.bind(in.Limit+1) + " OFFSET " + b.bind(in.Offset)
		return mcpContactPage(ctx, tx, "contacts", query, b.args, in)
	}
	c, err := scanContactProfile(tx.QueryRow(ctx, contactProfileSelect+" AND NOT c.is_group", account, in.ContactID))
	if errors.Is(err, ErrContactProfileNotFound) {
		return nil, missingMCPContact
	}
	if err != nil {
		return nil, err
	}
	if tool == "list_contact_observations" {
		// Preserve the canonical history, including notes shared by other modules.
		return mcpContactPage(ctx, tx, "observations", `SELECT jsonb_build_object('observation_id',i.id,'notes',i.notes,'formatted',i.formatted,'type',i.type,
    'source_label',i.source_label,'author',coalesce(x.external_author,u.display_name,u.username,i.transfer_author_name),
    'source',x.external_source,'external_id',x.external_id,'occurred_at',x.external_timestamp,
    'created_at',i.created_at,'updated_at',i.updated_at,'pinned',i.is_pinned,'outcome',i.outcome,'next_action',i.next_action)
   FROM `+ContactObservationRowsSQL+` i LEFT JOIN users u ON u.id=i.created_by
   LEFT JOIN interactions x ON x.id=i.id AND x.contact_id=i.contact_id AND x.account_id=i.account_id AND i.type<>'program_note'
   WHERE `+observationMembershipSQL+` AND ($3::text='' OR x.external_source=$3) AND ($4::text='' OR x.external_id=$4)
    AND ($5::timestamptz IS NULL OR coalesce(i.updated_at,i.created_at)>=$5)
   ORDER BY i.created_at DESC,i.id DESC LIMIT $6 OFFSET $7`, []any{account, c.ID, in.Source, in.ExternalID, in.UpdatedSince, in.Limit + 1, in.Offset}, in)
	}
	if err = r.hydrate(ctx, tx, account, c); err != nil {
		return nil, err
	}
	tags := []contactResult{}
	for _, tag := range c.StructuredTags {
		tags = append(tags, contactResult{"tag_id": tag.ID, "name": tag.Name, "color": tag.Color})
	}
	var refs json.RawMessage
	if err = tx.QueryRow(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object('source',source,'external_id',external_id,
 'source_version',source_version,'updated_at',updated_at) ORDER BY source,external_id),'[]'::jsonb)
 FROM contact_external_refs WHERE account_id=$1 AND contact_id=$2`, account, c.ID).Scan(&refs); err != nil {
		return nil, err
	}
	return contactResult{"contact_id": c.ID, "name": c.Name, "custom_name": c.CustomName, "last_name": c.LastName, "short_name": c.ShortName,
		"push_name": c.PushName, "phone": c.Phone, "extra_phones": c.ExtraPhones, "email": c.Email, "company": c.Company, "dni": c.DNI,
		"address": c.Address, "distrito": c.Distrito, "ocupacion": c.Ocupacion, "age": c.Age, "birth_date": c.BirthDate,
		"whatsapp_username": c.WhatsAppUsername, "observed_whatsapp_username": c.ObservedUsername, "device_names": c.DeviceNames,
		"tags": tags, "custom_fields": c.CustomFieldValues, "external_references": refs, "created_at": c.CreatedAt, "updated_at": c.UpdatedAt,
		"source": c.Source, "do_not_contact": c.DoNotContact, "do_not_contact_reason": c.DoNotContactReason, "notes": c.Notes}, nil
}

type mcpIdentityMatch struct {
	ids             []uuid.UUID
	direct          bool
	privateConflict bool
	version         *string
}

// One set query per batch. Historical aliases, JIDs and usernames are
// review hints. A current provider link may precede the CRM phone/aliases.
// It can veto a duplicate, but never reveal the private contact or qualify
// it for an automatic update. Collapse evidence per contact before counting.
func mcpMatchContacts(ctx context.Context, tx pgx.Tx, account uuid.UUID, inputs []MCPContactIdentity) ([]mcpIdentityMatch, error) {
	rows, err := tx.Query(ctx, `WITH keys AS MATERIALIZED (
 SELECT ord,k->>'phone' phone,lower(k->>'email') email,lower(k->>'whatsapp_username') handle,
 k->>'source' src,k->>'external_id' ref FROM jsonb_array_elements($2::jsonb) WITH ORDINALITY q(k,ord)
 ), current_links AS MATERIALIZED (
 SELECT k.ord,a.lid_jid,a.device_id,e.owner_id
 FROM keys k JOIN whatsapp_peer_identity_aliases a ON a.account_id=$1 AND a.pn_jid=k.phone||'@s.whatsapp.net'
 JOIN whatsapp_identity_scopes s ON s.account_id=a.account_id AND s.device_id=a.device_id
   AND s.session_generation=a.session_generation AND s.session_generation>0 AND s.session_fingerprint<>''
 JOIN devices d ON d.id=s.device_id AND d.account_id=s.account_id AND d.delete_operation_id IS NULL
   AND coalesce(nullif(d.provider,''),'whatsapp_web')='whatsapp_web'
 JOIN whatsapp_device_owner_epochs e ON e.account_id=s.account_id AND e.device_id=s.device_id
   AND e.session_fingerprint=s.session_fingerprint AND e.ended_at IS NULL
 WHERE a.source_priority>=80 AND a.observed_at IS NOT NULL
 ), private_hints AS (
 SELECT l.ord,c.id FROM current_links l JOIN contacts c ON c.account_id=$1 AND c.jid=l.lid_jid
 UNION ALL SELECT l.ord,ch.contact_id FROM current_links l JOIN chats ch ON ch.account_id=$1 AND ch.device_id=l.device_id
   AND ch.channel_key='whatsapp_web_owner:'||l.owner_id::text AND ch.jid=l.lid_jid AND ch.canonical_chat_id IS NULL
 UNION ALL SELECT l.ord,a.contact_id FROM current_links l JOIN contact_aliases a
   ON a.account_id=$1 AND a.alias_type='jid' AND a.normalized_value=l.lid_jid
 ), crm_hits AS (
 SELECT k.ord,x.contact_id id,true AS direct FROM keys k JOIN contact_external_refs x ON x.account_id=$1 AND x.source=k.src AND x.external_id=k.ref
 UNION ALL SELECT k.ord,c.id,true FROM keys k JOIN contacts c ON c.account_id=$1 AND clarin_peer_lookup_phone(c.phone)=k.phone AND c.phone ~ '^[+]?[0-9 ()-]+$'
 UNION ALL SELECT k.ord,cp.contact_id,true FROM keys k JOIN contact_phones cp ON clarin_peer_lookup_phone(cp.phone)=k.phone AND cp.phone ~ '^[+]?[0-9 ()-]+$'
 JOIN contacts c ON c.account_id=$1 AND c.id=cp.contact_id
 UNION ALL SELECT k.ord,c.id,true FROM keys k JOIN contacts c ON c.account_id=$1 AND lower(trim(c.email))=k.email
 UNION ALL SELECT k.ord,c.id,false FROM keys k JOIN contacts c ON c.account_id=$1 AND c.jid=k.phone||'@s.whatsapp.net'
 UNION ALL SELECT k.ord,a.contact_id,false FROM keys k JOIN contact_aliases a ON a.account_id=$1 AND
 ((a.alias_type='phone' AND a.normalized_value=k.phone) OR (a.alias_type='jid' AND a.normalized_value=k.phone||'@s.whatsapp.net'))
 UNION ALL SELECT k.ord,c.id,false FROM keys k JOIN contacts c ON c.account_id=$1 AND lower(c.whatsapp_username)=k.handle
 UNION ALL SELECT k.ord,c.id,false FROM keys k JOIN whatsapp_peer_identity_fields f ON f.account_id=$1 AND f.field='username' AND lower(ltrim(f.value,'@'))=k.handle
 JOIN chats ch ON ch.account_id=f.account_id AND ch.device_id=f.device_id
 JOIN contacts c ON c.id=ch.contact_id AND c.account_id=$1
 WHERE (ch.jid=f.jid OR EXISTS(SELECT FROM whatsapp_peer_identity_aliases w WHERE w.account_id=$1 AND w.device_id=f.device_id AND w.session_generation=f.session_generation AND w.pn_jid=ch.jid AND w.lid_jid=f.jid))
 AND lower(`+contactObservedUsernameSQL+`)=k.handle
 ), hits AS (
 SELECT ord,id,bool_or(direct) AS direct,bool_or(visible) AS visible FROM (
   SELECT ord,id,direct,true AS visible FROM crm_hits
   UNION ALL SELECT ord,id,false,false FROM private_hints
 ) evidence GROUP BY ord,id
 )
 SELECT k.ord,coalesce((array_agg(c.id ORDER BY c.id) FILTER (WHERE c.id IS NOT NULL AND h.visible))[1:10],ARRAY[]::uuid[]),
   coalesce(bool_or(h.direct) FILTER (WHERE c.id IS NOT NULL),false),
   coalesce(bool_or(NOT h.visible) FILTER (WHERE c.id IS NOT NULL),false),max(ref.source_version)
 FROM keys k LEFT JOIN hits h ON h.ord=k.ord LEFT JOIN contacts c ON c.account_id=$1 AND c.id=h.id AND NOT c.is_group
 LEFT JOIN contact_external_refs ref ON ref.account_id=$1 AND ref.source=k.src AND ref.external_id=k.ref AND ref.contact_id=c.id
 GROUP BY k.ord ORDER BY k.ord`, account, inputs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]mcpIdentityMatch, len(inputs))
	for rows.Next() {
		var ord int
		var match mcpIdentityMatch
		if err = rows.Scan(&ord, &match.ids, &match.direct, &match.privateConflict, &match.version); err != nil {
			return nil, err
		}
		out[ord-1] = match
	}
	return out, rows.Err()
}
