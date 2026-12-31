package agentfile

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

// Sections opt in individually, even when the sender exported everything.
// Skipping a general row is safe. Intake rows form a single reviewable unit.
type Selection struct {
	Sections     []string `json:"sections"`
	Replace      []string `json:"replace,omitempty"`
	SkipRows     []string `json:"skip_rows,omitempty"`
	AcceptPolicy bool     `json:"accept_policy,omitempty"`
}

func (s Selection) Has(section string) bool      { return slices.Contains(s.Sections, section) }
func (s Selection) Replaces(section string) bool { return slices.Contains(s.Replace, section) }

type Result struct {
	Draft    domain.AIBotProfile
	Warnings []string
}

func validID(id string) bool {
	u, err := uuid.Parse(id)
	return err == nil && u != uuid.Nil && u.String() == id
}

func (f File) Validate() error {
	if f.Format != Format || f.Schema != Schema || len(f.Available()) == 0 ||
		(f.Sections.Voice != nil && *f.Sections.Voice != voiceRef()) || len(f.Assets) > domain.AIAgentMaxImages || f.Sections.validatePrivacy() != nil {
		return Invalid
	}
	assets := map[string]bool{}
	for _, a := range f.Assets {
		if !validID(a.ID) || assets[a.ID] || len(a.Data) == 0 || len(a.Data) > domain.AIAgentImageBytes || (a.Ext != ".jpg" && a.Ext != ".png") {
			return Invalid
		}
		assets[a.ID] = true
	}
	if c := f.Sections.Agenda; c != nil {
		if len(c.Articles)+len(c.Sessions) == 0 || c.ImagesOmitted && (len(c.Articles) == 0 || len(f.Assets) > 0) {
			return Invalid
		}
		for _, row := range c.Articles {
			if !validID(row.ID) {
				return Invalid
			}
			if row.ImageID != "" {
				if !assets[row.ImageID] {
					return Invalid
				}
				delete(assets, row.ImageID)
			} else if row.SendWhen != "" {
				return Invalid
			}
		}
		for _, row := range c.Sessions {
			if !validID(row.ID) || !validID(row.ActivityID) {
				return Invalid
			}
		}
		if len(assets) > 0 {
			return Invalid
		}
	}
	if e := f.Sections.Examples; e != nil {
		if (len(e.Dialogues) == 0 && e.Text == "") || suspectExample.MatchString(e.Text) {
			return Invalid
		}
		for _, d := range e.Dialogues {
			if !validID(d.ID) || suspectExample.MatchString(d.Question+" "+d.Answer) {
				return Invalid
			}
		}
	}
	if k := f.Sections.Knowledge; k != nil {
		if len(k.Entries) == 0 && k.Text == "" {
			return Invalid
		}
		for _, e := range k.Entries {
			if !validID(e.ID) {
				return Invalid
			}
		}
	}
	_, err := f.Merge(Blank("Vista previa"), Selection{Sections: f.Available(), AcceptPolicy: true})
	if err != nil {
		return Invalid
	}
	return nil
}

func (f File) Merge(target domain.AIBotProfile, s Selection) (Result, error) {
	if len(s.Sections) == 0 || !subset(s.Sections, f.Available()) || !subset(s.Replace, s.Sections) || s.Replaces(Images) {
		return Result{}, SelectionError
	}
	in := f.Sections
	out := Result{Draft: target.Clone()}
	p := &out.Draft
	if s.Has(Voice) {
		if p.Voice != "" && p.Voice != in.Voice.Version && !s.Replaces(Voice) {
			return out, Problem("Confirma que quieres reemplazar la base de voz.")
		}
		p.Voice = in.Voice.Version
	}
	if s.Has(Local) {
		if (p.Personality != "" || p.Tone != "friendly" && p.Tone != "inherit") && !s.Replaces(Local) {
			return out, Problem("Confirma si quieres reemplazar la personalidad y el tono locales.")
		}
		p.Personality = in.Local.Personality
		if in.Local.Tone != "inherit" || p.Voice != "" {
			p.Tone = in.Local.Tone
		}
	}
	if err := in.mergeRows(&out, s); err != nil {
		return out, err
	}
	if s.Has(Examples) {
		e := in.Examples
		if s.Replaces(Examples) {
			p.Dialogues = []domain.AIAgentDialogue{}
			p.Examples = ""
		}
		if e.Text != "" {
			if p.Examples != "" {
				return out, Problem("Ambos agentes tienen ejemplos en texto anterior. Para sustituirlos, elige Reemplazar en Ejemplos.")
			}
			p.Examples = e.Text
		}
		p.Dialogues = append(p.Dialogues, remap{}.dialogues(e.Dialogues)...)
	}
	if s.Has(Knowledge) {
		k := in.Knowledge
		if s.Replaces(Knowledge) {
			p.KnowledgeEntries = []domain.AIKnowledgeEntry{}
			p.Knowledge = ""
		}
		if p.Knowledge != "" || (k.Text != "" && len(p.KnowledgeEntries) > 0) {
			return out, Problem("Hay información en el formato de texto anterior. Convierte el texto primero o elige Reemplazar en Información verificada.")
		}
		if !s.Replaces(Knowledge) {
			for _, a := range p.KnowledgeEntries {
				for _, b := range k.Entries {
					if strings.EqualFold(a.Title, b.Title) {
						return out, Problem("Ya hay una entrada con el mismo título. Revisa Información verificada o elige Reemplazar.")
					}
				}
			}
		}
		p.Knowledge = k.Text
		p.KnowledgeEntries = append(p.KnowledgeEntries, remap{}.entries(k.Entries)...)
	}
	if s.Has(Agenda) {
		if s.Replaces(Agenda) {
			p.Articles = []domain.AIAgentArticle{}
			p.Sessions = []domain.AIAgentSession{}
		}
		// Keep portable IDs through comparison. Only confirmation may stage
		// objects and bind these IDs to the destination library.
		links := remap{}
		for _, a := range f.Assets {
			links[a.ID] = a.ID
		}
		c, dropped := links.calendar(*in.Agenda, s.Has(Images))
		if dropped {
			out.Warnings = append(out.Warnings, UnlinkedWarning)
		}
		p.Articles = append(p.Articles, c.Articles...)
		p.Sessions = append(p.Sessions, c.Sessions...)
		if len(p.EventIDs) > 0 {
			out.Warnings = append(out.Warnings, "Se conservan los eventos vinculados en esta cuenta. Comprueba que sus fechas coincidan con las sesiones importadas.")
		}
	} else if s.Has(Images) {
		out.Warnings = append(out.Warnings, LibraryWarning)
	}
	if err := p.Validate(false); err != nil {
		return out, Problem(err.Error())
	}
	return out, nil
}

func (in Parts) mergeRows(out *Result, s Selection) error {
	p := &out.Draft
	if len(s.SkipRows) > 0 && !s.Has(General) {
		return SelectionError
	}
	if !s.Has(General) && !s.Has(Intake) {
		return nil
	}
	if s.Has(Intake) {
		if !s.AcceptPolicy {
			return Problem("Revisa las reglas y acepta los datos que podrá solicitar el agente.")
		}
		if p.RequestPolicy != nil && p.RequestPolicy.Enabled && !s.Replaces(Intake) {
			return Problem("Ya hay reglas para las solicitudes. Puedes conservarlas o reemplazarlas junto con sus filas.")
		}
	}
	// Preserve the identity of unchanged local rows. A partial replacement
	// occupies its old slots, so other rules never get silently reordered.
	prior := p.Instructions
	localIDs := map[string]string{}
	if s.Replaces(General) || s.Replaces(Intake) {
		p.Instructions = domain.AIBotInstructions{}
		for _, row := range prior {
			if replacingRow(s, p.RequestPolicy, row.ID) {
				localIDs[row.Text] = row.ID
			} else {
				p.Instructions = append(p.Instructions, row)
			}
		}
	}
	var add []Row
	if s.Has(General) {
		g := in.General
		allowed := make([]string, len(g.Rows))
		for i, row := range g.Rows {
			allowed[i] = row.ID
			if !slices.Contains(s.SkipRows, row.ID) {
				add = append(add, row)
			}
		}
		if !subset(s.SkipRows, allowed) {
			return SelectionError
		}
		if s.Replaces(General) || p.Topics == "" {
			p.Topics = g.Topics
		}
		if s.Replaces(General) || p.Boundaries == "" {
			p.Boundaries = g.Boundaries
		}
		if g.Topics != p.Topics || g.Boundaries != p.Boundaries {
			out.Warnings = append(out.Warnings, "Al añadir instrucciones se conservan los temas y límites locales que ya estén definidos.")
		}
	}
	if s.Has(Intake) {
		add = append(add, in.Intake.Rows...)
	}
	slices.SortFunc(add, func(a, b Row) int { return a.Position - b.Position })
	ids := remap{}
	free := domain.AIBotMaxInstructions - len(p.Instructions)
	remaining := domain.AIBotMaxInstructionSum
	for _, row := range p.Instructions {
		remaining -= utf8.RuneCountInString(row.Text)
	}
	total := 0
	for i, row := range add {
		if !validID(row.ID) || ids[row.ID] != "" || row.Position < 0 || row.Position >= domain.AIBotMaxInstructions || (i > 0 && row.Position == add[i-1].Position) {
			return Invalid
		}
		total += utf8.RuneCountInString(row.Text)
		next := row.AIBotInstruction
		if id := localIDs[next.Text]; id != "" {
			ids[row.ID] = id
		}
		next.ID = ids.next(row.ID)
		p.Instructions = append(p.Instructions, next)
	}
	if len(add) > free || total > remaining {
		return Problem(fmt.Sprintf("Caben %d instrucciones y %d caracteres. Seleccionaste %d y %d. Quita filas, omite una sección o elige Reemplazar.", free, remaining, len(add), total))
	}
	if s.Replaces(General) != s.Replaces(Intake) {
		var replace, extra domain.AIBotInstructions
		var incoming *domain.AIRequestPolicy
		if in.Intake != nil {
			incoming = &in.Intake.Policy
		}
		for i, row := range p.Instructions[len(p.Instructions)-len(add):] {
			if replacingRow(s, incoming, add[i].ID) {
				replace = append(replace, row)
			} else {
				extra = append(extra, row)
			}
		}
		p.Instructions = domain.AIBotInstructions{}
		for _, r := range prior {
			if !replacingRow(s, p.RequestPolicy, r.ID) {
				p.Instructions = append(p.Instructions, r)
			} else if len(replace) != 0 {
				p.Instructions = append(p.Instructions, replace[0])
				replace = replace[1:]
			}
		}
		p.Instructions = append(append(p.Instructions, replace...), extra...)
	}
	if s.Has(Intake) {
		rules := remap{}
		for _, row := range in.Intake.Rows {
			if !governs(&in.Intake.Policy, row.ID) {
				return Invalid
			}
			rules[row.ID] = ids[row.ID]
		}
		policy, err := rules.policy(&in.Intake.Policy)
		if err != nil {
			return err
		}
		p.RequestPolicy = policy
		if p.EffectiveRequestPolicy() == nil {
			out.Warnings = append(out.Warnings, "Una instrucción necesaria está pausada. El agente no podrá recoger solicitudes hasta que la actives.")
		}
	}
	return nil
}

func replacingRow(s Selection, p *domain.AIRequestPolicy, id string) bool {
	if governs(p, id) {
		return s.Replaces(Intake)
	}
	return s.Replaces(General)
}
