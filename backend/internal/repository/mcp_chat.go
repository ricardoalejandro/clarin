package repository

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

type MCPChatActor struct{ Account, Client, User, Session uuid.UUID }

type MCPChatSummary struct {
	ContactPhone  *string    `json:"contact_phone"`
	IsSelfChat    *bool      `json:"is_self_chat"`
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
	At     *time.Time
	ID     *uuid.UUID
	filter string
}

func (c MCPChatCursor) Encode() string {
	if c.ID == nil {
		return ""
	}
	at := "-"
	if c.At != nil {
		at = c.At.UTC().Format(time.RFC3339Nano)
	}
	position := base64.RawURLEncoding.EncodeToString([]byte(at + "|" + c.ID.String()))
	if c.filter == "" {
		return position
	}
	return "v2." + c.filter + "." + position
}
func ParseMCPChatCursor(raw string) (MCPChatCursor, error) {
	var c MCPChatCursor
	if raw == "" {
		return c, nil
	}
	if len(raw) > 128 {
		return c, errors.New("invalid cursor")
	}
	if strings.HasPrefix(raw, "v2.") {
		filter, position, ok := strings.Cut(raw[3:], ".")
		digest, err := base64.RawURLEncoding.Strict().DecodeString(filter)
		if !ok || err != nil || len(digest) != 16 {
			return c, errors.New("invalid cursor")
		}
		c.filter, raw = filter, position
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
	if at == "-" && c.filter != "" {
		return c, errors.New("invalid message cursor")
	}
	if at != "-" {
		t, e := time.Parse(time.RFC3339Nano, at)
		if e != nil {
			return c, e
		}
		c.At = &t
	}
	return c, nil
}

const mcpAllowedWeb = ` (` + whatsAppWebChannelSQL + `
	AND (c.jid LIKE '%@s.whatsapp.net' OR c.jid LIKE '%@lid' OR c.jid LIKE '%@g.us')
	AND c.canonical_chat_id IS NULL) `
const mcpChatName = `COALESCE(NULLIF(g.subject,''),NULLIF(ct.custom_name,''),NULLIF(ct.name,''),NULLIF(c.name,''),NULLIF(ct.push_name,''),CASE WHEN c.jid LIKE '%@s.whatsapp.net' THEN split_part(c.jid,'@',1) END,'Conversación')`
const mcpChatJoins = ` LEFT JOIN contacts ct ON ct.account_id=c.account_id AND ct.id=c.contact_id
	LEFT JOIN devices d ON d.account_id=c.account_id AND d.id=c.device_id
	LEFT JOIN chat_groups g ON g.account_id=c.account_id AND g.chat_id=c.id `

const mcpHistoryGrant = `EXISTS (SELECT FROM mcp_active_chat_grants_v2 g WHERE g.account_id=$1 AND g.client_id=$8 AND g.user_id=$9 AND g.session_id=$10 AND 'mcp:read'=ANY(string_to_array(g.scope,' ')))`

func (r *Repositories) MCPListChats(ctx context.Context, actor MCPChatActor, groups bool, kind, q string, limit int, cur MCPChatCursor) ([]MCPChatSummary, string, error) {
	if cur.filter != "" {
		return nil, "", errors.New("message cursor cannot be used to list chats")
	}
	rows, e := r.DB().Query(ctx, `SELECT c.id,`+mcpChatName+`, CASE WHEN c.jid LIKE '%@g.us' THEN 'group' ELSE 'direct' END,COALESCE(d.name,''),c.last_message_at,
		CASE WHEN peer.pn ~ '^[1-9][0-9]{6,14}@s[.]whatsapp[.]net$' THEN '+'||split_part(peer.pn,'@',1) END,
		CASE WHEN c.jid=owner.own_lid THEN true WHEN peer.pn ~ '^[1-9][0-9]{6,14}@s[.]whatsapp[.]net$' AND owner.own_pn IS NOT NULL THEN peer.pn=owner.own_pn END
		FROM chats c`+mcpChatJoins+`
		LEFT JOIN whatsapp_conversation_owners owner ON owner.account_id=c.account_id AND owner.id=c.whatsapp_owner_id AND c.jid NOT LIKE '%@g.us'
		LEFT JOIN whatsapp_device_owner_epochs epoch ON epoch.account_id=c.account_id AND epoch.device_id=c.device_id AND epoch.owner_id=owner.id AND epoch.ended_at IS NULL
		LEFT JOIN whatsapp_identity_scopes scope ON scope.account_id=epoch.account_id AND scope.device_id=epoch.device_id AND scope.session_fingerprint=epoch.session_fingerprint
		LEFT JOIN whatsapp_peer_identity_aliases pair ON pair.account_id=scope.account_id AND pair.device_id=scope.device_id AND pair.session_generation=scope.session_generation AND pair.lid_jid=c.jid
		CROSS JOIN LATERAL(SELECT CASE WHEN c.jid LIKE '%@s.whatsapp.net' THEN c.jid WHEN c.jid=owner.own_lid THEN owner.own_pn ELSE pair.pn_jid END AS pn) peer
		WHERE c.account_id=$1 AND `+mcpHistoryGrant+` AND `+mcpAllowedWeb+` AND ($2 OR c.jid NOT LIKE '%@g.us')
		AND ($3='all' OR ($3='group')=(c.jid LIKE '%@g.us')) AND ($4='' OR strpos(lower(`+mcpChatName+`),lower($4))>0)
		AND ($5::uuid IS NULL OR (COALESCE(c.last_message_at,'-infinity'),c.id)<(COALESCE($6::timestamptz,'-infinity'),$5::uuid))
		ORDER BY c.last_message_at DESC NULLS LAST,c.id DESC LIMIT $7`, actor.Account, groups, kind, q, cur.ID, cur.At, limit+1, actor.Client, actor.User, actor.Session)
	if e != nil {
		return nil, "", e
	}
	defer rows.Close()
	result := []MCPChatSummary{}
	next := ""
	for rows.Next() {
		if len(result) == limit {
			last := result[limit-1]
			next = (MCPChatCursor{At: last.LastMessageAt, ID: &last.ID}).Encode()
			break
		}
		var x MCPChatSummary
		if e = rows.Scan(&x.ID, &x.Name, &x.Kind, &x.DeviceName, &x.LastMessageAt, &x.ContactPhone, &x.IsSelfChat); e != nil {
			return nil, "", e
		}
		result = append(result, x)
	}
	return result, next, rows.Err()
}

// MCPMessageWindow selects messages in [Since, Until). A nil endpoint is unbounded.
type MCPMessageWindow struct {
	Since, Until *time.Time
}

func (w MCPMessageWindow) cursorFilter(account uuid.UUID, groups bool, chat *uuid.UUID, q string) (string, error) {
	if w.Since == nil && w.Until == nil {
		return "", nil // Keep legacy cursors for queries without a date filter.
	}
	if w.Since != nil && w.Until != nil && !w.Since.Before(*w.Until) {
		return "", errors.New("invalid message window")
	}
	var since, until string
	if w.Since != nil {
		since = w.Since.UTC().Format(time.RFC3339Nano)
	}
	if w.Until != nil {
		until = w.Until.UTC().Format(time.RFC3339Nano)
	}
	filters, err := json.Marshal([]any{account, groups, chat, q, since, until})
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(filters)
	return base64.RawURLEncoding.EncodeToString(digest[:16]), nil
}

// PostgreSQL stores message instants at microsecond precision. Both >= and <
// must compare against the next representable instant for fractional bounds.
func messageWindowSQLTime(t time.Time) time.Time {
	us := t.Truncate(time.Microsecond)
	if us.Before(t) {
		return us.Add(time.Microsecond)
	}
	return us
}

func (r *Repositories) MCPChatMessages(ctx context.Context, actor MCPChatActor, groups bool, chat *uuid.UUID, q string, limit int, cur MCPChatCursor, windows ...MCPMessageWindow) ([]MCPChatMessage, string, error) {
	account := actor.Account
	var window MCPMessageWindow
	if len(windows) > 1 {
		return nil, "", errors.New("only one message window may be specified")
	}
	if len(windows) == 1 {
		window = windows[0]
	}
	filter, err := window.cursorFilter(account, groups, chat, q)
	if err != nil {
		return nil, "", err
	}
	if cur.ID != nil && (cur.filter != filter || cur.At == nil) {
		return nil, "", errors.New("cursor does not match the message filters")
	}
	if chat != nil {
		var ok bool
		e := r.DB().QueryRow(ctx, `SELECT EXISTS(SELECT FROM chats c JOIN mcp_active_chat_grants_v2 g ON g.account_id=c.account_id
		 WHERE c.account_id=$1 AND c.id=$2 AND g.client_id=$4 AND g.user_id=$5 AND g.session_id=$6 AND 'mcp:read'=ANY(string_to_array(g.scope,' '))
		 AND `+mcpAllowedWeb+` AND ($3 OR c.jid NOT LIKE '%@g.us'))`, account, *chat, groups, actor.Client, actor.User, actor.Session).Scan(&ok)
		if e != nil {
			return nil, "", e
		}
		if !ok {
			return nil, "", pgx.ErrNoRows
		}
	}
	args := []any{account, groups, chat, q, cur.ID, cur.At, limit + 1, actor.Client, actor.User, actor.Session}
	datePredicate := ""
	if window.Since != nil {
		args = append(args, messageWindowSQLTime(*window.Since))
		datePredicate += " AND m.timestamp >= $" + strconv.Itoa(len(args)) + "::timestamptz"
	}
	if window.Until != nil {
		args = append(args, messageWindowSQLTime(*window.Until))
		datePredicate += " AND m.timestamp < $" + strconv.Itoa(len(args)) + "::timestamptz"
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
	WHERE m.account_id=$1 AND `+mcpHistoryGrant+` AND `+mcpAllowedWeb+` AND ($2 OR c.jid NOT LIKE '%@g.us') AND ($3::uuid IS NULL OR c.id=$3)`+datePredicate+`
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
	) hit HAVING count(*)=1 AND NOT bool_or(hit.hidden)) FROM page p ORDER BY p.timestamp DESC,p.id DESC`, args...)
	if e != nil {
		return nil, "", e
	}
	defer rows.Close()
	result := []MCPChatMessage{}
	next := ""
	for rows.Next() {
		if len(result) == limit {
			last := result[limit-1]
			next = (MCPChatCursor{At: &last.Timestamp, ID: &last.ID, filter: filter}).Encode()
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
