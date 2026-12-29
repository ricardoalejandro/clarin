package repository

import (
	"context"
	"math"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

const contextMessageColumns = `id, account_id, device_id, chat_id, message_id, from_jid, from_name, body,
	message_type, media_url, media_mimetype, media_filename, media_size, media_asset_id,
	is_from_me, is_read, status, delivered_at, read_at, COALESCE(is_edited,false), provider, template_name, timestamp, created_at,
	quoted_message_id, quoted_body, quoted_sender, quoted_is_from_me,
	COALESCE(is_revoked,false), COALESCE(is_view_once,false), COALESCE(media_deleted,false),
	latitude, longitude, contact_name, contact_phone, contact_vcard, sender,link_preview,link_preview_media_asset_id,link_preview_version,forwarding,audio_ptt,sharing_limits,album_id,album_index`

// GetByReference resolves either the local UUID or the WhatsApp message ID,
// always inside the selected account and chat.
func (r *MessageRepository) GetByReference(ctx context.Context, accountID, chatID uuid.UUID, reference string) (*domain.Message, error) {
	canonical, ids, err := r.conversationScope(ctx, accountID, chatID)
	if err != nil {
		return nil, err
	}
	if localID, parseErr := uuid.Parse(reference); parseErr != nil {
		var count int
		if err = r.db.QueryRow(ctx, logicalMessageReferenceCountSQL, accountID, canonical, reference).Scan(&count); err != nil {
			return nil, err
		}
		if count > 1 {
			return nil, ErrMessageIdentityAmbiguous
		}
	} else if localID.String() == reference {
		// Preserve the exact textual UUID priority without casting the indexed
		// column. A WhatsApp message ID may itself look like a UUID.
		message, lookupErr := scanContextMessage(r.db.QueryRow(ctx, `SELECT `+contextMessageColumns+`
			FROM messages WHERE account_id=$1 AND chat_id=ANY($2::uuid[]) AND id=$3`, accountID, ids, localID))
		if lookupErr != pgx.ErrNoRows {
			return message, lookupErr
		}
	}
	row := r.db.QueryRow(ctx, `SELECT `+contextMessageColumns+` FROM messages
		WHERE account_id=$1 AND chat_id=ANY($2::uuid[]) AND message_id=$3
		ORDER BY CASE WHEN chat_id=$4 THEN 0 ELSE 1 END, id LIMIT 1`, accountID, ids, reference, canonical)
	return scanContextMessage(row)
}

// Walk each authorized physical chat in index order. Remove duplicate echoes
// before applying any limit, and fetch the wide payload only for the final IDs.
const visibleMessageKeys = `
	SELECT candidate.id,candidate.timestamp FROM unnest($2::uuid[]) source(chat_id)
	CROSS JOIN LATERAL (
		SELECT m.id,m.timestamp FROM messages m WHERE m.account_id=$1 AND m.chat_id=source.chat_id
		  AND NOT EXISTS (SELECT 1 FROM whatsapp_message_aliases a WHERE a.account_id=m.account_id AND a.alias_message_id=m.id)
`

const windowMessages = `
	SELECT ` + contextMessageColumns + `,cloud_mutation_at FROM messages
	WHERE account_id=$1 AND id IN (SELECT id FROM page)
	ORDER BY timestamp,id`

// With multiple physical chats only the merged stream can skip rows. No source
// can contribute more than the first offset+limit visible keys to that merge.
func historyWindowBounds(sources, limit, offset int) (sourceLimit, sourceOffset, mergedOffset int) {
	if sources == 1 {
		return limit, offset, 0
	}
	if offset > math.MaxInt-limit {
		return math.MaxInt, 0, offset
	}
	return limit + offset, 0, offset
}

// GetWindowByChatID returns a chronological page. The offset is measured from
// newest to oldest, as in the chat history endpoint.
func (r *MessageRepository) GetWindowByChatID(ctx context.Context, accountID, chatID uuid.UUID, limit, offset int) ([]*domain.Message, error) {
	canonical, ids, err := r.conversationScope(ctx, accountID, chatID)
	if err != nil {
		return nil, err
	}
	sourceLimit, sourceOffset, mergedOffset := historyWindowBounds(len(ids), limit, offset)
	rows, err := r.db.Query(ctx, `WITH page AS MATERIALIZED (`+visibleMessageKeys+`
			ORDER BY m.timestamp DESC,m.id DESC LIMIT $3 OFFSET $4
		) candidate ORDER BY candidate.timestamp DESC,candidate.id DESC LIMIT $5 OFFSET $6
	)`+windowMessages, accountID, ids, sourceLimit, sourceOffset, limit, mergedOffset)
	if err != nil {
		return nil, err
	}
	return r.readMessageWindow(ctx, accountID, canonical, rows, limit)
}

// GetWindowAroundMessage keeps the original visible message anchored even if
// newer messages arrive after the history offset was computed. Newer rows are
// read nearest first, then returned chronologically with the target and older rows.
func (r *MessageRepository) GetWindowAroundMessage(ctx context.Context, accountID, chatID uuid.UUID, target *domain.Message, limit, newer int) ([]*domain.Message, error) {
	canonical, ids, err := r.conversationScope(ctx, accountID, chatID)
	if err != nil {
		return nil, err
	}
	if target == nil || target.AccountID != accountID || target.ChatID != canonical || newer < 0 || newer >= limit {
		return nil, pgx.ErrNoRows
	}
	rows, err := r.db.Query(ctx, `WITH page AS MATERIALIZED (
		(`+visibleMessageKeys+`
			  AND (m.timestamp,m.id)>($3::timestamptz,$4::uuid)
			ORDER BY m.timestamp,m.id LIMIT $5
		) candidate ORDER BY candidate.timestamp,candidate.id LIMIT $5)
		UNION ALL
		(`+visibleMessageKeys+`
			  AND (m.timestamp,m.id)<=($3::timestamptz,$4::uuid)
			ORDER BY m.timestamp DESC,m.id DESC LIMIT $6
		) candidate ORDER BY candidate.timestamp DESC,candidate.id DESC LIMIT $6)
	)`+windowMessages, accountID, ids, target.Timestamp, target.ID, newer, limit-newer)
	if err != nil {
		return nil, err
	}
	return r.readMessageWindow(ctx, accountID, canonical, rows, limit)
}

func (r *MessageRepository) readMessageWindow(ctx context.Context, accountID, canonical uuid.UUID, rows pgx.Rows, limit int) ([]*domain.Message, error) {
	defer rows.Close()
	messages := make([]*domain.Message, 0, limit)
	for rows.Next() {
		message, err := scanContextProjection(rows, true)
		if err != nil {
			return nil, err
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := r.hydrateConversationMediaRemoval(ctx, accountID, messages); err != nil {
		return nil, err
	}
	projectConversationMessages(messages, canonical)
	return messages, nil
}

type messageScanner interface {
	Scan(dest ...any) error
}

func scanContextMessage(scanner messageScanner) (*domain.Message, error) {
	return scanContextProjection(scanner, false)
}

// Storage cleanup and single references use the original narrow projection.
// Window pages additionally carry the provider's edit/revocation watermark.
func scanContextProjection(scanner messageScanner, window bool) (*domain.Message, error) {
	message := &domain.Message{}
	columns := []any{
		&message.ID, &message.AccountID, &message.DeviceID, &message.ChatID, &message.MessageID,
		&message.FromJID, &message.FromName, &message.Body, &message.MessageType, &message.MediaURL,
		&message.MediaMimetype, &message.MediaFilename, &message.MediaSize, &message.MediaAssetID,
		&message.IsFromMe, &message.IsRead, &message.Status, &message.DeliveredAt, &message.ReadAt, &message.IsEdited,
		&message.Provider, &message.TemplateName,
		&message.Timestamp, &message.CreatedAt, &message.QuotedMessageID, &message.QuotedBody,
		&message.QuotedSender, &message.QuotedIsFromMe, &message.IsRevoked, &message.IsViewOnce, &message.MediaDeleted,
		&message.Latitude, &message.Longitude, &message.ContactName, &message.ContactPhone,
		&message.ContactVCard, &message.Sender, &message.LinkPreview, &message.LinkPreviewMediaAssetID, &message.LinkPreviewVersion, &message.Forwarding, &message.AudioPTT, &message.SharingLimits, &message.AlbumID, &message.AlbumIndex,
		&message.CloudMutationAt,
	}
	if !window {
		columns = columns[:len(columns)-1]
	}
	if err := scanner.Scan(columns...); err != nil {
		return nil, err
	}
	return message, nil
}

var _ messageScanner = pgx.Row(nil)
