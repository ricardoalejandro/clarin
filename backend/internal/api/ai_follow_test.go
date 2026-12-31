package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/aibot"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

func TestAIFollowPostgres(t *testing.T) {
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	for _, tc := range []string{"qr", "cloud", "excluded", "suggestion", "operator", "sequence", "wrong evidence", "new message", "manual", "reset", "takeover", "uncertain", "closed", "quota", "new publication", "declined", "stale"} {
		t.Run(tc, func(t *testing.T) {
			provider := domain.DeviceProviderWhatsAppWeb
			if tc == "cloud" {
				provider = domain.DeviceProviderWhatsAppCloudAPI
			}
			l := newIntakeLab(t, pool, provider, false)
			repo := l.s.repos.Bot
			a := l.actor.Account
			policy := domain.AIFollowSettings{Enabled: true, First: 3, Second: 20, End: 24, Days: 127}
			l.exec("UPDATE ai_bot_publications SET profile=jsonb_set(profile,'{follow_up}',$2::jsonb) WHERE account_id=$1", a, policy)
			text := "Me interesa el taller, ¿puedes volver a escribirme más adelante?"
			sig := domain.AIFollowSignal{Session: 1, Status: "waiting", Evidence: text}
			if tc == "operator" || tc == "sequence" || tc == "wrong evidence" {
				sig.Evidence = "otra consulta"
			}
			if tc == "declined" {
				sig.Status = "declined"
			}
			l.turn(text, domain.AIBotReply{Text: "La entrada es gratuita.", Observation: domain.AIObservation{Follow: sig}})
			view := func() repository.AIFollowSummary {
				rows, _, err := repo.SearchAIConversations(l.ctx, l.actor, l.bot, l.publication, "", repository.AgentConversationFilter{Filter: "follow"})
				l.check(err)
				if len(rows) != 1 || len(rows[0].Follows) != 1 {
					t.Fatalf("missing follow-up: rows %d table %d", len(rows), l.count("ai_agent_followups"))
				}
				return rows[0].Follows[0]
			}
			first := view()
			if tc == "suggestion" {
				row, err := repo.AIConversation(l.ctx, l.actor, l.chat)
				l.check(err)
				l.check(repo.SetAIConversationMode(l.ctx, l.actor, l.bot, l.publication, l.chat, row.Version, false, true))
			}
			if tc == "wrong evidence" || tc == "declined" {
				if first.Due != nil {
					t.Fatal("scheduled without consent")
				}
				return
			}
			if tc == "operator" || tc == "sequence" {
				change := repository.AIFollowChange{ID: first.ID, Version: first.Version, Chat: l.chat, Publication: l.publication, Confirmed: true, Action: "authorize"}
				if err := repo.ChangeFollow(l.ctx, repository.AIBotActor{User: l.actor.User, Account: uuid.New()}, l.bot, change); err == nil {
					t.Fatal("cross tenant")
				}
				l.check(repo.ChangeFollow(l.ctx, l.actor, l.bot, change))
				if err := repo.ChangeFollow(l.ctx, l.actor, l.bot, change); err == nil {
					t.Fatal("accepted stale version")
				}
				row := view()
				at := time.Now().Add(5 * time.Hour)
				change.Action, change.At, change.Version = "reschedule", &at, row.Version
				l.check(repo.ChangeFollow(l.ctx, l.actor, l.bot, change))
				first = view()
			}
			if first.Due == nil {
				t.Fatalf("missing schedule %+v", first)
			}
			l.exec("UPDATE ai_agent_followups SET due_at=now()-interval '1 second' WHERE account_id=$1", a)
			if tc == "excluded" {
				list, err := repo.AIAgentExclusions(l.ctx, l.actor, l.bot, repository.AIExclusionCommand{Action: "view"})
				l.check(err)
				for _, action := range []string{"add", "remove"} {
					list, err = repo.AIAgentExclusions(l.ctx, l.actor, l.bot, repository.AIExclusionCommand{
						Action: action, Version: list.Version, Phones: []string{"51900000001"}, Confirmed: true,
					})
					l.check(err)
				}
				l.exec("DELETE FROM ai_agent_exclusions WHERE account_id=$1 AND NOT blocked", a)
				if row := view(); row.Due != nil || row.Reason != "changed" {
					t.Fatal("follow-up revived after removing exclusion")
				}
			}
			if tc == "stale" {
				l.exec("UPDATE ai_agent_followups SET due_at=now()-interval '31 minutes' WHERE account_id=$1", a)
			}
			if tc == "quota" {
				l.exec("UPDATE ai_bot_publications SET daily_limit=1 WHERE account_id=$1", a)
			}
			if tc == "new publication" {
				l.exec("UPDATE ai_bot_publications SET active=false WHERE account_id=$1", a)
			}
			job, err := repo.ClaimFollow(l.ctx)
			l.check(err)
			if tc == "excluded" || tc == "new publication" || tc == "quota" || tc == "stale" {
				if job != nil {
					t.Fatal("claimed invalid follow")
				}
				return
			}
			if job == nil {
				t.Fatalf("not claimed %+v", view())
			}
			if duplicate, err := repo.ClaimFollow(l.ctx); err != nil || duplicate != nil {
				t.Fatal("duplicate claim", err)
			}
			if tc == "uncertain" {
				l.fail = errors.New("upstream")
			}
			l.preSend = func() {
				switch tc {
				case "new message":
					l.ingest("Ya no me interesa", "")
				case "manual":
					l.check(repo.NoteAIManual(l.ctx, a, l.device, l.chat))
				case "reset":
					l.exec("UPDATE chats SET ai_recall_after=now() WHERE account_id=$1", a)
				case "takeover":
					row, err := repo.AIConversation(l.ctx, l.actor, l.chat)
					l.check(err)
					l.check(repo.ControlAIConversation(l.ctx, l.actor, l.bot, l.publication, l.chat, row.Version, true))
				}
			}
			cost := 0
			l.w.processFollow(l.ctx, job, func(ctx context.Context, key string, p domain.AIBotProfile, review aibot.FollowReview) (string, error) {
				cost++
				if review.Attempt != 1 || review.Topic == "" || !p.FollowUp.Enabled {
					t.Fatal("missing context")
				}
				if tc == "closed" {
					return "", nil
				}
				return "¿Te ayudo con los horarios del taller?", nil
			})
			if tc == "new message" {
				// The incoming turn must still be available to the ordinary
				// worker. Consume it before the shared queue serves another case.
				pending := l.claim()
				l.check(repo.FinishAI(l.ctx, pending, "skipped", nil))
				if view().Reason != "changed" {
					t.Fatal("stale follow-up still visible")
				}
			}
			if cost != 1 {
				t.Fatalf("bad review calls %d", cost)
			}
			sent := tc == "qr" || tc == "cloud" || tc == "operator" || tc == "sequence" || tc == "suggestion" || tc == "uncertain"
			if (l.attempts == 2) != sent {
				t.Fatalf("physical attempts %d, wanted follow %v", l.attempts, sent)
			}
			row := view()
			if (row.Due != nil) != (tc == "operator" || tc == "sequence") {
				t.Fatalf("unwanted retry %+v", row)
			}
			if tc == "sequence" {
				l.exec("UPDATE ai_agent_followups SET due_at=now()-interval '1 second' WHERE account_id=$1", a)
				next, err := repo.ClaimFollow(l.ctx)
				l.check(err)
				if next == nil {
					t.Fatal("authorized second review missing")
				}
				l.w.processFollow(l.ctx, next, func(ctx context.Context, key string, p domain.AIBotProfile, review aibot.FollowReview) (string, error) {
					if review.Attempt != 2 || review.Previous != "¿Te ayudo con los horarios del taller?" {
						t.Fatal("second review lost the previous follow-up")
					}
					return "¿Tienes alguna otra duda sobre el taller?", nil
				})
				if row := view(); row.Due != nil || row.Status != "unanswered" || row.Attempts != 2 || l.attempts != 3 {
					t.Fatalf("sequence did not stop after the configured limit %+v", row)
				}
			}
			if tc == "operator" {
				l.check(repo.ChangeFollow(l.ctx, l.actor, l.bot, repository.AIFollowChange{ID: row.ID, Version: row.Version, Chat: l.chat, Publication: l.publication, Action: "cancel", Confirmed: true}))
				if view().Due != nil {
					t.Fatal("failed to cancel")
				}
			}
		})
	}
}
