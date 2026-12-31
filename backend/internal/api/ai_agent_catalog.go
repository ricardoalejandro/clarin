package api

import (
	"errors"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/agentfile"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
)

func (s *Server) registerAIDraftRoutes(bots fiber.Router) {
	bots.Get("/templates", s.aiCatalog)
	bots.Post("/templates/:key/draft", s.aiFromCatalog)
	bots.Post("/:id/transfer/export", s.aiExport)
	bots.Post("/transfer/preview", s.aiTransfer(false))
	bots.Post("/transfer/confirm", s.aiTransfer(true))
}

func agentFileScope(c *fiber.Ctx) agentfile.Scope {
	actor := aiActor(c)
	claims, _ := c.Locals("claims").(*service.JWTClaims)
	if claims == nil || claims.AccountID != actor.Account || claims.UserID != actor.User {
		return agentfile.Scope{}
	}
	return agentfile.Scope{Account: actor.Account, User: actor.User, Session: claims.SessionID}
}

func agentFileError(c *fiber.Ctx, err error) error {
	var problem agentfile.Problem
	if errors.As(err, &problem) {
		return aiBad(c, 422, problem.Error())
	}
	if errors.Is(err, errAIImportQuota) {
		return aiBad(c, 507, err.Error())
	}
	return aiFailure(c, err)
}

func catalogPlan(t agentfile.Template, keyRevision int64) string {
	return agentfile.Fingerprint(struct {
		Template    agentfile.Template
		KeyRevision int64
	}{t, keyRevision})
}

func (s *Server) aiCatalog(c *fiber.Ctx) error {
	actor := aiActor(c)
	enabled, keyRevision, err := s.repos.Bot.AICatalog(c.Context(), actor)
	if err != nil {
		return aiFailure(c, err)
	}
	items := []agentfile.Template{}
	token := ""
	if enabled {
		t := agentfile.Catalog()
		if raw := c.Query("bot_id"); raw != "" {
			bot, parse := uuid.Parse(raw)
			revision, num := strconv.ParseInt(c.Query("revision"), 10, 64)
			if parse != nil || num != nil || bot == uuid.Nil || revision <= 0 {
				return aiBad(c, 400, "Elige el borrador guardado que quieres comparar.")
			}
			rows, err := s.repos.Bot.AICatalogRows(c.Context(), actor, bot, revision)
			if err != nil {
				return aiFailure(c, err)
			}
			return c.JSON(fiber.Map{"success": true, "account_id": actor.Account, "templates": []agentfile.Template{t}, "source_rows": rows})
		}
		token = agentFileScope(c).Issue(s.cfg.JWTSecret, true, catalogPlan(t, keyRevision), time.Now())
		if token == "" {
			return aiBad(c, 503, "No se pudo verificar el acceso a la plantilla. Actualiza la sesión.")
		}
		items = append(items, t)
	}
	return c.JSON(fiber.Map{"success": true, "account_id": actor.Account, "templates": items, "token": token, "key_revision": keyRevision})
}

type aiCatalogInput struct {
	Name        string    `json:"name"`
	Operation   uuid.UUID `json:"operation_id"`
	KeyRevision int64     `json:"key_revision"`
	Version     string    `json:"version"`
	Token       string    `json:"token"`
}

func (s *Server) aiFromCatalog(c *fiber.Ctx) error {
	var body aiCatalogInput
	if !aiJSON(c, &body, 2048) || body.Operation == uuid.Nil {
		return aiBad(c, 400, "Revisa el nombre y la plantilla.")
	}
	actor := aiActor(c)
	enabled, keyRevision, err := s.repos.Bot.AICatalog(c.Context(), actor)
	if err != nil {
		return aiFailure(c, err)
	}
	if !enabled {
		return aiFailure(c, repository.ErrAICatalogUnavailable)
	}
	t := agentfile.Catalog()
	if t.Key != c.Params("key") || t.Version != body.Version || body.KeyRevision != keyRevision ||
		!agentFileScope(c).Valid(s.cfg.JWTSecret, true, catalogPlan(t, keyRevision), body.Token, time.Now()) {
		return aiBad(c, 409, "La vista previa de la plantilla ya no es válida. Vuelve a abrirla.")
	}
	p, rows := agentfile.CatalogDraft(body.Name)
	if err := p.Validate(false); err != nil {
		return aiBad(c, 400, err.Error())
	}
	body.Token = ""
	id, err := s.repos.Bot.ImportAIDraft(c.Context(), actor, repository.AIDraftImport{
		Target: repository.AIDraftTarget{KeyRevision: keyRevision}, Template: domain.AcroVoiceID,
		Operation: body.Operation, Fingerprint: agentfile.Fingerprint(body), SourceRows: rows,
	}, p)
	if err != nil {
		return aiFailure(c, err)
	}
	return aiDraftSaved(c, id)
}

func aiDraftSaved(c *fiber.Ctx, id uuid.UUID) error {
	return c.JSON(fiber.Map{"success": true, "account_id": aiActor(c).Account, "bot_id": id})
}
