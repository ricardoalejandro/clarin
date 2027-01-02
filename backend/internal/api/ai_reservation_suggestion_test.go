package api

import (
	"strings"
	"testing"

	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

func TestAIRequestReservationSuggestionPostgres(t *testing.T) {
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	for _, provider := range []string{domain.DeviceProviderWhatsAppWeb, domain.DeviceProviderWhatsAppCloudAPI} {
		for _, scenario := range []string{"approve", "discard", "changed_version"} {
			t.Run(provider+"/"+scenario, func(t *testing.T) {
				l := configuredIntakeLab(t, pool, provider, false, func(p *domain.AIBotProfile) {
					p.Sessions[0].AutoReserve = true
				})
				repo := l.s.repos.Bot
				chat := func() *repository.AIBotConversation {
					t.Helper()
					v, err := repo.AIConversation(l.ctx, l.actor, l.chat)
					l.check(err)
					if v == nil {
						t.Fatal("missing conversation")
					}
					l.check(repo.AttachAISuggestion(l.ctx, l.w.cipher, l.actor, v))
					return v
				}
				assertUnsent := func() {
					t.Helper()
					if l.calls != 1 || l.attempts != 0 || l.count("ai_chat_requests") != 0 || l.count("ai_agent_context") != 0 {
						t.Fatal("an unapproved suggestion must not book, send, write memory or regenerate")
					}
				}
				l.check(repo.SetAIConversationMode(l.ctx, l.actor, l.bot, l.publication, l.chat, chat().Version, false, true))
				q, r := l.first()
				r.Observation.Presentation = domain.AIRequestPresentation{When: "reserved", Message: "¡Reserva confirmada! Nos vemos el {fecha}."}
				l.ingest(q, "")
				l.run("skipped", r)
				v := chat()
				if v.Suggestion == nil || v.Suggestion.Effect != "request" || v.Suggestion.Editable {
					t.Fatal("missing or editable reservation draft")
				}
				want := v.Suggestion.Text
				if !strings.Contains(want, "¡Reserva confirmada! Nos vemos el ") || !strings.Contains(want, "17:00") || strings.ContainsAny(want, "{}") || strings.Contains(want, "pendiente") {
					t.Fatalf("preview lost the proposed wording or the verified date: %q", want)
				}
				assertUnsent()
				action := repository.AISuggestionAction{Action: "approve", Confirmed: true, Publication: l.publication, Version: v.Version, ID: v.Suggestion.ID}
				review := func() *repository.AIDelivery {
					t.Helper()
					job, err := repo.ReviewAISuggestion(l.ctx, l.w.cipher, l.actor, l.bot, l.chat, action)
					l.check(err)
					return job
				}
				if scenario == "discard" {
					action.Action = "discard"
					if review() != nil || chat().Suggestion != nil {
						t.Fatal("discard kept the suggestion or returned a delivery")
					}
					assertUnsent()
					return
				}
				job := review()
				assertUnsent()
				if scenario == "changed_version" {
					// A person takes control while the approval is still in flight.
					l.check(repo.SetAIConversationMode(l.ctx, l.actor, l.bot, l.publication, l.chat, v.Version, true, false))
					if chat().Version == v.Version || l.w.approveSuggestion(l.ctx, job) == nil {
						t.Fatal("stale approval survived the change of conversation mode")
					}
					assertUnsent()
					return
				}
				duplicate := review()
				l.checkDuringSend = func(_ *repository.AIDelivery) { l.pending(1) }
				l.check(l.w.approveSuggestion(l.ctx, job))
				if l.w.approveSuggestion(l.ctx, duplicate) == nil {
					t.Fatal("duplicate approval accepted")
				}
				page, err := l.s.repos.Chat.ChatRequests(l.ctx, l.actor, repository.ChatRequestQuery{Chat: l.chat, Limit: 20})
				l.check(err)
				if len(page.Rows) != 1 || !page.Rows[0].Reserved || page.Rows[0].ManualReminder || page.Rows[0].State != "pending" {
					t.Fatal("expected one confirmed reservation pending internal review")
				}
				if l.calls != 1 || l.attempts != 1 || l.lastAnswer != want || chat().Suggestion != nil {
					t.Fatal("approval must send exactly the reviewed model text once")
				}
			})
		}
	}
}
