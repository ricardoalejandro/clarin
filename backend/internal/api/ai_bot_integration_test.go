package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/aibot"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/pkg/config"
)

func TestAIBotHTTPAndWorkerPostgres(t *testing.T) {
	ctx := t.Context()
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(sql string, args ...any) { t.Helper(); _, err := pool.Exec(ctx, sql, args...); check(err) }
	account, admin, deviceID := uuid.New(), uuid.New(), uuid.New()
	peer, line, channel := "51900000006", "51900000007", "80000000067"
	provider := domain.DeviceProviderWhatsAppCloudAPI
	const metaToken = "synthetic-meta-token"
	key := "sk-" + strings.Repeat("z", 32)
	app := fiber.New()
	sends := 0
	uncertain, rejected := false, false
	s := &Server{app: app, repos: repository.NewRepositories(pool),
		cfg: &config.Config{WhatsAppCloudAppID: "123", WhatsAppCloudAppSecret: "synthetic", WhatsAppCloudGraphBaseURL: "https://graph.facebook.com", WhatsAppCloudGraphVersion: "v23.0",
			WhatsAppCloudTokenEncryptionKey: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x33}, 32))},
		cloudHTTP: &http.Client{Transport: providerTestTransport(func(req *http.Request) (*http.Response, error) {
			sends++
			var payload struct {
				To, Type string
				Text     struct{ Body string }
			}
			if req.Method != "POST" || req.URL.Host != "graph.facebook.com" || req.URL.Path != "/v23.0/"+channel+"/messages" || req.Header.Get("Authorization") != "Bearer "+metaToken ||
				json.NewDecoder(req.Body).Decode(&payload) != nil || payload.To != peer || payload.Type != "text" || payload.Text.Body != "De 9 a 18." {
				t.Error("unexpected Cloud envelope or destination")
			}
			if uncertain {
				return nil, fmt.Errorf("synthetic timeout")
			}
			if rejected {
				return &http.Response{StatusCode: http.StatusBadRequest, Header: make(http.Header),
					Body: io.NopCloser(strings.NewReader(`{"error":{"message":"refused","code":131047}}`))}, nil
			}
			response := fmt.Sprintf(`{"contacts":[{"wa_id":%q}],"messages":[{"id":%q}]}`, peer, uuid.NewString())
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(response))}, nil
		})},
	}
	cipher, err := s.cloudTokenCipher()
	check(err)
	encrypted, err := cipher.Seal(metaToken, cloudCredentialAAD(account, deviceID))
	check(err)
	exec("INSERT INTO accounts(id,name) VALUES($1,'Bots HTTP fixture')", account)
	defer exec("DELETE FROM accounts WHERE id=$1", account)
	exec(`INSERT INTO users(id,account_id,username,email,password_hash,is_active) VALUES ($1,$2,$3,$4,'fixture',true)`,
		admin, account, admin.String(), admin.String()+"@example.invalid")
	exec("INSERT INTO user_accounts(user_id,account_id,role) VALUES ($1,$2,'agent')", admin, account)
	exec(`INSERT INTO devices(id,account_id,name,provider,status,receive_messages,phone,jid,api_sending_enabled,phone_number_id,waba_id,api_webhook_status)
  VALUES ($1,$2,'Cloud fixture','whatsapp_cloud_api','connected',true,$3,$4,true,$5,'80000000068','subscribed')`, deviceID, account, line, line+"@s.whatsapp.net", channel)
	exec("INSERT INTO whatsapp_cloud_credentials(account_id,device_id,access_token_encrypted) VALUES ($1,$2,$3)", account, deviceID, encrypted)
	claims := &service.JWTClaims{UserID: admin, AccountID: account, Role: "admin", IsSuperAdmin: true, Permissions: []string{domain.PermBots, domain.PermChats}}
	protected := app.Group("/api", func(c *fiber.Ctx) error {
		c.Locals("user_id", admin)
		c.Locals("account_id", account)
		c.Locals("claims", claims)
		return c.Next()
	})
	trials := 0
	designs := 0
	profile := domain.AIBotProfile{Name: "Luna", Model: "gpt-6.2-sol", Tone: "friendly", Personality: "Directa", Topics: "Horarios", Boundaries: "No confirmar citas", Knowledge: "9 a 18"}
	profile.Instructions = []domain.AIBotInstruction{
		{ID: uuid.NewString(), Text: "Escribe la hora en formato de 24 horas."},
		{ID: uuid.NewString(), Text: "Incluye un saludo.", Disabled: true},
	}
	s.registerAIBotProvider(protected, func(_ context.Context, secret string, p domain.AIBotProfile, q string, h []domain.AIBotTurn) (domain.AIBotReply, error) {
		trials++
		if secret != key || !p.Equal(profile) {
			t.Error("trial input changed")
		}
		if q == "Sí, por favor" {
			if len(h) != 1 || h[0].Answer != "¿Quieres hablar con el equipo?" {
				t.Error("missing previous offer in trial context")
			}
			return domain.AIBotReply{Handoff: true}, nil
		}
		if q != "¿En qué horario atienden?" || len(h) != 0 {
			t.Error("trial question changed")
		}
		if trials == 1 {
			return domain.AIBotReply{}, aibot.ErrKey
		}
		return domain.AIBotReply{Text: "De 9 a 18."}, nil
	}, func(_ context.Context, secret string, p domain.AIBotProfile, q string, h []domain.AIBotTurn) (aibot.Design, error) {
		designs++
		if secret != key || p.Model != "gpt-6.1-terra" || q != "Atiende consultas de horarios." || len(h) != 1 ||
			!slices.Equal(p.Instructions, profile.Instructions) {
			t.Error("unexpected configuration input")
			return aibot.Design{}, aibot.ErrUnsafe
		}
		p.Name = "Luz"
		p.Topics = "Horarios de atención"
		p.Instructions[1].Text = "Incluye un saludo inicial."
		p.Instructions = append(p.Instructions, domain.AIBotInstruction{ID: uuid.NewString(), Text: "Escribe frases cortas."})
		return aibot.Design{Message: "¿Qué horario quieres comunicar?", Profile: p}, nil
	})
	type body = map[string]any
	request := func(method, path string, in any, expected int, csrf bool) []byte {
		t.Helper()
		encoded, err := json.Marshal(in)
		check(err)
		req := httptest.NewRequest(method, "/api/ai-bots"+path, bytes.NewReader(encoded))
		req.Header.Set("Content-Type", "application/json")
		if csrf {
			req.Header.Set("X-Requested-With", "Clarin-Bots-"+account.String()+"-"+admin.String())
		}
		response, err := app.Test(req, 10000)
		check(err)
		defer response.Body.Close()
		raw, err := io.ReadAll(response.Body)
		check(err)
		if bytes.Contains(raw, []byte(key)) || bytes.Contains(raw, []byte(metaToken)) || response.Header.Get("Cache-Control") != "no-store" {
			t.Fatal("secret exposure or missing cache policy")
		}
		if expected != response.StatusCode {
			t.Fatalf("%s %s status=%d, want %d", method, path, response.StatusCode, expected)
		}
		return raw
	}
	request("GET", "", nil, 403, true)
	exec("UPDATE user_accounts SET role='admin' WHERE user_id=$1 AND account_id=$2", admin, account)
	claims.IsSuperAdmin = false
	request("GET", "", nil, 403, false)
	request("GET", "", nil, 200, true)
	setKey := body{"key_revision": 0, "key": key, "confirmed": true}
	request("PUT", "/openai", setKey, 403, false)
	request("PUT", "/openai", body{"key_revision": 0, "key": key, "confirmed": false}, 400, true)
	request("PUT", "/openai", setKey, 200, true)
	request("PUT", "/openai", setKey, 409, true)
	var sealed []byte
	check(pool.QueryRow(ctx, "SELECT ciphertext FROM ai_bot_credentials WHERE account_id=$1", account).Scan(&sealed))
	if bytes.Contains(sealed, []byte(key)) {
		t.Fatal("plaintext persisted")
	}
	for _, scope := range [][]byte{aiKeyAAD(uuid.New()), cloudCredentialAAD(account, deviceID)} {
		if _, err = cipher.Open(sealed, scope); err == nil {
			t.Fatal("accepted other credential scope")
		}
	}
	bad := profile
	bad.Knowledge = key
	request("POST", "", body{"profile": bad}, 400, true)
	bad = profile.Clone()
	bad.Instructions[1].Text = key
	request("POST", "", body{"profile": bad}, 400, true)
	request("POST", "/design", body{"profile": bad, "key_revision": 1, "question": "Organiza las instrucciones."}, 400, true)
	var created struct {
		ID uuid.UUID `json:"bot_id"`
	}
	check(json.Unmarshal(request("POST", "", body{"profile": profile, "revision": 0}, 200, true), &created))
	if created.ID == uuid.Nil {
		t.Fatal("missing bot")
	}
	path := "/" + created.ID.String()
	settings := domain.AIBotActivation{DeviceID: deviceID, Provider: provider, Phone: line, Audience: "pilot", PilotPhones: []string{peer}, DailyLimit: 10, Confirmed: true}
	activate := body{"revision": 1, "key_revision": 1, "settings": settings}
	trial := body{"revision": 1, "key_revision": 1, "question": "Quiero hablar con una persona"}
	request("POST", path+"/test", trial, 200, true)
	if trials != 0 {
		t.Fatal("local handoff called provider")
	}
	request("POST", path+"/activate", activate, 409, true)
	setup := body{"key_revision": 1, "profile": body{"tone": "friendly", "model": "gpt-6.1-terra", "instructions": profile.Instructions},
		"question": "Atiende consultas de horarios.", "history": []domain.AIBotTurn{{Question: "Ayúdame", Answer: "¿A qué se dedica?"}}}
	request("POST", "/design", setup, 403, false)
	setup["key_revision"] = 2
	request("POST", "/design", setup, 409, true)
	setup["key_revision"] = 1
	setup["settings"] = settings
	request("POST", "/design", setup, 400, true)
	delete(setup, "settings")
	setup["question"] = key
	request("POST", "/design", setup, 400, true)
	setup["question"] = "Atiende consultas de horarios."
	var proposed struct {
		Proposal aibot.Design `json:"proposal"`
	}
	check(json.Unmarshal(request("POST", "/design", setup, 200, true), &proposed))
	rows := proposed.Proposal.Profile.Instructions
	if designs != 1 || proposed.Proposal.Profile.Name != "Luz" || proposed.Proposal.Profile.Model != "gpt-6.1-terra" ||
		len(rows) != 3 || rows[0] != profile.Instructions[0] || rows[1].ID != profile.Instructions[1].ID || !rows[1].Disabled ||
		rows[1].Text != "Incluye un saludo inicial." || rows[2].Disabled || rows[2].Text != "Escribe frases cortas." {
		t.Fatal("designer suggested or spent outside its scope")
	}
	request("POST", path+"/activate", activate, 409, true)
	trial["question"] = "¿En qué horario atienden?"
	if !bytes.Contains(request("POST", path+"/test", trial, http.StatusFailedDependency, true), []byte(aibot.ErrKey.Error())) {
		t.Fatal("trial did not report the provider rejection")
	}
	request("POST", path+"/activate", activate, 409, true)
	// Accepting an offer can be a valid model decision without proving that
	// the assistant has answered a question. Only a reply unlocks activation.
	accept := body{"revision": 1, "key_revision": 1, "question": "Sí, por favor",
		"history": []domain.AIBotTurn{{Question: "¿Y los sábados?", Answer: "¿Quieres hablar con el equipo?"}}}
	var result struct {
		Reply domain.AIBotReply `json:"reply"`
		Local bool              `json:"local"`
	}
	check(json.Unmarshal(request("POST", path+"/test", accept, 200, true), &result))
	if !result.Reply.Handoff || result.Reply.Text != "" || result.Local {
		t.Fatal("expected a simulated provider handoff")
	}
	request("POST", path+"/activate", activate, 409, true)
	check(json.Unmarshal(request("POST", path+"/test", trial, 200, true), &result))
	if result.Reply.Handoff || result.Reply.Text != "De 9 a 18." || result.Local {
		t.Fatal("expected the verified hours in the trial chat")
	}
	settings.Confirmed = false
	activate["settings"] = settings
	request("POST", path+"/activate", activate, 400, true)
	settings.Confirmed = true
	activate["settings"] = settings
	exec("UPDATE devices SET api_webhook_status='subscription_error' WHERE id=$1", deviceID)
	request("POST", path+"/activate", activate, 409, true)
	exec("UPDATE devices SET api_webhook_status='receiving' WHERE id=$1", deviceID)
	request("POST", path+"/activate", activate, 200, true)
	exec("UPDATE devices SET name=$2 WHERE id=$1", deviceID, key)
	var overview struct {
		State repository.AIBotOverview `json:"state"`
	}
	check(json.Unmarshal(request("GET", "", nil, 200, true), &overview))
	if len(overview.State.Bots) != 1 || !overview.State.Bots[0].Profile.Equal(profile) || !overview.State.Bots[0].Tested || overview.State.Trials != 4 ||
		overview.State.Bots[0].Publication == nil || !overview.State.Bots[0].Publication.Ready {
		t.Fatal("unexpected state after activation")
	}
	exec("UPDATE ai_bot_publications SET activated_at=now()-interval '20 seconds' WHERE account_id=$1", account)
	device := &domain.Device{ID: deviceID, AccountID: account, ReceiveMessages: true}
	jid := peer + "@s.whatsapp.net"
	chat, err := s.repos.Chat.GetOrCreate(ctx, account, deviceID, jid, "Persona")
	check(err)
	enqueue := func(question string) *repository.AIRun {
		t.Helper()
		msg := &domain.Message{AccountID: account, DeviceID: &deviceID, ChatID: chat.ID, Provider: &provider, FromJID: &jid, MessageID: uuid.NewString(),
			Body: &question, MessageType: strPtr("text"), Status: strPtr("received"), Timestamp: time.Now()}
		check(s.repos.Message.Create(ctx, msg))
		check(s.repos.WhatsAppAPI.UpdateChatServiceWindow(ctx, chat.ID, provider, true, msg.Timestamp))
		var wire cloudWebhookMessage
		wire.ID, wire.From, wire.Type, wire.Timestamp = msg.MessageID, peer, "text", strconv.FormatInt(msg.Timestamp.Unix(), 10)
		wire.Text = &struct {
			Body string `json:"body"`
		}{Body: question}
		s.enqueueCloudAIBot(ctx, device, chat, msg, wire)
		wire.live = true
		for _, patch := range []string{`{"group_id":"group"}`, `{"history_context":{}}`, `{"context":{"forwarded":true}}`,
			`{"context":{"frequently_forwarded":true}}`, `{"edit":{}}`, `{"revoke":{}}`, `{"from":"cloud.test@bsuid"}`,
			`{"document":{}}`, `{"image":{}}`, `{"interactive":{}}`} {
			invalid := wire
			check(json.Unmarshal([]byte(patch), &invalid))
			s.enqueueCloudAIBot(ctx, device, chat, msg, invalid)
		}
		var n int
		check(pool.QueryRow(ctx, "SELECT count(*) FROM ai_bot_runs WHERE account_id=$1 AND incoming_id=$2", account, msg.ID).Scan(&n))
		if n != 0 {
			t.Fatal("non-live, forwarded, edited, group or BSUID input queued")
		}
		s.enqueueCloudAIBot(ctx, device, chat, msg, wire)
		s.enqueueCloudAIBot(ctx, device, chat, msg, wire)
		exec("UPDATE ai_bot_runs SET created_at=now()-interval '3 seconds' WHERE account_id=$1 AND incoming_id=$2", account, msg.ID)
		run, err := s.repos.Bot.ClaimAI(ctx)
		check(err)
		if run == nil || run.Account != account {
			t.Fatal("live Cloud message not queued")
		}
		more, err := s.repos.Bot.ClaimAI(ctx)
		check(err)
		if more != nil {
			t.Fatal("duplicate work claimed")
		}
		return run
	}
	permitted := true
	answered := 0
	conversations := path + "/conversations"
	publication := overview.State.Bots[0].Publication.ID
	list := func(expected string) repository.AIBotConversation {
		t.Helper()
		payload := request("POST", conversations, body{"publication_id": publication, "phone": peer}, 200, true)
		var result struct {
			Conversations []repository.AIBotConversation `json:"conversations"`
		}
		check(json.Unmarshal(payload, &result))
		if len(result.Conversations) != 1 || result.Conversations[0].ID != chat.ID ||
			result.Conversations[0].Phone != peer || result.Conversations[0].State != expected ||
			bytes.Contains(payload, []byte("De 9 a 18.")) || bytes.Contains(payload, []byte("Seguimiento")) {
			t.Fatalf("expected scoped conversation %s without any messages", expected)
		}
		return result.Conversations[0]
	}
	control := func(row repository.AIBotConversation, action string, status int) {
		t.Helper()
		request("POST", conversations+"/"+row.ID.String(), body{"publication_id": publication,
			"version": row.Version, "action": action, "confirmed": true}, status, true)
	}
	request("POST", conversations, body{"publication_id": publication}, 403, false)
	request("POST", conversations, body{"publication_id": publication, "phone": "1234"}, 400, true)
	exec("UPDATE contacts SET name=$3 WHERE account_id=$1 AND jid=$2", account, jid, key)
	worker := &aiWorker{repo: s.repos.Bot, cipher: cipher, ready: s.aiBotReady, send: s.sendAIText,
		allowed: func(context.Context, uuid.UUID) (bool, error) { return permitted, nil },
		respond: func(_ context.Context, secret string, p domain.AIBotProfile, q string, h []domain.AIBotTurn) (domain.AIBotReply, error) {
			answered++
			if secret != key || !p.Equal(profile) {
				t.Error("worker disclosed the wrong account or profile")
			}
			if q == "Suspender" {
				permitted = false
			}
			if q == "Tomar control" {
				if len(h) != 0 {
					t.Fatal("previous history crossed an explicit resume")
				}
				current := list("automatic")
				control(current, "takeover", 200)
				control(current, "resume", 409)
			}
			if q == "Solicitud cruzada" {
				check(s.noteAIBotManualSend(ctx, account, deviceID, chat.ID))
			}
			if q == "Seguimiento" && (len(h) != 1 || h[0].Question != "Hola" || h[0].Answer != "De 9 a 18.") {
				t.Error("history must include only the latest bot exchange")
			}
			return domain.AIBotReply{Text: "De 9 a 18."}, nil
		},
	}
	process := func(question, want string) {
		t.Helper()
		run := enqueue(question)
		worker.process(ctx, *run)
		var got string
		check(pool.QueryRow(ctx, "SELECT state FROM ai_bot_runs WHERE id=$1 AND account_id=$2", run.ID, account).Scan(&got))
		if got != want {
			t.Fatalf("worker state=%s, want %s", got, want)
		}
	}
	// No history worker runs here. A live correction acknowledged while
	// a question is queued must stop it before either provider is called.
	for _, kind := range []string{"edit", "revoke"} {
		run := enqueue("¿Abren el lunes?")
		var original string
		check(pool.QueryRow(ctx, `SELECT m.message_id FROM ai_bot_runs r JOIN messages m
			ON m.account_id=r.account_id AND m.id=r.incoming_id WHERE r.account_id=$1 AND r.id=$2`, account, run.ID).Scan(&original))
		correction := body{"original_message_id": original}
		if kind == "edit" {
			correction["message"] = body{"type": "text", "text": body{"body": "¿Y el martes?"}}
		}
		raw, err := json.Marshal(body{"id": uuid.NewString(), "from": peer, "timestamp": fmt.Sprint(time.Now().Unix() + 1), "type": kind, kind: correction})
		check(err)
		var m cloudWebhookMessage
		check(json.Unmarshal(raw, &m))
		change := cloudWebhookChange{Field: "messages", Value: cloudWebhookValue{
			Metadata: cloudWebhookMetadata{PhoneNumberID: channel}, Messages: []cloudWebhookMessage{m},
		}}
		check(s.processWhatsAppCloudWebhook(ctx, cloudWebhookPayload{Entry: []cloudWebhookEntry{{ID: "80000000068", Changes: []cloudWebhookChange{change}}}}))
		worker.process(ctx, *run)
		if answered != 0 || sends != 0 {
			t.Fatalf("bot processed a question after %s", kind)
		}
	}
	process("Hola", "sent")
	var sender domain.MessageSender
	check(pool.QueryRow(ctx, `SELECT sender FROM messages WHERE account_id=$1 AND chat_id=$2 AND is_from_me`, account, chat.ID).Scan(&sender))
	if sender.Origin != "ai_bot" || sender.Name != profile.Name || sender.UserID != nil {
		t.Fatal("wrong message attribution")
	}
	process("Seguimiento", "sent")
	// An auto-responder echo must stop before another paid request.
	process("De 9 a 18.", "handoff")
	if answered != 2 {
		t.Fatal("charged a reflected answer")
	}
	exec(`UPDATE ai_bot_runs SET created_at=now()-interval '25 hours' WHERE account_id=$1 AND state='handoff'`, account)
	process("¿Y el viernes?", "handoff")
	if answered != 3 || sends != 2 {
		t.Fatal("sent the same automatic answer a third time")
	}
	control(list("handoff"), "resume", 200)
	process("Tomar control", "skipped")
	process("En manos del equipo", "skipped")
	queued := enqueue("Esperando confirmación")
	control(list("paused"), "resume", 200)
	worker.process(ctx, *queued)
	if answered != 4 || sends != 2 {
		t.Fatal("resume processed a message received before the decision")
	}
	reimport := enqueue("Importado de nuevo")
	exec(`UPDATE messages m SET sender='{"origin":"history"}'::jsonb FROM ai_bot_runs r
		WHERE r.account_id=$1 AND r.id=$2 AND m.account_id=r.account_id AND m.id=r.incoming_id`, account, reimport.ID)
	worker.process(ctx, *reimport)
	process("Solicitud cruzada", "skipped")
	control(list("pending"), "resume", 409)
	control(list("pending"), "takeover", 409)
	exec(`UPDATE ai_bot_chat_controls SET manual_at=now()-interval '31 seconds',resumed_at=now()-interval '32 seconds' WHERE account_id=$1`, account)
	control(list("human"), "resume", 200)
	optoutID := uuid.NewString()
	optout := "STOP"
	stop := &domain.Message{AccountID: account, DeviceID: &deviceID, ChatID: chat.ID, Provider: &provider, FromJID: &jid,
		MessageID: optoutID, Body: &optout, MessageType: strPtr("text"), Status: strPtr("received"), Timestamp: time.Now()}
	check(s.repos.Message.Create(ctx, stop))
	s.repos.Bot.EnqueueAI(ctx, stop, provider, "")
	control(list("protected"), "resume", 409)
	control(list("protected"), "takeover", 409)
	exec(`UPDATE ai_bot_runs SET created_at=now()-interval '25 hours' WHERE account_id=$1 AND incoming_id=$2`, account, stop.ID)
	process("Suspender", "skipped")
	permitted = true
	rejected = true
	process("Rechazo explícito", "provider_error")
	list("automatic")
	if sends != 3 {
		t.Fatal("a definitive rejection must not be retried")
	}
	rejected = false
	uncertain = true
	process("Sin confirmación", "uncertain")
	process("Mensaje posterior", "skipped")
	control(list("protected"), "resume", 409)
	if answered != 8 || sends != 4 || trials != 3 {
		t.Fatalf("unexpected provider calls responses=%d WhatsApp=%d trials=%d", answered, sends, trials)
	}
	request("DELETE", "/openai", body{"key_revision": 1, "confirmed": true}, 200, true)
	exec("UPDATE users SET is_active=false WHERE id=$1", admin)
	request("GET", "", nil, 403, true)
}
