package aibot

import (
	"encoding/json"
	"io"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

// The designer has no tools or permissions to save, activate or send. Its only
// output is a proposed profile and a short turn for the administrator.
type Design struct {
	ClarificationScope string              `json:"clarification_scope,omitempty"`
	ResolvedScope      string              `json:"resolved_scope,omitempty"`
	Findings           []Finding           `json:"-"`
	Message            string              `json:"message"`
	Profile            domain.AIBotProfile `json:"profile"`
}

func parseDesign(text string, base domain.AIBotProfile) (Design, error) {
	var result struct {
		ClarificationScope string `json:"clarification_scope"`
		ResolvedScope      string `json:"resolved_scope"`
		Entries            []struct {
			Number *int   `json:"number"`
			Title  string `json:"title"`
			Text   string `json:"text"`
		} `json:"knowledge_changes"`
		Requests []requestChange `json:"request_changes"`
		Message  string          `json:"message"`
		Changes  []struct {
			Field string `json:"field"`
			Value string `json:"value"`
		} `json:"changes"`
		Edits []struct {
			Number int    `json:"number"`
			Text   string `json:"text"`
		} `json:"instruction_edits"`
		Dialogues []struct {
			Number   *int   `json:"number"`
			Question string `json:"question"`
			Answer   string `json:"answer"`
		} `json:"dialogue_changes"`
		Additions []string `json:"instruction_additions"`
	}
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&result) != nil || decoder.Decode(&struct{}{}) != io.EOF ||
		result.Changes == nil || result.Edits == nil || result.Additions == nil ||
		len(result.Edits) > len(base.Instructions) {
		return Design{}, issue("unreadable")
	}
	current := base.Clone()
	// Only content fields and instruction text are editable. Routing, the
	// model, audiences, credentials and the publication are deliberately absent.
	targets := map[string]*string{"name": &current.Name, "tone": &current.Tone, "personality": &current.Personality,
		"topics": &current.Topics, "boundaries": &current.Boundaries, "knowledge": &current.Knowledge, "handoff_prompt": &current.HandoffPrompt, "handoff_mode": &current.HandoffMode, "handoff_notice": &current.HandoffNotice}
	for _, change := range result.Changes {
		field, value := targets[change.Field], strings.TrimSpace(change.Value)
		if field == nil {
			return Design{}, issue("protected")
		}
		if value == "" || (change.Field == "handoff_mode" && value != "confirm") ||
			(change.Field == "tone" && value == "inherit" && base.Voice == "") {
			return Design{}, ErrUnsafe
		}
		*field = value
		delete(targets, change.Field)
	}
	// Numbers refer only to the immutable request snapshot, never to rows
	// added within this response. The model cannot choose or replace IDs.
	edited := map[int]bool{}
	for _, edit := range result.Edits {
		if edit.Number < 1 || edit.Number > len(base.Instructions) || edited[edit.Number] {
			return Design{}, rowIssue("row", "instructions", 0)
		}
		edited[edit.Number] = true
		current.Instructions[edit.Number-1].Text = edit.Text
	}
	for _, text := range result.Additions {
		current.Instructions = append(current.Instructions, domain.AIBotInstruction{ID: uuid.NewString(), Text: text})
	}
	changed := map[int]bool{}
	for _, d := range result.Dialogues {
		if d.Number == nil || *d.Number < 0 || *d.Number > len(base.Dialogues) || changed[*d.Number] {
			return Design{}, rowIssue("row", "dialogues", 0)
		}
		if *d.Number == 0 {
			current.Dialogues = append(current.Dialogues, domain.AIAgentDialogue{ID: uuid.NewString(), Question: d.Question, Answer: d.Answer})
		} else {
			row := &current.Dialogues[*d.Number-1]
			row.Question = d.Question
			row.Answer = d.Answer
			changed[*d.Number] = true
		}
	}
	entries := map[int]bool{}
	for _, entry := range result.Entries {
		if entry.Number == nil || *entry.Number < 0 || *entry.Number > len(base.KnowledgeEntries) || entries[*entry.Number] || base.Knowledge != "" {
			return Design{}, rowIssue("row", "knowledge_entries", 0)
		}
		if *entry.Number == 0 {
			current.KnowledgeEntries = append(current.KnowledgeEntries, domain.AIKnowledgeEntry{ID: uuid.NewString(), Title: entry.Title, Text: entry.Text})
		} else {
			row := &current.KnowledgeEntries[*entry.Number-1]
			row.Title, row.Text = entry.Title, entry.Text
			entries[*entry.Number] = true
		}
	}
	if len(result.Requests) > 1 || (len(result.Requests) == 1 && !result.Requests[0].apply(&current)) {
		return Design{}, issue("policy")
	}
	proposal := Design{Message: result.Message, Profile: current,
		ClarificationScope: strings.TrimSpace(result.ClarificationScope), ResolvedScope: strings.TrimSpace(result.ResolvedScope)}
	if err := proposal.ValidateFor(base); err != nil {
		return Design{}, err
	}
	return proposal, nil
}

// ValidFor also guards the HTTP boundary if the designer implementation changes.
func (d *Design) ValidFor(base domain.AIBotProfile) bool {
	return d.ValidateFor(base) == nil
}

func (d *Design) ValidateFor(base domain.AIBotProfile) error {
	if d.Profile.Model != base.Model || d.Profile.Voice != base.Voice || d.Profile.Avatar != base.Avatar || !slices.Equal(d.Profile.Sessions, base.Sessions) || !slices.Equal(d.Profile.EventIDs, base.EventIDs) || !slices.Equal(d.Profile.Articles, base.Articles) || d.Profile.MemoryEnabled != base.MemoryEnabled || d.Profile.ConversationContext != base.ConversationContext || d.Profile.FollowUp != base.FollowUp || d.Profile.Examples != base.Examples {
		return issue("protected")
	}
	if e := proposalIssue(base, d.Profile); e != nil {
		return e
	}
	if !d.validContent(base) {
		return issue("invalid")
	}
	return nil
}

func (d *Design) validContent(base domain.AIBotProfile) bool {
	if !domain.SafeAIBotText(d.Message, MaxTurnLength) || strings.TrimSpace(d.Message) == "" ||
		!domain.SafeAIBotText(d.ClarificationScope, 100) || !domain.SafeAIBotText(d.ResolvedScope, 100) ||
		d.Profile.ValidateDraft() != nil || len(d.Profile.KnowledgeEntries) < len(base.KnowledgeEntries) ||
		len(d.Profile.Dialogues) < len(base.Dialogues) ||
		len(d.Profile.Instructions) < len(base.Instructions) {
		return false
	}
	for _, field := range [][2]string{
		{base.Name, d.Profile.Name}, {base.Personality, d.Profile.Personality}, {base.Topics, d.Profile.Topics},
		{base.Boundaries, d.Profile.Boundaries}, {base.Knowledge, d.Profile.Knowledge}, {base.Examples, d.Profile.Examples},
		{base.HandoffMode, d.Profile.HandoffMode}, {base.HandoffPrompt, d.Profile.HandoffPrompt}, {base.HandoffNotice, d.Profile.HandoffNotice},
	} {
		if strings.TrimSpace(field[0]) != "" && field[1] == "" {
			return false
		}
	}
	if d.Profile.HandoffMode != base.HandoffMode && d.Profile.HandoffMode != "confirm" {
		return false
	}
	if r := d.Profile.RequestPolicy; r != nil && r.Enabled && !r.Equal(base.RequestPolicy) && !r.Equal(d.Profile.EffectiveRequestPolicy()) {
		return false
	}
	if base.RequestPolicy != nil && d.Profile.RequestPolicy == nil {
		return false
	}
	normalize := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
	paused := make(map[string]bool)
	for _, entry := range base.KnowledgeEntries {
		if entry.Disabled {
			paused[normalize(entry.Text)] = true
		}
	}
	for i, entry := range d.Profile.KnowledgeEntries {
		if !entry.Disabled && paused[normalize(entry.Text)] &&
			(i >= len(base.KnowledgeEntries) || normalize(entry.Text) != normalize(base.KnowledgeEntries[i].Text)) {
			return false
		}
		if i < len(base.KnowledgeEntries) {
			if base.KnowledgeEntries[i].ID != entry.ID || base.KnowledgeEntries[i].Disabled != entry.Disabled {
				return false
			}
		} else if entry.Disabled {
			return false
		}
	}
	questions := make(map[string]string, len(base.Dialogues))
	for _, ex := range base.Dialogues {
		questions[normalize(ex.Question)] = ex.ID
	}
	for i, ex := range d.Profile.Dialogues {
		if owner, found := questions[normalize(ex.Question)]; found && owner != ex.ID {
			return false
		}
		if i >= len(base.Dialogues) {
			if ex.Disabled {
				return false
			}
		} else if ex.ID != base.Dialogues[i].ID || ex.Disabled != base.Dialogues[i].Disabled {
			return false
		}
	}
	d.Message = strings.TrimSpace(d.Message)
	previous := make(map[string]int, len(base.Instructions))
	for i, row := range base.Instructions {
		next := d.Profile.Instructions[i]
		if row.ID != next.ID || row.Disabled != next.Disabled {
			return false
		}
		previous[row.NormalizedText()] = i
	}
	for i, row := range d.Profile.Instructions {
		if i >= len(base.Instructions) && row.Disabled {
			return false
		}
		// Reject exchanging texts or copying an existing row into a new ID.
		if original, exists := previous[row.NormalizedText()]; exists && original != i {
			return false
		}
	}
	return true
}

// The designer references immutable row numbers, never UUIDs. A proposal that
// authorizes a capability must be backed by visible, active source rules.
type requestChange struct {
	Enabled         bool     `json:"enabled"`
	Purpose         string   `json:"purpose"`
	Required        []string `json:"required"`
	Optional        []string `json:"optional"`
	AllowCompanions bool     `json:"allow_companions"`
	Shared          []string `json:"shared_when_explicit"`
	Rows            []int    `json:"instruction_numbers"`
	Optionals       *int     `json:"optional_instruction_number"`
	Companions      *int     `json:"companion_instruction_number"`
}

func (r requestChange) apply(p *domain.AIBotProfile) bool {
	if r.Rows == nil || r.Required == nil || r.Optional == nil || r.Shared == nil || r.Optionals == nil || r.Companions == nil {
		return false
	}
	if !r.Enabled {
		if len(r.Rows)+len(r.Required)+len(r.Optional)+len(r.Shared) > 0 || r.AllowCompanions || *r.Optionals != 0 || *r.Companions != 0 {
			return false
		}
		p.RequestPolicy = &domain.AIRequestPolicy{}
		return true
	}
	policy := &domain.AIRequestPolicy{Enabled: true, Purpose: r.Purpose, Required: r.Required, Optional: r.Optional, AllowCompanions: r.AllowCompanions, SharedWhenExplicit: r.Shared}
	resolve := func(n int) string {
		if n < 1 || n > len(p.Instructions) || p.Instructions[n-1].Disabled {
			return ""
		}
		return p.Instructions[n-1].ID
	}
	for _, n := range r.Rows {
		id := resolve(n)
		if id == "" {
			return false
		}
		policy.InstructionIDs = append(policy.InstructionIDs, id)
	}
	if n := *r.Optionals; n != 0 {
		policy.OptionalInstructionID = resolve(n)
		if policy.OptionalInstructionID == "" || len(policy.Optional) == 0 {
			return false
		}
	}
	if n := *r.Companions; n != 0 {
		policy.CompanionInstructionID = resolve(n)
		if policy.CompanionInstructionID == "" || !policy.AllowCompanions {
			return false
		}
	}
	p.RequestPolicy = policy
	return policy.Equal(p.EffectiveRequestPolicy())
}
