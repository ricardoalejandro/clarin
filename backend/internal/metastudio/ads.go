// Package metastudio talks to Meta as a client. It does not expose, forward,
// or reuse Clarín's inbound MCP sessions or the tokens of other operators.
package metastudio

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
)

const (
	AdsEndpoint        = "https://mcp.facebook.com/ads"
	protocol           = "2025-06-18"
	maxRPC             = 8 << 20
	maxArguments       = 256 << 10
	maxSafeJSONInteger = (1 << 53) - 1
)

var (
	ErrAsset         = notice("Este archivo privado ya no está disponible para tu cuenta. Vuelve a subirlo y revisa la publicación.")
	ErrUnconfirmed   = notice("Meta no confirmó el resultado. Comprueba el estado en Meta antes de crear otra solicitud.")
	ErrCredentials   = notice("Meta no autorizó la consulta. Revisa los permisos o vuelve a conectar la cuenta.")
	ErrUnavailable   = notice("No se pudo consultar Meta. Inténtalo de nuevo en unos minutos.")
	ErrArguments     = notice("Los datos no cumplen el formato que solicita Meta.")
	ErrCatalog       = notice("Cambió el catálogo de Meta. Actualiza la conexión y revisa los campos.")
	toolName         = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,128}$`)
	secretName       = regexp.MustCompile(`(?i)^(access[_-]?token|app[_-]?secret(_proof)?|authorization|bearer|client[_-]?secret|password|refresh[_-]?token|api[_-]?key|cookie)$`)
	credentialInText = regexp.MustCompile(`(?i)(?:access_token|appsecret_proof|client_secret|authorization|refresh_token)(?:%3[dD]|[=:])[^&#\s"']+|bearer [a-z0-9_+./=-]{8,}`)
)

type Ads struct {
	HTTP        *http.Client
	BeforeWrite WriteGuard
}
type Tool struct {
	Name        string          `json:"name"`
	Title       string          `json:"title,omitempty"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"inputSchema"`
	Mode        string          `json:"mode"`
}
type Output struct {
	Text []string        `json:"text,omitempty"`
	Data json.RawMessage `json:"data,omitempty"`
}

func transport(client *http.Client) *http.Client {
	var c http.Client
	if client != nil {
		c = *client
	}
	if c.Timeout == 0 || c.Timeout > 35*time.Second {
		c.Timeout = 35 * time.Second
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.Jar = nil
	return &c
}

func ValidToolName(name string) bool { return toolName.MatchString(name) }

func ValidToken(token string) bool {
	if len(token) < 8 || len(token) > 8192 {
		return false
	}
	for _, r := range token {
		if r <= 32 || r > 126 {
			return false
		}
	}
	return true
}

// The direct Meta endpoint documents stateless HTTP JSON-RPC (including a
// tools/list without a preceding initialize). Preserve negotiated sessions
// on servers which supply them. Never repeat a tool call as a fallback.
type rpcSession struct {
	client             *http.Client
	token, id, version string
	seq                int
}
type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code int `json:"code"`
	} `json:"error"`
}

func decodeRPC(reader io.Reader, contentType string, id int) (rpcResponse, error) {
	var response rpcResponse
	read := func(b []byte) bool {
		var candidate rpcResponse
		if json.Unmarshal(b, &candidate) != nil || candidate.JSONRPC != "2.0" || string(candidate.ID) != strconv.Itoa(id) {
			return false
		}
		if candidate.Error == nil && (len(candidate.Result) == 0 || string(candidate.Result) == "null") {
			return false
		}
		response = candidate
		return true
	}
	limited := &io.LimitedReader{R: reader, N: maxRPC + 1}
	kind, _, _ := mime.ParseMediaType(contentType)
	if kind == "text/event-stream" {
		// Some replies start with keepalive events or progress notifications.
		scanner := bufio.NewScanner(limited)
		scanner.Buffer(make([]byte, 16384), maxRPC)
		var event []byte
		for scanner.Scan() {
			line := scanner.Bytes()
			if len(line) == 0 {
				if limited.N > 0 && read(event) {
					return response, nil
				}
				event = nil
			} else if bytes.HasPrefix(line, []byte("data:")) {
				event = append(event, bytes.TrimPrefix(line[5:], []byte(" "))...)
				event = append(event, '\n')
			}
		}
		if scanner.Err() == nil && limited.N > 0 && read(event) {
			return response, nil
		}
	} else if kind == "application/json" || kind == "" {
		data, err := io.ReadAll(limited)
		if err == nil && limited.N > 0 && read(data) {
			return response, nil
		}
	}
	return response, ErrUnavailable
}

func (s *rpcSession) invoke(ctx context.Context, method string, params any, writing bool) (json.RawMessage, error) {
	failure := ErrUnavailable
	if writing {
		failure = ErrUnconfirmed
	}
	notification := strings.HasPrefix(method, "notifications/")
	frame := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
	if !notification {
		s.seq++
		frame["id"] = s.seq
	}
	body, err := json.Marshal(frame)
	if err != nil {
		return nil, ErrArguments
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, AdsEndpoint, bytes.NewReader(body))
	if err != nil {
		return nil, ErrUnavailable
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Clarin-Meta-Studio/1.0")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if s.id != "" {
		req.Header.Set("Mcp-Session-Id", s.id)
	}
	if method != "initialize" {
		req.Header.Set("MCP-Protocol-Version", s.version)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, failure
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 401, 403:
		return nil, ErrCredentials
	case 429:
		return nil, notice("Meta alcanzó su límite de solicitudes. Espera antes de continuar.")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, failure
	}
	if notification {
		return nil, nil
	}
	response, err := decodeRPC(resp.Body, resp.Header.Get("Content-Type"), s.seq)
	if err != nil {
		return nil, failure
	}
	if response.Error != nil {
		switch response.Error.Code {
		case -32601:
			if method == "initialize" {
				return nil, nil
			}
			return nil, ErrCatalog
		case -32602:
			return nil, ErrArguments
		}
		return nil, failure
	}
	if method == "initialize" {
		session := resp.Header.Get("Mcp-Session-Id")
		if len(session) > 1024 || strings.ContainsAny(session, "\r\n") {
			return nil, ErrUnavailable
		}
		s.id = session
	}
	return response.Result, nil
}

func (c Ads) open(ctx context.Context, token string) (*rpcSession, error) {
	if !ValidToken(token) {
		return nil, ErrCredentials
	}
	s := &rpcSession{client: transport(c.HTTP), token: token, version: protocol}
	data, err := s.invoke(ctx, "initialize", map[string]any{
		"protocolVersion": protocol, "capabilities": struct{}{},
		"clientInfo": map[string]string{"name": "clarin-meta-studio", "version": "1.0.0"},
	}, false)
	if err != nil {
		return nil, err
	}
	if len(data) > 0 {
		var negotiation struct {
			Version string `json:"protocolVersion"`
		}
		if json.Unmarshal(data, &negotiation) != nil {
			return nil, ErrUnavailable
		}
		switch negotiation.Version {
		case "2025-03-26", "2025-06-18", "2025-11-25":
			s.version = negotiation.Version
		default:
			return nil, ErrUnavailable
		}
		if _, err = s.invoke(ctx, "notifications/initialized", struct{}{}, false); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (c Ads) Discover(ctx context.Context, token string) ([]Tool, error) {
	s, err := c.open(ctx, token)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	cursor := map[string]string{}
	var tools []Tool
	total := 0
	for page := 0; page < 20; page++ {
		data, err := s.invoke(ctx, "tools/list", cursor, false)
		if err != nil {
			return nil, err
		}
		total += len(data)
		if total > maxRPC || bytes.Contains(data, []byte(token)) {
			return nil, ErrUnavailable
		}
		var catalog struct {
			Tools  []Tool `json:"tools"`
			Cursor string `json:"nextCursor"`
		}
		if json.Unmarshal(data, &catalog) != nil {
			return nil, ErrUnavailable
		}
		for _, tool := range catalog.Tools {
			if seen[tool.Name] || tool.Name == readRulesName || tool.Name == changeRuleName || !toolName.MatchString(tool.Name) || len(tool.Schema) == 0 || len(tool.Schema) > 1<<20 {
				return nil, ErrCatalog
			}
			seen[tool.Name] = true
			tool.Mode = ToolMode(tool.Name)
			tools = append(tools, tool)
		}
		if catalog.Cursor == "" {
			if len(tools) == 0 {
				return nil, ErrCredentials
			}
			return tools, nil
		}
		if catalog.Cursor == cursor["cursor"] || len(catalog.Cursor) > 4096 {
			return nil, ErrCatalog
		}
		cursor["cursor"] = catalog.Cursor
	}
	return nil, ErrCatalog
}

// Only explicitly documented queries can bypass the immutable review step.
// New or unfamiliar tools receive the most restrictive treatment by default.
func ToolMode(name string) string {
	switch name {
	case readRulesName, "ads_account_get_activity_logs", "ads_catalog_event_source_get", "ads_catalog_event_source_get_catalogs", "ads_catalog_event_source_get_health", "ads_catalog_event_source_get_recommendations",
		"ads_catalog_get_data_sources", "ads_catalog_get_diagnostics", "ads_catalog_get_dynamic_ads_health", "ads_catalog_get_feed_rules", "ads_catalog_get_product_feed_upload_sessions", "ads_catalog_get_suggested_filter",
		"ads_catalog_list_catalogs", "ads_catalog_list_dpa_eligible_catalogs", "ads_catalog_list_guidance", "ads_catalog_list_product_feeds", "ads_catalog_list_product_sets", "ads_catalog_list_products", "ads_catalog_list_video_template_assets", "ads_catalog_list_video_templates",
		"ads_experiment_abtest_get_test", "ads_experiment_check_eligibility", "ads_experiment_lift_get_test", "ads_experiment_list_tests",
		"ads_get_ad_account_custom_audiences", "ads_get_ad_account_pages", "ads_get_ad_accounts", "ads_get_ad_entities", "ads_get_ad_images", "ads_get_ad_preview", "ads_get_ad_videos",
		"ads_get_creative_ads", "ads_get_creatives", "ads_get_custom_audience", "ads_get_custom_audience_adsets", "ads_get_customconversions", "ads_get_dataset_details", "ads_get_dataset_quality", "ads_get_dataset_stats", "ads_get_datasets", "ads_get_errors", "ads_get_field_context", "ads_get_help_article", "ads_get_ig_accounts", "ads_get_ig_media", "ads_get_opportunity_score", "ads_get_pages_for_business", "ads_get_user_pages",
		"ads_insights_advertiser_context", "ads_insights_anomaly_signal", "ads_insights_auction_ranking_benchmarks", "ads_insights_industry_benchmark", "ads_insights_performance_trend", "ads_library_search", "ads_pixel_event_read", "ads_pixel_parameter_read":
		return "read"
	case "ads_create_campaign", "ads_create_ad_set", "ads_create_ad", "ads_create_creative", "ads_create_upload_url":
		return "create"
	case "ads_create_custom_audience", "ads_update_custom_audience_users", "ads_update_custom_audience":
		return "audience"
	case "ads_catalog_delete_product", "ads_catalog_delete_video_template", "ads_catalog_product_feed_delete", "ads_catalog_product_feed_delete_rule", "ads_catalog_product_set_delete", "ads_delete_custom_audience", "ads_pixel_event_delete", "ads_pixel_parameter_delete":
		return "delete"
	case changeRuleName, "ads_activate_entity", "ads_boost_ig_post", "ads_update_entity", "ads_experiment_abtest_create_test", "ads_experiment_abtest_update_test", "ads_experiment_lift_create_test":
		return "spend"
	case "ads_catalog_create", "ads_catalog_create_feed_rule", "ads_catalog_create_product_feed", "ads_catalog_create_product_feed_upload_session", "ads_catalog_create_product_set", "ads_catalog_create_video_template",
		"ads_catalog_event_source_connect", "ads_catalog_event_source_disconnect", "ads_catalog_product_create", "ads_catalog_update_catalog", "ads_catalog_update_product", "ads_catalog_update_product_feed", "ads_catalog_update_product_set",
		"ads_pixel_event_create", "ads_pixel_event_update", "ads_pixel_parameter_create", "ads_pixel_parameter_update", "ads_fb_partner_permission_manager", "ads_ig_partnership_permission_manager":
		return "change"
	}
	return "spend"
}

func (t Tool) Validate(args json.RawMessage) error {
	if len(args) == 0 || len(args) > maxArguments || !json.Valid(args) {
		return ErrArguments
	}
	var input map[string]any
	if err := json.Unmarshal(args, &input); err != nil || input == nil {
		return ErrArguments
	}
	if err := validateValues(input, 0, t.Name); err != nil {
		return err
	}
	if t.Name == readRulesName || t.Name == changeRuleName {
		return ValidateRule(t.Name, args)
	}
	var spec jsonschema.Schema
	if json.Unmarshal(t.Schema, &spec) != nil {
		return ErrCatalog
	}
	// Meta's three creation tools default to a paused entity. If the
	// catalog exposes a switch, even an optional one, require the operator's
	// reviewed payload to pin it. Never add parameters after confirmation.
	if createsPaused(t.Name) {
		if err := validateCreateStatus(&spec, input); err != nil {
			return err
		}
	}
	resolved, err := spec.Resolve(nil) // No remote loader.
	if err != nil {
		return ErrCatalog
	}
	if err = resolved.Validate(input); err != nil {
		return ErrArguments
	}
	return nil
}

// Drafts may omit required fields. Never store a second credential or a
// value that the browser cannot present without rounding.
func SafeAdDraft(values map[string]any) bool { return validateValues(values, 0, "") == nil }

func createsPaused(tool string) bool {
	return tool == "ads_create_campaign" || tool == "ads_create_ad" || tool == "ads_create_ad_set"
}

func adStatusKey(key string) bool {
	return strings.EqualFold(key, "status") || strings.EqualFold(key, "initial_status") || strings.EqualFold(key, "configured_status")
}

func validateCreateStatus(root *jsonschema.Schema, input map[string]any) error {
	// Follow object-level local references and compositions only. A status
	// property on a nested targeting object does not pin the entity itself.
	seen := map[*jsonschema.Schema]bool{}
	queue := []*jsonschema.Schema{root}
	for len(queue) != 0 {
		spec := queue[0]
		queue = queue[1:]
		if spec == nil || seen[spec] {
			continue
		}
		seen[spec] = true
		for key := range spec.Properties {
			if adStatusKey(key) && input[key] != "PAUSED" {
				return notice("Selecciona En pausa antes de confirmar. La activación se realiza por separado.")
			}
		}
		queue = append(queue, spec.AllOf...)
		queue = append(queue, spec.OneOf...)
		queue = append(queue, spec.AnyOf...)
		if spec.Ref == "" {
			continue
		}
		parts := strings.Split(spec.Ref, "/")
		if len(parts) != 3 || parts[0] != "#" {
			return ErrCatalog
		}
		name := strings.ReplaceAll(strings.ReplaceAll(parts[2], "~1", "/"), "~0", "~")
		switch parts[1] {
		case "$defs":
			queue = append(queue, root.Defs[name])
		case "definitions":
			queue = append(queue, root.Definitions[name])
		default:
			return ErrCatalog
		}
	}
	return nil
}

func validateValues(data any, depth int, tool string) error {
	if depth > 22 {
		return ErrArguments
	}
	switch v := data.(type) {
	case []any:
		for _, elem := range v {
			if err := validateValues(elem, depth+1, tool); err != nil {
				return err
			}
		}
	case map[string]any:
		for key, item := range v {
			if secretName.MatchString(key) || key == "__proto__" || key == "constructor" || key == "prototype" {
				return ErrArguments
			}
			// Even if a new schema adds an opt-in active state, creation stays paused.
			if createsPaused(tool) && adStatusKey(key) && !strings.EqualFold(fmt.Sprint(item), "PAUSED") {
				return notice("Crea la campaña, el conjunto y el anuncio en pausa. Actívalos por separado.")
			}
			if err := validateValues(item, depth+1, tool); err != nil {
				return err
			}
		}
	case json.Number:
		f, err := v.Float64()
		if err != nil || f > maxSafeJSONInteger || f < -maxSafeJSONInteger {
			return ErrArguments
		}
	case float64:
		if v > maxSafeJSONInteger || v < -maxSafeJSONInteger {
			return ErrArguments
		}
	case string:
		if strings.ContainsRune(v, 0) || credentialInText.MatchString(v) {
			return ErrArguments
		}
	}
	return nil
}

type entityChange struct {
	id, status string
}

func requestedEntityChange(tool string, args json.RawMessage) entityChange {
	var change entityChange
	if createsPaused(tool) {
		change.status = "PAUSED"
		return change
	}
	if tool == "ads_activate_entity" {
		change.status = "ACTIVE"
	} else if tool != "ads_update_entity" {
		return change
	}
	var values map[string]any
	d := json.NewDecoder(bytes.NewReader(args))
	d.UseNumber()
	if d.Decode(&values) == nil {
		for _, key := range []string{"entity_id", "id"} {
			if id := fmt.Sprint(values[key]); organicID.MatchString(id) {
				change.id = id
				break
			}
		}
		if tool == "ads_update_entity" {
			for _, key := range []string{"configured_status", "status"} {
				if value, ok := values[key].(string); ok {
					change.status = strings.ToUpper(strings.TrimSpace(value))
					break
				}
			}
		}
	}
	return change
}

// A successful JSON-RPC envelope confirms transport, not the requested
// change. Look only in acknowledgements, never in diagnostic collections or
// echoed arguments. A negative acknowledgement overrides a positive one,
// including across text blocks and structuredContent.
func writeAcknowledgement(tool string, expected entityChange, v any, depth int) (confirmed, failed bool) {
	if depth > 4 {
		return false, false
	}
	switch data := v.(type) {
	case bool:
		return data, !data
	case []any:
		if len(data) == 1 {
			return writeAcknowledgement(tool, expected, data[0], depth+1)
		}
	case map[string]any:
		if expected.id != "" {
			for _, key := range []string{"id", "entity_id"} {
				if id, exists := data[key]; exists && fmt.Sprint(id) != expected.id {
					return false, true
				}
			}
		}
		if success, exists := data["success"]; exists {
			if success != true {
				return false, true
			}
			confirmed = true
		}
		if data["isError"] == true || hasWriteError(data["error"]) || hasWriteError(data["errors"]) {
			return false, true
		}
		// An ID or success flag cannot override a contradictory configured
		// state. Effective delivery can still depend on review or a parent.
		for _, k := range []string{"status", "initial_status", "configured_status"} {
			raw, exists := data[k]
			if !exists {
				continue
			}
			status, _ := raw.(string)
			status = strings.ToUpper(strings.TrimSpace(status))
			switch status {
			case "ERROR", "FAILED", "REJECTED", "FAILURE", "CANCELLED", "CANCELED":
				return false, true
			case "SUCCESS", "SUCCEEDED", "COMPLETED":
				if k == "status" {
					confirmed = true
					continue
				}
			}
			if expected.status != "" && (k != "initial_status" || createsPaused(tool)) && status != expected.status {
				return false, true
			}
		}
		confirmed = confirmed || hasWriteReceipt(tool, data)
		for _, key := range []string{"data", "result"} {
			ok, rejected := writeAcknowledgement(tool, expected, data[key], depth+1)
			if rejected {
				return false, true
			}
			confirmed = confirmed || ok
		}
	}
	return confirmed, false
}

func hasWriteError(v any) bool {
	switch val := v.(type) {
	case nil:
		return false
	case bool:
		return val
	case []any:
		return len(val) != 0
	case string:
		return strings.TrimSpace(val) != ""
	default:
		return true
	}
}

func hasWriteReceipt(tool string, data map[string]any) bool {
	// Ignore account, parent, trace and request IDs. They are not the
	// object affected by the operation.
	hasID := func(key string) bool {
		switch val := data[key].(type) {
		case json.Number:
			return organicID.MatchString(val.String())
		case string:
			return organicID.MatchString(val)
		}
		return false
	}
	if hasID("id") {
		return true
	}
	if (tool == "ads_activate_entity" || tool == "ads_update_entity") && hasID("entity_id") {
		return true
	}
	switch tool {
	case "ads_create_campaign":
		return hasID("campaign_id")
	case "ads_create_ad_set":
		return hasID("ad_set_id") || hasID("adset_id")
	case "ads_create_ad":
		return hasID("ad_id")
	case "ads_create_creative":
		return hasID("creative_id") || hasID("ad_creative_id")
	case "ads_create_custom_audience":
		return hasID("custom_audience_id") || hasID("audience_id")
	case "ads_create_upload_url":
		u, _ := data["upload_url"].(string)
		return strings.HasPrefix(u, "https://") && len(u) > len("https://")
	}
	return false
}

func (c Ads) Call(ctx context.Context, token string, tool Tool, args json.RawMessage) (Output, error) {
	var out Output
	if !toolName.MatchString(tool.Name) {
		return out, ErrCatalog
	}
	if err := tool.Validate(args); err != nil {
		return out, err
	}
	if tool.Name == readRulesName || tool.Name == changeRuleName {
		return c.CallRule(ctx, token, tool, args)
	}
	s, err := c.open(ctx, token)
	if err != nil {
		return out, err
	}
	writing := ToolMode(tool.Name) != "read"
	if writing && !c.BeforeWrite.allowed(ctx) {
		return out, errWriteRevoked
	}
	raw, err := s.invoke(ctx, "tools/call", map[string]any{"name": tool.Name, "arguments": args}, writing)
	if err != nil {
		return out, err
	}
	var response struct {
		Failure bool `json:"isError"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Structured json.RawMessage `json:"structuredContent"`
	}
	if json.Unmarshal(raw, &response) != nil || (!response.Failure && len(response.Content) == 0 && len(response.Structured) == 0) {
		if writing {
			return out, ErrUnconfirmed
		}
		return out, ErrUnavailable
	}
	if response.Failure {
		return out, notice("Meta rechazó la operación. Revisa el activo, los datos y los permisos en Meta.")
	}
	expected := requestedEntityChange(tool.Name, args)
	confirmed := !writing
	for _, block := range response.Content {
		if block.Type != "text" || strings.TrimSpace(block.Text) == "" {
			continue
		}
		// MCP servers often encode structured results in a JSON text block.
		// Apply the same redaction to that representation.
		var value any
		decoder := json.NewDecoder(strings.NewReader(block.Text))
		decoder.UseNumber()
		if json.Valid([]byte(block.Text)) && decoder.Decode(&value) == nil {
			if writing {
				ok, failed := writeAcknowledgement(tool.Name, expected, value, 0)
				if failed {
					return Output{}, ErrUnconfirmed
				}
				confirmed = confirmed || ok
			}
			if b, e := json.Marshal(redactOutput(value, token)); e == nil {
				block.Text = string(b)
			}
		}
		cleaned := credentialInText.ReplaceAllString(strings.ReplaceAll(block.Text, token, "[oculto]"), "[oculto]")
		out.Text = append(out.Text, cleaned)
	}
	if len(response.Structured) > 0 && string(response.Structured) != "null" {
		var v any
		decoder := json.NewDecoder(bytes.NewReader(response.Structured))
		decoder.UseNumber()
		if decoder.Decode(&v) == nil && v != nil {
			if writing {
				ok, failed := writeAcknowledgement(tool.Name, expected, v, 0)
				if failed {
					return Output{}, ErrUnconfirmed
				}
				confirmed = confirmed || ok
			}
			out.Data, _ = json.Marshal(redactOutput(v, token))
		}
	}
	if !confirmed || (len(out.Text) == 0 && len(out.Data) == 0) {
		if writing {
			return out, ErrUnconfirmed
		}
		return out, ErrUnavailable
	}
	return out, nil
}

func redactOutput(v any, token string) any {
	switch x := v.(type) {
	case []any:
		for i, k := range x {
			x[i] = redactOutput(k, token)
		}
	case map[string]any:
		for k, value := range x {
			if secretName.MatchString(k) || strings.Contains(k, token) || k == "__proto__" || k == "constructor" || k == "prototype" {
				delete(x, k)
				continue
			}
			x[k] = redactOutput(value, token)
		}
	case string:
		return credentialInText.ReplaceAllString(strings.ReplaceAll(x, token, "[oculto]"), "[oculto]")
	case json.Number:
		// JavaScript cannot preserve all integer IDs from Meta. Protect the
		// exact digits before either JSON representation reaches a browser.
		if token != "" && strings.Contains(x.String(), token) {
			return "[oculto]"
		}
		if n, err := x.Float64(); err != nil || n > maxSafeJSONInteger || n < -maxSafeJSONInteger {
			return x.String()
		}
	}
	return v
}
