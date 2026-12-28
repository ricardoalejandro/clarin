package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

func TestIdentifyFilterContract(t *testing.T) {
	s := &Server{}
	app := fiber.New()
	account, line, device := uuid.New(), uuid.New(), uuid.New()
	app.Get("/", func(c *fiber.Ctx) error {
		o, err := parseIdentifyOptions(c)
		if err != nil {
			return identifyContactError(c, err)
		}
		f, _, err := s.parseContactFilterMode(c, account, true)
		if err != nil || f.DeviceID == nil || *f.DeviceID != device || o.ChatLineID == nil || *o.ChatLineID != line || o.TagFormula == "" || len(o.Fields) != 1 || !o.MissingPhone || !o.IncludeFields || f.HasPhone || f.Search != "+51 900 000 003" || o.RelatedLimit != 5 || !o.IncludeRelated {
			t.Errorf("lost a filter %v / %v / %v", f, o, err)
		}
		return c.SendStatus(http.StatusNoContent)
	})
	q := url.Values{"search": {"+51 900 000 003"}, "device_id": {device.String()}, "chat_line_id": {line.String()}, "tag_formula": {`"uno" or "dos"`}, "cf_filter": {`[{"field_id":"` + uuid.NewString() + `","operator":"eq","value":"Azul"}]`}, "has_phone": {"false"}, "missing_phone": {"true"}, "include_custom_fields": {"true"}, "related_limit": {"5"}, "include_related": {"true"}}
	for _, query := range []string{q.Encode(), "device_id=unknown", "chat_line_id=bad", "cf_filter=oops", "tag_ids=invalid", "include_related=not-a-flag", "unknown_filter=true", "missing_name=true&missing_name=false", "offset=-1", "sort_by=unsupported", "related_limit=0", "tag_names=test&tag_formula=test"} {
		response, err := app.Test(httptest.NewRequest(http.MethodGet, "/?search_mode=identify&"+query, nil))
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		want := http.StatusBadRequest
		if query == q.Encode() {
			want = http.StatusNoContent
		}
		if response.StatusCode != want {
			t.Errorf("query %q status %d", query, response.StatusCode)
		}
	}
}
