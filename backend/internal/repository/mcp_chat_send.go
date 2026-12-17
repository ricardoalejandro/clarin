package repository

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/naperu/clarin/internal/domain"
)

type MCPSendResult struct {
	OperationID uuid.UUID  `json:"operation_id"`
	ChatID      uuid.UUID  `json:"chat_id"`
	State       string     `json:"state"`
	MessageID   *uuid.UUID `json:"message_id,omitempty"`
}

type MCPSendUnavailable struct{ Reason string }

func (e *MCPSendUnavailable) Error() string { return e.Reason }

var ErrMCPSendConflict = errors.New("La clave de envío ya se usó con otro mensaje, destino o cita.")
var errMCPSenderChanged = &MCPSendUnavailable{"La línea seleccionada o el destino cambió. Comprueba «Enviar desde» y la conversación en Clarín."}

const mcpAccountSendsPerMinute = 200

type MCPRateLimitError struct{ RetryAfterSeconds int }

func (e *MCPRateLimitError) Error() string {
	return fmt.Sprintf("Se alcanzó el límite de %d envíos MCP por cuenta en 60 segundos.", mcpAccountSendsPerMinute)
}

type MCPSendTarget struct {
	DeviceID, EpochID            uuid.UUID
	JID, Fingerprint, ClientName string
	ChatRevision, SenderRevision int64
}

func sendIntentHash(chat uuid.UUID, body string, replies ...uuid.UUID) []byte {
	for _, reply := range replies {
		body += "\x00" + reply.String()
	}
	h := sha256.Sum256([]byte(chat.String() + "\x00" + body))
	return h[:]
}

// Native file IDs are stable across temporary signed URLs. The first digest
// lets a retry recover an admitted result without downloading the file again.
// Admission additionally binds the validated bytes to the operation.
func mcpIntentHash(ctx context.Context, chat uuid.UUID, body string, replies ...uuid.UUID) []byte {
	text := sendIntentHash(chat, body, replies...)
	if task := taskFromContext(ctx); task.Status != "" {
		// Preserve the historical hash for requests without explicit status.
		digest := sha256.New()
		digest.Write(text)
		digest.Write([]byte(task.EventID + "\x00" + task.Status))
		text = digest.Sum(nil)
	}
	file, ok := domain.MCPChatFileFromContext(ctx)
	if !ok {
		return text
	}
	fields := []string{file.ID, file.Name, file.MIME}
	if file.AsDocument {
		fields = append(fields, "as_document")
	}
	metadata, _ := json.Marshal(fields)
	digest := sha256.New()
	digest.Write(text)
	digest.Write(metadata)
	ref := digest.Sum([]byte{1})
	return append(ref, file.ContentSHA256...)
}

func matchesMCPIntent(hash, stored []byte) bool {
	if len(hash) == 1+sha256.Size && hash[0] == 1 && len(stored) == 1+2*sha256.Size {
		return bytes.Equal(hash, stored[:len(hash)])
	}
	return bytes.Equal(hash, stored)
}

// Notice dispatches are created only by the server. Never combine their
// authority with an event or quote. Only a separate owner delivery can bind a file.
func (n *noticeDispatch) checkTransport(ctx context.Context) error {
	if n == nil {
		return nil
	}
	_, file := domain.MCPChatFileFromContext(ctx)
	if n.RecipientID == uuid.Nil || n.Key == uuid.Nil || !domain.ValidWhatsAppE164(n.Phone) || eventReplyFromContext(ctx).eventID != "" {
		return ErrMCPSendConflict
	}
	if n.owner != nil {
		if n.NoticeID != uuid.Nil || !n.owner.matchesFile(ctx) || (!file && strings.TrimSpace(n.Body) == "") {
			return ErrMCPSendConflict
		}
		return nil
	}
	if n.NoticeID == uuid.Nil || strings.TrimSpace(n.Body) == "" || file {
		return ErrMCPSendConflict
	}
	return nil
}

func (n *noticeDispatch) checkText(ctx context.Context, key uuid.UUID, body string, replies []uuid.UUID) error {
	if n != nil && (key != n.Key || body != n.Body || len(replies) != 0) {
		return ErrMCPSendConflict
	}
	return n.checkTransport(ctx)
}

func (n *noticeDispatch) sendIDs() (*uuid.UUID, *uuid.UUID) {
	if n == nil || n.owner != nil {
		return nil, nil
	}
	return &n.NoticeID, &n.RecipientID
}

// A reauthorized administrator of the same connection can reconcile a lost
// response. A regular tool can never look up a private notice operation.
// $6, $7 and $8 isolate ordinary replies, notices and private task deliveries.
const mcpSenderGrant = ` EXISTS(SELECT FROM mcp_active_chat_grants_v2 g
	JOIN mcp_clients client ON client.id=g.client_id AND client.account_id=g.account_id
	WHERE g.account_id=$1 AND g.client_id=$2 AND g.user_id=$3 AND g.session_id=$4
	AND a.owner_recipient_id IS NOT DISTINCT FROM $8::uuid
	AND (($6::uuid IS NULL AND $7::uuid IS NULL AND a.notice_id IS NULL AND a.notice_recipient_id IS NULL
	      AND client.events_replies_only=(a.event_reply_id IS NOT NULL OR a.owner_recipient_id IS NOT NULL))
	     OR (client.events_replies_only AND a.notice_id=$6 AND a.notice_recipient_id=$7
	         AND a.event_reply_id IS NULL AND a.session_id=g.session_id))
	AND 'mcp:send'=ANY(string_to_array(g.scope,' '))) `

type mcpSendQueryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func mcpSendRecord(ctx context.Context, db mcpSendQueryer, p MCPChatActor, column string, value uuid.UUID, hash []byte) (*MCPSendResult, error) {
	var r MCPSendResult
	var stored []byte
	var eventID string
	var session uuid.UUID
	notice := noticeFromContext(ctx)
	noticeID, recipientID := notice.sendIDs()
	// "column" is chosen only by the two internal call sites.
	err := db.QueryRow(ctx, `SELECT a.id,a.chat_id,CASE WHEN m.id IS NOT NULL THEN 'sent'
		WHEN a.state='sending' AND a.reserved_at < now()-interval '2 minutes' THEN 'uncertain' ELSE a.state END,
		COALESCE(a.message_id,m.id),a.request_hash,COALESCE(a.event_reply_id,''),a.session_id
		FROM mcp_direct_sends a LEFT JOIN LATERAL(SELECT m.id FROM messages m
			WHERE a.state IN('sending','uncertain') AND m.account_id=a.account_id AND m.chat_id=a.chat_id AND m.send_operation_id=a.id
			AND m.sender->>'origin'='mcp' AND m.sender->>'user_id'=a.user_id::text LIMIT 1) m ON true
		WHERE a.account_id=$1 AND a.client_id=$2 AND a.user_id=$3 AND a.`+column+`=$5 AND `+mcpSenderGrant,
		p.Account, p.Client, p.User, p.Session, value, noticeID, recipientID, notice.ownerID()).Scan(&r.OperationID, &r.ChatID, &r.State, &r.MessageID, &stored, &eventID, &session)
	if err != nil {
		return nil, err
	}
	if notice != nil {
		if err := notice.validate(ctx, db, p, false); err != nil {
			return nil, err
		}
	}
	reply := eventReplyFromContext(ctx)
	if eventID != reply.eventID || (eventID != "" && (r.ChatID != reply.chat || session != p.Session)) {
		return nil, ErrMCPEventUnauthorized
	}
	if eventID != "" {
		if err := reply.revalidate(ctx, db, p, false); err != nil {
			return nil, err
		}
	}
	if hash != nil && !matchesMCPIntent(hash, stored) {
		return nil, ErrMCPSendConflict
	}
	return &r, nil
}

func (r *Repositories) MCPSendStatus(ctx context.Context, p MCPChatActor, id uuid.UUID) (*MCPSendResult, error) {
	return mcpSendRecord(ctx, r.DB(), p, "id", id, nil)
}

func (r *Repositories) MCPFindSend(ctx context.Context, p MCPChatActor, chat, key uuid.UUID, body string, replies ...uuid.UUID) (*MCPSendResult, error) {
	if err := noticeFromContext(ctx).checkText(ctx, key, body, replies); err != nil {
		return nil, err
	}
	existing, err := mcpSendRecord(ctx, r.DB(), p, "idempotency_key", key, mcpIntentHash(ctx, chat, body, replies...))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return existing, err
}

func mcpResolveSender(ctx context.Context, db mcpSendQueryer, p MCPChatActor, chat uuid.UUID, groups, lock bool) (MCPSendTarget, error) {
	var target MCPSendTarget
	reply := eventReplyFromContext(ctx)
	if reply.eventID != "" && chat != reply.chat {
		return target, ErrMCPEventUnauthorized
	}
	notice := noticeFromContext(ctx)
	if notice != nil {
		if err := notice.checkTransport(ctx); err != nil {
			return target, err
		}
		if err := notice.validate(ctx, db, p, lock); err != nil {
			return target, err
		}
		groups = false
	}
	sql := `SELECT c.device_id,c.jid,c.binding_revision,sender.epoch_id,sender.session_fingerprint,client.sender_revision,client.name
	FROM chats c JOIN mcp_clients client ON client.account_id=c.account_id AND client.id=$2 AND client.sender_device_id=c.device_id
	JOIN (` + mcpConnectedSendersSQL + `) sender ON sender.account_id=c.account_id AND sender.device_id=c.device_id
	AND sender.owner_id=client.sender_owner_id AND sender.epoch_id=client.sender_epoch_id AND sender.phone=client.sender_phone
	JOIN mcp_active_chat_grants_v2 g ON g.account_id=c.account_id AND g.client_id=client.id AND g.user_id=$3 AND g.session_id=$4
	AND 'mcp:send'=ANY(string_to_array(g.scope,' '))
	JOIN mcp_sessions active_session ON active_session.id=g.session_id AND active_session.expires_at>clock_timestamp()
	WHERE c.account_id=$1 AND c.id=$5 AND client.events_replies_only=$7::bool AND ` + mcpAllowedWeb +
		` AND ((c.jid NOT LIKE '%@g.us' AND c.channel_key='whatsapp_web_owner:'||sender.owner_id::text) OR (c.jid LIKE '%@g.us' AND $6 AND c.binding_state='verified_continuity' AND c.whatsapp_owner_id=sender.owner_id))`
	if lock {
		// Serialize admission with revocation and physical line changes as well
		// as client edits. PostgreSQL locks the base rows of both inner views.
		sql += " FOR SHARE OF client,c,sender,g"
	}
	err := db.QueryRow(ctx, sql, p.Account, p.Client, p.User, p.Session, chat, groups, reply.eventID != "" || notice != nil).Scan(&target.DeviceID, &target.JID, &target.ChatRevision, &target.EpochID, &target.Fingerprint, &target.SenderRevision, &target.ClientName)
	if errors.Is(err, pgx.ErrNoRows) {
		return target, errMCPSenderChanged
	}
	if err == nil && notice != nil {
		err = notice.checkPeer(ctx, db, p.Account, target, lock)
		if err == nil && !lock && notice.owner != nil {
			err = notice.checkContact(ctx, db, p.Account, chat, target.JID)
		}
	}
	if err == nil && reply.eventID != "" {
		if target.JID != reply.jid {
			return target, ErrMCPEventUnauthorized
		}
		err = reply.revalidate(ctx, db, p, lock)
	}
	return target, err
}

func (r *Repositories) MCPResolveSendTarget(ctx context.Context, p MCPChatActor, chat uuid.UUID, groups bool) (MCPSendTarget, error) {
	return mcpResolveSender(ctx, r.DB(), p, chat, groups, false)
}

func (r *Repositories) MCPSendQuote(ctx context.Context, account, chat, id uuid.UUID) (*MCPChatQuote, error) {
	q, err := r.mcpQuote(ctx, account, chat, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, &MCPSendUnavailable{"El mensaje citado ya no está disponible en esta conversación."}
	}
	return q, err
}

// Exactly one admission per intent. The account lock orders all connections'
// reservations. Sample the database clock after waiting for that lock, and commit
// before entering the provider. No provider call is retried on an ambiguous commit.
func (r *Repositories) MCPAdmitSend(ctx context.Context, p MCPChatActor, target MCPSendTarget, id, chat, key uuid.UUID, body string, groups bool, replies ...uuid.UUID) (*MCPSendResult, error) {
	notice := noticeFromContext(ctx)
	if err := notice.checkText(ctx, key, body, replies); err != nil {
		return nil, err
	}
	reply := eventReplyFromContext(ctx)
	if reply.eventID != "" && (chat != reply.chat || !reply.permitsQuote(replies)) {
		return nil, ErrMCPEventUnauthorized
	}
	tx, err := r.DB().Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text,189273))`, p.Account.String())
	if err != nil {
		return nil, err
	}
	if file, ok := domain.MCPChatFileFromContext(ctx); ok && len(file.ContentSHA256) != sha256.Size {
		return nil, &MCPSendUnavailable{"No se pudo verificar el archivo antes del envío."}
	}
	hash := mcpIntentHash(ctx, chat, body, replies...)
	prior, err := mcpSendRecord(ctx, tx, p, "idempotency_key", key, hash)
	if err == nil {
		return prior, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	current, err := mcpResolveSender(ctx, tx, p, chat, groups, true)
	if err != nil {
		return nil, err
	}
	if current.DeviceID != target.DeviceID || current.EpochID != target.EpochID || current.SenderRevision != target.SenderRevision ||
		current.Fingerprint != target.Fingerprint || current.JID != target.JID || current.ChatRevision != target.ChatRevision {
		return nil, errMCPSenderChanged
	}
	if notice != nil {
		if err := notice.checkContact(ctx, tx, p.Account, chat, current.JID); err != nil {
			return nil, err
		}
	}
	if len(replies) > 0 {
		// A quote may expire or be revoked while waiting for another connection
		// to reserve its slot. Lock and check it after acquiring the account lock.
		var visible bool
		err = tx.QueryRow(ctx, `SELECT NOT mcp_chat_message_hidden(account_id,id,is_revoked,is_view_once,mcp_hide_after)
			AND (mcp_hide_after IS NULL OR mcp_hide_after>clock_timestamp()) FROM messages
			WHERE account_id=$1 AND chat_id=$2 AND id=$3 FOR SHARE`, p.Account, chat, replies[0]).Scan(&visible)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !visible) {
			return nil, &MCPSendUnavailable{"El mensaje citado ya no está disponible en esta conversación."}
		}
		if err != nil {
			return nil, err
		}
	}
	var wait int
	noticeID, recipientID := notice.sendIDs()
	err = tx.QueryRow(ctx, `WITH instant AS MATERIALIZED (SELECT clock_timestamp() AS t),
	recent AS MATERIALIZED (SELECT a.reserved_at FROM mcp_direct_sends a,instant WHERE a.account_id=$1 AND a.reserved_at>instant.t-interval '60 seconds'
		ORDER BY a.reserved_at DESC LIMIT $17::bigint),
	budget AS(SELECT CASE WHEN count(*)<$17::bigint THEN 0 ELSE GREATEST(1,ceil(extract(epoch FROM min(reserved_at)+interval '60 seconds'-(SELECT t FROM instant)))::int) END AS wait FROM recent),
	accepted AS (INSERT INTO mcp_direct_sends(id,account_id,client_id,user_id,session_id,idempotency_key,request_hash,chat_id,device_id,sender_epoch_id,sender_revision,reserved_at,state,event_reply_id,notice_id,notice_recipient_id,owner_recipient_id,recipient_hash)
		SELECT $2,$1,$3,$4,$5,$6,$7,$8,$9,$10,$11,t,'sending',NULLIF($13::text,''),$14::uuid,$15::uuid,$16::uuid,
		(SELECT sha256(convert_to('+'||split_part(CASE WHEN c.jid LIKE '%@s.whatsapp.net' THEN c.jid WHEN c.jid=o.own_lid THEN o.own_pn ELSE pair.pn_jid END,'@',1),'UTF8'))
		 FROM chats c LEFT JOIN whatsapp_conversation_owners o ON o.account_id=c.account_id AND o.id=c.whatsapp_owner_id
		 LEFT JOIN whatsapp_identity_scopes scope ON scope.account_id=c.account_id AND scope.device_id=c.device_id AND scope.session_fingerprint=$12
		 LEFT JOIN whatsapp_peer_identity_aliases pair ON pair.account_id=scope.account_id AND pair.device_id=scope.device_id AND pair.session_generation=scope.session_generation AND pair.lid_jid=c.jid
		 WHERE c.account_id=$1 AND c.id=$8 AND c.jid NOT LIKE '%@g.us')
		FROM instant,budget WHERE budget.wait=0 RETURNING id)
	SELECT wait FROM budget`, p.Account, id, p.Client, p.User, p.Session, key, hash, chat, target.DeviceID, target.EpochID,
		target.SenderRevision, target.Fingerprint, reply.eventID, noticeID, recipientID, notice.ownerID(), mcpAccountSendsPerMinute).Scan(&wait)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "mcp_owner_delivery_key" {
			return nil, ErrMCPSendConflict
		}
		return nil, err
	}
	if wait > 0 {
		return nil, &MCPRateLimitError{RetryAfterSeconds: wait}
	}
	return nil, tx.Commit(ctx)
}

func (r *Repositories) MCPFinishSend(ctx context.Context, p MCPChatActor, id uuid.UUID, message *uuid.UUID) (*MCPSendResult, error) {
	var result MCPSendResult
	state := "uncertain"
	if message != nil {
		state = "sent"
	}
	task := taskFromContext(ctx)
	err := r.DB().QueryRow(ctx, `WITH finished AS(UPDATE mcp_direct_sends SET state=$5,message_id=$6
	WHERE id=$4 AND account_id=$1 AND client_id=$2 AND user_id=$3 AND session_id=$7 AND state='sending'
	RETURNING id,chat_id,state,message_id,session_id,event_reply_id,notice_id,owner_recipient_id),
	-- A status belongs to the same atomic settlement as the provider result.
	-- A retry returning a previous reservation cannot advance a task twice.
	-- An uncertain transport outcome does not determine the task outcome.
	activity AS (UPDATE mcp_event_outbox o SET task_status=COALESCE(NULLIF($9::text,''),'completed'),
		task_updated_at=clock_timestamp()
	FROM finished f, mcp_event_subscriptions s, messages incoming
	WHERE o.event_id=COALESCE(f.event_reply_id,NULLIF($8::text,'')) AND o.account_id=$1
	  AND f.state='sent' AND f.notice_id IS NULL AND f.owner_recipient_id IS NULL
	  AND o.subscription_id=s.id AND s.account_id=$1 AND s.client_id=$2 AND s.user_id=$3
	  AND o.grant_session_id=f.session_id AND o.status IN ('sending','delivered')
	  AND incoming.account_id=$1 AND incoming.id=o.message_id AND incoming.chat_id=f.chat_id
	  AND COALESCE(o.task_status,'processing') IN ('processing','progress')),
	audited AS(INSERT INTO mcp_audit_events(client_id,session_id,event_type,account_ids,metadata)
	SELECT $2,session_id,'chat_send_'||state,ARRAY[$1::uuid::text],jsonb_build_object('operation_id',id,'user_id',$3::uuid) FROM finished)
	SELECT id,chat_id,state,message_id FROM finished`, p.Account, p.Client, p.User, id, state, message, p.Session, task.EventID, task.Status).Scan(&result.OperationID, &result.ChatID, &result.State, &result.MessageID)
	if err != nil {
		return nil, err
	}
	return &result, nil
}
