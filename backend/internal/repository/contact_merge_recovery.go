package repository

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Kept only in the private operation receipt. This is provenance for fields
// with a single live slot, not an undo instruction or a response to the client.
// Never include credentials, survey answers/tokens, chat or task content.
func contactMergeRecovery(ctx context.Context, tx pgx.Tx, accountID uuid.UUID, ids []uuid.UUID) (json.RawMessage, error) {
	var snapshot json.RawMessage
	err := tx.QueryRow(ctx, `
	WITH selected AS (
		SELECT id,account_id,jid,phone,name,last_name,custom_name,short_name,push_name,
			whatsapp_username,email,company,dni,birth_date,age,address,distrito,ocupacion,
			tags,notes,source,google_sync,google_resource_name,google_synced_at,
			avatar_media_asset_id,avatar_source,avatar_revision,do_not_contact,do_not_contact_at,
			do_not_contact_by,do_not_contact_reason,created_at,updated_at
		FROM contacts WHERE account_id=$1 AND id=ANY($2::uuid[])
	), participants AS (
		SELECT ep.id,ep.event_id,ep.contact_id,ep.lead_id,ep.stage_id,ep.status,ep.membership_state,
			ep.membership_reason,ep.membership_source,ep.membership_changed_at,ep.auto_tag_sync,
			ep.notes,ep.next_action,ep.next_action_date,ep.invited_at,ep.confirmed_at,ep.attended_at
		FROM event_participants ep JOIN events e ON e.id=ep.event_id AND e.account_id=$1
		JOIN selected c ON c.id=ep.contact_id
	), enrollments AS (
		SELECT pp.* FROM program_participants pp JOIN programs p ON p.id=pp.program_id AND p.account_id=$1
		JOIN selected c ON c.id=pp.contact_id
	)
	SELECT jsonb_build_object(
		'contacts',(SELECT jsonb_agg(c ORDER BY c.id) FROM selected c),
		'profile_conflicts',(SELECT jsonb_agg(m ORDER BY m.id) FROM contact_profile_migration_conflicts m
			JOIN selected c ON c.id=m.contact_id AND c.account_id=m.account_id),
		'aliases',(SELECT jsonb_agg(a ORDER BY a.id) FROM contact_aliases a JOIN selected c ON c.id=a.contact_id AND c.account_id=a.account_id),
		'phones',(SELECT jsonb_agg(ph ORDER BY ph.id) FROM contact_phones ph JOIN selected c ON c.id=ph.contact_id),
		'device_names',(SELECT jsonb_agg(n ORDER BY n.id) FROM contact_device_names n JOIN selected c ON c.id=n.contact_id JOIN devices d ON d.id=n.device_id AND d.account_id=c.account_id),
		'tags',(SELECT jsonb_agg(ct ORDER BY ct.contact_id,ct.tag_id) FROM contact_tags ct JOIN selected c ON c.id=ct.contact_id JOIN tags t ON t.id=ct.tag_id AND t.account_id=c.account_id),
		'custom_fields',(SELECT jsonb_agg(v ORDER BY v.id) FROM custom_field_values v JOIN selected c ON c.id=v.contact_id
			JOIN custom_field_definitions f ON f.id=v.field_id AND f.account_id=c.account_id),
		'events',(SELECT jsonb_agg(ep ORDER BY ep.id) FROM participants ep),
		'logbook_entries',(SELECT jsonb_agg(le ORDER BY le.id) FROM event_logbook_entries le JOIN participants ep ON ep.id=le.participant_id
			JOIN event_logbooks b ON b.id=le.logbook_id AND b.event_id=ep.event_id AND b.account_id=$1),
		'enrollments',(SELECT jsonb_agg(pp ORDER BY pp.id) FROM enrollments pp),
		'attendance',(SELECT jsonb_agg(pa ORDER BY pa.id) FROM program_attendance pa JOIN enrollments pp ON pp.id=pa.participant_id
			JOIN program_sessions ps ON ps.id=pa.session_id AND ps.program_id=pp.program_id AND ps.account_id=$1),
		'instructors',(SELECT jsonb_agg(pi ORDER BY pi.program_id,pi.contact_id) FROM program_instructors pi JOIN selected c ON c.id=pi.contact_id AND c.account_id=pi.account_id)
	)`, accountID, ids).Scan(&snapshot)
	return snapshot, err
}
