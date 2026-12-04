package mcp

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/naperu/clarin/internal/repository"
)

func TestSendQuotaReturnsRetryDelay(t *testing.T) {
	result := mcpSendError(&repository.MCPRateLimitError{RetryAfterSeconds: 12})
	if !result.IsError || len(result.Content) != 1 {
		t.Fatalf("expected an MCP tool error, got %+v", result)
	}
	content, ok := result.Content[0].(mcp.TextContent)
	var detail struct {
		Code  string `json:"code"`
		Retry int    `json:"retry_after_seconds"`
	}
	if !ok || json.Unmarshal([]byte(content.Text), &detail) != nil || detail.Code != "rate_limited" || detail.Retry != 12 {
		t.Fatalf("unexpected quota response %+v", result.Content)
	}
}

func TestMCPChatToolInputs(t *testing.T) {
	id := uuid.NewString()
	for _, tc := range []struct {
		tool string
		args map[string]any
		ok   bool
	}{
		{"get_connected_line", nil, true}, {"get_connected_line", map[string]any{"account_id": id}, false},
		{"send_chat_message", map[string]any{"recipient_phone": "+15550100001", "body": "test", "idempotency_key": id}, true},
		{"send_chat_message", map[string]any{"recipient_phone": "+15550100001", "chat_id": id, "body": "test", "idempotency_key": id}, false},
		{"send_chat_message", map[string]any{"recipient_phone": "15550100001@lid", "body": "test", "idempotency_key": id}, false},
		{"list_chats", nil, true}, {"list_chats", map[string]any{"kind": "group", "limit": float64(1)}, true},
		{"list_chats", map[string]any{"account_id": id}, false}, {"list_chats", map[string]any{"kind": "cloud"}, false}, {"list_chats", map[string]any{"limit": 1.5}, false},
		{"get_chat_history", map[string]any{"chat_id": id}, true}, {"get_chat_history", map[string]any{"phone": "test"}, false}, {"get_chat_history", map[string]any{"chat_id": id, "cursor": "!"}, false},
		{"search_chat_messages", map[string]any{"query": "a"}, false}, {"search_chat_messages", map[string]any{"query": "sí", "chat_id": id}, true}, {"search_chat_messages", map[string]any{"query": "ok", "chat_id": uuid.Nil.String()}, false},
		{"send_chat_message", map[string]any{"body": "test", "chat_id": id}, false}, {"send_chat_message", map[string]any{"body": " \t\n", "chat_id": id, "idempotency_key": id}, false},
		{"send_chat_message", map[string]any{"body": strings.Repeat("🪇", 4096), "chat_id": id, "idempotency_key": id}, true}, {"send_chat_message", map[string]any{"body": strings.Repeat("í", 4097), "chat_id": id, "idempotency_key": id}, false},
		{"send_chat_message", map[string]any{"body": "ok", "chat_id": id, "idempotency_key": id, "confirm": true}, false},
		{"get_chat_message_status", map[string]any{"operation_id": id}, true}, {"get_chat_message_status", map[string]any{"operation_id": id, "client_id": id}, false},
		{"send_chat_message", map[string]any{"body": "ok", "chat_id": id, "idempotency_key": id, "sender_device_id": id}, false},
		{"send_chat_message", map[string]any{"body": "ok", "chat_id": id, "idempotency_key": id, "reply_to_message_id": id}, true},
		{"get_chat_message_status", map[string]any{"approval_id": id}, false},
		{"prepare_chat_message", map[string]any{"body": "ok", "chat_id": id, "idempotency_key": id}, false},
	} {
		_, e := parseChatTool(tc.tool, tc.args)
		if (e == nil) != tc.ok {
			t.Errorf("%s valid=%v want %v", tc.tool, e == nil, tc.ok)
		}
	}
	v, e := parseChatTool("send_chat_message", map[string]any{"body": "  hola\n", "chat_id": id, "idempotency_key": id})
	if e != nil || v.body != "  hola\n" {
		t.Fatal("exact text not preserved")
	}
}

func TestMessageTimeFilters(t *testing.T) {
	const start = "2026-12-02T08:00:00-05:00"
	const end = "2026-12-03T13:00:00Z"
	chat := uuid.NewString()
	for _, tool := range []string{"get_chat_history", "search_chat_messages"} {
		for _, tc := range []struct {
			name         string
			since, until any
			valid        bool
		}{
			{"unbounded", nil, nil, true},
			{"only since", start, nil, true},
			{"only until", nil, end, true},
			{"last 24 hours", start, end, true},
			{"submicrosecond", "2026-12-02T13:00:00.000000005Z", "2026-12-02T13:00:00.000000006Z", true},
			{"equal instants", start, "2026-12-02T13:00:00Z", false},
			{"reversed", end, start, false},
			{"missing zone", nil, "2026-12-03T13:00:00", false},
			{"date only", "2026-12-03", nil, false},
			{"bad calendar date", "2026-02-30T00:00:00Z", nil, false},
			{"bad offset", nil, "2026-12-03T13:00:00+24:00", false},
			{"empty", "", nil, false},
			{"number", nil, float64(1234), false},
		} {
			t.Run(tool+"/"+tc.name, func(t *testing.T) {
				args := map[string]any{"chat_id": chat}
				if tool == "search_chat_messages" {
					args["query"] = "hola"
				}
				if tc.since != nil {
					args["since"] = tc.since
				}
				if tc.until != nil {
					args["until"] = tc.until
				}
				v, err := parseChatTool(tool, args)
				if !tc.valid {
					if err == nil {
						t.Fatal("accepted invalid date filters")
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				checkTime := func(raw any, got *time.Time) {
					t.Helper()
					if raw == nil {
						if got != nil {
							t.Fatal("unexpected bound for omitted filter")
						}
						return
					}
					want, err := time.Parse(time.RFC3339Nano, raw.(string))
					if err != nil || got == nil || !got.Equal(want) {
						t.Fatalf("got %v, want %v", got, raw)
					}
				}
				checkTime(tc.since, v.window.Since)
				checkTime(tc.until, v.window.Until)
			})
		}
	}
}

func TestLastHoursKeepsOriginalWindow(t *testing.T) {
	chat := uuid.NewString()
	id := uuid.New()
	original := time.Date(2020, 2, 29, 4, 30, 0, 123456000, time.UTC)
	at := original.Add(-time.Hour)
	position := (repository.MCPChatCursor{At: &at, ID: &id}).Encode()
	inner := "v2." + strings.Repeat("A", 22) + "." + position
	for _, tool := range []string{"get_chat_history", "search_chat_messages"} {
		args := map[string]any{"chat_id": chat, "last_hours": float64(24)}
		if tool == "search_chat_messages" {
			args["query"] = "prueba"
		}
		start := time.Now().Truncate(time.Microsecond)
		first, err := parseChatTool(tool, args)
		if err != nil {
			t.Fatal(err)
		}
		if first.window.Until.Before(start) || first.window.Until.After(time.Now()) || first.window.Until.Sub(*first.window.Since) != 24*time.Hour {
			t.Fatalf("%s: unexpected first-page window %v", tool, first.window)
		}
		if first.nextMessageCursor("") != "" {
			t.Fatalf("%s: empty page returned a cursor", tool)
		}
		// Replay a cursor issued years ago. The current clock must have no effect.
		first.window.Until = &original
		args["cursor"] = first.nextMessageCursor(inner)
		resumed, err := parseChatTool(tool, args)
		if err != nil {
			t.Fatal(err)
		}
		if !resumed.window.Until.Equal(original) || !resumed.window.Since.Equal(original.Add(-24*time.Hour)) || resumed.cursor.Encode() != inner {
			t.Fatalf("%s: lost the original interval or position", tool)
		}
		if resumed.nextMessageCursor(inner) != args["cursor"] {
			t.Fatalf("%s: changed the anchor while paginating", tool)
		}
		delete(args, "last_hours")
		if _, err := parseChatTool(tool, args); err == nil {
			t.Fatalf("%s accepted relative cursor without last_hours", tool)
		}
	}
}

func TestLastHoursInputs(t *testing.T) {
	const tool = "get_chat_history"
	chat := uuid.NewString()
	for _, hours := range []any{float64(0), float64(-1), 0.5, float64(maxLookbackHours + 1), math.Inf(1), math.NaN(), "24", nil} {
		if _, err := parseChatTool(tool, map[string]any{"chat_id": chat, "last_hours": hours}); err == nil {
			t.Errorf("accepted invalid last_hours %v", hours)
		}
	}
	for _, hours := range []float64{1, maxLookbackHours} {
		v, err := parseChatTool(tool, map[string]any{"chat_id": chat, "last_hours": hours})
		if err != nil || v.window.Until.Sub(*v.window.Since) != time.Duration(hours)*time.Hour {
			t.Errorf("failed to apply valid last_hours %v: %v", hours, err)
		}
	}
	for _, name := range []string{"since", "until"} {
		if _, err := parseChatTool(tool, map[string]any{"chat_id": chat, "last_hours": float64(24), name: "2026-12-01T12:00:00Z"}); err == nil {
			t.Errorf("accepted last_hours alongside %s", name)
		}
	}
	at, id := time.Now().UTC(), uuid.New()
	position := (repository.MCPChatCursor{At: &at, ID: &id}).Encode()
	inner := "v2." + strings.Repeat("A", 22) + "." + position
	for _, cursor := range []string{
		inner, "h1.0." + inner, "h1.1.", "h1.-1." + inner, "h1.001." + inner,
		"h1." + strconv.FormatInt(math.MaxInt64, 36) + "." + inner,
		"h1.1.v2." + strings.Repeat("a", 146), "h1.1.v2.y.z", "h1.1." + position,
	} {
		if _, err := parseChatTool(tool, map[string]any{"chat_id": chat, "last_hours": float64(24), "cursor": cursor}); err == nil {
			t.Errorf("accepted malformed cursor %q", cursor)
		}
	}
}
