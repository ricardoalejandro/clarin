package api

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/whatsapp"
)

// Only the verified owner of this direct chat can supply the sender photo.
// Never resolve it from a recipient, a CRM contact or a client-provided JID.
const lineAvatarSQL = `
 SELECT e.id,o.id,o.own_pn,s.session_fingerprint,s.session_generation
 FROM chats c
 JOIN devices d ON d.account_id=c.account_id AND d.id=c.device_id
 JOIN whatsapp_device_owner_epochs e ON e.account_id=d.account_id AND e.device_id=d.id
      AND e.ended_at IS NULL AND e.owner_id=c.whatsapp_owner_id
 JOIN whatsapp_conversation_owners o ON o.account_id=c.account_id AND o.id=e.owner_id
 JOIN whatsapp_identity_scopes s ON s.account_id=d.account_id AND s.device_id=d.id
      AND s.session_fingerprint=e.session_fingerprint
 WHERE c.account_id=$1 AND c.id=$2 AND c.device_id=$3 AND c.binding_revision=$4
 AND c.binding_state='verified_continuity' AND c.canonical_chat_id IS NULL
 AND c.channel_key='whatsapp_web_owner:'||o.id::text
 AND (c.jid LIKE '%@s.whatsapp.net' OR c.jid LIKE '%@lid')
 AND d.status='connected' AND d.delete_operation_id IS NULL
 AND COALESCE(NULLIF(d.provider,''),'whatsapp_web')='whatsapp_web'
 AND o.own_pn<>'' AND s.session_fingerprint<>'' AND s.session_generation>0`

type lineAvatarScope struct {
	epoch, owner   uuid.UUID
	ownPN, session string
	generation     int64
}

func (s *Server) lineAvatarScope(ctx context.Context, account, chat, device uuid.UUID, revision int64) (lineAvatarScope, error) {
	var scope lineAvatarScope
	err := s.repos.DB().QueryRow(ctx, lineAvatarSQL, account, chat, device, revision).
		Scan(&scope.epoch, &scope.owner, &scope.ownPN, &scope.session, &scope.generation)
	if errors.Is(err, pgx.ErrNoRows) {
		return lineAvatarScope{}, fiber.ErrNotFound
	}
	if err != nil {
		return lineAvatarScope{}, fiber.ErrServiceUnavailable
	}
	return scope, nil
}

func (s *Server) handleGetLineAvatar(c *fiber.Ctx) error {
	return s.serveLineAvatar(c, s.pool.LineAvatarPreview)
}

type lineAvatarPhoto func(context.Context, uuid.UUID, uuid.UUID, string, string) ([]byte, error)

func (s *Server) serveLineAvatar(c *fiber.Ctx, photo lineAvatarPhoto) error {
	c.Set(fiber.HeaderCacheControl, "private, no-store")
	c.Set(fiber.HeaderVary, "Cookie, Authorization")
	account := c.Locals("account_id").(uuid.UUID)
	chat, err := uuid.Parse(c.Params("id"))
	if err != nil || chat == uuid.Nil || c.Context().QueryArgs().Len() != 2 {
		return fiber.ErrBadRequest
	}
	device, err := uuid.Parse(c.Query("device_id"))
	if err != nil || device == uuid.Nil {
		return fiber.ErrBadRequest
	}
	revision, err := strconv.ParseUint(c.Query("binding_revision"), 10, 63)
	if err != nil {
		return fiber.ErrBadRequest
	}

	ctx, cancel := context.WithTimeout(c.UserContext(), 8*time.Second)
	defer cancel()
	scope, err := s.lineAvatarScope(ctx, account, chat, device, int64(revision))
	if err != nil {
		return err
	}
	data, err := photo(ctx, account, device, scope.ownPN, scope.session)
	if errors.Is(err, repository.ErrWhatsAppIdentitySessionChanged) || errors.Is(err, whatsapp.ErrDeviceDisconnected) {
		return fiber.ErrNotFound
	}
	if err != nil {
		return sendGroupParticipantPhoto(c, nil, err)
	}
	// A re-pair or reassignment while the preview loads must discard the bytes.
	current, err := s.lineAvatarScope(ctx, account, chat, device, int64(revision))
	if err != nil {
		return err
	}
	if current != scope {
		return fiber.ErrNotFound
	}
	return sendGroupParticipantPhoto(c, data, nil)
}
