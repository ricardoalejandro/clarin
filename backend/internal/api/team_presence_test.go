package api

import (
	"encoding/json"
	"net/http/httptest"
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
			return service.AuthSessionSnapshot{AccountID: viewer.AccountID, IdleExpiresAt: last.Add(time.Hour), IdleTimeoutMinutes: 60}
		}
		start := time.Now()
		first := p.join(viewer, interaction(start))
		second := p.join(viewer, interaction(start))
		first()
		if len(events) != 1 || events[0].Action != "enter" || events[0].Member.Name != "Ana" || len(samples) != 1 || !samples[0].Active {
			t.Fatal("duplicate tab entry or false disconnect", events, samples)
		}
		if others, _ := p.snapshot(uuid.New()); len(others) > 0 {
			t.Fatal("foreign user leaked")
		}
		second()
		time.Sleep(teamReconnectGrace - time.Second)
		third := p.join(viewer, interaction(start))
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
		if len(events) != 2 {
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
		hidden := service.AuthSessionSnapshot{AccountID: viewer.AccountID, IdleExpiresAt: time.Now().Add(time.Hour), IdleTimeoutMinutes: 60, Incognito: true}
		exit := p.join(viewer, hidden)
		p.activity(viewer, hidden)
		exit()
		if rows, _ := p.snapshot(viewer.AccountID); len(rows) != 0 || count != 0 {
			t.Fatal("incognito session disclosed")
		}
		visible := hidden
		visible.Incognito = false
		visible.IdleExpiresAt = visible.IdleExpiresAt.Add(-time.Hour / 2)
		leave := p.join(viewer, visible)
		p.activity(viewer, hidden)
		viewer.Incognito = true
		hidden.Incognito = false
		p.activity(viewer, hidden)
		p.join(viewer, hidden)()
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
