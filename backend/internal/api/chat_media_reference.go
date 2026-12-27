package api

import (
	"context"
	"encoding/json"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/storage"
)

// Reserved for checking a pre-existing catalog reference in the legacy proxy.
// Never expose untyped downloads on /chats/media.
const legacyChatMediaSlot = "legacy_attachment"

// The original image, GIF and video clients don't send a slot. A new slot
// must select exactly one reference, never a fallback to a different object.
func chatMediaSlot(c *fiber.Ctx) (string, bool) {
	query := c.Context().QueryArgs()
	slot, view := c.Query("slot"), c.Query("view")
	if len(query.PeekMulti("slot")) > 1 || len(query.PeekMulti("view")) > 1 {
		return "", false
	}
	switch slot {
	case "":
		return slot, !query.Has("slot") && (view == "" || view == "thumb" || view == "full" || view == "video")
	case "link_preview":
		return slot, view == "" || view == "thumb"
	case domain.MessageTypeAudio, domain.MessageTypeDocument, domain.MessageTypeSticker:
		return slot, view == ""
	default:
		return "", false
	}
}

// Resolve a retired message UUID to the visible message just as history does.
// Copy restrictions are cumulative, even if an earlier UUID was bookmarked.
// The search starts at one (account, local message ID) and visits only its
// indexed aliases, group state, asset and inventory. Never look up a WhatsApp
// provider ID without its exact chat, or accept a key supplied by the browser.
//
// Group edits are applied to messages transactionally, including edits that
// predate the original insert. If one snapshot was removed or is stale, don't
// revive the thumbnail from the other. Main attachments have a separate life.
const chatMediaLookup = `
SELECT c.jid, COALESCE(m.message_type,'text'),
       m.mcp_hide_after IS NULL AND NOT COALESCE(copies.expiring,false),
       CASE WHEN $3::text='link_preview' THEN m.link_preview->>'thumbnail_url' ELSE m.media_url END,
       CASE WHEN $3::text='link_preview' THEN m.body END,
       CASE WHEN $3::text='link_preview' THEN m.link_preview END,
       a.object_key
FROM messages m
JOIN chats source ON source.account_id=m.account_id AND source.id=m.chat_id
JOIN chats c ON c.account_id=m.account_id AND c.id=COALESCE(source.canonical_chat_id,source.id)
LEFT JOIN LATERAL (
 SELECT bool_or(replica.mcp_hide_after IS NOT NULL) expiring,
        bool_or(replica.is_revoked OR replica.is_view_once OR replica.mcp_hide_after<=now()
             OR ($3::text<>'link_preview' AND replica.media_deleted)
             OR COALESCE(peer.canonical_chat_id,peer.id)<>c.id
             OR peer.whatsapp_owner_id IS DISTINCT FROM c.whatsapp_owner_id
             OR (peer.jid LIKE '%@g.us' AND peer.jid<>c.jid)
             OR state.revoked) restricted
 FROM whatsapp_message_aliases alias
 JOIN messages replica ON replica.account_id=alias.account_id AND replica.id=alias.alias_message_id
 JOIN chats peer ON peer.account_id=replica.account_id AND peer.id=replica.chat_id
 LEFT JOIN chat_group_message_state state ON state.account_id=replica.account_id
      AND state.chat_id=replica.chat_id AND state.message_id=replica.message_id
 WHERE alias.account_id=m.account_id AND alias.canonical_message_id=m.id
) copies ON true
LEFT JOIN media_assets a ON a.account_id=m.account_id
 AND a.id=CASE WHEN $3::text='link_preview' THEN m.link_preview_media_asset_id ELSE m.media_asset_id END
 AND a.status='active'
LEFT JOIN storage_objects o ON o.account_id=a.account_id AND o.object_key=a.object_key
WHERE m.account_id=$1::uuid AND m.id=COALESCE((
 SELECT canonical_message_id FROM whatsapp_message_aliases
 WHERE account_id=$1::uuid AND alias_message_id=$2::uuid
), $2::uuid)
 AND c.canonical_chat_id IS NULL
 AND (source.id=c.id OR (source.whatsapp_owner_id=c.whatsapp_owner_id
      AND (source.jid=c.jid OR (source.jid NOT LIKE '%@g.us' AND c.jid NOT LIKE '%@g.us'))))
 AND NOT COALESCE(m.is_revoked,false) AND NOT COALESCE(m.is_view_once,false)
 AND (m.mcp_hide_after IS NULL OR m.mcp_hide_after>now())
 AND NOT COALESCE(copies.restricted,false)
 AND (o.object_key IS NULL OR o.status='active')
 AND CASE WHEN $3::text='link_preview' THEN
   a.content_hash='link_preview:'||left(split_part(a.object_key,'/',3),64) AND m.link_preview IS NOT NULL
 ELSE
   NOT COALESCE(m.media_deleted,false)
   AND (NULLIF(m.media_url,'') IS NOT NULL OR ($3::text='` + legacyChatMediaSlot + `' AND a.id IS NOT NULL))
   AND (m.media_asset_id IS NULL OR a.id IS NOT NULL)
   AND CASE WHEN $3::text='' THEN m.message_type IN ('image','video','gif')
            WHEN $3::text='` + legacyChatMediaSlot + `' THEN true
            ELSE m.message_type=$3::text END
 END
 AND NOT EXISTS (
   SELECT FROM chat_group_message_state g
   WHERE g.account_id=m.account_id AND g.chat_id IN (source.id,c.id) AND g.message_id=m.message_id
   AND (g.revoked OR ($3::text='link_preview' AND g.edited_body IS NOT NULL AND (
         g.edited_body IS DISTINCT FROM m.body
      OR g.edited_link_preview IS DISTINCT FROM m.link_preview
      OR g.edited_link_preview_media_asset_id IS DISTINCT FROM m.link_preview_media_asset_id)))
 )`

func (s *Server) resolveChatMedia(ctx context.Context, account, id uuid.UUID, slot string) (key string, cacheable, thumb bool, err error) {
	var jid, kind string
	var raw, body, assetKey *string
	var previewJSON []byte
	err = s.repos.DB().QueryRow(ctx, chatMediaLookup, account, id, slot).
		Scan(&jid, &kind, &cacheable, &raw, &body, &previewJSON, &assetKey)
	if err != nil {
		return "", false, false, err
	}
	if slot == legacyChatMediaSlot && assetKey != nil && (raw == nil || *raw == "") {
		path := storage.MediaProxyURL(*assetKey)
		raw = &path
	}
	if raw == nil || (domain.IsGroupJID(jid) && !s.pool.GroupsEnabledForAccount(account)) {
		return "", false, false, pgx.ErrNoRows
	}
	key, local := s.ordinaryObjectKeyFromURL(*raw)
	owner, ordinary := ordinaryMediaKeyAccount(key)
	if !local || !ordinary || owner != account || (assetKey != nil && *assetKey != key) {
		return "", false, false, pgx.ErrNoRows
	}
	if slot == "link_preview" {
		var preview domain.MessageLinkPreview
		if assetKey == nil || body == nil || !repository.ValidLinkPreviewObjectKey(account, key) ||
			json.Unmarshal(previewJSON, &preview) != nil || preview.Origin == "source" ||
			(preview.Origin != "" && domain.IsGroupJID(jid)) || domain.ValidatedMessagePreview(*body, preview) == nil {
			return "", false, false, pgx.ErrNoRows
		}
	} else if assetKey == nil {
		// Old messages may have only a URL. Resolve encoded and absolute local
		// paths in Go, then check that exact key using the inventory unique index.
		var retired bool
		err := s.repos.DB().QueryRow(ctx, `SELECT EXISTS (
 SELECT FROM storage_objects WHERE account_id=$1 AND object_key=$2 AND status<>'active')`, account, key).Scan(&retired)
		if err != nil {
			return "", false, false, err
		}
		if retired {
			return "", false, false, pgx.ErrNoRows
		}
	}
	return key, cacheable, slot == "" && kind == domain.MessageTypeImage, nil
}
