package repository

import (
	"context"
	"github.com/google/uuid"
)

// Resolve only facts for the exact authorized conversation and the live companion
// generation. A missing alias never inherits one learned on another account.
func (r *ChatRepository) MCPChatPeerPair(ctx context.Context, account, device, chat uuid.UUID, revision int64, approved, fingerprint string) (pn, lid string, err error) {
	err = r.db.QueryRow(ctx, `SELECT COALESCE(p.pn_jid,''),COALESCE(p.lid_jid,'')
	FROM chats c JOIN devices d ON d.id=c.device_id AND d.account_id=c.account_id AND d.delete_operation_id IS NULL
	LEFT JOIN whatsapp_identity_scopes s ON s.account_id=c.account_id AND s.device_id=c.device_id AND s.session_fingerprint=$6 AND s.session_generation>0
	LEFT JOIN whatsapp_peer_identity_aliases p ON p.account_id=s.account_id AND p.device_id=s.device_id AND p.session_generation=s.session_generation
	AND (p.pn_jid=c.jid OR p.lid_jid=c.jid)
	WHERE c.account_id=$1 AND c.device_id=$2 AND c.id=$3 AND c.binding_revision=$4 AND c.jid=$5 AND c.canonical_chat_id IS NULL AND c.channel_key=clarin_device_chat_channel(c.account_id,c.device_id)`,
		account, device, chat, revision, approved, fingerprint).Scan(&pn, &lid)
	return
}
