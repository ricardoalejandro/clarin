package repository

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"golang.org/x/text/unicode/norm"
)

// These keys follow clarin_chat_key and the client projection. Only the keys
// enter LIKE patterns: % and _ supplied by the operator cannot act as wildcards.
func chatLetter(r rune) rune {
	switch unicode.ToLower(r) {
	case 'á':
		return 'a'
	case 'é':
		return 'e'
	case 'í':
		return 'i'
	case 'ó':
		return 'o'
	case 'ú', 'ü':
		return 'u'
	case 'ñ':
		return 'n'
	}
	if unicode.IsLetter(r) || unicode.IsDigit(r) {
		return unicode.ToLower(r)
	}
	return -1
}

func ChatSearchKey(query string) string {
	return strings.Map(chatLetter, norm.NFC.String(query))
}

// Treat consecutive digit groups as one phone; never derive phone matches
// from the numeric part of a word such as "A12".
func ChatSearchTerms(query string) (words []string, phone string) {
	var digits strings.Builder
	for _, field := range strings.Fields(query) {
		key := ChatSearchKey(field)
		if key == "" {
			continue
		}
		if strings.Trim(key, "0123456789") == "" {
			digits.WriteString(key)
		} else {
			words = append(words, "%"+key+"%")
		}
	}
	return words, digits.String()
}

const ChatContactKeySQL = `(clarin_chat_key(c.custom_name) || ' ' || clarin_chat_key(c.name) || ' ' ||
    clarin_chat_key(c.last_name) || ' ' || clarin_chat_key(c.short_name) || ' ' ||
    clarin_chat_key(c.push_name) || ' ' || clarin_chat_key(c.company))`

func chatNamePredicate(query string, start int) (string, []any) {
	words, phone := ChatSearchTerms(query)
	if phone != "" {
		words = append(words, "%"+phone+"%")
	}
	if len(words) == 0 {
		return " AND FALSE", nil
	}
	var clauses strings.Builder
	args := make([]any, 0, len(words))
	for i, word := range words {
		param := fmt.Sprintf("$%d", start+i)
		clauses.WriteString(` AND (clarin_chat_key(c.name) LIKE ` + param + `
            OR c.id IN (SELECT g.chat_id FROM chat_groups g WHERE g.account_id=$1 AND clarin_chat_key(g.subject) LIKE ` + param + `)
            OR c.contact_id IN (SELECT c.id FROM contacts c WHERE c.account_id=$1 AND ` + ChatContactKeySQL + ` LIKE ` + param + `)`)
		if phone != "" && i == len(words)-1 {
			clauses.WriteString(` OR (c.jid LIKE '%@s.whatsapp.net' AND
                (split_part(c.jid,'@',1) LIKE ` + param + ` OR c.contact_id IN
                (SELECT t.id FROM contacts t WHERE t.account_id=$1 AND clarin_chat_key(t.phone) LIKE ` + param + `)))
                OR (c.jid LIKE '%@lid' AND c.id IN (SELECT verified.id FROM (` + verifiedLIDPhonesSQL + `) verified(id,phone) WHERE verified.phone LIKE ` + param + `))`)
		}
		clauses.WriteString(")")
		args = append(args, word)
	}
	if extra, value := usernameSearchClause(query, start+len(args), true); extra != "" {
		return " AND ((" + strings.TrimPrefix(clauses.String(), " AND ") + ")" + extra + ")", append(args, value)
	}
	return clauses.String(), args
}

const searchableMessageSQL = `NOT coalesce(is_revoked,false) AND NOT coalesce(is_view_once,false)`
const messageSearchKeySQL = `(clarin_chat_key(body) || ' ' || clarin_chat_key(media_filename))`

func conversationMatch(query string) (string, string) {
	key := ChatSearchKey(query)
	if key == "" {
		// Symbol-only searches are literal and restricted to one conversation.
		return strings.TrimSpace(query), `(strpos(body,$3)>0 OR strpos(media_filename,$3)>0)`
	}
	return "%" + key + "%", messageSearchKeySQL + " LIKE $3"
}

type ChatMessageHit struct {
	ID         uuid.UUID  `json:"id"`
	ChatID     uuid.UUID  `json:"chat_id"`
	DeviceID   *uuid.UUID `json:"device_id,omitempty"`
	DeviceName string     `json:"device_name,omitempty"`
	Name       string     `json:"name"`
	Timestamp  time.Time  `json:"timestamp"`
	Snippet    string     `json:"snippet"`
}

// Keep punctuation, whitespace, and Unicode of the source near the match.
// Only a bounded piece of the message is returned to the inbox.
func chatSnippet(source, key string) string {
	text := []rune(norm.NFC.String(source))
	offsets := make([]int, 0, len(text))
	var folded strings.Builder
	for i, r := range text {
		if c := chatLetter(r); c >= 0 {
			offsets = append(offsets, i)
			folded.WriteRune(c)
		}
	}
	value := folded.String()
	index := strings.Index(value, key)
	if index < 0 || key == "" {
		return ""
	}
	pos := offsets[len([]rune(value[:index]))]
	start := max(0, pos-18)
	end := min(len(text), start+200)
	result := string(text[start:end])
	if start > 0 {
		result = "…" + result
	}
	if end < len(text) {
		result += "…"
	}
	return result
}

// SearchInboxMessages joins historical rows through the canonical chat before
// applying the same account, line, group and view filters as the inbox.
// Pagination precedes identity lookup; no total count or full-message hydration.
func (r *MessageRepository) SearchInboxMessages(ctx context.Context, accountID uuid.UUID, filter domain.ChatFilter) ([]ChatMessageHit, bool, error) {
	hits := []ChatMessageHit{}
	key := ChatSearchKey(filter.Search)
	if len([]rune(key)) < 3 {
		return hits, false, nil
	}
	base, args := chatMembership(accountID, filter)
	match := fmt.Sprintf(" AND "+messageSearchKeySQL+" LIKE $%d", len(args)+1)
	args = append(args, "%"+key+"%")
	boundary := ""
	if cursor := filter.ListCursor; cursor != nil {
		boundary = fmt.Sprintf(" AND (m.timestamp,m.id)<($%d::timestamptz,$%d::uuid)", len(args)+1, len(args)+2)
		args = append(args, cursor.SortAt, cursor.ID)
	}
	limit := min(50, max(1, filter.Limit))
	// Very common terms can make the trigram index recheck almost every
	// message. Probe a bounded slice in index order first. Only a complete
	// page (including the lookahead row) can skip the full indexed search.
	// Both paths use the same filters, cursor, order and statement snapshot.
	take := fmt.Sprint(limit + 1)
	eligible := " WHERE m.account_id=$1 AND " + searchableMessageSQL + boundary
	find := func(source string) string {
		return `SELECT m.id,c.id AS chat_id,m.timestamp FROM ` + source + ` m
        JOIN chats source_chat ON source_chat.id=m.chat_id AND source_chat.account_id=m.account_id
        JOIN chats c ON c.id=COALESCE(source_chat.canonical_chat_id,source_chat.id) AND c.account_id=source_chat.account_id
        ` + base + ` AND m.account_id=$1 AND ` + searchableMessageSQL + boundary + match + `
        AND NOT EXISTS(SELECT FROM whatsapp_message_aliases a WHERE a.account_id=m.account_id AND a.alias_message_id=m.id)
        ORDER BY m.timestamp DESC,m.id DESC`
	}
	recent := `(SELECT m.id,m.account_id,m.chat_id,m.timestamp,m.body,m.media_filename,m.is_revoked,m.is_view_once
	    FROM messages m` + eligible + ` ORDER BY m.timestamp DESC,m.id DESC LIMIT 256)`
	query := `WITH candidates AS MATERIALIZED (` + find(recent) + ` LIMIT ` + take + `),
	    page AS MATERIALIZED (
	        SELECT * FROM candidates WHERE (SELECT count(*) FROM candidates)=` + take + `
	        UNION ALL
	        (` + find("messages") + ` LIMIT CASE WHEN (SELECT count(*) FROM candidates)=` + take + ` THEN 0 ELSE ` + take + ` END))
        SELECT p.id,p.chat_id,p.timestamp,c.device_id,coalesce(d.name,''),
           coalesce(nullif(g.subject,''),nullif(ct.custom_name,''),nullif(ct.name,''),nullif(c.name,''),
               CASE WHEN c.jid LIKE '%@s.whatsapp.net' THEN '+'||split_part(c.jid,'@',1) END,'Conversación'),
           coalesce(m.body,''),coalesce(m.media_filename,'')
        FROM page p JOIN messages m ON m.account_id=$1 AND m.id=p.id
        JOIN chats c ON c.account_id=$1 AND c.id=p.chat_id
        LEFT JOIN contacts ct ON ct.account_id=$1 AND ct.id=c.contact_id
        LEFT JOIN devices d ON d.account_id=$1 AND d.id=c.device_id
        LEFT JOIN chat_groups g ON g.account_id=$1 AND g.chat_id=c.id
        ORDER BY p.timestamp DESC,p.id DESC`
	rows, err := r.db.Query(ctx, query, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(hits) == limit {
			return hits, true, nil
		}
		var hit ChatMessageHit
		var body, filename string
		if err := rows.Scan(&hit.ID, &hit.ChatID, &hit.Timestamp, &hit.DeviceID, &hit.DeviceName, &hit.Name, &body, &filename); err != nil {
			return nil, false, err
		}
		hit.Snippet = chatSnippet(body, key)
		if hit.Snippet == "" {
			hit.Snippet = chatSnippet(filename, key)
		}
		hits = append(hits, hit)
	}
	return hits, false, rows.Err()
}
