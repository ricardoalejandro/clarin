package api

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/service"
)

// Old clients have a file URL without a message UUID. Locate a few candidates
// via the existing message URL and asset indexes. Only a live relationship is
// proof of access. Never use this shortcut for inventory, retention or deletion.
const legacyChatCandidatesSQL = `
 SELECT m.id,false FROM messages m WHERE m.account_id=$1 AND m.media_url IS NOT NULL
 AND m.media_url<>'' AND m.media_url IN ($3::text,$4::text)
 AND NOT COALESCE(m.media_deleted,false) AND NOT COALESCE(m.is_revoked,false)
 UNION ALL
 SELECT m.id,false FROM media_assets a JOIN messages m ON m.account_id=a.account_id AND m.media_asset_id=a.id
 WHERE a.account_id=$1 AND a.object_key=$2 AND a.status='active' AND m.media_asset_id IS NOT NULL
 AND NOT COALESCE(m.media_deleted,false) AND NOT COALESCE(m.is_revoked,false)
 UNION ALL
 SELECT m.id,true FROM media_assets a JOIN messages m ON m.account_id=a.account_id AND m.link_preview_media_asset_id=a.id
 WHERE a.account_id=$1 AND a.object_key=$2 AND a.status='active' AND m.link_preview_media_asset_id IS NOT NULL
 AND NOT COALESCE(m.is_revoked,false)
 LIMIT 4`

func (s *Server) legacyChatKeyAllowed(ctx context.Context, claims *service.JWTClaims, key string) (bool, error) {
	if !storageSelfServiceHasPermission(claims, domain.PermChats) {
		return false, nil
	}
	account, valid := ordinaryMediaKeyAccount(key)
	if !valid || account != claims.AccountID {
		return false, nil
	}
	proxy := mediaProxyURLFromObjectKey(key)
	db := s.repos.DB()
	if strings.HasSuffix(strings.ToLower(key), ".webp") {
		var saved bool
		err := db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM saved_stickers WHERE account_id=$1 AND media_url IN ($2::text,$3::text))`, account, key, proxy).Scan(&saved)
		if err != nil || saved {
			return saved, err
		}
	}
	rows, err := db.Query(ctx, legacyChatCandidatesSQL, account, key, proxy, "/api/media/file/"+key)
	if err != nil {
		return false, err
	}
	type candidate struct {
		ID      uuid.UUID
		Preview bool
	}
	// Close the rows before resolving a message, including on single-connection pools.
	candidates, err := pgx.CollectRows(rows, pgx.RowToStructByPos[candidate])
	if err != nil {
		return false, err
	}
	for _, c := range candidates {
		if ok, err := s.currentChatReference(ctx, account, c.ID, c.Preview, key); ok || err != nil {
			return ok, err
		}
	}
	return false, nil
}

func (s *Server) currentChatReference(ctx context.Context, account, id uuid.UUID, preview bool, key string) (bool, error) {
	slot := legacyChatMediaSlot
	if preview {
		slot = "link_preview"
	}
	live, _, _, err := s.resolveChatMedia(ctx, account, id, slot)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil && live == key, err
}

// The general catalogue is deliberately conservative for retention. A chat
// snapshot that exists only for history must not override a live denial. Other
// legitimate uses of a shared file (for example a saved sticker) still count.
func (s *Server) legacyReadableReference(ctx context.Context, claims *service.JWTClaims, key string, refs []storageSelfServiceReference) (bool, error) {
	for _, ref := range refs {
		if ref.Origin != "chats" && storageSelfServiceCanRead(claims, []storageSelfServiceReference{ref}) {
			return true, nil
		}
	}
	if !storageSelfServiceHasPermission(claims, domain.PermChats) {
		return false, nil
	}
	for _, ref := range refs {
		if ref.Origin != "chats" {
			continue
		}
		raw, preview := strings.CutPrefix(ref.ID, "preview:")
		// edit-preview records describe retained snapshots, not a live message.
		// Effective group edits are projected to messages by the chat repository.
		id, err := uuid.Parse(raw)
		if err != nil {
			continue
		}
		if ok, err := s.currentChatReference(ctx, claims.AccountID, id, preview, key); ok || err != nil {
			return ok, err
		}
	}
	return false, nil
}
