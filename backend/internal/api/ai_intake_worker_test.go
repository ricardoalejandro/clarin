package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/agentfile"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/whatsappcloud"
	"github.com/naperu/clarin/pkg/config"
)

// Real database, migrations, draft import, trial, activation, ingress, worker,
// send gate, acknowledgement, chat and human review. The only adapters are
// an in-memory model and an in-memory transport, never a real device.
type intakeLab struct {
	t                              *testing.T
	ctx                            context.Context
	s                              *Server
	pool                           *pgxpool.Pool
	actor                          repository.AIBotActor
	bot, chat, publication, device uuid.UUID
	jid, session, provider, date   string
	w                              *aiWorker
	proposal                       domain.AIBotReply
	last                           domain.AIConversationContext
	lastAnswer                     string
	checkDuringSend                func(*repository.AIDelivery)
	preSend                        func()
	fail                           error
	incoming                       *domain.Message
	calls, attempts, notifications int
}

func (l *intakeLab) check(err error) {
	l.t.Helper()
	if err != nil {
		l.t.Fatal(err)
	}
}
func (l *intakeLab) exec(sql string, args ...any) {
	l.t.Helper()
	_, err := l.pool.Exec(l.ctx, sql, args...)
	l.check(err)
}
func (l *intakeLab) count(table string) int {
	l.t.Helper()
	var n int
	l.check(l.pool.QueryRow(l.ctx, "SELECT count(*) FROM "+table+" WHERE account_id=$1", l.actor.Account).Scan(&n))
	return n
}

func newIntakeLab(t *testing.T, pool *pgxpool.Pool, provider string, all bool, extraDays ...int) *intakeLab {
	return configuredIntakeLab(t, pool, provider, all, nil, extraDays...)
}

func configuredIntakeLab(t *testing.T, pool *pgxpool.Pool, provider string, all bool, configure func(*domain.AIBotProfile), extraDays ...int) *intakeLab {
	t.Helper()
	ctx := t.Context()
	account, user, device := uuid.New(), uuid.New(), uuid.New()
	l := &intakeLab{t: t, ctx: ctx, pool: pool, actor: repository.AIBotActor{Account: account, User: user}, device: device, provider: provider}
	line, peer := "51900000000", "51900000001"
	l.jid = peer + "@s.whatsapp.net"
	l.exec(`INSERT INTO accounts(id,name,ai_nueva_acropolis_enabled) VALUES ($1,'Aula de prueba',true)`, account)
	l.exec(`INSERT INTO users(id,account_id,username,email,password_hash,is_active) VALUES ($1,$2,$3,$4,'test',true)`, user, account, user.String(), user.String()+"@example.invalid")
	l.exec(`INSERT INTO user_accounts(user_id,account_id,role) VALUES ($1,$2,'admin')`, user, account)
	l.exec(`INSERT INTO devices(account_id,id,provider,status,receive_messages,phone,jid) VALUES ($1,$2,$3,'connected',true,$4,$5)`, account, device, provider, line, line+"@s.whatsapp.net")
	repos := repository.NewRepositories(pool)
	bots := repos.Bot
	if provider == domain.DeviceProviderWhatsAppCloudAPI {
		l.exec(`UPDATE devices SET api_sending_enabled=true,waba_id='80000000068',api_webhook_status='subscribed',phone_number_id=$3 WHERE account_id=$1 AND id=$2`, account, device, fmt.Sprint(3700000000000+time.Now().UnixNano()%100000000000))
		l.exec(`INSERT INTO whatsapp_cloud_credentials(account_id,device_id,access_token_encrypted) VALUES($1,$2,$3)`, account, device, []byte("dummy"))
	} else {
		l.session = "fake-" + uuid.NewString()
		_, err := repos.Chat.BindWhatsAppOwner(ctx, account, device, line+"@s.whatsapp.net", "9000000000001@lid", l.session)
		l.check(err)
	}
	s := &Server{repos: repos, cfg: &config.Config{WhatsAppCloudTokenEncryptionKey: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x33}, 32))}}
	l.s = s
	cipher, err := s.cloudTokenCipher()
	l.check(err)
	key := "sk-" + strings.Repeat("t", 32)
	secret, err := cipher.Seal(key, aiKeyAAD(account))
	l.check(err)
	l.check(bots.ReplaceAIKey(ctx, l.actor, 0, secret))
	p, source := agentfile.CatalogDraft("Ágora")
	p.Knowledge = "Conócete a ti mismo es una charla gratuita en el Aula del Patio."
	p.MemoryEnabled = true
	l.date = time.Now().UTC().AddDate(0, 0, 8).Format(time.DateOnly)
	p.Sessions = []domain.AIAgentSession{{ID: uuid.NewString(), ActivityID: uuid.NewString(), Title: "Conócete a ti mismo", StartsAt: l.date + "T17:00:00-05:00"}}
	for _, offset := range extraDays {
		other := p.Sessions[0]
		other.ID = uuid.NewString()
		other.StartsAt = l.shift(offset) + "T19:00:00-05:00"
		p.Sessions = append(p.Sessions, other)
	}
	if configure != nil {
		configure(&p)
	}
	l.check(p.Validate(true))
	l.bot, err = bots.ImportAIDraft(ctx, l.actor, repository.AIDraftImport{Template: p.Voice, SourceRows: source, Target: repository.AIDraftTarget{KeyRevision: 1}, Operation: uuid.New(), Fingerprint: strings.Repeat("b", 64)}, p)
	l.check(err)
	ch := repository.AIBotChange{ID: l.bot, Revision: 1, KeyRevision: 1}
	trial, err := bots.ReserveAITrial(ctx, l.actor, ch)
	l.check(err)
	l.check(bots.CompleteAITrial(ctx, l.actor, ch, trial.Run, domain.AIBotReply{Text: "Hola"}, nil))
	o, err := bots.AIOverview(ctx, l.actor)
	l.check(err)
	if len(o.Lines) != 1 || !o.Lines[0].Ready {
		t.Fatal("unavailable simulated line", o.Lines)
	}
	settings := domain.AIBotActivation{DeviceID: device, Provider: provider, Phone: line, Audience: "pilot", PilotPhones: []string{peer}, DailyLimit: 500, Confirmed: true}
	if all {
		settings.Audience = "all"
		settings.PilotPhones = nil
		settings.AllowPrivateIDs = provider == domain.DeviceProviderWhatsAppWeb
	}
	l.check(bots.ActivateAI(ctx, l.actor, ch, settings, o.Lines[0]))
	l.check(pool.QueryRow(ctx, `UPDATE ai_bot_publications SET activated_at=now()-interval '4 minutes' WHERE account_id=$1 RETURNING id`, account).Scan(&l.publication))
	chat, err := repos.Chat.GetOrCreate(ctx, account, device, l.jid, "Aula")
	l.check(err)
	l.chat = chat.ID
	l.w = &aiWorker{repo: bots, cipher: cipher,
		allowed: func(_ context.Context, id uuid.UUID) (bool, error) { return id == account, nil },
		ready: func(_ context.Context, id uuid.UUID, line domain.AIBotLine) bool {
			return id == account && line.DeviceID == device && line.Provider == provider
		},
		notifyRequests: func(a, c, d uuid.UUID) {
			if a != account || c != l.chat || d != l.device {
				t.Fatal("crossed notification scope")
			}
			l.notifications++
		},
		respond: func(_ context.Context, token string, profile domain.AIBotProfile, question string, history []domain.AIBotTurn) (domain.AIBotReply, error) {
			if token != key || profile.Voice != p.Voice || profile.EffectiveRequestPolicy() == nil || question == "" {
				t.Fatal("wrong worker profile")
			}
			l.last = profile.RuntimeConversation.Clone()
			l.calls++
			return l.proposal, nil
		},
		send: func(sendCtx context.Context, j *repository.AIDelivery, text string) (*domain.Message, error) {
			if l.preSend != nil {
				l.preSend()
			}
			err := domain.ValidateMessageSendAuthorization(sendCtx)
			if err != nil {
				t.Logf("send gate: %v", err)
				return nil, err
			}
			l.attempts++
			l.lastAnswer = text
			if l.checkDuringSend != nil {
				l.checkDuringSend(j)
			}
			if l.fail != nil {
				return nil, l.fail
			}
			m := &domain.Message{AccountID: account, DeviceID: &device, ChatID: l.chat, MessageID: "test-" + uuid.NewString(),
				FromJID: strPtr(line + "@s.whatsapp.net"), Body: &text, MessageType: strPtr("text"), IsFromMe: true, IsRead: true, Status: strPtr("sent"),
				Provider: &provider, Timestamp: time.Now(), Sender: &domain.MessageSender{Origin: "ai_bot", Name: p.Name}}
			l.check(repos.Message.Create(sendCtx, m))
			return m, nil
		},
	}
	return l
}

func (l *intakeLab) shift(offset int) string {
	d, err := time.Parse(time.DateOnly, l.date)
	l.check(err)
	return d.AddDate(0, 0, offset).Format(time.DateOnly)
}
func (l *intakeLab) ingest(text, quote string) *domain.Message {
	l.t.Helper()
	return l.ingestWithRemoteID(text, quote, uuid.NewString())
}
func (l *intakeLab) ingestWithRemoteID(text, quote, id string) *domain.Message {
	l.t.Helper()
	msg := &domain.Message{AccountID: l.actor.Account, ChatID: l.chat, DeviceID: &l.device, MessageID: id, FromJID: strPtr(l.jid),
		Body: &text, MessageType: strPtr("text"), Status: strPtr("received"), Provider: &l.provider, Timestamp: time.Now(), Forwarding: domain.MessageForwarding{State: domain.ForwardingNotForwarded}}
	if quote != "" {
		msg.QuotedMessageID = &quote
	}
	ctx := repository.WithCompanionSession(l.ctx, l.session)
	if strings.HasSuffix(l.jid, "@lid") {
		msg.InboundLID = l.jid
	}
	l.check(l.s.repos.Message.Create(ctx, msg))
	if l.provider == domain.DeviceProviderWhatsAppCloudAPI {
		l.check(l.s.repos.WhatsAppAPI.UpdateChatServiceWindow(ctx, msg.ChatID, l.provider, true, msg.Timestamp))
	}
	l.s.repos.Bot.EnqueueAI(ctx, msg, l.provider, l.session)
	l.incoming = msg
	return msg
}
func (l *intakeLab) claim() repository.AIRun {
	l.t.Helper()
	l.exec(`UPDATE ai_bot_runs SET created_at=created_at-interval '3 seconds' WHERE account_id=$1 AND state='queued'`, l.actor.Account)
	r, err := l.s.repos.Bot.ClaimAI(l.ctx)
	l.check(err)
	if r == nil || r.Account != l.actor.Account {
		l.t.Fatal("entry not queued")
	}
	// Only move time to clear the claim debounce. Restore it before the
	// worker checks whether a burst was received after a manual resume.
	l.exec(`UPDATE ai_bot_runs SET created_at=created_at+interval '3 seconds' WHERE account_id=$1 AND state IN ('queued','processing')`, l.actor.Account)
	return *r
}
func (l *intakeLab) run(want string, r domain.AIBotReply) {
	l.t.Helper()
	run := l.claim()
	l.proposal = r
	before := l.calls
	l.w.process(l.ctx, run)
	var state string
	l.check(l.pool.QueryRow(l.ctx, "SELECT state FROM ai_bot_runs WHERE id=$1", run.ID).Scan(&state))
	if state != want || l.calls > before+1 {
		l.t.Fatalf("state=%s, expected %s, model calls=%d", state, want, l.calls-before)
	}
}
func (l *intakeLab) turn(text string, answer domain.AIBotReply) {
	l.t.Helper()
	l.ingest(text, "")
	l.run("sent", answer)
}
func proposed(op, ref, role, literal string, fields ...map[string]any) domain.AIBotReply {
	if fields == nil {
		fields = []map[string]any{}
	}
	raw, _ := json.Marshal(map[string]any{"operation": op, "activity": 1, "participants": []any{map[string]any{"ref": ref, "role": role, "literal": literal, "input": 0, "fields": fields}}})
	return domain.AIBotReply{Observation: domain.AIObservation{Proposal: string(raw)}}
}
func observed(k, v string) map[string]any {
	session := 0
	if k == "participation_date" {
		session = 1
	}
	return map[string]any{"field": k, "literal": v, "input": 0, "session": session, "shared_from": "", "declined": false}
}
func (l *intakeLab) first() (string, domain.AIBotReply) {
	text := "Quiero regisytrarme. Elena Prado, familia@example.invalid. El " + l.date
	return text, proposed("start", "n1", "primary", text, observed("full_name", "Elena Prado"), observed("email", "familia@example.invalid"), observed("participation_date", l.date))
}
func (l *intakeLab) pending(want int) {
	l.t.Helper()
	var n int
	l.check(l.pool.QueryRow(l.ctx, `SELECT count(*) FROM ai_chat_requests WHERE account_id=$1 AND chat_id=$2 AND state='pending'`, l.actor.Account, l.chat).Scan(&n))
	if n != want {
		l.t.Fatalf("%d pending, want %d", n, want)
	}
}

func TestAIRequestWorkerPostgres(t *testing.T) {
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	for _, provider := range []string{domain.DeviceProviderWhatsAppWeb, domain.DeviceProviderWhatsAppCloudAPI} {
		t.Run(provider, func(t *testing.T) {
			l := newIntakeLab(t, pool, provider, false)
			l.turn("¿Cuánto cuesta?", domain.AIBotReply{Text: "La entrada es gratuita.", Observation: domain.AIObservation{Proposal: "invite"}})
			if !strings.Contains(l.lastAnswer, "asistente virtual") || !strings.Contains(l.lastAnswer, "solicitud") || l.last.Phone != "present" || l.count("ai_chat_requests") != 0 {
				t.Fatal(l.lastAnswer, l.last.Phone)
			}
			l.turn("si", proposed("accept", "n1", "primary", "si"))
			if !l.last.Presented || l.last.LastQuestion != "register" || !strings.Contains(l.lastAnswer, "correo electrónico") || strings.Contains(l.lastAnswer, "celular") || strings.Contains(l.lastAnswer, "asistente virtual") {
				t.Fatal(l.lastAnswer, l.last)
			}
			l.pending(0)
			text, full := l.first()
			l.checkDuringSend = func(*repository.AIDelivery) { l.pending(1) }
			l.turn(text, full)
			l.checkDuringSend = nil
			if !strings.Contains(l.lastAnswer, "revise") || strings.Contains(l.lastAnswer, "edad") || l.count("ai_chat_requests") != 1 {
				t.Fatal("missing receipt", l.lastAnswer)
			}
			l.s.repos.Bot.EnqueueAI(repository.WithCompanionSession(l.ctx, l.session), l.incoming, provider, l.session)
			if r, err := l.s.repos.Bot.ClaimAI(l.ctx); err != nil || r != nil {
				t.Fatal("replayed input")
			}
			email, date := observed("email", "mismo correo"), observed("participation_date", "misma fecha")
			email["shared_from"], date["shared_from"], date["session"] = "p1", "p1", 0
			l.turn("Va mi hijo, mismo correo y misma fecha", proposed("add", "n1", "companion", "mi hijo", email, date))
			l.pending(1)
			l.turn("Lucas Prado", proposed("supply", "p2", "companion", "Lucas Prado", observed("full_name", "Lucas Prado")))
			l.pending(2)
			var groupCount, noticeCount int
			l.check(pool.QueryRow(l.ctx, `SELECT count(distinct group_id),count(*) FILTER (WHERE notice_state='sent' AND notice_outgoing_id IS NOT NULL) FROM ai_chat_requests WHERE account_id=$1`, l.actor.Account).Scan(&groupCount, &noticeCount))
			if groupCount != 1 || noticeCount != 2 || l.notifications != 8 || l.count("contacts") != 1 || l.count("leads") != 0 || l.count("ai_agent_handoffs") != 0 {
				t.Fatal("crossed people or unexpected side effect", groupCount, noticeCount, l.notifications, l.count("contacts"))
			}
			var p1, p2 uuid.UUID
			var rev1, rev2 int64
			for _, r := range []struct {
				role string
				id   *uuid.UUID
				rev  *int64
			}{{"primary", &p1, &rev1}, {"companion", &p2, &rev2}} {
				l.check(pool.QueryRow(l.ctx, `SELECT id,revision FROM ai_chat_requests WHERE account_id=$1 AND role=$2`, l.actor.Account, r.role).Scan(r.id, r.rev))
			}
			review := func(id uuid.UUID, revision int64) {
				_, err := l.s.repos.Chat.ReviewChatRequest(l.ctx, l.actor, l.chat, id, uuid.New(), revision)
				l.check(err)
			}
			review(p1, rev1)
			l.pending(1)
			stale := proposed("correct", "p2", "companion", "Lucas", observed("email", "lucas@example.invalid"))
			l.preSend = func() { review(p2, rev2) }
			l.ingest("Lucas usa lucas@example.invalid", "")
			l.run("skipped", stale)
			l.pending(0)
			if l.attempts != 5 {
				t.Fatal("sent on a stale review snapshot")
			}
			l.preSend = nil
			l.turn("El correo de Lucas es lucas@example.invalid", stale)
			l.pending(1)
			var updated bool
			l.check(pool.QueryRow(l.ctx, `SELECT fields->>'email'='lucas@example.invalid' AND kind='change' AND revision=$3 FROM ai_chat_requests WHERE account_id=$1 AND id=$2`, l.actor.Account, p2, rev2+2).Scan(&updated))
			if !updated || l.count("ai_chat_request_reviews") != 2 || l.attempts != 6 {
				t.Fatal("review history lost or duplicate send")
			}
			l.exec("UPDATE ai_bot_runs SET created_at=now()-interval '8 days' WHERE account_id=$1", l.actor.Account)
			l.check(l.s.repos.Bot.SweepAI(l.ctx))
			if l.count("ai_chat_requests") != 2 || l.count("ai_chat_request_effects") != 5 || l.count("ai_chat_request_reviews") != 2 {
				t.Fatal("lost effects during sweep", l.count("ai_chat_request_effects"))
			}
		})
	}
}

func TestAIRequestSendBoundariesPostgres(t *testing.T) {
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	for _, mode := range []string{"write_failed", "revoked", "edited", "unknown", "rejected", "crash"} {
		t.Run(mode, func(t *testing.T) {
			provider := domain.DeviceProviderWhatsAppWeb
			if mode == "rejected" {
				provider = domain.DeviceProviderWhatsAppCloudAPI
			}
			l := newIntakeLab(t, pool, provider, false)
			in, r := l.first()
			m := l.ingest(in, "")
			switch mode {
			case "write_failed":
				l.exec(fmt.Sprintf("ALTER TABLE ai_chat_requests ADD CONSTRAINT fail_only_this_fixture CHECK (account_id<>'%s')", l.actor.Account))
				defer l.exec("ALTER TABLE ai_chat_requests DROP CONSTRAINT fail_only_this_fixture")
			case "edited", "revoked":
				l.preSend = func() {
					l.exec("UPDATE messages SET is_"+mode+"=true WHERE account_id=$1 AND id=$2", l.actor.Account, m.ID)
				}
			case "unknown":
				l.fail = errors.New("simulated lost response")
			case "rejected":
				l.fail = &whatsappcloud.GraphError{HTTPStatus: 400, Code: 131047}
			case "crash":
				l.checkDuringSend = func(j *repository.AIDelivery) {
					l.exec("UPDATE ai_bot_runs SET created_at=now()-interval '7 minutes' WHERE account_id=$1 AND id=$2", l.actor.Account, j.Run.ID)
					l.check(l.s.repos.Bot.SweepAI(l.ctx))
					panic("interrupted")
				}
			}
			if mode == "write_failed" {
				l.run("sent", r)
				if l.attempts != 1 || l.notifications != 0 || !strings.Contains(l.lastAnswer, "No pude guardar") || l.count("ai_chat_requests") != 0 || l.count("ai_chat_request_effects") != 0 {
					t.Fatal("false acknowledgement or missing failure notice")
				}
				return
			}
			if mode == "revoked" || mode == "edited" {
				l.run("skipped", r)
				if l.attempts != 0 || l.count("ai_chat_requests") != 0 || l.count("ai_chat_request_effects") != 0 {
					t.Fatal("receipt before persistence")
				}
				return
			}
			expected, notice := "uncertain", "uncertain"
			if mode == "rejected" {
				expected, notice = "provider_error", "failed"
			}
			l.run(expected, r)
			l.pending(1)
			var actual string
			l.check(pool.QueryRow(l.ctx, "SELECT notice_state FROM ai_chat_requests WHERE account_id=$1", l.actor.Account).Scan(&actual))
			if actual != notice || l.attempts != 1 {
				t.Fatal("wrong delivery", actual, l.attempts)
			}
			l.check(l.s.repos.Bot.SweepAI(l.ctx))
			if r, err := l.s.repos.Bot.ClaimAI(l.ctx); r != nil || err != nil {
				t.Fatal("ambiguous notice retried")
			}
		})
	}
}

func TestAIRequestNumberlessQRPostgres(t *testing.T) {
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	for _, mode := range []string{"enabled", "after_resume", "pilot", "legacy", "blocked", "unknown_session", "link_during_model"} {
		t.Run(mode, func(t *testing.T) {
			l := newIntakeLab(t, pool, domain.DeviceProviderWhatsAppWeb, mode != "pilot")
			// Deliberately resembles the pilot phone. Only an explicit current
			// transport pair can relate a native LID to a verified phone.
			l.jid = "51900000001@lid"
			scope := repository.TransportScope{Account: l.actor.Account, Device: l.device, Fingerprint: l.session}
			if mode != "unknown_session" {
				_, err := l.s.repos.Chat.EnsureWhatsAppIdentitySession(l.ctx, l.actor.Account, l.device, l.session)
				l.check(err)
			}
			c, err := l.s.repos.Chat.GetOrCreateFromMessage(repository.WithCompanionSession(l.ctx, l.session), l.actor.Account, l.device, l.jid, "Aula privada")
			l.check(err)
			l.chat = c.ID
			switch mode {
			case "legacy":
				l.exec("UPDATE ai_bot_publications SET allow_private_ids=false WHERE account_id=$1", l.actor.Account)
			case "blocked":
				v, err := l.s.repos.Bot.AIAgentExclusions(l.ctx, l.actor, l.bot, repository.AIExclusionCommand{Action: "view"})
				l.check(err)
				_, err = l.s.repos.Bot.AIAgentExclusions(l.ctx, l.actor, l.bot, repository.AIExclusionCommand{Action: "add", Confirmed: true, Phones: []string{"51900000992"}, Version: v.Version})
				l.check(err)
			case "unknown_session":
				l.exec("UPDATE whatsapp_identity_scopes SET session_fingerprint='wrong-session' WHERE account_id=$1 AND device_id=$2", l.actor.Account, l.device)
			case "link_during_model":
				l.preSend = func() {
					_, err := l.s.repos.Chat.StoreTransportPairs(l.ctx, scope, []repository.TransportPair{{PN: "51900000998@s.whatsapp.net", LID: l.jid}}, true)
					l.check(err)
				}
			}
			text := "quiero regisytrarme"
			l.ingest(text, "")
			r := proposed("start", "n1", "primary", text)
			if mode != "enabled" && mode != "after_resume" && mode != "link_during_model" {
				if n := l.count("ai_bot_runs"); n != 1 {
					t.Fatalf("unexpected numberless chat enqueued (includes one private trial): %d", n)
				}
				return
			}
			l.w.activity = func(ctx context.Context, job *repository.AIDelivery) func() {
				target, err := l.s.repos.Bot.AgentSignals(ctx, job)
				l.check(err)
				if target.PresenceJID != l.jid || len(target.MessageIDs) != 1 || target.MessageIDs[0] != l.incoming.MessageID {
					t.Fatal("signal sent to a different address")
				}
				return func() {}
			}
			if mode == "link_during_model" {
				l.run("skipped", r)
				if l.attempts != 0 || l.count("ai_chat_requests") != 0 {
					t.Fatal("ignored transport change")
				}
				return
			}
			l.run("sent", r)
			if !strings.Contains(l.lastAnswer, "celular") || l.last.Phone != "absent" || strings.Contains(l.lastAnswer, "519000") {
				t.Fatal("bad numberless invitation", l.lastAnswer)
			}
			if mode == "enabled" {
				l.assertVoluntaryPhone()
			}
			x, err := l.s.repos.Bot.AIConversation(l.ctx, l.actor, l.chat)
			l.check(err)
			if x == nil || x.Phone != "" || x.PrivateJID != l.jid {
				t.Fatal("LID rendered as a phone")
			}
			_, err = l.s.repos.Bot.AIAgentMemory(l.ctx, l.actor, l.bot, l.chat, repository.AIMemoryCommand{PublicationID: l.publication, Action: "view"})
			l.check(err)
			l.check(l.s.repos.Bot.ControlAIConversation(l.ctx, l.actor, l.bot, l.publication, l.chat, x.Version, true))
			x, err = l.s.repos.Bot.AIConversation(l.ctx, l.actor, l.chat)
			l.check(err)
			if x == nil || x.State != "paused" {
				t.Fatal("missing human control")
			}
			l.check(l.s.repos.Bot.ControlAIConversation(l.ctx, l.actor, l.bot, l.publication, l.chat, x.Version, false))
			if mode == "after_resume" {
				l.assertVoluntaryPhone()
			}
			var correct bool
			l.turn("Mi edad es 30", proposed("supply", "p1", "primary", "30", observed("age", "30")))
			if strings.Contains(l.lastAnswer, "celular") {
				t.Fatal("repeated optional prompt")
			}
			l.check(pool.QueryRow(l.ctx, `SELECT fields->>'mobile'='+12025550115' AND fields->>'age'='30' FROM ai_chat_requests WHERE account_id=$1`, l.actor.Account).Scan(&correct))
			if !correct || l.count("ai_chat_requests") != 1 {
				t.Fatal("new optional value lost or repeated the request after a pause")
			}
		})
	}
}

// A date named before the visitor chose who should change is usable only
// after an actual follow-up question. Review and other participants survive.
func TestAIRequestDateScopePostgres(t *testing.T) {
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	for _, provider := range []string{domain.DeviceProviderWhatsAppWeb, domain.DeviceProviderWhatsAppCloudAPI} {
		t.Run(provider, func(t *testing.T) {
			l := newIntakeLab(t, pool, provider, false, 2)
			l.turn(l.first())
			email, date := observed("email", "mismo correo"), observed("participation_date", "misma fecha")
			email["shared_from"], date["shared_from"], date["session"] = "p1", "p1", 0
			l.turn("Lucas Prado, mismo correo y misma fecha", proposed("add", "n1", "companion", "Lucas Prado", observed("full_name", "Lucas Prado"), email, date))
			l.pending(2)
			var id uuid.UUID
			var rev int64
			l.check(pool.QueryRow(l.ctx, `SELECT id,revision FROM ai_chat_requests WHERE account_id=$1 AND role='primary'`, l.actor.Account).Scan(&id, &rev))
			_, err := l.s.repos.Chat.ReviewChatRequest(l.ctx, l.actor, l.chat, id, uuid.New(), rev)
			l.check(err)
			l.pending(1)
			var companionBefore, companionAfter string
			const companion = `SELECT to_jsonb(r)::text FROM ai_chat_requests r WHERE account_id=$1 AND role='companion'`
			l.check(pool.QueryRow(l.ctx, companion, l.actor.Account).Scan(&companionBefore))
			newDate := l.shift(2)
			query := "¿Es posible cambiar al " + newDate + "?"
			d := observed("participation_date", newDate)
			d["session"] = 2
			propose := proposed("propose_date", "p1", "primary", query, d)
			const choice = "Solo para mí"
			selectOne := proposed("select_date", "p1", "primary", choice)
			// The model mentioned a primary without identifying evidence
			// distinct from the date. Preserve both until clarified.
			l.turn(query, proposed("correct", "p1", "primary", query, d))
			if !strings.Contains(l.lastAnswer, "19:00") || l.count("ai_chat_request_effects") != 2 {
				t.Fatal(l.lastAnswer)
			}
			l.pending(1)
			l.exec(`UPDATE ai_agent_context SET question_at=clock_timestamp()-interval '12 minutes' WHERE account_id=$1`, l.actor.Account)
			l.turn(choice, selectOne)
			if l.last.LastQuestion != "" || l.count("ai_chat_request_effects") != 2 {
				t.Fatal("expired follow-up changed a request")
			}
			l.pending(1)
			l.turn(query, propose)
			l.turn(choice, selectOne)
			l.pending(2)
			var updated bool
			l.check(pool.QueryRow(l.ctx, `SELECT fields->>'participation_date'=$3 AND revision=$4 AND kind='change' FROM ai_chat_requests WHERE id=$1 AND account_id=$2`, id, l.actor.Account, newDate, rev+2).Scan(&updated))
			l.check(pool.QueryRow(l.ctx, companion, l.actor.Account).Scan(&companionAfter))
			if !updated || !strings.HasPrefix(l.last.LastQuestion, "date_scope/") || companionBefore != companionAfter || l.count("ai_chat_request_effects") != 3 || l.count("ai_chat_request_reviews") != 1 || l.count("ai_agent_handoffs") != 0 {
				t.Fatal("incorrect group update", l.lastAnswer)
			}
			status := domain.AIBotReply{Observation: domain.AIObservation{Proposal: `{"operation":"status","activity":1,"participants":[]}`}}
			l.turn("¿Para qué fecha quedó cada uno?", status)
			l.pending(2)
			if !strings.Contains(l.lastAnswer, "19:00 · tú") || !strings.Contains(l.lastAnswer, "17:00 · tu acompañante") ||
				strings.Contains(l.lastAnswer, "Prado") || strings.Contains(l.lastAnswer, "@") ||
				l.count("ai_chat_request_effects") != 3 || l.count("ai_agent_handoffs") != 0 {
				t.Fatal("dates must come from the saved requests without side effects", l.lastAnswer)
			}
		})
	}
}

func TestAIRequestEmailScopePostgres(t *testing.T) {
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	for _, provider := range []string{domain.DeviceProviderWhatsAppWeb, domain.DeviceProviderWhatsAppCloudAPI} {
		t.Run(provider, func(t *testing.T) {
			l := newIntakeLab(t, pool, provider, false, 2)
			l.turn(l.first())
			email, date := observed("email", "mismo correo"), observed("participation_date", "misma fecha")
			email["shared_from"], date["shared_from"], date["session"] = "p1", "p1", 0
			l.turn("Lucas Prado, mismo correo y misma fecha", proposed("add", "n1", "companion", "Lucas Prado", observed("full_name", "Lucas Prado"), email, date))
			l.pending(2)
			const change = "Mi hermano va a usar otro correo"
			const address = "lucas@example.invalid"
			requestEmail := proposed("ask_email", "p2", "companion", "Mi hermano")
			updateEmail := proposed("correct", "p2", "companion", address, observed("email", address))
			l.turn(change, requestEmail)
			if strings.Contains(l.lastAnswer, "@") || !strings.Contains(l.lastAnswer, "Lucas") || l.count("ai_chat_request_effects") != 2 {
				t.Fatal("a question cannot expose or change an existing address")
			}
			l.exec(`UPDATE ai_agent_context SET question_at=clock_timestamp()-interval '12 minutes' WHERE account_id=$1`, l.actor.Account)
			l.turn(address, updateEmail)
			if l.last.LastQuestion != "" || l.count("ai_chat_request_effects") != 2 {
				t.Fatal("a bare address cannot resolve an expired question")
			}
			l.turn(change, requestEmail)
			l.turn(address, updateEmail)
			var assigned bool
			l.check(pool.QueryRow(l.ctx, `SELECT count(*)=2 AND bool_and(fields->>'email' =
				CASE role WHEN 'primary' THEN 'familia@example.invalid' ELSE $2 END)
				FROM ai_chat_requests WHERE account_id=$1`, l.actor.Account, address).Scan(&assigned))
			if !assigned || !strings.HasPrefix(l.last.LastQuestion, "update_email/") || strings.Contains(l.lastAnswer, "@") ||
				l.count("ai_chat_request_effects") != 3 || l.count("ai_agent_handoffs") != 0 {
				t.Fatal("only the named participant should have a new email")
			}
		})
	}
}

func TestAIRequestPendingEmailSharePostgres(t *testing.T) {
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	l := newIntakeLab(t, pool, domain.DeviceProviderWhatsAppWeb, false)
	l.turn(l.first())
	first := l.incoming.ID
	email := observed("email", "no tiene correo")
	email["shared_from"] = "p1"
	l.turn("Mi papá no tiene correo", proposed("offer_share", "n1", "companion", "Mi papá", email))
	if l.count("ai_chat_requests") != 1 || !strings.Contains(l.lastAnswer, "mismo correo") || strings.Contains(l.lastAnswer, "@") {
		t.Fatal("shared without permission", l.lastAnswer)
	}
	l.turn("Sí", proposed("accept_share", "n1", "companion", "Sí"))
	shared := l.incoming.ID
	l.pending(1)
	if !strings.HasPrefix(l.last.LastQuestion, "share_email/") || !strings.Contains(l.lastAnswer, "nombre completo") || l.count("ai_chat_requests") != 2 || l.count("ai_agent_handoffs") != 0 {
		t.Fatal("missing anchored confirmation", l.lastAnswer)
	}
	date := observed("participation_date", "mismo día")
	date["shared_from"], date["session"] = "p1", 0
	l.turn("Luis Prado, mismo día", proposed("supply", "p2", "companion", "Luis Prado", observed("full_name", "Luis Prado"), date))
	l.pending(2)
	var valid bool
	l.check(pool.QueryRow(l.ctx, `SELECT fields->>'email'='familia@example.invalid' AND sources->>'shared_email'=$2 AND sources->>'email'=$3
		AND fields->>'participation_date'=$4 AND fields->>'full_name'='Luis Prado' FROM ai_chat_requests WHERE account_id=$1 AND role='companion'`, l.actor.Account, first.String(), shared.String(), l.date).Scan(&valid))
	if !valid || l.count("contacts") != 1 || l.count("leads") != 0 {
		t.Fatal("consent lost, extra contact or lead")
	}
}

func (l *intakeLab) assertVoluntaryPhone() {
	l.t.Helper()
	t, pool := l.t, l.pool
	// A volunteered phone goes only on the request. Do not resolve the
	// private chat or link a contact based on what someone typed.
	l.w.activity = nil
	var identityBefore, identityAfter string
	const identity = `SELECT jsonb_build_array(c.jid,c.contact_id,ct.jid,ct.phone)::text FROM chats c
				JOIN contacts ct ON ct.account_id=c.account_id AND ct.id=c.contact_id WHERE c.account_id=$1 AND c.id=$2`
	l.check(pool.QueryRow(l.ctx, identity, l.actor.Account, l.chat).Scan(&identityBefore))
	proof := l.ingest("Elena Prado. familia@example.invalid, el "+l.date, "")
	phone := l.ingest("+1 202 555 0115", "")
	mobile := observed("mobile", "+1 202 555 0115")
	mobile["input"] = 1
	l.run("sent", proposed("supply", "p1", "primary", "Elena Prado", observed("full_name", "Elena Prado"), observed("email", "familia@example.invalid"), observed("participation_date", l.date), mobile))
	l.pending(1)
	var correct bool
	l.check(pool.QueryRow(l.ctx, `SELECT fields->>'mobile'='+12025550115' AND NOT (fields ? 'age')
				AND sources->>'mobile'=$2 AND sources->>'email'=$3 FROM ai_chat_requests WHERE account_id=$1`, l.actor.Account, phone.ID.String(), proof.ID.String()).Scan(&correct))
	l.check(pool.QueryRow(l.ctx, identity, l.actor.Account, l.chat).Scan(&identityAfter))
	if !correct || identityBefore != identityAfter || l.last.Phone != "absent" || strings.Contains(l.lastAnswer, "555") || l.count("ai_chat_requests") != 1 {
		t.Fatal("incorrect voluntary phone attribution")
	}
}

// W19 and W23 combined. A linked phone can report the same remote message
// to two independent accounts. A redelivery must not create another job in
// either account or suppress the other account's own first delivery.
func TestAIRequestReplayAcrossAccountsPostgres(t *testing.T) {
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	for _, provider := range []string{domain.DeviceProviderWhatsAppWeb, domain.DeviceProviderWhatsAppCloudAPI} {
		t.Run(provider, func(t *testing.T) {
			remote := uuid.NewString()
			a, b := newIntakeLab(t, pool, provider, false), newIntakeLab(t, pool, provider, false)
			for _, l := range []*intakeLab{a, b} {
				l.turn(l.first())
				email, date := observed("email", "mismo correo"), observed("participation_date", "misma fecha")
				email["shared_from"], date["shared_from"], date["session"] = "p1", "p1", 0
				l.turn("Va mi hijo, mismo correo y misma fecha", proposed("add", "n1", "companion", "mi hijo", email, date))
				l.pending(1)
				l.ingestWithRemoteID("Lucas Prado", "", remote)
				l.run("sent", proposed("supply", "p2", "companion", "Lucas Prado", observed("full_name", "Lucas Prado")))
				l.pending(2)
			}
			var wg sync.WaitGroup
			for _, l := range []*intakeLab{a, b} {
				ctx := repository.WithCompanionSession(l.ctx, l.session)
				for range 4 {
					wg.Go(func() { l.s.repos.Bot.EnqueueAI(ctx, l.incoming, l.provider, l.session) })
				}
			}
			wg.Wait()
			for _, l := range []*intakeLab{a, b} {
				l.pending(2)
				// Activation includes a separate private trial with no incoming chat message.
				var jobs, sent, distinct int
				l.check(pool.QueryRow(l.ctx, `SELECT count(*),count(*) FILTER (WHERE state='sent'),count(DISTINCT incoming_id)
    FROM ai_bot_runs WHERE account_id=$1 AND incoming_id IS NOT NULL`, l.actor.Account).Scan(&jobs, &sent, &distinct))
				if jobs != 3 || sent != 3 || distinct != 3 {
					t.Fatalf("replayed input: %d jobs, %d sent, %d distinct messages", jobs, sent, distinct)
				}
				if l.count("messages") != 6 || l.count("ai_chat_requests") != 2 || l.count("contacts") != 1 || l.count("leads") != 0 || l.count("ai_agent_handoffs") != 0 || l.attempts != 3 || l.calls != 3 {
					t.Fatal("unexpected delivery or side effect after replay")
				}
			}
			var id uuid.UUID
			var rev int64
			a.check(pool.QueryRow(a.ctx, "SELECT id, revision FROM ai_chat_requests WHERE account_id=$1 AND role='companion'", a.actor.Account).Scan(&id, &rev))
			op := uuid.New()
			if result, err := b.s.repos.Chat.ReviewChatRequest(b.ctx, b.actor, a.chat, id, op, rev); !errors.Is(err, repository.ErrChatRequestMissing) || result.Row.ID != uuid.Nil {
				t.Fatal("another account resolved the request")
			}
			if a.count("ai_chat_request_reviews") != 0 || b.count("ai_chat_request_reviews") != 0 {
				t.Fatal("foreign review was persisted")
			}
			_, err := a.s.repos.Chat.ReviewChatRequest(a.ctx, a.actor, a.chat, id, op, rev)
			a.check(err)
			a.pending(1)
			b.pending(2)
			if a.count("ai_chat_request_reviews") != 1 || b.count("ai_chat_request_reviews") != 0 || a.count("messages") != 6 || b.count("messages") != 6 {
				t.Fatal("review crossed accounts or sent a message")
			}
		})
	}
}
