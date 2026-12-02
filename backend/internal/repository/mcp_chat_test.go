package repository

import (
	"bytes"
	"github.com/google/uuid"
	"testing"
	"time"
)

func TestMCPChatCursorAndImmutableApproval(t *testing.T) {
	at := time.Now().UTC()
	id := uuid.New()
	for _, c := range []MCPChatCursor{{}, {nil, &id}, {&at, &id}} {
		got, e := ParseMCPChatCursor(c.Encode())
		if e != nil || got.Encode() != c.Encode() {
			t.Fatal("cursor roundtrip")
		}
	}
	if _, e := ParseMCPChatCursor("invalid!"); e == nil {
		t.Fatal("invalid cursor")
	}
	if bytes.Equal(approvalHash(id, "A "), approvalHash(id, "A")) || bytes.Equal(approvalHash(id, "A"), approvalHash(uuid.New(), "A")) {
		t.Fatal("request hash not bound to exact text/destination")
	}
}
