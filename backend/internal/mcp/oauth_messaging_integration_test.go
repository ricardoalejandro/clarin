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
	s := New(repos, service.NewServices(repos, nil, nil), "qa-only", "test")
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
