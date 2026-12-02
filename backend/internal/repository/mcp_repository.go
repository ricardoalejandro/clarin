package repository

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
)

type MCPRepository struct{ db *pgxpool.Pool }

func (r *MCPRepository) IsMessagingAdmin(ctx context.Context, account, user uuid.UUID) (bool, error) {
	var ok bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM mcp_chat_account_admins WHERE account_id=$1 AND user_id=$2)`, account, user).Scan(&ok)
	return ok, err
}

const mcpClientFields = `id,name,account_id,allow_write,status,oauth_redirect_uri,created_at,last_seen_at`

func scanMCPClient(row pgx.Row) (*domain.MCPClient, error) {
	var c domain.MCPClient
	err := row.Scan(&c.ID, &c.Name, &c.AccountID, &c.AllowWrite, &c.Status, &c.OAuthRedirectURI, &c.CreatedAt, &c.LastSeenAt)
	c.ClientKind = domain.MCPClientKindChatGPT
	c.ScopeType = "account"
	c.OAuthClientID = c.ID.String()
	return &c, err
}

func (r *MCPRepository) CreateMessagingClient(ctx context.Context, account, user uuid.UUID, name, redirect string, write bool) (*domain.MCPClient, error) {
	id := uuid.New()
	// Legacy schemas require a unique token_hash. This sentinel can't be used as a bearer.
	return scanMCPClient(r.db.QueryRow(ctx, `WITH created AS (INSERT INTO mcp_clients(id,name,account_id,allow_write,oauth_redirect_uri,token_hash,scope_type,created_by_user_id,activated_at)
	SELECT $1,$2,$3,$4,$5,'oauth-only:'||$1::uuid::text,'account',$6,NOW() FROM mcp_chat_account_admins WHERE account_id=$3 AND user_id=$6 RETURNING `+mcpClientFields+`),
	audit AS (INSERT INTO mcp_audit_events(client_id,event_type,account_ids,metadata)
	   SELECT id,'client_created',ARRAY[account_id::text],jsonb_build_object('actor_id',$6::uuid,'allow_write',allow_write) FROM created)
	SELECT * FROM created`,
		id, name, account, write, redirect, user))
}

func (r *MCPRepository) ListMessagingClients(ctx context.Context, account uuid.UUID) ([]*domain.MCPClient, error) {
	rows, err := r.db.Query(ctx, `SELECT `+mcpClientFields+` FROM mcp_clients WHERE account_id=$1 AND status<>'revoked' ORDER BY created_at DESC,id`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	res := []*domain.MCPClient{}
	for rows.Next() {
		c, err := scanMCPClient(rows)
		if err != nil {
			return nil, err
		}
		res = append(res, c)
	}
	return res, rows.Err()
}

func (r *MCPRepository) GetMessagingClient(ctx context.Context, account, id uuid.UUID) (*domain.MCPClient, error) {
	return scanMCPClient(r.db.QueryRow(ctx, `SELECT `+mcpClientFields+` FROM mcp_clients WHERE account_id=$1 AND id=$2 AND status<>'revoked'`, account, id))
}

// Public OAuth metadata is available only for an active, manually registered client.
func (r *MCPRepository) ActiveMessagingClient(ctx context.Context, id uuid.UUID) (*domain.MCPClient, error) {
	return scanMCPClient(r.db.QueryRow(ctx, `SELECT `+mcpClientFields+` FROM mcp_clients c WHERE id=$1 AND status='active' AND EXISTS(SELECT FROM accounts a WHERE a.id=c.account_id AND a.is_active)`, id))
}

func (r *MCPRepository) ChangeMessagingClient(ctx context.Context, account, user, id uuid.UUID, status, name string) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var current string
	err = tx.QueryRow(ctx, `SELECT c.status FROM mcp_clients c JOIN mcp_chat_account_admins a ON a.account_id=c.account_id AND a.user_id=$3 WHERE c.account_id=$1 AND c.id=$2 AND c.status<>'revoked' FOR UPDATE OF c`, account, id, user).Scan(&current)
	if err != nil {
		return err
	}
	if status == "" {
		status = current
	}
	if _, err = tx.Exec(ctx, `UPDATE mcp_clients SET name=COALESCE(NULLIF($3::text,''),name),status=$4::text,updated_at=NOW(),blocked_at=CASE WHEN $4='blocked' THEN NOW() ELSE blocked_at END WHERE account_id=$1 AND id=$2`, account, id, name, status); err != nil {
		return err
	}
	if status != "active" {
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

func (r *MCPRepository) CreateMessagingCode(ctx context.Context, code *domain.MCPOAuthCode, consentHash string) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var account uuid.UUID
	err = tx.QueryRow(ctx, `SELECT c.account_id FROM mcp_clients c JOIN mcp_chat_account_admins a ON a.account_id=c.account_id AND a.user_id=$2
	WHERE c.id=$1 AND c.status='active' AND c.oauth_redirect_uri=$3 AND ($4::text='mcp:read' OR (c.allow_write AND $4='mcp:read mcp:write')) FOR SHARE OF c,a`, code.ClientID, code.UserID, code.RedirectURI, code.Scope).Scan(&account)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO mcp_oauth_codes(id,code_hash,client_id,redirect_uri,code_challenge,code_challenge_method,resource,scope,user_id,expires_at,consent_hash)
	VALUES($1,$2,$3,$4,$5,'S256',$6,$7,$8,$9,$10)`, code.ID, code.CodeHash, code.ClientID, code.RedirectURI, code.CodeChallenge, code.Resource, code.Scope, code.UserID, code.ExpiresAt, consentHash)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO mcp_audit_events(client_id,event_type,account_ids,metadata) VALUES($1,'oauth_authorized',ARRAY[$2::text],jsonb_build_object('user_id',$3::uuid,'scope',$4::text))`, code.ClientID, account.String(), code.UserID, code.Scope); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

type MCPTokenExchange struct {
	ClientID                                                                                                uuid.UUID
	Resource, CodeHash, RedirectURI, Challenge, RefreshHash, AccessHash, NextRefreshHash, IPHash, AgentHash string
	AccessUntil, RefreshUntil                                                                               time.Time
}
type MCPGrant struct {
	AccountID, UserID, ClientID, SessionID uuid.UUID
	Scope, ClientName                      string
}

// Exchange, refresh, suspension and permanent revocation serialize on the client
// row. A repeated authorization code or refresh cannot create a second pair.
func (r *MCPRepository) ExchangeMessagingTokens(ctx context.Context, p MCPTokenExchange) (*MCPGrant, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	g := &MCPGrant{ClientID: p.ClientID}
	err = tx.QueryRow(ctx, `SELECT c.account_id,c.name FROM mcp_clients c JOIN accounts a ON a.id=c.account_id AND a.is_active WHERE c.id=$1 AND c.status='active' FOR UPDATE OF c`, p.ClientID).Scan(&g.AccountID, &g.ClientName)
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
	if p.RefreshHash == "" {
		err = tx.QueryRow(ctx, `UPDATE mcp_oauth_codes oc SET consumed_at=NOW() FROM mcp_chat_account_admins a,mcp_clients c
		WHERE oc.client_id=c.id AND c.id=$1 AND oc.code_hash=$2 AND oc.redirect_uri=$3 AND c.oauth_redirect_uri=oc.redirect_uri AND oc.resource=$4
		AND oc.code_challenge=$5 AND oc.code_challenge_method='S256' AND oc.expires_at>NOW() AND oc.consumed_at IS NULL AND oc.consent_hash IS NOT NULL
		AND a.account_id=c.account_id AND a.user_id=oc.user_id AND (oc.scope='mcp:read' OR (c.allow_write AND oc.scope='mcp:read mcp:write'))
		RETURNING oc.user_id,oc.scope`, p.ClientID, p.CodeHash, p.RedirectURI, p.Resource, p.Challenge).Scan(&g.UserID, &g.Scope)
		if err != nil {
			return nil, err
		}
		g.SessionID = uuid.New()
		_, err = tx.Exec(ctx, `INSERT INTO mcp_sessions(id,client_id,user_id,scope,expires_at,session_key_hash,ip_hash,user_agent_hash)
		VALUES($1,$2,$3,$4,$5,$1::uuid::text,$6,$7)`, g.SessionID, p.ClientID, g.UserID, g.Scope, p.RefreshUntil, p.IPHash, p.AgentHash)
		if err != nil {
			return nil, err
		}
	} else {
		err = tx.QueryRow(ctx, `UPDATE mcp_oauth_refresh_tokens t SET revoked_at=NOW(),last_used_at=NOW() FROM mcp_active_chat_grants g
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
	if _, err = tx.Exec(ctx, `INSERT INTO mcp_audit_events(client_id,session_id,event_type,account_ids,metadata) VALUES($1,$2,$3,ARRAY[$4::text],jsonb_build_object('actor_id',$5::uuid,'scope',$6::text))`, g.ClientID, g.SessionID, event, g.AccountID.String(), g.UserID, g.Scope); err != nil {
		return nil, err
	}
	return g, tx.Commit(ctx)
}

func (r *MCPRepository) AuthenticateMessagingToken(ctx context.Context, hash, resource string) (*MCPGrant, error) {
	g := &MCPGrant{}
	err := r.db.QueryRow(ctx, `WITH auth_grant AS (
		SELECT g.*,c.name FROM mcp_oauth_tokens t JOIN mcp_active_chat_grants g ON g.session_id=t.session_id AND g.client_id=t.client_id AND g.scope=t.scope
		JOIN mcp_clients c ON c.id=g.client_id WHERE t.token_hash=$1 AND t.resource=$2 AND t.revoked_at IS NULL AND t.expires_at>NOW()
	), touch_session AS(UPDATE mcp_sessions s SET last_seen_at=NOW() FROM auth_grant g WHERE s.id=g.session_id AND s.last_seen_at<NOW()-INTERVAL '1 minute'),
	touch_client AS(UPDATE mcp_clients c SET last_seen_at=NOW() FROM auth_grant g WHERE g.client_id=c.id AND (c.last_seen_at IS NULL OR c.last_seen_at<NOW()-INTERVAL '1 minute'))
	SELECT account_id,user_id,client_id,session_id,scope,name FROM auth_grant`, hash, resource).Scan(&g.AccountID, &g.UserID, &g.ClientID, &g.SessionID, &g.Scope, &g.ClientName)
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
	rows, err := r.db.Query(ctx, `SELECT s.id,s.client_id,c.name,s.transport,s.status,s.first_seen_at,s.last_seen_at,s.disconnected_at FROM mcp_sessions s JOIN mcp_clients c ON c.id=s.client_id WHERE c.account_id=$1 ORDER BY s.last_seen_at DESC,s.id LIMIT 200`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	res := []*domain.MCPSession{}
	for rows.Next() {
		var v domain.MCPSession
		if err := rows.Scan(&v.ID, &v.ClientID, &v.ClientName, &v.Transport, &v.Status, &v.FirstSeenAt, &v.LastSeenAt, &v.DisconnectedAt); err != nil {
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
