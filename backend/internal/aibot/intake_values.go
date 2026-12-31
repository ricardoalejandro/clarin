package aibot

import (
	"net/mail"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/naperu/clarin/internal/domain"
)

var (
	calendarWords = []string{"", "enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"}
	dayNumber     = regexp.MustCompile(`\b[0-9]{1,2}\b`)
	calendarYear  = regexp.MustCompile(`\b[0-9]{4}\b`)
	clockText     = regexp.MustCompile(`\b([0-9]{1,2})(?::([0-9]{2})\s*([ap]m)?|\s*([ap]m|h|horas))\b`)
	numericDate   = regexp.MustCompile(`\b([0-9]{1,4})[-/.]([0-9]{1,2})(?:[-/.]([0-9]{2,4}))?\b`)
	ageYears      = regexp.MustCompile(`^([0-9]{1,3})(?:\s*(?:años?|anos?))?$`)
	datePosition  = regexp.MustCompile(`\b(primera|primero|primer|segunda|segundo|tercera|tercero|tercer|1ra|2da|3ra|cuarto|cuarta|4ta|quinto|quinta|5ta|sexto|sexta|6ta|séptima|septima|séptimo|septimo|7ma|octava|octavo|8va)\b`)
	normalizeDate = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "p. m.", "pm", "p.m.", "pm", "a. m.", "am", "a.m.", "am")
)

func presentLiteral(fragments []string, at int, literal string) bool {
	if at < 0 || at >= len(fragments) || strings.TrimSpace(literal) == "" || !domain.SafeAIBotText(literal, domain.AIBotMaxMessage) {
		return false
	}
	// Do not accept a substring of a name, quantity, email address or age.
	var pos int
	count := 0
	for pos < len(fragments[at]) {
		source := fragments[at]
		i := strings.Index(source[pos:], literal)
		if i < 0 {
			break
		}
		left, right := pos+i, pos+i+len(literal)
		pos = right
		before, _ := utf8.DecodeLastRuneInString(source[:left])
		after, _ := utf8.DecodeRuneInString(source[right:])
		first, _ := utf8.DecodeRuneInString(literal)
		last, _ := utf8.DecodeLastRuneInString(literal)
		word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '@' || r == '_' }
		if word(first) && word(before) || word(last) && word(after) {
			continue
		}
		if strings.Contains(literal, "@") && (strings.ContainsRune(".+-", before) || strings.ContainsRune("+-", after) ||
			after == '.' && right+1 < len(source) && source[right+1] != ' ') {
			continue
		}
		count++
	}
	return count == 1
}

func fullName(text string) bool {
	names := strings.Fields(text)
	if len(names) < 2 || len(names) > 12 || utf8.RuneCountInString(text) > 120 {
		return false
	}
	for _, n := range names {
		letters := 0
		for _, r := range n {
			switch {
			case unicode.IsLetter(r):
				letters++
			case unicode.IsMark(r), strings.ContainsRune("-'’.", r):
			default:
				return false
			}
		}
		if letters == 0 {
			return false
		}
	}
	return true
}

func safeEmail(s string) bool {
	if len(s) > 254 || strings.ContainsAny(s, " \r\n\t<>:;[]\\,\"()") {
		return false
	}
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Name != "" || addr.Address != s {
		return false
	}
	local, host, ok := strings.Cut(s, "@")
	if !ok || len(local) > 64 || !strings.Contains(host, ".") {
		return false
	}
	labels := strings.Split(host, ".")
	for _, d := range labels {
		if d == "" || len(d) > 63 || strings.HasPrefix(d, "-") || strings.HasSuffix(d, "-") || strings.Contains(d, "_") {
			return false
		}
	}
	return len(labels[len(labels)-1]) >= 2
}

// This validates formats, not conversational intent. Values are never
// inferred from account records, profile names or the digits of a LID.
func normalizedField(field, literal string) string {
	value := strings.TrimSpace(literal)
	if !domain.SafeAIBotText(value, 255) || strings.ContainsAny(value, "\t\r\n") {
		return ""
	}
	switch field {
	case "full_name":
		if fullName(value) {
			return strings.Join(strings.Fields(value), " ")
		}
	case "email":
		if safeEmail(value) {
			return value
		}
	case "age":
		match := ageYears.FindStringSubmatch(strings.ToLower(value))
		if len(match) == 2 {
			n, _ := strconv.Atoi(match[1])
			if n <= 125 {
				return strconv.Itoa(n)
			}
		}
	case "mobile":
		raw := strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(value)
		if domain.ValidAIBotPhone(strings.TrimPrefix(raw, "+")) {
			return raw
		}
	case "quantity":
		if n, err := strconv.Atoi(value); err == nil && n >= 1 && n <= 1000000 {
			return strconv.Itoa(n)
		}
	case "city", "service":
		if utf8.RuneCountInString(value) <= 100 && strings.IndexFunc(value, unicode.IsLetter) >= 0 && !strings.ContainsAny(value, "@<>{}=:/") && strings.IndexFunc(value, unicode.IsDigit) < 0 {
			return value
		}
	}
	return ""
}

func suppliedSession(policy *domain.AIRequestPolicy, c domain.AIConversationContext, o observation, i int, key string, f observedField) (domain.AIAgentSession, bool) {
	if o.Operation == "all_dates" && f.Session >= 1 && f.Session <= len(c.Sessions) {
		slot := c.Sessions[f.Session-1]
		return slot, slot.ActivityID == key && !slot.Disabled
	}
	positions := datePosition.FindAllString(strings.ToLower(f.Literal), -1)
	if len(positions) == 0 {
		return observedSession(c, key, f)
	}
	var none domain.AIAgentSession
	if o.Operation != "supply" || len(positions) != 1 || len(o.Participants) != 1 ||
		f.Input < 0 || f.Input >= len(c.Fragments) || len(datePosition.FindAllString(strings.ToLower(c.Fragments[f.Input]), -1)) != multiOrdinalCount(o.Participants[0], f.Input) ||
		f.Session < 1 || f.Session > len(c.Sessions) {
		return none, false
	}
	index := 0
	switch positions[0] {
	case "segunda", "segundo", "2da":
		index = 1
	case "tercera", "tercero", "tercer", "3ra":
		index = 2
	case "cuarta", "cuarto", "4ta":
		index = 3
	case "quinta", "quinto", "5ta":
		index = 4
	case "sexta", "sexto", "6ta":
		index = 5
	case "séptima", "septima", "séptimo", "septimo", "7ma":
		index = 6
	case "octava", "octavo", "8va":
		index = 7
	}
	list := priorDateList(policy, c, i)
	if index >= len(list) || list[index].ActivityID != key || list[index] != c.Sessions[f.Session-1] {
		return none, false
	}
	// A model may extract just "segunda" from "segunda, el jueves".
	// The rest of that message must not contradict the displayed choice.
	rest := datePosition.ReplaceAllString(normalizeDate.Replace(strings.ToLower(c.Fragments[f.Input])), " ")
	words := strings.FieldsFunc(rest, func(r rune) bool { return !unicode.IsLetter(r) })
	if slices.Contains(words, "hoy") || slices.Contains(words, "mañana") {
		return none, false
	}
	hasDate := dayNumber.MatchString(rest) || calendarYear.MatchString(rest) || clockText.MatchString(rest) || slices.Contains(words, "setiembre")
	for _, day := range weekdays {
		hasDate = hasDate || slices.Contains(words, normalizeDate.Replace(day))
	}
	for _, name := range calendarWords[1:] {
		hasDate = hasDate || slices.Contains(words, name)
	}
	if hasDate {
		f.Literal = rest
		return observedSession(c, key, f)
	}
	return list[index], true
}

func observedSession(c domain.AIConversationContext, key string, f observedField) (domain.AIAgentSession, bool) {
	if f.Input >= 0 && f.Input < len(c.FragmentDates) {
		// The message, not the model response, defines "tomorrow".
		c.Today = c.FragmentDates[f.Input]
	}
	return chosenSession(c, key, f.Session, f.Literal)
}

func chosenSession(c domain.AIConversationContext, key string, number int, literal string) (domain.AIAgentSession, bool) {
	var none domain.AIAgentSession
	if number < 1 || number > len(c.Sessions) {
		return none, false
	}
	selected := c.Sessions[number-1]
	if selected.ActivityID != key || selected.Disabled {
		return none, false
	}
	// Require unambiguous calendar evidence, even if the model chose the
	// first available slot. No "first session" or capacity heuristic.
	text := normalizeDate.Replace(strings.ToLower(strings.TrimSpace(literal)))
	day, month, year, hour, minute, dow := 0, 0, 0, -1, 0, -1
	clocks := clockText.FindAllStringSubmatch(text, -1)
	if len(clocks) > 1 {
		return none, false
	}
	if len(clocks) == 1 {
		m := clocks[0]
		hour, _ = strconv.Atoi(m[1])
		minute, _ = strconv.Atoi(m[2])
		if hour > 23 || minute > 59 {
			return none, false
		}
		if suffix := m[3] + m[4]; suffix == "pm" || suffix == "am" {
			if hour > 12 || hour == 0 {
				return none, false
			}
			hour = hour % 12
			if suffix == "pm" {
				hour += 12
			}
		}
		text = clockText.ReplaceAllString(text, " ")
	}
	dates := numericDate.FindAllStringSubmatch(text, -1)
	if len(dates) > 1 {
		return none, false
	}
	if len(dates) == 1 {
		d := dates[0]
		if len(d[1]) == 4 {
			d[1], d[3] = d[3], d[1]
		}
		day, _ = strconv.Atoi(d[1])
		month, _ = strconv.Atoi(d[2])
		if day < 1 || day > 31 || month < 1 || month > 12 {
			return none, false
		}
		if d[3] != "" {
			year, _ = strconv.Atoi(d[3])
			if len(d[3]) == 2 {
				year += 2000
			}
			if year < 2000 {
				return none, false
			}
		}
		text = numericDate.ReplaceAllString(text, " ")
	}
	if years := calendarYear.FindAllString(text, -1); len(years) > 0 {
		if len(years) > 1 || year != 0 {
			return none, false
		}
		year, _ = strconv.Atoi(years[0])
		text = calendarYear.ReplaceAllString(text, " ")
	}
	if numbers := dayNumber.FindAllString(text, -1); len(numbers) > 0 {
		if len(numbers) > 1 || day != 0 {
			return none, false
		}
		day, _ = strconv.Atoi(numbers[0])
		if day < 1 || day > 31 {
			return none, false
		}
	}
	words := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) })
	for i, w := range weekdays {
		if slices.Contains(words, normalizeDate.Replace(w)) {
			if dow != -1 {
				return none, false
			}
			dow = i
		}
	}
	for i, m := range calendarWords {
		if i != 0 && (slices.Contains(words, m) || m == "septiembre" && slices.Contains(words, "setiembre")) {
			if month != 0 {
				return none, false
			}
			month = i
		}
	}
	text = strings.TrimSpace(text)
	if text == "mañana" || text == "hoy" || text == "pasado mañana" {
		current, err := time.Parse(time.DateOnly, c.Today)
		if err != nil {
			return none, false
		}
		current = current.AddDate(0, 0, map[string]int{"mañana": 1, "pasado mañana": 2}[text])
		day, month, year = current.Day(), int(current.Month()), current.Year()
	}
	if dow < 0 && day == 0 && hour < 0 {
		return none, false
	}
	matches := 0
	chosen := false
	for i, s := range c.Sessions {
		if s.ActivityID != key || s.Disabled {
			continue
		}
		t, err := time.Parse(time.RFC3339, s.StartsAt)
		if err != nil || year > 0 && t.Year() != year || month > 0 && int(t.Month()) != month || day != 0 && t.Day() != day ||
			dow >= 0 && int(t.Weekday()) != dow || hour >= 0 && (t.Hour() != hour || t.Minute() != minute) {
			continue
		}
		matches++
		chosen = i == number-1
	}
	return selected, matches == 1 && chosen
}

func sessionDetails(s domain.AIAgentSession) (string, string) {
	t, err := time.Parse(time.RFC3339, s.StartsAt)
	if err != nil {
		return "", ""
	}
	return t.Format(time.DateOnly), weekdays[t.Weekday()] + " " + strconv.Itoa(t.Day()) + " de " + calendarWords[t.Month()] + " · " + t.Format("15:04")
}
