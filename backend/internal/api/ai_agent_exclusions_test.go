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
	actingAccount, actingUser := account, user
	group := app.Group("/api", func(c *fiber.Ctx) error {
		c.Locals("user_id", actingUser)
		c.Locals("account_id", actingAccount)
		c.Locals("claims", &service.JWTClaims{UserID: actingUser, AccountID: actingAccount, Role: "admin"})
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
	// The chat selector reads and writes through the same authenticated
	// controller as Conversations. This synthetic QR fixture has no model,
	// network transport, or live session.
	t.Run("ChatReplyMode", func(t *testing.T) {
		target, err := repos.Chat.GetOrCreate(ctx, account, device, second+"@s.whatsapp.net", "Control")
		check(err)
		outside, err := repos.Chat.GetOrCreate(ctx, account, device, "51900000003@s.whatsapp.net", "Outside pilot")
		check(err)
		type response struct {
			Account      uuid.UUID                     `json:"account_id"`
			Publication  uuid.UUID                     `json:"publication_id"`
			Conversation *repository.AIBotConversation `json:"conversation"`
		}
		do := func(method, path string, data body, status int) response {
			t.Helper()
			raw, err := json.Marshal(data)
			check(err)
			req := httptest.NewRequest(method, "/api/ai-bots"+path, bytes.NewReader(raw))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Requested-With", "Clarin-Bots-"+actingAccount.String()+"-"+actingUser.String())
			res, err := app.Test(req, 10000)
			check(err)
			defer res.Body.Close()
			if res.StatusCode != status || res.Header.Get("Cache-Control") != "no-store" {
				t.Fatalf("%s %s status %d, want %d", method, path, res.StatusCode, status)
			}
			var out response
			check(json.NewDecoder(res.Body).Decode(&out))
			if status == 200 && out.Account != actingAccount {
				t.Fatal("response for another account")
			}
			return out
		}
		read := func(id uuid.UUID, want string) *repository.AIBotConversation {
			t.Helper()
			row := do("GET", "/conversation?chat_id="+id.String(), nil, 200).Conversation
			if want == "" {
				if row != nil {
					t.Fatal("ineligible chat exposed")
				}
			} else if row == nil || row.ID != id || row.BotID != bot || row.State != want || len(row.Version) != 64 {
				t.Fatalf("canonical state %q missing", want)
			}
			return row
		}
		changeMode := func(row *repository.AIBotConversation, action string, status int) {
			t.Helper()
			result := do("POST", "/"+row.BotID.String()+"/conversations/"+row.ID.String(), body{"publication_id": row.PublicationID, "version": row.Version, "action": action, "confirmed": true}, status)
			if status == 200 && result.Publication != row.PublicationID {
				t.Fatal("publication changed")
			}
		}
		excludedChat := read(chat.ID, "excluded")
		changeMode(excludedChat, "resume", 409)
		changeMode(excludedChat, "takeover", 409)
		read(outside.ID, "")
		auto := read(target.ID, "automatic")
		wrong := *auto
		wrong.ID = outside.ID
		changeMode(&wrong, "takeover", 409)
		wrong = *auto
		wrong.PublicationID = uuid.New()
		changeMode(&wrong, "takeover", 409)
		actingAccount = other
		read(target.ID, "")
		changeMode(auto, "takeover", 409)
		actingAccount = account
		// Revoke the viewer, not the publishing membership. Revoking a publisher
		// intentionally invalidates the publication even if its role is restored.
		actingUser = uuid.New()
		exec(`INSERT INTO users(id,account_id,username,email,password_hash,is_active) VALUES ($1,$2,$3,$4,'fixture',true)`, actingUser, account, actingUser.String(), actingUser.String()+"@example.invalid")
		exec(`INSERT INTO user_accounts(account_id,user_id,role) VALUES ($1,$2,'admin')`, account, actingUser)
		read(target.ID, "automatic")
		exec(`UPDATE user_accounts SET role='agent' WHERE account_id=$1 AND user_id=$2`, account, actingUser)
		do("GET", "/conversation?chat_id="+target.ID.String(), nil, 403)
		changeMode(auto, "takeover", 403)
		actingUser = user
		changeMode(auto, "takeover", 200)
		paused := read(target.ID, "paused")
		if paused.Version == auto.Version || paused.PublicationID != auto.PublicationID {
			t.Fatal("control did not advance independently of publication")
		}
		changeMode(auto, "resume", 409)
		exec(`UPDATE devices SET receive_messages=false WHERE account_id=$1 AND id=$2`, account, device)
		read(target.ID, "")
		changeMode(paused, "resume", 409)
		exec(`UPDATE devices SET receive_messages=true WHERE account_id=$1 AND id=$2`, account, device)
		exec(`INSERT INTO contact_suppressions(account_id,identity_type,normalized_value) VALUES ($1,'phone',$2)`, account, second)
		read(target.ID, "")
		changeMode(paused, "resume", 409)
		exec(`DELETE FROM contact_suppressions WHERE account_id=$1 AND normalized_value=$2`, account, second)
		exec(`INSERT INTO contact_review_decisions(account_id,first_id,second_id,evidence,decision,actor_id) VALUES($1,$2,$2,'QA','conflict',$3)`, account, target.ID, user)
		read(target.ID, "")
		changeMode(paused, "resume", 409)
		exec(`DELETE FROM contact_review_decisions WHERE account_id=$1 AND first_id=$2`, account, target.ID)
		exec(`INSERT INTO leads(account_id,contact_id,jid,title,is_blocked) SELECT account_id,contact_id,jid,'QA',true FROM chats WHERE account_id=$1 AND id=$2`, account, target.ID)
		read(target.ID, "")
		changeMode(paused, "resume", 409)
		exec(`UPDATE leads SET is_blocked=false WHERE account_id=$1 AND jid=$2`, account, second+"@s.whatsapp.net")
		paused = read(target.ID, "paused")
		changeMode(paused, "resume", 200)
		changeMode(paused, "resume", 409)
		auto = read(target.ID, "automatic")
		changeMode(excludedChat, "resume", 409)
		var untouched bool
		check(pool.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM ai_bot_runs WHERE account_id=$1 AND chat_id=$2)
		 AND NOT EXISTS(SELECT FROM messages WHERE account_id=$1 AND chat_id=$2)
		 AND EXISTS(SELECT FROM ai_bot_publications WHERE account_id=$1 AND id=$3 AND active AND audience='pilot')`, account, target.ID, auto.PublicationID).Scan(&untouched))
		if !untouched {
			t.Fatal("switching created a run/message or changed the publication")
		}
		// A send which crossed the provider boundary must finish first.
		exec(`INSERT INTO ai_bot_runs(account_id,bot_id,publication_id,chat_id,contact_id,binding_revision,
		   incoming_id,incoming_digest,state)
		   SELECT account_id,$3,$4,id,contact_id,binding_revision,gen_random_uuid(),$5,'sending'
		   FROM chats WHERE account_id=$1 AND id=$2`, account, target.ID, bot, auto.PublicationID, bytes.Repeat([]byte{0x27}, 32))
		changeMode(read(target.ID, "automatic"), "takeover", 409)
		exec(`UPDATE ai_bot_runs SET state='skipped' WHERE account_id=$1 AND chat_id=$2 AND state='sending'`, account, target.ID)
		read(target.ID, "automatic")
	})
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
