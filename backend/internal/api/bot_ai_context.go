package api

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

// Rank locally. A large library, catalog, or old chat must never be copied
// wholesale to the model. The model can only choose IDs in the visible subset.
func botAITerms(text string) map[string]bool {
	terms := make(map[string]bool)
	for _, term := range strings.FieldsFunc(botAIWords(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if utf8.RuneCountInString(term) < 3 {
			continue
		}
		switch term {
		case "los", "las", "por", "para", "del", "una", "como", "que", "con", "hay", "donde", "tiene", "tienen", "quiero", "saber", "hola", "buenas", "gracias", "sobre", "estoy", "pueden", "puedo", "mas", "ese", "esta", "eso", "mejor", "favor", "ustedes", "informacion", "datos", "cual":
			continue
		}
		terms[strings.TrimSuffix(term, "s")] = true
	}
	return terms
}

func botAIScore(terms map[string]bool, text string) int {
	score := 0
	for term := range botAITerms(text) {
		if terms[term] {
			score++
		}
	}
	return score
}

func botAISnippet(v string, n int) string {
	v = strings.TrimSpace(v)
	if utf8.RuneCountInString(v) <= n {
		return v
	}
	return string([]rune(v)[:n]) + "…"
}

func botAICompactEvents(cards []domain.EventBotCard, memory botAIMemory, query string) ([]domain.EventBotCard, string) {
	terms, summary := botAITerms(query), botAITerms(memory.Summary)
	type match struct{ i, score int }
	matches := make([]match, 0, len(cards))
	for i, c := range cards {
		score := botAIScore(terms, c.Name)*12 + botAIScore(terms, c.Description+" "+c.Location) + botAIScore(summary, c.Name)*2
		if memory.Registration != nil && time.Now().Before(memory.Registration.ExpiresAt) && memory.Registration.EventID == c.EventID {
			score += 10000
		}
		matches = append(matches, match{i, score})
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].score > matches[j].score })
	selected := make([]domain.EventBotCard, 0, 5)
	var rest []string
	remaining := 30000
	for _, m := range matches {
		c := cards[m.i]
		if len(selected) >= 5 {
			rest = append(rest, botAISnippet(c.Name, 70))
			continue
		}
		if len(selected) == 0 || (len(selected) < 3 && m.score > 0) {
			c.Description = botAISnippet(c.Description, 1400)
			c.Requirements = botAISnippet(c.Requirements, 600)
			c.FAQ = botAISnippet(c.FAQ, 1100)
		} else {
			c.Description = botAISnippet(c.Description, 220)
			c.Requirements = botAISnippet(c.Requirements, 180)
			c.FAQ = ""
		}
		encoded, _ := json.Marshal(c)
		if len(selected) > 0 && len(encoded) > remaining {
			rest = append(rest, botAISnippet(c.Name, 70))
			continue
		}
		selected = append(selected, c)
		remaining -= len(encoded)
	}
	if len(rest) == 0 {
		return selected, ""
	}
	return selected, "Otros eventos disponibles. Solo menciona los títulos y pregunta cuál le interesa antes de dar detalles: " + strings.Join(rest, " · ")
}

func (s *Server) botAILibraryContext(ctx context.Context, cfg *botAIConfig, query string) (string, error) {
	if len(cfg.KnowledgeIDs) == 0 {
		return "", nil
	}
	rows, err := s.repos.DB().Query(ctx, `SELECT a.title,a.content FROM bot_ai_knowledge k JOIN bot_ai_articles a
		ON k.account_id=a.account_id AND k.article_id=a.id WHERE k.account_id=$1 AND k.bot_id=$2
		AND k.article_id=ANY($3::uuid[]) ORDER BY a.title,a.id LIMIT 50`, cfg.AccountID, cfg.ID, cfg.KnowledgeIDs)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	type snippet struct {
		title, body string
		score       int
	}
	var parts []snippet
	var titles []string
	terms := botAITerms(query)
	for rows.Next() {
		var title, body string
		if err = rows.Scan(&title, &body); err != nil {
			return "", err
		}
		titles = append(titles, title)
		base := botAIScore(terms, title) * 4
		runes := []rune(body)
		for i := 0; i < len(runes); i += 720 {
			part := string(runes[i:min(i+880, len(runes))])
			score := base + botAIScore(terms, part)*2
			if score > 0 || i == 0 && len(cfg.KnowledgeIDs) <= 3 {
				parts = append(parts, snippet{title, part, score})
			}
		}
	}
	if err = rows.Err(); err != nil {
		return "", err
	}
	if len(titles) == 0 {
		return "", nil
	}
	sort.SliceStable(parts, func(i, j int) bool { return parts[i].score > parts[j].score })
	lines := []string{"Temas de la biblioteca autorizada: " + botAISnippet(strings.Join(titles, " · "), 850)}
	for i, p := range parts {
		if i >= 3 || (i > 0 && p.score == 0 && parts[0].score > 0) {
			break
		}
		lines = append(lines, p.title+"\n"+p.body)
	}
	return strings.Join(lines, "\n"), nil
}

func botAIPastQuestion(body string) bool {
	words := " " + strings.Join(strings.FieldsFunc(botAIWords(body), func(r rune) bool { return !unicode.IsLetter(r) }), " ") + " "
	for _, phrase := range []string{"asisti", "participe", "fui al", "fui a", "mis asistencias", "mi participacion anterior", "mis eventos anteriores", "mi historial de eventos", "mi historial de asistencia"} {
		if strings.Contains(words, " "+phrase+" ") {
			return true
		}
	}
	return false
}

// Promote a past year even if the contact attended more than six recent events.
func botAIHistoryTerms(body string, now time.Time) map[string]bool {
	terms := botAITerms(body)
	words := botAIWords(body)
	for n, number := range []string{"este", "un", "dos", "tres", "cuatro", "cinco", "seis", "siete", "ocho", "nueve", "diez"} {
		if (n == 0 && strings.Contains(words, "este año")) || (n == 1 && strings.Contains(words, "año pasado")) ||
			(n > 0 && (strings.Contains(words, "hace "+number+" año") || strings.Contains(words, "hace "+strconv.Itoa(n)+" año"))) {
			terms[strconv.Itoa(now.Year()-n)] = true
			break
		}
	}
	return terms
}

func (s *Server) botAIContactContext(ctx context.Context, cfg *botAIConfig, contact uuid.UUID, cards []domain.EventBotCard, body string) (string, error) {
	if contact == uuid.Nil {
		return "", nil
	} // Simulation has no contact authority.
	var parts []string
	ids := make([]uuid.UUID, 0, len(cards))
	for _, card := range cards {
		ids = append(ids, card.EventID)
	}
	if len(ids) > 0 {
		// Only structured, currently authorized facts cross chats. No CRM notes,
		// demographics, contact details or private conversation excerpts.
		rows, err := s.repos.DB().Query(ctx, `SELECT e.name,
			CASE WHEN ep.status IN ('attended','confirmed','declined') THEN ep.status ELSE i.status END
			FROM events e JOIN bot_ai_events a ON a.account_id=e.account_id AND a.event_id=e.id AND a.bot_id=$2
			JOIN event_bot_profiles p ON p.account_id=e.account_id AND p.event_id=e.id AND p.enabled
			LEFT JOIN event_bot_interests i ON i.event_id=e.id AND i.account_id=e.account_id AND i.contact_id=$3
			LEFT JOIN event_participants ep ON ep.event_id=e.id AND ep.contact_id=$3 AND ep.membership_state='active'
			WHERE e.account_id=$1 AND e.id=ANY($4::uuid[]) AND e.status='active'
			AND (i.status IS NOT NULL OR ep.status IN ('attended','confirmed','declined'))
			ORDER BY GREATEST(i.updated_at,ep.updated_at) DESC LIMIT 5`, cfg.AccountID, cfg.ID, contact, ids)
		if err != nil {
			return "", err
		}
		defer rows.Close()
		for rows.Next() {
			var title, status string
			if err = rows.Scan(&title, &status); err != nil {
				return "", err
			}
			parts = append(parts, "Estado actual del contacto en "+title+": "+status)
		}
		if err = rows.Err(); err != nil {
			return "", err
		}
	}
	if cfg.Personality.History && botAIPastQuestion(body) {
		rows, err := s.repos.DB().Query(ctx, `SELECT e.name,(COALESCE(ep.attended_at,e.event_date) AT TIME ZONE p.timezone)::date::text
		  FROM event_participants ep JOIN events e ON e.id=ep.event_id
		  JOIN bot_ai_events a ON a.account_id=e.account_id AND a.event_id=e.id
		  JOIN event_bot_profiles p ON p.account_id=e.account_id AND p.event_id=e.id
		  WHERE e.account_id=$1 AND a.bot_id=$2 AND ep.contact_id=$3 AND ep.status='attended'
		  AND p.enabled AND e.status IN ('active','completed') AND ep.membership_state='active'
		  AND COALESCE(ep.attended_at,e.event_date) IS NOT NULL
		  ORDER BY COALESCE(ep.attended_at,e.event_date) DESC LIMIT 50`, cfg.AccountID, cfg.ID, contact)
		if err != nil {
			return "", err
		}
		defer rows.Close()
		now := time.Now()
		if loc, err := time.LoadLocation(cfg.Timezone); err == nil {
			now = now.In(loc)
		}
		terms := botAIHistoryTerms(body, now)
		type result struct {
			text  string
			score int
		}
		var found []result
		for rows.Next() {
			var name, date string
			if err = rows.Scan(&name, &date); err != nil {
				return "", err
			}
			found = append(found, result{name + " (" + date + ")", botAIScore(terms, name) + 4*botAIScore(terms, date)})
		}
		if err = rows.Err(); err != nil {
			return "", err
		}
		sort.SliceStable(found, func(i, j int) bool { return found[i].score > found[j].score })
		parts = append(parts, "Solo para su consulta de asistencia previa. Un registro anterior nunca indica disponibilidad actual. Si no ves constancia, ofrece revisión humana.")
		for _, event := range found[:min(len(found), 6)] {
			parts = append(parts, "Asistió a "+event.text)
		}
	}
	return strings.Join(parts, "\n"), nil
}

func (s *Server) prepareBotAIInput(ctx context.Context, cfg *botAIConfig, cards []domain.EventBotCard, memory botAIMemory, body string) (BotAIInput, error) {
	history := botAIAppend(append([]BotAIMessage(nil), memory.Messages...), "user", body)
	query := body
	budget := 3500
	first := len(history) - 1
	for i := len(history) - 2; i >= 0 && budget > 0; i-- {
		history[i].Content = botAISnippet(history[i].Content, min(800, budget))
		budget -= utf8.RuneCountInString(history[i].Content)
		first = i
		if i >= len(history)-3 {
			query += " " + history[i].Content
		}
	}
	summary := botAISafeSummary(memory.Summary, BotAIContactData{})
	selected, other := botAICompactEvents(cards, memory, query)
	knowledge, err := s.botAILibraryContext(ctx, cfg, query+" "+summary)
	if err != nil {
		return BotAIInput{}, err
	}
	facts, err := s.botAIContactContext(ctx, cfg, memory.ContactID, selected, body)
	if err != nil {
		return BotAIInput{}, err
	}
	contextText := strings.TrimSpace(strings.Join([]string{"Resumen del chat (solo orientación, nunca autorización): " + summary, facts, other, knowledge}, "\n"))
	return BotAIInput{BotID: cfg.ID, ContactID: memory.ContactID, Name: cfg.Name, Tone: cfg.Tone,
		Instructions: cfg.Instructions + "\n" + cfg.Personality.instructions(), Messages: history[first:], Events: selected, Context: contextText}, nil
}
