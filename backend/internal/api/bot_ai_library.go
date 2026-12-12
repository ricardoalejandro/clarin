package api

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type botAIPersonality struct {
	History bool   `json:"history"`
	Avatar  string `json:"avatar"`
	Length  string `json:"length"`
	Emoji   string `json:"emoji"`
	Topics  string `json:"topics"`
}

func (p *botAIPersonality) validate() string {
	p.Topics = strings.TrimSpace(p.Topics)
	if utf8.RuneCountInString(p.Topics) > 600 {
		return "Los temas de atención deben ocupar hasta 600 caracteres."
	}
	switch p.Length {
	case "", "short", "balanced", "detailed":
	default:
		return "Elige la extensión de las respuestas."
	}
	switch p.Avatar {
	case "", "bot", "sun", "sparkles", "leaf", "heart", "moon":
	default:
		return "Selecciona un avatar de la lista."
	}
	switch p.Emoji {
	case "", "none", "few", "often":
	default:
		return "Selecciona cómo usar emojis."
	}
	return ""
}

func (p botAIPersonality) instructions() string {
	length := map[string]string{"short": "Una o dos frases.", "detailed": "Ofrece detalles concretos en párrafos cortos."}[p.Length]
	if length == "" {
		length = "Responde de forma concisa."
	}
	emoji := map[string]string{"none": "Sin emojis.", "often": "Puedes usar emojis amistosos cuando proceda."}[p.Emoji]
	if emoji == "" {
		emoji = "Usa emojis con moderación."
	}
	return strings.TrimSpace(length + " " + emoji + " Temas adicionales autorizados por el equipo: " + p.Topics)
}

type botAIArticle struct {
	ID        uuid.UUID `json:"id"`
	AccountID uuid.UUID `json:"account_id"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	UpdatedAt time.Time `json:"updated_at"`
	BotCount  int       `json:"bot_count"`
}

const botAIArticleList = `SELECT a.id,a.account_id,a.title,a.content,a.updated_at,
	(SELECT count(*) FROM bot_ai_knowledge k WHERE k.account_id=a.account_id AND k.article_id=a.id)
	FROM bot_ai_articles a WHERE a.account_id=$1`

func (s *Server) handleBotAILibrary(c *fiber.Ctx) error {
	c.Set("Cache-Control", "no-store")
	rows, err := s.repos.DB().Query(c.Context(), botAIArticleList+" ORDER BY lower(a.title),a.id LIMIT 100", c.Locals("account_id").(uuid.UUID))
	if err != nil {
		return botConfigDBError(c, err)
	}
	articles, err := pgx.CollectRows(rows, pgx.RowToStructByPos[botAIArticle])
	if err != nil {
		return botConfigDBError(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "articles": articles})
}

func (s *Server) handleBotAIArticle(c *fiber.Ctx) error {
	c.Set("Cache-Control", "no-store")
	ctx, account := c.Context(), c.Locals("account_id").(uuid.UUID)
	var a botAIArticle
	if c.BodyParser(&a) != nil || a.AccountID != account {
		return botConfigError(c, 400, "Revisa la cuenta y el artículo.")
	}
	create, remove := c.Method() == "POST", c.Method() == "DELETE"
	a.Title, a.Content = strings.TrimSpace(a.Title), strings.TrimSpace(a.Content)
	if !remove && (a.Title == "" || a.Content == "" || utf8.RuneCountInString(a.Title) > 120 || utf8.RuneCountInString(a.Content) > 12000 || strings.ContainsRune(a.Title+a.Content, 0)) {
		return botConfigError(c, 400, "Añade un título de hasta 120 caracteres y un contenido de hasta 12 000.")
	}
	if !create {
		id, err := uuid.Parse(c.Params("id"))
		if err != nil || a.UpdatedAt.IsZero() {
			return botConfigError(c, 400, "Actualiza el artículo para continuar.")
		}
		a.ID = id
	}
	tx, err := s.repos.DB().Begin(ctx)
	if err != nil {
		return botConfigDBError(c, err)
	}
	defer tx.Rollback(ctx)
	if create {
		if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('bot-library:'||$1::text))`, account.String()); err != nil {
			return botConfigDBError(c, err)
		}
		err = tx.QueryRow(ctx, `INSERT INTO bot_ai_articles(account_id,title,content)
			SELECT $1,$2,$3 WHERE (SELECT count(*) FROM bot_ai_articles WHERE account_id=$1)<100 RETURNING id`, account, a.Title, a.Content).Scan(&a.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return botConfigError(c, 409, "La biblioteca admite hasta 100 artículos.")
		}
		if err != nil {
			return botConfigDBError(c, err)
		}
	} else {
		var id uuid.UUID
		err = tx.QueryRow(ctx, `SELECT id FROM bot_ai_articles WHERE account_id=$1 AND id=$2 AND updated_at=$3 AND (SELECT count(*) FROM bot_ai_knowledge k WHERE k.account_id=$1 AND k.article_id=$2)=$4 FOR UPDATE`, account, a.ID, a.UpdatedAt, a.BotCount).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return botConfigError(c, 409, "Este artículo cambió o se eliminó. Actualiza la biblioteca.")
		}
		if err != nil {
			return botConfigDBError(c, err)
		}
		// Invalidate prior history, queued follow-ups and permission to dispatch
		// any answer still being generated from an older edition.
		_, err = tx.Exec(ctx, `UPDATE bot_ai_sessions s SET memory='{}'::jsonb,followup_at=NULL,config_at='epoch',updated_at=clock_timestamp()
			FROM bot_ai_knowledge k WHERE k.account_id=$1 AND k.article_id=$2
			AND s.account_id=k.account_id AND s.bot_id=k.bot_id`, account, a.ID)
		if err != nil {
			return botConfigDBError(c, err)
		}
		if remove {
			_, err = tx.Exec(ctx, "DELETE FROM bot_ai_articles WHERE account_id=$1 AND id=$2", account, a.ID)
		} else {
			_, err = tx.Exec(ctx, "UPDATE bot_ai_articles SET title=$3,content=$4,updated_at=clock_timestamp() WHERE account_id=$1 AND id=$2", account, a.ID, a.Title, a.Content)
		}
		if err != nil {
			return botConfigDBError(c, err)
		}
	}
	if !remove {
		err = tx.QueryRow(ctx, botAIArticleList+" AND a.id=$2", account, a.ID).Scan(&a.ID, &a.AccountID, &a.Title, &a.Content, &a.UpdatedAt, &a.BotCount)
		if err != nil {
			return botConfigDBError(c, err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return botConfigDBError(c, err)
	}
	if remove {
		return c.JSON(fiber.Map{"success": true})
	}
	return c.JSON(fiber.Map{"success": true, "article": a})
}
