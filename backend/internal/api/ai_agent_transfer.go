package api

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/agentfile"
	"github.com/naperu/clarin/internal/repository"
)

type aiExportInput struct {
	agentfile.ExportOptions
	Revision    int64 `json:"revision"`
	KeyRevision int64 `json:"key_revision"`
}

func (s *Server) aiExport(c *fiber.Ctx) error {
	actor := aiActor(c)
	var body aiExportInput
	id, err := uuid.Parse(c.Params("id"))
	if err != nil || id == uuid.Nil || !aiJSON(c, &body, 2048) {
		return aiBad(c, 400, "Elige el agente guardado y las secciones para compartir.")
	}
	if slices.Contains(body.Sections, agentfile.Images) {
		select {
		case metaUploadSlots <- struct{}{}:
			defer func() { <-metaUploadSlots }()
		default:
			return aiBad(c, 429, "Hay imágenes en proceso. Vuelve a intentarlo en unos segundos.")
		}
	}
	guard := repository.AIDraftImport{Target: repository.AIDraftTarget{BotID: id, Revision: body.Revision, KeyRevision: body.KeyRevision}}
	ctx, cancel := context.WithTimeout(c.Context(), 45*time.Second)
	defer cancel()
	state, err := s.repos.Bot.AIImportTarget(ctx, actor, guard)
	if err != nil {
		return aiFailure(c, err)
	}
	file, warnings, err := agentfile.Export(state.Profile, body.ExportOptions, func(raw string) (string, []byte, error) {
		a, data, err := s.loadAIImage(ctx, actor.Account, raw)
		return a.Ext, data, err
	})
	if err != nil {
		return agentFileError(c, err)
	}
	if err = file.Sign(s.cfg.JWTSecret); err != nil {
		return agentFileError(c, err)
	}
	if _, err = s.repos.Bot.AIImportTarget(ctx, actor, guard); err != nil {
		return aiFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "account_id": actor.Account, "file": file, "warnings": warnings})
}

type aiTransferPlan struct {
	Operation    uuid.UUID                `json:"operation_id"`
	Target       repository.AIDraftTarget `json:"target"`
	Name         string                   `json:"name,omitempty"`
	Selection    agentfile.Selection      `json:"selection"`
	ExternalCopy bool                     `json:"external_copy,omitempty"`
}
type aiTransferInput struct {
	aiTransferPlan
	File             agentfile.File `json:"file"`
	Token            string         `json:"token,omitempty"`
	ReviewedExternal bool           `json:"reviewed_external,omitempty"`
}

func (body aiTransferInput) fingerprint() string {
	if body.ExternalCopy {
		// Foreign signatures cannot stand in for a digest of the contents.
		// Bind even unselected sections and binary data to this review.
		return agentfile.Fingerprint(struct {
			Plan aiTransferPlan
			File agentfile.File
		}{body.aiTransferPlan, body.File})
	}
	return agentfile.Fingerprint(struct {
		Plan      aiTransferPlan
		Signature string
	}{body.aiTransferPlan, body.File.Signature})
}

// Inspect, compare and confirm all take the same typed envelope. Inspection
// (no sections selected) returns verified contents without reserving a draft,
// staging images, sending traffic to a model, or granting catalog access.
func (s *Server) aiTransfer(confirm bool) fiber.Handler {
	return func(c *fiber.Ctx) error {
		actor := aiActor(c)
		scope := agentFileScope(c)
		if scope.Session == "" {
			return aiBad(c, 401, "Actualiza tu sesión antes de importar.")
		}
		if len(c.BodyRaw()) > agentfile.MaxBytes+(64<<10) {
			return aiBad(c, 413, "El archivo supera los 55 MB. Prueba sin imágenes.")
		}
		if len(c.BodyRaw()) > 1<<20 {
			select {
			case metaUploadSlots <- struct{}{}:
				defer func() { <-metaUploadSlots }()
			default:
				return aiBad(c, 429, "Hay imágenes en proceso. Vuelve a intentarlo en unos segundos.")
			}
		}
		var body aiTransferInput
		if !utf8.Valid(c.BodyRaw()) || !aiJSON(c, &body, agentfile.MaxBytes+(64<<10)) || body.Operation == uuid.Nil ||
			(body.Target.BotID != uuid.Nil && body.Name != "") {
			return agentFileError(c, agentfile.Invalid)
		}
		inspect := len(body.Selection.Sections) == 0
		verify := body.File.Verify(s.cfg.JWTSecret)
		if body.ExternalCopy {
			if verify == nil || body.Target.BotID != uuid.Nil || body.Target.Revision != 0 ||
				len(body.Selection.Replace) != 0 || confirm != body.ReviewedExternal || body.File.ValidateExternal() != nil {
				return agentFileError(c, agentfile.Invalid)
			}
		} else if verify != nil {
			// Never downgrade a signed import automatically. Only inspection
			// can offer a separate, untrusted copy. Return no unverified data.
			if inspect && !confirm && body.File.ValidateExternal() == nil {
				return c.Status(422).JSON(fiber.Map{"success": false, "account_id": actor.Account,
					"external_available": true, "error": "No se pudo verificar el origen del archivo. Puede proceder de otra instalación o haber sido modificado."})
			}
			return agentFileError(c, verify)
		}
		ctx, cancel := context.WithTimeout(c.Context(), 60*time.Second)
		defer cancel()
		body.Name = strings.TrimSpace(body.Name)
		digest := body.fingerprint()
		if confirm && (inspect || !scope.Valid(s.cfg.JWTSecret, false, digest, body.Token, time.Now())) {
			return aiBad(c, 409, "Cambió la selección o caducó la comparación. Vuelve a comparar antes de importar.")
		}
		op := repository.AIDraftImport{Target: body.Target, ExternalCopy: body.ExternalCopy,
			ExternalVoice: body.ExternalCopy && body.Selection.Has(agentfile.Voice)}
		if confirm {
			op.Operation = body.Operation
			op.Fingerprint = digest
		}
		state, err := s.repos.Bot.AIImportTarget(ctx, actor, op)
		if err != nil {
			return aiFailure(c, err)
		}
		if state.ReplayID != uuid.Nil {
			return aiDraftSaved(c, state.ReplayID)
		}
		out := fiber.Map{"success": true, "account_id": actor.Account}
		if body.ExternalCopy {
			out["external_copy"] = true
			// A foreign file grants neither the catalog nor authority to
			// promise reservations. These require local, deliberate choices.
			if body.File.Sections.Voice != nil && !state.CatalogEnabled {
				body.File.Sections.Voice = nil
				out["voice_excluded"] = true
				if len(body.File.Available()) == 0 {
					return aiBad(c, 422, "El archivo solo incluye la voz de Nueva Acrópolis. Pide que habiliten su plantilla en esta cuenta.")
				}
			}
			if agenda := body.File.Sections.Agenda; agenda != nil {
				for i := range agenda.Sessions {
					agenda.Sessions[i].AutoReserve = false
					agenda.Sessions[i].ManualReminder = false
				}
			}
		}
		var images []repository.AIImage
		if inspect || body.Selection.Has(agentfile.Images) {
			images, err = inspectTransferImages(actor, body.File.Assets)
			if err != nil {
				return agentFileError(c, err)
			}
		}
		if inspect {
			out["sections"] = body.File.Sections
			out["available"] = body.File.Available()
			out["images"] = images
			return c.JSON(out)
		}
		target := state.Profile
		if body.Target.BotID == uuid.Nil {
			target = agentfile.Blank(body.Name)
			if body.Selection.Has(agentfile.Voice) {
				target.Tone = "inherit"
			}
		}
		result, err := body.File.Merge(target, body.Selection)
		if err != nil {
			return agentFileError(c, err)
		}
		if !confirm {
			if err = s.checkAIImportSpace(ctx, actor, images); err != nil {
				return agentFileError(c, err)
			}
			token := scope.Issue(s.cfg.JWTSecret, false, digest, time.Now())
			if token == "" {
				return aiBad(c, 503, "No se pudo validar la comparación. Vuelve a intentarlo.")
			}
			out["token"] = token
			out["draft"] = result.Draft
			out["same_draft"] = body.Target.BotID != uuid.Nil && target.Equal(result.Draft)
			out["warnings"] = result.Warnings
			return c.JSON(out)
		}
		op.StorageLimit = state.StorageLimit
		id, err := s.importWithImages(ctx, actor, op, result.Draft, body.File.Assets, images)
		if err != nil {
			return agentFileError(c, err)
		}
		return aiDraftSaved(c, id)
	}
}
