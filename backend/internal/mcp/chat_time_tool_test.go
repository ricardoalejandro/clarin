package mcp

import (
	"encoding/json"
	"testing"
	"time"
)

func TestChatTimeQueryArguments(t *testing.T) {
	const id = "1c989cab-af76-48d8-8a8a-13b6d50fbe3a"
	parse := func(t *testing.T, raw string, valid bool) {
		t.Helper()
		var args map[string]any
		if err := json.Unmarshal([]byte(raw), &args); err != nil {
			t.Fatal(err)
		}
		_, err := parseTimeQuery(args)
		if (err == nil) != valid {
			t.Fatalf("parseTimeQuery(%s) error = %v", raw, err)
		}
	}
	start := "2026-12-03T10:30:00.123456789-05:00"
	q, err := parseTimeQuery(map[string]any{"from": start})
	if err != nil || q.From.Format(time.RFC3339Nano) != "2026-12-03T15:30:00.123456789Z" || q.Page != 1 || q.PageSize != 50 || q.Kind != "all" || q.ChatIDs != nil {
		t.Fatalf("unexpected initial query: %+v, %v", q, err)
	}
	for _, raw := range []string{
		`{"from":"2000-02-29T23:00:00Z","kind":"group","page_size":1,"chat_ids":["` + id + `"]}`,
		`{"query_id":"` + id + `","page":50}`, `{"query_id":"` + id + `","page":1}`,
	} {
		parse(t, raw, true)
	}
	for _, raw := range []string{
		`{}`, `{"from":null}`, `{"from":"2025-02-29T00:00:00Z"}`, `{"from":"2026-12-03T14:00:00"}`,
		`{"from":"2026-12-03T14:00:00+24:00"}`, `{"from":"2026-12-03T14:00:00Z","to":"2026-12-03T14:00:00Z"}`,
		`{"from":"2026-12-03T14:00:00Z","page":2}`, `{"from":"2026-12-03T14:00:00Z","page_size":0}`,
		`{"from":"2026-12-03T14:00:00Z","page_size":51}`, `{"from":"2026-12-03T14:00:00Z","page_size":1.5}`,
		`{"from":"2026-12-03T14:00:00Z","kind":"outgoing"}`, `{"from":"2026-12-03T14:00:00Z","chat_ids":[]}`,
		`{"from":"2026-12-03T14:00:00Z","chat_ids":[null]}`, `{"from":"2026-12-03T14:00:00Z","chat_ids":["` + id + `","` + id + `"]}`,
		`{"from":"2026-12-03T14:00:00Z","account_id":"` + id + `"}`, `{"query_id":"` + id + `"}`,
		`{"query_id":"00000000-0000-0000-0000-000000000000","page":1}`, `{"query_id":"` + id + `","page":"2"}`,
		`{"query_id":"` + id + `","page":1,"page_size":50}`, `{"query_id":"` + id + `","page":2,"from":"2026-12-03T14:00:00Z"}`,
	} {
		parse(t, raw, false)
	}
}
