package metastudio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type metaRoundTrip func(*http.Request) (*http.Response, error)

func (f metaRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func adsResponse(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
}

const testAdsToken = "meta-ads-test-user"
const testToolSchema = `{"type":"object","required":["name","account_id"],"properties":{"name":{"type":"string","minLength":1},"account_id":{"type":"string"},"status":{"type":"string"},"budget":{"type":"integer","minimum":1}},"additionalProperties":false}`
const testAdsFields = `{"name":"Primavera","account_id":"12345678901234567890","status":"PAUSED","budget":900}`

func TestAdsSessionPaginationSSEAndRedaction(t *testing.T) {
	calls := 0
	client := Ads{HTTP: &http.Client{Transport: metaRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != AdsEndpoint || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer "+testAdsToken {
			t.Fatal("unexpected destination")
		}
		var msg struct {
			ID     int
			Method string
			Params struct {
				Cursor, Name string
				Arguments    json.RawMessage
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			t.Fatal(err)
		}
		reply := func(raw string) *http.Response {
			return adsResponse(200, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":%s}`, msg.ID, raw))
		}
		if msg.Method != "initialize" && (r.Header.Get("Mcp-Session-Id") != "isolated" || r.Header.Get("MCP-Protocol-Version") != "2025-11-25") {
			t.Fatal("missing negotiation")
		}
		switch msg.Method {
		case "initialize":
			resp := reply(`{"protocolVersion":"2025-11-25"}`)
			resp.Header.Set("Mcp-Session-Id", "isolated")
			return resp, nil
		case "notifications/initialized":
			if msg.ID != 0 {
				t.Fatal("notification must be id-less")
			}
			return adsResponse(202, ""), nil
		case "tools/list":
			if msg.Params.Cursor == "" {
				return reply(`{"tools":[{"name":"ads_get_ad_accounts","mode":"spend","inputSchema":{"type":"object"}}],"nextCursor":"page-2"}`), nil
			}
			if msg.Params.Cursor != "page-2" {
				t.Fatal(msg.Params.Cursor)
			}
			frame := fmt.Sprintf("data: {\"jsonrpc\":\"2.0\",\"id\":%d,\n", msg.ID) +
				`data: "result":{"tools":[{"name":"ads_create_campaign","inputSchema":` + testToolSchema + `},{"name":"future_call","mode":"read","inputSchema":{"type":"object"}}]}}` + "\n\n"
			res := adsResponse(200, ": keepalive\n\ndata: {\"method\":\"notifications/progress\"}\n\n"+frame)
			res.Header.Set("Content-Type", "text/event-stream; charset=utf-8")
			return res, nil
		case "tools/call":
			if msg.Params.Name != "ads_create_campaign" || string(msg.Params.Arguments) != testAdsFields {
				t.Error("creation changed")
			}
			return reply(`{"content":[{"type":"text","text":"Bearer meta-ads-test-user https://example.org/?access_token=leak"},{"type":"text","text":"{\"id\":987654321012345678}"}],"structuredContent":{"id":987654321012345678,"token_url":"?appsecret_proof=leak","fields":[{"access_token":"leak","cookie":"leak","name":"meta-ads-test-user"}]}}`), nil
		default:
			t.Fatal(msg.Method)
			return nil, nil
		}
	})}}
	tools, err := client.Discover(t.Context(), testAdsToken)
	if err != nil || len(tools) != 3 || tools[0].Mode != "read" || tools[1].Mode != "create" || tools[2].Mode != "spend" {
		t.Fatal(err, tools)
	}
	out, err := client.Call(t.Context(), testAdsToken, tools[1], json.RawMessage(testAdsFields))
	data, _ := json.Marshal(out)
	if err != nil || calls != 7 || strings.Contains(string(data), "leak") || strings.Contains(string(data), testAdsToken) ||
		!strings.Contains(string(out.Data), `"id":"987654321012345678"`) || len(out.Text) != 2 || out.Text[1] != `{"id":"987654321012345678"}` {
		t.Fatal(err, string(data), calls)
	}
}

func TestAdsPreserveNumericPrecision(t *testing.T) {
	const raw = `{"metrics":[42,3.25,9007199254740991,-9007199254740991,9007199254740992,-9007199254740993,123456789012345678901234],"secret":71234567890002345}`
	const expected = `{"metrics":[42,3.25,9007199254740991,-9007199254740991,"9007199254740992","-9007199254740993","123456789012345678901234"],"secret":"[oculto]"}`
	var value any
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(redactOutput(value, "71234567890002345"))
	if err != nil || string(encoded) != expected {
		t.Fatal("incorrect handling of numeric IDs, metrics or credentials", err)
	}
}

// Snapshot of the seven tool guides under Meta Ads MCP > Available tools.
// Optional tools are not necessarily enabled in every account. In particular,
// a new tool with a read-like name must never inherit permission to run directly.
func TestAdsDocumentedToolModes(t *testing.T) {
	modes := map[string]string{
		"read": `
			ads_account_get_activity_logs ads_catalog_event_source_get ads_catalog_event_source_get_catalogs
			ads_catalog_event_source_get_health ads_catalog_event_source_get_recommendations
			ads_catalog_get_data_sources ads_catalog_get_diagnostics ads_catalog_get_dynamic_ads_health
			ads_catalog_get_feed_rules ads_catalog_get_product_feed_upload_sessions ads_catalog_get_suggested_filter
			ads_catalog_list_catalogs ads_catalog_list_dpa_eligible_catalogs ads_catalog_list_guidance
			ads_catalog_list_product_feeds ads_catalog_list_product_sets ads_catalog_list_products
			ads_catalog_list_video_template_assets ads_catalog_list_video_templates ads_experiment_abtest_get_test
			ads_experiment_check_eligibility ads_experiment_lift_get_test ads_experiment_list_tests
			ads_get_ad_account_custom_audiences ads_get_ad_account_pages ads_get_ad_accounts ads_get_ad_entities
			ads_get_ad_images ads_get_ad_preview ads_get_ad_videos ads_get_creative_ads ads_get_creatives
			ads_get_custom_audience ads_get_custom_audience_adsets ads_get_customconversions ads_get_dataset_details
			ads_get_dataset_quality ads_get_dataset_stats ads_get_datasets ads_get_errors ads_get_field_context
			ads_get_help_article ads_get_ig_accounts ads_get_ig_media ads_get_opportunity_score
			ads_get_pages_for_business ads_get_user_pages ads_insights_advertiser_context ads_insights_anomaly_signal
			ads_insights_auction_ranking_benchmarks ads_insights_industry_benchmark ads_insights_performance_trend
			ads_library_search ads_pixel_event_read ads_pixel_parameter_read`,
		"change": `
			ads_catalog_create ads_catalog_create_feed_rule ads_catalog_create_product_feed
			ads_catalog_create_product_feed_upload_session ads_catalog_create_product_set
			ads_catalog_create_video_template ads_catalog_event_source_connect ads_catalog_event_source_disconnect
			ads_catalog_product_create ads_catalog_update_catalog ads_catalog_update_product
			ads_catalog_update_product_feed ads_catalog_update_product_set ads_fb_partner_permission_manager
			ads_ig_partnership_permission_manager ads_pixel_event_create ads_pixel_event_update
			ads_pixel_parameter_create ads_pixel_parameter_update`,
		"spend": `
			ads_activate_entity ads_boost_ig_post ads_experiment_abtest_create_test ads_experiment_abtest_update_test
			ads_experiment_lift_create_test ads_update_entity`,
		"audience": `
			ads_create_custom_audience ads_update_custom_audience ads_update_custom_audience_users`,
		"delete": `
			ads_catalog_delete_product ads_catalog_delete_video_template ads_catalog_product_feed_delete
			ads_catalog_product_feed_delete_rule ads_catalog_product_set_delete ads_delete_custom_audience
			ads_pixel_event_delete ads_pixel_parameter_delete`,
		"create": `
			ads_create_ad ads_create_ad_set ads_create_campaign ads_create_creative ads_create_upload_url`,
	}
	seen := map[string]bool{}
	for want, names := range modes {
		for _, name := range strings.Fields(names) {
			if got := ToolMode(name); got != want || seen[name] || !ValidToolName(name) {
				t.Errorf("invalid or duplicate tool %s: got %s, expected %s", name, got, want)
			}
			seen[name] = true
		}
	}
	if len(seen) != 96 || ToolMode("ads_get_unfamiliar") != "spend" {
		t.Fatal("unexpected catalog snapshot or unsafe fallback")
	}
}

func TestAdsToolSchema(t *testing.T) {
	tl := Tool{Name: "ads_create_campaign", Schema: json.RawMessage(testToolSchema)}
	if err := tl.Validate(json.RawMessage(testAdsFields)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`[]`, `null`, `{}`, `{"name":"primavera","account_id":"10","budget":0}`, `{"name":"a","account_id":"1","status":"ACTIVE"}`, `{"name":"a","account_id":"1","budget":"200"}`, `{"name":"a","account_id":"1","extra":{}}`, `{"name":"?access_token=secret","account_id":"1"}`} {
		if tl.Validate(json.RawMessage(bad)) == nil {
			t.Error("allowed invalid", bad)
		}
	}
	tl.Schema = json.RawMessage(`{"type":"object"}`)
	for _, bad := range []string{`{"credentials":[{"Authorization":"secret"}]}`, `{"nested":{"appsecret_proof":1}}`, `{"__proto__":true}`, `{"constructor":true}`, `{"nested":[{"configured_status":"active"}]}`} {
		if tl.Validate(json.RawMessage(bad)) == nil {
			t.Error("allowed invalid", bad)
		}
	}
	tl.Schema = json.RawMessage(`{"$ref":"https://example.invalid/schema.json"}`)
	if !errors.Is(tl.Validate(json.RawMessage(testAdsFields)), ErrCatalog) {
		t.Fatal("remote schema allowed")
	}
	if Feedback(fmt.Errorf("transport includes sensitive information")) != ErrUnavailable.Error() {
		t.Fatal("raw error leaked")
	}
}

func TestAdsCreationOnlyUsesThePausedContract(t *testing.T) {
	for _, name := range []string{"ads_create_campaign", "ads_create_ad_set", "ads_create_ad"} {
		t.Run(name, func(t *testing.T) {
			// The documented tools may enforce pause internally and expose no switch.
			tool := Tool{Name: name, Schema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"}},"additionalProperties":false}`)}
			if err := tool.Validate(json.RawMessage(`{"name":"Prueba"}`)); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"status", "configured_status", "initial_status"} {
				tool.Schema = json.RawMessage(fmt.Sprintf(`{"type":"object","properties":{"%s":{"type":"string","default":"ACTIVE"}}}`, key))
				for _, bad := range []string{`{}`, `{"nested":{"status":"PAUSED"}}`, fmt.Sprintf(`{"%s":"ACTIVE"}`, key)} {
					if tool.Validate(json.RawMessage(bad)) == nil {
						t.Errorf("accepted %s for %s", bad, key)
					}
				}
				if err := tool.Validate(json.RawMessage(fmt.Sprintf(`{"%s":"PAUSED"}`, key))); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
func TestAdsCreationLocalStatus(t *testing.T) {
	tool := Tool{Name: "ads_create_ad", Schema: json.RawMessage(`{"type":"object","$defs":{"create":{"properties":{"initial_status":{"type":"string"}}}},"allOf":[{"$ref":"#/$defs/create"}]}`)}
	if err := tool.Validate(json.RawMessage(`{}`)); err == nil {
		t.Fatal("omitted pause through local definition")
	}
	if err := tool.Validate(json.RawMessage(`{"initial_status":"PAUSED"}`)); err != nil {
		t.Fatal(err)
	}
}

func TestAdsActivationReceipt(t *testing.T) {
	for _, name := range []string{"ads_activate_entity", "ads_update_entity"} {
		change := requestedEntityChange(name, json.RawMessage(`{"entity_id":"1234567890123456789"}`))
		if change.id != "1234567890123456789" {
			t.Fatal("lost entity id")
		}
		ok, failed := writeAcknowledgement(name, change, map[string]any{"result": map[string]any{"id": json.Number(change.id)}}, 0)
		if !ok || failed {
			t.Fatal("valid receipt refused")
		}
		for _, key := range []string{"id", "entity_id"} {
			if ok, failed := writeAcknowledgement(name, change, map[string]any{"success": true, "data": map[string]any{key: "1234567890123456790"}}, 0); ok || !failed {
				t.Fatal("wrong entity confirmed")
			}
		}
	}
	if ok, failed := writeAcknowledgement("ads_create_ad_set", entityChange{}, map[string]any{"campaign_id": "123"}, 0); ok || failed {
		t.Fatal("accepted parent campaign as ad set")
	}
	if ok, failed := writeAcknowledgement("ads_create_upload_url", entityChange{}, map[string]any{"upload_url": "https://example.invalid/upload"}, 0); !ok || failed {
		t.Fatal("rejected upload instructions")
	}
}

func TestAdsEntityStatusReceipts(t *testing.T) {
	const pause = `{"entity_id":"123","status":"PAUSED"}`
	const activate = `{"id":123}`
	for _, tc := range []struct {
		name, tool, args, result string
		want                     error
	}{
		{"pause still active", "ads_update_entity", pause, `{"structuredContent":{"entity_id":"123","configured_status":"ACTIVE"}}`, ErrUnconfirmed},
		{"activation still paused", "ads_activate_entity", activate, `{"structuredContent":{"success":true,"result":{"id":"123","status":"paused"}}}`, ErrUnconfirmed},
		{"text contradicts structured", "ads_activate_entity", activate, `{"content":[{"type":"text","text":"{\"data\":[{\"configured_status\":\"PAUSED\"}]}"}],"structuredContent":{"id":123,"status":"ACTIVE"}}`, ErrUnconfirmed},
		{"structured contradicts text", "ads_update_entity", pause, `{"content":[{"type":"text","text":"true"}],"structuredContent":{"result":{"data":{"status":"ENABLED"}}}}`, ErrUnconfirmed},
		{"activation by update", "ads_update_entity", `{"id":"123","configured_status":"ACTIVE"}`, `{"structuredContent":{"status":"SUCCESS","data":{"configured_status":"PAUSED"}}}`, ErrUnconfirmed},
		{"activation archived", "ads_activate_entity", activate, `{"structuredContent":{"entity_id":"123","configured_status":"ARCHIVED"}}`, ErrUnconfirmed},
		{"paused receipt", "ads_update_entity", pause, `{"structuredContent":{"id":123,"status":"SUCCESS","configured_status":"PAUSED"}}`, nil},
		{"different effective delivery", "ads_activate_entity", activate, `{"structuredContent":{"id":123,"configured_status":"ACTIVE","effective_status":"CAMPAIGN_PAUSED"}}`, nil},
		{"no status requested", "ads_update_entity", `{"id":"123","name":"Mayo"}`, `{"structuredContent":{"id":123,"configured_status":"PAUSED"}}`, nil},
		{"no status returned", "ads_update_entity", pause, `{"structuredContent":{"entity_id":"123"}}`, nil},
		{"success only", "ads_activate_entity", activate, `{"structuredContent":{"success":true}}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := Ads{HTTP: &http.Client{Transport: metaRoundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				var message struct{ Method string }
				if err := json.NewDecoder(r.Body).Decode(&message); err != nil {
					t.Fatal(err)
				}
				if calls == 1 && message.Method == "initialize" {
					return adsResponse(200, `{"jsonrpc":"2.0","id":1,"error":{"code":-32601}}`), nil
				}
				if calls != 2 || message.Method != "tools/call" {
					t.Fatal("unexpected call or retry", message.Method)
				}
				recorder := httptest.NewRecorder()
				recorder.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(recorder, `{"jsonrpc":"2.0","id":2,"result":%s}`, tc.result)
				return recorder.Result(), nil
			})}}
			tool := Tool{Name: tc.tool, Schema: json.RawMessage(`{"type":"object"}`)}
			_, err := client.Call(t.Context(), testAdsToken, tool, json.RawMessage(tc.args))
			if !errors.Is(err, tc.want) || calls != 2 {
				t.Fatalf("got %v after %d calls, want %v after one initialization and one write", err, calls, tc.want)
			}
		})
	}
}

func TestAdsStatelessUncertainAndNoRedirection(t *testing.T) {
	for _, tc := range []struct {
		code int
		body string
		want error
	}{
		{301, "", ErrUnconfirmed}, {502, "", ErrUnconfirmed}, {200, `{"id":3,"jsonrpc":"2.0","result":{}}`, ErrUnconfirmed},
		{200, `{"id":2,"jsonrpc":"2.0","result":{"structuredContent":null}}`, ErrUnconfirmed},
		{200, `{"id":2,"jsonrpc":"2.0","result":{"structuredContent":{}}}`, ErrUnconfirmed},
		{200, `{"id":2,"jsonrpc":"2.0","result":{"structuredContent":{"id":""}}}`, ErrUnconfirmed},
		{200, `{"id":2,"jsonrpc":"2.0","result":{"structuredContent":{"account_id":"998"}}}`, ErrUnconfirmed},
		{200, `{"id":2,"jsonrpc":"2.0","result":{"structuredContent":{"result":{"id":"14","status":"ACTIVE"}}}}`, ErrUnconfirmed},
		{200, `{"id":2,"jsonrpc":"2.0","result":{"structuredContent":{"result":false,"success":true}}}`, ErrUnconfirmed},
		{200, `{"id":2,"jsonrpc":"2.0","result":{"structuredContent":{"id":"765","status":"failed"}}}`, ErrUnconfirmed},
		{200, `{"id":2,"jsonrpc":"2.0","result":{"content":[{"type":"text","text":"false"}]}}`, ErrUnconfirmed},
		{200, `{"id":2,"jsonrpc":"2.0","result":{"content":[{"type":"text","text":"Not accepted"}]}}`, ErrUnconfirmed},
		{200, `{"id":2,"jsonrpc":"2.0","result":{"content":[{"type":"text","text":"false"}],"structuredContent":{"id":"31"}}}`, ErrUnconfirmed},
		{200, `{"id":2,"jsonrpc":"2.0","result":{"structuredContent":{"data":{"campaign_id":"765","status":"PAUSED"}}}}`, nil},
		{200, `{"id":2,"jsonrpc":"2.0","result":{"content":[{"type":"text","text":"{\"campaign_id\":\"9999999999999999999\"}"}]}}`, nil},
		{200, `{"id":2,"jsonrpc":"2.0","result":{"structuredContent":{"success":false}}}`, ErrUnconfirmed},
		{200, `{"id":2,"jsonrpc":"2.0","result":{"structuredContent":{"result":{"success":false}}}}`, ErrUnconfirmed},
		{200, `{"id":2,"jsonrpc":"2.0","result":{"structuredContent":{"data":{"result":[{"isError":true}]}}}}`, ErrUnconfirmed},
		{200, `{"id":2,"jsonrpc":"2.0","result":{"content":[{"type":"text","text":"{\"data\":{\"error\":\"failed\"}}"}]}}`, ErrUnconfirmed},
		{200, `{"id":2,"jsonrpc":"2.0","result":{"structuredContent":{"result":{"id":"42","diagnostics":{"error":"unrelated"}}}}}`, nil},
		{200, `{"id":2,"jsonrpc":"2.0","result":{"structuredContent":{"success":true,"diagnostics":{"error":true},"data":[{"error":true},{"error":false}]}}}`, nil},
		{200, `{"id":2,"jsonrpc":"2.0","result":{"structuredContent":{"error":{"message":"failed"}}}}`, ErrUnconfirmed},
		{200, `{"id":2,"jsonrpc":"2.0","result":{"content":[{"type":"text","text":"{\"success\":false}"}]}}`, ErrUnconfirmed},
		{200, `{"id":2,"jsonrpc":"2.0","result":{"content":[{"type":"text","text":" "},{"type":"resource"}]}}`, ErrUnconfirmed},
		{200, `{"id":2,"jsonrpc":"2.0","result":{}}`, ErrUnconfirmed}, {200, `{"id":2,"jsonrpc":"2.0","error":{"code":-32602}}`, ErrArguments}, {403, "", ErrCredentials},
	} {
		n := 0
		client := Ads{HTTP: &http.Client{Transport: metaRoundTrip(func(r *http.Request) (*http.Response, error) {
			n++
			if n == 1 {
				return adsResponse(200, `{"jsonrpc":"2.0","id":1,"error":{"code":-32601}}`), nil
			}
			if n != 2 || r.URL.Host != "mcp.facebook.com" {
				t.Fatal("write repeated or redirected")
			}
			res := adsResponse(tc.code, tc.body)
			res.Header.Set("Location", "https://example.invalid/path")
			return res, nil
		})}}
		_, err := client.Call(t.Context(), testAdsToken, Tool{Name: "ads_create_campaign", Schema: json.RawMessage(testToolSchema)}, json.RawMessage(testAdsFields))
		if !errors.Is(err, tc.want) || n != 2 {
			t.Fatal(err, n)
		}
	}
}

func TestMetaAuthorizationOptionalPermissions(t *testing.T) {
	const socialRead = "pages_show_list,pages_read_engagement,instagram_basic"
	const socialWrite = socialRead + ",pages_manage_posts,instagram_content_publish"
	for _, tc := range []struct {
		provider        string
		write, advanced bool
		config, scopes  string
	}{
		{Social, false, false, "", socialRead},
		{Social, true, false, "", socialWrite},
		{Social, false, true, "", socialRead + ",business_management"},
		{Social, true, true, "", socialWrite + ",business_management,ads_read"},
		{Social, true, true, "34567", ""},
		{Social, false, false, "34567", ""},
		{Paid, false, false, "", "ads_mcp_management ads_read"},
		{Paid, true, false, "", "ads_mcp_management ads_read ads_management"},
		{Paid, false, true, "", "ads_mcp_management ads_read pages_show_list instagram_basic business_management"},
		{Paid, true, true, "", "ads_mcp_management ads_read ads_management pages_show_list instagram_basic business_management catalog_management pages_manage_ads facebook_branded_content_ads_brand instagram_branded_content_ads_brand"},
	} {
		o := OAuth{Version: "v27.0", PublicURL: "https://crm.example.org", AdsAppID: "12345", SocialAppID: "23456", SocialSecret: "secret-fixture", SocialConfigID: tc.config}
		_, target, err := o.Begin(tc.provider, tc.write, tc.advanced)
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(target)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if q.Get("scope") != tc.scopes || q.Get("config_id") != tc.config || q.Has("scope") == q.Has("config_id") {
			t.Errorf("incorrect scopes for %s (write=%t, advanced=%t)", tc.provider, tc.write, tc.advanced)
		}
	}
}

func TestMetaAuthorizationSeparateIssuers(t *testing.T) {
	o := OAuth{Version: "v27.0", PublicURL: "https://crm.example.org/", AdsAppID: "12345", SocialAppID: "23456", SocialSecret: "secret-fixture"}
	for _, p := range []string{Paid, Social} {
		login, target, err := o.Begin(p, true, true)
		dest, _ := url.Parse(target)
		q := dest.Query()
		if err != nil || !ValidState(login.State) || q.Get("state") != login.State || dest.Host != "www.facebook.com" || q.Get("redirect_uri") != "https://crm.example.org/api/meta/oauth/callback" || strings.Contains(target, o.SocialSecret) {
			t.Fatal("authorization")
		}
		if p == Paid && (q.Get("code_challenge") != Hash(login.Verifier) || q.Get("resource") != AdsEndpoint || !strings.Contains(q.Get("scope"), "ads_mcp_management")) {
			t.Fatal("bad PKCE")
		}
		if p == Social && (q.Has("code_challenge") || !strings.Contains(q.Get("scope"), "instagram_content_publish")) {
			t.Fatal("bad social scopes")
		}
		login.Code = "synthetic-auth-code"
		o.HTTP = &http.Client{Transport: metaRoundTrip(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != "https://graph.facebook.com/v27.0/oauth/access_token" || r.Method != "POST" || r.ParseForm() != nil || r.Form.Get("code") != login.Code {
				t.Fatal("bad token request")
			}
			if p == Paid && (r.Form.Has("client_secret") || r.Form.Get("code_verifier") != login.Verifier || r.Form.Get("client_id") != o.AdsAppID) {
				t.Fatal("PKCE grant")
			}
			if p == Social && (r.Form.Has("code_verifier") || r.Form.Get("client_secret") != o.SocialSecret || r.Form.Get("client_id") != o.SocialAppID) {
				t.Fatal("app grant")
			}
			return adsResponse(200, `{"access_token":"user-secret-test","expires_in":"3600"}`), nil
		})}
		g, err := o.Exchange(context.Background(), login)
		if err != nil || g.Expires != 3600 || g.Deadline() == nil {
			t.Fatal("bad response", err)
		}
		login.Redirect = "https://example.invalid"
		if _, err = o.Exchange(t.Context(), login); err == nil {
			t.Fatal("accepted changed redirect")
		}
	}
	for _, bad := range []string{"http://example.org", "https://user@example.com", "https://example.com/?a=b", "https://example.com/path", "//example.com"} {
		o.PublicURL = bad
		if o.Ready(Paid) {
			t.Fatal("untrusted URL", bad)
		}
	}
}
