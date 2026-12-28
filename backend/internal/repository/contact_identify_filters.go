package repository

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/formula"
)

// Resolve the data type in the current account before interpreting an
// operator. No text is cast speculatively to multiple, incompatible types.
func identifyFieldTypes(ctx context.Context, tx pgx.Tx, account uuid.UUID, filters []CustomFieldFilterParam) (map[uuid.UUID]string, error) {
	if len(filters) == 0 {
		return nil, nil
	}
	if len(filters) > 40 {
		return nil, ErrIdentifyQuery
	}
	ids := make([]uuid.UUID, len(filters))
	for i, f := range filters {
		ids[i] = f.FieldID
	}
	rows, err := tx.Query(ctx, "SELECT id,field_type FROM custom_field_definitions WHERE account_id=$1 AND id=ANY($2)", account, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	types := map[uuid.UUID]string{}
	for rows.Next() {
		var id uuid.UUID
		var typ string
		if err := rows.Scan(&id, &typ); err != nil {
			return nil, err
		}
		types[id] = typ
	}
	return types, rows.Err()
}

func (b *identifySQL) fieldPredicate(f CustomFieldFilterParam, typ string) (string, error) {
	var col string
	switch typ {
	case "text", "email", "phone", "select", "url":
		col = "NULLIF(v.value_text,'')"
	case "date":
		col = "(v.value_date AT TIME ZONE 'UTC')::date"
	case "currency", "number":
		col = "v.value_number"
	case "checkbox":
		col = "v.value_bool"
	case "multi_select":
		col = "CASE WHEN jsonb_typeof(v.value_json)='array' THEN NULLIF(v.value_json,'[]'::jsonb) END"
	default:
		return "", ErrIdentifyQuery
	}
	base := "SELECT v.contact_id" + identifyFieldsSQL + "v.field_id=" + b.bind(f.FieldID) + " AND " + col
	membership := "c.id IN ("
	switch f.Operator {
	case "is_empty", "is_not_empty":
		if f.Operator == "is_empty" {
			membership = "c.id NOT IN ("
		}
		return membership + base + " IS NOT NULL)", nil
	case "contains", "starts_with":
		value, ok := f.Value.(string)
		if !ok || value == "" || !strings.Contains(col, "value_text") {
			return "", ErrIdentifyQuery
		}
		value = identifyEscape.Replace(value) + "%"
		if f.Operator == "contains" {
			value = "%" + value
		}
		return membership + base + " ILIKE " + b.bind(value) + ")", nil
	case "in", "contains_any", "contains_all":
		values, ok := f.Value.([]any)
		if !ok || len(values) == 0 {
			return "", ErrIdentifyQuery
		}
		arr := make([]string, len(values))
		for i, item := range values {
			if arr[i], ok = item.(string); !ok {
				return "", ErrIdentifyQuery
			}
		}
		if f.Operator == "in" && strings.Contains(col, "value_text") {
			return membership + base + "=ANY(" + b.bind(arr) + "::text[]))", nil
		}
		if typ != "multi_select" || f.Operator == "in" {
			return "", ErrIdentifyQuery
		}
		op := " ?| "
		if f.Operator == "contains_all" {
			op = " ?& "
		}
		return membership + base + op + b.bind(arr) + "::text[])", nil
	}
	op := map[string]string{"eq": "=", "neq": "<>", "gt": ">", "gte": ">=", "lt": "<", "lte": "<=", "between": " BETWEEN "}[f.Operator]
	ordered := typ == "date" || typ == "currency" || typ == "number"
	if op == "" || typ == "multi_select" || (!ordered && op != "=" && op != "<>") {
		return "", ErrIdentifyQuery
	}
	args := []any{f.Value}
	if f.Operator == "between" {
		var ok bool
		args, ok = f.Value.([]any)
		if !ok || len(args) != 2 {
			return "", ErrIdentifyQuery
		}
	}
	var params []string
	for _, v := range args {
		s, isString := v.(string)
		switch typ {
		case "date":
			if _, err := time.Parse(time.DateOnly, s); err != nil {
				return "", ErrIdentifyQuery
			}
			params = append(params, b.bind(s)+"::text::date")
		case "number", "currency":
			if n, ok := v.(float64); ok {
				s = strconv.FormatFloat(n, 'f', -1, 64)
			}
			if !identifyNumber.MatchString(s) {
				return "", ErrIdentifyQuery
			}
			params = append(params, b.bind(s)+"::text::numeric")
		case "checkbox":
			if truth, ok := v.(bool); ok {
				s = strconv.FormatBool(truth)
			}
			if s != "true" && s != "false" {
				return "", ErrIdentifyQuery
			}
			params = append(params, b.bind(s == "true"))
		default:
			if !isString {
				return "", ErrIdentifyQuery
			}
			params = append(params, b.bind(s))
		}
	}
	return membership + base + op + strings.Join(params, " AND ") + ")", nil
}

const identifyActiveLeadSQL = ` FROM leads l WHERE l.account_id=$1 AND NOT l.is_archived AND l.status='open' AND l.deleted_at IS NULL `

func (b *identifySQL) filters(a ReviewAccess, f domain.ContactFilter, o IdentifyOptions, types map[uuid.UUID]string) (string, error) {
	where := []string{"c.account_id=$1", "NOT c.is_group"}
	if o.TagFormula != "" {
		ast, err := formula.Parse(o.TagFormula)
		if err != nil || ast == nil {
			return "", ErrIdentifyQuery
		}
		query, args, err := formula.BuildSQLForContacts(ast, a.Account)
		if err != nil || len(args) < 1 {
			return "", ErrIdentifyQuery
		}
		// Formula builder uses the same account argument at $1. Must be first.
		b.args = append(b.args, args[1:]...)
		where = append(where, "c.id IN ("+query+")")
	}
	if f.DeviceID != nil {
		where = append(where, "c.device_id="+b.bind(*f.DeviceID))
	}
	if o.ChatLineID != nil {
		where = append(where, "c.id IN (SELECT ch.contact_id"+identifyLineSQL+"ch.device_id="+b.bind(*o.ChatLineID)+")")
	}
	if f.WithoutActiveLead {
		where = append(where, "NOT EXISTS (SELECT "+identifyActiveLeadSQL+" AND l.contact_id=c.id)")
	}
	if len(f.Tags) > 0 {
		where = append(where, "c.tags && "+b.bind(f.Tags))
	}
	if len(f.TagIDs) > 0 {
		where = append(where, "c.id IN (SELECT ct.contact_id"+identifyTagsSQL+"t.id=ANY("+b.bind(f.TagIDs)+"))")
	}
	if len(f.TagNames) > 0 {
		pred := "c.id IN (SELECT ct.contact_id" + identifyTagsSQL + "t.name=ANY(" + b.bind(f.TagNames) + ")"
		if f.TagMode == "AND" {
			pred += " GROUP BY ct.contact_id HAVING COUNT(DISTINCT t.name)=" + b.bind(len(f.TagNames))
		}
		where = append(where, pred+")")
	}
	if len(f.ExcludeTagNames) > 0 {
		where = append(where, "c.id NOT IN (SELECT ct.contact_id"+identifyTagsSQL+"t.name=ANY("+b.bind(f.ExcludeTagNames)+"))")
	}
	if o.MissingName {
		where = append(where, `concat(c.custom_name,c.name,c.last_name,c.short_name,c.push_name) !~ '[^[:space:]]'`)
	}
	if f.HasPhone || o.MissingPhone {
		pred := "(coalesce(" + identifyOwnPhone + ",false) OR " + identifyExtraPhone + ")"
		if o.MissingPhone {
			pred = "NOT " + pred
		}
		where = append(where, pred)
	}
	for i, date := range []string{f.DateFrom, f.DateTo} {
		if date == "" {
			continue
		}
		if f.DateField != "created_at" && f.DateField != "updated_at" {
			return "", ErrIdentifyQuery
		}
		var bound string
		if _, err := time.Parse(time.DateOnly, date); err == nil {
			bound = "(" + b.bind(date) + "::text::date::timestamp AT TIME ZONE 'America/Lima')"
		} else if ts, err := time.Parse(time.RFC3339Nano, date); err == nil {
			bound = b.bind(ts)
		} else {
			return "", ErrIdentifyQuery
		}
		where = append(where, fmt.Sprintf("c.%s %s %s", f.DateField, []string{">=", "<"}[i], bound))
	}
	for _, cf := range o.Fields {
		pred, err := b.fieldPredicate(cf, types[cf.FieldID])
		if err != nil {
			return "", err
		}
		where = append(where, pred)
	}
	return strings.Join(where, " AND "), nil
}
