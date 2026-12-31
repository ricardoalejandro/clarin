package repository

import (
	"context"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

// A username isn't a delivery address. Accept only the hidden JID supplied
// by the current QR session, and only on an explicitly opted-in publication.
// Never compare its digits with phones. If a phone exception could apply,
// keep the conversation manual until WhatsApp verifies the PN.
var privateAIPeer = regexp.MustCompile(`^[1-9][0-9]{0,31}@lid$`)

const aiBotAudienceSQL = `(
   (c.jid ~ '^[1-9][0-9]{6,14}@s[.]whatsapp[.]net$' AND c.jid<>p.line_phone||'@s.whatsapp.net'
     AND (p.audience='all' OR split_part(c.jid,'@',1)=ANY(p.pilot_phones)))
   OR (p.provider='whatsapp_web' AND p.audience='all' AND p.allow_private_ids
     AND c.device_id=p.device_id AND c.jid ~ '^[1-9][0-9]{0,31}@lid$' AND c.binding_state='verified_continuity'
     AND EXISTS(SELECT FROM whatsapp_identity_scopes s
       JOIN whatsapp_conversation_owners o ON o.account_id=s.account_id AND o.id=c.whatsapp_owner_id
       WHERE s.account_id=c.account_id AND s.device_id=c.device_id AND s.session_fingerprint=p.line_generation
         AND o.own_pn=p.line_phone||'@s.whatsapp.net' AND nullif(o.own_lid,'') IS NOT NULL AND o.own_lid<>c.jid
         AND NOT EXISTS (SELECT FROM whatsapp_transport_pairs t WHERE t.account_id=s.account_id
           AND t.device_id=s.device_id AND t.session_generation=s.session_generation AND t.lid_jid=c.jid))
     AND NOT EXISTS (SELECT FROM ai_agent_exclusions x WHERE x.account_id=p.account_id AND x.bot_id=p.bot_id AND x.blocked))
   )`

// isOutboundSuppressed expands legacy digits for phone-based channels. An
// opaque JID must not take that path, even if it looks like a valid mobile.
func aiRecipientSuppressed(ctx context.Context, q contactIdentityQuerier, account uuid.UUID, jid string) (bool, error) {
	if !strings.HasSuffix(jid, "@lid") {
		return isOutboundSuppressed(ctx, q, account, []string{jid})
	}
	if !privateAIPeer.MatchString(jid) {
		return true, nil
	}
	var blocked bool
	err := q.QueryRow(ctx, `SELECT EXISTS (
		SELECT FROM contact_suppressions s WHERE s.account_id=$1 AND s.active AND s.normalized_value=$2
		UNION ALL
		SELECT FROM contacts ct WHERE ct.account_id=$1 AND ct.do_not_contact AND (ct.jid=$2 OR EXISTS(
			SELECT FROM contact_aliases a WHERE a.account_id=$1 AND a.contact_id=ct.id AND a.alias_type='jid' AND a.normalized_value=$2))
	)`, account, jid).Scan(&blocked)
	return blocked, err
}
