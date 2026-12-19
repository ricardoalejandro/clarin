package api

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/ws"
)

const (
	teamAwayAfter      = 10 * time.Minute
	teamReconnectGrace = 12 * time.Second
)

type teamMember struct {
	UserID         uuid.UUID `json:"user_id"`
	Name           string    `json:"name"`
	ConnectedAt    time.Time `json:"connected_at,omitzero"`
	Offline        bool      `json:"offline,omitempty"`
	LastActivityAt time.Time `json:"last_activity_at"`
}

type teamPresenceEvent struct {
	Revision uint64     `json:"revision"`
	Action   string     `json:"action"`
	Member   teamMember `json:"member"`
}

type teamMemberKey struct {
	account, user uuid.UUID
}

type teamConnection struct {
	teamMember
	sockets    int
	lastSent   time.Time
	tick, exit *time.Timer
}

// Presence is local to the existing account WS hub. Only verified, visible
// sessions enter this map. No message content, credentials or device data.
type teamPresence struct {
	mu       sync.Mutex
	members  map[teamMemberKey]*teamConnection
	revision uint64
	notify   func(*ws.Message) bool
	save     func(repository.TeamPresenceSample)
}

func newTeamPresence(hub *ws.Hub, repos *repository.Repositories) *teamPresence {
	if hub == nil || repos == nil {
		return nil
	}
	// Never block an auth request, the socket reader or the connection map on
	// reporting. Limit simultaneous database use even after a mass reconnect.
	writers := make(chan struct{}, 2)
	return &teamPresence{
		members: make(map[teamMemberKey]*teamConnection),
		notify:  hub.TryBroadcast,
		save: func(sample repository.TeamPresenceSample) {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				select {
				case writers <- struct{}{}:
					defer func() { <-writers }()
				case <-ctx.Done():
					return
				}
				if err := repos.RecordTeamPresence(ctx, sample); err != nil {
					log.Printf("[TeamPresence] unable to store activity sample: %v", err)
				}
			}()
		},
	}
}

// IdleExpiresAt is derived from Redis LastSeen. HTTP reads, WS pongs,
// credential refreshes and reconnects must never be counted as interactions.
func teamLastActivity(session service.AuthSessionSnapshot) time.Time {
	return session.IdleExpiresAt.Add(-time.Duration(session.IdleTimeoutMinutes) * time.Minute)
}

// Called under mu for both snapshots and events. A read gets its own stamp,
// never a count or the timestamp of another account's latest activity.
func (p *teamPresence) nextRevision() uint64 {
	p.revision = max(p.revision+1, uint64(time.Now().UnixMicro()))
	return p.revision
}

func (p *teamPresence) emit(key teamMemberKey, member *teamConnection, action string) {
	member.lastSent = member.LastActivityAt
	p.notify(&ws.Message{AccountID: key.account.String(), Event: "team_presence", Data: teamPresenceEvent{p.nextRevision(), action, member.teamMember}})
}

func (p *teamPresence) sample(key teamMemberKey, member *teamConnection, now time.Time) {
	p.save(repository.TeamPresenceSample{AccountID: key.account, UserID: key.user, ObservedAt: now,
		LastActivityAt: member.LastActivityAt, Active: now.Before(member.LastActivityAt.Add(teamAwayAfter))})
}

func (p *teamPresence) tick(key teamMemberKey, member *teamConnection) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.members[key] != member {
		return
	}
	if member.sockets > 0 {
		p.sample(key, member, time.Now())
		if member.LastActivityAt.After(member.lastSent) {
			p.emit(key, member, "update")
		}
	}
	member.tick.Reset(time.Minute)
}

func (p *teamPresence) join(claims *service.JWTClaims, session service.AuthSessionSnapshot) func() {
	if p == nil || session.Incognito || claims.Incognito {
		return func() {}
	}
	key := teamMemberKey{claims.AccountID, claims.UserID}
	p.mu.Lock()
	defer p.mu.Unlock()
	member := p.members[key]
	last := teamLastActivity(session)
	if member == nil {
		now := time.Now().UTC()
		name := claims.DisplayName
		if name == "" {
			name = claims.Username
		}
		member = &teamConnection{teamMember: teamMember{UserID: key.user, Name: name, ConnectedAt: now, LastActivityAt: last}}
		p.members[key] = member
		p.emit(key, member, "enter")
		p.sample(key, member, now)
		member.tick = time.AfterFunc(time.Minute, func() { p.tick(key, member) })
	} else {
		if member.exit != nil {
			member.exit.Stop()
			member.exit = nil
		}
		p.update(key, member, last)
	}
	member.sockets++
	return func() { p.leave(key, member) }
}

func (p *teamPresence) leave(key teamMemberKey, member *teamConnection) {
	p.mu.Lock()
	defer p.mu.Unlock()
	member.sockets--
	if member.sockets != 0 {
		return
	}
	p.sample(key, member, time.Now())
	member.exit = time.AfterFunc(teamReconnectGrace, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.members[key] != member || member.sockets != 0 {
			return
		}
		member.tick.Stop()
		delete(p.members, key)
		p.emit(key, member, "leave")
	})
}

func (p *teamPresence) activity(claims *service.JWTClaims, session service.AuthSessionSnapshot) {
	if p == nil || session.Incognito || claims.Incognito {
		return
	}
	key := teamMemberKey{claims.AccountID, claims.UserID}
	p.mu.Lock()
	defer p.mu.Unlock()
	if member := p.members[key]; member != nil && member.sockets > 0 {
		p.update(key, member, teamLastActivity(session))
	}
}

func (p *teamPresence) update(key teamMemberKey, member *teamConnection, last time.Time) {
	if !last.After(member.LastActivityAt) {
		return
	}
	returned := !last.Before(member.LastActivityAt.Add(teamAwayAfter))
	member.LastActivityAt = last
	if returned {
		p.sample(key, member, time.Now())
	}
	// Broadcast a return immediately. Routine changes coalesce at the minute tick.
	if !last.Before(member.lastSent.Add(teamAwayAfter)) {
		p.emit(key, member, "update")
	}
}

func (p *teamPresence) snapshot(accountID uuid.UUID) ([]teamMember, uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	members := []teamMember{}
	for key, member := range p.members {
		if key.account == accountID {
			members = append(members, member.teamMember)
		}
	}
	return members, p.nextRevision()
}

func (s *Server) handleTeamPresence(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	if s.teamPresence == nil {
		return fiber.ErrServiceUnavailable
	}
	claims := c.Locals("claims").(*service.JWTClaims)
	members, revision := s.teamPresence.snapshot(claims.AccountID)
	if c.Query("include_offline") == "1" {
		previous, err := s.repos.TeamLastInteractions(c.Context(), claims.AccountID)
		if err != nil {
			return fiber.ErrServiceUnavailable
		}
		members = withOfflineMembers(members, previous)
	}
	return c.JSON(fiber.Map{"success": true, "account_id": claims.AccountID, "viewer_id": claims.UserID, "revision": revision,
		"server_now": time.Now().UTC(), "members": members, "away_minutes": int(teamAwayAfter / time.Minute),
		"can_report": domain.HasAccountAdminAuthority(claims.Role, claims.IsSuperAdmin)})
}

func withOfflineMembers(connected []teamMember, previous []repository.TeamLastInteraction) []teamMember {
	live := make(map[uuid.UUID]bool, len(connected))
	for _, member := range connected {
		live[member.UserID] = true
	}
	for _, member := range previous {
		if !live[member.UserID] {
			connected = append(connected, teamMember{UserID: member.UserID, Name: member.Name, Offline: true, LastActivityAt: member.LastActivityAt})
		}
	}
	return connected
}

func (s *Server) handleTeamPresenceReport(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	claims := c.Locals("claims").(*service.JWTClaims)
	if !domain.HasAccountAdminAuthority(claims.Role, claims.IsSuperAdmin) {
		return fiber.ErrForbidden
	}
	days := 1
	switch c.Query("days", "1") {
	case "1":
	case "7":
		days = 7
	default:
		return fiber.ErrBadRequest
	}
	now := time.Now().UTC()
	report, err := s.repos.TeamPresenceReport(c.Context(), claims.AccountID, now, days)
	if err != nil {
		return fiber.ErrServiceUnavailable
	}
	return c.JSON(fiber.Map{"success": true, "account_id": claims.AccountID, "viewer_id": claims.UserID, "report": report, "days": days, "server_now": now})
}
