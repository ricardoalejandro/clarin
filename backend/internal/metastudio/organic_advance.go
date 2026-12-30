package metastudio

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	instagramContainerWait = time.Second
	instagramVideoWait     = time.Minute
	facebookUploadWait     = time.Second
	facebookPhaseWait      = 15 * time.Second
)

// MinimumWait counts the mandatory waits before the final authorized step,
// even when Meta finishes processing immediately. Private references keep
// the original extension until the worker resolves them to signed URLs.
func (p Post) MinimumWait() time.Duration {
	if p.Platform == "facebook" {
		if p.Format == "reel" {
			return facebookUploadWait + 2*facebookPhaseWait
		}
		return 0
	}
	var wait time.Duration
	if p.Format == "carousel" {
		wait = instagramContainerWait // Parent after all children are ready.
	}
	for _, media := range p.Media {
		var kind string
		if file, private := strings.CutPrefix(media, "asset:"); private {
			kind = mediaPathKind(file)
		} else {
			kind = mediaKind(media)
		}
		if kind == "video" {
			wait += instagramVideoWait
		} else {
			wait += instagramContainerWait
		}
	}
	return wait
}

// Persist only provider IDs and progress. The seal binds every transition to
// this exact post, API version and authorization, even after a worker restart.
type organicCursor struct {
	Step     string   `json:"step"`
	Object   string   `json:"object"`
	Children []string `json:"children,omitempty"`
	Checks   int      `json:"checks,omitempty"`
	Seal     string   `json:"seal,omitempty"`
}

func (g Organic) signCursor(token string, p Post, c organicCursor) string {
	c.Seal = ""
	mac := hmac.New(sha256.New, []byte(g.AppSecret))
	_ = json.NewEncoder(mac).Encode([]any{"clarin:organic:v1", g.Version, token, p, c})
	return hex.EncodeToString(mac.Sum(nil))
}

func (g Organic) decodeCursor(token string, p Post, raw json.RawMessage) (organicCursor, error) {
	var c organicCursor
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" || string(raw) == "{}" {
		return c, nil
	}
	if len(raw) > 2048 {
		return c, errOrganicCursor
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&c) != nil || decoder.Decode(&struct{}{}) != io.EOF || !organicID.MatchString(c.Object) ||
		!hmac.Equal([]byte(c.Seal), []byte(g.signCursor(token, p, c))) {
		return organicCursor{}, errOrganicCursor
	}
	return c, nil
}

func (g Organic) wait(token string, p Post, c organicCursor, delay time.Duration) (OrganicProgress, error) {
	c.Seal = g.signCursor(token, p, c)
	state, err := json.Marshal(c)
	if err != nil {
		return OrganicProgress{}, ErrUnconfirmed
	}
	return OrganicProgress{State: state, Wait: delay, AwaitingConfirmation: c.Step == "fb_check_publish"}, nil
}

// Advance refreshes the Page grant before every step, performs at most one
// external write and never retries it. Callers must persist the returned state
// atomically and abandon a lease with an uncertain result.
func (g Organic) Advance(ctx context.Context, token string, p Post, state json.RawMessage) (OrganicProgress, error) {
	var empty OrganicProgress
	if err := p.Validate(); err != nil {
		return empty, err
	}
	c, err := g.decodeCursor(token, p, state)
	if err != nil {
		return empty, err
	}
	page, err := g.authorize(ctx, token, p.PageID, p.InstagramID, p.Platform, true)
	if err != nil {
		if c.Step == "fb_check_publish" {
			return empty, ErrUnconfirmed
		}
		return empty, err
	}
	// Never post a connection credential embedded in a draft or its media.
	for _, value := range append([]string{p.Text, p.Link, p.AltText}, p.Media...) {
		decoded, _ := url.QueryUnescape(value)
		for _, secret := range []string{token, page.token, g.AppSecret} {
			if secret != "" && (strings.Contains(value, secret) || strings.Contains(decoded, secret)) {
				return empty, ErrArguments
			}
		}
	}
	if p.Platform == "instagram" {
		return g.advanceInstagram(ctx, token, page, p, c)
	}
	if p.Format == "reel" {
		return g.advanceFacebookReel(ctx, token, page, p, c)
	}
	if c.Step != "" {
		return empty, errOrganicCursor
	}
	return g.publishPage(ctx, page, p)
}

func (g Organic) publishPage(ctx context.Context, page organicPage, p Post) (OrganicProgress, error) {
	endpoint := p.PageID + "/feed"
	fields := url.Values{"published": {"true"}}
	if p.Format == "photo" {
		endpoint = p.PageID + "/photos"
		fields.Set("url", p.Media[0])
		if p.Text != "" {
			fields.Set("caption", p.Text)
		}
		if p.AltText != "" {
			fields.Set("alt_text_custom", p.AltText)
		}
	} else {
		if p.Text != "" {
			fields.Set("message", p.Text)
		}
		if p.Format == "link" {
			fields.Set("link", p.Link)
		}
	}
	var res struct {
		ID     string `json:"id"`
		PostID string `json:"post_id"`
	}
	if err := g.graph(ctx, page.token, http.MethodPost, endpoint, fields, &res); err != nil {
		return OrganicProgress{}, err
	}
	id := res.ID
	if p.Format == "photo" {
		id = res.PostID
	}
	if !validPagePost(p.PageID, id) {
		return OrganicProgress{}, ErrUnconfirmed
	}
	return OrganicProgress{PublishedID: id}, nil
}

func validPagePost(page, id string) bool {
	return organicID.MatchString(strings.TrimPrefix(id, page+"_"))
}

func (g Organic) advanceInstagram(ctx context.Context, token string, page organicPage, p Post, c organicCursor) (OrganicProgress, error) {
	var empty OrganicProgress
	if err := page.ValidateInstagramFormat(p.Format); err != nil {
		return empty, err
	}
	if c.Step != "" {
		if c.Step != "ig_child" && c.Step != "ig_container" {
			return empty, errOrganicCursor
		}
		var status struct {
			ID     string `json:"id"`
			Status string `json:"status_code"`
		}
		if err := g.graph(ctx, page.token, http.MethodGet, c.Object, url.Values{"fields": {"status_code"}}, &status); err != nil {
			return empty, err
		}
		if status.ID != "" && status.ID != c.Object {
			return empty, errOrganicCursor
		}
		switch status.Status {
		case "FINISHED":
		case "IN_PROGRESS":
			if c.Checks >= 4 {
				return empty, notice("Instagram sigue procesando el archivo. Revisa los requisitos antes de crear otra publicación.")
			}
			c.Checks++
			return g.wait(token, p, c, time.Minute)
		case "EXPIRED", "ERROR":
			return empty, errOrganicMedia
		case "PUBLISHED":
			return empty, ErrUnconfirmed
		default:
			return empty, ErrUnavailable
		}
		if c.Step == "ig_container" {
			var published struct {
				ID string `json:"id"`
			}
			if err := g.graph(ctx, page.token, http.MethodPost, p.InstagramID+"/media_publish", url.Values{"creation_id": {c.Object}}, &published); err != nil {
				return empty, err
			}
			if !organicID.MatchString(published.ID) || published.ID == c.Object {
				return empty, ErrUnconfirmed
			}
			return OrganicProgress{PublishedID: published.ID}, nil
		}
		c.Children = append(c.Children, c.Object)
	}
	fields := url.Values{}
	children := p.Format == "carousel"
	step := "ig_container"
	delay := instagramContainerWait
	if children && len(c.Children) == len(p.Media) {
		fields.Set("media_type", "CAROUSEL")
		fields.Set("children", strings.Join(c.Children, ","))
	} else {
		if len(c.Children) >= len(p.Media) {
			return empty, errOrganicCursor
		}
		file := p.Media[len(c.Children)]
		video := mediaKind(file) == "video"
		if video {
			fields.Set("video_url", file)
			delay = instagramVideoWait
		} else {
			fields.Set("image_url", file)
		}
		switch p.Format {
		case "carousel":
			step = "ig_child"
			fields.Set("is_carousel_item", "true")
			if video {
				fields.Set("media_type", "VIDEO")
			}
		case "reel":
			fields.Set("media_type", "REELS")
		case "story":
			fields.Set("media_type", "STORIES")
		case "photo":
			if p.AltText != "" {
				fields.Set("alt_text", p.AltText)
			}
		}
	}
	if step == "ig_container" && p.Text != "" {
		fields.Set("caption", p.Text)
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := g.graph(ctx, page.token, http.MethodPost, p.InstagramID+"/media", fields, &created); err != nil {
		return empty, err
	}
	if !organicID.MatchString(created.ID) {
		return empty, ErrUnconfirmed
	}
	for _, id := range c.Children {
		if id == created.ID {
			return empty, ErrUnconfirmed
		}
	}
	return g.wait(token, p, organicCursor{Step: step, Object: created.ID, Children: c.Children}, delay)
}

func (g Organic) advanceFacebookReel(ctx context.Context, token string, page organicPage, p Post, c organicCursor) (OrganicProgress, error) {
	var empty OrganicProgress
	endpoint := p.PageID + "/video_reels"
	switch c.Step {
	case "":
		var init struct {
			VideoID string `json:"video_id"`
		}
		if err := g.graph(ctx, page.token, http.MethodPost, endpoint, url.Values{"upload_phase": {"start"}}, &init); err != nil {
			return empty, err
		}
		if !organicID.MatchString(init.VideoID) {
			return empty, ErrUnconfirmed
		}
		return g.wait(token, p, organicCursor{Step: "fb_upload", Object: init.VideoID}, facebookUploadWait)
	case "fb_upload":
		// Deliberately ignore upload_url in the provider response. Only this
		// versioned, official endpoint may receive the Page authorization header.
		target := "https://" + organicUploadHost + "/video-upload/" + g.Version + "/" + c.Object
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, nil)
		if err != nil {
			return empty, ErrArguments
		}
		req.Header.Set("Authorization", "OAuth "+page.token)
		req.Header.Set("file_url", p.Media[0])
		var uploaded struct {
			Success bool `json:"success"`
		}
		if err = g.execute(req, &uploaded); err != nil {
			return empty, err
		}
		if !uploaded.Success {
			return empty, ErrUnconfirmed
		}
		return g.wait(token, p, organicCursor{Step: "fb_check_upload", Object: c.Object}, facebookPhaseWait)
	case "fb_check_upload", "fb_check_publish":
		return g.checkFacebookReel(ctx, token, page, p, c)
	}
	return empty, errOrganicCursor
}

func (g Organic) checkFacebookReel(ctx context.Context, token string, page organicPage, p Post, c organicCursor) (OrganicProgress, error) {
	var empty OrganicProgress
	type phase struct {
		Status        string `json:"status"`
		PublishStatus string `json:"publish_status"`
		Error         any    `json:"error"`
		Errors        []any  `json:"errors"`
	}
	var result struct {
		ID     string `json:"id"`
		Status struct {
			Video      string `json:"video_status"`
			Upload     phase  `json:"uploading_phase"`
			Processing phase  `json:"processing_phase"`
			Publishing phase  `json:"publishing_phase"`
		} `json:"status"`
	}
	confirm := c.Step == "fb_check_publish"
	err := g.graph(ctx, page.token, http.MethodGet, c.Object, url.Values{"fields": {"status"}}, &result)
	if err != nil || (result.ID != "" && result.ID != c.Object) {
		if confirm {
			return empty, ErrUnconfirmed
		}
		if err != nil {
			return empty, err
		}
		return empty, errOrganicCursor
	}
	status := result.Status
	for _, stage := range []phase{status.Upload, status.Processing, status.Publishing} {
		// Processing errors may be reported even with status=not_started.
		if stage.Error != nil || len(stage.Errors) != 0 || stage.Status == "error" || stage.Status == "failed" || stage.PublishStatus == "error" {
			return empty, errOrganicMedia
		}
	}
	switch status.Video {
	case "error", "expired", "failed", "upload_failed":
		return empty, errOrganicMedia
	}
	// Meta uses "complete" in examples and "completed" in its phase schema.
	done := func(status string) bool { return status == "complete" || status == "completed" }
	if confirm {
		if status.Publishing.PublishStatus == "published" || (done(status.Publishing.Status) && status.Publishing.PublishStatus == "") {
			return OrganicProgress{PublishedID: c.Object}, nil
		}
	} else {
		if status.Publishing.Status != "" && status.Publishing.Status != "not_started" || status.Publishing.PublishStatus == "published" {
			return empty, ErrUnconfirmed
		}
		if done(status.Upload.Status) || (status.Video == "ready" && status.Upload.Status == "") {
			fields := url.Values{"video_id": {c.Object}, "upload_phase": {"finish"}, "video_state": {"PUBLISHED"}}
			if p.Text != "" {
				fields.Set("description", p.Text)
			}
			var finished struct {
				Success bool `json:"success"`
			}
			if err = g.graph(ctx, page.token, http.MethodPost, p.PageID+"/video_reels", fields, &finished); err != nil {
				return empty, err
			}
			if !finished.Success {
				return empty, ErrUnconfirmed
			}
			return g.wait(token, p, organicCursor{Step: "fb_check_publish", Object: c.Object}, facebookPhaseWait)
		}
	}
	if c.Checks >= 19 {
		if confirm {
			return empty, ErrUnconfirmed
		}
		return empty, errOrganicMedia
	}
	c.Checks++
	return g.wait(token, p, c, facebookPhaseWait)
}
