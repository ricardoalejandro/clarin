package api

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
)

func TestBotAIActorKeepsLineScopedConversation(t *testing.T) {
	in := botAIInbound{ID: uuid.New(), AccountID: uuid.New(), ChatID: uuid.New()}
	actor := botAIActor(in, repository.BotAITarget{Name: "Rosa", BindingRevision: 3})
	if actor.Sender.Origin != "bot_ai" || actor.Sender.Name != "Bot IA · Rosa" || actor.AccountID != in.AccountID ||
		actor.ChatID != in.ChatID || *actor.OperationID != in.ID || *actor.BindingRevision != 3 {
		t.Fatal("missing bot attribution or binding")
	}
}

func TestBotAITextBoundaries(t *testing.T) {
	for _, bad := range []string{"  ", "a\x00b", string([]byte{255}), strings.Repeat("á", 4097)} {
		if _, err := botAIText(bad); err == nil {
			t.Fatal("invalid text accepted")
		}
	}
	text := strings.Repeat("í", 4096)
	if got, err := botAIText(" " + text + " "); err != nil || got != text {
		t.Fatal("incorrect Unicode character limit")
	}
}
