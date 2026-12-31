package agentfile

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

const syntheticSecret = "test fixture for agent transfer"

func TestCatalogCopiesAreLocalAndNeedKnowledge(t *testing.T) {
	a, keys := CatalogDraft("Alfa")
	b, other := CatalogDraft("Beta")
	if len(a.Instructions) != 8 || len(keys) != 8 || a.Voice != domain.AcroVoiceID || a.Knowledge != "" || a.Personality != "" || a.MemoryEnabled || a.Validate(false) != nil || a.Validate(true) == nil {
		t.Fatal("catalog draft is incomplete or included local facts")
	}
	total := 0
	for key, id := range keys {
		if !validID(id) || other[key] == id {
			t.Fatal("catalog row reused")
		}
	}
	for _, r := range a.Instructions {
		total += utf8.RuneCountInString(r.Text)
	}
	if total != 2057 {
		t.Fatalf("expected original rows, got %d characters", total)
	}
	a.Knowledge = "Sede local"
	if a.Validate(true) != nil {
		t.Fatal("complete catalog draft was rejected")
	}
	a.Instructions = slices.DeleteFunc(a.Instructions, func(r domain.AIBotInstruction) bool { return r.ID == keys["opcionales"] })
	a.RequestPolicy.Required[0] = "city"
	if b.EffectiveRequestPolicy() == nil || !b.EffectiveRequestPolicy().Allows("age") {
		t.Fatal("edits leaked to another branch")
	}
	a.RequestPolicy.Required[0] = "full_name"
	if effective := a.EffectiveRequestPolicy(); effective == nil || effective.Allows("age") || effective.Allows("mobile") {
		t.Fatal("missing row permitted collection")
	}
	if _, _, err := Export(a, ExportOptions{Sections: []string{Intake}}, nil); err == nil {
		t.Fatal("broken source row was silently transferred")
	}
}

func exported(t *testing.T, p domain.AIBotProfile, sections ...string) File {
	t.Helper()
	f, _, err := Export(p, ExportOptions{Sections: sections, Fictional: true}, func(string) (string, []byte, error) {
		return ".png", []byte("synthetic bytes for envelope unit tests"), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Sign(syntheticSecret); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	var restored File
	if json.Unmarshal(raw, &restored) != nil || restored.Verify(syntheticSecret) != nil {
		t.Fatal("signed file did not roundtrip")
	}
	return restored
}

func TestVoiceOnlyCannotBootstrapIntakeOrChangeLocalRules(t *testing.T) {
	a, _ := CatalogDraft("Private branch")
	a.Knowledge = "Local-only knowledge"
	a.EventIDs = []string{uuid.NewString()}
	a.MemoryEnabled = true
	f := exported(t, a, Voice)
	raw, _ := json.Marshal(f)
	for _, secret := range []string{a.Name, a.Knowledge, a.EventIDs[0], "memory_enabled", "policy", "instructions", domain.AcroVoiceCore()} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("private field in file, length %d", len(secret))
		}
	}
	opts := Selection{Sections: []string{Voice}}
	b, err := f.Merge(Blank("Beta"), opts)
	if err != nil || b.Draft.Voice != a.Voice || b.Draft.EffectiveRequestPolicy() != nil || len(b.Draft.Instructions) != 0 || b.Draft.Knowledge != "" {
		t.Fatal("voice produced intake or local data")
	}
	local, _ := CatalogDraft("Beta")
	before := local.Clone()
	c, err := f.Merge(local, opts)
	if err != nil || !before.Equal(c.Draft) || !before.Equal(local) {
		t.Fatal("voice-only merge altered local policy")
	}
}

func TestGeneralAndRulesSeparatedConserveOrderPausesAndCapacity(t *testing.T) {
	a, _ := CatalogDraft("Alfa")
	a.Instructions[2].Disabled = true
	f := exported(t, a, General, Intake)
	if len(f.Sections.General.Rows) != 3 || len(f.Sections.Intake.Rows) != 5 {
		t.Fatal("duplicated or lost source rows")
	}
	opts := Selection{Sections: []string{General, Intake}}
	if _, err := f.Merge(Blank("Nuevo"), opts); err == nil {
		t.Fatal("file silently enabled intake")
	}
	opts.AcceptPolicy = true
	c, err := f.Merge(Blank("Nuevo"), opts)
	if err != nil || len(c.Draft.Instructions) != 8 || c.Draft.EffectiveRequestPolicy() != nil || len(c.Warnings) == 0 {
		t.Fatal("paused rule was not preserved")
	}
	for i, row := range a.Instructions {
		if c.Draft.Instructions[i].ID == row.ID || c.Draft.Instructions[i].Text != row.Text {
			t.Fatal("row identity or order changed")
		}
	}
	b := Blank("Beta")
	b.Voice = domain.AcroVoiceID
	for i := 0; i < 17; i++ {
		b.Instructions = append(b.Instructions, domain.AIBotInstruction{ID: uuid.NewString(), Text: fmt.Sprintf("Local %d", i)})
	}
	if _, err = f.Merge(b, opts); err == nil || !strings.Contains(err.Error(), "Caben 3") {
		t.Fatal("17+8 should report free capacity")
	}
	opts.Sections = []string{General}
	if c, err = f.Merge(b, opts); err != nil || len(c.Draft.Instructions) != 20 || c.Draft.RequestPolicy != nil || c.Draft.Voice != b.Voice {
		t.Fatal("general merge affected other fields", err)
	}
	opts.SkipRows = []string{f.Sections.General.Rows[0].ID}
	if c, err = f.Merge(b, opts); err != nil || len(c.Draft.Instructions) != 19 {
		t.Fatal("explicit deselection failed")
	}
	opts.Sections = []string{General, Intake}
	opts.Replace = []string{General}
	opts.SkipRows = nil
	if c, err = f.Merge(b, opts); err != nil || len(c.Draft.Instructions) != 8 || len(b.Instructions) != 17 {
		t.Fatal("explicit replacement failed")
	}
	b.Instructions = b.Instructions[:8]
	for i := range b.Instructions {
		b.Instructions[i].Text = strings.Repeat("á", 998) + fmt.Sprint(i)
	}
	if _, err = f.Merge(b, Selection{Sections: []string{General}}); err == nil || !strings.Contains(err.Error(), "8 caracteres") {
		t.Fatal("character capacity ignored")
	}
}

func TestReplacingSectionsPreservesLocalOrderAndIdentity(t *testing.T) {
	current, _ := CatalogDraft("Alfa")
	f := exported(t, current, General, Intake)
	for _, sections := range [][]string{{General}, {Intake}, {General, Intake}} {
		selection := Selection{Sections: sections, Replace: sections, AcceptPolicy: true}
		result, err := f.Merge(current, selection)
		if err != nil || !result.Draft.Equal(current) {
			t.Fatalf("unchanged %v would invalidate a test or reorder local rules: %v", sections, err)
		}
	}
	next, _ := CatalogDraft("Beta")
	next.Instructions[2].Text += " Solicita permiso."
	f = exported(t, next, Intake)
	result, err := f.Merge(current, Selection{Sections: []string{Intake}, Replace: []string{Intake}, AcceptPolicy: true})
	if err != nil || result.Draft.Equal(current) || result.Draft.EffectiveRequestPolicy() == nil {
		t.Fatal("updated rule was not rebound to its visible instruction", err)
	}
	for i, row := range result.Draft.Instructions {
		if row.Text != next.Instructions[i].Text || (i != 2 && row.ID != current.Instructions[i].ID) || row.ID == next.Instructions[i].ID {
			t.Fatalf("unrelated row moved or lost its local id at %d", i)
		}
	}
}

func TestPortableReferencesAndFictionalSamples(t *testing.T) {
	a, _ := CatalogDraft("Private")
	activity, image := uuid.NewString(), uuid.NewString()
	a.Sessions = []domain.AIAgentSession{
		{ID: uuid.NewString(), ActivityID: activity, Title: "Taller", StartsAt: "2030-03-21T17:00:00-05:00"},
		{ID: uuid.NewString(), ActivityID: activity, Title: "Taller", StartsAt: "2030-03-22T17:00:00-05:00"},
	}
	a.Articles = []domain.AIAgentArticle{{ID: uuid.NewString(), Title: "Sesión", Text: "Información", ImageID: image, SendWhen: "Cuando se solicite."}}
	a.KnowledgeEntries = []domain.AIKnowledgeEntry{{ID: uuid.NewString(), Title: "Precios", Text: "Entrada libre", Disabled: true}}
	a.Dialogues = []domain.AIAgentDialogue{
		{ID: uuid.NewString(), Question: "¿Dónde?", Answer: "En la sede", Disabled: true},
		{ID: uuid.NewString(), Question: "Mi teléfono es +51 900 000 000", Answer: "Muy bien."},
	}
	a.Examples = "fake@example.invalid"
	f := exported(t, a, Agenda, Images, Knowledge, Examples)
	raw, _ := json.Marshal(f)
	for _, secret := range []string{activity, image, a.Articles[0].ID, a.KnowledgeEntries[0].ID, a.Dialogues[0].ID, a.Examples, "900 000"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("local reference or personal data exported")
		}
	}
	if len(f.Assets) != 1 || f.Assets[0].ID != f.Sections.Agenda.Articles[0].ImageID {
		t.Fatal("lost portable image")
	}
	c, err := f.Merge(Blank("Beta"), Selection{Sections: []string{Agenda, Knowledge, Examples}})
	if err != nil {
		t.Fatal(err)
	}
	b := c.Draft
	if b.Sessions[0].ActivityID != b.Sessions[1].ActivityID || b.Sessions[0].ActivityID == f.Sections.Agenda.Sessions[0].ActivityID || b.Articles[0].ImageID != "" || b.Articles[0].SendWhen != "" || len(c.Warnings) == 0 {
		t.Fatal("portable grouping or detached image invalid")
	}
	if len(b.Dialogues) != 1 || !b.Dialogues[0].Disabled || !b.KnowledgeEntries[0].Disabled {
		t.Fatal("paused rows unexpectedly active")
	}
	without := exported(t, a, Agenda)
	c, err = without.Merge(Blank("Beta"), Selection{Sections: []string{Agenda}})
	if err != nil || !slices.Contains(c.Warnings, UnlinkedWarning) || c.Draft.Articles[0].SendWhen != "" {
		t.Fatal("recipient not warned about detached images", err)
	}
	f.Sections.Agenda.Articles[0].ImageID = uuid.NewString()
	if f.Validate() == nil {
		t.Fatal("broken image reference accepted")
	}
}

func TestSuspectedPrivateTextExcludedBeforeSharing(t *testing.T) {
	a, _ := CatalogDraft("Alfa")
	a.Knowledge = "Atención\nContraseña: confidencial"
	if _, _, err := Export(a, ExportOptions{Sections: []string{Knowledge}}, nil); err == nil {
		t.Fatal("credential assignment shared")
	}
	a.Examples = "Cliente · Nombre completo: Persona de prueba"
	if _, _, err := Export(a, ExportOptions{Sections: []string{Examples}, Fictional: true}, nil); err == nil {
		t.Fatal("identifying example shared")
	}
	exported(t, a, Voice, Intake)
}

func TestTransferTamperingAndPreviewScope(t *testing.T) {
	a, _ := CatalogDraft("Alfa")
	f := exported(t, a, Voice, General)
	if f.Verify("rotated") == nil {
		t.Fatal("foreign signature accepted")
	}
	f.Schema++
	if f.Verify(syntheticSecret) == nil {
		t.Fatal("wrong schema accepted")
	}
	f.Schema--
	f.Sections.General.Rows[0].Text = "Cambio"
	if f.Verify(syntheticSecret) == nil {
		t.Fatal("modified file accepted")
	}
	scope := Scope{Account: uuid.New(), User: uuid.New(), Session: "session-a"}
	now := time.Unix(1800000000, 0)
	token := scope.Issue(syntheticSecret, false, "plan", now)
	if !scope.Valid(syntheticSecret, false, "plan", token, now) {
		t.Fatal("valid token rejected")
	}
	if scope.Valid(syntheticSecret, true, "plan", token, now) || scope.Valid(syntheticSecret, false, "other", token, now) || scope.Valid(syntheticSecret, false, "plan", token, now.Add(previewTTL)) {
		t.Fatal("token scope or lifetime ignored")
	}
	for _, other := range []Scope{{uuid.New(), scope.User, scope.Session}, {scope.Account, uuid.New(), scope.Session}, {scope.Account, scope.User, "session-b"}} {
		if other.Valid(syntheticSecret, false, "plan", token, now) {
			t.Fatal("preview reused by a different actor or session")
		}
	}
}
