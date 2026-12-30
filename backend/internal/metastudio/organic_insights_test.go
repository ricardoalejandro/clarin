package metastudio

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	igInsightID   = "987654321012345678"
	igInsightFeed = `{"data":[{"id":"987654321012345678","media_product_type":"REELS","owner":{"id":"456"}}]}`
	fbInsightFeed = `{"data":[{"id":"123_52"}]}`
	igMetrics     = "views,viewers,total_interactions,shares,saved"
	fbMetrics     = "post_media_view,post_total_media_view_unique,post_reactions_like_total,post_reactions_love_total,post_reactions_wow_total"
)

type insightStep struct {
	edge, grant, field, value, response string
	status                              int
}

func insightSource(t *testing.T, steps ...insightStep) Organic {
	t.Helper()
	n := 0
	client := Organic{Version: "v27.0", AppSecret: fixtureApp}
	client.HTTP = &http.Client{Transport: organicRoundTrip(func(req *http.Request) (*http.Response, error) {
		if n >= len(steps) {
			t.Fatal("unexpected extra lookup")
		}
		step := steps[n]
		n++
		query := req.URL.Query()
		if req.Method != http.MethodGet || req.URL.Scheme != "https" || req.URL.Host != organicGraphHost ||
			req.URL.Path != "/v27.0/"+step.edge || req.Header.Get("Authorization") != "Bearer "+step.grant ||
			query.Has("access_token") || query.Get("appsecret_proof") != client.proof(step.grant) {
			t.Fatalf("incorrect origin or grant on call %d", n)
		}
		if step.field != "" && query.Get(step.field) != step.value {
			t.Fatalf("unexpected query on call %d", n)
		}
		if step.field == "fields" && query.Get("limit") != "25" || step.field == "metric" && query.Get("period") != "lifetime" {
			t.Fatalf("incorrect bounds or period on call %d", n)
		}
		res := organicResponse(step.status, step.response)
		if step.status == 302 {
			res.Header.Set("Location", "https://example.invalid/other")
		}
		return res, nil
	})}
	t.Cleanup(func() {
		if n != len(steps) {
			t.Errorf("got %d calls, expected %d", n, len(steps))
		}
	})
	return client
}

func insightSteps(ig bool, feed string) []insightStep {
	list := insightStep{"123/posts", fixturePage, "fields", "id", feed, 200}
	if ig {
		list = insightStep{"456/media", fixtureUser, "fields", "id,media_product_type,owner", feed, 200}
	}
	return []insightStep{{"me/accounts", fixtureUser, "", "", fixturePages, 200}, list}
}

func TestOrganicInsightsGrantsAndLifetimeCounts(t *testing.T) {
	for _, tc := range []struct {
		network, id, ig, grant, feed, metrics, body string
		want                                        map[string]int64
	}{
		{"facebook", "123_52", "", fixturePage, fbInsightFeed, fbMetrics, `{"data":[
			{"name":"post_media_view","id":"123_52/insights/post_media_view/lifetime","period":"lifetime","values":[{"value":640}]},
			{"name":"post_total_media_view_unique","period":"lifetime","values":[{"value":456}]},
			{"name":"post_reactions_like_total","period":"lifetime","values":[{"value":0}]},
			{"name":"post_reactions_wow_total","period":"day","values":[{"value":5}]},
			{"name":"post_impressions","period":"lifetime","values":[{"value":7}]}
		],"paging":{"next":"https://example.org/?access_token=provider-secret"}}`,
			map[string]int64{"post_media_view": 640, "post_total_media_view_unique": 456, "post_reactions_like_total": 0}},
		{"instagram", igInsightID, "456", fixtureUser, igInsightFeed, igMetrics, `{"data":[
			{"name":"views","id":"987654321012345678/insights/views/lifetime","period":"lifetime","values":[{"value":824}],"title":"provider-secret"},
			{"name":"viewers","period":"lifetime","values":[{"value":422}]},
			{"name":"total_interactions","period":"lifetime","values":[{"value":32}]},
			{"name":"shares","period":"lifetime","values":[{"value":0}]},
			{"name":"saved","period":"lifetime","values":[{"value":8}]},
			{"name":"total_views","period":"lifetime","values":[{"value":90000}]}
		]}`, map[string]int64{"views": 824, "viewers": 422, "total_interactions": 32, "shares": 0, "saved": 8}},
	} {
		t.Run(tc.network, func(t *testing.T) {
			steps := append(insightSteps(tc.ig != "", tc.feed), insightStep{tc.id + "/insights", tc.grant, "metric", tc.metrics, tc.body, 200})
			g := insightSource(t, steps...)
			now := time.Now()
			out, err := g.Insights(t.Context(), fixtureUser, Page{ID: "123", InstagramID: "456"}, tc.network, tc.id)
			if err != nil || out.PostID != tc.id || out.PageID != "123" || out.InstagramID != tc.ig || out.Platform != tc.network ||
				out.Period != "lifetime" || out.CheckedAt.Before(now) || !reflect.DeepEqual(out.Metrics, tc.want) {
				t.Fatal("mismatched result", err)
			}
			checkPublic(t, out)
		})
	}
}

func TestOrganicInsightsNeverQueryAnUnverifiedPost(t *testing.T) {
	p := Page{ID: "123", InstagramID: "456"}
	for _, tc := range []struct {
		name, platform, id, feed string
		want                     error
	}{
		{"different account", "instagram", "777", igInsightFeed, errInsightPost},
		{"foreign creator", "instagram", igInsightID, strings.Replace(igInsightFeed, "456\"", "455\"", 1), errInsightOwner},
		{"missing owner", "instagram", igInsightID, strings.Replace(igInsightFeed, "owner", "other", 1), errInsightOwner},
		{"advertisement", "instagram", igInsightID, strings.Replace(igInsightFeed, "REELS", "AD", 1), errInsightPost},
		{"not a recent post", "facebook", "123_59", fbInsightFeed, errInsightPost},
		{"duplicate", "facebook", "123_52", `{"data":[{"id":"123_52"},{"id":"123_52"}]}`, errInsightPost},
		{"past first page", "facebook", "123_52", `{"data":[` + strings.Repeat(`{"id":"123_51"},`, 25) + `{"id":"123_52"}]}`, errInsightPost},
		{"incomplete", "facebook", "123_52", `{"data":null}`, ErrUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := insightSource(t, insightSteps(tc.platform == "instagram", tc.feed)...)
			if _, err := g.Insights(t.Context(), fixtureUser, p, tc.platform, tc.id); !errors.Is(err, tc.want) {
				t.Fatal("unexpected disposition", err)
			}
		})
	}
	for _, post := range []string{"", "124_53", "123_52/insights", "../me", "123_54?fields=other", "0"} {
		g := insightSource(t)
		if _, err := g.Insights(t.Context(), fixtureUser, p, "facebook", post); err != ErrArguments {
			t.Fatal("accepted malformed or foreign post")
		}
	}
	for _, tc := range []struct{ platform, post, original, replacement string }{
		{"facebook", "123_52", "ANALYZE", "MODERATE"},
		{"instagram", igInsightID, "456", "555"},
		{"facebook", "123_52", "123", "999"},
	} {
		grant := strings.Replace(fixturePages, tc.original, tc.replacement, 1)
		g := insightSource(t, insightStep{"me/accounts", fixtureUser, "", "", grant, 200})
		if _, err := g.Insights(t.Context(), fixtureUser, p, tc.platform, tc.post); err == nil {
			t.Fatal("accepted revoked capability or changed profile")
		}
	}
}

func TestOrganicInsightsAbsentDistinctFromZeroAndNoLeakedErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{200, `{"data":[]}`, nil},
		{200, `{"data":[
			{"name":"views","period":"lifetime","values":[{"value":null}]},
			{"name":"viewers","period":"lifetime","values":[{"value":-1}]},
			{"name":"total_interactions","period":"lifetime","values":[]},
			{"name":"shares","period":"lifetime","values":[{"value":{"people":100}}]},
			{"name":"saved","period":"lifetime","values":[{"value":9007199254740993}]}
		]}`, nil},
		{200, `{"data":[{"name":"views","id":"111/insights/views/lifetime","period":"lifetime","values":[{"value":51}]}]}`, ErrUnavailable},
		{200, `{"data":[{"name":"views","period":"lifetime","values":[{"value":51}]},{"name":"views","period":"lifetime","values":[{"value":1}]}]}`, ErrUnavailable},
		{403, `{"error":{"code":10,"message":"provider-secret"}}`, errInsightIG},
		{429, `{"error":{"code":4,"message":"provider-secret"}}`, errOrganicQuota},
		{302, `{}`, ErrUnavailable},
	} {
		steps := append(insightSteps(true, igInsightFeed), insightStep{igInsightID + "/insights", fixtureUser, "metric", igMetrics, tc.body, tc.status})
		g := insightSource(t, steps...)
		out, err := g.Insights(t.Context(), fixtureUser, Page{ID: "123", InstagramID: "456"}, "instagram", igInsightID)
		if !errors.Is(err, tc.want) || len(out.Metrics) != 0 || err != nil && strings.Contains(Feedback(err), "provider-secret") {
			t.Fatal("unsuitable result", err)
		}
		if err == nil {
			raw, _ := json.Marshal(out)
			if !strings.Contains(string(raw), `"metrics":{}`) {
				t.Fatal("no data must not imply zero")
			}
		}
	}
}

func TestInsightPermissionsAreOptionalAndNetworkSpecific(t *testing.T) {
	o := OAuth{Version: "v27.0", PublicURL: "https://crm.example.org", AdsAppID: "12345", SocialAppID: "23456", SocialSecret: fixtureApp}
	const standard = "pages_show_list,pages_read_engagement,instagram_basic"
	for _, tc := range []struct {
		flags InsightPermissions
		extra string
	}{
		{InsightPermissions{}, ""},
		{InsightPermissions{Facebook: true}, ",read_insights"},
		{InsightPermissions{Instagram: true}, ",instagram_manage_insights"},
		{InsightPermissions{Facebook: true, Instagram: true}, ",read_insights,instagram_manage_insights"},
	} {
		_, raw, err := o.BeginWithInsights(Social, false, false, tc.flags)
		u, parseErr := url.Parse(raw)
		if err != nil || parseErr != nil || u.Query().Get("scope") != standard+tc.extra {
			t.Fatal("unexpected social grant")
		}
	}
	flags := InsightPermissions{Instagram: true}
	if _, _, err := o.BeginWithInsights(Paid, true, true, flags); err != ErrArguments {
		t.Fatal("accepted social metrics for Ads")
	}
	o.SocialConfigID = "123456"
	if _, _, err := o.BeginWithInsights(Social, true, true, flags); err != ErrArguments {
		t.Fatal("overrode the login configuration")
	}
}
