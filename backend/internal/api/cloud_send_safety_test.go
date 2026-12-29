package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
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

func TestCloudManualReservationProblem(t *testing.T) {
	if cloudManualReservationProblem(nil) != nil {
		t.Fatal("confirmed reservation rejected")
	}
	for _, tc := range []struct {
		err  error
		code string
	}{
		{fmt.Errorf("private detail: %w", repository.ErrAIBotSending), "ai_bot_sending"},
		{fmt.Errorf("private detail: %w", context.DeadlineExceeded), "ai_bot_reservation_unavailable"},
		{(&Server{}).noteAIBotManualSend(context.Background(), uuid.New(), uuid.New(), uuid.New()), "ai_bot_reservation_unavailable"},
	} {
		problem := cloudManualReservationProblem(tc.err)
		if problem == nil || problem.status != 409 || problem.code != tc.code || strings.Contains(problem.message, "private detail") {
			t.Fatalf("unsafe pre-send response for %q", tc.code)
		}
	}
}

func TestCloudConsentWarnings(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code string
	}{
		{repository.ErrCloudUtilityOptInRequired, "whatsapp_utility_opt_in_required"},
		{repository.ErrCloudMarketingOptInRequired, "whatsapp_marketing_opt_in_required"},
		{repository.ErrCloudOptInRequired, "whatsapp_opt_in_required"},
		{repository.ErrCloudMarketingStopped, "whatsapp_marketing_stopped"},
	} {
		app := fiber.New()
		app.Get("/", func(c *fiber.Ctx) error { return cloudConversationError(c, tc.err) })
		res, err := app.Test(httptest.NewRequest(http.MethodGet, "/", nil))
		if err != nil {
			t.Fatal(err)
		}
		var payload struct {
			Code    string
			Success bool
		}
		err = json.NewDecoder(res.Body).Decode(&payload)
		res.Body.Close()
		if err != nil || res.StatusCode != 422 || payload.Success || payload.Code != tc.code {
			t.Fatalf("wrong challenge for %s", tc.code)
		}
	}
}

// Exercise the production transport boundary, idempotency middleware and SQL
// against one disposable database. No request can escape the fixture.
func TestCloudSendSafetyIntegration(t *testing.T) {
	db := providerTestDB(t, "CLARIN_COEXISTENCE_TEST_DATABASE_URL")
	ctx := context.Background()
	repos := repository.NewRepositories(db)
	account, other, user := uuid.New(), uuid.New(), uuid.New()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	check := func(query string, args ...any) {
		t.Helper()
		var ok bool
		if err := db.QueryRow(ctx, query, args...).Scan(&ok); err != nil || !ok {
			t.Fatalf("assertion failed: %s (%v)", query, err)
		}
	}
	exec(`INSERT INTO accounts(id,name) VALUES($1,'Fixture'),($2,'Other')`, account, other)
	exec(`INSERT INTO users(id,account_id,username,email,password_hash,is_active,display_name,role) VALUES($1,$2,'fixture','actor@example.invalid','test',true,'QA','admin')`, user, account)
	exec(`INSERT INTO user_accounts(account_id,user_id,role) VALUES($1,$2,'admin')`, account, user)
	var sends, catalogs, uploads int
	var duringUpload func() error
	var uploaded string
	var receipts []string
	var response string
	var status int
	var last struct {
		Type, To, Recipient string
		Template            struct{ Name string }
		Document            struct{ ID, Caption, Filename string }
		Status              string
		MessageID           string `json:"message_id"`
	}
	var duringCatalog func() error
	transport := providerTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "graph.facebook.com" || r.Header.Get("Authorization") != "Bearer synthetic-token" {
			t.Error("unexpected provider or credentials")
			return nil, fmt.Errorf("invalid fixture")
		}
		code, body := status, response
		if code == 0 {
			code = 200
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /v27.0/1100020/media":
			uploads++
			if err := r.ParseMultipartForm(1024 * 1024); err != nil {
				return nil, err
			}
			f, h, err := r.FormFile("file")
			if err != nil {
				return nil, err
			}
			defer f.Close()
			content, err := io.ReadAll(f)
			if err != nil {
				return nil, err
			}
			uploaded = string(content)
			if h.Filename != "Revisión.pdf" || h.Header.Get("Content-Type") != "application/pdf" || r.FormValue("messaging_product") != "whatsapp" {
				t.Error("attachment changed in transit")
			}
			if duringUpload != nil {
				if err := duringUpload(); err != nil {
					return nil, err
				}
			}
			if body == "" {
				body = `{"id":"23800001"}`
			}
		case "POST /v27.0/1100020/messages":
			last.To, last.Recipient, last.Status, last.MessageID = "", "", "", ""
			if err := json.NewDecoder(r.Body).Decode(&last); err != nil {
				return nil, err
			}
			if last.Status == "read" {
				receipts = append(receipts, last.MessageID)
				body = `{"success":true}`
				break
			}
			sends++
			if body == "" {
				body = fmt.Sprintf(`{"messages":[{"id":"wamid.out.%d"}]}`, sends)
			}
		case "GET /v27.0/1100010/message_templates":
			catalogs++
			if duringCatalog != nil {
				if err := duringCatalog(); err != nil {
					return nil, err
				}
			}
			if body == "" {
				body = `{"data":[]}`
			}
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			return nil, fmt.Errorf("unexpected fixture route")
		}
		return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	cfg := &config.Config{WhatsAppCloudGraphVersion: "v27.0", WhatsAppCloudGraphBaseURL: "https://graph.facebook.com", WhatsAppCloudAppID: "1100001", WhatsAppCloudAppSecret: "fixture-only", WhatsAppCloudTokenEncryptionKey: base64.StdEncoding.EncodeToString([]byte(strings.Repeat("y", 32)))}
	s := &Server{cfg: cfg, repos: repos, services: service.NewServices(repos, nil, nil), cloudHTTP: &http.Client{Transport: transport}, abuseLimiter: newInMemoryAbuseLimiter()}
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("account_id", account)
		c.Locals("user_id", user)
		c.Locals("claims", &service.JWTClaims{AccountID: account, UserID: user, Role: "admin"})
		c.Locals("auth_session", service.AuthSessionSnapshot{AccountID: account, Scope: "composer"})
		return c.Next()
	})
	app.Post("/send", cloudActorScope, s.messageActorMiddleware, s.handleSendWhatsAppCloudMessage)
	app.Post("/attachment", cloudActorScope, parseCloudAttachment, s.messageActorMiddleware, s.handleSendWhatsAppCloudMessage)
	app.Post("/chats/:id/read", cloudActorScope, s.requireChatAPIConversation, s.handleMarkChatAPIRead)
	app.Put("/chats/:id/messages/:messageId/reaction", s.requireChatAPIConversation, s.handleSetWhatsAppCloudReaction)
	app.Post("/sync/:id", s.handleSyncWhatsAppCloudTemplates)
	app.Get("/channels", s.handleListChatAPIChannels)
	call := func(path string, body fiber.Map, want int, code string, stale ...bool) fiber.Map {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		method := http.MethodPost
		if path == "/channels" {
			method = http.MethodGet
		}
		if strings.HasSuffix(path, "/reaction") {
			method = http.MethodPut
		}
		req := httptest.NewRequest(method, path, strings.NewReader(string(data)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Chat-Account-ID", account.String())
		req.Header.Set("X-Chat-User-ID", user.String())
		req.Header.Set("X-Chat-Session-Scope", "composer")
		if len(stale) > 0 && stale[0] {
			req.Header.Set("X-Chat-Session-Scope", "old-session")
		}
		res, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		var got fiber.Map
		if err != nil || json.Unmarshal(raw, &got) != nil || res.StatusCode != want || (code != "" && got["code"] != code) {
			t.Fatalf("%s: expected %d %s, got %d %s", path, want, code, res.StatusCode, raw)
		}
		for _, secret := range []string{"synthetic-token", "private-upstream-error", "fixture-only", "PE.000000001"} {
			if strings.Contains(string(raw), secret) {
				t.Fatal("provider detail leaked")
			}
		}
		return got
	}
	cipher, err := s.cloudTokenCipher()
	if err != nil {
		t.Fatal(err)
	}
	line := func(owner uuid.UUID, numberID string) *domain.Device {
		t.Helper()
		d, err := repos.WhatsAppAPI.UpsertCloudDevice(ctx, &domain.Device{AccountID: owner, Name: strPtr("Test line"), JID: strPtr("16505550100@s.whatsapp.net"), WABAID: strPtr("1100010"), PhoneNumberID: &numberID})
		if err != nil {
			t.Fatal(err)
		}
		sealed, err := cipher.Seal("synthetic-token", cloudCredentialAAD(owner, d.ID))
		if err != nil {
			t.Fatal(err)
		}
		if err := repos.WhatsAppAPI.UpsertCloudCredential(ctx, &repository.WhatsAppCloudCredential{AccountID: owner, DeviceID: d.ID, AccessTokenEncrypted: sealed, GrantedScopes: []string{}}); err != nil {
			t.Fatal(err)
		}
		if err := repos.WhatsAppAPI.ActivateCloudDevice(ctx, owner, d.ID, "subscribed", true); err != nil {
			t.Fatal(err)
		}
		d, err = repos.Device.GetByID(ctx, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	device := line(account, "1100020")
	second := line(account, "1100021")
	foreign := line(other, "1100022")
	template := func(d *domain.Device, name, category, state string) uuid.UUID {
		t.Helper()
		item := &domain.WhatsAppMessageTemplate{AccountID: d.AccountID, DeviceID: &d.ID, Name: name, Language: "es", Category: category, Status: state, MetaTemplateID: strPtr("12000" + strconv.Itoa(len(name)))}
		if err := repos.WhatsAppAPI.UpsertSyncedTemplate(ctx, item); err != nil {
			t.Fatal(err)
		}
		return item.ID
	}
	utility := template(device, "confirmacion", "UTILITY", "approved")
	marketing := template(device, "promocion", "MARKETING", "approved")
	pending := template(device, "pendiente", "UTILITY", "pending")
	different := template(second, "otra_linea", "UTILITY", "approved")
	start := func() fiber.Map {
		return fiber.Map{"device_id": device.ID, "type": "template", "to": "+1 650 555 0101", "template_id": utility, "opt_in_confirmed": true, "opt_in_source": "contract", "opt_in_note": "Registro de prueba"}
	}

	// A CRM contact can predate the official inbox. Invalid requests must
	// leave even its update timestamp untouched.
	contact := uuid.New()
	exec(`INSERT INTO contacts(id,account_id,jid,phone,name,push_name,custom_name,is_group,updated_at)
 VALUES($1,$2,'16505550101@s.whatsapp.net','16505550101','Registro','Identidad','Preferido',false,'2024-01-01')`, contact, account)
	unchanged := func() {
		t.Helper()
		check(`SELECT count(*)=1 AND bool_and(id=$2 AND name='Registro' AND push_name='Identidad' AND custom_name='Preferido' AND updated_at='2024-01-01') FROM contacts WHERE account_id=$1`, account, contact)
	}
	for _, v := range []struct {
		field  string
		value  any
		status int
		code   string
	}{
		{"type", "text", 422, "template_required"},
		{"device_id", foreign.ID, 404, ""},
		{"to", "PE.000000001", 400, ""},
		{"to", "01234567890", 400, ""},
		{"to", "16505550100", 409, "cloud_recipient_unverified"},
		{"opt_in_confirmed", false, 422, "whatsapp_opt_in_required"},
		{"opt_in_source", "unknown", 422, "whatsapp_opt_in_required"},
		{"template_id", different, 404, ""},
		{"template_id", pending, 404, ""},
		{"template_id", uuid.New(), 404, ""},
		{"template_components", fiber.Map{"type": "body"}, 400, ""},
		{"template_components", []any{nil}, 400, ""},
	} {
		body := start()
		body[v.field] = v.value
		call("/send", body, v.status, v.code)
	}
	call("/send", start(), 409, "session_scope_changed", true)
	exec(`UPDATE user_accounts SET role='agent',role_id=NULL WHERE user_id=$1`, user)
	call("/send", start(), 403, "chat_send_forbidden")
	exec(`UPDATE user_accounts SET role='admin' WHERE user_id=$1`, user)
	exec(`UPDATE users SET is_active=false WHERE id=$1`, user)
	call("/send", start(), 403, "chat_send_forbidden")
	exec(`UPDATE users SET is_active=true WHERE id=$1`, user)
	exec(`UPDATE whatsapp_cloud_credentials SET token_expires_at=now()-interval '1 day' WHERE device_id=$1`, device.ID)
	call("/send", start(), 409, "cloud_credential_unavailable")
	exec(`UPDATE whatsapp_cloud_credentials SET token_expires_at=NULL WHERE device_id=$1`, device.ID)
	exec(`UPDATE devices SET api_templates_enabled=false WHERE id=$1`, device.ID)
	call("/send", start(), 409, "cloud_templates_not_ready")
	exec(`UPDATE devices SET api_templates_enabled=true,api_sending_enabled=false WHERE id=$1`, device.ID)
	call("/send", start(), 409, "cloud_channel_not_ready")
	exec(`UPDATE devices SET api_sending_enabled=true,api_webhook_status='subscription_error' WHERE id=$1`, device.ID)
	call("/send", start(), 409, "cloud_channel_not_ready")
	channels := call("/channels", nil, 200, "")
	var seen bool
	for _, raw := range channels["channels"].([]any) {
		line := raw.(map[string]any)
		if line["id"] == device.ID.String() {
			seen = true
			if line["api_sending_enabled"] == true {
				t.Fatal("unsubscribed line advertised as sendable")
			}
		}
		if line["account_id"] != account.String() {
			t.Fatal("another tenant's line returned")
		}
	}
	if !seen {
		t.Fatal("missing disabled channel")
	}
	exec(`UPDATE devices SET api_webhook_status='subscribed' WHERE id=$1`, device.ID)
	unchanged()
	check(`SELECT NOT EXISTS(SELECT FROM chats WHERE account_id=$1) AND NOT EXISTS(SELECT FROM whatsapp_opt_ins WHERE account_id=$1)`, account)
	exec(`INSERT INTO whatsapp_opt_ins(account_id,phone,source,consented_at,revoked_at)
 VALUES($1,'16505550102','contract',now()-interval '1 day',now())`, account)
	body := start()
	body["to"] = "16505550102"
	call("/send", body, 422, "whatsapp_opt_in_required")
	unchanged()
	check(`SELECT revoked_at IS NOT NULL AND contact_id IS NULL FROM whatsapp_opt_ins WHERE account_id=$1 AND phone='16505550102'`, account)
	check(`SELECT NOT EXISTS(SELECT FROM chats WHERE account_id=$1)`, account)
	if sends != 0 {
		t.Fatal("invalid preflight reached Meta")
	}

	// A manual opt-in cannot restore a retired phone. Other lines in the
	// same account have separate evidence for this address.
	const former = "16505550197@s.whatsapp.net"
	if err := s.cloudSync().RetireAddress(ctx, account, device.ID, "", "", former, time.Now()); err != nil {
		t.Fatal(err)
	}
	if retired, err := s.cloudSync().PhoneRetired(ctx, account, second.ID, former); err != nil || retired {
		t.Fatal("retirement crossed a line", err)
	}
	body = start()
	body["to"] = "16505550197"
	call("/send", body, 409, "cloud_number_changed")
	unchanged()
	check(`SELECT NOT EXISTS(SELECT FROM chats WHERE account_id=$1)
	  AND NOT EXISTS(SELECT FROM whatsapp_opt_ins WHERE account_id=$1 AND phone='16505550197')`, account)
	if sends != 0 {
		t.Fatal("retired phone reached the transport")
	}

	operation := uuid.NewString()
	body = start()
	body["client_operation_id"] = operation
	result := call("/send", body, 200, "")
	if result["operation_id"] != operation || last.Type != "template" || last.To != "16505550101" || last.Recipient != "" || last.Template.Name != "confirmacion" {
		t.Fatal("incorrect number, template or operation")
	}
	call("/send", body, 200, "")
	call("/send", body, 409, "session_scope_changed", true)
	if sends != 1 {
		t.Fatal("duplicate send on replay")
	}
	unchanged()
	check(`SELECT count(*)=1 FROM whatsapp_opt_ins WHERE account_id=$1 AND phone='16505550101' AND contact_id=$2 AND created_by=$3 AND source='contract' AND revoked_at IS NULL`, account, contact, user)
	check(`SELECT count(*)=1 FROM messages WHERE account_id=$1 AND device_id=$2 AND send_operation_id=$3 AND sender->>'user_id'=$4`, account, device.ID, operation, user.String())
	var chat uuid.UUID
	if err := db.QueryRow(ctx, `SELECT id FROM chats WHERE account_id=$1 AND device_id=$2 AND contact_id=$3`, account, device.ID, contact).Scan(&chat); err != nil {
		t.Fatal(err)
	}
	body = fiber.Map{"chat_id": chat, "device_id": second.ID, "type": "template", "template_id": utility}
	call("/send", body, 409, "chat_binding_changed")
	body["device_id"] = device.ID
	body["to"] = "16505550104"
	call("/send", body, 409, "chat_binding_changed")
	delete(body, "to")
	// The first send needed no AI setup. Once the account has a bot,
	// neither an in-flight reply nor a reservation timeout may reach Meta.
	check(`SELECT NOT EXISTS(SELECT FROM ai_bot_credentials WHERE account_id=$1)
		AND NOT EXISTS(SELECT FROM ai_bot_chat_controls WHERE account_id=$1)`, account)
	body["client_operation_id"] = uuid.NewString()
	exec(`INSERT INTO ai_bot_credentials(account_id,updated_by) VALUES($1,$2)`, account, user)
	exec(`INSERT INTO ai_bot_runs(account_id,bot_id,publication_id,chat_id,contact_id,binding_revision,incoming_id,incoming_digest,state)
		VALUES($1,gen_random_uuid(),gen_random_uuid(),$2,$3,0,gen_random_uuid(),sha256('fixture'::bytea),'sending')`, account, chat, contact)
	call("/send", body, 409, "ai_bot_sending")
	exec(`DELETE FROM ai_bot_runs WHERE account_id=$1`, account)
	func() {
		hold, err := db.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer hold.Rollback(ctx)
		if _, err := hold.Exec(ctx, `SELECT FROM ai_bot_credentials WHERE account_id=$1 FOR UPDATE`, account); err != nil {
			t.Fatal(err)
		}
		call("/send", body, 409, "ai_bot_reservation_unavailable")
	}()
	check(`SELECT state='failed' AND provider_message_id IS NULL FROM chat_send_operations WHERE account_id=$1 AND id=$2`, account, body["client_operation_id"])
	if sends != 1 {
		t.Fatal("unreserved manual reply reached Meta")
	}
	call("/send", body, 200, "")
	call("/send", body, 200, "")
	delete(body, "client_operation_id")
	exec(`DELETE FROM ai_bot_credentials WHERE account_id=$1`, account)
	if last.To != "16505550101" || last.Type != "template" {
		t.Fatal("existing consent addressed the wrong number")
	}
	exec(`UPDATE contacts SET do_not_contact=true WHERE id=$1`, contact)
	call("/send", body, 409, "do_not_contact")
	exec(`UPDATE contacts SET do_not_contact=false WHERE id=$1`, contact)
	exec(`UPDATE whatsapp_opt_ins SET revoked_at=now() WHERE account_id=$1 AND contact_id=$2`, account, contact)
	call("/send", body, 422, "whatsapp_opt_in_required")
	call("/send", start(), 422, "whatsapp_opt_in_required")
	call("/send", fiber.Map{"chat_id": chat, "type": "text", "body": "Hola"}, 422, "outside_customer_service_window")
	if sends != 2 {
		t.Fatal("invalid recipient reached Meta")
	}

	// New contacts and the explicit evidence link are created together.
	body = start()
	body["to"] = "16505550103"
	call("/send", body, 200, "")
	check(`SELECT count(*)=1 FROM chats c JOIN contacts p ON p.id=c.contact_id
 JOIN whatsapp_opt_ins i ON i.contact_id=p.id AND i.account_id=c.account_id
 WHERE c.account_id=$1 AND c.device_id=$2 AND p.phone='16505550103' AND i.phone=p.phone AND c.jid=p.jid`, account, device.ID)
	// A recent live inbound message can support only a confirmed UTILITY
	// response. History and an open clock alone are not evidence.
	const bsuid = "PE.000000001"
	inbound := cloudWebhookMessage{ID: "wamid.private", FromUserID: bsuid, Timestamp: strconv.FormatInt(time.Now().Add(-time.Minute).Unix(), 10), Type: "text"}
	inbound.Text = &struct {
		Body string `json:"body"`
	}{Body: "Consulta de prueba"}
	if err := s.processCloudAPIMessage(ctx, device, "Persona de prueba", inbound); err != nil {
		t.Fatal(err)
	}
	var privateChat uuid.UUID
	privateJID := opaqueCloudJID(account, *device.WABAID, bsuid)
	if err := db.QueryRow(ctx, `SELECT id FROM chats WHERE account_id=$1 AND device_id=$2 AND jid=$3`, account, device.ID, privateJID).Scan(&privateChat); err != nil {
		t.Fatal(err)
	}
	private := fiber.Map{"chat_id": privateChat, "device_id": device.ID, "type": "template", "template_id": utility}
	call("/send", private, 422, "whatsapp_opt_in_required")
	private["opt_in_confirmed"] = true
	private["template_id"] = marketing
	call("/send", private, 422, "private_template_unsupported")
	private["template_id"] = utility
	exec(`UPDATE messages SET sender='{"origin":"history"}'::jsonb WHERE chat_id=$1`, privateChat)
	call("/send", private, 422, "outside_customer_service_window")
	exec(`UPDATE messages SET sender=NULL, timestamp=now()-interval '25 hours' WHERE chat_id=$1`, privateChat)
	call("/send", private, 422, "outside_customer_service_window")
	exec(`UPDATE messages SET timestamp=now()-interval '1 minute' WHERE chat_id=$1`, privateChat)
	exec(`UPDATE chats SET customer_service_window_expires_at=now()-interval '1 minute' WHERE id=$1`, privateChat)
	call("/send", private, 422, "outside_customer_service_window")
	exec(`UPDATE chats SET customer_service_window_expires_at=now()+interval '1 hour' WHERE id=$1`, privateChat)
	exec(`UPDATE cloud_peer_addresses SET bsuid='PE.000000002' WHERE account_id=$1 AND peer_jid=$2`, account, privateJID)
	call("/send", private, 409, "cloud_recipient_unverified")
	exec(`UPDATE cloud_peer_addresses SET bsuid=$3 WHERE account_id=$1 AND peer_jid=$2`, account, privateJID, bsuid)
	if sends != 3 {
		t.Fatal("unverified private template reached Meta")
	}
	call("/send", private, 200, "")
	if sends != 4 || last.To != "" || last.Recipient != bsuid || last.Type != "template" || last.Template.Name != "confirmacion" {
		t.Fatal("incorrect private template destination")
	}
	private["opt_in_confirmed"] = false
	call("/send", private, 422, "whatsapp_opt_in_required")
	check(`SELECT NOT EXISTS(SELECT FROM whatsapp_opt_ins WHERE account_id=$1
 AND (phone NOT IN ('16505550101','16505550102','16505550103') OR contact_id=(SELECT contact_id FROM chats WHERE id=$2)))`, account, privateChat)
	check(`SELECT coalesce(p.phone,'')='' FROM contacts p JOIN chats c ON c.contact_id=p.id WHERE c.id=$1`, privateChat)
	exec(`INSERT INTO whatsapp_opt_ins(account_id,phone,contact_id,source,consented_at,revoked_at)
 SELECT account_id,'16505550108',contact_id,'contract',now()-interval '1 day',now() FROM chats WHERE id=$1`, privateChat)
	private["opt_in_confirmed"] = true
	call("/send", private, 422, "whatsapp_opt_in_required")

	// The same client operation can be corrected only after a definitive
	// rejection. A lost result must never trigger another POST.
	s.abuseLimiter = newInMemoryAbuseLimiter()
	body = fiber.Map{"chat_id": privateChat, "device_id": device.ID, "type": "text", "body": "Respuesta", "client_operation_id": uuid.NewString()}
	status, response = 400, `{"error":{"code":131047,"message":"private-upstream-error"}}`
	result = call("/send", body, 422, "meta_send_rejected")
	if result["operation_id"] != body["client_operation_id"] {
		t.Fatal("missing operation receipt")
	}
	check(`SELECT state='failed' FROM chat_send_operations WHERE account_id=$1 AND id=$2`, account, body["client_operation_id"])
	status, response = 200, ""
	call("/send", body, 200, "")
	if last.Type != "text" || last.To != "" || last.Recipient != bsuid {
		t.Fatal("private text leaked recipient")
	}
	// A different multipart boundary must still recover the same receipt.
	// Reject changed bytes, stale sessions and a closing window mid-upload.
	t.Run("attachment", func(t *testing.T) {
		s.abuseLimiter = newInMemoryAbuseLimiter()
		defer func() { s.abuseLimiter = newInMemoryAbuseLimiter() }()
		id := uuid.NewString()
		fields := map[string]string{"device_id": device.ID.String(), "chat_id": privateChat.String(), "client_operation_id": id, "body": " Para revisar "}
		const pdf = "%PDF-1.7\n% datos para prueba\n%%EOF"
		sendFile := func(raw, scope string, want int, code string) fiber.Map {
			t.Helper()
			req := attachmentRequest(t, fields, "Revisión.pdf", []byte(raw), nil)
			req.Header.Set("X-Chat-Account-ID", account.String())
			req.Header.Set("X-Chat-User-ID", user.String())
			req.Header.Set("X-Chat-Session-Scope", scope)
			res, err := app.Test(req, -1)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			data, err := io.ReadAll(res.Body)
			var got fiber.Map
			if err != nil || json.Unmarshal(data, &got) != nil || res.StatusCode != want || code != "" && got["code"] != code {
				t.Fatalf("attachment expected %d %s, got %d %.300s", want, code, res.StatusCode, data)
			}
			for _, secret := range []string{bsuid, "synthetic-token", "fixture-only", "private-upstream-error", "%PDF-", "23800001"} {
				if strings.Contains(string(data), secret) {
					t.Fatal("attachment disclosed protected metadata")
				}
			}
			return got
		}
		before := sends
		call("/send", fiber.Map{"chat_id": privateChat, "device_id": device.ID, "type": "attachment", "client_operation_id": uuid.NewString()}, 400, "cloud_attachment_invalid")
		sendFile(pdf, "stale", 409, "session_scope_changed")
		fields["client_operation_id"] = uuid.NewString()
		fields["device_id"] = second.ID.String()
		sendFile(pdf, "composer", 409, "chat_binding_changed")
		fields["device_id"] = device.ID.String()
		fields["client_operation_id"] = uuid.NewString()
		sendFile("not really PDF", "composer", 400, "cloud_attachment_invalid")
		if uploads != 0 || sends != before {
			t.Fatal("invalid attachment reached provider")
		}
		fields["client_operation_id"] = id
		result := sendFile(pdf, "composer", 200, "")
		msg, ok := result["message"].(map[string]any)
		if !ok || msg["media_url"] != "/api/media/cloud/"+privateChat.String()+"/"+fmt.Sprint(msg["id"]) || result["operation_id"] != id || result["warning"] != nil {
			t.Fatalf("missing durable receipt %#v", result)
		}
		if uploads != 1 || uploaded != pdf || sends != before+1 || last.To != "" || last.Recipient != bsuid || last.Type != "document" || last.Document.ID != "23800001" || last.Document.Caption != "Para revisar" || last.Document.Filename != "Revisión.pdf" {
			t.Fatal("wrong document, line, recipient or number of attempts")
		}
		check(`SELECT count(*)=1 FROM messages WHERE account_id=$1 AND chat_id=$2 AND device_id=$3 AND is_from_me AND cloud_media_id='23800001' AND media_filename='Revisión.pdf' AND media_size=$4 AND media_mimetype='application/pdf' AND body='Para revisar' AND message_type='document'`, account, privateChat, device.ID, len(pdf))
		check(`SELECT state='sent' AND response::text NOT LIKE '%PDF-%' AND response::text NOT LIKE '%synthetic-token%' FROM chat_send_operations WHERE account_id=$1 AND id=$2`, account, id)
		sendFile(pdf, "composer", 200, "")
		sendFile(pdf+"\n", "composer", 409, "send_operation_conflict")
		if uploads != 1 || sends != before+1 {
			t.Fatal("attachment was repeated")
		}
		fields["client_operation_id"] = uuid.NewString()
		status, response = 400, `{"error":{"code":100,"message":"private-upstream-error"}}`
		sendFile(pdf, "composer", 422, "cloud_attachment_upload_failed")
		status, response = 200, ""
		if uploads != 2 || sends != before+1 {
			t.Fatal("delivered without upload acknowledgment")
		}
		fields["client_operation_id"] = uuid.NewString()
		duringUpload = func() error {
			_, err := db.Exec(ctx, `UPDATE chats SET customer_service_window_expires_at=now()-interval '1 minute' WHERE id=$1`, privateChat)
			return err
		}
		sendFile(pdf, "composer", 422, "outside_customer_service_window")
		duringUpload = nil
		fields["client_operation_id"] = uuid.NewString()
		sendFile(pdf, "composer", 422, "outside_customer_service_window")
		if uploads != 3 || sends != before+1 {
			t.Fatal("attachment escaped customer-service window")
		}
		exec(`UPDATE chats SET customer_service_window_expires_at=now()+interval '1 hour' WHERE id=$1`, privateChat)
	})
	for _, failure := range []struct {
		status   int
		response string
	}{
		{503, `{"error":{"code":131047,"message":"private-upstream-error"}}`},
		{400, `{"error":{"code":131047,"is_transient":true,"message":"private-upstream-error"}}`},
		{200, `{"messages":[]}`},
	} {
		status, response = failure.status, failure.response
		body["client_operation_id"] = uuid.NewString()
		before := sends
		call("/send", body, 502, "meta_send_failed")
		call("/send", body, 409, "send_outcome_pending")
		if sends != before+1 {
			t.Fatal("uncertain send replayed")
		}
		check(`SELECT state='uncertain' FROM chat_send_operations WHERE account_id=$1 AND id=$2`, account, body["client_operation_id"])
	}
	route := "/chats/" + privateChat.String() + "/messages/wamid.private/reaction"
	reaction := fiber.Map{"device_id": second.ID, "emoji": "👍", "operation_id": uuid.NewString()}
	before := sends
	call(route, reaction, 409, "chat_binding_changed")
	reaction["device_id"] = device.ID
	call(route, reaction, 409, "session_scope_changed", true)
	exec(`UPDATE messages SET provider='whatsapp_web' WHERE chat_id=$1 AND message_id='wamid.private'`, privateChat)
	call(route, reaction, 409, "reaction_target_invalid")
	exec(`UPDATE messages SET provider='whatsapp_cloud_api' WHERE chat_id=$1 AND message_id='wamid.private'`, privateChat)
	if sends != before {
		t.Fatal("stale reaction reached provider")
	}
	status, response = 400, `{"error":{"code":131047,"message":"private-upstream-error"}}`
	call(route, reaction, 422, "meta_send_rejected")
	status, response = 200, `{"messages":[]}`
	if res := call(route, reaction, 202, ""); res["state"] != "provider_outcome_unknown" || res["operation_id"] != reaction["operation_id"] {
		t.Fatal("uncertain reaction lost correlation")
	}
	status, response = 200, ""
	if res := call(route, reaction, 200, ""); res["operation_id"] != reaction["operation_id"] || last.To != "" || last.Recipient != bsuid || last.Type != "reaction" {
		t.Fatal("incorrect reaction recipient")
	}

	// Bind a manual CRM profile only when it is the sole owner. A conflicting
	// phone or a private JID must roll back the whole preparation.
	s.abuseLimiter = newInMemoryAbuseLimiter()
	manual := uuid.New()
	exec(`INSERT INTO contacts(id,account_id,jid,phone,name,push_name)
 VALUES($1,$2,$3,'16505550104','Registro manual','Conservar')`, manual, account, "manual_"+manual.String()+"@clarin.contact")
	body = start()
	body["to"] = "16505550104"
	call("/send", body, 200, "")
	check(`SELECT count(*)=1 FROM contact_aliases a JOIN contacts p ON p.id=a.contact_id AND p.account_id=a.account_id
 WHERE a.account_id=$1 AND a.contact_id=$2 AND a.normalized_value='16505550104@s.whatsapp.net'
 AND p.push_name='Conservar' AND p.name='Registro manual'`, account, manual)
	exec(`INSERT INTO contacts(account_id,jid,phone)
 VALUES($1,'16505550105@s.whatsapp.net','16505550105'),($1,'manual_second@clarin.contact','16505550105'),
       ($1,'16660606@lid','16505550106')`, account)
	before = sends
	for _, number := range []string{"16505550105", "16505550106"} {
		body["to"] = number
		call("/send", body, 409, "cloud_recipient_unverified")
		check(`SELECT NOT EXISTS(SELECT FROM whatsapp_opt_ins WHERE account_id=$1 AND phone=$2)
 AND NOT EXISTS(SELECT FROM chats WHERE account_id=$1 AND jid=$2::text||'@s.whatsapp.net')`, account, number)
	}
	if sends != before {
		t.Fatal("ambiguous contact reached Meta")
	}

	// A WhatsApp inquiry alone is not commercial consent. A manual grant
	// must keep this exact chat and contact. Never restore an opt-out.
	var manualChat uuid.UUID
	if err := db.QueryRow(ctx, `SELECT id FROM chats WHERE account_id=$1 AND contact_id=$2 AND device_id=$3`, account, manual, device.ID).Scan(&manualChat); err != nil {
		t.Fatal(err)
	}
	// A manual UTILITY permission is not proof of permission to advertise.
	call("/send", fiber.Map{"chat_id": manualChat, "device_id": device.ID, "type": "template", "template_id": marketing}, 422, "whatsapp_marketing_opt_in_required")
	check(`SELECT NOT EXISTS(SELECT FROM cloud_marketing_consents WHERE account_id=$1)`, account)
	exec(`UPDATE whatsapp_opt_ins SET source='whatsapp_inbound',created_by=NULL,proof_note='incoming' WHERE account_id=$1 AND contact_id=$2`, account, manual)
	body = fiber.Map{"chat_id": manualChat, "device_id": device.ID, "type": "template", "template_id": utility}
	call("/send", body, 200, "")
	before = sends
	body["template_id"] = marketing
	call("/send", body, 422, "whatsapp_marketing_opt_in_required")
	body["opt_in_confirmed"] = true
	body["opt_in_source"] = "whatsapp_inbound"
	call("/send", body, 422, "whatsapp_marketing_opt_in_required")
	body["opt_in_source"] = "contract"
	body["opt_in_note"] = strings.Repeat("x", 501)
	call("/send", body, 400, "")
	body["opt_in_note"] = "Autorización comercial de prueba"
	body["opt_in_confirmed"] = false
	call("/send", body, 422, "whatsapp_marketing_opt_in_required")
	check(`SELECT source='whatsapp_inbound' AND created_by IS NULL AND proof_note='incoming'
 FROM whatsapp_opt_ins WHERE account_id=$1 AND contact_id=$2`, account, manual)
	if sends != before {
		t.Fatal("marketing without explicit opt-in reached Meta")
	}
	body["opt_in_confirmed"] = true
	call("/send", body, 200, "")
	if last.Type != "template" || last.Template.Name != "promocion" || last.To != "16505550104" || last.Recipient != "" {
		t.Fatal("unexpected marketing recipient")
	}
	check(`SELECT count(*)=1 AND bool_and(c.id=$3 AND c.contact_id=$2 AND i.created_by=$4 AND i.source='contract'
 AND i.proof_note='Autorización comercial de prueba') FROM chats c JOIN whatsapp_opt_ins i
 ON i.account_id=c.account_id AND i.contact_id=c.contact_id WHERE c.account_id=$1 AND c.contact_id=$2`, account, manual, manualChat, user)
	check(`SELECT count(*)=1 FROM cloud_marketing_consents WHERE account_id=$1 AND device_id=$2 AND contact_id=$3
 AND phone='16505550104' AND created_by=$4 AND source='contract' AND proof_note='Autorización comercial de prueba'`, account, device.ID, manual, user)
	promo := fiber.Map{"chat_id": manualChat, "device_id": device.ID, "type": "template", "template_id": marketing}
	call("/send", promo, 200, "")

	// Marketing permission belongs to one line, even for a shared CRM owner.
	s.abuseLimiter = newInMemoryAbuseLimiter()
	otherPromo := template(second, "otra_promocion", "MARKETING", "approved")
	otherChat := uuid.New()
	exec(`INSERT INTO chats(id,account_id,device_id,contact_id,jid,channel_key)
 VALUES($1,$2,$3,$4,'16505550104@s.whatsapp.net','whatsapp_cloud_api:'||$3::uuid::text)`, otherChat, account, second.ID, manual)
	call("/send", fiber.Map{"chat_id": otherChat, "device_id": second.ID, "type": "template", "template_id": otherPromo}, 422, "whatsapp_marketing_opt_in_required")

	// A masked stop can arrive before the binding. Once the line verifies
	// the recipient, neither a manual grant nor starting over may bypass it.
	now := time.Now().Unix()
	const masked = "US.000000104"
	marketingWebhook(t, s, device, preferenceEvent("", masked, "stop", now-4))
	if _, err := s.cloudSync().BindAddress(ctx, account, device.ID, masked, "16505550104@s.whatsapp.net"); err != nil {
		t.Fatal(err)
	}
	before = sends
	call("/send", promo, 422, "whatsapp_marketing_stopped")
	call("/send", body, 422, "whatsapp_marketing_stopped")
	compose := start()
	compose["to"], compose["template_id"] = "16505550104", marketing
	call("/send", compose, 422, "whatsapp_marketing_stopped")
	compose["to"] = "16505550109"
	marketingWebhook(t, s, device, preferenceEvent("16505550109", "", "stop", now-3))
	call("/send", compose, 422, "whatsapp_marketing_stopped")
	check(`SELECT NOT EXISTS(SELECT FROM whatsapp_opt_ins WHERE account_id=$1 AND phone='16505550109')
  AND NOT EXISTS(SELECT FROM contacts WHERE account_id=$1 AND phone='16505550109')`, account)
	if sends != before {
		t.Fatal("stopped marketing reached Meta")
	}
	call("/send", fiber.Map{"chat_id": manualChat, "device_id": device.ID, "type": "template", "template_id": utility}, 200, "")
	marketingWebhook(t, s, device, preferenceEvent("16505550104", masked, "resume", now-1))
	marketingWebhook(t, s, device, preferenceEvent("", masked, "stop", now-4))
	call("/send", promo, 200, "")
	exec(`UPDATE whatsapp_opt_ins SET revoked_at=now() WHERE account_id=$1 AND contact_id=$2`, account, manual)
	marketingWebhook(t, s, device, preferenceEvent("16505550104", "", "resume", now))
	before = sends
	call("/send", body, 422, "whatsapp_opt_in_required")
	check(`SELECT revoked_at IS NOT NULL FROM whatsapp_opt_ins WHERE account_id=$1 AND contact_id=$2`, account, manual)
	if sends != before {
		t.Fatal("marketing restored a revoked permission")
	}

	// Never acknowledge a message which arrived after the local read, a
	// revoked item, or a snapshot. Reject stale actors before mutating state.
	readRoute := "/chats/" + chat.String() + "/read"
	addInbound := func(id string, age int) {
		t.Helper()
		exec(`INSERT INTO messages(account_id,device_id,chat_id,provider,message_id,timestamp,is_read,is_from_me)
 VALUES($1,$2,$3,'whatsapp_cloud_api',$4,now()-make_interval(secs=>$5),false,false)`, account, device.ID, chat, id, age)
	}
	allowed := func(d *domain.Device, id string, want bool) {
		t.Helper()
		if got, err := repos.WhatsAppAPI.CanReportCloudRead(ctx, d, chat, id); err != nil || got != want {
			t.Fatalf("read eligibility %q got %v want %v: %v", id, got, want, err)
		}
	}
	call(readRoute, fiber.Map{}, 200, "")
	addInbound("wamid.read.old", 180)
	call(readRoute, fiber.Map{}, 409, "session_scope_changed", true)
	allowed(device, "wamid.read.old", false)
	if len(receipts) != 0 {
		t.Fatal("empty chat or stale actor sent a receipt")
	}
	read := call(readRoute, fiber.Map{}, 200, "")
	if read["read_through"] != "wamid.read.old" || len(receipts) != 1 || receipts[0] != read["read_through"] {
		t.Fatal("receipt must report the exact committed read boundary")
	}
	addInbound("wamid.read.new", 120)
	allowed(device, "wamid.read.old", true)
	allowed(device, "wamid.read.new", false)
	allowed(second, "wamid.read.old", false)
	allowed(foreign, "wamid.read.old", false)
	exec(`UPDATE messages SET is_revoked=true WHERE chat_id=$1 AND message_id='wamid.read.new'`, chat)
	call(readRoute, fiber.Map{}, 200, "")
	allowed(device, "wamid.read.new", false)
	addInbound("wamid.read.history", 60)
	exec(`UPDATE messages SET sender='{"origin":"history"}'::jsonb WHERE chat_id=$1 AND message_id='wamid.read.history'`, chat)
	call(readRoute, fiber.Map{}, 200, "")
	allowed(device, "wamid.read.history", false)
	check(`SELECT count(*)=3 AND bool_and(is_read) FROM messages WHERE chat_id=$1 AND NOT is_from_me`, chat)
	if len(receipts) != 1 {
		t.Fatal("revocation or imported history triggered a read receipt")
	}
	exec(`UPDATE chats SET cloud_address_retired_at=now() WHERE id=$1`, chat)
	allowed(device, "wamid.read.old", false)

	// The inbox rendered A. B arrived before the read POST. Report A only.
	addInbound("wamid.boundary.a", 40)
	addInbound("wamid.boundary.b", 20)
	var boundary uuid.UUID
	if err := db.QueryRow(ctx, `SELECT id FROM messages WHERE chat_id=$1 AND message_id='wamid.boundary.a'`, chat).Scan(&boundary); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []any{"", nil, 123} {
		call(readRoute, fiber.Map{"through_message_id": bad}, 400, "")
	}
	for _, bad := range []string{"wamid.private", "wamid.read.history", "wamid.read.new", "wamid.out.1", uuid.NewString()} {
		call(readRoute, fiber.Map{"through_message_id": bad}, 422, "cloud_read_target_invalid")
	}
	check(`SELECT count(*)=2 FROM messages WHERE chat_id=$1 AND NOT is_read AND NOT is_from_me`, chat)
	exec(`UPDATE chats SET cloud_address_retired_at=NULL WHERE id=$1`, chat)
	read = call(readRoute, fiber.Map{"through_message_id": boundary}, 200, "")
	if read["read_through"] != "wamid.boundary.a" || read["unread_count"] != float64(1) || len(receipts) != 2 || receipts[1] != "wamid.boundary.a" {
		t.Fatal("advanced beyond the rendered message")
	}
	allowed(device, "wamid.boundary.b", false)
	read = call(readRoute, fiber.Map{"through_message_id": "wamid.boundary.b"}, 200, "")
	if read["read_through"] != "wamid.boundary.b" || read["unread_count"] != float64(0) || len(receipts) != 3 || receipts[2] != "wamid.boundary.b" {
		t.Fatal("incorrect second boundary")
	}

	// An imported thread has neither a service window nor permission to
	// send templates. Only an explicit grant can unlock this utility reply.
	s.abuseLimiter = newInMemoryAbuseLimiter()
	const historical = "16505550111"
	message := cloudWebhookMessage{ID: "wamid.imported.utility", Type: "text", From: historical,
		Timestamp: strconv.FormatInt(time.Now().Add(-48*time.Hour).Unix(), 10)}
	if err := s.importCloudItem(ctx, device, cloudImportMessage{Phone: historical, Message: message}, false); err != nil {
		t.Fatal(err)
	}
	var historyChat, historyContact uuid.UUID
	if err := db.QueryRow(ctx, `SELECT id,contact_id FROM chats WHERE account_id=$1 AND device_id=$2 AND jid=$3 AND customer_service_window_expires_at IS NULL`,
		account, device.ID, historical+"@s.whatsapp.net").Scan(&historyChat, &historyContact); err != nil {
		t.Fatal(err)
	}
	historicalReply := fiber.Map{"chat_id": historyChat, "device_id": device.ID, "type": "template", "template_id": utility}
	before = sends
	call("/send", historicalReply, 422, "whatsapp_utility_opt_in_required")
	historicalReply["opt_in_confirmed"], historicalReply["opt_in_source"] = true, "whatsapp_inbound"
	call("/send", historicalReply, 422, "whatsapp_utility_opt_in_required")
	historicalReply["opt_in_source"], historicalReply["opt_in_note"] = "contract", "Matrícula"
	historicalReply["opt_in_confirmed"] = false
	call("/send", historicalReply, 422, "whatsapp_utility_opt_in_required")
	historicalReply["opt_in_confirmed"] = true
	exec(`UPDATE messages SET sender=NULL WHERE chat_id=$1`, historyChat)
	call("/send", historicalReply, 422, "whatsapp_opt_in_required")
	exec(`UPDATE messages SET sender='{"origin":"history"}'::jsonb WHERE chat_id=$1`, historyChat)
	exec(`UPDATE contacts SET do_not_contact=true WHERE id=$1`, historyContact)
	call("/send", historicalReply, 409, "do_not_contact")
	exec(`UPDATE contacts SET do_not_contact=false WHERE id=$1`, historyContact)
	conflict := uuid.New()
	exec(`INSERT INTO contacts(id,account_id,jid,phone) VALUES($1,$2,'duplicate_history@clarin.contact',$3)`, conflict, account, historical)
	call("/send", historicalReply, 409, "cloud_recipient_unverified")
	exec(`DELETE FROM contacts WHERE id=$1`, conflict)
	check(`SELECT NOT EXISTS(SELECT FROM whatsapp_opt_ins WHERE account_id=$1 AND phone=$2)`, account, historical)
	if sends != before {
		t.Fatal("history treated as permission")
	}
	historicalReply["client_operation_id"] = uuid.NewString()
	call("/send", historicalReply, 200, "")
	call("/send", historicalReply, 200, "")
	if sends != before+1 || last.To != historical || last.Template.Name != "confirmacion" {
		t.Fatal("unexpected imported chat delivery")
	}
	check(`SELECT count(*)=1 AND bool_and(c.id=$3 AND c.contact_id=$4 AND i.created_by=$5 AND i.source='contract' AND i.proof_note='Matrícula'
   AND c.customer_service_window_expires_at IS NULL) FROM chats c JOIN whatsapp_opt_ins i ON i.account_id=c.account_id AND i.contact_id=c.contact_id
   WHERE c.account_id=$1 AND i.phone=$2`, account, historical, historyChat, historyContact, user)
	check(`SELECT NOT EXISTS(SELECT FROM cloud_marketing_consents WHERE account_id=$1 AND phone=$2)`, account, historical)
	call("/send", fiber.Map{"chat_id": historyChat, "type": "text", "body": "Hola"}, 422, "outside_customer_service_window")
	call("/send", fiber.Map{"chat_id": historyChat, "type": "template", "template_id": marketing}, 422, "whatsapp_marketing_opt_in_required")
	exec(`UPDATE whatsapp_opt_ins SET revoked_at=now() WHERE account_id=$1 AND phone=$2`, account, historical)
	historicalReply["client_operation_id"] = uuid.NewString()
	call("/send", historicalReply, 422, "whatsapp_opt_in_required")
	check(`SELECT revoked_at IS NOT NULL FROM whatsapp_opt_ins WHERE account_id=$1 AND phone=$2`, account, historical)
	if sends != before+1 {
		t.Fatal("utility grant bypassed a restriction")
	}

	// The catalog can neither activate a disconnected line nor undo a pause
	// that occurs while the provider is answering the GET.
	route = "/sync/" + device.ID.String()
	if err := repos.WhatsAppAPI.MarkCloudDeviceError(ctx, account, device.ID, "subscription_error"); err != nil {
		t.Fatal(err)
	}
	call(route, fiber.Map{}, 409, "cloud_channel_not_ready")
	if catalogs != 0 {
		t.Fatal("catalog requested for a failed subscription")
	}
	check(`SELECT status='disconnected' AND NOT api_sending_enabled AND NOT api_templates_enabled AND api_webhook_status='subscription_error' FROM devices WHERE id=$1`, device.ID)
	if err := repos.WhatsAppAPI.ActivateCloudDevice(ctx, account, device.ID, "receiving", false); err != nil {
		t.Fatal(err)
	}
	response = `{"data":[{"id":"1200088","name":"renovada","language":"es","category":"UTILITY","status":"APPROVED","components":[]}]}`
	call(route, fiber.Map{}, 200, "")
	check(`SELECT status='connected' AND api_sending_enabled AND api_templates_enabled AND api_webhook_status='receiving' FROM devices WHERE id=$1`, device.ID)
	check(`SELECT count(*)=1 AND bool_and(name='renovada') FROM whatsapp_message_templates WHERE device_id=$1`, device.ID)
	response = `{"data":[{"id":"1200089","name":"parcial","language":"es","category":"UTILITY","status":"APPROVED"},{"name":"invalid"}]}`
	call(route, fiber.Map{}, 502, "template_sync_failed")
	check(`SELECT count(*)=1 AND bool_and(name='renovada') FROM whatsapp_message_templates WHERE device_id=$1`, device.ID)
	response = ""
	duringCatalog = func() error { return s.cloudSync().Pause(ctx, account, device.ID) }
	call(route, fiber.Map{}, 409, "cloud_channel_not_ready")
	check(`SELECT status='disconnected' AND NOT api_sending_enabled AND NOT api_templates_enabled AND api_webhook_status='paused' FROM devices WHERE id=$1`, device.ID)
	check(`SELECT count(*)=1 AND bool_and(name='renovada') FROM whatsapp_message_templates WHERE device_id=$1`, device.ID)
}
