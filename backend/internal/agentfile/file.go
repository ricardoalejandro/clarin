package agentfile

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

type Problem string

func (e Problem) Error() string { return string(e) }

const (
	Format = "clarin-agent"
	Schema = 1
	// Eight 5 MiB images in base64 plus the complete, escaped text envelope.
	MaxBytes               = 55 << 20
	Invalid        Problem = "El archivo está incompleto, se modificó o corresponde a otra versión. Vuelve a exportarlo desde Clarín."
	SelectionError Problem = "Revisa las secciones seleccionadas y vuelve a comparar."
)

const (
	Voice     = "voice"
	Local     = "personality"
	General   = "instructions"
	Intake    = "requests"
	Examples  = "examples"
	Knowledge = "knowledge"
	Agenda    = "agenda"
	Images    = "images"
)

var sectionNames = []string{Voice, Local, General, Intake, Examples, Knowledge, Agenda, Images}

type File struct {
	Format    string  `json:"format"`
	Schema    int     `json:"schema_version"`
	Sections  Parts   `json:"sections"`
	Assets    []Image `json:"assets,omitempty"`
	Signature string  `json:"signature"`
}
type Parts struct {
	Voice     *VoiceRef     `json:"voice,omitempty"`
	Local     *Adjustments  `json:"personality,omitempty"`
	General   *Instructions `json:"instructions,omitempty"`
	Intake    *Rules        `json:"requests,omitempty"`
	Examples  *Samples      `json:"examples,omitempty"`
	Knowledge *Facts        `json:"knowledge,omitempty"`
	Agenda    *Calendar     `json:"agenda,omitempty"`
}
type VoiceRef struct {
	Version string `json:"version"`
	Digest  string `json:"sha256"`
}

func voiceRef() VoiceRef {
	digest := sha256.Sum256(domain.AcroVoiceJSON())
	return VoiceRef{Version: domain.AcroVoiceID, Digest: hex.EncodeToString(digest[:])}
}

type Adjustments struct {
	Tone        string `json:"tone"`
	Personality string `json:"personality"`
}
type Row struct {
	domain.AIBotInstruction
	Position int `json:"position"`
}
type Instructions struct {
	Topics     string `json:"topics"`
	Boundaries string `json:"boundaries"`
	Rows       []Row  `json:"rows"`
}
type Rules struct {
	Rows   []Row                  `json:"rows"`
	Policy domain.AIRequestPolicy `json:"policy"`
}
type Samples struct {
	Text      string                   `json:"text,omitempty"`
	Dialogues []domain.AIAgentDialogue `json:"dialogues,omitempty"`
}
type Facts struct {
	Text    string                    `json:"text,omitempty"`
	Entries []domain.AIKnowledgeEntry `json:"entries,omitempty"`
}
type Calendar struct {
	Articles      []domain.AIAgentArticle `json:"articles,omitempty"`
	Sessions      []domain.AIAgentSession `json:"sessions,omitempty"`
	ImagesOmitted bool                    `json:"images_omitted,omitempty"`
}
type Image struct {
	ID   string `json:"id"`
	Ext  string `json:"ext"`
	Data []byte `json:"data"`
}

func (f File) Available() []string {
	p := f.Sections
	present := []bool{p.Voice != nil, p.Local != nil, p.General != nil, p.Intake != nil, p.Examples != nil, p.Knowledge != nil, p.Agenda != nil, len(f.Assets) > 0}
	var names []string
	for i, ok := range present {
		if ok {
			names = append(names, sectionNames[i])
		}
	}
	return names
}

func subset(selected, allowed []string) bool {
	for i, key := range selected {
		if !slices.Contains(allowed, key) || slices.Contains(selected[:i], key) {
			return false
		}
	}
	return true
}

// The two maps are intentionally independent. Each side sees only its own
// UUIDs plus opaque, single-file references, including activity grouping.
type remap map[string]string

func (m remap) next(key string) string {
	if key == "" {
		return ""
	}
	if _, ok := m[key]; !ok {
		m[key] = uuid.NewString()
	}
	return m[key]
}

func governs(p *domain.AIRequestPolicy, id string) bool {
	return p != nil && p.Enabled && (slices.Contains(p.InstructionIDs, id) || p.OptionalInstructionID == id || p.CompanionInstructionID == id)
}

func (m remap) policy(p *domain.AIRequestPolicy) (*domain.AIRequestPolicy, error) {
	if p == nil || !p.Enabled || len(p.InstructionIDs) == 0 {
		return nil, Invalid
	}
	out := p.Clone()
	for i, id := range out.InstructionIDs {
		if m[id] == "" {
			return nil, Problem("Una regla ya no tiene su instrucción de origen. Revisa Solicitudes antes de compartirla.")
		}
		out.InstructionIDs[i] = m[id]
	}
	if (p.OptionalInstructionID != "" && m[p.OptionalInstructionID] == "") || (p.CompanionInstructionID != "" && m[p.CompanionInstructionID] == "") {
		return nil, Problem("Falta una instrucción de datos opcionales o acompañantes. Revisa Solicitudes antes de compartirla.")
	}
	out.OptionalInstructionID = m[p.OptionalInstructionID]
	out.CompanionInstructionID = m[p.CompanionInstructionID]
	return out, nil
}

func (m remap) calendar(in Calendar, images bool) (Calendar, bool) {
	out := Calendar{Articles: slices.Clone(in.Articles), Sessions: slices.Clone(in.Sessions)}
	dropped := in.ImagesOmitted
	for i := range out.Articles {
		row := &out.Articles[i]
		row.ID = m.next(row.ID)
		if row.ImageID != "" && !images {
			row.ImageID, row.SendWhen = "", ""
			dropped = true
		} else {
			row.ImageID = m.next(row.ImageID)
		}
	}
	for i := range out.Sessions {
		row := &out.Sessions[i]
		row.ID = m.next(row.ID)
		row.ActivityID = m.next(row.ActivityID)
	}
	out.ImagesOmitted = dropped
	return out, dropped
}

func (m remap) entries(in []domain.AIKnowledgeEntry) []domain.AIKnowledgeEntry {
	out := slices.Clone(in)
	for i := range out {
		out[i].ID = m.next(out[i].ID)
	}
	return out
}
func (m remap) dialogues(in []domain.AIAgentDialogue) []domain.AIAgentDialogue {
	out := slices.Clone(in)
	for i := range out {
		out[i].ID = m.next(out[i].ID)
	}
	return out
}
