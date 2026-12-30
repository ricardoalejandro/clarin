package metastudio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Only return the requested publication's bounded lifetime counts. Do not
// forward raw metric descriptions, paging links, account data or HTTP errors.
type PostInsights struct {
	Platform    string           `json:"platform"`
	PageID      string           `json:"page_id"`
	InstagramID string           `json:"instagram_id"`
	PostID      string           `json:"post_id"`
	Period      string           `json:"period"`
	CheckedAt   time.Time        `json:"checked_at"`
	Metrics     map[string]int64 `json:"metrics"`
}

var (
	errInsightPost  = notice("La publicación ya no aparece entre las recientes de este perfil. Actualiza la lista.")
	errInsightOwner = notice("Meta no pudo confirmar que esta cuenta de Instagram sea la creadora de la publicación.")
	errInsightTask  = notice("Meta requiere la tarea de análisis de esta página. Revisa tu acceso en Meta Business Suite.")
	errInsightFB    = notice("Meta no autorizó las estadísticas de la página. En Conexiones, renueva el acceso con las estadísticas de Facebook.")
	errInsightIG    = notice("Meta no autorizó las estadísticas de Instagram. Revisa ese permiso en Conexiones. Si usas Business Manager, Meta puede exigir permisos adicionales.")
)

type insightsResponse struct {
	Data []struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Period string `json:"period"`
		Values []struct {
			Value json.RawMessage `json:"value"`
		} `json:"values"`
	} `json:"data"`
}

func (response insightsResponse) counts(postID string, names []string) (map[string]int64, error) {
	if response.Data == nil {
		return nil, ErrUnavailable
	}
	values := make(map[string]int64, len(names))
	for _, metric := range response.Data {
		if metric.Period != "lifetime" || !slices.Contains(names, metric.Name) {
			continue
		}
		if metric.ID != "" && metric.ID != postID+"/insights/"+metric.Name+"/lifetime" {
			return nil, ErrUnavailable
		}
		if len(metric.Values) != 1 {
			continue
		}
		var value *int64
		if json.Unmarshal(metric.Values[0].Value, &value) != nil || value == nil || *value < 0 || *value > maxSafeJSONInteger {
			continue
		}
		if _, repeated := values[metric.Name]; repeated {
			return nil, ErrUnavailable
		}
		values[metric.Name] = *value
	}
	return values, nil
}

// Revalidate the feed on each click. A Page-prefixed ID, a cached catalog
// entry or general access to another profile is insufficient on its own.
func (g Organic) verifyRecent(ctx context.Context, user string, page organicPage, platform, postID string) (string, error) {
	var feed struct {
		Data []struct {
			ID      string `json:"id"`
			Product string `json:"media_product_type"`
			Owner   struct {
				ID string `json:"id"`
			} `json:"owner"`
		} `json:"data"`
	}
	fields := "id"
	if platform == "instagram" {
		fields += ",media_product_type,owner"
	}
	if err := g.recentFeed(ctx, user, page, platform, fields, &feed); err != nil {
		return "", err
	}
	if feed.Data == nil {
		return "", ErrUnavailable
	}
	product := ""
	found := false
	for _, item := range feed.Data[:min(len(feed.Data), recentPostLimit)] {
		if item.ID != postID {
			continue
		}
		if found || item.Product == "AD" {
			return "", errInsightPost
		}
		// A Facebook user may be authorized for more than one professional
		// account, and a collaborative post may also appear on another feed.
		if platform == "instagram" && item.Owner.ID != page.InstagramID {
			return "", errInsightOwner
		}
		found, product = true, item.Product
	}
	if !found {
		return "", errInsightPost
	}
	return product, nil
}

func (g Organic) Insights(ctx context.Context, token string, p Page, platform, postID string) (PostInsights, error) {
	var empty PostInsights
	instagram := platform == "instagram"
	if (instagram && !organicID.MatchString(postID)) || (!instagram && !validPagePost(p.ID, postID)) {
		return empty, ErrArguments
	}
	page, err := g.authorize(ctx, token, p.ID, p.InstagramID, platform, false)
	if err != nil {
		return empty, err
	}
	if !instagram && !slices.Contains(page.Tasks, "ANALYZE") &&
		!slices.Contains(page.Tasks, "PROFILE_PLUS_ANALYZE") && !slices.Contains(page.Tasks, "PROFILE_PLUS_FULL_CONTROL") {
		return empty, errInsightTask
	}
	product, err := g.verifyRecent(ctx, token, page, platform, postID)
	if err != nil {
		return empty, err
	}
	result := PostInsights{Platform: platform, PageID: page.ID, PostID: postID, Period: "lifetime"}
	grant, permission := page.token, errInsightFB
	metrics := []string{"post_media_view", "post_total_media_view_unique", "post_reactions_like_total", "post_reactions_love_total", "post_reactions_wow_total"}
	if instagram {
		grant, permission = token, errInsightIG
		result.InstagramID = page.InstagramID
		metrics = []string{"views", "viewers", "total_interactions", "shares"}
		if product == "FEED" || product == "REELS" {
			metrics = append(metrics, "saved")
		}
	}
	params := url.Values{"metric": {strings.Join(metrics, ",")}, "period": {result.Period}}
	var response insightsResponse
	if err = g.graph(ctx, grant, http.MethodGet, postID+"/insights", params, &response); err != nil {
		if err == ErrCredentials {
			return empty, permission
		}
		return empty, err
	}
	result.Metrics, err = response.counts(postID, metrics)
	if err != nil {
		return empty, err
	}
	result.CheckedAt = time.Now().UTC()
	return result, nil
}
