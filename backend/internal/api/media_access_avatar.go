package api

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/service"
)

// Older WhatsApp photos are ordinary files linked by contacts.avatar_url.
// Check that live relationship without searching every message in the account.
// The path only selects this optimization. A miss (including URL variants)
// still needs the ordinary authorization checks for all other references.
const ordinaryContactAvatarSQL = `
	SELECT ma.object_key
	FROM media_assets ma
	JOIN contacts c ON c.account_id=ma.account_id AND c.avatar_media_asset_id=ma.id
	WHERE ma.account_id=$1::uuid AND ma.object_key=$2::text AND ma.status='active'
	UNION ALL
	SELECT c.avatar_url
	FROM contacts c
	WHERE c.account_id=$1::uuid AND c.avatar_url IN ($2::text,$3::text)
	LIMIT 1`

func ordinaryContactAvatarAllowed(ctx context.Context, q storageSelfServiceQuerier, claims *service.JWTClaims, key string) (bool, error) {
	if !storageSelfServiceHasPermission(claims, storageSelfServiceOriginPermission("contacts")) ||
		!strings.HasPrefix(key, claims.AccountID.String()+"/avatars/") {
		return false, nil
	}
	var value string
	err := q.QueryRow(ctx, ordinaryContactAvatarSQL, claims.AccountID, key, mediaProxyURLFromObjectKey(key)).Scan(&value)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// Keep the same canonical key proof as the full catalog. A retention-only
	// match (e.g. an external URL containing the key) grants no access.
	return storageSelfServiceReferenceValues(claims.AccountID, value)[key], nil
}
