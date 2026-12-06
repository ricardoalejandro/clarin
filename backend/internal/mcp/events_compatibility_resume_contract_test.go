package mcp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
)

func TestDotCompatibilityResumeConfigurationIsExplicitAndSynthetic(t *testing.T) {
	id := uuid.New()
	name := "clarin_dot_compat_" + strings.Repeat("a0", 16)
	callback := "https://chatgpt.com/connector/oauth/resume-fixture"
	if got, err := parseDotCompatibilityResume("", id, ""); err != nil || got.database != "" {
		t.Fatal("ordinary fresh QA mode changed")
	}
	if got, err := parseDotCompatibilityResume(name, id, callback); err != nil || got.database != name || got.clientID != id || got.callback != callback {
		t.Fatal("explicit synthetic recovery was rejected")
	}
	for _, candidate := range []struct {
		name, callback string
		id             uuid.UUID
	}{
		{"", callback, id}, {name, "", id}, {name, callback, uuid.Nil},
		{"postgres", callback, id}, {name + ";DROP DATABASE postgres", callback, id},
		{strings.ToUpper(name), callback, id}, {name + "0", callback, id},
		{name[:len(name)-1], callback, id}, {strings.Replace(name, "a0", "g0", 1), callback, id},
		{name, "https://example.invalid/connector/oauth/resume", id},
	} {
		if _, err := parseDotCompatibilityResume(candidate.name, candidate.id, candidate.callback); !errors.Is(err, errDotCompatibilityResume) {
			t.Fatal("recovery accepted an ambiguous or non-synthetic configuration")
		}
	}
}

func TestDotCompatibilityResumeCallbackRequiresPrivateRegularFile(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("private QA callback recovery requires Linux file metadata")
	}
	const callback = "https://chatgpt.com/connector/oauth/resume-fixture"
	dir := t.TempDir()
	path := filepath.Join(dir, "callback.txt")
	if err := os.WriteFile(path, []byte(callback+"\n"), 0600); err != nil {
		t.Fatal("could not prepare a private synthetic callback")
	}
	if value, err := readDotCompatibilityResumeCallback(path); err != nil || value != callback {
		t.Fatal("private synthetic callback was rejected")
	}
	rejected := func(candidate string) {
		t.Helper()
		if _, err := readDotCompatibilityResumeCallback(candidate); !errors.Is(err, errDotCompatibilityResume) {
			t.Fatal("unsafe callback source was accepted")
		}
	}
	rejected("callback.txt")
	rejected(dir)
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	rejected(path)
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	symlink := filepath.Join(dir, "callback-link.txt")
	if err := os.Symlink(path, symlink); err != nil {
		t.Fatal(err)
	}
	rejected(symlink)
	hardlink := filepath.Join(dir, "callback-hardlink.txt")
	if err := os.Link(path, hardlink); err != nil {
		t.Fatal(err)
	}
	rejected(path)
	if err := os.Remove(hardlink); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("x", 8193)), 0600); err != nil {
		t.Fatal(err)
	}
	rejected(path)
	if err := os.WriteFile(path, []byte("https://example.invalid/wrong"), 0600); err != nil {
		t.Fatal(err)
	}
	rejected(path)
	if err := os.WriteFile(path, []byte(callback), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	rejected(path)
}

func TestDotCompatibilityResumePreservesExistingOAuthAndRejectsChangedActors(t *testing.T) {
	if os.Getenv("MCP_TEST_DATABASE_URL") == "" {
		t.Skip("requires MCP_TEST_DATABASE_URL pointing to disposable PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	const origin, setupKey = "https://qa.example.invalid", "synthetic-isolated-compatibility-setup-key"
	h := newDotCompatibilityHarness(t, ctx, origin, setupKey)
	h.clientID = uuid.New()
	const callback = "https://chatgpt.com/connector/oauth/resume-fixture"
	client, err := h.registerClient(ctx, callback)
	if err != nil {
		t.Fatal("could not register synthetic fixture client")
	}
	var name string
	if err := h.db.QueryRow(ctx, `SELECT current_database()`).Scan(&name); err != nil {
		t.Fatal("could not identify the isolated fixture database")
	}
	resume, err := parseDotCompatibilityResume(name, h.clientID, callback)
	if err != nil {
		t.Fatal(err)
	}
	session := uuid.New()
	access := "clarin_mcp_at_" + uuid.NewString()
	for _, statement := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO mcp_sessions(id,client_id,user_id,session_key_hash,scope,expires_at) VALUES($1::uuid,$2::uuid,$3::uuid,$1::uuid::text,'mcp:send',NOW()+INTERVAL '1 hour')`, []any{session, client.ID, h.user}},
		{`INSERT INTO mcp_event_session_grants(session_id,account_id,client_id,user_id,events_revision,device_id,epoch_id) SELECT $1::uuid,account_id,id,$2::uuid,events_revision,sender_device_id,sender_epoch_id FROM mcp_clients WHERE id=$3::uuid`, []any{session, h.user, client.ID}},
		{`INSERT INTO mcp_oauth_tokens(token_hash,client_id,session_id,resource,scope,expires_at) VALUES($1,$2,$3,$4,'mcp:send',NOW()+INTERVAL '1 hour')`, []any{hashKey(access), client.ID, session, mcpResourceURI}},
		{`INSERT INTO mcp_oauth_refresh_tokens(token_hash,client_id,session_id,resource,scope,expires_at) VALUES($1,$2,$3,$4,'mcp:send',NOW()+INTERVAL '1 hour')`, []any{hashKey("synthetic-existing-refresh"), client.ID, session, mcpResourceURI}},
	} {
		if _, err := h.db.Exec(ctx, statement.query, statement.args...); err != nil {
			t.Fatal("could not prepare existing synthetic authorization")
		}
	}
	snapshot := func() string {
		t.Helper()
		var value string
		if err := h.db.QueryRow(ctx, `SELECT jsonb_build_object(
		 'client',(SELECT jsonb_agg(to_jsonb(r) ORDER BY r.id) FROM mcp_clients r),
		 'sessions',(SELECT jsonb_agg(to_jsonb(r) ORDER BY r.id) FROM mcp_sessions r),
		 'codes',(SELECT jsonb_agg(to_jsonb(r) ORDER BY r.id) FROM mcp_oauth_codes r),
		 'access',(SELECT jsonb_agg(to_jsonb(r) ORDER BY r.id) FROM mcp_oauth_tokens r),
		 'refresh',(SELECT jsonb_agg(to_jsonb(r) ORDER BY r.id) FROM mcp_oauth_refresh_tokens r),
		 'grants',(SELECT jsonb_agg(to_jsonb(r) ORDER BY r.session_id) FROM mcp_event_session_grants r),
		 'audit',(SELECT jsonb_agg(to_jsonb(r) ORDER BY r.id) FROM mcp_audit_events r))::text`).Scan(&value); err != nil {
			t.Fatal("could not compare authorization snapshots")
		}
		return value
	}
	before := snapshot()
	t.Run("same database and authorization survive recovery shutdown", func(t *testing.T) {
		restored, err := resumeDotCompatibilityHarness(t, ctx, origin, setupKey, resume)
		if err != nil {
			t.Fatal("could not recover synthetic QA authorization")
		}
		if restored.account != h.account || restored.user != h.user || restored.device != h.device || restored.epoch != h.epoch ||
			restored.chat != h.chat || restored.outsiderChat != h.outsiderChat || restored.client.ID != client.ID ||
			restored.client.EventsRevision != client.EventsRevision || restored.server.jwtSecret != h.server.jwtSecret ||
			restored.state.Phase != "awaiting_dot_subscription" || len(restored.blobs) != 0 || len(restored.replies) != 0 {
			t.Fatal("QA recovery changed identity, secrets, configuration or fixture progress")
		}
		if snapshot() != before {
			t.Fatal("QA recovery changed existing OAuth data or issued additional authority")
		}
	})
	if snapshot() != before {
		t.Fatal("closing QA recovery dropped the existing database or changed authorization")
	}
	grant, err := h.server.repos.MCP.AuthenticateMessagingToken(ctx, hashKey(access), mcpResourceURI)
	if err != nil || grant.SessionID != session || grant.ClientID != client.ID || grant.Scope != "mcp:send" {
		t.Fatal("existing bearer token was lost during recovery")
	}
	actor := repository.MCPChatActor{Account: h.account, Client: client.ID, User: h.user, Session: session}
	if authorized, err := h.server.repos.MCP.HasMCPEventGrant(ctx, actor); err != nil || !authorized {
		t.Fatal("existing event consent was lost during recovery")
	}
	for _, candidate := range []dotCompatibilityResume{
		{database: name, clientID: uuid.New(), callback: callback},
		{database: name, clientID: client.ID, callback: "https://chatgpt.com/connector/oauth/another-fixture"},
		{database: "clarin_dot_compat_" + strings.Repeat("0", 32), clientID: client.ID, callback: callback},
	} {
		before := snapshot()
		if _, err := loadDotCompatibilityResume(ctx, h.db, candidate); !errors.Is(err, errDotCompatibilityResume) {
			t.Fatal("recovery accepted another database, client or callback")
		}
		if snapshot() != before {
			t.Fatal("rejected recovery mutated authorization")
		}
	}
	for _, mutation := range []struct {
		change, restore string
		args            []any
	}{
		{`UPDATE accounts SET name='A real account' WHERE id=$1`, `UPDATE accounts SET name='MCP Events QA ficticia' WHERE id=$1`, []any{h.account}},
		{`UPDATE users SET email='another@example.invalid' WHERE id=$1`, `UPDATE users SET email='dot-fixture@example.invalid' WHERE id=$1`, []any{h.user}},
		{`UPDATE whatsapp_conversation_owners SET own_pn='12025550199@s.whatsapp.net' WHERE account_id=$1`, `UPDATE whatsapp_conversation_owners SET own_pn='12025550100@s.whatsapp.net' WHERE account_id=$1`, []any{h.account}},
	} {
		if _, err := h.db.Exec(ctx, mutation.change, mutation.args...); err != nil {
			t.Fatal("could not prepare a changed synthetic identity")
		}
		if _, err := loadDotCompatibilityResume(ctx, h.db, resume); !errors.Is(err, errDotCompatibilityResume) {
			t.Fatal("recovery accepted a changed synthetic identity")
		}
		if _, err := h.db.Exec(ctx, mutation.restore, mutation.args...); err != nil {
			t.Fatal("could not restore synthetic identity")
		}
	}
	foreignAccount := uuid.New()
	if _, err := h.db.Exec(ctx, `INSERT INTO accounts(id,name) VALUES($1,'Another synthetic account')`, foreignAccount); err != nil {
		t.Fatal("could not prepare a foreign synthetic account")
	}
	if _, err := loadDotCompatibilityResume(ctx, h.db, resume); !errors.Is(err, errDotCompatibilityResume) {
		t.Fatal("recovery accepted a database containing another account")
	}
	if _, err := h.db.Exec(ctx, `DELETE FROM accounts WHERE id=$1`, foreignAccount); err != nil {
		t.Fatal("could not remove the foreign synthetic fixture")
	}
	if _, err := h.db.Exec(ctx, `INSERT INTO mcp_event_subscriptions(id,account_id,client_id,user_id,session_id,events_revision,event_name,callback_url,secret_ciphertext,expires_at)
	 VALUES('resume-fixture-subscription',$1,$2,$3,$4,$5,'whatsapp.assistant.message.received','https://receiver.example.invalid/callback','previous-QA-master-ciphertext',NOW()+INTERVAL '1 hour')`, h.account, client.ID, h.user, session, client.EventsRevision); err != nil {
		t.Fatal("could not prepare a previous encrypted subscription")
	}
	if _, err := loadDotCompatibilityResume(ctx, h.db, resume); !errors.Is(err, errDotCompatibilityResumeContent) {
		t.Fatal("recovery silently discarded a previous encrypted subscription")
	}
	if _, err := h.db.Exec(ctx, `DELETE FROM mcp_event_subscriptions WHERE id='resume-fixture-subscription' AND account_id=$1`, h.account); err != nil {
		t.Fatal("could not remove the encrypted subscription fixture")
	}
	if _, err := h.db.Exec(ctx, `INSERT INTO messages(account_id,device_id,chat_id,message_id,body,timestamp) VALUES($1,$2,$3,$4,'already emitted fixture',NOW())`, h.account, h.device, h.chat, uuid.NewString()); err != nil {
		t.Fatal("could not prepare a previously emitted fixture")
	}
	if _, err := loadDotCompatibilityResume(ctx, h.db, resume); !errors.Is(err, errDotCompatibilityResumeContent) {
		t.Fatal("recovery silently discarded previously emitted fixture state")
	}
}
