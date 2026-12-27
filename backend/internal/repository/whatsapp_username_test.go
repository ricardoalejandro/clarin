package repository

import (
	"strings"
	"testing"
)

func TestUsernameSearchIsAdditive(t *testing.T) {
	for _, value := range []string{"", "ana", "999 555", "mail@example.org", "@%", "@", "post venta"} {
		predicate, _ := chatNamePredicate(value, 2)
		if strings.Contains(predicate, "whatsapp_username") {
			t.Fatalf("normal query changed: %s", value)
		}
	}
	predicate, args := chatNamePredicate("@Persona_2026", 3)
	if !strings.Contains(predicate, "clarin_chat_key(c.name)") || !strings.Contains(predicate, "lower(c.whatsapp_username) LIKE $4") || len(args) != 2 || args[1] != `persona\_2026%` {
		t.Fatalf("wrong additive search %s %v", predicate, args)
	}
}
