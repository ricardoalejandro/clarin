package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The ordinary profile trigger refreshes every campaign recipient and even
// archived participant profiles. Preserve these original values under row lock
// through both the profile consolidation and the operator's final edits.
func captureContactMergeSnapshots(ctx context.Context, tx pgx.Tx, accountID uuid.UUID, ids []uuid.UUID) error {
	for _, stmt := range []string{
		`CREATE TEMP TABLE contact_merge_frozen_events ON COMMIT DROP AS
		SELECT ep.id,ep.name,ep.last_name,ep.short_name,ep.phone,ep.email,ep.age,ep.company,ep.dni,
		       ep.birth_date,ep.address,ep.distrito,ep.ocupacion,ep.updated_at
		FROM event_participants ep JOIN events e ON e.id=ep.event_id
		WHERE e.account_id=$1 AND e.status IS DISTINCT FROM 'active'
		  AND (ep.contact_id=ANY($2::uuid[]) OR EXISTS (
		      SELECT FROM leads l WHERE l.account_id=$1 AND l.id=ep.lead_id AND l.contact_id=ANY($2::uuid[])
		  ))
		ORDER BY e.id,ep.id FOR UPDATE OF e,ep`,
		`CREATE TEMP TABLE contact_merge_routes ON COMMIT DROP AS
		SELECT cr.id,cr.campaign_id,cr.jid,cr.name,cr.phone FROM campaign_recipients cr JOIN campaigns ca ON ca.id=cr.campaign_id
		WHERE ca.account_id=$1 AND cr.contact_id=ANY($2::uuid[])
		ORDER BY cr.id FOR UPDATE OF cr`,
	} {
		if _, err := tx.Exec(ctx, stmt, accountID, ids); err != nil {
			return err
		}
	}
	// The unique recipient slot cannot represent two independent delivery
	// records. Never delete, requeue or detach either record automatically.
	var conflict bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM contact_merge_routes GROUP BY campaign_id HAVING COUNT(*)>1)`).Scan(&conflict); err != nil {
		return err
	}
	if conflict {
		return reviewError("Las fichas comparten una campaña con dos destinatarios. Revisa sus envíos antes de combinar.")
	}
	return nil
}

func restoreContactMergeSnapshots(ctx context.Context, tx pgx.Tx, accountID uuid.UUID) error {
	if _, err := tx.Exec(ctx, `UPDATE event_participants ep
		SET name=s.name,last_name=s.last_name,short_name=s.short_name,phone=s.phone,email=s.email,
		    age=s.age,company=s.company,dni=s.dni,birth_date=s.birth_date,address=s.address,
		    distrito=s.distrito,ocupacion=s.ocupacion,updated_at=s.updated_at
		FROM contact_merge_frozen_events s,events e
		WHERE ep.id=s.id AND ep.event_id=e.id AND e.account_id=$1
		  AND ROW(ep.name,ep.last_name,ep.short_name,ep.phone,ep.email,ep.age,ep.company,ep.dni,
		          ep.birth_date,ep.address,ep.distrito,ep.ocupacion,ep.updated_at) IS DISTINCT FROM
		      ROW(s.name,s.last_name,s.short_name,s.phone,s.email,s.age,s.company,s.dni,
		          s.birth_date,s.address,s.distrito,s.ocupacion,s.updated_at)`, accountID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE campaign_recipients cr SET jid=s.jid,name=s.name,phone=s.phone
		FROM contact_merge_routes s,campaigns ca
		WHERE cr.id=s.id AND cr.campaign_id=ca.id AND ca.account_id=$1
		  AND ROW(cr.jid,cr.name,cr.phone) IS DISTINCT FROM ROW(s.jid,s.name,s.phone)`, accountID)
	return err
}
