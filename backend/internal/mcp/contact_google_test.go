package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestContactGoogleClosedInput(t *testing.T) {
	contact := uuid.NewString()
	const read, write = "get_contact_google_sync", "sync_contact_google"
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{read, map[string]any{"contact_id": contact, "refresh": true}},
		{read, map[string]any{"contact_id": uuid.Nil.String()}},
		{read, map[string]any{"contact_id": "bad"}},
		{write, map[string]any{"contact_id": contact}},
		{write, map[string]any{"contact_id": contact, "idempotency_key": strings.Repeat("k", 129)}},
		{write, map[string]any{"contact_id": contact, "idempotency_key": "new", "dry_run": "true"}},
		{write, map[string]any{"contact_id": contact, "idempotency_key": "new", "refresh": nil}},
		{write, map[string]any{"contact_id": contact, "idempotency_key": "new", "account_id": uuid.NewString()}},
		{write, map[string]any{"contact_id": contact, "idempotency_key": "new", "google_resource_name": "people/other"}},
		{write, map[string]any{"contact_id": contact, "idempotency_key": "new", "delete": true}},
		{"other", map[string]any{"contact_id": contact}},
	} {
		if _, err := parseContactGoogle(tc.tool, tc.args); err == nil {
			t.Fatalf("accepted invalid input for %s", tc.tool)
		}
	}
	for _, tool := range contactGoogleTools() {
		if tool.InputSchema.AdditionalProperties != false || tool.Annotations.ReadOnlyHint == nil || *tool.Annotations.ReadOnlyHint != (tool.Name == read) {
			t.Fatal("invalid Google tool contract")
		}
	}
	args := map[string]any{"contact_id": contact, "idempotency_key": "partner:abc-123", "dry_run": true}
	req, err := parseContactGoogle(write, args)
	if err != nil || !req.DryRun || len(req.KeyHash) != 64 || len(req.RequestHash) != 64 {
		t.Fatal(err)
	}
	delete(args, "dry_run")
	retry, err := parseContactGoogle(write, args)
	if err != nil || retry.RequestHash != req.RequestHash || retry.KeyHash != req.KeyHash {
		t.Fatal("preview and write differ")
	}
	args["refresh"] = true
	refresh, err := parseContactGoogle(write, args)
	if err != nil || refresh.RequestHash == req.RequestHash {
		t.Fatal("different actions must not replay")
	}
	server := new(MCPServer)
	denied, err := server.contactGoogle(context.Background(), &MCPPrincipal{GrantedScopes: []string{"mcp:read"}, ContactTools: []string{read}}, write, args)
	if err != nil || !denied.IsError {
		t.Fatal("read-only grant dispatched a sync")
	}
}
