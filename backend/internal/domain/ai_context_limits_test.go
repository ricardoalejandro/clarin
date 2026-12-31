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
	defaults := AIContextLimits{Tokens: 12000, Recall: 8, Minutes: 10080}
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
	for _, v := range []AIContextLimits{{Recent: 1, Compact: 0, Recall: 0, Minutes: 30}, defaults, {Tokens: 2000, Minutes: 30}, {Tokens: 24000, Minutes: 10080, Recall: 8}, {Recent: 20, Compact: 40, Recall: 8, Minutes: 10080}} {
		profile := legacy.Clone()
		profile.ConversationContext = v
		data, err := json.Marshal(profile)
		var read AIBotProfile
		if err != nil || json.Unmarshal(data, &read) != nil || read.Validate(false) != nil || read.ContextLimits() != v || !profile.Equal(read) || (profile.Equal(legacy) != (v == defaults)) {
			t.Errorf("limits did not round trip: %+v", v)
		}
	}
	for _, v := range []string{
		`null`, `{}`, `{"tokens":1999,"recall":0,"minutes":30}`, `{"tokens":24001,"recall":0,"minutes":30}`, `{"tokens":2000,"recall":0,"minutes":30,"recent":1}`, `{"recent":1,"minutes":1440}`, `{"recent":10,"compact":null,"recall":8,"minutes":1440}`,
		`{"recent":1.5,"compact":0,"recall":0,"minutes":30}`, `{"recent":1,"compact":0,"recall":0,"minutes":30,"summary":[]}`,
	} {
		var p AIBotProfile
		if json.Unmarshal([]byte(`{"conversation_context":`+v+`}`), &p) == nil {
			t.Error("accepted malformed memory configuration", v)
		}
	}
	for _, v := range []AIContextLimits{{Recent: 0, Compact: 1, Recall: 0, Minutes: 30}, {Recent: 21, Compact: 1, Recall: 0, Minutes: 30}, {Recent: 1, Compact: -1, Recall: 0, Minutes: 30}, {Recent: 1, Compact: 41, Recall: 0, Minutes: 30}, {Recent: 1, Compact: 0, Recall: -1, Minutes: 30}, {Recent: 1, Compact: 0, Recall: 9, Minutes: 30}, {Recent: 1, Compact: 0, Recall: 0, Minutes: 29}, {Recent: 1, Compact: 0, Recall: 0, Minutes: 10081}} {
		profile := legacy.Clone()
		profile.ConversationContext = v
		if profile.ValidateDraft() == nil {
			t.Errorf("out of bounds: %+v", v)
		}
	}
}
