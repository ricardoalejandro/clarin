package repository

import (
	"context"

	"github.com/google/uuid"
)

// ClaimProductRelease arbitrates concurrent tabs and devices in PostgreSQL.
// The same person should see the public news once, even after switching accounts.
// Never update a user via a stale membership or move the cursor backwards.
func (r *UserRepository) ClaimProductRelease(ctx context.Context, accountID, userID uuid.UUID, release int64) (bool, error) {
	tag, err := r.db.Exec(ctx, `
		UPDATE users u SET seen_product_release=$3
		WHERE u.id=$2 AND u.is_active AND u.seen_product_release < $3
		  AND EXISTS (SELECT FROM user_accounts ua WHERE ua.account_id=$1 AND ua.user_id=u.id)
	`, accountID, userID, release)
	return tag.RowsAffected() == 1, err
}
