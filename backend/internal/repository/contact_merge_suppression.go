package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Run after the final phone edit. A restriction on any selected identity
// covers all addresses of the combined contact. Opt-ins remain phone-specific.
func mergeContactSuppressions(ctx context.Context, tx pgx.Tx, accountID, keepID uuid.UUID) error {
	if err := restoreContactMergeSnapshots(ctx, tx, accountID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		WITH phones AS (
			SELECT phone FROM contacts WHERE account_id=$1 AND id=$2
			UNION SELECT cp.phone FROM contact_phones cp JOIN contacts c ON c.id=cp.contact_id WHERE c.account_id=$1 AND c.id=$2
			UNION SELECT alias_value FROM contact_aliases WHERE account_id=$1 AND contact_id=$2 AND alias_type='phone'
		), ids(kind,val) AS (
			SELECT 'phone',regexp_replace(phone,'[^0-9]','','g') FROM phones WHERE phone NOT LIKE '%@%'
			UNION SELECT 'phone',clarin_peer_lookup_phone(phone) FROM phones WHERE phone NOT LIKE '%@%'
			UNION SELECT 'jid',lower(btrim(jid)) FROM contacts WHERE account_id=$1 AND id=$2
			UNION SELECT 'jid',lower(btrim(jid)) FROM chats WHERE account_id=$1 AND contact_id=$2
			UNION SELECT 'jid',lower(btrim(jid)) FROM leads WHERE account_id=$1 AND contact_id=$2
			UNION SELECT alias_type,normalized_value FROM contact_aliases WHERE account_id=$1 AND contact_id=$2 AND alias_type IN ('phone','jid')
		), prior AS (
			SELECT cs.created_at,cs.created_by,cs.reason FROM contact_suppressions cs
			WHERE cs.account_id=$1 AND cs.active AND (cs.contact_id=$2 OR EXISTS (
				SELECT FROM ids WHERE ids.kind=cs.identity_type AND ids.val=cs.normalized_value
			)) ORDER BY cs.updated_at DESC,cs.id LIMIT 1
		), blocked AS (
			UPDATE contacts c SET do_not_contact=TRUE,
				do_not_contact_at=COALESCE(c.do_not_contact_at,(SELECT created_at FROM prior),NOW()),
				do_not_contact_by=COALESCE(c.do_not_contact_by,(SELECT created_by FROM prior)),
				do_not_contact_reason=COALESCE(NULLIF(c.do_not_contact_reason,''),(SELECT reason FROM prior),'')
			WHERE c.account_id=$1 AND c.id=$2 AND (c.do_not_contact OR EXISTS(SELECT FROM prior))
			RETURNING c.do_not_contact_reason,c.do_not_contact_by
		)
		INSERT INTO contact_suppressions(account_id,contact_id,identity_type,normalized_value,reason,created_by)
		SELECT $1,$2,ids.kind,ids.val,b.do_not_contact_reason,b.do_not_contact_by
		FROM blocked b CROSS JOIN ids WHERE btrim(ids.val)<>''
		ON CONFLICT(account_id,identity_type,normalized_value) DO UPDATE SET
			contact_id=EXCLUDED.contact_id,active=TRUE,updated_at=NOW(),released_at=NULL,released_by=NULL,
			reason=CASE WHEN contact_suppressions.active THEN contact_suppressions.reason ELSE EXCLUDED.reason END,
			created_by=CASE WHEN contact_suppressions.active THEN contact_suppressions.created_by ELSE EXCLUDED.created_by END
		WHERE contact_suppressions.contact_id IS NULL OR contact_suppressions.contact_id=EXCLUDED.contact_id
	`, accountID, keepID)
	return err
}
