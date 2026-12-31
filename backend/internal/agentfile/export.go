package agentfile

import (
	"encoding/json"
	"regexp"
	"slices"

	"github.com/naperu/clarin/internal/domain"
)

const (
	LocalWarning    = "Revisa el texto libre. Puede mencionar sedes, fechas o condiciones locales incluso si omites la Agenda."
	UnlinkedWarning = "Las fichas nuevas se copiarán sin imágenes ni condiciones de envío."
	LibraryWarning  = "Las imágenes se añadirán a la biblioteca. Elige también Agenda para vincularlas a las fichas nuevas."
	FictionWarning  = "Se excluyeron ejemplos con posibles datos personales. Comparte solo ejemplos inventados."
)

// The operator must explicitly attest to fictional examples. Treat signals
// of live chats or identifying data as a veto, even with that attestation.
var suspectExample = regexp.MustCompile(`(?i)(@|(?:[0-9][\s.()+/-]*){7}|https?://|wa\.me|(?:dni|pasaporte|documento|tel[eé]fono|celular|nombre(?: completo)?|direcci[oó]n)\s*[:#]|\b(?:mi nombre es|me llamo|mi correo es|vivo en)\s+\p{L}|\b(?:cliente|contacto|lead)\s*#?\d+|\[?\d{1,2}:\d{2}[,\s]+\d{1,2}/)`)

// Credentials and case notes are not part of the transfer schema. In
// addition to domain.SafeAIBotText, catch common pasted assignments in
// selected free text before the package is signed or sent to the browser.
var privateAssignment = regexp.MustCompile(`(?i)(?:password|passwd|contrase[ñn]a|token|api[ _-]?key|client[ _-]?secret)\s*[:=]\s*\S|-----BEGIN [A-Z ]*PRIVATE KEY-----`)

func (parts Parts) validatePrivacy() error {
	raw, err := json.Marshal(parts)
	if err != nil || privateAssignment.Match(raw) {
		return Problem("Hay una posible clave en el contenido elegido. Retírala o excluye esa sección antes de compartir.")
	}
	return nil
}

type ExportOptions struct {
	Sections  []string `json:"sections"`
	Fictional bool     `json:"fictional_examples"`
}

// LoadImage is the only link to storage. The server supplies an account-bound
// loader. Neither local IDs, upload names, URLs nor object keys go in the file.
type LoadImage func(id string) (extension string, data []byte, err error)

func Export(source domain.AIBotProfile, opts ExportOptions, load LoadImage) (File, []string, error) {
	f := File{Format: Format, Schema: Schema}
	if len(opts.Sections) == 0 || !subset(opts.Sections, sectionNames) {
		return File{}, nil, SelectionError
	}
	p := source.Clone()
	if err := p.Validate(false); err != nil {
		return File{}, nil, Problem(err.Error())
	}
	use := func(k string) bool { return slices.Contains(opts.Sections, k) }
	out := &f.Sections
	var warnings []string
	if use(Voice) && p.Voice == domain.AcroVoiceID {
		ref := voiceRef()
		out.Voice = &ref
	}
	if use(Local) {
		out.Local = &Adjustments{Tone: p.Tone, Personality: p.Personality}
	}
	if use(General) || use(Intake) || use(Examples) || use(Knowledge) || use(Local) {
		warnings = append(warnings, LocalWarning)
	}
	if use(General) {
		out.General = &Instructions{Topics: p.Topics, Boundaries: p.Boundaries, Rows: []Row{}}
	}
	if use(Intake) {
		out.Intake = &Rules{}
	}
	rows := remap{}
	for i, row := range p.Instructions {
		isRule := governs(p.RequestPolicy, row.ID)
		if isRule && !use(Intake) || !isRule && !use(General) {
			continue
		}
		row.ID = rows.next(row.ID)
		record := Row{AIBotInstruction: row, Position: i}
		if isRule {
			out.Intake.Rows = append(out.Intake.Rows, record)
		} else {
			out.General.Rows = append(out.General.Rows, record)
		}
	}
	if use(Intake) {
		rules, err := rows.policy(p.RequestPolicy)
		if err != nil {
			return File{}, nil, err
		}
		out.Intake.Policy = *rules
	}
	if use(Examples) {
		if !opts.Fictional {
			return File{}, nil, Problem("Confirma que los ejemplos son ficticios y no incluyen datos personales.")
		}
		list := slices.DeleteFunc(p.Dialogues, func(d domain.AIAgentDialogue) bool { return suspectExample.MatchString(d.Question + " " + d.Answer) })
		text := p.Examples
		if suspectExample.MatchString(text) {
			text = ""
		}
		if len(list) != len(p.Dialogues) || text != p.Examples {
			warnings = append(warnings, FictionWarning)
		}
		if len(list) == 0 && text == "" {
			return File{}, nil, Problem("No hay ejemplos ficticios que se puedan compartir. Desmarca Ejemplos o sustituye los datos personales.")
		}
		out.Examples = &Samples{Text: text, Dialogues: remap{}.dialogues(list)}
	}
	if use(Knowledge) && (p.Knowledge != "" || len(p.KnowledgeEntries) > 0) {
		out.Knowledge = &Facts{Text: p.Knowledge, Entries: remap{}.entries(p.KnowledgeEntries)}
	}
	links := remap{}
	if use(Images) {
		if !use(Agenda) {
			warnings = append(warnings, LibraryWarning)
		}
		for _, a := range p.Articles {
			if a.ImageID == "" {
				continue
			}
			if load == nil {
				return File{}, nil, Problem("No se puede leer la biblioteca de imágenes. Prueba sin imágenes.")
			}
			ext, data, err := load(a.ImageID)
			if err != nil {
				return File{}, nil, err
			}
			f.Assets = append(f.Assets, Image{ID: links.next(a.ImageID), Ext: ext, Data: data})
		}
	}
	if use(Agenda) && len(p.Sessions)+len(p.Articles) > 0 {
		cal, dropped := links.calendar(Calendar{Articles: p.Articles, Sessions: p.Sessions}, use(Images))
		if dropped {
			warnings = append(warnings, UnlinkedWarning)
		}
		out.Agenda = &cal
	}
	if !subset(opts.Sections, f.Available()) {
		return File{}, nil, SelectionError
	}
	if err := out.validatePrivacy(); err != nil {
		return File{}, nil, err
	}
	return f, warnings, nil
}
