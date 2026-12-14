package api

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/whatsapp"
)

func (s *Server) handleRetryDeviceDeletion(c *fiber.Ctx) error {
	return retryDeviceDeletion(c, s.repos.Device.RequestDeletionRetry)
}

func retryDeviceDeletion(c *fiber.Ctx, enqueue func(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, int) error) error {
	accountID := c.Locals("account_id").(uuid.UUID)
	deviceID, err := uuid.Parse(c.Params("id"))
	var req struct {
		OperationID uuid.UUID `json:"operation_id"`
		Attempts    int32     `json:"attempts"`
	}
	if err != nil || deviceID == uuid.Nil || c.BodyParser(&req) != nil || req.OperationID == uuid.Nil || req.Attempts < 1 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "code": "invalid_device_deletion", "error": "Actualiza los dispositivos antes de reintentar la eliminación."})
	}
	ctx, cancel := context.WithTimeout(c.Context(), 5*time.Second)
	defer cancel()
	err = enqueue(ctx, accountID, deviceID, req.OperationID, int(req.Attempts))
	switch {
	case errors.Is(err, repository.ErrDeviceDeletionChanged):
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"success": false, "code": "device_deletion_changed", "error": "El estado de la eliminación cambió. Comprueba el dispositivo antes de reintentar."})
	case errors.Is(err, repository.ErrDeviceNotFound):
		return deviceActionFailure(c, err)
	case err != nil:
		log.Printf("[DeviceDelete] retry unavailable operation=%s", req.OperationID)
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"success": false, "code": "device_retry_unavailable", "error": "No se pudo confirmar el reintento. Comprueba el estado en unos instantes."})
	}
	return c.Status(fiber.StatusAccepted).JSON(fiber.Map{
		"success": true, "device_id": deviceID, "operation_id": req.OperationID, "deletion_status": "pending",
	})
}

func deviceActionFailure(c *fiber.Ctx, err error) error {
	status, code, message := fiber.StatusInternalServerError, "device_action_failed", "No se pudo completar la acción del dispositivo; recarga su estado antes de reintentar"
	if errors.Is(err, whatsapp.ErrDeviceLifecycleBusy) {
		status, code, message = fiber.StatusServiceUnavailable, "device_lifecycle_busy", "El dispositivo está ocupado. Inténtalo de nuevo en unos segundos."
	} else if errors.Is(err, whatsapp.ErrDeviceConnectionFailed) {
		status, code, message = fiber.StatusServiceUnavailable, "whatsapp_connection_failed", "No se pudo conectar con WhatsApp. Vuelve a intentarlo en unos instantes."
	} else if errors.Is(err, whatsapp.ErrDeviceRelinkRequired) {
		status, code, message = fiber.StatusConflict, "whatsapp_relink_required", "La sesión de WhatsApp ya no está disponible. Usa «Re-vincular» en este dispositivo."
	} else if errors.Is(err, repository.ErrDeviceDeleting) {
		status, code, message = fiber.StatusConflict, "device_deleting", "Hay una eliminación pendiente. Revisa su estado en Dispositivos."
	} else if errors.Is(err, repository.ErrDeviceNotFound) {
		status, code, message = fiber.StatusNotFound, "device_not_found", "Dispositivo no encontrado"
	} else if errors.Is(err, repository.ErrDeviceSessionConflict) {
		status, code, message = fiber.StatusConflict, "device_session_identity_conflict", "La identidad de la sesión cambió; no se completó la acción"
	}
	return c.Status(status).JSON(fiber.Map{"success": false, "code": code, "error": message})
}
