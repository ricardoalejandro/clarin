package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/whatsapp"
)

// A dashboard session and the exact immutable approval are required together.
// The review link alone is never sufficient to approve or cancel a send.
func mcpReviewToken(secret string, claims *service.JWTClaims, approval uuid.UUID) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("mcp/chat-review/v1\x00" + claims.SessionID + "\x00" + claims.UserID.String() + "\x00" + claims.AccountID.String() + "\x00" + approval.String()))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
func (s *Server) mcpChatReview(c *fiber.Ctx) (*repository.MCPChatApproval, *service.JWTClaims, error) {
	c.Set("Cache-Control", "no-store")
	c.Set("Referrer-Policy", "no-referrer")
	claims, ok := c.Locals("claims").(*service.JWTClaims)
	if !ok || claims == nil || claims.SessionID == "" || claims.AccountID == uuid.Nil || claims.UserID == uuid.Nil || !domain.HasAccountAdminAuthority(claims.Role, claims.IsSuperAdmin) {
		return nil, nil, fiber.ErrForbidden
	}
	id, e := uuid.Parse(c.Params("id"))
	if e != nil || id == uuid.Nil {
		return nil, nil, fiber.ErrNotFound
	}
	enabled, accessErr := s.services.ChatGrantAccessAllowed(c.Context(), claims.AccountID)
	if accessErr != nil {
		return nil, nil, fiber.ErrServiceUnavailable
	}
	if !enabled {
		return nil, nil, fiber.ErrForbidden
	}
	a, e := s.repos.MCPGetApproval(c.Context(), claims.AccountID, claims.UserID, id, nil, nil)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, nil, fiber.ErrNotFound
	}
	if e != nil {
		return nil, nil, fiber.ErrInternalServerError
	}
	if a.Kind == "group" && (s.pool == nil || !s.pool.GroupsEnabledForAccount(claims.AccountID)) {
		return nil, nil, fiber.ErrNotFound
	}
	return a, claims, nil
}
func (s *Server) handleMCPChatApproval(c *fiber.Ctx) error {
	a, claims, e := s.mcpChatReview(c)
	if e != nil {
		return e
	}
	return c.JSON(fiber.Map{"success": true, "approval": a, "csrf_token": mcpReviewToken(s.cfg.JWTSecret, claims, a.ID)})
}
func (s *Server) handleMCPChatDecision(c *fiber.Ctx) error {
	return s.mcpChatDecisionWith(c, s.dispatchMCPChat)
}
func (s *Server) mcpChatDecisionWith(c *fiber.Ctx, dispatch func(context.Context, *service.JWTClaims, *repository.MCPChatApproval) (string, *uuid.UUID)) error {
	a, claims, e := s.mcpChatReview(c)
	if e != nil {
		return e
	}
	if !hmac.Equal([]byte(c.Get("X-MCP-CSRF")), []byte(mcpReviewToken(s.cfg.JWTSecret, claims, a.ID))) {
		return fiber.ErrForbidden
	}
	if origin := c.Get("Origin"); origin != "" && !s.isAllowedRequestOriginForRequest(c, origin) {
		return fiber.ErrForbidden
	}
	if !c.Is("json") {
		return fiber.ErrUnsupportedMediaType
	}
	var req struct {
		Decision string `json:"decision"`
	}
	dec := json.NewDecoder(strings.NewReader(string(c.Body())))
	dec.DisallowUnknownFields()
	if !json.Valid(c.Body()) || dec.Decode(&req) != nil || (req.Decision != "approve" && req.Decision != "cancel") {
		return fiber.ErrBadRequest
	}
	if a.State == "pending" {
		claimed, err := s.repos.MCPClaimApproval(c.Context(), claims.AccountID, claims.UserID, a.ID, req.Decision == "approve")
		if err != nil {
			return fiber.ErrInternalServerError
		}
		if claimed && req.Decision == "approve" {
			ctx, cancel := context.WithTimeout(c.Context(), 40*time.Second)
			state, message := dispatch(ctx, claims, a)
			cancel()
			// If the HTTP request disappeared after the provider accepted the message,
			// preserve the result independently of its deadline.
			finalCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
			err = s.repos.MCPFinishApproval(finalCtx, claims.AccountID, claims.UserID, a.ID, state, message)
			done()
			if err != nil {
				return fiber.ErrServiceUnavailable
			}
		}
	}
	fresh, _, e := s.mcpChatReview(c)
	if e != nil {
		return e
	}
	return c.JSON(fiber.Map{"success": true, "approval": fresh})
}

type mcpManualDevice func(context.Context, uuid.UUID, uuid.UUID) (*domain.Device, error)

var errMCPDispatchDenied = errors.New("la aprobación de envío ya no está vigente")

type mcpSendText func(context.Context, uuid.UUID, string, string, *repository.MCPChatQuote) (*domain.Message, error)
type mcpPrepareGroup func(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string, []domain.MessageMention, bool) (context.Context, error)

func (s *Server) dispatchMCPChat(ctx context.Context, claims *service.JWTClaims, a *repository.MCPChatApproval) (string, *uuid.UUID) {
	if s.pool == nil || s.services == nil || s.services.Chat == nil {
		return "failed", nil
	}
	return s.dispatchMCPChatVia(ctx, claims, a, s.requireManualDeviceForAccount, s.pool.PrepareGroupSend, func(ctx context.Context, device uuid.UUID, to, body string, q *repository.MCPChatQuote) (*domain.Message, error) {
		if q != nil {
			return s.services.Chat.SendReplyMessage(ctx, device, to, body, q.ProviderID, q.TransportBody(), q.SenderJID, q.FromMe)
		}
		return s.services.Chat.SendMessage(ctx, device, to, body)
	})
}
func (s *Server) dispatchMCPChatVia(ctx context.Context, claims *service.JWTClaims, a *repository.MCPChatApproval, device mcpManualDevice, prepare mcpPrepareGroup, send mcpSendText) (string, *uuid.UUID) {
	account := claims.AccountID
	enabled, err := s.services.ChatGrantAccessAllowed(ctx, account)
	if err != nil || !enabled {
		return "failed", nil
	}
	live, e := s.repos.MCPGetApproval(ctx, account, claims.UserID, a.ID, &a.ClientID, &a.SessionID)
	if e != nil || live.State != "sending" || live.SenderUnavailable || live.SenderSessionFingerprint == "" || live.SenderSessionFingerprint != a.SenderSessionFingerprint {
		return "failed", nil
	}
	chat, e := s.repos.Chat.GetByID(ctx, a.ChatID)
	if e != nil || chat == nil || chat.ID != a.ChatID || !preparedChatMatches(chat, account, a.DeviceID, a.JID, a.Revision) {
		return "failed", nil
	}
	if _, e = device(ctx, account, a.DeviceID); e != nil {
		return "failed", nil
	}
	if e = s.ensureOutboundContactAllowed(ctx, account, a.JID); e != nil {
		return "failed", nil
	}
	if a.Kind == "group" {
		if prepare == nil {
			return "failed", nil
		}
		ctx, e = prepare(ctx, account, a.DeviceID, a.ChatID, a.JID, nil, true)
		if e != nil {
			return "failed", nil
		}
	}
	// A membership refresh can take time. Check the live grant once more at
	// dispatch, including account administration, revocation and session expiry.
	live, e = s.repos.MCPGetApproval(ctx, account, claims.UserID, a.ID, &a.ClientID, &a.SessionID)
	if e != nil || live.State != "sending" || live.SenderUnavailable || live.SenderSessionFingerprint != a.SenderSessionFingerprint || live.ReplyUnavailable || (live.ReplyID != nil && (live.ReplyTo == nil || (a.Kind == "group" && !validMCPQuotedGroupSender(live.ReplyTo.SenderJID)))) {
		return "failed", nil
	}
	checkAtTransport := func(c context.Context) error {
		enabled, err := s.services.ChatGrantAccessAllowed(c, account)
		if err != nil || !enabled {
			return errMCPDispatchDenied
		}
		current, err := s.repos.MCPGetApproval(c, account, claims.UserID, a.ID, &a.ClientID, &a.SessionID)
		if err != nil || current.State != "sending" || current.SenderUnavailable || current.SenderSessionFingerprint != a.SenderSessionFingerprint || current.ReplyUnavailable {
			return errMCPDispatchDenied
		}
		return nil
	}
	ctx = domain.WithMessageSendContext(ctx, domain.MessageSendContext{DeviceSessionFingerprint: a.SenderSessionFingerprint, BeforeProviderSend: checkAtTransport, AccountID: account, ChatID: a.ChatID,
		OperationID: &a.ID, BindingRevision: &a.Revision, DeferAttention: true, Sender: domain.MessageSender{Origin: "mcp", UserID: &claims.UserID, Name: a.ClientName}})
	m, e := send(ctx, a.DeviceID, a.JID, a.Body, live.ReplyTo)
	// A provider error can follow a successful delivery. This terminal state
	// explicitly prevents a retry, including on HTTP timeout or persistence error.
	if errors.Is(e, errMCPDispatchDenied) || errors.Is(e, whatsapp.ErrMCPDestinationUnverified) {
		return "failed", nil
	}
	if e != nil || m == nil || m.ID == uuid.Nil || m.ChatID != a.ChatID || m.AccountID != account {
		return "uncertain", nil
	}
	s.invalidateChatCaches(account, &a.ChatID)
	return "sent", &m.ID
}

func validMCPQuotedGroupSender(jid string) bool {
	left, right, ok := strings.Cut(jid, "@")
	return ok && left != "" && (right == "s.whatsapp.net" || right == "lid")
}
