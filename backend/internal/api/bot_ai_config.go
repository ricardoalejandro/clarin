package api

import (
	"context"
	"errors"
	"log"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type botAIEventLink struct {
	EventID     uuid.UUID `json:"event_id"`
	CanRegister bool      `json:"can_register"`
}

type botAIConfig struct {
	ID              uuid.UUID        `json:"id"`
	AccountID       uuid.UUID        `json:"account_id"`
	DeviceID        uuid.UUID        `json:"device_id"`
	DeviceIDs       []uuid.UUID      `json:"device_ids"`
	KnowledgeIDs    []uuid.UUID      `json:"knowledge_ids"`
	Personality     botAIPersonality `json:"personality"`
	Enabled         bool             `json:"enabled"`
	Name            string           `json:"name"`
	Instructions    string           `json:"instructions"`
	Tone            string           `json:"tone"`
	FollowupMinutes int              `json:"followup_minutes"`
	FollowupStart   int              `json:"followup_start"`
	FollowupEnd     int              `json:"followup_end"`
	FollowupMessage string           `json:"followup_message"`
	Timezone        string           `json:"timezone"`
	Events          []botAIEventLink `json:"events"`
	UpdatedAt       time.Time        `json:"updated_at"`
	CreatedAt       time.Time        `json:"created_at"`
}

// Always fetch settings and grants in the same snapshot. The provider never
// receives the internal metadata used by the management event picker.
const botAISelect = `SELECT b.id,b.account_id,COALESCE(b.device_id,'00000000-0000-0000-0000-000000000000'::uuid) AS device_id,
	ARRAY(SELECT l.device_id FROM bot_ai_lines l WHERE l.account_id=b.account_id AND l.bot_id=b.id
	  ORDER BY (l.device_id=b.device_id) DESC,l.device_id),
	ARRAY(SELECT k.article_id FROM bot_ai_knowledge k WHERE k.account_id=b.account_id AND k.bot_id=b.id ORDER BY k.article_id),
	b.personality,b.enabled,b.name,b.instructions,b.tone,b.followup_minutes,b.followup_start,b.followup_end,b.followup_message,b.timezone,
	COALESCE((SELECT jsonb_agg(jsonb_build_object('event_id',l.event_id,'can_register',l.can_register) ORDER BY l.event_id)
	FROM bot_ai_events l WHERE l.account_id=b.account_id AND l.bot_id=b.id),'[]'::jsonb) AS events,b.updated_at,b.created_at
	FROM bot_ai_configs b WHERE b.account_id=$1`

func readBotAIConfig(row pgx.Row) (*botAIConfig, error) {
	var b botAIConfig
	err := row.Scan(&b.ID, &b.AccountID, &b.DeviceID, &b.DeviceIDs, &b.KnowledgeIDs, &b.Personality, &b.Enabled, &b.Name, &b.Instructions, &b.Tone, &b.FollowupMinutes,
		&b.FollowupStart, &b.FollowupEnd, &b.FollowupMessage, &b.Timezone, &b.Events, &b.UpdatedAt, &b.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func (s *Server) getBotAIConfig(ctx context.Context, accountID, botID uuid.UUID) (*botAIConfig, error) {
	return readBotAIConfig(s.repos.DB().QueryRow(ctx, botAISelect+" AND b.id=$2", accountID, botID))
}
func (s *Server) getActiveBotAIConfig(ctx context.Context, accountID, deviceID uuid.UUID) (*botAIConfig, error) {
	return readBotAIConfig(s.repos.DB().QueryRow(ctx, botAISelect+` AND b.enabled AND EXISTS (
	 SELECT FROM bot_ai_lines l JOIN devices d ON d.account_id=l.account_id AND d.id=l.device_id
	 WHERE l.account_id=b.account_id AND l.bot_id=b.id AND l.device_id=$2 AND d.provider='whatsapp_web')`, accountID, deviceID))
}

func (b *botAIConfig) hasDevice(id uuid.UUID) bool {
	return id != uuid.Nil && slices.Contains(b.DeviceIDs, id)
}

func validBotSelection(ids []uuid.UUID) bool {
	seen := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		if id == uuid.Nil || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func (b *botAIConfig) validate() string {
	// An explicit [] releases all lines, even if an old primary is present.
	if b.DeviceIDs == nil && b.DeviceID != uuid.Nil {
		b.DeviceIDs = []uuid.UUID{b.DeviceID}
	}
	if !validBotSelection(b.DeviceIDs) {
		return "Revisa la selección de líneas de WhatsApp."
	}
	b.DeviceID = uuid.Nil
	if len(b.DeviceIDs) > 0 {
		b.DeviceID = b.DeviceIDs[0]
	}
	if len(b.KnowledgeIDs) > 50 || !validBotSelection(b.KnowledgeIDs) {
		return "Selecciona hasta 50 artículos distintos para el bot."
	}
	if msg := b.Personality.validate(); msg != "" {
		return msg
	}
	b.Name = strings.TrimSpace(b.Name)
	b.Instructions = strings.TrimSpace(b.Instructions)
	b.FollowupMessage = strings.TrimSpace(b.FollowupMessage)
	if b.Name == "" || utf8.RuneCountInString(b.Name) > 80 {
		return "Escribe un nombre de hasta 80 caracteres."
	}
	if utf8.RuneCountInString(b.Instructions) > 4000 || utf8.RuneCountInString(b.FollowupMessage) > 600 {
		return "Revisa la extensión de las instrucciones y el mensaje de seguimiento."
	}
	switch b.Tone {
	case "cercano", "formal", "directo":
	default:
		return "Elige un tono para el bot."
	}
	if b.FollowupMinutes < 0 || b.FollowupMinutes > 1440 || (b.FollowupMinutes > 0 && (b.FollowupMinutes < 5 || b.FollowupMessage == "")) {
		return "Indica el mensaje y una espera de 5 minutos a 24 horas."
	}
	if b.FollowupStart < 0 || b.FollowupEnd > 24 || b.FollowupStart >= b.FollowupEnd {
		return "La hora final debe ser posterior a la inicial."
	}
	if _, err := time.LoadLocation(b.Timezone); err != nil || b.Timezone == "" || b.Timezone == "Local" {
		return "Selecciona una zona horaria válida."
	}
	if len(b.Events) > 50 {
		return "Puedes vincular hasta 50 eventos por bot."
	}
	seen := make(map[uuid.UUID]bool, len(b.Events))
	for _, link := range b.Events {
		if seen[link.EventID] || link.EventID == uuid.Nil {
			return "Revisa la selección de eventos."
		}
		seen[link.EventID] = true
	}
	return ""
}

func botConfigError(c *fiber.Ctx, status int, msg string) error {
	return c.Status(status).JSON(fiber.Map{"success": false, "error": msg})
}

func botConfigDBError(c *fiber.Ctx, err error) error {
	var pgErr *pgconn.PgError
	if errors.Is(err, pgx.ErrNoRows) {
		return botConfigError(c, 404, "No se encontró el bot en esta cuenta.")
	}
	if errors.As(err, &pgErr) {
		if pgErr.Code == "23505" && (pgErr.ConstraintName == "bot_ai_one_active_per_line" || pgErr.ConstraintName == "bot_ai_one_per_line") {
			return botConfigError(c, 409, "Una de las líneas ya está asignada a otro bot. Desvincúlala de ese bot para usarla aquí.")
		}
		if pgErr.Code == "23503" {
			return botConfigError(c, 409, "Una línea, un evento o un artículo ya no está disponible en esta cuenta.")
		}
		log.Printf("[bots] configuration query failed code=%s", pgErr.Code)
	} else {
		log.Printf("[bots] configuration failed: %T", err)
	}
	return botConfigError(c, 500, "No se pudo completar la operación del bot. Vuelve a intentarlo.")
}

type botAILine struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Phone    string    `json:"phone"`
	Provider string    `json:"provider"`
	Ready    bool      `json:"ready"`
	BotID    string    `json:"bot_id"`
}

const botAILineReady = `COALESCE(status='connected' AND receive_messages AND delete_operation_id IS NULL AND
	provider='whatsapp_web',false)`

func (s *Server) handleListAIBots(c *fiber.Ctx) error {
	account := c.Locals("account_id").(uuid.UUID)
	db := s.repos.DB()
	rows, err := db.Query(c.Context(), botAISelect+" ORDER BY b.created_at DESC,b.id", account)
	if err != nil {
		return botConfigDBError(c, err)
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*botAIConfig, error) { return readBotAIConfig(row) })
	if err != nil {
		return botConfigDBError(c, err)
	}
	rows, err = db.Query(c.Context(), `SELECT id,COALESCE(name,''),COALESCE(phone,''),provider,`+botAILineReady+`,
		COALESCE((SELECT l.bot_id::text FROM bot_ai_lines l WHERE l.account_id=d.account_id AND l.device_id=d.id),'')
		FROM devices d WHERE account_id=$1 AND provider='whatsapp_web' AND delete_operation_id IS NULL ORDER BY name,id`, account)
	if err != nil {
		return botConfigDBError(c, err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowToStructByPos[botAILine])
	if err != nil {
		return botConfigDBError(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "bots": list, "lines": lines, "account_id": account})
}

type botAIEventChoice struct {
	ID               uuid.UUID  `json:"id"`
	Name             string     `json:"name"`
	Status           string     `json:"status"`
	Enabled          bool       `json:"enabled"`
	RegistrationOpen bool       `json:"registration_open"`
	Schedule         string     `json:"schedule_mode"`
	Date             *time.Time `json:"date"`
	SessionCount     int        `json:"session_count"`
	Timezone         string     `json:"timezone"`
}

// Explicit ids recover selected grants outside of the current search page.
func (s *Server) handleAIEventPicker(c *fiber.Ctx) error {
	ids := []uuid.UUID{}
	if raw := c.Query("ids"); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			id, err := uuid.Parse(part)
			if err != nil || len(ids) >= 50 {
				return botConfigError(c, 400, "Selección no válida.")
			}
			ids = append(ids, id)
		}
	}
	offset := c.QueryInt("offset", 0)
	q := strings.TrimSpace(c.Query("q"))
	if offset < 0 || len(q) > 512 {
		return botConfigError(c, 400, "Revisa la búsqueda.")
	}
	const size = 20
	limit := size + 1
	if len(ids) > 0 {
		limit = 50
	}
	rows, err := s.repos.DB().Query(c.Context(), `SELECT e.id, e.name, e.status, COALESCE(p.enabled,false),
		COALESCE(p.registration_open,false), COALESCE(p.schedule_mode,'legacy'),
		CASE WHEN p.schedule_mode IS NULL OR p.schedule_mode='legacy' THEN e.event_date
		ELSE (p.sessions->0->>'starts_at')::timestamptz END,
		COALESCE(jsonb_array_length(p.sessions),0), COALESCE(p.timezone,'America/Lima')
		FROM events e LEFT JOIN event_bot_profiles p ON e.id=p.event_id AND e.account_id=p.account_id
		WHERE e.account_id=$1 AND ((cardinality($2::uuid[])>0 AND e.id=ANY($2::uuid[])) OR
		(cardinality($2::uuid[])=0 AND e.status IN ('active','draft') AND strpos(lower(e.name),lower($3::text))>0))
		ORDER BY (e.status='active') DESC,COALESCE(p.enabled,false) DESC,lower(e.name),e.id LIMIT $4 OFFSET $5`,
		c.Locals("account_id").(uuid.UUID), ids, q, limit, offset)
	if err != nil {
		return botConfigDBError(c, err)
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[botAIEventChoice])
	if err != nil {
		return botConfigDBError(c, err)
	}
	more := len(ids) == 0 && len(items) > size
	if more {
		items = items[:size]
	}
	return c.JSON(fiber.Map{"success": true, "events": items, "more": more})
}

func (s *Server) handleSaveAIBot(c *fiber.Ctx) error {
	var b botAIConfig
	account := c.Locals("account_id").(uuid.UUID)
	if err := c.BodyParser(&b); err != nil || b.AccountID != account {
		return botConfigError(c, 400, "Revisa la cuenta y los datos del bot.")
	}
	if msg := b.validate(); msg != "" {
		return botConfigError(c, 400, msg)
	}
	ctx := c.Context()
	tx, err := s.repos.DB().Begin(ctx)
	if err != nil {
		return botConfigDBError(c, err)
	}
	defer tx.Rollback(ctx)
	var device *uuid.UUID
	if b.DeviceID != uuid.Nil {
		device = &b.DeviceID
		var matched int
		err = tx.QueryRow(ctx, `SELECT COUNT(*) FROM (
		 SELECT id FROM devices WHERE account_id=$1 AND id=ANY($2::uuid[]) AND provider='whatsapp_web'
		 AND delete_operation_id IS NULL ORDER BY id FOR SHARE) d`, account, b.DeviceIDs).Scan(&matched)
		if err != nil {
			return botConfigDBError(c, err)
		}
		if matched != len(b.DeviceIDs) {
			return botConfigError(c, 400, "Selecciona líneas de WhatsApp Web disponibles en esta cuenta.")
		}
	}
	// A save never authorizes a new line. Activation is a distinct operation
	// using the version actually reviewed by the operator.
	if c.Params("id") == "" {
		err = tx.QueryRow(ctx, `INSERT INTO bot_ai_configs(account_id,device_id,name,instructions,tone,followup_minutes,followup_start,followup_end,followup_message,timezone,personality)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`, account, device, b.Name, b.Instructions, b.Tone, b.FollowupMinutes, b.FollowupStart, b.FollowupEnd, b.FollowupMessage, b.Timezone, b.Personality).Scan(&b.ID)
	} else {
		id, parseErr := uuid.Parse(c.Params("id"))
		if parseErr != nil || b.ID != id {
			return botConfigError(c, 400, "Revisa el bot seleccionado.")
		}
		err = tx.QueryRow(ctx, `UPDATE bot_ai_configs b SET device_id=$2,name=$3,instructions=$4,tone=$5,followup_minutes=$6,followup_start=$7,
			followup_end=$8,followup_message=$9,timezone=$10,personality=$11,updated_at=clock_timestamp()
			WHERE account_id=$1 AND id=$12 AND updated_at=$13 AND (NOT enabled OR
			 ARRAY(SELECT l.device_id FROM bot_ai_lines l WHERE l.account_id=b.account_id AND l.bot_id=b.id ORDER BY l.device_id)
			 =ARRAY(SELECT id FROM unnest($14::uuid[]) AS ids(id) ORDER BY id)) RETURNING id`,
			account, device, b.Name, b.Instructions, b.Tone, b.FollowupMinutes, b.FollowupStart, b.FollowupEnd, b.FollowupMessage, b.Timezone, b.Personality, id, b.UpdatedAt, b.DeviceIDs).Scan(&b.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return botConfigError(c, 409, "Actualiza la página o pausa el bot antes de cambiar sus líneas.")
		}
	}
	if err != nil {
		return botConfigDBError(c, err)
	}
	if _, err = tx.Exec(ctx, `DELETE FROM bot_ai_lines WHERE account_id=$1 AND bot_id=$2
	 AND NOT (device_id=ANY(COALESCE($3::uuid[],'{}'::uuid[])))`, account, b.ID, b.DeviceIDs); err != nil {
		return botConfigDBError(c, err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO bot_ai_lines(account_id,bot_id,device_id)
	 SELECT $1,$2,id FROM unnest($3::uuid[]) AS ids(id) ORDER BY id
	 ON CONFLICT(account_id,bot_id,device_id) DO NOTHING`, account, b.ID, b.DeviceIDs); err != nil {
		return botConfigDBError(c, err)
	}
	if _, err = tx.Exec(ctx, "DELETE FROM bot_ai_knowledge WHERE account_id=$1 AND bot_id=$2", account, b.ID); err != nil {
		return botConfigDBError(c, err)
	}
	grants, err := tx.Exec(ctx, `INSERT INTO bot_ai_knowledge(account_id,bot_id,article_id)
	 SELECT account_id,$2,id FROM bot_ai_articles WHERE account_id=$1 AND id=ANY($3::uuid[])`, account, b.ID, b.KnowledgeIDs)
	if err != nil {
		return botConfigDBError(c, err)
	}
	if grants.RowsAffected() != int64(len(b.KnowledgeIDs)) {
		return botConfigError(c, 400, "Uno de los artículos ya no está disponible en esta cuenta.")
	}
	if _, err = tx.Exec(ctx, "DELETE FROM bot_ai_events WHERE account_id=$1 AND bot_id=$2", account, b.ID); err != nil {
		return botConfigDBError(c, err)
	}
	if len(b.Events) > 0 {
		ids := make([]uuid.UUID, len(b.Events))
		register := make([]bool, len(ids))
		for i, link := range b.Events {
			ids[i] = link.EventID
			register[i] = link.CanRegister
		}
		tag, err := tx.Exec(ctx, `INSERT INTO bot_ai_events(account_id,bot_id,event_id,can_register)
			SELECT e.account_id,$2,e.id,l.allowed FROM unnest($3::uuid[], $4::bool[]) AS l(id,allowed)
			JOIN events e ON e.id=l.id AND e.account_id=$1`, account, b.ID, ids, register)
		if err != nil {
			return botConfigDBError(c, err)
		}
		if tag.RowsAffected() != int64(len(ids)) {
			return botConfigError(c, 400, "Uno de los eventos ya no está disponible en esta cuenta.")
		}
	}
	return finishBotConfig(c, tx, account, b.ID)
}

func (s *Server) handleAIBotState(c *fiber.Ctx) error {
	account := c.Locals("account_id").(uuid.UUID)
	id, err := uuid.Parse(c.Params("id"))
	var req struct {
		Enabled   *bool     `json:"enabled"`
		UpdatedAt time.Time `json:"updated_at"`
	}
	if err != nil || c.BodyParser(&req) != nil || req.Enabled == nil || req.UpdatedAt.IsZero() {
		return botConfigError(c, 400, "Revisa la versión del bot.")
	}
	ctx := c.Context()
	if *req.Enabled {
		ok, err := s.botAIProviderReady(ctx, account)
		if err != nil {
			return botConfigDBError(c, err)
		}
		if !ok {
			return botConfigError(c, 409, "Conecta la IA de la cuenta antes de activar el bot.")
		}
	}
	tx, err := s.repos.DB().Begin(ctx)
	if err != nil {
		return botConfigDBError(c, err)
	}
	defer tx.Rollback(ctx)
	if *req.Enabled {
		var allowed bool
		err = tx.QueryRow(ctx, "SELECT enabled FROM bot_ai_providers WHERE account_id=$1 FOR SHARE", account).Scan(&allowed)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return botConfigDBError(c, err)
		}
		if !allowed {
			return botConfigError(c, 409, "Se desactivó la conexión. Vuelve a conectar la IA.")
		}
	}
	b, err := readBotAIConfig(tx.QueryRow(ctx, botAISelect+" AND b.id=$2 FOR UPDATE OF b", account, id))
	if err != nil {
		return botConfigDBError(c, err)
	}
	if !b.UpdatedAt.Equal(req.UpdatedAt) {
		return botConfigError(c, 409, "El bot cambió. Actualiza para revisar la última versión.")
	}
	if *req.Enabled {
		var ready int
		err = tx.QueryRow(ctx, `SELECT COUNT(*) FROM devices WHERE account_id=$1 AND id=ANY($2::uuid[]) AND `+botAILineReady, account, b.DeviceIDs).Scan(&ready)
		if err != nil {
			return botConfigDBError(c, err)
		}
		if ready == 0 || ready != len(b.DeviceIDs) {
			return botConfigError(c, 409, "Selecciona al menos una línea de WhatsApp Web y comprueba que todas estén conectadas y reciban mensajes.")
		}
	}
	if _, err = tx.Exec(ctx, "UPDATE bot_ai_configs SET enabled=$3,updated_at=clock_timestamp() WHERE account_id=$1 AND id=$2", account, id, *req.Enabled); err != nil {
		return botConfigDBError(c, err)
	}
	return finishBotConfig(c, tx, account, id)
}

func finishBotConfig(c *fiber.Ctx, tx pgx.Tx, account, id uuid.UUID) error {
	ctx := c.Context()
	// Existing human pauses survive a change of configuration. Pending
	// consent or reminders must never be reinterpreted with new permissions.
	if _, err := tx.Exec(ctx, `UPDATE bot_ai_sessions SET followup_at=NULL,memory='{}'::jsonb
		WHERE account_id=$1 AND bot_id=$2 AND (followup_at IS NOT NULL OR memory<>'{}'::jsonb)`, account, id); err != nil {
		return botConfigDBError(c, err)
	}
	b, err := readBotAIConfig(tx.QueryRow(ctx, botAISelect+" AND b.id=$2", account, id))
	if err != nil {
		return botConfigDBError(c, err)
	}
	if err = tx.Commit(ctx); err != nil {
		return botConfigDBError(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "bot": b})
}
