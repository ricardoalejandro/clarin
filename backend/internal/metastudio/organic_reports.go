package metastudio

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const recentPostLimit = 25

// Use the same feed and bounds when discovering recent posts and when
// independently verifying a particular post before requesting its metrics.
func (g Organic) recentFeed(ctx context.Context, user string, page organicPage, platform, fields string, dst any) error {
	edge := page.ID + "/posts"
	grant := page.token
	if platform == "instagram" {
		edge = page.InstagramID + "/media"
		grant = user
	}
	params := url.Values{"limit": {strconv.Itoa(recentPostLimit)}, "fields": {fields}}
	return g.graph(ctx, grant, http.MethodGet, edge, params, dst)
}

func reportCreatedAt(raw string) string {
	for _, format := range []string{time.RFC3339, "2006-01-02T15:04:05-0700"} {
		if parsed, err := time.Parse(format, raw); err == nil {
			return parsed.UTC().Format(time.RFC3339)
		}
	}
	return ""
}

func reportPermalink(raw, domain string, secrets ...string) string {
	u, ok := publicOrganicURL(raw)
	if !ok {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host != domain && host != "www."+domain && !(domain == "facebook.com" && host == "m.facebook.com") {
		return ""
	}
	return displayOrganic(raw, secrets...)
}

// Read only Page-owned posts or the connected professional account's feed.
// Request aggregate counts, never comment bodies or reacting users.
func (g Organic) Recent(ctx context.Context, token string, p Page, platform string) ([]PostReport, error) {
	page, err := g.authorize(ctx, token, p.ID, p.InstagramID, platform, false)
	if err != nil {
		return nil, err
	}
	secrets := []string{token, page.token, g.AppSecret, g.proof(token), g.proof(page.token)}
	reports := make([]PostReport, 0, recentPostLimit)
	if platform == "instagram" {
		var response struct {
			Data []struct {
				ID        string `json:"id"`
				Caption   string `json:"caption"`
				Timestamp string `json:"timestamp"`
				Permalink string `json:"permalink"`
				Media     string `json:"media_type"`
				Product   string `json:"media_product_type"`
				Likes     int    `json:"like_count"`
				Comments  int    `json:"comments_count"`
			} `json:"data"`
		}
		fields := "id,caption,timestamp,permalink,media_type,media_product_type,like_count,comments_count"
		if err = g.recentFeed(ctx, token, page, platform, fields, &response); err != nil {
			return nil, err
		}
		if response.Data == nil {
			return nil, ErrUnavailable
		}
		for _, item := range response.Data[:min(len(response.Data), recentPostLimit)] {
			if !organicID.MatchString(item.ID) || item.Product == "AD" {
				continue
			}
			kind := item.Media
			if item.Product == "REELS" || item.Product == "STORY" {
				kind = item.Product
			}
			switch kind {
			case "REELS", "STORY", "IMAGE", "VIDEO", "CAROUSEL_ALBUM":
			default:
				kind = "MEDIA"
			}
			reports = append(reports, PostReport{ID: item.ID, Text: displayOrganic(item.Caption, secrets...), CreatedAt: reportCreatedAt(item.Timestamp),
				MediaType: kind, Permalink: reportPermalink(item.Permalink, "instagram.com", secrets...), Likes: max(0, item.Likes), Comments: max(0, item.Comments)})
		}
		return reports, nil
	}
	type summary struct {
		Summary struct {
			Total int `json:"total_count"`
		} `json:"summary"`
	}
	var response struct {
		Data []struct {
			ID          string  `json:"id"`
			Text        string  `json:"message"`
			CreatedAt   string  `json:"created_time"`
			Permalink   string  `json:"permalink_url"`
			Likes       summary `json:"reactions"`
			Comments    summary `json:"comments"`
			Attachments struct {
				Data []struct {
					Type string `json:"media_type"`
				} `json:"data"`
			} `json:"attachments"`
		} `json:"data"`
	}
	fields := "id,message,created_time,permalink_url,attachments.limit(1){media_type},reactions.type(LIKE).limit(0).summary(total_count),comments.limit(0).summary(total_count)"
	if err = g.recentFeed(ctx, token, page, platform, fields, &response); err != nil {
		return nil, err
	}
	if response.Data == nil {
		return nil, ErrUnavailable
	}
	for _, item := range response.Data[:min(len(response.Data), recentPostLimit)] {
		if !validPagePost(page.ID, item.ID) {
			continue
		}
		kind := "TEXT"
		if len(item.Attachments.Data) > 0 {
			kind = strings.ToUpper(item.Attachments.Data[0].Type)
			switch kind {
			case "PHOTO", "VIDEO", "ALBUM", "LINK", "REEL", "REELS":
			default:
				kind = "MEDIA"
			}
		}
		permalink := reportPermalink(item.Permalink, "facebook.com", secrets...)
		if permalink == "" && strings.HasPrefix(item.ID, page.ID+"_") {
			permalink = "https://www.facebook.com/" + item.ID
		}
		reports = append(reports, PostReport{ID: item.ID, Text: displayOrganic(item.Text, secrets...), CreatedAt: reportCreatedAt(item.CreatedAt), Permalink: permalink,
			MediaType: kind, Likes: max(0, item.Likes.Summary.Total), Comments: max(0, item.Comments.Summary.Total)})
	}
	return reports, nil
}
