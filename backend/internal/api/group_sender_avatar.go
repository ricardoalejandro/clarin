package api

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

// A visible sender needs neither the conversation history nor a CRM profile.
// Anchor the read to this exact group and active device. A roster containing
// a stable LID never grants access via an old, possibly reassigned phone.
// Only a mapping observed on this line's current session can bridge the two.
const groupSenderAvatarSQL = `
 SELECT c.jid, COALESCE(a.lid_jid,$4::text), s.session_fingerprint,
        c.binding_revision,s.identity_revision,COALESCE(v.revision,0)
 FROM chats c
 JOIN chat_groups g ON g.account_id=c.account_id AND g.chat_id=c.id
 JOIN devices d ON d.account_id=c.account_id AND d.id=c.device_id
 JOIN whatsapp_identity_scopes s ON s.account_id=d.account_id AND s.device_id=d.id
 LEFT JOIN whatsapp_device_owner_epochs e ON e.account_id=d.account_id AND e.device_id=d.id AND e.ended_at IS NULL
 LEFT JOIN whatsapp_identity_group_versions v ON v.account_id=d.account_id AND v.device_id=d.id AND v.group_jid=c.jid
 LEFT JOIN whatsapp_peer_identity_aliases a ON a.account_id=d.account_id AND a.device_id=d.id
      AND a.session_generation=s.session_generation AND (a.pn_jid=$4::text OR a.lid_jid=$4::text)
 WHERE c.account_id=$1 AND c.id=$2 AND c.device_id=$3 AND c.canonical_chat_id IS NULL
 AND c.jid LIKE '%@g.us' AND g.membership_status='member'
 AND d.status='connected' AND d.delete_operation_id IS NULL
 AND COALESCE(NULLIF(d.provider,''),'whatsapp_web')='whatsapp_web' AND s.session_fingerprint<>''
 AND ((c.whatsapp_owner_id IS NULL AND e.id IS NULL AND c.channel_key=$5::text)
      OR (c.whatsapp_owner_id=e.owner_id AND c.binding_state='verified_continuity' AND e.session_fingerprint=s.session_fingerprint))
 AND EXISTS (
   SELECT FROM jsonb_array_elements(g.participants) AS participant
   WHERE COALESCE(NULLIF(participant->>'lid',''),participant->>'jid')
      IN ($4::text,a.pn_jid,a.lid_jid)
 )`

type groupSenderAvatarScope struct {
	group, address, session     string
	binding, identity, revision int64
}

func (s *Server) groupSenderScope(ctx context.Context, account, chat, device uuid.UUID, jid string) (groupSenderAvatarScope, error) {
	var scope groupSenderAvatarScope
	err := s.repos.DB().QueryRow(ctx, groupSenderAvatarSQL, account, chat, device, jid, repository.GroupChannelKey(device)).
		Scan(&scope.group, &scope.address, &scope.session, &scope.binding, &scope.identity, &scope.revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return groupSenderAvatarScope{}, fiber.ErrNotFound
	}
	if err != nil {
		return groupSenderAvatarScope{}, fiber.ErrServiceUnavailable
	}
	return scope, nil
}

type groupSenderPhoto func(context.Context, uuid.UUID, uuid.UUID, string, domain.GroupParticipant, string) ([]byte, error)

func (s *Server) serveGroupSenderPreview(c *fiber.Ctx, photo groupSenderPhoto) error {
	account := c.Locals("account_id").(uuid.UUID)
	if !s.pool.GroupsEnabledForAccount(account) {
		return fiber.ErrNotFound
	}
	chat, err := uuid.Parse(c.Params("id"))
	if err != nil || chat == uuid.Nil {
		return fiber.ErrBadRequest
	}
	device, err := uuid.Parse(c.Query("device_id"))
	if err != nil || device == uuid.Nil || len(c.Context().QueryArgs().PeekMulti("device_id")) != 1 || !c.QueryBool("preview") {
		return fiber.ErrBadRequest
	}
	jid, err := groupMemberReference(c.Params("participantJID"))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.UserContext(), 8*time.Second)
	defer cancel()
	scope, err := s.groupSenderScope(ctx, account, chat, device, jid)
	if err != nil {
		return err
	}
	member := domain.GroupParticipant{JID: scope.address}
	if strings.HasSuffix(scope.address, "@lid") {
		member.LID = scope.address
	}
	data, err := photo(ctx, account, device, scope.group, member, scope.session)
	if err != nil {
		return sendGroupParticipantPhoto(c, nil, err)
	}
	// The device can be relinked or the member removed while WhatsApp
	// answers. Never let that late response paint a different identity.
	current, err := s.groupSenderScope(ctx, account, chat, device, jid)
	if err != nil {
		return err
	}
	if current != scope {
		return fiber.ErrNotFound
	}
	return sendGroupParticipantPhoto(c, data, nil)
}
