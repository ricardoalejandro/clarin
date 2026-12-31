package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/ws"
)

func TestChatRequestParameters(t *testing.T) {
	app := fiber.New()
	app.Get("/requests", func(c *fiber.Ctx) error {
		_, valid := parseChatRequestQuery(c)
		if !valid {
			return fiber.ErrBadRequest
		}
		return c.SendStatus(200)
	})
	app.Get("/chats", func(c *fiber.Ctx) error {
		var f domain.ChatFilter
		if validateChatFilters(c, &f) != nil || !f.RequestsOnly {
			return fiber.ErrBadRequest
		}
		return c.SendStatus(200)
	})
	for query, want := range map[string]int{
		"/requests?state=pending&date=2031-01-18":               200,
		"/requests?activity=example&kind=change&state=reviewed": 200,
		"/requests?state=all&device_id=" + uuid.NewString():     200,
		"/requests?state=draft":                                 400, "/requests?state=all&state=pending": 400,
		"/requests?activity=" + strings.Repeat("a", 200): 200, "/requests?activity=" + strings.Repeat("a", 201): 400,
		"/requests?date=2030-02-31": 400, "/requests?activity=": 400,
		"/requests?bot_id=bad": 400, "/requests?device_id=" + uuid.Nil.String(): 400,
		"/requests?cursor=oops": 400, "/requests?kind=confirmed": 400,
		"/requests?account_id=" + uuid.NewString(): 400, "/requests?limit=800": 400,
		"/chats?requests_only=true": 200, "/chats?requests_only=invalid": 400,
		"/chats?requests_only=1&requests_only=false": 400,
	} {
		response, err := app.Test(httptest.NewRequest("GET", query, nil))
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != want {
			t.Errorf("invalid parameter handling %s got %d want %d", query, response.StatusCode, want)
		}
	}
}

// Real Fiber handlers, permissions, repository transactions and WebSocket
// delivery. No provider transport, no real account or production connection.
func TestChatRequestsIntegration(t *testing.T) {
	db := newFunctionalIntegrityIntegrationDB(t, "CLARIN_RUN_CHAT_REQUESTS_INTEGRATION", "clarin_chat_requests_qa_")
	ctx := context.Background()
	repos := repository.NewRepositories(db)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	check := func(sql string, args ...any) {
		t.Helper()
		var ok bool
		if err := db.QueryRow(ctx, sql, args...).Scan(&ok); err != nil || !ok {
			t.Fatalf("database invariant failed: %v", err)
		}
	}
	account, other, admin, operator, role := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO accounts(id,name) VALUES($1,'Requests QA'),($2,'Other QA')`, account, other)
	exec(`INSERT INTO roles(id,name,permissions) VALUES($1,'Chat operator',ARRAY['chats'])`, role)
	for _, u := range []uuid.UUID{admin, operator} {
		exec(`INSERT INTO users(id,account_id,username,email,password_hash,display_name,is_active)
			VALUES($1,$2,$3,$4,'synthetic','Equipo QA',true)`, u, account, u.String(), u.String()+"@example.invalid")
		exec(`INSERT INTO user_accounts(account_id,user_id,role) VALUES($1,$2,'admin')`, account, u)
	}
	exec("INSERT INTO user_accounts(account_id,user_id,role) VALUES($1,$2,'admin')", other, admin)
	exec("UPDATE user_accounts SET role='agent',role_id=$1 WHERE user_id=$2", role, operator)
	owner, line, cloud, contact, chat, cloudChat, bot, group := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO devices(id,account_id,name,provider,status)
		VALUES($1,$3,'Línea QR','whatsapp_web','disconnected'),($2,$3,'Línea API','whatsapp_cloud_api','connected')`, line, cloud, account)
	exec(`INSERT INTO whatsapp_conversation_owners(id,account_id,own_pn) VALUES($1,$2,'15550100022@s.whatsapp.net')`, owner, account)
	exec(`INSERT INTO whatsapp_device_owner_epochs(account_id,device_id,owner_id,session_fingerprint) VALUES($1,$2,$3,'fixture')`, account, line, owner)
	exec(`INSERT INTO contacts(id,account_id,name,jid) VALUES($1,$2,'Equipo','1222222222@lid')`, contact, account)
	exec(`INSERT INTO chats(id,account_id,contact_id,device_id,name,jid,channel_key,whatsapp_owner_id,binding_state,binding_revision,unread_count,last_message_at,waiting_since)
		VALUES($1,$2,$3,$4,'Equipo','1222222222@lid','whatsapp_web_owner:'||$5::uuid::text,$5,'verified_continuity',4,0,now(),now())`, chat, account, contact, line, owner)
	exec(`INSERT INTO chats(id,account_id,contact_id,device_id,name,jid,channel_key,last_message_at,binding_revision)
		VALUES($1,$2,$3,$4,'Equipo','15550100003@s.whatsapp.net','whatsapp_cloud_api:'||$4::uuid::text,now(),4)`, cloudChat, account, contact, cloud)
	exec(`INSERT INTO ai_bots(account_id,id,profile,updated_by) VALUES($1,$2,'{"name":"Asistente QA"}',$3)`, account, bot, admin)

	hub := ws.NewHub()
	listen := func(tenant uuid.UUID, permission string) chan []byte {
		sink := make(chan []byte, 16)
		c := &ws.Client{ID: uuid.NewString(), AccountID: tenant, UserID: uuid.New(), Send: sink, Permissions: map[string]bool{permission: true}}
		if !hub.RegisterAtAuthorityEpoch(c, hub.AuthorityEpoch(tenant, c.UserID)) {
			t.Fatal("socket not registered")
		}
		return sink
	}
	allowed, denied, foreign := listen(account, domain.PermChats), listen(account, domain.PermContacts), listen(other, domain.PermChats)
	defer hub.DisconnectAccountForAuthority(account)
	defer hub.DisconnectAccountForAuthority(other)
	go hub.Run()
	server := &Server{repos: repos, hub: hub, services: service.NewServices(repos, nil, hub)}
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		tenant, _ := uuid.Parse(c.Get("test-account"))
		user, _ := uuid.Parse(c.Get("test-user"))
		c.Locals("account_id", tenant)
		c.Locals("user_id", user)
		c.Locals("claims", &service.JWTClaims{UserID: user, AccountID: tenant, Role: "agent", Permissions: []string{domain.PermChats}, SessionID: "browser"})
		c.Locals("auth_session", service.AuthSessionSnapshot{AccountID: tenant, Scope: "session-qa"})
		return c.Next()
	})
	chats := app.Group("/api/chats", server.requirePermission(domain.PermChats))
	chats.Get("/", server.handleGetChats)
	server.registerChatRequestRoutes(chats)
	call := func(tenant, user uuid.UUID, path, body string, want int, headers ...[2]string) []byte {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req := httptest.NewRequest(method, "/api/chats"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("test-account", tenant.String())
		req.Header.Set("test-user", user.String())
		req.Header.Set("X-Chat-User-ID", user.String())
		req.Header.Set("X-Chat-Account-ID", tenant.String())
		req.Header.Set("X-Chat-Session-Scope", "session-qa")
		for _, change := range headers {
			req.Header.Set(change[0], change[1])
		}
		response, err := app.Test(req, 10000)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		raw, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode != want {
			t.Fatalf("route %s got %d want %d (%v)", path, response.StatusCode, want, err)
		}
		if strings.Contains(path, "/requests") && !strings.Contains(response.Header.Get("Cache-Control"), "no-store") {
			t.Fatal("private response is cacheable")
		}
		return raw
	}
	view := func(path string) repository.ChatRequestPage {
		t.Helper()
		var result struct{ Data repository.ChatRequestPage }
		if err := json.Unmarshal(call(account, operator, path, "", 200), &result); err != nil {
			t.Fatal(err)
		}
		return result.Data
	}
	stats := func(people, conversations int) {
		t.Helper()
		page := view("/requests?state=pending")
		if page.Total != people || page.Chats != conversations || page.Pending != people || len(page.Rows) != people {
			t.Fatalf("expected %d participants in %d chats, got %d in %d", people, conversations, page.Total, page.Chats)
		}
	}
	markers := func(provider string, people int, id uuid.UUID) {
		t.Helper()
		body := call(account, admin, "/requests/summary?provider="+provider+"&chat_ids="+chat.String(), "", 200)
		var r struct{ Data repository.ChatRequestMarkers }
		if err := json.Unmarshal(body, &r); err != nil || r.Data.People != people || r.Data.Counts[id] != people || r.Data.Chats != min(1, people) {
			t.Fatalf("marker mismatch %v", err)
		}
		if strings.Contains(string(body), "example.invalid") || strings.Contains(string(body), "full_name") {
			t.Fatal("marker leaked participant data")
		}
	}
	filter := func(total int) {
		t.Helper()
		var r struct {
			Total int
			Chats []domain.Chat
		}
		if err := json.Unmarshal(call(account, operator, "?requests_only=true&kind=all&pagination=cursor", "", 200), &r); err != nil || r.Total != total || len(r.Chats) != total || (total == 1 && r.Chats[0].ID != chat) {
			t.Fatal("wrong membership in Requests filter")
		}
	}
	create := func(id, target uuid.UUID, state, role string) {
		t.Helper()
		exec(`INSERT INTO ai_chat_requests(account_id,id,scope_id,bot_id,publication_id,device_id,chat_id,contact_id,binding_revision,group_id,activity_key,activity_name,session_label,role,fields,state,expires_at)
			SELECT c.account_id,$1,sha256(convert_to(c.id::text,'utf8')),$2,gen_random_uuid(),c.device_id,c.id,c.contact_id,c.binding_revision,$3,
			'event-a','Actividad QA','Mañana',$4,'{"full_name":"Participante QA","email":"person@example.invalid","participation_date":"2030-01-18","city":"Iquitos","service":"Taller","quantity":"1"}',
			$5,now()+interval '1 day' FROM chats c WHERE c.account_id=$6 AND c.id=$7`, id, bot, group, role, state, account, target)
	}
	path := "/" + chat.String() + "/requests"
	p1, p2, expired, cloudID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	stats(0, 0)
	markers("whatsapp_web", 0, chat)
	filter(0)
	create(p1, chat, "pending", "primary")
	create(p2, chat, "draft", "companion")
	create(expired, chat, "draft", "companion")
	exec("UPDATE ai_chat_requests SET expires_at=now()-interval '1 second' WHERE account_id=$1 AND id=$2", account, expired)
	stats(1, 1)
	if options := string(call(account, operator, "/requests/filters", "", 200)); !strings.Contains(options, "Actividad QA") || strings.Contains(options, "example.invalid") {
		t.Fatal("filter choices missing or leaking participant data")
	}
	markers("whatsapp_web", 1, chat)
	filter(1)
	if page := view(path); page.Total != 2 || page.Pending != 1 {
		t.Fatal("draft not correctly scoped to chat")
	}
	if page := view("/requests?state=all"); page.Total != 1 || page.Rows[0].Fields.City != "Iquitos" || page.Rows[0].Fields.Service != "Taller" || page.Rows[0].Fields.Quantity != "1" {
		t.Fatal("incomplete request exposed in inbox")
	}
	exec("UPDATE ai_chat_requests SET state='pending',revision=2 WHERE account_id=$1 AND id=$2", account, p2)
	stats(2, 1)
	markers("whatsapp_web", 2, chat)
	first := view("/requests?limit=1")
	next := view("/requests?limit=1&cursor=" + url.QueryEscape(first.Next))
	if first.Next == "" || next.Next != "" || next.Rows[0].ID == first.Rows[0].ID {
		t.Fatal("unstable pagination")
	}
	if view("/requests?date=2030-01-18&kind=registration&activity=event-a&device_id="+line.String()+"&bot_id="+bot.String()).Total != 2 ||
		view("/requests?kind=change").Total != 0 {
		t.Fatal("request filters broadened")
	}
	body := func(revision int, op uuid.UUID) string {
		return fmt.Sprintf(`{"expected_revision":%d,"operation_id":"%s"}`, revision, op)
	}
	action := func(id uuid.UUID) string { return path + "/" + id.String() + "/review" }
	op := uuid.New()
	for _, header := range [][2]string{
		{"X-Chat-Account-ID", other.String()}, {"X-Chat-User-ID", admin.String()},
		{"X-Chat-Session-Scope", "prior-session"}, {"X-Chat-Session-Scope", ""},
	} {
		call(account, operator, "/requests", "", 403, header)
		call(account, operator, action(p1), body(1, op), 403, header)
	}
	call(other, admin, action(p1), body(1, op), 404)
	if strings.Contains(string(call(other, admin, path, "", 200)), "example.invalid") {
		t.Fatal("foreign participant was visible")
	}
	call(account, admin, "/"+cloudChat.String()+"/requests/"+p1.String()+"/review", body(1, op), 404)
	call(account, admin, action(p1), body(2, op), 409)
	call(account, admin, action(p1), `{"state":"reviewed"}`, 400)
	exec("UPDATE roles SET permissions=ARRAY['contacts'] WHERE id=$1", role)
	for _, route := range []string{path, "/requests", "/requests/summary", "/requests/filters"} {
		call(account, operator, route, "", 403)
	}
	call(account, operator, action(p1), body(1, op), 403)
	filter(0)
	exec("UPDATE roles SET permissions=ARRAY['chats'] WHERE id=$1", role)
	result := call(account, operator, action(p1), body(1, op), 200)
	if !strings.Contains(string(result), `"pending":1`) || !strings.Contains(string(result), `"reviewer":"Equipo QA"`) {
		t.Fatal("missing review receipt")
	}
	stats(1, 1)
	markers("whatsapp_web", 1, chat)
	filter(1)
	if page := view(path); page.Pending != 1 || page.Total != 2 {
		t.Fatal("review removed a participant")
	}
	call(account, operator, action(p2), body(2, op), 409)
	call(account, admin, action(p1), body(1, op), 409)
	select {
	case message := <-allowed:
		raw := string(message)
		if !strings.Contains(raw, "chat_requests_changed") || strings.Contains(raw, "example.invalid") || strings.Contains(raw, "Participante") || strings.Contains(raw, p1.String()) {
			t.Fatal("unexpected WS disclosure")
		}
	case <-time.After(time.Second):
		t.Fatal("no post-commit invalidation")
	}
	if len(foreign) != 0 || len(denied) != 0 {
		t.Fatal("invalidation was emitted to an unauthorized socket")
	}
	race := make(chan error, 2)
	start := make(chan struct{})
	for _, u := range []uuid.UUID{admin, operator} {
		go func() {
			<-start
			_, err := repos.Chat.ReviewChatRequest(ctx, repository.AIBotActor{Account: account, User: u}, chat, p2, uuid.New(), 2)
			race <- err
		}()
	}
	close(start)
	a, b := <-race, <-race
	if !(a == nil && b == repository.ErrChatRequestConflict || b == nil && a == repository.ErrChatRequestConflict) {
		t.Fatalf("concurrent review mismatch (%v,%v)", a, b)
	}
	stats(0, 0)
	markers("whatsapp_web", 0, chat)
	filter(0)
	replay := string(call(account, operator, action(p1), body(1, op), 200))
	if !strings.Contains(replay, `"replayed":true`) || !strings.Contains(replay, `"pending":1`) || len(allowed) != 0 {
		t.Fatal("replay mutated or re-notified the chat")
	}
	check("SELECT count(*)=2 FROM ai_chat_request_reviews WHERE account_id=$1", account)
	check("SELECT waiting_since IS NOT NULL AND unread_count=0 FROM chats WHERE account_id=$1 AND id=$2", account, chat)
	check("SELECT NOT EXISTS (SELECT FROM messages WHERE account_id=$1)", account)
	check("SELECT NOT EXISTS (SELECT FROM ai_agent_handoffs WHERE account_id=$1)", account)
	if page := view("/requests?state=reviewed"); page.Total != 2 || page.Pending != 0 {
		t.Fatal("reviewed tab mismatch")
	}

	// Correct one participant without touching the companion. Identical
	// addresses on another private chat or on Cloud must not link their rows.
	exec("UPDATE ai_chat_requests SET state='pending',kind='change',revision=3,reviewed_by=NULL,reviewed_at=NULL WHERE account_id=$1 AND id=$2", account, p1)
	call(account, operator, action(p1), body(1, op), 409)
	create(cloudID, cloudChat, "pending", "primary")
	stats(2, 2)
	markers("whatsapp_web", 1, chat)
	markers("whatsapp_cloud_api", 1, cloudChat)
	if view(path).Total != 2 || view("/"+cloudChat.String()+"/requests").Total != 1 {
		t.Fatal("participation leaked across chats")
	}
	// Only the original outgoing row can strengthen a receipt. The same
	// contact on a second line must retain its own uncertain delivery.
	notice := uuid.New()
	exec(`INSERT INTO messages(id,account_id,device_id,chat_id,message_id,timestamp,status,is_from_me,is_read)
		VALUES($1,$2,$3,$4,'synthetic-notice',now(),'delivered',true,true)`, notice, account, line, chat)
	exec(`UPDATE ai_chat_requests SET notice_outgoing_id=$1,notice_state='uncertain' WHERE account_id=$2 AND id IN ($3,$4)`, notice, account, p1, cloudID)
	noticeState := func(want string) {
		t.Helper()
		seen := map[uuid.UUID]string{}
		for _, row := range view("/requests").Rows {
			seen[row.ID] = row.Notice
		}
		if seen[p1] != want || seen[cloudID] != "uncertain" {
			t.Fatalf("receipt scope or status mismatch, expected %s", want)
		}
	}
	noticeState("delivered")
	for _, status := range []string{"read", "failed"} {
		exec("UPDATE messages SET status=$1 WHERE account_id=$2 AND id=$3", status, account, notice)
		noticeState(status)
	}
	exec("UPDATE whatsapp_device_owner_epochs SET ended_at=now() WHERE account_id=$1 AND device_id=$2", account, line)
	stats(1, 1)
	markers("whatsapp_web", 0, chat)
	filter(0)
	call(account, admin, action(p1), body(3, uuid.New()), 404)
	exec("UPDATE chats SET binding_revision=5 WHERE account_id=$1 AND id=$2", account, cloudChat)
	stats(0, 0)

	if os.Getenv("CLARIN_BENCH_CHAT_REQUESTS") == "1" {
		measureChatRequests(t, db, repository.AIBotActor{Account: account, User: operator}, bot)
	}
}

// Optional reproducible plan measurement against the disposable fixture. Use
// actual parameterized reads rather than a benchmark-only copy of their SQL.
// Never print statement text, bound parameters, message or participant data.
type chatRequestPlanTrace struct {
	reads []pgx.TraceQueryStartData
}

func (t *chatRequestPlanTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if strings.Contains(q.SQL, "FROM ai_chat_requests") {
		q.Args = append([]any(nil), q.Args...)
		t.reads = append(t.reads, q)
	}
	return ctx
}

func (*chatRequestPlanTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func measureChatRequests(t *testing.T, db *pgxpool.Pool, actor repository.AIBotActor, bot uuid.UUID) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(sql string, args ...any) { t.Helper(); _, err := db.Exec(ctx, sql, args...); must(err) }
	line, owner := uuid.New(), uuid.New()
	exec(`INSERT INTO devices(id,account_id,provider) VALUES($1,$2,'whatsapp_web')`, line, actor.Account)
	exec(`INSERT INTO whatsapp_conversation_owners(id,account_id,own_pn) VALUES($1,$2,'15550100112@s.whatsapp.net')`, owner, actor.Account)
	exec(`INSERT INTO whatsapp_device_owner_epochs(account_id,device_id,owner_id,session_fingerprint) VALUES($1,$2,$3,'benchmark')`, actor.Account, line, owner)
	exec(`WITH people AS (
		INSERT INTO contacts(account_id,jid) SELECT $1,'123456' || i::text || '@lid' FROM generate_series(1,5000) i RETURNING id, jid
	)
	INSERT INTO chats(account_id,contact_id,device_id,jid,channel_key,whatsapp_owner_id,binding_state,binding_revision,last_message_at)
	SELECT $1,p.id,$2,p.jid,'whatsapp_web_owner:'||$3::uuid::text,$3,'verified_continuity',1,now() FROM people p`, actor.Account, line, owner)
	exec(`INSERT INTO ai_chat_requests(account_id,scope_id,bot_id,publication_id,device_id,chat_id,contact_id,binding_revision,group_id,
		activity_key,activity_name,role,state,reviewed_by,reviewed_at,updated_at)
		SELECT c.account_id,sha256(convert_to(c.id::text,'utf8')),$3,$4,c.device_id,c.id,c.contact_id,c.binding_revision,c.id,
			'event-'||left(c.id::text,1),'Ejemplo '||left(c.id::text,1),CASE WHEN i=1 THEN 'primary' ELSE 'companion' END,
			CASE WHEN i>2 THEN 'reviewed' ELSE 'pending' END,CASE WHEN i>2 THEN $5::uuid END,CASE WHEN i>2 THEN now() END,
			now()-(i*interval '1 minute')
		FROM chats c CROSS JOIN generate_series(1,4) i WHERE c.account_id=$1 AND c.device_id=$2`, actor.Account, line, bot, uuid.New(), actor.User)
	exec(`ANALYZE contacts; ANALYZE chats; ANALYZE ai_chat_requests; ANALYZE devices; ANALYZE whatsapp_device_owner_epochs`)
	config := db.Config()
	trace := &chatRequestPlanTrace{}
	config.ConnConfig.Tracer = trace
	pool, err := pgxpool.NewWithConfig(ctx, config)
	must(err)
	defer pool.Close()
	r := repository.NewRepositories(pool).Chat
	markers, err := r.ChatRequestSummary(ctx, actor, domain.DeviceProviderWhatsAppWeb, nil, nil)
	must(err)
	page, err := r.ChatRequests(ctx, actor, repository.ChatRequestQuery{State: "pending", Limit: 40})
	must(err)
	choices, err := r.ChatRequestChoices(ctx, actor)
	must(err)
	chats, total, err := r.GetByAccountIDWithFilters(ctx, actor.Account, domain.ChatFilter{ActorID: actor.User, Provider: domain.DeviceProviderWhatsAppWeb, RequestsOnly: true, Limit: 50, UseCursor: true})
	must(err)
	if len(markers.Counts) != 200 || markers.Chats != 5000 || markers.People != 10000 || page.Total != 10000 || len(page.Rows) != 40 || page.Next == "" || len(chats) != 50 || total != 5000 || len(trace.reads) < 5 || len(choices) != 18 {
		t.Fatal("incorrect data under synthetic load")
	}
	for i, q := range trace.reads {
		var detail []struct {
			Execution float64 `json:"Execution Time"`
			Plan      struct {
				Hits  int `json:"Shared Hit Blocks"`
				Reads int `json:"Shared Read Blocks"`
				Temp  int `json:"Temp Written Blocks"`
			}
		}
		must(db.QueryRow(ctx, "EXPLAIN (ANALYZE,BUFFERS,FORMAT JSON) "+q.SQL, q.Args...).Scan(&detail))
		item := detail[0]
		t.Logf("request-plan %d (5k chats/20k rows): %.2f ms, hit=%d read=%d temporary-written=%d",
			i+1, item.Execution, item.Plan.Hits, item.Plan.Reads, item.Plan.Temp)
	}
}
