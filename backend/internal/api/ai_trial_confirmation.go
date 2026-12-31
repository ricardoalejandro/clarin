package api

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/whatsappcloud"
)

// Trial chats have no server-side WhatsApp transcript. Authenticate that this
// operator was actually shown an offer for this exact draft and key revision.
// This receipt contains no text or contact data and is never valid in live chat.
func aiTrialScope(actor repository.AIBotActor, c repository.AIBotChange) []byte {
	return []byte(fmt.Sprintf("ai.trial.offer:v1:%s:%s:%s:%d:%d", actor.Account, actor.User, c.ID, c.Revision, c.KeyRevision))
}

func validTrialConfirmation(cipher *whatsappcloud.TokenCipher, scope []byte, token string, now time.Time) bool {
	if token == "" || len(token) > 128 {
		return false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil {
		return false
	}
	issued, err := cipher.Open(raw, scope)
	if err != nil {
		return false
	}
	timestamp, err := strconv.ParseInt(issued, 10, 64)
	age := now.Sub(time.Unix(timestamp, 0))
	return err == nil && age >= 0 && age < 10*time.Minute
}

func aiTrialResponse(c *fiber.Ctx, cipher *whatsappcloud.TokenCipher, scope []byte, answer domain.AIBotReply, local bool, version string, comparison bool, state *trialConversation) error {
	result := fiber.Map{"success": true, "local": local, "reply": answer, "outcome": answer.TrialOutcome()}
	// A saved case is an isolated question. It cannot extend an invitation
	// in the interactive rehearsal or seed its conversational context.
	if comparison {
		return c.JSON(result)
	}
	if state != nil {
		if err := state.attach(cipher, trialContextScope(scope), result, time.Now()); err != nil {
			return aiBad(c, 503, "No se pudo conservar el ensayo. Reinicia la prueba.")
		}
	}
	if !local {
		result["knowledge_version"] = version
	}
	if answer.AwaitingConfirmation {
		token, err := cipher.Seal(strconv.FormatInt(time.Now().Unix(), 10), scope)
		if err != nil {
			return aiBad(c, 503, "No se pudo preparar la confirmación de prueba.")
		}
		result["confirmation_token"] = base64.RawURLEncoding.EncodeToString(token)
	}
	return c.JSON(result)
}
