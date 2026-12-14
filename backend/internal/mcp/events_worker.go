package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
)

const mcpEventMaxAttempts = 12
const mcpEventLineRetryDelay = 5 * time.Second

// StartEventDeliveryWorker starts one bounded delivery loop for this backend.
// Claims are leased in PostgreSQL, so restarts or multiple backend instances do
// not dispatch the same queue entry concurrently. Caller owns cancellation.
func (s *MCPServer) StartEventDeliveryWorker(ctx context.Context) {
	if s.repos == nil || s.repos.MCP == nil || s.services == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				claimContext, cancel := context.WithTimeout(ctx, 5*time.Second)
				deliveries, err := s.repos.MCP.ClaimMCPEventDeliveries(claimContext, 1)
				cancel()
				if err != nil {
					continue
				}
				for _, delivery := range deliveries {
					s.deliverMCPEvent(ctx, delivery)
				}
			}
		}
	}()
}

func mcpEventRetryDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt > 7 {
		attempt = 7
	}
	delay := 5 * time.Second * time.Duration(1<<uint(attempt-1))
	if delay > 5*time.Minute {
		return 5 * time.Minute
	}
	return delay
}

func mcpEventDeliveryDisposition(status, attempts int) (string, string) {
	if status >= 200 && status < 300 {
		return "delivered", ""
	}
	if status == http.StatusGone {
		return "failed", "gone"
	}
	if status == http.StatusRequestEntityTooLarge {
		return "failed", "payload_too_large"
	}
	result := "retry"
	if attempts >= mcpEventMaxAttempts {
		result = "failed"
	}
	if status >= 500 {
		return result, "http_5xx"
	}
	if status == 0 || status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status == http.StatusTooEarly || status == http.StatusUnauthorized || status == http.StatusForbidden {
		return result, "http_4xx"
	}
	return "failed", "http_4xx"
}

func (s *MCPServer) finishMCPEventDelivery(ctx context.Context, delivery repository.MCPEventDelivery, status, reason string, retryAt time.Time) {
	// Preserve the lease on a process shutdown. Another process can recover it
	// after expiration without manufacturing an acknowledgement.
	if ctx.Err() != nil {
		return
	}
	finishContext, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_ = s.repos.MCP.FinishMCPEventDelivery(finishContext, delivery.ID, delivery.LeaseID, status, reason, retryAt)
}

// Recheck the current account policy before every external disclosure, even
// when the event was queued or the attachment read under a previous policy.
func (s *MCPServer) eventChatAllowed(account uuid.UUID, group bool) bool {
	return !group || (s.GroupsEnabledForAccount != nil && s.GroupsEnabledForAccount(account))
}

func (s *MCPServer) deliverMCPEvent(parent context.Context, delivery repository.MCPEventDelivery) {
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	payload, err := s.repos.MCP.GetMCPEventPayload(ctx, delivery.ID, delivery.LeaseID)
	if err != nil {
		s.finishMCPEventReadFailure(parent, delivery, err)
		return
	}
	allowed, err := s.services.ChatGrantAccessAllowed(ctx, delivery.Actor.Account)
	if err != nil {
		status := "retry"
		if delivery.Attempts >= mcpEventMaxAttempts {
			status = "failed"
		}
		s.finishMCPEventDelivery(parent, delivery, status, "connection_refused", time.Now().Add(mcpEventRetryDelay(delivery.Attempts)))
		return
	}
	if !allowed {
		s.finishMCPEventDelivery(parent, delivery, "cancelled", "authorization_revoked", time.Time{})
		return
	}
	secret, previousSecret, err := mcpEventDeliverySecrets(s.jwtSecret, delivery.Subscription, time.Now())
	if err != nil {
		s.finishMCPEventDelivery(parent, delivery, "failed", "challenge_failed", time.Time{})
		return
	}
	// Final revalidation happens after preparation and immediately before the
	// outbound request. Configuration changes also cancel queued deliveries.
	payload, err = s.repos.MCP.GetMCPEventPayload(ctx, delivery.ID, delivery.LeaseID)
	if err != nil {
		s.finishMCPEventReadFailure(parent, delivery, err)
		return
	}
	if !s.eventChatAllowed(delivery.Actor.Account, payload.Group) {
		s.finishMCPEventDelivery(parent, delivery, "cancelled", "authorization_revoked", time.Time{})
		return
	}
	envelope := map[string]any{"eventId": delivery.EventID, "name": mcpAssistantEventName,
		"timestamp": payload.Timestamp.UTC().Format(time.RFC3339Nano), "data": s.eventPayloadData(delivery.Actor, payload, true), "cursor": nil}
	body, err := json.Marshal(envelope)
	if err != nil || len(body) > mcpEventMaxBytes {
		s.finishMCPEventDelivery(parent, delivery, "failed", "payload_too_large", time.Time{})
		return
	}
	req, err := mcpWebhookRequest(ctx, delivery.Subscription.CallbackURL, delivery.Subscription.ID, delivery.EventID, secret, previousSecret, body, time.Now())
	if err != nil {
		s.finishMCPEventDelivery(parent, delivery, "failed", "challenge_failed", time.Time{})
		return
	}
	response, err := mcpEventHTTPClient().Do(req)
	statusCode, reason := 0, ""
	if err != nil {
		reason = mcpCallbackFailure(err)
	} else {
		statusCode = response.StatusCode
		// Never retain or report a callback response body. Limit consumption even
		// for unsuccessful application responses selected by an OAuth user.
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		_ = response.Body.Close()
	}
	status, category := mcpEventDeliveryDisposition(statusCode, delivery.Attempts)
	if reason != "" {
		category = reason
	}
	s.finishMCPEventDelivery(parent, delivery, status, category, time.Now().Add(mcpEventRetryDelay(delivery.Attempts)))
}

func mcpEventDeliverySecrets(master string, subscription repository.MCPEventSubscription, now time.Time) (string, string, error) {
	secret, err := openMCPEventSecret(master, subscription.ID, subscription.SecretCiphertext)
	if err != nil {
		return "", "", err
	}
	var previousSecret string
	if subscription.SecretRotatedAt != nil && now.Sub(*subscription.SecretRotatedAt) < 10*time.Minute && subscription.PreviousSecretCiphertext != "" {
		// A verified refresh can protect the current signing secret with a new
		// master while its optional previous ciphertext still uses the old one.
		// The current authenticated secret remains sufficient for delivery;
		// inability to add the grace-period signature must not disable it.
		previousSecret, _ = openMCPEventSecret(master, subscription.ID, subscription.PreviousSecretCiphertext)
		if previousSecret == secret {
			previousSecret = ""
		}
	}
	return secret, previousSecret, nil
}

func (s *MCPServer) finishMCPEventReadFailure(ctx context.Context, delivery repository.MCPEventDelivery, err error) {
	settleMCPEventReadFailure(ctx, s.repos.MCP, delivery, err, time.Now())
}

type mcpEventReadFailureStore interface {
	DeferMCPEventDelivery(context.Context, uuid.UUID, uuid.UUID, time.Time) error
	FinishMCPEventDelivery(context.Context, uuid.UUID, uuid.UUID, string, string, time.Time) error
}

func settleMCPEventReadFailure(ctx context.Context, store mcpEventReadFailureStore, delivery repository.MCPEventDelivery, err error, now time.Time) {
	if ctx.Err() != nil {
		return
	}
	finishContext, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if errors.Is(err, repository.ErrMCPEventTemporarilyUnavailable) {
		// The repository established that authorization, privacy and the lease
		// are still valid; only the provider line is temporarily offline. This
		// is not a delivery attempt. Return the same leased queue entry to retry
		// and refund its claim, without exhausting the HTTP retry allowance.
		_ = store.DeferMCPEventDelivery(finishContext, delivery.ID, delivery.LeaseID, now.Add(mcpEventLineRetryDelay))
		return
	}
	if errors.Is(err, repository.ErrMCPEventUnauthorized) {
		_ = store.FinishMCPEventDelivery(finishContext, delivery.ID, delivery.LeaseID, "cancelled", "authorization_revoked", time.Time{})
		return
	}
	status := "retry"
	if delivery.Attempts >= mcpEventMaxAttempts {
		status = "failed"
	}
	_ = store.FinishMCPEventDelivery(finishContext, delivery.ID, delivery.LeaseID, status, "connection_refused", now.Add(mcpEventRetryDelay(delivery.Attempts)))
}
