package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/pkg/config"
)

func TestMetaStudioHTTPAndQueue(t *testing.T) {
	db := providerTestDB(t, "CLARIN_META_TEST_DATABASE_URL")
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	account, other, user, second, role := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec("INSERT INTO accounts(id,name) VALUES($1,'Meta'),($2,'Other')", account, other)
	for _, u := range []uuid.UUID{user, second} {
		exec("INSERT INTO users(id,account_id,username,email,password_hash,is_active) VALUES($1,$2,$3,$4,'synthetic',true)", u, account, u.String(), u.String()+"@example.invalid")
		exec("INSERT INTO user_accounts(account_id,user_id,role) VALUES($1,$3,'admin'),($2,$3,'admin')", account, other, u)
	}
	exec(`INSERT INTO roles(id,name,permissions) VALUES($1,'Meta QA',ARRAY['meta'])`, role)
	isActive := true
	const token = "synthetic-ads-token"
	const secret = "synthetic-ads-private"
	const exampleTitle = "Prueba de temporada"
	const pageToken = "fixture-page-token"
	var writes, socialWrites, reads atomic.Int32
	var unknown, revokeDuringInit, revokeDuringPageLookup atomic.Bool
	transport := &http.Client{Transport: providerTestTransport(func(r *http.Request) (*http.Response, error) {
		reply := func(data string) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(data))}, nil
		}
		if r.URL.Scheme != "https" {
			t.Error("insecure endpoint")
		}
		if r.URL.Host == "graph.facebook.com" {
			switch r.URL.Path {
			case "/v27.0/oauth/access_token":
				if r.ParseForm() != nil || r.Form.Get("code") != "one-time-code" || r.Form.Get("code_verifier") == "" || r.Form.Has("client_secret") {
					t.Error("oauth exchange")
				}
				return reply(`{"access_token":"synthetic-ads-token","expires_in":3600}`)
			case "/v27.0/me/accounts":
				if revokeDuringPageLookup.Swap(false) {
					exec("UPDATE user_accounts SET role='agent',role_id=$1 WHERE user_id=$2 AND account_id=$3", role, user, account)
				}
				return reply(`{"data":[{"id":"555","name":"Taller","tasks":["CREATE_CONTENT"],"access_token":"fixture-page-token","instagram_business_account":{"id":"666","username":"taller"}}]}`)
			case "/v27.0/555/feed":
				if r.Header.Get("Authorization") != "Bearer "+pageToken || r.Method != "POST" || r.ParseForm() != nil || r.Form.Get("message") != "Texto de prueba privado" {
					t.Error("unexpected social post")
				}
				socialWrites.Add(1)
				return reply(`{"id":"555_100"}`)
			}
		}
		if r.URL.Host != "mcp.facebook.com" || r.URL.Path != "/ads" || r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("bad destination %s", r.URL.Path)
			return nil, errors.New("unexpected destination")
		}
		var rpc struct {
			ID     int
			Method string
			Params struct {
				Name      string
				Arguments map[string]any
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&rpc); err != nil {
			return nil, err
		}
		switch rpc.Method {
		case "initialize":
			if revokeDuringInit.Swap(false) {
				exec("UPDATE user_accounts SET role='agent',role_id=$1 WHERE user_id=$2 AND account_id=$3", role, user, account)
			}
			return reply(`{"jsonrpc":"2.0","id":1,"error":{"code":-32601}}`)
		case "tools/list":
			return reply(`{"jsonrpc":"2.0","id":2,"result":{"tools":[
			{"name":"ads_create_campaign","inputSchema":{"type":"object","required":["name"],"properties":{"name":{"type":"string"}}}},
			{"name":"ads_activate_entity","inputSchema":{"type":"object","required":["id"]}},
			{"name":"ads_get_ad_accounts","inputSchema":{"type":"object"}}]}}`)
		case "tools/call":
			switch rpc.Params.Name {
			case "ads_get_ad_accounts":
				reads.Add(1)
			case "ads_create_campaign", "ads_activate_entity":
				writes.Add(1)
			default:
				t.Error("unknown tool")
			}
			if unknown.Load() {
				return nil, errors.New("network timeout " + token)
			}
			return reply(`{"jsonrpc":"2.0","id":2,"result":{"structuredContent":{"id":"789","access_token":"synthetic-ads-token"}}}`)
		}
		return nil, errors.New("invalid RPC")
	})}
	app := fiber.New()
	s := &Server{app: app, repos: repository.NewRepositories(db), cfg: &config.Config{PublicURL: "https://example.org", MetaGraphVersion: "v27.0", MetaAdsAppID: "100001", MetaSocialAppID: "100002", MetaSocialAppSecret: secret, MetaStudioKey: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x77}, 32))}}
	s.metaStudio = s.newMetaStudio()
	m := s.metaStudio
	m.oauth.HTTP, m.ads.HTTP, m.social.HTTP = transport, transport, transport
	m.access = func(_ context.Context, a uuid.UUID) (bool, error) { return isActive && a == account, nil }
	app.Get("/api/meta/oauth/callback", m.callback)
	protected := app.Group("/api", func(c *fiber.Ctx) error {
		claims := &service.JWTClaims{UserID: uuid.MustParse(c.Get("fixture-user")), AccountID: uuid.MustParse(c.Get("fixture-account")), Role: "admin", Permissions: []string{domain.PermAll}}
		c.Locals("user_id", claims.UserID)
		c.Locals("account_id", claims.AccountID)
		c.Locals("claims", claims)
		c.Locals("auth_session", service.AuthSessionSnapshot{AccountID: claims.AccountID, Scope: c.Get("fixture-session")})
		return c.Next()
	})
	s.registerMetaRoutes(protected)
	a := repository.MetaActor{Account: account, User: user, Session: "session-one"}
	actorHeader := func(a repository.MetaActor) string {
		return "Clarin-Meta-" + a.Account.String() + "-" + a.User.String()
	}
	call := func(actor repository.MetaActor, path string, body any, status int) map[string]any {
		t.Helper()
		method := "GET"
		var payload []byte
		if body != nil {
			method = "POST"
			payload, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, "https://example.org/api/meta"+path, bytes.NewReader(payload))
		req.Header.Set("fixture-account", actor.Account.String())
		req.Header.Set("fixture-user", actor.User.String())
		req.Header.Set("fixture-session", actor.Session)
		req.Header.Set("X-Requested-With", actorHeader(actor))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req, 10000)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != status {
			t.Fatalf("%s expected %d got %d (%s)", path, status, resp.StatusCode, b)
		}
		for _, bad := range []string{token, secret, pageToken, "one-time-code", "code_verifier", "session-one"} {
			if bytes.Contains(b, []byte(bad)) {
				t.Fatal("sensitive output", path)
			}
		}
		var out map[string]any
		if err = json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	alt := a
	alt.Account = other
	peer := a
	peer.User = second
	// Deleting and inviting the same IDs again must not revive a previous authorization.
	previous := peer
	previous.Membership, _, _, _ = m.store.Membership(ctx, peer)
	exec("DELETE FROM user_accounts WHERE user_id=$1 AND account_id=$2", second, account)
	exec("INSERT INTO user_accounts(account_id,user_id,role) VALUES($1,$2,'admin')", account, second)
	if !errors.Is(m.store.Replace(ctx, previous, "ads", uuid.Nil, nil), repository.ErrMetaConflict) {
		t.Fatal("stale membership reused")
	}
	session := a
	session.Session = "session-two"
	invalid := a
	invalid.Session = ""
	call(invalid, "", nil, 401)
	if call(a, "", nil, 200)["ready"] != true {
		t.Fatal("not ready")
	}
	target := call(a, "/oauth", fiber.Map{"provider": "ads", "write": true}, 200)["url"].(string)
	u, _ := url.Parse(target)
	callback := func(state string) string {
		t.Helper()
		resp, err := app.Test(httptest.NewRequest("GET", "https://example.org/api/meta/oauth/callback?state="+state+"&code=one-time-code", nil), 5000)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		loc := resp.Header.Get("Location")
		if resp.StatusCode != 303 || !strings.HasPrefix(loc, "/dashboard/meta#autorizacion=") || strings.Contains(loc, "one-time-code") || resp.Header.Get("Referrer-Policy") != "no-referrer" {
			t.Fatal("unsafe callback")
		}
		return strings.TrimPrefix(loc, "/dashboard/meta#autorizacion=")
	}
	receipt := callback(u.Query().Get("state"))
	if receipt == "cancelada" || callback(u.Query().Get("state")) != "cancelada" || callback("bad") != "cancelada" {
		t.Fatal("callback replay")
	}
	finish := fiber.Map{"receipt": receipt}
	for _, wrong := range []repository.MetaActor{session, peer, alt} {
		call(wrong, "/oauth/finish", finish, 409)
	}
	call(a, "/oauth/finish", finish, 200)
	call(a, "/oauth/finish", finish, 409)
	for _, wrong := range []repository.MetaActor{peer, alt} {
		if len(call(wrong, "", nil, 200)["connections"].([]any)) > 0 {
			t.Fatal("crossed account or operator")
		}
	}
	conn, err := m.store.Connection(ctx, a, "ads")
	if err != nil || bytes.Contains(conn.Secret, []byte(token)) || bytes.Contains(conn.Catalog, []byte("ads_get_ad_accounts")) {
		t.Fatal("secret or catalog at rest", err)
	}
	if _, err = m.store.Open(peer, "token:ads", conn.Version, conn.Secret); err == nil {
		t.Fatal("cross-actor ciphertext")
	}
	call(a, "/catalog?provider=ads&generation="+conn.Version.String(), nil, 200)
	call(alt, "/catalog?provider=ads&generation="+conn.Version.String(), nil, 403)
	call(a, "/refresh", fiber.Map{"provider": "ads", "generation": conn.Version}, 200)
	query := fiber.Map{"generation": conn.Version, "action": "ads_get_ad_accounts", "arguments": fiber.Map{}}
	call(a, "/query", query, 200)
	query["action"] = "ads_activate_entity"
	call(a, "/query", query, 400)
	if reads.Load() != 1 || writes.Load() != 0 {
		t.Fatal("unexpected remote change")
	}
	review := func(action string) repository.MetaOperation {
		t.Helper()
		id := uuid.New()
		in := fiber.Map{"id": id, "provider": "ads", "action": action, "title": exampleTitle, "arguments": fiber.Map{"name": "Mi texto privado", "id": "777"}, "generation": conn.Version}
		call(a, "/operations", in, 200)
		call(a, "/operations", in, 409)
		in["review"] = true
		in["revision"] = 1
		call(a, "/operations", in, 200)
		op, err := m.store.Operation(ctx, a, id)
		if err != nil || op.State != "review" || op.Revision != 2 || bytes.Contains(op.Content, []byte("Mi texto privado")) {
			t.Fatal("bad review", err)
		}
		var sealed []byte
		if e := db.QueryRow(ctx, "SELECT title FROM meta_studio_operations WHERE id=$1", id).Scan(&sealed); e != nil || bytes.Contains(sealed, []byte(exampleTitle)) || op.Title != exampleTitle {
			t.Fatal("title was not protected")
		}
		return op
	}
	opPath := func(o repository.MetaOperation) string { return "/operations/" + o.ID.String() }
	o := review("ads_activate_entity")
	firstAd := o.ID
	path := opPath(o)
	call(peer, path, nil, 404)
	call(alt, path, nil, 404)
	approve := fiber.Map{"revision": 2, "confirm": true}
	call(a, path+"/confirm", approve, 422)
	approve["phrase"] = "AUTORIZAR GASTO"
	call(session, path+"/confirm", approve, 409)
	call(a, path+"/confirm", approve, 200)
	call(a, path+"/confirm", approve, 409)
	if writes.Load() != 0 {
		t.Fatal("write in request handler")
	}
	var wg sync.WaitGroup
	jobs := make(chan repository.MetaOperation, 10)
	for i := 0; i < 10; i++ {
		wg.Go(func() {
			obj, err := m.store.Claim(ctx)
			if err == nil {
				jobs <- obj
			} else if !errors.Is(err, pgx.ErrNoRows) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if len(jobs) != 1 {
		t.Fatalf("claim count %d", len(jobs))
	}
	m.execute(ctx, <-jobs)
	o, err = m.store.Operation(ctx, a, o.ID)
	if err != nil || o.State != "completed" || writes.Load() != 1 || bytes.Contains(o.Result, []byte("789")) {
		t.Fatal("failed execution", o.State, err)
	}
	if got := call(a, path, nil, 200)["result"].(map[string]any)["data"].(map[string]any)["id"]; got != "789" {
		t.Fatal(got)
	}
	claim := func() repository.MetaOperation {
		t.Helper()
		o, err := m.store.Claim(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	approve = fiber.Map{"revision": 2, "confirm": true}
	for _, mode := range []string{"revoked", "before-call", "suspended", "unknown", "crashed", "late", "rotated"} {
		o = review("ads_create_campaign")
		call(a, opPath(o)+"/confirm", approve, 200)
		switch mode {
		case "revoked":
			exec("UPDATE user_accounts SET role='agent',role_id=$1 WHERE user_id=$2 AND account_id=$3", role, user, account)
			if call(a, "", nil, 200)["can_publish"] != false {
				t.Fatal("stale admin")
			}
			call(a, "/connect", fiber.Map{"write": true, "provider": "ads", "token": token}, 403)
			m.execute(ctx, claim())
			exec("UPDATE user_accounts SET role='admin',role_id=NULL WHERE user_id=$1 AND account_id=$2", user, account)
		case "before-call":
			revokeDuringInit.Store(true)
			m.execute(ctx, claim())
			if revokeDuringInit.Load() {
				t.Fatal("expected final authorization check after initialize")
			}
			exec("UPDATE user_accounts SET role='admin',role_id=NULL WHERE user_id=$1 AND account_id=$2", user, account)
		case "suspended":
			isActive = false
			m.execute(ctx, claim())
			isActive = true
		case "late":
			exec("UPDATE meta_studio_operations SET approved_at=now()-interval '1 day' WHERE id=$1", o.ID)
			m.execute(ctx, claim())
		case "unknown":
			unknown.Store(true)
			m.execute(ctx, claim())
			unknown.Store(false)
		case "crashed":
			claim()
			exec("UPDATE meta_studio_operations SET updated_at=now()-interval '5 minutes' WHERE id=$1", o.ID)
			if err = m.store.Maintain(ctx); err != nil {
				t.Fatal(err)
			}
		case "rotated":
			call(a, "/connect", fiber.Map{"provider": "ads", "token": token, "write": true}, 409)
			call(a, "/connect", fiber.Map{"provider": "ads", "token": token, "write": true, "generation": conn.Version}, 200)
			call(a, "/disconnect", fiber.Map{"provider": "ads", "generation": conn.Version}, 409)
		}
		op, err := m.store.Operation(ctx, a, o.ID)
		want := map[string]string{"unknown": "unknown", "crashed": "unknown", "rotated": "cancelled"}[mode]
		if want == "" {
			want = "failed"
		}
		if err != nil || op.State != want {
			t.Fatal(mode, op.State, want, err)
		}
		if _, err = m.store.Claim(ctx); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal("unwanted retry", mode)
		}
	}
	if writes.Load() != 2 {
		t.Fatal(writes.Load())
	}
	call(a, "/connect", fiber.Map{"provider": "social", "token": token, "write": true}, 200)
	conn, err = m.store.Connection(ctx, a, "social")
	if err != nil {
		t.Fatal(err)
	}
	post := fiber.Map{"platform": "facebook", "format": "text", "text": "Texto de prueba privado", "page_id": "666"}
	request := fiber.Map{"provider": "social", "generation": conn.Version, "id": uuid.New(), "title": "Mensaje del taller", "post": post, "action": "publish", "review": true}
	call(a, "/operations", request, 409)
	post["page_id"] = "555"
	request["scheduled_at"] = time.Now().Add(48 * time.Hour)
	call(a, "/operations", request, 200)
	path = "/operations/" + request["id"].(uuid.UUID).String()
	call(a, path+"/confirm", fiber.Map{"confirm": true, "revision": 1}, 200)
	if _, err = m.store.Claim(ctx); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("published early")
	}
	now := time.Now().UTC()
	week := "/agenda?from=" + now.Format(time.RFC3339Nano) + "&until=" + now.Add(7*24*time.Hour).Format(time.RFC3339Nano)
	if len(call(a, week, nil, 200)["operations"].([]any)) != 1 || len(call(alt, week, nil, 200)["operations"].([]any)) != 0 || len(call(peer, week, nil, 200)["operations"].([]any)) != 0 {
		t.Fatal("agenda owner scope")
	}
	beforeAds, beforeSocial := writes.Load(), socialWrites.Load()
	checkMetaPlanGrouping(t, m.store, call, a, alt, peer, firstAd, request["id"].(uuid.UUID))
	if beforeAds != writes.Load() || beforeSocial != socialWrites.Load() {
		t.Fatal("local plan touched Meta")
	}
	call(a, week+"&after=invalid", nil, 400)
	call(a, "/agenda?from=2027-01-01T00:00:00Z&until=2027-02-01T00:00:00Z", nil, 400)
	call(alt, path+"/cancel", fiber.Map{"revision": 2}, 409)
	call(a, path+"/cancel", fiber.Map{"revision": 2}, 200)
	if len(call(a, week, nil, 200)["operations"].([]any)) != 0 {
		t.Fatal("cancelled entry in agenda")
	}
	delete(request, "scheduled_at")
	request["id"] = uuid.New()
	call(a, "/operations", request, 200)
	path = "/operations/" + request["id"].(uuid.UUID).String()
	call(a, path+"/confirm", fiber.Map{"confirm": true, "revision": 1}, 200)
	m.execute(ctx, claim())
	out := call(a, path, nil, 200)
	if fmt.Sprint(out["result"]) != "map[id:555_100 platform:facebook]" || socialWrites.Load() != 1 {
		t.Fatal(out)
	}
	if _, ok := out["content"].(map[string]any)["post"].(map[string]any)["media"].([]any); !ok {
		t.Fatal("missing empty media list")
	}
	socialJob := func() repository.MetaOperation {
		t.Helper()
		request["id"] = uuid.New()
		call(a, "/operations", request, 200)
		path = "/operations/" + request["id"].(uuid.UUID).String()
		call(a, path+"/confirm", fiber.Map{"confirm": true, "revision": 1}, 200)
		return claim()
	}
	changed := socialJob()
	revokeDuringPageLookup.Store(true)
	m.execute(ctx, changed)
	if revoked, e := m.store.Operation(ctx, a, changed.ID); e != nil || revoked.State != "failed" || revokeDuringPageLookup.Load() || socialWrites.Load() != 1 {
		t.Fatal("late organic revocation", revoked.State, e)
	}
	exec("UPDATE user_accounts SET role='admin',role_id=NULL WHERE user_id=$1 AND account_id=$2", user, account)
	// Meta has already accepted a reel and the next worker may only read its status.
	pending := socialJob()
	pending.AwaitingConfirmation, pending.State, pending.Progress = true, "waiting", []byte("sent")
	if err = m.store.Finish(ctx, pending, time.Minute); err != nil {
		t.Fatal(err)
	}
	waiting, err := m.store.Operation(ctx, a, pending.ID)
	if err != nil || !waiting.AwaitingConfirmation {
		t.Fatal("missing pending confirmation")
	}
	call(a, path+"/cancel", fiber.Map{"revision": waiting.Revision}, 409)
	call(a, "/disconnect", fiber.Map{"provider": "social", "generation": conn.Version}, 200)
	if lost, e := m.store.Operation(ctx, a, pending.ID); e != nil || lost.State != "unknown" || lost.AwaitingConfirmation {
		t.Fatal("cancellation reported after submission", lost.State, e)
	}
	call(a, "/operations?before=invalid", nil, 400)
	call(a, "/operations", nil, 200)
	exec("DELETE FROM user_accounts WHERE user_id=$1 AND account_id=$2", user, account)
	call(a, "", nil, 403)
	if list, err := m.store.Connections(ctx, a); err != nil || len(list) > 0 {
		t.Fatal("credentials survived membership", err)
	}
	if _, err = m.store.Operation(ctx, a, request["id"].(uuid.UUID)); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("queue survived membership", err)
	}
	if plans, e := m.store.Plans(ctx, a, 20, metaFuture, uuid.Nil); e != nil || len(plans) > 0 {
		t.Fatal("plans survived membership", e)
	}
}
