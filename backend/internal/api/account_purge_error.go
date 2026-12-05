package api

import (
	"errors"
	"log"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/naperu/clarin/internal/repository"
)

func writeAdminAccountPurgeError(c *fiber.Ctx, err error) error {
	if errors.Is(err, repository.ErrAccountPurgeConfirmation) {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"success": false, "code": "account_changed",
			"error": "La cuenta cambió mientras se confirmaba la purga; revisa el nombre y vuelve a intentarlo",
		})
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		log.Printf("[AdminAccounts] purge failed: sqlstate=%s", pgErr.Code)
		if pgErr.Code == "40001" || pgErr.Code == "40P01" {
			return c.Status(fiber.StatusConflict).JSON(fiber.Map{
				"success": false, "code": "account_purge_conflict",
				"error": "La purga se interrumpió antes de guardar los cambios. Espera unos segundos y vuelve a intentarlo.",
			})
		}
	} else {
		log.Printf("[AdminAccounts] purge failed: error_type=%T", err)
	}
	return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
		"success": false, "code": "account_purge_failed",
		"error": "No pudimos confirmar la eliminación. Actualiza la lista de cuentas para comprobar su estado.",
	})
}
