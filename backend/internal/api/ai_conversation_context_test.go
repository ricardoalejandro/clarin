package api

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

// Exercise the same publication, delivery gate, privacy boundaries and operator
// read used by the application. All messages and model replies are synthetic.
func TestAIConversationContextPostgres(t *testing.T) {
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	view := func(l *intakeLab) repository.AIAgentMemory {
		l.t.Helper()
		m, err := l.s.repos.Bot.AIAgentMemory(l.ctx, l.actor, l.bot, l.chat,
			repository.AIMemoryCommand{Action: "view", PublicationID: l.publication})
		l.check(err)
		return m
	}
	sameDialogue := func(got, want []domain.AIBotTurn) bool {
		// The 90-minute fixture can cross midnight in the agent's zone.
		return slices.EqualFunc(got, want, func(a, b domain.AIBotTurn) bool {
			return a.Question == b.Question && a.Answer == b.Answer
		})
	}
	t.Run("active legacy profile and send gate", func(t *testing.T) {
		l := newIntakeLab(t, pool, domain.DeviceProviderWhatsAppWeb, false)
		bots := l.s.repos.Bot
		// Explicitly emulate a profile written before personalized windows.
		// No test, publication or backfill takes place after this point.
		l.exec(`UPDATE ai_bot_publications SET profile=profile-'conversation_context',
			activated_at=now()-interval '2 days' WHERE account_id=$1 AND id=$2`, l.actor.Account, l.publication)
		limits := domain.DefaultAIBotLimits()
		limits.AccountMinute, limits.ChatTenMinutes = 50, 50
		l.check(bots.SetAILimits(l.ctx, l.actor, limits, nil))

		l.turn("¿Qué pasó con la cita antigua?", domain.AIBotReply{Text: "Fue ayer."})
		old := l.incoming.ID
		l.turn(l.first()) // The request fields must never resurface in the transcript.
		const first = "Llevaré un cuaderno azul al aula."
		l.turn(first, domain.AIBotReply{Text: "Puedes traerlo el sábado."})
		toRevoke := l.incoming.ID
		l.turn("En realidad será rojo.", domain.AIBotReply{Text: "De acuerdo, rojo."})
		var recent []domain.AIBotTurn
		for n := 1; n <= 10; n++ {
			pair := domain.AIBotTurn{Question: fmt.Sprintf("¿Y la sala %d?", n), Answer: fmt.Sprintf("La sala %d está abierta.", n)}
			l.turn(pair.Question, domain.AIBotReply{Text: pair.Answer})
			recent = append(recent, pair)
		}
		// The only runs for this chat are older than the former 30 minutes.
		// The operator and delivery queries must use the same new window.
		l.exec(`UPDATE ai_bot_runs SET created_at=created_at-
			CASE WHEN incoming_id=$3 THEN interval '25 hours' ELSE interval '90 minutes' END
			WHERE account_id=$1 AND chat_id=$2`, l.actor.Account, l.chat, old)
		// A late arrival keeps the original local message day, even when
		// the agent received and processed the message on a different day.
		var yesterday string
		l.check(pool.QueryRow(l.ctx, `UPDATE messages SET timestamp=timestamp-interval '24 hours'
			WHERE account_id=$1 AND chat_id=$2 AND id=$3
			RETURNING (timestamp AT TIME ZONE 'America/Lima')::date::text`,
			l.actor.Account, l.chat, toRevoke).Scan(&yesterday))
		m := view(l)
		if !sameDialogue(m.Turns, recent) || len(m.Summary) != 2 ||
			m.Summary[0].Question != first || m.Summary[0].Day != yesterday || !strings.Contains(m.Summary[1].Question, "rojo") {
			t.Fatalf("incorrect partition of eligible legacy exchanges: recent=%d compact=%d", len(m.Turns), len(m.Summary))
		}

		// A second account uses the same line number and peer on its own device.
		other := newIntakeLab(t, pool, domain.DeviceProviderWhatsAppWeb, false)
		if _, err := bots.AIAgentMemory(l.ctx, other.actor, l.bot, l.chat, repository.AIMemoryCommand{
			PublicationID: l.publication, Action: "view",
		}); !errors.Is(err, repository.ErrAIBotControl) {
			t.Fatalf("cross-account context view: %v", err)
		}
		expectEmpty := func(job *repository.AIDelivery) {
			if len(job.History)+len(job.Profile.RuntimeConversation.Summary)+len(job.Profile.RuntimeConversation.History) != 0 {
				t.Fatal("unexpected prior context after changing account or clearing memory")
			}
		}
		other.checkDuringSend = expectEmpty
		other.turn("¿Qué cuaderno llevaré?", domain.AIBotReply{Text: "¿Cuál prefieres?"})

		// Make the summarized customer message disappear after generation.
		// Neither its stale answer nor a summary from the old snapshot may escape.
		beforeCalls, beforeSends := l.calls, l.attempts
		l.preSend = func() {
			l.exec("UPDATE messages SET is_revoked=true WHERE account_id=$1 AND chat_id=$2 AND id=$3", l.actor.Account, l.chat, toRevoke)
		}
		l.ingest("¿Qué cuaderno llevaré?", "")
		l.run("skipped", domain.AIBotReply{Text: "El rojo."})
		l.preSend = nil
		if len(l.last.Summary) != 2 || l.last.Summary[0].Question != first || l.last.Summary[0].Day != yesterday || historyContains(l.last, first) ||
			l.calls != beforeCalls+1 || l.attempts != beforeSends {
			t.Fatal("missing, duplicated or stale summary at the delivery gate")
		}
		cmd := repository.AIMemoryCommand{PublicationID: l.publication, Action: "clear_context", Version: m.Version, Confirmed: true}
		if _, err := bots.AIAgentMemory(l.ctx, l.actor, l.bot, l.chat, cmd); !errors.Is(err, repository.ErrAIBotControl) {
			t.Fatalf("stale operator snapshot could clear memory: %v", err)
		}
		m = view(l)
		if len(m.Summary) != 1 || !strings.Contains(m.Summary[0].Question, "rojo") || !sameDialogue(m.Turns, recent) {
			t.Fatal("revocation did not invalidate just the affected pair")
		}
		cmd.Version = m.Version
		cleared, err := bots.AIAgentMemory(l.ctx, l.actor, l.bot, l.chat, cmd)
		l.check(err)
		if len(cleared.Summary)+len(cleared.Turns) != 0 {
			t.Fatal("clear left context in the operator view")
		}
		l.checkDuringSend = expectEmpty
		l.turn("¿De qué color es el cuaderno?", domain.AIBotReply{Text: "¿Me indicas el color?"})
		if l.calls != beforeCalls+2 || l.attempts != beforeSends+1 {
			t.Fatal("clear should affect context only")
		}
		l.pending(1)
	})

	t.Run("explicit WhatsApp quote recovers omitted exchange", func(t *testing.T) {
		l := newIntakeLab(t, pool, domain.DeviceProviderWhatsAppWeb, false)
		limits := domain.DefaultAIBotLimits()
		limits.ChatTenMinutes = 20
		l.check(l.s.repos.Bot.SetAILimits(l.ctx, l.actor, limits, nil))
		l.exec(`UPDATE ai_bot_publications SET profile=jsonb_set(profile,'{conversation_context}',$3::jsonb)
			WHERE account_id=$1 AND id=$2`, l.actor.Account, l.publication,
			domain.AIContextLimits{Recent: 1, Compact: 9, Recall: 1, Minutes: 60})
		const original = "Tengo una duda sobre la entrada principal."
		l.ingestWithRemoteID(original, "", "entrance")
		l.run("sent", domain.AIBotReply{Text: "¿En qué puedo ayudarte?"})
		// Eight excerpts and one recent exchange displace the oldest pair.
		for n := 1; n <= 9; n++ {
			l.turn(fmt.Sprintf("¿Dónde queda el taller %d?", n), domain.AIBotReply{Text: fmt.Sprintf("En el salón %d.", n)})
		}
		l.ingest("¿Y?", "entrance")
		l.run("sent", domain.AIBotReply{Text: "¿Qué necesitas saber de la entrada?"})
		if len(l.last.Summary) != 8 || slices.ContainsFunc(l.last.Summary, func(p domain.AIBotTurn) bool { return p.Question == original }) ||
			len(l.last.History) != 1 || l.last.History[0].Body != original || !strings.Contains(l.last.History[0].Author, "citado") {
			t.Fatal("explicit quote lost or duplicated after selection")
		}
		// A quote is a retrieval hint, never permission to relay a secret
		// filtered out of the long conversation.
		const secret = "El PIN es 1234"
		l.ingestWithRemoteID(secret, "", "sensitive")
		l.run("sent", domain.AIBotReply{Text: "Evita compartir datos privados."})
		l.ingest("¿Y?", "sensitive")
		l.checkDuringSend = func(job *repository.AIDelivery) {
			c := job.Profile.RuntimeConversation
			exposed := func(pair domain.AIBotTurn) bool { return strings.Contains(pair.Question, secret) }
			if historyContains(c, secret) || slices.ContainsFunc(c.Summary, exposed) || slices.ContainsFunc(job.History, exposed) {
				t.Fatal("private text exposed by explicitly quoting an excluded exchange")
			}
		}
		l.run("sent", domain.AIBotReply{Text: "¿Deseas consultar otro tema?"})
	})

	t.Run("published limits and disabled recall", func(t *testing.T) {
		l := newIntakeLab(t, pool, domain.DeviceProviderWhatsAppCloudAPI, false)
		bots := l.s.repos.Bot
		l.turn("¿Puedo llevar el cuaderno?", domain.AIBotReply{Text: "Por supuesto."})
		o, err := bots.AIOverview(l.ctx, l.actor)
		l.check(err)
		draft := o.Bots[0].Profile
		limits := domain.AIContextLimits{Recent: 2, Compact: 1, Recall: 0, Minutes: 30}
		draft.ConversationContext = limits
		change := repository.AIBotChange{ID: l.bot, Revision: o.Bots[0].Revision, KeyRevision: o.KeyRevision, PublicationID: &l.publication}
		_, err = bots.SaveAIProfile(l.ctx, l.actor, change, draft)
		l.check(err)
		change.Revision++
		// An older editor does not send the newly introduced key.
		draft.ConversationContext = domain.AIContextLimits{}
		draft.Name = "Ágora nueva"
		_, err = bots.SaveAIProfile(l.ctx, l.actor, change, draft)
		l.check(err)
		change.Revision++
		trial, err := bots.ReserveAITrial(l.ctx, l.actor, change)
		l.check(err)
		if trial.Profile.ContextLimits() != limits || trial.Profile.Name != draft.Name {
			t.Fatal("legacy edit lost custom limits")
		}
		l.check(bots.CompleteAITrial(l.ctx, l.actor, change, trial.Run, domain.AIBotReply{Text: "Hola"}, nil))
		line := o.Lines[0]
		settings := domain.AIBotActivation{DeviceID: l.device, Provider: line.Provider, Phone: line.Phone,
			Audience: "pilot", PilotPhones: o.Bots[0].Publication.PilotPhones, DailyLimit: 500, Confirmed: true}
		l.check(bots.ActivateAI(l.ctx, l.actor, change, settings, line))
		o, err = bots.AIOverview(l.ctx, l.actor)
		l.check(err)
		l.publication = o.Bots[0].Publication.ID
		l.exec("UPDATE ai_bot_publications SET activated_at=now()-interval '2 hours' WHERE account_id=$1", l.actor.Account)
		if m := view(l); len(m.Turns)+len(m.Summary) != 0 {
			t.Fatal("new publication reused an old relay")
		}
		l.seedDialogue(10, 4)
		for i := 1; i <= 4; i++ {
			l.turn(fmt.Sprintf("¿Dónde está el taller %d?", i), domain.AIBotReply{Text: fmt.Sprintf("En el aula %d.", i)})
		}
		m := view(l)
		if len(m.Turns) != 2 || m.Turns[0].Answer != "En el aula 3." || len(m.Summary) != 1 || m.Summary[0].Answer != "En el aula 2." {
			t.Fatalf("custom partition lost: recent=%d compact=%d", len(m.Turns), len(m.Summary))
		}
		l.checkDuringSend = func(job *repository.AIDelivery) {
			if !sameDialogue(job.History, m.Turns) || !sameDialogue(job.Profile.RuntimeConversation.Summary, m.Summary) ||
				len(job.Profile.RuntimeConversation.History) != 0 || job.Profile.ContextLimits() != limits {
				t.Fatal("custom limits or disabled recall not honored for live generation")
			}
		}
		l.turn("¿A qué hora quedamos?", domain.AIBotReply{Text: "¿En qué taller?"})
		l.exec(`UPDATE ai_bot_runs SET created_at=created_at-interval '35 minutes'
			WHERE account_id=$1 AND publication_id=$2`, l.actor.Account, l.publication)
		if m := view(l); len(m.Turns)+len(m.Summary) != 0 {
			t.Fatal("custom expiry not applied")
		}
		// Restore the fixture clock, then simulate a contact reassignment
		// and undo it. Prior exchanges must stay outside the new scope.
		l.exec(`UPDATE ai_bot_runs SET created_at=created_at+interval '35 minutes'
			WHERE account_id=$1 AND publication_id=$2`, l.actor.Account, l.publication)
		if m := view(l); len(m.Turns) != 2 || len(m.Summary) != 1 {
			t.Fatal("missing fixture context before reassignment")
		}
		for _, step := range []int{1, -1} {
			l.exec("UPDATE chats SET binding_revision=binding_revision+$3 WHERE account_id=$1 AND id=$2", l.actor.Account, l.chat, step)
		}
		if m := view(l); len(m.Turns)+len(m.Summary) != 0 {
			t.Fatal("restoring an old binding resurrected context")
		}
	})

	t.Run("relay protection independent of model window", func(t *testing.T) {
		l := newIntakeLab(t, pool, domain.DeviceProviderWhatsAppWeb, false)
		// Only the model gets a single exchange. The relay still needs its
		// independent guard even if compaction has been turned off.
		l.exec(`UPDATE ai_bot_publications SET profile=jsonb_set(profile,'{conversation_context}',$3::jsonb)
			WHERE account_id=$1 AND id=$2`, l.actor.Account, l.publication,
			domain.AIContextLimits{Recent: 1, Compact: 0, Recall: 1, Minutes: 60})
		l.seedDialogue(10, 4)
		l.turn("¿Dónde es?", domain.AIBotReply{Text: "En el patio."})
		pair := domain.AIBotReply{Text: "Hay material de apoyo."}
		l.turn("¿Llevo bolígrafo?", pair)
		l.turn("¿Llevo libreta?", pair)
		l.checkDuringSend = func(job *repository.AIDelivery) {
			c := job.Profile.RuntimeConversation
			if len(job.History) != 1 || job.History[0].Question != "¿Llevo libreta?" || len(c.Summary) != 0 ||
				len(c.History) != 1 || !historyContains(c, testAgreement) {
				t.Fatal("relay history leaked into model context or historical limit ignored")
			}
			if !job.Decision.AwaitingConfirmation || job.Decision.HandoffReason != "loop" || job.Decision.Handoff {
				t.Fatal("third canned reply must ask once before a transfer")
			}
		}
		l.turn("¿A qué hora quedamos?", pair)
		if l.attempts != 4 || l.calls != 4 || l.count("ai_agent_handoffs") != 0 {
			t.Fatal("unexpected duplicate call, delivery or unsolicited handoff")
		}
	})
}
