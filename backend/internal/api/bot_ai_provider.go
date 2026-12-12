package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/whatsappcloud"
)

const (
	botAIDefaultModel  = "gpt-4.1-mini"
	botAIDefaultBudget = 100000
	botAIUsagePeriod   = "date_trunc('month', now() AT TIME ZONE 'UTC')::date"
)

var (
	errBotAIUnavailable = errors.New("La conexión de IA de Bots no está disponible.")
	errBotAIKey         = errors.New("Revisa la clave de OpenAI y sus permisos para el modelo seleccionado.")
	errBotAIEncryption  = errors.New("Falta configurar el cifrado de las claves de IA en el servidor.")
	errBotAIProvider    = errors.New("No se pudo completar la consulta a OpenAI. Inténtalo de nuevo más tarde.")
	errBotAIBudget      = errors.New("El saldo mensual de tokens es insuficiente para esta consulta.")
	errBotAIConflict    = errors.New("La conexión cambió. Vuelve a cargar los datos antes de guardar.")
	errBotAIInvalid     = errors.New("Revisa el modelo, la clave y el límite mensual de tokens.")
	errBotAIPermission  = errors.New("Solo un administrador de la cuenta puede gestionar esta conexión.")
)

// The cipher implementation is shared, but never its key or authentication
// context. The same ciphertext cannot be decrypted in another account.
func botAICipher() (*whatsappcloud.TokenCipher, error) {
	cipher, err := whatsappcloud.NewTokenCipher(os.Getenv("BOT_AI_ENCRYPTION_KEY"))
	if err != nil {
		return nil, errBotAIEncryption
	}
	return cipher, nil
}

func botAIKeyScope(accountID uuid.UUID) []byte {
	return []byte("clarin:bot-ai:openai:v1:" + accountID.String())
}

func validBotAIKey(key string) bool {
	if !strings.HasPrefix(key, "sk-") || len(key) < 20 || len(key) > 512 {
		return false
	}
	for _, c := range key {
		if c < 33 || c > 126 {
			return false
		}
	}
	return true
}

func validBotAIModel(model string) bool {
	switch model {
	case "gpt-4.1", "gpt-4.1-mini", "gpt-4.1-nano", "gpt-4o-mini":
		return true
	default:
		return false
	}
}

type botAIConnection struct {
	status domain.BotAIProviderStatus
	sealed []byte
}

func (v *botAIConnection) open(accountID uuid.UUID) (string, error) {
	if len(v.sealed) == 0 {
		return "", errBotAIKey
	}
	cipher, err := botAICipher()
	if err != nil {
		return "", err
	}
	key, err := cipher.Open(v.sealed, botAIKeyScope(accountID))
	if err != nil || !validBotAIKey(key) {
		return "", errBotAIKey
	}
	return key, nil
}

func (s *Server) botAIConnection(ctx context.Context, accountID uuid.UUID) (botAIConnection, error) {
	return readBotAIConnection(ctx, s.repos.DB(), accountID)
}

type botAIQueryRow interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func readBotAIConnection(ctx context.Context, db botAIQueryRow, accountID uuid.UUID) (botAIConnection, error) {
	var v botAIConnection
	err := db.QueryRow(ctx, `
		SELECT p.encrypted_key, p.model, p.enabled, p.monthly_token_limit,
			p.revision,p.monthly_bot_token_limit,p.daily_contact_token_limit,
			p.input_usd_per_million::float8,p.output_usd_per_million::float8,
			COALESCE(u.used_tokens,0),COALESCE(u.input_tokens,0),COALESCE(u.output_tokens,0),COALESCE(u.estimated_usd,0)::float8
		FROM bot_ai_providers p
		LEFT JOIN bot_ai_monthly_usage u ON u.account_id=p.account_id AND u.period=`+botAIUsagePeriod+`
		WHERE p.account_id=$1`, accountID).Scan(&v.sealed, &v.status.Model, &v.status.Enabled,
		&v.status.MonthlyTokenLimit, &v.status.Revision, &v.status.MonthlyBotTokenLimit, &v.status.DailyContactTokenLimit,
		&v.status.InputUSDPerMillion, &v.status.OutputUSDPerMillion,
		&v.status.UsedTokens, &v.status.UsedInputTokens, &v.status.UsedOutputTokens, &v.status.EstimatedUSD)
	if errors.Is(err, pgx.ErrNoRows) {
		v.status.Model = botAIDefaultModel
		v.status.MonthlyTokenLimit = botAIDefaultBudget
		v.status.MonthlyBotTokenLimit = botAIDefaultBudget
		v.status.DailyContactTokenLimit = 30000
		v.status.InputUSDPerMillion, v.status.OutputUSDPerMillion = defaultBotAIPrices(v.status.Model)
	} else if err != nil {
		return botAIConnection{}, errBotAIUnavailable
	}
	v.status.AccountID = accountID
	v.status.Configured = len(v.sealed) > 0
	return v, nil
}

func (s *Server) botAIProviderReady(ctx context.Context, accountID uuid.UUID) (bool, error) {
	v, err := s.botAIConnection(ctx, accountID)
	if err != nil || !v.status.Enabled || !validBotAIModel(v.status.Model) {
		return false, err
	}
	_, err = v.open(accountID)
	return err == nil, nil
}

// Protected routes refresh claims from the current user_accounts membership.
func canManageBotAI(c *fiber.Ctx) bool {
	claims, _ := c.Locals("claims").(*service.JWTClaims)
	return claims != nil && claims.UserID != uuid.Nil && claims.AccountID != uuid.Nil &&
		claims.UserID == c.Locals("user_id") && claims.AccountID == c.Locals("account_id") &&
		domain.HasAccountAdminAuthority(claims.Role, claims.IsSuperAdmin)
}

// Only stable, local messages may reach the simulator or an execution log.
func botAIUserError(err error) string {
	switch err {
	case errBotAIInvalid, errBotAIUnavailable, errBotAIEncryption, errBotAIConflict,
		errBotAIProvider, errBotAIKey, errBotAIBudget, errBotAIBotLimit, errBotAIContactLimit, errBotAIContext, errBotAIResponse:
		return err.Error()
	default:
		return errBotAIUnavailable.Error()
	}
}

func botAIError(c *fiber.Ctx, err error) error {
	status, code := http.StatusServiceUnavailable, "bot_ai_unavailable"
	switch err {
	case errBotAIPermission:
		status, code = http.StatusForbidden, "admin_required"
	case errBotAIInvalid:
		status, code = http.StatusBadRequest, "invalid_settings"
	case errBotAIKey:
		status, code = http.StatusUnprocessableEntity, "invalid_credential"
	case errBotAIConflict:
		status, code = http.StatusConflict, "revision_conflict"
	case errBotAIEncryption:
		code = "encryption_unavailable"
	case errBotAIProvider:
		status, code = http.StatusBadGateway, "provider_unavailable"
	default:
		err = errBotAIUnavailable
	}
	return c.Status(status).JSON(fiber.Map{"success": false, "error": err.Error(), "code": code})
}

func (s *Server) handleGetBotAIProvider(c *fiber.Ctx) error {
	accountID := c.Locals("account_id").(uuid.UUID)
	// Read every counter and the provider revision from the same snapshot.
	ctx := c.Context()
	tx, err := s.repos.DB().BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return botAIError(c, errBotAIUnavailable)
	}
	defer tx.Rollback(ctx)
	v, err := readBotAIConnection(ctx, tx, accountID)
	if err != nil {
		return botAIError(c, err)
	}
	if err := loadBotAIUsage(ctx, tx, &v.status); err != nil || tx.Commit(ctx) != nil {
		return botAIError(c, errBotAIUnavailable)
	}
	v.status.CanManage = canManageBotAI(c)
	_, err = botAICipher()
	v.status.EncryptionReady = err == nil
	if v.status.Configured && v.status.EncryptionReady {
		_, err = v.open(accountID)
		v.status.CredentialError = err != nil
	}
	c.Set("Cache-Control", "no-store")
	return c.JSON(fiber.Map{"success": true, "provider": v.status})
}

type botAIProviderRequest struct {
	MonthlyBotTokenLimit   *int64              `json:"monthly_bot_token_limit"`
	DailyContactTokenLimit *int64              `json:"daily_contact_token_limit"`
	InputUSDPerMillion     *float64            `json:"input_usd_per_million"`
	OutputUSDPerMillion    *float64            `json:"output_usd_per_million"`
	BotLimits              map[uuid.UUID]int64 `json:"bot_limits"`
	AccountID              uuid.UUID           `json:"account_id"`
	APIKey                 string              `json:"api_key"`
	Enabled                *bool               `json:"enabled"`
	RemoveKey              bool                `json:"remove_key"`
	Model                  string              `json:"model"`
	MonthlyTokenLimit      *int64              `json:"monthly_token_limit"`
	Revision               *int64              `json:"revision"`
}

func (s *Server) readBotAIProviderRequest(c *fiber.Ctx) (botAIProviderRequest, botAIConnection, error) {
	var req botAIProviderRequest
	if !canManageBotAI(c) {
		return req, botAIConnection{}, errBotAIPermission
	}
	if len(c.Body()) > 65536 || json.Unmarshal(c.Body(), &req) != nil || req.AccountID != c.Locals("account_id") {
		return req, botAIConnection{}, errBotAIInvalid
	}
	req.APIKey = strings.TrimSpace(req.APIKey)
	if (req.APIKey != "" && !validBotAIKey(req.APIKey)) || (req.Model != "" && !validBotAIModel(req.Model)) ||
		!req.validSpendSettings() {
		return req, botAIConnection{}, errBotAIInvalid
	}
	v, err := s.botAIConnection(c.Context(), c.Locals("account_id").(uuid.UUID))
	if err == nil && req.Revision != nil && *req.Revision != v.status.Revision {
		return req, v, errBotAIConflict
	}
	if req.Model == "" {
		req.Model = v.status.Model
	}
	return req, v, err
}

func (s *Server) handleTestBotAIProvider(c *fiber.Ctx) error {
	req, v, err := s.readBotAIProviderRequest(c)
	if err != nil {
		return botAIError(c, err)
	}
	if req.APIKey == "" {
		req.APIKey, err = v.open(c.Locals("account_id").(uuid.UUID))
		if err != nil {
			return botAIError(c, err)
		}
	}
	if err := probeBotAI(c.Context(), s.botAIClient(), req.APIKey, req.Model); err != nil {
		return botAIError(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "valid": true})
}

func (s *Server) handleUpdateBotAIProvider(c *fiber.Ctx) error {
	req, v, err := s.readBotAIProviderRequest(c)
	if err != nil {
		return botAIError(c, err)
	}
	if req.Enabled == nil && (req.RemoveKey || req.APIKey != "" || req.Model != v.status.Model) {
		return botAIError(c, errBotAIInvalid)
	}
	explicitState := req.Enabled != nil
	if !explicitState {
		req.Enabled = &v.status.Enabled
	}
	if req.Revision == nil || (req.RemoveKey && (*req.Enabled || req.APIKey != "")) {
		return botAIError(c, errBotAIInvalid)
	}
	accountID := c.Locals("account_id").(uuid.UUID)
	req.applySpendSettings(&v.status)
	if req.RemoveKey {
		v.sealed = nil
	} else if req.APIKey != "" {
		cipher, err := botAICipher()
		if err != nil {
			return botAIError(c, err)
		}
		v.sealed, err = cipher.Seal(req.APIKey, botAIKeyScope(accountID))
		if err != nil {
			return botAIError(c, errBotAIEncryption)
		}
	}
	if explicitState && *req.Enabled {
		key, err := v.open(accountID)
		if err != nil {
			return botAIError(c, err)
		}
		if !v.status.Enabled || req.Model != v.status.Model || req.APIKey != "" {
			if err := probeBotAI(c.Context(), s.botAIClient(), key, req.Model); err != nil {
				return botAIError(c, err)
			}
		}
	}
	// The external probe can take several seconds. Confirm the actor still
	// manages this account in the same statement that saves the secret.
	ctx := c.Context()
	tx, err := s.repos.DB().Begin(ctx)
	if err != nil {
		return botAIError(c, errBotAIUnavailable)
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `
		WITH actor AS (
			SELECT u.id FROM users u JOIN user_accounts m ON m.user_id=u.id
			WHERE u.is_active AND u.id=$6::uuid AND m.account_id=$1::uuid
			  AND (u.is_super_admin OR m.role IN ($8,$9)) FOR SHARE OF u,m
		)
		INSERT INTO bot_ai_providers(account_id,encrypted_key,model,enabled,monthly_token_limit,updated_by,
			monthly_bot_token_limit,daily_contact_token_limit,input_usd_per_million,output_usd_per_million)
		SELECT $1::uuid,$2,$3,$4,$5,id,$10,$11,$12::float8,$13::float8 FROM actor
		ON CONFLICT (account_id) DO UPDATE SET
			encrypted_key=EXCLUDED.encrypted_key, model=EXCLUDED.model, enabled=EXCLUDED.enabled,
			monthly_token_limit=EXCLUDED.monthly_token_limit, updated_by=EXCLUDED.updated_by,
			monthly_bot_token_limit=EXCLUDED.monthly_bot_token_limit,daily_contact_token_limit=EXCLUDED.daily_contact_token_limit,
			input_usd_per_million=EXCLUDED.input_usd_per_million,output_usd_per_million=EXCLUDED.output_usd_per_million,
			updated_at=now(), revision=bot_ai_providers.revision+1
		WHERE bot_ai_providers.revision=$7`,
		accountID, v.sealed, req.Model, *req.Enabled, v.status.MonthlyTokenLimit, c.Locals("user_id"), *req.Revision, domain.RoleAdmin, domain.RoleSuperAdmin,
		v.status.MonthlyBotTokenLimit, v.status.DailyContactTokenLimit, v.status.InputUSDPerMillion, v.status.OutputUSDPerMillion)
	if err != nil {
		return botAIError(c, errBotAIUnavailable)
	}
	if tag.RowsAffected() != 1 {
		return botAIError(c, errBotAIConflict)
	}
	if len(req.BotLimits) > 0 {
		raw, _ := json.Marshal(req.BotLimits)
		tag, err = tx.Exec(ctx, `UPDATE bot_ai_configs b SET token_limit_override=o.value::bigint
			FROM jsonb_each_text($2::jsonb) o WHERE b.account_id=$1 AND b.id=o.key::uuid`, accountID, raw)
		if err != nil {
			return botAIError(c, errBotAIUnavailable)
		}
		if tag.RowsAffected() != int64(len(req.BotLimits)) {
			return botAIError(c, errBotAIInvalid)
		}
	}
	if explicitState && !*req.Enabled {
		// Reactivation must be explicit for each line. Keep human pauses and
		// historical registrations, but discard outstanding reminders/consents.
		if _, err = tx.Exec(ctx, `
			UPDATE bot_ai_configs SET enabled=false,updated_at=clock_timestamp()
			WHERE account_id=$1 AND enabled`, accountID); err != nil {
			return botAIError(c, errBotAIUnavailable)
		}
		if _, err = tx.Exec(ctx, `
			UPDATE bot_ai_sessions SET memory='{}'::jsonb,followup_at=NULL,updated_at=clock_timestamp()
			WHERE account_id=$1 AND (followup_at IS NOT NULL OR memory<>'{}'::jsonb)`, accountID); err != nil {
			return botAIError(c, errBotAIUnavailable)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return botAIError(c, errBotAIUnavailable)
	}
	return s.handleGetBotAIProvider(c)
}
