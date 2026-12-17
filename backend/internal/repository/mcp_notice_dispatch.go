package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type noticeDispatchKey struct{}
type noticeDispatch struct {
	owner                      *ownerDelivery
	NoticeID, RecipientID, Key uuid.UUID
	Phone, Body                string
}

func noticeFromContext(ctx context.Context) *noticeDispatch {
	n, _ := ctx.Value(noticeDispatchKey{}).(*noticeDispatch)
	return n
}

// Never allow a stale authorization to acquire a new recipient. This check
// runs again under row locks at the existing pre-provider reservation boundary.
func (n *noticeDispatch) validate(ctx context.Context, db mcpSendQueryer, p MCPChatActor, lock bool) error {
	if n.owner != nil {
		return n.validateOwner(ctx, db, p, lock)
	}
	q := `SELECT x.purpose,x.requester_id,x.requester_name,x.body,m.name,
 COALESCE(x.request_message=x.confirmation_message,false)` + noticeMemberGrant + `
 JOIN mcp_notices x ON x.account_id=c.account_id AND x.client_id=c.id AND x.notice_revision=c.notice_revision AND x.user_id=g.user_id
 JOIN mcp_notice_recipients r ON r.account_id=c.account_id AND r.client_id=c.id AND r.notice_id=x.id
 JOIN mcp_notice_members m ON m.account_id=c.account_id AND m.client_id=c.id AND m.id=r.recipient_id
 WHERE ` + noticeScope + ` AND x.id=$5 AND r.recipient_id=$6 AND r.send_key=$7 AND m.phone=$8
 AND m.phone=ANY(c.events_authorized_phones) AND m.name=r.name
 AND (CASE WHEN x.team THEN 'team' WHEN x.requester_id IS NULL THEN 'proactive' ELSE 'delegated' END)=ANY(m.consent_purposes)
 AND x.confirmed_at IS NOT NULL AND x.cancelled_at IS NULL AND x.send_at<=clock_timestamp()
 AND (x.request_message IS DISTINCT FROM x.confirmation_message OR x.requester_id IS NULL
   OR (e.include_member_services AND NOT x.team AND x.purpose='reminder' AND x.requester_id=r.recipient_id))
 AND CASE WHEN x.team THEN c.notice_team WHEN x.requester_id IS NULL THEN c.notice_proactive ELSE c.notice_delegated END
 AND (x.requester_id IS NULL OR EXISTS (SELECT FROM mcp_notice_members src WHERE src.account_id=c.account_id
   AND src.client_id=c.id AND src.id=x.requester_id AND src.name=x.requester_name AND src.phone=ANY(c.events_authorized_phones)))`
	if lock {
		q += " FOR SHARE OF c,a,e,x,r,m"
	}
	var saved NoticeResult
	var name string
	err := db.QueryRow(ctx, q, p.Account, p.Client, p.User, p.Session, n.NoticeID, n.RecipientID, n.Key, n.Phone).
		Scan(&saved.Purpose, &saved.requester, &saved.Author, &saved.body, &name, &saved.Self)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && saved.message(name) != n.Body {
		return errNoticeDenied
	}
	return err
}

func readNotice(ctx context.Context, tx pgx.Tx, p MCPChatActor, id uuid.UUID, d NoticeDirectory) (*NoticeResult, error) {
	n := &NoticeResult{ID: id}
	err := tx.QueryRow(ctx, `SELECT code,purpose,requester_id,requester_name,team,body,created_at,send_at,
 COALESCE(request_message=confirmation_message,false),
 CASE WHEN cancelled_at IS NOT NULL THEN 'cancelled'
 WHEN confirmed_at IS NOT NULL THEN 'ready'
 WHEN created_at<clock_timestamp()-interval '30 minutes' THEN 'expired'
 ELSE 'pending_confirmation' END
 FROM mcp_notices WHERE account_id=$1 AND client_id=$2 AND user_id=$3 AND id=$4 AND notice_revision=$5`, p.Account, p.Client, p.User, id, d.revision).
		Scan(&n.Code, &n.Purpose, &n.requester, &n.Author, &n.Team, &n.body, &n.created, &n.SendAt, &n.Self, &n.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNoticeDenied
	}
	if err != nil {
		return nil, err
	}
	// Provider receipts can arrive after the original request timed out.
	rows, err := tx.Query(ctx, `SELECT r.recipient_id,r.name,r.send_key,a.id,
 CASE WHEN msg.status IN ('delivered','read','played') THEN 'delivered'
 WHEN msg.status='failed' THEN 'failed'
 WHEN a.state='sent' OR msg.id IS NOT NULL THEN 'provider_accepted'
 WHEN a.state='uncertain' OR a.reserved_at < now()-interval '2 minutes' THEN 'unknown'
 WHEN a.id IS NOT NULL THEN 'sending'
 ELSE COALESCE(r.failure,'queued') END
 FROM mcp_notice_recipients r LEFT JOIN mcp_direct_sends a ON a.account_id=r.account_id AND a.client_id=r.client_id
 AND a.notice_id=r.notice_id AND a.notice_recipient_id=r.recipient_id
 LEFT JOIN LATERAL (SELECT m.id,m.status FROM messages m WHERE m.account_id=a.account_id AND m.chat_id=a.chat_id AND m.is_from_me
 AND (m.id=a.message_id OR (a.message_id IS NULL AND m.send_operation_id=a.id AND m.sender->>'origin'='mcp')) LIMIT 1) msg ON true
 WHERE r.account_id=$1 AND r.client_id=$2 AND r.notice_id=$3 ORDER BY r.name,r.recipient_id`, p.Account, p.Client, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	active := map[uuid.UUID]NoticeRecipient{}
	for _, v := range d.Recipients {
		active[v.ID] = v
	}
	if n.requester != nil && active[*n.requester].Name != n.Author && n.Status != "cancelled" {
		n.Status = "blocked"
	}
	claimed := 0
	for rows.Next() {
		var v NoticeRecipient
		if err = rows.Scan(&v.ID, &v.Name, &v.key, &v.Operation, &v.Status); err != nil {
			return nil, err
		}
		current := active[v.ID]
		v.phone = current.phone
		switch {
		case v.Operation != nil:
			claimed++
		case n.Status != "ready":
			v.Status = n.Status
		case current.Name != v.Name:
			v.Status = "blocked"
		}
		n.Recipients = append(n.Recipients, v)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(n.Recipients) == 0 {
		return nil, errNoticeDenied
	}
	if n.Self && (n.requester == nil || n.Team || n.Purpose != "reminder" || len(n.Recipients) != 1 || n.Recipients[0].ID != *n.requester) {
		return nil, errNoticeDenied
	}
	if claimed == len(n.Recipients) {
		n.Status = "dispatched"
	} else if claimed > 0 && n.Status == "ready" {
		n.Status = "partial"
	}
	return n, nil
}

func (r *Repositories) NoticeStatus(ctx context.Context, p MCPChatActor, id uuid.UUID) (*NoticeResult, error) {
	tx, err := r.DB().Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	d, err := noticeAuthority(ctx, tx, p)
	if err != nil {
		return nil, err
	}
	n, err := readNotice(ctx, tx, p, id, d)
	if err != nil {
		return nil, err
	}
	return n, tx.Commit(ctx)
}

type PendingNotice struct {
	ID         uuid.UUID `json:"notice_id"`
	Code       string    `json:"code"`
	SendAt     time.Time `json:"send_at"`
	Author     string    `json:"author"`
	Recipients []string  `json:"recipients"`
	Confirmed  bool      `json:"confirmed"`
}

func (r *Repositories) ListNotices(ctx context.Context, p MCPChatActor, event string) ([]PendingNotice, error) {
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
	// Give teammates the cancellation code without exposing anyone else's text.
	rows, err := tx.Query(ctx, `SELECT n.id,n.code,n.send_at,n.requester_name,array_agg(r.name ORDER BY r.name),n.confirmed_at IS NOT NULL
 FROM mcp_notices n JOIN mcp_notice_recipients r ON r.account_id=n.account_id AND r.client_id=n.client_id AND r.notice_id=n.id
 WHERE n.account_id=$1 AND n.client_id=$2 AND n.user_id=$3 AND n.notice_revision=$4 AND n.cancelled_at IS NULL
 AND (n.confirmation_message IS NULL OR n.confirmation_message<>n.request_message OR n.requester_id=$5)
 AND (n.confirmed_at IS NOT NULL OR n.created_at>=clock_timestamp()-interval '30 minutes')
 AND NOT EXISTS(SELECT FROM mcp_direct_sends a WHERE a.account_id=n.account_id AND a.client_id=n.client_id
 AND a.notice_id=n.id AND a.notice_recipient_id=r.recipient_id)
 GROUP BY n.account_id,n.client_id,n.id ORDER BY n.send_at,n.id LIMIT 100`, p.Account, p.Client, p.User, d.revision, ev.member)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[PendingNotice])
	if err != nil {
		return nil, err
	}
	return list, tx.Commit(ctx)
}

type resolveNoticePhone func(context.Context, MCPChatActor, string, uuid.UUID) (uuid.UUID, error)
type sendPrivateMessage func(context.Context, MCPChatActor, uuid.UUID, uuid.UUID, string, bool, ...uuid.UUID) (*MCPSendResult, error)

// Dot owns the clock. No database worker scans or dispatches these records.
func (r *Repositories) DispatchNotice(ctx context.Context, p MCPChatActor, id uuid.UUID, resolve resolveNoticePhone, send sendPrivateMessage) (*NoticeResult, error) {
	n, err := r.NoticeStatus(ctx, p, id)
	if err != nil {
		return nil, err
	}
	if n.Status == "dispatched" {
		return n, nil
	}
	if n.Status != "ready" && n.Status != "partial" {
		return nil, errNoticeDenied
	}
	if n.SendAt.After(time.Now()) {
		return nil, &MCPSendUnavailable{"Todavía no es la hora confirmada para este aviso."}
	}
	for _, v := range n.Recipients {
		if v.Operation != nil || v.phone == "" || v.Status == "blocked" {
			continue
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		dispatch := &noticeDispatch{NoticeID: id, RecipientID: v.ID, Key: v.key, Phone: v.phone, Body: n.message(v.Name)}
		c := context.WithValue(ctx, noticeDispatchKey{}, dispatch)
		chat, e := resolve(c, p, v.phone, v.key)
		if e == nil {
			_, e = send(c, p, chat, v.key, dispatch.Body, false)
		}
		if e != nil {
			// A reservation always takes precedence over a transient preflight error.
			// Never retry a provider ambiguity here or with a fresh key.
			failure := "failed"
			var limit *MCPRateLimitError
			var denied *MCPSendUnavailable
			if errors.As(e, &limit) {
				failure = "rate_limited"
			} else if errors.As(e, &denied) {
				failure = "blocked"
			}
			if _, err = r.DB().Exec(ctx, `UPDATE mcp_notice_recipients SET failure=$5 WHERE account_id=$1 AND client_id=$2 AND notice_id=$3 AND recipient_id=$4`, p.Account, p.Client, id, v.ID, failure); err != nil {
				return nil, err
			}
			if failure == "rate_limited" {
				break
			}
		}
	}
	return r.NoticeStatus(ctx, p, id)
}
