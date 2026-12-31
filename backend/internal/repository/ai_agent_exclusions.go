package repository

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

const AIAgentExclusionLimit = 500

var (
	ErrAIExclusionInput   = errors.New("Revisa los números, incluye el código de país y confirma la acción.")
	ErrAIExclusionChanged = errors.New("Las excepciones cambiaron. Revisa la lista actualizada antes de continuar.")
	ErrAIExclusionLimit   = errors.New("Cada agente admite hasta 500 números excluidos.")
	aiExclusionFormat     = regexp.MustCompile(`^[+]?(?:[0-9]+|[(][0-9]+[)])(?:[-. ]*(?:[0-9]+|[(][0-9]+[)]))*$`)
	aiExclusionSeparators = strings.NewReplacer(" ", "", "(", "", ")", "", "-", "", ".", "")
)

type AIExclusionCommand struct {
	Action    string   `json:"action"`
	Phones    []string `json:"phones"`
	Confirmed bool     `json:"confirmed"`
	Version   string   `json:"version"`
}

type AIExclusions struct {
	Phones  []string `json:"phones"`
	Version string   `json:"version"`
}

// Never infer a country, accept an extension or turn arbitrary input into
// a phone by stripping all non-digits. Match the verified PN, never a LID.
func (c AIExclusionCommand) normalizedPhones() ([]string, error) {
	if c.Action == "view" && len(c.Phones) == 0 && !c.Confirmed && c.Version == "" {
		return nil, nil
	}
	if (c.Action != "add" && c.Action != "remove") || !c.Confirmed || len(c.Version) != 64 ||
		len(c.Phones) == 0 || len(c.Phones) > AIAgentExclusionLimit {
		return nil, ErrAIExclusionInput
	}
	result := make([]string, 0, len(c.Phones))
	seen := map[string]bool{}
	for _, input := range c.Phones {
		phone := strings.ReplaceAll(strings.TrimSpace(input), "\u00a0", " ")
		if len(phone) > 48 || !aiExclusionFormat.MatchString(phone) {
			return nil, ErrAIExclusionInput
		}
		phone = aiExclusionSeparators.Replace(phone)
		if strings.HasPrefix(phone, "+") {
			phone = phone[1:]
		} else {
			phone = strings.TrimPrefix(phone, "00")
		}
		if !domain.ValidAIBotPhone(phone) || seen[phone] {
			return nil, ErrAIExclusionInput
		}
		seen[phone] = true
		result = append(result, phone)
	}
	return result, nil
}

const aiExclusionsSQL = `SELECT coalesce(b.exclusion_version::text,''),
    ARRAY(SELECT e.phone FROM ai_agent_exclusions e
        WHERE e.account_id=b.account_id AND e.bot_id=b.id AND e.blocked ORDER BY e.phone)
    FROM ai_bots b WHERE b.account_id=$1 AND b.id=$2
      AND EXISTS (` + aiBotAdminSQL + ` AND ua.account_id=b.account_id AND ua.user_id=$3)`

func (r *BotRepository) AIAgentExclusions(ctx context.Context, actor AIBotActor, bot uuid.UUID, cmd AIExclusionCommand) (AIExclusions, error) {
	phones, err := cmd.normalizedPhones()
	if err != nil {
		return AIExclusions{}, err
	}
	var result AIExclusions
	read := func(row pgx.Row) error {
		var revision string
		err := row.Scan(&revision, &result.Phones)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrAIBotConflict
		}
		if err != nil {
			return err
		}
		result.Version = aiDigest([]byte(actor.Account.String() + ":" + bot.String() + ":" + revision))
		return nil
	}
	if cmd.Action == "view" {
		err = read(r.db.QueryRow(ctx, aiExclusionsSQL, actor.Account, bot, actor.User))
	} else {
		// The same short transaction serializes permissions, publication,
		// model reservations and the final provider-send decision.
		err = r.aiWrite(ctx, actor, func(tx pgx.Tx) error {
			if err := read(tx.QueryRow(ctx, aiExclusionsSQL, actor.Account, bot, actor.User)); err != nil {
				return err
			}
			if cmd.Version != result.Version {
				return ErrAIExclusionChanged
			}
			add := cmd.Action == "add"
			for _, phone := range phones {
				if slices.Contains(result.Phones, phone) == add {
					return ErrAIExclusionChanged
				}
			}
			if add && len(result.Phones)+len(phones) > AIAgentExclusionLimit {
				return ErrAIExclusionLimit
			}
			if _, err := tx.Exec(ctx, `INSERT INTO ai_agent_exclusions(account_id,bot_id,phone,blocked)
                SELECT $1,$2,number,$4 FROM unnest($3::text[]) number
                ON CONFLICT(account_id,bot_id,phone) DO UPDATE
                SET blocked=excluded.blocked,changed_at=clock_timestamp()`, actor.Account, bot, phones, add); err != nil {
				return err
			}
			// A removed exclusion permits only new exchanges. Invalidate the
			// schedule itself, even after the short-lived exclusion marker is
			// swept. Apply the same conservative rule for unverified LIDs.
			if add {
				if _, err := tx.Exec(ctx, `UPDATE ai_agent_followups f
                SET due_at=NULL,worker_id=NULL,reason='changed',updated_at=now(),version=gen_random_uuid()
                FROM ai_bot_publications p, chats c
                WHERE f.account_id=$1 AND p.account_id=f.account_id AND p.id=f.publication_id AND p.bot_id=$2
                  AND c.account_id=f.account_id AND c.id=f.chat_id
                  AND (f.due_at IS NOT NULL OR f.worker_id IS NOT NULL OR f.reason='permission')
                  AND (c.jid LIKE '%@lid' OR c.jid IN (SELECT n||'@s.whatsapp.net' FROM unnest($3::text[]) n))`, actor.Account, bot, phones); err != nil {
					return err
				}
			}
			if err := aiChanged(tx.Exec(ctx, `UPDATE ai_bots SET exclusion_version=gen_random_uuid() WHERE account_id=$1 AND id=$2`, actor.Account, bot)); err != nil {
				return err
			}
			return read(tx.QueryRow(ctx, aiExclusionsSQL, actor.Account, bot, actor.User))
		})
	}
	if err != nil {
		return AIExclusions{}, err
	}
	return result, nil
}

// The worker may have waited for a device or for the model. Check the
// original job again at each boundary, including an add followed by removal.
// The final physical send and every signal still use aiBotDeliverySQL.
func (r *BotRepository) CheckAIExclusion(ctx context.Context, j *AIDelivery) error {
	return r.checkAIExclusion(ctx, j, false)
}

// Receipts are asynchronous. A quick local notice can enter the sending
// phase before its read signals, but a new exclusion still stops the burst.
func (r *BotRepository) CheckAISignalExclusion(ctx context.Context, j *AIDelivery) error {
	return r.checkAIExclusion(ctx, j, true)
}

func (r *BotRepository) checkAIExclusion(ctx context.Context, j *AIDelivery, signal bool) error {
	var ok bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS (
        SELECT FROM ai_bot_runs r
        JOIN ai_bot_publications p ON p.account_id=r.account_id AND p.id=r.publication_id AND p.bot_id=r.bot_id AND p.active
        JOIN chats c ON c.account_id=r.account_id AND c.id=r.chat_id AND c.jid=$5 AND c.binding_revision=r.binding_revision AND c.contact_id=r.contact_id
        JOIN messages m ON m.account_id=r.account_id AND m.chat_id=c.id AND m.id=r.incoming_id AND m.from_jid=c.jid
        WHERE r.account_id=$1 AND r.id=$2 AND r.bot_id=$3 AND r.chat_id=$4
          AND (r.state='generating' OR ($6::boolean AND r.state='sending'))
          AND `+aiExclusionAllowsSQL+`)`, j.Run.Account, j.Run.ID, j.Bot, j.Chat, j.JID, signal).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return ErrAIBotConflict
	}
	return nil
}

const aiExclusionAllowsSQL = `NOT EXISTS (
    SELECT 1 FROM ai_agent_exclusions x
    WHERE x.account_id=p.account_id AND x.bot_id=p.bot_id AND (c.jid=x.phone||'@s.whatsapp.net' OR c.jid LIKE '%@lid')
      AND (x.blocked OR m.timestamp<=x.changed_at OR m.created_at<=x.changed_at))`

func (r *BotRepository) sweepAIExclusions(ctx context.Context) error {
	// Longer than the queue (5 min), confirmation (15 min) and recent
	// context (30 min). Never expire a currently excluded number.
	_, err := r.db.Exec(ctx, `WITH expired AS (
        SELECT account_id,bot_id,phone FROM ai_agent_exclusions WHERE NOT blocked AND changed_at<now()-interval '1 hour'
        ORDER BY changed_at LIMIT 500 FOR UPDATE SKIP LOCKED
    ) DELETE FROM ai_agent_exclusions e USING expired x
      WHERE e.account_id=x.account_id AND e.bot_id=x.bot_id AND e.phone=x.phone AND NOT e.blocked`)
	return err
}
