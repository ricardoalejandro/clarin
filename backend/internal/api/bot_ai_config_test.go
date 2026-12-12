package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
)

func TestBotAIConfigValidation(t *testing.T) {
	config := botAIConfig{Name: " Ana ", Tone: "formal", Timezone: "America/Lima", FollowupStart: 10, FollowupEnd: 20}
	if msg := config.validate(); msg != "" || config.Name != "Ana" {
		t.Fatalf("valid draft: %s", msg)
	}
	for _, mutate := range []func(*botAIConfig){
		func(b *botAIConfig) { b.Name = "   " },
		func(b *botAIConfig) { b.DeviceIDs = []uuid.UUID{uuid.Nil} },
		func(b *botAIConfig) { id := uuid.New(); b.DeviceIDs = []uuid.UUID{id, id} },
		func(b *botAIConfig) { id := uuid.New(); b.KnowledgeIDs = []uuid.UUID{id, id} },
		func(b *botAIConfig) {
			for range 51 {
				b.KnowledgeIDs = append(b.KnowledgeIDs, uuid.New())
			}
		},
		func(b *botAIConfig) { b.Personality.Emoji = "other" },
		func(b *botAIConfig) { b.FollowupMinutes = 20 },
		func(b *botAIConfig) { b.FollowupStart = 22 },
		func(b *botAIConfig) { b.Tone = "other" },
		func(b *botAIConfig) { b.Timezone = "unknown" },
		func(b *botAIConfig) { id := uuid.New(); b.Events = []botAIEventLink{{id, true}, {id, false}} },
	} {
		bad := config
		mutate(&bad)
		if bad.validate() == "" {
			t.Fatal("invalid draft accepted")
		}
	}
}

func TestBotAIConfigPostgres(t *testing.T) {
	db := forwardingAPIPool(t)
	ctx := context.Background()
	account, other, device, event, hidden := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO accounts(id,name) VALUES ($1,'QA'),($2,'QA other')", account, other)
	t.Cleanup(func() { exec("DELETE FROM accounts WHERE id IN ($1,$2)", account, other) })
	secondLine, cloud, foreignLine := uuid.New(), uuid.New(), uuid.New()
	article, foreignArticle := uuid.New(), uuid.New()
	exec(`INSERT INTO devices(account_id,id,name,status,provider) VALUES
	  ($1,$2,'QA','connected','whatsapp_web'),($1,$3,'QA2','connected','whatsapp_web'),
	  ($1,$4,'Cloud','connected','whatsapp_cloud_api'),($5,$6,'Other','connected','whatsapp_web')`, account, device, secondLine, cloud, other, foreignLine)
	exec(`INSERT INTO bot_ai_articles(account_id,id,title,content) VALUES
	  ($1,$2,'Guía','Información'), ($3,$4,'Otra guía','Privada')`, account, article, other, foreignArticle)
	exec("INSERT INTO events(account_id,id,name) VALUES ($1,$2,'Conferencia'),($3,$4,'Otra cuenta')", account, event, other, hidden)
	s := &Server{repos: repository.NewRepositories(db)}
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error { c.Locals("account_id", account); return c.Next() })
	app.Get("/ai", s.handleListAIBots)
	app.Post("/ai", s.handleSaveAIBot)
	app.Put("/ai/:id", s.handleSaveAIBot)
	app.Get("/ai/events", s.handleAIEventPicker)
	app.Post("/ai/:id/state", s.handleAIBotState)
	var expectedOwner string
	send := func(method, path string, payload any, status int) botAIConfig {
		t.Helper()
		body, _ := json.Marshal(payload)
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out struct {
			Bot    botAIConfig
			Bots   []botAIConfig
			Events []botAIEventChoice
			Lines  []botAILine
			Error  string
		}
		if err = json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != status {
			t.Fatalf("%s %d want %d: %s %v", path, resp.StatusCode, status, out.Error, err)
		}
		if method == "GET" && path == "/ai" {
			if out.Bots == nil || len(out.Lines) != 2 {
				t.Fatal("unusable listing or wrong provider")
			}
			for _, line := range out.Lines {
				if !line.Ready || line.BotID != expectedOwner || line.Provider != "whatsapp_web" {
					t.Fatalf("wrong line owner %v", line)
				}
			}
		}
		if method == "GET" && path == "/ai/events" && (len(out.Events) != 1 || out.Events[0].ID != event || out.Events[0].Enabled) {
			t.Fatal("incorrect picker visibility")
		}
		return out.Bot
	}
	send("GET", "/ai", nil, 200)
	send("GET", "/ai/events", nil, 200)
	b := botAIConfig{AccountID: account, Name: "Atención", Tone: "cercano", Enabled: true, Timezone: "UTC", FollowupEnd: 24, Events: []botAIEventLink{{event, true}}}
	b = send("POST", "/ai", b, 200)
	if b.ID == uuid.Nil || b.Enabled || b.DeviceID != uuid.Nil || b.DeviceIDs == nil || b.KnowledgeIDs == nil || len(b.Events) != 1 {
		t.Fatal("draft must stay paused")
	}
	url := "/ai/" + b.ID.String()
	b.DeviceIDs = []uuid.UUID{device, secondLine}
	b.KnowledgeIDs = []uuid.UUID{article}
	b.Personality = botAIPersonality{Avatar: "sun", Length: "short", Emoji: "few", Topics: " horarios ", History: true}
	for _, unavailable := range []uuid.UUID{foreignLine, cloud} {
		bad := b
		bad.DeviceIDs = []uuid.UUID{device, unavailable}
		send("PUT", url, bad, 400)
	}
	bad := b
	bad.KnowledgeIDs = []uuid.UUID{foreignArticle}
	send("PUT", url, bad, 400)
	bad = b
	bad.Events = []botAIEventLink{{hidden, true}}
	send("PUT", url, bad, 400)
	unchanged, err := s.getBotAIConfig(ctx, account, b.ID)
	if err != nil || unchanged.DeviceID != uuid.Nil || len(unchanged.Events) != 1 || unchanged.Events[0].EventID != event {
		t.Fatal("failed grants must roll back settings and grants together")
	}
	saved := send("PUT", url, b, 200)
	if !slices.Equal(saved.DeviceIDs, b.DeviceIDs) || !slices.Equal(saved.KnowledgeIDs, b.KnowledgeIDs) ||
		saved.DeviceID != device || saved.Personality.Topics != "horarios" || saved.Personality.Avatar != "sun" || !saved.Personality.History {
		t.Fatalf("lost line, knowledge or personality: %+v", saved)
	}
	expectedOwner = b.ID.String()
	send("GET", "/ai", nil, 200)
	clone := b
	clone.DeviceIDs = []uuid.UUID{secondLine}
	send("POST", "/ai", clone, 409)
	send("PUT", url, b, 409)
	state := func(b botAIConfig, on bool) fiber.Map { return fiber.Map{"enabled": on, "updated_at": b.UpdatedAt} }
	send("POST", url+"/state", state(saved, true), 409)
	botAITestCipher(t)
	cipher, err := botAICipher()
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := cipher.Seal(botAITestKey(), botAIKeyScope(account))
	if err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO bot_ai_providers(account_id,encrypted_key,model,enabled,monthly_token_limit) VALUES ($1,$2,$3,true,500000)", account, sealed, botAIDefaultModel)
	exec("UPDATE devices SET receive_messages=false WHERE account_id=$1 AND id=$2", account, secondLine)
	send("POST", url+"/state", state(saved, true), 409)
	exec("UPDATE devices SET receive_messages=true WHERE account_id=$1 AND id=$2", account, secondLine)
	active := send("POST", url+"/state", state(saved, true), 200)
	if !active.Enabled {
		t.Fatal("activation failed")
	}
	for _, line := range b.DeviceIDs {
		found, e := s.getActiveBotAIConfig(ctx, account, line)
		if e != nil || found.ID != b.ID || !found.hasDevice(line) {
			t.Fatalf("line not routed: %v", e)
		}
	}
	changed := active
	changed.DeviceIDs = []uuid.UUID{device}
	send("PUT", url, changed, 409)
	send("POST", "/ai", b, 409)
	if _, err = s.getActiveBotAIConfig(ctx, other, device); err == nil {
		t.Fatal("line leaked to another account")
	}
	paused := send("POST", url+"/state", state(active, false), 200)
	if paused.Enabled {
		t.Fatal("pause failed")
	}
	send("POST", "/ai", clone, 409)
	paused.DeviceIDs = []uuid.UUID{}
	paused.KnowledgeIDs = []uuid.UUID{}
	cleared := send("PUT", url, paused, 200)
	if len(cleared.DeviceIDs) != 0 || cleared.DeviceID != uuid.Nil || len(cleared.KnowledgeIDs) != 0 {
		t.Fatal("explicit empty selections did not release lines and articles")
	}
	expectedOwner = ""
	send("GET", "/ai", nil, 200)
	next := send("POST", "/ai", b, 200)
	send("POST", "/ai/"+next.ID.String()+"/state", state(next, true), 200)
	exec("DELETE FROM devices WHERE account_id=$1 AND id=$2", account, device)
	current, err := s.getBotAIConfig(ctx, account, next.ID)
	if err != nil || !current.Enabled || current.DeviceID != secondLine || !slices.Equal(current.DeviceIDs, []uuid.UUID{secondLine}) {
		t.Fatalf("surviving line should remain active: %v %+v", err, current)
	}
	exec("DELETE FROM devices WHERE account_id=$1 AND id=$2", account, secondLine)
	current, err = s.getBotAIConfig(ctx, account, next.ID)
	if err != nil || current.Enabled || current.DeviceID != uuid.Nil {
		t.Fatal("deleted line must pause the bot")
	}
}
