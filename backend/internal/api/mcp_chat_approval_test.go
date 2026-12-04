package api

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
)

func TestMCPSendRejectsInvalidIntentBeforeDispatch(t *testing.T) {
	id := uuid.New()
	for _, tc := range []struct {
		label     string
		chat, key uuid.UUID
		body      string
		replies   []uuid.UUID
	}{
		{"missing chat", uuid.Nil, id, "text", nil},
		{"missing key", id, uuid.Nil, "text", nil},
		{"blank", id, id, " \n", nil},
		{"NUL", id, id, "text\x00other", nil},
		{"invalid utf8", id, id, string([]byte{0xff}), nil},
		{"too long", id, id, strings.Repeat("á", 4097), nil},
		{"missing quote", id, id, "text", []uuid.UUID{uuid.Nil}},
		{"two quotes", id, id, "text", []uuid.UUID{id, id}},
	} {
		t.Run(tc.label, func(t *testing.T) {
			_, err := (&Server{}).sendMCPChatVia(context.Background(), repository.MCPChatActor{}, tc.chat, tc.key, tc.body, true, nil, nil, nil, tc.replies...)
			var invalid *repository.MCPSendUnavailable
			if !errors.As(err, &invalid) {
				t.Fatalf("expected validation error: %v", err)
			}
		})
	}
}
