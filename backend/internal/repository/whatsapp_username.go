package repository

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

// The lateral lookup is bounded by two primary keys per chat. A flat join
// on both addresses can scan all identity facts for every visible row.
// Read only the current device generation. A newer explicit deletion ("")
// wins over older facts. Do not turn a typed username into an identity alias.
const usernameFactSQL = `
 JOIN whatsapp_identity_scopes ws ON ws.account_id=wc.account_id AND ws.device_id=wc.device_id AND ws.session_fingerprint<>''
 LEFT JOIN whatsapp_peer_identity_aliases wa ON wa.account_id=ws.account_id AND wa.device_id=ws.device_id AND wa.session_generation=ws.session_generation AND wa.pn_jid=wc.jid
 JOIN LATERAL (
   SELECT f.value, f.jid, f.observed_at, f.received_at FROM whatsapp_peer_identity_fields f
   WHERE f.account_id=wc.account_id AND f.device_id=wc.device_id AND f.session_generation=ws.session_generation
   AND f.jid=ANY(ARRAY[wc.jid::text,wa.lid_jid]) AND f.field='username'
   LIMIT 2
 ) wf ON TRUE `

const latestUsernameSQL = ` ORDER BY wf.observed_at DESC NULLS LAST,wf.received_at DESC, wf.jid LIMIT 1),'')`
const contactObservedUsernameSQL = `COALESCE((SELECT ltrim(wf.value,'@') FROM chats wc ` + usernameFactSQL + `
 WHERE wc.account_id=c.account_id AND wc.contact_id=c.id ` + latestUsernameSQL
const chatObservedUsernameSQL = `COALESCE((SELECT ltrim(wf.value,'@') FROM chats wc ` + usernameFactSQL + `
 WHERE wc.account_id=c.account_id AND wc.id=c.id ` + latestUsernameSQL

// Only explicit @ queries take this additional path. Escape literal underscores.
func UsernameSearchPrefix(input string) string {
	input = strings.TrimSpace(input)
	if !strings.HasPrefix(input, "@") || len(input) < 2 || len(input) > 36 {
		return ""
	}
	for _, ch := range input[1:] {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '_' || ch == '.') {
			return ""
		}
	}
	return strings.ReplaceAll(strings.ToLower(input[1:]), "_", `\_`) + "%"
}

func usernameSearchClause(input string, idx int, chat bool) (string, string) {
	prefix := UsernameSearchPrefix(input)
	if prefix == "" {
		return "", ""
	}
	param := fmt.Sprintf("$%d", idx)
	column := "id"
	if chat {
		column = "c.contact_id"
	}
	// Identify candidates once for the whole account. Recheck the current
	// observation only for matching contacts to honor deletions and renames.
	return " OR " + column + ` IN (
 WITH matching AS MATERIALIZED (
 SELECT f.device_id,f.jid,s.session_generation FROM whatsapp_peer_identity_fields f
 JOIN whatsapp_identity_scopes s ON s.account_id=f.account_id AND s.device_id=f.device_id AND s.session_generation=f.session_generation
 WHERE f.account_id=$1 AND s.session_fingerprint<>'' AND f.field='username' AND lower(ltrim(f.value,'@')) LIKE ` + param + `
 ), addresses AS (
 SELECT device_id,jid FROM matching
 UNION ALL
 SELECT a.device_id,a.pn_jid FROM matching m JOIN whatsapp_peer_identity_aliases a
 ON a.account_id=$1 AND a.device_id=m.device_id AND a.session_generation=m.session_generation AND a.lid_jid=m.jid
 )
 SELECT c.id FROM contacts c WHERE c.account_id=$1 AND lower(c.whatsapp_username) LIKE ` + param + `
 UNION ALL
 SELECT c.id FROM addresses a JOIN chats ch ON ch.account_id=$1 AND ch.device_id=a.device_id AND ch.jid=a.jid
 JOIN contacts c ON c.account_id=ch.account_id AND c.id=ch.contact_id
 WHERE lower(` + contactObservedUsernameSQL + `) LIKE ` + param + `)`, prefix
}

// CRM boards load the entire page in one batch independent of the stage count.
func (r *ContactProfileRepository) LoadUsernames(ctx context.Context, account uuid.UUID, targets map[uuid.UUID][]*domain.WhatsAppHandle) error {
	if len(targets) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(targets))
	for id := range targets {
		ids = append(ids, id)
	}
	rows, err := r.db.Query(ctx, `SELECT c.id,coalesce(c.whatsapp_username,''),`+contactObservedUsernameSQL+` FROM contacts c WHERE c.account_id=$1 AND c.id=ANY($2::uuid[])`, account, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var fields domain.WhatsAppHandle
		if err := rows.Scan(&id, &fields.WhatsAppUsername, &fields.ObservedUsername); err != nil {
			return err
		}
		for _, target := range targets[id] {
			*target = fields
		}
	}
	return rows.Err()
}

// CRMUsernamePredicate is added to an existing scoped Lead or participant
// search only for an explicit @ prefix. Reuse its existing %term% parameter
// as literal text, including the underscores in a handle.
func CRMUsernamePredicate(search, original string, arg int, participant bool) string {
	if UsernameSearchPrefix(search) == "" {
		return original
	}
	alias := "c"
	if participant {
		alias = "contact"
	}
	prefix := fmt.Sprintf("trim(both '%%' from $%d::text)", arg)
	observed := contactObservedUsernameSQL
	if participant {
		observed = `(SELECT ` + contactObservedUsernameSQL + ` FROM contacts c WHERE c.account_id=contact.account_id AND c.id=contact.id)`
	}
	return "(" + original + " OR starts_with(lower('@'||" + alias + ".whatsapp_username)," + prefix + ") OR starts_with(lower('@'||" + observed + ")," + prefix + "))"
}
