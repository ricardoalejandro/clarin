package api

import (
	"context"
	"errors"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
)

// The active account membership is hydrated by the authentication middleware.
// A wildcard permission, an API key or an admin role in another account is not enough.
func unlinkAdmin(c *fiber.Ctx, accountID uuid.UUID) (uuid.UUID, bool) {
	claims, _ := c.Locals("claims").(*service.JWTClaims)
	actor, _ := c.Locals("user_id").(uuid.UUID)
	current, _ := c.Locals("account_id").(uuid.UUID)
	return actor, claims != nil && actor != uuid.Nil && accountID != uuid.Nil && current == accountID && claims.AccountID == accountID && claims.UserID == actor && domain.HasAccountAdminAuthority(claims.Role, false)
}

func applyUnlinkConfirmationPolicy(c *fiber.Ctx, d *domain.Device) {
	if d == nil || d.Deletion == nil {
		return
	}
	_, admin := unlinkAdmin(c, d.AccountID)
	op := d.Deletion
	op.CanConfirmUnlinked = admin && getDeviceProvider(d) == domain.DeviceProviderWhatsAppWeb &&
		d.JID != nil && *d.JID != "" && d.DeletionNextRetryAt == nil && op.OperationID != uuid.Nil &&
		op.State == "paused" && op.Phase == "pending" && op.Attempts >= domain.MaxAutomaticDeletionAttempts &&
		op.ErrorCode != nil && domain.IsConfirmableDeletionError(*op.ErrorCode)
}

func (s *Server) handleConfirmUnlinkedDevice(c *fiber.Ctx) error {
	return confirmUnlinkedDevice(c, s.pool.ConfirmUnlinkedDevice)
}

func confirmUnlinkedDevice(c *fiber.Ctx, confirm func(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, uuid.UUID, int) (*domain.DeviceDeletionResult, error)) error {
	accountID, _ := c.Locals("account_id").(uuid.UUID)
	actorID, admin := unlinkAdmin(c, accountID)
	if !admin {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"success": false, "error": "Solo un administrador de esta cuenta puede confirmar la desvinculación."})
	}
	var req struct {
		OperationID       uuid.UUID `json:"operation_id"`
		Attempts          int32     `json:"attempts"`
		ConfirmedUnlinked bool      `json:"confirmed_unlinked"`
	}
	id, err := uuid.Parse(c.Params("id"))
	if err != nil || id == uuid.Nil || !c.Is("json") || c.BodyParser(&req) != nil || req.OperationID == uuid.Nil || req.Attempts < domain.MaxAutomaticDeletionAttempts || !req.ConfirmedUnlinked {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "error": "Comprueba en WhatsApp que la sesión ya no figura en Dispositivos vinculados y confirma la operación."})
	}
	ctx, cancel := context.WithTimeout(c.Context(), 8*time.Second)
	defer cancel()
	result, err := confirm(ctx, accountID, id, req.OperationID, actorID, int(req.Attempts))
	switch {
	case errors.Is(err, repository.ErrDeviceNotFound):
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"success": false, "error": "No se encontró el dispositivo en esta cuenta."})
	case errors.Is(err, repository.ErrDeviceSessionConflict), errors.Is(err, repository.ErrDeviceDeletionChanged):
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"success": false, "code": "device_deletion_changed", "error": "La sesión o la eliminación cambió. Comprueba el estado del dispositivo."})
	case err != nil || result == nil:
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"success": false, "error": "No se pudo confirmar el retiro. Comprueba el estado antes de volver a intentarlo."})
	}
	return c.JSON(fiber.Map{
		"success": true, "device_id": result.DeviceID, "operation_id": result.OperationID,
		"deletion_status": result.DeletionStatus, "cleanup_scope": result.CleanupScope,
		"devices_total": result.DevicesTotal, "devices_available": result.DevicesAvailable,
		"contacts_detached": result.ContactsDetached, "chats_detached": result.ChatsDetached,
	})
}
