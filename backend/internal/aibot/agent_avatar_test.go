package aibot

import (
	"bytes"
	"testing"
)

// Artwork belongs to the CRM only, even while the agent is training.
func TestAgentAvatarRemainsLocal(t *testing.T) {
	for _, id := range []string{"initials", "fox", "panda", "owl", "penguin", "robot", "cat", "dragon", "axolotl", "bunny"} {
		with := profile()
		without := with.Clone()
		with.Avatar = id
		if err := with.ValidateDraft(); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if with.Equal(without) || !with.Equal(with.Clone()) {
			t.Fatalf("broken identity for %s", id)
		}
		a, err := payload(with, "¿Abren?", nil)
		if err != nil {
			t.Fatal(err)
		}
		b, err := payload(without, "¿Abren?", nil)
		if err != nil || !bytes.Equal(a, b) {
			t.Fatalf("avatar changed reply payload: %s", id)
		}
		a, err = designPayload(with, "Hola", nil)
		if err != nil {
			t.Fatal(err)
		}
		b, err = designPayload(without, "Hola", nil)
		if err != nil || !bytes.Equal(a, b) {
			t.Fatalf("avatar changed designer payload: %s", id)
		}
	}
}
