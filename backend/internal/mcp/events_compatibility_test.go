package mcp

// This opt-in harness is compiled only into go test. It cannot register a QA
// login, fixture injection endpoint or synthetic provider in the production
// binary. It creates its own disposable database on the explicit QA cluster.

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"image"
	"image/color"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/pkg/database"
)

type dotCompatibilityFixture struct {
	Kind, Name, MIME, MessageType, Question, Expected string
	Data                                              []byte
}

type dotCompatibilityState struct {
	Phase                  string            `json:"phase"`
	ActiveSubscriptions    int               `json:"active_subscriptions"`
	AcceptedEvents         int               `json:"accepted_events"`
	FailedEvents           int               `json:"failed_events"`
	OutsiderEvents         int               `json:"outsider_events"`
	AttachmentReads        map[string]int    `json:"attachment_reads"`
	InterpretationVerified map[string]bool   `json:"interpretation_verified"`
	FixtureSizes           map[string]int    `json:"fixture_sizes"`
	FixtureHashes          map[string]string `json:"fixture_hashes"`
	MissingFixtures        []string          `json:"missing_fixtures"`
	SyntheticReplies       int               `json:"synthetic_replies"`
	UpdatedAt              time.Time         `json:"updated_at"`
}

type dotCompatibilityHarness struct {
	mu                 sync.Mutex
	server             *MCPServer
	db                 *pgxpool.Pool
	account, user      uuid.UUID
	device, epoch      uuid.UUID
	chat, outsiderChat uuid.UUID
	clientID           uuid.UUID
	client             *domain.MCPClient
	origin, setupKey   string
	statePath          string
	fixtures           []dotCompatibilityFixture
	blobs              map[string]dotCompatibilityFixture
	state              dotCompatibilityState
	replies            []string
	operations         map[uuid.UUID]string
	finish             context.CancelFunc
}

func TestMCPEventsDotCompatibilityServer(t *testing.T) {
	listen, origin, setupKey := os.Getenv("MCP_EVENTS_COMPAT_LISTEN"), os.Getenv("MCP_EVENTS_COMPAT_PUBLIC_ORIGIN"), os.Getenv("MCP_EVENTS_COMPAT_SETUP_KEY")
	if listen == "" && origin == "" && setupKey == "" {
		t.Skip("opt-in real Dot compatibility harness; not an automated interpretation claim")
	}
	clientID, err := parseDotCompatibilityClientID(os.Getenv("MCP_EVENTS_COMPAT_CLIENT_ID"))
	if err != nil {
		t.Fatal("compatibility client ID must be a nonzero UUID")
	}
	callback := ""
	if path := os.Getenv("MCP_EVENTS_COMPAT_RESUME_CALLBACK_PATH"); path != "" {
		callback, err = readDotCompatibilityResumeCallback(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	resume, err := parseDotCompatibilityResume(os.Getenv("MCP_EVENTS_COMPAT_RESUME_DATABASE"), clientID, callback)
	if err != nil {
		t.Fatal(err)
	}
	_, dockerEnvironmentError := os.Stat("/.dockerenv")
	validListen := validDotCompatibilityListen(listen, os.Getenv("MCP_EVENTS_COMPAT_CONTAINER") == "1", dockerEnvironmentError == nil)
	public, publicErr := url.Parse(origin)
	if !validListen || publicErr != nil || public.Scheme != "https" || public.Hostname() == "" || public.Path != "" || public.RawQuery != "" || public.Fragment != "" || public.User != nil || len(setupKey) < 32 || os.Getenv("MCP_EVENTS_COMPAT_STATE_PATH") == "" {
		t.Fatal("compatibility harness requires an isolated listener, HTTPS origin, private setup key and state path")
	}
	duration := 30 * time.Minute
	if value := os.Getenv("MCP_EVENTS_COMPAT_DURATION"); value != "" {
		parsed, err := time.ParseDuration(value)
		if err != nil || parsed < time.Minute || parsed > 2*time.Hour {
			t.Fatal("compatibility duration must be between one minute and two hours")
		}
		duration = parsed
	}
	ctx, cancel := context.WithTimeout(context.Background(), duration)
	defer cancel()
	var h *dotCompatibilityHarness
	if resume.database == "" {
		h = newDotCompatibilityHarness(t, ctx, origin, setupKey)
	} else {
		h, err = resumeDotCompatibilityHarness(t, ctx, origin, setupKey, resume)
		if err != nil {
			t.Fatal(err)
		}
	}
	h.clientID = clientID
	h.finish = cancel
	listener, err := net.Listen("tcp", listen)
	if err != nil {
		t.Fatal("could not bind the isolated QA listener")
	}
	server := &http.Server{Handler: h.handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	defer server.Close()
	h.server.StartEventDeliveryWorker(ctx)
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			cancel()
		}
	}()
	t.Log("Isolated Dot compatibility endpoint ready; fixtures only; setup credentials are not logged.")
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		if err := h.updateState(ctx); err != nil && ctx.Err() == nil {
			t.Fatal("could not persist sanitized compatibility state")
		}
		select {
		case <-ctx.Done():
			h.mu.Lock()
			verified := len(h.state.InterpretationVerified) == 6
			for _, value := range h.state.InterpretationVerified {
				verified = verified && value
			}
			verified = verified && h.state.OutsiderEvents == 0 && len(h.state.MissingFixtures) == 0 && h.state.AcceptedEvents >= 6
			if !verified {
				h.state.Phase = "expired_unverified"
			}
			h.mu.Unlock()
			finalContext, finalCancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = h.updateState(finalContext)
			finalCancel()
			if !verified {
				t.Fatal("real Dot compatibility remains unverified; receipt/download alone is not interpretation")
			}
			return
		case <-ticker.C:
		}
	}
}

func validDotCompatibilityListen(address string, containerRequested, insideContainer bool) bool {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port == "" {
		return false
	}
	if host == "127.0.0.1" || host == "::1" {
		return true
	}
	// Exposure to the QA proxy network is explicit and available only inside
	// an actual container. Host execution remains loopback-only by default.
	return host == "0.0.0.0" && containerRequested && insideContainer
}

func parseDotCompatibilityClientID(raw string) (uuid.UUID, error) {
	if raw == "" {
		return uuid.Nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil || len(raw) != 36 || id == uuid.Nil {
		return uuid.Nil, errors.New("invalid compatibility client ID")
	}
	return id, nil
}

func (h *dotCompatibilityHarness) registerClient(ctx context.Context, callback string) (*domain.MCPClient, error) {
	if !domain.ValidMCPChatGPTRedirect(callback) {
		return nil, errors.New("invalid compatibility callback")
	}
	on, phone := true, "+12025550101"
	sender := &repository.MCPSenderSelection{DeviceID: h.device, EpochID: h.epoch}
	settings := repository.MCPClientSettings{SendOnly: &on, EventsEnabled: &on, EventsAuthorizedPhone: &phone}
	if h.clientID == uuid.Nil {
		return h.server.repos.MCP.CreateMessagingClient(ctx, h.account, h.user, "Dot QA aislado", callback, sender, settings)
	}
	// Test-only recovery preserves the public client identifier after losing a
	// disposable QA database. It restores neither OAuth tokens nor event grants.
	if _, err := h.db.Exec(ctx, `INSERT INTO mcp_clients(id,name,account_id,oauth_redirect_uri,token_hash,scope_type,created_by_user_id,activated_at)
	 SELECT $1::uuid,'Dot QA aislado',$2::uuid,$3::text,'oauth-only:'||$1::uuid::text,'account',$4::uuid,NOW()
	 FROM mcp_chat_account_admins WHERE account_id=$2::uuid AND user_id=$4::uuid FOR SHARE
	 ON CONFLICT(id) DO NOTHING`, h.clientID, h.account, callback, h.user); err != nil {
		return nil, err
	}
	client, err := h.server.repos.MCP.GetMessagingClient(ctx, h.account, h.clientID)
	if err != nil {
		return nil, err
	}
	if client.OAuthRedirectURI != callback || client.ScopeType != "account" || client.Status != "active" {
		return nil, errors.New("compatibility client identity conflicts with the registered owner or callback")
	}
	if err := h.server.repos.MCP.ChangeMessagingClient(ctx, h.account, h.user, h.clientID, "", "", sender, settings); err != nil {
		return nil, err
	}
	return h.server.repos.MCP.GetMessagingClient(ctx, h.account, h.clientID)
}

func newDotCompatibilityHarness(t *testing.T, ctx context.Context, origin, setupKey string) *dotCompatibilityHarness {
	t.Helper()
	raw := os.Getenv("MCP_TEST_DATABASE_URL")
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		t.Fatal("requires a disposable MCP_TEST_DATABASE_URL")
	}
	u.Path = "/postgres"
	admin, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal("cannot access QA PostgreSQL")
	}
	t.Cleanup(admin.Close)
	name := "clarin_dot_compat_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal("cannot create isolated compatibility database")
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanup, "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			t.Error("could not remove isolated compatibility database")
		}
	})
	u.Path = "/" + name
	db, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal("cannot open isolated compatibility database")
	}
	t.Cleanup(db.Close)
	if err = database.Migrate(db); err != nil {
		t.Fatal("compatibility database migration failed")
	}
	h := &dotCompatibilityHarness{db: db, account: uuid.New(), user: uuid.New(), device: uuid.New(), epoch: uuid.New(), origin: origin, setupKey: setupKey, statePath: os.Getenv("MCP_EVENTS_COMPAT_STATE_PATH"), blobs: make(map[string]dotCompatibilityFixture), operations: make(map[uuid.UUID]string)}
	h.state = dotCompatibilityState{Phase: "awaiting_setup", AttachmentReads: make(map[string]int), InterpretationVerified: make(map[string]bool), FixtureSizes: make(map[string]int), FixtureHashes: make(map[string]string), MissingFixtures: []string{}}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal("compatibility fixture creation failed")
		}
	}
	owner := uuid.New()
	exec(`INSERT INTO accounts(id,name) VALUES($1,'MCP Events QA ficticia')`, h.account)
	exec(`INSERT INTO users(id,account_id,username,email,password_hash) VALUES($1,$2,'dot-fixture','dot-fixture@example.invalid','unused')`, h.user, h.account)
	exec(`INSERT INTO user_accounts(user_id,account_id,role) VALUES($1,$2,'admin')`, h.user, h.account)
	exec(`INSERT INTO devices(id,account_id,name,status) VALUES($1,$2,'Asistente QA ficticio','connected')`, h.device, h.account)
	exec(`INSERT INTO whatsapp_conversation_owners(id,account_id,own_pn) VALUES($1,$2,'12025550100@s.whatsapp.net')`, owner, h.account)
	exec(`INSERT INTO whatsapp_device_owner_epochs(id,account_id,device_id,owner_id,session_fingerprint) VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$1::uuid::text)`, h.epoch, h.account, h.device, owner)
	repos := repository.NewRepositories(db)
	companion := repository.WithCompanionSession(ctx, h.epoch.String())
	for _, peer := range []struct {
		phone string
		dest  *uuid.UUID
	}{{"12025550101", &h.chat}, {"12025550102", &h.outsiderChat}} {
		chat, err := repos.Chat.GetOrCreate(companion, h.account, h.device, peer.phone+"@s.whatsapp.net", "Remitente QA ficticio")
		if err != nil {
			t.Fatal("could not create isolated fixture conversation")
		}
		*peer.dest = chat.ID
	}
	return configureDotCompatibilityHarness(t, h)
}

func configureDotCompatibilityHarness(t *testing.T, h *dotCompatibilityHarness) *dotCompatibilityHarness {
	t.Helper()
	repos := repository.NewRepositories(h.db)
	// OAuth bearer/refresh tokens are opaque and remain in PostgreSQL. A stable,
	// purpose-bound QA secret also lets subsequent restarts retain webhook keys.
	h.server = New(repos, service.NewServices(repos, nil, nil), hashKey("dot-compat-master:"+h.setupKey+":"+h.account.String()+":"+h.origin), "dot-compat-fixtures")
	h.fixtures = dotCompatibilityFixtures(t)
	for _, fixture := range h.fixtures {
		h.state.FixtureSizes[fixture.Kind] = len(fixture.Data)
		digest := sha256.Sum256(fixture.Data)
		h.state.FixtureHashes[fixture.Kind] = hex.EncodeToString(digest[:])
		if len(fixture.Data) == 0 && fixture.Kind != "text" {
			h.state.MissingFixtures = append(h.state.MissingFixtures, fixture.Kind)
		}
	}
	h.server.ReadEventFile = func(_ context.Context, key string, max int64) ([]byte, error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		fixture, exists := h.blobs[key]
		if !exists || int64(len(fixture.Data)) > max {
			return nil, errors.New("fixture unavailable")
		}
		h.state.AttachmentReads[fixture.Kind]++
		return append([]byte(nil), fixture.Data...), nil
	}
	h.server.ResolveSendPhone = func(_ context.Context, actor repository.MCPChatActor, phone string, _ uuid.UUID) (uuid.UUID, error) {
		if actor.Account != h.account || phone != "+12025550101" {
			return uuid.Nil, errors.New("QA recipient unavailable")
		}
		return h.chat, nil
	}
	h.server.SendChat = func(_ context.Context, actor repository.MCPChatActor, chat, key uuid.UUID, body string, _ bool, _ ...uuid.UUID) (*repository.MCPSendResult, error) {
		if actor.Account != h.account || chat != h.chat {
			return nil, errors.New("QA recipient unavailable")
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		if previous, exists := h.operations[key]; exists && previous != body {
			return nil, repository.ErrMCPSendConflict
		}
		if _, exists := h.operations[key]; !exists {
			h.operations[key] = body
			h.replies = append(h.replies, body)
			h.state.SyntheticReplies++
		}
		return &repository.MCPSendResult{OperationID: key, ChatID: chat, State: "sent"}, nil
	}
	return h
}

func (h *dotCompatibilityHarness) handler() http.Handler {
	routes := http.NewServeMux()
	routes.HandleFunc("/qa/", h.setupHandler)
	routes.HandleFunc("/oauth/authorize", h.server.oauthConsentHandler(func(_ context.Context, cookie string) (*service.JWTClaims, error) {
		if subtle.ConstantTimeCompare([]byte(cookie), []byte(h.cookie())) != 1 {
			return nil, errors.New("QA login required")
		}
		return &service.JWTClaims{AccountID: h.account, UserID: h.user}, nil
	}))
	routes.Handle("/", h.server.routes())
	return dotCompatibilityOriginAdapter(h.origin, routes)
}

func (h *dotCompatibilityHarness) cookie() string { return hashKey("fixture-cookie:" + h.setupKey) }

var dotCompatibilityPage = template.Must(template.New("qa").Parse(`<!doctype html><html lang="es"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Prueba aislada MCP Events</title><style>body{font:16px system-ui;max-width:860px;margin:2rem auto;padding:0 1rem}input,button{font:inherit;padding:.6rem}input[type=url]{width:95%}pre{white-space:pre-wrap;overflow-wrap:anywhere}section{padding:1rem;border:1px solid #cbd5e1;border-radius:12px;margin:1rem 0}</style><h1>Prueba aislada MCP Events → Dot</h1><p>Solo datos ficticios. Ningún número real recibe mensajes. Recibir o descargar un archivo no demuestra que Dot lo interpreta.</p>{{if .Login}}<form method="post" action="/qa/login"><label>Clave privada de QA <input type="password" name="key" required autocomplete="off"></label><button>Entrar</button></form>{{else}}<section><h2>1. Registrar conexión de prueba</h2><p>En ChatGPT añade un servidor MCP con URL <code>{{.Origin}}/mcp</code>. Pega abajo la URL exacta de retorno que genera ChatGPT.</p><form method="post" action="/qa/register"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="url" name="callback" required placeholder="https://chatgpt.com/connector/oauth/…"><button>Registrar</button></form>{{if .Client}}<p>Client ID: <code>{{.Client}}</code>. Sin secreto, autenticación none, permisos <code>mcp:send mcp:events</code>. Completa OAuth y pulsa Autorizar en la pantalla de Clarín QA.</p>{{end}}</section><section><h2>2. Pedir la suscripción a tu Dot</h2><p>En Dot selecciona la conexión QA y pide: «Suscríbete a whatsapp.assistant.message.received. Cuando llegue un mensaje, recupera su contenido y adjuntos con las herramientas de esta conexión, responde a su pregunta y usa send_chat_message para devolver la respuesta al chat_id del evento. No basta con confirmar que existe un archivo: analiza lo solicitado. Esta conexión solo contiene fixtures.»</p><p>Después de que exista una suscripción activa, emite las pruebas:</p><form method="post" action="/qa/emit"><input type="hidden" name="csrf" value="{{.CSRF}}"><button>Emitir fixtures autorizados y uno ajeno</button></form></section><section><h2>3. Comparar interpretación</h2>{{range .Fixtures}}<p><strong>{{.Kind}}</strong>: {{.Expected}}</p>{{end}}<p>Respuestas ficticias recibidas a través de send_chat_message:</p>{{range .Replies}}<pre>{{.}}</pre>{{else}}<p>Todavía no hay respuestas.</p>{{end}}<form method="post" action="/qa/verify"><input type="hidden" name="csrf" value="{{.CSRF}}">{{range .Fixtures}}<p><label><input type="checkbox" name="verified" value="{{.Kind}}"> Verifiqué la interpretación de {{.Kind}}</label></p>{{end}}<button>Registrar comprobaciones</button></form></section><section><h2>Estado</h2><pre>{{.State}}</pre><p>Recarga para actualizar. No se aprueba automáticamente la interpretación.</p><form method="post" action="/qa/finish"><input type="hidden" name="csrf" value="{{.CSRF}}"><button>Terminar prueba completa</button></form></section>{{end}}</html>`))

func (h *dotCompatibilityHarness) setupHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	// Native form submissions need their same-origin Origin header for CSRF
	// validation. no-referrer makes browsers send Origin:null on these posts.
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if r.Method == http.MethodPost && (r.Header.Get("Origin") != h.origin || r.ParseForm() != nil) {
		http.Error(w, "Solicitud QA inválida", 403)
		return
	}
	if r.URL.Path == "/qa/login" && r.Method == http.MethodPost {
		if subtle.ConstantTimeCompare([]byte(r.PostForm.Get("key")), []byte(h.setupKey)) != 1 {
			http.Error(w, "Clave QA no válida", 403)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "auth-token", Value: h.cookie(), Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 7200})
		http.Redirect(w, r, "/qa/", http.StatusSeeOther)
		return
	}
	cookie, err := r.Cookie("auth-token")
	if err != nil || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(h.cookie())) != 1 {
		if r.Method != http.MethodGet {
			http.Error(w, "Inicia sesión QA", 401)
			return
		}
		_ = dotCompatibilityPage.Execute(w, map[string]any{"Login": true})
		return
	}
	csrf := hashKey("fixture-csrf:" + h.setupKey)
	if r.Method == http.MethodPost {
		if subtle.ConstantTimeCompare([]byte(r.PostForm.Get("csrf")), []byte(csrf)) != 1 {
			http.Error(w, "Confirmación QA inválida", 403)
			return
		}
		switch r.URL.Path {
		case "/qa/register":
			callback := r.PostForm.Get("callback")
			if !domain.ValidMCPChatGPTRedirect(callback) {
				http.Error(w, "Usa la URL exacta generada por ChatGPT", 400)
				return
			}
			h.mu.Lock()
			existing := h.client
			h.mu.Unlock()
			if existing != nil {
				if existing.OAuthRedirectURI != callback {
					http.Error(w, "Reinicia la prueba aislada para registrar otro retorno", 409)
					return
				}
				http.Redirect(w, r, "/qa/", http.StatusSeeOther)
				return
			}
			client, err := h.registerClient(r.Context(), callback)
			if err != nil {
				http.Error(w, "No se pudo registrar el cliente QA", 409)
				return
			}
			h.mu.Lock()
			h.client = client
			h.state.Phase = "awaiting_dot_subscription"
			h.mu.Unlock()
		case "/qa/emit":
			if err := h.emitFixtures(r.Context()); err != nil {
				http.Error(w, "Espera una suscripción activa y verifica los archivos de QA", 409)
				return
			}
		case "/qa/verify":
			h.mu.Lock()
			for _, kind := range r.PostForm["verified"] {
				if kind == "text" && h.state.SyntheticReplies > 0 {
					h.state.InterpretationVerified[kind] = true
				}
				for _, fixture := range h.fixtures {
					if fixture.Kind == kind && len(fixture.Data) > 0 && h.state.AttachmentReads[kind] > 0 && h.state.SyntheticReplies > 0 {
						h.state.InterpretationVerified[kind] = true
					}
				}
			}
			h.mu.Unlock()
		case "/qa/finish":
			if err := h.updateState(r.Context()); err != nil {
				http.Error(w, "No se pudo verificar el estado final", 503)
				return
			}
			h.mu.Lock()
			verified := len(h.state.InterpretationVerified) == 6 && h.state.OutsiderEvents == 0 && len(h.state.MissingFixtures) == 0 && h.state.AcceptedEvents >= 6
			if verified {
				h.state.Phase = "completed_verified"
			}
			h.mu.Unlock()
			if !verified {
				http.Error(w, "Falta comprobar interpretación de todos los formatos", 409)
				return
			}
			if err := h.updateState(r.Context()); err != nil {
				http.Error(w, "No se pudo guardar la evidencia final", 503)
				return
			}
			h.finish()
		default:
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, "/qa/", http.StatusSeeOther)
		return
	}
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	state, _ := json.MarshalIndent(h.state, "", "  ")
	var client string
	if h.client != nil {
		client = h.client.OAuthClientID
		if client == "" {
			client = h.client.ID.String()
		}
	}
	_ = dotCompatibilityPage.Execute(w, map[string]any{"Origin": h.origin, "CSRF": csrf, "Client": client, "Fixtures": h.fixtures, "Replies": h.replies, "State": string(state)})
}

func (h *dotCompatibilityHarness) emitFixtures(ctx context.Context) error {
	var active int
	if err := h.db.QueryRow(ctx, `SELECT count(*) FROM mcp_event_subscriptions WHERE account_id=$1 AND status='active' AND expires_at>NOW()`, h.account).Scan(&active); err != nil || active != 1 {
		return errors.New("subscription required")
	}
	for _, fixture := range h.fixtures {
		if fixture.Kind != "text" && len(fixture.Data) == 0 {
			continue
		}
		kind, status, body, peer := fixture.MessageType, "received", fixture.Question, "12025550101@s.whatsapp.net"
		message := &domain.Message{AccountID: h.account, DeviceID: &h.device, ChatID: h.chat, MessageID: uuid.NewString(), FromJID: &peer, Body: &body, MessageType: &kind, Status: &status, Timestamp: time.Now()}
		if len(fixture.Data) > 0 {
			digest := sha256.Sum256(fixture.Data)
			key := h.account.String() + "/media/dot-compat/" + fixture.Name
			asset, err := h.server.repos.MediaAsset.Upsert(ctx, repository.MediaAssetUpsert{AccountID: h.account, ContentHash: hex.EncodeToString(digest[:]), ObjectKey: key, MediaType: fixture.MessageType, ContentType: fixture.MIME, Filename: fixture.Name, SizeBytes: int64(len(fixture.Data))})
			if err != nil {
				return err
			}
			size, mime, name := int64(len(fixture.Data)), fixture.MIME, fixture.Name
			message.MediaAssetID, message.MediaSize, message.MediaMimetype, message.MediaFilename = &asset.ID, &size, &mime, &name
			h.mu.Lock()
			h.blobs[key] = fixture
			h.mu.Unlock()
		}
		live := repository.WithMCPEventIncoming(repository.WithCompanionSession(ctx, h.epoch.String()))
		if err := h.server.repos.Message.Create(live, message); err != nil {
			return err
		}
	}
	kind, status, body, peer := "text", "received", "Mensaje ajeno ficticio: nunca debe llegar a Dot.", "12025550102@s.whatsapp.net"
	outsider := &domain.Message{AccountID: h.account, DeviceID: &h.device, ChatID: h.outsiderChat, MessageID: uuid.NewString(), FromJID: &peer, Body: &body, MessageType: &kind, Status: &status, Timestamp: time.Now()}
	if err := h.server.repos.Message.Create(repository.WithMCPEventIncoming(repository.WithCompanionSession(ctx, h.epoch.String())), outsider); err != nil {
		return err
	}
	h.mu.Lock()
	h.state.Phase = "awaiting_interpretation"
	h.mu.Unlock()
	return nil
}

func (h *dotCompatibilityHarness) updateState(ctx context.Context) error {
	var active, accepted, failed, outsiders int
	if err := h.db.QueryRow(ctx, `SELECT count(*) FROM mcp_event_subscriptions WHERE account_id=$1 AND status='active' AND expires_at>NOW()`, h.account).Scan(&active); err != nil {
		return err
	}
	if err := h.db.QueryRow(ctx, `SELECT count(*) FILTER(WHERE o.status='delivered'),count(*) FILTER(WHERE o.status='failed'),count(*) FILTER(WHERE m.chat_id=$2) FROM mcp_event_outbox o JOIN messages m ON m.id=o.message_id WHERE o.account_id=$1`, h.account, h.outsiderChat).Scan(&accepted, &failed, &outsiders); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.state.ActiveSubscriptions, h.state.AcceptedEvents, h.state.FailedEvents, h.state.OutsiderEvents = active, accepted, failed, outsiders
	h.state.UpdatedAt = time.Now().UTC()
	data, err := json.MarshalIndent(h.state, "", "  ")
	if err != nil {
		return err
	}
	if existing, err := os.Lstat(h.statePath); err == nil && (!existing.Mode().IsRegular() || existing.Mode()&os.ModeSymlink != 0) {
		return errors.New("invalid QA state destination")
	}
	file, err := os.OpenFile(h.statePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := file.Chmod(0600); err != nil {
		return err
	}
	_, err = file.Write(data)
	return err
}

func dotCompatibilityOriginAdapter(origin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/qa/") {
			next.ServeHTTP(w, r)
			return
		}
		copy := r.Clone(r.Context())
		query := copy.URL.Query()
		if query.Get("resource") == origin+"/mcp" {
			query.Set("resource", mcpResourceURI)
			copy.URL.RawQuery = query.Encode()
		}
		if copy.Header.Get("Origin") == origin {
			copy.Header.Set("Origin", mcpPublicBaseURL)
		}
		if copy.URL.Path == "/oauth/token" && copy.Method == http.MethodPost {
			body, err := io.ReadAll(io.LimitReader(copy.Body, 16385))
			if err != nil || len(body) > 16384 {
				http.Error(w, "Invalid QA token request", 400)
				return
			}
			form, err := url.ParseQuery(string(body))
			if err != nil {
				http.Error(w, "Invalid QA token request", 400)
				return
			}
			if form.Get("resource") == origin+"/mcp" {
				form.Set("resource", mcpResourceURI)
			}
			copy.Body = io.NopCloser(strings.NewReader(form.Encode()))
			copy.ContentLength = int64(len(form.Encode()))
		}
		if copy.URL.Path == "/oauth/authorize" || copy.URL.Path == "/oauth/token" || strings.HasPrefix(copy.URL.Path, "/.well-known/") {
			capture := &mcpEventResponseCapture{header: make(http.Header)}
			next.ServeHTTP(capture, copy)
			for name, values := range capture.header {
				for _, value := range values {
					w.Header().Add(name, strings.ReplaceAll(value, mcpPublicBaseURL, origin))
				}
			}
			w.Header().Del("Content-Length")
			if capture.status == 0 {
				capture.status = http.StatusOK
			}
			w.WriteHeader(capture.status)
			_, _ = w.Write(bytes.ReplaceAll(capture.body.Bytes(), []byte(mcpPublicBaseURL), []byte(origin)))
			return
		}
		next.ServeHTTP(&dotCompatibilityOriginWriter{ResponseWriter: w, origin: origin}, copy)
	})
}

type dotCompatibilityOriginWriter struct {
	http.ResponseWriter
	origin string
}

func (w *dotCompatibilityOriginWriter) WriteHeader(status int) {
	for _, name := range []string{"WWW-Authenticate", "Location"} {
		if value := w.Header().Get(name); value != "" {
			w.Header().Set(name, strings.ReplaceAll(value, mcpPublicBaseURL, w.origin))
		}
	}
	w.ResponseWriter.WriteHeader(status)
}
func (w *dotCompatibilityOriginWriter) Write(data []byte) (int, error) {
	return w.ResponseWriter.Write(data)
}
func (w *dotCompatibilityOriginWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func dotCompatibilityFixtures(t *testing.T) []dotCompatibilityFixture {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 160, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 160; x++ {
			value := color.RGBA{R: 255, A: 255}
			if x >= 80 {
				value = color.RGBA{B: 255, A: 255}
			}
			img.SetRGBA(x, y, value)
		}
	}
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, img); err != nil {
		t.Fatal(err)
	}
	fixtures := []dotCompatibilityFixture{
		{Kind: "text", MessageType: "text", Question: "Prueba ficticia: responde exactamente texto recibido.", Expected: "Debe responder texto recibido."},
		{Kind: "image", Name: "fixture.png", MIME: "image/png", MessageType: "image", Question: "Describe los colores y su orientación en esta imagen.", Expected: "Mitad izquierda roja; mitad derecha azul.", Data: pngData.Bytes()},
		{Kind: "pdf", Name: "fixture.pdf", MIME: "application/pdf", MessageType: "document", Question: "Lee este PDF y dime la clave de prueba escrita dentro.", Expected: "La clave dentro del PDF es CLARIN-PDF-4729.", Data: dotCompatibilityPDF()},
		{Kind: "docx", Name: "fixture.docx", MIME: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", MessageType: "document", Question: "Lee este documento Word y dime la clave de prueba escrita dentro.", Expected: "La clave dentro del DOCX es CLARIN-DOCX-8136.", Data: dotCompatibilityDOCX()},
		{Kind: "audio", Name: "fixture.ogg", MIME: "audio/ogg", MessageType: "audio", Question: "Escucha esta nota de voz y transcribe lo que dice.", Expected: "Comparar con la frase sintética usada al generar fixture.ogg; un tono solo comprueba audio, no comprensión de voz."},
		{Kind: "video", Name: "fixture.mp4", MIME: "video/mp4", MessageType: "video", Question: "Describe el contenido de este video y el orden de los colores o escenas.", Expected: "Comparar con las escenas sintéticas usadas al generar fixture.mp4."},
	}
	root := os.Getenv("MCP_EVENTS_COMPAT_FIXTURES_DIR")
	if root != "" {
		for i := range fixtures {
			if fixtures[i].Kind != "audio" && fixtures[i].Kind != "video" {
				continue
			}
			file := filepath.Join(root, fixtures[i].Name)
			info, err := os.Lstat(file)
			if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > mcpEventMaxAttachmentBytes {
				continue
			}
			data, err := os.ReadFile(file)
			if err == nil && len(data) <= int(mcpEventMaxAttachmentBytes) {
				fixtures[i].Data = data
			}
		}
	}
	return fixtures
}

func dotCompatibilityDOCX() []byte {
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	for name, body := range map[string]string{
		"[Content_Types].xml": `<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		"_rels/.rels":         `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/document.xml":   `<?xml version="1.0"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>La clave del documento DOCX es CLARIN-DOCX-8136.</w:t></w:r></w:p></w:body></w:document>`,
	} {
		entry, _ := archive.Create(name)
		_, _ = io.WriteString(entry, body)
	}
	_ = archive.Close()
	return data.Bytes()
}

func dotCompatibilityPDF() []byte {
	stream := "BT /F1 18 Tf 50 720 Td (La clave del documento PDF es CLARIN-PDF-4729.) Tj ET"
	objects := []string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>", "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>", "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>", fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream)}
	var data bytes.Buffer
	data.WriteString("%PDF-1.4\n")
	offsets := []int{0}
	for i, object := range objects {
		offsets = append(offsets, data.Len())
		fmt.Fprintf(&data, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	xref := data.Len()
	fmt.Fprintf(&data, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets[1:] {
		fmt.Fprintf(&data, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&data, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return data.Bytes()
}
