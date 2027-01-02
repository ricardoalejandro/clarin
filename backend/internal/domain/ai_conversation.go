package domain

import (
	"encoding/json"
	"maps"
	"slices"
	"time"
)

// Model observations are immutable values. UUIDs, field provenance, review
// state and transport metadata are never accepted from the model.
type AIObservation struct {
	Follow   AIFollowSignal
	Proposal string
	// Conditional copy from the same model turn. Never authorizes a write.
	Presentation AIRequestPresentation
	Neutral      bool
	Formal       bool
	Plain        bool
}

type AIRequestPresentation struct {
	When    string `json:"when"`
	Message string `json:"message"`
}

// The working snapshot is built separately for a private rehearsal or a
// verified live chat. A zero value never means that a phone is absent.
type AIConversationContext struct {
	Today         string
	Phone         string
	Presented     bool
	LastQuestion  string
	Fragments     []string
	FragmentDates []string
	Sessions      []AIAgentSession
	People        []AIRequestPerson
	History       []AIRecall
	Summary       []AIBotTurn `json:"-"`
	// Ephemeral. The model sees only the numbered, already eligible quotes.
	ContextOwner [32]byte `json:"-"`
	QuoteCount   int      `json:"-"`
	TrialMemory  bool     `json:"-"`
	Blocked      bool
}

type AIRecall struct {
	Author string    `json:"author"`
	At     time.Time `json:"at"`
	Body   string    `json:"message"`
}

// One row per participant, keyed by a local ID rather than customer data.
// Only the encrypted private-trial envelope serializes this type as a whole.
type AIRequestPerson struct {
	// The operator's review state is independent of the customer's reservation.
	Reserved       bool              `json:"reserved,omitempty"`
	ManualReminder bool              `json:"manual_reminder,omitempty"`
	ExtraDates     []AIRequestDate   `json:"extra_dates,omitempty"`
	ChannelConsent *bool             `json:"channel_consent,omitempty"`
	ID             string            `json:"id,omitempty"`
	Group          string            `json:"group,omitempty"`
	Activity       string            `json:"activity"`
	Title          string            `json:"title"`
	Session        string            `json:"session,omitempty"`
	SessionLabel   string            `json:"session_label,omitempty"`
	Role           string            `json:"role"`
	Fields         map[string]string `json:"fields"`
	Offered        []string          `json:"offered,omitempty"`
	Declined       []string          `json:"declined,omitempty"`
	Sources        map[string]string `json:"-"`
	Revision       int64             `json:"revision"`
	State          string            `json:"state"`
	Kind           string            `json:"kind"`
}

func (v AIRequestPerson) Clone() AIRequestPerson {
	v.ExtraDates = slices.Clone(v.ExtraDates)
	v.Fields = maps.Clone(v.Fields)
	v.Sources = maps.Clone(v.Sources)
	v.Offered = slices.Clone(v.Offered)
	v.Declined = slices.Clone(v.Declined)
	return v
}

func (v AIConversationContext) Clone() AIConversationContext {
	v.Fragments = slices.Clone(v.Fragments)
	v.FragmentDates = slices.Clone(v.FragmentDates)
	v.History = slices.Clone(v.History)
	v.Summary = slices.Clone(v.Summary)
	v.Sessions = slices.Clone(v.Sessions)
	v.People = slices.Clone(v.People)
	for i := range v.People {
		v.People[i] = v.People[i].Clone()
	}
	return v
}

// Exclude transient instruction and session identifiers from the model and
// compare the effective capability, not just the presence of a JSON object.
func (p *AIRequestPolicy) Contract() []byte {
	if p == nil {
		return nil
	}
	out := p.Clone()
	out.InstructionIDs = nil
	out.OptionalInstructionID = ""
	out.CompanionInstructionID = ""
	raw, _ := json.Marshal(out)
	return raw
}
