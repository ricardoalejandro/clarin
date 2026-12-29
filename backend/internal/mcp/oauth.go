package mcp

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
)

const (
	mcpPublicBaseURL       = "https://clarin.naperu.cloud"
	mcpResourceURI         = mcpPublicBaseURL + "/mcp"
	mcpOAuthScope          = "mcp:read"
	mcpOAuthSendScope      = "mcp:send"
	mcpOAuthEventsScope    = "mcp:events"
	mcpOAuthNoticeScope    = "mcp:send:authorized_outbound"
	mcpOAuthContactScope   = "mcp:contacts"
	mcpOAuthCodeTTL        = 5 * time.Minute
	mcpOAuthAccessTokenTTL = time.Hour
	mcpOAuthRefreshTTL     = 30 * 24 * time.Hour
)

var messagingOAuthScopes = []string{mcpOAuthScope, mcpOAuthSendScope, mcpOAuthEventsScope, mcpOAuthNoticeScope, mcpOAuthContactScope}

func setMCPAuthChallenge(w http.ResponseWriter, reason string) {
	v := `Bearer resource_metadata="` + mcpPublicBaseURL + `/.well-known/oauth-protected-resource"`
	if reason != "" && reason != "missing_authorization" {
		v += `, error="invalid_token"`
	}
	w.Header().Set("WWW-Authenticate", v)
}
func (s *MCPServer) oauthProtectedResourceMetadataHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			w.WriteHeader(405)
			return
		}
		writeOAuthJSON(w, map[string]any{"resource": mcpResourceURI, "authorization_servers": []string{mcpPublicBaseURL}, "scopes_supported": messagingOAuthScopes, "bearer_methods_supported": []string{"header"}})
	}
}
func (s *MCPServer) oauthAuthorizationServerMetadataHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			w.WriteHeader(405)
			return
		}
		writeOAuthJSON(w, map[string]any{"issuer": mcpPublicBaseURL, "authorization_endpoint": mcpPublicBaseURL + "/oauth/authorize", "token_endpoint": mcpPublicBaseURL + "/oauth/token", "response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code", "refresh_token"}, "code_challenge_methods_supported": []string{"S256"}, "token_endpoint_auth_methods_supported": []string{"none"}, "scopes_supported": messagingOAuthScopes})
	}
}

func normalizedMessagingScope(raw string, allowSend, sendOnly bool) (string, bool) {
	ss := strings.Fields(raw)
	if len(ss) == 0 {
		if sendOnly {
			return "", false
		}
		return mcpOAuthScope, true
	}
	read, send := false, false
	for _, scope := range ss {
		switch scope {
		case mcpOAuthScope:
			if read {
				return "", false
			}
			read = true
		case mcpOAuthSendScope:
			if send || !allowSend {
				return "", false
			}
			send = true
		default:
			return "", false
		}
	}
	if sendOnly {
		if !send {
			return "", false
		}
		return mcpOAuthSendScope, true
	}
	if !read {
		return "", false
	}
	if send {
		return mcpOAuthScope + " " + mcpOAuthSendScope, true
	}
	return mcpOAuthScope, true
}

var pkceVerifier = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

// Events are a separate, explicit grant. Persist only the existing base scope
// so disabling events (or rolling back the binary) cannot break direct sends.
func normalizedMessagingEventScope(raw string, allowSend, sendOnly, eventsEnabled bool) (string, bool, bool) {
	base := make([]string, 0, 2)
	events := false
	for _, scope := range strings.Fields(raw) {
		if scope == mcpOAuthEventsScope {
			if events {
				return "", false, false
			}
			events = true
		} else {
			base = append(base, scope)
		}
	}
	// MCP clients can request the entire advertised scope set at discovery.
	// With Dot off, offer only the configured subset for that exact set.
	// Targeted event requests, duplicates and unknown scopes still fail.
	if events && !eventsEnabled {
		if len(base) != 2 || !slices.Contains(base, mcpOAuthScope) || !slices.Contains(base, mcpOAuthSendScope) {
			return "", false, false
		}
		events = false
		if !allowSend {
			base = []string{mcpOAuthScope}
		}
	}
	scope, ok := normalizedMessagingScope(strings.Join(base, " "), allowSend, sendOnly)
	if !ok {
		return "", false, false
	}
	if events && !strings.Contains(scope, mcpOAuthSendScope) {
		return "", false, false
	}
	return scope, events, ok
}

// Preserve both legacy discovery and the full advertised set. Only the exact
// full set may be narrowed when notices are disabled. An explicit notice
// request always needs a restricted Dot profile and fresh event consent.
func normalizedMessagingScopes(raw string, c *domain.MCPClient) (base string, events, notices, ok bool) {
	scopes := strings.Fields(raw)
	if i := slices.Index(scopes, mcpOAuthNoticeScope); i >= 0 {
		scopes = slices.Delete(scopes, i, i+1)
		if c.NoticesEnabled() {
			notices = true
		} else if len(scopes) != 3 || !slices.Contains(scopes, mcpOAuthScope) ||
			!slices.Contains(scopes, mcpOAuthSendScope) || !slices.Contains(scopes, mcpOAuthEventsScope) {
			return "", false, false, false
		}
	}
	base, events, ok = normalizedMessagingEventScope(strings.Join(scopes, " "), c.AllowSend, c.SendOnly, c.EventsEnabled)
	if !ok || (notices && (!events || !c.EventsRepliesOnly || !c.SendOnly || base != mcpOAuthSendScope)) {
		return "", false, false, false
	}
	return base, events, notices, true
}

// The exact discovery set can be narrowed to this client's profile. A
// targeted request must match it. Never pass contacts-only through the
// messaging normalizer, where a missing scope defaults to chat history.
func normalizedConsentScopes(raw string, c *domain.MCPClient) (base string, events, notices, contacts, ok bool) {
	scopes := strings.Fields(raw)
	all := len(scopes) == len(messagingOAuthScopes)
	for _, scope := range messagingOAuthScopes {
		all = all && slices.Contains(scopes, scope)
	}
	if c.ContactsOnly {
		if c.CanGrantContactTools() && (all || len(scopes) == 1 && scopes[0] == mcpOAuthContactScope) {
			return mcpOAuthContactScope, false, false, true, true
		}
		return "", false, false, false, false
	}
	if i := slices.Index(scopes, mcpOAuthContactScope); i >= 0 {
		contacts = c.CanGrantContactTools()
		if !all && (!contacts || slices.Contains(scopes, mcpOAuthNoticeScope) ||
			slices.Contains(scopes, mcpOAuthEventsScope) != c.EventsEnabled ||
			slices.Contains(scopes, mcpOAuthScope) == c.SendOnly) {
			return "", false, false, false, false
		}
		raw = strings.Join(slices.Delete(scopes, i, i+1), " ")
	}
	base, events, notices, ok = normalizedMessagingScopes(raw, c)
	if !ok || contacts && (events != c.EventsEnabled || notices) {
		return "", false, false, false, false
	}
	return base, events, notices, contacts, true
}

func messagingConsentBinding(browser, scope string, senderRevision int64, events bool, eventsRevision int64) string {
	proof := browser + "/scope/" + scope
	if strings.Contains(scope, mcpOAuthSendScope) {
		proof += fmt.Sprintf("/sender/%d", senderRevision)
	}
	if events {
		proof += fmt.Sprintf("/events/%d", eventsRevision)
	}
	return proof
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
func validPKCEChallenge(ch string) bool {
	raw, err := base64.RawURLEncoding.DecodeString(ch)
	return err == nil && len(raw) == 32 && base64.RawURLEncoding.EncodeToString(raw) == ch
}
func randomOAuthSecret(prefix string) (string, error) {
	var b [32]byte
	_, err := rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:]), err
}

// The consent proof is bound to this browser login and the exact OAuth request,
// including caller state. Its digest is single-use when the code is persisted.
func consentMAC(secret, browser string, q url.Values, nonce string) string {
	h := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(h, "clarin/mcp/consent/v1\n%s\n%s\n%s", hashKey(browser), q.Encode(), nonce)
	return hex.EncodeToString(h.Sum(nil))
}
func issueConsent(secret, browser string, q url.Values, now time.Time) (string, error) {
	n, err := randomOAuthSecret(strconv.FormatInt(now.Unix(), 10) + ".")
	if err != nil {
		return "", err
	}
	return n + "." + consentMAC(secret, browser, q, n), nil
}
func validConsent(secret, browser string, q url.Values, proof string, now time.Time) bool {
	p := strings.Split(proof, ".")
	if len(p) != 3 || len(p[1]) != 64 {
		return false
	}
	t, err := strconv.ParseInt(p[0], 10, 64)
	if err != nil || t > now.Unix() || now.Unix()-t > int64(mcpOAuthCodeTTL/time.Second) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(p[2]), []byte(consentMAC(secret, browser, q, p[0]+"."+p[1]))) == 1
}

const mcpConsentCSS = `
* { box-sizing: border-box; }
body { margin: 0; background: #f5f7fb; color: #162236; font-family: system-ui, sans-serif; }
main { width: min(100% - 32px, 560px); margin: 48px auto; }
.brand { color: #334a72; font-size: 15px; font-weight: 750; letter-spacing: .03em; margin-bottom: 20px; }
.card { background: white; border: 1px solid #e2e8f0; border-radius: 18px; box-shadow: 0 12px 40px #172b4d10; padding: 32px; }
h1 { font-size: clamp(24px, 5vw, 30px); line-height: 1.2; margin: 0 0 12px; }
p { color: #526178; line-height: 1.55; margin: 0 0 20px; }
strong { color: #162236; overflow-wrap: anywhere; }
.details { background: #f6f8fc; border: 1px solid #e7edf5; border-radius: 12px; padding: 18px; margin: 24px 0; }
details { margin-top: 14px; }
summary { cursor: pointer; color: #07654f; font-weight: 600; }
.numbers { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 150px), 1fr)); gap: 6px 12px; padding: 0; margin-top: 10px; font-size: 14px; font-variant-numeric: tabular-nums; list-style: none; }
.numbers li { margin: 0; overflow-wrap: anywhere; }
h2 { font-size: 15px; margin: 0 0 10px; }
ul { color: #3f4e65; padding-left: 20px; line-height: 1.5; margin: 0; }
li + li { margin-top: 8px; }
form { display: flex; gap: 12px; flex-wrap: wrap; }
button { border: 1px solid #d8e0eb; border-radius: 10px; background: white; color: #263b5d; cursor: pointer; font: inherit; font-weight: 650; padding: 12px 20px; }
button[value="allow"] { background: #047857; border-color: #2659c4; color: white; }
button:focus-visible { outline: 3px solid #98b9ff; outline-offset: 2px; }
@media (max-width: 480px) { main { margin: 24px auto; } .card { padding: 24px; } form { flex-direction: column; } }
`

var mcpConsentPage = template.Must(template.New("consent").Parse(`<!doctype html>
<html lang="es"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Autorizar conexión · Clarín</title><style>` + mcpConsentCSS + `</style></head>
<body><main><div class="brand">Clarín</div><section class="card">
<h1>Conectar ChatGPT a Clarín</h1>
<p>La conexión <strong>{{.Client}}</strong> solicita acceso {{if .ContactsOnly}}a Contactos{{else if .ContactTools}}a WhatsApp y Contactos{{else}}a WhatsApp{{end}} en la cuenta <strong>{{.Account}}</strong>.</p>
<div class="details"><h2>Permisos solicitados</h2><ul>
{{if .ContactsOnly}}<li>Solo los permisos de Contactos que se indican abajo. Sin acceso a chats, envíos ni dispositivos de WhatsApp.</li>{{end}}
{{if .Read}}<li>Leer mensajes individuales y de grupos habilitados.</li>{{end}}
{{if .SharedDot}}
<li>Responder desde <strong>{{.Sender}}</strong> únicamente al chat que originó cada mensaje autorizado, sin acceso al historial general{{if not .Notices}} ni envíos a otros destinatarios{{end}}.</li>
{{if .Notices}}
<li><strong>Avisos privados.</strong> Dot podrá consultar los nombres de la lista e iniciar mensajes desde esta línea a los números autorizados aunque no hayan escrito antes.</li>
{{if .NoticeProactive}}<li>Dot podrá enviar avisos individuales inmediatos por iniciativa propia, sin pedir confirmación por WhatsApp. Si hay un único número autorizado, también podrá recibir resultados de tareas con texto o archivos adjuntos.</li>{{end}}
{{if .NoticeDelegated}}<li>Cualquier integrante podrá encargar un aviso a otra persona de la lista. También podrá pedir recordatorios privados para sí mismo con fecha y hora, sin confirmación adicional. Solo quien lo pidió podrá consultar y cancelar su recordatorio personal.</li>{{end}}
{{if .NoticeTeam}}<li>Cualquier integrante podrá encargar un aviso a todo el equipo. Cada integrante recibirá un mensaje privado, incluido el solicitante.</li>{{end}}
{{if or .NoticeDelegated .NoticeTeam}}<li>Para avisar a otras personas, el solicitante confirmará cada encargo por WhatsApp. Dot gestionará la programación y cualquier integrante podrá cancelar un aviso pendiente para terceros.</li>{{end}}
{{end}}
{{if .Events}}
<li>Dot recibirá los mensajes nuevos de <strong>{{len .EventsPhones}} {{if eq (len .EventsPhones) 1}}número autorizado{{else}}números autorizados{{end}}</strong> y sus adjuntos disponibles. Clarín filtra los remitentes antes de entregarlos.</li>
{{if .GroupMentions}}<li>En grupos, solo se entregan mensajes de un número autorizado que mencione a la línea del asistente con la función de WhatsApp. Todo el grupo podrá ver la respuesta.</li>{{end}}
{{if gt (len .EventsPhones) 1}}<li>El asistente es compartido. Evita enviar información confidencial de otras personas.</li>{{end}}
{{else}}<li>Para recibir mensajes en Dot tendrás que autorizar la recepción por separado.</li>{{end}}
{{else}}
{{if .Send}}<li>Enviar mensajes y archivos directamente desde <strong>{{.Sender}}</strong> sin confirmar cada envío en Clarín. Consultar la línea conectada y el estado de sus propios envíos. Un administrador puede cambiar la línea de esta conexión.</li>{{end}}
{{if .Events}}<li>Recibir en Dot los mensajes nuevos de <strong>{{.EventsPhone}}</strong> y sus adjuntos disponibles. Clarín filtra el remitente antes de crear eventos. Este permiso no concede acceso al historial general.</li>{{end}}
{{end}}
{{if .Events}}<li>Con cada mensaje, Dot recibirá el número verificado del autor y un identificador propio de esta conexión. También recibirá su nombre y correo electrónico cuando estén registrados, incluidas las correcciones posteriores. Informa a las personas autorizadas antes de continuar.</li>
{{if .Reconnect}}<li><strong>Actualizar el Dot ya suscrito.</strong> Al autorizar, aplicas los permisos indicados arriba al mismo Dot, incluidos los datos del autor. La suscripción pasará a esta sesión para los mensajes nuevos. Los eventos pendientes de la sesión anterior se cancelarán y no se reenviarán.</li>
{{else}}<li>Para recibir mensajes nuevos, comprueba la suscripción en Clarín después de autorizar. Si falta, pide a Dot que se suscriba con esta conexión.</li>{{end}}{{end}}</ul>
{{if .ContactTools}}<h2>Contactos de esta cuenta</h2>
{{if .Events}}<p>Dot podrá usar estos permisos únicamente para solicitudes privadas recientes de <strong>{{.EventsPhone}}</strong>.</p>{{end}}
<p>Estas operaciones se podrán realizar sin una nueva confirmación en Clarín.</p>
<ul>{{range .ContactTools}}<li>{{.}}</li>{{end}}</ul>{{end}}
{{if and .SharedDot .Events}}<details open><summary>Números autorizados</summary>
<ul class="numbers">{{range .EventsPhones}}<li>{{.}}</li>{{end}}</ul></details>{{end}}</div>
<form method="post"><input type="hidden" name="consent" value="{{.Proof}}">
<button type="submit" name="decision" value="allow">{{if .Reconnect}}Autorizar y actualizar Dot{{else}}Autorizar conexión{{end}}</button><button type="submit" name="decision" value="deny">Cancelar</button></form>
</section></main></body></html>`))

func mcpConsentCSP(callback string) string {
	hash := sha256.Sum256([]byte(mcpConsentCSS))
	policy := "default-src 'none'; style-src 'sha256-" + base64.StdEncoding.EncodeToString(hash[:]) + "'; form-action 'self'"
	if callback != "" {
		policy += " " + callback
	}
	return policy + "; frame-ancestors 'none'; base-uri 'none'"
}

func (s *MCPServer) oauthAuthorizeHandler() http.HandlerFunc {
	return s.oauthConsentHandler(func(ctx context.Context, browser string) (*service.JWTClaims, error) {
		return s.services.Auth.ValidateTokenReadOnly(ctx, browser, s.jwtSecret)
	})
}
func (s *MCPServer) oauthConsentHandler(validateBrowser func(context.Context, string) (*service.JWTClaims, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !s.allowMCPRate("oauth-consent:"+remoteIP(r), 600) {
			http.Error(w, "Too many requests", 429)
			return
		}
		w.Header().Set("Referrer-Policy", "strict-origin")
		w.Header().Set("Content-Security-Policy", mcpConsentCSP(""))
		if r.Method != "GET" && r.Method != "POST" {
			w.WriteHeader(405)
			return
		}
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || (q.Has("state") && q.Get("state") == "") {
			http.Error(w, "Solicitud OAuth no válida", http.StatusBadRequest)
			return
		}
		for _, v := range q {
			if len(v) != 1 {
				http.Error(w, "Solicitud OAuth no válida", 400)
				return
			}
		}
		id, err := uuid.Parse(q.Get("client_id"))
		if err != nil {
			http.Error(w, "Cliente no válido", 400)
			return
		}
		c, err := s.repos.MCP.ActiveMessagingClient(r.Context(), id)
		if err != nil || !domain.ValidMCPChatGPTRedirect(q.Get("redirect_uri")) || c.OAuthRedirectURI != q.Get("redirect_uri") {
			http.Error(w, "Cliente o retorno no válido", 400)
			return
		}
		// Some browsers apply form-action to the final 303 redirect. Allow the
		// exact registered callback as well as the same-origin consent submission.
		w.Header().Set("Content-Security-Policy", mcpConsentCSP(c.OAuthRedirectURI))
		scope, events, notices, contacts, ok := normalizedConsentScopes(q.Get("scope"), c)
		sharedDot := c.EventsRepliesOnly
		if sharedDot && (!c.SendOnly || scope != mcpOAuthSendScope) {
			http.Error(w, "Revisa los permisos de la conexión compartida en Clarín.", 400)
			return
		}
		if !ok || q.Get("response_type") != "code" || q.Get("resource") != mcpResourceURI || q.Get("code_challenge_method") != "S256" || !validPKCEChallenge(q.Get("code_challenge")) {
			http.Error(w, "Solicitud OAuth, permisos o PKCE no válidos", 400)
			return
		}
		cookie, err := r.Cookie("auth-token")
		if err != nil || cookie.Value == "" {
			if r.Method == "GET" {
				redirectOAuthLogin(w, r)
			} else {
				http.Error(w, "Inicia sesión de nuevo", 401)
			}
			return
		}
		claims, err := validateBrowser(r.Context(), cookie.Value)
		if err != nil {
			if r.Method == "GET" {
				redirectOAuthLogin(w, r)
			} else {
				http.Error(w, "Sesión no válida", 401)
			}
			return
		}
		if claims.AccountID != c.AccountID {
			http.Error(w, "Selecciona la cuenta de esta conexión en Clarín.", 403)
			return
		}
		var name string
		if err = s.repos.DB().QueryRow(r.Context(), `SELECT a.name FROM accounts a JOIN mcp_chat_account_admins u ON u.account_id=a.id WHERE a.id=$1 AND u.user_id=$2`, c.AccountID, claims.UserID).Scan(&name); err != nil {
			http.Error(w, "Se requiere un administrador activo de esta cuenta.", 403)
			return
		}
		// The same requested scopes can resolve to a smaller profile. Bind the
		// consent to what was displayed if an admin changes that profile mid-flow.
		browserProof := messagingConsentBinding(cookie.Value, scope, c.SenderRevision, events, c.EventsRevision)
		// A shared reply grant is narrower than regular sending, even when
		// ChatGPT asks for the events grant in a later consent.
		if events {
			// A tab opened before the sender disclosure cannot opt in silently.
			browserProof += "/member-services-v2"
		}
		if sharedDot {
			browserProof += "/reply-only"
		}
		if notices {
			browserProof += fmt.Sprintf("/notices/%d", c.NoticeRevision)
		}
		var contactLabels []string
		if contacts {
			browserProof += fmt.Sprintf("/contacts/%d/%s", c.ContactRevision, strings.Join(c.ContactTools, ","))
			contactLabels = c.ContactToolLabels()
		}
		// Only a full event consent may update the already verified Dot.
		// A partial request cannot replace a Dot with notices or contact access.
		var binding []byte
		if events && (notices || !c.NoticesEnabled()) && (contacts || !c.CanGrantContactTools()) {
			binding, err = s.repos.MCP.DotReconnectBinding(r.Context(), c.AccountID, c.ID, claims.UserID, scope)
			if err != nil {
				http.Error(w, "No se pudo comprobar la suscripción de Dot.", http.StatusServiceUnavailable)
				return
			}
			if binding != nil {
				browserProof += "/dot-reconnect/" + hex.EncodeToString(binding)
			}
		}
		if r.Method == "GET" {
			proof, err := issueConsent(s.jwtSecret, browserProof, q, time.Now())
			if err != nil {
				http.Error(w, "No se pudo preparar el consentimiento", 500)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_ = mcpConsentPage.Execute(w, map[string]any{
				"Client": c.Name, "Account": name, "Proof": proof, "ContactsOnly": c.ContactsOnly, "ContactTools": contactLabels, "Reconnect": binding != nil,
				"Read": strings.Contains(scope, mcpOAuthScope), "Send": strings.Contains(scope, mcpOAuthSendScope),
				"Sender": c.SenderPhone, "Events": events, "EventsPhone": c.EventsAuthorizedPhone,
				"SharedDot": sharedDot, "GroupMentions": c.EventsGroupMentions, "EventsPhones": c.EventsAuthorizedPhones,
				"Notices": notices, "NoticeProactive": c.NoticeProactive, "NoticeDelegated": c.NoticeDelegated, "NoticeTeam": c.NoticeTeam,
			})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if r.Header.Get("Origin") != mcpPublicBaseURL || r.ParseForm() != nil || !validConsent(s.jwtSecret, browserProof, q, r.PostForm.Get("consent"), time.Now()) {
			http.Error(w, "Confirmación de autorización no válida o vencida.", 403)
			return
		}
		out, _ := url.Parse(c.OAuthRedirectURI)
		params := url.Values{}
		if state := q.Get("state"); state != "" {
			params.Set("state", state)
		}
		switch r.PostForm.Get("decision") {
		case "deny":
			params.Set("error", "access_denied")
		case "allow":
			code, err := randomOAuthSecret("clarin_mcp_code_")
			if err != nil {
				http.Error(w, "No se pudo autorizar", 500)
				return
			}
			var eventRevision []int64
			if events {
				eventRevision = []int64{c.EventsRevision}
			}
			authorization := &domain.MCPOAuthCode{ID: uuid.New(), CodeHash: hashKey(code), ClientID: c.ID,
				RedirectURI: c.OAuthRedirectURI, CodeChallenge: q.Get("code_challenge"), Resource: mcpResourceURI, ReconnectBinding: binding,
				Scope: scope, UserID: claims.UserID, ExpiresAt: time.Now().Add(mcpOAuthCodeTTL)}
			if notices {
				authorization.NoticeRevision = &c.NoticeRevision
			}
			if contacts {
				authorization.ContactRevision = &c.ContactRevision
			}
			err = s.repos.MCP.CreateMessagingCode(r.Context(), authorization, hashKey(r.PostForm.Get("consent")), c.SenderRevision, eventRevision...)
			if err != nil {
				http.Error(w, "La autorización ya no está disponible.", 409)
				return
			}
			params.Set("code", code)
		default:
			http.Error(w, "Decisión no válida", 400)
			return
		}
		out.RawQuery = params.Encode()
		http.Redirect(w, r, out.String(), http.StatusSeeOther)
	}
}

func redirectOAuthLogin(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, mcpPublicBaseURL+"/login?next="+url.QueryEscape(mcpPublicBaseURL+"/oauth/authorize?"+r.URL.RawQuery), 302)
}

func (s *MCPServer) oauthTokenHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.allowMCPRate("oauth-token:"+remoteIP(r), 600) {
			writeOAuthError(w, 429, "temporarily_unavailable", "too many requests")
			return
		}
		if r.Method != "POST" {
			w.WriteHeader(405)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16384)
		if r.ParseForm() != nil {
			writeOAuthError(w, 400, "invalid_request", "invalid form")
			return
		}
		f := r.PostForm
		for _, vs := range f {
			if len(vs) != 1 {
				writeOAuthError(w, 400, "invalid_request", "duplicate field")
				return
			}
		}
		if r.Header.Get("Authorization") != "" || f.Get("client_secret") != "" {
			writeOAuthError(w, 400, "invalid_client", "public client required")
			return
		}
		id, err := uuid.Parse(f.Get("client_id"))
		resource := f.Get("resource")
		if resource == "" {
			resource = mcpResourceURI
		}
		if err != nil || resource != mcpResourceURI {
			writeOAuthError(w, 400, "invalid_target", "invalid client or resource")
			return
		}
		now := time.Now()
		p := repository.MCPTokenExchange{ClientID: id, Resource: resource, AccessUntil: now.Add(mcpOAuthAccessTokenTTL), RefreshUntil: now.Add(mcpOAuthRefreshTTL), IPHash: hashKey(remoteIP(r)), AgentHash: hashKey(r.UserAgent())}
		switch f.Get("grant_type") {
		case "authorization_code":
			if f.Get("code") == "" || !domain.ValidMCPChatGPTRedirect(f.Get("redirect_uri")) || !pkceVerifier.MatchString(f.Get("code_verifier")) {
				writeOAuthError(w, 400, "invalid_grant", "invalid authorization code parameters")
				return
			}
			p.CodeHash = hashKey(f.Get("code"))
			p.RedirectURI = f.Get("redirect_uri")
			p.Challenge = pkceChallenge(f.Get("code_verifier"))
		case "refresh_token":
			if f.Get("refresh_token") == "" {
				writeOAuthError(w, 400, "invalid_grant", "missing refresh token")
				return
			}
			if f.Get("scope") != "" {
				writeOAuthError(w, 400, "invalid_scope", "omit scope to retain the original grant")
				return
			}
			p.RefreshHash = hashKey(f.Get("refresh_token"))
		default:
			writeOAuthError(w, 400, "unsupported_grant_type", "unsupported grant type")
			return
		}
		access, err := randomOAuthSecret("clarin_mcp_at_")
		if err != nil {
			writeOAuthError(w, 500, "server_error", "token unavailable")
			return
		}
		refresh, err := randomOAuthSecret("clarin_mcp_rt_")
		if err != nil {
			writeOAuthError(w, 500, "server_error", "token unavailable")
			return
		}
		p.AccessHash = hashKey(access)
		p.NextRefreshHash = hashKey(refresh)
		g, err := s.repos.MCP.ExchangeMessagingTokens(r.Context(), p)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				writeOAuthError(w, 400, "invalid_grant", "authorization unavailable or already consumed")
			} else {
				writeOAuthError(w, 500, "server_error", "token unavailable")
			}
			return
		}
		externalScope := g.Scope
		if g.EventsAuthorized {
			externalScope += " " + mcpOAuthEventsScope
		}
		if g.Notices {
			externalScope += " " + mcpOAuthNoticeScope
		}
		if len(g.ContactTools) > 0 && g.Scope != mcpOAuthContactScope {
			externalScope += " " + mcpOAuthContactScope
		}
		writeOAuthJSON(w, map[string]any{"access_token": access, "token_type": "Bearer", "expires_in": int(mcpOAuthAccessTokenTTL.Seconds()), "refresh_token": refresh, "resource": resource, "scope": externalScope})
	}
}
func writeOAuthError(w http.ResponseWriter, status int, code, description string) {
	writeOAuthJSONStatus(w, status, map[string]any{"error": code, "error_description": description})
}
func writeOAuthJSON(w http.ResponseWriter, p map[string]any) { writeOAuthJSONStatus(w, 200, p) }
func writeOAuthJSONStatus(w http.ResponseWriter, status int, p map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(p)
}
