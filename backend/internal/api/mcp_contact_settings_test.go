package api

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/naperu/clarin/internal/domain"
)

func TestMCPContactPermissionPatch(t *testing.T) {
	for _, item := range []struct {
		body   string
		want   []string
		reject bool
	}{
		{`{}`, nil, false},
		{`{"contact_tools":[]}`, []string{}, false},
		{`{"contact_tools":["search_contacts","create_contact"],"contact_revision":3}`, []string{"create_contact", "search_contacts"}, false},
		{`{"contact_tools":null}`, nil, true},
		{`{"contact_tools":"search_contacts"}`, nil, true},
		{`{"contact_tools":["search_contacts","search_contacts"]}`, nil, true},
		{`{"contact_tools":["search_contacts","send_chat_message"]}`, nil, true},
		{`{"contact_tools":["get_contact",null]}`, nil, true},
	} {
		var cfg messagingSenderConfig
		if e := json.Unmarshal([]byte(item.body), &cfg); e != nil {
			t.Fatal(e)
		}
		got, e := cfg.settings()
		if item.reject {
			if !errors.Is(e, domain.ErrMCPContactTools) {
				t.Errorf("accepted malformed tools: %s", item.body)
			}
			continue
		}
		if e != nil || (item.want != nil) != (got.ContactTools != nil) || got.ContactTools != nil && (!slices.Equal(*got.ContactTools, item.want) || *got.ContactTools == nil) || got.ContactRevision != cfg.ContactRevision {
			t.Errorf("unexpected policy for %s: %v", item.body, e)
		}
	}
}
