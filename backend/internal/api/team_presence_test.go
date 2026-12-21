package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/ws"
)

func TestTeamPresenceConnections(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		viewer := &service.JWTClaims{UserID: uuid.New(), AccountID: uuid.New(), Username: "ana-login", DisplayName: "Ana"}
		var samples []repository.TeamPresenceSample
		var events []teamPresenceEvent
		p := &teamPresence{
			members: make(map[teamMemberKey]*teamConnection),
			notify: func(message *ws.Message) bool {
				if message.AccountID != viewer.AccountID.String() || message.Event != "team_presence" {
					t.Error("unscoped event")
				}
				events = append(events, message.Data.(teamPresenceEvent))
				return true
			},
			save: func(sample repository.TeamPresenceSample) { samples = append(samples, sample) },
		}
		interaction := func(last time.Time) service.AuthSessionSnapshot {
			return service.AuthSessionSnapshot{AccountID: viewer.AccountID, Scope: viewer.BrowserSessionRef().Scope, IdleExpiresAt: last.Add(time.Hour), IdleTimeoutMinutes: 60}
		}
		start := time.Now()
		first := p.join(p.beginJoin(viewer), viewer, interaction(start))
		second := p.join(p.beginJoin(viewer), viewer, interaction(start))
		first()
		if len(events) != 1 || events[0].Action != "enter" || events[0].Member.Name != "Ana" || len(samples) != 1 || !samples[0].Active {
			t.Fatal("duplicate tab entry or false disconnect", events, samples)
		}
		if others, _ := p.snapshot(uuid.New()); len(others) > 0 {
			t.Fatal("foreign user leaked")
		}
		second()
		time.Sleep(teamReconnectGrace - time.Second)
		third := p.join(p.beginJoin(viewer), viewer, interaction(start))
		time.Sleep(teamAwayAfter)
		synctest.Wait()
		roster, _ := p.snapshot(viewer.AccountID)
		if len(events) != 1 || len(roster) != 1 || !roster[0].ConnectedAt.Equal(start) || !roster[0].LastActivityAt.Equal(start) || samples[len(samples)-1].Active {
			t.Fatal("reconnect or timer manufactured activity", events, roster, samples)
		}
		active := time.Now()
		p.activity(viewer, interaction(active))
		p.activity(viewer, interaction(start))
		if len(events) != 2 || events[1].Action != "update" || !events[1].Member.LastActivityAt.Equal(active) {
			t.Fatal("missing return from away", events)
		}
		time.Sleep(15 * time.Second)
		p.activity(viewer, interaction(time.Now()))
		// The periodic publisher appends under the same lock.
		p.mu.Lock()
		count := len(events)
		p.mu.Unlock()
		if count != 2 {
			t.Fatal("routine activity was not coalesced")
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if len(events) != 3 || events[2].Action != "update" || !samples[len(samples)-1].Active {
			t.Fatal("routine activity not published")
		}
		third()
		time.Sleep(teamReconnectGrace + time.Second)
		synctest.Wait()
		if rows, _ := p.snapshot(viewer.AccountID); len(rows) != 0 || len(events) != 4 || events[3].Action != "leave" {
			t.Fatal("final disconnect", rows, events)
		}
	})
}

func TestTeamPresenceIncognitoIsNotMeasured(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		viewer := &service.JWTClaims{UserID: uuid.New(), AccountID: uuid.New(), Username: "Ana", IsSuperAdmin: true}
		count := 0
		p := &teamPresence{
			members: make(map[teamMemberKey]*teamConnection),
			notify:  func(*ws.Message) bool { count++; return true },
			save:    func(repository.TeamPresenceSample) { count++ },
		}
		hidden := service.AuthSessionSnapshot{AccountID: viewer.AccountID, Scope: viewer.BrowserSessionRef().Scope, IdleExpiresAt: time.Now().Add(time.Hour), IdleTimeoutMinutes: 60, Incognito: true}
		exit := p.join(p.beginJoin(viewer), viewer, hidden)
		p.activity(viewer, hidden)
		exit()
		if rows, _ := p.snapshot(viewer.AccountID); len(rows) != 0 || count != 0 {
			t.Fatal("incognito session disclosed")
		}
		visible := hidden
		visible.Incognito = false
		visible.IdleExpiresAt = visible.IdleExpiresAt.Add(-time.Hour / 2)
		leave := p.join(p.beginJoin(viewer), viewer, visible)
		p.activity(viewer, hidden)
		viewer.Incognito = true
		hidden.Incognito = false
		p.activity(viewer, hidden)
		p.join(p.beginJoin(viewer), viewer, hidden)()
		rows, _ := p.snapshot(viewer.AccountID)
		if len(rows) != 1 || !rows[0].LastActivityAt.Equal(teamLastActivity(visible)) || count != 2 {
			t.Fatal("hidden gesture leaked into another session", rows, count)
		}
		leave()
		time.Sleep(teamReconnectGrace + time.Second)
		synctest.Wait()
	})
}

func TestTeamPresenceOfflineRoster(t *testing.T) {
	connected, offline := uuid.New(), uuid.New()
	latest := time.Now().UTC().Truncate(time.Second)
	previous := latest.Add(-time.Hour)
	members := withOfflineMembers([]teamMember{{UserID: connected, Name: "Ana", LastActivityAt: latest}}, []repository.TeamLastInteraction{
		{UserID: connected, Name: "Ana", LastActivityAt: previous},
		{UserID: offline, Name: "Sol", LastActivityAt: previous},
	})
	if len(members) != 2 || members[0].Offline || members[0].LastActivityAt != latest || members[1].UserID != offline || !members[1].Offline || members[1].LastActivityAt != previous {
		t.Fatal("roster duplicated a session or lost the last visible interaction", members)
	}
}

func TestTeamPresenceRouteAuthority(t *testing.T) {
	claims := &service.JWTClaims{UserID: uuid.New(), AccountID: uuid.New(), Role: "agent", IsAdmin: true}
	key := teamMemberKey{claims.AccountID, claims.UserID}
	other := teamMemberKey{uuid.New(), uuid.New()}
	s := &Server{teamPresence: &teamPresence{members: map[teamMemberKey]*teamConnection{
		key:   {teamMember: teamMember{UserID: key.user, Name: "Ana"}},
		other: {teamMember: teamMember{UserID: other.user, Name: "Foreign"}},
	}}}
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error { c.Locals("claims", claims); return c.Next() })
	app.Get("/team-presence", s.handleTeamPresence)
	app.Get("/team-presence/report", s.handleTeamPresenceReport)
	req := func(path string, want int) {
		t.Helper()
		resp, err := app.Test(httptest.NewRequest("GET", path, nil))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want || resp.Header.Get("Cache-Control") != "private, no-store" {
			t.Fatalf("status=%d headers=%v", resp.StatusCode, resp.Header)
		}
		if want == 200 {
			var payload struct {
				Members   []teamMember `json:"members"`
				CanReport bool         `json:"can_report"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil || len(payload.Members) != 1 || payload.Members[0].UserID != claims.UserID || payload.CanReport {
				t.Fatal("authority not scoped", payload, err)
			}
		}
	}
	req("/team-presence?account_id="+other.account.String(), 200)
	req("/team-presence/report?days=7", 403)
	claims.Role = "admin"
	req("/team-presence/report?days=300", 400)
	claims.Role = "agent"
	claims.IsSuperAdmin = true
	req("/team-presence/report?days=-1", 400)
}

func TestTeamPresenceLogoutBoundToVisibleSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Now()
		first := service.JWTClaims{AccountID: uuid.New(), UserID: uuid.New(), SessionID: "phone", Username: "Sol"}
		second, other, hidden := first, first, first
		second.SessionID = "desktop"
		other.AccountID = uuid.New()
		hidden.Incognito, hidden.SessionID = true, "private"
		var events []teamPresenceEvent
		p := &teamPresence{
			members: make(map[teamMemberKey]*teamConnection),
			notify: func(message *ws.Message) bool {
				if message.AccountID == first.AccountID.String() {
					events = append(events, message.Data.(teamPresenceEvent))
				}
				raw, err := json.Marshal(message)
				if err != nil || strings.Contains(string(raw), first.BrowserSessionRef().Scope) || strings.Contains(string(raw), first.SessionID) {
					t.Fatal("presence should not reveal session identifiers")
				}
				return true
			},
			save: func(repository.TeamPresenceSample) {},
		}
		snapshot := func(claims *service.JWTClaims) service.AuthSessionSnapshot {
			return service.AuthSessionSnapshot{AccountID: claims.AccountID, Scope: claims.BrowserSessionRef().Scope, Incognito: claims.Incognito, IdleTimeoutMinutes: 60, IdleExpiresAt: now.Add(time.Hour)}
		}
		join := func(claims *service.JWTClaims) func() { return p.join(p.beginJoin(claims), claims, snapshot(claims)) }
		logout := func(claims *service.JWTClaims) {
			ref := claims.BrowserSessionRef()
			p.logout(&ref)
		}
		tabA, tabB, laptop, foreign := join(&first), join(&first), join(&second), join(&other)
		join(&hidden)()
		logout(&hidden)
		p.logout(nil)
		if len(events) != 1 || events[0].Action != "enter" || !events[0].Member.ConnectedAt.Equal(now) {
			t.Fatal("entry was not immediate and unique", events)
		}
		inFlight := p.beginJoin(&first)
		logout(&first)
		p.join(inFlight, &first, snapshot(&first))()
		tabA()
		tabB()
		late := snapshot(&first)
		late.IdleExpiresAt = late.IdleExpiresAt.Add(15 * time.Minute)
		p.activity(&first, late)
		if rows, _ := p.snapshot(first.AccountID); len(rows) != 1 || !rows[0].LastActivityAt.Equal(now) || len(events) != 1 {
			t.Fatal("logging out one device removed another or let stale activity through", rows, events)
		}
		// The browser may tear down the socket before the POST is received.
		laptop()
		logout(&second)
		if rows, _ := p.snapshot(first.AccountID); len(rows) != 0 || len(events) != 2 || events[1].Action != "leave" {
			t.Fatal("explicit logout must not wait for the timer", rows, events)
		}
		login := join(&second)
		logout(&second)
		logout(&second)
		login()
		time.Sleep(teamReconnectGrace + time.Second)
		synctest.Wait()
		if len(events) != 4 || events[2].Action != "enter" || events[3].Action != "leave" {
			t.Fatal("stale cleanup or repeated logout generated extra transitions", events)
		}
		if rows, _ := p.snapshot(other.AccountID); len(rows) != 1 {
			t.Fatal("logout affected another account")
		}
		logout(&other)
		foreign()
		if len(p.members) != 0 || len(p.pending) != 0 {
			t.Fatal("presence still holds departed sessions")
		}
	})
}

func TestTeamPresenceLogoutPreservesOtherReconnectGrace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		claims := service.JWTClaims{AccountID: uuid.New(), UserID: uuid.New(), SessionID: "browser", Username: "Sol"}
		var events []teamPresenceEvent
		p := &teamPresence{
			members: make(map[teamMemberKey]*teamConnection),
			notify: func(message *ws.Message) bool {
				events = append(events, message.Data.(teamPresenceEvent))
				return true
			},
			save: func(repository.TeamPresenceSample) {},
		}
		join := func(id string) func() {
			claims.SessionID = id
			session := service.AuthSessionSnapshot{AccountID: claims.AccountID, Scope: claims.BrowserSessionRef().Scope, IdleTimeoutMinutes: 60, IdleExpiresAt: time.Now().Add(time.Hour)}
			return p.join(p.beginJoin(&claims), &claims, session)
		}
		leaveA, leaveB := join("A"), join("B")
		leaveA()
		b := claims.BrowserSessionRef()
		p.logout(&b)
		leaveB()
		time.Sleep(teamReconnectGrace - time.Second)
		leaveAgain := join("A")
		time.Sleep(teamReconnectGrace + time.Second)
		synctest.Wait()
		if len(events) != 1 || events[0].Action != "enter" {
			t.Fatal("a reconnect produced a false exit", events)
		}
		leaveAgain()
		time.Sleep(teamReconnectGrace + time.Second)
		synctest.Wait()
		if len(events) != 2 || events[1].Action != "leave" {
			t.Fatal("network disconnect did not expire", events)
		}
	})
}

func TestTeamPresenceConcurrentTenantsTabsAndRevocation(t *testing.T) {
	// The same five users have memberships in ten different accounts.
	// Each has two visible devices, three tabs on each, and a pending
	// reconnect that loses the race to logout.
	type counts struct{ enter, leave int }
	events := map[teamMemberKey]counts{}
	p := &teamPresence{
		members: make(map[teamMemberKey]*teamConnection),
		notify: func(message *ws.Message) bool {
			event := message.Data.(teamPresenceEvent)
			key := teamMemberKey{uuid.MustParse(message.AccountID), event.Member.UserID}
			n := events[key]
			switch event.Action {
			case "enter":
				n.enter++
			case "leave":
				n.leave++
			}
			events[key] = n
			return true
		},
		save: func(repository.TeamPresenceSample) {},
	}
	type browser struct {
		claims  service.JWTClaims
		session service.AuthSessionSnapshot
		exits   [3]func()
		pending *service.BrowserSessionRef
	}
	users := []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()}
	var browsers []*browser
	var work sync.WaitGroup
	start := time.Now()
	for range 10 {
		account := uuid.New()
		for _, user := range users {
			for range 2 {
				b := &browser{claims: service.JWTClaims{AccountID: account, UserID: user, SessionID: uuid.NewString()}}
				b.session = service.AuthSessionSnapshot{AccountID: account, Scope: b.claims.BrowserSessionRef().Scope, IdleTimeoutMinutes: 60, IdleExpiresAt: start.Add(time.Hour)}
				browsers = append(browsers, b)
				work.Go(func() {
					for i := range b.exits {
						b.exits[i] = p.join(p.beginJoin(&b.claims), &b.claims, b.session)
					}
					b.pending = p.beginJoin(&b.claims)
				})
			}
		}
	}
	work.Wait()
	if len(events) != 50 || len(p.members) != 50 {
		t.Fatalf("entrances=%d live=%d", len(events), len(p.members))
	}
	for _, b := range browsers {
		for _, exit := range b.exits {
			work.Go(exit)
		}
		work.Go(func() {
			ref := b.claims.BrowserSessionRef()
			p.logout(&ref)
			p.join(b.pending, &b.claims, b.session)()
		})
	}
	work.Wait()
	if len(events) != 50 || len(p.members) != 0 || len(p.pending) != 0 {
		t.Fatal("stale connections after logout")
	}
	for _, n := range events {
		if n.enter != 1 || n.leave != 1 {
			t.Fatal("each membership must enter and leave exactly once", n)
		}
	}
}
