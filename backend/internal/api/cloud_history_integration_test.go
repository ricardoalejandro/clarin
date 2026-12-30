package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/pkg/config"
	"github.com/naperu/clarin/pkg/database"
)

func providerTestDB(t *testing.T, env string) *pgxpool.Pool {
	t.Helper()
	raw := os.Getenv(env)
	if raw == "" {
		t.Skip("requires an isolated PostgreSQL test server and " + env)
	}
	parsed, err := url.Parse(raw)
	if err != nil || !strings.HasSuffix(parsed.Path, "_test") || raw == os.Getenv("DATABASE_URL") {
		t.Fatal("Use a dedicated _test PostgreSQL database.")
	}
	ctx := context.Background()
	root, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(root.Close)
	name := "clarin_provider_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = root.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := root.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	})
	parsed.Path = "/" + name
	pool, err := pgxpool.New(ctx, parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err = database.Migrate(pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

type providerTestTransport func(*http.Request) (*http.Response, error)

func (f providerTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCloudPeerValidation(t *testing.T) {
	var unsupported cloudWebhookMessage
	if err := json.Unmarshal([]byte(`{"type":"unknown","errors":[{"code":131060}]}`), &unsupported); err != nil {
		t.Fatal(err)
	}
	if text, kind, _, _ := cloudMessageBody(unsupported); kind != "unsupported" || !strings.Contains(text, "WhatsApp Business") {
		t.Fatal("expected a mobile-only message notice")
	}
	for _, bad := range []string{"US.1234567890", "user0000000000", "@999999999", "-00000000", "9191919191@g.us", "abc", "", "123", "1234567890123456"} {
		if cloudPhone(bad) != "" {
			t.Fatalf("invalid phone %q", bad)
		}
	}
	for _, valid := range []string{"US.1", "PE.ENT.abc234", "PE.0123456789", "GB." + strings.Repeat("a", 128)} {
		if !cloudUserID.MatchString(valid) {
			t.Fatal(valid)
		}
	}
	id := uuid.New()
	opaque := opaqueCloudJID(id, "12345678", "PE.0123456789")
	if !strings.HasSuffix(opaque, "@bsuid") || strings.ContainsAny(opaque, "0123456789") || opaque == opaqueCloudJID(id, "23456789", "PE.0123456789") || opaque == opaqueCloudJID(uuid.New(), "12345678", "PE.0123456789") {
		t.Fatal("private peer leaked digits or crossed an account")
	}
}

func TestCloudVisibleReply(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{`{"type":"contacts","from_user_id":"US.109","contacts":[{"origin":"contact_request","phones":[{"phone":"+1 (650) 555-0123","wa_id":"private"}]}]}`, "Número compartido · +16505550123"},
		{`{"type":"contacts","contacts":[{"origin":"other","vcard":"private","phones":[{"phone":"16505550122"}]}]}`, "Contacto compartido. Consúltalo en WhatsApp Business."},
		{`{"type":"contacts","contacts":[{"origin":"contact_request","phones":[{"wa_id":"16505550122"}]}]}`, "Contacto compartido. Consúltalo en WhatsApp Business."},
		{`{"type":"contacts","contacts":[{"origin":"contact_request","phones":[{"phone":"US.16505550122"}]}]}`, "Contacto compartido. Consúltalo en WhatsApp Business."},
		{`{"type":"button","button":{"text":"Confirmar","payload":"private"}}`, "Confirmar"},
		{`{"type":"interactive","interactive":{"type":"button_reply","button_reply":{"id":"private","title":"Sí"}}}`, "Sí"},
		{`{"type":"interactive","interactive":{"type":"list_reply","list_reply":{"id":"private","title":"Turno tarde","description":"private"}}}`, "Turno tarde"},
		{`{"type":"interactive","interactive":{"type":"nfm_reply","nfm_reply":{"response_json":"private"}}}`, "Respuesta interactiva. Consúltala en WhatsApp Business."},
		{`{"type":"interactive","interactive":{"type":"list_reply","button_reply":{"title":"No corresponde"}}}`, "Respuesta interactiva. Consúltala en WhatsApp Business."},
	} {
		var msg cloudWebhookMessage
		if err := json.Unmarshal([]byte(tc.raw), &msg); err != nil {
			t.Fatal(err)
		}
		reduced, err := json.Marshal(msg)
		if err != nil || strings.Contains(string(reduced), "private") || strings.Contains(string(reduced), "16505550122") {
			t.Fatal("unexpected private fields in history queue")
		}
		var replay cloudWebhookMessage
		if err = json.Unmarshal(reduced, &replay); err != nil {
			t.Fatal(err)
		}
		for _, item := range []cloudWebhookMessage{msg, replay} {
			text, kind, mime, file := cloudMessageBody(item)
			if text != tc.want || kind != msg.Type || kind == "text" || mime != nil || file != nil {
				t.Fatalf("wrong %s display", msg.Type)
			}
		}
	}
}

func TestCloudCoexistenceIntegration(t *testing.T) {
	db := providerTestDB(t, "CLARIN_COEXISTENCE_TEST_DATABASE_URL")
	repos := repository.NewRepositories(db)
	ctx := context.Background()
	account, other, user := uuid.New(), uuid.New(), uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO accounts (id,name) VALUES($1,'Cloud'),($2,'Other')`, account, other); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO users(id,account_id,username,email,password_hash,is_active,display_name,role) VALUES($1,$2,$3,$4,'synthetic',true,NULL,'admin')`, user, account, user.String(), user.String()+"@example.invalid"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO user_accounts(account_id,user_id,role) VALUES($1,$2,'admin')`, account, user); err != nil {
		t.Fatal(err)
	}
	if _, err := repos.User.GetByID(ctx, user); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{PublicURL: "https://example.org", WhatsAppCloudGraphVersion: "v27.0", WhatsAppCloudGraphBaseURL: "https://graph.facebook.com",
		WhatsAppCloudAppID: "1000001", WhatsAppCloudConfigID: "1000002", WhatsAppCloudAppSecret: "fixtureValue", WhatsAppCloudVerifyToken: strings.Repeat("v", 36),
		WhatsAppCloudTokenEncryptionKey: base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", 32)))}
	counts := map[string]int{}
	submission := 200
	transport := providerTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "graph.facebook.com" || r.URL.Scheme != "https" {
			return nil, fmt.Errorf("unexpected provider origin")
		}
		route := strings.TrimPrefix(r.URL.Path, "/v27.0/")
		counts[route]++
		if route != "oauth/access_token" && r.Header.Get("Authorization") != "Bearer fixture-token" {
			return nil, fmt.Errorf("missing bearer")
		}
		var out string
		switch route {
		case "oauth/access_token":
			out = `{"access_token":"fixture-token","expires_in":7200}`
		case "1000010/phone_numbers":
			out = `{"data":[{"id":"1000020","verified_name":"QA","display_phone_number":"+1 650 555 0100","is_on_biz_app":true,"platform_type":"CLOUD_API"}]}`
		case "1000010/subscribed_apps":
			out = `{"success":true}`
		case "1000010/message_templates":
			out = `{"data":[]}`
			if r.Method == "POST" {
				if submission != 200 {
					return &http.Response{StatusCode: submission, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"private provider error","code":100}}`)), Header: http.Header{}}, nil
				}
				counts["successful_submissions"]++
				out = fmt.Sprintf(`{"id":"%d","status":"PENDING"}`, 2200009+counts["successful_submissions"])
			}
		case "1000020/messages":
			var req struct {
				To        string `json:"to"`
				Recipient string `json:"recipient"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !((req.To == "" && req.Recipient == "PE.0000123456789") || (req.Recipient == "" && req.To == "16505550101")) {
				t.Error("incorrect private recipient")
			}
			out = `{"messages":[{"id":"wamid.reply.` + req.To + req.Recipient + `"}]}`
		case "1000020/smb_app_data":
			var data struct {
				Kind string `json:"sync_type"`
			}
			if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
				return nil, err
			}
			counts[data.Kind]++
			out = `{"request_id":"signup-sync"}`
		default:
			return nil, fmt.Errorf("unexpected fixture request %q", route)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(out)), Header: http.Header{}}, nil
	})
	s := &Server{cfg: cfg, repos: repos, abuseLimiter: newInMemoryAbuseLimiter(), services: service.NewServices(repos, nil, nil), cloudHTTP: &http.Client{Transport: transport}}
	app := fiber.New()
	app.Post("/webhook", s.handleWhatsAppCloudWebhook)
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("account_id", account)
		if c.Get("Foreign") != "" {
			c.Locals("account_id", other)
		}
		c.Locals("user_id", user)
		c.Locals("claims", &service.JWTClaims{AccountID: messagingAccount(c), UserID: user, Role: "admin"})
		c.Locals("auth_session", service.AuthSessionSnapshot{AccountID: messagingAccount(c), Scope: "test"})
		return c.Next()
	})
	app.Post("/connect", s.handleCompleteWhatsAppEmbeddedSignup)
	app.Post("/draft", s.handleCreateWhatsAppTemplate)
	app.Post("/events", s.handleListWhatsAppWebhookEvents)
	app.Post("/send", cloudActorScope, s.messageActorMiddleware, s.handleSendWhatsAppCloudMessage)
	app.Get("/chats/:id", cloudActorScope, s.requireChatAPIConversation, s.handleGetChatDetails)
	app.Post("/import/:id", s.requestCloudImport)
	app.Post("/submit/:id", s.submitCloudTemplate)
	app.Post("/pause/:id", s.pauseCloudConnection)
	post := func(path, body string, want int, foreign bool) string {
		t.Helper()
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if path == "/send" {
			req.Header.Set("X-Chat-Account-ID", account.String())
			req.Header.Set("X-Chat-User-ID", user.String())
			scope := "test"
			if foreign {
				scope = "expired"
			}
			req.Header.Set("X-Chat-Session-Scope", scope)
		} else if foreign {
			req.Header.Set("Foreign", "yes")
		}
		if path == "/webhook" && !foreign {
			mac := hmac.New(sha256.New, []byte(cfg.WhatsAppCloudAppSecret))
			mac.Write([]byte(body))
			req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		}
		res, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "private provider error") || strings.Contains(string(data), "fixture-token") {
			t.Fatal("credential leaked")
		}
		if res.StatusCode != want {
			t.Fatalf("%s want %d got %d %s", path, want, res.StatusCode, data)
		}
		return string(data)
	}
	connect := fmt.Sprintf(`{"account_id":"%s","code":"code","coexistence":true,"waba_id":"1000010","sync_contacts":true,"sync_history":true}`, account)
	post("/connect", connect, 409, true)
	if counts["oauth/access_token"] != 0 {
		t.Fatal("exchanged code after account switch")
	}
	post("/connect", strings.Replace(connect, `"sync_history":true`, `"sync_history":false`, 1), 201, false)
	d, err := repos.WhatsAppAPI.GetCloudDeviceByPhoneNumberID(ctx, "1000020")
	if err != nil || d == nil || d.AccountID != account || !d.APISendingEnabled {
		t.Fatal("not active", err)
	}
	device := d.ID.String()
	// A regular Cloud channel, even if subscribed, has no coexistence consent.
	legacyID := uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO devices (id,account_id,name,status,receive_messages,provider,capabilities,api_webhook_status,api_sending_enabled)
	VALUES ($1,$2,'Manual','connected',true,'whatsapp_cloud_api','["cloud_api"]'::jsonb,'subscribed',true)`, legacyID, account); err != nil {
		t.Fatal(err)
	}
	if count, err := s.cloudSync().Request(ctx, account, legacyID, true, true); err != nil || count != 0 {
		t.Fatal("non-coexistence import", count, err)
	}
	run := func(n int) {
		t.Helper()
		for i := 0; i < n; i++ {
			more, err := s.runCloudSync(ctx)
			if err != nil || !more {
				t.Fatalf("worker step %d: %v, more=%v", i, err, more)
			}
		}
		if more, err := s.runCloudSync(ctx); err != nil || more {
			t.Fatalf("unexpected queue %+v %v", more, err)
		}
	}
	check := func(query string, args ...any) {
		t.Helper()
		var good bool
		if err := db.QueryRow(ctx, query, args...).Scan(&good); err != nil || !good {
			t.Fatalf("invariant failed: %s (%v)", query, err)
		}
	}
	// Pause cancels only the consent that has not left Clarín. Reconnecting
	// without either box checked must not spend a one-shot request.
	post("/pause/"+device, `{"confirm":true}`, 200, false)
	noImport := strings.NewReplacer(`"sync_contacts":true`, `"sync_contacts":false`, `"sync_history":true`, `"sync_history":false`).Replace(connect)
	post("/connect", noImport, 201, false)
	run(0)
	check(`SELECT NOT EXISTS(SELECT FROM cloud_sync_requests WHERE account_id=$1 AND device_id=$2)`, account, d.ID)
	post("/import/"+device, `{"confirm":true,"contacts":true}`, 202, false)
	// The first webhook can arrive between sign-up, a later manual request
	// and the worker claiming either job. Both states are equally ready.
	if _, err := db.Exec(ctx, `UPDATE devices SET api_webhook_status='receiving' WHERE id=$1 AND account_id=$2`, d.ID, account); err != nil {
		t.Fatal(err)
	}
	post("/import/"+device, `{"confirm":true,"history":true}`, 202, false)
	run(2)
	post("/connect", connect, 201, false)
	run(0)
	if counts["smb_app_state_sync"] != 1 || counts["history"] != 1 {
		t.Fatal("replayed one-time API requests", counts)
	}
	post("/import/"+device, `{"confirm":true,"contacts":true}`, 404, true)
	post("/import/"+device, `{"confirm":true,"history":true}`, 409, false)
	template := `{"confirm":true,"name":"reserva","category":"UTILITY","language":"es","body":"Reserva {{1}} registrada.","examples":["QA"]}`
	post("/submit/"+device, template, 201, false)
	post("/submit/"+device, template, 409, false)
	check(`SELECT count(*)=1 FROM whatsapp_message_templates WHERE account_id=$1 AND meta_template_id='2200010' AND status='pending'`, account)
	post("/draft", `{"name":"forjada","status":"approved"}`, 400, false)
	submission = 400
	bad := strings.Replace(template, "reserva", "corregida", 1)
	post("/submit/"+device, bad, 502, false)
	submission = 200
	post("/submit/"+device, bad, 201, false)
	check(`SELECT count(*)=1 AND bool_and(status='pending' AND meta_template_id='2200011') FROM whatsapp_message_templates WHERE account_id=$1 AND name='corregida'`, account)
	submission = 502
	uncertain := strings.Replace(template, "reserva", "sin_confirmar", 1)
	post("/submit/"+device, uncertain, 502, false)
	submission = 200
	post("/submit/"+device, uncertain, 409, false)
	check(`SELECT count(*)=1 AND bool_and(status='unknown') FROM whatsapp_message_templates WHERE account_id=$1 AND name='sin_confirmar'`, account)
	webhook := func(field, tail string) string {
		return `{"object":"whatsapp_business_account","entry":[{"id":"1000010","changes":[{"field":"` + field + `","value":{"messaging_product":"whatsapp","metadata":{"phone_number_id":"1000020","display_phone_number":"16505550100"},` + tail + `}}]}]}`
	}
	now := time.Now().Unix()
	stamp := fmt.Sprint(now - 100)
	contacts := webhook("smb_app_state_sync", `"state_sync":[{"type":"contact","action":"add","contact":{"full_name":"Clara","phone_number":"16505550101"}},{"type":"contact","action":"remove","contact":{"phone_number":"16505550101"}}]`)
	history := webhook("history", `"history":[{"metadata":{"progress":100},"threads":[{"id":"16505550101","messages":[{"id":"wamid.before","from":"16505550100","timestamp":"`+stamp+`","type":"text","text":{"body":"historia privada"}},{"id":"wamid.image","from":"16505550101","timestamp":"`+stamp+`","type":"media_placeholder"}]}]}]`)
	post("/webhook", history, 401, true)
	post("/webhook", strings.Replace(history, "1000010", "1000011", 1), 200, false)
	run(0)
	for _, b := range []string{contacts, contacts, history, history} {
		post("/webhook", b, 200, false)
	}
	check(`SELECT count(*)=2 AND bool_and(position('historia privada'::bytea in payload)=0) FROM cloud_sync_batches WHERE account_id=$1`, account)
	run(2)
	check(`SELECT count(*)=2 AND bool_and(payload IS NULL AND state='done') FROM cloud_sync_batches WHERE account_id=$1`, account)
	check(`SELECT count(*)=2 AND bool_and(is_read AND sender->>'origin'='history') FROM messages WHERE account_id=$1`, account)
	check(`SELECT count(*)=1 AND bool_and(unread_count=0 AND customer_service_window_expires_at IS NULL AND waiting_since IS NULL) FROM chats WHERE account_id=$1`, account)
	check(`SELECT count(*)=1 AND bool_and(name='Clara') FROM contacts WHERE account_id=$1`, account)
	check(`SELECT count(*)=0 FROM leads WHERE account_id=$1`, account)
	check(`SELECT count(*)=0 FROM whatsapp_webhook_events WHERE account_id=$1`, account)
	check(`SELECT count(*)=2 AND bool_and(state='complete' AND progress=100) FROM cloud_sync_requests WHERE account_id=$1`, account)
	// A provider replay of a historical WAMID must not grant consent,
	// open a service window or enqueue the imported turn for automation.
	historicalReplay := webhook("messages", `"messages":[{"id":"wamid.image","from":"16505550101","timestamp":"`+stamp+`","type":"media_placeholder"}]`)
	post("/webhook", historicalReplay, 200, false)
	check(`SELECT NOT EXISTS(SELECT FROM whatsapp_opt_ins WHERE account_id=$1)
		AND NOT EXISTS(SELECT FROM leads WHERE account_id=$1)
		AND NOT EXISTS(SELECT FROM chats WHERE account_id=$1 AND customer_service_window_expires_at IS NOT NULL)
		AND NOT EXISTS(SELECT FROM ai_bot_runs WHERE account_id=$1)`, account)
	for raw, want := range map[string]string{"pending": "pending", "error": "failed", "played": "read"} {
		event := strings.Replace(history, `"id":"wamid.before"`, `"id":"wamid.history.`+raw+`","history_context":{"status":"`+raw+`"}`, 1)
		post("/webhook", event, 200, false)
		run(1)
		check(`SELECT count(*)=1 FROM messages WHERE account_id=$1 AND message_id=$2 AND is_from_me AND status=$3`, account, "wamid.history."+raw, want)
	}
	check(`SELECT bool_and(unread_count=0 AND customer_service_window_expires_at IS NULL AND waiting_since IS NULL) FROM chats WHERE account_id=$1`, account)
	media := webhook("history", `"messages":[{"id":"wamid.image","from":"16505550101","timestamp":"`+stamp+`","type":"image","image":{"id":"2250123","mime_type":"image/jpeg","caption":"adjunto"}}]`)
	// A late attachment must preserve an edit made to the placeholder.
	editedMedia := strings.ReplaceAll(strings.Replace(media, "wamid.image", "wamid.editedImage", 1), "2250123", "2250199")
	post("/webhook", strings.ReplaceAll(history, "wamid.image", "wamid.editedImage"), 200, false)
	run(1)
	editedChat, e := s.cloudSync().Mutate(ctx, account, d.ID, "16505550101@s.whatsapp.net", "wamid.editedImage", false, false, time.Unix(now-3, 0), "leyenda corregida")
	if e != nil || editedChat == uuid.Nil {
		t.Fatalf("expected a committed edit: %v", e)
	}
	if stale, err := s.cloudSync().Mutate(ctx, account, d.ID, "16505550101@s.whatsapp.net", "wamid.editedImage", false, false, time.Unix(now-4, 0), "anterior"); err != nil || stale != uuid.Nil {
		t.Fatalf("stale edit must not trigger a second event: %v", err)
	}
	post("/webhook", editedMedia, 200, false)
	run(1)
	check(`SELECT count(*)=1 AND bool_and(body='leyenda corregida' AND message_type='image' AND cloud_media_id='2250199') FROM messages WHERE account_id=$1 AND message_id='wamid.editedImage'`, account)
	post("/webhook", media, 200, false)
	run(1)
	check(`SELECT count(*)=1 FROM messages WHERE account_id=$1 AND message_id='wamid.image' AND cloud_media_id='2250123' AND message_type='image' AND body='adjunto'`, account)
	edit := webhook("smb_message_echoes", `"message_echoes":[{"id":"wamid.edit","from":"16505550100","to":"16505550101","timestamp":"`+fmt.Sprint(now-50)+`","type":"edit","edit":{"original_message_id":"wamid.before","message":{"type":"text","text":{"body":"editado"}}}}]`)
	// A pending history batch must not delay a live correction. Retries
	// that arrive before the original need just one durable mutation.
	post("/webhook", strings.Replace(history, "wamid.image", "wamid.later", 1), 200, false)
	post("/webhook", edit, 200, false)
	post("/webhook", edit, 200, false)
	check(`SELECT count(*)=1 FROM messages WHERE account_id=$1 AND message_id='wamid.before' AND is_edited AND body='editado'`, account)
	revoke := webhook("messages", `"messages":[{"id":"wamid.rev","from":"16505550101","timestamp":"`+fmt.Sprint(now-20)+`","type":"revoke","revoke":{"original_message_id":"wamid.image"}}]`)
	post("/webhook", revoke, 200, false)
	post("/webhook", revoke, 200, false)
	check(`SELECT count(*)=1 FROM messages WHERE account_id=$1 AND message_id='wamid.image' AND is_revoked AND cloud_media_id IS NULL AND body IS NULL`, account)
	earlyRevoke := strings.NewReplacer("wamid.rev", "wamid.early", "wamid.image", "wamid.later").Replace(revoke)
	post("/webhook", earlyRevoke, 200, false)
	post("/webhook", earlyRevoke, 200, false)
	check(`SELECT count(*)=2 AND count(*) FILTER (WHERE kind='mutation')=1 FROM cloud_sync_batches
		WHERE account_id=$1 AND device_id=$2 AND state='pending'`, account, d.ID)
	run(2)
	check(`SELECT count(*)=1 FROM messages WHERE account_id=$1 AND message_id='wamid.later' AND is_revoked`, account)
	window, err := repos.Message.GetByChatID(ctx, editedChat, 80, 0)
	if err != nil {
		t.Fatal(err)
	}
	versions := map[string]int64{}
	for _, msg := range window {
		if msg.CloudMutationAt != nil {
			versions[msg.MessageID] = msg.CloudMutationAt.Unix()
		}
	}
	if versions["wamid.editedImage"] != now-3 || versions["wamid.image"] != now-20 || versions["wamid.before"] != now-50 {
		t.Fatal("history page lost a provider correction")
	}
	private := webhook("messages", `"contacts":[{"user_id":"PE.0000123456789","profile":{"username":"nube_azul"}}],"messages":[{"id":"wamid.live","from_user_id":"PE.0000123456789","timestamp":"`+fmt.Sprint(now-5)+`","type":"text","text":{"body":"Hola"}}]`)
	post("/webhook", private, 200, false)
	post("/webhook", private, 200, false)
	check(`SELECT count(*)=1 FROM messages WHERE account_id=$1 AND message_id='wamid.live'`, account)
	check(`SELECT count(*)=1 AND bool_and(name='@nube_azul' AND coalesce(phone,'')='') FROM contacts WHERE account_id=$1 AND jid LIKE '%@bsuid'`, account)
	var chat string
	if err = db.QueryRow(ctx, `SELECT id::text FROM chats WHERE account_id=$1 AND jid LIKE '%@bsuid' AND unread_count=1 AND customer_service_window_expires_at>now()`, account).Scan(&chat); err != nil {
		t.Fatal(err)
	}
	privateChat := chat
	detail := func(actor uuid.UUID, session string, want int, retired bool) {
		t.Helper()
		req := httptest.NewRequest("GET", "/chats/"+privateChat, nil)
		if actor != account {
			req.Header.Set("Foreign", "yes")
		}
		req.Header.Set("X-Chat-Account-ID", actor.String())
		req.Header.Set("X-Chat-User-ID", user.String())
		req.Header.Set("X-Chat-Session-Scope", session)
		res, e := app.Test(req, -1)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("cloud chat status=%d, want %d", res.StatusCode, want)
		}
		var data struct {
			Chat   map[string]any `json:"chat"`
			Device map[string]any `json:"device"`
		}
		if e = json.NewDecoder(res.Body).Decode(&data); e != nil {
			t.Fatal(e)
		}
		if want != http.StatusOK {
			if data.Chat != nil || data.Device != nil {
				t.Fatal("unavailable conversation exposed details")
			}
			return
		}
		if data.Chat["id"] != privateChat || data.Chat["account_id"] != account.String() || data.Chat["device_id"] != d.ID.String() ||
			data.Device["account_id"] != account.String() || data.Device["id"] != d.ID.String() || data.Device["provider"] != "whatsapp_cloud_api" ||
			(data.Chat["cloud_address_retired_at"] != nil) != retired || (data.Chat["customer_service_window_expires_at"] == nil) != retired ||
			(!retired && data.Chat["last_inbound_at"] == nil) {
			t.Fatal("cloud chat missing actor, line or service window")
		}
	}
	detail(account, "expired", 409, false)
	detail(other, "test", 404, false)
	detail(account, "test", 200, false)
	check(`SELECT unread_count=1 FROM chats WHERE account_id=$1 AND id=$2`, account, privateChat)
	operation := `{"chat_id":"` + chat + `","type":"text","body":"Una respuesta","client_operation_id":"` + uuid.NewString() + `"}`
	post("/send", operation, 200, false)
	post("/send", operation, 409, true)
	post("/send", operation, 200, false)
	if counts["1000020/messages"] != 1 {
		t.Fatal("unexpected provider sends")
	}
	live := webhook("messages", `"messages":[{"id":"wamid.livephone","from":"16505550101","timestamp":"`+fmt.Sprint(now-2)+`","type":"text","text":{"body":"Hola"}}]`)
	post("/webhook", live, 200, false)
	if err = db.QueryRow(ctx, `SELECT id::text FROM chats WHERE account_id=$1 AND jid='16505550101@s.whatsapp.net'`, account).Scan(&chat); err != nil {
		t.Fatal(err)
	}
	post("/send", `{"chat_id":"`+chat+`","type":"text","body":"Otra respuesta"}`, 200, false)
	if counts["1000020/messages"] != 2 {
		t.Fatal("missing phone send")
	}
	// Receipts and reactions can beat the app echo. The durable queue waits for
	// the corresponding outbound row and never downgrades a read acknowledgement.
	receipt := func(status string) string {
		return webhook("messages", `"statuses":[{"id":"wamid.echo","status":"`+status+`","timestamp":"`+fmt.Sprint(now)+`","recipient_id":"16505550101","recipient_user_id":"PE.statusOnly"}]`)
	}
	post("/webhook", receipt("read"), 200, false)
	post("/webhook", receipt("read"), 200, false)
	reaction := webhook("messages", `"messages":[{"id":"wamid.like","from":"16505550101","timestamp":"`+fmt.Sprint(now)+`","type":"reaction","reaction":{"message_id":"wamid.echo","emoji":"👍"}}]`)
	post("/webhook", reaction, 200, false)
	earlier := webhook("messages", `"contacts":[{"wa_id":"16505550101","profile":{"name":"Móvil"}}],"messages":[{"id":"wamid.first","from":"16505550101","timestamp":"`+fmt.Sprint(now-1)+`","type":"text","context":{"id":"wamid.livephone"},"text":{"body":"primero"}},{"id":"wamid.second","from":"16505550101","timestamp":"`+fmt.Sprint(now+1)+`","type":"text","text":{"body":"después"}}]`)
	post("/webhook", earlier, 200, false)
	echo := webhook("smb_message_echoes", `"message_echoes":[{"id":"wamid.echo","from":"16505550100","to":"16505550101","timestamp":"`+fmt.Sprint(now)+`","type":"text","context":{"id":"wamid.first"},"text":{"body":"mensaje del móvil"}}]`)
	post("/webhook", echo, 200, false)
	post("/webhook", echo, 200, false)
	run(2)
	check(`SELECT count(*)=1 FROM cloud_peer_addresses WHERE account_id=$1 AND device_id=$2 AND bsuid='PE.statusOnly' AND peer_jid='16505550101@s.whatsapp.net'`, account, d.ID)
	post("/webhook", strings.NewReplacer("PE.statusOnly", "PE.inconsistent", "16505550101", "16505550103").Replace(receipt("delivered")), 200, false)
	post("/webhook", strings.Replace(receipt("failed"), "PE.statusOnly", "PE.failed", 1), 200, false)
	check(`SELECT count(*)=0 FROM cloud_peer_addresses WHERE account_id=$1 AND bsuid IN ('PE.inconsistent','PE.failed')`, account)
	for _, status := range []string{"delivered", "failed", "sent"} {
		post("/webhook", receipt(status), 200, false)
	}
	check(`SELECT count(*)=1 AND bool_and(status='read' AND quoted_message_id='wamid.first' AND sender->>'origin'='whatsapp_external') FROM messages WHERE account_id=$1 AND message_id='wamid.echo'`, account)
	check(`SELECT count(*)=1 AND bool_and(is_read AND quoted_message_id='wamid.livephone') FROM messages WHERE account_id=$1 AND message_id='wamid.first'`, account)
	check(`SELECT count(*)=1 AND bool_and(NOT is_read) FROM messages WHERE account_id=$1 AND message_id='wamid.second'`, account)
	check(`SELECT count(*)=1 AND bool_and(emoji='👍') FROM message_reactions WHERE account_id=$1 AND target_message_id='wamid.echo'`, account)
	check(`SELECT count(*)=1 AND bool_and(name='Clara') FROM contacts WHERE account_id=$1 AND phone='16505550101'`, account)
	check(`SELECT bool_and(payload='{}'::jsonb AND processed) FROM whatsapp_webhook_events WHERE account_id=$1`, account)
	// A DB outage after taking the claim must lead to a non-2xx response,
	// without exposing the message or driver error to integration admins.
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := db.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	exec(`CREATE FUNCTION test_outage() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.message_id='wamid.retry' THEN RAISE EXCEPTION 'confidential-test'; END IF; RETURN NEW; END $$;
	CREATE TRIGGER before_outage BEFORE INSERT ON messages FOR EACH ROW EXECUTE FUNCTION test_outage()`)
	retry := strings.Replace(live, "wamid.livephone", "wamid.retry", 1)
	post("/webhook", retry, 500, false)
	check(`SELECT count(*)=1 AND bool_and(NOT processed AND error_message='retry') FROM whatsapp_webhook_events WHERE account_id=$1 AND event_id='wamid.retry'`, account)
	exec(`DROP TRIGGER before_outage ON messages`)
	post("/webhook", retry, 200, false)
	post("/webhook", retry, 200, false)
	check(`SELECT count(*)=1 FROM messages WHERE account_id=$1 AND message_id='wamid.retry'`, account)
	// Fail after the message INSERT but before the service window commits.
	// The next delivery must still be a first insert, including its lead.
	exec(`CREATE FUNCTION test_window_outage() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
		IF EXISTS (SELECT FROM messages WHERE account_id=NEW.account_id AND device_id=NEW.device_id
			AND chat_id=NEW.id AND message_id='wamid.window') THEN RAISE EXCEPTION 'confidential-test'; END IF;
		RETURN NEW; END $$;
		CREATE TRIGGER window_outage BEFORE UPDATE OF customer_service_window_expires_at ON chats
		FOR EACH ROW EXECUTE FUNCTION test_window_outage()`)
	windowRetry := strings.NewReplacer("16505550101", "16505550198", "wamid.livephone", "wamid.window").Replace(live)
	post("/webhook", windowRetry, 500, false)
	check(`SELECT EXISTS(SELECT FROM whatsapp_webhook_events WHERE account_id=$1 AND device_id=$2
			AND event_id='wamid.window' AND NOT processed AND error_message='retry')
		AND NOT EXISTS(SELECT FROM messages WHERE account_id=$1 AND message_id='wamid.window')
		AND NOT EXISTS(SELECT FROM whatsapp_opt_ins WHERE account_id=$1 AND phone='16505550198')
		AND NOT EXISTS(SELECT FROM leads WHERE account_id=$1 AND jid='16505550198@s.whatsapp.net')`, account, d.ID)
	exec(`DROP TRIGGER window_outage ON chats`)
	post("/webhook", windowRetry, 200, false)
	post("/webhook", windowRetry, 200, false)
	check(`SELECT count(*)=1 AND bool_and(c.unread_count=1 AND c.last_message_at=m.timestamp AND c.last_message=m.body
		AND c.customer_service_window_expires_at=m.timestamp+interval '24 hours')
		FROM messages m JOIN chats c ON c.account_id=m.account_id AND c.device_id=m.device_id AND c.id=m.chat_id
		JOIN whatsapp_opt_ins i ON i.account_id=c.account_id AND i.contact_id=c.contact_id AND i.phone='16505550198'
		JOIN leads l ON l.account_id=c.account_id AND l.contact_id=c.contact_id AND l.source='whatsapp_api'
		WHERE m.account_id=$1 AND m.device_id=$2 AND m.message_id='wamid.window'`, account, d.ID)
	exec(`UPDATE whatsapp_webhook_events SET payload='{"private":"legacy"}',error_message='confidential-test' WHERE account_id=$1 AND event_id='wamid.retry'`, account)
	events := post("/events", `{}`, 200, false)
	for _, secret := range []string{"legacy", "confidential-test", "wamid", "payload", "mensaje del móvil"} {
		if strings.Contains(events, secret) {
			t.Fatal("leaked webhook contents")
		}
	}
	badPeer := strings.Replace(strings.Replace(private, "wamid.live", "wamid.invalid", 1), "PE.0000123456789", "unknown", 2)
	post("/webhook", badPeer, 200, false)
	check(`SELECT count(*)=1 AND bool_and(processed AND error_message IS NOT NULL) FROM whatsapp_webhook_events WHERE account_id=$1 AND event_id='wamid.invalid'`, account)
	// A business can use more than one number. Permission to see a phone on
	// the first line never unmasks the same person on a sibling line.
	exec(`UPDATE devices SET waba_id='1000010',phone_number_id='1000021' WHERE account_id=$1 AND id=$2`, account, legacyID)
	otherLine := *d
	otherLine.ID = legacyID
	userID := "PE.testPrivate"
	jid, phoneNumber, err := s.cloudPeer(ctx, d, "16505550102", userID)
	if err != nil || phoneNumber != "16505550102" || jid != "16505550102@s.whatsapp.net" {
		t.Fatal("visible number binding", err)
	}
	jid, phoneNumber, err = s.cloudPeer(ctx, &otherLine, "", userID)
	if err != nil || phoneNumber != "" || !strings.HasSuffix(jid, "@bsuid") {
		t.Fatal("phone leaked from another line", err)
	}
	if _, err = s.cloudSync().PrivateAddress(ctx, account, d.ID, jid); err == nil {
		t.Fatal("private address obtained on a different line")
	}
	if id, e := s.cloudSync().PrivateAddress(ctx, account, legacyID, jid); e != nil || id != userID {
		t.Fatal("no own private address", e)
	}
	// A notification after OAuth must not remove the new key. It must
	// not grant any permissions, either.
	reconnected := `{"object":"whatsapp_business_account","entry":[{"time":` + fmt.Sprint(now+30) + `,"id":"1000010","changes":[{"field":"account_update","value":{"event":"ACCOUNT_RECONNECTED"}}]}]}`
	post("/webhook", reconnected, 200, false)
	check(`SELECT count(*)=2 AND bool_and(status='connected') FROM devices WHERE account_id=$1 AND waba_id='1000010'`, account)
	check(`SELECT count(*)=1 FROM whatsapp_cloud_credentials WHERE account_id=$1 AND device_id=$2`, account, d.ID)
	// Account re-registration can happen without OAuth. Only the existing
	// companion is suspended. A manual sibling line has no such lifecycle.
	event := func(name string, delta int64) string {
		return strings.Replace(strings.Replace(reconnected, "ACCOUNT_RECONNECTED", name, 1), fmt.Sprint(now+30), fmt.Sprint(now+delta), 1)
	}
	post("/webhook", event("ACCOUNT_OFFBOARDED", 29), 200, false)
	check(`SELECT status='connected' AND api_sending_enabled FROM devices WHERE id=$1`, d.ID)
	post("/webhook", event("ACCOUNT_OFFBOARDED", 31), 200, false)
	check(`SELECT status='disconnected' AND NOT api_sending_enabled FROM devices WHERE id=$1`, d.ID)
	check(`SELECT status='connected' AND api_sending_enabled FROM devices WHERE id=$1`, legacyID)
	if _, e := s.loadCloudAccessToken(ctx, account, d.ID); e == nil {
		t.Fatal("suspended token escaped")
	}
	post("/webhook", event("ACCOUNT_RECONNECTED", 30), 200, false)
	check(`SELECT NOT api_sending_enabled FROM devices WHERE id=$1`, d.ID)
	post("/webhook", event("ACCOUNT_RECONNECTED", 32), 200, false)
	post("/webhook", event("ACCOUNT_OFFBOARDED", 31), 200, false)
	check(`SELECT status='connected' AND api_sending_enabled FROM devices WHERE id=$1`, d.ID)
	if _, e := s.loadCloudAccessToken(ctx, account, d.ID); e != nil {
		t.Fatal("valid token was lost")
	}
	post("/import/"+device, `{"confirm":true,"history":true}`, 409, false)
	run(0)
	// A change of identity closes the old conversation. No content is
	// transferred. A replay on either side must not open a new window.
	changed := webhook("messages", `"messages":[{"type":"system","id":"wamid.sys","timestamp":"`+fmt.Sprint(now)+`","system":{"type":"user_changed_user_id","previous_user_id":"PE.0000123456789","user_id":"PE.aDifferentUser"}}]`)
	post("/webhook", changed, 200, false)
	post("/webhook", changed, 200, false)
	post("/webhook", strings.Replace(private, "wamid.live", "wamid.lateOld", 1), 200, false)
	check(`SELECT count(*)=1 AND bool_and(cloud_address_retired_at IS NOT NULL AND customer_service_window_expires_at IS NULL) FROM chats WHERE account_id=$1 AND device_id=$2 AND jid LIKE '%@bsuid'`, account, d.ID)
	detail(account, "test", 200, true)
	check(`SELECT NOT EXISTS(SELECT FROM cloud_peer_addresses WHERE account_id=$1 AND bsuid='PE.aDifferentUser')`, account)
	if _, e := s.cloudSync().PrivateAddress(ctx, account, d.ID, opaqueCloudJID(account, *d.WABAID, "PE.0000123456789")); e == nil {
		t.Fatal("retired BSUID still works")
	}
	changedPhone := webhook("messages", `"messages":[{"from":"16505550101","type":"system","id":"wamid.sys2","timestamp":"`+fmt.Sprint(now)+`","system":{"type":"user_changed_number","wa_id":"16505550103","user_id":"PE.another"}}]`)
	post("/webhook", changedPhone, 200, false)
	check(`SELECT count(*)=1 AND bool_and(cloud_address_retired_at IS NOT NULL AND customer_service_window_expires_at IS NULL) FROM chats WHERE account_id=$1 AND device_id=$2 AND jid='16505550101@s.whatsapp.net'`, account, d.ID)
	check(`SELECT NOT EXISTS(SELECT FROM messages WHERE account_id=$1 AND message_id IN ('wamid.sys','wamid.sys2','wamid.lateOld')) AND NOT EXISTS(SELECT FROM whatsapp_opt_ins WHERE account_id=$1 AND phone='16505550103')`, account)
	// An address-change event can arrive before the first delivery for its
	// former number. Neither a replay nor the replay with a new alias may
	// create a contact, reopen the service window, or confer permission.
	earlyChange := strings.NewReplacer("16505550101", "16505550197", "wamid.sys2", "wamid.number-first").Replace(changedPhone)
	late := strings.NewReplacer("16505550101", "16505550197", "wamid.livephone", "wamid.number-late").Replace(live)
	post("/webhook", earlyChange, 200, false)
	post("/webhook", earlyChange, 200, false)
	post("/webhook", late, 200, false)
	post("/webhook", strings.Replace(late, "wamid.number-late", `wamid.number-alias","from_user_id":"PE.999914`, 1), 200, false)
	check(`SELECT NOT EXISTS(SELECT FROM chats WHERE account_id=$1 AND device_id=$2 AND jid='16505550197@s.whatsapp.net')
	 AND NOT EXISTS(SELECT FROM whatsapp_opt_ins WHERE account_id=$1 AND phone='16505550197')
	 AND NOT EXISTS(SELECT FROM contacts WHERE account_id=$1 AND phone='16505550197')
	 AND NOT EXISTS(SELECT FROM messages WHERE account_id=$1 AND message_id IN ('wamid.number-late','wamid.number-alias'))`, account, d.ID)

	post("/pause/"+device, `{"confirm":true}`, 200, false)
	post("/webhook", event("ACCOUNT_RECONNECTED", 33), 200, false)
	post("/webhook", strings.Replace(private, "wamid.live", "wamid.after", 1), 200, false)
	check(`SELECT NOT EXISTS(SELECT FROM messages WHERE message_id='wamid.after') AND NOT EXISTS(SELECT FROM whatsapp_cloud_credentials WHERE account_id=$1)`, account)
	check(`SELECT count(*)=0 FROM messages WHERE account_id=$1`, other)

	// Even a previously claimed request must not be sent using a new token.
	// A real offboard plus a new authorization starts a new generation.
	stopped, e := s.cloudSync().Lifecycle(ctx, "1000010", "1000020", "offboarded", time.Unix(now+45, 0))
	if e != nil || len(stopped) != 1 || stopped[0].Device != d.ID {
		t.Fatal("offboard", stopped, e)
	}
	post("/connect", connect, 201, false)
	stale, e := s.cloudSync().NextRequest(ctx)
	if e != nil {
		t.Fatal(e)
	}
	post("/pause/"+device, `{"confirm":true}`, 200, false)
	post("/connect", noImport, 201, false)
	run(0)
	if state, _ := s.requestSyncFromMeta(ctx, stale); state == "accepted" {
		t.Fatal("request survived reconnection")
	}
	check(`SELECT count(*)=1 AND bool_and(s.state='unknown') FROM cloud_sync_requests s JOIN cloud_coexistence USING(account_id,device_id,generation) WHERE account_id=$1 AND device_id=$2`, account, d.ID)
	if counts["smb_app_state_sync"] != 1 || counts["history"] != 1 {
		t.Fatal("spent consent on reconnection", counts)
	}
	post("/webhook", event("ACCOUNT_OFFBOARDED", 51), 200, false)
	exec(`UPDATE cloud_coexistence SET lifecycle_at=now()-interval '25 hours' WHERE account_id=$1 AND device_id=$2 AND lifecycle='reconnect'`, account, d.ID)
	if e := s.cloudSync().Expire(ctx); e != nil {
		t.Fatal(e)
	}
	post("/webhook", event("ACCOUNT_RECONNECTED", 52), 200, false)
	check(`SELECT lifecycle='paused' AND NOT EXISTS(SELECT FROM whatsapp_cloud_credentials WHERE account_id=$1 AND device_id=$2) FROM cloud_coexistence WHERE account_id=$1 AND device_id=$2`, account, d.ID)
	post("/connect", noImport, 201, false)
	post("/webhook", event("ACCOUNT_OFFBOARDED", 53), 200, false)
	// Meta only provides seconds but local state writes sub-second values.
	exec(`UPDATE cloud_coexistence SET lifecycle_at=to_timestamp($3)+interval '0.2 second' WHERE account_id=$1 AND device_id=$2 AND lifecycle='reconnect'`, account, d.ID, now+54)
	removed := strings.Replace(event("PARTNER_REMOVED", 54), `"event":"PARTNER_REMOVED"`, `"event":"PARTNER_REMOVED","waba_info":{"waba_id":"1000010"}`, 1)
	post("/webhook", removed, 200, false)
	stopped, e = s.cloudSync().Lifecycle(ctx, "1000010", "1000020", "offboarded", time.Unix(now+54, 0))
	if e != nil || len(stopped) != 0 {
		t.Fatal("duplicate removal", stopped, e)
	}
	post("/webhook", event("ACCOUNT_RECONNECTED", 55), 200, false)
	check(`SELECT lifecycle='offboarded' AND NOT EXISTS(SELECT FROM whatsapp_cloud_credentials WHERE account_id=$1 AND device_id=$2) FROM cloud_coexistence WHERE account_id=$1 AND device_id=$2`, account, d.ID)
	check(`SELECT status='disconnected' AND NOT api_sending_enabled FROM devices WHERE id=$1`, d.ID)
}
