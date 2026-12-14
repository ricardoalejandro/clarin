package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type MCPConnectedLine struct {
	Name  string `json:"name"`
	Phone string `json:"phone"`
}

func (r *Repositories) MCPConnectedLine(ctx context.Context, actor MCPChatActor) (*MCPConnectedLine, error) {
	var result MCPConnectedLine
	err := r.DB().QueryRow(ctx, `SELECT v.name,v.phone FROM mcp_selected_chat_lines l
	 JOIN mcp_verified_chat_lines v USING(account_id,device_id,epoch_id,owner_id,phone)
	 JOIN mcp_active_chat_grants_v2 g USING(account_id,client_id)
	 WHERE l.account_id=$1 AND l.client_id=$2 AND g.user_id=$3 AND g.session_id=$4
	 AND v.device_status='connected'`, actor.Account, actor.Client, actor.User, actor.Session).Scan(&result.Name, &result.Phone)
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// A recorded phone is matched by digest; the send operation never stores a raw phone.
// A retry can recover even if the companion is now offline or the chat was removed.
func (r *Repositories) MCPRecordedPhoneTarget(ctx context.Context, p MCPChatActor, key uuid.UUID, phone string) (uuid.UUID, error) {
	var chat uuid.UUID
	var matches bool
	err := r.DB().QueryRow(ctx, `SELECT a.chat_id,COALESCE(a.recipient_hash=sha256(convert_to($6,'UTF8')),
	 EXISTS(SELECT 1 FROM chats c WHERE c.account_id=a.account_id AND c.id=a.chat_id AND c.jid=substr($6,2)||'@s.whatsapp.net'))
	 FROM mcp_direct_sends a WHERE a.account_id=$1 AND a.client_id=$2 AND a.user_id=$3 AND a.idempotency_key=$5 AND a.event_reply_id IS NULL AND `+mcpSenderGrant, p.Account, p.Client, p.User, p.Session, key, phone).Scan(&chat, &matches)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, nil
	}
	if err != nil {
		return uuid.Nil, err
	}
	if !matches {
		return uuid.Nil, ErrMCPSendConflict
	}
	return chat, nil
}

// Verify the administrator, send consent, selected line and live epoch before a
// recipient lookup. Repeat this predicate under locks before any CRM creation.
func mcpPhoneLine(ctx context.Context, db mcpSendQueryer, p MCPChatActor, lock bool) (MCPSendTarget, error) {
	var line MCPSendTarget
	q := `SELECT s.device_id,s.epoch_id,s.session_fingerprint,c.sender_revision FROM mcp_clients c
	 JOIN (` + mcpConnectedSendersSQL + `) s ON s.account_id=c.account_id AND s.device_id=c.sender_device_id
	 AND s.epoch_id=c.sender_epoch_id AND s.owner_id=c.sender_owner_id AND s.phone=c.sender_phone
	 JOIN mcp_active_chat_grants_v2 g ON g.account_id=c.account_id AND g.client_id=c.id AND g.user_id=$3 AND g.session_id=$4
	 WHERE c.account_id=$1 AND c.id=$2 AND 'mcp:send'=ANY(string_to_array(g.scope,' '))
	 AND NOT (c.events_replies_only)`
	if lock {
		q += " FOR SHARE OF c,s,g"
	}
	err := db.QueryRow(ctx, q, p.Account, p.Client, p.User, p.Session).Scan(&line.DeviceID, &line.EpochID, &line.Fingerprint, &line.SenderRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		err = errMCPSenderChanged
	}
	return line, err
}

func (r *Repositories) MCPPhoneLine(ctx context.Context, p MCPChatActor) (MCPSendTarget, error) {
	return mcpPhoneLine(ctx, r.DB(), p, false)
}

func (r *Repositories) MCPOpenVerifiedPhone(ctx context.Context, p MCPChatActor, line MCPSendTarget, jid, digits string) (uuid.UUID, error) {
	validate := func(ctx context.Context, tx pgx.Tx) error {
		fresh, err := mcpPhoneLine(ctx, tx, p, true)
		if err != nil {
			return err
		}
		if fresh != line {
			return errMCPSenderChanged
		}
		return nil
	}
	chat, err := r.Chat.openManualWhatsAppChat(ctx, p.Account, line.DeviceID, nil, jid, digits, "", nil, validate)
	if err != nil {
		return uuid.Nil, err
	}
	return chat.ID, nil
}
