package repository

import (
	"context"
	"errors"
	"strings"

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
	notice := noticeFromContext(ctx)
	if notice != nil {
		if err := notice.checkTransport(ctx); err != nil {
			return uuid.Nil, err
		}
		if key != notice.Key || phone != notice.Phone {
			return uuid.Nil, ErrMCPSendConflict
		}
		if err := notice.validate(ctx, r.DB(), p, false); err != nil {
			return uuid.Nil, err
		}
	}
	noticeID, recipientID := notice.sendIDs()
	var chat uuid.UUID
	var matches bool
	err := r.DB().QueryRow(ctx, `SELECT a.chat_id,COALESCE(a.recipient_hash=sha256(convert_to($9::text,'UTF8')),
	 EXISTS(SELECT 1 FROM chats c WHERE c.account_id=a.account_id AND c.id=a.chat_id AND c.jid=substr($9::text,2)||'@s.whatsapp.net'))
	 FROM mcp_direct_sends a WHERE a.account_id=$1 AND a.client_id=$2 AND a.user_id=$3 AND a.idempotency_key=$5 AND a.event_reply_id IS NULL AND `+mcpSenderGrant,
		p.Account, p.Client, p.User, p.Session, key, noticeID, recipientID, notice.ownerID(), phone).Scan(&chat, &matches)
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
	notice := noticeFromContext(ctx)
	if notice != nil {
		if err := notice.checkTransport(ctx); err != nil {
			return line, err
		}
		if err := notice.validate(ctx, db, p, lock); err != nil {
			return line, err
		}
	}
	q := `SELECT s.device_id,s.epoch_id,s.session_fingerprint,c.sender_revision FROM mcp_clients c
	 JOIN (` + mcpConnectedSendersSQL + `) s ON s.account_id=c.account_id AND s.device_id=c.sender_device_id
	 AND s.epoch_id=c.sender_epoch_id AND s.owner_id=c.sender_owner_id AND s.phone=c.sender_phone
	 JOIN mcp_active_chat_grants_v2 g ON g.account_id=c.account_id AND g.client_id=c.id AND g.user_id=$3 AND g.session_id=$4
	 WHERE c.account_id=$1 AND c.id=$2 AND 'mcp:send'=ANY(string_to_array(g.scope,' '))
	 AND c.events_replies_only=$5::bool`
	if lock {
		q += " FOR SHARE OF c,s,g"
	}
	err := db.QueryRow(ctx, q, p.Account, p.Client, p.User, p.Session, notice != nil).Scan(&line.DeviceID, &line.EpochID, &line.Fingerprint, &line.SenderRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		err = errMCPSenderChanged
	}
	return line, err
}

func (r *Repositories) MCPPhoneLine(ctx context.Context, p MCPChatActor) (MCPSendTarget, error) {
	return mcpPhoneLine(ctx, r.DB(), p, false)
}

func (r *Repositories) MCPOpenVerifiedPhone(ctx context.Context, p MCPChatActor, line MCPSendTarget, jid, digits string) (uuid.UUID, error) {
	if notice := noticeFromContext(ctx); notice != nil && ("+"+digits != notice.Phone || jid != digits+"@s.whatsapp.net") {
		return uuid.Nil, ErrMCPSendConflict
	}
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

// The canonical private chat may use its provider LID instead of its phone.
// An alias only proves the recipient on this device's current session. Lock
// that proof at admission so it cannot change before recording the intent.
func (n *noticeDispatch) checkPeer(ctx context.Context, db mcpSendQueryer, account uuid.UUID, target MCPSendTarget, lock bool) error {
	expected := strings.TrimPrefix(n.Phone, "+") + "@s.whatsapp.net"
	if target.JID == expected {
		return nil
	}
	if !strings.HasSuffix(target.JID, "@lid") {
		return errMCPSenderChanged
	}
	query := `SELECT pair.pn_jid FROM whatsapp_identity_scopes s
		JOIN whatsapp_peer_identity_aliases pair ON pair.account_id=s.account_id AND pair.device_id=s.device_id
		 AND pair.session_generation=s.session_generation
		WHERE s.account_id=$1 AND s.device_id=$2 AND s.session_fingerprint=$3
		 AND s.session_generation>0 AND pair.lid_jid=$4`
	if lock {
		query += " FOR SHARE OF s,pair NOWAIT"
	}
	var pn string
	err := db.QueryRow(ctx, query, account, target.DeviceID, target.Fingerprint, target.JID).Scan(&pn)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && pn != expected) {
		return errMCPSenderChanged
	}
	return err
}

// The recipient may opt out while a send is waiting for admission. Recheck
// durable suppressions using the approved number as well as the chat address,
// and hold the contact lock through the reservation. A competing inbound
// update may lock the contact before the chat. Yield immediately instead of
// waiting under the account lock. No send has been reserved at this point.
func (n *noticeDispatch) checkContact(ctx context.Context, db mcpSendQueryer, account, chat uuid.UUID, jid string) error {
	digits := strings.TrimPrefix(n.Phone, "+")
	var blocked bool
	err := db.QueryRow(ctx, `SELECT ct.do_not_contact OR EXISTS (
			SELECT 1 FROM contact_suppressions cs WHERE cs.account_id=c.account_id
			 AND cs.active AND cs.normalized_value IN (c.jid,$4::text,$5::text))
		FROM chats c JOIN contacts ct ON ct.account_id=c.account_id AND ct.id=c.contact_id
		WHERE c.account_id=$1 AND c.id=$2 AND c.jid=$3 AND NOT ct.is_group
		FOR SHARE OF ct NOWAIT`, account, chat, jid, digits, digits+"@s.whatsapp.net").Scan(&blocked)
	if errors.Is(err, pgx.ErrNoRows) {
		return errMCPSenderChanged
	}
	if blocked {
		return &MCPSendUnavailable{Reason: "Este destino no admite mensajes salientes."}
	}
	return err
}
