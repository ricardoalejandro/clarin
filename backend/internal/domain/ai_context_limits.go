package domain

import (
	"bytes"
	"encoding/json"
	"errors"
)

// New profiles size memory by information volume. Keep explicit pair-based
// limits from earlier previews intact until the operator switches modes.
type AIContextLimits struct {
	Recent  int `json:"recent,omitempty"`
	Compact int `json:"compact,omitempty"`
	Recall  int `json:"recall"`
	Minutes int `json:"minutes"`
	Tokens  int `json:"tokens,omitempty"`
}

const (
	AIMaxRecent            = 20
	AIMaxCompact           = 40
	AIMaxRecall            = 8
	AIMaxContextMinutes    = 7 * 24 * 60
	AIDefaultContextTokens = 12000
	AIMinContextTokens     = 2000
	AIMaxContextTokens     = 24000
	// Technical ceiling for input cost and query size, never a trigger.
	AIMaxContextRows = 256
)

func (p AIBotProfile) ContextLimits() AIContextLimits {
	if p.ConversationContext == (AIContextLimits{}) {
		return AIContextLimits{Tokens: AIDefaultContextTokens, Recall: AIMaxRecall, Minutes: AIMaxContextMinutes}
	}
	return p.ConversationContext
}

func (c AIContextLimits) Rows() int {
	if c.Tokens != 0 {
		return AIMaxContextRows
	}
	return c.Recent + c.Compact
}

func (c AIContextLimits) valid() bool {
	if c.Recall < 0 || c.Recall > AIMaxRecall || c.Minutes < 30 || c.Minutes > AIMaxContextMinutes {
		return false
	}
	if c.Tokens != 0 {
		return c.Tokens >= AIMinContextTokens && c.Tokens <= AIMaxContextTokens && c.Recent == 0 && c.Compact == 0
	}
	return c.Recent >= 1 && c.Recent <= AIMaxRecent && c.Compact >= 0 && c.Compact <= AIMaxCompact
}

var errAIContextLimits = errors.New("Revisa el volumen y el periodo en Memoria del agente.")

func (c AIContextLimits) MarshalJSON() ([]byte, error) {
	if c.Recent != 0 {
		return json.Marshal(map[string]int{"recent": c.Recent, "compact": c.Compact, "recall": c.Recall, "minutes": c.Minutes})
	}
	type plain AIContextLimits
	return json.Marshal(plain(c))
}

// Never interpret missing fields or null as permission to use more history.
func (c *AIContextLimits) UnmarshalJSON(data []byte) error {
	var f map[string]*int
	d := json.NewDecoder(bytes.NewReader(data))
	if d.Decode(&f) != nil || f["minutes"] == nil || f["recall"] == nil {
		return errAIContextLimits
	}
	next := AIContextLimits{Recall: *f["recall"], Minutes: *f["minutes"]}
	switch {
	case len(f) == 3 && f["tokens"] != nil:
		next.Tokens = *f["tokens"]
	case len(f) == 4 && f["recent"] != nil && f["compact"] != nil:
		next.Recent, next.Compact = *f["recent"], *f["compact"]
	default:
		return errAIContextLimits
	}
	if !next.valid() {
		return errAIContextLimits
	}
	*c = next
	return nil
}
