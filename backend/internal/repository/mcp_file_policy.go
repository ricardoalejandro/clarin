package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

var ErrMCPClientSettings = errors.New("Revisa el modo de descarga y la línea con permiso de envío.")

// Pointers distinguish unmodified settings on PATCH. With Origins, a pointer
// to a nil slice also permits restoring the installation defaults.
type MCPClientSettings struct {
	ContactsOnly           bool // Creation only. Switching profiles requires a separate connection.
	ContactTools           *[]string
	ContactRevision        *int64
	SendOnly               *bool
	Mode                   *string
	Origins                *[]string
	EventsEnabled          *bool
	EventsGroupMentions    *bool
	EventsAuthorizedPhone  *string
	EventsAuthorizedPhones *[]string
	EventsRevision         *int64
	NoticeRevision         *int64
	NoticeMembersRevision  *int64
	NoticeMembers          *[]domain.MCPNoticeMember
	NoticeConsent          *bool
	NoticeProactive        *bool
	NoticeDelegated        *bool
	NoticeTeam             *bool
}

func setMCPClientSettings(ctx context.Context, tx pgx.Tx, account, client, user uuid.UUID, wasSendOnly bool, s MCPClientSettings) error {
	if s == (MCPClientSettings{}) {
		return nil
	}
	if s.Mode != nil && *s.Mode != domain.MCPFileModeRestricted && *s.Mode != domain.MCPFileModeTrusted {
		return ErrMCPClientSettings
	}
	var origins []string
	var err error
	if s.Origins != nil {
		origins, err = domain.NormalizeMCPFileOrigins(*s.Origins)
		if err != nil {
			return err
		}
	}
	if err = setMCPEventSettingsTx(ctx, tx, account, client, user, s); err != nil {
		return err
	}
	var sendOnly bool
	err = tx.QueryRow(ctx, `UPDATE mcp_clients SET send_only=COALESCE($3::boolean,send_only),file_download_mode=COALESCE($4::text,file_download_mode),
	 file_origins=CASE WHEN $5::boolean THEN $6::text[] ELSE file_origins END,updated_at=NOW()
	 WHERE account_id=$1 AND id=$2 AND (NOT COALESCE($3::boolean,send_only) OR sender_device_id IS NOT NULL) RETURNING send_only`,
		account, client, s.SendOnly, s.Mode, s.Origins != nil, origins).Scan(&sendOnly)
	if errors.Is(mcpMapEventConstraint(err), ErrMCPEventSender) {
		return ErrMCPEventSharedProfile
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrMCPClientSettings
	}
	if err != nil {
		return err
	}
	if err = setMCPContactToolsTx(ctx, tx, account, client, user, s); err != nil {
		return err
	}
	if sendOnly && !wasSendOnly {
		// A mixed grant may lose read. A read-only grant must never gain send,
		// nor revive when the administrator later expands permissions.
		for _, q := range []string{
			`UPDATE mcp_oauth_codes SET consumed_at=NOW() WHERE client_id=$1 AND consumed_at IS NULL AND scope IN ('mcp:read','mcp:read mcp:send')`,
			`UPDATE mcp_sessions SET status='closed',disconnected_at=NOW() WHERE client_id=$1 AND status='active' AND scope='mcp:read'`,
			`UPDATE mcp_oauth_tokens SET scope='mcp:send' WHERE client_id=$1 AND scope='mcp:read mcp:send'`,
			`UPDATE mcp_oauth_refresh_tokens SET scope='mcp:send' WHERE client_id=$1 AND scope='mcp:read mcp:send'`,
			`UPDATE mcp_sessions SET scope='mcp:send' WHERE client_id=$1 AND scope='mcp:read mcp:send'`,
		} {
			if _, err = tx.Exec(ctx, q, client); err != nil {
				return err
			}
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO mcp_audit_events(client_id,event_type,account_ids,metadata)
	 SELECT id,'client_policy_configured',ARRAY[account_id::text],jsonb_build_object('actor_id',$3::uuid,'send_only',send_only,'file_download_mode',file_download_mode,'file_origin_count',cardinality(file_origins))
	 FROM mcp_clients WHERE account_id=$1 AND id=$2`, account, client, user)
	return err
}

func (r *MCPRepository) ChatFilePolicy(ctx context.Context, actor MCPChatActor) (domain.MCPFilePolicy, error) {
	var policy domain.MCPFilePolicy
	err := r.db.QueryRow(ctx, `SELECT c.file_download_mode,c.file_origins FROM mcp_clients c
	 JOIN mcp_active_chat_grants_v2 g ON g.account_id=c.account_id AND g.client_id=c.id
	 JOIN mcp_verified_chat_lines v ON v.account_id=c.account_id AND v.device_id=c.sender_device_id AND v.epoch_id=c.sender_epoch_id AND v.owner_id=c.sender_owner_id AND v.phone=c.sender_phone
	 WHERE c.account_id=$1 AND c.id=$2 AND g.user_id=$3 AND g.session_id=$4 AND 'mcp:send'=ANY(string_to_array(g.scope,' ')) AND v.device_status='connected'`,
		actor.Account, actor.Client, actor.User, actor.Session).Scan(&policy.Mode, &policy.Origins)
	return policy, err
}
