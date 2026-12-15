package repository

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// NoticeInput deliberately has neither a phone nor a caller-provided author.
type NoticeInput struct {
	EventID       string
	RecipientID   uuid.UUID
	Team          bool
	Purpose, Body string
	Key           uuid.UUID
	SendAt        *time.Time
}

type NoticeRecipient struct {
	ID        uuid.UUID  `json:"recipient_id"`
	Name      string     `json:"name"`
	Status    string     `json:"status,omitempty"`
	Operation *uuid.UUID `json:"operation_id,omitempty"`
	phone     string
	key       uuid.UUID
}

type NoticeResult struct {
	ID         uuid.UUID         `json:"notice_id"`
	Code       string            `json:"code"`
	Purpose    string            `json:"purpose"`
	Status     string            `json:"status"`
	SendAt     time.Time         `json:"send_at"`
	Team       bool              `json:"team"`
	Author     string            `json:"author"`
	Preview    string            `json:"preview,omitempty"`
	Recipients []NoticeRecipient `json:"recipients"`
	requester  *uuid.UUID
	body       string
	created    time.Time
}

type NoticeDirectory struct {
	Recipients []NoticeRecipient `json:"recipients"`
	Proactive  bool              `json:"proactive"`
	Delegated  bool              `json:"delegated"`
	Team       bool              `json:"team"`
	revision   int64
}

var errNoticeDenied = &MCPSendUnavailable{"El aviso no está disponible. Revisa la conexión, los permisos y los integrantes autorizados."}

// The connecting administrator and the person writing to Dot are distinct.
// The former authorizes this client and line. A private event proves the latter.
const noticeGrant = ` FROM mcp_clients c
 JOIN mcp_notice_grants a ON a.account_id=c.account_id AND a.client_id=c.id AND a.notice_revision=c.notice_revision
 JOIN mcp_authorized_event_grants g ON g.account_id=c.account_id AND g.client_id=c.id
 AND g.user_id=a.user_id AND g.session_id=a.session_id `
const noticeScope = ` c.account_id=$1 AND c.id=$2 AND a.user_id=$3 AND a.session_id=$4
 AND c.events_replies_only AND c.send_only AND (c.notice_proactive OR c.notice_delegated OR c.notice_team) `

func noticeAuthority(ctx context.Context, tx pgx.Tx, p MCPChatActor) (NoticeDirectory, error) {
	var d NoticeDirectory
	var count int
	err := tx.QueryRow(ctx, `SELECT c.notice_revision,c.notice_proactive,c.notice_delegated,c.notice_team,
 cardinality(c.events_authorized_phones)`+noticeGrant+` WHERE `+noticeScope+` FOR SHARE OF c,a`, p.Account, p.Client, p.User, p.Session).
		Scan(&d.revision, &d.Proactive, &d.Delegated, &d.Team, &count)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, errNoticeDenied
	}
	if err != nil {
		return d, err
	}
	rows, err := tx.Query(ctx, `SELECT m.id,m.name,m.phone FROM mcp_notice_members m
 JOIN mcp_clients c ON c.id=m.client_id AND c.account_id=m.account_id
 WHERE m.account_id=$1 AND m.client_id=$2 AND m.phone=ANY(c.events_authorized_phones)
 AND (NOT c.notice_team OR 'team'=ANY(m.consent_purposes))
 AND (NOT c.notice_delegated OR 'delegated'=ANY(m.consent_purposes))
 AND (NOT c.notice_proactive OR 'proactive'=ANY(m.consent_purposes)) ORDER BY m.name,m.id`, p.Account, p.Client)
	if err != nil {
		return d, err
	}
	defer rows.Close()
	for rows.Next() {
		var v NoticeRecipient
		if err = rows.Scan(&v.ID, &v.Name, &v.phone); err != nil {
			return d, err
		}
		d.Recipients = append(d.Recipients, v)
	}
	if err = rows.Err(); err != nil {
		return d, err
	}
	if len(d.Recipients) != count || count == 0 {
		return d, errNoticeDenied
	}
	return d, nil
}

func (r *Repositories) NoticeMembers(ctx context.Context, p MCPChatActor) (*NoticeDirectory, error) {
	tx, err := r.DB().Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	d, err := noticeAuthority(ctx, tx, p)
	if err != nil {
		return nil, err
	}
	return &d, tx.Commit(ctx)
}

type noticeEvent struct {
	member, message uuid.UUID
	name, body      string
	received        time.Time
}

func privateNoticeEvent(ctx context.Context, tx pgx.Tx, p MCPChatActor, id string) (noticeEvent, error) {
	var ev noticeEvent
	err := tx.QueryRow(ctx, `SELECT src.id,src.name,m.id,COALESCE(m.body,''),o.created_at FROM mcp_event_outbox o `+mcpEventMessageJoins+`
 JOIN mcp_notice_members src ON src.account_id=g.account_id AND src.client_id=g.client_id
 AND src.phone='+'||split_part(`+mcpEventSenderPN+`,'@',1)
 WHERE o.event_id=$1 AND g.account_id=$2 AND g.client_id=$3 AND g.user_id=$4 AND g.session_id=$5
 AND ch.jid NOT LIKE '%@g.us' AND NOT COALESCE(m.is_edited,false)
 AND o.status IN ('sending','delivered') AND (m.mcp_hide_after IS NULL OR m.mcp_hide_after>clock_timestamp())
 AND `+mcpEventMessageEligible+` FOR SHARE OF s,o,m,src`, id, p.Account, p.Client, p.User, p.Session).
		Scan(&ev.member, &ev.name, &ev.message, &ev.body, &ev.received)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrMCPEventUnauthorized
	}
	return ev, err
}

func (d NoticeDirectory) permits(in NoticeInput) bool {
	if in.Key == uuid.Nil || in.Team == (in.RecipientID != uuid.Nil) || strings.TrimSpace(in.Body) == "" || !utf8.ValidString(in.Body) || utf8.RuneCountInString(in.Body) > 3000 || strings.ContainsRune(in.Body, 0) {
		return false
	}
	switch in.Purpose {
	case "test", "work_suggestion":
		return d.Proactive && !in.Team && in.EventID == "" && in.SendAt == nil && (in.Purpose != "test" || in.Body == "Test de prueba")
	case "reminder", "team_notice":
		return in.EventID != "" && ((in.Team && d.Team) || (!in.Team && d.Delegated))
	}
	return false
}

func (n NoticeResult) message(name string) string {
	if n.Purpose == "test" {
		return n.body
	}
	if n.requester == nil {
		return "Dot · Asistente\n\n" + n.body
	}
	return fmt.Sprintf("De %s para %s\n\n%s", n.Author, name, n.body)
}

func (n NoticeResult) previewText() string {
	if n.requester == nil {
		return n.message(n.Recipients[0].Name)
	}
	names := make([]string, len(n.Recipients))
	for i, v := range n.Recipients {
		names[i] = v.Name
	}
	when := "Al confirmar"
	if n.SendAt.After(n.created) {
		when = n.SendAt.In(time.FixedZone("Lima", -5*60*60)).Format("02/01/2006 15:04:05") + " (Lima)"
	}
	return fmt.Sprintf("Aviso privado de %s\nPara %s\n%s\n\n%s\n\nResponde CONFIRMAR %s o CANCELAR %s.", n.Author, strings.Join(names, ", "), when, n.body, n.Code, n.Code)
}

// A retried key recovers the original audience, even after membership changes.
func (r *Repositories) PrepareNotice(ctx context.Context, p MCPChatActor, in NoticeInput) (*NoticeResult, error) {
	tx, err := r.DB().Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	d, err := noticeAuthority(ctx, tx, p)
	if err != nil {
		return nil, err
	}
	if !d.permits(in) {
		return nil, errNoticeDenied
	}
	payload, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(payload)
	var src, request *uuid.UUID
	name := "Dot"
	if in.EventID != "" {
		ev, e := privateNoticeEvent(ctx, tx, p, in.EventID)
		if e != nil {
			return nil, e
		}
		src, request, name = &ev.member, &ev.message, ev.name
	}
	var id uuid.UUID
	var hash []byte
	// Serialize duplicate preparations. No provider interaction occurs here.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, p.Client.String()+in.Key.String()); err != nil {
		return nil, err
	}
	err = tx.QueryRow(ctx, `SELECT id,request_hash FROM mcp_notices WHERE account_id=$1 AND client_id=$2 AND request_key=$3`, p.Account, p.Client, in.Key).Scan(&id, &hash)
	if err == nil {
		if !bytes.Equal(digest[:], hash) {
			return nil, ErrMCPSendConflict
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	} else {
		if in.SendAt != nil && !in.SendAt.After(time.Now()) {
			return nil, &MCPSendUnavailable{"Elige una fecha futura o bien omite la fecha para enviar al confirmar."}
		}
		var ids []uuid.UUID
		var contacts []string
		for _, v := range d.Recipients {
			if in.Team || v.ID == in.RecipientID {
				ids = append(ids, v.ID)
				contacts = append(contacts, strings.TrimPrefix(v.phone, "+")+"@s.whatsapp.net")
			}
		}
		if len(ids) == 0 {
			return nil, errNoticeDenied
		}
		blocked, e := isOutboundSuppressed(ctx, tx, p.Account, contacts)
		if e != nil {
			return nil, e
		}
		if blocked {
			return nil, &MCPSendUnavailable{"Hay un destinatario con la opción No contactar. No se ha preparado ningún envío."}
		}
		err = tx.QueryRow(ctx, `INSERT INTO mcp_notices(account_id,client_id,user_id,notice_revision,request_key,request_hash,purpose,requester_id,
 requester_name,team,body,send_at,request_message,confirmed_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,COALESCE($12::timestamptz,now()),$13,CASE WHEN $8::uuid IS NULL THEN now() END)
 RETURNING id`, p.Account, p.Client, p.User, d.revision, in.Key, digest[:], in.Purpose, src, name, in.Team, in.Body, in.SendAt, request).Scan(&id)
		if err != nil {
			return nil, err
		}
		tag, e := tx.Exec(ctx, `INSERT INTO mcp_notice_recipients(account_id,client_id,notice_id,recipient_id,name)
 SELECT account_id,client_id,$3,id,name FROM mcp_notice_members WHERE account_id=$1 AND client_id=$2 AND id=ANY($4::uuid[])`, p.Account, p.Client, id, ids)
		if e != nil {
			return nil, e
		}
		if tag.RowsAffected() != int64(len(ids)) {
			return nil, errNoticeDenied
		}
	}
	n, err := readNotice(ctx, tx, p, id, d)
	if err != nil {
		return nil, err
	}
	n.Preview = n.previewText()
	if utf8.RuneCountInString(n.Preview) > 4096 {
		return nil, &MCPSendUnavailable{"Acorta el texto para que la vista previa completa quepa en un mensaje."}
	}
	return n, tx.Commit(ctx)
}

func (r *Repositories) ConfirmNotice(ctx context.Context, p MCPChatActor, id uuid.UUID, event string) (*NoticeResult, error) {
	return r.changeNotice(ctx, p, id, event, false)
}
func (r *Repositories) CancelNotice(ctx context.Context, p MCPChatActor, id uuid.UUID, event string) (*NoticeResult, error) {
	return r.changeNotice(ctx, p, id, event, true)
}

func (r *Repositories) changeNotice(ctx context.Context, p MCPChatActor, id uuid.UUID, event string, cancel bool) (*NoticeResult, error) {
	tx, err := r.DB().Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	d, err := noticeAuthority(ctx, tx, p)
	if err != nil {
		return nil, err
	}
	ev, err := privateNoticeEvent(ctx, tx, p, event)
	if err != nil {
		return nil, err
	}
	var requestMsg *uuid.UUID
	err = tx.QueryRow(ctx, `SELECT request_message FROM mcp_notices WHERE account_id=$1 AND client_id=$2 AND user_id=$3 AND id=$4 AND notice_revision=$5 FOR UPDATE`, p.Account, p.Client, p.User, id, d.revision).Scan(&requestMsg)
	if err != nil {
		return nil, errNoticeDenied
	}
	n, err := readNotice(ctx, tx, p, id, d)
	if err != nil {
		return nil, err
	}
	command := "CONFIRMAR "
	if cancel {
		command = "CANCELAR "
	}
	if !strings.EqualFold(strings.TrimSpace(ev.body), command+n.Code) || ev.received.Before(n.created) {
		return nil, ErrMCPEventUnauthorized
	}
	if cancel {
		// All current members can stop unclaimed sends, including someone else's.
		if n.Status == "cancelled" {
			return n, nil
		}
		pending := false
		for _, v := range n.Recipients {
			if v.Operation == nil {
				pending = true
			}
		}
		if !pending {
			return nil, &MCPSendUnavailable{"Todos los envíos ya se iniciaron. No es posible retirarlos."}
		}
		_, err = tx.Exec(ctx, `UPDATE mcp_notices SET cancelled_at=clock_timestamp(),cancelled_by=$4 WHERE account_id=$1 AND client_id=$2 AND id=$3`, p.Account, p.Client, id, ev.member)
	} else {
		if requestMsg == nil || n.requester == nil || *n.requester != ev.member || ev.message == *requestMsg || n.Status == "cancelled" {
			return nil, ErrMCPEventUnauthorized
		}
		if n.Status == "ready" {
			return n, nil
		}
		if n.Status != "pending_confirmation" {
			return nil, errNoticeDenied
		}
		// Never trust the model's assertion that it displayed the audience and text.
		var shown bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM mcp_direct_sends a
 JOIN mcp_event_outbox o ON o.account_id=a.account_id AND o.event_id=a.event_reply_id
 JOIN messages m ON m.account_id=a.account_id AND m.chat_id=a.chat_id AND m.id=a.message_id
 WHERE a.account_id=$1 AND a.client_id=$2 AND a.user_id=$3 AND o.message_id=$4
 AND a.state='sent' AND m.body=$5 AND m.is_from_me AND a.reserved_at<=$6
 AND m.timestamp<=$6 AND m.created_at<=$6 AND NOT COALESCE(m.is_edited,false)
 AND NOT mcp_chat_message_hidden(m.account_id,m.id,m.is_revoked,m.is_view_once,m.mcp_hide_after)
 AND (m.mcp_hide_after IS NULL OR m.mcp_hide_after>clock_timestamp())
 FOR SHARE OF m)`, p.Account, p.Client, p.User, *requestMsg, n.previewText(), ev.received).Scan(&shown)
		if err != nil {
			return nil, err
		}
		if !shown {
			return nil, &MCPSendUnavailable{"Primero envía la vista previa exacta al chat privado original y solicita una nueva confirmación."}
		}
		_, err = tx.Exec(ctx, `UPDATE mcp_notices SET confirmed_at=clock_timestamp(),confirmation_message=$4 WHERE account_id=$1 AND client_id=$2 AND id=$3`, p.Account, p.Client, id, ev.message)
	}
	if err != nil {
		return nil, err
	}
	n, err = readNotice(ctx, tx, p, id, d)
	if err != nil {
		return nil, err
	}
	return n, tx.Commit(ctx)
}
