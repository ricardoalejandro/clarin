package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
)

// MCPServer wraps the MCP SDK server and Clarin repositories.
// Each HTTP request is authorized by a single-account OAuth grant.
type MCPServer struct {
	SyncGoogleContact       func(ctx context.Context, accountID, contactID uuid.UUID) error
	ContactChanged          func(accountID uuid.UUID, change repository.MCPContactChange)
	SendDotSignal           func(ctx context.Context, accountID, deviceID uuid.UUID, fingerprint, jid, messageID string, composing bool) error
	dotChanged              chan struct{}
	DotReadCommitted        func(account, chat uuid.UUID)
	GroupsEnabledForAccount func(uuid.UUID) bool
	ResolveSendPhone        func(context.Context, repository.MCPChatActor, string, uuid.UUID) (uuid.UUID, error)
	SendChat                func(context.Context, repository.MCPChatActor, uuid.UUID, uuid.UUID, string, bool, ...uuid.UUID) (*repository.MCPSendResult, error)
	ReadEventFile           func(context.Context, string, int64) ([]byte, error)
	mcpServer               *server.MCPServer
	repos                   *repository.Repositories
	services                *service.Services
	jwtSecret               string
	rateMu                  sync.Mutex
	nextRatePrune           time.Time
	rateByIP                map[string]*mcpRateWindow
}

// A session can read events and check results alongside its outbound calls.
const mcpSessionRequestsPerMinute = 600

type mcpRateWindow struct {
	count   int
	resetAt time.Time
}

func readOnlyTool(name string, opts ...mcp.ToolOption) mcp.Tool {
	opts = append([]mcp.ToolOption{
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
	}, opts...)
	return mcp.NewTool(name, opts...)
}

// New registers the messaging and optional contact catalogs.
func New(repos *repository.Repositories, services *service.Services, jwtSecret string, buildVersion string) *MCPServer {
	if strings.TrimSpace(buildVersion) == "" {
		buildVersion = "dev"
	}
	s := &MCPServer{
		dotChanged: make(chan struct{}, 1),
		repos:      repos,
		services:   services,
		jwtSecret:  jwtSecret,
		rateByIP:   make(map[string]*mcpRateWindow),
	}

	// The SDK hides unauthorized tools at both discovery and dispatch. Calls
	// it rejects before the handler still need their existing audit receipt.
	hooks := &server.Hooks{}
	hooks.AddBeforeCallTool(func(ctx context.Context, _ any, req *mcp.CallToolRequest) {
		p, err := s.getPrincipal(ctx)
		scope, _ := chatToolSpec(req.Params.Name)
		if err == nil && (scope != "" || isNoticeTool(req.Params.Name) || domain.ValidMCPContactTool(req.Params.Name)) && !p.canUseChatTool(req.Params.Name) {
			_ = s.auditChatTool(ctx, p, req.Params.Name, "tool_denied")
		}
	})
	mcpSrv := server.NewMCPServer(
		"Clarín · WhatsApp y Contactos",
		buildVersion,
		server.WithToolCapabilities(true),
		server.WithHooks(hooks),
		server.WithToolFilter(s.authorizedChatTools),
		server.WithToolHandlerMiddleware(s.auditToolCallMiddleware()),
	)

	s.registerChatTools(mcpSrv)
	s.registerContactTools(mcpSrv)
	s.registerNoticeTools(mcpSrv)
	s.mcpServer = mcpSrv
	return s
}

// streamableHTTPHandler returns an MCP Streamable HTTP handler protected by account OAuth.
func (s *MCPServer) streamableHTTPHandler() http.Handler {
	httpServer := server.NewStreamableHTTPServer(s.mcpServer,
		server.WithStateLess(true),
		server.WithHTTPContextFunc(func(ctx context.Context, r *http.Request) context.Context {
			if principal, ok := r.Context().Value(ctxKeyPrincipal).(*MCPPrincipal); ok {
				ctx = context.WithValue(ctx, ctxKeyPrincipal, principal)
			}
			return ctx
		}),
	)
	return s.authenticatedMCPHandler(s.eventsHTTPHandler(httpServer), "streamable_http")
}

func (s *MCPServer) authenticatedMCPHandler(next http.Handler, _ string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		// RemoteAddr identifies the actual peer. It can represent a shared reverse proxy.
		// Use a generous ingress budget and a separate, tighter budget for each grant.
		if !s.allowMCPRate("peer:"+remoteIP(r), 2400) {
			http.Error(w, "Too many requests", 429)
			return
		}
		h := strings.Fields(r.Header.Get("Authorization"))
		if len(r.Header.Values("Authorization")) != 1 || len(h) != 2 || !strings.EqualFold(h[0], "Bearer") || !strings.HasPrefix(h[1], "clarin_mcp_at_") {
			reason := "invalid_authorization"
			if len(h) == 0 {
				reason = "missing_authorization"
			}
			setMCPAuthChallenge(w, reason)
			s.recordAuthFailure(r, reason, nil)
			http.Error(w, "OAuth authorization required", 401)
			return
		}
		g, err := s.repos.MCP.AuthenticateMessagingToken(r.Context(), hashKey(h[1]), mcpResourceURI)
		if err != nil {
			setMCPAuthChallenge(w, "invalid_token")
			s.recordAuthFailure(r, "invalid_token", nil)
			http.Error(w, "OAuth authorization unavailable", 401)
			return
		}
		if !s.allowMCPRate("grant:"+g.SessionID.String(), mcpSessionRequestsPerMinute) {
			http.Error(w, "Too many requests", 429)
			return
		}
		enabled, err := s.services.ChatGrantAccessAllowed(r.Context(), g.AccountID)
		if err != nil {
			http.Error(w, "Account access could not be verified", http.StatusServiceUnavailable)
			return
		}
		if !enabled {
			s.recordAuthFailure(r, "account_access_denied", &g.ClientID)
			http.Error(w, "Account access unavailable", http.StatusForbidden)
			return
		}
		// Events are delivered to verified callbacks; transport remains stateless POST.
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST, OPTIONS")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Header.Get("Mcp-Session-Id") != "" || r.URL.Query().Has("sessionId") {
			http.Error(w, "Transport session not supported", 400)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		p := &MCPPrincipal{ClientID: g.ClientID, AccountID: g.AccountID, SessionID: g.SessionID, UserID: g.UserID,
			DotContacts: g.DotContacts, ContactTools: g.ContactTools, GrantedScopes: strings.Fields(g.Scope), EventRepliesOnly: g.EventRepliesOnly, Notices: g.Notices,
			IPHash: hashKey(remoteIP(r)), UserAgentHash: hashKey(r.UserAgent())}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKeyPrincipal, p)))
	})
}

// routes exposes only the messaging endpoint and its OAuth endpoints.
func (s *MCPServer) routes() http.Handler {
	mux := http.NewServeMux()

	// MCP Streamable HTTP transport (protected by account OAuth)
	httpHandler := s.streamableHTTPHandler()
	mutexHandler := func(handler http.Handler) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !setCORSHeaders(w, r) {
				s.recordAuthFailure(r, "origin_not_allowed", nil)
				http.Error(w, `{"error":"origin not allowed"}`, http.StatusForbidden)
				return
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			handler.ServeHTTP(w, r)
		}
	}
	mux.HandleFunc("/.well-known/oauth-protected-resource", s.oauthProtectedResourceMetadataHandler())
	mux.HandleFunc("/.well-known/oauth-protected-resource/mcp", s.oauthProtectedResourceMetadataHandler())
	mux.HandleFunc("/.well-known/oauth-authorization-server", s.oauthAuthorizationServerMetadataHandler())
	mux.HandleFunc("/.well-known/oauth-authorization-server/mcp", s.oauthAuthorizationServerMetadataHandler())
	mux.HandleFunc("/oauth/authorize", s.oauthAuthorizeHandler())
	mux.HandleFunc("/oauth/token", s.oauthTokenHandler())
	mux.HandleFunc("/mcp", mutexHandler(httpHandler))
	return mux
}

func (s *MCPServer) Start(port string) {
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           s.routes(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       90 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      domain.MCPChatFileTimeout + 30*time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	go func() {
		log.Printf("[MCP] ✅ MCP server starting on port %s (Streamable HTTP, account OAuth)", port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Printf("[MCP] Server error: %v", err)
		}
	}()
}

// setCORSHeaders adds CORS headers for MCP endpoints.
func setCORSHeaders(w http.ResponseWriter, r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	if !isAllowedMCPOrigin(origin) {
		return false
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Vary", "Origin")
	w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Accept, MCP-Protocol-Version")
	w.Header().Set("Access-Control-Max-Age", "86400")
	return true
}

func isAllowedMCPOrigin(origin string) bool {
	return origin == mcpPublicBaseURL || origin == "https://chatgpt.com"
}

// ═══════════════════════════════════════════════════════════════
// Helpers
// ═══════════════════════════════════════════════════════════════

type contextKey string

const ctxKeyPrincipal contextKey = "mcp_principal"

type MCPPrincipal struct {
	DotContacts                            bool
	ContactTools                           []string
	ClientID, AccountID, UserID, SessionID uuid.UUID
	GrantedScopes                          []string
	EventRepliesOnly                       bool
	Notices                                bool
	IPHash, UserAgentHash                  string
}

func (p *MCPPrincipal) HasScope(scope string) bool {
	if scope != mcpOAuthScope && scope != mcpOAuthSendScope && scope != mcpOAuthContactScope {
		return false
	}
	for _, v := range p.GrantedScopes {
		if v == scope {
			return true
		}
	}
	return false
}

func (p *MCPPrincipal) canUseChatTool(name string) bool {
	if domain.ValidMCPContactTool(name) {
		return !p.EventRepliesOnly && slices.Contains(p.ContactTools, name) &&
			(p.HasScope(mcpOAuthContactScope) || p.HasScope(mcpOAuthScope) || p.HasScope(mcpOAuthSendScope))
	}
	if isNoticeTool(name) {
		return p.Notices && p.EventRepliesOnly && p.HasScope(mcpOAuthSendScope)
	}
	if p.EventRepliesOnly {
		return p.HasScope(mcpOAuthSendScope) && (name == "send_chat_message" || name == "get_chat_message_status")
	}
	scope, _ := chatToolSpec(name)
	return p.HasScope(scope) || (name == "get_connected_line" && p.HasScope(mcpOAuthSendScope))
}

func (s *MCPServer) authorizedChatTools(ctx context.Context, tools []mcp.Tool) []mcp.Tool {
	p, err := s.getPrincipal(ctx)
	if err != nil {
		return []mcp.Tool{}
	}
	available := make([]mcp.Tool, 0, len(tools))
	for _, tool := range tools {
		if p.canUseChatTool(tool.Name) {
			if domain.ValidMCPContactTool(tool.Name) {
				if p.DotContacts {
					tool = dotContactTool(tool, p.GrantedScopes)
				} else if !p.HasScope(mcpOAuthContactScope) {
					// Do not ask a reader to grant sends just for a Contact query.
					scope := mcpOAuthScope
					if !p.HasScope(mcpOAuthScope) {
						scope = mcpOAuthSendScope
					}
					tool.Meta = contactToolPermission(scope, mcpOAuthContactScope)
				}
			} else if p.EventRepliesOnly && !isNoticeTool(tool.Name) {
				tool = eventReplyTool(tool)
			}
			available = append(available, tool)
		}
	}
	return available
}

func (s *MCPServer) getPrincipal(ctx context.Context) (*MCPPrincipal, error) {
	principal, ok := ctx.Value(ctxKeyPrincipal).(*MCPPrincipal)
	if !ok || principal == nil || principal.ClientID == uuid.Nil {
		return nil, errors.New("conexión MCP no autenticada")
	}
	return principal, nil
}

// The account comes from the grant. Reject selectors even for the same account.
func (s *MCPServer) getAccountIDFromRequest(ctx context.Context, req mcp.CallToolRequest) (uuid.UUID, error) {
	p, err := s.getPrincipal(ctx)
	if err != nil || p.AccountID == uuid.Nil {
		return uuid.Nil, errors.New("conexión MCP no autorizada")
	}
	for _, k := range []string{"account_id", "account_slug", "eros_context"} {
		if _, ok := getArgs(req)[k]; ok {
			return uuid.Nil, errors.New("la conexión no admite selección de cuenta")
		}
	}
	return p.AccountID, nil
}

func (s *MCPServer) allowMCPRate(identity string, limit int) bool {
	const maxBuckets = 16384
	now, key := time.Now(), hashKey(identity)
	s.rateMu.Lock()
	defer s.rateMu.Unlock()
	if s.rateByIP == nil {
		s.rateByIP = make(map[string]*mcpRateWindow)
	}
	if !now.Before(s.nextRatePrune) {
		for k, v := range s.rateByIP {
			if !now.Before(v.resetAt) {
				delete(s.rateByIP, k)
			}
		}
		s.nextRatePrune = now.Add(time.Minute)
	}
	window := s.rateByIP[key]
	if window == nil || !now.Before(window.resetAt) {
		if window == nil && len(s.rateByIP) >= maxBuckets {
			return false
		}
		s.rateByIP[key] = &mcpRateWindow{count: 1, resetAt: now.Add(time.Minute)}
		return true
	}
	if window.count >= limit {
		return false
	}
	window.count++
	return true
}

func hashKey(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:])
}

func remoteIP(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

func (s *MCPServer) recordAuthFailure(r *http.Request, reason string, clientID *uuid.UUID) {
	if s.repos == nil || s.repos.MCP == nil {
		return
	}
	// Bound unauthenticated diagnostics across the proxy and avoid background write fan-out.
	if !s.allowMCPRate("denial-audit:"+remoteIP(r), 20) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	_ = s.repos.MCP.RecordAuditEvent(ctx, &domain.MCPAuditEvent{
		ClientID: clientID, EventType: "auth_failure", IPHash: hashKey(remoteIP(r)), UserAgentHash: hashKey(r.UserAgent()),
		Metadata: map[string]any{"reason": reason},
	})
}

func (s *MCPServer) auditChatTool(ctx context.Context, p *MCPPrincipal, tool, event string) error {
	return s.repos.MCP.RecordAuditEvent(ctx, &domain.MCPAuditEvent{ClientID: &p.ClientID, SessionID: &p.SessionID, EventType: event, ToolName: tool, AccountIDs: []string{p.AccountID.String()}, IPHash: p.IPHash, UserAgentHash: p.UserAgentHash, Metadata: map[string]any{"user_id": p.UserID.String()}})
}

func (s *MCPServer) auditToolCallMiddleware() server.ToolHandlerMiddleware {
	return func(next server.ToolHandlerFunc) server.ToolHandlerFunc {
		return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			p, err := s.getPrincipal(ctx)
			if err != nil {
				return errResult("conexión MCP no autorizada"), nil
			}
			var result *mcp.CallToolResult
			if _, scopeErr := s.getAccountIDFromRequest(ctx, req); scopeErr != nil || !p.canUseChatTool(req.Params.Name) {
				result = errResult("la conexión no permite esta operación")
			} else {
				result, err = next(ctx, req)
			}
			event := "tool_call"
			if err != nil || result == nil || result.IsError {
				event = "tool_denied"
			}
			auditErr := s.auditChatTool(ctx, p, req.Params.Name, event)
			if auditErr != nil {
				// Dispatch records the send independently. Preserve its receipt when
				// the additional tool-call audit cannot be written.
				if (req.Params.Name == "send_chat_message" || req.Params.Name == sendNoticeTool || req.Params.Name == ownerMessageTool) && err == nil && result != nil && !result.IsError {
					return result, nil
				}
				return errResult("no se pudo registrar la operación"), nil
			}
			return result, err
		}
	}
}

func jsonResult(data interface{}) *mcp.CallToolResult {
	b, err := json.Marshal(data)
	if err != nil {
		return errResult("error al serializar resultado: " + err.Error())
	}
	return mcp.NewToolResultText(string(b))
}

func errResult(msg string) *mcp.CallToolResult {
	return mcp.NewToolResultError(msg)
}

func getArgs(req mcp.CallToolRequest) map[string]any {
	if m, ok := req.Params.Arguments.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

func stringArg(req mcp.CallToolRequest, key string) string {
	v, _ := getArgs(req)[key].(string)
	return v
}

func uuidArg(req mcp.CallToolRequest, key string) (uuid.UUID, error) {
	return uuid.Parse(stringArg(req, key))
}

func intArg(req mcp.CallToolRequest, key string, defaultVal, maxVal int) int {
	v, ok := getArgs(req)[key].(float64)
	if !ok || int(v) <= 0 {
		return defaultVal
	}
	n := int(v)
	if n > maxVal {
		return maxVal
	}
	return n
}

func boolArg(req mcp.CallToolRequest, key string, defaultVal bool) bool {
	v, ok := getArgs(req)[key].(bool)
	if !ok {
		return defaultVal
	}
	return v
}
