package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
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

// Disposable PostgreSQL and an in-process responder. No connected device,
// provider request, actual customer data or WhatsApp send is involved.
func TestAIAgentMemoryPostgres(t *testing.T) {
	ctx := t.Context()
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(sql string, args ...any) { t.Helper(); _, err := pool.Exec(ctx, sql, args...); check(err) }
	account, other, user, device, event, foreign := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	actor := repository.AIBotActor{Account: account, User: user}
	line, peer, otherPeer := "51900000000", "51900000001", "51900000002"
	epoch := "fake-" + uuid.NewString()
	exec(`INSERT INTO accounts(id,name) VALUES($1,'Memory fixture'),($2,'Other fixture')`, account, other)
	exec(`INSERT INTO users(id,account_id,username,email,password_hash,is_active) VALUES ($1,$2,$3,$4,'fixture',true)`, user, account, user.String(), user.String()+"@example.invalid")
	exec(`INSERT INTO user_accounts(account_id,user_id,role) VALUES ($1,$2,'admin')`, account, user)
	exec(`INSERT INTO devices(account_id,id,provider,status,receive_messages,phone,jid)
        VALUES ($1,$2,'whatsapp_web','connected',true,$3,$4)`, account, device, line, line+"@s.whatsapp.net")
	exec(`INSERT INTO events(account_id,id,name,description,event_date,location,status) VALUES
        ($1,$2,'Taller Aurora','private note',now()+interval '2 days','Sala A','active'),
        ($1,gen_random_uuid(),'Test cancelled','x',now()+interval '2 days','','cancelled'),
        ($1,gen_random_uuid(),'Test past','x',now()-interval '2 days','','active'),
        ($1,gen_random_uuid(),'Test private','x',NULL,'','active'),
        ($3,$4,'Test foreign','x',now()+interval '1 day','Other','active')`, account, event, other, foreign)
	repos := repository.NewRepositories(pool)
	bots := repos.Bot
	_, err := repos.Chat.BindWhatsAppOwner(ctx, account, device, line+"@s.whatsapp.net", "9000000000001@lid", epoch)
	check(err)
	app := fiber.New()
	s := &Server{app: app, repos: repos, cfg: &config.Config{WhatsAppCloudTokenEncryptionKey: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x33}, 32))}}
	group := app.Group("/api", func(c *fiber.Ctx) error {
		c.Locals("user_id", user)
		c.Locals("account_id", account)
		c.Locals("claims", &service.JWTClaims{UserID: user, AccountID: account, Role: "admin"})
		return c.Next()
	})
	var modelHistory, modelSummary int
	s.registerAIBotProvider(group, func(_ context.Context, _ string, p domain.AIBotProfile, _ string, h []domain.AIBotTurn) (domain.AIBotReply, error) {
		if !strings.Contains(p.RuntimeKnowledge, "Taller Aurora") || strings.Contains(p.RuntimeKnowledge, "private note") ||
			strings.Contains(p.RuntimeKnowledge, event.String()) || p.RuntimePreferences != "" {
			t.Error("unexpected trial knowledge or customer preferences")
		}
		modelHistory, modelSummary = len(h), len(p.RuntimeConversation.Summary)
		return domain.AIBotReply{Text: "Sí."}, nil
	}, nil)
	type body = map[string]any
	call := func(method, path string, data any, expected int) []byte {
		t.Helper()
		raw, err := json.Marshal(data)
		check(err)
		req := httptest.NewRequest(method, "/api/ai-bots"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Requested-With", "Clarin-Bots-"+account.String()+"-"+user.String())
		res, err := app.Test(req, 10000)
		check(err)
		defer res.Body.Close()
		dataRaw, err := io.ReadAll(res.Body)
		check(err)
		if res.StatusCode != expected || res.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("route %s: got %d want %d", path, res.StatusCode, expected)
		}
		return dataRaw
	}
	request := func(path string, data any, expected int) []byte {
		t.Helper()
		return call("POST", path, data, expected)
	}
	choices := request("/events", body{"search": "T"}, 200)
	if !bytes.Contains(choices, []byte("Taller Aurora")) || bytes.Contains(choices, []byte("private note")) || bytes.Contains(choices, []byte("Test ")) {
		t.Fatal("event selector exposed private or expired details")
	}
	request("/events", body{"search": "Aurora", "ids": []uuid.UUID{event}}, 400)
	if bytes.Contains(request("/events", body{"ids": []uuid.UUID{foreign}}, 200), []byte("foreign")) {
		t.Fatal("event picker crossed accounts")
	}
	cipher, err := s.cloudTokenCipher()
	check(err)
	encrypted, err := cipher.Seal("sk-"+strings.Repeat("z", 32), aiKeyAAD(account))
	check(err)
	check(bots.ReplaceAIKey(ctx, actor, 0, encrypted))
	p := domain.AIBotProfile{Name: "Demo", Tone: "friendly", Personality: "Breve", Topics: "Eventos", Boundaries: "No cobrar", Knowledge: "Talleres", MemoryEnabled: true, EventIDs: []string{foreign.String()}}
	if _, err := bots.SaveAIProfile(ctx, actor, repository.AIBotChange{}, p); !errors.Is(err, repository.ErrAIBotConflict) {
		t.Fatal("foreign event accepted")
	}
	p.EventIDs = []string{event.String()}
	bot, err := bots.SaveAIProfile(ctx, actor, repository.AIBotChange{}, p)
	check(err)
	trial := body{"question": "Prefiero el español", "revision": 1, "key_revision": 1, "history": []domain.AIBotTurn{{Question: "Fechas anteriores", Answer: "Ayer"}}}
	trialVersion := func() string {
		var out struct {
			Version string `json:"knowledge_version"`
		}
		check(json.Unmarshal(request("/"+bot.String()+"/test", trial, 200), &out))
		if len(out.Version) != 64 {
			t.Fatal("missing knowledge stamp")
		}
		return out.Version
	}
	v := trialVersion()
	if modelHistory != 0 {
		t.Fatal("trial received unknown history")
	}
	trial["knowledge_version"] = v
	if trialVersion() != v || modelHistory != 1 {
		t.Fatal("trial discarded valid continuity")
	}
	// This is a single private test with a long client-supplied history,
	// independent of the live profile and of the three-turn editor.
	exec(`UPDATE ai_bot_credentials SET private_minute_limit=10 WHERE account_id=$1`, account)
	transcript := make([]domain.AIBotTurn, 30)
	for i := range transcript {
		transcript[i] = domain.AIBotTurn{Question: fmt.Sprintf("Taller de cerámica %d", i), Answer: "Sí."}
	}
	transcript[29].Answer = strings.Repeat("a", domain.AIBotMaxReply)
	trial["history"] = make([]domain.AIBotTurn, domain.AIMaxContextRows+1)
	request("/"+bot.String()+"/test", trial, 400)
	trial["history"] = []domain.AIBotTurn{{Question: "Texto", Answer: strings.Repeat("a", domain.AIBotMaxReply+1)}}
	request("/"+bot.String()+"/test", trial, 400)
	trial["history"] = []domain.AIBotTurn{{Day: "2000-01-01", Question: "Texto", Answer: "Ok"}}
	request("/"+bot.String()+"/test", trial, 400)
	trial["history"] = transcript
	if trialVersion() != v || modelHistory != 30 || modelSummary != 0 {
		t.Fatalf("private conversation partition: %d + %d", modelHistory, modelSummary)
	}
	exec(`UPDATE events SET location='Sala B' WHERE account_id=$1 AND id=$2`, account, event)
	if trialVersion() == v || modelHistory != 0 || modelSummary != 0 {
		t.Fatal("trial received expired history")
	}

	snapshot, err := bots.AIOverview(ctx, actor)
	check(err)
	qr := snapshot.Lines[0]
	settings := domain.AIBotActivation{DeviceID: device, Provider: qr.Provider, Phone: line, Audience: "pilot", PilotPhones: []string{peer, otherPeer}, DailyLimit: 25, Confirmed: true}
	change := repository.AIBotChange{ID: bot, Revision: 1, KeyRevision: 1}
	check(bots.ActivateAI(ctx, actor, change, settings, qr))
	snapshot, err = bots.AIOverview(ctx, actor)
	check(err)
	pub := snapshot.Bots[0].Publication.ID
	exec(`UPDATE ai_bot_publications SET activated_at=now()-interval '20 seconds' WHERE account_id=$1`, account)
	chat, err := repos.Chat.GetOrCreate(ctx, account, device, peer+"@s.whatsapp.net", "Fixture")
	check(err)
	sibling, err := repos.Chat.GetOrCreate(ctx, account, device, otherPeer+"@s.whatsapp.net", "Other")
	check(err)
	path := func(id uuid.UUID) string { return "/" + bot.String() + "/conversations/" + id.String() + "/memory" }
	read := func(id uuid.UUID, cmd body) repository.AIAgentMemory {
		t.Helper()
		var out struct {
			Memory repository.AIAgentMemory `json:"memory"`
			Chat   uuid.UUID                `json:"chat_id"`
		}
		check(json.Unmarshal(request(path(id), cmd, 200), &out))
		if !out.Memory.Enabled || out.Chat != id || len(out.Memory.Version) != 64 || out.Memory.Turns == nil || out.Memory.Events == nil {
			t.Fatal("incorrect memory response")
		}
		return out.Memory
	}
	view := body{"action": "view", "publication_id": pub}
	if m := read(chat.ID, view); m.Preferences.Language != "" || len(m.Events) != 1 {
		t.Fatal("trial mutated customer memory")
	}
	request(path(chat.ID), body{"action": "view", "publication_id": uuid.New()}, 409)
	request(path(chat.ID), body{"action": "forget", "publication_id": pub}, 400)
	request(path(uuid.New()), view, 409)

	kind, provider, jid := "text", qr.Provider, peer+"@s.whatsapp.net"
	reserve := func(question string) *repository.AIDelivery {
		t.Helper()
		status := "received"
		msg := &domain.Message{AccountID: account, ChatID: chat.ID, DeviceID: &device, MessageID: uuid.NewString(),
			FromJID: &jid, Body: &question, Provider: &provider, MessageType: &kind, Status: &status, Timestamp: time.Now(),
			Forwarding: domain.MessageForwarding{State: domain.ForwardingNotForwarded}}
		ingress := repository.WithCompanionSession(ctx, epoch)
		check(repos.Message.Create(ingress, msg))
		bots.EnqueueAI(ingress, msg, provider, epoch)
		exec(`UPDATE ai_bot_runs SET created_at=now()-interval '3 seconds' WHERE account_id=$1 AND incoming_id=$2`, account, msg.ID)
		run, err := bots.ClaimAI(ctx)
		check(err)
		if run == nil {
			t.Fatal("no run")
		}
		job, err := bots.ReserveAI(ctx, *run)
		check(err)
		return job
	}
	job := reserve("Prefiero respuestas breves\nMe interesa Taller Aurora")
	if !strings.Contains(job.Profile.RuntimeKnowledge, "Sala B") || strings.Contains(job.Profile.RuntimePreferences, event.String()) || !strings.Contains(job.Profile.RuntimePreferences, "brief") {
		t.Fatal("incorrect live context")
	}
	if m := read(chat.ID, view); m.Source != "" {
		t.Fatal("saved a preference before authorization")
	}
	check(bots.BeginAISend(ctx, job))
	status, answer := "sent", "De acuerdo"
	msg := &domain.Message{AccountID: account, ChatID: chat.ID, DeviceID: &device, MessageID: uuid.NewString(),
		Body: &answer, Provider: &provider, MessageType: &kind, Status: &status, IsFromMe: true, Timestamp: time.Now(),
		Sender: &domain.MessageSender{Origin: "ai_bot"}}
	sendCtx := domain.WithMessageSendContext(ctx, domain.MessageSendContext{AccountID: account, ChatID: chat.ID,
		Sender: domain.MessageSender{Origin: "ai_bot", Name: p.Name}, BeforeProviderSend: func(context.Context) error { return nil }})
	check(repos.Message.Create(sendCtx, msg))
	check(bots.FinishAI(ctx, job.Run, "sent", &msg.ID))
	m := read(chat.ID, view)
	if m.Preferences.Detail != "brief" || m.Preferences.EventID != event.String() || m.Source != "customer" || len(m.Turns) != 1 || m.Turns[0].Answer != answer || m.ExpiresAt == nil {
		t.Fatal("missing verified preferences or history")
	}
	if m.UpdatedAt == nil || m.ExpiresAt.Sub(*m.UpdatedAt) != 168*time.Hour {
		t.Fatal("new explicit preferences must expire seven days after the update")
	}
	if foreign := read(sibling.ID, view); foreign.Source != "" || len(foreign.Turns) > 0 {
		t.Fatal("memory leaked to sibling chat")
	}
	save := body{"action": "save", "confirmed": true, "version": m.Version, "publication_id": pub, "preferences": body{"event_id": foreign.String()}}
	request(path(chat.ID), save, 409)
	save["preferences"] = body{"detail": "arbitrary text"}
	request(path(chat.ID), save, 409)
	save["preferences"] = body{"day": "monday", "tone": "formal"}
	request(path(sibling.ID), save, 409)
	m = read(chat.ID, save)
	if m.Source != "team" || m.Preferences.Day != "monday" || m.Preferences.Detail != "" {
		t.Fatal("failed administrative edit")
	}
	request(path(chat.ID), save, 409)
	stale := reserve("¿Dónde nos vemos?")
	if !strings.Contains(stale.Profile.RuntimePreferences, "monday") || len(stale.History) != 1 {
		t.Fatal("lost approved history")
	}
	exec(`UPDATE events SET status='cancelled' WHERE id=$1 AND account_id=$2`, event, account)
	if err = bots.BeginAISend(ctx, stale); !errors.Is(err, repository.ErrAIBotConflict) {
		t.Fatal("stale event escaped")
	}
	check(bots.FinishAI(ctx, stale.Run, "skipped", nil))
	m = read(chat.ID, view)
	if len(m.Events) != 0 || len(m.Turns) != 0 {
		t.Fatal("cancelled event or stale history reentered context")
	}
	current := reserve("¿Qué actividades hay?")
	if strings.Contains(current.Profile.RuntimeKnowledge, "Taller Aurora") || len(current.History) > 0 {
		t.Fatal("cancelled event remained in live context")
	}
	m = read(chat.ID, view)
	expiry := m.ExpiresAt
	m = read(chat.ID, body{"action": "clear_context", "confirmed": true, "version": m.Version, "publication_id": pub})
	if len(m.Turns) != 0 || m.Preferences.Day != "monday" || m.ExpiresAt == nil || !m.ExpiresAt.Equal(*expiry) {
		t.Fatal("reset changed preferences or renewed expiry")
	}
	if err = bots.BeginAISend(ctx, current); !errors.Is(err, repository.ErrAIBotConflict) {
		t.Fatal("forgotten context escaped")
	}
	check(bots.FinishAI(ctx, current.Run, "skipped", nil))
	controls, err := bots.AIConversations(ctx, actor, bot, pub, peer)
	check(err)
	check(bots.ControlAIConversation(ctx, actor, bot, pub, chat.ID, controls[0].Version, true))
	m = read(chat.ID, view)
	m = read(chat.ID, body{"action": "forget", "confirmed": true, "version": m.Version, "publication_id": pub})
	if m.Source != "" || m.Preferences != (repository.AIAgentPreferences{}) || len(m.Turns) != 0 || m.ExpiresAt != nil {
		t.Fatal("forget incomplete")
	}
	controls, err = bots.AIConversations(ctx, actor, bot, pub, peer)
	check(err)
	if controls[0].State != "paused" {
		t.Fatal("forget resumed the agent")
	}
	var intact bool
	check(pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM messages WHERE account_id=$1 AND chat_id=$2 AND id=$3 AND body=$4)`, account, chat.ID, msg.ID, answer).Scan(&intact))
	if !intact {
		t.Fatal("forget removed a chat message")
	}
	exec(`UPDATE ai_agent_memory SET context_after=now()-interval '2 hours',expires_at=now()-interval '1 hour' WHERE account_id=$1`, account)
	check(bots.SweepAI(ctx))
	check(pool.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM ai_agent_memory WHERE account_id=$1)`, account).Scan(&intact))
	if !intact {
		t.Fatal("expired memory was not purged")
	}

	// Two consoles editing the same snapshot must not overwrite each other.
	base := read(sibling.ID, view)
	replies := make(chan error, 2)
	for _, lang := range []string{"es", "pt"} {
		go func(language string) {
			_, err := bots.AIAgentMemory(ctx, actor, bot, sibling.ID, repository.AIMemoryCommand{
				PublicationID: pub, Action: "save", Version: base.Version, Confirmed: true,
				Preferences: &repository.AIAgentPreferences{Language: language}})
			replies <- err
		}(lang)
	}
	one, two := <-replies, <-replies
	if !((one == nil && errors.Is(two, repository.ErrAIBotControl)) || (two == nil && errors.Is(one, repository.ErrAIBotControl))) {
		t.Fatalf("simultaneous writes: %v and %v", one, two)
	}
	exec(`UPDATE ai_agent_memory SET updated_at=now()-interval '31 days',expires_at=now()-interval '1 day' WHERE account_id=$1`, account)
	expired := read(sibling.ID, view)
	if expired.Source != "" || expired.Preferences.Language != "" {
		t.Fatal("expired preference visible before sweep")
	}
	save["version"] = expired.Version
	read(sibling.ID, save)

	// A browser still running the preceding release omits memory_enabled.
	// Its ordinary edit must not disable or delete memory. Publishing with an
	// explicit off switch, on the other hand, removes preferences immediately.
	legacy := body{"name": "Renamed", "tone": p.Tone, "personality": p.Personality, "topics": p.Topics, "boundaries": p.Boundaries, "knowledge": p.Knowledge}
	publish := func(draft body, wantEnabled bool) {
		t.Helper()
		call("PUT", "/"+bot.String(), body{"revision": change.Revision, "profile": draft}, 200)
		change.Revision++
		change.PublicationID = &pub
		trial, err := bots.ReserveAITrial(ctx, actor, change)
		check(err)
		if trial.Profile.MemoryEnabled != wantEnabled || trial.Profile.Name != "Renamed" || len(trial.Profile.EventIDs) != 1 {
			t.Fatal("legacy profile update dropped fields or ignored explicit opt-out")
		}
		check(bots.CompleteAITrial(ctx, actor, change, trial.Run, domain.AIBotReply{Text: "Ok"}, nil))
		check(bots.ActivateAI(ctx, actor, change, settings, qr))
		request(path(sibling.ID), view, 409)
		next, err := bots.AIOverview(ctx, actor)
		check(err)
		pub = next.Bots[0].Publication.ID
		view["publication_id"] = pub
	}
	publish(legacy, true)
	if got := read(sibling.ID, view); got.Preferences.Day != "monday" {
		t.Fatal("lost preferences after republishing on same verified line")
	}
	// Existing records may still carry a 30-day expiry from before the
	// change. Never wait for the next sweep to stop using those preferences.
	exec(`UPDATE ai_agent_memory SET updated_at=now()-interval '8 days', expires_at=now()+interval '1 day' WHERE account_id=$1 AND source<>''`, account)
	if got := read(sibling.ID, view); got.Source != "" || got.ExpiresAt != nil || got.Preferences.Day != "" {
		t.Fatal("stale legacy preference used past day seven")
	}
	check(bots.SweepAI(ctx))
	check(pool.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM ai_agent_memory WHERE account_id=$1 AND source<>'')`, account).Scan(&intact))
	if !intact {
		t.Fatal("expired legacy preferences retained")
	}
	legacy["memory_enabled"] = false
	publish(legacy, false)
	check(pool.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM ai_agent_memory WHERE account_id=$1)`, account).Scan(&intact))
	if !intact {
		t.Fatal("disabled publication retained preferences")
	}
}
