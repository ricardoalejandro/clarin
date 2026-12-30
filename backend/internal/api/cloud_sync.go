package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/whatsappcloud"
	"github.com/naperu/clarin/internal/ws"
)

func (s *Server) cloudSync() repository.CloudSync { return repository.CloudSync{DB: s.repos.DB()} }
func (s *Server) cloudRoutes(admin, media fiber.Router) {
	admin.Get("/coexistence", s.cloudSyncStatus)
	admin.Post("/connections/:id/import", s.requestCloudImport)
	admin.Post("/connections/:id/pause", s.pauseCloudConnection)
	admin.Post("/connections/:id/templates/submit", s.submitCloudTemplate)
	media.Get("/cloud/:id/:messageId", s.requirePermission(domain.PermChats), s.requireChatAPIConversation, s.handleCloudMedia)
}

func (s *Server) cloudSyncStatus(c *fiber.Ctx) error {
	list, err := s.cloudSync().Status(c.Context(), messagingAccount(c))
	if err != nil {
		return mcpFail(c, 500, "No se pudo consultar la sincronización.")
	}
	c.Set("Cache-Control", "no-store")
	return c.JSON(fiber.Map{"success": true, "sync": list})
}
func (s *Server) cloudActionTarget(c *fiber.Ctx) (*domain.Device, error) {
	if messagingAccount(c) == uuid.Nil || messagingUser(c) == uuid.Nil {
		return nil, fiber.NewError(403, "Inicia sesión en Clarín.")
	}
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return nil, fiber.NewError(400, "Canal inválido")
	}
	return s.requireCloudDeviceForAccount(c.Context(), messagingAccount(c), id)
}

// Validate the session before the operation ledger can return a cached reply.
func cloudActorScope(c *fiber.Ctx) error {
	if !manualScopeMatches(c, messagingAccount(c), messagingUser(c)) {
		return c.Status(409).JSON(fiber.Map{"success": false, "code": "session_scope_changed", "error": "Cambió la sesión. Revisa la cuenta antes de continuar."})
	}
	return c.Next()
}

func (s *Server) requestCloudImport(c *fiber.Ctx) error {
	var req struct {
		Contacts bool `json:"contacts"`
		History  bool `json:"history"`
		Confirm  bool `json:"confirm"`
	}
	if c.BodyParser(&req) != nil || !req.Confirm || (!req.Contacts && !req.History) {
		return mcpFail(c, 400, "Confirma qué información quieres sincronizar.")
	}
	d, err := s.cloudActionTarget(c)
	if err != nil {
		return cloudDeviceError(c, err)
	}
	if !s.cloudReadiness().Ready {
		return mcpFail(c, 409, "Completa la configuración de Meta antes de importar.")
	}
	n, err := s.cloudSync().Request(c.Context(), d.AccountID, d.ID, req.Contacts, req.History)
	if err != nil {
		return mcpFail(c, 500, "No se pudo preparar la sincronización.")
	}
	if n == 0 {
		return mcpFail(c, 409, "Revisa el canal. Solo puedes solicitar cada sincronización una vez durante las primeras 24 horas.")
	}
	s.signalCloudSync()
	return c.Status(202).JSON(fiber.Map{"success": true, "queued": n})
}
func (s *Server) pauseCloudConnection(c *fiber.Ctx) error {
	var req struct {
		Confirm bool `json:"confirm"`
	}
	if c.BodyParser(&req) != nil || !req.Confirm {
		return mcpFail(c, 400, "Confirma la desconexión local.")
	}
	d, err := s.cloudActionTarget(c)
	if err != nil {
		return cloudDeviceError(c, err)
	}
	if err = s.cloudSync().Pause(c.Context(), d.AccountID, d.ID); err != nil {
		return mcpFail(c, 500, "No se pudo desconectar el canal.")
	}
	s.notifyCloudLine(d.AccountID, d.ID, domain.DeviceStatusDisconnected)
	return c.JSON(fiber.Map{"success": true})
}

func (s *Server) notifyCloudLine(account, device uuid.UUID, status string) {
	s.invalidateChatsCache(account)
	if s.hub != nil {
		s.hub.BroadcastToAccountWithPermission(account, domain.PermChats, ws.EventDeviceStatus, map[string]any{"provider": domain.DeviceProviderWhatsAppCloudAPI, "device_id": device, "status": status})
	}
}

func (s *Server) submitCloudTemplate(c *fiber.Ctx) error {
	var req struct {
		whatsappcloud.TextTemplate
		Confirm bool `json:"confirm"`
	}
	if len(c.Body()) > 16384 || c.BodyParser(&req) != nil || !req.Confirm {
		return mcpFail(c, 400, "Revisa y confirma la solicitud a Meta.")
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Body = strings.TrimSpace(req.Body)
	components, err := req.Components()
	if err != nil {
		return mcpFail(c, 400, err.Error())
	}
	d, err := s.cloudActionTarget(c)
	if err != nil {
		return cloudDeviceError(c, err)
	}
	client, err := s.cloudClient()
	if err != nil || !validMetaObjectID(stringValueOrEmpty(d.WABAID)) || !d.APISendingEnabled {
		return mcpFail(c, 409, "Verifica la conexión del número con Meta.")
	}
	token, err := s.loadCloudAccessToken(c.Context(), d.AccountID, d.ID)
	if err != nil {
		return mcpFail(c, 409, "Vuelve a autorizar este canal.")
	}
	template := &domain.WhatsAppMessageTemplate{AccountID: d.AccountID, DeviceID: &d.ID, Name: req.Name, Language: req.Language, Category: req.Category, Status: "submitting", Components: components}
	// Reserve the unique template before the external call. Do not reissue a
	// POST when the provider may already have processed it.
	if err = s.repos.WhatsAppAPI.ReserveCloudTemplate(c.Context(), template); err != nil {
		var pg *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pg) && pg.Code == "23505") {
			return mcpFail(c, 409, "Ya existe ese nombre e idioma. Sincroniza las plantillas antes de crear otra.")
		}
		return mcpFail(c, 500, "No se pudo guardar la solicitud.")
	}
	result, err := client.SubmitTemplate(c.Context(), token, *d.WABAID, req.TextTemplate)
	if err != nil {
		state := "unknown"
		feedback := "No se pudo confirmar la entrega. Sincroniza con Meta antes de continuar."
		var graph *whatsappcloud.GraphError
		if whatsappcloud.IsDefinitiveRejection(err) && errors.As(err, &graph) {
			state = "failed"
			feedback = fmt.Sprintf("Meta rechazó la solicitud (código %d). Revisa los datos y permisos antes de volver a crearla.", graph.Code)
		}
		_ = s.cloudSync().TemplateFailure(c.Context(), d.AccountID, template.ID, state)
		return mcpFail(c, 502, feedback)
	}
	template.MetaTemplateID = &result.ID
	template.Status = defaultString(strings.ToLower(result.Status), "pending")
	if err = s.repos.WhatsAppAPI.UpsertSyncedTemplate(c.Context(), template); err != nil {
		return mcpFail(c, 502, "Meta recibió la solicitud. Sincroniza las plantillas para actualizar su estado.")
	}
	return c.Status(201).JSON(fiber.Map{"success": true, "template": template})
}

func (s *Server) handleCloudMedia(c *fiber.Ctx) error {
	d, ok := c.Locals("chat_api_device").(*domain.Device)
	chat, err := uuid.Parse(c.Params("id"))
	id, idErr := uuid.Parse(c.Params("messageId"))
	if !ok || err != nil || idErr != nil || d.AccountID != messagingAccount(c) {
		return c.SendStatus(404)
	}
	media, err := s.cloudSync().Media(c.Context(), d.AccountID, d.ID, chat, id)
	if err != nil || media == "" {
		return c.SendStatus(404)
	}
	client, err := s.cloudClient()
	if err != nil {
		return c.SendStatus(503)
	}
	token, err := s.loadCloudAccessToken(c.Context(), d.AccountID, d.ID)
	if err != nil {
		return c.SendStatus(409)
	}
	select {
	case s.cloudMediaSlots <- struct{}{}:
		defer func() { <-s.cloudMediaSlots }()
	default:
		return c.SendStatus(429)
	}
	data, mime, err := client.Media(c.Context(), token, stringValueOrEmpty(d.PhoneNumberID), media)
	if errors.Is(err, whatsappcloud.ErrMediaTooLarge) {
		return c.SendStatus(413)
	}
	if err != nil {
		return c.SendStatus(410)
	}
	if current, e := s.cloudSync().Media(c.Context(), d.AccountID, d.ID, chat, id); e != nil || current != media {
		return c.SendStatus(410)
	}
	c.Set("Content-Type", mime)
	c.Set("Cache-Control", "private, no-store")
	c.Set("X-Content-Type-Options", "nosniff")
	c.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	if mime == "application/octet-stream" {
		c.Set("Content-Disposition", "attachment")
	}
	return c.Send(data)
}

func (s *Server) startCloudSync() {
	s.cloudMediaSlots = make(chan struct{}, 6)
	if s.repos == nil || s.repos.DB() == nil || s.cfg == nil || strings.TrimSpace(s.cfg.WhatsAppCloudAppSecret) == "" {
		return
	}
	s.cloudSyncWake = make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	s.app.Hooks().OnShutdown(func() error { cancel(); return nil })
	go func() {
		tick := time.NewTicker(12 * time.Second)
		defer tick.Stop()
		expiry := time.NewTicker(time.Hour)
		defer expiry.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-expiry.C:
				_ = s.cloudSync().Expire(ctx)
			case <-tick.C:
			case <-s.cloudSyncWake:
			}
			for ctx.Err() == nil {
				more, err := s.runCloudSync(ctx)
				if err != nil {
					log.Print("[Cloud] No se pudo reconciliar la cola de sincronización.")
					break
				}
				if !more {
					break
				}
			}
		}
	}()
	s.signalCloudSync()
}
func (s *Server) signalCloudSync() {
	select {
	case s.cloudSyncWake <- struct{}{}:
	default:
	}
}
func (s *Server) runCloudSync(ctx context.Context) (bool, error) {
	repo := s.cloudSync()
	j, err := repo.NextRequest(ctx)
	if err == nil {
		state, rid := s.requestSyncFromMeta(ctx, j)
		return true, repo.FinishRequest(ctx, j, state, rid)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	j, err = repo.NextBatch(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	bounded, cancel := context.WithTimeout(ctx, 100*time.Second)
	defer cancel()
	stats, err := s.importCloudBatch(bounded, j)
	if err == nil && s.hub != nil {
		s.invalidateChatsCache(j.Account)
		s.hub.BroadcastToAccountWithPermission(j.Account, domain.PermChats, ws.EventChatUpdate, map[string]any{"provider": domain.DeviceProviderWhatsAppCloudAPI, "device_id": j.Device, "cloud_sync": true})
	}
	return true, repo.FinishBatch(ctx, j, stats, err != nil)
}
func (s *Server) requestSyncFromMeta(ctx context.Context, j repository.CloudSyncJob) (string, string) {
	d, err := s.requireCloudDeviceForAccount(ctx, j.Account, j.Device)
	if err != nil || !d.ReceiveMessages || !d.APISendingEnabled {
		return "failed", ""
	}
	client, err := s.cloudClient()
	if err != nil {
		return "failed", ""
	}
	token, err := s.loadCloudAccessToken(ctx, j.Account, j.Device)
	if err != nil {
		return "failed", ""
	}
	current, err := s.cloudSync().RequestCurrent(ctx, j)
	if err != nil || !current {
		return "failed", ""
	}
	id, err := client.RequestSync(ctx, token, stringValueOrEmpty(d.PhoneNumberID), j.Kind)
	if err == nil {
		return "accepted", id
	}
	if whatsappcloud.IsDefinitiveRejection(err) {
		return "failed", ""
	}
	return "unknown", ""
}
func cloudBatchAAD(account, device uuid.UUID, fingerprint string) []byte {
	return []byte("coexistence:v1:" + account.String() + ":" + device.String() + ":" + fingerprint)
}
func (s *Server) enqueueCloudBatch(ctx context.Context, d *domain.Device, kind string, input cloudBatch) error {
	payload, err := json.Marshal(input)
	if err != nil {
		return err
	}
	cipher, err := s.cloudTokenCipher()
	if err != nil {
		return err
	}
	fingerprint := cloudFallbackEventID(kind, string(payload))
	encrypted, err := cipher.Seal(string(payload), cloudBatchAAD(d.AccountID, d.ID, fingerprint))
	if err != nil {
		return err
	}
	if err = s.cloudSync().QueueBatch(ctx, d.AccountID, d.ID, kind, fingerprint, encrypted); err != nil {
		return err
	}
	s.signalCloudSync()
	return nil
}
