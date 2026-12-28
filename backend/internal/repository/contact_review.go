package repository

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

type ReviewRequest struct {
	KeepID      uuid.UUID         `json:"keep_id"`
	MergeIDs    []uuid.UUID       `json:"merge_ids"`
	Kind        string            `json:"kind"`
	Token       uuid.UUID         `json:"token"`
	Edits       map[string]string `json:"edits"`
	TagIDs      []uuid.UUID       `json:"tag_ids"`
	EventStages map[string]string `json:"event_stages"`
	GoogleID    uuid.UUID         `json:"google_id"`
}
type ContactReviewPlan struct {
	domain.ContactMergePreview
	ChatsVisible     bool                     `json:"chats_visible"`
	WhatsAppPhones   []string                 `json:"whatsapp_phones"`
	IdentityEvidence []ReviewIdentityEvidence `json:"identity_evidence"`
	ExpiresAt        *time.Time               `json:"expires_at,omitempty"`
	Token            uuid.UUID                `json:"token"`
	Contacts         []*domain.Contact        `json:"contacts"`
	Phones           []string                 `json:"phones"`
	Tags             []domain.Tag             `json:"tags"`
	Conversations    []ReviewConversation     `json:"conversations"`
	Events           []ReviewEventChoice      `json:"events"`
	GoogleIDs        []uuid.UUID              `json:"google_ids"`
	Conflict         string                   `json:"conflict,omitempty"`
	version          string
	sources          map[uuid.UUID]*domain.Contact
	blocks           []reviewPair
}
type ReviewResult struct {
	Contact       *domain.Contact
	Replayed      bool
	Events        []ContactMembershipImpact
	Conversations []ReviewConversation
}

func (q ReviewRequest) members() ([]uuid.UUID, error) {
	if q.KeepID == uuid.Nil || !(q.Kind == "contacts" && len(q.MergeIDs) > 0 || q.Kind == "chats" && len(q.MergeIDs) == 0) {
		return nil, reviewStale
	}
	ids := append([]uuid.UUID{q.KeepID}, q.MergeIDs...)
	seen := map[uuid.UUID]bool{}
	for _, id := range ids {
		if id == uuid.Nil || seen[id] {
			return nil, reviewStale
		}
		seen[id] = true
	}
	return ids, nil
}

func (r *ContactRepository) reviewPlan(ctx context.Context, tx pgx.Tx, a ReviewAccess, q ReviewRequest, ids []uuid.UUID, confirming bool) (*ContactReviewPlan, error) {
	if q.Kind == "chats" && !a.Chats {
		return nil, reviewStale
	}
	contacts, err := r.loadContactsForMerge(ctx, tx, a.Account, ids)
	if err != nil {
		return nil, err
	}
	if len(contacts) != len(ids) {
		return nil, reviewStale
	}
	p := &ContactReviewPlan{sources: contacts, Tags: []domain.Tag{}, Phones: []string{}, Events: []ReviewEventChoice{}, Conversations: []ReviewConversation{}, GoogleIDs: []uuid.UUID{}}
	p.KeepID, p.MergeIDs, p.Leads, p.Warnings = q.KeepID, q.MergeIDs, []domain.ContactMergeLeadPreview{}, []string{}
	p.ChatsVisible = a.Chats
	p.WhatsAppPhones = []string{}
	registered := map[string]bool{}
	extras := map[uuid.UUID]*bool{}
	resources := map[string]bool{}
	phones := map[string]bool{}
	addPhone := func(raw string) {
		if n := reviewPhone(raw); n != "" && !phones[n] {
			p.Phones = append(p.Phones, raw)
			phones[n] = true
		}
	}
	for _, id := range ids {
		c := contacts[id]
		if c == nil || c.IsGroup || domain.IsGroupJID(c.JID) || strings.HasSuffix(c.JID, "@broadcast") || strings.HasSuffix(c.JID, "@newsletter") {
			return nil, reviewStale
		}
		registered[reviewPhone(cleanStringPtr(c.Phone))] = true
		addPhone(cleanStringPtr(c.Phone))
		if pn, ok := strings.CutSuffix(canonicalPeerAddress(c.JID), "@s.whatsapp.net"); ok {
			addPhone(pn)
		}
		if val := cleanStringPtr(c.GoogleResourceName); val != "" && !resources[val] {
			p.GoogleIDs = append(p.GoogleIDs, id)
			resources[val] = true
		}
		copy := *c
		copy.JID = ""
		copy.DeviceID = nil
		if reviewPhone(cleanStringPtr(c.Phone)) == "" {
			copy.Phone = nil
		}
		copy.HasExtraPhone = new(bool)
		extras[id] = copy.HasExtraPhone
		copy.GoogleResourceName = nil
		copy.GoogleSyncError = nil
		p.Contacts = append(p.Contacts, &copy)
	}
	rows, err := tx.Query(ctx, `SELECT cp.contact_id,cp.phone FROM contact_phones cp JOIN contacts c ON c.id=cp.contact_id WHERE c.account_id=$1 AND c.id=ANY($2) ORDER BY cp.id`, a.Account, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var phone string
		var id uuid.UUID
		if err = rows.Scan(&id, &phone); err != nil {
			return nil, err
		}
		if reviewPhone(phone) != "" {
			*extras[id] = true
		}
		registered[reviewPhone(phone)] = true
		addPhone(phone)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for _, phone := range p.Phones {
		if !registered[reviewPhone(phone)] {
			p.WhatsAppPhones = append(p.WhatsAppPhones, phone)
		}
	}
	if !a.Chats && len(p.WhatsAppPhones) > 0 {
		return nil, reviewError("Se necesita acceso a Chats para revisar estas fichas.")
	}
	rows, err = tx.Query(ctx, `SELECT DISTINCT t.id,t.name,t.color FROM tags t JOIN contact_tags ct ON ct.tag_id=t.id JOIN contacts c ON c.id=ct.contact_id AND c.account_id=t.account_id WHERE t.account_id=$1 AND c.id=ANY($2) ORDER BY t.name,t.id`, a.Account, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t domain.Tag
		if err = rows.Scan(&t.ID, &t.Name, &t.Color); err != nil {
			return nil, err
		}
		p.Tags = append(p.Tags, t)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	p.Fields = buildMergeFieldPreview(contacts[q.KeepID], contacts, q.MergeIDs)
	for i, f := range p.Fields {
		if f.Field == "phone" {
			p.Fields[i].Candidates = p.Phones
			p.Fields[i].FinalValue = nil
			if len(p.Phones) > 0 {
				p.Fields[i].FinalValue = &p.Phones[0]
			}
		}
		if f.Field == "notes" && len(f.Candidates) > 1 {
			v := strings.Join(f.Candidates, "\n\n")
			p.Fields[i].FinalValue = &v
		}
		if f.Field == "dni" && len(f.Candidates) > 1 {
			p.Warnings = append(p.Warnings, "Hay documentos de identidad diferentes. Verifica los datos antes de unificar.")
		}
	}
	if err = a.applyLeadPolicy(ctx, tx); err != nil {
		return nil, err
	}
	p.Counts, err = countContactRelations(ctx, tx, a.Account, a.Actor, a.Tasks, a.Programs, ids)
	if err != nil {
		return nil, err
	}
	if a.Leads {
		if p.Leads, err = getMergeLeadPreview(ctx, tx, a.Account, ids); err != nil {
			return nil, err
		}
	} else {
		p.Counts.Leads = 0
	}
	if !a.Campaigns {
		p.Counts.CampaignRecipients = 0
	}
	if !a.Programs {
		p.Counts.Programs = 0
	}
	if !a.Events {
		p.Counts.Events = 0
	}
	if !a.Chats {
		p.Counts.Chats = 0
	}
	e, err := loadReviewEvidence(ctx, tx, a.Account, ids)
	if err != nil {
		return nil, err
	}
	p.IdentityEvidence = e.describe(a.Chats)
	facts := map[string]string{}
	matched := false
	for pair, s := range e.Pairs {
		if s.Blocked {
			p.Conflict = reviewConflict
			p.blocks = append(p.blocks, pair)
		}
		if s.Dismissed {
			p.Conflict = "Estas fichas se marcaron como personas distintas. Restaura la sugerencia antes de continuar."
		}
		facts[pair.A.String()+pair.B.String()] = s.fingerprint()
		if s.Rank > 0 && (a.Chats || e.contactMatch(pair, s)) {
			matched = true
		}
	}
	if !matched && q.Kind == "contacts" {
		p.Warnings = append(p.Warnings, "Selección manual sin coincidencia comprobada. Los destinos independientes se conservarán.")
	}
	if len(p.GoogleIDs) > 1 {
		p.Warnings = append(p.Warnings, "Elige qué ficha seguirá sincronizada. Los registros en Google quedan intactos.")
	}
	if q.Kind == "contacts" {
		events, err := reviewEventChoices(ctx, tx, a.Account, ids)
		if err != nil {
			return nil, err
		}
		if len(events) > 0 {
			if a.Events {
				p.Events = events
			} else {
				p.Conflict = "Se requiere acceso a Eventos para elegir una etapa."
			}
		}
	}
	if confirming {
		if err = lockReviewMessages(ctx, tx, a.Account, ids); err != nil {
			return nil, err
		}
	}
	conversations, err := reviewConversations(ctx, tx, a.Account, ids, false)
	if err != nil {
		return nil, err
	}
	ready := false
	for _, c := range conversations {
		if c.Conflict != "" {
			p.Conflict = reviewConflict
		}
		if c.Verified && c.Sources > 1 {
			ready = true
		}
	}
	if ready && !a.Chats {
		return nil, reviewError("Se necesita acceso a Chats para revisar estas fichas.")
	}
	if q.Kind == "chats" && !ready && p.Conflict == "" {
		p.Conflict = "Falta confirmar que los historiales corresponden al mismo destino y línea."
	}
	if a.Chats && len(conversations) > 0 {
		p.Conversations = conversations
	}
	// A token never carries contact data. A changed source, permission, route,
	// stage or set of tags must invalidate the server-side plan.
	p.version = reviewDigest([]any{a, q.Kind, p, contacts, facts, conversations})
	if p.version == "" {
		return nil, reviewStale
	}
	return p, nil
}
func (r *ContactRepository) PreviewMergeContactsForActor(ctx context.Context, a ReviewAccess, q ReviewRequest) (*ContactReviewPlan, error) {
	ids, err := q.members()
	if err != nil {
		return nil, err
	}
	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	p, err := r.reviewPlan(ctx, tx, a, q, ids, false)
	if err != nil {
		return nil, err
	}
	if p.Conflict != "" {
		for _, pair := range p.blocks {
			if err = saveReviewDecision(ctx, tx, a, pair, "conflict", ""); err != nil {
				return nil, err
			}
		}
	} else {
		if _, err = tx.Exec(ctx, `DELETE FROM contact_review_operations WHERE account_id=$1 AND applied_at IS NULL AND issued_at<now()-interval '1 hour'`, a.Account); err != nil {
			return nil, err
		}
		err = tx.QueryRow(ctx, `INSERT INTO contact_review_operations(account_id,actor_id,kind,keep_id,members,version) VALUES($1,$2,$3,$4,$5,$6) RETURNING id,issued_at+interval '15 minutes'`, a.Account, a.Actor, q.Kind, q.KeepID, ids, p.version).Scan(&p.Token, &p.ExpiresAt)
		if err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return p, nil
}

func (r *ContactRepository) MergeContactsForActor(ctx context.Context, a ReviewAccess, q ReviewRequest) (*ReviewResult, error) {
	ids, err := q.members()
	if err != nil || q.Token == uuid.Nil {
		return nil, reviewStale
	}
	intent := reviewDigest(q)
	if intent == "" {
		return nil, reviewStale
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SET LOCAL lock_timeout='5s'`); err != nil {
		return nil, err
	}
	var version string
	var previous *string
	var expired bool
	err = tx.QueryRow(ctx, `SELECT version,intent,issued_at < now()-interval '15 minutes' FROM contact_review_operations
 WHERE account_id=$1 AND actor_id=$2 AND id=$3 AND kind=$4 AND keep_id=$5 AND members=$6::uuid[] FOR UPDATE`, a.Account, a.Actor, q.Token, q.Kind, q.KeepID, ids).Scan(&version, &previous, &expired)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, reviewStale
	}
	if err != nil {
		return nil, err
	}
	if previous != nil {
		if *previous != intent {
			return nil, reviewStale
		}
		var resolved uuid.UUID
		err = tx.QueryRow(ctx, `SELECT keep_contact_id FROM contact_merge_audit WHERE account_id=$1 AND id=$2`, a.Account, q.Token).Scan(&resolved)
		if err != nil {
			return nil, err
		}
		if err = tx.Commit(ctx); err != nil {
			return nil, err
		}
		if resolved != q.KeepID {
			return nil, reviewError("La operación ya se guardó y la ficha se volvió a unificar. Consulta el historial de Contactos.")
		}
		contact, err := r.GetByIDForAccount(ctx, a.Account, resolved)
		return &ReviewResult{Contact: contact, Replayed: true}, err
	}
	if expired {
		return nil, reviewStale
	}
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1::text))`, a.Account); err != nil {
		return nil, err
	}
	if err = lockReviewConversationScopes(ctx, tx, a.Account, ids); err != nil {
		return nil, err
	}
	p, err := r.reviewPlan(ctx, tx, a, q, ids, true)
	if err != nil {
		return nil, err
	}
	if p.Conflict != "" {
		for _, pair := range p.blocks {
			if err = saveReviewDecision(ctx, tx, a, pair, "conflict", ""); err != nil {
				return nil, err
			}
		}
		if err = tx.Commit(ctx); err != nil {
			return nil, err
		}
		return nil, reviewError(p.Conflict)
	}
	if p.version != version {
		return nil, reviewStale
	}
	if err = p.validateChoices(q); err != nil {
		return nil, err
	}
	recovery, err := contactMergeRecovery(ctx, tx, a.Account, ids)
	if err != nil {
		return nil, err
	}
	result := &ReviewResult{}
	result.Conversations, err = reviewConversations(ctx, tx, a.Account, ids, true)
	if err != nil {
		return nil, err
	}
	if q.Kind == "contacts" {
		if err = r.applyReviewedContacts(ctx, tx, a, q, p, ids); err != nil {
			return nil, err
		}
		result.Events, err = reconcileMembershipInTx(ctx, tx, a.Account, q.KeepID, "contact_tag_change")
		if err != nil {
			return nil, err
		}
	}
	summary, err := json.Marshal(map[string]any{"kind": q.Kind, "original_keep_id": q.KeepID, "counts": p.Counts})
	if err != nil {
		return nil, err
	}
	var actor *uuid.UUID
	if a.Actor != uuid.Nil {
		actor = &a.Actor
	}
	_, err = tx.Exec(ctx, `INSERT INTO contact_merge_audit(id,account_id,keep_contact_id,merged_contact_ids,merged_by,summary)
 VALUES($1,$2,$3,COALESCE($4::uuid[],'{}'),$5,$6)`, q.Token, a.Account, q.KeepID, q.MergeIDs, actor, summary)
	if err != nil {
		return nil, err
	}
	snapshot, err := json.Marshal(map[string]any{"crm": recovery, "conversations": p.Conversations, "choices": q})
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `UPDATE contact_review_operations SET intent=$3,recovery=$4,applied_at=now() WHERE account_id=$1 AND id=$2`, a.Account, q.Token, intent, snapshot)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	result.Contact, err = r.GetByIDForAccount(ctx, a.Account, q.KeepID)
	return result, err
}

func (p *ContactReviewPlan) validateChoices(q ReviewRequest) error {
	if q.Kind == "chats" {
		if len(q.Edits) > 0 || len(q.EventStages) > 0 || q.GoogleID != uuid.Nil || len(q.TagIDs) > 0 {
			return reviewStale
		}
		return nil
	}
	if len(p.GoogleIDs) > 1 && q.GoogleID == uuid.Nil {
		return reviewError("Elige la ficha que seguirá sincronizada con Google.")
	}
	if q.GoogleID != uuid.Nil && !slices.Contains(p.GoogleIDs, q.GoogleID) {
		return reviewStale
	}
	if len(q.EventStages) != len(p.Events) {
		return reviewError("Elige la etapa de cada evento con diferencias.")
	}
	for k, v := range q.Edits {
		if !slices.ContainsFunc(p.Fields, func(f domain.ContactMergeFieldPreview) bool { return f.Field == k }) {
			return reviewStale
		}
		if !utf8.ValidString(v) || strings.ContainsRune(v, 0) || utf8.RuneCountInString(v) > reviewFieldLimit(k) {
			return reviewError("Revisa el formato y la longitud de los campos.")
		}
		if k == "phone" && !slices.Contains(p.Phones, v) {
			return reviewError("Elige un teléfono de las fichas seleccionadas.")
		}
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range q.TagIDs {
		if seen[id] || !slices.ContainsFunc(p.Tags, func(t domain.Tag) bool { return t.ID == id }) {
			return reviewStale
		}
		seen[id] = true
	}
	return nil
}

func (r *ContactRepository) applyReviewedContacts(ctx context.Context, tx pgx.Tx, a ReviewAccess, q ReviewRequest, p *ContactReviewPlan, ids []uuid.UUID) error {
	contacts := p.sources
	keep := contacts[q.KeepID]
	if len(p.GoogleIDs) > 0 {
		id := q.GoogleID
		if id == uuid.Nil {
			id = p.GoogleIDs[0]
		}
		g := contacts[id]
		keep.GoogleResourceName = g.GoogleResourceName
		keep.GoogleSync = g.GoogleSync
		keep.GoogleSyncedAt = g.GoogleSyncedAt
		keep.GoogleSyncError = g.GoogleSyncError
	}
	// Persist historical display labels separately from transport aliases.
	_, err := tx.Exec(ctx, `INSERT INTO contact_review_names(account_id,contact_id,label)
 SELECT $1::uuid,$2::uuid,btrim(v) FROM contacts c CROSS JOIN LATERAL
 unnest(ARRAY[c.name,c.custom_name,c.push_name,c.short_name,c.whatsapp_username,concat_ws(' ',c.name,c.last_name)]) v
 WHERE c.account_id=$1 AND c.id=ANY($3) AND length(btrim(v)) BETWEEN 1 AND 512
 UNION SELECT account_id,$2::uuid,label FROM contact_review_names WHERE account_id=$1 AND contact_id=ANY($3)
 ON CONFLICT DO NOTHING`, a.Account, q.KeepID, ids)
	if err != nil {
		return err
	}
	if err = r.insertMergeAliases(ctx, tx, a.Account, q.KeepID, contacts, q.MergeIDs); err != nil {
		return err
	}
	if err = r.mergeContactProfile(ctx, tx, keep, contacts, q.MergeIDs); err != nil {
		return err
	}
	if err = r.mergeContactTags(ctx, tx, q.KeepID, q.MergeIDs); err != nil {
		return err
	}
	if err = r.mergeContactPhones(ctx, tx, keep, q.MergeIDs); err != nil {
		return err
	}
	if err = r.mergeContactDeviceNames(ctx, tx, q.KeepID, q.MergeIDs); err != nil {
		return err
	}
	if err = r.mergeCustomFieldValues(ctx, tx, q.KeepID, q.MergeIDs); err != nil {
		return err
	}
	if err = r.mergeEventParticipants(ctx, tx, a.Account, q.KeepID, q.MergeIDs, q.EventStages); err != nil {
		return err
	}
	if err = r.mergeProgramParticipants(ctx, tx, a.Account, q.KeepID, q.MergeIDs); err != nil {
		return err
	}
	if err = r.relinkContactReferences(ctx, tx, a.Account, q.KeepID, q.MergeIDs); err != nil {
		return err
	}
	// The old FK points at the live destination. Preserve the original ID once
	// in every historical receipt, even for A+B followed by C+(AB).
	_, err = tx.Exec(ctx, `UPDATE contact_merge_audit SET summary=jsonb_build_object('original_keep_id',keep_contact_id)||summary,keep_contact_id=$2 WHERE account_id=$1 AND keep_contact_id=ANY($3)`, a.Account, q.KeepID, q.MergeIDs)
	if err != nil {
		return err
	}
	// A known conflict against a third party must survive consolidation.
	_, err = tx.Exec(ctx, `INSERT INTO contact_review_decisions(account_id,first_id,second_id,actor_id,decision,evidence)
 SELECT DISTINCT account_id,least($2::uuid,other),greatest($2::uuid,other),$4::uuid,'conflict',''
 FROM contact_review_decisions d CROSS JOIN LATERAL unnest(ARRAY[d.first_id,d.second_id]) other
 WHERE account_id=$1 AND decision='conflict' AND (first_id=ANY($3) OR second_id=ANY($3)) AND NOT other=ANY($3) AND other<>$2
 ON CONFLICT(account_id,first_id,second_id) DO UPDATE SET decision='conflict',updated_at=now()`, a.Account, q.KeepID, q.MergeIDs, a.Actor)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM contacts WHERE account_id=$1 AND id=ANY($2)`, a.Account, q.MergeIDs)
	if err != nil {
		return err
	}
	if int(tag.RowsAffected()) != len(q.MergeIDs) {
		return reviewStale
	}
	if err = writeReviewedFields(ctx, tx, a, q, p); err != nil {
		return err
	}
	err = mergeContactSuppressions(ctx, tx, a.Account, q.KeepID)
	return err
}

// Do not use the general profile edit path here: it also rewrites campaign
// recipient routes. A CRM merge must never retarget a queued delivery.
func writeReviewedFields(ctx context.Context, tx pgx.Tx, a ReviewAccess, q ReviewRequest, p *ContactReviewPlan) error {
	values := map[string]*string{}
	for _, f := range p.Fields {
		values[f.Field] = f.FinalValue
		if v, ok := q.Edits[f.Field]; ok {
			v = strings.TrimSpace(v)
			if v == "" {
				values[f.Field] = nil
			} else {
				values[f.Field] = &v
			}
		}
	}
	// Preserve old denormalized tags which have no catalog entry.
	keep := p.sources[q.KeepID]
	removed := map[string]bool{}
	if q.TagIDs != nil {
		for _, tag := range p.Tags {
			if !slices.Contains(q.TagIDs, tag.ID) {
				removed[tag.Name] = true
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM contact_tags ct USING contacts c WHERE c.account_id=$1 AND c.id=$2 AND ct.contact_id=c.id AND NOT(ct.tag_id=ANY($3::uuid[]))`, a.Account, q.KeepID, q.TagIDs); err != nil {
			return err
		}
	}
	tags := []string{}
	for _, name := range keep.Tags {
		if !removed[name] && !slices.Contains(tags, name) {
			tags = append(tags, name)
		}
	}
	for _, tag := range p.Tags {
		if !removed[tag.Name] && !slices.Contains(tags, tag.Name) {
			tags = append(tags, tag.Name)
		}
	}
	_, err := tx.Exec(ctx, `UPDATE contacts SET name=$3,custom_name=$4,last_name=$5,short_name=$6,phone=$7,email=$8,company=$9,dni=$10,address=$11,distrito=$12,ocupacion=$13,notes=$14,tags=$15,updated_at=now() WHERE account_id=$1 AND id=$2`, a.Account, q.KeepID, values["name"], values["custom_name"], values["last_name"], values["short_name"], values["phone"], values["email"], values["company"], values["dni"], values["address"], values["distrito"], values["ocupacion"], values["notes"], tags)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM contact_phones cp USING contacts c WHERE c.id=cp.contact_id AND c.account_id=$1 AND c.id=$2 AND clarin_peer_lookup_phone(cp.phone)=clarin_peer_lookup_phone(c.phone)`, a.Account, q.KeepID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO contact_phones(contact_id,phone,label)
 SELECT c.id,n,'fusionado' FROM contacts c CROSS JOIN unnest($3::text[]) n WHERE c.account_id=$1 AND c.id=$2
 AND clarin_peer_lookup_phone(n) IS DISTINCT FROM clarin_peer_lookup_phone(c.phone)
 AND NOT EXISTS(SELECT 1 FROM contact_phones x WHERE x.contact_id=c.id AND clarin_peer_lookup_phone(x.phone)=clarin_peer_lookup_phone(n))`, a.Account, q.KeepID, p.Phones)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE event_participants ep SET name=COALESCE(c.custom_name,c.name,c.push_name,''),last_name=c.last_name,short_name=c.short_name,phone=c.phone,email=c.email,
 age=c.age,company=c.company,dni=c.dni,birth_date=c.birth_date,address=c.address,distrito=c.distrito,ocupacion=c.ocupacion
 FROM contacts c,events e WHERE e.account_id=$1 AND e.status='active' AND e.id=ep.event_id AND ep.contact_id=$2 AND c.id=ep.contact_id AND c.account_id=e.account_id`, a.Account, q.KeepID)
	return err
}

func reviewFieldLimit(field string) int {
	switch field {
	case "phone", "dni":
		return 50
	case "short_name":
		return 100
	case "notes", "address":
		return 50000
	}
	return 255
}
