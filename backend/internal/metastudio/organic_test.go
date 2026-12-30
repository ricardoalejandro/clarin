package metastudio

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

const (
	fixtureUser  = "user-token-fixture"
	fixturePage  = "page-token-fixture"
	fixtureApp   = "app-secret-fixture"
	fixturePhoto = "https://cdn.example.com/casa.jpg?size=1080"
	fixtureVideo = "https://cdn.example.com/video.mp4"
	fixturePages = `{"data":[{"id":"123","name":"Casa","tasks":["CREATE_CONTENT","ANALYZE"],"access_token":"page-token-fixture","instagram_business_account":{"id":"456","username":"casa","account_type":"BUSINESS"}}]}`
)

type organicRoundTrip func(*http.Request) (*http.Response, error)

func (f organicRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func organicResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{"Content-Type": {"application/json"}}}
}

type graphStep struct {
	method, endpoint string
	fields           url.Values
	body             string
}

func graphFixture(t *testing.T, steps ...graphStep) (Organic, func() int) {
	t.Helper()
	n := 0
	client := &http.Client{Transport: organicRoundTrip(func(r *http.Request) (*http.Response, error) {
		if n >= len(steps) {
			t.Fatal("unexpected extra request")
		}
		step := steps[n]
		n++
		host, authorization, token := organicGraphHost, "Bearer ", fixturePage
		if strings.HasPrefix(step.endpoint, "video-upload/") {
			host = organicUploadHost
			authorization = "OAuth "
		}
		if step.endpoint == "me/accounts" || (step.method == "GET" && step.endpoint == "456/media") {
			token = fixtureUser
		}
		if r.URL.Scheme != "https" || r.URL.Host != host || r.URL.Path != "/v27.0/"+step.endpoint && !(host == organicUploadHost && r.URL.Path == "/"+step.endpoint) || r.Method != step.method {
			t.Fatalf("unexpected request at step %d", n)
		}
		if r.Header.Get("Authorization") != authorization+token || strings.Contains(r.URL.String(), fixtureUser) || strings.Contains(r.URL.String(), fixturePage) {
			t.Fatalf("authorization mismatch at %d", n)
		}
		if host == organicUploadHost {
			if r.Header.Get("file_url") != fixtureVideo || r.Body != nil {
				t.Fatal("reel must use hosted transfer")
			}
		} else {
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			mac := hmac.New(sha256.New, []byte(fixtureApp))
			mac.Write([]byte(token))
			if r.Form.Get("appsecret_proof") != hex.EncodeToString(mac.Sum(nil)) || r.Form.Has("access_token") {
				t.Fatal("missing proof or token in form")
			}
			for k := range step.fields {
				if r.Form.Get(k) != step.fields.Get(k) {
					t.Fatalf("field %s at step %d", k, n)
				}
			}
		}
		return organicResponse(200, step.body), nil
	})}
	return Organic{HTTP: client, AppSecret: fixtureApp, Version: "v27.0"}, func() int { return n }
}

func pageStep() graphStep { return graphStep{"GET", "me/accounts", nil, fixturePages} }
func igStatus(id, status string) graphStep {
	return graphStep{"GET", id, url.Values{"fields": {"status_code"}}, fmt.Sprintf(`{"id":%q,"status_code":%q}`, id, status)}
}

func checkPublic(t *testing.T, data any) {
	t.Helper()
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{fixtureApp, fixtureUser, fixturePage, fixtureVideo, fixturePhoto, "access_token", "appsecret_proof", "provider-secret"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("sensitive response or state")
		}
	}
}

func advanceStep(t *testing.T, g Organic, p Post, cursor json.RawMessage) OrganicProgress {
	t.Helper()
	step, err := g.Advance(context.Background(), fixtureUser, p, cursor)
	if err != nil {
		t.Fatal(err)
	}
	if step.PublishedID == "" && (len(step.State) == 0 || step.Wait <= 0) {
		t.Fatal("missing bounded continuation")
	}
	checkPublic(t, step)
	return step
}

func TestOrganicValidation(t *testing.T) {
	ig := Post{Platform: "instagram", PageID: "123", InstagramID: "456", Format: "photo", Media: []string{fixturePhoto}}
	if err := ig.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"http://cdn.example.com/a.jpg", "https://localhost/a.jpg", "https://127.0.0.1/a.jpg", "https://[::1]/a.jpg",
		"https://127.1/a.jpg", "https://private.lan/a.jpg", "https://user@cdn.example.com/a.jpg", "https://cdn.example.com:8080/a.jpg",
		"https://cdn.example.com/a.jpg?%61ccess_token=abc", "https://cdn.example.com/a.jpg?api_key=secret", "https://cdn.example.com/a%0D%0A.jpg",
		"https://cdn.example.com/a.jpg#fragment", "https://cdn.example.com/a.png", "https://cdn.example.com/a.mov", "https://cdn.example.com/a.svg"} {
		p := ig
		p.Media = []string{raw}
		if p.Validate() == nil {
			t.Error("accepted invalid Instagram photo URL")
		}
	}
	for _, invalid := range []func(*Post){
		func(p *Post) { p.Format = "story"; p.Text = "caption" }, func(p *Post) { p.Format = "carousel" },
		func(p *Post) { p.PageID = "../assets" }, func(p *Post) { p.InstagramID = "" }, func(p *Post) { p.Text = strings.Repeat("é", 2201) },
		func(p *Post) { p.Text = strings.Repeat("#evento ", 31) }, func(p *Post) { p.Text = strings.Repeat("@persona ", 21) },
		func(p *Post) { p.AltText = strings.Repeat("a", 1001) }, func(p *Post) { p.Format = "reel"; p.Media = []string{fixtureVideo}; p.AltText = "alt" },
		func(p *Post) { p.Platform = "other" }, func(p *Post) { p.Text = "access_token=provider-secret" }, func(p *Post) { p.Media = nil },
		func(p *Post) { p.Format = "carousel"; p.Media = make([]string, 21) }, func(p *Post) { p.Link = "https://example.com" },
	} {
		p := ig
		invalid(&p)
		if p.Validate() == nil {
			t.Error("accepted unsupported post")
		}
	}
}

func TestOrganicPagesAndFreshPageGrant(t *testing.T) {
	first := `{"data":[{"id":"888","name":"Una","tasks":["ANALYZE"]}],"paging":{"next":"https://other.invalid/steal?access_token=provider-secret","cursors":{"after":"cursor_2"}}}`
	g, calls := graphFixture(t, graphStep{"GET", "me/accounts", nil, first}, graphStep{"GET", "me/accounts", url.Values{"after": {"cursor_2"}}, fixturePages})
	pages, err := g.Pages(context.Background(), fixtureUser)
	if err != nil || len(pages) != 2 || calls() != 2 || pages[1].InstagramID != "456" || pages[1].InstagramUsername != "casa" || pages[1].Name != "Casa" {
		t.Fatalf("bad page list %v", err)
	}
	checkPublic(t, pages)
	p := Post{Platform: "instagram", PageID: "123", InstagramID: "456", Format: "photo", Media: []string{fixturePhoto}}
	for _, changed := range []string{strings.ReplaceAll(fixturePages, "456", "789"), strings.ReplaceAll(fixturePages, "CREATE_CONTENT", "MODERATE"), strings.ReplaceAll(fixturePages, fixturePage, ""), `{"data":[]}`} {
		g, calls = graphFixture(t, graphStep{"GET", "me/accounts", nil, changed})
		if _, err = g.Advance(context.Background(), fixtureUser, p, nil); !errors.Is(err, errOrganicAccount) || calls() != 1 {
			t.Fatal("used stale Page authorization")
		}
	}
}

func TestOrganicFacebookPosts(t *testing.T) {
	for _, format := range []string{"text", "link", "photo"} {
		p := Post{Platform: "facebook", Format: format, PageID: "123", Text: "Agenda abierta"}
		expected := graphStep{"POST", "123/feed", url.Values{"published": {"true"}, "message": {p.Text}}, `{"id":"123_5678"}`}
		if format == "link" {
			p.Link = "https://events.example.com/programa?ref=web"
			expected.fields.Set("link", p.Link)
		}
		if format == "photo" {
			p.Media = []string{fixturePhoto}
			p.AltText = "Casa"
			expected = graphStep{"POST", "123/photos", url.Values{"url": {fixturePhoto}, "caption": {p.Text}, "alt_text_custom": {"Casa"}}, `{"id":"789","post_id":"123_5678"}`}
		}
		g, calls := graphFixture(t, pageStep(), expected)
		step := advanceStep(t, g, p, json.RawMessage("{}"))
		if calls() != 2 || step.PublishedID != "123_5678" {
			t.Fatal("post not confirmed")
		}
	}
}

func TestOrganicInstagramCarousel(t *testing.T) {
	p := Post{Platform: "instagram", PageID: "123", InstagramID: "456", Format: "carousel", Text: "Visítanos", Media: []string{fixturePhoto, fixtureVideo}}
	g, calls := graphFixture(t,
		pageStep(), graphStep{"POST", "456/media", url.Values{"image_url": {fixturePhoto}, "is_carousel_item": {"true"}, "caption": {""}}, `{"id":"601"}`},
		pageStep(), igStatus("601", "FINISHED"), graphStep{"POST", "456/media", url.Values{"video_url": {fixtureVideo}, "media_type": {"VIDEO"}, "is_carousel_item": {"true"}}, `{"id":"602"}`},
		pageStep(), igStatus("602", "IN_PROGRESS"),
		pageStep(), igStatus("602", "FINISHED"), graphStep{"POST", "456/media", url.Values{"children": {"601,602"}, "media_type": {"CAROUSEL"}, "caption": {p.Text}}, `{"id":"603"}`},
		pageStep(), igStatus("603", "FINISHED"), graphStep{"POST", "456/media_publish", url.Values{"creation_id": {"603"}}, `{"id":"604"}`},
		pageStep(), igStatus("603", "PUBLISHED"))
	step := advanceStep(t, g, p, nil)
	if calls() != 2 || step.Wait != time.Second {
		t.Fatal("first image")
	}
	altered := p
	altered.Text = "Otro contenido"
	if _, err := g.Advance(context.Background(), fixtureUser, altered, step.State); !errors.Is(err, errOrganicCursor) {
		t.Fatal("state reused for another draft")
	}
	tampered := json.RawMessage(strings.Replace(string(step.State), `"601"`, `"999"`, 1))
	if _, err := g.Advance(context.Background(), fixtureUser, p, tampered); !errors.Is(err, errOrganicCursor) {
		t.Fatal("accepted changed provider ID")
	}
	if _, err := g.Advance(context.Background(), "other-user-token", p, step.State); !errors.Is(err, errOrganicCursor) {
		t.Fatal("reused state across connections")
	}
	step = advanceStep(t, g, p, step.State)
	if calls() != 5 || step.Wait != time.Minute {
		t.Fatal("second item")
	}
	step = advanceStep(t, g, p, step.State)
	if calls() != 7 || step.Wait != time.Minute {
		t.Fatal("in progress caused a write")
	}
	step = advanceStep(t, g, p, step.State)
	if calls() != 10 {
		t.Fatal("carousel parent")
	}
	if final := advanceStep(t, g, p, step.State); calls() != 13 || final.PublishedID != "604" {
		t.Fatal("publish")
	}
	if _, err := g.Advance(context.Background(), fixtureUser, p, step.State); !errors.Is(err, ErrUnconfirmed) || calls() != 15 {
		t.Fatal("published container reused")
	}
}

func TestOrganicInstagramStoriesCheckCurrentAccount(t *testing.T) {
	creator := pageStep()
	creator.body = strings.Replace(fixturePages, "BUSINESS", "MEDIA_CREATOR", 1)
	unknown := pageStep()
	unknown.body = strings.Replace(fixturePages, `,"account_type":"BUSINESS"`, "", 1)
	g, calls := graphFixture(t, creator, unknown, pageStep(), creator)
	for _, want := range []string{"false", "", "true"} {
		pages, err := g.Pages(t.Context(), fixtureUser)
		if err != nil || len(pages) != 1 {
			t.Fatalf("catalog discovery failed: %v", err)
		}
		checkPublic(t, pages)
		b, err := json.Marshal(pages[0])
		var fields map[string]json.RawMessage
		if err != nil || json.Unmarshal(b, &fields) != nil || string(fields["instagram_stories"]) != want {
			t.Fatalf("expected story eligibility %q", want)
		}
	}
	// The last catalog allowed stories but the live account is now a creator.
	p := Post{Platform: "instagram", PageID: "123", InstagramID: "456", Format: "story", Media: []string{fixturePhoto}}
	if _, err := g.Advance(t.Context(), fixtureUser, p, nil); err == nil || !strings.Contains(Feedback(err), "cuenta comercial") || calls() != 4 {
		t.Fatal("story eligibility must be checked again before sending to Instagram")
	}
}

func TestOrganicInstagramPhotoReelStory(t *testing.T) {
	for _, format := range []string{"photo", "reel", "story"} {
		p := Post{Platform: "instagram", PageID: "123", InstagramID: "456", Format: format, Media: []string{fixturePhoto}}
		expected := url.Values{}
		switch format {
		case "photo":
			p.AltText = "Acceso"
			expected.Set("alt_text", "Acceso")
			expected.Set("image_url", fixturePhoto)
		case "story":
			expected.Set("media_type", "STORIES")
			expected.Set("image_url", fixturePhoto)
		case "reel":
			p.Media = []string{fixtureVideo}
			expected.Set("media_type", "REELS")
			expected.Set("video_url", fixtureVideo)
		}
		g, calls := graphFixture(t, pageStep(), graphStep{"POST", "456/media", expected, `{"id":"111"}`},
			pageStep(), igStatus("111", "ERROR"), pageStep(), igStatus("111", "EXPIRED"))
		step := advanceStep(t, g, p, nil)
		if step.Wait != p.MinimumWait() {
			t.Fatalf("minimum for %s does not match the first status check", format)
		}
		for range 2 {
			if _, err := g.Advance(context.Background(), fixtureUser, p, step.State); !errors.Is(err, errOrganicMedia) {
				t.Fatal("terminal container should be abandoned")
			}
		}
		if calls() != 6 {
			t.Fatal("retried a write")
		}
	}
}

func TestOrganicFacebookReel(t *testing.T) {
	p := Post{Platform: "facebook", PageID: "123", Format: "reel", Text: "Nuestra historia", Media: []string{fixtureVideo}}
	status := func(phase string) graphStep {
		return graphStep{"GET", "765", url.Values{"fields": {"status"}}, fmt.Sprintf(`{"id":"765","status":{"uploading_phase":{"status":"complete"},"publishing_phase":{"status":%q}}}`, phase)}
	}
	g, calls := graphFixture(t,
		pageStep(), graphStep{"POST", "123/video_reels", url.Values{"upload_phase": {"start"}}, `{"video_id":"765","upload_url":"https://other.invalid/steal"}`},
		pageStep(), graphStep{"POST", "video-upload/v27.0/765", nil, `{"success":true}`},
		pageStep(), status("not_started"), graphStep{"POST", "123/video_reels", url.Values{"video_id": {"765"}, "video_state": {"PUBLISHED"}, "description": {p.Text}, "upload_phase": {"finish"}}, `{"success":true}`},
		pageStep(), status("in_progress"), pageStep(), status("complete"))
	var state json.RawMessage
	var required time.Duration
	for _, count := range []int{2, 4, 7, 9, 11} {
		result := advanceStep(t, g, p, state)
		if count <= 7 {
			required += result.Wait
		}
		if count != calls() || (count == 11) != (result.PublishedID == "765") || (count == 7 || count == 9) != result.AwaitingConfirmation {
			t.Fatal("wrong number of writes or premature confirmation")
		}
		state = result.State
	}
	if required != p.MinimumWait() {
		t.Fatal("minimum for a reel must include the first check after publication")
	}
}

func TestOrganicPostUncertaintyAndSecrets(t *testing.T) {
	for _, status := range []int{0, 200, 201, 302, 403, 429, 500, 502, 503} {
		calls := 0
		g := Organic{Version: "v27.0", AppSecret: fixtureApp, HTTP: &http.Client{Transport: organicRoundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return organicResponse(200, fixturePages), nil
			}
			if calls > 2 {
				t.Fatal("unexpected retry or redirect")
			}
			if status == 0 {
				return nil, fmt.Errorf("provider-secret")
			}
			body := `{"error":{"code":99999,"message":"provider-secret"}}`
			if status == 200 {
				body = `{"id":"777_888"}`
			}
			if status == 201 {
				body = "corrupt provider-secret"
			}
			res := organicResponse(status, body)
			res.Header.Set("Location", "https://another.invalid")
			return res, nil
		})}}
		post := Post{Platform: "facebook", Format: "text", PageID: "123", Text: "Hola"}
		if _, err := g.Advance(context.Background(), fixtureUser, post, nil); !errors.Is(err, ErrUnconfirmed) || calls != 2 {
			t.Fatalf("unknown POST result %d", status)
		}
	}
}

func TestOrganicReports(t *testing.T) {
	g, calls := graphFixture(t,
		pageStep(), graphStep{"GET", "123/posts", nil, `{"data":[{"id":"123_789","permalink_url":"https://facebook.com.other.invalid/hijack","message":"Nueva sede","created_time":"2026-10-04T13:00:00+0000","attachments":{"data":[{"media_type":"photo"}]},"comments":{"summary":{"total_count":4}},"reactions":{"summary":{"total_count":12}}},{"id":"666_123","message":"Foreign Page"}]}`},
		pageStep(), graphStep{"GET", "456/media", nil, `{"data":[{"id":"888","caption":"page-token-fixture","permalink":"javascript:alert(1)","timestamp":"2026-10-04T12:55:00Z","media_type":"VIDEO","media_product_type":"REELS","like_count":7,"comments_count":2},{"id":"777","media_product_type":"AD"}]}`})
	page := Page{ID: "123", InstagramID: "456"}
	fb, err := g.Recent(context.Background(), fixtureUser, page, "facebook")
	if err != nil || len(fb) != 1 || fb[0].Likes != 12 || fb[0].Comments != 4 || fb[0].CreatedAt != "2026-10-04T13:00:00Z" || fb[0].Permalink != "https://www.facebook.com/123_789" {
		t.Fatal("Facebook report rejected")
	}
	ig, err := g.Recent(context.Background(), fixtureUser, page, "instagram")
	if err != nil || len(ig) != 1 || ig[0].Likes != 7 || ig[0].Comments != 2 || ig[0].MediaType != "REELS" || ig[0].Text != "" || ig[0].Permalink != "" || calls() != 4 {
		t.Fatal("Instagram report rejected")
	}
	checkPublic(t, fb)
	checkPublic(t, ig)
}
func TestOrganicReelNestedProcessingErrorAndCompletedStatus(t *testing.T) {
	p := Post{Platform: "facebook", PageID: "123", Format: "reel", Media: []string{fixtureVideo}}
	g, calls := graphFixture(t,
		pageStep(), graphStep{"GET", "765", nil, `{"status":{"uploading_phase":{"status":"completed"},"processing_phase":{"status":"not_started","error":{"message":"provider-secret"}}}}`},
		pageStep(), graphStep{"GET", "765", nil, `{"status":{"uploading_phase":{"status":"completed"},"processing_phase":{"status":"completed"}}}`},
		graphStep{"POST", "123/video_reels", nil, `{"success":true}`},
		pageStep(), graphStep{"GET", "765", nil, `{"status":{"publishing_phase":{"status":"completed","publish_status":"published"}}}`})
	state, err := g.wait(fixtureUser, p, organicCursor{Object: "765", Step: "fb_check_upload"}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = g.Advance(context.Background(), fixtureUser, p, state.State); !errors.Is(err, errOrganicMedia) || calls() != 2 {
		t.Fatal("nested error missed")
	}
	if Feedback(err) != errOrganicMedia.Error() {
		t.Fatal("operator notice not safe")
	}
	step := advanceStep(t, g, p, state.State)
	if final := advanceStep(t, g, p, step.State); calls() != 7 || final.PublishedID != "765" {
		t.Fatal("published reel not recognized")
	}
}

func TestMetaPrivateReferenceAndTitles(t *testing.T) {
	if _, ok := publicOrganicURL("https://app.example.org/api/meta/media/eaa00000-1000-4000-8000-000000000010.jpg?sig=eaa0000000000000000000000000000000"); !ok {
		t.Fatal("rejected private media starting with lowercase hex sequence")
	}
	for _, title := range []string{"", "EAA000000000000000000000000000000000000", "access_token=demo", "Bearer very-long-credential", "sk-0000000000000000000000000"} {
		if ValidTitle(title) {
			t.Error("unexpected title")
		}
	}
	if !ValidTitle("Edición de primavera") {
		t.Fatal("normal title rejected")
	}
}
