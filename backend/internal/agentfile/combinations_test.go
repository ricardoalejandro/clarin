package agentfile

import (
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

// Each section can be absent from the file, present but unchecked by the
// recipient, or selected. Only the last state may affect the destination.
func TestAgentFileSectionCombinations(t *testing.T) {
	src, _ := CatalogDraft("Alfa")
	src.Personality, src.Tone = "Explica con ejemplos breves.", "concise"
	src.EventIDs = []string{uuid.NewString()}
	src.MemoryEnabled = true
	src.ConversationContext = domain.AIContextLimits{Tokens: 24000, Minutes: 10080, Recall: 8}
	src.FollowUp = domain.AIFollowSettings{Enabled: true, First: 3, Start: 8, End: 17, Days: 127, Instructions: "Aviso del agente de origen."}
	src.Dialogues = []domain.AIAgentDialogue{{ID: uuid.NewString(), Question: "¿Dónde?", Answer: "En el patio", Disabled: true}}
	src.KnowledgeEntries = []domain.AIKnowledgeEntry{{ID: uuid.NewString(), Title: "Horario", Text: "Cada jueves", Disabled: true}}
	src.Sessions = []domain.AIAgentSession{{ID: uuid.NewString(), ActivityID: uuid.NewString(), Title: "Charla", StartsAt: "2099-01-10T18:00:00-05:00"}}
	src.Articles = []domain.AIAgentArticle{{ID: uuid.NewString(), Title: "Cartel", Text: "Visita el patio.", ImageID: uuid.NewString(), SendWhen: "Cuando lo pidan."}}
	local, _ := CatalogDraft("Beta")
	local.Voice, local.Tone, local.Personality = "", "professional", "Usa usted."
	local.EventIDs = []string{uuid.NewString()}
	local.Topics = "Temas de Beta"
	local.ConversationContext = domain.AIContextLimits{Tokens: 4000, Minutes: 60, Recall: 0}
	local.FollowUp = domain.AIFollowSettings{First: 8, Start: 9, End: 13, Days: 62}
	local.Dialogues = []domain.AIAgentDialogue{{ID: uuid.NewString(), Question: "¿Tiempo?", Answer: "Una hora"}}
	local.KnowledgeEntries = []domain.AIKnowledgeEntry{{ID: uuid.NewString(), Title: "Día", Text: "Sábado"}}
	local.Sessions = []domain.AIAgentSession{{ID: uuid.NewString(), ActivityID: uuid.NewString(), Title: "Jornada", StartsAt: "2099-02-10T18:00:00-05:00"}}
	local.Articles = []domain.AIAgentArticle{{ID: uuid.NewString(), Title: "Díptico", Text: "Te esperamos.", ImageID: uuid.NewString(), SendWhen: "Si piden el díptico."}}
	for i := range local.Instructions {
		local.Instructions[i].Text += " Local."
	}
	if local.Validate(false) != nil || src.Validate(false) != nil {
		t.Fatal("invalid fixture")
	}
	blank := Blank("Nuevo")
	prior, original := local.Clone(), src.Clone()
	sections := func(mask int) []string {
		var names []string
		for i, k := range sectionNames {
			if mask&(1<<i) != 0 {
				names = append(names, k)
			}
		}
		return names
	}
	count := 0
	for included := 1; included < 1<<len(sectionNames); included++ {
		if testing.Short() && included != 1<<len(sectionNames)-1 {
			continue // In short mode, import each selection from one complete file.
		}
		names := sections(included)
		file := exported(t, src, names...)
		if !slices.Equal(file.Available(), names) {
			t.Fatal("file section mismatch", names)
		}
		// Iterate every non-empty subset of the exported sections.
		for selected := included; selected != 0; selected = (selected - 1) & included {
			pick := Selection{Sections: sections(selected)}
			if pick.Has(Intake) {
				if _, err := file.Merge(blank, pick); err == nil {
					t.Fatal("rules without approval", names, pick.Sections)
				}
				pick.AcceptPolicy = true
			}
			for index, dst := range []domain.AIBotProfile{blank, local} {
				choice := pick
				if index == 1 {
					choice.Replace = slices.DeleteFunc(slices.Clone(choice.Sections), func(k string) bool { return k == Images })
				}
				out, err := file.Merge(dst, choice)
				if err != nil {
					t.Fatalf("file %v, pick %v, destination %s: %v", names, choice.Sections, dst.Name, err)
				}
				checkAgentSelection(t, src, dst, out.Draft, choice)
				count++
			}
		}
		if !local.Equal(prior) || !src.Equal(original) || file.Verify(syntheticSecret) != nil {
			t.Fatal("transfer mutated source, destination, or file", names)
		}
	}
	t.Logf("verified %d file / selection / destination combinations", count)
}

func checkAgentSelection(t *testing.T, src, dst, got domain.AIBotProfile, s Selection) {
	t.Helper()
	check := func(ok bool, field string) {
		t.Helper()
		if !ok {
			t.Fatalf("%s changed incorrectly on %s with %v", field, dst.Name, s.Sections)
		}
	}
	chosen := func(key string) domain.AIBotProfile {
		if s.Has(key) {
			return src
		}
		return dst
	}
	check(got.Name == dst.Name && got.Model == dst.Model && got.MemoryEnabled == dst.MemoryEnabled && got.ContextLimits() == dst.ContextLimits() && got.FollowUp == dst.FollowUp && slices.Equal(got.EventIDs, dst.EventIDs), "identity or settings")
	check(got.Voice == chosen(Voice).Voice, "voice")
	check(got.Personality == chosen(Local).Personality && got.Tone == chosen(Local).Tone, "personality")
	check(got.Topics == chosen(General).Topics && got.Boundaries == chosen(General).Boundaries, "topics")
	if !s.Has(Intake) {
		check(got.RequestPolicy.Equal(dst.RequestPolicy), "local rules")
	}
	check((got.EffectiveRequestPolicy() != nil) == (chosen(Intake).EffectiveRequestPolicy() != nil), "active policy")
	// Local and imported instructions are deliberately different. Imported
	// rows get new IDs. Local rows must keep theirs.
	for _, key := range []string{General, Intake} {
		rows := func(p domain.AIBotProfile) []string {
			var result []string
			for _, r := range p.Instructions {
				if governs(p.RequestPolicy, r.ID) == (key == Intake) {
					text := r.Text
					if !s.Has(key) {
						text = r.ID + text
					}
					result = append(result, text)
				}
			}
			return result
		}
		check(slices.Equal(rows(got), rows(chosen(key))), key)
	}
	if s.Has(Examples) {
		check(len(got.Dialogues) == 1 && got.Dialogues[0].Question == src.Dialogues[0].Question && got.Dialogues[0].Disabled, "examples")
	} else {
		check(slices.Equal(got.Dialogues, dst.Dialogues), "local examples")
	}
	if s.Has(Knowledge) {
		check(len(got.KnowledgeEntries) == 1 && got.KnowledgeEntries[0].Text == src.KnowledgeEntries[0].Text && got.KnowledgeEntries[0].Disabled, "knowledge")
	} else {
		check(slices.Equal(got.KnowledgeEntries, dst.KnowledgeEntries), "local knowledge")
	}
	if s.Has(Agenda) {
		check(len(got.Sessions) == 1 && got.Sessions[0].Title == src.Sessions[0].Title && len(got.Articles) == 1 && got.Articles[0].Title == src.Articles[0].Title, "agenda")
		a := got.Articles[0]
		check((a.ImageID != "") == s.Has(Images) && (a.SendWhen != "") == s.Has(Images), "image binding")
	} else {
		check(slices.Equal(got.Sessions, dst.Sessions) && slices.Equal(got.Articles, dst.Articles), "local agenda")
	}
}
