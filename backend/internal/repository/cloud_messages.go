package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

// A delayed app echo acknowledges only inbound messages that were already
// visible on this exact line at its provider timestamp, never history.
func (r CloudSync) EchoBoundary(ctx context.Context, account, device, chat uuid.UUID, stamp time.Time) (*time.Time, *uuid.UUID, error) {
	var at time.Time
	var id uuid.UUID
	err := r.DB.QueryRow(ctx, `SELECT timestamp,id FROM messages WHERE account_id=$1 AND device_id=$2 AND chat_id=$3
	 AND provider='whatsapp_cloud_api' AND NOT is_from_me AND NOT coalesce(is_revoked,false) AND timestamp<=$4
	 AND coalesce(sender->>'origin','')<>'history' ORDER BY timestamp DESC,id DESC LIMIT 1`, account, device, chat, stamp).Scan(&at, &id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return &at, &id, nil
}

// PhoneRetired is scoped to the business on the exact line. Account-level
// contacts and other devices can still use their independent associations.
func (r CloudSync) PhoneRetired(ctx context.Context, account, device uuid.UUID, jid string) (bool, error) {
	var retired bool
	err := r.DB.QueryRow(ctx, `SELECT EXISTS (
 SELECT FROM cloud_retired_phones p JOIN devices d ON d.account_id=p.account_id AND d.id=p.device_id AND d.waba_id=p.waba_id
 WHERE p.account_id=$1 AND p.device_id=$2 AND p.peer_jid=$3)`, account, device, jid).Scan(&retired)
	return retired, err
}

// A BSUID can appear on several lines of the same business. Phone visibility
// is line-specific. Only a previous binding on this exact line is reusable.
func (r CloudSync) BindAddress(ctx context.Context, account, device uuid.UUID, bsuid, jid string) (string, error) {
	var resolved string
	err := r.DB.QueryRow(ctx, `INSERT INTO cloud_peer_addresses AS p(account_id,device_id,waba_id,bsuid,peer_jid)
 SELECT account_id,id,waba_id,$3,$4 FROM devices WHERE account_id=$1 AND id=$2 AND provider='whatsapp_cloud_api' AND waba_id IS NOT NULL
 ON CONFLICT(account_id,device_id,waba_id,bsuid) DO UPDATE SET peer_jid=p.peer_jid
 WHERE p.retired_at IS NULL AND (p.peer_jid=EXCLUDED.peer_jid OR p.peer_jid LIKE '%@bsuid' OR EXCLUDED.peer_jid LIKE '%@bsuid')
 RETURNING peer_jid`, account, device, bsuid, jid).Scan(&resolved)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrContactIdentityConflict
	}
	return resolved, err
}

// BindReceipt runs only after matching an outbound WAMID to its own chat.
// A receipt can supply an alias to correlate a later preference, but can
// never create a contact, revive an old address or change an existing peer.
func (r CloudSync) BindReceipt(ctx context.Context, account, device, chat uuid.UUID, bsuid, phone string) error {
	_, err := r.DB.Exec(ctx, `INSERT INTO cloud_peer_addresses(account_id,device_id,waba_id,bsuid,peer_jid)
 SELECT d.account_id,d.id,d.waba_id,$4,c.jid
 FROM devices d JOIN chats c ON c.account_id=d.account_id AND c.device_id=d.id
 WHERE d.account_id=$1 AND d.id=$2 AND c.id=$3 AND c.jid=$5::text||'@s.whatsapp.net'
 AND d.provider='whatsapp_cloud_api' AND d.waba_id IS NOT NULL
 AND c.channel_key='whatsapp_cloud_api:'||d.id::text AND c.cloud_address_retired_at IS NULL
 AND NOT EXISTS(SELECT 1 FROM cloud_retired_phones p WHERE p.account_id=d.account_id AND p.device_id=d.id
 AND p.waba_id=d.waba_id AND p.peer_jid=c.jid)
 ON CONFLICT(account_id,device_id,waba_id,bsuid) DO NOTHING`, account, device, chat, bsuid, phone)
	return err
}

func (r CloudSync) PrivateAddress(ctx context.Context, account, device uuid.UUID, jid string) (string, error) {
	var id string
	err := r.DB.QueryRow(ctx, `SELECT p.bsuid FROM cloud_peer_addresses p JOIN devices d ON d.account_id=p.account_id AND d.id=p.device_id AND d.waba_id=p.waba_id
 WHERE p.retired_at IS NULL AND d.account_id=$1 AND d.id=$2 AND p.peer_jid=$3 AND p.peer_jid LIKE '%@bsuid' AND d.provider='whatsapp_cloud_api'
 AND d.status='connected' AND d.api_sending_enabled`, account, device, jid).Scan(&id)
	return id, err
}

// RetireAddress preserves the old transcript but closes the former service
// window. A system notification isn't consent to create or contact a new
// identity. Keep a tombstone even when the notification beats an old webhook.
func (r CloudSync) RetireAddress(ctx context.Context, account, device uuid.UUID, previous, opaque, phoneJID string, at time.Time) error {
	tx, err := r.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if phoneJID != "" {
		// Use the same lock as cloud_guard_phone_insert. An in-flight first
		// message either creates a row before UPDATE or sees the tombstone.
		if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 71309))`, device.String()+"|"+phoneJID); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO cloud_retired_phones(account_id,device_id,waba_id,peer_jid,retired_at)
 SELECT account_id,id,waba_id,$3,$4 FROM devices WHERE account_id=$1 AND id=$2 AND provider='whatsapp_cloud_api' AND waba_id IS NOT NULL
 ON CONFLICT DO NOTHING`, account, device, phoneJID, at); err != nil {
			return err
		}
		// Retire earlier phone aliases even if this webhook omits previous_user_id.
		if _, err = tx.Exec(ctx, `UPDATE cloud_peer_addresses p SET retired_at=$4 FROM devices d
 WHERE p.account_id=$1 AND p.device_id=$2 AND p.peer_jid=$3 AND p.retired_at IS NULL
 AND d.account_id=p.account_id AND d.id=p.device_id AND d.waba_id=p.waba_id`, account, device, phoneJID, at); err != nil {
			return err
		}
	}
	var bound string
	if previous != "" {
		err = tx.QueryRow(ctx, `INSERT INTO cloud_peer_addresses AS p(account_id,device_id,waba_id,bsuid,peer_jid,retired_at)
 SELECT account_id,id,waba_id,$3,$4,$5 FROM devices WHERE account_id=$1 AND id=$2 AND provider='whatsapp_cloud_api' AND waba_id IS NOT NULL
 ON CONFLICT(account_id,device_id,waba_id,bsuid) DO UPDATE SET retired_at=coalesce(p.retired_at,EXCLUDED.retired_at)
 RETURNING peer_jid`, account, device, previous, opaque, at).Scan(&bound)
		if err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE chats c SET cloud_address_retired_at=$5,
 customer_service_window_expires_at=NULL, state_version=state_version+1,updated_at=now()
 WHERE c.account_id=$1 AND c.device_id=$2 AND c.channel_key='whatsapp_cloud_api:'||$2::uuid::text
 AND c.jid<>'' AND c.jid IN ($3,$4) AND c.cloud_address_retired_at IS NULL`, account, device, bound, phoneJID, at); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r CloudSync) FillName(ctx context.Context, account, id uuid.UUID, phone, name string) error {
	if name == "" {
		return nil
	}
	_, err := r.DB.Exec(ctx, `UPDATE contacts SET name=$4,updated_at=now()
 WHERE account_id=$1 AND id=$2 AND (coalesce(trim(name),'')='' OR name=$3)
 AND coalesce(trim(custom_name),'')=''`, account, id, phone, name)
	return err
}

func (r CloudSync) TemplateFailure(ctx context.Context, account, id uuid.UUID, state string) error {
	_, err := r.DB.Exec(ctx, `UPDATE whatsapp_message_templates SET status=$3,updated_at=now()
 WHERE account_id=$1 AND id=$2 AND status='submitting' AND meta_template_id IS NULL`, account, id, state)
	return err
}

const cloudMediaJoin = ` FROM messages m
 JOIN chats c ON m.chat_id=c.id AND m.account_id=c.account_id AND c.device_id=m.device_id
 JOIN devices d ON d.id=m.device_id AND d.account_id=m.account_id
 WHERE m.account_id=$1 AND m.device_id=$2 AND m.chat_id=$3 AND d.provider='whatsapp_cloud_api'
 AND d.status='connected' AND m.provider=d.provider AND m.cloud_media_id IS NOT NULL
 AND NOT COALESCE(m.is_revoked,false) AND NOT COALESCE(m.media_deleted,false) AND NOT COALESCE(m.is_view_once,false)`

func (r CloudSync) Media(ctx context.Context, account, device, chat, id uuid.UUID) (string, error) {
	var media string
	err := r.DB.QueryRow(ctx, `SELECT m.cloud_media_id`+cloudMediaJoin+` AND m.id=$4`, account, device, chat, id).Scan(&media)
	return media, err
}
func (r CloudSync) Available(ctx context.Context, account, device, chat uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := r.DB.Query(ctx, `SELECT m.id`+cloudMediaJoin+` AND m.id=ANY($4::uuid[])`, account, device, chat, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// CreateCloudInbound commits live-message state together. Otherwise a
// provider retry after a window failure would find an existing WAMID and
// skip the lead, bot and inbox notifications for that turn.
func (r *MessageRepository) CreateCloudInbound(ctx context.Context, m *domain.Message, chat *domain.Chat, phone, media string) error {
	if m == nil || chat == nil || m.AccountID != chat.AccountID || m.ChatID != chat.ID ||
		m.DeviceID == nil || chat.DeviceID == nil || *m.DeviceID != *chat.DeviceID ||
		m.FromJID == nil || *m.FromJID != chat.JID || m.Provider == nil ||
		*m.Provider != domain.DeviceProviderWhatsAppCloudAPI || m.IsFromMe || m.Sender != nil ||
		(phone != "" && *m.FromJID != phone+"@s.whatsapp.net") {
		return ErrChatBindingChanged
	}
	return r.createMessage(ctx, m, nil, func(tx pgx.Tx) error {
		// The insert already holds the chat lock. Keep consent and the
		// subsequent lead tied to the same contact on this exact line.
		var current bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM chats c
 JOIN devices d ON d.account_id=c.account_id AND d.id=c.device_id
 WHERE c.account_id=$1 AND c.device_id=$2 AND c.id=$3 AND c.jid=$4
 AND d.provider='whatsapp_cloud_api' AND c.channel_key='whatsapp_cloud_api:'||d.id::text
 AND c.cloud_address_retired_at IS NULL AND c.canonical_chat_id IS NULL
 AND c.contact_id IS NOT DISTINCT FROM $5::uuid)`,
			m.AccountID, *m.DeviceID, m.ChatID, *m.FromJID, chat.ContactID).Scan(&current)
		if err != nil {
			return err
		}
		if !current {
			return ErrContactIdentityConflict
		}
		api := WhatsAppAPIRepository{db: tx}
		if phone != "" {
			if err = api.RecordInboundOptIn(ctx, m.AccountID, chat.ContactID, phone, "Mensaje iniciado por el contacto: "+m.MessageID, m.Timestamp); err != nil {
				return err
			}
		}
		if err = linkCloudMedia(ctx, tx, m, media); err != nil {
			return err
		}
		return api.UpdateChatServiceWindow(ctx, m.ChatID, *m.Provider, true, m.Timestamp)
	})
}

// History is delivered separately from its media. Upgrade only a matching
// placeholder or a missing reference, never undo a later edit or deletion.
func (r CloudSync) LinkMedia(ctx context.Context, m *domain.Message, media string) error {
	return linkCloudMedia(ctx, r.DB, m, media)
}

func linkCloudMedia(ctx context.Context, db whatsAppAPIDatabase, m *domain.Message, media string) error {
	if media == "" || m.DeviceID == nil {
		return nil
	}
	_, err := db.Exec(ctx, `WITH changed AS (
 UPDATE messages SET cloud_media_id=$5,
 body=CASE WHEN message_type='media_placeholder' AND cloud_mutation_at IS NULL THEN $6::text ELSE body END,
 message_type=$7,media_mimetype=$8,media_filename=$9
 WHERE account_id=$1 AND device_id=$2 AND chat_id=$3 AND message_id=$4
 AND provider='whatsapp_cloud_api' AND is_from_me=$10 AND (message_type='media_placeholder' OR message_type=$7)
 AND cloud_media_id IS NULL AND NOT coalesce(is_revoked,false) AND NOT coalesce(media_deleted,false) AND NOT coalesce(is_view_once,false)
 RETURNING timestamp,body
 ) UPDATE chats c SET last_message=changed.body FROM changed WHERE c.account_id=$1 AND c.device_id=$2 AND c.id=$3
 AND c.last_message_at=changed.timestamp AND c.last_message='[media_placeholder]'`,
		m.AccountID, *m.DeviceID, m.ChatID, m.MessageID, media, m.Body, m.MessageType, m.MediaMimetype, m.MediaFilename, m.IsFromMe)
	return err
}

// Scope alterations to the exact sender, line and chat. Meta can deliver a
// mutation before its message. Let the bounded queue retry only that case.
// Only return a chat for a committed change, never replay a stale edit.
func (r CloudSync) Mutate(ctx context.Context, account, device uuid.UUID, jid, original string, outgoing, revoke bool, at time.Time, text string) (uuid.UUID, error) {
	tx, err := r.DB.Begin(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback(ctx)
	var chat, id uuid.UUID
	var stamp time.Time
	var changed *time.Time
	var revoked bool
	err = tx.QueryRow(ctx, `SELECT c.id,m.id,m.timestamp,m.cloud_mutation_at,coalesce(m.is_revoked,false)
 FROM chats c JOIN messages m ON m.account_id=c.account_id AND m.device_id=c.device_id AND m.chat_id=c.id
 WHERE c.account_id=$1 AND c.device_id=$2 AND c.jid=$3 AND m.message_id=$4 AND m.is_from_me=$5
 AND m.provider='whatsapp_cloud_api' LIMIT 1 FOR UPDATE OF c,m`, account, device, jid, original, outgoing).Scan(&chat, &id, &stamp, &changed, &revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrCloudStaleMessage
	}
	if err != nil {
		return uuid.Nil, err
	}
	if revoked || at.Before(stamp) || (changed != nil && (at.Before(*changed) || (!revoke && at.Equal(*changed)))) {
		return uuid.Nil, nil
	}
	_, err = tx.Exec(ctx, `UPDATE messages SET body=CASE WHEN $3 THEN NULL ELSE $4::text END,is_revoked=$3,is_edited=NOT $3,
 link_preview=NULL,link_preview_media_asset_id=NULL,cloud_mutation_at=$5,
 cloud_media_id=CASE WHEN $3 THEN NULL ELSE cloud_media_id END,media_url=CASE WHEN $3 THEN NULL ELSE media_url END
 WHERE account_id=$1 AND id=$2`, account, id, revoke, text, at)
	if err != nil {
		return uuid.Nil, err
	}
	if revoke {
		text = "Mensaje eliminado"
		_, err = tx.Exec(ctx, `UPDATE chats c SET
    unread_count=(SELECT count(*) FROM messages m WHERE m.account_id=c.account_id AND m.chat_id=c.id AND NOT m.is_from_me AND NOT m.is_read AND NOT coalesce(m.is_revoked,false)),
    waiting_since=(SELECT min(timestamp) FROM messages m WHERE m.account_id=c.account_id AND m.chat_id=c.id AND NOT m.is_from_me AND NOT coalesce(m.is_revoked,false) AND coalesce(m.sender->>'origin','')<>'history'
    AND (c.attention_through_at IS NULL OR (m.timestamp,m.id)>(c.attention_through_at,c.attention_through_id)))
    WHERE c.account_id=$1 AND c.id=$2`, account, chat)
		if err != nil {
			return uuid.Nil, err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE chats c SET state_version=state_version+1,
 last_message=CASE WHEN c.last_message_at=$3 AND $4=(SELECT id FROM messages m WHERE m.account_id=$1 AND m.chat_id=$2 ORDER BY timestamp DESC,created_at DESC,id DESC LIMIT 1)
 THEN $5::text ELSE c.last_message END WHERE c.account_id=$1 AND c.id=$2`, account, chat, stamp, id, text)
	if err != nil {
		return uuid.Nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return uuid.Nil, err
	}
	return chat, nil
}
