package repository

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

type identifySQL struct{ args []any }

func (b *identifySQL) bind(value any) string {
	b.args = append(b.args, value)
	return "$" + strconv.Itoa(len(b.args))
}

// Codes double as rank. They are internal and never contain a matched value.
var identifyReasons = map[int]IdentifyReason{
	1:   {"id", "ID de contacto"},
	10:  {"phone", "Teléfono principal"},
	11:  {"extra_phone", "Teléfono adicional"},
	12:  {"username", "Usuario de WhatsApp"},
	13:  {"email", "Correo"},
	14:  {"dni", "DNI"},
	20:  {"id_prefix", "Prefijo de ID"},
	21:  {"phone_partial", "Teléfono principal"},
	22:  {"extra_phone", "Teléfono adicional"},
	23:  {"username", "Usuario de WhatsApp"},
	24:  {"email", "Correo"},
	30:  {"name", "Nombre"},
	31:  {"name", "Nombre"},
	40:  {"name", "Nombre"},
	41:  {"historical_name", "Nombre anterior"},
	42:  {"phone_partial", "Teléfono principal"},
	43:  {"extra_phone", "Teléfono adicional"},
	44:  {"company", "Empresa"},
	45:  {"address", "Dirección"},
	46:  {"district", "Distrito"},
	47:  {"occupation", "Ocupación"},
	50:  {"tag", "Etiqueta"},
	51:  {"custom_field", "Campo personalizado"},
	52:  {"line", "Línea de WhatsApp"},
	100: {"related", "WhatsApp relacionó este perfil con el número buscado"},
}

const identifyLineSQL = ` FROM chats ch JOIN devices d ON d.id=ch.device_id AND d.account_id=ch.account_id
 WHERE ch.account_id=$1 AND ch.canonical_chat_id IS NULL AND d.delete_operation_id IS NULL AND ch.contact_id IS NOT NULL AND `
const identifyTagsSQL = ` FROM contact_tags ct JOIN tags t ON t.id=ct.tag_id WHERE t.account_id=$1 AND `
const identifyFieldsSQL = ` FROM custom_field_values v JOIN custom_field_definitions d ON d.id=v.field_id WHERE d.account_id=$1 AND `
const identifyOwnPhone = `(c.phone ~ '^[+]?[0-9 ()-]+$' AND clarin_peer_lookup_phone(c.phone) ~ '^[0-9]{7,15}$' AND c.phone ~ '[1-9]')`
const validExtraPhoneSQL = `cp.phone ~ '^[+]?[0-9 ()-]+$' AND clarin_peer_lookup_phone(cp.phone) ~ '^[0-9]{7,15}$' AND cp.phone ~ '[1-9]'`
const identifyExtraPhone = `EXISTS (SELECT FROM contact_phones cp WHERE cp.contact_id=c.id AND ` + validExtraPhoneSQL + `)`

func (b *identifySQL) username(text string, chats bool) string {
	handle := "@" + strings.TrimPrefix(text, "@")
	pattern := UsernameSearchPrefix(handle)
	if pattern == "" {
		return ""
	}
	match := `lower(c.whatsapp_username)`
	equal := match + ` = ` + b.bind(handle[1:])
	if !chats {
		return `SELECT c.id, CASE WHEN ` + equal + ` THEN 12 ELSE 23 END FROM contacts c WHERE c.account_id=$1 AND ` + match + ` LIKE ` + b.bind(pattern)
	}
	// Reuse the live-session lookup. The equality recheck runs only for
	// candidates passing the shared prefix and rename/deletion checks.
	predicate, _ := usernameSearchClause(handle, len(b.args)+1, false)
	b.bind(pattern)
	return `SELECT c.id, CASE WHEN ` + equal + ` OR lower(` + contactObservedUsernameSQL + `)=` + b.bind(handle[1:]) + ` THEN 12 ELSE 23 END
 FROM contacts c WHERE c.account_id=$1 AND c.id ` + strings.TrimPrefix(predicate, " OR id ")
}

func (b *identifySQL) searchFields(text, pattern string) string {
	predicates := []string{
		"clarin_chat_key(d.name) LIKE " + pattern,
		"(d.field_type IN ('text','select','email','url','phone') AND clarin_chat_key(v.value_text) LIKE " + pattern + ")",
		`(d.field_type IN ('select','multi_select') AND EXISTS (
 SELECT FROM jsonb_array_elements(CASE WHEN jsonb_typeof(d.config->'options')='array' THEN d.config->'options' ELSE '[]'::jsonb END) opt
 WHERE clarin_chat_key(opt->>'label') LIKE ` + pattern + ` AND (
 (d.field_type='select' AND opt->>'value'=v.value_text) OR (d.field_type='multi_select' AND jsonb_typeof(v.value_json)='array' AND v.value_json ? (opt->>'value')))))`,
	}
	if identifyNumber.MatchString(text) {
		predicates = append(predicates, `(d.field_type IN ('number','currency') AND v.value_number=`+b.bind(text)+`::text::numeric)`)
	}
	if _, err := time.Parse(time.DateOnly, text); err == nil {
		predicates = append(predicates, `(d.field_type='date' AND (v.value_date AT TIME ZONE 'UTC')::date=`+b.bind(text)+`::text::date)`)
	}
	switch ChatSearchKey(text) {
	case "si", "true":
		predicates = append(predicates, "(d.field_type='checkbox' AND v.value_bool)")
	case "no", "false":
		predicates = append(predicates, "(d.field_type='checkbox' AND NOT v.value_bool)")
	}
	return "SELECT v.contact_id,51" + identifyFieldsSQL + "(" + strings.Join(predicates, " OR ") + ")"
}

// Each branch yields contact ID and reason. UNION ALL keeps the indexed
// contact-name, UUID and username paths independent of the other tables.
func (b *identifySQL) termSQL(t identifyTerm, chats bool) string {
	var queries []string
	contact := func(code, predicate string) {
		queries = append(queries, "SELECT c.id,"+code+" FROM contacts c WHERE c.account_id=$1 AND "+predicate)
	}
	if t.idPrefix != "" {
		fill := 32 - len(t.idPrefix)
		low, _ := uuid.Parse(t.idPrefix + strings.Repeat("0", fill))
		if fill == 0 {
			contact("1", "c.id="+b.bind(low))
		} else {
			high, _ := uuid.Parse(t.idPrefix + strings.Repeat("f", fill))
			contact("20", "c.id BETWEEN "+b.bind(low)+" AND "+b.bind(high))
		}
		if t.mode == "id" {
			return queries[0]
		}
	}
	if t.mode == "username" {
		return b.username(t.text, chats)
	}
	if t.mode == "" || t.mode == "dni" {
		if identifyDNI.MatchString(t.text) {
			contact("14", "c.dni="+b.bind(t.text))
		}
		if t.mode == "dni" {
			return queries[0]
		}
	}
	if t.mode == "phone" {
		// An explicitly formatted complete number uses the existing indexed
		// normalized number on both tables, never LIKE over a JID.
		exact := b.bind(reviewPhone(t.text))
		contact("10", "clarin_peer_lookup_phone(c.phone)="+exact+` AND c.phone ~ '^[+]?[0-9 ()-]+$'`)
		queries = append(queries, "SELECT cp.contact_id,11 FROM contact_phones cp JOIN contacts c ON c.id=cp.contact_id WHERE c.account_id=$1 AND clarin_peer_lookup_phone(cp.phone)="+exact+` AND cp.phone ~ '^[+]?[0-9 ()-]+$'`)
		return strings.Join(queries, " UNION ALL ")
	}
	if t.mode == "email" {
		pattern := b.bind("%" + identifyEscape.Replace(t.text) + "%")
		contact("CASE WHEN lower(c.email)="+b.bind(t.text)+" THEN 13 ELSE 24 END", "c.email IS NOT NULL AND lower(c.email) LIKE "+pattern)
		queries = append(queries, "SELECT v.contact_id,51"+identifyFieldsSQL+"d.field_type='email' AND lower(v.value_text) LIKE "+pattern)
		return strings.Join(queries, " UNION ALL ")
	}
	key := ChatSearchKey(t.text)
	patternKey := key
	if strings.ContainsAny(t.text, `%_\`) {
		patternKey = identifyEscape.Replace(t.text)
	}
	pattern := b.bind("%" + patternKey + "%")
	if chats && (t.mode == "" || t.mode == "linea") {
		queries = append(queries, "SELECT ch.contact_id,52"+identifyLineSQL+"clarin_chat_key(d.name) LIKE "+pattern)
		if t.mode == "linea" {
			return queries[0]
		}
	}
	// Company text is indexed together with names. Verify it separately for nombre:.
	const name = `(clarin_chat_key(c.custom_name) || ' ' || clarin_chat_key(c.name) || ' ' ||
    clarin_chat_key(c.last_name) || ' ' || clarin_chat_key(c.short_name) || ' ' || clarin_chat_key(c.push_name))`
	nameMatch := name + " LIKE " + pattern
	nameCol := ChatContactKeySQL
	if strings.ContainsAny(t.text, `%_\`) {
		nameCol = `lower(concat_ws(' ',c.custom_name,c.name,c.last_name,c.short_name,c.push_name,c.company))`
		nameMatch = `lower(concat_ws(' ',c.custom_name,c.name,c.last_name,c.short_name,c.push_name)) LIKE ` + pattern
	}
	bare := b.bind(key)
	const primary = `lower(coalesce(nullif(c.custom_name,''),nullif(c.name,''),nullif(c.last_name,''),c.short_name,c.push_name,''))`
	code := `CASE WHEN c.company IS NOT NULL AND NOT (` + nameMatch + `) THEN 44 WHEN ` + primary + `=` + bare + ` THEN 30 WHEN starts_with(` + primary + `,` + bare + `) THEN 31 ELSE 40 END`
	pred := nameCol + " LIKE " + pattern
	if t.mode == "nombre" {
		pred += " AND " + nameMatch
	}
	contact(code, pred)
	queries = append(queries, `SELECT rn.contact_id,41 FROM contact_review_names rn WHERE rn.account_id=$1 AND clarin_chat_key(rn.label) LIKE `+pattern)
	if t.mode == "nombre" {
		return strings.Join(queries, " UNION ALL ")
	}
	if user := b.username(t.text, chats); user != "" {
		queries = append(queries, user)
	}
	if t.mode != "date" && reviewPhoneSyntax.MatchString(t.text) && len(key) >= 4 && len(key) <= 15 {
		exact := b.bind(reviewPhone(t.text))
		part := b.bind(key)
		for i, col := range []string{"c.phone", "cp.phone"} {
			number := "translate(" + col + ",' +()-','')"
			code := fmt.Sprintf("CASE WHEN clarin_peer_lookup_phone(%s)=%s THEN %d WHEN starts_with(%s,%s) THEN %d ELSE %d END", col, exact, 10+i, number, part, 21+i, 42+i)
			match := "(starts_with(" + number + "," + part + ") OR right(" + number + ",length(" + part + "))=" + part + ") AND " + col + ` ~ '^[+]?[0-9 ()-]+$'`
			if (len(key) == 11 && strings.HasPrefix(key, "519")) || (len(key) == 9 && strings.HasPrefix(key, "9")) {
				match = "clarin_peer_lookup_phone(" + col + ")=" + exact + " AND " + col + ` ~ '^[+]?[0-9 ()-]+$'`
			}
			if i == 0 {
				contact(code, match)
			} else {
				queries = append(queries, "SELECT cp.contact_id,"+code+" FROM contact_phones cp JOIN contacts c ON c.id=cp.contact_id WHERE c.account_id=$1 AND "+match)
			}
		}
	}
	// The non-indexed personal attributes share a single pass.
	email := "c.email IS NOT NULL AND lower(c.email) LIKE " + b.bind("%"+identifyEscape.Replace(t.text)+"%")
	address := "c.address IS NOT NULL AND clarin_chat_key(c.address) LIKE " + pattern
	district := "c.distrito IS NOT NULL AND clarin_chat_key(c.distrito) LIKE " + pattern
	occupation := "c.ocupacion IS NOT NULL AND clarin_chat_key(c.ocupacion) LIKE " + pattern
	contact("CASE WHEN lower(c.email)="+b.bind(t.text)+" THEN 13 WHEN "+email+" THEN 24 WHEN "+address+" THEN 45 WHEN "+district+" THEN 46 ELSE 47 END",
		"("+strings.Join([]string{email, address, district, occupation}, " OR ")+")")
	queries = append(queries, "SELECT ct.contact_id,50"+identifyTagsSQL+"clarin_chat_key(t.name) LIKE "+pattern, b.searchFields(t.text, pattern))
	return strings.Join(queries, " UNION ALL ")
}
