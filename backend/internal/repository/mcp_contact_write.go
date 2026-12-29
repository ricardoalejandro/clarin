package repository

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

func createMCPTag(ctx context.Context, tx pgx.Tx, account uuid.UUID, in MCPContactInput, change *MCPContactChange) (contactResult, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return nil, invalidContactInput
	}
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM tags WHERE account_id=$1 AND name=$2`, account, name).Scan(&id)
	if err == nil {
		return contactResult{"status": "unchanged", "tag_id": id}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if in.DryRun {
		return contactResult{"status": "would_create"}, nil
	}
	if in.Color == "" {
		in.Color = "#6366f1"
	}
	err = tx.QueryRow(ctx, `INSERT INTO tags(id,account_id,name,color) VALUES($1,$2,$3,$4)
 ON CONFLICT(account_id,name) DO NOTHING RETURNING id`, uuid.New(), account, name, in.Color).Scan(&id)
	if err != nil {
		return nil, err
	}
	change.Tags = true
	return contactResult{"status": "created", "tag_id": id}, nil
}

func addMCPObservation(ctx context.Context, tx pgx.Tx, a MCPChatActor, in MCPContactInput, change *MCPContactChange) (contactResult, error) {
	note := strings.TrimSpace(in.Notes)
	author := strings.TrimSpace(in.Author)
	if note == "" || strings.IndexFunc(author, unicode.IsControl) >= 0 || (author != "" || in.OccurredAt != nil) && in.Source == "" {
		return nil, invalidContactInput
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT true FROM contacts WHERE account_id=$1 AND id=$2 AND NOT is_group FOR KEY SHARE`, a.Account, in.ContactID).Scan(&exists); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, missingMCPContact
		}
		return nil, err
	}
	label := "Contacto · MCP"
	if in.Source != "" {
		var id uuid.UUID
		var same bool
		err := tx.QueryRow(ctx, `SELECT id,contact_id=$4 AND notes IS NOT DISTINCT FROM $5::text AND coalesce(external_author,'')=$6 AND external_timestamp IS NOT DISTINCT FROM $7::timestamptz
   FROM interactions WHERE account_id=$1 AND external_source=$2 AND external_id=$3`, a.Account, in.Source, in.ExternalID, in.ContactID, note, author, in.OccurredAt).Scan(&id, &same)
		if err == nil {
			if !same {
				return nil, MCPContactError("La referencia de la observación ya existe con otros datos. Revisa el origen.")
			}
			return contactResult{"status": "unchanged", "observation_id": id, "contact_id": in.ContactID}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		label += " · " + in.Source
		if author != "" {
			label += " · " + author
		}
		if in.OccurredAt != nil {
			label += " · " + in.OccurredAt.Format(time.RFC3339)
		}
	}
	if in.DryRun {
		return contactResult{"status": "would_create", "contact_id": in.ContactID}, nil
	}
	id := uuid.New()
	_, err := tx.Exec(ctx, `INSERT INTO interactions(id,account_id,contact_id,source_label,type,notes,created_by,created_at,updated_at,
 external_source,external_id,external_author,external_timestamp)
 VALUES ($1,$2,$3,$4,'note',$5,$6,now(),now(),nullif($7,''),nullif($8,''),nullif($9,''),$10)`,
		id, a.Account, in.ContactID, label, note, a.User, in.Source, in.ExternalID, author, in.OccurredAt)
	if err != nil {
		return nil, err
	}
	change.ContactID, change.ObservationID = in.ContactID, id
	return contactResult{"status": "created", "observation_id": id, "contact_id": in.ContactID}, nil
}

// Scalar edits are partial. Compare before persisting to avoid touching
// updated_at, triggering an event or refreshing Google on an unchanged pass.
func (v MCPContactInput) profilePatch() (ContactProfilePatch, error) {
	p := ContactProfilePatch{AgeSet: v.Age != nil, Age: v.Age, WhatsAppUsername: v.Username, WhatsAppUsernameSet: v.Username != ""}
	for _, f := range []struct {
		raw string
		set *bool
		dst **string
	}{
		{v.Name, &p.NameSet, &p.Name}, {v.CustomName, &p.CustomNameSet, &p.CustomName},
		{v.LastName, &p.LastNameSet, &p.LastName}, {v.ShortName, &p.ShortNameSet, &p.ShortName},
		{v.Email, &p.EmailSet, &p.Email}, {v.Phone, &p.PhoneSet, &p.Phone},
		{v.Company, &p.CompanySet, &p.Company}, {v.DNI, &p.DNISet, &p.DNI},
		{v.Address, &p.AddressSet, &p.Address}, {v.District, &p.DistritoSet, &p.Distrito}, {v.Occupation, &p.OcupacionSet, &p.Ocupacion},
	} {
		if f.raw == "" {
			continue
		}
		val := strings.TrimSpace(f.raw)
		if val == "" || strings.IndexFunc(val, unicode.IsControl) >= 0 {
			return p, invalidContactInput
		}
		*f.dst = &val
		*f.set = true
	}
	if v.BirthDate != "" {
		date, e := time.Parse("2006-01-02", v.BirthDate)
		if e != nil {
			return p, MCPContactError("Revisa la fecha de nacimiento. Usa AAAA-MM-DD.")
		}
		p.BirthDateSet, p.BirthDate = true, &date
	}
	return p, nil
}

func (r *ContactProfileRepository) writeMCPProfile(ctx context.Context, tx pgx.Tx, account uuid.UUID, tool string, in MCPContactInput, change *MCPContactChange) (contactResult, error) {
	create := tool == "create_contact"
	patch, err := in.profilePatch()
	if err != nil {
		return nil, err
	}
	if create && !in.hasKey() {
		return nil, MCPContactError("Indica teléfono, correo, usuario de WhatsApp o una referencia externa para verificar duplicados.")
	}
	// WhatsApp may be attaching the same phone while an import is in flight.
	// Wait before taking row locks, then read a fresh READ COMMITTED snapshot.
	if in.Phone != "" {
		if err = lockPrivatePeerAddress(ctx, tx, account, in.Phone+"@s.whatsapp.net"); err != nil {
			return nil, err
		}
	}
	if !create {
		old, e := scanContactProfile(tx.QueryRow(ctx, contactProfileSelect+" AND NOT c.is_group FOR UPDATE OF c", account, in.ContactID))
		if errors.Is(e, ErrContactProfileNotFound) {
			return nil, missingMCPContact
		}
		if e != nil {
			return nil, e
		}
		if tool == "set_contact_tags" {
			return r.changeMCPTags(ctx, tx, account, old, in, change)
		}
		if in.IfUpdatedAt != nil && !in.IfUpdatedAt.Equal(old.UpdatedAt) {
			return nil, MCPContactError("La ficha cambió. Vuelve a consultarla antes de actualizar.")
		}
		if reflect.DeepEqual(patch, ContactProfilePatch{}) && in.Source == "" {
			return nil, invalidContactInput
		}
		updated := *old
		applyContactProfilePatch(&updated, patch)
		if reflect.DeepEqual(updated, *old) {
			patch = ContactProfilePatch{}
		}
	}
	if in.hasKey() {
		matches, e := mcpMatchContacts(ctx, tx, account, []MCPContactIdentity{in.MCPContactIdentity})
		if e != nil {
			return nil, e
		}
		if matches[0].privateConflict {
			return contactResult{"status": "needs_review", "reason": "possible_duplicate"}, nil
		}
		for _, id := range matches[0].ids {
			if create || id != in.ContactID {
				// No projection of other identities for write-only grants.
				return contactResult{"status": "needs_review", "reason": "possible_duplicate"}, nil
			}
		}
	}
	if create {
		if len(in.TagIDs) > 0 {
			patch.TagIDs, _, err = r.validateTagIDsTx(ctx, tx, account, in.TagIDs)
			if err != nil {
				return nil, err
			}
			patch.TagIDsSet = true
		}
		if in.ContactLimit > 0 {
			var full bool
			if err = tx.QueryRow(ctx, `SELECT count(*)>=$2 FROM contacts WHERE account_id=$1`, account, in.ContactLimit).Scan(&full); err != nil {
				return nil, err
			}
			if full {
				return nil, MCPContactError("La cuenta alcanzó su límite de contactos.")
			}
		}
		if in.DryRun {
			return contactResult{"status": "would_create", "tags_added": len(patch.TagIDs)}, nil
		}
		jid := "manual_" + uuid.NewString() + "@clarin.contact"
		if in.Phone != "" {
			jid = in.Phone + "@s.whatsapp.net"
		}
		// Never upsert an already owned identity: a concurrent inbound WhatsApp
		// message must not turn a create-only authorization into an edit.
		err = tx.QueryRow(ctx, `INSERT INTO contacts(account_id,jid,phone,is_group,source)
    VALUES ($1,$2,NULLIF($3,''),false,'manual') ON CONFLICT DO NOTHING RETURNING id`, account, jid, in.Phone).Scan(&in.ContactID)
		if errors.Is(err, pgx.ErrNoRows) {
			return contactResult{"status": "needs_review", "reason": "possible_duplicate"}, nil
		}
		if err != nil {
			return nil, err
		}
	}
	refChanged := false
	if in.Source != "" {
		var oldVersion string
		err = tx.QueryRow(ctx, `SELECT source_version FROM contact_external_refs WHERE account_id=$1 AND source=$2 AND external_id=$3 AND contact_id=$4`,
			account, in.Source, in.ExternalID, in.ContactID).Scan(&oldVersion)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		refChanged = errors.Is(err, pgx.ErrNoRows) || in.SourceVersion != "" && oldVersion != in.SourceVersion
	}
	hasFields := !reflect.DeepEqual(patch, ContactProfilePatch{})
	if !create && !hasFields && !refChanged {
		return contactResult{"status": "unchanged", "contact_id": in.ContactID}, nil
	}
	if in.DryRun {
		return contactResult{"status": "would_update", "contact_id": in.ContactID}, nil
	}
	if refChanged {
		tag, e := tx.Exec(ctx, `INSERT INTO contact_external_refs(account_id,contact_id,source,external_id,source_version)
    VALUES($1,$2,$3,$4,$5) ON CONFLICT(account_id,source,external_id) DO UPDATE
    SET source_version=excluded.source_version,updated_at=now() WHERE contact_external_refs.contact_id=excluded.contact_id`, account, in.ContactID, in.Source, in.ExternalID, in.SourceVersion)
		if e != nil {
			return nil, e
		}
		if tag.RowsAffected() != 1 {
			return nil, ErrContactIdentityConflict
		}
	}
	result := contactResult{"contact_id": in.ContactID, "status": "updated"}
	if create {
		result["status"] = "created"
		result["tags_added"] = len(patch.TagIDs)
	}
	if hasFields || create {
		c, e := r.UpdateTx(ctx, tx, account, in.ContactID, patch)
		if e != nil {
			return nil, e
		}
		change.Contact = c
		change.Tags = patch.TagIDsSet
		result["updated_at"] = c.UpdatedAt
	} else {
		var updated time.Time
		if err = tx.QueryRow(ctx, `UPDATE contacts SET updated_at=now() WHERE account_id=$1 AND id=$2 RETURNING updated_at`, account, in.ContactID).Scan(&updated); err != nil {
			return nil, err
		}
		result["updated_at"] = updated
	}
	return result, nil
}

func (r *ContactProfileRepository) changeMCPTags(ctx context.Context, tx pgx.Tx, account uuid.UUID, c *domain.Contact, in MCPContactInput, change *MCPContactChange) (contactResult, error) {
	requested := slices.Concat(in.AddTags, in.RemoveTags)
	if len(requested) == 0 || len(dedupeContactProfileUUIDs(requested)) != len(requested) {
		return nil, invalidContactInput
	}
	if _, _, err := r.validateTagIDsTx(ctx, tx, account, requested); err != nil {
		return nil, err
	}
	var existing []uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT ARRAY(SELECT t.id FROM tags t JOIN contact_tags ct ON ct.tag_id=t.id WHERE t.account_id=$1 AND ct.contact_id=$2)`, account, c.ID).Scan(&existing); err != nil {
		return nil, err
	}
	var add, remove []uuid.UUID
	for _, id := range in.AddTags {
		if !slices.Contains(existing, id) {
			add = append(add, id)
		}
	}
	for _, id := range in.RemoveTags {
		if slices.Contains(existing, id) {
			remove = append(remove, id)
		}
	}
	result := contactResult{"contact_id": c.ID, "tags_added": len(add), "tags_removed": len(remove), "status": "unchanged"}
	if len(add)+len(remove) == 0 {
		return result, nil
	}
	if in.DryRun {
		result["status"] = "would_update"
		return result, nil
	}
	// Apply a delta. Unrelated (including concurrently assigned) labels survive.
	if len(remove) > 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM contact_tags ct USING tags t WHERE t.account_id=$1 AND t.id=ct.tag_id AND ct.contact_id=$2 AND ct.tag_id=ANY($3)`, account, c.ID, remove); err != nil {
			return nil, err
		}
	}
	if len(add) > 0 {
		tag, err := tx.Exec(ctx, `INSERT INTO contact_tags(contact_id,tag_id) SELECT $2,t.id FROM tags t WHERE t.account_id=$1 AND t.id=ANY($3) ON CONFLICT DO NOTHING`, account, c.ID, add)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() != int64(len(add)) {
			return nil, invalidContactInput
		}
	}
	if err := tx.QueryRow(ctx, `UPDATE contacts c SET updated_at=now(), tags=ARRAY(SELECT t.name FROM contact_tags ct JOIN tags t
    ON t.id=ct.tag_id AND t.account_id=c.account_id WHERE ct.contact_id=c.id ORDER BY t.name) WHERE c.account_id=$1 AND c.id=$2 RETURNING updated_at`, account, c.ID).Scan(&c.UpdatedAt); err != nil {
		return nil, err
	}
	change.Contact, change.Tags = c, true
	result["status"] = "updated"
	return result, nil
}
