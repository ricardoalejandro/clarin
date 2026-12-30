package api

import (
	"context"
	"errors"
	"log"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/whatsappcloud"
)

type aiAgentActivity struct {
	check  func(context.Context, *repository.AIDelivery) error
	target func(context.Context, *repository.AIDelivery) (repository.AIAgentSignals, error)
	web    func(context.Context, uuid.UUID, uuid.UUID, string, string, string, bool) error
	cloud  func(context.Context, *repository.AIDelivery, []string) error
}

// Called only for a reserved, live job. Neither private trials nor ineligible
// incoming messages may advertise activity. No client-wide presence change.
func (s *Server) beginAIAgentActivity(ctx context.Context, j *repository.AIDelivery) func() {
	a := aiAgentActivity{target: func(ctx context.Context, job *repository.AIDelivery) (repository.AIAgentSignals, error) {
		if allowed, err := s.services.ChatGrantAccessAllowed(ctx, job.Run.Account); err != nil || !allowed {
			return repository.AIAgentSignals{}, repository.ErrAIBotDenied
		}
		return s.repos.Bot.AgentSignals(ctx, job)
	}, cloud: s.signalAIAgentCloud, check: s.repos.Bot.CheckAISignalExclusion}
	if s.pool != nil {
		// Same account/session-guarded native transport as Dot. This creates
		// no MCP grant, event, task or outgoing message.
		a.web = s.pool.SendDotSignal
	}
	return a.start(ctx, j)
}

// Never hold up the reply waiting for a provider to accept a read receipt.
// Join cleanup before releasing the worker's exclusive conversation slot so
// an old "paused" cannot race the next turn's "composing".
func (a aiAgentActivity) start(parent context.Context, j *repository.AIDelivery) func() {
	if parent.Err() != nil || j == nil || a.target == nil ||
		!(j.Line.Provider == domain.DeviceProviderWhatsAppWeb && a.web != nil && j.Line.Session != "" ||
			j.Line.Provider == domain.DeviceProviderWhatsAppCloudAPI && a.cloud != nil && j.Line.Binding != "") {
		return func() {}
	}
	// A local handoff may proceed to sending immediately. Capture the exact
	// authorized inbound keys while the reservation is still generating.
	query, release := context.WithTimeout(parent, 350*time.Millisecond)
	target, err := a.target(query, j)
	release()
	if err != nil || len(target.MessageIDs) == 0 || target.PresenceJID == "" {
		logAgentActivityError(parent, err)
		return func() {}
	}
	ctx, stop := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() {
			if recover() != nil {
				log.Print("[AI agents] activity interrupted")
			}
		}()
		if ctx.Err() != nil {
			return
		}
		if j.Line.Provider == domain.DeviceProviderWhatsAppCloudAPI {
			// Cloud clears typing on reply or expiry, and has no pause call.
			send, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			logAgentActivityError(ctx, a.cloud(send, j, target.MessageIDs))
			return
		}
		a.webActivity(ctx, j, target)
	}()
	return func() { stop(); <-done }
}

func logAgentActivityError(ctx context.Context, err error) {
	if err != nil && ctx.Err() == nil && !errors.Is(err, repository.ErrAIBotConflict) && !errors.Is(err, repository.ErrAIBotDenied) {
		log.Printf("[AI agents] activity unavailable (%T)", err)
	}
}

func (a aiAgentActivity) webActivity(ctx context.Context, job *repository.AIDelivery, target repository.AIAgentSignals) {
	signal := func(c context.Context, jid, id string, composing bool) {
		if c.Err() == nil {
			err := a.web(c, job.Run.Account, job.Line.DeviceID, job.Line.Session, jid, id, composing)
			logAgentActivityError(ctx, err)
		}
	}
	send, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	if a.check == nil || a.check(send, job) != nil {
		return
	}
	defer func() {
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), 350*time.Millisecond)
		defer cancel()
		signal(clean, target.PresenceJID, "", false)
	}()
	signal(send, target.PresenceJID, "", true)
	for _, id := range target.MessageIDs {
		// Each provider call can yield long enough for an operator edit.
		// Stop the remaining batch; still clear our typing indicator.
		if err := a.check(send, job); err != nil {
			return
		}
		signal(send, job.JID, id, false)
	}
	cancel()
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			query, cancel := context.WithTimeout(ctx, time.Second)
			current, err := a.target(query, job)
			if err != nil || current.PresenceJID != target.PresenceJID || !slices.Equal(current.MessageIDs, target.MessageIDs) {
				cancel()
				logAgentActivityError(ctx, err)
				return
			}
			signal(query, target.PresenceJID, "", true)
			cancel()
		}
	}
}

func (s *Server) signalAIAgentCloud(ctx context.Context, j *repository.AIDelivery, ids []string) error {
	client, err := s.cloudClient()
	if err != nil {
		return err
	}
	token, err := s.loadCloudAccessToken(ctx, j.Run.Account, j.Line.DeviceID)
	if err != nil {
		return err
	}
	return sendAIAgentCloudSignals(ctx, client, token, j.Line.Binding, ids, func() error {
		return s.repos.Bot.CheckAISignalExclusion(ctx, j)
	})
}

func sendAIAgentCloudSignals(ctx context.Context, client *whatsappcloud.Client, token, binding string, ids []string, check func() error) error {
	// Start typing on the newest eligible message first. Older texts in
	// this burst get an individual read without extending the indicator.
	var result error
	for i := len(ids) - 1; i >= 0 && ctx.Err() == nil; i-- {
		if err := check(); err != nil {
			return err
		}
		if i == len(ids)-1 {
			result = client.MarkReadAndType(ctx, token, binding, ids[i])
		} else if err := client.MarkRead(ctx, token, binding, ids[i]); err != nil {
			result = err
		}
	}
	return result
}
