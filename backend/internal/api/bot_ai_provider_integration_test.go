package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/pkg/database"
)

func botAITestDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	raw := os.Getenv("BOT_AI_PROVIDER_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("requires isolated loopback BOT_AI_PROVIDER_TEST_DATABASE_URL")
	}
	cfg, err := pgxpool.ParseConfig(raw)
	if err != nil {
		t.Fatal("invalid test database URL")
	}
	host, name := cfg.ConnConfig.Host, cfg.ConnConfig.Database
	if (host != "127.0.0.1" && host != "localhost" && !strings.HasPrefix(host, "/")) ||
		(name != "eros" && !strings.HasSuffix(name, "_test")) {
		t.Fatal("requires a local test database")
	}
	ctx := context.Background()
	schema := "provider_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("could not open test database")
	}
	t.Cleanup(pool.Close)
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE SCHEMA " + schema)
	t.Cleanup(func() { exec("DROP SCHEMA " + schema + " CASCADE") })
	exec(`CREATE TABLE accounts(id uuid PRIMARY KEY);
	CREATE TABLE users(id uuid PRIMARY KEY,is_active boolean NOT NULL DEFAULT true,is_super_admin boolean NOT NULL DEFAULT false);
	CREATE TABLE user_accounts(user_id uuid,account_id uuid,role text,PRIMARY KEY(user_id,account_id));
	CREATE TABLE bot_ai_configs(account_id uuid,id uuid,name text,enabled boolean,updated_at timestamptz,PRIMARY KEY(account_id,id));
	CREATE TABLE contacts(account_id uuid,id uuid,is_group boolean DEFAULT false,PRIMARY KEY(account_id,id));
	CREATE TABLE bot_ai_sessions(account_id uuid,memory jsonb,followup_at timestamptz,paused boolean,updated_at timestamptz)`)
	for range 2 {
		for _, sql := range database.BotAIProviderMigrations() {
			exec(sql)
		}
	}
	return pool
}

// The HTTP transport is a test double. Fiber, authorization, key wrapping,
// model request, monthly accounting, and PostgreSQL statements are real.
func TestBotAIProviderHTTPIntegration(t *testing.T) {
	pool := botAITestDatabase(t)
	botAITestCipher(t)
	ctx := context.Background()
	account, other, user, event, slot := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO accounts VALUES($1),($2)", account, other)
	exec("INSERT INTO users(id) VALUES($1)", user)
	exec("INSERT INTO user_accounts VALUES($1,$2,'admin')", user, account)
	bot, otherBot, contact := uuid.New(), uuid.New(), uuid.New()
	exec("INSERT INTO bot_ai_configs VALUES($1,$2,'Recepción',true,now()),($3,$4,'Otro',true,now())", account, bot, other, otherBot)
	exec("INSERT INTO contacts(account_id,id) VALUES ($1,$2)", account, contact)
	key := botAITestKey()
	s := &Server{repos: repository.NewRepositories(pool)}
	payments := 0
	s.botAIHTTPClient = &http.Client{Transport: botAITransportFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			return botAIFakeResponse(401, "rejected"), nil
		}
		if r.Method == http.MethodGet && r.URL.String() == botAIBaseURL+"/models/"+botAIDefaultModel {
			return botAIFakeResponse(200, `{"id":"gpt-4.1-mini"}`), nil
		}
		if r.Method != http.MethodPost || r.URL.String() != botAIBaseURL+"/chat/completions" {
			t.Error("unexpected provider request")
			return botAIFakeResponse(400, "error"), nil
		}
		body, _ := io.ReadAll(r.Body)
		if bytes.Contains(body, []byte(key)) || bytes.Contains(body, []byte(account.String())) ||
			!bytes.Contains(body, []byte(event.String())) {
			t.Error("incorrect public catalog")
		}
		payments++
		decision, _ := json.Marshal(BotAIDecision{Action: "register", EventID: event.String(), SessionID: slot.String(), Reply: "Solicitud recibida"})
		response, _ := json.Marshal(map[string]any{
			"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"content": string(decision)}}},
			"usage":   map[string]int{"total_tokens": 215, "prompt_tokens": 170, "completion_tokens": 45},
		})
		return botAIFakeResponse(200, string(response)), nil
	})}
	app := fiber.New()
	role := domain.RoleAdmin
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("account_id", account)
		c.Locals("user_id", user)
		c.Locals("claims", &service.JWTClaims{AccountID: account, UserID: user, Role: role})
		return c.Next()
	})
	app.Get("/", s.handleGetBotAIProvider)
	app.Post("/", s.handleTestBotAIProvider)
	app.Put("/", s.handleUpdateBotAIProvider)
	request := func(method string, body map[string]any, status int) domain.BotAIProviderStatus {
		t.Helper()
		if body != nil && body["account_id"] == nil {
			body["account_id"] = account
		}
		data, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "/", bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req, 5000)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if bytes.Contains(raw, []byte("sk-")) || bytes.Contains(raw, []byte("api_key")) || bytes.Contains(raw, []byte("encrypted_key")) {
			t.Fatal("secret in response")
		}
		var result struct {
			Provider domain.BotAIProviderStatus `json:"provider"`
			Code     string                     `json:"code"`
		}
		if json.Unmarshal(raw, &result) != nil || resp.StatusCode != status {
			t.Fatalf("%s got %d %s, expected %d", method, resp.StatusCode, result.Code, status)
		}
		return result.Provider
	}
	role = "member"
	if request("GET", nil, 200).CanManage {
		t.Fatal("regular user can manage provider")
	}
	request("PUT", map[string]any{}, 403)
	request("POST", map[string]any{}, 403)
	role = domain.RoleAdmin
	request("PUT", map[string]any{"account_id": other, "revision": 0, "enabled": true, "api_key": key}, 400)
	request("POST", map[string]any{"api_key": key}, 200)
	if v := request("GET", nil, 200); v.Configured || !v.EncryptionReady || v.Enabled || v.Revision != 0 || v.UsedTokens != 0 {
		t.Fatal("test unexpectedly persisted credentials")
	}
	request("PUT", map[string]any{"enabled": true, "revision": 0, "api_key": key + "invalid"}, 422)
	v := request("PUT", map[string]any{"enabled": true, "revision": 0, "monthly_token_limit": 10000, "api_key": key}, 200)
	if !v.Configured || !v.Enabled || v.Revision != 1 || v.AccountID != account {
		t.Fatal("failed to configure account")
	}
	request("PUT", map[string]any{"enabled": false, "revision": 0}, 409)
	request("POST", map[string]any{"revision": 1}, 200)
	if ready, err := s.botAIProviderReady(ctx, other); ready || err != nil {
		t.Fatal("credential available in other account")
	}
	if ready, err := s.botAIProviderReady(ctx, account); !ready || err != nil {
		t.Fatal("provider not ready")
	}

	cards := []domain.EventBotCard{{EventID: event, Name: "Taller", Timezone: "UTC", CanRegister: true, ScheduleMode: "choice",
		Sessions: []domain.EventBotSession{{ID: slot, StartsAt: time.Now().Add(24 * time.Hour), Available: true}}}}
	in := BotAIInput{BotID: bot, ContactID: contact, Name: "Agenda", Events: cards, Messages: []BotAIMessage{{Role: "user", Content: "Quiero inscribirme"}}}
	d, err := s.decideBotAI(ctx, account, in)
	plan := botAIIntent(d, cards)
	if err != nil || plan.Action != "confirm" || plan.sessionID == nil || *plan.sessionID != slot || !strings.Contains(plan.Reply, "Taller") {
		t.Fatalf("intent did not become a consent question, %v", err)
	}
	if v := request("GET", nil, 200); v.UsedTokens != 215 || v.UsedInputTokens != 170 || v.UsedOutputTokens != 45 ||
		v.EstimatedUSD != .000140 || v.UnconfirmedTokens != 0 || len(v.UsageByBot) != 1 || v.UsageByBot[0].BotID != bot ||
		v.UsageByBot[0].EstimatedUSD != v.EstimatedUSD || v.UsageByBot[0].UsedTokens != 215 {
		t.Fatalf("unreconciled use %d", v.UsedTokens)
	}
	// Only one worker can reserve 6000 when the shared limit is 10000.
	type reservation struct {
		reservation botAIReservation
		err         error
	}
	results := make(chan reservation, 2)
	for range 2 {
		go func() { m, err := s.reserveBotAITokens(ctx, v, bot, contact, 6000); results <- reservation{m, err} }()
	}
	first, second := <-results, <-results
	if first.err != nil {
		first, second = second, first
	}
	if first.err != nil || second.err != errBotAIBudget {
		t.Fatal("shared quota oversubscribed")
	}
	_, err = s.decideBotAI(ctx, account, in)
	if err != errBotAIBudget || payments != 1 {
		t.Fatal("over-budget turn was sent")
	}
	if err := s.settleBotAITokens(ctx, first.reservation, botAITokenUsage{Total: 100}); err != nil {
		t.Fatal(err)
	}
	key += "replacement"
	v = request("PUT", map[string]any{"revision": 1, "enabled": true, "api_key": key}, 200)
	if v.UsedTokens != 315 || v.Revision != 2 {
		t.Fatal("rotation reset the budget")
	}
	request("POST", map[string]any{"revision": 2}, 200)
	oldMonth, err := s.reserveBotAITokens(ctx, v, bot, contact, 1000)
	if err != nil {
		t.Fatal(err)
	}

	exec(`INSERT INTO bot_ai_sessions VALUES($1,'{"pending":true}',now(),true,now()),($2,'{"pending":true}',now(),false,now())`, account, other)
	// A failed cleanup must leave the previous key, bot and session active.
	exec(`ALTER TABLE bot_ai_sessions ADD CONSTRAINT synthetic_failure CHECK(followup_at IS NOT NULL)`)
	request("PUT", map[string]any{"revision": 2, "enabled": false}, 503)
	if v := request("GET", nil, 200); !v.Enabled || v.Revision != 2 {
		t.Fatal("failed pause committed")
	}
	exec("ALTER TABLE bot_ai_sessions DROP CONSTRAINT synthetic_failure")
	v = request("PUT", map[string]any{"revision": 2, "enabled": false}, 200)
	var clean, preserved bool
	if err := pool.QueryRow(ctx, `SELECT bool_and(NOT b.enabled AND s.followup_at IS NULL AND s.memory='{}'::jsonb AND s.paused)
		FILTER (WHERE b.account_id=$1),
		bool_and(b.enabled AND s.followup_at IS NOT NULL AND s.memory<>'{}'::jsonb AND NOT s.paused)
		FILTER (WHERE b.account_id=$2)
		FROM bot_ai_configs b JOIN bot_ai_sessions s USING(account_id)`, account, other).Scan(&clean, &preserved); err != nil || !clean || !preserved {
		t.Fatal("pause left a stale reminder or affected another account")
	}
	if !v.Configured || v.Enabled {
		t.Fatal("pause removed credential")
	}
	if err := s.settleBotAITokens(ctx, oldMonth, botAITokenUsage{Total: 84}); err != errBotAIUnavailable {
		t.Fatal("stale provider response accepted")
	}
	_, err = s.decideBotAI(ctx, account, in)
	if err != errBotAIUnavailable || payments != 1 {
		t.Fatal("paused connection used")
	}
	v = request("PUT", map[string]any{"revision": 3, "enabled": false, "remove_key": true}, 200)
	if v.Configured || v.Enabled || v.UsedTokens != 399 {
		t.Fatal("remove must preserve accounting")
	}
	// Spend controls can be prepared before connecting. A foreign override
	// must roll back the entire revision and every other requested change.
	request("PUT", map[string]any{"revision": 4, "bot_limits": map[string]int64{otherBot.String(): 11000, bot.String(): 16000}}, 400)
	request("PUT", map[string]any{"revision": 4, "input_usd_per_million": 0.1111111}, 400)
	v = request("PUT", map[string]any{"revision": 4, "monthly_token_limit": 200000, "daily_contact_token_limit": 10000,
		"monthly_bot_token_limit": 15000, "bot_limits": map[string]int64{bot.String(): 11000},
		"input_usd_per_million": 2.0, "output_usd_per_million": 4.0}, 200)
	if v.Revision != 5 || v.Enabled || v.Configured || v.MonthlyBotTokenLimit != 15000 || v.DailyContactTokenLimit != 10000 ||
		v.UsageByBot[0].MonthlyTokenLimit != 11000 || v.EstimatedUSD != .000140 || v.UnconfirmedTokens != 184 {
		t.Fatal("spending settings were not preserved")
	}
	v = request("PUT", map[string]any{"revision": 5, "enabled": true, "api_key": key}, 200)
	for _, test := range []struct {
		bot, contact uuid.UUID
		amount       int64
		want         error
	}{
		{otherBot, contact, 1000, errBotAIUnavailable}, {bot, uuid.New(), 1000, errBotAIUnavailable},
		{bot, uuid.Nil, 10602, errBotAIBotLimit}, {bot, contact, 9602, errBotAIContactLimit},
	} {
		if _, err := s.reserveBotAITokens(ctx, v, test.bot, test.contact, test.amount); err != test.want {
			t.Fatalf("budget preflight: got %v, want %v", err, test.want)
		}
	}
	v = request("GET", nil, 200)
	if v.UsedTokens != 399 || v.ContactsAtDailyLimit != 1 {
		t.Fatal("rejected request charged or not counted")
	}
	// A simulated turn bills account and bot without inheriting a contact limit.
	in.ContactID = uuid.Nil
	if _, err := s.decideBotAI(ctx, account, in); err != nil {
		t.Fatal(err)
	}
	v = request("PUT", map[string]any{"revision": 6, "bot_limits": map[string]int64{bot.String(): 0}}, 200)
	if v.UsedTokens != 614 || v.EstimatedUSD != .000660 || v.UsageByBot[0].MonthlyTokenLimit != 0 || v.UsageByBot[0].EstimatedUSD != v.EstimatedUSD {
		t.Fatalf("price change must affect future calls only, cost %.9f", v.EstimatedUSD)
	}
}
