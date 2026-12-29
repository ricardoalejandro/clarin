package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/url"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/whatsappcloud"
	"github.com/naperu/clarin/internal/ws"
)

type whatsAppCloudReadiness struct {
	Ready                      bool     `json:"ready"`
	EmbeddedSignupReady        bool     `json:"embedded_signup_ready"`
	AppID                      string   `json:"app_id,omitempty"`
	ConfigurationID            string   `json:"configuration_id,omitempty"`
	GraphVersion               string   `json:"graph_version"`
	WebhookURL                 string   `json:"webhook_url,omitempty"`
	WebhookVerifyConfigured    bool     `json:"webhook_verify_configured"`
	WebhookSignatureConfigured bool     `json:"webhook_signature_configured"`
	TokenEncryptionConfigured  bool     `json:"token_encryption_configured"`
	Missing                    []string `json:"missing"`
}

func (s *Server) cloudReadiness() whatsAppCloudReadiness {
	readiness := whatsAppCloudReadiness{Missing: []string{}}
	if s.cfg == nil {
		readiness.Missing = append(readiness.Missing, "server_config")
		return readiness
	}
	readiness.AppID = strings.TrimSpace(s.cfg.WhatsAppCloudAppID)
	readiness.ConfigurationID = strings.TrimSpace(s.cfg.WhatsAppCloudConfigID)
	readiness.GraphVersion = strings.TrimSpace(s.cfg.WhatsAppCloudGraphVersion)
	readiness.WebhookVerifyConfigured = strings.TrimSpace(s.cfg.WhatsAppCloudVerifyToken) != ""
	readiness.WebhookSignatureConfigured = strings.TrimSpace(s.cfg.WhatsAppCloudAppSecret) != ""
	_, tokenCipherErr := whatsappcloud.NewTokenCipher(s.cfg.WhatsAppCloudTokenEncryptionKey)
	readiness.TokenEncryptionConfigured = tokenCipherErr == nil
	publicURLValid := validWhatsAppCloudPublicURL(s.cfg.PublicURL)
	if base := strings.TrimRight(strings.TrimSpace(s.cfg.PublicURL), "/"); base != "" && publicURLValid {
		readiness.WebhookURL = base + "/api/whatsapp/cloud/webhook"
	}
	checks := []struct {
		name  string
		value string
	}{
		{"WHATSAPP_CLOUD_APP_ID", s.cfg.WhatsAppCloudAppID},
		{"WHATSAPP_CLOUD_APP_SECRET", s.cfg.WhatsAppCloudAppSecret},
		{"WHATSAPP_CLOUD_CONFIG_ID", s.cfg.WhatsAppCloudConfigID},
		{"WHATSAPP_CLOUD_GRAPH_VERSION", s.cfg.WhatsAppCloudGraphVersion},
		{"WHATSAPP_CLOUD_VERIFY_TOKEN", s.cfg.WhatsAppCloudVerifyToken},
		{"WHATSAPP_CLOUD_TOKEN_ENCRYPTION_KEY", s.cfg.WhatsAppCloudTokenEncryptionKey},
		{"PUBLIC_URL", s.cfg.PublicURL},
	}
	for _, check := range checks {
		if strings.TrimSpace(check.value) == "" {
			readiness.Missing = append(readiness.Missing, check.name)
		}
	}
	if strings.TrimSpace(s.cfg.WhatsAppCloudTokenEncryptionKey) != "" && tokenCipherErr != nil {
		readiness.Missing = append(readiness.Missing, "WHATSAPP_CLOUD_TOKEN_ENCRYPTION_KEY (invalid)")
	}
	metaIdentifiersValid := validMetaObjectID(readiness.AppID) && validMetaObjectID(readiness.ConfigurationID)
	if readiness.AppID != "" && !validMetaObjectID(readiness.AppID) {
		readiness.Missing = append(readiness.Missing, "WHATSAPP_CLOUD_APP_ID (invalid)")
	}
	if readiness.ConfigurationID != "" && !validMetaObjectID(readiness.ConfigurationID) {
		readiness.Missing = append(readiness.Missing, "WHATSAPP_CLOUD_CONFIG_ID (invalid)")
	}
	if token := strings.TrimSpace(s.cfg.WhatsAppCloudVerifyToken); token != "" && len(token) < 32 {
		readiness.WebhookVerifyConfigured = false
		readiness.Missing = append(readiness.Missing, "WHATSAPP_CLOUD_VERIFY_TOKEN (must be at least 32 characters)")
	}
	if strings.TrimSpace(s.cfg.PublicURL) != "" && !publicURLValid {
		readiness.Missing = append(readiness.Missing, "PUBLIC_URL (must be a public HTTPS URL)")
	}
	if !validWhatsAppCloudGraphVersion(s.cfg.WhatsAppCloudGraphVersion) {
		readiness.Missing = append(readiness.Missing, "WHATSAPP_CLOUD_GRAPH_VERSION (invalid)")
	}
	if !officialMetaGraphBaseURL(s.cfg.WhatsAppCloudGraphBaseURL) {
		readiness.Missing = append(readiness.Missing, "WHATSAPP_CLOUD_GRAPH_BASE_URL (must be Meta)")
	}
	readiness.EmbeddedSignupReady = metaIdentifiersValid &&
		strings.TrimSpace(s.cfg.WhatsAppCloudAppSecret) != "" && readiness.TokenEncryptionConfigured &&
		validWhatsAppCloudGraphVersion(s.cfg.WhatsAppCloudGraphVersion) && officialMetaGraphBaseURL(s.cfg.WhatsAppCloudGraphBaseURL)
	readiness.Ready = readiness.EmbeddedSignupReady && readiness.WebhookVerifyConfigured && readiness.WebhookURL != ""
	return readiness
}

func validWhatsAppCloudPublicURL(value string) bool {
	parsed, err := url.Parse(strings.TrimSpace(value))
	return err == nil && parsed.Scheme == "https" && parsed.Hostname() != "" &&
		parsed.User == nil && parsed.RawQuery == "" && parsed.Fragment == ""
}

func officialMetaGraphBaseURL(value string) bool {
	parsed, err := url.Parse(strings.TrimRight(strings.TrimSpace(value), "/"))
	return err == nil && parsed.Scheme == "https" && parsed.Hostname() == "graph.facebook.com" &&
		parsed.Port() == "" && (parsed.Path == "" || parsed.Path == "/") &&
		parsed.User == nil && parsed.RawQuery == "" && parsed.Fragment == ""
}

func validWhatsAppCloudGraphVersion(value string) bool {
	value = strings.TrimSpace(value)
	if len(value) < 4 || value[0] != 'v' {
		return false
	}
	parts := strings.Split(value[1:], ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return false
	}
	for _, part := range parts {
		for _, character := range part {
			if character < '0' || character > '9' {
				return false
			}
		}
	}
	return true
}

func (s *Server) handleWhatsAppCloudConfiguration(c *fiber.Ctx) error {
	return c.JSON(fiber.Map{"success": true, "configuration": s.cloudReadiness()})
}

func (s *Server) cloudClient() (*whatsappcloud.Client, error) {
	if s.cfg == nil {
		return nil, errors.New("WhatsApp Cloud configuration is unavailable")
	}
	if strings.TrimSpace(s.cfg.WhatsAppCloudAppID) == "" || strings.TrimSpace(s.cfg.WhatsAppCloudAppSecret) == "" {
		return nil, errors.New("Meta App ID/App Secret are not configured")
	}
	if !officialMetaGraphBaseURL(s.cfg.WhatsAppCloudGraphBaseURL) {
		return nil, errors.New("Meta Graph endpoint is not the official direct endpoint")
	}
	if !validWhatsAppCloudGraphVersion(s.cfg.WhatsAppCloudGraphVersion) {
		return nil, errors.New("Meta Graph version is invalid")
	}
	return whatsappcloud.NewClient(
		s.cfg.WhatsAppCloudGraphBaseURL,
		s.cfg.WhatsAppCloudGraphVersion,
		s.cfg.WhatsAppCloudAppID,
		s.cfg.WhatsAppCloudAppSecret,
		s.cloudHTTP,
	), nil
}

func (s *Server) cloudTokenCipher() (*whatsappcloud.TokenCipher, error) {
	if s.cfg == nil {
		return nil, errors.New("WhatsApp Cloud configuration is unavailable")
	}
	return whatsappcloud.NewTokenCipher(s.cfg.WhatsAppCloudTokenEncryptionKey)
}

func cloudCredentialAAD(accountID, deviceID uuid.UUID) []byte {
	return []byte("clarin:whatsapp-cloud:" + accountID.String() + ":" + deviceID.String())
}

func validMetaObjectID(value string) bool {
	value = strings.TrimSpace(value)
	if len(value) < 5 || len(value) > 100 {
		return false
	}
	for _, character := range value {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

func (s *Server) handleCompleteWhatsAppEmbeddedSignup(c *fiber.Ctx) error {
	accountID := c.Locals("account_id").(uuid.UUID)
	var request struct {
		Code          string `json:"code"`
		WABAID        string `json:"waba_id"`
		PhoneNumberID string `json:"phone_number_id"`
		BusinessID    string `json:"business_id,omitempty"`
		Coexistence   bool   `json:"coexistence"`
		SyncContacts  bool   `json:"sync_contacts"`
		SyncHistory   bool   `json:"sync_history"`
		AccountID     string `json:"account_id,omitempty"`
	}
	if err := c.BodyParser(&request); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "error": "Solicitud inválida"})
	}
	if request.AccountID != "" && request.AccountID != accountID.String() {
		return mcpFail(c, 409, "Cambiaste de cuenta. Vuelve a iniciar la conexión.")
	}
	request.Code = strings.TrimSpace(request.Code)
	request.WABAID = strings.TrimSpace(request.WABAID)
	request.PhoneNumberID = strings.TrimSpace(request.PhoneNumberID)
	if request.Code == "" || !validMetaObjectID(request.WABAID) ||
		(request.PhoneNumberID != "" && !validMetaObjectID(request.PhoneNumberID)) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"error":   "Meta no devolvió un código, WABA o número válidos",
			"code":    "invalid_embedded_signup_result",
		})
	}
	if !request.Coexistence {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"error":   "Este flujo inicial solo admite Coexistence con WhatsApp Business App",
			"code":    "coexistence_required",
		})
	}
	readiness := s.cloudReadiness()
	if !readiness.Ready {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
			"success": false,
			"error":   "La conexión directa con Meta todavía no está configurada en el servidor",
			"code":    "cloud_configuration_incomplete",
			"missing": readiness.Missing,
		})
	}
	client, err := s.cloudClient()
	if err != nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"success": false, "error": "La conexión de WhatsApp no está disponible."})
	}
	token, err := client.ExchangeCode(c.Context(), request.Code)
	if err != nil {
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"success": false, "error": "No se pudo verificar la autorización con Meta. Inicia la conexión de nuevo.", "code": "meta_code_exchange_failed"})
	}
	phone, err := client.FindCoexistencePhone(c.Context(), token.AccessToken, request.WABAID, request.PhoneNumberID)
	if err != nil {
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"success": false, "error": "Meta no confirmó un número disponible para coexistencia en esta cuenta.", "code": "meta_coexistence_phone_not_found"})
	}
	request.PhoneNumberID = strings.TrimSpace(phone.ID)
	if !validMetaObjectID(request.PhoneNumberID) {
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"success": false, "error": "Meta no devolvió un phone_number_id válido", "code": "meta_coexistence_phone_not_found"})
	}
	existing, err := s.repos.WhatsAppAPI.GetCloudDeviceByPhoneNumberID(c.Context(), request.PhoneNumberID)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"success": false, "error": "No se pudo verificar el canal"})
	}
	if existing != nil && existing.AccountID != accountID {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"success": false, "error": "Este número oficial ya pertenece a otra cuenta de Clarin", "code": "cloud_channel_conflict"})
	}
	if existing == nil {
		if err := s.enforcePlanLimit(c.Context(), accountID, "max_devices", 1); err != nil {
			return c.Status(fiber.StatusPaymentRequired).JSON(fiber.Map{"success": false, "error": "Revisa el límite de dispositivos de tu plan antes de añadir otro número.", "code": "plan_limit_reached", "limit": "max_devices"})
		}
	}
	displayPhone := strings.TrimSpace(phone.DisplayPhoneNumber)
	phoneDigits := normalizeWhatsAppPhone(displayPhone)
	deviceName := strings.TrimSpace(phone.VerifiedName)
	if deviceName == "" {
		deviceName = "WhatsApp API " + displayPhone
	}
	provider := domain.DeviceProviderWhatsAppCloudAPI
	device := &domain.Device{
		AccountID:       accountID,
		Name:            &deviceName,
		Phone:           strPtr(displayPhone),
		Provider:        &provider,
		WABAID:          strPtr(request.WABAID),
		PhoneNumberID:   strPtr(request.PhoneNumberID),
		APIDisplayPhone: strPtr(displayPhone),
	}
	if phoneDigits != "" {
		device.JID = strPtr(phoneDigits + "@s.whatsapp.net")
	}
	if existing != nil {
		device.ID = existing.ID
	}
	device, err = s.repos.WhatsAppAPI.UpsertCloudDevice(c.Context(), device)
	if err != nil {
		if errors.Is(err, repository.ErrCloudChannelOwnedByAnotherAccount) {
			return c.Status(fiber.StatusConflict).JSON(fiber.Map{"success": false, "error": "Este número oficial ya pertenece a otra cuenta de Clarin", "code": "cloud_channel_conflict"})
		}
		return c.Status(500).JSON(fiber.Map{"success": false, "error": "No se pudo guardar el canal oficial"})
	}
	cipher, err := s.cloudTokenCipher()
	if err != nil {
		_ = s.repos.WhatsAppAPI.MarkCloudDeviceError(c.Context(), accountID, device.ID, "token_encryption_error")
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"success": false, "error": "La conexión de WhatsApp no está disponible."})
	}
	encryptedToken, err := cipher.Seal(token.AccessToken, cloudCredentialAAD(accountID, device.ID))
	if err != nil {
		_ = s.repos.WhatsAppAPI.MarkCloudDeviceError(c.Context(), accountID, device.ID, "token_encryption_error")
		return c.Status(500).JSON(fiber.Map{"success": false, "error": "No se pudo proteger el token de Meta"})
	}
	var expiresAt *time.Time
	if token.ExpiresIn > 0 {
		value := time.Now().Add(time.Duration(token.ExpiresIn) * time.Second)
		expiresAt = &value
	}
	if err := s.repos.WhatsAppAPI.UpsertCloudCredential(c.Context(), &repository.WhatsAppCloudCredential{
		DeviceID:             device.ID,
		AccountID:            accountID,
		AccessTokenEncrypted: encryptedToken,
		TokenExpiresAt:       expiresAt,
		GrantedScopes:        []string{},
	}); err != nil {
		_ = s.repos.WhatsAppAPI.MarkCloudDeviceError(c.Context(), accountID, device.ID, "credential_storage_error")
		return c.Status(500).JSON(fiber.Map{"success": false, "error": "No se pudo guardar la credencial cifrada"})
	}
	if err = s.cloudSync().Enrol(c.Context(), accountID, device.ID); err != nil {
		_ = s.repos.WhatsAppAPI.MarkCloudDeviceError(c.Context(), accountID, device.ID, "enrolment_error")
		return mcpFail(c, 500, "Vuelve a conectar el canal para completar el alta.")
	}
	if err := client.SubscribeApp(c.Context(), token.AccessToken, request.WABAID); err != nil {
		_ = s.repos.WhatsAppAPI.MarkCloudDeviceError(c.Context(), accountID, device.ID, "subscription_error")
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{
			"success": false, "error": "Meta no confirmó la suscripción del número. Reintenta la conexión.", "code": "meta_webhook_subscription_failed",
			"device": device, "retry_available": true,
		})
	}
	templateCount, templateErr := s.syncCloudTemplates(c.Context(), device, token.AccessToken, false)
	templatesEnabled := templateErr == nil
	if err := s.repos.WhatsAppAPI.ActivateCloudDevice(c.Context(), accountID, device.ID, "subscribed", templatesEnabled); err != nil {
		return c.Status(500).JSON(fiber.Map{"success": false, "error": "Meta quedó conectado, pero Clarin no pudo activar el canal"})
	}
	s.notifyCloudLine(accountID, device.ID, domain.DeviceStatusConnected)
	var queued int64
	var syncErr error
	if request.SyncContacts || request.SyncHistory {
		queued, syncErr = s.cloudSync().Request(c.Context(), accountID, device.ID, request.SyncContacts, request.SyncHistory)
		if queued > 0 {
			s.signalCloudSync()
		}
	}
	device, _ = s.services.Device.GetByID(c.Context(), device.ID)
	response := fiber.Map{
		"success": true, "device": device, "templates_synced": templateCount,
		"coexistence": true, "billing": "customer_managed", "queued": queued,
	}
	if templateErr != nil {
		response["warning"] = "El canal quedó conectado, pero las plantillas todavía no pudieron sincronizarse."
	}
	if syncErr != nil || ((request.SyncContacts || request.SyncHistory) && queued == 0) {
		response["sync_warning"] = "El canal está conectado. Revisa las solicitudes de sincronización y el plazo de 24 horas."
	}
	return c.Status(fiber.StatusCreated).JSON(response)
}

func (s *Server) loadCloudAccessToken(ctx context.Context, accountID, deviceID uuid.UUID) (string, error) {
	credential, err := s.repos.WhatsAppAPI.GetCloudCredential(ctx, accountID, deviceID)
	if err != nil {
		return "", err
	}
	if credential == nil {
		return "", errors.New("el canal no tiene una credencial de Meta")
	}
	if credential.TokenExpiresAt != nil && !credential.TokenExpiresAt.After(time.Now().Add(time.Minute)) {
		return "", errors.New("la credencial de Meta expiró; vuelve a conectar el número")
	}
	cipher, err := s.cloudTokenCipher()
	if err != nil {
		return "", err
	}
	return cipher.Open(credential.AccessTokenEncrypted, cloudCredentialAAD(accountID, deviceID))
}

func (s *Server) syncCloudTemplates(ctx context.Context, device *domain.Device, accessToken string, refresh bool) (int, error) {
	if device == nil || device.WABAID == nil || strings.TrimSpace(*device.WABAID) == "" {
		return 0, errors.New("el canal no tiene WABA")
	}
	client, err := s.cloudClient()
	if err != nil {
		return 0, err
	}
	templates, err := client.ListTemplates(ctx, accessToken, *device.WABAID)
	if err != nil {
		return 0, err
	}
	catalog := make([]*domain.WhatsAppMessageTemplate, 0, len(templates))
	for _, source := range templates {
		var rejectionReason *string
		if strings.TrimSpace(source.RejectedReason) != "" {
			value := strings.TrimSpace(source.RejectedReason)
			rejectionReason = &value
		}
		metaTemplateID := strings.TrimSpace(source.ID)
		if metaTemplateID == "" {
			return 0, errors.New("Meta returned a template without an ID")
		}
		template := &domain.WhatsAppMessageTemplate{
			AccountID:       device.AccountID,
			DeviceID:        &device.ID,
			Name:            strings.TrimSpace(source.Name),
			Language:        strings.TrimSpace(source.Language),
			Category:        strings.ToUpper(strings.TrimSpace(source.Category)),
			Status:          strings.ToLower(strings.TrimSpace(source.Status)),
			Components:      source.Components,
			MetaTemplateID:  &metaTemplateID,
			RejectionReason: rejectionReason,
		}
		catalog = append(catalog, template)
	}
	if err := s.cloudSync().StoreCloudCatalog(ctx, device, catalog, refresh); err != nil {
		return 0, err
	}
	return len(templates), nil
}

func (s *Server) handleSyncWhatsAppCloudTemplates(c *fiber.Ctx) error {
	accountID := c.Locals("account_id").(uuid.UUID)
	deviceID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Canal inválido"})
	}
	device, err := s.requireCloudDeviceForAccount(c.Context(), accountID, deviceID)
	if err != nil {
		return cloudDeviceError(c, err)
	}
	if !cloudLineReady(device) {
		return cloudChannelNotReady(c)
	}
	token, err := s.loadCloudAccessToken(c.Context(), accountID, deviceID)
	if err != nil {
		return cloudCredentialUnavailable(c)
	}
	count, err := s.syncCloudTemplates(c.Context(), device, token, true)
	if errors.Is(err, pgx.ErrNoRows) {
		return cloudChannelNotReady(c)
	}
	if err != nil {
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"success": false, "error": "No se pudo actualizar el catálogo de Meta. Se conservan las plantillas anteriores.", "code": "template_sync_failed"})
	}
	return c.JSON(fiber.Map{"success": true, "templates_synced": count})
}

func (s *Server) handleRefreshWhatsAppCloudConnection(c *fiber.Ctx) error {
	accountID := c.Locals("account_id").(uuid.UUID)
	deviceID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Canal inválido"})
	}
	device, err := s.requireCloudDeviceForAccount(c.Context(), accountID, deviceID)
	if err != nil {
		return cloudDeviceError(c, err)
	}
	token, err := s.loadCloudAccessToken(c.Context(), accountID, deviceID)
	if err != nil {
		return cloudCredentialUnavailable(c)
	}
	client, err := s.cloudClient()
	if err != nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"success": false, "error": "La conexión de WhatsApp no está disponible."})
	}
	if device.WABAID == nil || device.PhoneNumberID == nil {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"success": false, "error": "El canal no tiene WABA o phone_number_id"})
	}
	if _, err := client.FindCoexistencePhone(c.Context(), token, *device.WABAID, *device.PhoneNumberID); err != nil {
		_ = s.repos.WhatsAppAPI.MarkCloudDeviceError(c.Context(), accountID, deviceID, "phone_validation_error")
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"success": false, "error": "Meta no confirmó la conexión del número."})
	}
	if err := client.SubscribeApp(c.Context(), token, *device.WABAID); err != nil {
		_ = s.repos.WhatsAppAPI.MarkCloudDeviceError(c.Context(), accountID, deviceID, "subscription_error")
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"success": false, "error": "Meta no confirmó la conexión del número."})
	}
	count, templateErr := s.syncCloudTemplates(c.Context(), device, token, false)
	if err := s.repos.WhatsAppAPI.ActivateCloudDevice(c.Context(), accountID, deviceID, "subscribed", templateErr == nil); err != nil {
		return c.Status(500).JSON(fiber.Map{"success": false, "error": "No se pudo activar el canal"})
	}
	device, _ = s.services.Device.GetByID(c.Context(), deviceID)
	response := fiber.Map{"success": true, "device": device, "templates_synced": count}
	if templateErr != nil {
		response["warning"] = "El canal quedó conectado, pero las plantillas todavía no pudieron sincronizarse."
	}
	return c.JSON(response)
}

func (s *Server) requireCloudDeviceForAccount(ctx context.Context, accountID, deviceID uuid.UUID) (*domain.Device, error) {
	device, err := s.services.Device.GetByID(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	if device == nil || device.AccountID != accountID || getDeviceProvider(device) != domain.DeviceProviderWhatsAppCloudAPI {
		return nil, fiber.NewError(fiber.StatusNotFound, "Canal de WhatsApp API no encontrado")
	}
	return device, nil
}

func cloudDeviceError(c *fiber.Ctx, err error) error {
	if fiberError, ok := err.(*fiber.Error); ok {
		return c.Status(fiberError.Code).JSON(fiber.Map{"success": false, "error": fiberError.Message})
	}
	return c.Status(500).JSON(fiber.Map{"success": false, "error": "No se pudo consultar el canal oficial"})
}

func (s *Server) handleListChatAPIChannels(c *fiber.Ctx) error {
	accountID := c.Locals("account_id").(uuid.UUID)
	devices, err := s.services.Device.GetByAccountID(c.Context(), accountID)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"success": false, "error": "No se pudieron consultar las líneas de WhatsApp."})
	}
	channels := make([]*domain.Device, 0)
	for _, device := range devices {
		if getDeviceProvider(device) == domain.DeviceProviderWhatsAppCloudAPI {
			device.APISendingEnabled = cloudLineReady(device)
			s.applyDeviceRuntimePolicy(device)
			channels = append(channels, device)
		}
	}
	return c.JSON(fiber.Map{"success": true, "channels": channels})
}

func (s *Server) requireChatAPIConversation(c *fiber.Ctx) error {
	accountID := c.Locals("account_id").(uuid.UUID)
	chatID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Chat inválido"})
	}
	chat, err := s.services.Chat.GetByID(c.Context(), chatID)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"success": false, "error": "No se pudo consultar la conversación."})
	}
	if chat == nil || chat.ID != chatID || chat.AccountID != accountID || chat.DeviceID == nil {
		return c.Status(404).JSON(fiber.Map{"success": false, "error": "Chat API no encontrado"})
	}
	device, err := s.requireCloudDeviceForAccount(c.Context(), accountID, *chat.DeviceID)
	if err != nil {
		return c.Status(404).JSON(fiber.Map{"success": false, "error": "Chat API no encontrado"})
	}
	c.Locals("chat_api_device", device)
	return c.Next()
}

func (s *Server) handleMarkChatAPIRead(c *fiber.Ctx) error {
	accountID := c.Locals("account_id").(uuid.UUID)
	chatID, _ := uuid.Parse(c.Params("id"))
	device, _ := c.Locals("chat_api_device").(*domain.Device)
	if device == nil || device.PhoneNumberID == nil {
		return c.Status(404).JSON(fiber.Map{"success": false, "error": "Chat API no encontrado"})
	}
	// Older clients sent {} or no body. An explicitly supplied boundary,
	// including an empty or invalid one, must never mark a newer arrival.
	var request struct {
		Through json.RawMessage `json:"through_message_id"`
	}
	if len(c.Body()) != 0 && json.Unmarshal(c.Body(), &request) != nil {
		return mcpFail(c, 400, "Revisa la solicitud de lectura.")
	}
	var through string
	if request.Through != nil {
		if json.Unmarshal(request.Through, &through) != nil || strings.TrimSpace(through) == "" || len(through) > 255 || strings.ContainsRune(through, 0) {
			return mcpFail(c, 400, "El identificador del mensaje leído no es válido.")
		}
		id, err := s.repos.WhatsAppAPI.CloudReadTarget(c.Context(), device, chatID, through)
		if errors.Is(err, pgx.ErrNoRows) {
			return c.Status(422).JSON(fiber.Map{"success": false, "code": "cloud_read_target_invalid", "error": "El mensaje leído ya no está disponible en esta conversación."})
		}
		if err != nil {
			return mcpFail(c, 500, "No se pudo verificar el mensaje leído.")
		}
		through = id.String()
	}
	unreadCount, readThrough, err := s.services.Chat.MarkAsRead(c.Context(), accountID, chatID, through)
	if through != "" && errors.Is(err, pgx.ErrNoRows) {
		return c.Status(422).JSON(fiber.Map{"success": false, "code": "cloud_read_target_invalid", "error": "El mensaje leído ya no está disponible en esta conversación."})
	}
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"success": false, "error": "No se pudo marcar la conversación como leída."})
	}
	s.invalidateChatCaches(accountID, &chatID)
	if s.hub != nil {
		s.hub.BroadcastToAccountWithPermission(accountID, domain.PermChats, ws.EventChatUpdate, fiber.Map{"chat_id": chatID.String(), "device_id": device.ID, "provider": domain.DeviceProviderWhatsAppCloudAPI, "unread_count": unreadCount, "read_through": readThrough})
	}
	report, err := s.repos.WhatsAppAPI.CanReportCloudRead(c.Context(), device, chatID, readThrough)
	if err != nil {
		return c.JSON(fiber.Map{"success": true, "chat_id": chatID.String(), "unread_count": unreadCount, "read_through": readThrough, "warning": "El chat se marcó leído en Clarín, pero no se pudo verificar el recibo de lectura."})
	}
	if !report {
		return c.JSON(fiber.Map{"success": true, "chat_id": chatID.String(), "unread_count": unreadCount, "read_through": readThrough})
	}
	token, err := s.loadCloudAccessToken(c.Context(), accountID, device.ID)
	if err != nil {
		return c.JSON(fiber.Map{"success": true, "chat_id": chatID.String(), "unread_count": unreadCount, "read_through": readThrough, "warning": "El chat se marcó leído en Clarin, pero no se pudo confirmar en Meta"})
	}
	client, err := s.cloudClient()
	if err != nil {
		return c.JSON(fiber.Map{"success": true, "chat_id": chatID.String(), "unread_count": unreadCount, "read_through": readThrough, "warning": "El chat se marcó leído en Clarin, pero no se pudo confirmar en Meta"})
	}
	if err := client.MarkRead(c.Context(), token, *device.PhoneNumberID, readThrough); err != nil {
		return c.JSON(fiber.Map{"success": true, "chat_id": chatID.String(), "unread_count": unreadCount, "read_through": readThrough, "warning": "El chat se marcó leído en Clarin, pero Meta no confirmó el recibo de lectura"})
	}
	return c.JSON(fiber.Map{"success": true, "chat_id": chatID.String(), "unread_count": unreadCount, "read_through": readThrough})
}

func (s *Server) handleListChatAPITemplates(c *fiber.Ctx) error {
	accountID := c.Locals("account_id").(uuid.UUID)
	templates, err := s.repos.WhatsAppAPI.ListTemplates(c.Context(), accountID)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"success": false, "error": "No se pudieron consultar las plantillas."})
	}
	deviceFilter := strings.TrimSpace(c.Query("device_id"))
	approved := make([]*domain.WhatsAppMessageTemplate, 0)
	for _, template := range templates {
		if !strings.EqualFold(template.Status, domain.WhatsAppTemplateStatusApproved) || template.DeviceID == nil ||
			template.MetaTemplateID == nil || strings.TrimSpace(*template.MetaTemplateID) == "" {
			continue
		}
		if deviceFilter != "" && template.DeviceID.String() != deviceFilter {
			continue
		}
		approved = append(approved, template)
	}
	return c.JSON(fiber.Map{"success": true, "templates": approved})
}

func cloudLineReady(d *domain.Device) bool {
	if d == nil || d.Deletion != nil || d.DeletionOperationID != nil || !d.APISendingEnabled || stringValueOrEmpty(d.Status) != domain.DeviceStatusConnected ||
		!validMetaObjectID(stringValueOrEmpty(d.WABAID)) || !validMetaObjectID(stringValueOrEmpty(d.PhoneNumberID)) {
		return false
	}
	status := stringValueOrEmpty(d.APIWebhookStatus)
	return status == "subscribed" || status == "receiving"
}

func cloudChannelNotReady(c *fiber.Ctx) error {
	return c.Status(409).JSON(fiber.Map{"success": false, "error": "La línea no está habilitada. Revisa la conexión con Meta.", "code": "cloud_channel_not_ready"})
}

func cloudCredentialUnavailable(c *fiber.Ctx) error {
	return c.Status(409).JSON(fiber.Map{"success": false, "error": "No se pudo validar la credencial de Meta. Vuelve a conectar el número.", "code": "cloud_credential_unavailable"})
}

type cloudSendProblem struct {
	status        int
	code, message string
}

func (p *cloudSendProblem) respond(c *fiber.Ctx) error {
	return c.Status(p.status).JSON(fiber.Map{"success": false, "error": p.message, "code": p.code})
}

// A failed reservation precedes the provider call. The same operation ID
// can be retried after the operator has reviewed the conversation.
func cloudManualReservationProblem(err error) *cloudSendProblem {
	if err == nil {
		return nil
	}
	if errors.Is(err, repository.ErrAIBotSending) {
		return &cloudSendProblem{409, "ai_bot_sending", repository.ErrAIBotSending.Error()}
	}
	log.Printf("[AI bots] manual reservation unavailable (%T)", err)
	return &cloudSendProblem{409, "ai_bot_reservation_unavailable", "No se pudo confirmar la pausa del asistente. Tu mensaje no se envió. Revisa la conversación antes de volver a intentarlo."}
}

// Composer headers assert the original session. Only the authenticated user
// and a current account membership can authorize a provider action.
func (s *Server) cloudSenderProblem(c *fiber.Ctx) *cloudSendProblem {
	account, user := messagingAccount(c), messagingUser(c)
	unauthorized := &cloudSendProblem{401, "session_invalid", "Vuelve a iniciar sesión para enviar."}
	if account == uuid.Nil || user == uuid.Nil {
		return unauthorized
	}
	if !manualScopeMatches(c, account, user) {
		return &cloudSendProblem{409, "session_scope_changed", "Cambió la sesión. Revisa la cuenta antes de enviar."}
	}
	current := &service.JWTClaims{UserID: user, AccountID: account}
	claims, _ := c.Locals("claims").(*service.JWTClaims)
	if claims == nil || claims.AccountID != account || claims.UserID != user {
		return unauthorized
	}
	if claims.SessionID != "" {
		err := s.services.Auth.ValidateSessionReadOnly(c.Context(), claims.SessionID, user, account)
		if errors.Is(err, service.ErrAuthSessionUnavailable) {
			return &cloudSendProblem{503, "authorization_unavailable", "No se pudo comprobar la sesión."}
		}
		if err != nil {
			return unauthorized
		}
	}
	current.Incognito = claims.Incognito
	err := s.hydrateAccountScopedClaims(c.Context(), current)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return &cloudSendProblem{503, "authorization_unavailable", "No se pudieron comprobar los permisos de envío."}
	}
	if err != nil || !hasModulePermission(current.Permissions, domain.PermChats) || domain.ValidateMessageSendAuthorization(c.Context()) != nil {
		return &cloudSendProblem{403, "chat_send_forbidden", "Ya no tienes permiso para enviar desde esta cuenta."}
	}
	return nil
}

func cloudConversationError(c *fiber.Ctx, err error) error {
	var closed *repository.CloudWindowClosed
	switch {
	case errors.Is(err, repository.ErrCloudMarketingStopped):
		return c.Status(422).JSON(fiber.Map{"success": false, "error": "Esta persona desactivó las promociones en WhatsApp.", "code": "whatsapp_marketing_stopped"})
	case errors.Is(err, repository.ErrCloudMarketingOptInRequired):
		return c.Status(422).JSON(fiber.Map{"success": false, "error": "Confirma el consentimiento para recibir publicidad e indica cómo se obtuvo.", "code": "whatsapp_marketing_opt_in_required"})
	case errors.Is(err, repository.ErrCloudUtilityOptInRequired):
		return c.Status(422).JSON(fiber.Map{"success": false, "error": "Confirma el permiso para enviar mensajes de servicio e indica cómo se obtuvo.", "code": "whatsapp_utility_opt_in_required"})
	case errors.Is(err, repository.ErrCloudOptInRequired):
		return c.Status(422).JSON(fiber.Map{"success": false, "error": "Se necesita consentimiento vigente para enviar esta plantilla.", "code": "whatsapp_opt_in_required"})
	case errors.Is(err, repository.ErrCloudPhoneRetired):
		return c.Status(409).JSON(fiber.Map{"success": false, "error": "WhatsApp informó que este contacto cambió de número. Verifica su nuevo número antes de iniciar una conversación.", "code": "cloud_number_changed"})
	case errors.Is(err, repository.ErrCloudContactSuppressed):
		return c.Status(409).JSON(fiber.Map{"success": false, "error": "Este contacto está marcado como No contactar.", "code": "do_not_contact"})
	case errors.As(err, &closed):
		return c.Status(422).JSON(fiber.Map{"success": false, "error": "La ventana de atención de 24 horas está cerrada.", "code": "outside_customer_service_window", "window_expires_at": closed.ExpiresAt})
	case errors.Is(err, repository.ErrChatBindingChanged):
		return c.Status(409).JSON(fiber.Map{"success": false, "error": "La conversación o la línea cambió. Vuelve a abrir el chat.", "code": "chat_binding_changed"})
	case errors.Is(err, repository.ErrContactIdentityConflict), errors.Is(err, errCloudNoPeer):
		return c.Status(409).JSON(fiber.Map{"success": false, "error": "No se pudo verificar el destinatario en esta línea.", "code": "cloud_recipient_unverified"})
	default:
		return c.Status(500).JSON(fiber.Map{"success": false, "error": "No se pudo verificar la conversación."})
	}
}

func cloudProviderFailure(c *fiber.Ctx, err error, operation string) error {
	status := fiber.StatusBadGateway
	result := fiber.Map{"success": false, "code": "meta_send_failed", "error": "Meta no confirmó el envío. Comprueba la conversación antes de volver a intentarlo."}
	if whatsappcloud.IsDefinitiveRejection(err) {
		status = fiber.StatusUnprocessableEntity
		result["code"] = "meta_send_rejected"
		result["error"] = "Meta rechazó el envío. Revisa el destinatario, el mensaje y la línea."
	}
	if operation != "" {
		result["operation_id"] = operation
	}
	return c.Status(status).JSON(result)
}

func (s *Server) cloudSendDestination(ctx context.Context, device *domain.Device, jid string) (string, error) {
	to, err := s.cloudDestination(ctx, device, jid)
	if err != nil || jid == stringValueOrEmpty(device.JID) ||
		(strings.HasSuffix(jid, "@bsuid") && jid != opaqueCloudJID(device.AccountID, *device.WABAID, to)) {
		return "", errCloudNoPeer
	}
	blocked, err := s.outboundContactBlocked(ctx, device.AccountID, jid)
	if err != nil {
		return "", err
	}
	if blocked {
		return "", repository.ErrCloudContactSuppressed
	}
	return to, nil
}

func (s *Server) handleSendWhatsAppCloudMessage(c *fiber.Ctx) error {
	accountID := messagingAccount(c)
	send, ok := domain.MessageSendContextFrom(c.Context())
	if !ok || send.Sender.UserID == nil || send.AccountID != accountID || *send.Sender.UserID != messagingUser(c) {
		return c.Status(401).JSON(fiber.Map{"success": false, "error": "No se pudo verificar quién envía."})
	}
	var operation string
	if send.OperationID != nil {
		operation = send.OperationID.String()
	}
	var request struct {
		ChatID             string          `json:"chat_id"`
		DeviceID           string          `json:"device_id,omitempty"`
		To                 string          `json:"to,omitempty"`
		Type               string          `json:"type"`
		Body               string          `json:"body,omitempty"`
		TemplateID         string          `json:"template_id,omitempty"`
		TemplateComponents json.RawMessage `json:"template_components,omitempty"`
		OptInConfirmed     bool            `json:"opt_in_confirmed,omitempty"`
		OptInSource        string          `json:"opt_in_source,omitempty"`
		OptInNote          string          `json:"opt_in_note,omitempty"`
	}
	if err := c.BodyParser(&request); err != nil {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Solicitud inválida"})
	}
	request.Type = strings.ToLower(strings.TrimSpace(request.Type))
	attachment, _ := c.Locals(attachmentKey).(*cloudAttachment)
	if (attachment != nil) != (request.Type == "attachment") || attachment != nil && send.OperationID == nil {
		return invalidAttachment.respond(c)
	}
	if request.Type != "text" && request.Type != "template" && attachment == nil {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "El tipo debe ser text o template"})
	}
	var chat *domain.Chat
	var device *domain.Device
	var jid string
	var err error
	if strings.TrimSpace(request.ChatID) != "" {
		chatID, parseErr := uuid.Parse(strings.TrimSpace(request.ChatID))
		if parseErr != nil {
			return c.Status(400).JSON(fiber.Map{"success": false, "error": "Chat inválido"})
		}
		chat, err = s.services.Chat.GetByID(c.Context(), chatID)
		if err != nil {
			return cloudConversationError(c, err)
		}
		if chat == nil || chat.AccountID != accountID || chat.DeviceID == nil {
			return c.Status(404).JSON(fiber.Map{"success": false, "error": "Chat API no encontrado"})
		}
		if chatID != chat.ID || (send.ChatID != uuid.Nil && send.ChatID != chat.ID) ||
			(request.DeviceID != "" && request.DeviceID != chat.DeviceID.String()) {
			return cloudConversationError(c, repository.ErrChatBindingChanged)
		}
		jid = chat.JID
		device, err = s.requireCloudDeviceForAccount(c.Context(), accountID, *chat.DeviceID)
		if err != nil {
			return c.Status(404).JSON(fiber.Map{"success": false, "error": "Chat API no encontrado"})
		}
	} else {
		if request.Type != "template" {
			return c.Status(fiber.StatusUnprocessableEntity).JSON(fiber.Map{"success": false, "error": "Una conversación nueva debe iniciarse con una plantilla aprobada", "code": "template_required"})
		}
		deviceID, parseErr := uuid.Parse(strings.TrimSpace(request.DeviceID))
		if parseErr != nil {
			return c.Status(400).JSON(fiber.Map{"success": false, "error": "Canal inválido"})
		}
		device, err = s.requireCloudDeviceForAccount(c.Context(), accountID, deviceID)
		if err != nil {
			return cloudDeviceError(c, err)
		}
		if strings.ContainsAny(request.To, "@.") {
			return mcpFail(c, 400, "Escribe un número de teléfono internacional.")
		}
		phone := normalizeWhatsAppPhone(request.To)
		if phone == "" || cloudPhone(phone) != phone {
			return c.Status(400).JSON(fiber.Map{"success": false, "error": "El número debe incluir código de país y tener entre 7 y 15 dígitos"})
		}
		jid = phone + "@s.whatsapp.net"
	}
	if !cloudLineReady(device) {
		return cloudChannelNotReady(c)
	}
	to, err := s.cloudSendDestination(c.Context(), device, jid)
	if err != nil {
		return cloudConversationError(c, err)
	}
	private := strings.HasSuffix(jid, "@bsuid")
	if chat != nil && request.To != "" && (private || normalizeWhatsAppPhone(request.To) != to) {
		return cloudConversationError(c, repository.ErrChatBindingChanged)
	}
	var template *domain.WhatsAppMessageTemplate
	if request.Type == "text" {
		request.Body = strings.TrimSpace(request.Body)
		if request.Body == "" || len([]rune(request.Body)) > 4096 {
			return c.Status(400).JSON(fiber.Map{"success": false, "error": "El mensaje debe tener entre 1 y 4096 caracteres"})
		}
	} else if attachment == nil {
		if !device.APITemplatesEnabled {
			return c.Status(fiber.StatusConflict).JSON(fiber.Map{
				"success": false,
				"error":   "Las plantillas de este canal todavía no están sincronizadas con Meta",
				"code":    "cloud_templates_not_ready",
			})
		}
		templateID, parseErr := uuid.Parse(strings.TrimSpace(request.TemplateID))
		if parseErr != nil {
			return c.Status(400).JSON(fiber.Map{"success": false, "error": "Plantilla inválida"})
		}
		template, err = s.repos.WhatsAppAPI.GetTemplateByID(c.Context(), templateID, accountID)
		if err != nil {
			return cloudConversationError(c, err)
		}
		if template == nil || template.DeviceID == nil || *template.DeviceID != device.ID ||
			template.MetaTemplateID == nil || strings.TrimSpace(*template.MetaTemplateID) == "" ||
			strings.TrimSpace(template.Name) == "" || strings.TrimSpace(template.Language) == "" ||
			!strings.EqualFold(template.Status, domain.WhatsAppTemplateStatusApproved) {
			return c.Status(404).JSON(fiber.Map{"success": false, "error": "Plantilla aprobada no encontrada para este canal"})
		}
		if private {
			if !strings.EqualFold(template.Category, "UTILITY") {
				return c.Status(422).JSON(fiber.Map{"success": false, "error": "Sin número visible solo se admiten plantillas de utilidad.", "code": "private_template_unsupported"})
			}
			if !request.OptInConfirmed {
				return cloudConversationError(c, repository.ErrCloudOptInRequired)
			}
		}
		if len(request.TemplateComponents) > 32*1024 {
			return c.Status(400).JSON(fiber.Map{"success": false, "error": "Los parámetros de plantilla son demasiado grandes"})
		}
		if len(request.TemplateComponents) > 0 {
			var components []struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal(request.TemplateComponents, &components); err != nil {
				return c.Status(400).JSON(fiber.Map{"success": false, "error": "Los parámetros de plantilla deben ser una lista JSON válida"})
			}
			for _, component := range components {
				if strings.TrimSpace(component.Type) == "" {
					return c.Status(400).JSON(fiber.Map{"success": false, "error": "Cada componente de plantilla necesita un tipo."})
				}
			}
		}
	}
	if problem := s.cloudSenderProblem(c); problem != nil {
		return problem.respond(c)
	}
	token, err := s.loadCloudAccessToken(c.Context(), accountID, device.ID)
	if err != nil {
		return cloudCredentialUnavailable(c)
	}
	recordConsent := chat == nil
	if chat != nil {
		err = s.cloudSync().CheckCloudConversation(c.Context(), device, chat, to, template)
		if errors.Is(err, repository.ErrCloudMarketingOptInRequired) || errors.Is(err, repository.ErrCloudUtilityOptInRequired) {
			recordConsent = true
		} else if err != nil {
			return cloudConversationError(c, err)
		}
	}
	evidence := repository.CloudOptInEvidence{Actor: messagingUser(c), Source: strings.TrimSpace(request.OptInSource), Note: strings.TrimSpace(request.OptInNote)}
	if recordConsent {
		if !request.OptInConfirmed || !evidence.Valid() {
			if chat != nil {
				return cloudConversationError(c, err)
			}
			return c.Status(422).JSON(fiber.Map{"success": false, "code": "whatsapp_opt_in_required", "error": "Confirma y registra el origen del consentimiento antes de iniciar la conversación."})
		}
		if len([]rune(request.OptInNote)) > 500 {
			return c.Status(400).JSON(fiber.Map{"success": false, "error": "La evidencia de consentimiento es demasiado larga."})
		}
	}
	client, err := s.cloudClient()
	if err != nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"success": false, "error": "La conexión de WhatsApp no está disponible."})
	}
	if err := s.checkAbuseLimits(c, "whatsapp_cloud_send_rate_limited", device.ID.String(), []abuseLimit{
		{Key: "abuse:whatsapp-cloud:account:second:" + accountID.String(), Max: 10, Window: time.Second},
		{Key: "abuse:whatsapp-cloud:device:minute:" + device.ID.String(), Max: 200, Window: time.Minute},
	}); err != nil {
		return c.Status(fiber.StatusTooManyRequests).JSON(fiber.Map{"success": false, "error": "Demasiados envíos en poco tiempo", "code": "cloud_send_rate_limited"})
	}
	if recordConsent {
		chat, err = s.cloudSync().PrepareCloudTemplate(c.Context(), device, template, chat, to, evidence)
		if err != nil {
			return cloudConversationError(c, err)
		}
	}
	cloudRequest := whatsappcloud.SendRequest{To: to, Text: request.Body}
	body := request.Body
	var templateName *string
	if attachment != nil {
		media, problem := s.uploadCloudAttachment(c, attachment, client, device, chat, token, body)
		if problem != nil {
			return problem.respond(c)
		}
		if err = s.cloudSync().CheckCloudConversation(c.Context(), device, chat, to, nil); err != nil {
			return cloudConversationError(c, err)
		}
		cloudRequest.Media, cloudRequest.Text = media, ""
	}
	if template != nil {
		cloudRequest.Template = &whatsappcloud.TemplateMessage{
			Name: template.Name, Language: template.Language, Components: request.TemplateComponents,
		}
		body = "[Plantilla: " + template.Name + "]"
		templateName = &template.Name
	}
	// Bots cannot target a masked address.
	if !private {
		if problem := cloudManualReservationProblem(s.noteAIBotManualSend(c.Context(), accountID, device.ID, chat.ID)); problem != nil {
			return problem.respond(c)
		}
	}
	result, err := client.Send(c.Context(), token, *device.PhoneNumberID, cloudRequest)
	if err != nil {
		return cloudProviderFailure(c, err, operation)
	}
	if send.RecordProviderAttempt != nil {
		_ = send.RecordProviderAttempt(c.Context(), device.ID, result.MessageID)
	}
	now := time.Now()
	provider := domain.DeviceProviderWhatsAppCloudAPI
	status := "sent"
	messageType := domain.MessageTypeText
	message := &domain.Message{
		AccountID: accountID, DeviceID: &device.ID, ChatID: chat.ID, MessageID: result.MessageID,
		FromJID: device.JID, FromName: device.Name, Body: &body, MessageType: &messageType,
		IsFromMe: true, IsRead: true, Status: &status, Provider: &provider,
		TemplateName: templateName, Timestamp: now,
	}
	preview := body
	if attachment != nil {
		size := int64(len(attachment.data))
		messageType = attachment.format.kind
		message.MediaMimetype, message.MediaFilename, message.MediaSize = &attachment.format.mime, &attachment.name, &size
		if preview == "" {
			preview = attachment.name
		}
	}
	if err := s.repos.Message.Create(c.Context(), message); err != nil {
		log.Printf("[WHATSAPP_API] local persistence pending after message accepted account=%s device=%s", accountID, device.ID)
		return c.Status(fiber.StatusAccepted).JSON(fiber.Map{
			"success": true, "provider_message_id": result.MessageID, "operation_id": operation,
			"warning": "Meta envió el mensaje, pero Clarin no pudo guardarlo todavía. No lo reenvíes.",
		})
	}
	response := fiber.Map{"success": true, "message": message, "chat": chat, "operation_id": operation}
	if attachment != nil {
		if err := s.cloudSync().LinkMedia(c.Context(), message, cloudRequest.Media.ID); err != nil {
			response["warning"] = "Meta aceptó el envío, pero la vista previa del archivo no se guardó. No lo reenvíes."
		} else {
			message.MediaURL = strPtr("/api/media/cloud/" + chat.ID.String() + "/" + message.ID.String())
		}
	}
	_ = s.repos.Chat.UpdateLastMessage(c.Context(), accountID, chat.ID, preview, now, false)
	_ = s.repos.WhatsAppAPI.UpdateChatServiceWindow(c.Context(), chat.ID, provider, false, now)
	s.invalidateChatCaches(accountID, &chat.ID)
	if s.hub != nil {
		s.hub.BroadcastToAccountWithPermission(accountID, domain.PermChats, ws.EventNewMessage, map[string]any{"chat_id": chat.ID.String(), "message": message})
		s.hub.BroadcastToAccountWithPermission(accountID, domain.PermChats, ws.EventChatUpdate, map[string]any{"chat_id": chat.ID.String()})
	}
	return c.JSON(response)
}

func (s *Server) handleSetWhatsAppCloudReaction(c *fiber.Ctx) error {
	accountID := messagingAccount(c)
	chatID, err := uuid.Parse(strings.TrimSpace(c.Params("id")))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "error": "Chat inválido", "code": "invalid_chat_id"})
	}
	var request struct {
		Emoji       string `json:"emoji"`
		DeviceID    string `json:"device_id,omitempty"`
		OperationID string `json:"operation_id,omitempty"`
	}
	if err := c.BodyParser(&request); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "error": "Solicitud inválida", "code": "invalid_request"})
	}
	emoji, valid := normalizeReactionEmoji(request.Emoji)
	if !valid {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "error": "Selecciona un solo emoji", "code": "invalid_reaction_emoji"})
	}
	chat, err := s.services.Chat.GetByID(c.Context(), chatID)
	if err != nil || !chatBelongsToAccount(chat, accountID) || chat.DeviceID == nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"success": false, "error": "Chat API no encontrado", "code": "chat_not_found"})
	}
	if chat.ID != chatID || (request.DeviceID != "" && request.DeviceID != chat.DeviceID.String()) {
		return cloudConversationError(c, repository.ErrChatBindingChanged)
	}
	device, err := s.requireCloudDeviceForAccount(c.Context(), accountID, *chat.DeviceID)
	if err != nil || !cloudLineReady(device) {
		return cloudChannelNotReady(c)
	}
	targetMessageID := strings.TrimSpace(c.Params("messageId"))
	message, err := s.services.Chat.GetMessageByID(c.Context(), chat.ID, targetMessageID)
	if err != nil || !messageBelongsToChatAccount(message, chat.ID, accountID) {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"success": false, "error": "Mensaje no encontrado", "code": "message_not_found"})
	}
	if message.DeviceID == nil || *message.DeviceID != device.ID || stringValueOrEmpty(message.Provider) != domain.DeviceProviderWhatsAppCloudAPI ||
		message.IsRevoked || strings.EqualFold(stringValueOrEmpty(message.MessageType), domain.MessageTypeReaction) {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"success": false, "error": "Este mensaje no admite reacciones", "code": "reaction_target_invalid"})
	}
	if time.Since(message.Timestamp) > 30*24*time.Hour {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(fiber.Map{"success": false, "error": "Meta no admite reacciones a mensajes de más de 30 días", "code": "reaction_too_old"})
	}
	if problem := s.cloudSenderProblem(c); problem != nil {
		return problem.respond(c)
	}
	recipient, err := s.cloudSendDestination(c.Context(), device, chat.JID)
	if err != nil {
		return cloudConversationError(c, err)
	}
	token, err := s.loadCloudAccessToken(c.Context(), accountID, device.ID)
	if err != nil {
		return cloudCredentialUnavailable(c)
	}
	if err := s.cloudSync().CheckCloudConversation(c.Context(), device, chat, recipient, nil); err != nil {
		return cloudConversationError(c, err)
	}
	client, err := s.cloudClient()
	if err != nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"success": false, "error": "La conexión de WhatsApp no está disponible."})
	}
	if err := s.checkAbuseLimits(c, "whatsapp_cloud_reaction_rate_limited", device.ID.String(), []abuseLimit{
		{Key: "abuse:whatsapp-cloud-reaction:account:second:" + accountID.String(), Max: 12, Window: time.Second},
		{Key: "abuse:whatsapp-cloud-reaction:device:minute:" + device.ID.String(), Max: 240, Window: time.Minute},
	}); err != nil {
		return c.Status(fiber.StatusTooManyRequests).JSON(fiber.Map{"success": false, "error": "Demasiadas reacciones en poco tiempo", "code": "cloud_reaction_rate_limited"})
	}
	_, err = client.Send(c.Context(), token, *device.PhoneNumberID, whatsappcloud.SendRequest{
		To: recipient, Reaction: &whatsappcloud.ReactionMessage{MessageID: message.MessageID, Emoji: emoji},
	})
	if err != nil {
		if errors.Is(err, whatsappcloud.ErrSendOutcomeUnknown) {
			return c.Status(fiber.StatusAccepted).JSON(fiber.Map{"success": true, "state": "provider_outcome_unknown", "operation_id": request.OperationID})
		}
		return cloudProviderFailure(c, err, request.OperationID)
	}
	now := time.Now().UTC()
	senderJID := stringValueOrEmpty(device.JID)
	if senderJID == "" {
		senderJID = "cloud-device:" + device.ID.String()
	}
	reaction := &domain.MessageReaction{AccountID: accountID, ChatID: chat.ID, TargetMessageID: message.MessageID, SenderJID: senderJID, SenderName: strPtr("Tú"), Emoji: emoji, IsFromMe: true, Timestamp: now}
	persisted := true
	if emoji == "" {
		_, err = s.repos.Reaction.Delete(c.Context(), accountID, chat.ID, message.MessageID, senderJID, now)
	} else {
		_, err = s.repos.Reaction.Upsert(c.Context(), reaction)
	}
	if err != nil {
		persisted = false
		log.Printf("[WHATSAPP_API] local persistence pending after reaction accepted account=%s chat=%s", accountID, chat.ID)
	}
	s.invalidateMessagesCache(accountID, &chat.ID)
	removed := emoji == ""
	if s.hub != nil {
		s.hub.BroadcastToAccountWithPermission(accountID, domain.PermChats, ws.EventMessageReaction, map[string]any{
			"chat_id": chat.ID.String(), "target_message_id": message.MessageID, "sender_jid": senderJID,
			"sender_name": "Tú", "emoji": emoji, "is_from_me": true, "removed": removed,
			"timestamp": now, "provider": domain.DeviceProviderWhatsAppCloudAPI, "operation_id": request.OperationID,
		})
	}
	status := fiber.StatusOK
	state := "applied"
	if !persisted {
		status = fiber.StatusAccepted
		state = "provider_applied_local_pending"
	}
	return c.Status(status).JSON(fiber.Map{"success": true, "state": state, "removed": removed, "reaction": reaction, "operation_id": request.OperationID})
}
