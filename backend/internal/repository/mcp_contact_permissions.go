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

// A null revision means no consent. A revision is copied only from a freshly
// consented authorization code. A refresh cannot copy the current client policy.
const mcpContactConsentSQL = `s.contact_revision = c.contact_revision AND NOT c.events_enabled
    AND NOT c.events_replies_only AND NOT c.send_only AND s.scope IN ('mcp:read','mcp:read mcp:send')`
const mcpContactToolsSQL = `CASE WHEN ` + mcpContactConsentSQL + ` THEN c.contact_tools ELSE '{}'::text[] END`

// RequireMCPContactTool rechecks all four principal IDs in the transaction
// doing the work. Write calls serialize with changes of authority or policy.
func RequireMCPContactTool(ctx context.Context, tx pgx.Tx, account, user, client, session uuid.UUID, tool string) error {
	if !domain.ValidMCPContactTool(tool) {
		return ErrMCPContactAccess
	}
	q := `SELECT true FROM mcp_active_chat_grants_v2 g
    JOIN mcp_clients c ON c.account_id=g.account_id AND c.id=g.client_id
    JOIN mcp_sessions s ON s.client_id=c.id AND s.id=g.session_id AND s.user_id=g.user_id
    WHERE g.account_id=$1 AND g.user_id=$2 AND g.client_id=$3 AND g.session_id=$4
      AND $5::text=ANY(c.contact_tools) AND ` + mcpContactConsentSQL
	switch tool {
	case "search_contacts", "get_contact", "lookup_contacts", "list_contact_tags", "list_contact_observations", "get_contact_google_sync":
	default:
		q += " FOR SHARE OF c,s,g"
	}
	var allowed bool
	err := tx.QueryRow(ctx, q, account, user, client, session, tool).Scan(&allowed)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrMCPContactAccess
	}
	return err
}

// Run after the event/profile settings, in the same transaction. Omitting
// contact_tools on PATCH must preserve the existing allowlist.
func setMCPContactToolsTx(ctx context.Context, tx pgx.Tx, account, client, user uuid.UUID, settings MCPClientSettings) error {
	if settings.ContactTools == nil && settings.EventsEnabled == nil && settings.SendOnly == nil {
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
       (NOT send_only AND NOT events_enabled AND NOT events_replies_only)
       FROM mcp_clients WHERE account_id=$1 AND id=$2 FOR UPDATE`, account, client, tools).Scan(&profileOK); err != nil {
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
