package domain

import (
	_ "embed"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// A stored profile pins a *specific*, immutable version. A future catalogue
// entry must use its own ID and keep the previous resource for old drafts.
const AcroVoiceID = "nueva_acropolis@1.0.0-propuesta.1"

//go:embed skills/nueva_acropolis/v1/voice.json
var acroVoice string

type AIVoice struct {
	Key      string            `json:"base_key"`
	Version  string            `json:"base_version"`
	Core     string            `json:"runtime_core"`
	Modules  map[string]string `json:"runtime_modules"`
	Examples [][]string        `json:"voice_examples"`
	Identity struct {
		Welcome string `json:"first_response"`
		Neutral string `json:"neutral_first_response"`
	} `json:"identity"`
}

var acroBase = func() AIVoice {
	var v AIVoice
	if json.Unmarshal([]byte(acroVoice), &v) != nil || v.Key+"@"+v.Version != AcroVoiceID || v.Core == "" || v.Identity.Neutral == "" {
		panic("invalid bundled voice")
	}
	return v
}()

func AcroVoiceCore() string { return acroBase.Core }
func AcroVoiceJSON() []byte { return []byte(acroVoice) }
func (p AIBotProfile) NeedsPinnedVoice() bool {
	return p.Tone == "inherit" && p.Voice == ""
}
func (p AIBotProfile) Introduction(neutral bool) string {
	if p.Voice != AcroVoiceID {
		return ""
	}
	if neutral {
		return acroBase.Identity.Neutral
	}
	return acroBase.Identity.Welcome
}

type AIKnowledgeEntry struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Text     string `json:"text"`
	Disabled bool   `json:"disabled,omitempty"`
}

// Sessions belong to this agent's agenda, never to CRM membership records.
// IDs are stable across time edits. A participant belongs to an activity
// and can request another session without becoming a second person.
type AIAgentSession struct {
	AutoReserve    bool   `json:"auto_reserve,omitempty"`
	ManualReminder bool   `json:"manual_reminder,omitempty"`
	ID             string `json:"id"`
	ActivityID     string `json:"activity_id"`
	Title          string `json:"title"`
	StartsAt       string `json:"starts_at"`
	Location       string `json:"location,omitempty"`
	Disabled       bool   `json:"disabled,omitempty"`
}

type AIRequestPolicy struct {
	Enabled                bool     `json:"enabled"`
	Purpose                string   `json:"purpose"`
	Required               []string `json:"required"`
	Optional               []string `json:"optional"`
	AllowCompanions        bool     `json:"allow_companions"`
	SharedWhenExplicit     []string `json:"shared_when_explicit"`
	InstructionIDs         []string `json:"instruction_ids"`
	OptionalInstructionID  string   `json:"optional_instruction_id,omitempty"`
	CompanionInstructionID string   `json:"companion_instruction_id,omitempty"`
}

func (p *AIRequestPolicy) Clone() *AIRequestPolicy {
	if p == nil {
		return nil
	}
	out := *p
	out.Required = slices.Clone(p.Required)
	out.Optional = slices.Clone(p.Optional)
	out.SharedWhenExplicit = slices.Clone(p.SharedWhenExplicit)
	out.InstructionIDs = slices.Clone(p.InstructionIDs)
	return &out
}

func (p *AIRequestPolicy) Equal(o *AIRequestPolicy) bool {
	if p == nil || o == nil {
		return p == o
	}
	return p.Enabled == o.Enabled && p.Purpose == o.Purpose && p.AllowCompanions == o.AllowCompanions &&
		slices.Equal(p.Required, o.Required) && slices.Equal(p.Optional, o.Optional) &&
		slices.Equal(p.SharedWhenExplicit, o.SharedWhenExplicit) && slices.Equal(p.InstructionIDs, o.InstructionIDs) &&
		p.OptionalInstructionID == o.OptionalInstructionID && p.CompanionInstructionID == o.CompanionInstructionID
}

func (p *AIRequestPolicy) Allows(field string) bool {
	return p != nil && p.Enabled && (slices.Contains(p.Required, field) || slices.Contains(p.Optional, field))
}

func localID(id string) bool {
	u, err := uuid.Parse(id)
	return err == nil && u != uuid.Nil && u.String() == id
}

func (p *AIRequestPolicy) valid() bool {
	if p == nil || !p.Enabled {
		return true
	}
	if !slices.Contains([]string{"event_interest", "reservation", "quote", "inquiry"}, p.Purpose) ||
		len(p.Required) == 0 || len(p.InstructionIDs) == 0 || len(p.InstructionIDs) > AIBotMaxInstructions {
		return false
	}
	bound := map[string]bool{}
	for _, id := range p.InstructionIDs {
		if bound[id] || !localID(id) {
			return false
		}
		bound[id] = true
	}
	if p.OptionalInstructionID != "" && !localID(p.OptionalInstructionID) || p.CompanionInstructionID != "" && !localID(p.CompanionInstructionID) {
		return false
	}
	fields := map[string]bool{}
	for _, k := range slices.Concat(p.Required, p.Optional) {
		if fields[k] {
			return false
		}
		switch k {
		case "full_name", "email", "participation_date":
		case "age", "mobile":
			if slices.Contains(p.Required, k) {
				return false
			}
		case "city", "service", "quantity":
			if p.Purpose == "event_interest" {
				return false
			}
		default:
			return false
		}
		fields[k] = true
	}
	for _, k := range p.SharedWhenExplicit {
		if !p.AllowCompanions || (k != "email" && k != "participation_date") || !fields[k] {
			return false
		}
		delete(fields, k)
	}
	return true
}

// Missing, removed and inactive source rows fail closed. In particular an
// import containing only the institutional voice never enables intake.
func (p AIBotProfile) EffectiveRequestPolicy() *AIRequestPolicy {
	r := p.RequestPolicy
	if r == nil || !r.Enabled || !r.valid() {
		return nil
	}
	active := map[string]bool{}
	for _, row := range p.Instructions {
		active[row.ID] = !row.Disabled
	}
	for _, id := range r.InstructionIDs {
		if !active[id] {
			return nil
		}
	}
	out := r.Clone()
	if r.OptionalInstructionID != "" && !active[r.OptionalInstructionID] {
		out.Optional = []string{}
		out.SharedWhenExplicit = slices.DeleteFunc(out.SharedWhenExplicit, func(k string) bool { return !slices.Contains(out.Required, k) })
	}
	if r.CompanionInstructionID != "" && !active[r.CompanionInstructionID] {
		out.AllowCompanions = false
		out.SharedWhenExplicit = []string{}
	}
	return out
}

func (p AIBotProfile) HasKnowledge() bool {
	return strings.TrimSpace(p.Knowledge) != "" || slices.ContainsFunc(p.KnowledgeEntries, func(v AIKnowledgeEntry) bool { return !v.Disabled && strings.TrimSpace(v.Text) != "" })
}

func (p *AIBotProfile) validateLocalPolicy() error {
	if p.Voice != "" && p.Voice != AcroVoiceID {
		return errors.New("La versión de la personalidad no está disponible.")
	}
	if !p.RequestPolicy.valid() {
		return errors.New("Revisa los datos que el agente puede pedir y las instrucciones correspondientes.")
	}
	if p.RequestPolicy != nil {
		p.RequestPolicy = p.RequestPolicy.Clone()
		if !p.RequestPolicy.Enabled {
			p.RequestPolicy = &AIRequestPolicy{}
		}
		r := p.RequestPolicy
		if r.Optional == nil {
			r.Optional = []string{}
		}
		if r.Required == nil {
			r.Required = []string{}
		}
		if r.InstructionIDs == nil {
			r.InstructionIDs = []string{}
		}
		if r.SharedWhenExplicit == nil {
			r.SharedWhenExplicit = []string{}
		}
	}
	if len(p.KnowledgeEntries) > 20 || (len(p.KnowledgeEntries) > 0 && p.Knowledge != "") {
		return errors.New("Usa hasta 20 entradas de información verificada. Convierte el texto anterior antes de añadir otras.")
	}
	seen := make(map[string]bool)
	validID := func(id string) bool {
		if !localID(id) || seen[id] {
			return false
		}
		seen[id] = true
		return true
	}
	total := 0
	p.KnowledgeEntries = slices.Clone(p.KnowledgeEntries)
	for i := range p.KnowledgeEntries {
		e := &p.KnowledgeEntries[i]
		e.Title = strings.TrimSpace(e.Title)
		e.Text = strings.TrimSpace(e.Text)
		total += utf8.RuneCountInString(e.Text)
		if !validID(e.ID) || e.Title == "" || strings.ContainsAny(e.Title, "\r\n\t") || !SafeAIBotText(e.Title, 100) || e.Text == "" || total > 8000 || !SafeAIBotText(e.Text, 8000) {
			return errors.New("Completa el título y el contenido de cada entrada. Los textos admiten hasta 8000 caracteres en total.")
		}
	}
	if len(p.Sessions) > 48 {
		return errors.New("La agenda admite hasta 48 sesiones.")
	}
	p.Sessions = slices.Clone(p.Sessions)
	titles := map[string]string{}
	booking := map[string][2]bool{}
	moments := map[string]bool{}
	for i := range p.Sessions {
		s := &p.Sessions[i]
		s.Title = strings.TrimSpace(s.Title)
		s.Location = strings.TrimSpace(s.Location)
		t, err := time.Parse(time.RFC3339, s.StartsAt)
		if !validID(s.ID) || !localID(s.ActivityID) || s.Title == "" || !SafeAIBotText(s.Title, 100) || !SafeAIBotText(s.Location, 200) || strings.ContainsAny(s.Title+s.Location, "\t\r\n") || err != nil || t.Year() < 2000 || t.Year() > 2150 || t.Second() != 0 || t.Nanosecond() != 0 {
			return errors.New("Revisa la actividad, la fecha y la hora de cada sesión.")
		}
		if prev := titles[s.ActivityID]; prev != "" && prev != s.Title {
			return errors.New("Todas las sesiones de la actividad deben usar el mismo título.")
		}
		titles[s.ActivityID] = s.Title
		mode := [2]bool{s.AutoReserve, s.ManualReminder}
		if s.ManualReminder && !s.AutoReserve {
			return errors.New("El aviso de recordatorio requiere reserva automática.")
		}
		if prev, exists := booking[s.ActivityID]; exists && prev != mode {
			return errors.New("Todas las fechas de una actividad deben usar la misma configuración de reserva y recordatorio.")
		}
		booking[s.ActivityID] = mode
		key := s.ActivityID + "/" + t.UTC().Format(time.RFC3339)
		if moments[key] {
			return errors.New("La actividad ya tiene una sesión a esa hora.")
		}
		moments[key] = true
	}
	return nil
}
