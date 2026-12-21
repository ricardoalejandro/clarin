package api

import (
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/whatsapp"
)

const recordingFilename = "nota-de-voz.ogg"

// Only an explicit multipart flag on a scoped chat upload enables the
// recorder. Ordinary audio attachments retain their original bytes and MIME.
func voiceRecordingRequest(c *fiber.Ctx, folder string, size int64) (bool, *fiber.Error) {
	form, err := c.MultipartForm()
	if err != nil {
		return false, fiber.NewError(400, "No se pudo leer el archivo.")
	}
	flags := form.Value["audio_ptt"]
	if len(flags) == 0 || (len(flags) == 1 && flags[0] == "false") {
		return false, nil
	}
	if len(flags) != 1 || flags[0] != "true" || folder != "uploads" ||
		len(form.Value["folder"]) > 1 || len(form.File) != 1 || len(form.File["file"]) != 1 {
		return false, fiber.NewError(400, "Envía una sola grabación como nota de voz.")
	}
	if size > whatsapp.MaxVoiceRecordingBytes {
		return false, fiber.NewError(413, "La nota de voz supera los 16 MB.")
	}
	claims, _ := c.Locals("claims").(*service.JWTClaims)
	if claims == nil || claims.SessionID == "" || claims.UserID == uuid.Nil || claims.AccountID == uuid.Nil ||
		claims.AccountID != c.Locals("account_id") || claims.UserID != c.Locals("user_id") ||
		c.Get("X-Chat-Session-Scope") == "" || !manualScopeMatches(c, claims.AccountID, claims.UserID) {
		return false, fiber.NewError(409, "Cambió la sesión. Revisa la cuenta antes de enviar.")
	}
	if !hasModulePermission(claims.Permissions, domain.PermChats) {
		return false, fiber.NewError(403, "No tienes permiso para enviar notas de voz.")
	}
	return true, nil
}

func writeDirectUploadResponse(c *fiber.Ctx, recording bool, response fiber.Map) error {
	if recording {
		response["audio_ptt"] = true
		response["content_type"] = whatsapp.VoiceRecordingMIME
		response["filename"] = recordingFilename
	}
	return c.JSON(response)
}
