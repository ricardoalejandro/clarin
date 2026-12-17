package domain

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/google/uuid"
)

// DotConnectionRef matches a copied setup guide to a plugin even when its
// display name differs. Public routing hint only, never a credential or selector.
func DotConnectionRef(account, client uuid.UUID) string {
	if account == uuid.Nil || client == uuid.Nil {
		return ""
	}
	sum := sha256.Sum256([]byte("clarin/dot/connection/v1/" + account.String() + "/" + client.String()))
	return "dot-" + hex.EncodeToString(sum[:12])
}
