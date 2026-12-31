// Package agentfile builds independent agent drafts. A file is a strict
// allowlist of portable fields, never a serialized bot or account record.
package agentfile

import (
	_ "embed"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

//go:embed skills/nueva_acropolis/v1/defaults.json
var acroDefaults string

type Template struct {
	SchemaVersion int    `json:"schema_version"`
	Key           string `json:"template"`
	Version       string `json:"version"`
	Rows          []struct {
		Key      string `json:"key"`
		Text     string `json:"text"`
		Disabled bool   `json:"disabled"`
	} `json:"editable_instructions"`
	Policy domain.AIRequestPolicy `json:"proposed_request_policy"`
}

// Decode a fresh copy. A future version must retain its own template,
// immutable voice resource and a separately reviewed row-to-policy binding.
func Catalog() Template {
	var t Template
	if json.Unmarshal([]byte(acroDefaults), &t) != nil || t.SchemaVersion != 1 ||
		t.Key+"@"+t.Version != domain.AcroVoiceID || len(t.Rows) != 8 {
		panic("invalid agent template")
	}
	return t
}

func Blank(name string) domain.AIBotProfile {
	return domain.AIBotProfile{Name: strings.TrimSpace(name), Model: domain.DefaultAIBotModel, Tone: "friendly", HandoffMode: "confirm"}
}

// CatalogDraft is called only on explicit creation. Saving, opening, and
// transferring the internal voice never invoke this initializer.
func CatalogDraft(name string) (domain.AIBotProfile, map[string]string) {
	t := Catalog()
	p := Blank(name)
	p.Voice = domain.AcroVoiceID
	p.Tone = "inherit"
	p.Topics = "Actividades de la filial, información para asistir y solicitudes de participación."
	p.Boundaries = "Usa solo datos verificados de esta filial y la Agenda vigente. El equipo revisa cada solicitud. No prometas una plaza, un precio ni una fecha sin confirmar."
	rows := make(map[string]string, len(t.Rows))
	for _, row := range t.Rows {
		id := uuid.NewString()
		rows[row.Key] = id
		p.Instructions = append(p.Instructions, domain.AIBotInstruction{ID: id, Text: row.Text, Disabled: row.Disabled})
	}
	t.Policy.InstructionIDs = []string{rows["interes"], rows["requeridos"], rows["revision"]}
	t.Policy.OptionalInstructionID = rows["opcionales"]
	t.Policy.CompanionInstructionID = rows["acompanantes"]
	p.RequestPolicy = &t.Policy
	return p, rows
}
