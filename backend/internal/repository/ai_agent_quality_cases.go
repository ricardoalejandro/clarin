package repository

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"golang.org/x/text/unicode/norm"
)

const AIQualityLimit = 30

var (
	ErrAIQualityInput     = errors.New("Escribe una pregunta de hasta 600 caracteres y elige el resultado esperado.")
	ErrAIQualityPrivate   = errors.New("Usa una pregunta ficticia sin teléfonos, correos ni claves.")
	ErrAIQualityDuplicate = errors.New("Esta pregunta ya está guardada en el agente.")
	ErrAIQualityFull      = errors.New("Cada agente admite hasta 30 casos. Elimina uno antes de añadir otro.")
	ErrAIQualityChanged   = errors.New("El agente o el caso ya no está disponible. Actualiza la lista.")

	// Guard against accidental pastes. Do not treat discussions of public
	// policies, account recovery or instructions as secrets.
	aiQualityPrivate = regexp.MustCompile(`(?i)[\pL\pN._%+-]+@[\pL\pN.-]+|(?:\d[-().]*){8,}\d|\d{8}|\+(?:\d[-().]*){6,}\d` +
		`|(?:contrase[nñ]a|password|clave|token|secret|api[_ -]?key)[:=]\S+` +
		`|Bearer[a-z0-9_./+-]{14,}|eyJ[\w-]{5,}\.[\w-]+\.[\w-]+|-----BEGIN[A-Z]*PRIVATEKEY-----`)
)

type AIQualityInput struct {
	Question string `json:"question"`
	Expected string `json:"expected"`
}

func (in *AIQualityInput) normalize() error {
	switch in.Expected {
	case "answer", "clarify", "offer", "off_topic", "privacy", "image":
	default:
		return ErrAIQualityInput
	}
	question, err := NormalizeAIQualityQuestion(in.Question)
	if err == nil {
		in.Question = question
	}
	return err
}

// NormalizeAIQualityQuestion applies the same checks when saving a synthetic
// question and replaying it in the private comparison.
func NormalizeAIQualityQuestion(raw string) (string, error) {
	question := norm.NFC.String(strings.TrimSpace(raw))
	if question == "" || utf8.RuneCountInString(question) > 600 {
		return "", ErrAIQualityInput
	}
	// Screen a compact copy as well, so a wrapped credential cannot be
	// saved. Keep the authored wording and line breaks in the stored case.
	compact := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, norm.NFKC.String(question))
	if compact == "" || !domain.SafeAIBotText(question, 600) || !domain.SafeAIBotText(compact, 600) || aiQualityPrivate.MatchString(compact) {
		return "", ErrAIQualityPrivate
	}
	return question, nil
}

// A single account- and role-scoped query distinguishes an empty collection
// from an unavailable agent without exposing any other account's data.
const aiQualityCasesSQL = `SELECT COALESCE((
    SELECT jsonb_agg(c ORDER BY c.created_at DESC, c.id DESC) FROM (
        SELECT id,question,expected,created_at FROM ai_agent_quality_cases
        WHERE account_id=b.account_id AND bot_id=b.id ORDER BY created_at DESC,id DESC LIMIT $4
    ) c), '[]'::jsonb)
    FROM ai_bots b WHERE b.account_id=$1 AND b.id=$2
      AND EXISTS (` + aiBotAdminSQL + ` AND ua.account_id=b.account_id AND ua.user_id=$3)`

func scanAIQualityCases(row pgx.Row) ([]domain.AIQualityCase, error) {
	var cases []domain.AIQualityCase
	err := row.Scan(&cases)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrAIQualityChanged
	}
	return cases, err
}

func (r *BotRepository) AIQualityCases(ctx context.Context, actor AIBotActor, bot uuid.UUID) ([]domain.AIQualityCase, error) {
	return scanAIQualityCases(r.db.QueryRow(ctx, aiQualityCasesSQL, actor.Account, bot, actor.User, AIQualityLimit))
}

func (r *BotRepository) AddAIQualityCase(ctx context.Context, actor AIBotActor, bot uuid.UUID, in AIQualityInput) ([]domain.AIQualityCase, error) {
	if err := in.normalize(); err != nil {
		return nil, err
	}
	var cases []domain.AIQualityCase
	// Serialize the cap with other edits and agent removal under the existing
	// admin lock. Neither saving nor deleting a case spends an AI request.
	err := r.aiWrite(ctx, actor, func(tx pgx.Tx) error {
		previous, err := scanAIQualityCases(tx.QueryRow(ctx, aiQualityCasesSQL, actor.Account, bot, actor.User, AIQualityLimit))
		if err != nil {
			return err
		}
		// Database case folding depends on the database locale. Also cover
		// Unicode case pairs and spaces in installations using the C locale.
		key := strings.Join(strings.Fields(in.Question), " ")
		for _, existing := range previous {
			if strings.EqualFold(key, strings.Join(strings.Fields(existing.Question), " ")) {
				return ErrAIQualityDuplicate
			}
		}
		if len(previous) >= AIQualityLimit {
			return ErrAIQualityFull
		}
		tag, err := tx.Exec(ctx, `INSERT INTO ai_agent_quality_cases(account_id,bot_id,question,expected)
            VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, actor.Account, bot, in.Question, in.Expected)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrAIQualityDuplicate
		}
		cases, err = scanAIQualityCases(tx.QueryRow(ctx, aiQualityCasesSQL, actor.Account, bot, actor.User, AIQualityLimit))
		return err
	})
	if err != nil {
		return nil, err
	}
	return cases, nil
}

func (r *BotRepository) RemoveAIQualityCase(ctx context.Context, actor AIBotActor, bot, id uuid.UUID) ([]domain.AIQualityCase, error) {
	var cases []domain.AIQualityCase
	err := r.aiWrite(ctx, actor, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM ai_agent_quality_cases WHERE account_id=$1 AND bot_id=$2 AND id=$3`, actor.Account, bot, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrAIQualityChanged
		}
		cases, err = scanAIQualityCases(tx.QueryRow(ctx, aiQualityCasesSQL, actor.Account, bot, actor.User, AIQualityLimit))
		return err
	})
	if err != nil {
		return nil, err
	}
	return cases, nil
}
