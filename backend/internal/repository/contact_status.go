package repository

import (
	"context"
	"github.com/google/uuid"
)

// ContactStatusPeers never creates a chat or resolves a person from their
// display name or CRM phone. A PN/LID pair is valid only in the same
// authenticated generation as the chat's currently bound line.
func (r *ChatRepository) ContactStatusPeers(ctx context.Context, account, device uuid.UUID, fingerprint string, chats []uuid.UUID) (map[string]uuid.UUID, error) {
	if fingerprint == "" || len(chats) == 0 || len(chats) > 100 {
		return nil, ErrChatBindingChanged
	}
	rows, err := r.db.Query(ctx, `
 SELECT c.id,c.jid,COALESCE(a.pn_jid,''),COALESCE(a.lid_jid,'')
 FROM chats c
 JOIN devices d ON d.account_id=c.account_id AND d.id=c.device_id
 JOIN whatsapp_device_owner_epochs e ON e.account_id=d.account_id AND e.device_id=d.id
   AND e.ended_at IS NULL AND e.session_fingerprint=$3 AND e.owner_id=c.whatsapp_owner_id
 JOIN whatsapp_identity_scopes s ON s.account_id=d.account_id AND s.device_id=d.id
   AND s.session_fingerprint=e.session_fingerprint
 LEFT JOIN whatsapp_peer_identity_aliases a ON a.account_id=s.account_id AND a.device_id=s.device_id
   AND a.session_generation=s.session_generation AND (a.pn_jid=c.jid OR a.lid_jid=c.jid)
 WHERE c.account_id=$1 AND c.device_id=$2 AND c.id=ANY($4::uuid[]) AND c.canonical_chat_id IS NULL
   AND c.channel_key='whatsapp_web_owner:'||e.owner_id::text AND c.binding_state='verified_continuity'
   AND c.jid ~ '^[0-9]+@(s[.]whatsapp[.]net|lid)$'
   AND d.status='connected' AND d.receive_messages AND d.delete_operation_id IS NULL
   AND coalesce(nullif(d.provider,''),'whatsapp_web')='whatsapp_web'`, account, device, fingerprint, chats)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	peers := make(map[string]uuid.UUID)
	for rows.Next() {
		var chat uuid.UUID
		var jid, pn, lid string
		if err := rows.Scan(&chat, &jid, &pn, &lid); err != nil {
			return nil, err
		}
		for _, peer := range []string{jid, pn, lid} {
			if peer == "" {
				continue
			}
			if previous, ok := peers[peer]; ok && previous != chat {
				peers[peer] = uuid.Nil
				continue
			}
			peers[peer] = chat
		}
	}
	return peers, rows.Err()
}
