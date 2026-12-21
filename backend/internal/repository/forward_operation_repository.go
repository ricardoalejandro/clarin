package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

var ErrForwardOperationConflict = errors.New("forward operation conflicts")
var ErrForwardSourceChanged = errors.New("forward source changed")
var ErrForwardRetryUnavailable = errors.New("forward retry is no longer available")

type ForwardTarget struct {
	DestinationName   string          `json:"destination_name,omitempty"`
	ChatID            uuid.UUID       `json:"chat_id"`
	State             string          `json:"state"`
	Code              string          `json:"code,omitempty"`
	Error             string          `json:"error,omitempty"`
	CanRetry          bool            `json:"can_retry"`
	Message           *domain.Message `json:"message,omitempty"`
	JID               string          `json:"-"`
	ProviderMessageID string          `json:"-"`
}
type ForwardOperation struct {
	RetryOf           *uuid.UUID                   `json:"-"`
	Mode              string                       `json:"mode"`
	ContentVariant    string                       `json:"content_variant"`
	SharingLimits     *domain.MessageSharingLimits `json:"sharing_limits,omitempty"`
	ID                uuid.UUID                    `json:"operation_id"`
	Complete          bool                         `json:"complete"`
	Results           []ForwardTarget              `json:"results"`
	Forwarding        domain.MessageForwarding     `json:"forwarding"`
	AccountID         uuid.UUID                    `json:"-"`
	UserID            uuid.UUID                    `json:"-"`
	DeviceID          uuid.UUID                    `json:"-"`
	SourceChatID      uuid.UUID                    `json:"-"`
	SourceMessageID   uuid.UUID                    `json:"-"`
	RequestHash       string                       `json:"-"`
	SourceFingerprint string                       `json:"-"`
}

func (r *MessageRepository) CreateForwardOperation(ctx context.Context, op *ForwardOperation) (bool, error) {
	mode, modeErr := domain.NormalizeMessageSharingMode(op.Mode)
	if modeErr != nil {
		return false, modeErr
	}
	op.Mode = mode
	variant, variantErr := domain.NormalizeMessageContentVariant(op.ContentVariant)
	if variantErr != nil {
		return false, variantErr
	}
	op.ContentVariant = variant
	if (variant != domain.MessageContentOriginal && mode != domain.MessageSharingCopy) || (op.SharingLimits != nil && !op.SharingLimits.Valid()) {
		return false, fmt.Errorf("invalid sharing operation")
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	// Lock parents before content, in the same order used by message mutations.
	var sourceCanonical uuid.UUID
	if err = tx.QueryRow(ctx, `SELECT COALESCE(canonical_chat_id,id) FROM chats WHERE account_id=$1 AND id=$2`, op.AccountID, op.SourceChatID).Scan(&sourceCanonical); err != nil {
		return false, err
	}
	ids := []uuid.UUID{sourceCanonical}
	unique := map[uuid.UUID]bool{sourceCanonical: true}
	for _, target := range op.Results {
		if !unique[target.ChatID] {
			ids = append(ids, target.ChatID)
			unique[target.ChatID] = true
		}
	}
	rows, err := tx.Query(ctx, `SELECT id FROM chats WHERE account_id=$1 AND device_id=$2 AND id=ANY($3::uuid[]) ORDER BY id FOR SHARE`, op.AccountID, op.DeviceID, ids)
	if err != nil {
		return false, err
	}
	count := 0
	for rows.Next() {
		count++
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return false, err
	}
	if count != len(ids) {
		return false, pgx.ErrNoRows
	}
	var raw []byte
	err = tx.QueryRow(ctx, `SELECT to_jsonb(m) FROM messages m JOIN chats source ON source.account_id=m.account_id AND source.id=m.chat_id
 JOIN chats current ON current.account_id=source.account_id AND current.id=COALESCE(source.canonical_chat_id,source.id)
 JOIN devices d ON d.account_id=current.account_id AND d.id=current.device_id
 WHERE d.status='connected' AND d.delete_operation_id IS NULL AND COALESCE(NULLIF(d.provider,''),'whatsapp_web')='whatsapp_web'
 AND m.account_id=$1 AND current.id=$2 AND m.id=$3 AND current.device_id=$4
 AND NOT EXISTS(SELECT 1 FROM messages tombstone WHERE tombstone.account_id=m.account_id AND tombstone.media_deleted AND (tombstone.id=COALESCE((SELECT canonical_message_id FROM whatsapp_message_aliases a WHERE a.account_id=m.account_id AND a.alias_message_id=m.id),m.id) OR tombstone.id IN(SELECT a.alias_message_id FROM whatsapp_message_aliases a WHERE a.account_id=m.account_id AND a.canonical_message_id=COALESCE((SELECT canonical_message_id FROM whatsapp_message_aliases own WHERE own.account_id=m.account_id AND own.alias_message_id=m.id),m.id))))
 AND NOT EXISTS(SELECT 1 FROM whatsapp_message_aliases alias JOIN messages keeper ON keeper.account_id=alias.account_id AND keeper.id=alias.canonical_message_id WHERE alias.account_id=m.account_id AND alias.alias_message_id=m.id AND (COALESCE(keeper.is_revoked,FALSE) OR COALESCE(keeper.is_view_once,FALSE) OR COALESCE(keeper.media_deleted,FALSE)))
 AND `+messageSharingSourceDeviceSQL+`
 FOR SHARE OF m`, op.AccountID, sourceCanonical, op.SourceMessageID, op.DeviceID, op.Mode).Scan(&raw)
	if err != nil {
		return false, err
	}
	var source domain.Message
	if err = json.Unmarshal(raw, &source); err != nil {
		return false, err
	}
	if domain.MessageForwardFingerprint(&source) != op.SourceFingerprint {
		return false, ErrForwardSourceChanged
	}
	inserted, err := tx.Exec(ctx, `INSERT INTO message_forward_operations(account_id,id,user_id,device_id,source_chat_id,source_message_id,request_hash,source_fingerprint,source_forwarding,mode,content_variant,sharing_limits) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb,$10::text,$11::text,$12::jsonb) ON CONFLICT(account_id,id) DO NOTHING`, op.AccountID, op.ID, op.UserID, op.DeviceID, op.SourceChatID, op.SourceMessageID, op.RequestHash, op.SourceFingerprint, op.Forwarding, op.Mode, op.ContentVariant, op.SharingLimits)
	if err != nil {
		return false, err
	}
	if inserted.RowsAffected() == 0 {
		var actor uuid.UUID
		var hash string
		if err = tx.QueryRow(ctx, `SELECT user_id,request_hash FROM message_forward_operations WHERE account_id=$1 AND id=$2`, op.AccountID, op.ID).Scan(&actor, &hash); err != nil {
			return false, err
		}
		if actor != op.UserID || hash != op.RequestHash {
			return false, ErrForwardOperationConflict
		}
		return false, tx.Commit(ctx)
	}
	for _, target := range op.Results {
		if op.RetryOf != nil {
			// Consume the permission atomically. Two tabs can both display the
			// same failure, but only one can reserve a new send for this JID.
			claimed, claimErr := tx.Exec(ctx, `UPDATE message_forward_targets t SET can_retry=FALSE,updated_at=NOW()
				FROM message_forward_operations o
				WHERE o.account_id=$1 AND o.user_id=$2 AND o.id=$3 AND o.device_id=$4
				  AND o.source_chat_id=$5 AND o.source_message_id=$6 AND o.source_fingerprint=$7
				  AND o.mode=$8 AND o.content_variant=$9
				  AND t.account_id=o.account_id AND t.operation_id=o.id
				  AND t.chat_id=$10 AND t.destination_jid=$11 AND t.state='failed' AND t.can_retry
				  AND NOT EXISTS (SELECT 1 FROM message_forward_targets s
				    WHERE s.account_id=o.account_id AND s.operation_id=o.id AND s.state NOT IN ('failed','sent'))`,
				op.AccountID, op.UserID, *op.RetryOf, op.DeviceID, op.SourceChatID, op.SourceMessageID,
				op.SourceFingerprint, op.Mode, op.ContentVariant, target.ChatID, target.JID)
			if claimErr != nil {
				return false, claimErr
			}
			if claimed.RowsAffected() != 1 {
				return false, ErrForwardRetryUnavailable
			}
		}
		result, insertErr := tx.Exec(ctx, `INSERT INTO message_forward_targets(account_id,operation_id,chat_id,destination_jid,provider_message_id) SELECT $1,$2,c.id,c.jid,$5::text FROM chats c WHERE c.account_id=$1 AND c.device_id=$3 AND c.id=$4 AND c.jid=$6::text`, op.AccountID, op.ID, op.DeviceID, target.ChatID, target.ProviderMessageID, target.JID)
		if insertErr != nil {
			return false, insertErr
		}
		if result.RowsAffected() != 1 {
			return false, ErrForwardSourceChanged
		}
	}
	return true, tx.Commit(ctx)
}

func (r *MessageRepository) GetForwardOperation(ctx context.Context, accountID, userID, operationID uuid.UUID) (*ForwardOperation, error) {
	op := &ForwardOperation{ID: operationID, AccountID: accountID, UserID: userID, Results: []ForwardTarget{}, Complete: true}
	err := r.db.QueryRow(ctx, `SELECT device_id,source_chat_id,source_message_id,request_hash,source_fingerprint,source_forwarding,mode,content_variant,sharing_limits FROM message_forward_operations WHERE account_id=$1 AND user_id=$2 AND id=$3`, accountID, userID, operationID).Scan(&op.DeviceID, &op.SourceChatID, &op.SourceMessageID, &op.RequestHash, &op.SourceFingerprint, &op.Forwarding, &op.Mode, &op.ContentVariant, &op.SharingLimits)
	if err != nil {
		return nil, err
	}
	// A crashed request cannot be replayed: sending may already have reached WA.
	_, err = r.db.Exec(ctx, `UPDATE message_forward_targets SET state=CASE WHEN state='pending' THEN 'failed' ELSE 'uncertain' END,code=CASE WHEN state='pending' THEN 'forward_not_started' ELSE 'forward_outcome_pending' END,safe_error=CASE WHEN state='pending' THEN 'El envío no llegó a iniciarse.' ELSE 'WhatsApp aún no confirmó este envío. No se enviará otra copia.' END,can_retry=(state='pending'),updated_at=NOW() WHERE account_id=$1 AND operation_id=$2 AND state IN ('pending','sending') AND updated_at<NOW()-INTERVAL '5 minutes'`, accountID, operationID)
	if err != nil {
		return nil, err
	}
	// Resolve labels on demand without persisting a contact snapshot. A
	// removed, merged or reassigned destination must not inherit a retry.
	rows, err := r.db.Query(ctx, `SELECT t.chat_id,t.destination_jid,t.provider_message_id,t.state,t.code,t.safe_error,
	    t.can_retry AND c.id IS NOT NULL,
	    CASE WHEN c.id IS NULL THEN ''
	         WHEN c.jid LIKE '%@g.us' THEN COALESCE(NULLIF(trim(g.subject),''),NULLIF(trim(c.name),''),'Grupo de WhatsApp')
	         ELSE COALESCE(NULLIF(trim(p.custom_name),''),NULLIF(trim(p.name),''),NULLIF(trim(c.name),''),
	           CASE WHEN c.jid LIKE '%@s.whatsapp.net' THEN '+'||split_part(c.jid,'@',1) ELSE 'Contacto de WhatsApp' END)
	    END
	    FROM message_forward_targets t
	    LEFT JOIN chats c ON c.account_id=t.account_id AND c.id=t.chat_id AND c.device_id=$3
	      AND c.jid=t.destination_jid AND COALESCE(c.canonical_chat_id,c.id)=c.id
	    LEFT JOIN contacts p ON p.account_id=c.account_id AND p.id=c.contact_id
	    LEFT JOIN chat_groups g ON g.account_id=c.account_id AND g.chat_id=c.id
	    WHERE t.account_id=$1 AND t.operation_id=$2 ORDER BY t.chat_id`, accountID, operationID, op.DeviceID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var target ForwardTarget
		if err = rows.Scan(&target.ChatID, &target.JID, &target.ProviderMessageID, &target.State, &target.Code, &target.Error, &target.CanRetry, &target.DestinationName); err != nil {
			rows.Close()
			return nil, err
		}
		op.Results = append(op.Results, target)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	for i := range op.Results {
		target := &op.Results[i]
		if target.State == "sending" || target.State == "uncertain" || target.State == "sent" {
			message, findErr := r.GetVisibleByReference(ctx, accountID, target.ChatID, target.ProviderMessageID)
			if findErr == nil && message.DeviceID != nil && *message.DeviceID == op.DeviceID && message.IsFromMe {
				if op.SharingLimits != nil {
					message, findErr = r.MergeMessageSharingLimits(ctx, accountID, op.DeviceID, target.ChatID, target.ProviderMessageID, *op.SharingLimits)
					if findErr != nil {
						return nil, findErr
					}
				}
				target.Message = message
				target.State = "sent"
				target.Code = ""
				target.Error = ""
				target.CanRetry = false
				_, err = r.db.Exec(ctx, `UPDATE message_forward_targets SET state='sent',code='',safe_error='',can_retry=FALSE,updated_at=NOW() WHERE account_id=$1 AND operation_id=$2 AND chat_id=$3 AND state IN ('sending','uncertain')`, accountID, operationID, target.ChatID)
				if err != nil {
					return nil, err
				}
			}
		}
		if target.State != "sent" && target.State != "failed" {
			op.Complete = false
		}
	}
	return op, nil
}

func (r *MessageRepository) ClaimForwardTarget(ctx context.Context, accountID, operationID, chatID uuid.UUID) (bool, error) {
	result, err := r.db.Exec(ctx, `UPDATE message_forward_targets SET state='sending',started_at=NOW(),updated_at=NOW() WHERE account_id=$1 AND operation_id=$2 AND chat_id=$3 AND state='pending'`, accountID, operationID, chatID)
	return err == nil && result.RowsAffected() == 1, err
}

func (r *MessageRepository) FinishForwardTarget(ctx context.Context, accountID, operationID, chatID uuid.UUID, state, code, safeError string, canRetry bool) error {
	_, err := r.db.Exec(ctx, `UPDATE message_forward_targets SET state=$4::text,code=$5::text,safe_error=$6::text,can_retry=$7,updated_at=NOW() WHERE account_id=$1 AND operation_id=$2 AND chat_id=$3 AND state='sending'`, accountID, operationID, chatID, state, code, safeError, canRetry)
	return err
}
