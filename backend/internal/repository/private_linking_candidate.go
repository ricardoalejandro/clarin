package repository

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// PrivateLinkingCandidate returns a PN JID to ask WhatsApp about, never a
// routing decision. A CRM alias may outlive a companion or a reassignment.
// Only a fresh provider observation on this line can establish the pair.
func (r *ChatRepository) PrivateLinkingCandidate(ctx context.Context, accountID, deviceID uuid.UUID, fingerprint, lid string) (string, error) {
	if accountID == uuid.Nil || deviceID == uuid.Nil || fingerprint == "" || len(fingerprint) > 256 {
		return "", ErrWhatsAppIdentitySessionChanged
	}
	if session, ok := ctx.Value(companionSessionKey{}).(string); ok && session != fingerprint {
		return "", ErrWhatsAppIdentitySessionChanged
	}
	if !strings.HasSuffix(lid, "@lid") || !peerIdentityAddress.MatchString(lid) {
		return "", nil
	}

	// The scope is mandatory, the hint optional. Check both in one snapshot.
	// contact_aliases is unique on (account_id, alias_type, normalized_value).
	var pn string
	err := r.db.QueryRow(ctx, privateLinkingCandidateSQL, accountID, deviceID, fingerprint, int64(0), lid).Scan(&pn)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrWhatsAppIdentitySessionChanged
	}
	return pn, err
}

const privateLinkingCandidateSQL = `WITH scope AS (` + currentTransportScope + `),
 candidate AS MATERIALIZED (
   SELECT c.account_id,c.id,c.jid AS pn,split_part(c.jid,'@',1) AS phone
   FROM contact_aliases a JOIN contacts c ON c.account_id=a.account_id AND c.id=a.contact_id
   WHERE a.account_id=$1 AND a.alias_type='jid' AND a.normalized_value=$5::text
     AND NOT c.is_group AND NOT c.do_not_contact
     AND c.jid ~ '^[1-9][0-9]{6,14}@s[.]whatsapp[.]net$'
     AND clarin_peer_lookup_phone(c.phone)=split_part(c.jid,'@',1)
 )
 SELECT COALESCE((
   SELECT c.pn FROM candidate c
   WHERE c.account_id=s.account_id AND c.pn IS DISTINCT FROM own.own_pn AND $5::text IS DISTINCT FROM own.own_lid
   AND NOT EXISTS (
     SELECT FROM chats ch WHERE ch.account_id=c.account_id AND ch.channel_key='whatsapp_web_owner:'||e.owner_id::text
       AND ch.jid IN ($5::text,c.pn)
       AND (ch.jid=$5::text OR ch.contact_id IS DISTINCT FROM c.id OR ch.device_id IS DISTINCT FROM s.device_id
            OR ch.canonical_chat_id IS NOT NULL OR ch.binding_state<>'verified_continuity')
   )
   AND NOT EXISTS (
     SELECT FROM whatsapp_peer_identity_aliases a WHERE a.account_id=s.account_id AND a.device_id=s.device_id
       AND a.session_generation=s.session_generation AND (a.lid_jid=$5::text OR a.pn_jid=c.pn)
   )
   AND NOT EXISTS (
     SELECT FROM whatsapp_transport_pairs t WHERE t.account_id=s.account_id AND t.device_id=s.device_id
       AND t.session_generation=s.session_generation AND (t.lid_jid=$5::text OR t.pn_jid=c.pn)
   )
   AND NOT EXISTS (
     SELECT FROM contacts other WHERE other.account_id=c.account_id AND other.id<>c.id
       AND (lower(btrim(other.jid)) IN ($5::text,c.pn) OR clarin_peer_lookup_phone(other.phone)=c.phone)
   )
   AND NOT EXISTS (
     SELECT FROM contact_phones p JOIN contacts other ON other.id=p.contact_id
     WHERE other.account_id=c.account_id AND other.id<>c.id AND clarin_peer_lookup_phone(p.phone)=c.phone
   )
   AND NOT EXISTS (
     SELECT FROM contact_aliases a WHERE a.account_id=c.account_id AND a.contact_id<>c.id
       AND ((a.alias_type='jid' AND a.normalized_value=c.pn) OR (a.alias_type='phone' AND a.normalized_value=c.phone))
   )
   AND NOT EXISTS (
     SELECT FROM contact_review_decisions d WHERE d.account_id=c.account_id AND d.decision='conflict'
       AND (d.first_id=c.id OR d.second_id=c.id)
   )
   AND NOT EXISTS (
     SELECT FROM contact_suppressions b WHERE b.account_id=c.account_id AND b.active
       AND (b.contact_id=c.id OR b.normalized_value IN ($5::text,c.pn,c.phone)
         OR (b.identity_type='phone' AND clarin_peer_lookup_phone(b.normalized_value)=c.phone))
   )
   AND NOT EXISTS (
     SELECT FROM leads l WHERE l.account_id=c.account_id AND l.is_blocked
       AND (l.contact_id=c.id OR l.jid IN ($5::text,c.pn))
   )
 ),'')
 FROM scope s JOIN whatsapp_device_owner_epochs e ON e.account_id=s.account_id AND e.device_id=s.device_id
   AND e.ended_at IS NULL AND e.session_fingerprint=$3::text
 JOIN whatsapp_conversation_owners own ON own.account_id=e.account_id AND own.id=e.owner_id`
