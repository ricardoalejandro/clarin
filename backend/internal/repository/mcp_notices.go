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
	// Omit false so retries of earlier delegated notices keep their request hash.
	Self bool `json:",omitempty"`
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
	ID               uuid.UUID         `json:"notice_id"`
	Code             string            `json:"code"`
	Purpose          string            `json:"purpose"`
	Status           string            `json:"status"`
	SendAt           time.Time         `json:"send_at"`
	Team             bool              `json:"team"`
	Self             bool              `json:"self,omitempty"`
	Author           string            `json:"author"`
	Preview          string            `json:"preview,omitempty"`
	ConfirmationHint string            `json:"confirmation_hint,omitempty"`
	Recipients       []NoticeRecipient `json:"recipients"`
	requester        *uuid.UUID
	body             string
	created          time.Time
}

type NoticeDirectory struct {
	Recipients []NoticeRecipient `json:"recipients"`
	Proactive  bool              `json:"proactive"`
	Delegated  bool              `json:"delegated"`
	Self       bool              `json:"self"`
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
const noticeMemberGrant = noticeGrant + `
 JOIN mcp_event_session_grants e ON e.session_id=g.session_id AND e.account_id=g.account_id
 AND e.client_id=g.client_id AND e.user_id=g.user_id AND e.events_revision=g.events_revision AND e.revoked_at IS NULL `
const noticeScope = ` c.account_id=$1 AND c.id=$2 AND a.user_id=$3 AND a.session_id=$4
 AND c.events_replies_only AND c.send_only AND (c.notice_proactive OR c.notice_delegated OR c.notice_team) `

func noticeAuthority(ctx context.Context, tx pgx.Tx, p MCPChatActor) (NoticeDirectory, error) {
	var d NoticeDirectory
	var count int
	err := tx.QueryRow(ctx, `SELECT c.notice_revision,c.notice_proactive,c.notice_delegated,c.notice_team,
 c.notice_delegated AND e.include_member_services,cardinality(c.events_authorized_phones)`+noticeMemberGrant+`
 WHERE `+noticeScope+` FOR SHARE OF c,a,e`, p.Account, p.Client, p.User, p.Session).
		Scan(&d.revision, &d.Proactive, &d.Delegated, &d.Team, &d.Self, &count)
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

// Self reminders must never accept a caller-selected recipient or an immediate send.
func (in NoticeInput) ValidAudience() bool {
	if in.Self {
		return !in.Team && in.RecipientID == uuid.Nil && in.Purpose == "reminder" && in.EventID != "" && in.SendAt != nil
	}
	return in.Team != (in.RecipientID != uuid.Nil)
}

func (d NoticeDirectory) permits(in NoticeInput) bool {
	if in.Key == uuid.Nil || !in.ValidAudience() || strings.TrimSpace(in.Body) == "" || !utf8.ValidString(in.Body) || utf8.RuneCountInString(in.Body) > 3000 || strings.ContainsRune(in.Body, 0) {
		return false
	}
	if in.Self {
		return d.Delegated && d.Self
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
	if n.Self {
		return "Dot · Recordatorio\n\n" + n.body
	}
	if n.Purpose == "test" {
		return n.body
	}
	if n.requester == nil {
		return "Dot · Asistente\n\n" + n.body
	}
	return fmt.Sprintf("De %s para %s\n\n%s", n.Author, name, n.body)
}

func (n NoticeResult) previewText() string {
	return n.previewWithPrompt("Responde «sí» u «OK» para confirmar.")
}

func (n NoticeResult) legacyPreview() string {
	return n.previewWithPrompt(fmt.Sprintf("Responde CONFIRMAR %s o CANCELAR %s.", n.Code, n.Code))
}

func (n NoticeResult) previewWithPrompt(prompt string) string {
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
	return fmt.Sprintf("Aviso privado de %s\nPara %s\n%s\n\n%s\n\n%s", n.Author, strings.Join(names, ", "), when, n.body, prompt)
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
	if in.Self && !d.Self {
		return nil, &MCPSendUnavailable{"Para recordatorios personales, activa los encargos individuales y vuelve a autorizar la conexión con los permisos actualizados."}
	}
	if !d.permits(in) {
		return nil, errNoticeDenied
	}
	payload, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(payload)
	var src, request, confirmation *uuid.UUID
	recipient := in.RecipientID
	name := "Dot"
	if in.EventID != "" {
		ev, e := privateNoticeEvent(ctx, tx, p, in.EventID)
		if e != nil {
			return nil, e
		}
		src, request, name = &ev.member, &ev.message, ev.name
		if in.Self {
			// Only the verified requester can receive this scheduled message.
			// The private request is the one-use authorization. All other
			// delegated notices require a distinct reply to the preview.
			recipient = ev.member
			confirmation = request
		}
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
			if in.Team || v.ID == recipient {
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
 requester_name,team,body,send_at,request_message,confirmation_message,confirmed_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,COALESCE($12::timestamptz,now()),$13,$14,
 CASE WHEN $8::uuid IS NULL OR $14::uuid IS NOT NULL THEN clock_timestamp() END)
 ON CONFLICT (account_id,client_id,confirmation_message) DO NOTHING
 RETURNING id`, p.Account, p.Client, p.User, d.revision, in.Key, digest[:], in.Purpose, src, name, in.Team, in.Body, in.SendAt, request, confirmation).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, &MCPSendUnavailable{"Este mensaje ya autorizó un aviso. Reutiliza la clave original para recuperarlo."}
		}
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
	if !n.Self {
		n.Preview = n.previewText()
	}
	if n.Status == "pending_confirmation" {
		n.ConfirmationHint = "Envía preview sin cambios al solicitante. Cuando responda sí, OK, bien, continúa, bien continúa o listo, llama a confirm_whatsapp_notice con notice_id y el event_id de su respuesta. No pidas código ni aprobación de otra persona. Si hay varios avisos, pide que responda citando la vista previa."
	}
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
	var requestMsg, confirmedBy *uuid.UUID
	err = tx.QueryRow(ctx, `SELECT request_message,confirmation_message FROM mcp_notices WHERE account_id=$1 AND client_id=$2 AND user_id=$3 AND id=$4 AND notice_revision=$5 FOR UPDATE`, p.Account, p.Client, p.User, id, d.revision).Scan(&requestMsg, &confirmedBy)
	if err != nil {
		return nil, errNoticeDenied
	}
	n, err := readNotice(ctx, tx, p, id, d)
	if err != nil {
		return nil, err
	}
	if ev.received.Before(n.created) {
		return nil, ErrMCPEventUnauthorized
	}
	if cancel {
		if n.Self && *n.requester != ev.member {
			return nil, ErrMCPEventUnauthorized
		}
		if !strings.EqualFold(strings.TrimSpace(ev.body), "CANCELAR "+n.Code) {
			return nil, ErrMCPEventUnauthorized
		}
		// Any member can still stop an unclaimed delegated or team notice.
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
		legacy := strings.EqualFold(strings.TrimSpace(ev.body), "CONFIRMAR "+n.Code)
		if !legacy && !noticeAffirmative(ev.body) {
			return nil, &MCPSendUnavailable{"Para confirmar, responde «sí» u «OK» a la vista previa en el mismo chat privado."}
		}
		if confirmedBy != nil {
			if *confirmedBy == ev.message && (n.Status == "ready" || n.Status == "partial" || n.Status == "dispatched") {
				return n, nil
			}
			return nil, ErrMCPEventUnauthorized
		}
		if n.Status != "pending_confirmation" {
			return nil, errNoticeDenied
		}
		if err = verifyNoticePreview(ctx, tx, p, d.revision, ev, id, legacy); err != nil {
			return nil, err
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
