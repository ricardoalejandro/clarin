package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/pkg/database"
)

// Creates and drops only a randomly named database on the explicitly supplied QA cluster.
func TestMessagingOAuthLifecycle(t *testing.T) {
	raw := os.Getenv("MCP_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("requires MCP_TEST_DATABASE_URL pointing to disposable PostgreSQL")
	}
	ctx := context.Background()
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		t.Fatal("invalid QA database URL")
	}
	u.Path = "/postgres"
	admin, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal("cannot access QA database")
	}
	defer admin.Close()
	name := "clarin_mcp_oauth_qa_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	}()
	u.Path = "/" + name
	db, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	a, b, user := uuid.New(), uuid.New(), uuid.New()
	// An older task-preview worker can still install its legacy view on boot.
	// Verify direct consent, token refresh and dispatch throughout this test
	// with the legacy contract present and unable to represent direct sends.
	exec(`CREATE OR REPLACE VIEW mcp_active_chat_grants AS
		SELECT s.id AS session_id,c.account_id,s.user_id,c.id AS client_id,s.scope
		FROM mcp_clients c JOIN mcp_sessions s ON s.client_id=c.id
		WHERE s.scope IN ('mcp:read','mcp:read mcp:write')`)
	exec(`INSERT INTO accounts(id,name) VALUES($1,'Cuenta A'),($2,'Cuenta B')`, a, b)
	exec(`INSERT INTO users(id,account_id,username,email,password_hash) VALUES($1,$2,'mcp-qa','qa@example.invalid','unused')`, user, a)
	exec(`INSERT INTO user_accounts(user_id,account_id,role) VALUES($1,$2,'admin'),($1,$3,'agent')`, user, a, b)
	repos := repository.NewRepositories(db)
	s := New(repos, service.NewServices(repos, nil, nil), strings.Repeat("synthetic-qa-only-", 3), "test")
	secondAdmin := uuid.New()
	exec(`INSERT INTO users(id,account_id,username,email,password_hash,is_super_admin) VALUES($1,$2,'second-qa','second@example.invalid','unused',TRUE)`, secondAdmin, a)
	exec(`INSERT INTO user_accounts(user_id,account_id,role) VALUES($1,$2,'admin'),($1,$3,'agent')`, secondAdmin, a, b)
	if ok, err := s.repos.MCP.IsMessagingAdmin(ctx, b, secondAdmin); err != nil || ok {
		t.Fatal("global superadmin granted access through an agent membership")
	}
	repo := s.repos.MCP
	seedSender := func(account uuid.UUID, pn string) *repository.MCPSenderSelection {
		t.Helper()
		device, owner, epoch := uuid.New(), uuid.New(), uuid.New()
		exec(`INSERT INTO devices(id,account_id,name,status) VALUES($1,$2,'Synthetic line','connected')`, device, account)
		exec(`INSERT INTO whatsapp_conversation_owners(id,account_id,own_pn) VALUES($1,$2,$3)`, owner, account, pn+"@s.whatsapp.net")
		exec(`INSERT INTO whatsapp_device_owner_epochs(id,account_id,device_id,owner_id,session_fingerprint) VALUES($1,$2,$3,$4,$5)`, epoch, account, device, owner, epoch.String())
		return &repository.MCPSenderSelection{DeviceID: device, EpochID: epoch}
	}
	line := seedSender(a, "12025550101")
	cb := "https://chatgpt.com/connector/oauth/fixture"
	c, err := repo.CreateMessagingClient(ctx, a, user, "<ChatGPT QA>", cb, line, repository.MCPClientSettings{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = repo.CreateMessagingClient(ctx, b, user, "unauthorized", cb, line, repository.MCPClientSettings{}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("account B creation %v", err)
	}
	if c.SenderPhone != "+12025550101" || !c.AllowSend || c.SenderRevision == 0 {
		t.Fatal("selected line is missing")
	}
	if _, err = repo.CreateMessagingClient(ctx, a, user, "stale sender", cb, &repository.MCPSenderSelection{DeviceID: line.DeviceID, EpochID: uuid.New()}, repository.MCPClientSettings{}); !errors.Is(err, repository.ErrMCPSenderUnavailable) {
		t.Fatal("stale sender epoch was accepted")
	}
	if rows, err := repo.ListMessagingClients(ctx, a); err != nil || len(rows) != 1 {
		t.Fatal("invalid sender left a partial registration")
	}
	if rows, err := repo.ListMessagingSenders(ctx, a); err != nil || len(rows) != 1 || rows[0].Phone != c.SenderPhone {
		t.Fatal("authenticated line missing from sender choices")
	}
	if rows, err := repo.ListMessagingSenders(ctx, b); err != nil || len(rows) != 0 {
		t.Fatal("cross-account sender listing")
	}
	t.Run("read-only line binding", func(t *testing.T) {
		rev := func(client uuid.UUID) int64 {
			t.Helper()
			var revision int64
			err := db.QueryRow(ctx, `SELECT line_revision FROM mcp_selected_chat_lines
				WHERE account_id=$1 AND client_id=$2 AND device_id=$3 AND epoch_id=$4`, a, client, line.DeviceID, line.EpochID).Scan(&revision)
			if err != nil {
				t.Fatal(err)
			}
			return revision
		}
		// Connections configured by a previous release have only sender_* fields.
		if c.LineDeviceID == nil || *c.LineDeviceID != line.DeviceID || c.LinePhone != c.SenderPhone {
			t.Fatal("existing sender missing from selected line projection")
		}
		directRevision := rev(c.ID)
		reader := *line
		reader.ReadOnly = true
		client, err := repo.CreateMessagingClient(ctx, a, user, "Lectura QA", cb, &reader, repository.MCPClientSettings{})
		if err != nil {
			t.Fatal(err)
		}
		if client.AllowSend || client.SenderDeviceID != nil || client.LineDeviceID == nil || *client.LineDeviceID != line.DeviceID {
			t.Fatal("read-only line or sending capability incorrect")
		}
		revision := rev(client.ID)
		code := &domain.MCPOAuthCode{ClientID: client.ID, UserID: user, RedirectURI: cb, Scope: "mcp:read mcp:send"}
		if err := repo.CreateMessagingCode(ctx, code, "unused", client.SenderRevision); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("read-only line allowed sending consent: %v", err)
		}
		foreign := seedSender(b, "12025550109")
		foreign.ReadOnly = true
		if err := repo.ChangeMessagingClient(ctx, a, user, client.ID, "", "", foreign, repository.MCPClientSettings{}); !errors.Is(err, repository.ErrMCPSenderUnavailable) {
			t.Fatal("foreign line accepted")
		}
		exec(`UPDATE devices SET status='disconnected' WHERE id=$1`, line.DeviceID)
		if rev(client.ID) != revision || rev(c.ID) != directRevision {
			t.Fatal("disconnection hid synchronized history")
		}
		exec(`UPDATE devices SET status='connected' WHERE id=$1`, line.DeviceID)
		update := func(selection *repository.MCPSenderSelection) {
			t.Helper()
			if err := repo.ChangeMessagingClient(ctx, a, user, client.ID, "", "", selection, repository.MCPClientSettings{}); err != nil {
				t.Fatal(err)
			}
		}
		update(line)
		update(&reader)
		if rev(client.ID) != revision {
			t.Fatal("permission-only change invalidated the selected line")
		}
		update(&repository.MCPSenderSelection{})
		var available bool
		if err := db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM mcp_selected_chat_lines WHERE client_id=$1)`, client.ID).Scan(&available); err != nil || available {
			t.Fatal("clearing line failed", err)
		}
		update(&reader)
		if rev(client.ID) <= revision {
			t.Fatal("cleared and restored line reused a previous revision")
		}
	})
	exec(`UPDATE devices SET status='disconnected' WHERE id=$1`, line.DeviceID)
	if err = repo.ChangeMessagingClient(ctx, a, user, c.ID, "", "", line, repository.MCPClientSettings{}); !errors.Is(err, repository.ErrMCPSenderUnavailable) {
		t.Fatal("disconnected sender was accepted")
	}
	exec(`UPDATE devices SET status='connected' WHERE id=$1`, line.DeviceID)
	if _, err = repo.GetMessagingClient(ctx, b, c.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("account B could read connection")
	}
	if err = repo.ChangeMessagingClient(ctx, b, user, c.ID, "revoked", "", nil, repository.MCPClientSettings{}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("account B could revoke connection")
	}
	v := strings.Repeat("x", 50)
	q := url.Values{"client_id": {c.ID.String()}, "redirect_uri": {cb}, "response_type": {"code"}, "resource": {mcpResourceURI}, "scope": {"mcp:read mcp:send"}, "code_challenge_method": {"S256"}, "code_challenge": {pkceChallenge(v)}, "state": {"opaque-state"}}
	signedIn := true
	activeAccount := a
	activeUser := user
	authorize := s.oauthConsentHandler(func(context.Context, string) (*service.JWTClaims, error) {
		if !signedIn {
			return nil, errors.New("logged out")
		}
		return &service.JWTClaims{AccountID: activeAccount, UserID: activeUser}, nil
	})
	request := func(h http.Handler, method, target, origin string, f url.Values) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, target, strings.NewReader(f.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		req.AddCookie(&http.Cookie{Name: "auth-token", Value: "synthetic-login"})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	callConsent := func(method, origin, proof, decision string) *httptest.ResponseRecorder {
		return request(authorize, method, "/oauth/authorize?"+q.Encode(), origin, url.Values{"consent": {proof}, "decision": {decision}})
	}
	proof := func() string {
		t.Helper()
		w := callConsent("GET", "", "", "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), "&lt;ChatGPT QA&gt;") {
			t.Fatalf("expected escaped consent %d", w.Code)
		}
		if got := w.Header().Get("Referrer-Policy"); got != "strict-origin" {
			t.Fatalf("consent referrer policy = %q, want strict-origin", got)
		}
		m := regexp.MustCompile(`name="consent" value="([^"]+)"`).FindStringSubmatch(w.Body.String())
		if len(m) != 2 {
			t.Fatal("missing consent proof")
		}
		return m[1]
	}
	token := func(f url.Values, want int) map[string]any {
		t.Helper()
		w := request(s.oauthTokenHandler(), "POST", "/oauth/token", "", f)
		if w.Code != want {
			t.Fatalf("token status %d, want %d", w.Code, want)
		}
		var out map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	codeForm := func(code string) url.Values {
		return url.Values{"grant_type": {"authorization_code"}, "client_id": {q.Get("client_id")}, "code": {code}, "resource": {mcpResourceURI}, "redirect_uri": {cb}, "code_verifier": {v}}
	}
	doGrant := func() map[string]any {
		t.Helper()
		p := proof()
		w := callConsent("POST", mcpPublicBaseURL, p, "allow")
		u, e := url.Parse(w.Header().Get("Location"))
		if e != nil || w.Code != 303 || u.Query().Get("state") != "opaque-state" || u.Query().Get("code") == "" {
			t.Fatalf("consent failed %d", w.Code)
		}
		if callConsent("POST", mcpPublicBaseURL, p, "allow").Code != 409 {
			t.Fatal("approval replayed")
		}
		f := codeForm(u.Query().Get("code"))
		f.Set("code_verifier", strings.Repeat("w", 50))
		token(f, 400)
		f.Set("code_verifier", v)
		pair := token(f, 200)
		token(f, 400)
		return pair
	}
	refreshForm := func(pair map[string]any) url.Values {
		return url.Values{"grant_type": {"refresh_token"}, "client_id": {c.ID.String()}, "refresh_token": {pair["refresh_token"].(string)}}
	}
	grant := func(pair map[string]any) (*repository.MCPGrant, error) {
		return repo.AuthenticateMessagingToken(ctx, hashKey(pair["access_token"].(string)), mcpResourceURI)
	}
	p := proof()
	if callConsent("POST", "https://wrong.invalid", p, "allow").Code != 403 {
		t.Fatal("CSRF accepted")
	}
	signedIn = false
	if callConsent("POST", mcpPublicBaseURL, p, "allow").Code != 401 {
		t.Fatal("logged-out browser accepted")
	}
	signedIn = true
	activeAccount = b
	if callConsent("GET", "", "", "").Code != 403 {
		t.Fatal("wrong active account accepted")
	}
	activeAccount = a
	denied := callConsent("POST", mcpPublicBaseURL, proof(), "deny")
	if denied.Code != 303 || !strings.Contains(denied.Header().Get("Location"), "error=access_denied") {
		t.Fatal("denial failed")
	}
	first := doGrant()
	g, err := grant(first)
	if err != nil || g.UserID != user || g.AccountID != a || g.ClientID != c.ID {
		t.Fatalf("bad grant %v", err)
	}
	if err = repo.CloseMessagingSession(ctx, b, user, g.SessionID); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("other tenant closed session")
	}
	// Independent consents by different administrators must never share sessions.
	activeUser = secondAdmin
	second := doGrant()
	secondGrant, err := grant(second)
	if err != nil || secondGrant.UserID != secondAdmin || secondGrant.SessionID == g.SessionID {
		t.Fatal("grantor identity conflated")
	}
	activeUser = user
	rpc := func(method, token, session string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"QA","version":"1"}}}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		if session != "" {
			req.Header.Set("Mcp-Session-Id", session)
		}
		w := httptest.NewRecorder()
		s.routes().ServeHTTP(w, req)
		return w
	}
	token1 := first["access_token"].(string)
	if w := rpc("POST", token1, ""); w.Code != 200 || w.Header().Get("Mcp-Session-Id") != "" || !strings.Contains(w.Body.String(), "serverInfo") {
		t.Fatalf("stateless initialization failed: HTTP %d", w.Code)
	}
	t.Run("tools over HTTP with scoped OAuth grants", func(t *testing.T) {
		// Obtain three real OAuth credentials, including read-only consent for a
		// write-capable registration and independent write consent in another tenant.
		q.Set("scope", "mcp:read")
		readOnly := doGrant()
		foreign, foreignUser := uuid.New(), uuid.New()
		exec(`INSERT INTO accounts(id,name) VALUES($1,'HTTP synthetic other')`, foreign)
		exec(`INSERT INTO users(id,account_id,username,email,password_hash) VALUES($1,$2,'mcp-other-http','other-http@example.invalid','unused')`, foreignUser, foreign)
		exec(`INSERT INTO user_accounts(user_id,account_id,role) VALUES($1,$2,'admin') ON CONFLICT(user_id,account_id) DO UPDATE SET role='admin'`, foreignUser, foreign)
		foreignClient, e := repo.CreateMessagingClient(ctx, foreign, foreignUser, "<ChatGPT QA>", cb, seedSender(foreign, "12025550102"), repository.MCPClientSettings{})
		if e != nil {
			t.Fatal(e)
		}
		q.Set("scope", "mcp:read mcp:send")
		q.Set("client_id", foreignClient.ID.String())
		activeAccount, activeUser = foreign, foreignUser
		defer func() { q.Set("client_id", c.ID.String()); activeAccount, activeUser = a, user }()
		foreignPair := doGrant()
		assertMessagingHTTPTools(t, s, db, a, foreign, token1, readOnly["access_token"].(string), foreignPair["access_token"].(string), line.DeviceID)
	})
	t.Run("file policy and least-privilege send grants", func(t *testing.T) {
		client, e := repo.CreateMessagingClient(ctx, a, user, "<ChatGPT QA>", cb, line, repository.MCPClientSettings{})
		if e != nil {
			t.Fatal(e)
		}
		q.Set("client_id", client.ID.String())
		defer func() { q.Set("client_id", c.ID.String()); q.Set("scope", "mcp:read mcp:send") }()
		q.Set("scope", "mcp:read")
		reader := doGrant()
		q.Set("scope", "mcp:read mcp:send")
		writer := doGrant()
		gr, e := grant(writer)
		if e != nil {
			t.Fatal(e)
		}
		actor := repository.MCPChatActor{Account: a, User: user, Session: gr.SessionID, Client: client.ID}
		policy, e := repo.ChatFilePolicy(ctx, actor)
		if e != nil || policy.Mode != "restricted" || policy.Origins != nil {
			t.Fatalf("incorrect inherited policy: %#v %v", policy, e)
		}
		trusted, yes := "trusted", true
		empty := []string{}
		if e = repo.ChangeMessagingClient(ctx, a, user, client.ID, "", "", nil, repository.MCPClientSettings{Mode: &trusted, Origins: &empty, SendOnly: &yes}); e != nil {
			t.Fatal(e)
		}
		policy, e = repo.ChatFilePolicy(ctx, actor)
		if e != nil || policy.Mode != trusted || policy.Origins == nil || len(policy.Origins) != 0 {
			t.Fatal("incorrect explicit policy", e)
		}
		for _, other := range []repository.MCPChatActor{{Account: b, Client: actor.Client, User: user, Session: actor.Session}, {Account: a, Client: c.ID, User: user, Session: actor.Session}, {Account: a, Client: actor.Client, User: secondAdmin, Session: actor.Session}} {
			if _, e = repo.ChatFilePolicy(ctx, other); !errors.Is(e, pgx.ErrNoRows) {
				t.Fatal("cross-boundary file download", e)
			}
		}
		if gr, e = grant(writer); e != nil || gr.Scope != "mcp:send" {
			t.Fatal("mixed grant did not lose read", e)
		}
		if _, e = grant(reader); !errors.Is(e, pgx.ErrNoRows) {
			t.Fatal("reader gained a new grant", e)
		}
		if _, e = repos.MCPConnectedLine(ctx, actor); e != nil {
			t.Fatal("cannot identify sender", e)
		}
		if chats, _, err := repos.MCPListChats(ctx, actor, true, "all", "", 10, repository.MCPChatCursor{}); err != nil || len(chats) > 0 {
			t.Fatal("send-only session saw chats", err)
		}
		if msgs, _, err := repos.MCPChatMessages(ctx, actor, true, nil, "", 10, repository.MCPChatCursor{}); err != nil || len(msgs) > 0 {
			t.Fatal("send-only session saw history", err)
		}
		page := callConsent("GET", "", "", "")
		if page.Code != 200 || strings.Contains(page.Body.String(), "Leer mensajes individuales") {
			t.Fatal("incorrect consent for send-only profile")
		}
		if fresh := doGrant(); fresh["scope"] != "mcp:send" {
			t.Fatal("read was granted")
		}
		q.Set("scope", "mcp:send")
		if fresh := doGrant(); fresh["scope"] != "mcp:send" {
			t.Fatal("explicit send scope was rejected")
		}
		q.Set("scope", "mcp:read mcp:send")
		minimalConsent := proof()
		off := false
		var inherited []string
		if e = repo.ChangeMessagingClient(ctx, a, user, client.ID, "", "", nil, repository.MCPClientSettings{SendOnly: &off, Origins: &inherited}); e != nil {
			t.Fatal(e)
		}
		if response := callConsent("POST", mcpPublicBaseURL, minimalConsent, "allow"); response.Code != 403 {
			t.Fatalf("minimal consent was reusable across privilege expansion: %d", response.Code)
		}
		if gr, e = grant(writer); e != nil || gr.Scope != "mcp:send" {
			t.Fatal("old consent regained read", e)
		}
		if _, e = grant(reader); !errors.Is(e, pgx.ErrNoRows) {
			t.Fatal("read-only session resurrected", e)
		}
		if e = repo.ChangeMessagingClient(ctx, a, user, client.ID, "", "", &repository.MCPSenderSelection{}, repository.MCPClientSettings{}); e != nil {
			t.Fatal(e)
		}
		if _, e = repo.ChatFilePolicy(ctx, actor); !errors.Is(e, pgx.ErrNoRows) {
			t.Fatal("removed sender can download", e)
		}
		if e = repo.ChangeMessagingClient(ctx, a, user, client.ID, "", "", line, repository.MCPClientSettings{}); e != nil {
			t.Fatal(e)
		}
		if _, e = grant(writer); !errors.Is(e, pgx.ErrNoRows) {
			t.Fatal("removed sender regained grant", e)
		}
	})
	t.Run("event consent is independent from direct sending", func(t *testing.T) {
		// Use an independent client so configuration revisions and refresh rotation
		// cannot change the grants exercised by the surrounding lifecycle test.
		client, err := repo.CreateMessagingClient(ctx, a, user, "<ChatGPT QA>", cb, line, repository.MCPClientSettings{})
		if err != nil {
			t.Fatal(err)
		}
		savedClient, savedScope, savedChallenge := q.Get("client_id"), q.Get("scope"), q.Get("code_challenge")
		savedAccount, savedUser := activeAccount, activeUser
		q.Set("client_id", client.ID.String())
		q.Set("scope", "mcp:read mcp:send mcp:events")
		activeAccount, activeUser = a, user
		defer func() {
			q.Set("client_id", savedClient)
			q.Set("scope", savedScope)
			q.Set("code_challenge", savedChallenge)
			activeAccount, activeUser = savedAccount, savedUser
		}()
		// ChatGPT can request every scope from resource discovery, including
		// events on a connection where the administrator has not enabled Dot.
		checkBase := func(want string, send bool) map[string]any {
			t.Helper()
			page := callConsent("GET", "", "", "")
			body := page.Body.String()
			if page.Code != http.StatusOK || !strings.Contains(body, "Leer mensajes individuales") ||
				strings.Contains(body, "Enviar mensajes y archivos") != send || strings.Contains(body, "Dot") {
				t.Fatalf("unexpected consent for %s (HTTP %d)", want, page.Code)
			}
			pair := doGrant()
			g, err := grant(pair)
			if err != nil || pair["scope"] != want || g.Scope != want || g.AccountID != a {
				t.Fatalf("invalid discovery grant for %s: %v", want, err)
			}
			var hasEvents bool
			err = db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM mcp_event_session_grants
				WHERE account_id=$1 AND client_id=$2 AND session_id=$3)`, a, g.ClientID, g.SessionID).Scan(&hasEvents)
			if err != nil || hasEvents {
				t.Fatalf("unexpected event grant for %s: %v", want, err)
			}
			return pair
		}
		reader := *line
		reader.ReadOnly = true
		readClient, err := repo.CreateMessagingClient(ctx, a, user, "<ChatGPT QA>", cb, &reader, repository.MCPClientSettings{})
		if err != nil {
			t.Fatal(err)
		}
		q.Set("client_id", readClient.ID.String())
		checkBase("mcp:read", false)
		q.Set("client_id", client.ID.String())
		basePair := checkBase("mcp:read mcp:send", true)
		baseProof := proof()
		setEvents := func(enabled bool, phone string) {
			t.Helper()
			if err := repo.ChangeMessagingClient(ctx, a, user, client.ID, "", "", nil, repository.MCPClientSettings{EventsEnabled: &enabled, EventsAuthorizedPhone: &phone}); err != nil {
				t.Fatal(err)
			}
		}
		setEvents(true, "+12025550199")
		if response := callConsent("POST", mcpPublicBaseURL, baseProof, "allow"); response.Code != http.StatusForbidden {
			t.Fatalf("enabling events reused base consent: HTTP %d", response.Code)
		}
		baseRefresh := refreshForm(basePair)
		baseRefresh.Set("client_id", client.ID.String())
		if refreshed := token(baseRefresh, http.StatusOK); refreshed["scope"] != "mcp:read mcp:send" {
			t.Fatal("enabling events expanded a discovery grant on refresh")
		}
		// A consent page binds the exact recipient configuration, not merely
		// whether the checkbox was enabled when the browser opened the page.
		stale := proof()
		setEvents(true, "+12025550198")
		if response := callConsent("POST", mcpPublicBaseURL, stale, "allow"); response.Code != http.StatusForbidden {
			t.Fatalf("changed event revision accepted stale consent: HTTP %d", response.Code)
		}
		setEvents(true, "+12025550199")
		q.Set("code_challenge", "invalid")
		if response := callConsent("GET", "", "", ""); response.Code != http.StatusBadRequest {
			t.Fatalf("event consent accepted malformed PKCE: HTTP %d", response.Code)
		}
		q.Set("code_challenge", pkceChallenge(v))
		// doGrant also rejects a wrong verifier and replays before accepting the
		// real PKCE verifier, so event consent covers the same OAuth boundary.
		pair := doGrant()
		if pair["scope"] != "mcp:read mcp:send mcp:events" {
			t.Fatal("event consent did not advertise the separate event permission")
		}
		actorFor := func(pair map[string]any) repository.MCPChatActor {
			t.Helper()
			g, err := grant(pair)
			if err != nil || g.Scope != "mcp:read mcp:send" {
				t.Fatal("event consent changed the persisted base grant", err)
			}
			return repository.MCPChatActor{Account: a, Client: client.ID, User: user, Session: g.SessionID}
		}
		actor := actorFor(pair)
		var sessionScope, accessScope, refreshScope string
		if err := db.QueryRow(ctx, `SELECT s.scope,t.scope,r.scope FROM mcp_sessions s
			JOIN mcp_oauth_tokens t ON t.session_id=s.id AND t.token_hash=$2
			JOIN mcp_oauth_refresh_tokens r ON r.session_id=s.id AND r.token_hash=$3
			WHERE s.id=$1`, actor.Session, hashKey(pair["access_token"].(string)), hashKey(pair["refresh_token"].(string))).Scan(&sessionScope, &accessScope, &refreshScope); err != nil {
			t.Fatal(err)
		}
		for _, scope := range []string{sessionScope, accessScope, refreshScope} {
			if scope != "mcp:read mcp:send" {
				t.Fatal("event permission leaked into a base OAuth scope column")
			}
		}
		assertEventGrant := func(actor repository.MCPChatActor, want bool) {
			t.Helper()
			has, err := repo.HasMCPEventGrant(ctx, actor)
			if err != nil || has != want {
				t.Fatalf("event authority = %t, want %t: %v", has, want, err)
			}
		}
		assertEventGrant(actor, true)
		chat, err := repos.Chat.GetOrCreate(ctx, a, line.DeviceID, "12025550199@s.whatsapp.net", "Synthetic event recipient")
		if err != nil {
			t.Fatal(err)
		}
		t.Run("offline unsubscribe remains cancelled after reconnect", func(t *testing.T) {
			testCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			callback := "https://receiver.example/callback"
			subscriptionID := mcpEventSubscriptionID(actor, callback)
			secret, err := sealMCPEventSecret(s.jwtSecret, subscriptionID, eventTestSecret)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := repo.UpsertMCPEventSubscription(testCtx, actor, repository.MCPEventSubscription{
				ID: subscriptionID, CallbackURL: callback, SecretCiphertext: secret, ExpiresAt: time.Now().Add(time.Hour),
			}); err != nil {
				t.Fatal(err)
			}
			createIncoming := func() {
				t.Helper()
				jid, body, kind, status := "12025550199@s.whatsapp.net", "Synthetic incoming event", "text", "received"
				message := &domain.Message{AccountID: a, DeviceID: &line.DeviceID, ChatID: chat.ID,
					MessageID: uuid.NewString(), FromJID: &jid, Body: &body, MessageType: &kind, Status: &status, Timestamp: time.Now()}
				liveCtx := repository.WithMCPEventIncoming(repository.WithCompanionSession(testCtx, line.EpochID.String()))
				if err := repos.Message.Create(liveCtx, message); err != nil {
					t.Fatal(err)
				}
			}
			createIncoming()
			var queued int
			if err := db.QueryRow(testCtx, `SELECT count(*) FROM mcp_event_outbox WHERE subscription_id=$1 AND status='pending'`, subscriptionID).Scan(&queued); err != nil || queued != 1 {
				t.Fatalf("pending event fixture count=%d: %v", queued, err)
			}
			if _, err := db.Exec(testCtx, `UPDATE devices SET status='disconnected' WHERE id=$1`, line.DeviceID); err != nil {
				t.Fatal(err)
			}
			defer func() {
				// Restore the shared line even if an assertion fails in this case.
				if _, err := db.Exec(ctx, `UPDATE devices SET status='connected' WHERE id=$1`, line.DeviceID); err != nil {
					t.Error(err)
				}
			}()
			// OAuth reports durable consent during an outage. Only renewal of
			// the exact live subscription is possible, never a new destination.
			offlineRefresh := refreshForm(pair)
			offlineRefresh.Set("client_id", client.ID.String())
			pair = token(offlineRefresh, http.StatusOK)
			if pair["scope"] != "mcp:read mcp:send mcp:events" || actorFor(pair) != actor {
				t.Fatal("offline token refresh lost durable event consent or changed its session")
			}
			if has, err := repo.HasMCPEventGrant(testCtx, actor); err != nil || has {
				t.Fatal("offline token refresh enabled active event authority", err)
			}
			if deliveries, err := repo.ClaimMCPEventDeliveries(testCtx, 1); err != nil || len(deliveries) != 0 {
				t.Fatal("offline refreshed bearer enabled event delivery", err)
			}
			if err := db.QueryRow(testCtx, `SELECT count(*) FROM mcp_event_outbox WHERE subscription_id=$1 AND status='pending'`, subscriptionID).Scan(&queued); err != nil || queued != 1 {
				t.Fatal("offline refresh changed its retained pending event", err)
			}
			callEvent := func(method string, params any) (json.RawMessage, *mcpEventRPCError) {
				t.Helper()
				body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
				if err != nil {
					t.Fatal(err)
				}
				req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(string(body))).WithContext(testCtx)
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Accept", "application/json, text/event-stream")
				req.Header.Set("Authorization", "Bearer "+pair["access_token"].(string))
				req.Header.Set("MCP-Protocol-Version", "2025-06-18")
				response := httptest.NewRecorder()
				s.routes().ServeHTTP(response, req)
				var out struct {
					Result json.RawMessage   `json:"result"`
					Error  *mcpEventRPCError `json:"error"`
				}
				if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &out) != nil {
					t.Fatalf("event cancellation protocol failed: HTTP %d", response.Code)
				}
				return out.Result, out.Error
			}
			differentDestination := eventSubscriptionFixture()
			differentDestination["delivery"].(map[string]any)["url"] = callback + "/other"
			for _, request := range []struct {
				method string
				params any
			}{
				{method: "events/list", params: map[string]any{}},
				{method: "events/subscribe", params: differentDestination},
				{method: "tools/call", params: map[string]any{"name": "get_assistant_event_message", "arguments": map[string]any{"event_id": "evt_synthetic"}}},
				{method: "resources/read", params: map[string]any{"uri": "clarin-event:synthetic"}},
			} {
				if _, rpcErr := callEvent(request.method, request.params); rpcErr == nil || rpcErr.Code != mcpEventForbidden().Code {
					t.Fatalf("disconnected line accepted %s", request.method)
				}
			}
			unsubscribe := map[string]any{"name": mcpAssistantEventName, "arguments": map[string]any{}, "delivery": map[string]any{"url": callback}}
			for i := 0; i < 2; i++ {
				result, rpcErr := callEvent("events/unsubscribe", unsubscribe)
				if rpcErr != nil || string(result) != "{}" {
					t.Fatal("authenticated unsubscribe failed while the selected line was disconnected")
				}
			}
			if _, rpcErr := callEvent("events/subscribe", eventSubscriptionFixture()); rpcErr == nil || rpcErr.Code != mcpEventForbidden().Code {
				t.Fatal("offline renewal restored a cancelled subscription")
			}
			var subscriptionStatus, outboxStatus string
			if err := db.QueryRow(testCtx, `SELECT s.status,o.status FROM mcp_event_subscriptions s JOIN mcp_event_outbox o ON o.subscription_id=s.id WHERE s.id=$1`, subscriptionID).Scan(&subscriptionStatus, &outboxStatus); err != nil {
				t.Fatal(err)
			}
			if subscriptionStatus != "closed" || outboxStatus != "cancelled" {
				t.Fatalf("offline cancellation left subscription=%s outbox=%s", subscriptionStatus, outboxStatus)
			}
			if _, err := db.Exec(testCtx, `UPDATE devices SET status='connected' WHERE id=$1`, line.DeviceID); err != nil {
				t.Fatal(err)
			}
			if has, err := repo.HasMCPEventGrant(testCtx, actor); err != nil || !has {
				t.Fatal("reconnection fixture did not restore the original event authority", err)
			}
			if deliveries, err := repo.ClaimMCPEventDeliveries(testCtx, 10); err != nil || len(deliveries) != 0 {
				t.Fatal("reconnection delivered a cancelled event", err)
			}
			createIncoming()
			if err := db.QueryRow(testCtx, `SELECT count(*) FROM mcp_event_outbox WHERE subscription_id=$1`, subscriptionID).Scan(&queued); err != nil || queued != 1 {
				t.Fatalf("unsubscribed destination queued a new event after reconnect: count=%d error=%v", queued, err)
			}
		})
		originalSend := s.SendChat
		defer func() { s.SendChat = originalSend }()
		providerCalls := 0
		var sendTargetError error
		s.SendChat = func(ctx context.Context, actor repository.MCPChatActor, chat, key uuid.UUID, body string, groups bool, replies ...uuid.UUID) (*repository.MCPSendResult, error) {
			// Only the provider's delivery is synthetic. The real repository still
			// validates the base grant and currently selected sending line.
			if _, err := repos.MCPResolveSendTarget(ctx, actor, chat, groups); err != nil {
				sendTargetError = err
				return nil, err
			}
			providerCalls++
			return &repository.MCPSendResult{OperationID: key, ChatID: chat, State: "sent"}, nil
		}
		assertSend := func(pair map[string]any) {
			t.Helper()
			key, callsBefore := uuid.NewString(), providerCalls
			sendTargetError = nil
			body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{
				"name": "send_chat_message", "arguments": map[string]any{"chat_id": chat.ID.String(), "body": "Synthetic event reply", "idempotency_key": key},
			}})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(string(body)))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			req.Header.Set("Authorization", "Bearer "+pair["access_token"].(string))
			req.Header.Set("MCP-Protocol-Version", "2025-06-18")
			response := httptest.NewRecorder()
			s.routes().ServeHTTP(response, req)
			var out struct {
				Error  json.RawMessage `json:"error"`
				Result *struct {
					IsError           bool                          `json:"isError"`
					Content           []struct{ Type, Text string } `json:"content"`
					StructuredContent json.RawMessage               `json:"structuredContent"`
				} `json:"result"`
			}
			decoded := json.Unmarshal(response.Body.Bytes(), &out) == nil
			var rpcError struct{ Code int }
			_ = json.Unmarshal(out.Error, &rpcError)
			var receipt struct {
				State, OperationID, ChatID string
			}
			var contentTypes []string
			validReceipt, isError, structuredMatches := false, false, true
			if out.Result != nil {
				isError = out.Result.IsError
				for _, content := range out.Result.Content {
					contentTypes = append(contentTypes, content.Type)
				}
				// The existing sending tool returns its receipt as JSON in one
				// text block. structuredContent is optional, unlike time queries.
				if len(out.Result.Content) == 1 && out.Result.Content[0].Type == "text" {
					var payload repository.MCPSendResult
					if json.Unmarshal([]byte(out.Result.Content[0].Text), &payload) == nil {
						receipt.State, receipt.OperationID, receipt.ChatID = payload.State, payload.OperationID.String(), payload.ChatID.String()
						validReceipt = receipt.State == "sent" && receipt.OperationID == key && receipt.ChatID == chat.ID.String()
					}
				}
				if len(out.Result.StructuredContent) > 0 {
					var structured repository.MCPSendResult
					structuredMatches = json.Unmarshal(out.Result.StructuredContent, &structured) == nil && structured.State == receipt.State && structured.OperationID.String() == receipt.OperationID && structured.ChatID.String() == receipt.ChatID
				}
			}
			if response.Code != http.StatusOK || !decoded || len(out.Error) != 0 || out.Result == nil || isError || !validReceipt || !structuredMatches || providerCalls != callsBefore+1 {
				// Log protocol shape and error type only, never bearer tokens,
				// raw content, request arguments or callback information.
				t.Fatalf("base sending failed after changing event authorization: HTTP %d decoded=%t rpc_code=%d result=%t is_error=%t content_types=%v receipt_matches=%t structured_matches=%t provider_calls=%d send_target_error=%T",
					response.Code, decoded, rpcError.Code, out.Result != nil, isError, contentTypes, validReceipt, structuredMatches, providerCalls-callsBefore, sendTargetError)
			}
		}
		setEvents(false, "+12025550199")
		assertEventGrant(actor, false)
		actorFor(pair)
		assertSend(pair)
		if providerCalls != 1 {
			t.Fatal("the original access token could not send after disabling events")
		}
		refreshEvents := func(pair map[string]any) map[string]any {
			t.Helper()
			form := refreshForm(pair)
			form.Set("client_id", client.ID.String())
			return token(form, http.StatusOK)
		}
		rotated := refreshEvents(pair)
		if rotated["scope"] != "mcp:read mcp:send" {
			t.Fatal("disabled events survived token refresh")
		}
		setEvents(true, "+12025550199")
		assertEventGrant(actorFor(rotated), false)
		rotated = refreshEvents(rotated)
		if rotated["scope"] != "mcp:read mcp:send" {
			t.Fatal("re-enabling events revived a revoked consent through refresh")
		}
		assertEventGrant(actorFor(rotated), false)
		assertSend(rotated)
		fresh := doGrant()
		if fresh["scope"] != "mcp:read mcp:send mcp:events" {
			t.Fatal("fresh event consent could not authorize events again")
		}
		assertEventGrant(actorFor(fresh), true)
		t.Run("event lookup failure rolls back refresh consumption", func(t *testing.T) {
			// Failure injection is confined to the random database created above;
			// never replace a view in the configured QA cluster's own database.
			var currentDatabase, viewDefinition string
			if err := db.QueryRow(ctx, `SELECT current_database(),pg_get_viewdef('mcp_authorized_event_grants'::regclass,true)`).Scan(&currentDatabase, &viewDefinition); err != nil {
				t.Fatal(err)
			}
			if currentDatabase != name || !strings.HasPrefix(currentDatabase, "clarin_mcp_oauth_qa_") {
				t.Fatal("refusing failure injection outside the disposable OAuth database")
			}
			viewDefinition = strings.TrimSuffix(strings.TrimSpace(viewDefinition), ";")
			if _, err := db.Exec(ctx, `CREATE FUNCTION mcp_qa_event_lookup_failure() RETURNS boolean LANGUAGE plpgsql VOLATILE AS $$
			 BEGIN RAISE EXCEPTION 'synthetic event grant lookup failure'; END $$`); err != nil {
				t.Fatal(err)
			}
			restored := false
			restoreView := func() error {
				if restored {
					return nil
				}
				if _, err := db.Exec(ctx, `CREATE OR REPLACE VIEW mcp_authorized_event_grants AS `+viewDefinition); err != nil {
					return err
				}
				if _, err := db.Exec(ctx, `DROP FUNCTION IF EXISTS mcp_qa_event_lookup_failure()`); err != nil {
					return err
				}
				restored = true
				return nil
			}
			defer func() {
				if err := restoreView(); err != nil {
					t.Error("could not restore the disposable event view", err)
				}
			}()
			if _, err := db.Exec(ctx, `CREATE OR REPLACE VIEW mcp_authorized_event_grants AS SELECT * FROM (`+viewDefinition+`) qa_event_grant WHERE mcp_qa_event_lookup_failure()`); err != nil {
				t.Fatal(err)
			}
			form := refreshForm(fresh)
			form.Set("client_id", client.ID.String())
			token(form, http.StatusInternalServerError)
			var consumed bool
			if err := db.QueryRow(ctx, `SELECT revoked_at IS NOT NULL FROM mcp_oauth_refresh_tokens WHERE client_id=$1 AND token_hash=$2`, client.ID, hashKey(fresh["refresh_token"].(string))).Scan(&consumed); err != nil || consumed {
				t.Fatal("failed event lookup consumed the original refresh token", err)
			}
			if err := restoreView(); err != nil {
				t.Fatal("could not restore the disposable event view", err)
			}
			// Retry the exact original refresh token, rather than obtaining a new
			// consent. The failed transaction must leave this refresh usable once.
			retried := token(form, http.StatusOK)
			if retried["scope"] != "mcp:read mcp:send mcp:events" {
				t.Fatal("retry after lookup recovery lost the active event scope")
			}
			assertEventGrant(actorFor(retried), true)
			token(form, http.StatusBadRequest)
		})
	})
	// A valid, unexpired grant cannot bypass the account suspension, even
	// when the grantor is a global administrator. Trial and grace use the
	// same eligibility rules as the ordinary Chats inbox.
	exec(`UPDATE subscriptions SET status='suspended' WHERE account_id=$1`, a)
	for _, token := range []string{token1, second["access_token"].(string)} {
		if w := rpc("POST", token, ""); w.Code != 403 || strings.Contains(w.Body.String(), "serverInfo") {
			t.Fatalf("suspended account served a grant: HTTP %d", w.Code)
		}
	}
	exec(`UPDATE subscriptions SET status='grace',grace_ends_at=NOW()+interval '2 days' WHERE account_id=$1`, a)
	if w := rpc("POST", token1, ""); w.Code != 200 {
		t.Fatalf("valid grace denied: HTTP %d", w.Code)
	}
	exec(`UPDATE subscriptions SET status='trialing',trial_ends_at=NOW()-interval '1 hour' WHERE account_id=$1`, a)
	if w := rpc("POST", token1, ""); w.Code != 403 {
		t.Fatalf("expired trial served: HTTP %d", w.Code)
	}
	exec(`UPDATE subscriptions SET status='active',current_period_end=NULL WHERE account_id=$1`, a)
	if w := rpc("POST", token1, secondGrant.SessionID.String()); w.Code != 400 {
		t.Fatal("client-supplied transport session accepted")
	}
	if w := rpc("GET", token1, ""); w.Code != 405 {
		t.Fatal("notification stream accepted")
	}
	f := refreshForm(first)
	fresh := token(f, 200)
	token(f, 400)
	if _, err = grant(fresh); err != nil {
		t.Fatal(err)
	}
	if err = repo.CloseMessagingSession(ctx, a, user, g.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err = grant(fresh); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("closed session active")
	}
	token(refreshForm(fresh), 400)
	if _, err = grant(second); err != nil {
		t.Fatal("closing one grant revoked another administrator's consent")
	}
	next := doGrant()
	exec(`UPDATE user_accounts SET role='agent' WHERE user_id=$1 AND account_id=$2`, user, a)
	if _, err = grant(next); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("lost role still authorized")
	}
	if callConsent("GET", "", "", "").Code != 403 {
		t.Fatal("lost role can approve")
	}
	exec(`UPDATE user_accounts SET role='admin' WHERE user_id=$1 AND account_id=$2`, user, a)
	token(refreshForm(next), 400)
	next = doGrant()
	if err = repo.ChangeMessagingClient(ctx, a, user, c.ID, "blocked", "", nil, repository.MCPClientSettings{}); err != nil {
		t.Fatal(err)
	}
	if err = repo.ChangeMessagingClient(ctx, a, user, c.ID, "active", "", nil, repository.MCPClientSettings{}); err != nil {
		t.Fatal(err)
	}
	if _, err = grant(next); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("unblocking revived access")
	}
	token(refreshForm(next), 400)
	next = doGrant()
	staleProof := proof()
	otherLine := seedSender(a, "12025550103")
	if err = repo.ChangeMessagingClient(ctx, a, user, c.ID, "", "", otherLine, repository.MCPClientSettings{}); err != nil {
		t.Fatal(err)
	}
	if callConsent("POST", mcpPublicBaseURL, staleProof, "allow").Code != 403 {
		t.Fatal("sender change kept an obsolete consent page valid")
	}
	if g, err := grant(next); err != nil || g.Scope != "mcp:read mcp:send" {
		t.Fatal("sender change invalidated existing direct consent")
	}
	pending := callConsent("POST", mcpPublicBaseURL, proof(), "allow")
	pendingURL, _ := url.Parse(pending.Header().Get("Location"))
	if pendingURL.Query().Get("code") == "" {
		t.Fatal("expected pending authorization code")
	}
	if err = repo.ChangeMessagingClient(ctx, a, user, c.ID, "", "", &repository.MCPSenderSelection{}, repository.MCPClientSettings{}); err != nil {
		t.Fatal(err)
	}
	if g, err := grant(next); err != nil || g.Scope != "mcp:read" {
		t.Fatal("removing sender failed to downgrade live access")
	}
	if err = repo.ChangeMessagingClient(ctx, a, user, c.ID, "", "", line, repository.MCPClientSettings{}); err != nil {
		t.Fatal(err)
	}
	token(codeForm(pendingURL.Query().Get("code")), 400)
	if g, err := grant(next); err != nil || g.Scope != "mcp:read" {
		t.Fatal("re-enabling sender upgraded live access")
	}
	widened := refreshForm(next)
	widened.Set("scope", "mcp:read mcp:send")
	token(widened, 400)
	rotated := token(refreshForm(next), 200)
	if g, err := grant(rotated); err != nil || g.Scope != "mcp:read" {
		t.Fatal("refresh upgraded scope after sender removal")
	}
	next = doGrant()
	if err = repo.ChangeMessagingClient(ctx, a, user, c.ID, "revoked", "", nil, repository.MCPClientSettings{}); err != nil {
		t.Fatal(err)
	}
	if err = repo.ChangeMessagingClient(ctx, a, user, c.ID, "active", "", nil, repository.MCPClientSettings{}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("revoked client revived")
	}
	token(refreshForm(next), 400)
	if rows, err := repo.ListMessagingSessions(ctx, b); err != nil || len(rows) != 0 {
		t.Fatal("cross-account session listing")
	}
	if rows, err := repo.ListMessagingAudit(ctx, b); err != nil || len(rows) != 0 {
		t.Fatal("cross-account audit listing")
	}
	// Model an installation containing a legacy connection alongside the new one, then replay migration twice.
	legacy := uuid.New()
	exec(`INSERT INTO mcp_clients(id,name,token_hash) VALUES($1,'legacy QA','synthetic-hash')`, legacy)
	exec(`INSERT INTO mcp_client_accounts(client_id,account_id) VALUES($1,$2)`, legacy, b)
	exec(`DELETE FROM app_data_migrations WHERE key IN ('mcp_messaging_oauth_cutover_v1','mcp_direct_send_cutover_v1')`)
	survivor, err := repo.CreateMessagingClient(ctx, a, user, "<ChatGPT QA>", cb, nil, repository.MCPClientSettings{})
	if err != nil {
		t.Fatal(err)
	}
	q.Set("client_id", survivor.ID.String())
	q.Set("scope", "mcp:read")
	legacyPair := doGrant()
	exec(`UPDATE mcp_clients SET allow_write=TRUE WHERE id=$1`, survivor.ID)
	for _, table := range []string{"mcp_sessions", "mcp_oauth_tokens", "mcp_oauth_refresh_tokens"} {
		exec("UPDATE "+table+" SET scope='mcp:read mcp:write' WHERE client_id=$1", survivor.ID)
	}
	for i := 0; i < 2; i++ {
		if err = database.Migrate(db); err != nil {
			t.Fatal(err)
		}
	}
	var retired bool
	if err = db.QueryRow(ctx, `SELECT status='revoked' AND NOT EXISTS(SELECT FROM mcp_client_accounts WHERE client_id=$1) FROM mcp_clients WHERE id=$1`, legacy).Scan(&retired); err != nil || !retired {
		t.Fatal("legacy connection not retired")
	}
	if g, e := grant(legacyPair); e != nil || g.Scope != "mcp:read" {
		t.Fatal("legacy access did not migrate to read-only")
	}
	if err = repo.ChangeMessagingClient(ctx, a, user, survivor.ID, "", "", line, repository.MCPClientSettings{}); err != nil {
		t.Fatal(err)
	}
	legacyForm := refreshForm(legacyPair)
	legacyForm.Set("client_id", survivor.ID.String())
	if refreshed := token(legacyForm, 200); refreshed["scope"] != "mcp:read" {
		t.Fatal("legacy refresh gained direct sending")
	}
	if _, err = repo.ActiveMessagingClient(ctx, survivor.ID); err != nil {
		t.Fatal("new connection retired on restart")
	}
}
