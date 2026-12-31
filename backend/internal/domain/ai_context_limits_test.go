package domain

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestAIContextSettings(t *testing.T) {
	var legacy AIBotProfile
	if err := json.Unmarshal([]byte(`{"name":"Anterior","tone":"friendly","memory_enabled":false}`), &legacy); err != nil {
		t.Fatal(err)
	}
	defaults := AIContextLimits{Recent: 10, Compact: 20, Recall: 8, Minutes: 1440}
	if legacy.ContextLimits() != defaults || legacy.MemoryEnabled {
		t.Fatal("existing publication needs no edit or preferences")
	}
	legacy.RuntimeConversation.Summary = []AIBotTurn{{Question: "privado", Answer: "secreto"}}
	cloned := legacy.Clone()
	cloned.RuntimeConversation.Summary[0].Question = "cambio"
	if legacy.RuntimeConversation.Summary[0].Question != "privado" {
		t.Fatal("shared mutable summary")
	}
	raw, err := json.Marshal(legacy)
	if err != nil || bytes.Contains(raw, []byte("privado")) || bytes.Contains(raw, []byte("conversation_context")) {
		t.Fatal("serialized transient content or altered old draft")
	}
	for _, v := range []AIContextLimits{{1, 0, 0, 30}, defaults, {20, 40, 8, 10080}} {
		profile := legacy.Clone()
		profile.ConversationContext = v
		data, err := json.Marshal(profile)
		var read AIBotProfile
		if err != nil || json.Unmarshal(data, &read) != nil || read.Validate(false) != nil || read.ContextLimits() != v || !profile.Equal(read) || (profile.Equal(legacy) != (v == defaults)) {
			t.Errorf("limits did not round trip: %+v", v)
		}
	}
	for _, v := range []string{
		`null`, `{}`, `{"recent":1,"minutes":1440}`, `{"recent":10,"compact":null,"recall":8,"minutes":1440}`,
		`{"recent":1.5,"compact":0,"recall":0,"minutes":30}`, `{"recent":1,"compact":0,"recall":0,"minutes":30,"summary":[]}`,
	} {
		var p AIBotProfile
		if json.Unmarshal([]byte(`{"conversation_context":`+v+`}`), &p) == nil {
			t.Error("accepted malformed memory configuration", v)
		}
	}
	for _, v := range []AIContextLimits{{0, 1, 0, 30}, {21, 1, 0, 30}, {1, -1, 0, 30}, {1, 41, 0, 30}, {1, 0, -1, 30}, {1, 0, 9, 30}, {1, 0, 0, 29}, {1, 0, 0, 10081}} {
		profile := legacy.Clone()
		profile.ConversationContext = v
		if profile.ValidateDraft() == nil {
			t.Errorf("out of bounds: %+v", v)
		}
	}
}
