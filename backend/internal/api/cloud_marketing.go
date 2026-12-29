package api

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

// Meta's parent_user_id identifies a portfolio. A marketing preference must
// never be applied to that parent, a sibling business or an inferred number.
type cloudMarketingPreference struct {
	WAID      string      `json:"wa_id"`
	UserID    string      `json:"user_id"`
	Category  string      `json:"category"`
	Value     string      `json:"value"`
	Timestamp json.Number `json:"timestamp"`
}

func (s *Server) recordCloudPreferences(ctx context.Context, device *domain.Device, preferences []cloudMarketingPreference) error {
	items := make([]repository.CloudMarketingPreference, 0, len(preferences))
	for _, preference := range preferences {
		if preference.Category != "marketing_messages" || (preference.Value != "stop" && preference.Value != "resume") {
			continue
		}
		phone, user := cloudPhone(preference.WAID), preference.UserID
		if !cloudUserID.MatchString(user) || strings.Contains(user, ".ENT.") {
			user = ""
		}
		if user == "" && phone == "" || !validCloudEvent(preference.Value, preference.Timestamp.String()) {
			continue
		}
		items = append(items, repository.CloudMarketingPreference{
			WAID: phone, BSUID: user, Stop: preference.Value == "stop",
			At: parseCloudTimestamp(preference.Timestamp.String()),
		})
	}
	if len(items) == 0 {
		return nil
	}
	return s.cloudSync().RecordMarketingPreferences(ctx, device, items)
}
