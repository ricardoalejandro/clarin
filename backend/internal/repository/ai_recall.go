package repository

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/naperu/clarin/internal/domain"
)

// Conversational recall is not replay. Only the current inbound IDs can be
// used as evidence for an effect or consent. The original three-exchange
// relay guard still starts fresh at manual resume.
const recallCandidatesSQL = `WITH current_turn AS (
    SELECT created_at,timestamp,quoted_message_id FROM messages
    WHERE account_id=$1 AND chat_id=$2 AND id=$3 AND device_id=$4 AND provider=$5
      AND ($8::boolean OR nullif(quoted_message_id,'') IS NOT NULL)
), candidates AS NOT MATERIALIZED (
    SELECT m.id, m.timestamp, m.created_at,m.is_from_me,m.body,
        coalesce(m.message_id=nullif(q.quoted_message_id,''),false) AS quoted
    FROM messages m CROSS JOIN current_turn q
    WHERE m.account_id=$1 AND m.chat_id=$2 AND m.device_id=$4 AND m.provider=$5
      AND m.created_at<q.created_at AND NOT m.ai_exclude_recall
      AND m.timestamp<date_trunc('second',q.timestamp)+interval '1 second'
      AND ($7::timestamptz IS NULL OR (m.timestamp>$7 AND m.created_at>$7))
      AND NOT coalesce(m.is_revoked,false) AND NOT coalesce(m.is_view_once,false) AND NOT coalesce(m.is_edited,false)
      AND m.mcp_hide_after IS NULL AND m.message_type='text' AND m.media_url IS NULL
      AND length(m.body) BETWEEN 1 AND 700 AND m.status IS DISTINCT FROM 'failed'
      AND NOT EXISTS (SELECT FROM whatsapp_message_aliases a WHERE a.account_id=m.account_id AND a.alias_message_id=m.id)
      AND ((m.is_from_me AND m.sender->>'origin' IN ('manual','quick_reply','whatsapp_external'))
        OR (NOT m.is_from_me AND m.from_jid=$6 AND m.sender IS NULL AND NOT EXISTS (
           SELECT FROM ai_bot_runs r WHERE r.account_id=m.account_id AND r.incoming_id=m.id
              AND (r.state<>'sent' OR r.hard_stop OR r.handoff_action<>'' OR r.handoff_reason<>'' OR r.reply_fallback<>'')))
      )
      AND NOT (m.id=ANY($10::uuid[]))
), anchors AS MATERIALIZED (
    SELECT *, CASE
        WHEN quoted THEN 0
        WHEN is_from_me AND body ~* '[0-9]{1,2}(:[0-5][0-9]| *[ap][.]? *m)' THEN 1
        WHEN is_from_me AND lower(body) LIKE ANY($9::text[]) THEN 2
        WHEN lower(body) LIKE ANY($9::text[]) THEN 3
        WHEN is_from_me THEN 4 ELSE 5 END AS focus
    FROM candidates
    WHERE quoted OR ($8::boolean AND (is_from_me OR lower(body) LIKE ANY($9::text[])))
    ORDER BY focus,timestamp DESC,created_at DESC,id DESC LIMIT 18
), focal AS (
    SELECT * FROM anchors WHERE focus<=3 ORDER BY focus,timestamp DESC,created_at DESC,id DESC LIMIT 2
), windows AS (
    SELECT *, focus*3 AS priority FROM anchors
    UNION ALL
    SELECT neighbor.*, ref.focus, ref.focus*3+1 FROM focal ref CROSS JOIN LATERAL (
        (SELECT * FROM candidates WHERE timestamp>=ref.timestamp-interval '15 minutes'
             AND (timestamp,created_at,id)<(ref.timestamp,ref.created_at,ref.id)
         ORDER BY timestamp DESC,created_at DESC,id DESC LIMIT 1)
        UNION ALL
        (SELECT * FROM candidates WHERE timestamp<=ref.timestamp+interval '15 minutes'
             AND (timestamp,created_at,id)>(ref.timestamp,ref.created_at,ref.id)
         ORDER BY timestamp,created_at,id LIMIT 1)
    ) neighbor
)
SELECT id,timestamp,is_from_me,body,quoted FROM windows
ORDER BY priority,timestamp DESC,created_at DESC,id DESC LIMIT 22`

var privateRecallData = regexp.MustCompile(`(?i)(?:[0-9][ .()-]*){7,}|[\pL0-9.+_-]+@[\pL0-9._-]+|(?:contraseña|clave|token|password|código de verificación)\s*[:=]`)

// Candidate retrieval is lexical only. No server-side intent classifier or
// extra generation is involved. Reject punctuation and SQL wildcard input.
func recallTerms(source string) []string {
	terms := []string{}
	for _, word := range strings.FieldsFunc(strings.ToLower(source), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if utf8.RuneCountInString(word) < 4 || len(word) > 64 {
			continue
		}
		pattern := "%" + word + "%"
		if !slices.Contains(terms, pattern) {
			terms = append(terms, pattern)
		}
		if len(terms) >= 6 {
			break
		}
	}
	return terms
}

// Size by bytes conservatively, with an allowance per message for the
// author, time and JSON framing. Never truncate part of a customer value.
const recallByteBudget = 2300

func (j *AIDelivery) readRecall(ctx context.Context, tx pgx.Tx) error {
	terms := recallTerms(j.Question)
	// Brief follow-ups ("¿Hora?", "¿Dónde?") can also refer to an
	// agreement made during a manual pause. A short acknowledgement alone
	// still only follows an explicit same-chat WhatsApp quote.
	extended := utf8.RuneCountInString(j.Question) > 8 || len(terms) > 1 ||
		len(terms) > 0 && strings.ContainsAny(j.Question, "¿?")
	rows, err := tx.Query(ctx, recallCandidatesSQL, j.Run.Account, j.Chat, j.IncomingIDs[0], j.Line.DeviceID, j.Line.Provider, j.JID,
		j.clearedAt, extended, terms, j.IncomingIDs)
	if err != nil {
		return err
	}
	defer rows.Close()
	remaining := recallByteBudget
	conv := &j.Profile.RuntimeConversation
	seen := map[string]bool{j.Question: true}
	for _, r := range j.History {
		seen[r.Question], seen[r.Answer] = true, true
	}
	for rows.Next() {
		var row domain.AIRecall
		var id uuid.UUID
		var staff, quoted bool
		if err = rows.Scan(&id, &row.At, &staff, &row.Body, &quoted); err != nil {
			return err
		}
		if seen[row.Body] || domain.AIHandoffReason(row.Body) != "" || privateRecallData.MatchString(row.Body) || !domain.SafeAIBotText(row.Body, 700) {
			continue
		}
		if !staff && !quoted && len(conv.History) == 0 && !extended {
			continue
		}
		row.Author = "cliente"
		if staff {
			row.Author = "equipo"
		}
		if quoted {
			row.Author += " · mensaje citado"
		}
		row.At = row.At.In(aiLima)
		encoded, err := json.Marshal(row)
		if err != nil {
			return err
		}
		if len(encoded)+2 > remaining {
			continue
		}
		remaining -= len(encoded) + 2
		conv.History = append(conv.History, row)
		j.recalled = append(j.recalled, id)
		seen[row.Body] = true
		if len(conv.History) >= 8 {
			break
		}
	}
	// Rows are ranked before selection. Keep subsequent corrections last.
	slices.SortStableFunc(conv.History, func(a, b domain.AIRecall) int { return a.At.Compare(b.At) })
	return rows.Err()
}

func (j *AIDelivery) attachRecall(ctx context.Context, tx pgx.Tx) error {
	if j.PendingOffer != uuid.Nil {
		return nil
	}
	// A slow or unavailable optional search must not poison the transaction
	// that controls sending. Fail closed on scope checks and on revalidation.
	nested, err := tx.Begin(ctx)
	if err != nil {
		return err
	}
	if _, err = nested.Exec(ctx, `SET LOCAL statement_timeout = '350ms'`); err == nil {
		err = j.readRecall(ctx, nested)
	}
	if rollbackErr := nested.Rollback(ctx); rollbackErr != nil {
		return rollbackErr
	}
	if err != nil {
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "57014" || ctx.Err() != nil {
			return err
		}
		j.Profile.RuntimeConversation.History = nil
		j.recalled = nil
		j.recallUnavailable = true
	}
	return nil
}
