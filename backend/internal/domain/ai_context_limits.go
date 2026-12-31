package domain

import (
	"bytes"
	"encoding/json"
	"errors"
)

// AIContextLimits is a publication setting, separate from explicit preferences.
// Missing JSON is an older draft/publication and inherits the current defaults.
// An explicit zero for Compact or Recall disables just that source.
type AIContextLimits struct {
	Recent  int `json:"recent"`
	Compact int `json:"compact"`
	Recall  int `json:"recall"`
	Minutes int `json:"minutes"`
}

const (
	AIMaxRecent         = 20
	AIMaxCompact        = 40
	AIMaxRecall         = 8
	AIMaxContextMinutes = 7 * 24 * 60
)

func (p AIBotProfile) ContextLimits() AIContextLimits {
	if p.ConversationContext == (AIContextLimits{}) {
		return AIContextLimits{Recent: 10, Compact: 20, Recall: 8, Minutes: 24 * 60}
	}
	return p.ConversationContext
}

func (c AIContextLimits) valid() bool {
	return c.Recent >= 1 && c.Recent <= AIMaxRecent &&
		c.Compact >= 0 && c.Compact <= AIMaxCompact &&
		c.Recall >= 0 && c.Recall <= AIMaxRecall &&
		c.Minutes >= 30 && c.Minutes <= AIMaxContextMinutes
}

var errAIContextLimits = errors.New("Revisa las cantidades y el período en Memoria del agente.")

// Reject incomplete objects instead of silently interpreting null as consent
// to use the default amount of history. Omitted settings are preserved by the
// revision-checked JSONB profile merge when an older client edits the agent.
func (c *AIContextLimits) UnmarshalJSON(data []byte) error {
	var fields struct {
		Recent, Compact, Recall, Minutes *int
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&fields) != nil || fields.Recent == nil || fields.Compact == nil || fields.Recall == nil || fields.Minutes == nil {
		return errAIContextLimits
	}
	next := AIContextLimits{Recent: *fields.Recent, Compact: *fields.Compact, Recall: *fields.Recall, Minutes: *fields.Minutes}
	if !next.valid() {
		return errAIContextLimits
	}
	*c = next
	return nil
}
