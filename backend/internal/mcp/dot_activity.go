package mcp

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

// A wake-up is a hint, never a dependency of webhook dispatch or a reply.
func (s *MCPServer) wakeDotActivity() {
	select {
	case s.dotChanged <- struct{}{}:
	default:
	}
}

const dotRefresh = 3 * time.Second

// A number-based chat and a LID-based chat can share one WhatsApp
// indicator. Keep receipts on their individual source conversations.
type dotPresenceTarget struct {
	Account, Device  uuid.UUID
	Fingerprint, JID string
}

type dotChatActivity struct {
	typing   bool
	updated  time.Time
	receipts []repository.DotActivity
}

// All live events in one chat share its typing indicator. A reminder or
// another task's final reply cannot stop it while any request is active.
func dotChatActivities(items []repository.DotActivity, active map[dotPresenceTarget]time.Time) map[dotPresenceTarget]*dotChatActivity {
	chats := make(map[dotPresenceTarget]*dotChatActivity)
	for _, a := range items {
		target := dotPresenceTarget{a.Account, a.Device, a.Fingerprint, a.PresenceJID}
		if a.Typing && a.PresenceJID != a.JID {
			// If the alias arrived mid-task, don't race composing on the
			// verified LID with a pause on the same contact's number.
			delete(active, dotPresenceTarget{a.Account, a.Device, a.Fingerprint, a.JID})
		}
		current := chats[target]
		if current == nil {
			current = &dotChatActivity{}
			chats[target] = current
		}
		if a.Typing {
			current.typing = true
			if a.Updated.After(current.updated) {
				current.updated = a.Updated
			}
		}
		if a.ReadPending && a.ProviderID != "" {
			current.receipts = append(current.receipts, a)
		}
	}
	return chats
}

func (s *MCPServer) runDotActivity(ctx context.Context) {
	ticker := time.NewTicker(dotRefresh)
	defer ticker.Stop()
	active := make(map[dotPresenceTarget]time.Time)
	renew := false
	for ctx.Err() == nil {
		s.refreshDotActivity(ctx, active, renew)
		renew = false
		select {
		case <-ctx.Done():
			return
		case <-s.dotChanged:
			// Coalesce simultaneous webhook acknowledgements and updates.
		case <-ticker.C:
			renew = true
		}
	}
}

func (s *MCPServer) refreshDotActivity(parent context.Context, active map[dotPresenceTarget]time.Time, renew bool) {
	ctx, cancel := context.WithTimeout(parent, dotRefresh)
	defer cancel()
	items, err := s.repos.MCP.DotActivities(ctx)
	if err != nil {
		if parent.Err() == nil {
			log.Printf("[MCP Events] activity=%s", mcpDatabaseFailure(err))
		}
		return
	}
	chats := dotChatActivities(items, active)
	for chat := range active {
		if chats[chat] == nil {
			chats[chat] = &dotChatActivity{}
		}
	}
	allowed := make(map[uuid.UUID]bool)
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for chat, state := range chats {
		if ctx.Err() != nil {
			break
		}
		last, wasTyping := active[chat]
		// WhatsApp may clear composing on each visible progress message.
		update := state.typing != wasTyping || state.typing && (renew || !state.updated.Equal(last))
		if !update && len(state.receipts) == 0 {
			continue
		}
		if _, ok := allowed[chat.Account]; !ok {
			ok, err := s.services.ChatGrantAccessAllowed(ctx, chat.Account)
			allowed[chat.Account] = err == nil && ok
		}
		if !allowed[chat.Account] || !s.eventChatAllowed(chat.Account, domain.IsGroupJID(chat.JID)) {
			delete(active, chat)
			continue
		}
		if update {
			if state.typing {
				active[chat] = state.updated
			} else {
				delete(active, chat)
			}
		}
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			if update {
				if err := s.SendDotSignal(ctx, chat.Account, chat.Device, chat.Fingerprint, chat.JID, "", state.typing); err != nil && ctx.Err() == nil {
					log.Print("[MCP Events] typing unavailable")
				}
			}
			for _, a := range state.receipts {
				if ctx.Err() != nil {
					return
				}
				if err := s.SendDotSignal(ctx, chat.Account, chat.Device, chat.Fingerprint, a.JID, a.ProviderID, false); err != nil {
					log.Print("[MCP Events] read receipt unavailable")
					continue
				}
				if err := s.repos.MCP.FinishDotRead(ctx, a); err != nil {
					log.Printf("[MCP Events] read settlement=%s", mcpDatabaseFailure(err))
					continue
				}
				if s.DotReadCommitted != nil {
					s.DotReadCommitted(a.Account, a.Chat)
				}
			}
		})
	}
	wg.Wait()
}
