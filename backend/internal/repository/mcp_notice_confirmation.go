package repository

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Match a complete answer. A question, a negation or instructions to edit
// the notice must never be interpreted as consent just because they contain OK.
func noticeAffirmative(body string) bool {
	text := strings.ToLower(strings.TrimSpace(body))
	text = strings.TrimLeft(text, "¡")
	text = strings.TrimRight(text, "!.")
	text = strings.Join(strings.Fields(strings.ReplaceAll(text, ",", " ")), " ")
	switch text {
	case "ok", "sí", "si", "bien", "continúa", "continua", "bien continúa", "bien continua", "listo":
		return true
	}
	return false
}

// Match the requester's actual response to a preview sent in their private chat.
// Several notices may share the same request. Only an exact preview counts, and
// an unquoted affirmative cannot choose between two outstanding previews.
func verifyNoticePreview(ctx context.Context, tx pgx.Tx, p MCPChatActor, revision int64, ev noticeEvent, id uuid.UUID, legacy bool) error {
	rows, err := tx.Query(ctx, `SELECT n.id,n.code,n.requester_name,n.body,n.created_at,n.send_at,
        ARRAY(SELECT r.name FROM mcp_notice_recipients r WHERE r.account_id=n.account_id AND r.client_id=n.client_id
            AND r.notice_id=n.id ORDER BY r.name,r.recipient_id),
        m.body,COALESCE(reply.quoted_message_id,'')<>'',
        NOT EXISTS (SELECT FROM messages other WHERE other.account_id=m.account_id AND other.chat_id=m.chat_id
            AND other.created_at>m.created_at AND other.created_at<reply.created_at)
    FROM messages reply
    JOIN mcp_direct_sends a ON a.account_id=reply.account_id AND a.chat_id=reply.chat_id AND a.device_id=reply.device_id
    JOIN mcp_event_outbox o ON o.account_id=a.account_id AND o.event_id=a.event_reply_id
    JOIN mcp_notices n ON n.account_id=a.account_id AND n.client_id=a.client_id AND n.user_id=a.user_id
        AND n.request_message=o.message_id AND n.requester_id=$4 AND n.notice_revision=$5
    JOIN messages m ON m.account_id=a.account_id AND m.chat_id=a.chat_id AND m.id=a.message_id
    WHERE a.account_id=$1 AND a.client_id=$2 AND a.user_id=$3 AND reply.id=$6
      AND COALESCE(reply.message_type,'text')='text' AND reply.media_asset_id IS NULL AND COALESCE(reply.media_url,'')=''
      AND n.created_at BETWEEN $7::timestamptz-interval '30 minutes' AND a.reserved_at
      AND (n.confirmed_at IS NULL OR n.confirmed_at>=$7) AND (n.cancelled_at IS NULL OR n.cancelled_at>=$7)
      AND a.state='sent' AND a.reserved_at<=$7 AND m.is_from_me AND m.body IS NOT NULL AND COALESCE(m.status,'')<>'failed'
      AND m.timestamp<=$7 AND m.created_at<reply.created_at AND m.created_at<=$7
      AND date_trunc('second',m.timestamp)<=reply.timestamp
      AND (COALESCE(reply.quoted_message_id,'')='' OR reply.quoted_message_id=m.message_id)
      AND NOT COALESCE(m.is_edited,false)
      AND NOT mcp_chat_message_hidden(m.account_id,m.id,m.is_revoked,m.is_view_once,m.mcp_hide_after)
      AND (m.mcp_hide_after IS NULL OR m.mcp_hide_after>clock_timestamp())
    FOR SHARE OF m`, p.Account, p.Client, p.User, ev.member, revision, ev.message, ev.received)
	if err != nil {
		return err
	}
	defer rows.Close()
	var matched, ambiguous, cited bool
	for rows.Next() {
		n := NoticeResult{requester: &ev.member}
		var names []string
		var body string
		var quoted, adjacent bool
		if err := rows.Scan(&n.ID, &n.Code, &n.Author, &n.body, &n.created, &n.SendAt, &names, &body, &quoted, &adjacent); err != nil {
			return err
		}
		for _, name := range names {
			n.Recipients = append(n.Recipients, NoticeRecipient{Name: name})
		}
		if legacy {
			// In-flight previews from the previous release included a unique command.
			matched = matched || n.ID == id && body == n.legacyPreview()
			continue
		}
		if body != n.previewText() && body != n.legacyPreview() {
			continue
		}
		if n.ID != id {
			ambiguous = true
		} else if quoted || adjacent {
			matched = true
			cited = cited || quoted
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if ambiguous && cited {
		return &MCPSendUnavailable{"Esta vista previa coincide con varios avisos del mismo encargo. Revisa los duplicados antes de continuar."}
	}
	if ambiguous || !matched {
		return &MCPSendUnavailable{"Responde «sí» u «OK» citando la vista previa del aviso que quieres confirmar. Si aún no la recibiste, pide a Dot que te la muestre."}
	}
	return nil
}
