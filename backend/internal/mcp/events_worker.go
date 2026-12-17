package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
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
	go s.runEventDeliveryWorker(ctx, 2*time.Second, mcpEventHTTPClient())
	if s.SendDotSignal != nil {
		go s.runDotActivity(ctx)
	}
}

// Local commits coalesce into a single hint. Always drain eligible work on
// startup, on a hint and after a delivery. PostgreSQL leases serialize each
// subscription even when other subscriptions have a slow HTTP request.
func (s *MCPServer) runEventDeliveryWorker(ctx context.Context, poll time.Duration, client *http.Client) {
	const parallel = 4
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	repo := s.repos.MCP
	completed := make(chan struct{}, parallel)
	retired := make(chan struct{}, 1)
	go s.maintainMCPEvents(ctx, poll, retired)
	active := 0
	defer func() {
		for active > 0 {
			<-completed
			active--
		}
	}()
	drain := true
	for ctx.Err() == nil {
		if active == parallel {
			select {
			case <-ctx.Done():
				return
			case <-completed:
				active--
				drain = true
			}
		}
		if !drain {
			select {
			case <-ctx.Done():
				return
			case <-repo.EventDeliveriesReady():
			case <-ticker.C:
			case <-retired:
			case <-completed:
				active--
			}
		}
		claimCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		items, err := repo.ClaimMCPEventDeliveries(claimCtx, 1)
		cancel()
		drain = false
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("[MCP Events] claim failed category=%s", mcpDatabaseFailure(err))
			}
			continue
		}
		if len(items) == 0 {
			continue
		}
		active++
		drain = true
		go func(d repository.MCPEventDelivery) {
			defer func() { completed <- struct{}{} }()
			s.deliverMCPEvent(ctx, d, client)
		}(items[0])
	}
}

func (s *MCPServer) maintainMCPEvents(ctx context.Context, poll time.Duration, retired chan<- struct{}) {
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cleanup, cancel := context.WithTimeout(ctx, 5*time.Second)
			n, err := s.repos.MCP.RetireInvalidMCPEvents(cleanup)
			cancel()
			if err != nil && ctx.Err() == nil {
				log.Printf("[MCP Events] maintenance failed category=%s", mcpDatabaseFailure(err))
			}
			if n > 0 {
				log.Printf("[MCP Events] retired=%d category=authorization_revoked", n)
				select {
				case retired <- struct{}{}:
				default:
				}
			}
		}
	}
}

func mcpDatabaseFailure(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "database_timeout"
	}
	// PostgreSQL can report query_canceled before pgx wraps a context error.
	var pg interface{ SQLState() string }
	if errors.Is(err, context.Canceled) || (errors.As(err, &pg) && pg.SQLState() == "57014") {
		return "database_cancelled"
	}
	return "database_error"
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
	settleMCPEvent(ctx, s.repos.MCP, delivery, status, reason, retryAt)
	s.wakeDotActivity()
}

// Only retry the conditional write, never the HTTP request. A lost database
// acknowledgement is safe to repeat because the first update clears lease_id.
func settleMCPEvent(ctx context.Context, store mcpEventReadFailureStore, d repository.MCPEventDelivery, status, reason string, next time.Time) {
	if ctx.Err() != nil {
		return
	}
	if status != "delivered" {
		log.Printf("[MCP Events] outbox=%s attempt=%d status=%s category=%s", d.ID, d.Attempts, status, reason)
	}
	for attempt := 1; attempt <= 2; attempt++ {
		write, cancel := context.WithTimeout(ctx, 5*time.Second)
		var err error
		if status == "defer" {
			err = store.DeferMCPEventDelivery(write, d.ID, d.LeaseID, next)
		} else {
			err = store.FinishMCPEventDelivery(write, d.ID, d.LeaseID, status, reason, next)
		}
		cancel()
		if err == nil || ctx.Err() != nil {
			return
		}
		log.Printf("[MCP Events] outbox=%s settlement=%s write=%d category=%s", d.ID, status, attempt, mcpDatabaseFailure(err))
		if attempt == 1 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
}

// Recheck the current account policy before every external disclosure, even
// when the event was queued or the attachment read under a previous policy.
func (s *MCPServer) eventChatAllowed(account uuid.UUID, group bool) bool {
	return !group || (s.GroupsEnabledForAccount != nil && s.GroupsEnabledForAccount(account))
}

func (s *MCPServer) deliverMCPEvent(parent context.Context, delivery repository.MCPEventDelivery, client *http.Client) {
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	allowed, err := s.services.ChatGrantAccessAllowed(ctx, delivery.Actor.Account)
	if err != nil {
		status := "retry"
		if delivery.Attempts >= mcpEventMaxAttempts {
			status = "failed"
		}
		s.finishMCPEventDelivery(parent, delivery, status, mcpDatabaseFailure(err), time.Now().Add(mcpEventRetryDelay(delivery.Attempts)))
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
	payload, err := s.repos.MCP.GetMCPEventPayload(ctx, delivery.ID, delivery.LeaseID)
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
	started := time.Now()
	s.wakeDotActivity()
	response, err := client.Do(req)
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
	log.Printf("[MCP Events] outbox=%s attempt=%d dispatch_at=%s http_status=%d http_ms=%d", delivery.ID, delivery.Attempts, started.UTC().Format(time.RFC3339Nano), statusCode, time.Since(started).Milliseconds())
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
	if errors.Is(err, repository.ErrMCPEventTemporarilyUnavailable) {
		// The repository established that authorization, privacy and the lease
		// are still valid; only the provider line is temporarily offline. This
		// is not a delivery attempt. Return the same leased queue entry to retry
		// and refund its claim, without exhausting the HTTP retry allowance.
		settleMCPEvent(ctx, store, delivery, "defer", "line_unavailable", now.Add(mcpEventLineRetryDelay))
		return
	}
	if errors.Is(err, repository.ErrMCPEventUnauthorized) {
		settleMCPEvent(ctx, store, delivery, "cancelled", "authorization_revoked", time.Time{})
		return
	}
	status := "retry"
	if delivery.Attempts >= mcpEventMaxAttempts {
		status = "failed"
	}
	settleMCPEvent(ctx, store, delivery, status, mcpDatabaseFailure(err), now.Add(mcpEventRetryDelay(delivery.Attempts)))
}
