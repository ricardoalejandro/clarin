package repository

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestMCPChatCursorAndSendIntent(t *testing.T) {
	at := time.Now().UTC()
	id := uuid.New()
	for _, c := range []MCPChatCursor{{}, {ID: &id}, {At: &at, ID: &id}} {
		got, e := ParseMCPChatCursor(c.Encode())
		if e != nil || got.Encode() != c.Encode() {
			t.Fatal("cursor roundtrip")
		}
	}
	if _, e := ParseMCPChatCursor("invalid!"); e == nil {
		t.Fatal("invalid cursor")
	}
	if bytes.Equal(sendIntentHash(id, "A "), sendIntentHash(id, "A")) || bytes.Equal(sendIntentHash(id, "A"), sendIntentHash(uuid.New(), "A")) {
		t.Fatal("request hash not bound to exact text/destination")
	}
	quote := uuid.New()
	original := sendIntentHash(id, "A", quote)
	if !bytes.Equal(original, sendIntentHash(id, "A", quote)) ||
		bytes.Equal(original, sendIntentHash(id, "A")) ||
		bytes.Equal(original, sendIntentHash(id, "A", uuid.New())) {
		t.Fatal("request hash not bound to quoted message")
	}
}

func TestMCPMessageWindowCursor(t *testing.T) {
	account, chat, message := uuid.New(), uuid.New(), uuid.New()
	since := time.Date(2026, time.November, 30, 22, 59, 59, 123456789, time.UTC)
	until := since.Add(time.Hour)
	window := MCPMessageWindow{Since: &since, Until: &until}
	filter, err := window.cursorFilter(account, false, &chat, "hola")
	if err != nil || filter == "" {
		t.Fatal("missing date-filter binding", err)
	}
	encoded := (MCPChatCursor{At: &until, ID: &message, filter: filter}).Encode()
	cursor, err := ParseMCPChatCursor(encoded)
	if err != nil || cursor.Encode() != encoded || !cursor.At.Equal(until) || *cursor.ID != message {
		t.Fatal("dated cursor did not round trip", err)
	}
	localSince := since.In(time.FixedZone("local", -5*60*60))
	equivalent, err := (MCPMessageWindow{Since: &localSince, Until: &until}).cursorFilter(account, false, &chat, "hola")
	if err != nil || equivalent != filter {
		t.Fatal("equivalent instants must retain the binding", err)
	}
	changed := since.Add(time.Nanosecond)
	otherChat := uuid.New()
	for _, tc := range []struct {
		account uuid.UUID
		groups  bool
		chat    *uuid.UUID
		query   string
		window  MCPMessageWindow
	}{
		{account, false, &chat, "hola", MCPMessageWindow{}},
		{account, false, &chat, "hola", MCPMessageWindow{Since: &since}},
		{account, false, &chat, "hola", MCPMessageWindow{Until: &until}},
		{account, false, &chat, "hola", MCPMessageWindow{Since: &changed, Until: &until}},
		{account, false, &chat, "", window},
		{account, false, nil, "hola", window},
		{account, false, &otherChat, "hola", window},
		{account, true, &chat, "hola", window},
		{uuid.New(), false, &chat, "hola", window},
	} {
		if _, _, err := (&Repositories{}).MCPChatMessages(context.Background(), MCPChatActor{Account: tc.account}, tc.groups, tc.chat, tc.query, 1, cursor, tc.window); err == nil {
			t.Fatal("dated cursor accepted a different filter")
		}
	}
	legacy := MCPChatCursor{At: &until, ID: &message}
	if _, _, err := (&Repositories{}).MCPChatMessages(context.Background(), MCPChatActor{Account: account}, false, &chat, "hola", 1, legacy, window); err == nil {
		t.Fatal("legacy cursor accepted a date filter")
	}
	if _, _, err := (&Repositories{}).MCPListChats(context.Background(), MCPChatActor{Account: account}, false, "all", "", 1, cursor); err == nil {
		t.Fatal("list_chats accepted a dated message cursor")
	}
	for _, raw := range []string{"v2.bad." + legacy.Encode(), "v2." + filter, "v2." + filter + "." + (MCPChatCursor{ID: &chat}).Encode(), encoded + strings.Repeat("a", 129)} {
		if _, err := ParseMCPChatCursor(raw); err == nil {
			t.Fatal("malformed dated cursor accepted")
		}
	}
}

func TestMCPMessageWindowPrecision(t *testing.T) {
	base := time.Date(2026, time.December, 1, 10, 20, 30, 123456000, time.UTC)
	a, b := base.Add(time.Nanosecond), base.Add(2*time.Nanosecond)
	if !messageWindowSQLTime(base).Equal(base) || !messageWindowSQLTime(a).Equal(base.Add(time.Microsecond)) || !messageWindowSQLTime(b).Equal(messageWindowSQLTime(a)) {
		t.Fatal("bounds must round up to the next PostgreSQL timestamp")
	}
	if _, err := (MCPMessageWindow{Since: &a, Until: &b}).cursorFilter(uuid.New(), false, nil, ""); err != nil {
		t.Fatalf("valid submicrosecond interval rejected: %v", err)
	}
	for _, end := range []time.Time{a, base} {
		if _, err := (MCPMessageWindow{Since: &a, Until: &end}).cursorFilter(uuid.New(), false, nil, ""); err == nil {
			t.Fatal("invalid date range accepted")
		}
	}
}
