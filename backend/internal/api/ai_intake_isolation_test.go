package api

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

func TestAIRequestIdentityAndTurnPostgres(t *testing.T) {
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	qr := domain.DeviceProviderWhatsAppWeb
	t.Run("contact merge retains file not memory", func(t *testing.T) {
		l := newIntakeLab(t, pool, qr, false)
		l.turn(l.first())
		var old, id uuid.UUID
		var revision int64
		l.check(pool.QueryRow(l.ctx, "SELECT contact_id,id,revision FROM ai_chat_requests WHERE account_id=$1", l.actor.Account).Scan(&old, &id, &revision))
		keep := uuid.New()
		l.exec(`INSERT INTO contacts(account_id,id,jid,name) VALUES($1,$2,$3,'Titular de prueba')`, l.actor.Account, keep, keep.String()+"@manual")
		repo := l.s.repos.Contact
		a := repository.ReviewAccess{Account: l.actor.Account, Actor: l.actor.User, Chats: true, Events: true, Programs: true, Leads: true, Tasks: true, Campaigns: true}
		q := repository.ReviewRequest{Kind: "contacts", KeepID: keep, MergeIDs: []uuid.UUID{old}}
		preview, err := repo.PreviewMergeContactsForActor(l.ctx, a, q)
		l.check(err)
		q.Token = preview.Token
		_, err = repo.MergeContactsForActor(l.ctx, a, q)
		l.check(err)
		l.pending(1)
		var linked bool
		l.check(pool.QueryRow(l.ctx, `SELECT contact_id=$2 AND revision=$3 FROM ai_chat_requests WHERE account_id=$1 AND id=$4`, l.actor.Account, keep, revision+1, id).Scan(&linked))
		if !linked || l.count("ai_chat_request_effects") != 1 {
			t.Fatal("merge changed operational filing")
		}
		if _, err = l.s.repos.Chat.ReviewChatRequest(l.ctx, l.actor, l.chat, id, uuid.New(), revision); !errors.Is(err, repository.ErrChatRequestConflict) {
			t.Fatalf("outdated identity: %v", err)
		}
		_, err = l.s.repos.Chat.ReviewChatRequest(l.ctx, l.actor, l.chat, id, uuid.New(), revision+1)
		l.check(err)
		l.turn("¿Qué había solicitado?", domain.AIBotReply{Text: "¿Qué actividad te interesa?"})
		if len(l.last.People) != 0 || len(l.last.History) != 0 {
			t.Fatal("merge hydrated another contact's context")
		}
	})
	for _, mode := range []string{"expired", "quoted_other", "edited", "revoked", "wrong_day", "stale_while_generating"} {
		t.Run("registration "+mode, func(t *testing.T) {
			l := newIntakeLab(t, pool, qr, false)
			l.turn("¿Puedo asistir?", domain.AIBotReply{Text: "La entrada es gratuita.", Observation: domain.AIObservation{Proposal: "invite"}})
			var quote string
			switch mode {
			case "expired":
				l.exec("UPDATE ai_agent_context SET question_at=now()-interval '11 minutes' WHERE account_id=$1", l.actor.Account)
			case "quoted_other":
				quote = "other-message"
			case "edited", "revoked":
				l.exec("UPDATE messages SET is_"+mode+"=true WHERE account_id=$1 AND is_from_me", l.actor.Account)
			case "wrong_day":
				l.exec("UPDATE ai_agent_context SET question_at=now()-interval '1 day' WHERE account_id=$1", l.actor.Account)
			case "stale_while_generating":
				l.preSend = func() {
					l.exec("UPDATE ai_agent_context SET question_at=now()-interval '11 minutes' WHERE account_id=$1", l.actor.Account)
				}
			}
			l.ingest("sí", quote)
			want := "sent"
			if l.preSend != nil {
				want = "skipped"
			}
			l.run(want, proposed("accept", "n1", "primary", "sí"))
			if l.count("ai_chat_requests") > 0 || l.count("ai_agent_handoffs") > 0 || strings.Contains(l.lastAnswer, "nombre completo") {
				t.Fatal("invalid prior question authorized an effect")
			}
		})
	}
	t.Run("provider service window closes", func(t *testing.T) {
		l := newIntakeLab(t, pool, domain.DeviceProviderWhatsAppCloudAPI, false)
		question, reply := l.first()
		l.ingest(question, "")
		l.preSend = func() {
			l.exec("UPDATE chats SET customer_service_window_expires_at=now()-interval '1 second' WHERE account_id=$1 AND id=$2", l.actor.Account, l.chat)
		}
		l.run("skipped", reply)
		if l.attempts != 0 || l.count("ai_chat_requests") > 0 {
			t.Fatal("closed window allowed persistence or transport")
		}
	})
	t.Run("two yeses with different referents", func(t *testing.T) {
		l := newIntakeLab(t, pool, qr, false)
		l.turn("Necesito hablar con alguien", domain.AIBotReply{Handoff: true, HandoffReason: "requested"})
		if !strings.Contains(l.lastAnswer, "asistente virtual") || !strings.Contains(l.lastAnswer, "?") {
			t.Fatal("missing presentation or consent question")
		}
		l.ingest("sí", "")
		l.run("handoff", domain.AIBotReply{Consent: "accept", Evidence: "sí"})
		if l.count("ai_agent_handoffs") != 1 || l.count("ai_chat_requests") > 0 || !strings.Contains(l.lastAnswer, "equipo") {
			t.Fatal("accepted transfer lost its notice")
		}
	})
	t.Run("decline and resume registration", func(t *testing.T) {
		l := newIntakeLab(t, pool, qr, false)
		l.turn("Necesito una persona", domain.AIBotReply{Handoff: true, HandoffReason: "requested"})
		l.turn("No gracias, quiero registrarme", proposed("start", "n1", "primary", "quiero registrarme"))
		if l.count("ai_agent_handoffs") != 0 || l.count("ai_chat_requests") != 1 || !strings.Contains(l.lastAnswer, "nombre completo") {
			t.Fatal("registration was redirected")
		}
	})
}

func TestAIRequestOverlappingFragmentsPostgres(t *testing.T) {
	l := newIntakeLab(t, providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL"), domain.DeviceProviderWhatsAppWeb, false)
	first := l.ingest("Quiero registrarme. Elena Prado", "")
	l.preSend = func() {
		l.ingest("familia@example.invalid", "")
	}
	l.run("skipped", proposed("start", "n1", "primary", "Quiero registrarme", observed("full_name", "Elena Prado")))
	if l.attempts != 0 || l.count("ai_chat_requests") != 0 {
		t.Fatal("started processing an incomplete burst")
	}
	l.preSend = nil
	l.exec(`UPDATE messages SET timestamp=timestamp-interval '12 seconds',created_at=created_at-interval '12 seconds' WHERE account_id=$1 AND id=$2`, l.actor.Account, first.ID)
	l.ingest("El "+l.date, "")
	email, date := observed("email", "familia@example.invalid"), observed("participation_date", l.date)
	email["input"], date["input"] = 1, 2
	l.run("sent", proposed("start", "n1", "primary", "Quiero registrarme", observed("full_name", "Elena Prado"), email, date))
	if len(l.last.Fragments) != 3 || l.attempts != 1 || l.count("ai_chat_requests") != 1 || l.count("ai_chat_request_effects") != 3 {
		t.Fatalf("overlap: %d fragments, %d effects, %d sends", len(l.last.Fragments), l.count("ai_chat_request_effects"), l.attempts)
	}
	l.pending(1)
	var proof []byte
	l.check(l.pool.QueryRow(l.ctx, "SELECT sources FROM ai_chat_requests WHERE account_id=$1", l.actor.Account).Scan(&proof))
	var sources map[string]string
	l.check(json.Unmarshal(proof, &sources))
	if sources["full_name"] != first.ID.String() || sources["email"] == sources["full_name"] || sources["participation_date"] != l.incoming.ID.String() {
		t.Fatal("sources not bound to individual fragments")
	}
	l.turn(l.first())
	if l.count("ai_chat_requests") != 1 || l.count("ai_chat_request_effects") != 3 || len(l.last.Fragments) != 1 {
		t.Fatal("repeat updated same normalized values")
	}
}
