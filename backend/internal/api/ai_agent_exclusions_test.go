package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/pkg/config"
)

// Isolated synthetic QR line. Never contact a model or WhatsApp provider.
func TestAIAgentExclusionsPostgres(t *testing.T) {
	ctx := t.Context()
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(sql string, args ...any) { t.Helper(); _, err := pool.Exec(ctx, sql, args...); check(err) }
	account, other, user, device := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	actor := repository.AIBotActor{Account: account, User: user}
	line, peer, second := "51900000000", "51900000001", "51900000002"
	epoch := "fake-" + uuid.NewString()
	exec(`INSERT INTO accounts(id,name) VALUES($1,'Exclusion fixture'),($2,'Other')`, account, other)
	exec(`INSERT INTO users(id,account_id,username,email,password_hash,is_active) VALUES ($1,$2,$3,$4,'fixture',true)`, user, account, user.String(), user.String()+"@example.invalid")
	exec(`INSERT INTO user_accounts(account_id,user_id,role) VALUES ($1,$2,'admin'),($3,$2,'admin')`, account, user, other)
	repos := repository.NewRepositories(pool)
	bots := repos.Bot
	app := fiber.New()
	s := &Server{app: app, repos: repos, cfg: &config.Config{WhatsAppCloudTokenEncryptionKey: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x66}, 32))}}
	group := app.Group("/api", func(c *fiber.Ctx) error {
		c.Locals("user_id", user)
		c.Locals("account_id", account)
		c.Locals("claims", &service.JWTClaims{UserID: user, AccountID: account, Role: "admin"})
		return c.Next()
	})
	s.registerAIBotProvider(group, nil, nil)
	profile := domain.AIBotProfile{Name: "Demo", Avatar: "dragon", Tone: "friendly", Personality: "Breve", Topics: "Eventos", Boundaries: "No cobrar", Knowledge: "Talleres", MemoryEnabled: true, HandoffMode: "direct"}
	bot, err := bots.SaveAIProfile(ctx, actor, repository.AIBotChange{}, profile)
	check(err)
	next, err := bots.SaveAIProfile(ctx, actor, repository.AIBotChange{}, profile)
	check(err)
	type body = map[string]any
	call := func(b uuid.UUID, data body, status int) repository.AIExclusions {
		t.Helper()
		raw, err := json.Marshal(data)
		check(err)
		req := httptest.NewRequest("POST", "/api/ai-bots/"+b.String()+"/exclusions", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Requested-With", "Clarin-Bots-"+account.String()+"-"+user.String())
		res, err := app.Test(req, 10000)
		check(err)
		defer res.Body.Close()
		if res.StatusCode != status || res.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("exclusions status %d want %d", res.StatusCode, status)
		}
		if status != 200 {
			return repository.AIExclusions{}
		}
		var out struct {
			repository.AIExclusions
			Account uuid.UUID `json:"account_id"`
			Bot     uuid.UUID `json:"bot_id"`
			Limit   int       `json:"limit"`
		}
		check(json.NewDecoder(res.Body).Decode(&out))
		if out.Account != account || out.Bot != b || len(out.Version) != 64 || out.Phones == nil || out.Limit != 500 {
			t.Fatal("bad list envelope")
		}
		return out.AIExclusions
	}
	view := body{"action": "view"}
	initial := call(bot, view, 200)
	mutate := func(action, version string, numbers []string) body {
		return body{"action": action, "phones": numbers, "version": version, "confirmed": true}
	}
	call(bot, body{"action": "add", "phones": []string{peer}, "version": initial.Version}, 400)
	call(bot, body{"action": "view", "publication_id": uuid.New()}, 400)
	call(bot, mutate("add", initial.Version, []string{peer, "+" + peer}), 400)
	call(bot, mutate("add", initial.Version, []string{peer, "invalid"}), 400)
	excluded := call(bot, mutate("add", initial.Version, []string{"+51 900 000 001"}), 200)
	if !slices.Equal(excluded.Phones, []string{peer}) || excluded.Version == initial.Version || len(call(next, view, 200).Phones) != 0 {
		t.Fatal("isolation or normalization failure")
	}
	call(bot, mutate("add", initial.Version, []string{second}), 409)
	call(bot, mutate("add", excluded.Version, []string{second, peer}), 409)
	call(next, mutate("add", excluded.Version, []string{second}), 409)
	// Two editors starting from the same version cannot silently overwrite
	// one another. A successful batch is all-or-nothing, including the limit.
	version := call(next, view, 200).Version
	writes := make(chan error, 2)
	for _, number := range []string{peer, second} {
		go func() {
			_, err := bots.AIAgentExclusions(ctx, actor, next, repository.AIExclusionCommand{
				Action: "add", Confirmed: true, Version: version, Phones: []string{number},
			})
			writes <- err
		}()
	}
	var successful, stale int
	for range 2 {
		switch err := <-writes; err {
		case nil:
			successful++
		case repository.ErrAIExclusionChanged:
			stale++
		default:
			t.Fatal(err)
		}
	}
	if successful != 1 || stale != 1 {
		t.Fatal("concurrent exclusions did not serialize")
	}
	numbers := make([]string, 499)
	for i := range numbers {
		numbers[i] = fmt.Sprintf("519001%05d", i)
	}
	full := call(next, mutate("add", call(next, view, 200).Version, numbers), 200)
	call(next, mutate("add", full.Version, []string{"51900200000"}), 400)
	if len(full.Phones) != 500 || call(next, view, 200).Version != full.Version {
		t.Fatal("list limit was not atomic")
	}
	call(uuid.New(), view, 409)
	if _, err := bots.AIAgentExclusions(ctx, repository.AIBotActor{Account: other, User: user}, bot, repository.AIExclusionCommand{Action: "view"}); !errors.Is(err, repository.ErrAIBotConflict) {
		t.Fatal("foreign agent accessible")
	}
	exec(`UPDATE user_accounts SET role='agent' WHERE account_id=$1 AND user_id=$2`, account, user)
	call(bot, view, 403)
	exec(`UPDATE user_accounts SET role='admin' WHERE account_id=$1 AND user_id=$2`, account, user)
	// Existing drafts can carry the independent exclusion list without a key,
	// trial, line or activation. A later publication must honor it immediately.
	exec(`INSERT INTO devices(account_id,id,provider,status,receive_messages,phone,jid)
        VALUES ($1,$2,'whatsapp_web','connected',true,$3,$4)`, account, device, line, line+"@s.whatsapp.net")
	_, err = repos.Chat.BindWhatsAppOwner(ctx, account, device, line+"@s.whatsapp.net", "9000000000001@lid", epoch)
	check(err)
	cipher, err := s.cloudTokenCipher()
	check(err)
	encrypted, err := cipher.Seal("sk-"+strings.Repeat("z", 32), aiKeyAAD(account))
	check(err)
	check(bots.ReplaceAIKey(ctx, actor, 0, encrypted))
	change := repository.AIBotChange{ID: bot, Revision: 1, KeyRevision: 1}
	trial, err := bots.ReserveAITrial(ctx, actor, change)
	check(err)
	check(bots.CompleteAITrial(ctx, actor, change, trial.Run, domain.AIBotReply{Text: "Listo."}, nil))
	snapshot, err := bots.AIOverview(ctx, actor)
	check(err)
	qr := snapshot.Lines[0]
	settings := domain.AIBotActivation{DeviceID: device, Provider: qr.Provider, Phone: line, Audience: "pilot", PilotPhones: []string{peer, second}, DailyLimit: 50, Confirmed: true}
	check(bots.ActivateAI(ctx, actor, change, settings, qr))
	jid := peer + "@s.whatsapp.net"
	chat, err := repos.Chat.GetOrCreate(ctx, account, device, jid, "Fixture")
	check(err)
	ingress := repository.WithCompanionSession(ctx, epoch)
	incoming := func(question string) *domain.Message {
		t.Helper()
		kind, status := "text", "received"
		m := &domain.Message{AccountID: account, ChatID: chat.ID, DeviceID: &device, MessageID: uuid.NewString(), FromJID: &jid, Body: &question, Provider: &qr.Provider, MessageType: &kind, Status: &status, Timestamp: time.Now(), Forwarding: domain.MessageForwarding{State: domain.ForwardingNotForwarded}}
		check(repos.Message.Create(ingress, m))
		bots.EnqueueAI(ingress, m, qr.Provider, epoch)
		exec(`UPDATE ai_bot_runs SET created_at=now()-interval '3 seconds' WHERE account_id=$1 AND incoming_id=$2`, account, m.ID)
		return m
	}
	claim := func(expected bool) *repository.AIRun {
		t.Helper()
		run, err := bots.ClaimAI(ctx)
		check(err)
		if (run != nil) != expected {
			t.Fatalf("job present=%v want %v", run != nil, expected)
		}
		return run
	}
	state := func(want string) *repository.AIBotConversation {
		t.Helper()
		row, err := bots.AIConversation(ctx, actor, chat.ID)
		check(err)
		if row == nil || row.State != want {
			t.Fatalf("unexpected conversation %v want %s", row, want)
		}
		return row
	}
	toggle := func(add bool) {
		t.Helper()
		action := "remove"
		if add {
			action = "add"
		}
		excluded = call(bot, mutate(action, excluded.Version, []string{peer}), 200)
		if slices.Contains(excluded.Phones, peer) != add {
			t.Fatal("exception not persisted")
		}
	}
	incoming("Quiero hablar con una persona")
	claim(false)
	row := state("excluded")
	if err := bots.ControlAIConversation(ctx, actor, bot, row.PublicationID, chat.ID, row.Version, false); !errors.Is(err, repository.ErrAIBotControl) {
		t.Fatal("resume bypassed exclusion")
	}
	change.PublicationID = &row.PublicationID
	settings.Audience = "all"
	settings.PilotPhones = []string{}
	check(bots.ActivateAI(ctx, actor, change, settings, qr))
	saved := incoming("Texto excluido")
	claim(false)
	toggle(false)
	bots.EnqueueAI(ingress, saved, qr.Provider, epoch)
	claim(false)
	call(bot, mutate("add", initial.Version, []string{peer}), 409)
	// A job claimed by another replica before exclusion cannot be replayed,
	// even if the exclusion was already lifted when the replica wakes up.
	incoming("Mensaje antiguo")
	run := claim(true)
	toggle(true)
	toggle(false)
	if _, err := bots.ReserveAI(ctx, *run); !errors.Is(err, repository.ErrAIBotConflict) {
		t.Fatalf("old job replayed: %v", err)
	}
	check(bots.FinishAIDecision(ctx, *run, "skipped", nil, domain.AIBotReply{}))
	incoming("Mensaje nuevo")
	job, err := bots.ReserveAI(ctx, *claim(true))
	check(err)
	if job.Profile.Avatar != profile.Avatar {
		t.Fatal("avatar missing from active agent")
	}
	if job.Question != "Mensaje nuevo" || len(job.IncomingIDs) != 1 {
		t.Fatal("old fragments rejoined the burst")
	}
	check(bots.CheckAIExclusion(ctx, job))
	_, err = bots.AgentSignals(ctx, job)
	check(err)
	toggle(true)
	if _, err := bots.AgentSignals(ctx, job); !errors.Is(err, repository.ErrAIBotConflict) {
		t.Fatal("excluded read or typing")
	}
	if !errors.Is(bots.CheckAIExclusion(ctx, job), repository.ErrAIBotConflict) {
		t.Fatal("excluded model request")
	}
	toggle(false)
	if !errors.Is(bots.BeginAISend(ctx, job), repository.ErrAIBotConflict) {
		t.Fatal("excluded physical send")
	}
	check(bots.FinishAIDecision(ctx, job.Run, "skipped", nil, domain.AIBotReply{}))
	// Inject the admin edit during the readiness and model waits. No provider
	// call may escape the worker, including a local handoff notification.
	var modelCalls, sendCalls int
	worker := aiWorker{repo: bots, cipher: cipher, allowed: func(context.Context, uuid.UUID) (bool, error) { return true, nil },
		ready: func(context.Context, uuid.UUID, domain.AIBotLine) bool { return true },
		respond: func(context.Context, string, domain.AIBotProfile, string, []domain.AIBotTurn) (domain.AIBotReply, error) {
			modelCalls++
			toggle(true)
			return domain.AIBotReply{Text: "Hola"}, nil
		},
		send: func(context.Context, *repository.AIDelivery, string) (*domain.Message, error) {
			sendCalls++
			return nil, nil
		}}
	worker.activity = func(context.Context, *repository.AIDelivery) func() { toggle(true); return func() {} }
	incoming("Primera consulta")
	worker.process(ctx, *claim(true))
	if modelCalls != 0 || sendCalls != 0 {
		t.Fatal("forwarded after readiness wait")
	}
	toggle(false)
	incoming("Quiero hablar con una persona")
	worker.process(ctx, *claim(true))
	if modelCalls != 0 || sendCalls != 0 {
		t.Fatal("forwarded a local handoff after exclusion")
	}
	toggle(false)
	worker.activity = nil
	incoming("Otra consulta")
	worker.process(ctx, *claim(true))
	if modelCalls != 1 || sendCalls != 0 {
		t.Fatal("forwarded after model wait")
	}
	toggle(false)
	row = state("automatic")
	check(bots.ControlAIConversation(ctx, actor, bot, row.PublicationID, chat.ID, row.Version, true))
	toggle(true)
	state("excluded")
	toggle(false)
	state("paused")
	exec(`UPDATE ai_agent_exclusions SET changed_at=now()-interval '2 hours' WHERE account_id=$1 AND bot_id=$2`, account, bot)
	check(bots.SweepAI(ctx))
	var count int
	check(pool.QueryRow(ctx, `SELECT count(*) FROM ai_agent_exclusions WHERE account_id=$1 AND bot_id=$2`, account, bot).Scan(&count))
	if count != 0 || call(bot, view, 200).Version != excluded.Version {
		t.Fatal("retired boundary retained or version reset")
	}
}
