package repository

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

// The task pins the member UUID when it is configured. Never select the first
// member of a team, substitute a new number, or take a destination from a file.
type ownerDelivery struct {
	actor              MCPChatActor
	fileID, name, mime string
	asDocument         bool
}

func (o *ownerDelivery) matchesFile(ctx context.Context) bool {
	f, ok := domain.MCPChatFileFromContext(ctx)
	if !ok {
		return o.fileID == ""
	}
	return o.fileID != "" && o.fileID == f.ID && o.name == f.Name &&
		o.mime == f.MIME && o.asDocument == f.AsDocument
}

func (n *noticeDispatch) ownerID() *uuid.UUID {
	if n == nil || n.owner == nil {
		return nil
	}
	return &n.RecipientID
}

// Recheck the live grant and the original recipient during resolution, again
// before a media upload and under locks at the final provider reservation.
func (n *noticeDispatch) validateOwner(ctx context.Context, db mcpSendQueryer, p MCPChatActor, lock bool) error {
	if n.owner.actor != p {
		return errNoticeDenied
	}
	q := `SELECT 1` + noticeGrant + `
        JOIN mcp_notice_members m ON m.account_id=c.account_id AND m.client_id=c.id
        WHERE ` + noticeScope + ` AND c.notice_proactive AND g.device_status='connected'
        AND cardinality(c.events_authorized_phones)=1 AND m.id=$5 AND m.phone=$6
        AND m.phone=ANY(c.events_authorized_phones) AND 'proactive'=ANY(m.consent_purposes)
        AND m.consented_at IS NOT NULL AND m.consented_by IS NOT NULL`
	if lock {
		q += " FOR SHARE OF c,a,m"
	}
	var ok int
	err := db.QueryRow(ctx, q, p.Account, p.Client, p.User, p.Session, n.RecipientID, n.Phone).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNoticeDenied
	}
	return err
}

// SendOwnerMessage is called at execution time, once per task output. The
// regular sender owns file validation, quota, idempotency and provider receipts.
func (r *Repositories) SendOwnerMessage(ctx context.Context, p MCPChatActor, member, key uuid.UUID, body string, resolve resolveNoticePhone, send sendPrivateMessage) (*MCPSendResult, error) {
	if member == uuid.Nil || key == uuid.Nil || noticeFromContext(ctx) != nil || eventReplyFromContext(ctx).eventID != "" ||
		!utf8.ValidString(body) || strings.ContainsRune(body, 0) || utf8.RuneCountInString(body) > 4096 ||
		(body != "" && strings.TrimSpace(body) == "") {
		return nil, ErrMCPSendConflict
	}
	owner := &ownerDelivery{actor: p}
	if file, ok := domain.MCPChatFileFromContext(ctx); ok {
		if file.ID == "" || file.DownloadURL == "" || utf8.RuneCountInString(body) > 1024 {
			return nil, ErrMCPSendConflict
		}
		owner.fileID, owner.name, owner.mime, owner.asDocument = file.ID, file.Name, file.MIME, file.AsDocument
	} else if body == "" {
		return nil, ErrMCPSendConflict
	}
	d, err := r.NoticeMembers(ctx, p)
	if err != nil {
		return nil, err
	}
	if !d.Proactive || len(d.Recipients) != 1 || d.Recipients[0].ID != member {
		return nil, &MCPSendUnavailable{Reason: "Usa una conexión personal con un único titular autorizado y «Por iniciativa de Dot» activo. Revisa el destinatario original de la tarea."}
	}
	phone := d.Recipients[0].phone
	n := &noticeDispatch{RecipientID: member, Key: key, Phone: phone, Body: body, owner: owner}
	ctx = context.WithValue(ctx, noticeDispatchKey{}, n)
	if err = n.validateOwner(ctx, r.DB(), p, false); err != nil {
		return nil, err
	}
	blocked, err := isOutboundSuppressed(ctx, r.DB(), p.Account, []string{strings.TrimPrefix(phone, "+") + "@s.whatsapp.net"})
	if err != nil {
		return nil, err
	}
	if blocked {
		return nil, &MCPSendUnavailable{Reason: "Este destino no admite mensajes salientes."}
	}
	chat, err := resolve(ctx, p, phone, key)
	if err != nil {
		return nil, err
	}
	return send(ctx, p, chat, key, body, false)
}
