package mcp

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestDotCompatibilityOptionalClientIDRequiresNonzeroUUID(t *testing.T) {
	id, err := parseDotCompatibilityClientID("")
	if err != nil || id != uuid.Nil {
		t.Fatal("unset client ID must preserve ordinary random registration")
	}
	want := uuid.MustParse("192e6a0a-0761-4187-8838-cce17d768798")
	if id, err := parseDotCompatibilityClientID(want.String()); err != nil || id != want {
		t.Fatal("valid recovery client ID was rejected")
	}
	for _, raw := range []string{"invalid", "192e6a0a-0761-4187-8838", uuid.Nil.String(), " " + want.String(), "urn:uuid:" + want.String(), "{" + want.String() + "}"} {
		if _, err := parseDotCompatibilityClientID(raw); err == nil {
			t.Fatal("malformed recovery client ID was accepted")
		}
	}
}

func TestDotCompatibilityStableClientRegistrationIsIsolatedAndRequiresFreshConsent(t *testing.T) {
	if os.Getenv("MCP_TEST_DATABASE_URL") == "" {
		t.Skip("requires MCP_TEST_DATABASE_URL pointing to disposable PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	h := newDotCompatibilityHarness(t, ctx, "https://qa.example.invalid", "synthetic-isolated-compatibility-setup-key")
	h.clientID = uuid.MustParse("192e6a0a-0761-4187-8838-cce17d768798")
	callback := "https://chatgpt.com/connector/oauth/stable-qa-fixture"
	client, err := h.registerClient(ctx, callback)
	if err != nil {
		t.Fatal("fixed client registration failed", err)
	}
	if client.ID != h.clientID || client.AccountID != h.account || client.ScopeType != "account" || client.Status != "active" ||
		client.OAuthRedirectURI != callback || !client.SendOnly || !client.AllowSend || !client.EventsEnabled || client.EventsAuthorizedPhone != "+12025550101" ||
		client.SenderDeviceID == nil || *client.SenderDeviceID != h.device || client.SenderEpochID == nil || *client.SenderEpochID != h.epoch {
		t.Fatal("fixed client did not receive the existing send-only event configuration")
	}
	repeated, err := h.registerClient(ctx, callback)
	if err != nil || repeated.ID != client.ID || repeated.EventsRevision != client.EventsRevision || repeated.SenderRevision != client.SenderRevision {
		t.Fatal("same-account same-callback registration was not idempotent", err)
	}
	var clients, sessions, codes, grants int
	var sentinel bool
	if err := h.db.QueryRow(ctx, `SELECT (SELECT count(*) FROM mcp_clients WHERE id=$1::uuid),
	 (SELECT count(*) FROM mcp_sessions WHERE client_id=$1::uuid),
	 (SELECT count(*) FROM mcp_oauth_codes WHERE client_id=$1::uuid),
	 (SELECT count(*) FROM mcp_event_session_grants WHERE client_id=$1::uuid),
	 (SELECT token_hash='oauth-only:'||$1::uuid::text FROM mcp_clients WHERE id=$1::uuid)`, h.clientID).
		Scan(&clients, &sessions, &codes, &grants, &sentinel); err != nil || clients != 1 || sessions != 0 || codes != 0 || grants != 0 || !sentinel {
		t.Fatal("recovery duplicated the client or restored an obsolete authorization", err)
	}
	if _, err := h.registerClient(ctx, "https://chatgpt.com/connector/oauth/other-qa-fixture"); err == nil {
		t.Fatal("fixed client callback takeover was accepted")
	}
	foreignAccount, foreignUser := uuid.New(), uuid.New()
	for _, statement := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO accounts(id,name) VALUES($1,'Other synthetic QA account')`, []any{foreignAccount}},
		{`INSERT INTO users(id,account_id,username,email,password_hash) VALUES($1,$2,$3,$4,'unused')`, []any{foreignUser, foreignAccount, foreignUser.String(), foreignUser.String() + "@example.invalid"}},
		{`INSERT INTO user_accounts(user_id,account_id,role) VALUES($1,$2,'admin'),($1,$3,'agent')`, []any{foreignUser, foreignAccount, h.account}},
	} {
		if _, err := h.db.Exec(ctx, statement.sql, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	foreign := &dotCompatibilityHarness{db: h.db, server: h.server, account: foreignAccount, user: foreignUser,
		device: h.device, epoch: h.epoch, clientID: h.clientID}
	if _, err := foreign.registerClient(ctx, callback); err == nil {
		t.Fatal("another account took over the fixed public client ID")
	}
	foreign.account = h.account
	if _, err := foreign.registerClient(ctx, callback); err == nil {
		t.Fatal("an agent configured an administrator's fixed QA client")
	}
	unchanged, err := h.server.repos.MCP.GetMessagingClient(ctx, h.account, h.clientID)
	if err != nil || unchanged.OAuthRedirectURI != callback || unchanged.AccountID != h.account || unchanged.EventsRevision != client.EventsRevision {
		t.Fatal("rejected takeover changed the original registration", err)
	}
}
