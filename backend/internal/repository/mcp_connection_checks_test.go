package repository

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

func TestMCPConnectionEvidence(t *testing.T) {
	now := time.Now()
	revision, older := int64(2), int64(1)
	expiry := now.Add(time.Hour)
	for _, tc := range []struct {
		state, legacy string
		change        func(*mcpConnectionEvidence)
		dates         bool
	}{
		{"active", "active", func(*mcpConnectionEvidence) {}, true},
		{"session_mismatch", "pending", func(e *mcpConnectionEvidence) { e.status = "session_mismatch" }, true},
		{"offline", "pending", func(e *mcpConnectionEvidence) { e.online = false }, true},
		{"expired", "pending", func(e *mcpConnectionEvidence) { e.expiresAt = &now }, true},
		{"permission", "pending", func(e *mcpConnectionEvidence) { e.permission = false }, false},
		{"unavailable", "pending", func(e *mcpConnectionEvidence) { e.lineIssue = "unavailable" }, false},
		{"incomplete", "pending", func(e *mcpConnectionEvidence) { e.lineIssue = "incomplete" }, false},
		{"replaced", "pending", func(e *mcpConnectionEvidence) { e.lineIssue = "replaced" }, false},
		{"retired", "pending", func(e *mcpConnectionEvidence) { e.lineIssue = "retired" }, false},
		{"missing", "pending", func(e *mcpConnectionEvidence) { e.revision = &older }, false},
		{"error", "error", func(e *mcpConnectionEvidence) { e.status = "error" }, true},
		{"missing", "pending", func(e *mcpConnectionEvidence) { e.authorized = false }, false},
		{"missing", "pending", func(e *mcpConnectionEvidence) { e.status = "closed" }, false},
		{"changed", "pending", func(e *mcpConnectionEvidence) { e.revision = &older; e.permission = false }, false},
	} {
		t.Run(tc.state, func(t *testing.T) {
			c := &domain.MCPClient{EventsEnabled: true, EventsRevision: revision}
			e := mcpConnectionEvidence{checkedAt: now, permission: true, revision: &revision,
				status: "active", authorized: true, online: true, expiresAt: &expiry, lastDeliveredAt: &now}
			tc.change(&e)
			e.apply(c)
			if c.EventsCheck == nil || c.EventsCheck.State != tc.state || c.EventsStatus != tc.legacy ||
				!c.EventsCheck.CheckedAt.Equal(now) || (c.EventsCheck.ExpiresAt != nil) != tc.dates ||
				(c.EventsCheck.LastDeliveredAt != nil) != (tc.dates && tc.state != "session_mismatch") {
				t.Fatalf("unexpected check %+v, legacy %q", c.EventsCheck, c.EventsStatus)
			}
		})
	}
}

func TestMCPMessagingConnectionChecks(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := eventTestLine(t, f)
	a, repo := line.actor, f.repos.MCP
	other := f.line(t, &line, "51900000009")
	foreign := f.line(t, nil, "51900000008")
	if _, err := repo.GetMessagingClientWithCheck(f.ctx, foreign.actor.Account, a.Client); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("connection check crossed the account boundary", err)
	}

	checkClient := func(want string, connected bool) *domain.MCPClient {
		t.Helper()
		clients, err := repo.ListMessagingClients(f.ctx, a.Account)
		if err != nil || len(clients) != 2 {
			t.Fatalf("clients=%d err=%v", len(clients), err)
		}
		var result *domain.MCPClient
		for _, c := range clients {
			if c.AccountID != a.Account || c.ChatGPTConnected == nil {
				t.Fatal("unexpected account or missing connection evidence")
			}
			switch c.ID {
			case a.Client:
				if c.DotConnectionRef == "" || c.DotConnectionRef != domain.DotConnectionRef(a.Account, a.Client) {
					t.Fatal("the dashboard must match the authorized plugin reference")
				}
				if *c.ChatGPTConnected != connected || c.EventsCheck == nil || c.EventsCheck.CheckedAt.IsZero() || c.EventsCheck.State != want {
					t.Fatalf("expected %s, connected %v, got %+v, connected %v", want, connected, c.EventsCheck, *c.ChatGPTConnected)
				}
				result = c
			case other.actor.Client:
				if !*c.ChatGPTConnected || c.EventsCheck != nil || c.EventsStatus != "disabled" || c.DotConnectionRef != "" {
					t.Fatal("read-only client should not inherit another client's subscription")
				}
			default:
				t.Fatal("unexpected client")
			}
		}
		if result == nil {
			t.Fatal("missing client")
		}
		detail, err := repo.GetMessagingClientWithCheck(f.ctx, a.Account, a.Client)
		if err != nil || detail.EventsCheck == nil || detail.EventsCheck.State != want || detail.EventsStatus != result.EventsStatus || detail.DotConnectionRef != result.DotConnectionRef ||
			(detail.EventsCheck.LastDeliveredAt != nil) != (result.EventsCheck.LastDeliveredAt != nil) {
			t.Fatal("connection detail disagrees with the dashboard", err)
		}
		raw, err := json.Marshal(clients)
		if err != nil {
			t.Fatal(err)
		}
		for _, forbidden := range []string{"receiver.example.invalid", "encrypted-synthetic-secret", "sub-dashboard", "sensitive-error", a.Session.String(), foreign.actor.Client.String()} {
			if strings.Contains(string(raw), forbidden) {
				t.Fatal("connection list disclosed internal details")
			}
		}
		return result
	}
	checkSession := func(id uuid.UUID, status string, subscribed bool) {
		t.Helper()
		sessions, err := repo.ListMessagingSessions(f.ctx, a.Account)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, s := range sessions {
			if s.ClientID == foreign.actor.Client || (s.DotSubscription && s.ID != a.Session) {
				t.Fatal("session crossed account or subscription boundary")
			}
			if s.ID == id {
				if found || s.ExpiresAt == nil || s.Status != status || s.DotSubscription != subscribed {
					t.Fatalf("unexpected session status %s, subscribed=%v", s.Status, s.DotSubscription)
				}
				found = true
			}
		}
		if !found {
			t.Fatal("session missing")
		}
	}
	checkClient("missing", true)
	checkSession(a.Session, "active", false)
	sub := eventTestSubscribe(t, f, line, "sub-dashboard")
	first := checkClient("active", true).EventsCheck
	if first.ExpiresAt == nil || first.LastDeliveredAt != nil {
		t.Fatal("incorrect initial dates")
	}
	checkSession(a.Session, "active", true)
	eventTestMessage(t, f, line, "51900000001", true, nil)
	jobs, err := repo.ClaimMCPEventDeliveries(f.ctx, 1)
	if err != nil || len(jobs) != 1 {
		t.Fatalf("deliveries=%d err=%v", len(jobs), err)
	}
	if err = repo.FinishMCPEventDelivery(f.ctx, jobs[0].ID, jobs[0].LeaseID, "delivered", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if checkClient("active", true).EventsCheck.LastDeliveredAt == nil {
		t.Fatal("verified delivery missing")
	}

	f.exec(t, `UPDATE devices SET status='disconnected' WHERE id=$1`, line.device)
	checkClient("offline", true)
	checkSession(a.Session, "active", true)
	f.exec(t, `UPDATE devices SET status='connected' WHERE id=$1`, line.device)
	f.exec(t, `UPDATE mcp_event_subscriptions SET expires_at=NOW()-interval '1 minute' WHERE id=$1`, sub.ID)
	checkClient("expired", true)
	checkSession(a.Session, "active", false)
	f.exec(t, `UPDATE mcp_event_subscriptions SET expires_at=NOW()+interval '1 hour',status='error',last_error='sensitive-error' WHERE id=$1`, sub.ID)
	checkClient("error", true)
	checkSession(a.Session, "active", false)
	f.exec(t, `UPDATE mcp_event_subscriptions SET status='active',last_error='' WHERE id=$1`, sub.ID)
	f.exec(t, `UPDATE mcp_event_session_grants SET revoked_at=NOW() WHERE session_id=$1`, a.Session)
	checkClient("permission", true)
	checkSession(a.Session, "active", false)
	f.exec(t, `UPDATE mcp_event_session_grants SET revoked_at=NULL WHERE session_id=$1`, a.Session)
	f.exec(t, `UPDATE mcp_sessions SET expires_at=NOW()-interval '1 minute' WHERE id=$1`, a.Session)
	checkClient("permission", false)
	checkSession(a.Session, "expired", false)
	f.exec(t, `UPDATE mcp_sessions SET expires_at=NOW()+interval '1 hour' WHERE id=$1`, a.Session)

	// A stored session with no current membership is still closable by this account's admin.
	inactive := uuid.New()
	f.exec(t, `INSERT INTO mcp_sessions(id,client_id,user_id,session_key_hash,scope,expires_at)
		VALUES($1,$2,$3,gen_random_uuid()::text,'mcp:send',NOW()+interval '1 hour')`, inactive, a.Client, foreign.actor.User)
	checkSession(inactive, "inactive", false)
	if err = repo.CloseMessagingSession(f.ctx, a.Account, a.User, inactive); err != nil {
		t.Fatal(err)
	}
	checkSession(inactive, "closed", false)
	checkSession(a.Session, "active", true)

	// A second valid grant cannot stand in for the subscribed session. Reusing
	// the callback ID with the new session must not transfer delivery evidence.
	next := line
	next.actor.Session = uuid.New()
	f.exec(t, `INSERT INTO mcp_sessions(id,client_id,user_id,session_key_hash,scope,expires_at)
		VALUES($1,$2,$3,gen_random_uuid()::text,'mcp:send',NOW()+interval '1 hour')`, next.actor.Session, a.Client, a.User)
	checkClient("active", true) // Base OAuth without events cannot displace Dot.
	f.exec(t, `INSERT INTO mcp_event_session_grants(session_id,account_id,client_id,user_id,events_revision,device_id,epoch_id,include_sender_identity,include_member_services)
		SELECT $1,account_id,client_id,user_id,events_revision,device_id,epoch_id,true,true FROM mcp_event_session_grants WHERE session_id=$2`,
		next.actor.Session, a.Session)
	mismatch := checkClient("session_mismatch", true)
	if mismatch.EventsStatus != "pending" || mismatch.EventsCheck.ExpiresAt == nil || mismatch.EventsCheck.LastDeliveredAt != nil {
		t.Fatal("a previous delivery made the new session appear ready")
	}
	checkSession(a.Session, "active", true)
	checkSession(next.actor.Session, "active", false)
	f.exec(t, `UPDATE mcp_sessions SET expires_at=NOW()-interval '1 minute' WHERE id=$1`, next.actor.Session)
	checkClient("active", true)
	f.exec(t, `UPDATE mcp_sessions SET expires_at=NOW()+interval '1 hour' WHERE id=$1`, next.actor.Session)
	f.exec(t, `UPDATE mcp_event_session_grants SET revoked_at=NOW() WHERE session_id=$1`, next.actor.Session)
	checkClient("active", true)
	f.exec(t, `UPDATE mcp_event_session_grants SET revoked_at=NULL WHERE session_id=$1`, next.actor.Session)
	checkClient("session_mismatch", true)
	f.exec(t, `UPDATE mcp_event_session_grants SET revoked_at=NOW() WHERE session_id=$1`, a.Session)
	checkClient("missing", true)
	checkSession(a.Session, "active", false)
	eventTestSubscribe(t, f, next, sub.ID)
	if checkClient("active", true).EventsCheck.LastDeliveredAt != nil {
		t.Fatal("new session inherited the preceding session's delivery")
	}

	// The oldest active session belongs to Dot. Neither it nor the other two
	// live sessions should be displaced by a full page of newer closed entries.
	f.exec(t, `UPDATE mcp_sessions SET last_seen_at=NOW()-interval '1 day' WHERE id=$1`, next.actor.Session)
	f.exec(t, `INSERT INTO mcp_sessions(client_id,user_id,session_key_hash,scope,status,expires_at,last_seen_at)
		SELECT $1,$2,gen_random_uuid()::text,'mcp:send','closed',NOW()+interval '1 hour',NOW()+interval '1 minute'
		FROM generate_series(1,201)`, a.Client, a.User)
	sessions, err := repo.ListMessagingSessions(f.ctx, a.Account)
	if err != nil || len(sessions) != 200 {
		t.Fatalf("sessions=%d err=%v", len(sessions), err)
	}
	if sessions[0].ID != next.actor.Session || !sessions[0].DotSubscription {
		t.Fatal("subscription displaced by newer sessions")
	}
	for i, s := range sessions {
		if (s.Status == "active") != (i < 3) || (s.Status == "closed") != (i >= 3) || s.DotSubscription != (i == 0) {
			t.Fatal("effective grants must appear before closed sessions")
		}
	}
	// If even the active grants overflow the page, the first connection stays
	// subscribed and the other client's summary is still independently valid.
	f.exec(t, `INSERT INTO mcp_sessions(client_id,user_id,session_key_hash,scope,expires_at,last_seen_at)
		SELECT $1,$2,gen_random_uuid()::text,'mcp:send',NOW()+interval '1 hour',NOW()+interval '1 minute'
		FROM generate_series(1,201)`, a.Client, a.User)
	sessions, err = repo.ListMessagingSessions(f.ctx, a.Account)
	if err != nil || len(sessions) != 200 || sessions[0].ID != next.actor.Session {
		t.Fatalf("active overflow sessions=%d err=%v", len(sessions), err)
	}
	for i, s := range sessions {
		if s.ClientID != a.Client || s.Status != "active" || s.DotSubscription != (i == 0) {
			t.Fatal("unexpected grant in active overflow page")
		}
	}
	checkClient("active", true)
	phone := "+51900000007"
	if err = repo.ChangeMessagingClient(f.ctx, a.Account, a.User, a.Client, "", "", nil, MCPClientSettings{EventsAuthorizedPhone: &phone}); err != nil {
		t.Fatal(err)
	}
	stale := checkClient("changed", true).EventsCheck
	if stale.ExpiresAt != nil || stale.LastDeliveredAt != nil {
		t.Fatal("stale subscription details disclosed")
	}
	f.exec(t, `UPDATE whatsapp_device_owner_epochs SET ended_at=NOW() WHERE id=$1`, line.epoch)
	checkClient("unavailable", true)
}

func TestMCPMessagingConnectionGrantOrder(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := eventTestLine(t, f)
	a, repo := line.actor, f.repos.MCP
	client, err := repo.GetMessagingClient(f.ctx, a.Account, a.Client)
	if err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		c, err := repo.GetMessagingClientWithCheck(f.ctx, a.Account, a.Client)
		if err != nil || c.EventsCheck == nil || c.EventsCheck.State != want {
			t.Fatalf("expected connection state %s, err=%v", want, err)
		}
	}

	// This code was approved before the subscription existed but exchanged
	// after a newer consent. Its session must not make the current owner stale.
	code := &domain.MCPOAuthCode{ID: uuid.New(), CodeHash: uuid.NewString(), ClientID: a.Client, UserID: a.User,
		RedirectURI: client.OAuthRedirectURI, CodeChallenge: uuid.NewString(), Resource: "https://example.invalid/mcp",
		Scope: "mcp:send", ExpiresAt: time.Now().Add(time.Minute)}
	if err = repo.CreateMessagingCode(f.ctx, code, uuid.NewString(), client.SenderRevision, client.EventsRevision); err != nil {
		t.Fatal(err)
	}
	owner, pair := phoneEventSession(t, f, line, client, false)
	sub := eventTestSubscribe(t, f, owner, "sub-grant-order")
	delayed, err := repo.ExchangeMessagingTokens(f.ctx, MCPTokenExchange{ClientID: a.Client, CodeHash: code.CodeHash,
		Resource: code.Resource, Challenge: code.CodeChallenge, RedirectURI: code.RedirectURI, AccessHash: uuid.NewString(),
		NextRefreshHash: uuid.NewString(), AccessUntil: time.Now().Add(time.Hour), RefreshUntil: time.Now().Add(2 * time.Hour)})
	if err != nil || !delayed.EventsAuthorized || delayed.SessionID == owner.actor.Session {
		t.Fatal("expected the delayed grant on a separate session", err)
	}
	check("active")

	other := line
	other.actor.User = uuid.New()
	f.exec(t, `INSERT INTO users(id,account_id,username,email,password_hash) VALUES($1,$2,$3,$4,'unused')`,
		other.actor.User, a.Account, other.actor.User.String(), other.actor.User.String()+"@example.invalid")
	f.exec(t, `INSERT INTO user_accounts(user_id,account_id,role) VALUES($1,$2,'admin')`, other.actor.User, a.Account)
	phoneEventSession(t, f, other, client, false)
	check("active")

	// The older authorization predates member profiles. A code with no
	// explicit subscription transfer cannot silently expand the destination.
	f.exec(t, `UPDATE mcp_event_session_grants SET include_member_services=false WHERE session_id=$1`, owner.actor.Session)
	next, _ := phoneEventSession(t, f, line, client, false)
	check("session_mismatch")
	pair.CodeHash, pair.RefreshHash = "", pair.NextRefreshHash
	pair.NextRefreshHash, pair.AccessHash = uuid.NewString(), uuid.NewString()
	refreshed, err := repo.ExchangeMessagingTokens(f.ctx, pair)
	if err != nil || refreshed.SessionID != owner.actor.Session {
		t.Fatal("refresh changed the owner", err)
	}
	check("session_mismatch")
	eventTestSubscribe(t, f, next, sub.ID)
	check("active")
}
