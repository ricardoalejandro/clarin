package metastudio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Ads MCP rules use a separate, version-pinned REST surface. They deny
// actions by agents on an asset. They are not Marketing API campaign rules.
const (
	readRulesName    = "clarin_read_ads_rules"
	changeRuleName   = "clarin_change_ads_rule"
	rulesRoot        = "https://ads-api.facebook.com/v25.0/"
	maxRuleThreshold = 9007199254740991 // exact integers in the JSON form
)

var (
	ruleID             = regexp.MustCompile(`^[1-9][0-9]{0,39}$`)
	ruleIdentifier     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,79}$`)
	errRulesEnrollment = notice("Meta limita las reglas de Ads MCP a negocios habilitados. Revisa la disponibilidad para este negocio y tus permisos en Meta.")
	errRuleCombination = notice("La acción, el activador y los límites deben corresponder al tipo de activo seleccionado.")
)

func RuleTools() []Tool {
	return []Tool{
		{Name: readRulesName, Mode: "read", Title: "Consultar reglas de Ads MCP", Description: "Consulta qué acciones de los agentes están restringidas en una cuenta publicitaria o un catálogo. Meta solo ofrece esta opción a negocios habilitados.", Schema: ruleSchema(false)},
		{Name: changeRuleName, Mode: "spend", Title: "Configurar una regla de Ads MCP", Description: "Crea o sustituye la restricción de una acción y su activador. Pausar una regla deja de aplicar la protección. En un catálogo también elimina la regla. Requiere confirmación y un negocio habilitado por Meta.", Schema: ruleSchema(true)},
	}
}

func ruleSchema(write bool) json.RawMessage {
	choice := func(title, description string, options ...string) map[string]any {
		return map[string]any{"title": title, "description": description, "type": "string", "enum": options}
	}
	properties := map[string]any{
		"asset_type":  choice("Tipo de activo", "Elige ad_account para una cuenta publicitaria o catalog para un catálogo de productos.", "ad_account", "catalog"),
		"business_id": map[string]any{"title": "ID del negocio", "description": "Identificador numérico del negocio autorizado en Meta Business Suite.", "type": "string", "pattern": ruleID.String()},
		"asset_id":    map[string]any{"title": "ID de la cuenta o del catálogo", "description": "Solo dígitos. En cuentas publicitarias también se permite el prefijo act_.", "type": "string", "pattern": `^(act_)?[1-9][0-9]{0,39}$`},
	}
	required := []string{"asset_type", "business_id", "asset_id"}
	if write {
		properties["action"] = choice("Acción que se restringe", "all bloquea toda acción. En cuentas puedes limitar la creación de campañas, conjuntos o anuncios y la edición de presupuesto, público, contenido o estado. En catálogos puedes proteger productos y conjuntos de productos.",
			"all", "create_campaign", "create_ad_set", "create_ad", "edit_budget", "edit_targeting", "edit_creative", "edit_status", "edit_catalog_products", "edit_catalog_product_sets")
		properties["trigger_type"] = choice("Cuándo bloquear", "Usa always para all o para acciones de cuenta sin presupuesto. En edit_budget elige percentage_change (aumento porcentual), absolute_change (aumento en centavos) o absolute_max (tope en centavos). Para editar productos o conjuntos de productos usa active_spend_gate.",
			"always", "percentage_change", "absolute_change", "absolute_max", "active_spend_gate")
		properties["status"] = choice("Estado de la protección", "active bloquea la acción. paused deja de bloquearla. En un catálogo, paused retira la regla.", "active", "paused")
		properties["threshold"] = map[string]any{"title": "Umbral de presupuesto", "description": "Solo para edit_budget. Escribe un entero. Para un aumento del 20 % usa 20. Para un aumento o un tope de 50 unidades de la moneda de la cuenta usa 5000 centavos.", "type": "integer", "minimum": 0, "maximum": maxRuleThreshold}
		properties["budget_dimension"] = choice("Presupuesto al que se aplica", "Solo para edit_budget. daily es diario, lifetime cubre toda la vigencia y both incluye ambos. Si lo omites se aplica a ambos.", "both", "daily", "lifetime")
		required = append(required, "action", "trigger_type", "status")
	}
	schema, _ := json.Marshal(map[string]any{"type": "object", "additionalProperties": false, "properties": properties, "required": required})
	return schema
}

type ruleIntent struct {
	kind, business, asset   string
	action, trigger, status string
	threshold               *int64
	dimension               string
}

func (r ruleIntent) thresholdField() string {
	switch r.trigger {
	case "percentage_change":
		return "max_percentage"
	case "absolute_change":
		return "max_amount_cents"
	case "absolute_max":
		return "max_value_cents"
	}
	return ""
}

// Decode the flat object once. Reject duplicate and differently-cased keys,
// explicit nulls, float representations and additional fields before review.
func parseRule(name string, args json.RawMessage) (ruleIntent, error) {
	var r ruleIntent
	writing := name == changeRuleName
	if !writing && name != readRulesName {
		return r, ErrCatalog
	}
	if len(args) == 0 || len(args) > 4096 {
		return r, ErrArguments
	}
	decoder := json.NewDecoder(bytes.NewReader(args))
	if start, err := decoder.Token(); err != nil || start != json.Delim('{') {
		return r, ErrArguments
	}
	stringsByKey := map[string]*string{"business_id": &r.business, "asset_id": &r.asset, "asset_type": &r.kind}
	if writing {
		stringsByKey["action"] = &r.action
		stringsByKey["trigger_type"] = &r.trigger
		stringsByKey["status"] = &r.status
		stringsByKey["budget_dimension"] = &r.dimension
	}
	seen := map[string]bool{}
	for decoder.More() {
		field, err := decoder.Token()
		key, ok := field.(string)
		if err != nil || !ok || seen[key] {
			return r, ErrArguments
		}
		seen[key] = true
		if key == "threshold" && writing {
			if decoder.Decode(&r.threshold) != nil || r.threshold == nil || *r.threshold < 0 || *r.threshold > maxRuleThreshold {
				return r, notice("Usa un umbral entero no negativo en porcentaje o centavos.")
			}
		} else {
			value := stringsByKey[key]
			if value == nil || decoder.Decode(value) != nil || *value == "" {
				return r, ErrArguments
			}
		}
	}
	if end, err := decoder.Token(); err != nil || end != json.Delim('}') || decoder.Decode(&struct{}{}) != io.EOF {
		return r, ErrArguments
	}
	if r.kind != "ad_account" && r.kind != "catalog" {
		return r, ErrArguments
	}
	if r.kind == "ad_account" {
		r.asset = strings.TrimPrefix(r.asset, "act_")
	}
	if !ruleID.MatchString(r.asset) || !ruleID.MatchString(r.business) {
		return r, notice("Revisa los identificadores numéricos del negocio y del activo.")
	}
	if !writing {
		return r, nil
	}
	if r.status != "active" && r.status != "paused" {
		return r, ErrArguments
	}
	if r.action == "edit_budget" {
		if r.kind != "ad_account" || r.thresholdField() == "" || r.threshold == nil {
			return r, errRuleCombination
		}
		switch r.dimension {
		case "":
			r.dimension = "both"
		case "both", "daily", "lifetime":
		default:
			return r, errRuleCombination
		}
		return r, nil
	}
	if r.threshold != nil || r.dimension != "" {
		return r, errRuleCombination
	}
	switch r.action {
	case "all":
		if r.trigger == "always" {
			return r, nil
		}
	case "create_campaign", "create_ad_set", "create_ad", "edit_targeting", "edit_creative", "edit_status":
		if r.kind == "ad_account" && r.trigger == "always" {
			return r, nil
		}
	case "edit_catalog_products", "edit_catalog_product_sets":
		if r.kind == "catalog" && r.trigger == "active_spend_gate" {
			return r, nil
		}
	}
	return r, errRuleCombination
}

func ValidateRule(name string, args json.RawMessage) error {
	_, err := parseRule(name, args)
	return err
}

func (r ruleIntent) endpoint() string {
	if r.kind == "ad_account" {
		return rulesRoot + "marketing-api/businesses/" + r.business + "/accounts/act_" + r.asset + "/ads_mcp_rules"
	}
	return rulesRoot + "catalog/businesses/" + r.business + "/product_catalogs/" + r.asset + "/ads_mcp_rules"
}

func (r ruleIntent) form() string {
	form := url.Values{"action": {r.action}, "trigger_type": {r.trigger}, "status": {r.status}}
	if r.threshold != nil {
		metadata, _ := json.Marshal(map[string]any{r.thresholdField(): *r.threshold, "budget_dimension": r.dimension})
		form.Set("metadata", string(metadata))
	}
	return form.Encode()
}

func (c Ads) CallRule(ctx context.Context, token string, tool Tool, args json.RawMessage) (Output, error) {
	var out Output
	if !ValidToken(token) {
		return out, ErrCredentials
	}
	r, err := parseRule(tool.Name, args)
	if err != nil {
		return out, err
	}
	writing := tool.Name == changeRuleName
	if (writing && tool.Mode != "spend") || (!writing && tool.Mode != "read") {
		return out, ErrCatalog
	}
	method := http.MethodGet
	var body io.Reader
	if writing {
		method = http.MethodPost
		body = strings.NewReader(r.form())
	}
	req, err := http.NewRequestWithContext(ctx, method, r.endpoint(), body)
	if err != nil {
		return out, ErrArguments
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if writing {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	failure := ErrUnavailable
	if writing {
		failure = ErrUnconfirmed
	}
	if writing && !c.BeforeWrite.allowed(ctx) {
		return out, errWriteRevoked
	}
	response, err := transport(c.HTTP).Do(req)
	if err != nil {
		return out, failure
	}
	defer response.Body.Close()
	const limit = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	status := response.StatusCode
	if err != nil || len(raw) > limit || status >= 500 || status >= 300 && status < 400 {
		return out, failure
	}
	if status == http.StatusForbidden && r.kind == "catalog" {
		return out, errRulesEnrollment
	}
	if status == http.StatusUnauthorized {
		return out, ErrCredentials
	}
	// Account errors have a nested Graph code. Catalog errors use problem
	// details. Neither provider message nor any response URL is user-visible.
	var problem struct {
		Error *struct {
			Code int `json:"code"`
		} `json:"error"`
		Status int    `json:"status"`
		Title  string `json:"title"`
	}
	_ = json.Unmarshal(raw, &problem)
	if problem.Error != nil || problem.Status >= 400 || problem.Title != "" || status < 200 || status >= 300 {
		if problem.Error != nil {
			switch problem.Error.Code {
			case 10:
				return out, errRulesEnrollment
			case 102, 190, 200:
				return out, ErrCredentials
			case 100:
				return out, errRuleCombination
			case 4, 17, 32, 613:
				return out, notice("Meta limitó temporalmente las consultas de reglas. Espera antes de continuar.")
			}
		}
		if r.kind == "catalog" {
			switch problem.Status {
			case 403:
				return out, errRulesEnrollment
			case 401:
				return out, ErrCredentials
			case 400, 422:
				return out, errRuleCombination
			}
		}
		return out, failure
	}
	rules, ok := r.confirmRules(raw, writing)
	if !ok {
		return out, failure
	}
	clean := redactOutput(map[string]any{"asset_type": r.kind, "business_id": r.business, "asset_id": r.asset, "rules": rules}, token)
	out.Data, err = json.Marshal(clean)
	if err != nil {
		return Output{}, failure
	}
	summary := fmt.Sprintf("Reglas configuradas en Meta para este activo (%d).", len(rules))
	if writing {
		summary = "Meta confirmó la actualización de la regla."
		if r.kind == "catalog" && r.status == "paused" {
			summary = "Meta retiró la regla del catálogo."
		}
	}
	out.Text = []string{summary}
	return out, nil
}

// A write returns the full resulting set. Match the pair, requested state
// and threshold. A paused catalog rule disappears from the result entirely.
func (r ruleIntent) confirmRules(raw []byte, write bool) ([]any, bool) {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil || decoder.Decode(&struct{}{}) != io.EOF {
		return nil, false
	}
	for depth := 0; depth < 2; depth++ {
		envelope, ok := value.(map[string]any)
		if !ok {
			break
		}
		if !r.matchesAsset(envelope) {
			return nil, false
		}
		candidates := 0
		for _, key := range []string{"data", "rules", "ads_mcp_rules"} {
			if next, exists := envelope[key]; exists {
				value = next
				candidates++
			}
		}
		if candidates != 1 {
			return nil, false
		}
	}
	entries, ok := value.([]any)
	if !ok || len(entries) > 500 {
		return nil, false
	}
	clean := make([]any, 0, len(entries))
	matched := false
	for _, item := range entries {
		row, ok := item.(map[string]any)
		if !ok || !r.matchesAsset(row) {
			return nil, false
		}
		action, _ := row["action"].(string)
		trigger, _ := row["trigger_type"].(string)
		status, _ := row["status"].(string)
		if !ruleIdentifier.MatchString(action) || !ruleIdentifier.MatchString(trigger) || (status != "active" && status != "paused") {
			return nil, false
		}
		safe := map[string]any{"action": action, "trigger_type": trigger, "status": status}
		if id := fmt.Sprint(row["id"]); ruleID.MatchString(id) {
			safe["id"] = id
		}
		metadata := ruleMetadata(row["metadata"])
		if len(metadata) > 0 {
			safe["metadata"] = metadata
		}
		if write && r.action == action && r.trigger == trigger {
			if matched || status != r.status {
				return nil, false
			}
			matched = true
			if r.threshold != nil {
				dimension := metadata["budget_dimension"]
				if dimension == nil {
					dimension = "both"
				}
				if dimension != r.dimension || metadata[r.thresholdField()] != *r.threshold {
					return nil, false
				}
			}
		}
		clean = append(clean, safe)
	}
	return clean, !write || matched || (r.kind == "catalog" && r.status == "paused")
}

func (r ruleIntent) matchesAsset(row map[string]any) bool {
	for _, name := range []string{"business_id", "asset_id", "account_id", "ad_account_id", "catalog_id", "product_catalog_id"} {
		if v, ok := row[name]; ok {
			id := fmt.Sprint(v)
			if name == "business_id" {
				if id != r.business {
					return false
				}
				continue
			}
			if r.kind == "ad_account" {
				id = strings.TrimPrefix(id, "act_")
			}
			if id != r.asset {
				return false
			}
		}
	}
	return true
}

func ruleMetadata(raw any) map[string]any {
	if str, ok := raw.(string); ok && json.Valid([]byte(str)) {
		decoder := json.NewDecoder(strings.NewReader(str))
		decoder.UseNumber()
		if decoder.Decode(&raw) != nil {
			return nil
		}
	}
	values, _ := raw.(map[string]any)
	safe := map[string]any{}
	if d, ok := values["budget_dimension"].(string); ok && (d == "daily" || d == "lifetime" || d == "both") {
		safe["budget_dimension"] = d
	}
	for _, name := range []string{"max_percentage", "max_amount_cents", "max_value_cents"} {
		value := fmt.Sprint(values[name])
		if n, err := strconv.ParseInt(value, 10, 64); err == nil && n >= 0 && n <= maxRuleThreshold {
			safe[name] = n
		}
	}
	return safe
}
