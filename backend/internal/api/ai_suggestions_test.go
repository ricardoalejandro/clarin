package api

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

func TestAISuggestionsPostgres(t *testing.T) {
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	for _, provider := range []string{domain.DeviceProviderWhatsAppWeb, domain.DeviceProviderWhatsAppCloudAPI} {
		t.Run(provider, func(t *testing.T) {
			l := newIntakeLab(t, pool, provider, false)
			repo := l.s.repos.Bot
			limits := domain.DefaultAIBotLimits()
			limits.ChatTenMinutes = 18
			l.check(repo.SetAILimits(l.ctx, l.actor, limits, nil))
			memory := func(want string) {
				t.Helper()
				m, err := repo.AIAgentMemory(l.ctx, l.actor, l.bot, l.chat, repository.AIMemoryCommand{Action: "view", PublicationID: l.publication})
				l.check(err)
				if len(m.Turns) != 1 || m.Turns[0].Answer != want {
					t.Fatalf("review mode lost a sent turn or restored pre-resume history: got %d turns", len(m.Turns))
				}
			}
			row := func() *repository.AIBotConversation {
				t.Helper()
				v, e := repo.AIConversation(l.ctx, l.actor, l.chat)
				l.check(e)
				if v == nil {
					t.Fatal("missing chat")
				}
				l.check(repo.AttachAISuggestion(l.ctx, l.w.cipher, l.actor, v))
				return v
			}
			setMode := func(take, suggest bool) {
				t.Helper()
				l.check(repo.SetAIConversationMode(l.ctx, l.actor, l.bot, l.publication, l.chat, row().Version, take, suggest))
			}
			act := func(action string) repository.AISuggestionAction {
				t.Helper()
				v := row()
				if v.State != "automatic" || !v.Suggestions || v.Suggestion == nil {
					t.Fatalf("suggestion absent mode=%s enabled=%v", v.State, v.Suggestions)
				}
				return repository.AISuggestionAction{Action: action, Confirmed: true, Publication: l.publication, Version: v.Version, ID: v.Suggestion.ID}
			}
			review := func(in repository.AISuggestionAction) *repository.AIDelivery {
				t.Helper()
				j, e := repo.ReviewAISuggestion(l.ctx, l.w.cipher, l.actor, l.bot, l.chat, in)
				l.check(e)
				return j
			}
			reject := func(in repository.AISuggestionAction) {
				t.Helper()
				if j, e := repo.ReviewAISuggestion(l.ctx, l.w.cipher, l.actor, l.bot, l.chat, in); j != nil || !(errors.Is(e, repository.ErrAIBotControl) || errors.Is(e, repository.ErrAIBotConflict)) {
					t.Fatalf("invalid review accepted: %v", e)
				}
			}
			if row().Suggestions {
				t.Fatal("non opt-in chat should be automatic")
			}
			setMode(false, true)
			l.w.activity = func(_ context.Context, _ *repository.AIDelivery) func() {
				t.Fatal("a draft should not trigger WhatsApp activity")
				return func() {}
			}
			l.ingest("¿Dónde queda el aula?", "")
			l.run("skipped", domain.AIBotReply{Text: "En el patio."})
			if l.attempts != 0 || l.calls != 1 || l.count("ai_agent_suggestions") != 1 || l.count("ai_agent_context") != 0 {
				t.Fatal("an unapproved proposal must not send or apply any effects")
			}
			first := act("regenerate")
			if v := row().Suggestion; !strings.Contains(v.Text, "patio") || !v.Editable || !v.Regenerate {
				t.Fatal("missing proposed response")
			}
			forged := first
			forged.ID = uuid.New()
			reject(forged)
			outsider := repository.AIBotActor{Account: uuid.New(), User: l.actor.User}
			if _, e := repo.ReviewAISuggestion(l.ctx, l.w.cipher, outsider, l.bot, l.chat, first); e == nil {
				t.Fatal("foreign access")
			}
			review(first)
			l.run("skipped", domain.AIBotReply{Text: "Estamos en el patio."})
			reject(first)
			overview, e := repo.AIOverview(l.ctx, l.actor)
			l.check(e)
			if l.calls != 2 || overview.Requests-overview.Trials != 2 || l.attempts != 0 {
				t.Fatal("regeneration bypassed the budget or sent a message")
			}
			approve := act("approve")
			approve.Text = "En el patio, a la izquierda."
			job := review(approve)
			duplicate := review(approve)
			l.check(l.w.approveSuggestion(l.ctx, job))
			if e := l.w.approveSuggestion(l.ctx, duplicate); e == nil {
				t.Fatal("parallel approval sent twice")
			}
			reject(approve)
			if l.attempts != 1 || l.lastAnswer != approve.Text || !row().Suggestions || row().Suggestion != nil {
				t.Fatal("approval altered mode or duplicated send")
			}
			setMode(false, false)
			memory(approve.Text)
			setMode(false, true)
			memory(approve.Text)
			l.ingest("Ya lo veo", "")
			l.run("skipped", domain.AIBotReply{Text: "¡Qué bien!"})
			review(act("discard"))
			if row().Suggestion != nil || l.attempts != 1 {
				t.Fatal("discard delivered or retained the draft")
			}
			q, a := l.first()
			l.ingest(q, "")
			l.run("skipped", a)
			if l.count("ai_chat_requests") != 0 || row().Suggestion.Effect != "request" {
				t.Fatal("unapproved intake persisted")
			}
			accept := act("approve")
			edited := accept
			edited.Text = "No guardar"
			reject(edited)
			l.check(l.w.approveSuggestion(l.ctx, review(accept)))
			l.pending(1)
			l.ingest("¿Cuándo abren?", "")
			l.run("skipped", domain.AIBotReply{Text: "Al mediodía."})
			stale := act("approve")
			staleJob := review(stale)
			l.ingest("¿Y los sábados?", "")
			if e := l.w.approveSuggestion(l.ctx, staleJob); e == nil {
				t.Fatal("superseded draft delivered")
			}
			l.run("skipped", domain.AIBotReply{Text: "Por la tarde."})
			reject(stale)
			latest := act("approve")
			l.exec("UPDATE ai_agent_suggestions SET expires_at=now()-interval '1 second' WHERE account_id=$1", l.actor.Account)
			reject(latest)
			if row().Suggestion != nil {
				t.Fatal("expired suggestion visible")
			}
			setMode(true, false)
			if v := row(); v.State != "paused" || v.Suggestions {
				t.Fatal("manual pause lost")
			}
			setMode(false, false)
			l.w.activity = nil
			l.turn("Buenas tardes", domain.AIBotReply{Text: "¿Cómo puedo ayudarte?"})
			if l.attempts != 3 || row().Suggestions {
				t.Fatal("automatic response not restored")
			}
			setMode(false, true)
			memory(l.lastAnswer)
			l.ingest("Necesito hablar con alguien", "")
			l.run("skipped", domain.AIBotReply{Handoff: true, HandoffReason: "requested"})
			offer := act("approve")
			if row().Suggestion.Effect != "offer" || row().Suggestion.Editable || l.count("ai_agent_handoffs") != 0 {
				t.Fatal("an unapproved offer should never transfer the conversation")
			}
			l.check(l.w.approveSuggestion(l.ctx, review(offer)))
			setMode(false, false)
			setMode(false, true)
			l.ingest("sí", "")
			l.run("skipped", domain.AIBotReply{Consent: "accept", Evidence: "sí"})
			notice := act("approve")
			if row().Suggestion.Effect != "handoff" || l.count("ai_agent_handoffs") != 0 {
				t.Fatal("consent must remain pending until the notice is approved")
			}
			l.check(l.w.approveSuggestion(l.ctx, review(notice)))
			if l.count("ai_agent_handoffs") != 1 || row().State != "handoff" || !strings.Contains(l.lastAnswer, "equipo") {
				t.Fatal("approved confirmation did not deliver the handoff notice and transfer the conversation")
			}
			setMode(false, true)
			l.ingest("¿Me puedes ayudar?", "")
			l.run("skipped", domain.AIBotReply{Text: "Por supuesto."})
			manual := act("approve")
			job = review(manual)
			l.check(repo.NoteAIManual(l.ctx, l.actor.Account, l.device, l.chat))
			if e := l.w.approveSuggestion(l.ctx, job); e == nil || l.attempts != 5 || row().State != "pending" || row().Suggestion != nil {
				t.Fatal("manual takeover should prevent further approval")
			}
			reject(manual)
		})
	}
}
