package metastudio

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

const (
	organicGraphHost  = "graph.facebook.com"
	organicUploadHost = "rupload.facebook.com"
	organicBodyLimit  = 2 << 20
)

func (g Organic) proof(token string) string {
	m := hmac.New(sha256.New, []byte(g.AppSecret))
	m.Write([]byte(token))
	return hex.EncodeToString(m.Sum(nil))
}

// Only documented, definitive rejections are actionable after a POST. A
// timeout, redirect, malformed answer or unknown error must not trigger retry.
func graphFailure(write bool, status, code int, temporary bool) error {
	if write && (temporary || status >= 500 || status >= 300 && status < 400) {
		return ErrUnconfirmed
	}
	switch code {
	case 10, 102, 190, 200, 294, 299:
		return ErrCredentials
	case 4, 17, 32, 341, 613, 80004:
		return errOrganicQuota
	case 100, 368, 36000, 36001, 36003, 36004, 36005, 36006, 36007, 36008, 9004, 2207001, 2207005, 2207026:
		if write {
			return errOrganicMedia
		}
	}
	if write {
		return ErrUnconfirmed
	}
	if status == http.StatusForbidden || status == http.StatusUnauthorized {
		return ErrCredentials
	}
	if status == http.StatusTooManyRequests {
		return errOrganicQuota
	}
	return ErrUnavailable
}

func (g Organic) execute(req *http.Request, output any) error {
	write := req.Method == http.MethodPost
	if write && !g.BeforeWrite.allowed(req.Context()) {
		return errWriteRevoked
	}
	res, err := transport(g.HTTP).Do(req)
	if err != nil {
		return graphFailure(write, 0, 0, false)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, organicBodyLimit+1))
	var envelope struct {
		Error *struct {
			Code      int  `json:"code"`
			Temporary bool `json:"is_transient"`
		} `json:"error"`
	}
	if err != nil || len(raw) > organicBodyLimit || json.Unmarshal(raw, &envelope) != nil {
		return graphFailure(write, res.StatusCode, 0, false)
	}
	if envelope.Error != nil {
		return graphFailure(write, res.StatusCode, envelope.Error.Code, envelope.Error.Temporary)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 || json.Unmarshal(raw, output) != nil {
		return graphFailure(write, res.StatusCode, 0, false)
	}
	return nil
}

func (g Organic) graph(ctx context.Context, token, method, endpoint string, fields url.Values, output any) error {
	if !versionNumber.MatchString(g.Version) || !ValidToken(token) || g.AppSecret == "" {
		return ErrCredentials
	}
	target := url.URL{Scheme: "https", Host: organicGraphHost, Path: "/" + g.Version + "/" + endpoint}
	fields.Set("appsecret_proof", g.proof(token))
	var body io.Reader
	if method == http.MethodGet {
		target.RawQuery = fields.Encode()
	} else {
		body = strings.NewReader(fields.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, target.String(), body)
	if err != nil {
		return ErrArguments
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	return g.execute(req, output)
}

// A page token is retained only for the current step. Page, PostReport and
// the persisted progress state deliberately have no credential fields.
type organicPage struct {
	Page
	token string
}

var organicTask = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,64}$`)
var organicUsername = regexp.MustCompile(`^[A-Za-z0-9_.]{1,64}$`)

func (g Organic) pages(ctx context.Context, token, selected string) ([]organicPage, error) {
	fields := "id,name,tasks,instagram_business_account{id,username,account_type}"
	if selected != "" {
		fields += ",access_token"
	}
	params := url.Values{"fields": {fields}, "limit": {"100"}}
	pages := make([]organicPage, 0)
	seen := map[string]bool{}
	cursors := map[string]bool{}
	for batch := 0; batch < 10; batch++ {
		var response struct {
			Data []struct {
				ID     string   `json:"id"`
				Name   string   `json:"name"`
				Tasks  []string `json:"tasks"`
				Access string   `json:"access_token"`
				IG     *struct {
					ID       string `json:"id"`
					Username string `json:"username"`
					Type     string `json:"account_type"`
				} `json:"instagram_business_account"`
			} `json:"data"`
			Paging struct {
				Next    string `json:"next"`
				Cursors struct {
					After string `json:"after"`
				} `json:"cursors"`
			} `json:"paging"`
		}
		if err := g.graph(ctx, token, http.MethodGet, "me/accounts", params, &response); err != nil {
			return nil, err
		}
		if response.Data == nil {
			return nil, ErrUnavailable
		}
		for _, entry := range response.Data {
			if !organicID.MatchString(entry.ID) || seen[entry.ID] {
				return nil, ErrUnavailable
			}
			seen[entry.ID] = true
			if selected != "" && selected != entry.ID {
				continue
			}
			page := organicPage{Page: Page{ID: entry.ID, Name: displayOrganic(entry.Name, token, entry.Access, g.AppSecret), Tasks: []string{}}, token: entry.Access}
			for _, task := range entry.Tasks {
				if organicTask.MatchString(task) && displayOrganic(task, token, entry.Access, g.AppSecret) == task {
					page.Tasks = append(page.Tasks, task)
				}
			}
			if ig := entry.IG; ig != nil && organicID.MatchString(ig.ID) {
				page.InstagramID = ig.ID
				if ig.Type != "" {
					stories := ig.Type == "BUSINESS"
					page.InstagramStories = &stories
				}
				if organicUsername.MatchString(ig.Username) {
					page.InstagramUsername = displayOrganic(ig.Username, token, entry.Access, g.AppSecret)
				}
			}
			pages = append(pages, page)
		}
		if response.Paging.Next == "" || selected != "" && len(pages) > 0 {
			return pages, nil
		}
		// Never follow a provider-supplied URL. Only the cursor crosses pages.
		after := response.Paging.Cursors.After
		if after == "" || len(after) > 2048 || cursors[after] || displayOrganic(after, token, g.AppSecret) != after || !organicText(after, 2048) {
			return nil, ErrUnavailable
		}
		cursors[after] = true
		params.Set("after", after)
	}
	return nil, notice("La lista de páginas supera el máximo por conexión. Reduce la selección de páginas en Meta.")
}

func displayOrganic(value string, secrets ...string) string {
	for _, secret := range secrets {
		if secret != "" && strings.Contains(value, secret) {
			return ""
		}
	}
	if !organicText(value, 64000) {
		return ""
	}
	return value
}

func (g Organic) Pages(ctx context.Context, token string) ([]Page, error) {
	assets, err := g.pages(ctx, token, "")
	if err != nil {
		return nil, err
	}
	result := make([]Page, 0, len(assets))
	for _, asset := range assets {
		result = append(result, asset.Page)
	}
	return result, nil
}

func (g Organic) authorize(ctx context.Context, token, pageID, igID, platform string, write bool) (organicPage, error) {
	empty := organicPage{}
	if !organicID.MatchString(pageID) || (platform != "instagram" && platform != "facebook") ||
		(platform == "instagram" && !organicID.MatchString(igID)) {
		return empty, ErrArguments
	}
	assets, err := g.pages(ctx, token, pageID)
	if err != nil {
		return empty, err
	}
	if len(assets) != 1 || !ValidToken(assets[0].token) || (platform == "instagram" && assets[0].InstagramID != igID) {
		return empty, errOrganicAccount
	}
	page := assets[0]
	if !write {
		return page, nil
	}
	for _, task := range page.Tasks {
		switch task {
		case "CREATE_CONTENT", "MANAGE", "PROFILE_PLUS_CREATE_CONTENT", "PROFILE_PLUS_FULL_CONTROL":
			return page, nil
		}
	}
	return empty, errOrganicAccount
}
