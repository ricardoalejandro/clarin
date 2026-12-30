package aibot

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestAIBotHandoffSchema(t *testing.T) {
	raw, err := payload(profile(), "Deseo atención de una persona", nil)
	var v struct {
		Text struct {
			Format struct{ Schema struct{ Required []string } }
		}
	}
	if err != nil || json.Unmarshal(raw, &v) != nil || !slices.Contains(v.Text.Format.Schema.Required, "reason") {
		t.Fatal("missing handoff decision schema")
	}
	for _, reason := range []string{"requested", "accepted", "policy"} {
		reply, err := parseReply([]byte(sample(`{"handoff":true,"reason":"`+reason+`","text":"ignored"}`)), Model)
		if err != nil || !reply.Handoff || reply.HandoffReason != reason || reply.Text != "" {
			t.Fatal("untrusted handoff text")
		}
	}
	offer, err := parseReply([]byte(sample(`{"handoff":false,"reason":"offer","text":"¿Te comunico con alguien?"}`)), Model)
	if err != nil || !offer.AwaitingConfirmation || offer.Handoff {
		t.Fatal("missing model offer")
	}
	for _, bad := range []string{`{"handoff":true,"reason":"offer","text":""}`, `{"handoff":false,"reason":"accepted","text":"bad"}`, `{"handoff":true,"reason":"other","text":""}`} {
		if _, err := parseReply([]byte(sample(bad)), Model); err == nil {
			t.Fatal("unsupported route")
		}
	}
}
