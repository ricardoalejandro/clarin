package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

type contactArgs = map[string]any

func TestContactToolSchemas(t *testing.T) {
	defs := contactDefinitions()
	if len(defs)+len(contactGoogleTools()) != 12 {
		t.Fatal("unexpected contact tool count")
	}
	for _, d := range defs {
		if !domain.ValidMCPContactTool(d.tool.Name) {
			t.Fatal("unknown permission", d.tool.Name)
		}
		if d.schema.Validate(contactArgs{"account_id": uuid.NewString()}) == nil {
			t.Fatal("account override accepted")
		}
		if d.tool.Name == "lookup_contacts" {
			for _, values := range []any{[]any{}, []any{contactArgs{"account_id": "override"}}, []any{contactArgs{"phone": float64(555)}}, make([]any, 101)} {
				if d.schema.Validate(contactArgs{"identities": values}) == nil {
					t.Fatal("invalid batch")
				}
			}
		}
		if d.tool.Name == "create_contact" {
			if d.schema.Validate(contactArgs{"name": "QA", "idempotency_key": "create:1"}) != nil {
				t.Fatal("valid key denied")
			}
			for _, bad := range []contactArgs{{"name": "QA"}, {"phone": "555", "idempotency_key": "key", "account_id": uuid.NewString()}, {"idempotency_key": "ok", "age": 1.5}, {"idempotency_key": "ok", "tag_ids": []any{"bad"}}} {
				if d.schema.Validate(bad) == nil {
					t.Fatal("invalid input")
				}
			}
		}
	}
}

func TestMCPContactsFlow(t *testing.T) {
	t.Run("messaging", func(t *testing.T) { exerciseContactsFlow(t, false) })
	t.Run("contacts_only", func(t *testing.T) { exerciseContactsFlow(t, true) })
}

func exerciseContactsFlow(t *testing.T, isolated bool) {
	if os.Getenv("MCP_TEST_DATABASE_URL") == "" {
		t.Skip("disposable PostgreSQL required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	h := newDotCompatibilityHarness(t, ctx, "https://qa.example.invalid", "contacts-http-test")
	repo := h.server.repos.MCP
	scope := mcpOAuthScope
	if isolated {
		scope = mcpOAuthContactScope
	}
	var clients []uuid.UUID
	grant := func(permissions []string) string {
		t.Helper()
		callback := "https://chatgpt.com/connector/oauth/contact-flow-" + uuid.NewString()
		client, err := repo.CreateMessagingClient(ctx, h.account, h.user, "Synthetic "+uuid.NewString(), callback, nil, repository.MCPClientSettings{ContactsOnly: isolated, ContactTools: &permissions})
		if err != nil {
			t.Fatal(err)
		}
		code := domain.MCPOAuthCode{ID: uuid.New(), CodeHash: hashKey(uuid.NewString()), ClientID: client.ID, UserID: h.user, CodeChallenge: pkceChallenge(strings.Repeat("k", 64)), RedirectURI: callback, Resource: mcpResourceURI, Scope: scope, ExpiresAt: time.Now().Add(time.Minute), ContactRevision: &client.ContactRevision}
		if err = repo.CreateMessagingCode(ctx, &code, hashKey(uuid.NewString()), client.SenderRevision); err != nil {
			t.Fatal(err)
		}
		access := "clarin_mcp_at_" + uuid.NewString()
		_, err = repo.ExchangeMessagingTokens(ctx, repository.MCPTokenExchange{ClientID: client.ID, Resource: code.Resource, CodeHash: code.CodeHash, Challenge: code.CodeChallenge, RedirectURI: callback, AccessHash: hashKey(access), NextRefreshHash: hashKey(uuid.NewString()), AccessUntil: time.Now().Add(time.Hour), RefreshUntil: time.Now().Add(24 * time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		clients = append(clients, client.ID)
		return access
	}
	var names []string
	for _, d := range contactDefinitions() {
		names = append(names, d.tool.Name)
	}
	names = append(names, "get_contact_google_sync", "sync_contact_google")
	slices.Sort(names)
	access, partial := grant(names), grant([]string{"create_contact"})
	reader := grant([]string{"get_contact", "search_contacts"})
	handler := h.server.routes()
	invoke := func(token, name string, args contactArgs) (contactArgs, error) {
		b, e := json.Marshal(contactArgs{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": contactArgs{"name": name, "arguments": args}})
		if e != nil {
			return nil, e
		}
		req := httptest.NewRequest(http.MethodPost, mcpResourceURI, bytes.NewReader(b)).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("MCP-Protocol-Version", "2025-06-18")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		var got struct {
			Result struct {
				IsError           bool
				StructuredContent contactArgs
				Content           []struct{ Text string }
			}
			Error json.RawMessage
		}
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &got) != nil || len(got.Error) > 0 || got.Result.IsError || got.Result.StructuredContent == nil {
			return nil, fmt.Errorf("tool %s, HTTP %d, result %v", name, rec.Code, got.Result.Content)
		}
		return got.Result.StructuredContent, nil
	}
	call := func(name string, args contactArgs, status string) contactArgs {
		t.Helper()
		out, e := invoke(access, name, args)
		if e != nil {
			t.Fatal(e)
		}
		if status != "" && out["status"] != status {
			t.Fatalf("%s status=%v want=%s", name, out["status"], status)
		}
		return out
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := h.db.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	verify := func(q string, args ...any) {
		t.Helper()
		var ok bool
		if err := h.db.QueryRow(ctx, q, args...).Scan(&ok); err != nil || !ok {
			t.Fatalf("invariant failed %s: %v", q, err)
		}
	}
	foreign, otherTag, otherPerson := uuid.New(), uuid.New(), uuid.New()
	exec("INSERT INTO accounts(id,name) VALUES($1,'Synthetic B')", foreign)
	exec("INSERT INTO contacts(id,account_id,name,jid) VALUES($1,$2,'Not visible','synthetic@test.invalid')", otherPerson, foreign)
	exec("INSERT INTO tags(id,account_id,name,color) VALUES($1,$2,'Other','#ffffff')", otherTag, foreign)
	tag := call("create_contact_tag", contactArgs{"name": "Invitación", "idempotency_key": "tag1"}, "created")["tag_id"]
	call("create_contact_tag", contactArgs{"name": "Invitación", "idempotency_key": "tag2"}, "unchanged")
	if len(call("list_contact_tags", contactArgs{"query": "invi"}, "")["tags"].([]any)) != 1 {
		t.Fatal("tag scope")
	}
	pipeline, stage, event := uuid.New(), uuid.New(), uuid.New()
	exec("INSERT INTO event_pipelines(id,account_id,name) VALUES($1,$2,'Invitados')", pipeline, h.account)
	exec("INSERT INTO event_pipeline_stages(id,pipeline_id,name,color,position) VALUES($1,$2,'Invitados','#123456',0)", stage, pipeline)
	exec("INSERT INTO events(id,account_id,name,status,pipeline_id) VALUES($1,$2,'Demo','active',$3)", event, h.account, pipeline)
	exec("INSERT INTO event_tags(event_id,tag_id) VALUES($1,$2)", event, tag)
	args := contactArgs{"phone": "+51 900 111 233", "email": "case@example.invalid", "name": "Mónica", "whatsapp_username": "@monica.demo", "source": "origin1", "external_id": "ref1", "source_version": "v1", "idempotency_key": "create1", "tag_ids": []any{tag}}
	invalid := maps.Clone(args)
	invalid["tag_ids"] = []any{otherTag}
	if _, e := invoke(access, "create_contact", invalid); e == nil {
		t.Fatal("foreign tag accepted")
	}
	if _, e := invoke(partial, "create_contact", args); e == nil {
		t.Fatal("missing tag permission")
	}
	args["dry_run"] = true
	call("create_contact", args, "would_create")
	verify("SELECT NOT EXISTS(SELECT FROM contacts WHERE account_id=$1 AND name='Mónica') AND NOT EXISTS(SELECT FROM contact_external_refs WHERE account_id=$1)", h.account)
	delete(args, "dry_run")
	result := call("create_contact", args, "created")
	id := result["contact_id"].(string)
	args["dry_run"] = false
	if call("create_contact", args, "created")["replayed"] != true {
		t.Fatal("missing receipt")
	}
	verify("SELECT count(*)=1 FROM event_participants WHERE event_id=$1 AND contact_id=$2 AND stage_id=$3", event, id, stage)
	verify("SELECT count(*)=0 FROM leads WHERE account_id=$1 AND contact_id=$2", h.account, id)
	args["name"] = "Otro"
	if _, e := invoke(access, "create_contact", args); e == nil {
		t.Fatal("operation key reused")
	}
	args["idempotency_key"] = "create2"
	call("create_contact", args, "needs_review")
	if _, e := invoke(access, "get_contact", contactArgs{"contact_id": otherPerson}); e == nil {
		t.Fatal("foreign data")
	}
	for _, q := range []contactArgs{{"query": "monica"}, {"query": "@monica.demo"}, {"query": "51900111233"}, {"query": "case@example.invalid"}, {"source": "origin1", "external_id": "ref1"}} {
		if len(call("search_contacts", q, "")["contacts"].([]any)) != 1 {
			t.Fatalf("search mismatch %v", q)
		}
	}
	batch := contactArgs{"identities": []any{contactArgs{"phone": "900111233"}, contactArgs{"email": "CASE@example.invalid"}, contactArgs{"whatsapp_username": "monica.demo"}, contactArgs{"source": "origin1", "external_id": "ref1"}, contactArgs{"phone": "12025550991"}}}
	matches := call("lookup_contacts", batch, "")["summary"].(map[string]any)
	if matches["matched"] != float64(3) || matches["needs_review"] != float64(1) || matches["not_found"] != float64(1) {
		t.Fatal("batch mismatch", matches)
	}
	person := contactArgs{"contact_id": id}
	call("get_contact_google_sync", person, "disabled")
	card := call("get_contact", person, "")
	if card["name"] != "Mónica" || len(card["tags"].([]any)) != 1 || card["google_sync"] != nil || card["jid"] != nil {
		t.Fatal("bad projection")
	}
	call("update_contact", contactArgs{"contact_id": id, "idempotency_key": "nochange", "name": "Mónica"}, "unchanged")
	call("update_contact", contactArgs{"contact_id": id, "idempotency_key": "edit1", "if_updated_at": card["updated_at"], "company": "Demo", "source": "origin1", "external_id": "ref1", "source_version": "v2"}, "updated")
	if _, e := invoke(access, "update_contact", contactArgs{"contact_id": id, "idempotency_key": "edit2", "if_updated_at": card["updated_at"], "name": "Cambio"}); e == nil {
		t.Fatal("stale edit")
	}
	call("set_contact_tags", contactArgs{"contact_id": id, "idempotency_key": "add", "add_tag_ids": []any{tag}}, "unchanged")
	call("set_contact_tags", contactArgs{"contact_id": id, "idempotency_key": "remove", "remove_tag_ids": []any{tag}}, "updated")
	verify("SELECT NOT EXISTS(SELECT FROM contact_tags WHERE contact_id=$1)", id)
	note := contactArgs{"contact_id": id, "notes": "Conversación de prueba", "author": "Invitado", "source": "origin1", "external_id": "item7", "occurred_at": "2026-07-01T11:00:00-05:00", "idempotency_key": "note1"}
	call("add_contact_observation", note, "created")
	note["idempotency_key"] = "note2"
	call("add_contact_observation", note, "unchanged")
	note["notes"] = "Otro contenido"
	if _, e := invoke(access, "add_contact_observation", note); e == nil {
		t.Fatal("silently modified history")
	}
	note["idempotency_key"] = "note3"
	if _, e := invoke(access, "add_contact_observation", note); e == nil {
		t.Fatal("overwrote source item after a new key")
	}
	history := call("list_contact_observations", contactArgs{"contact_id": id, "source": "origin1", "external_id": "item7"}, "")["observations"].([]any)
	if len(history) != 1 || history[0].(contactArgs)["author"] != "Invitado" || history[0].(contactArgs)["occurred_at"] == nil {
		t.Fatal("missing external history")
	}
	if history[0].(contactArgs)["formatted"] != false {
		t.Fatal("external observation must default to plain text")
	}
	exec("UPDATE interactions SET formatted=true WHERE account_id=$1 AND contact_id=$2", h.account, id)
	updatedHistory := call("list_contact_observations", person, "")["observations"].([]any)
	if len(updatedHistory) != 1 || updatedHistory[0].(contactArgs)["formatted"] != true {
		t.Fatal("expected one formatted observation after editing")
	}
	verify("SELECT count(*)=1 FROM interactions WHERE account_id=$1 AND contact_id=$2 AND created_by=$3", h.account, id, h.user)
	verify("SELECT NOT EXISTS(SELECT FROM mcp_contact_operations WHERE result::text LIKE '%Conversación de prueba%' OR result::text LIKE '%monica.demo%')")

	verify("SELECT count(*)=2 FROM mcp_audit_events WHERE tool_name='add_contact_observation' AND event_type='tool_call' AND metadata->>'user_id'=$1 AND metadata::text NOT LIKE '%Conversación%' AND metadata::text NOT LIKE '%Invitado%' AND metadata::text NOT LIKE '%note1%' AND session_id IS NOT NULL", h.user.String())
	if len(call("search_contacts", contactArgs{"updated_since": "2099-01-01T00:00:00Z"}, "")["contacts"].([]any)) != 0 {
		t.Fatal("date filter ignored")
	}
	verify("SELECT count(*)=1 FROM contact_external_refs WHERE contact_id=$1 AND source_version='v2'", id)
	if _, e := invoke(access, "create_contact", contactArgs{"email": "new@example.invalid", "tag_ids": []any{uuid.Nil.String()}, "idempotency_key": "zero"}); e == nil {
		t.Fatal("zero tag accepted")
	}
	// Concurrent identical deliveries and an independent importer for the
	// same source must result in one and only one contact, even without a phone.
	requests := make(chan error, 3)
	for i, key := range []string{"simultaneous1", "simultaneous1", "simultaneous2"} {
		go func() {
			token := access
			if i == 2 {
				token = partial
			}
			reply, e := invoke(token, "create_contact", contactArgs{"name": "Prueba", "source": "origin1", "external_id": "ref2", "idempotency_key": key})
			if e == nil && reply["status"] != "created" && reply["status"] != "needs_review" {
				e = fmt.Errorf("unexpected concurrent result %v", reply["status"])
			}
			requests <- e
		}()
	}
	for range 3 {
		if e := <-requests; e != nil {
			t.Error(e)
		}
	}
	verify("SELECT count(*)=1 FROM contacts WHERE account_id=$1 AND name='Prueba'", h.account)
	verify("SELECT count(*)=1 FROM contact_external_refs WHERE account_id=$1 AND source='origin1' AND external_id='ref2'", h.account)
	batch = contactArgs{"identities": []any{
		contactArgs{"source": "origin1", "external_id": "ref1"},
		contactArgs{"source": "origin1", "external_id": "ref2", "email": "case@example.invalid"},
		contactArgs{"source": "origin1", "external_id": "ref3", "email": "case@example.invalid"},
	}}
	ordered := call("lookup_contacts", batch, "")["results"].([]any)
	if len(ordered) != 3 || ordered[0].(contactArgs)["source_version"] != "v2" ||
		ordered[1].(contactArgs)["status"] != "needs_review" || ordered[1].(contactArgs)["source_version"] != nil ||
		ordered[2].(contactArgs)["status"] != "matched" || ordered[2].(contactArgs)["source_version"] != nil {
		t.Fatal("external checkpoint returned for incorrect identity")
	}
	next := call("search_contacts", contactArgs{"limit": 1}, "")
	if next["next_offset"] != float64(1) {
		t.Fatal("missing continuation")
	}
	page := call("search_contacts", contactArgs{"limit": 1, "offset": 1}, "")
	if page["contacts"].([]any)[0].(contactArgs)["contact_id"] == next["contacts"].([]any)[0].(contactArgs)["contact_id"] {
		t.Fatal("repeated page")
	}

	// Three ChatGPT connectors share the contact, never their privileges.
	if _, err := invoke(reader, "get_contact", person); err != nil {
		t.Fatal(err)
	}
	if _, err := invoke(reader, "create_contact", args); err == nil {
		t.Fatal("read-only client created a contact")
	}
	if _, err := invoke(partial, "get_contact", person); err == nil {
		t.Fatal("write client inherited read access")
	}
	if isolated {
		if _, err := invoke(reader, "list_chats", contactArgs{}); err == nil {
			t.Fatal("contacts-only client listed chats")
		}
		if _, err := invoke(access, "get_connected_line", contactArgs{}); err == nil {
			t.Fatal("contacts-only client queried a line")
		}
		off := false
		for _, settings := range []repository.MCPClientSettings{
			{SendOnly: &off}, {EventsEnabled: &off}, {ContactTools: &[]string{}, ContactRevision: new(int64)},
		} {
			if e := repo.ChangeMessagingClient(ctx, h.account, h.user, clients[0], "", "", nil, settings); !errors.Is(e, domain.ErrMCPContactTools) {
				t.Fatal("invalid isolated profile patch", e)
			}
		}
	}
	if e := repo.ChangeMessagingClient(ctx, h.account, h.user, clients[1], "revoked", "", nil, repository.MCPClientSettings{}); e != nil {
		t.Fatal(e)
	}
	if _, e := repo.AuthenticateMessagingToken(ctx, hashKey(partial), mcpResourceURI); e == nil {
		t.Fatal("revoked client remains active")
	}
	for _, token := range []string{reader, access} {
		if _, err := invoke(token, "get_contact", person); err != nil {
			t.Fatal("revoke leaked across clients", err)
		}
	}
}
