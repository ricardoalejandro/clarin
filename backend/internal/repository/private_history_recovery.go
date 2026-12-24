package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// An edit or revoke for a verified private line must also reach a stanza
// present only on the retired source. Never follow loose contact/JID matches,
// another line's chat, group aliases or a conflicting provider ID.
const privateMutationScopeSQL = `(m.chat_id=$2 OR EXISTS(
 SELECT FROM chats root JOIN chats src ON src.account_id=root.account_id AND src.canonical_chat_id=root.id
 WHERE root.account_id=$1 AND root.id=$2 AND src.id=m.chat_id
 AND src.whatsapp_owner_id=root.whatsapp_owner_id AND src.channel_key='whatsapp_web'
 AND root.channel_key='whatsapp_web_owner:'||root.whatsapp_owner_id::text
 AND (root.jid LIKE '%@lid' OR root.jid LIKE '%@s.whatsapp.net')
 AND NOT EXISTS(SELECT FROM messages live WHERE live.account_id=m.account_id AND live.chat_id=root.id
    AND live.message_id=m.message_id AND NOT EXISTS (SELECT FROM whatsapp_message_aliases a
       WHERE a.account_id=m.account_id AND (a.alias_message_id,a.canonical_message_id)
          IN ((m.id,live.id),(live.id,m.id))))))`

const privateHistoryReviewSQL = `
-- Parameters are account, connected companion and current private root.
-- The same read-only query drives diagnosis and the locked decision.
WITH active AS (
 SELECT c.account_id,c.id,c.contact_id,c.jid,c.whatsapp_owner_id AS owner_id,
        c.channel_key,o.own_pn,o.own_lid,
        array_remove(ARRAY[c.jid::text,p.pn_jid,p.lid_jid],NULL) AS peer
 FROM chats c
 JOIN contacts ct ON ct.account_id=c.account_id AND ct.id=c.contact_id AND NOT ct.is_group
 JOIN devices d ON d.account_id=c.account_id AND d.id=c.device_id
 JOIN whatsapp_device_owner_epochs e ON e.account_id=d.account_id AND e.device_id=d.id
    AND e.ended_at IS NULL AND e.owner_id=c.whatsapp_owner_id AND e.session_fingerprint<>''
 JOIN whatsapp_conversation_owners o ON o.account_id=e.account_id AND o.id=e.owner_id
 JOIN whatsapp_identity_scopes s ON s.account_id=d.account_id AND s.device_id=d.id
    AND s.session_fingerprint=e.session_fingerprint
 LEFT JOIN whatsapp_peer_identity_aliases p ON p.account_id=s.account_id AND p.device_id=s.device_id
    AND p.session_generation=s.session_generation AND c.jid IN (p.pn_jid,p.lid_jid)
 WHERE c.account_id=$1 AND c.device_id=$2 AND c.id=$3 AND c.canonical_chat_id IS NULL
   AND c.binding_state='verified_continuity' AND c.channel_key='whatsapp_web_owner:'||o.id::text
   AND d.status='connected' AND d.receive_messages AND d.delete_operation_id IS NULL
   AND coalesce(nullif(d.provider,''),'whatsapp_web')='whatsapp_web'
   AND o.own_pn ~ '^[0-9]+@s[.]whatsapp[.]net$' AND o.own_lid ~ '^[0-9]+@lid$'
   AND c.jid ~ '^[0-9]+@(s[.]whatsapp[.]net|lid)$'
), candidate AS (
 SELECT a.*,h.id AS historical,h.canonical_chat_id,h.binding_state,
        count(*) OVER () AS candidates,
        EXISTS(SELECT FROM chats other WHERE other.account_id=a.account_id AND other.id<>a.id
               AND ((other.channel_key=a.channel_key AND other.jid=ANY(a.peer))
                    OR (other.canonical_chat_id=a.id AND other.id<>h.id))) AS divergent
 FROM active a JOIN chats h ON h.account_id=a.account_id AND h.contact_id=a.contact_id
    AND h.jid=ANY(a.peer) AND h.channel_key='whatsapp_web' AND h.device_id IS NULL
    AND (h.whatsapp_owner_id IS NULL OR h.whatsapp_owner_id=a.owner_id)
    AND (h.canonical_chat_id IS NULL OR h.canonical_chat_id=a.id)
), evidence AS (
 SELECT c.historical,h.device_id,h.message_id,h.is_from_me,h.quoted_message_id,h.quoted_is_from_me,
        (NOT h.is_from_me AND NOT h.is_read AND NOT coalesce(h.is_revoked,false)) AS unread,
        r.id IS NOT NULL AS shared,
        CASE WHEN h.is_from_me THEN ARRAY[c.own_pn,c.own_lid] ELSE c.peer END AS authors,
        regexp_replace(lower(trim(h.from_jid)),':[0-9]+@','@') AS author,
        regexp_replace(lower(trim(r.from_jid)),':[0-9]+@','@') AS current_author,
        -- A sender reconstructed by ParseWebMessage from the new session is
        -- not independent proof. An imported PN alone cannot identify a line.
        h.is_from_me AND (h.sender->>'origin' IN ('manual','quick_reply','whatsapp_external','mcp')
         OR regexp_replace(lower(trim(h.from_jid)),':[0-9]+@','@')=c.own_lid) AS own_source,
        EXISTS(SELECT FROM whatsapp_device_owner_epochs old
            WHERE old.account_id=c.account_id AND old.device_id=h.device_id
              AND old.owner_id=c.owner_id AND old.session_fingerprint<>''
              AND old.started_at<=h.created_at AND (old.ended_at IS NULL OR old.ended_at>h.created_at)) AS in_epoch,
        h.provider IS DISTINCT FROM 'whatsapp_web' OR h.is_from_me IS NULL OR btrim(h.message_id)=''
         OR EXISTS(SELECT FROM whatsapp_device_owner_epochs foreign_epoch
            WHERE foreign_epoch.account_id=c.account_id AND foreign_epoch.device_id=h.device_id
              AND foreign_epoch.owner_id<>c.owner_id AND foreign_epoch.started_at<=h.created_at
              AND (foreign_epoch.ended_at IS NULL OR foreign_epoch.ended_at>h.created_at))
         OR EXISTS(SELECT FROM chats other JOIN messages echo ON echo.account_id=other.account_id AND echo.chat_id=other.id
            WHERE other.account_id=c.account_id AND other.whatsapp_owner_id<>c.owner_id
              AND other.jid=ANY(c.peer) AND echo.message_id=h.message_id)
         OR (r.id IS NOT NULL AND (r.provider IS DISTINCT FROM 'whatsapp_web'
            OR r.is_from_me IS DISTINCT FROM h.is_from_me OR r.timestamp<>h.timestamp
            OR r.message_type IS DISTINCT FROM h.message_type
            OR (r.body IS DISTINCT FROM h.body AND NOT (coalesce(r.is_revoked,false) OR coalesce(h.is_revoked,false)))
            OR (r.quoted_message_id IS NOT NULL AND h.quoted_message_id IS NOT NULL
                AND r.quoted_message_id<>h.quoted_message_id))) AS incompatible
 FROM candidate c JOIN messages h ON h.account_id=c.account_id AND h.chat_id=c.historical
 LEFT JOIN messages r ON r.account_id=c.account_id AND r.chat_id=c.id AND r.message_id=h.message_id
), supported AS (
 SELECT e.*, (e.incompatible OR NOT coalesce(e.author=ANY(e.authors),false)
               OR (e.shared AND NOT coalesce(e.current_author=ANY(e.authors),false))
               OR (NOT e.in_epoch AND e.device_id IS NOT NULL)) AS conflict,
        e.shared OR e.in_epoch OR coalesce(e.own_source,false) AS proved
 FROM evidence e
), linked AS (
 -- Only an explicit reply edge to/from an independently proven outgoing
 -- message supports an otherwise unattributed incoming message.
 SELECT i.historical,i.message_id FROM supported i JOIN supported o ON o.historical=i.historical
    AND o.message_id=i.quoted_message_id AND i.quoted_is_from_me
 WHERE NOT i.is_from_me AND o.is_from_me AND o.proved
 UNION
 SELECT i.historical,i.message_id FROM supported o JOIN supported i ON i.historical=o.historical
    AND i.message_id=o.quoted_message_id AND NOT o.quoted_is_from_me
 WHERE NOT i.is_from_me AND o.is_from_me AND o.proved
), counts AS (
 SELECT s.historical,count(*) AS total,count(*) FILTER (WHERE s.shared) AS matched,
    count(*) FILTER (WHERE s.conflict) AS conflicts,
    count(*) FILTER (WHERE NOT s.proved AND l.message_id IS NULL) AS unresolved,
    count(*) FILTER (WHERE s.is_from_me AND s.proved) AS own,
    count(*) FILTER (WHERE s.unread) AS unread
 FROM supported s LEFT JOIN linked l ON l.historical=s.historical AND l.message_id=s.message_id
 GROUP BY s.historical
)
SELECT c.historical,CASE
 WHEN c.canonical_chat_id IS NOT NULL THEN 'linked'
 WHEN c.candidates<>1 OR c.divergent OR c.binding_state<>'pending' THEN 'ambiguous'
 WHEN n.total IS NULL THEN 'empty'
 WHEN n.conflicts>0 THEN 'conflict'
 WHEN n.matched=0 OR n.own=0 OR n.unresolved>0 THEN 'insufficient'
 ELSE 'verified' END AS decision,
 coalesce(n.total,0) AS total,coalesce(n.matched,0) AS matched,coalesce(n.conflicts,0) AS conflicts,
 coalesce(n.unresolved,0) AS unresolved,coalesce(n.unread,0) AS unread
FROM candidate c LEFT JOIN counts n ON n.historical=c.historical
ORDER BY c.historical
`

type privateHistoryReview struct {
	source                                        uuid.UUID
	decision                                      string
	total, matched, conflicts, unresolved, unread int
}

const privateHistoryCandidateFilter = ` WHERE c.account_id=$1 AND c.device_id=$2 AND c.canonical_chat_id IS NULL
   AND c.whatsapp_owner_id IS NOT NULL AND c.binding_state='verified_continuity'
   AND (c.jid LIKE '%@s.whatsapp.net' OR c.jid LIKE '%@lid')
   AND EXISTS(SELECT FROM chats h WHERE h.account_id=c.account_id AND h.contact_id=c.contact_id
     AND h.channel_key='whatsapp_web' AND h.device_id IS NULL AND h.whatsapp_owner_id IS NULL
     AND h.canonical_chat_id IS NULL AND h.binding_state='pending')`

// Only consider chats just visited by this history transfer. Never enumerate
// the account or perform one query per conversation on a large initial sync.
func (r *ChatRepository) PrivateHistoryCandidates(ctx context.Context, account, device uuid.UUID, seen []uuid.UUID) ([]uuid.UUID, error) {
	if len(seen) == 0 {
		return nil, nil
	}
	rows, err := r.db.Query(ctx, `SELECT c.id FROM chats c`+privateHistoryCandidateFilter+`
 AND c.id=ANY($3::uuid[]) ORDER BY c.id`, account, device, seen)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

func reviewPrivateHistory(ctx context.Context, tx pgx.Tx, account, device, chat uuid.UUID) (privateHistoryReview, error) {
	var v privateHistoryReview
	err := tx.QueryRow(ctx, privateHistoryReviewSQL, account, device, chat).
		Scan(&v.source, &v.decision, &v.total, &v.matched, &v.conflicts, &v.unresolved, &v.unread)
	if errors.Is(err, pgx.ErrNoRows) {
		return privateHistoryReview{decision: "no_candidate"}, nil
	}
	return v, err
}

// RecoverPrivateHistory is scoped to a private conversation actually seen in
// this device's history. No generic root ever receives a device or becomes a
// sender. All physical chat and message IDs, receipts and preferences survive.
func (r *ChatRepository) RecoverPrivateHistory(ctx context.Context, account, device, chat uuid.UUID, pn, lid string) (string, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	result, err := recoverPrivateHistoryTx(ctx, tx, account, device, chat, pn, lid)
	if err != nil || result != "recovered" {
		return result, err
	}
	return result, tx.Commit(ctx)
}

func recoverPrivateHistoryTx(ctx context.Context, tx pgx.Tx, account, device, chat uuid.UUID, pn, lid string) (string, error) {
	fp, _ := ctx.Value(companionSessionKey{}).(string)
	if fp == "" {
		return "", ErrWhatsAppIdentitySessionChanged
	}
	pn, lid = normalizeOwnJID(pn), normalizeOwnJID(lid)
	if pn == "" || lid == "" {
		return "insufficient", nil
	}
	var owner uuid.UUID
	var jid string
	err := tx.QueryRow(ctx, `SELECT o.id,c.jid FROM devices d
 JOIN whatsapp_device_owner_epochs e ON e.account_id=d.account_id AND e.device_id=d.id AND e.ended_at IS NULL
 JOIN whatsapp_conversation_owners o ON o.account_id=e.account_id AND o.id=e.owner_id
 JOIN chats c ON c.account_id=d.account_id AND c.device_id=d.id AND c.whatsapp_owner_id=o.id
 WHERE d.account_id=$1 AND d.id=$2 AND c.id=$3 AND c.canonical_chat_id IS NULL
 AND e.session_fingerprint=$4 AND o.own_pn=$5 AND o.own_lid=$6 AND d.delete_operation_id IS NULL
 FOR SHARE OF d,e`, account, device, chat, fp, pn, lid).Scan(&owner, &jid)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrWhatsAppIdentitySessionChanged
	}
	if err != nil {
		return "", err
	}
	peer, err := verifiedPrivatePeerTx(ctx, tx, account, device, jid)
	if err != nil {
		return "", err
	}
	if peer == nil {
		return "insufficient", nil
	}
	// Same row order as markConversationAsRead. A second run sees the result
	// under these locks, never an old decision made outside the transaction.
	if _, err = tx.Exec(ctx, `SELECT id FROM chats WHERE account_id=$1
 AND (id=$2 OR (channel_key='whatsapp_web' AND jid=ANY($3::text[]))) ORDER BY id FOR UPDATE`, account, chat, privatePeerAddresses(peer)); err != nil {
		return "", err
	}
	review, err := reviewPrivateHistory(ctx, tx, account, device, chat)
	if err != nil || review.decision != "verified" {
		return review.decision, err
	}
	var revision int64
	if err = tx.QueryRow(ctx, `UPDATE chats SET canonical_chat_id=$3,whatsapp_owner_id=$4,
 binding_state='verified_continuity',binding_revision=binding_revision+1,updated_at=now()
 WHERE account_id=$1 AND id=$2 AND canonical_chat_id IS NULL AND whatsapp_owner_id IS NULL
 AND channel_key='whatsapp_web' AND device_id IS NULL AND binding_state='pending'
 RETURNING binding_revision`, account, review.source, chat, owner).Scan(&revision); err != nil {
		return "", err
	}
	tag, err := tx.Exec(ctx, `UPDATE chats SET binding_revision=greatest(binding_revision+1,$5::bigint),
 state_version=state_version+1,updated_at=now() WHERE account_id=$1 AND id=$2 AND device_id=$3
 AND whatsapp_owner_id=$4 AND canonical_chat_id IS NULL AND binding_state='verified_continuity'`, account, chat, device, owner, revision)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() != 1 {
		return "", ErrChatBindingChanged
	}
	if err = ReconcileConversationMessageTx(ctx, tx, account, chat, ""); err != nil {
		return "", err
	}
	// Never publish a partially collapsed history if a concurrent update
	// invalidated an echo between the evidence scan and the alias insert.
	var collapsed int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM whatsapp_message_aliases a
 JOIN messages m ON m.account_id=a.account_id AND m.id=a.alias_message_id
 JOIN messages k ON k.account_id=a.account_id AND k.id=a.canonical_message_id
 WHERE a.account_id=$1 AND (m.chat_id,k.chat_id) IN (($2::uuid,$3::uuid),($3::uuid,$2::uuid))`,
		account, chat, review.source).Scan(&collapsed); err != nil {
		return "", err
	}
	if collapsed != review.matched {
		return "", ErrChatBindingChanged
	}
	return "recovered", nil
}

// The private route always keeps the verified live chat operational. Only
// collapse matching stanzas inside its already certified source. Prefer an
// unread copy, then an available attachment. Never flip an established alias
// when the user marks the conversation as read or a page is replayed.
const privateMessageDuplicatesSQL = `WITH copies AS (
 SELECT old.id AS historical,live.id AS current_id,
 CASE WHEN NOT old.is_from_me AND old.is_read IS DISTINCT FROM live.is_read THEN NOT old.is_read
      WHEN coalesce(old.media_deleted,false)<>coalesce(live.media_deleted,false) THEN coalesce(old.media_deleted,false)
      ELSE nullif(old.media_url,'') IS NOT NULL AND nullif(live.media_url,'') IS NULL END AS keep_old
 FROM chats c JOIN chats src ON src.account_id=c.account_id AND src.canonical_chat_id=c.id
    AND src.channel_key='whatsapp_web' AND src.whatsapp_owner_id=c.whatsapp_owner_id
 JOIN whatsapp_conversation_owners o ON o.account_id=c.account_id AND o.id=c.whatsapp_owner_id
 JOIN whatsapp_device_owner_epochs e ON e.account_id=c.account_id AND e.device_id=c.device_id
    AND e.owner_id=o.id AND e.ended_at IS NULL
 JOIN whatsapp_identity_scopes s ON s.account_id=e.account_id AND s.device_id=e.device_id
    AND s.session_fingerprint=e.session_fingerprint
 LEFT JOIN whatsapp_peer_identity_aliases p ON p.account_id=s.account_id AND p.device_id=s.device_id
    AND p.session_generation=s.session_generation AND c.jid IN (p.pn_jid,p.lid_jid)
 JOIN messages old ON old.account_id=src.account_id AND old.chat_id=src.id
 JOIN messages live ON live.account_id=c.account_id AND live.chat_id=c.id AND live.message_id=old.message_id
 WHERE c.account_id=$1 AND c.id=$2 AND c.channel_key='whatsapp_web_owner:'||c.whatsapp_owner_id::text
   AND ($3::text='' OR old.message_id=$3::text)
   AND live.provider='whatsapp_web' AND old.provider=live.provider AND old.is_from_me=live.is_from_me
   AND old.timestamp=live.timestamp AND old.message_type IS NOT DISTINCT FROM live.message_type
   AND (old.body IS NOT DISTINCT FROM live.body OR coalesce(old.is_revoked,false) OR coalesce(live.is_revoked,false))
   AND (old.quoted_message_id IS NULL OR live.quoted_message_id IS NULL OR old.quoted_message_id=live.quoted_message_id)
   AND regexp_replace(lower(trim(live.from_jid)),':[0-9]+@','@')=ANY(
     CASE WHEN live.is_from_me THEN ARRAY[o.own_pn,o.own_lid] ELSE ARRAY[c.jid::text,p.pn_jid,p.lid_jid] END)
   AND NOT EXISTS (SELECT FROM whatsapp_message_aliases prior WHERE prior.account_id=$1 AND prior.alias_message_id IN (old.id,live.id))
)
INSERT INTO whatsapp_message_aliases(account_id,alias_message_id,canonical_message_id)
 SELECT $1,CASE WHEN keep_old THEN current_id ELSE historical END,CASE WHEN keep_old THEN historical ELSE current_id END FROM copies`
