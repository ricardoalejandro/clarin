package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

func validLocalPhotoAlbum(id string, index *int32) bool {
	if !strings.HasPrefix(id, "local:") || index == nil || *index < 0 || *index >= 60 {
		return false
	}
	group, err := uuid.Parse(strings.TrimPrefix(id, "local:"))
	return err == nil && group != uuid.Nil && id == "local:"+group.String()
}

// Runs after authentication/permission checks. Only the authenticated actor can
// supply identity; the composer may supply an idempotency key and read boundary.
func (s *Server) messageActorMiddleware(c *fiber.Ctx) error {
	accountID, ok := c.Locals("account_id").(uuid.UUID)
	if !ok {
		return fiber.ErrUnauthorized
	}
	userID, ok := c.Locals("user_id").(uuid.UUID)
	if !ok {
		return fiber.ErrUnauthorized
	}
	user, err := s.repos.User.GetByID(c.Context(), userID)
	if err != nil || user == nil {
		return fiber.ErrUnauthorized
	}
	name := user.DisplayName
	if name == "" {
		name = user.Username
	}
	var req struct {
		DeviceID   string `json:"device_id"`
		ChatID     string `json:"chat_id"`
		To         string `json:"to"`
		Through    string `json:"attention_through_message_id"`
		Operation  string `json:"client_operation_id"`
		QuickReply bool   `json:"quick_reply"`
		MediaType  string `json:"media_type"`
		AlbumID    string `json:"album_id"`
		AlbumIndex *int32 `json:"album_index"`
		Defer      bool   `json:"defer_attention"`
	}
	manual, _ := c.Locals("manual_send").(*manualSend)
	if parseErr := c.BodyParser(&req); parseErr != nil && manual != nil {
		return fiber.ErrBadRequest
	}
	value := domain.MessageSendContext{AccountID: accountID, Sender: domain.MessageSender{UserID: &userID, Name: name, Origin: "manual"}, DeferAttention: req.Defer}
	if req.QuickReply {
		value.Sender.Origin = "quick_reply"
	}
	if req.AlbumID != "" || req.AlbumIndex != nil {
		if manual == nil || !manual.queued || req.QuickReply || req.MediaType != domain.MessageTypeImage ||
			!validLocalPhotoAlbum(req.AlbumID, req.AlbumIndex) {
			return c.Status(400).JSON(fiber.Map{"success": false, "error": "La agrupación de fotos no es válida."})
		}
		value.AlbumID, value.AlbumIndex = &req.AlbumID, req.AlbumIndex
	}
	var target *domain.Chat
	if group, ok := c.Locals("group_chat").(*domain.Chat); ok {
		target = group
	} else if req.ChatID != "" {
		id, parseErr := uuid.Parse(req.ChatID)
		if parseErr != nil {
			return fiber.ErrBadRequest
		}
		target, err = s.repos.Chat.GetByID(c.Context(), id)
		if err != nil || target == nil || target.AccountID != accountID {
			return fiber.ErrNotFound
		}
	} else if req.To != "" {
		deviceID, parseErr := uuid.Parse(req.DeviceID)
		if parseErr != nil {
			return fiber.ErrBadRequest
		}
		target, err = s.repos.Chat.FindByDeviceJID(c.Context(), accountID, deviceID, req.To)
		if err != nil {
			return fiber.ErrInternalServerError
		}
	}
	if target != nil {
		if manual != nil {
			manual.target = target
		}
		value.ChatID = target.ID
		if !domain.IsGroupJID(target.JID) {
			value.ThroughAt, value.ThroughID, err = s.repos.Chat.IncomingBoundary(c.Context(), accountID, target.ID, req.Through)
			if err != nil {
				return c.Status(422).JSON(fiber.Map{"success": false, "error": "El mensaje al que respondes ya no está disponible."})
			}
		}
	}
	var operationID uuid.UUID
	if req.Operation != "" {
		operationID, err = uuid.Parse(req.Operation)
		if err != nil || (manual != nil && operationID == uuid.Nil) {
			return fiber.ErrBadRequest
		}
		value.OperationID = &operationID
		hash := sha256.Sum256(append([]byte(c.Path()+":"), c.Body()...))
		digest := hex.EncodeToString(hash[:])
		legacyDigest := digest
		if manual != nil {
			digest = manualRequestDigest(c, digest)
		}
		result, dbErr := s.repos.DB().Exec(c.Context(), `INSERT INTO chat_send_operations(account_id,id,user_id,request_hash) VALUES($1,$2,$3,$4)
		 ON CONFLICT(account_id,id) DO NOTHING`, accountID, operationID, userID, digest)
		if dbErr != nil {
			return fiber.ErrInternalServerError
		}
		if result.RowsAffected() == 0 {
			var savedHash, state string
			var actor uuid.UUID
			var response []byte
			err = s.repos.DB().QueryRow(c.Context(), `SELECT request_hash,state,user_id,response FROM chat_send_operations WHERE account_id=$1 AND id=$2`, accountID, operationID).Scan(&savedHash, &state, &actor, &response)
			if err != nil {
				return fiber.ErrInternalServerError
			}
			legacy := manual != nil && !manual.queued && savedHash == legacyDigest
			if (savedHash != digest && !legacy) || actor != userID {
				return c.Status(409).JSON(fiber.Map{"success": false, "code": "send_operation_conflict", "error": "Este envío ya tiene otro contenido. Prepara un nuevo mensaje."})
			}
			if manual != nil && !legacy {
				outcome, message, lookupErr := s.repos.Message.ManualSendOutcome(c.Context(), accountID, userID, operationID)
				if lookupErr != nil {
					return fiber.ErrInternalServerError
				}
				if message != nil {
					return c.JSON(fiber.Map{"success": true, "operation_id": operationID, "message": message})
				}
				state = outcome
			} else if state == "sent" && len(response) > 0 {
				c.Type("json")
				return c.Send(response)
			} else {
				// Legacy and Cloud operations retain their original recovery contract.
				var chatID uuid.UUID
				var messageID string
				if e := s.repos.DB().QueryRow(c.Context(), `SELECT m.chat_id,m.message_id FROM chat_send_operations o
			 JOIN messages m ON m.account_id=o.account_id AND m.is_from_me AND
			  (m.send_operation_id=o.id OR (m.device_id=o.provider_device_id AND m.message_id=o.provider_message_id
			   AND (o.provider_chat_id IS NULL OR o.provider_chat_id=m.chat_id)))
			 WHERE o.account_id=$1 AND o.id=$2 AND o.user_id=$3 LIMIT 1`, accountID, operationID, userID).Scan(&chatID, &messageID); e == nil {
					message, e := s.repos.Message.GetByMessageID(c.Context(), chatID, messageID)
					if e == nil {
						return c.JSON(fiber.Map{"success": true, "message": message})
					}
				}
			}
			if state != "failed" {
				return c.Status(409).JSON(fiber.Map{"success": false, "code": "send_outcome_pending", "error": "El envío aún no está confirmado. Reintenta para comprobar su estado; no se enviará otra copia."})
			}
			claim, e := s.repos.DB().Exec(c.Context(), `UPDATE chat_send_operations SET state='sending',updated_at=NOW(),request_hash=$5
			 WHERE account_id=$1 AND id=$2 AND user_id=$3 AND request_hash=$4 AND state='failed'`, accountID, operationID, userID, savedHash, digest)
			if e != nil {
				return fiber.ErrInternalServerError
			}
			if claim.RowsAffected() == 0 {
				return c.Status(409).JSON(fiber.Map{"success": false, "code": "send_outcome_pending", "error": "El envío está en curso."})
			}
		}
		value.RecordProviderAttempt = func(ctx context.Context, deviceID uuid.UUID, stanza string) error {
			if manual != nil && (manual.device != deviceID || manual.stanza != "" || stanza == "") {
				return &chatBindingError{}
			}
			tag, err := s.repos.DB().Exec(ctx, `UPDATE chat_send_operations SET provider_device_id=$4,
			  provider_chat_id=$5,provider_message_id=$6 WHERE account_id=$1 AND id=$2 AND user_id=$3 AND state='sending'`,
				accountID, operationID, userID, deviceID, nullableChatID(value.ChatID), stanza)
			if err == nil && tag.RowsAffected() != 1 {
				return pgx.ErrNoRows
			}
			if err == nil && manual != nil {
				manual.stanza = stanza
			}
			return err
		}
	}
	c.Context().SetUserValue(domain.MessageSendContextKey, value)
	err = c.Next()
	if value.OperationID != nil {
		state := "uncertain"
		var response struct {
			Success bool   `json:"success"`
			Code    string `json:"code"`
		}
		_ = json.Unmarshal(c.Response().Body(), &response)
		if err == nil && c.Response().StatusCode() < 300 && response.Success {
			state = "sent"
		} else if err == nil && c.Response().StatusCode() < 500 && response.Code != "send_outcome_pending" {
			state = "failed"
		}
		body := validResponseJSON(c.Response().Body())
		if manual != nil {
			// A transport error after handoff is never safe to replay. Before
			// handoff even an upload failure cannot have sent a chat message.
			if state != "sent" {
				state = "failed"
				if manual.stanza != "" {
					state = "uncertain"
					err = c.Status(409).JSON(fiber.Map{"success": false, "code": "send_outcome_pending", "error": "Aún no se pudo confirmar el envío. Comprueba su estado antes de continuar."})
				}
			}
			body = nil // manual replays use the current, account-scoped message
		}
		_, _ = s.repos.DB().Exec(c.Context(), `UPDATE chat_send_operations SET state=$3,response=$4::jsonb,updated_at=NOW()
		 WHERE account_id=$1 AND id=$2 AND user_id=$5 AND state='sending'`, accountID, operationID, state, json.RawMessage(body), userID)
	}
	return err
}

func nullableChatID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

func validResponseJSON(body []byte) []byte {
	if json.Valid(body) {
		return body
	}
	return []byte(`{}`)
}

func (s *Server) handleAcknowledgeChat(c *fiber.Ctx) error {
	accountID := c.Locals("account_id").(uuid.UUID)
	chatID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return fiber.ErrBadRequest
	}
	var req struct {
		Through string `json:"through_message_id"`
	}
	if c.BodyParser(&req) != nil || strings.TrimSpace(req.Through) == "" {
		return c.Status(422).JSON(fiber.Map{"success": false, "error": "Abre la conversación antes de marcarla atendida."})
	}
	if err = s.repos.Chat.AcknowledgeAttention(c.Context(), accountID, chatID, req.Through); err != nil {
		if err == pgx.ErrNoRows {
			return fiber.ErrNotFound
		}
		return fiber.ErrInternalServerError
	}
	s.invalidateChatCaches(accountID, &chatID)
	state, err := s.repos.Chat.State(c.Context(), accountID, chatID)
	if err != nil {
		return fiber.ErrInternalServerError
	}
	return c.JSON(fiber.Map{"success": true, "chat_state": state})
}
