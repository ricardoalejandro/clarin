package metastudio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

const (
	readAdsRulesFixture = `{"asset_type":"ad_account","business_id":"777","asset_id":"act_888"}`
	budgetRuleFixture   = `{"asset_type":"ad_account","business_id":"777","asset_id":"act_888","action":"edit_budget","trigger_type":"percentage_change","threshold":20,"status":"active"}`
	pauseCatalogFixture = `{"asset_type":"catalog","business_id":"777","asset_id":"888","action":"edit_catalog_products","trigger_type":"active_spend_gate","status":"paused"}`
)

func TestRuleToolsAndIntent(t *testing.T) {
	tools := RuleTools()
	if len(tools) != 2 || tools[0].Name != "clarin_read_ads_rules" || tools[0].Mode != "read" || tools[1].Name != "clarin_change_ads_rule" || tools[1].Mode != "spend" {
		t.Fatal("incorrect rule capabilities")
	}
	for i, input := range []string{readAdsRulesFixture, budgetRuleFixture} {
		if err := tools[i].Validate(json.RawMessage(input)); err != nil {
			t.Fatal(err)
		}
		if err := ValidateRule(tools[i].Name, json.RawMessage(input)); err != nil {
			t.Fatal(err)
		}
	}
	for _, action := range []string{"all", "create_campaign", "create_ad_set", "create_ad", "edit_targeting", "edit_creative", "edit_status"} {
		args := fmt.Sprintf(`{"asset_type":"ad_account","business_id":"777","asset_id":"888","action":%q,"trigger_type":"always","status":"paused"}`, action)
		if err := ValidateRule(tools[1].Name, json.RawMessage(args)); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range []string{pauseCatalogFixture, strings.Replace(pauseCatalogFixture, "edit_catalog_products", "edit_catalog_product_sets", 1),
		strings.NewReplacer("edit_catalog_products", "all", "active_spend_gate", "always").Replace(pauseCatalogFixture)} {
		if err := ValidateRule(tools[1].Name, json.RawMessage(args)); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range []string{readAdsRulesFixture, "null", "[]", budgetRuleFixture + "{}",
		strings.Replace(budgetRuleFixture, "act_888", "../888", 1),
		strings.Replace(budgetRuleFixture, "act_888", "act_act_888", 1),
		strings.Replace(budgetRuleFixture, "percentage_change", "always", 1),
		strings.Replace(budgetRuleFixture, "edit_budget", "create_ad", 1),
		strings.Replace(budgetRuleFixture, "active", "Active", 1),
		strings.Replace(budgetRuleFixture, `"threshold":20,`, "", 1),
		strings.Replace(budgetRuleFixture, "20", `"20"`, 1),
		strings.Replace(budgetRuleFixture, "20", "20.4", 1),
		strings.Replace(budgetRuleFixture, "20", "null", 1),
		strings.Replace(budgetRuleFixture, "20", "-1", 1),
		strings.Replace(budgetRuleFixture, "20", "9007199254740992", 1),
		strings.Replace(budgetRuleFixture, "20", `20,"threshold":25`, 1),
		strings.Replace(budgetRuleFixture, "20", `20,"budget_dimension":"yearly"`, 1),
		strings.Replace(budgetRuleFixture, "20", `20,"access_token":"hidden"`, 1),
		strings.Replace(pauseCatalogFixture, "888", "act_888", 1),
		strings.Replace(pauseCatalogFixture, "catalog", "ad_account", 1),
		strings.Replace(pauseCatalogFixture, "active_spend_gate", "always", 1),
		strings.Replace(pauseCatalogFixture, `"paused"`, `"paused","threshold":1`, 1),
		strings.Replace(pauseCatalogFixture, `"paused"`, `"paused","budget_dimension":"daily"`, 1),
	} {
		if err := ValidateRule(changeRuleName, json.RawMessage(args)); err == nil {
			t.Error("invalid rule accepted")
		}
	}
	if ValidateRule(readRulesName, json.RawMessage(budgetRuleFixture)) == nil || ValidateRule("other", json.RawMessage(readAdsRulesFixture)) == nil {
		t.Fatal("unauthorized operation shape")
	}
	forged := tools[1]
	forged.Mode = "read"
	c := Ads{HTTP: &http.Client{Transport: metaRoundTrip(func(*http.Request) (*http.Response, error) { t.Fatal("validation reached provider"); return nil, nil })}}
	if _, err := c.CallRule(context.Background(), testAdsToken, forged, json.RawMessage(budgetRuleFixture)); !errors.Is(err, ErrCatalog) {
		t.Fatal("spend rule issued as read")
	}
}

func TestRuleReadProjectsSafeFields(t *testing.T) {
	calls := 0
	c := Ads{HTTP: &http.Client{Transport: metaRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.String() != "https://ads-api.facebook.com/v25.0/marketing-api/businesses/777/accounts/act_888/ads_mcp_rules" || r.Body != nil || r.Header.Get("Authorization") != "Bearer "+testAdsToken {
			t.Fatal("incorrect read endpoint or authentication")
		}
		return adsResponse(200, `{"data":[{"id":456,"action":"future_action","trigger_type":"always","status":"active","business_id":"777","metadata":{"access_token":"provider-secret"},"message":"meta-ads-test-user"}],"paging":{"next":"https://other.invalid/?access_token=provider-secret"}}`), nil
	})}}
	output, err := c.CallRule(context.Background(), testAdsToken, RuleTools()[0], json.RawMessage(readAdsRulesFixture))
	if err != nil || calls != 1 || !strings.Contains(string(output.Data), "future_action") || strings.Contains(string(output.Data), "provider-secret") || strings.Contains(string(output.Data), testAdsToken) {
		t.Fatal("unsafe or incomplete rule read")
	}
}

func TestRuleBudgetMappingAndResult(t *testing.T) {
	for _, spec := range []struct{ trigger, key, dimension string }{
		{"percentage_change", "max_percentage", "both"}, {"absolute_change", "max_amount_cents", "daily"}, {"absolute_max", "max_value_cents", "lifetime"},
	} {
		args := strings.Replace(budgetRuleFixture, "percentage_change", spec.trigger, 1)
		if spec.dimension != "both" {
			args = strings.Replace(args, "20", `20,"budget_dimension":"`+spec.dimension+`"`, 1)
		}
		calls := 0
		c := Ads{HTTP: &http.Client{Transport: metaRoundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Method != "POST" || r.URL.String() != rulesRoot+"marketing-api/businesses/777/accounts/act_888/ads_mcp_rules" ||
				r.Header.Get("Authorization") != "Bearer "+testAdsToken || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
				t.Fatal("incorrect budget write endpoint")
			}
			if err := r.ParseForm(); err != nil || len(r.PostForm) != 4 || r.PostForm.Get("action") != "edit_budget" || r.PostForm.Get("status") != "active" || r.PostForm.Get("trigger_type") != spec.trigger {
				t.Fatal("unexpected write form")
			}
			var metadata map[string]any
			if err := json.Unmarshal([]byte(r.PostForm.Get("metadata")), &metadata); err != nil || len(metadata) != 2 || metadata[spec.key] != float64(20) || metadata["budget_dimension"] != spec.dimension {
				t.Fatal("wrong budget dimension or amount")
			}
			return adsResponse(200, fmt.Sprintf(`{"rules":[{"action":"edit_budget","trigger_type":%q,"status":"active","metadata":%q}]}`, spec.trigger, r.PostForm.Get("metadata"))), nil
		})}}
		output, err := c.CallRule(context.Background(), testAdsToken, RuleTools()[1], json.RawMessage(args))
		if err != nil || calls != 1 || !strings.Contains(string(output.Data), spec.key) {
			t.Fatalf("budget not confirmed %v", err)
		}
	}
}

func TestRulePausedCatalogRemovedAndAccountKept(t *testing.T) {
	account := `{"asset_type":"ad_account","business_id":"777","asset_id":"888","action":"all","trigger_type":"always","status":"paused"}`
	for _, spec := range []struct {
		input, body string
		want        error
	}{
		{pauseCatalogFixture, `{"rules":[]}`, nil},
		{pauseCatalogFixture, `{"data":[{"action":"edit_catalog_products","trigger_type":"active_spend_gate","status":"active"}]}`, ErrUnconfirmed},
		{account, `{"data":[]}`, ErrUnconfirmed},
		{account, `[{"action":"all","trigger_type":"always","business_id":"777","status":"paused"}]`, nil},
		{account, `[{"action":"all","trigger_type":"always","business_id":"999","status":"paused"}]`, ErrUnconfirmed},
	} {
		calls := 0
		c := Ads{HTTP: &http.Client{Transport: metaRoundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			if err := r.ParseForm(); err != nil || len(r.PostForm) != 3 || r.PostForm.Get("status") != "paused" || r.PostForm.Has("metadata") {
				t.Fatal("unexpected pause request")
			}
			if spec.input == pauseCatalogFixture && r.URL.String() != rulesRoot+"catalog/businesses/777/product_catalogs/888/ads_mcp_rules" {
				t.Fatal("incorrect catalog endpoint")
			}
			return adsResponse(200, spec.body), nil
		})}}
		_, err := c.CallRule(context.Background(), testAdsToken, RuleTools()[1], json.RawMessage(spec.input))
		if !errors.Is(err, spec.want) || calls != 1 {
			t.Fatalf("unexpected pause state %v", err)
		}
	}
}

func TestRuleNoRetryOrLeakedErrors(t *testing.T) {
	for _, spec := range []struct {
		input  string
		status int
		body   string
		want   error
	}{
		{budgetRuleFixture, 400, `{"error":{"code":10,"message":"provider-secret"}}`, errRulesEnrollment},
		{pauseCatalogFixture, 403, `{"title":"provider-secret","detail":"provider-secret","status":403}`, errRulesEnrollment},
		{pauseCatalogFixture, 401, `{"title":"provider-secret","status":401}`, ErrCredentials},
		{pauseCatalogFixture, 422, `{"title":"provider-secret","status":422}`, errRuleCombination},
		{budgetRuleFixture, 200, `{"rules":[{"action":"edit_budget","trigger_type":"percentage_change","status":"active","metadata":{"max_percentage":30}}]}`, ErrUnconfirmed},
		{budgetRuleFixture, 200, `{"rules":[{"action":"edit_budget","trigger_type":"percentage_change","status":"active","metadata":{"max_percentage":20,"budget_dimension":"daily"}}]}`, ErrUnconfirmed},
		{budgetRuleFixture, 200, `{"success":true}`, ErrUnconfirmed},
		{budgetRuleFixture, 200, strings.Repeat("x", (1<<20)+1), ErrUnconfirmed},
		{budgetRuleFixture, 302, "", ErrUnconfirmed},
		{budgetRuleFixture, 500, `{"error":{"code":10}}`, ErrUnconfirmed},
		{budgetRuleFixture, 0, "", ErrUnconfirmed},
	} {
		calls := 0
		c := Ads{HTTP: &http.Client{Transport: metaRoundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls > 1 {
				t.Fatal("duplicate request")
			}
			if spec.status == 0 {
				return nil, errors.New("provider-secret")
			}
			response := adsResponse(spec.status, spec.body)
			response.Header.Set("Location", "https://other.invalid/")
			return response, nil
		})}}
		result, err := c.CallRule(context.Background(), testAdsToken, RuleTools()[1], json.RawMessage(spec.input))
		if !errors.Is(err, spec.want) || calls != 1 || len(result.Data) != 0 || strings.Contains(Feedback(err), "provider-secret") {
			t.Fatalf("unsafe error for status %d", spec.status)
		}
	}
}
