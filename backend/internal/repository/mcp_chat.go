package repository

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

type MCPChatActor struct{ Account, Client, User, Session uuid.UUID }

type MCPChatSummary struct {
	ID            uuid.UUID  `json:"id"`
	Name          string     `json:"name"`
	Kind          string     `json:"kind"`
	DeviceName    string     `json:"device_name,omitempty"`
	LastMessageAt *time.Time `json:"last_message_at,omitempty"`
}

type MCPChatMessage struct {
	ReplyTo     *MCPChatQuote `json:"reply_to,omitempty"`
	ID          uuid.UUID     `json:"id"`
	ChatID      uuid.UUID     `json:"chat_id"`
	Timestamp   time.Time     `json:"timestamp"`
	Type        string        `json:"type"`
	FromMe      bool          `json:"from_me"`
	Author      string        `json:"author,omitempty"`
	Body        string        `json:"body,omitempty"`
	Unavailable bool          `json:"unavailable,omitempty"`
}

type MCPChatCursor struct {
	At *time.Time
	ID *uuid.UUID
}

func (c MCPChatCursor) Encode() string {
	if c.ID == nil {
		return ""
	}
	at := "-"
	if c.At != nil {
		at = c.At.UTC().Format(time.RFC3339Nano)
	}
	return base64.RawURLEncoding.EncodeToString([]byte(at + "|" + c.ID.String()))
}
func ParseMCPChatCursor(raw string) (MCPChatCursor, error) {
	var c MCPChatCursor
	if raw == "" {
		return c, nil
	}
	if len(raw) > 128 {
		return c, errors.New("invalid cursor")
	}
	b, e := base64.RawURLEncoding.DecodeString(raw)
	if e != nil {
		return c, e
	}
	at, id, ok := strings.Cut(string(b), "|")
	if !ok {
		return c, errors.New("invalid cursor")
	}
	v, e := uuid.Parse(id)
	if e != nil || v == uuid.Nil {
		return c, errors.New("invalid cursor")
	}
	c.ID = &v
	if at != "-" {
		t, e := time.Parse(time.RFC3339Nano, at)
		if e != nil {
			return c, e
		}
		c.At = &t
	}
	return c, nil
}

const mcpAllowedWeb = ` ((c.channel_key='whatsapp_web' OR c.channel_key LIKE 'whatsapp\_web\_group:%' ESCAPE '\')
	AND (c.jid LIKE '%@s.whatsapp.net' OR c.jid LIKE '%@lid' OR c.jid LIKE '%@g.us')
	AND c.canonical_chat_id IS NULL) `
const mcpChatName = `COALESCE(NULLIF(g.subject,''),NULLIF(ct.custom_name,''),NULLIF(ct.name,''),NULLIF(c.name,''),NULLIF(ct.push_name,''),CASE WHEN c.jid LIKE '%@s.whatsapp.net' THEN split_part(c.jid,'@',1) END,'Conversación')`
const mcpChatJoins = ` LEFT JOIN contacts ct ON ct.account_id=c.account_id AND ct.id=c.contact_id
	LEFT JOIN devices d ON d.account_id=c.account_id AND d.id=c.device_id
	LEFT JOIN chat_groups g ON g.account_id=c.account_id AND g.chat_id=c.id `

func (r *Repositories) MCPListChats(ctx context.Context, account uuid.UUID, groups bool, kind, q string, limit int, cur MCPChatCursor) ([]MCPChatSummary, string, error) {
	rows, e := r.DB().Query(ctx, `SELECT c.id,`+mcpChatName+`, CASE WHEN c.jid LIKE '%@g.us' THEN 'group' ELSE 'direct' END,COALESCE(d.name,''),c.last_message_at
		FROM chats c`+mcpChatJoins+`WHERE c.account_id=$1 AND `+mcpAllowedWeb+` AND ($2 OR c.jid NOT LIKE '%@g.us')
		AND ($3='all' OR ($3='group')=(c.jid LIKE '%@g.us')) AND ($4='' OR strpos(lower(`+mcpChatName+`),lower($4))>0)
		AND ($5::uuid IS NULL OR (COALESCE(c.last_message_at,'-infinity'),c.id)<(COALESCE($6::timestamptz,'-infinity'),$5::uuid))
		ORDER BY c.last_message_at DESC NULLS LAST,c.id DESC LIMIT $7`, account, groups, kind, q, cur.ID, cur.At, limit+1)
	if e != nil {
		return nil, "", e
	}
	defer rows.Close()
	result := []MCPChatSummary{}
	next := ""
	for rows.Next() {
		if len(result) == limit {
			last := result[limit-1]
			next = (MCPChatCursor{last.LastMessageAt, &last.ID}).Encode()
			break
		}
		var x MCPChatSummary
		if e = rows.Scan(&x.ID, &x.Name, &x.Kind, &x.DeviceName, &x.LastMessageAt); e != nil {
			return nil, "", e
		}
		result = append(result, x)
	}
	return result, next, rows.Err()
}

func (r *Repositories) MCPChatMessages(ctx context.Context, account uuid.UUID, groups bool, chat *uuid.UUID, q string, limit int, cur MCPChatCursor) ([]MCPChatMessage, string, error) {
	if chat != nil {
		var ok bool
		e := r.DB().QueryRow(ctx, `SELECT EXISTS(SELECT FROM chats c WHERE account_id=$1 AND id=$2 AND `+mcpAllowedWeb+` AND ($3 OR c.jid NOT LIKE '%@g.us'))`, account, *chat, groups).Scan(&ok)
		if e != nil {
			return nil, "", e
		}
		if !ok {
			return nil, "", pgx.ErrNoRows
		}
	}
	// Restrict the window and apply redaction before projecting message contents.
	// Author names are scoped to the selected group's cached participant snapshot.
	rows, e := r.DB().Query(ctx, `WITH page AS MATERIALIZED (
	SELECT m.id,c.id AS chat_id,m.timestamp,COALESCE(m.message_type,'text') AS kind,COALESCE(m.is_from_me,false) AS is_from_me,
		m.from_name,m.from_jid,m.quoted_message_id,m.quoted_sender,m.quoted_is_from_me,COALESCE(m.sender->>'name','') AS outbound_name, c.jid LIKE '%@g.us' AS is_group,
		mcp_chat_message_hidden(m.account_id,m.id,m.is_revoked,m.is_view_once,m.mcp_hide_after) AS hidden,
		CASE WHEN mcp_chat_message_hidden(m.account_id,m.id,m.is_revoked,m.is_view_once,m.mcp_hide_after) THEN '' ELSE COALESCE(m.body,'') END AS body
	FROM messages m JOIN chats src ON src.id=m.chat_id AND src.account_id=m.account_id
	JOIN chats c ON c.id=COALESCE(src.canonical_chat_id,src.id) AND c.account_id=src.account_id
	WHERE m.account_id=$1 AND `+mcpAllowedWeb+` AND ($2 OR c.jid NOT LIKE '%@g.us') AND ($3::uuid IS NULL OR c.id=$3)
	AND NOT EXISTS (SELECT FROM whatsapp_message_aliases a WHERE a.account_id=m.account_id AND a.alias_message_id=m.id)
	AND ($4='' OR (NOT mcp_chat_message_hidden(m.account_id,m.id,m.is_revoked,m.is_view_once,m.mcp_hide_after) AND strpos(lower(m.body),lower($4))>0))
	AND ($5::uuid IS NULL OR (m.timestamp,m.id)<($6::timestamptz,$5)) ORDER BY m.timestamp DESC,m.id DESC LIMIT $7)
	SELECT p.id,p.chat_id,p.timestamp,p.kind,p.is_from_me,
	CASE WHEN p.is_from_me THEN COALESCE(NULLIF(p.outbound_name,''),'Clarín') ELSE COALESCE(NULLIF(p.from_name,''),
		(SELECT NULLIF(member->>'name','') FROM chat_groups g CROSS JOIN LATERAL jsonb_array_elements(g.participants) member
		 WHERE p.is_group AND g.account_id=$1 AND g.chat_id=p.chat_id AND p.from_jid IN (member->>'jid',member->>'lid') LIMIT 1),CASE WHEN p.is_group THEN mcp_chat_participant_label($1,p.chat_id,p.from_jid) ELSE 'Contacto' END) END,
	p.body,p.hidden,
	(SELECT jsonb_agg(hit.preview)->0 FROM (
		SELECT jsonb_build_object('id',q.id,'author',CASE WHEN q.is_from_me THEN COALESCE(NULLIF(q.sender->>'name',''),'Clarín') ELSE COALESCE(NULLIF(q.from_name,''),
		 (SELECT NULLIF(member->>'name','') FROM chat_groups g CROSS JOIN LATERAL jsonb_array_elements(g.participants) member WHERE p.is_group AND g.account_id=$1 AND g.chat_id=p.chat_id AND q.from_jid IN (member->>'jid',member->>'lid') LIMIT 1),CASE WHEN p.is_group THEN mcp_chat_participant_label($1,p.chat_id,q.from_jid) ELSE 'Contacto' END) END,
		 'body',COALESCE(q.body,''),'type',COALESCE(q.message_type,'text')) AS preview,mcp_chat_message_hidden(q.account_id,q.id,q.is_revoked,q.is_view_once,q.mcp_hide_after) hidden
		FROM messages q JOIN chats qc ON qc.account_id=q.account_id AND qc.id=q.chat_id
		WHERE NOT p.hidden AND p.quoted_message_id IS NOT NULL AND q.account_id=$1 AND q.message_id=p.quoted_message_id AND COALESCE(qc.canonical_chat_id,qc.id)=p.chat_id
		AND (p.quoted_is_from_me IS NULL OR p.quoted_is_from_me=q.is_from_me)
		AND (NULLIF(p.quoted_sender,'') IS NULL OR p.quoted_sender=q.from_jid)
		AND NOT EXISTS(SELECT FROM whatsapp_message_aliases ma WHERE ma.account_id=q.account_id AND ma.alias_message_id=q.id)
		LIMIT 2
	) hit HAVING count(*)=1 AND NOT bool_or(hit.hidden)) FROM page p ORDER BY p.timestamp DESC,p.id DESC`, account, groups, chat, q, cur.ID, cur.At, limit+1)
	if e != nil {
		return nil, "", e
	}
	defer rows.Close()
	result := []MCPChatMessage{}
	next := ""
	for rows.Next() {
		if len(result) == limit {
			last := result[limit-1]
			next = (MCPChatCursor{&last.Timestamp, &last.ID}).Encode()
			break
		}
		var x MCPChatMessage
		if e = rows.Scan(&x.ID, &x.ChatID, &x.Timestamp, &x.Type, &x.FromMe, &x.Author, &x.Body, &x.Unavailable, &x.ReplyTo); e != nil {
			return nil, "", e
		}
		result = append(result, x)
	}
	return result, next, rows.Err()
}

type MCPChatQuote struct {
	ID         uuid.UUID `json:"id"`
	Author     string    `json:"author"`
	Body       string    `json:"body"`
	Type       string    `json:"type"`
	ProviderID string    `json:"-"`
	SenderJID  string    `json:"-"`
	FromMe     bool      `json:"-"`
}

func mcpText(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
func (q *MCPChatQuote) digest() []byte {
	fields := []any{q.ID, q.Author, q.Body, q.Type, q.ProviderID, q.SenderJID, q.FromMe}
	raw, _ := json.Marshal(fields)
	h := sha256.Sum256(raw)
	return h[:]
}
func (q *MCPChatQuote) TransportBody() string {
	if strings.TrimSpace(q.Body) != "" {
		return q.Body
	}
	return "[" + q.Type + "]"
}
func (r *Repositories) mcpQuote(ctx context.Context, account, chat, id uuid.UUID) (*MCPChatQuote, error) {
	m, e := r.Message.GetVisibleByReference(ctx, account, chat, id.String())
	if e != nil {
		return nil, e
	}
	if m == nil || m.AccountID != account || m.ChatID != chat || m.ID != id || m.IsViewOnce || m.IsRevoked || m.MessageID == "" {
		return nil, pgx.ErrNoRows
	}
	if e = r.Message.HydrateMentions(ctx, account, chat, []*domain.Message{m}); e != nil {
		return nil, e
	}
	var allowed bool
	var fallback string
	e = r.DB().QueryRow(ctx, `SELECT NOT mcp_chat_message_hidden(m.account_id,m.id,m.is_revoked,m.is_view_once,m.mcp_hide_after),CASE WHEN c.jid LIKE '%@g.us' THEN mcp_chat_participant_label(c.account_id,c.id,m.from_jid) ELSE 'Contacto' END FROM messages m JOIN chats c ON c.account_id=m.account_id AND c.id=$2 WHERE m.account_id=$1 AND m.id=$3`, account, chat, id).Scan(&allowed, &fallback)
	if e != nil {
		return nil, e
	}
	if !allowed {
		return nil, pgx.ErrNoRows
	}
	q := &MCPChatQuote{ID: id, Body: mcpText(m.Body), Type: mcpText(m.MessageType), Author: mcpText(m.FromName), ProviderID: m.MessageID, SenderJID: mcpText(m.FromJID), FromMe: m.IsFromMe}
	if q.Author == "" {
		q.Author = fallback
	}
	if q.Type == "" {
		q.Type = "text"
	}
	if q.FromMe {
		q.Author = "Clarín"
		if m.Sender != nil && m.Sender.Name != "" {
			q.Author = m.Sender.Name
		}
	}
	return q, nil
}

type MCPChatApproval struct {
	SenderUnavailable        bool          `json:"sender_unavailable,omitempty"`
	SenderSessionFingerprint string        `json:"-"`
	AccountID                uuid.UUID     `json:"account_id"`
	AccountName              string        `json:"account_name"`
	ReplyID                  *uuid.UUID    `json:"-"`
	ReplyDigest              []byte        `json:"-"`
	ReplyTo                  *MCPChatQuote `json:"reply_to,omitempty"`
	ReplyUnavailable         bool          `json:"reply_unavailable,omitempty"`
	ID                       uuid.UUID     `json:"id"`
	ChatID                   uuid.UUID     `json:"chat_id"`
	ChatName                 string        `json:"chat_name"`
	DeviceName               string        `json:"device_name"`
	Kind                     string        `json:"kind"`
	Body                     string        `json:"body"`
	State                    string        `json:"state"`
	ExpiresAt                time.Time     `json:"expires_at"`
	ClientName               string        `json:"client_name"`
	MessageID                *uuid.UUID    `json:"message_id,omitempty"`
	DeviceID                 uuid.UUID     `json:"-"`
	JID                      string        `json:"-"`
	Revision                 int64         `json:"-"`
	ClientID                 uuid.UUID     `json:"-"`
	SessionID                uuid.UUID     `json:"-"`
}

const mcpWriteGrant = `EXISTS (SELECT FROM mcp_active_chat_grants grantrow WHERE grantrow.session_id=a.session_id
	AND grantrow.account_id=a.account_id AND grantrow.user_id=a.user_id AND grantrow.client_id=a.client_id
	AND 'mcp:write'=ANY(string_to_array(grantrow.scope,' ')))`

func approvalHash(chat uuid.UUID, body string, replies ...uuid.UUID) []byte {
	for _, reply := range replies {
		body += "\x00" + reply.String()
	}
	h := sha256.Sum256([]byte(chat.String() + "\x00" + body))
	return h[:]
}
func (r *Repositories) MCPPrepareChat(ctx context.Context, p MCPChatActor, chat, key uuid.UUID, body string, groups bool, replies ...uuid.UUID) (uuid.UUID, error) {
	var reply *uuid.UUID
	var digest []byte
	if len(replies) > 1 {
		return uuid.Nil, pgx.ErrNoRows
	}
	if len(replies) == 1 {
		reply = &replies[0]
		q, e := r.mcpQuote(ctx, p.Account, chat, *reply)
		if e != nil {
			return uuid.Nil, e
		}
		digest = q.digest()
	}
	var id uuid.UUID
	e := r.DB().QueryRow(ctx, `INSERT INTO mcp_chat_approvals(account_id,client_id,session_id,user_id,chat_id,device_id,jid,binding_revision,chat_name,device_name,idempotency_key,request_hash,body,reply_to_id,reply_digest,sender_owner_id,sender_epoch_id)
	SELECT c.account_id,$2,$3,$4,c.id,c.device_id,c.jid,c.binding_revision,`+mcpChatName+`,COALESCE(d.name,''),$6,$7,$8,$10,$11,epoch.owner_id,epoch.id
	FROM chats c`+mcpChatJoins+` JOIN whatsapp_device_owner_epochs epoch ON epoch.account_id=c.account_id AND epoch.device_id=c.device_id AND epoch.ended_at IS NULL AND epoch.session_fingerprint<>'' WHERE c.account_id=$1 AND c.id=$5 AND c.device_id IS NOT NULL AND `+mcpAllowedWeb+`
	AND (c.jid NOT LIKE '%@g.us' OR ($9 AND c.binding_state='verified_continuity' AND c.whatsapp_owner_id=epoch.owner_id))
	AND EXISTS(SELECT FROM mcp_active_chat_grants x WHERE x.account_id=$1 AND x.client_id=$2 AND x.session_id=$3 AND x.user_id=$4 AND 'mcp:write'=ANY(string_to_array(x.scope,' ')))
	ON CONFLICT(session_id,idempotency_key) DO UPDATE SET idempotency_key=EXCLUDED.idempotency_key
	WHERE mcp_chat_approvals.account_id=EXCLUDED.account_id AND mcp_chat_approvals.user_id=EXCLUDED.user_id AND mcp_chat_approvals.request_hash=EXCLUDED.request_hash RETURNING id`, p.Account, p.Client, p.Session, p.User, chat, key, approvalHash(chat, body, replies...), body, groups, reply, digest).Scan(&id)
	return id, e
}

// Scope both the browser preview and MCP status to the grant. No access token is
// materialized here. Terminal responses never echo the pending message text.
func (r *Repositories) MCPGetApproval(ctx context.Context, account, user, id uuid.UUID, client, session *uuid.UUID) (*MCPChatApproval, error) {
	var a MCPChatApproval
	e := r.DB().QueryRow(ctx, `SELECT a.id,a.chat_id,a.chat_name,a.device_name,CASE WHEN a.jid LIKE '%@g.us' THEN 'group' ELSE 'direct' END,
	CASE WHEN a.state='pending' AND NOW()<a.expires_at THEN a.body ELSE '' END,
	CASE WHEN a.state='pending' AND NOW()>=a.expires_at THEN 'expired' WHEN a.state IN ('sending','uncertain') AND persisted.id IS NOT NULL THEN 'sent'
	WHEN a.state='sending' AND a.claimed_at<NOW()-interval '2 minutes' THEN 'uncertain' ELSE a.state END,
	a.expires_at,c.name,COALESCE(a.message_id,persisted.id),a.device_id,a.jid,a.binding_revision,a.client_id,a.session_id,a.reply_to_id,a.reply_digest,a.account_id,account.name,epoch.id IS NULL,COALESCE(epoch.session_fingerprint,'')
	FROM mcp_chat_approvals a JOIN mcp_clients c ON c.id=a.client_id JOIN accounts account ON account.id=a.account_id
	LEFT JOIN whatsapp_device_owner_epochs epoch ON epoch.account_id=a.account_id AND epoch.device_id=a.device_id AND epoch.id=a.sender_epoch_id AND epoch.owner_id=a.sender_owner_id AND epoch.ended_at IS NULL AND epoch.session_fingerprint<>''
	LEFT JOIN LATERAL(SELECT m.id FROM messages m WHERE m.account_id=a.account_id AND m.chat_id=a.chat_id AND m.send_operation_id=a.id AND m.sender->>'origin'='mcp' AND m.sender->>'user_id'=a.user_id::text LIMIT 1) persisted ON true
	WHERE a.account_id=$1 AND a.user_id=$2 AND a.id=$3 AND ($4::uuid IS NULL OR a.client_id=$4) AND ($5::uuid IS NULL OR a.session_id=$5) AND `+mcpWriteGrant, account, user, id, client, session).
		Scan(&a.ID, &a.ChatID, &a.ChatName, &a.DeviceName, &a.Kind, &a.Body, &a.State, &a.ExpiresAt, &a.ClientName, &a.MessageID, &a.DeviceID, &a.JID, &a.Revision, &a.ClientID, &a.SessionID, &a.ReplyID, &a.ReplyDigest, &a.AccountID, &a.AccountName, &a.SenderUnavailable, &a.SenderSessionFingerprint)
	if e == nil && a.ReplyID != nil && (a.State == "pending" || a.State == "sending") {
		q, qe := r.mcpQuote(ctx, account, a.ChatID, *a.ReplyID)
		if qe != nil && !errors.Is(qe, pgx.ErrNoRows) {
			return nil, qe
		}
		if q == nil || !bytes.Equal(a.ReplyDigest, q.digest()) {
			a.ReplyUnavailable = true
		} else {
			a.ReplyTo = q
		}
	}
	return &a, e
}

// The conditional transition is the single claim for this operation. Once
// claimed, even a provider timeout or a process crash can never cause a replay.
func (r *Repositories) MCPClaimApproval(ctx context.Context, account, user, id uuid.UUID, approve bool) (bool, error) {
	state := "cancelled"
	if approve {
		state = "sending"
	}
	tag, e := r.DB().Exec(ctx, `WITH claimed AS(UPDATE mcp_chat_approvals a SET state=CASE WHEN $4::text='sending' AND NOT EXISTS(SELECT FROM whatsapp_device_owner_epochs ep WHERE ep.account_id=a.account_id AND ep.device_id=a.device_id AND ep.id=a.sender_epoch_id AND ep.owner_id=a.sender_owner_id AND ep.ended_at IS NULL AND ep.session_fingerprint<>'') THEN 'failed' ELSE $4::text END,claimed_at=NOW(),body='' WHERE a.account_id=$1 AND a.user_id=$2 AND a.id=$3 AND a.state='pending' AND a.expires_at>NOW() AND `+mcpWriteGrant+` RETURNING account_id,user_id,id,session_id,client_id,state)
	INSERT INTO mcp_audit_events(client_id,session_id,event_type,account_ids,metadata)
	SELECT client_id,session_id,'chat_approval_'||state,ARRAY[account_id::text],jsonb_build_object('approval_id',id,'user_id',user_id) FROM claimed`, account, user, id, state)
	return tag.RowsAffected() == 1, e
}
func (r *Repositories) MCPFinishApproval(ctx context.Context, account, user, id uuid.UUID, state string, msg *uuid.UUID) error {
	if state != "sent" && state != "failed" && state != "uncertain" {
		return errors.New("invalid final state")
	}
	_, e := r.DB().Exec(ctx, `WITH finished AS(UPDATE mcp_chat_approvals SET state=$4::text,message_id=$5 WHERE account_id=$1 AND user_id=$2 AND id=$3 AND state='sending' RETURNING account_id,user_id,id,session_id,client_id)
	INSERT INTO mcp_audit_events(client_id,session_id,event_type,account_ids,metadata)
	SELECT client_id,session_id,'chat_send_'||$4::text,ARRAY[account_id::text],jsonb_build_object('approval_id',id,'user_id',user_id) FROM finished`, account, user, id, state, msg)
	return e
}

// Drop undelivered plaintext even if the grant has expired or the client never returns.
func (r *Repositories) MCPExpireChatDrafts(ctx context.Context) error {
	_, err := r.DB().Exec(ctx, `WITH expired AS(SELECT id FROM mcp_chat_approvals WHERE state='pending' AND expires_at<=NOW() ORDER BY expires_at LIMIT 250 FOR UPDATE SKIP LOCKED)
	UPDATE mcp_chat_approvals SET state='expired',body='' FROM expired WHERE mcp_chat_approvals.id=expired.id`)
	return err
}
