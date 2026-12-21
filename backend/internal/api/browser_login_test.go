package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/pkg/cache"
	"github.com/naperu/clarin/pkg/config"
	"github.com/naperu/clarin/pkg/database"
	"golang.org/x/crypto/bcrypt"
)

func TestBrowserLoginSelectionFailuresNeverClearAnotherTab(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{service.ErrAuthSessionUnavailable, 503, "authorization_unavailable"},
		{service.ErrLoginAccountUnavailable, 403, "account_unavailable"},
		{service.ErrLoginTicketExpired, 401, "login_ticket_expired"},
	} {
		app := fiber.New()
		app.Post("/", func(c *fiber.Ctx) error { return writeLoginSelectionError(c, tc.err) })
		resp, err := app.Test(httptest.NewRequest("POST", "/", nil))
		if err != nil {
			t.Fatal(err)
		}
		var data struct{ Code string }
		if err := json.NewDecoder(resp.Body).Decode(&data); err != nil || data.Code != tc.code || resp.StatusCode != tc.status || len(resp.Cookies()) != 0 {
			t.Errorf("unexpected response for %s", tc.code)
		}
		resp.Body.Close()
	}
}

// This opt-in suite requires a disposable PostgreSQL database and an isolated
// loopback Redis database. It exercises the real HTTP handlers and GETDEL.
func TestBrowserLoginPostgresRedis(t *testing.T) {
	dbURL, redisURL := os.Getenv("TRUSTED_SESSION_TEST_DATABASE_URL"), os.Getenv("TRUSTED_SESSION_TEST_REDIS_URL")
	if dbURL == "" || redisURL == "" {
		t.Skip("trusted session PostgreSQL and Redis fixtures required")
	}
	parsed, err := url.Parse(redisURL)
	if err != nil || parsed.Hostname() != "127.0.0.1" || parsed.Scheme != "redis" {
		t.Fatal("use an isolated loopback Redis")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal("open disposable auth database")
	}
	defer db.Close()
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store, err := cache.New(redisURL)
	if err != nil {
		t.Fatal("open disposable auth cache")
	}
	defer store.Close()
	repos := repository.NewRepositories(db)
	server := &Server{
		cfg: &config.Config{JWTSecret: uuid.NewString()}, repos: repos,
		services: service.NewServices(repos, nil, nil), abuseLimiter: newInMemoryAbuseLimiter(),
	}
	server.services.Auth.SetCache(store)
	app := fiber.New()
	app.Post("/login", server.handleLogin)
	app.Post("/login/accounts", server.handleLoginAccounts)
	app.Post("/login/select", server.handleLoginSelect)
	app.Post("/refresh", server.handleRefreshToken)
	app.Get("/me", server.authMiddleware, server.handleGetMe)
	user, a, b, disabled, foreign := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	username, password := "qa-"+user.String(), uuid.NewString()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO accounts(id,name,is_active) VALUES ($1,'Default',true),($2,'Recent',true),($3,'Unavailable',false),($4,'Unassigned',true)`, a, b, disabled, foreign)
	exec(`INSERT INTO users(id,account_id,username,email,password_hash,display_name,role,is_active,is_admin,is_super_admin)
		VALUES ($1,$2,$3,$4,$5,'QA','agent',true,false,false)`, user, a, username, username+"@example.invalid", string(hash))
	exec(`INSERT INTO user_accounts(user_id,account_id,role,is_default,last_selected_at)
		VALUES($1,$2,'agent',true,NULL),($1,$3,'agent',false,NOW()),($1,$4,'agent',false,NOW())`, user, a, b, disabled)
	type response struct {
		Success   bool
		Code      string
		Ticket    string    `json:"login_ticket"`
		Selection bool      `json:"requires_account_selection"`
		Preferred uuid.UUID `json:"preferred_account_id"`
		Accounts  []struct {
			ID uuid.UUID `json:"account_id"`
		}
		Total   int
		Session *service.AuthSessionSnapshot
		User    *struct{ ID uuid.UUID }
		Status  int
		Cookies []*http.Cookie
	}
	request := func(path string, body fiber.Map, cookies ...*http.Cookie) response {
		var data response
		payload, _ := json.Marshal(body)
		method := "POST"
		if path == "/me" {
			method = "GET"
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		resp, err := app.Test(req, 10000)
		if err != nil {
			return data
		}
		defer resp.Body.Close()
		if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
			return response{}
		}
		data.Status, data.Cookies = resp.StatusCode, resp.Cookies()
		return data
	}
	login := func(trusted bool) response {
		t.Helper()
		response := request("/login", fiber.Map{"username": username, "password": password, "trusted_device": trusted, "supports_account_selection": true})
		if response.Status != http.StatusOK || !response.Success {
			t.Fatalf("login fixture expected success, status %d", response.Status)
		}
		return response
	}
	ordinary := login(false)
	if !ordinary.Success || ordinary.Selection || ordinary.Session == nil || ordinary.Session.AccountID != a || ordinary.Session.IdleTimeoutMinutes != 30 || ordinary.Session.TrustedDevice || len(ordinary.Cookies) != 3 {
		t.Fatalf("normal login did not complete directly, status %d", ordinary.Status)
	}
	if result := request("/login", fiber.Map{"username": username, "password": password, "incognito": true}); result.Status != 403 || len(result.Cookies) > 0 {
		t.Fatal("ordinary account gained incognito access")
	}
	exec(`UPDATE users SET is_super_admin=true,is_admin=true WHERE id=$1`, user)
	exec(`UPDATE user_accounts SET last_selected_at=NOW() WHERE user_id=$1 AND account_id=$2`, user, b)
	if bad := request("/login", fiber.Map{"username": username, "password": "invalid"}); bad.Status != 401 || bad.Ticket != "" || len(bad.Accounts) > 0 || len(bad.Cookies) > 0 {
		t.Fatal("invalid password disclosed account information")
	}
	// A separate legacy actor keeps the upgraded user's selection order
	// intact and exercises the ordinary per-user login rate limit unchanged.
	legacyUser := uuid.New()
	legacyName := "qa-legacy-" + legacyUser.String()
	exec(`INSERT INTO users(id,account_id,username,email,password_hash,display_name,role,is_active,is_admin,is_super_admin)
		VALUES ($1,$2,$3,$4,$5,'Legacy QA','agent',true,true,true)`, legacyUser, a, legacyName, legacyName+"@example.invalid", string(hash))
	exec(`INSERT INTO user_accounts(user_id,account_id,role,is_default) VALUES($1,$2,'agent',true)`, legacyUser, a)
	legacy := request("/login", fiber.Map{"username": legacyName, "password": password})
	if legacy.Status != 200 || !legacy.Success || legacy.Session == nil || legacy.Session.AccountID != a || legacy.Selection || legacy.Ticket != "" || legacy.Session.Incognito || len(legacy.Cookies) != 3 {
		t.Fatal("a legacy browser did not receive a visible session on its preferred account")
	}
	pending := login(true)
	if !pending.Selection || pending.Ticket == "" || pending.Session != nil || pending.User != nil || len(pending.Cookies) > 0 ||
		pending.Preferred != b || pending.Total != 2 || len(pending.Accounts) != 2 || pending.Accounts[0].ID != b {
		t.Fatalf("superadmin must choose an active account before login, status %d", pending.Status)
	}
	search := request("/login/accounts", fiber.Map{"login_ticket": pending.Ticket, "query": "recent", "limit": 1})
	if search.Status != 200 || len(search.Accounts) != 1 || search.Accounts[0].ID != b || len(search.Cookies) > 0 {
		t.Fatal("incorrect selection search")
	}
	choose := func(ticket string, target uuid.UUID) response {
		return request("/login/select", fiber.Map{"login_ticket": ticket, "account_id": target, "incognito": true, "trusted_device": false})
	}
	if rejected := choose(pending.Ticket, foreign); rejected.Status != 403 || len(rejected.Cookies) > 0 {
		t.Fatal("unassigned account accepted")
	}
	const attempts = 12
	results := make(chan response, attempts)
	for i := 0; i < attempts; i++ {
		go func() { results <- choose(pending.Ticket, b) }()
	}
	var success response
	for i := 0; i < attempts; i++ {
		result := <-results
		if result.Status == 401 && result.Code == "login_ticket_expired" && len(result.Cookies) == 0 {
			continue
		}
		if success.Success || !result.Success || result.Session == nil || result.Session.AccountID != b || !result.Session.Incognito || !result.Session.TrustedDevice ||
			result.Session.IdleTimeoutMinutes != 43200 || len(result.Cookies) != 3 || result.Session.AbsoluteExpiresAt.Before(time.Now().Add(29*24*time.Hour)) {
			t.Fatalf("concurrent exchange failed or replayed, status %d", result.Status)
		}
		success = result
	}
	if !success.Success {
		t.Fatal("no exchange succeeded")
	}
	for _, cookie := range success.Cookies {
		if !cookie.HttpOnly || cookie.Expires.After(success.Session.AbsoluteExpiresAt) {
			t.Fatal("unsafe browser cookie lifetime")
		}
	}
	if me := request("/me", nil, success.Cookies...); me.Status != 200 || me.Session == nil || !me.Session.Incognito || me.Session.AccountID != b {
		t.Fatalf("selected identity not restored on /me, status %d", me.Status)
	}
	renewed := request("/refresh", nil, success.Cookies...)
	if renewed.Status != 200 || renewed.Session == nil || !renewed.Session.AbsoluteExpiresAt.Equal(success.Session.AbsoluteExpiresAt) ||
		!renewed.Session.IdleExpiresAt.Equal(success.Session.IdleExpiresAt) || !renewed.Session.Incognito {
		t.Fatalf("refresh changed policy, activity or visibility, status %d", renewed.Status)
	}
	pending = login(false)
	exec(`UPDATE users SET is_super_admin=false WHERE id=$1`, user)
	if stale := choose(pending.Ticket, a); stale.Status != 401 || len(stale.Cookies) > 0 {
		t.Fatal("ticket outlived superadmin authority")
	}
	if me := request("/me", nil, renewed.Cookies...); me.Status != 401 {
		t.Fatal("incognito session remained active after demotion")
	}
	exec(`UPDATE users SET is_super_admin=true WHERE id=$1`, user)
	pending = login(false)
	if stale := choose(pending.Ticket, disabled); stale.Status != 403 || len(stale.Cookies) > 0 {
		t.Fatal("disabled account accepted")
	}
	visible := request("/login/select", fiber.Map{"login_ticket": pending.Ticket, "account_id": a, "trusted_device": true})
	if !visible.Success || visible.Session == nil || visible.Session.TrustedDevice || visible.Session.Incognito || visible.Session.AccountID != a {
		t.Fatal("corrected account selection failed or changed the original consent")
	}
	pending = login(false)
	if err := repos.User.UpdatePassword(ctx, user, string(hash)); err != nil {
		t.Fatal(err)
	}
	if stale := choose(pending.Ticket, a); stale.Status != 401 || len(stale.Cookies) > 0 {
		t.Fatal("identity update preserved pending ticket")
	}
	pending = login(false)
	server.services.Auth.InvalidateUserSessions(user)
	if stale := choose(pending.Ticket, a); stale.Status != 401 || len(stale.Cookies) > 0 {
		t.Fatal("session invalidation preserved pending ticket")
	}
}
