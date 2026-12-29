package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

var ErrMCPContactAccess = errors.New("Esta sesión no tiene permiso para la operación de Contactos.")
var ErrMCPContactRevision = errors.New("Los permisos de Contactos han cambiado. Vuelve a abrir la conexión.")

// A contacts-only session is never a WhatsApp grant, even for an older worker.
// Keep messaging queries on their original view. Only common OAuth operations
// and the connection dashboard should accept either kind of session.
const mcpActiveGrantsSQL = `(
    SELECT session_id,account_id,user_id,client_id,scope FROM mcp_active_chat_grants_v2
    UNION ALL
    SELECT s.id,c.account_id,s.user_id,c.id,s.scope
    FROM mcp_clients c JOIN mcp_sessions s ON s.client_id=c.id
    JOIN mcp_chat_account_admins a ON a.account_id=c.account_id AND a.user_id=s.user_id
    WHERE c.contacts_only AND s.scope='mcp:contacts' AND s.contact_revision=c.contact_revision
      AND cardinality(c.contact_tools)>0 AND c.status='active' AND s.status='active' AND s.expires_at>NOW()
)`

// A personal Dot grant always needs its own current event consent. A shared
// assistant, group mentions and notices cannot expose the contact directory.
const mcpContactProfileSQL = `(NOT c.events_replies_only AND (NOT c.events_enabled OR (
    c.sender_device_id IS NOT NULL AND NOT c.events_group_mentions AND cardinality(c.events_authorized_phones)=1
    AND NOT (c.notice_proactive OR c.notice_delegated OR c.notice_team))))`

// A null revision means no consent. A refresh cannot adopt the current policy.
// CASE keeps the optional event lookup off the authentication path for
// base sessions. A failed event lookup must not turn a valid reader into a 401.
const mcpContactConsentSQL = `CASE
    WHEN s.contact_revision IS DISTINCT FROM c.contact_revision OR cardinality(c.contact_tools)=0
         OR c.contacts_only <> (s.scope='mcp:contacts') THEN false
    WHEN NOT c.events_enabled THEN NOT c.events_replies_only
    WHEN ` + mcpContactProfileSQL + ` THEN EXISTS (
        SELECT FROM mcp_authorized_event_grants event_grant
        WHERE event_grant.account_id=c.account_id AND event_grant.client_id=c.id
          AND event_grant.user_id=s.user_id AND event_grant.session_id=s.id)
    ELSE false END`
const mcpContactToolsSQL = `CASE WHEN ` + mcpContactConsentSQL + ` THEN c.contact_tools ELSE '{}'::text[] END`

// RequireMCPContactTool rechecks all four principal IDs in the transaction
// doing the work. Write calls serialize with changes of authority or policy.
func RequireMCPContactTool(ctx context.Context, tx pgx.Tx, account, user, client, session uuid.UUID, tool string) error {
	if !domain.ValidMCPContactTool(tool) {
		return ErrMCPContactAccess
	}
	q := `SELECT c.events_enabled FROM mcp_clients c JOIN mcp_sessions s ON s.client_id=c.id
    JOIN mcp_chat_account_admins a ON a.account_id=c.account_id AND a.user_id=s.user_id
    WHERE c.account_id=$1 AND s.user_id=$2 AND c.id=$3 AND s.id=$4
      AND c.status='active' AND s.status='active' AND s.expires_at>NOW()
      AND (c.contacts_only OR EXISTS (SELECT FROM mcp_active_chat_grants_v2 g
          WHERE g.session_id=s.id AND g.client_id=c.id AND g.user_id=s.user_id AND g.account_id=c.account_id))
      AND $5::text=ANY(c.contact_tools) AND ` + mcpContactConsentSQL
	lock := false
	switch tool {
	case "search_contacts", "get_contact", "lookup_contacts", "list_contact_tags", "list_contact_observations", "get_contact_google_sync":
	default:
		lock = true
		q += " FOR SHARE OF c,s,a"
	}
	var dot bool
	err := tx.QueryRow(ctx, q, account, user, client, session, tool).Scan(&dot)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrMCPContactAccess
	}
	if err != nil {
		return err
	}
	return requireMCPContactEvent(ctx, tx, MCPChatActor{Account: account, User: user, Client: client, Session: session}, dot, lock)
}

// Fail closed for any new settings not explicitly available on this profile.
// Name and status patches need no new tool list.
func (s MCPClientSettings) contactsOnlySettings(sender *MCPSenderSelection) bool {
	return sender == nil && (s.ContactTools == nil || len(*s.ContactTools) != 0) &&
		s == (MCPClientSettings{ContactsOnly: s.ContactsOnly, ContactTools: s.ContactTools, ContactRevision: s.ContactRevision})
}

// Run after the event/profile settings, in the same transaction. Omitting
// contact_tools on PATCH must preserve the existing allowlist.
func setMCPContactToolsTx(ctx context.Context, tx pgx.Tx, account, client, user uuid.UUID, settings MCPClientSettings) error {
	if settings == (MCPClientSettings{}) {
		return nil
	}
	var tools []string
	if settings.ContactTools != nil {
		var err error
		tools, err = domain.NormalizeMCPContactTools(*settings.ContactTools)
		if err != nil {
			return err
		}
	}
	var profileOK bool
	if err := tx.QueryRow(ctx, `SELECT cardinality(COALESCE($3::text[],contact_tools))=0 OR
       `+mcpContactProfileSQL+`
       FROM mcp_clients c WHERE account_id=$1 AND id=$2 FOR UPDATE`, account, client, tools).Scan(&profileOK); err != nil {
		return err
	}
	if !profileOK {
		return domain.ErrMCPContactTools
	}
	if tools == nil {
		return nil
	}
	_, err := tx.Exec(ctx, `WITH changed AS (
        UPDATE mcp_clients SET contact_tools=$3::text[] WHERE account_id=$1 AND id=$2 AND contact_tools IS DISTINCT FROM $3::text[]
        RETURNING contact_tools,contact_revision)
        INSERT INTO mcp_audit_events(client_id,event_type,account_ids,metadata)
        SELECT $2,'contact_permissions_changed',ARRAY[$1::uuid::text],
          jsonb_build_object('actor_id',$4::uuid,'tools',contact_tools,'revision',contact_revision) FROM changed`, account, client, tools, user)
	return err
}
