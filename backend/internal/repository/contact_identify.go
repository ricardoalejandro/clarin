package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

type IdentifyOptions struct {
	Origin                                                   string
	ChatLineID                                               *uuid.UUID
	MissingPhone, MissingName, IncludeFields, IncludeRelated bool
	RelatedLimit, RelatedOffset                              int
	TagFormula                                               string
	Fields                                                   []CustomFieldFilterParam
}

type IdentifyReason struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
}
type IdentifiedContact struct {
	*domain.Contact
	// Shadow non-optional technical and permission-sensitive fields from
	// the general-purpose contact response.
	JID          string           `json:"jid,omitempty"`
	LeadCount    *int             `json:"lead_count,omitempty"`
	MatchReasons []IdentifyReason `json:"match_reasons"`
}
type IdentifyPage struct {
	Success        bool                 `json:"success"`
	Contacts       []*IdentifiedContact `json:"contacts"`
	Total          int                  `json:"total"`
	Limit          int                  `json:"limit"`
	Offset         int                  `json:"offset"`
	Snapshot       string               `json:"snapshot"`
	CanSearchChats bool                 `json:"can_search_chats"`
	Related        []*IdentifiedContact `json:"related,omitempty"`
	RelatedTotal   int                  `json:"related_total,omitempty"`
	RelatedHasMore bool                 `json:"related_has_more,omitempty"`
}
type identifyHit struct {
	ID      uuid.UUID `json:"id"`
	Reasons []int     `json:"reasons"`
}

// Merge branch results before applying pagination. One reason per term
// prevents joins against repeated phones, tags or chats inflating totals.
func (b *identifySQL) candidates(terms []identifyTerm, chats bool, related []uuid.UUID) string {
	var branches []string
	for i, t := range terms {
		q := b.termSQL(t, chats)
		if i == 0 && len(related) > 0 {
			q += " UNION ALL SELECT unnest(" + b.bind(related) + "::uuid[]),100"
		}
		if len(terms) == 1 {
			return ` JOIN (SELECT id,min(code) AS rank,ARRAY[min(code)] AS reasons,min(code)=100 AS related FROM (` + q + `) hits(id,code) GROUP BY id) m ON m.id=c.id `
		}
		branches = append(branches, fmt.Sprintf("SELECT id,%d AS term,min(code) AS reason FROM (%s) hits(id,code) GROUP BY id", i, q))
	}
	return ` JOIN (SELECT id, sum(reason) AS rank, array_agg(reason ORDER BY reason) AS reasons, min(reason)=100 AS related
 FROM (` + strings.Join(branches, " UNION ALL ") + `) per_term GROUP BY id HAVING count(*)=` + strconv.Itoa(len(terms)) + `) m ON m.id=c.id `
}

func (b *identifySQL) indexSQL(a ReviewAccess, f domain.ContactFilter, o IdentifyOptions, where string, terms []identifyTerm, related []uuid.UUID) string {
	joins := ""
	projection := "NULL::integer[] reasons,0 AS rank,false AS related"
	if len(terms) > 0 {
		joins = b.candidates(terms, a.Chats, related)
		projection = "m.reasons,m.rank,m.related"
	}
	desc := " DESC"
	if f.SortOrder == "asc" || f.SortBy == "name" && f.SortOrder == "" {
		desc = " ASC"
	}
	order := "rank ASC,updated_at DESC"
	switch f.SortBy {
	case "created_at":
		projection += ",c.created_at"
		order = "created_at" + desc + ",updated_at DESC"
	case "name":
		projection += `,lower(coalesce(nullif(trim(c.custom_name),''),nullif(trim(c.name),''),nullif(trim(c.push_name),''),nullif(trim(c.phone),''),c.whatsapp_username,'')) AS label`
		order = "label" + desc
	case "lead_count":
		joins += " LEFT JOIN (SELECT contact_id,count(*) cnt" + identifyActiveLeadSQL + " GROUP BY contact_id) l ON l.contact_id=c.id"
		projection += ",coalesce(l.cnt,0) AS n"
		order = "n" + desc + ",updated_at DESC"
	default:
		if a.Chats {
			joins += ` LEFT JOIN (SELECT contact_id,max(last_message_at) last_activity FROM chats
 WHERE account_id=$1 AND canonical_chat_id IS NULL GROUP BY contact_id) ch ON ch.contact_id=c.id`
			projection += ",ch.last_activity"
			order = "rank ASC,last_activity DESC NULLS LAST,updated_at DESC"
		}
	}
	page := func(condition string, limit, offset int) string {
		return `coalesce((SELECT jsonb_agg(p) FROM (SELECT id,reasons FROM matches WHERE ` + condition + ` ORDER BY ` + order + `,id ASC LIMIT ` + b.bind(limit) + ` OFFSET ` + b.bind(offset) + `) p),'[]'::jsonb)`
	}
	direct := page("NOT related", f.Limit, f.Offset)
	possible := "'[]'::jsonb"
	if len(related) > 0 {
		possible = page("related", o.RelatedLimit, o.RelatedOffset)
	}
	// A commutative fingerprint catches replacements with unchanged totals.
	// Only directly visible UUIDs contribute. It is not an authorization token.
	return `WITH matches AS MATERIALIZED (SELECT c.id,c.updated_at,` + projection + ` FROM contacts c ` + joins + ` WHERE ` + where + `)
 SELECT count(*) FILTER(WHERE NOT related),count(*) FILTER(WHERE related),
 coalesce(bit_xor(uuid_hash_extended(id,0)) FILTER(WHERE NOT related),0)::text,
 ` + direct + ", " + possible + " FROM matches"
}

// IdentifyContacts is a read-only, account-scoped projection. Reuse one
// snapshot for evidence, filters, counts, page IDs and display values.
func (r *ContactRepository) IdentifyContacts(ctx context.Context, a ReviewAccess, f domain.ContactFilter, o IdentifyOptions) (*IdentifyPage, error) {
	terms, err := identifyTerms(f.Search, o.Origin)
	if err != nil {
		return nil, err
	}
	if o.RelatedLimit == 0 {
		o.RelatedLimit = 25
	}
	if f.IsGroup || f.Limit < 1 || f.Limit > 1000 || f.Offset < 0 || o.RelatedLimit < 1 || o.RelatedLimit > 100 || o.RelatedOffset < 0 || f.HasPhone && o.MissingPhone {
		return nil, ErrIdentifyQuery
	}
	if !a.Chats && (o.ChatLineID != nil || f.DeviceID != nil || len(terms) > 0 && terms[0].mode == "linea") {
		return nil, ErrIdentifyPermission
	}
	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err = a.applyLeadPolicy(ctx, tx); err != nil {
		return nil, err
	}
	if !a.Leads && (f.SortBy == "lead_count" || f.WithoutActiveLead) {
		return nil, ErrIdentifyPermission
	}
	types, err := identifyFieldTypes(ctx, tx, a.Account, o.Fields)
	if err != nil {
		return nil, err
	}
	b := identifySQL{args: []any{a.Account}}
	where, err := b.filters(a, f, o, types)
	if err != nil {
		return nil, err
	}
	var related []uuid.UUID
	if o.IncludeRelated && a.Chats && len(terms) == 1 && (terms[0].mode == "" || terms[0].mode == "phone") {
		if phone := reviewPhone(f.Search); len(phone) >= 8 {
			related, err = r.IdentifyRelatedContactIDs(ctx, tx, a.Account, phone)
			if err != nil {
				return nil, err
			}
		}
	}
	page := &IdentifyPage{Success: true, CanSearchChats: a.Chats, Limit: f.Limit, Offset: f.Offset, Contacts: []*IdentifiedContact{}, Related: []*IdentifiedContact{}}
	query := b.indexSQL(a, f, o, where, terms, related)
	var directJSON, relatedJSON []byte
	if err = tx.QueryRow(ctx, query, b.args...).Scan(&page.Total, &page.RelatedTotal, &page.Snapshot, &directJSON, &relatedJSON); err != nil {
		return nil, err
	}
	var ids []uuid.UUID
	contacts := map[uuid.UUID]*IdentifiedContact{}
	add := func(raw []byte, dst *[]*IdentifiedContact) error {
		var hits []identifyHit
		if err := json.Unmarshal(raw, &hits); err != nil {
			return err
		}
		for _, hit := range hits {
			c := &IdentifiedContact{Contact: &domain.Contact{ID: hit.ID, AccountID: a.Account}, MatchReasons: []IdentifyReason{}}
			seen := map[string]bool{}
			for _, code := range hit.Reasons {
				reason := identifyReasons[code]
				if !seen[reason.Kind] && len(c.MatchReasons) < 3 {
					c.MatchReasons = append(c.MatchReasons, reason)
					seen[reason.Kind] = true
				}
			}
			ids = append(ids, hit.ID)
			contacts[hit.ID] = c
			*dst = append(*dst, c)
		}
		return nil
	}
	if err = add(directJSON, &page.Contacts); err != nil {
		return nil, err
	}
	if err = add(relatedJSON, &page.Related); err != nil {
		return nil, err
	}
	page.RelatedHasMore = o.RelatedOffset+len(page.Related) < page.RelatedTotal
	if len(ids) > 0 {
		if err = hydrateIdentifiedContacts(ctx, tx, a, o.IncludeFields, ids, contacts); err != nil {
			return nil, err
		}
	}
	return page, tx.Commit(ctx)
}

// Read extras once per page, scoped both to the selected IDs and the
// account owning the referenced definitions. Keep transport coordinates,
// recovery data and raw Google errors out of this list projection.
func hydrateIdentifiedContacts(ctx context.Context, tx pgx.Tx, a ReviewAccess, fields bool, ids []uuid.UUID, dst map[uuid.UUID]*IdentifiedContact) error {
	device, activity, username := "NULL::uuid", "NULL::timestamptz", "''"
	if a.Chats {
		device = "c.device_id"
		activity = `(SELECT max(ch.last_message_at) FROM chats ch WHERE ch.account_id=$1 AND ch.contact_id=c.id AND ch.canonical_chat_id IS NULL)`
		username = contactObservedUsernameSQL
	}
	leadCount := "0"
	if a.Leads {
		leadCount = "(SELECT count(*)" + identifyActiveLeadSQL + " AND l.contact_id=c.id)"
	}
	rows, err := tx.Query(ctx, `SELECT c.id,CASE WHEN `+identifyOwnPhone+` THEN c.phone END,c.name,c.last_name,c.short_name,c.custom_name,c.push_name,c.avatar_url,c.email,c.company,
 c.age,c.dni,c.birth_date,c.address,c.distrito,c.ocupacion,c.tags,c.notes,c.source,c.created_at,c.updated_at,
 c.google_sync,c.google_synced_at,CASE WHEN nullif(c.google_sync_error,'') IS NOT NULL THEN 'Error de sincronización' END,
 c.do_not_contact,c.do_not_contact_at,c.do_not_contact_reason,coalesce(c.whatsapp_username,''),`+
		strings.Join([]string{device, activity, username, leadCount, identifyExtraPhone}, ",")+
		` FROM contacts c WHERE c.account_id=$1 AND c.id=ANY($2)`, a.Account, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		c := &domain.Contact{AccountID: a.Account}
		if err := rows.Scan(&c.ID, &c.Phone, &c.Name, &c.LastName, &c.ShortName, &c.CustomName, &c.PushName, &c.AvatarURL, &c.Email, &c.Company,
			&c.Age, &c.DNI, &c.BirthDate, &c.Address, &c.Distrito, &c.Ocupacion, &c.Tags, &c.Notes, &c.Source, &c.CreatedAt, &c.UpdatedAt,
			&c.GoogleSync, &c.GoogleSyncedAt, &c.GoogleSyncError, &c.DoNotContact, &c.DoNotContactAt, &c.DoNotContactReason, &c.WhatsAppUsername,
			&c.DeviceID, &c.LastActivity, &c.ObservedUsername, &c.LeadCount, &c.HasExtraPhone); err != nil {
			return err
		}
		dst[c.ID].Contact = c
		if a.Leads {
			dst[c.ID].LeadCount = &c.LeadCount
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	rows, err = tx.Query(ctx, `SELECT ct.contact_id,t.id,t.name,t.color,t.created_at,t.updated_at`+identifyTagsSQL+"ct.contact_id=ANY($2) ORDER BY ct.contact_id,t.name,t.id", a.Account, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		tag := &domain.Tag{AccountID: a.Account}
		var id uuid.UUID
		if err := rows.Scan(&id, &tag.ID, &tag.Name, &tag.Color, &tag.CreatedAt, &tag.UpdatedAt); err != nil {
			return err
		}
		dst[id].StructuredTags = append(dst[id].StructuredTags, tag)
	}
	if err = rows.Err(); err != nil || !fields {
		return err
	}
	rows, err = tx.Query(ctx, `SELECT v.id,v.field_id,v.contact_id,
 CASE WHEN d.field_type IN ('text','email','phone','url','select') THEN v.value_text END,
 CASE WHEN d.field_type IN ('number','currency') THEN v.value_number END,
 CASE WHEN d.field_type='date' THEN v.value_date END,
 CASE WHEN d.field_type='checkbox' THEN v.value_bool END,
 CASE WHEN d.field_type='multi_select' AND jsonb_typeof(v.value_json)='array' THEN jsonb_path_query_array(v.value_json,'$[*] ? (@.type() == "string")') END,
 v.created_at,v.updated_at,d.name,d.slug,d.field_type`+identifyFieldsSQL+"v.contact_id=ANY($2) ORDER BY d.sort_order,d.id", a.Account, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		v := &domain.CustomFieldValue{}
		if err := rows.Scan(&v.ID, &v.FieldID, &v.ContactID, &v.ValueText, &v.ValueNumber, &v.ValueDate, &v.ValueBool, &v.ValueJSON, &v.CreatedAt, &v.UpdatedAt, &v.FieldName, &v.FieldSlug, &v.FieldType); err != nil {
			return err
		}
		dst[v.ContactID].CustomFieldValues = append(dst[v.ContactID].CustomFieldValues, v)
	}
	return rows.Err()
}
