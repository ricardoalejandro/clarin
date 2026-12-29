package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
)

type MCPRepository struct {
	db          *pgxpool.Pool
	eventsReady <-chan struct{}
}

func (r *MCPRepository) EventDeliveriesReady() <-chan struct{} { return r.eventsReady }

func (r *MCPRepository) IsMessagingAdmin(ctx context.Context, account, user uuid.UUID) (bool, error) {
	var ok bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM mcp_chat_account_admins WHERE account_id=$1 AND user_id=$2)`, account, user).Scan(&ok)
	return ok, err
}

// Each admin query aliases mcp_clients as c. Resolve the connection-local
// labels in one query without exposing phone numbers to MCP tools.
const mcpNoticeMembersSQL = `COALESCE((SELECT jsonb_agg(jsonb_build_object('name',nm.name,'phone',nm.phone,'email',nm.email) ORDER BY nm.phone COLLATE "C")
	FROM mcp_notice_members nm WHERE nm.account_id=c.account_id AND nm.client_id=c.id),'[]'::jsonb)`

const mcpClientColumns = `id,name,account_id,sender_device_id,sender_epoch_id,COALESCE(sender_phone,'') AS sender_phone,sender_revision,
	COALESCE(sender_device_id,read_device_id) AS line_device_id,COALESCE(sender_epoch_id,read_epoch_id) AS line_epoch_id,COALESCE(sender_phone,read_phone,'') AS line_phone,
	status,oauth_redirect_uri,created_at,last_seen_at,send_only,file_download_mode,file_origins,
	events_enabled,events_group_mentions,events_authorized_phones,events_revision,events_replies_only,
	contacts_only,contact_tools,contact_revision,notice_proactive,notice_delegated,notice_team,notice_revision,notice_members_revision,` + mcpNoticeMembersSQL + ` AS notice_members`

const mcpClientFields = mcpClientColumns + `,mcp_event_client_status(id)`

func scanMCPClient(row pgx.Row) (*domain.MCPClient, error) {
	return scanMCPClientWithCheck(row, nil)
}

func scanMCPClientWithCheck(row pgx.Row, check *mcpConnectionEvidence) (*domain.MCPClient, error) {
	var c domain.MCPClient
	fields := []any{&c.ID, &c.Name, &c.AccountID, &c.SenderDeviceID, &c.SenderEpochID, &c.SenderPhone, &c.SenderRevision,
		&c.LineDeviceID, &c.LineEpochID, &c.LinePhone, &c.Status, &c.OAuthRedirectURI, &c.CreatedAt, &c.LastSeenAt,
		&c.SendOnly, &c.Mode, &c.Origins, &c.EventsEnabled, &c.EventsGroupMentions, &c.EventsAuthorizedPhones, &c.EventsRevision, &c.EventsRepliesOnly,
		&c.ContactsOnly, &c.ContactTools, &c.ContactRevision, &c.NoticeProactive, &c.NoticeDelegated, &c.NoticeTeam, &c.NoticeRevision, &c.NoticeMembersRevision, &c.NoticeMembers}
	if check == nil {
		fields = append(fields, &c.EventsStatus)
	} else {
		fields = append(fields, &c.ChatGPTConnected, &c.ContactsConnected, &check.checkedAt, &check.lineIssue, &check.permission,
			&check.revision, &check.status, &check.authorized, &check.online, &check.expiresAt, &check.lastDeliveredAt, &check.deliveryError)
	}
	err := row.Scan(fields...)
	if err == nil && check != nil {
		check.apply(&c)
	}
	if len(c.EventsAuthorizedPhones) == 1 {
		c.EventsAuthorizedPhone = c.EventsAuthorizedPhones[0]
	}
	c.AllowSend = c.SenderDeviceID != nil
	c.ClientKind = domain.MCPClientKindChatGPT
	c.ScopeType = "account"
	c.OAuthClientID = c.ID.String()
	if c.EventsEnabled {
		c.DotConnectionRef = domain.DotConnectionRef(c.AccountID, c.ID)
	}
	return &c, err
}

// Identity comes from the authenticated WhatsApp owner, never from a contact or an
// editable device phone. An epoch changes when a device is paired with another session.
const mcpConnectedSendersSQL = `SELECT account_id,device_id,name,phone,owner_id,epoch_id,session_fingerprint
	FROM mcp_verified_chat_lines WHERE device_status='connected'`

type MCPSenderSelection struct {
	DeviceID, EpochID uuid.UUID
	ReadOnly          bool
}

type MCPMessagingSender struct {
	ID      uuid.UUID `json:"id"`
	EpochID uuid.UUID `json:"epoch_id"`
	Name    string    `json:"name"`
	Phone   string    `json:"phone"`
}

var ErrMCPSenderUnavailable = errors.New("MCP sender is unavailable")

func (r *MCPRepository) ListMessagingSenders(ctx context.Context, account uuid.UUID) ([]MCPMessagingSender, error) {
	rows, err := r.db.Query(ctx, `SELECT device_id,epoch_id,name,phone FROM (`+mcpConnectedSendersSQL+`) sender WHERE account_id=$1 ORDER BY name,phone,device_id`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MCPMessagingSender{}
	for rows.Next() {
		var item MCPMessagingSender
		if err = rows.Scan(&item.ID, &item.EpochID, &item.Name, &item.Phone); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func setMessagingSender(ctx context.Context, tx pgx.Tx, account, client uuid.UUID, selection MCPSenderSelection) error {
	type line struct {
		device, epoch, owner *uuid.UUID
		phone                *string
	}
	var sender, reader line
	if selection != (MCPSenderSelection{}) {
		if selection.DeviceID == uuid.Nil || selection.EpochID == uuid.Nil {
			return ErrMCPSenderUnavailable
		}
		selected := &sender
		if selection.ReadOnly {
			selected = &reader
		}
		err := tx.QueryRow(ctx, `SELECT device_id,epoch_id,owner_id,phone FROM (`+mcpConnectedSendersSQL+`) sender
			WHERE account_id=$1 AND device_id=$2 AND epoch_id=$3 FOR SHARE`, account, selection.DeviceID, selection.EpochID).
			Scan(&selected.device, &selected.epoch, &selected.owner, &selected.phone)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrMCPSenderUnavailable
		}
		if err != nil {
			return err
		}
	}
	tag, err := tx.Exec(ctx, `UPDATE mcp_clients SET events_replies_only=events_replies_only AND $3::uuid IS NOT NULL,
		notice_proactive=notice_proactive AND $3::uuid IS NOT NULL,notice_delegated=notice_delegated AND $3::uuid IS NOT NULL,
		notice_team=notice_team AND $3::uuid IS NOT NULL,sender_device_id=$3,sender_epoch_id=$4,sender_owner_id=$5,sender_phone=$6,
		read_device_id=$7,read_epoch_id=$8,read_owner_id=$9,read_phone=$10,sender_revision=sender_revision+1,updated_at=NOW()
		WHERE account_id=$1 AND id=$2 AND (sender_device_id,sender_epoch_id,sender_owner_id,sender_phone,read_device_id,read_epoch_id,read_owner_id,read_phone)
		IS DISTINCT FROM ($3::uuid,$4::uuid,$5::uuid,$6::text,$7::uuid,$8::uuid,$9::uuid,$10::text)`,
		account, client, sender.device, sender.epoch, sender.owner, sender.phone, reader.device, reader.epoch, reader.owner, reader.phone)
	if err = mcpMapEventConstraint(err); err != nil || tag.RowsAffected() == 0 || sender.device != nil {
		return err
	}
	// Removing the capability preserves read access. Turning it on again requires fresh consent.
	for _, query := range []string{
		`UPDATE mcp_oauth_codes SET consumed_at=NOW() WHERE client_id=$1 AND consumed_at IS NULL AND scope='mcp:read mcp:send'`,
		`UPDATE mcp_oauth_tokens SET scope='mcp:read' WHERE client_id=$1 AND scope='mcp:read mcp:send'`,
		`UPDATE mcp_oauth_refresh_tokens SET scope='mcp:read' WHERE client_id=$1 AND scope='mcp:read mcp:send'`,
		`UPDATE mcp_sessions SET scope='mcp:read' WHERE client_id=$1 AND scope='mcp:read mcp:send'`,
	} {
		if _, err = tx.Exec(ctx, query, client); err != nil {
			return err
		}
	}
	return nil
}

func (r *MCPRepository) CreateMessagingClient(ctx context.Context, account, user uuid.UUID, name, redirect string, sender *MCPSenderSelection, settings MCPClientSettings) (*domain.MCPClient, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if settings.ContactsOnly && (settings.ContactTools == nil || !settings.contactsOnlySettings(sender)) {
		return nil, domain.ErrMCPContactTools
	}
	id := uuid.New()
	// Legacy schemas require a unique token_hash. This sentinel cannot be used as a bearer.
	tag, err := tx.Exec(ctx, `INSERT INTO mcp_clients(id,name,account_id,oauth_redirect_uri,token_hash,scope_type,created_by_user_id,activated_at,contacts_only)
		SELECT $1,$2,$3,$4,'oauth-only:'||$1::uuid::text,'account',$5,NOW(),$6 FROM mcp_chat_account_admins WHERE account_id=$3 AND user_id=$5 FOR SHARE`, id, name, account, redirect, user, settings.ContactsOnly)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() != 1 {
		return nil, pgx.ErrNoRows
	}
	if sender != nil {
		if err = setMessagingSender(ctx, tx, account, id, *sender); err != nil {
			return nil, err
		}
	}
	if err = setMCPClientSettings(ctx, tx, account, id, user, false, settings); err != nil {
		return nil, err
	}
	c, err := scanMCPClient(tx.QueryRow(ctx, `SELECT `+mcpClientFields+` FROM mcp_clients c WHERE account_id=$1 AND id=$2`, account, id))
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO mcp_audit_events(client_id,event_type,account_ids,metadata) VALUES($1,'client_created',ARRAY[$2::text],jsonb_build_object('actor_id',$3::uuid,'allow_send',$4::bool,'sender_device_id',$5::uuid,'line_device_id',$6::uuid,'contacts_only',$7::boolean))`, id, account.String(), user, c.AllowSend, c.SenderDeviceID, c.LineDeviceID, c.ContactsOnly); err != nil {
		return nil, err
	}
	return c, tx.Commit(ctx)
}

func (r *MCPRepository) ListMessagingClients(ctx context.Context, account uuid.UUID) ([]*domain.MCPClient, error) {
	rows, err := r.db.Query(ctx, mcpConnectionChecksSQL, account, MCPAssistantMessageEvent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	res := []*domain.MCPClient{}
	for rows.Next() {
		c, err := scanMCPClientWithCheck(rows, &mcpConnectionEvidence{})
		if err != nil {
			return nil, err
		}
		res = append(res, c)
	}
	return res, rows.Err()
}

func (r *MCPRepository) GetMessagingClient(ctx context.Context, account, id uuid.UUID) (*domain.MCPClient, error) {
	return scanMCPClient(r.db.QueryRow(ctx, `SELECT `+mcpClientFields+` FROM mcp_clients c WHERE account_id=$1 AND id=$2 AND status<>'revoked'`, account, id))
}

// Public OAuth metadata is available only for an active, manually registered client.
func (r *MCPRepository) ActiveMessagingClient(ctx context.Context, id uuid.UUID) (*domain.MCPClient, error) {
	return scanMCPClient(r.db.QueryRow(ctx, `SELECT `+mcpClientFields+` FROM mcp_clients c WHERE id=$1 AND status='active' AND EXISTS(SELECT FROM accounts a WHERE a.id=c.account_id AND a.is_active)`, id))
}

func (r *MCPRepository) ChangeMessagingClient(ctx context.Context, account, user, id uuid.UUID, status, name string, sender *MCPSenderSelection, settings MCPClientSettings) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var current string
	var wasSendOnly, wasRepliesOnly, contactsOnly bool
	var revision, noticeRevision, membersRevision, contactRevision int64
	err = tx.QueryRow(ctx, `SELECT c.status,c.contacts_only,c.send_only,c.events_revision,c.events_replies_only,c.notice_revision,c.notice_members_revision,c.contact_revision FROM mcp_clients c JOIN mcp_chat_account_admins a ON a.account_id=c.account_id AND a.user_id=$3 WHERE c.account_id=$1 AND c.id=$2 AND c.status<>'revoked' FOR UPDATE OF c FOR SHARE OF a`, account, id, user).Scan(&current, &contactsOnly, &wasSendOnly, &revision, &wasRepliesOnly, &noticeRevision, &membersRevision, &contactRevision)
	if err != nil {
		return err
	}
	if settings.ContactsOnly || contactsOnly && !settings.contactsOnlySettings(sender) {
		return domain.ErrMCPContactTools
	}
	if settings.ContactTools != nil && (settings.ContactRevision == nil || *settings.ContactRevision != contactRevision) {
		return ErrMCPContactRevision
	}
	if (settings.EventsRevision != nil && *settings.EventsRevision != revision) ||
		(settings.NoticeRevision != nil && *settings.NoticeRevision != noticeRevision) ||
		(settings.NoticeMembersRevision != nil && *settings.NoticeMembersRevision != membersRevision) {
		return ErrMCPEventSettingsConflict
	}
	if status == "" {
		status = current
	}
	if _, err = tx.Exec(ctx, `UPDATE mcp_clients SET name=COALESCE(NULLIF($3::text,''),name),status=$4::text,updated_at=NOW(),blocked_at=CASE WHEN $4='blocked' THEN NOW() ELSE blocked_at END WHERE account_id=$1 AND id=$2`, account, id, name, status); err != nil {
		return err
	}
	if sender != nil {
		if err = setMessagingSender(ctx, tx, account, id, *sender); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO mcp_audit_events(client_id,event_type,account_ids,metadata)
			SELECT id,'client_sender_configured',ARRAY[account_id::text],jsonb_build_object('actor_id',$3::uuid,'sender_device_id',sender_device_id,
			'line_device_id',COALESCE(sender_device_id,read_device_id)) FROM mcp_clients WHERE account_id=$1 AND id=$2`, account, id, user); err != nil {
			return err
		}
	}
	if sender != nil && (sender.ReadOnly || sender.DeviceID == uuid.Nil) && wasSendOnly && settings.SendOnly == nil {
		off := false
		settings.SendOnly = &off
	}
	if err = setMCPClientSettings(ctx, tx, account, id, user, wasSendOnly, settings); err != nil {
		return err
	}
	// A reply capability must never turn into an unrestricted one, even if
	// both grant types have the same OAuth scope. Retire pending approvals
	// and tokens atomically with the profile switch.
	modeChange, err := tx.Exec(ctx, `UPDATE mcp_clients SET sender_revision=sender_revision+1
        WHERE account_id=$1 AND id=$2 AND events_replies_only<>$3`, account, id, wasRepliesOnly)
	if err != nil {
		return err
	}
	if status != "active" || modeChange.RowsAffected() != 0 {
		for _, q := range []string{
			`UPDATE mcp_oauth_codes SET consumed_at=NOW() WHERE client_id=$1 AND consumed_at IS NULL`,
			`UPDATE mcp_oauth_tokens SET revoked_at=NOW() WHERE client_id=$1 AND revoked_at IS NULL`,
			`UPDATE mcp_oauth_refresh_tokens SET revoked_at=NOW() WHERE client_id=$1 AND revoked_at IS NULL`,
			`UPDATE mcp_sessions SET status='closed',disconnected_at=NOW() WHERE client_id=$1 AND status='active'`,
		} {
			if _, err = tx.Exec(ctx, q, id); err != nil {
				return err
			}
		}
	}
	if _, err = tx.Exec(ctx, `INSERT INTO mcp_audit_events(client_id,event_type,account_ids,metadata) VALUES($1,$2,ARRAY[$3::text],jsonb_build_object('actor_id',$4::uuid))`, id, "client_"+status, account.String(), user); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *MCPRepository) CreateMessagingCode(ctx context.Context, code *domain.MCPOAuthCode, consentHash string, senderRevision int64, eventRevision ...int64) error {
	if code.Scope == "mcp:contacts" && code.ContactRevision == nil || code.ContactRevision != nil && code.NoticeRevision != nil {
		return ErrMCPContactAccess
	}
	if code.NoticeRevision != nil && (len(eventRevision) != 1 || code.Scope != "mcp:send") {
		return ErrMCPClientSettings
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var account uuid.UUID
	err = tx.QueryRow(ctx, `SELECT c.account_id FROM mcp_clients c JOIN mcp_chat_account_admins a ON a.account_id=c.account_id AND a.user_id=$2
	WHERE c.id=$1 AND c.status='active' AND c.oauth_redirect_uri=$3 AND
	 c.contacts_only=($4::text='mcp:contacts') AND
     ($4='mcp:contacts' OR (NOT c.send_only AND $4='mcp:read') OR (c.sender_device_id IS NOT NULL AND c.sender_revision=$5 AND
	  ($4='mcp:send' OR (NOT c.send_only AND $4='mcp:read mcp:send'))))
	 AND ($6::bigint IS NULL OR (c.events_enabled AND c.send_only AND c.events_replies_only
	  AND (c.notice_proactive OR c.notice_delegated OR c.notice_team) AND c.notice_revision=$6))
	 AND ($7::bigint IS NULL OR (c.contact_revision=$7 AND cardinality(c.contact_tools)>0
      AND `+mcpContactProfileSQL+` AND c.events_enabled=$8::boolean))
     FOR SHARE OF c,a`, code.ClientID, code.UserID, code.RedirectURI, code.Scope, senderRevision, code.NoticeRevision, code.ContactRevision, len(eventRevision) == 1).Scan(&account)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO mcp_oauth_codes(id,code_hash,client_id,redirect_uri,code_challenge,code_challenge_method,resource,scope,user_id,expires_at,consent_hash,notice_revision,contact_revision)
	VALUES($1,$2,$3,$4,$5,'S256',$6,$7,$8,$9,$10,$11,$12)`, code.ID, code.CodeHash, code.ClientID, code.RedirectURI, code.CodeChallenge, code.Resource, code.Scope, code.UserID, code.ExpiresAt, consentHash, code.NoticeRevision, code.ContactRevision)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO mcp_audit_events(client_id,event_type,account_ids,metadata) VALUES($1,'oauth_authorized',ARRAY[$2::text],jsonb_build_object('user_id',$3::uuid,'scope',$4::text,'notices',$5::boolean,'contact_revision',$6::bigint))`, code.ClientID, account.String(), code.UserID, code.Scope, code.NoticeRevision != nil, code.ContactRevision); err != nil {
		return err
	}
	if len(eventRevision) > 1 {
		return ErrMCPClientSettings
	}
	if len(eventRevision) == 1 {
		if !strings.Contains(code.Scope, "mcp:send") {
			return ErrMCPClientSettings
		}
		if err = createMCPEventCodeGrantTx(ctx, tx, code.ID, MCPChatActor{Account: account, Client: code.ClientID, User: code.UserID}, eventRevision[0], code.ReconnectBinding); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

type MCPTokenExchange struct {
	ClientID                                                                                                uuid.UUID
	Resource, CodeHash, RedirectURI, Challenge, RefreshHash, AccessHash, NextRefreshHash, IPHash, AgentHash string
	AccessUntil, RefreshUntil                                                                               time.Time
}
type MCPGrant struct {
	DotContacts                            bool
	ContactTools                           []string
	AccountID, UserID, ClientID, SessionID uuid.UUID
	Scope, ClientName                      string
	EventsAuthorized                       bool
	EventRepliesOnly                       bool
	Notices                                bool
}

// Notice consent belongs to the exact event grant and connection revision.
// A transient disconnect keeps consent, while a closed session, a different
// line, or a revoked event or notice grant makes it unusable immediately.
const mcpAuthorizedNoticeGrants = `SELECT a.account_id,a.client_id,a.user_id,a.session_id` + noticeGrant + `
	WHERE c.events_replies_only AND c.send_only AND (c.notice_proactive OR c.notice_delegated OR c.notice_team)`

// Exchange, refresh, suspension and permanent revocation serialize on the client
// row. A repeated authorization code or refresh cannot create a second pair.
func (r *MCPRepository) ExchangeMessagingTokens(ctx context.Context, p MCPTokenExchange) (*MCPGrant, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	g := &MCPGrant{ClientID: p.ClientID}
	err = tx.QueryRow(ctx, `SELECT c.account_id,c.name,c.events_replies_only FROM mcp_clients c JOIN accounts a ON a.id=c.account_id AND a.is_active WHERE c.id=$1 AND c.status='active' FOR UPDATE OF c`, p.ClientID).Scan(&g.AccountID, &g.ClientName, &g.EventRepliesOnly)
	if err != nil {
		return nil, err
	}
	// Serialize grants with administrator demotion/account suspension. Holding
	// a share lock on the view locks its underlying membership, user and account.
	actorQuery := `SELECT a.user_id FROM mcp_chat_account_admins a WHERE a.account_id=$1 AND a.user_id=(
	   SELECT user_id FROM mcp_oauth_codes WHERE client_id=$2 AND code_hash=$3) FOR SHARE OF a`
	proofHash := p.CodeHash
	if p.RefreshHash != "" {
		actorQuery = `SELECT a.user_id FROM mcp_chat_account_admins a WHERE a.account_id=$1 AND a.user_id=(
	   SELECT s.user_id FROM mcp_sessions s JOIN mcp_oauth_refresh_tokens rt ON s.id=rt.session_id WHERE rt.client_id=$2 AND rt.token_hash=$3) FOR SHARE OF a`
		proofHash = p.RefreshHash
	}
	if err = tx.QueryRow(ctx, actorQuery, g.AccountID, g.ClientID, proofHash).Scan(&g.UserID); err != nil {
		return nil, err
	}
	var codeID uuid.UUID
	var reconnectBound bool
	var contactRevision *int64
	if p.RefreshHash == "" {
		err = tx.QueryRow(ctx, `UPDATE mcp_oauth_codes oc SET consumed_at=NOW() FROM mcp_chat_account_admins a,mcp_clients c
		WHERE oc.client_id=c.id AND c.id=$1 AND oc.code_hash=$2 AND oc.redirect_uri=$3 AND c.oauth_redirect_uri=oc.redirect_uri AND oc.resource=$4
		AND oc.code_challenge=$5 AND oc.code_challenge_method='S256' AND oc.expires_at>NOW() AND oc.consumed_at IS NULL AND oc.consent_hash IS NOT NULL
		AND a.account_id=c.account_id AND a.user_id=oc.user_id AND c.contacts_only=(oc.scope='mcp:contacts')
        AND ((oc.scope='mcp:contacts' AND oc.contact_revision IS NOT NULL) OR (NOT c.send_only AND oc.scope='mcp:read') OR
		 (c.sender_device_id IS NOT NULL AND (oc.scope='mcp:send' OR (NOT c.send_only AND oc.scope='mcp:read mcp:send'))))
		AND (oc.contact_revision IS NULL OR (oc.contact_revision=c.contact_revision
           AND `+mcpContactProfileSQL+` AND cardinality(c.contact_tools)>0))
        RETURNING oc.id,oc.user_id,oc.scope,oc.contact_revision,EXISTS(SELECT FROM mcp_event_code_grants e
		 WHERE e.code_id=oc.id AND e.account_id=c.account_id AND e.client_id=c.id
		   AND e.user_id=oc.user_id AND e.reconnect_binding IS NOT NULL)`,
			p.ClientID, p.CodeHash, p.RedirectURI, p.Resource, p.Challenge).Scan(&codeID, &g.UserID, &g.Scope, &contactRevision, &reconnectBound)
		if err != nil {
			return nil, err
		}
		g.SessionID = uuid.New()
		_, err = tx.Exec(ctx, `INSERT INTO mcp_sessions(id,client_id,user_id,scope,expires_at,session_key_hash,ip_hash,user_agent_hash,contact_revision)
		VALUES($1,$2,$3,$4,$5,$1::uuid::text,$6,$7,$8)`, g.SessionID, p.ClientID, g.UserID, g.Scope, p.RefreshUntil, p.IPHash, p.AgentHash, contactRevision)
		if err != nil {
			return nil, err
		}
		if err = ExchangeMCPEventCodeGrantTx(ctx, tx, codeID, g.SessionID); err != nil {
			return nil, err
		}
		// Never mint this grant on refresh or from the client's current settings.
		// A null or superseded revision on the consented code grants no notices.
		if _, err = tx.Exec(ctx, `INSERT INTO mcp_notice_grants(account_id,client_id,user_id,session_id,notice_revision)
			SELECT e.account_id,e.client_id,e.user_id,e.session_id,oc.notice_revision
			FROM mcp_oauth_codes oc JOIN mcp_clients c ON c.id=oc.client_id AND c.notice_revision=oc.notice_revision
			JOIN mcp_event_session_grants e ON e.account_id=c.account_id AND e.client_id=c.id AND e.user_id=oc.user_id
			WHERE oc.id=$1 AND e.session_id=$2 AND e.revoked_at IS NULL AND e.events_revision=c.events_revision
				AND c.events_replies_only AND c.send_only AND (c.notice_proactive OR c.notice_delegated OR c.notice_team)`,
			codeID, g.SessionID); err != nil {
			return nil, err
		}
	} else {
		err = tx.QueryRow(ctx, `UPDATE mcp_oauth_refresh_tokens t SET revoked_at=NOW(),last_used_at=NOW() FROM `+mcpActiveGrantsSQL+` g
		WHERE t.client_id=$1 AND t.token_hash=$2 AND t.resource=$3 AND t.revoked_at IS NULL AND t.expires_at>NOW()
		AND g.session_id=t.session_id AND g.client_id=t.client_id AND g.scope=t.scope RETURNING g.user_id,g.scope,g.session_id`,
			p.ClientID, p.RefreshHash, p.Resource).Scan(&g.UserID, &g.Scope, &g.SessionID)
		if err != nil {
			return nil, err
		}
		_, err = tx.Exec(ctx, `UPDATE mcp_sessions SET expires_at=$2,last_seen_at=NOW() WHERE id=$1 AND status='active'`, g.SessionID, p.RefreshUntil)
		if err != nil {
			return nil, err
		}
	}
	for _, v := range []struct {
		q, hash string
		until   time.Time
	}{
		{`INSERT INTO mcp_oauth_tokens(token_hash,client_id,session_id,resource,scope,expires_at) VALUES($1,$2,$3,$4,$5,$6)`, p.AccessHash, p.AccessUntil},
		{`INSERT INTO mcp_oauth_refresh_tokens(token_hash,client_id,session_id,resource,scope,expires_at) VALUES($1,$2,$3,$4,$5,$6)`, p.NextRefreshHash, p.RefreshUntil},
	} {
		if _, err = tx.Exec(ctx, v.q, v.hash, p.ClientID, g.SessionID, p.Resource, g.Scope, v.until); err != nil {
			return nil, err
		}
	}
	event := "oauth_token_issued"
	if p.RefreshHash != "" {
		event = "oauth_token_refreshed"
	}
	// Compose the durable event scope before committing. A failed lookup must
	// roll back code/refresh consumption, never strand a client's base grant.
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM mcp_authorized_event_grants WHERE account_id=$1 AND client_id=$2 AND user_id=$3 AND session_id=$4),
        `+mcpContactToolsSQL+` FROM mcp_clients c JOIN mcp_sessions s ON s.client_id=c.id
        WHERE c.account_id=$1 AND c.id=$2 AND s.user_id=$3 AND s.id=$4`, g.AccountID, g.ClientID, g.UserID, g.SessionID).Scan(&g.EventsAuthorized, &g.ContactTools); err != nil {
		return nil, err
	}
	if contactRevision != nil && len(g.ContactTools) == 0 {
		return nil, pgx.ErrNoRows
	}
	if g.EventsAuthorized && g.EventRepliesOnly {
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM (`+mcpAuthorizedNoticeGrants+`) n
			WHERE account_id=$1 AND client_id=$2 AND user_id=$3 AND session_id=$4)`,
			g.AccountID, g.ClientID, g.UserID, g.SessionID).Scan(&g.Notices); err != nil {
			return nil, err
		}
	}
	// Only explicit consent can move a live subscription. A refresh may be
	// issued by an older session long after ChatGPT has reconnected.
	if reconnectBound && !g.EventsAuthorized {
		return nil, pgx.ErrNoRows
	}
	if p.RefreshHash == "" && g.EventsAuthorized {
		if err = reconnectMCPEventsTx(ctx, tx, g, codeID, reconnectBound); err != nil {
			return nil, err
		}
	}
	if _, err = tx.Exec(ctx, `INSERT INTO mcp_audit_events(client_id,session_id,event_type,account_ids,metadata) VALUES($1,$2,$3,ARRAY[$4::text],jsonb_build_object('actor_id',$5::uuid,'scope',$6::text,'notices',$7::boolean))`, g.ClientID, g.SessionID, event, g.AccountID.String(), g.UserID, g.Scope, g.Notices); err != nil {
		return nil, err
	}
	return g, tx.Commit(ctx)
}

func (r *MCPRepository) AuthenticateMessagingToken(ctx context.Context, hash, resource string) (*MCPGrant, error) {
	g := &MCPGrant{}
	// Keep ordinary chat and event requests off the notice path. CASE skips
	// the correlated grant lookup entirely when the client has no notices.
	err := r.db.QueryRow(ctx, `WITH auth_grant AS (
		SELECT g.*,c.name,c.events_enabled,c.events_replies_only AS event_replies_only,`+mcpContactToolsSQL+` AS contact_tools,
			CASE WHEN c.events_replies_only AND c.send_only AND (c.notice_proactive OR c.notice_delegated OR c.notice_team)
			THEN EXISTS(SELECT FROM (`+mcpAuthorizedNoticeGrants+`) n WHERE n.session_id=g.session_id
				AND n.account_id=g.account_id AND n.client_id=g.client_id AND n.user_id=g.user_id)
			ELSE false END AS notices
		FROM mcp_oauth_tokens t JOIN `+mcpActiveGrantsSQL+` g ON g.session_id=t.session_id AND g.client_id=t.client_id AND g.scope=t.scope
		JOIN mcp_clients c ON c.id=g.client_id AND c.account_id=g.account_id
        JOIN mcp_sessions s ON s.id=g.session_id AND s.client_id=c.id AND s.user_id=g.user_id
        WHERE t.token_hash=$1 AND t.resource=$2 AND t.revoked_at IS NULL AND t.expires_at>NOW()
	), touch_session AS(UPDATE mcp_sessions s SET last_seen_at=NOW() FROM auth_grant g WHERE s.id=g.session_id AND s.last_seen_at<NOW()-INTERVAL '1 minute'),
	touch_client AS(UPDATE mcp_clients c SET last_seen_at=NOW() FROM auth_grant g WHERE g.client_id=c.id AND (c.last_seen_at IS NULL OR c.last_seen_at<NOW()-INTERVAL '1 minute'))
	SELECT account_id,user_id,client_id,session_id,scope,name,event_replies_only,notices,contact_tools,events_enabled AND cardinality(contact_tools)>0
	FROM auth_grant`, hash, resource).Scan(&g.AccountID, &g.UserID, &g.ClientID, &g.SessionID, &g.Scope, &g.ClientName, &g.EventRepliesOnly, &g.Notices, &g.ContactTools, &g.DotContacts)
	return g, err
}

func (r *MCPRepository) CloseMessagingSession(ctx context.Context, account, user, id uuid.UUID) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var client uuid.UUID
	err = tx.QueryRow(ctx, `SELECT c.id FROM mcp_clients c JOIN mcp_sessions s ON s.client_id=c.id JOIN mcp_chat_account_admins a ON a.account_id=c.account_id AND a.user_id=$3 WHERE c.account_id=$1 AND s.id=$2 FOR UPDATE OF c`, account, id, user).Scan(&client)
	if err != nil {
		return err
	}
	for _, q := range []string{
		`UPDATE mcp_sessions SET status='closed',disconnected_at=COALESCE(disconnected_at,NOW()) WHERE id=$1`,
		`UPDATE mcp_oauth_tokens SET revoked_at=NOW() WHERE session_id=$1 AND revoked_at IS NULL`,
		`UPDATE mcp_oauth_refresh_tokens SET revoked_at=NOW() WHERE session_id=$1 AND revoked_at IS NULL`,
	} {
		if _, err = tx.Exec(ctx, q, id); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `INSERT INTO mcp_audit_events(client_id,session_id,event_type,account_ids) VALUES($1,$2,'session_closed',ARRAY[$3::text])`, client, id, account.String()); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *MCPRepository) ListMessagingSessions(ctx context.Context, account uuid.UUID) ([]*domain.MCPSession, error) {
	rows, err := r.db.Query(ctx, mcpSessionChecksSQL, account, MCPAssistantMessageEvent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	res := []*domain.MCPSession{}
	for rows.Next() {
		var v domain.MCPSession
		if err := rows.Scan(&v.ID, &v.ClientID, &v.ClientName, &v.Transport, &v.Status, &v.FirstSeenAt, &v.LastSeenAt, &v.DisconnectedAt, &v.ExpiresAt, &v.DotSubscription, &v.ContactTools); err != nil {
			return nil, err
		}
		res = append(res, &v)
	}
	return res, rows.Err()
}

func (r *MCPRepository) RecordAuditEvent(ctx context.Context, e *domain.MCPAuditEvent) error {
	if e.AccountIDs == nil {
		e.AccountIDs = []string{}
	}
	m := []byte("{}")
	if e.Metadata != nil {
		var err error
		m, err = json.Marshal(e.Metadata)
		if err != nil {
			return err
		}
	}
	_, err := r.db.Exec(ctx, `INSERT INTO mcp_audit_events(client_id,session_id,event_type,tool_name,account_ids,result_count,ip_hash,user_agent_hash,metadata) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, e.ClientID, e.SessionID, e.EventType, e.ToolName, e.AccountIDs, e.ResultCount, e.IPHash, e.UserAgentHash, m)
	return err
}
func (r *MCPRepository) ListMessagingAudit(ctx context.Context, account uuid.UUID) ([]*domain.MCPAuditEvent, error) {
	rows, err := r.db.Query(ctx, `SELECT e.id,e.client_id,c.name,e.session_id,e.event_type,e.tool_name,e.account_ids,e.result_count,e.metadata,e.created_at FROM mcp_audit_events e JOIN mcp_clients c ON c.id=e.client_id WHERE c.account_id=$1 ORDER BY e.created_at DESC,e.id LIMIT 200`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	res := []*domain.MCPAuditEvent{}
	for rows.Next() {
		var e domain.MCPAuditEvent
		var b []byte
		if err := rows.Scan(&e.ID, &e.ClientID, &e.ClientName, &e.SessionID, &e.EventType, &e.ToolName, &e.AccountIDs, &e.ResultCount, &b, &e.CreatedAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(b, &e.Metadata); err != nil {
			return nil, err
		}
		res = append(res, &e)
	}
	return res, rows.Err()
}
