package mcp

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

const mcpAssistantEventName = "whatsapp.assistant.message.received"
const mcpEventDefaultTTL = 24 * time.Hour

type mcpEventRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type mcpEventRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func mcpEventForbidden() *mcpEventRPCError {
	return &mcpEventRPCError{Code: -32024, Message: "La conexión no tiene una autorización vigente para recibir tus mensajes."}
}

func mcpEventInvalidParams() *mcpEventRPCError {
	return &mcpEventRPCError{Code: -32602, Message: "Parámetros de eventos inválidos."}
}

func mcpEventRPCReply(w http.ResponseWriter, id json.RawMessage, result any, rpcErr *mcpEventRPCError) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	response := map[string]any{"jsonrpc": "2.0", "id": id}
	if rpcErr != nil {
		response["error"] = rpcErr
	} else {
		response["result"] = result
	}
	status := http.StatusOK
	if _, modern := w.(*mcpEventModernResponseWriter); modern && rpcErr != nil {
		status = mcpEventModernHTTPStatus(rpcErr.Code)
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(response)
}

// Match mcp-go v1.7.0 server/streamable_http_modern.go exactly. In particular,
// application/server error codes keep HTTP 200; the transport does not invent
// a 403/500 policy for the optional event extension's own error codes.
func mcpEventModernHTTPStatus(code int) int {
	switch code {
	case mcp.METHOD_NOT_FOUND:
		return http.StatusNotFound
	case mcp.HEADER_MISMATCH, mcp.MISSING_REQUIRED_CLIENT_CAPABILITY,
		mcp.UNSUPPORTED_PROTOCOL_VERSION, mcp.INVALID_REQUEST, mcp.INVALID_PARAMS, mcp.PARSE_ERROR:
		return http.StatusBadRequest
	default:
		return http.StatusOK
	}
}

type mcpEventModernResponseWriter struct{ http.ResponseWriter }

func (w *mcpEventModernResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func mcpEventResponseWriter(w http.ResponseWriter, r *http.Request) http.ResponseWriter {
	if mcp.IsModernProtocol(r.Header.Get("MCP-Protocol-Version")) {
		return &mcpEventModernResponseWriter{ResponseWriter: w}
	}
	return w
}

func mcpEventActor(p *MCPPrincipal) repository.MCPChatActor {
	return repository.MCPChatActor{Account: p.AccountID, Client: p.ClientID, User: p.UserID, Session: p.SessionID}
}

func (s *MCPServer) eventPrincipal(ctx context.Context) (*MCPPrincipal, error) {
	p, err := s.getPrincipal(ctx)
	if err != nil || s.repos == nil || s.repos.MCP == nil || !p.HasScope("mcp:send") {
		return nil, repository.ErrMCPEventUnauthorized
	}
	return p, nil
}

func (s *MCPServer) eventDiscovery(ctx context.Context, subscribing bool) (*MCPPrincipal, *repository.MCPEventConsentState, error) {
	p, err := s.eventPrincipal(ctx)
	if err != nil {
		return nil, nil, err
	}
	state, err := s.repos.MCP.GetMCPEventConsentState(ctx, mcpEventActor(p))
	if err != nil {
		return nil, nil, err
	}
	// An explicitly consented renewal gets one more check against the
	// existing subscription before any callback. Keep all reads online-only.
	if !state.Connected && !(subscribing && state.Consented) {
		return nil, nil, repository.ErrMCPEventTemporarilyUnavailable
	}
	return p, state, nil
}

// Reasons are fixed server-side categories. Never persist RPC arguments,
// callback addresses, signing material, provider errors or request IDs.
func (s *MCPServer) auditSubscriptionDenied(ctx context.Context, reason string) {
	p, err := s.getPrincipal(ctx)
	if err != nil || s.repos == nil || s.repos.MCP == nil {
		return
	}
	_ = s.repos.MCP.RecordAuditEvent(ctx, &domain.MCPAuditEvent{
		ClientID: &p.ClientID, SessionID: &p.SessionID, AccountIDs: []string{p.AccountID.String()},
		EventType: "events_subscribe_denied", ToolName: "events/subscribe",
		Metadata: map[string]any{"reason": reason, "user_id": p.UserID.String()},
	})
}

func mcpEventConsentChallenge(baseScope string) string {
	return `Bearer resource_metadata="` + mcpPublicBaseURL + `/.well-known/oauth-protected-resource", error="insufficient_scope", error_description="Additional event consent is required for this existing connection.", scope="` + baseScope + ` ` + mcpOAuthEventsScope + `"`
}

func mcpEventRequestConsent(w http.ResponseWriter, request mcpEventRPCRequest, baseScope string, tool bool) {
	challenge := mcpEventConsentChallenge(baseScope)
	if tool {
		// ChatGPT's tool-level linking UI consumes a tool error result, not a
		// JSON-RPC error. Nothing is read or granted by returning this challenge.
		mcpEventRPCReply(w, request.ID, map[string]any{
			"isError": true, "content": []any{map[string]any{"type": "text", "text": "Autoriza el permiso de eventos para recibir tus mensajes con esta conexión."}},
			"_meta": map[string]any{"mcp/www_authenticate": []string{challenge}},
		}, nil)
		return
	}
	w.Header().Set("WWW-Authenticate", challenge)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "error": mcpEventForbidden()})
}

// The existing SDK remains authoritative for tools and ordinary transport
// behavior. This adapter supplies only the optional event extension and its
// event-confined read tools, after the normal OAuth middleware has authorized
// the HTTP request. The SDK version in use has no custom JSON-RPC method API.
func (s *MCPServer) eventsHTTPHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			mcpEventRPCReply(mcpEventResponseWriter(w, r), nil, nil, &mcpEventRPCError{Code: -32700, Message: "No se pudo leer la solicitud."})
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		var request mcpEventRPCRequest
		if json.Unmarshal(body, &request) != nil {
			next.ServeHTTP(w, r)
			return
		}
		isEventMethod := strings.HasPrefix(request.Method, "events/")
		isEventTool, isEventResource, isTaskUpdate := false, false, false
		var readTool string
		if request.Method == "tools/call" {
			var call struct {
				Name string `json:"name"`
			}
			_ = json.Unmarshal(request.Params, &call)
			isTaskUpdate = call.Name == dotTaskTool
			isEventTool = isTaskUpdate || call.Name == "get_assistant_event_message" || call.Name == "get_assistant_event_attachment"
			if isEventTool && !isTaskUpdate {
				readTool = call.Name
			}
		}
		if request.Method == "resources/read" {
			var read struct {
				URI string `json:"uri"`
			}
			_ = json.Unmarshal(request.Params, &read)
			isEventResource = strings.HasPrefix(read.URI, "clarin-event:")
			if isEventResource {
				readTool = "resources/read"
			}
		}
		if !isEventMethod && !isEventTool && !isEventResource && request.Method != "initialize" && request.Method != "server/discover" && request.Method != "tools/list" {
			next.ServeHTTP(w, r)
			return
		}
		if isEventMethod || isEventTool || isEventResource {
			w = mcpEventResponseWriter(w, r)
			subscribing := request.Method == "events/subscribe"
			denySubscribe := func(reason string) {
				if subscribing {
					s.auditSubscriptionDenied(r.Context(), reason)
				}
			}
			contentType, _, contentErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if contentErr != nil || contentType != "application/json" {
				denySubscribe("content_type")
				http.Error(w, "Content-Type must be application/json", http.StatusBadRequest)
				return
			}
			if request.JSONRPC != "2.0" || !validMCPEventRequestID(request.ID) {
				denySubscribe("invalid_request")
				mcpEventRPCReply(w, nil, nil, &mcpEventRPCError{Code: -32600, Message: "Solicitud JSON-RPC inválida."})
				return
			}
			if len(request.ID) == 0 { // Notifications never create subscriptions or read files.
				w.WriteHeader(http.StatusAccepted)
				return
			}
			if version := r.Header.Get("MCP-Protocol-Version"); version != "" && !mcp.IsValidProtocolVersion(version) {
				denySubscribe("protocol_version")
				mcpEventRPCReply(w, request.ID, nil, &mcpEventRPCError{Code: -32600, Message: "Versión MCP no admitida."})
				return
			}
			var p *MCPPrincipal
			var discovery *repository.MCPEventConsentState
			if request.Method == "events/unsubscribe" {
				// Cancelling must also work while WhatsApp is disconnected or
				// event consent is no longer active. The repository revalidates
				// the base OAuth grant and ownership before changing any rows.
				p, err = s.eventPrincipal(r.Context())
			} else {
				p, discovery, err = s.eventDiscovery(r.Context(), subscribing)
			}
			if readTool != "" && (err != nil || (discovery != nil && !discovery.Consented)) {
				// Discovery precedes all content lookups. A denied grant here
				// cannot say anything about the requested event or subscription.
				cause := err
				if cause == nil || errors.Is(cause, repository.ErrMCPEventUnauthorized) {
					cause = errMCPEventReadPermission
				}
				s.auditEventReadDenied(r.Context(), readTool, cause)
			}
			if err != nil {
				switch {
				case errors.Is(err, repository.ErrMCPEventTemporarilyUnavailable):
					denySubscribe("offline")
				case errors.Is(err, repository.ErrMCPEventUnauthorized):
					denySubscribe("unauthorized")
				default:
					denySubscribe("consent_lookup")
				}
				mcpEventRPCReply(w, request.ID, nil, mcpEventForbidden())
				return
			}
			if discovery != nil && !discovery.Consented && request.Method != "events/list" {
				if subscribing || isEventTool {
					denySubscribe("consent_required")
					mcpEventRequestConsent(w, request, discovery.BaseScope, isEventTool)
				} else {
					mcpEventRPCReply(w, request.ID, nil, mcpEventForbidden())
				}
				return
			}
			if isTaskUpdate {
				result, rpcErr := s.handleDotUpdate(r.Context(), p, request)
				mcpEventRPCReply(w, request.ID, result, rpcErr)
				return
			}
			if isEventTool || isEventResource {
				s.serveMCPEventRead(w, r, p, request)
				return
			}
			offlineRenewal := subscribing && discovery != nil && !discovery.Connected
			result, rpcErr := s.handleMCPEventMethod(r.Context(), p, request.Method, request.Params, offlineRenewal)
			mcpEventRPCReply(w, request.ID, result, rpcErr)
			return
		}

		// Only metadata calls are buffered; normal tool calls retain the SDK's
		// existing response/stream behavior without extra buffering.
		capture := &mcpEventResponseCapture{header: make(http.Header)}
		next.ServeHTTP(capture, r)
		if capture.status >= 200 && capture.status < 300 {
			if principal, discovery, err := s.eventDiscovery(r.Context(), false); err == nil {
				updated, changed := rewriteMCPEventMetadata(capture.body.Bytes(), capture.header.Get("Content-Type"), func(result map[string]any) {
					applyMCPEventMetadata(result, request.Method, principal, discovery)
				})
				if changed {
					capture.body.Reset()
					capture.body.Write(updated)
					capture.header.Del("Content-Length")
				}
			}
		}
		for key, values := range capture.header {
			for _, value := range values {
				w.Header().Add(key, value)
			}
		}
		if capture.status == 0 {
			capture.status = http.StatusOK
		}
		w.WriteHeader(capture.status)
		_, _ = w.Write(capture.body.Bytes())
	})
}

// The SDK's catalog is shared. Personalize only the decoded response after
// checking the current event grant. Discovery alone does not identify a Dot.
func applyMCPEventMetadata(result map[string]any, method string, principal *MCPPrincipal, discovery *repository.MCPEventConsentState) {
	prefix := ""
	if discovery.Consented {
		if ref := domain.DotConnectionRef(principal.AccountID, principal.ClientID); ref != "" {
			prefix = "Referencia de conexión de Clarín " + ref + ". "
		}
	}
	switch method {
	case "initialize", "server/discover":
		capabilities, _ := result["capabilities"].(map[string]any)
		if capabilities == nil {
			capabilities = make(map[string]any)
			result["capabilities"] = capabilities
		}
		capabilities["events"] = map[string]any{}
		capabilities["resources"] = map[string]any{}
		result["instructions"] = prefix + dotInstructions(principal)
	case "tools/list":
		tools, _ := result["tools"].([]any)
		tools = dotTools(tools, principal, strings.Fields(discovery.BaseScope))
		result["tools"] = tools
		if prefix != "" {
			for _, raw := range tools {
				tool, _ := raw.(map[string]any)
				if tool["name"] == dotTaskTool {
					description, _ := tool["description"].(string)
					tool["description"] = prefix + description
				}
			}
		}
	}
}

// Metadata normally uses the SDK's JSON response. Preserve its SSE framing as
// well if a client/SDK hook negotiates streaming; never silently lose the
// advertised capability because the same envelope was carried in an SSE frame.
func rewriteMCPEventMetadata(body []byte, contentType string, mutate func(map[string]any)) ([]byte, bool) {
	rewrite := func(raw []byte) ([]byte, bool) {
		var envelope map[string]any
		if json.Unmarshal(raw, &envelope) != nil {
			return raw, false
		}
		result, ok := envelope["result"].(map[string]any)
		if !ok {
			return raw, false
		}
		mutate(result)
		encoded, err := json.Marshal(envelope)
		return encoded, err == nil
	}
	if !strings.HasPrefix(contentType, "text/event-stream") {
		return rewrite(body)
	}
	lines := strings.SplitAfter(string(body), "\n")
	changed := false
	for i, line := range lines {
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if updated, ok := rewrite([]byte(data)); ok {
			lines[i] = "data: " + string(updated)
			if strings.HasSuffix(line, "\n") {
				lines[i] += "\n"
			}
			changed = true
		}
	}
	return []byte(strings.Join(lines, "")), changed
}

func validMCPEventRequestID(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return true
	}
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil {
		return false
	}
	switch value := value.(type) {
	case string:
		return len(value) <= 256
	case json.Number:
		_, err := strconv.ParseInt(string(value), 10, 64)
		return err == nil
	default:
		return false
	}
}

type mcpEventResponseCapture struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *mcpEventResponseCapture) Header() http.Header { return w.header }
func (w *mcpEventResponseCapture) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}
func (w *mcpEventResponseCapture) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.Write(body)
}
func (w *mcpEventResponseCapture) Flush() {}

func mcpEventDefinition() map[string]any {
	stringProperty := map[string]any{"type": "string"}
	return map[string]any{
		"name":        mcpAssistantEventName,
		"description": "Un mensaje nuevo de un número autorizado. En grupos habilitados se requiere una mención de WhatsApp a la línea del asistente. Responde solo al chat de origen. La respuesta en un grupo es visible para sus miembros. Informa avances concretos mediante task_status=progress y termina con completed.",
		"delivery":    []string{"webhook"},
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
		"payloadSchema": map[string]any{
			"type": "object", "required": []string{"chat_id", "message_id", "timestamp", "type", "text", "attachments", "text_truncated"},
			"properties": map[string]any{
				"chat_id": stringProperty, "message_id": stringProperty, "sender_id": stringProperty, "sender_phone": stringProperty, "sender_name": stringProperty, "sender_email": stringProperty, "is_group": map[string]any{"type": "boolean"}, "timestamp": stringProperty,
				"type": stringProperty, "text": stringProperty, "text_truncated": map[string]any{"type": "boolean"},
				"reply_to":           map[string]any{"type": "object"},
				"reply_to_truncated": map[string]any{"type": "boolean"},
				"attachments": map[string]any{"type": "array", "items": map[string]any{
					"type": "object", "properties": map[string]any{"attachment_id": stringProperty, "kind": stringProperty,
						"filename": stringProperty, "filename_truncated": map[string]any{"type": "boolean"}, "mime_type": stringProperty, "size_bytes": map[string]any{"type": "integer"}, "availability": stringProperty},
					"required": []string{"attachment_id", "kind", "filename", "mime_type", "size_bytes", "availability"}, "additionalProperties": false,
				}},
			}, "additionalProperties": false,
		},
	}
}

type mcpEventSubscribeInput struct {
	Name      string                     `json:"name"`
	Arguments map[string]json.RawMessage `json:"arguments"`
	Delivery  struct {
		Mode   string `json:"mode"`
		URL    string `json:"url"`
		Secret string `json:"secret,omitempty"`
	} `json:"delivery"`
	Cursor json.RawMessage `json:"cursor,omitempty"`
	TTL    *int64          `json:"ttlMs,omitempty"`
	Meta   json.RawMessage `json:"_meta,omitempty"`
}

func parseMCPEventSubscription(raw json.RawMessage, subscribe bool) (mcpEventSubscribeInput, error) {
	var input mcpEventSubscribeInput
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || input.Name != mcpAssistantEventName || len(input.Arguments) != 0 || (input.Delivery.Mode != "webhook" && (subscribe || input.Delivery.Mode != "")) {
		return input, errors.New("invalid event subscription")
	}
	if len(input.Cursor) != 0 && string(input.Cursor) != "null" {
		return input, errors.New("event replay is not supported")
	}
	if input.TTL != nil && *input.TTL <= 0 {
		return input, errors.New("invalid subscription lifetime")
	}
	if _, err := mcpCallbackURL(input.Delivery.URL); err != nil {
		return input, err
	}
	if subscribe {
		if _, err := mcpSigningKey(input.Delivery.Secret); err != nil {
			return input, err
		}
	} else if input.Delivery.Secret != "" || input.TTL != nil || len(input.Cursor) != 0 {
		return input, errors.New("invalid unsubscribe parameters")
	}
	return input, nil
}

func mcpEventSubscriptionID(actor repository.MCPChatActor, callback string) string {
	// Session refreshes preserve this identity; a new session still needs its
	// own explicit grant before the repository can take ownership of it.
	canonical, _ := json.Marshal([]string{actor.Account.String(), actor.Client.String(), actor.User.String(), callback, mcpAssistantEventName, "{}"})
	digest := sha256.Sum256(canonical)
	return "sub_" + hex.EncodeToString(digest[:])
}

var mcpEventVerifiedCallbacks = struct {
	sync.Mutex
	entries map[string]time.Time
}{entries: make(map[string]time.Time)}

func cachedMCPEventVerification(ctx context.Context, master string, actor repository.MCPChatActor, input mcpEventSubscribeInput, subscription string) error {
	cacheKey := hashKey(master + "\x00" + actor.Session.String() + "\x00" + subscription + "\x00" + input.Delivery.Secret)
	now := time.Now()
	mcpEventVerifiedCallbacks.Lock()
	expires, verified := mcpEventVerifiedCallbacks.entries[cacheKey]
	for key, expiration := range mcpEventVerifiedCallbacks.entries {
		if !expiration.After(now) {
			delete(mcpEventVerifiedCallbacks.entries, key)
		}
	}
	mcpEventVerifiedCallbacks.Unlock()
	if verified && expires.After(now) {
		return nil
	}
	if err := verifyMCPEventCallback(ctx, mcpEventHTTPClient(), input.Delivery.URL, subscription, input.Delivery.Secret); err != nil {
		return err
	}
	mcpEventVerifiedCallbacks.Lock()
	if len(mcpEventVerifiedCallbacks.entries) < 1024 {
		mcpEventVerifiedCallbacks.entries[cacheKey] = time.Now().Add(5 * time.Minute)
	}
	mcpEventVerifiedCallbacks.Unlock()
	return nil
}

func (s *MCPServer) handleMCPEventMethod(ctx context.Context, p *MCPPrincipal, method string, params json.RawMessage, offlineRenewal bool) (any, *mcpEventRPCError) {
	if method == "events/list" {
		var input struct {
			Cursor string          `json:"cursor"`
			Meta   json.RawMessage `json:"_meta,omitempty"`
		}
		if len(params) > 0 && string(params) != "null" {
			decoder := json.NewDecoder(bytes.NewReader(params))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&input) != nil || input.Cursor != "" {
				return nil, mcpEventInvalidParams()
			}
		}
		return map[string]any{"events": []any{mcpEventDefinition()}}, nil
	}
	if method != "events/subscribe" && method != "events/unsubscribe" {
		return nil, &mcpEventRPCError{Code: -32601, Message: "Método de eventos no admitido."}
	}
	input, err := parseMCPEventSubscription(params, method == "events/subscribe")
	if err != nil {
		if method == "events/subscribe" {
			s.auditSubscriptionDenied(ctx, "invalid_params")
		}
		return nil, mcpEventInvalidParams()
	}
	actor := mcpEventActor(p)
	id := mcpEventSubscriptionID(actor, input.Delivery.URL)
	if method == "events/unsubscribe" {
		if err := s.repos.MCP.UnsubscribeMCPEventSubscription(ctx, actor, id); err != nil {
			return nil, mcpEventForbidden()
		}
		_ = s.auditChatTool(ctx, p, method, "events_unsubscribed")
		return map[string]any{}, nil
	}
	// An identical lease may survive either transition during the callback.
	// Never fall back to registration after a failed conditional renewal.
	proof, err := s.repos.MCP.PrepareMCPEventRenewal(ctx, actor, id, input.Delivery.URL)
	if err != nil {
		if offlineRenewal && errors.Is(err, repository.ErrMCPEventUnauthorized) {
			s.auditSubscriptionDenied(ctx, "offline_renewal_unavailable")
		} else {
			s.auditSubscriptionDenied(ctx, "renewal_lookup")
		}
		return nil, mcpEventForbidden()
	}
	renew := proof.SecretCiphertext != "" && sameMCPEventSecret(s.jwtSecret, id, proof.SecretCiphertext, input.Delivery.Secret)
	var secret string
	if !renew {
		if offlineRenewal || !proof.Connected {
			s.auditSubscriptionDenied(ctx, "offline_renewal_mismatch")
			return nil, mcpEventForbidden()
		}
		secret, err = sealMCPEventSecret(s.jwtSecret, id, input.Delivery.Secret)
		if err != nil {
			s.auditSubscriptionDenied(ctx, "secret_protection")
			return nil, &mcpEventRPCError{Code: -32603, Message: "No está disponible la protección de la suscripción."}
		}
	}
	if err := cachedMCPEventVerification(ctx, s.jwtSecret, actor, input, id); err != nil {
		s.auditSubscriptionDenied(ctx, "callback_verification")
		return nil, &mcpEventRPCError{Code: -32015, Message: "No se pudo verificar el destino de ChatGPT.", Data: map[string]string{"reason": mcpCallbackFailure(err)}}
	}
	ttl := mcpEventDefaultTTL
	if input.TTL != nil && *input.TTL < ttl.Milliseconds() {
		ttl = time.Duration(*input.TTL) * time.Millisecond
	}
	expires := time.Now().UTC().Add(ttl)
	var subscription *repository.MCPEventSubscription
	if renew {
		subscription, err = s.repos.MCP.RenewMCPEventSubscription(ctx, proof, expires)
	} else {
		subscription, err = s.repos.MCP.UpsertMCPEventSubscription(ctx, actor, repository.MCPEventSubscription{
			ID: id, CallbackURL: input.Delivery.URL, SecretCiphertext: secret, ExpiresAt: expires,
		})
	}
	if errors.Is(err, repository.ErrMCPEventConflict) {
		s.auditSubscriptionDenied(ctx, "destination_conflict")
		return nil, &mcpEventRPCError{Code: -32024, Message: "Esta conexión ya tiene otro destino activo. Detén su suscripción antes de vincular otro Dot."}
	}
	if err != nil {
		if errors.Is(err, repository.ErrMCPEventUnauthorized) {
			s.auditSubscriptionDenied(ctx, "authority_changed")
		} else {
			s.auditSubscriptionDenied(ctx, "storage")
		}
		return nil, mcpEventForbidden()
	}
	_ = s.auditChatTool(ctx, p, method, "events_subscribed")
	return map[string]any{"id": subscription.ID, "refreshBefore": subscription.ExpiresAt.Format(time.RFC3339Nano), "cursor": nil, "truncated": false}, nil
}

// Compare key bytes, including equivalent padded and unpadded encodings.
// Key rotation requires the normal online subscription path.
func sameMCPEventSecret(master, id, ciphertext, secret string) bool {
	stored, err := openMCPEventSecret(master, id, ciphertext)
	if err != nil {
		return false
	}
	current, err := mcpSigningKey(stored)
	if err != nil {
		return false
	}
	incoming, err := mcpSigningKey(secret)
	return err == nil && hmac.Equal(current, incoming)
}
