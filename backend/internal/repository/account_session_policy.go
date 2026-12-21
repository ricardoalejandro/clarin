package repository

import (
	"context"

	"github.com/google/uuid"
)

// Keep the seven-day compatible column authoritative for disabled or short
// policies. Older binaries can safely read a shorter cap after rollback.
const trustedSessionIdleSQL = `CASE WHEN a.trusted_session_idle_timeout_minutes = 10080
	THEN a.trusted_session_extended_idle_minutes ELSE a.trusted_session_idle_timeout_minutes END`

func (r *AccountRepository) SessionPolicy(ctx context.Context, id uuid.UUID) (shared, trusted int, err error) {
	err = r.db.QueryRow(ctx, `SELECT session_idle_timeout_minutes, `+trustedSessionIdleSQL+`
		FROM accounts a WHERE id=$1 AND is_active`, id).Scan(&shared, &trusted)
	return
}

func (r *AccountRepository) UpdateSessionPolicy(ctx context.Context, id, actorID uuid.UUID, minutes int, trusted *int) (int, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	var previous, previousTrusted int
	if err := tx.QueryRow(ctx, `SELECT session_idle_timeout_minutes, `+trustedSessionIdleSQL+` FROM accounts a WHERE id=$1 FOR UPDATE`, id).Scan(&previous, &previousTrusted); err != nil {
		return 0, err
	}
	// Older clients update only the shared policy. Preserve the locked value.
	next := previousTrusted
	if trusted != nil {
		next = *trusted
	}
	if previous == minutes && previousTrusted == next {
		return next, tx.Commit(ctx)
	}
	if _, err := tx.Exec(ctx, `UPDATE accounts SET session_idle_timeout_minutes=$2, trusted_session_idle_timeout_minutes=LEAST($3::integer,10080),
		trusted_session_extended_idle_minutes=GREATEST($3::integer,10080), updated_at=NOW() WHERE id=$1`, id, minutes, next); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO security_events (type, account_id, user_id, metadata)
		VALUES ('account_session_policy_changed', $1, $2,
			jsonb_build_object('previous_idle_timeout_minutes', $3::integer, 'idle_timeout_minutes', $4::integer,
				'previous_trusted_idle_timeout_minutes', $5::integer, 'trusted_idle_timeout_minutes', $6::integer))
	`, id, actorID, previous, minutes, previousTrusted, next); err != nil {
		return 0, err
	}
	return next, tx.Commit(ctx)
}
