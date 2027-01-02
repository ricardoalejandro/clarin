package api

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"github.com/google/uuid"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/naperu/clarin/internal/aibot"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/whatsappcloud"
)

// A private rehearsal is entirely ephemeral. The browser carries this opaque
// continuation in component state. It never writes to the CRM or the inbox.
// Separate AAD ensures a simulated invitation cannot authorize a handoff.
type trialConversation struct {
	MemorySession string                   `json:"memory_session,omitempty"`
	Issued        int64                    `json:"iat"`
	Version       string                   `json:"ver"`
	Presented     bool                     `json:"intro"`
	Question      string                   `json:"question,omitempty"`
	People        []domain.AIRequestPerson `json:"people,omitempty"`
	Phone         string                   `json:"phone"`
	// Raw field values stay in the current turn only. Identifiers and
	// missing-field flags can be derived from the encrypted continuation.
	IntakeTurn bool `json:"-"`
	// For optional, editable sample questions in the private simulator.
	// Never carry an agenda from an earlier turn in the continuation.
	Sessions []domain.AIAgentSession `json:"-"`
}

func trialSessionScope(c *fiber.Ctx, scope []byte) []byte {
	session, _ := c.Locals("auth_session").(service.AuthSessionSnapshot)
	return []byte("ai.rehearsal:v1:" + session.Scope + ":" + string(scope))
}

func trialContextScope(scope []byte) []byte {
	return []byte("ai.conversation:v1:" + string(scope))
}

func readTrialContext(cipher *whatsappcloud.TokenCipher, scope []byte, token, phone string, now time.Time) (trialConversation, error) {
	var state trialConversation
	if phone == "" {
		phone = "present"
	}
	if phone != "present" && phone != "absent" && phone != "unknown" {
		return state, repository.ErrAIBotTest
	}
	if token == "" {
		state.Phone = phone
		state.MemorySession = uuid.NewString()
		return state, nil
	}
	if len(token) > 56*1024 {
		return state, repository.ErrAIBotTest
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil {
		return state, repository.ErrAIBotTest
	}
	text, err := cipher.Open(raw, scope)
	if err != nil || json.Unmarshal([]byte(text), &state) != nil || state.Phone != phone || state.Issued > now.Unix() || now.Unix()-state.Issued >= 1800 {
		return trialConversation{}, repository.ErrAIBotTest
	}
	if now.Unix()-state.Issued >= 600 {
		state.Question = ""
	}
	return state, nil
}

func (state *trialConversation) prepare(trial *repository.AIBotTrial, question string) {
	if state.Version != trial.KnowledgeVersion {
		state.People = nil
		state.Question = ""
		state.Version = trial.KnowledgeVersion
	}
	c := &trial.Profile.RuntimeConversation
	if state.MemorySession == "" {
		state.MemorySession = uuid.NewString()
	}
	c.ContextOwner = sha256.Sum256([]byte("trial/" + state.MemorySession + "/" + state.Version))
	c.TrialMemory = true
	state.Sessions = c.Sessions
	c.Phone, c.LastQuestion, c.Presented, c.People = state.Phone, state.Question, state.Presented, state.People
	c.Fragments = []string{question}
}

func (state *trialConversation) advance(plan aibot.TurnPlan, answer domain.AIBotReply) {
	state.IntakeTurn = plan.Intake
	if plan.People != nil {
		state.People = plan.People
	}
	state.Question = plan.Question
	if answer.Text != "" {
		state.Presented = true
	}
}

func (state trialConversation) attach(cipher *whatsappcloud.TokenCipher, scope []byte, result fiber.Map, now time.Time) error {
	state.Issued = now.Unix()
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	encrypted, err := cipher.Seal(string(raw), scope)
	if err != nil {
		return err
	}
	token := base64.RawURLEncoding.EncodeToString(encrypted)
	if len(token) > 56*1024 {
		return repository.ErrAIBotTest
	}
	result["conversation_token"] = token
	if state.IntakeTurn {
		result["exclude_from_history"] = true
	}
	if len(state.People) > 0 {
		sample := make([]fiber.Map, 0, len(state.People))
		for _, row := range state.People {
			item := fiber.Map{"role": row.Role, "state": row.State, "kind": row.Kind, "activity": row.Title, "session": row.DateLabels(), "fields": row.Fields}
			if row.Reserved {
				item["reserved"] = true
				item["manual_reminder"] = row.ManualReminder
			}
			if row.ChannelConsent != nil {
				item["channel_consent"] = *row.ChannelConsent
			}
			if row.State == "draft" && row.Session == "" {
				for _, slot := range state.Sessions {
					if slot.ActivityID == row.Activity && !slot.Disabled {
						item["sample_slot"] = slot.StartsAt
						break
					}
				}
			}
			sample = append(sample, item)
		}
		result["simulated_requests"] = sample
	}
	return nil
}
