package mcp

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/mark3labs/mcp-go/mcp"
)

func TestNoticeCatalogIsOptInAndIndependentOfReply(t *testing.T) {
	s := New(nil, nil, "", "test")
	actor := MCPPrincipal{ClientID: uuid.New(), AccountID: uuid.New(), UserID: uuid.New(), SessionID: uuid.New(), EventRepliesOnly: true, Notices: true, GrantedScopes: []string{"mcp:send"}}
	catalog := func(p MCPPrincipal) map[string]mcp.Tool {
		t.Helper()
		ctx := context.WithValue(context.Background(), ctxKeyPrincipal, &p)
		reply := s.mcpServer.HandleMessage(ctx, json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		b, err := json.Marshal(reply)
		if err != nil {
			t.Fatal(err)
		}
		var envelope struct{ Result struct{ Tools []mcp.Tool } }
		if err := json.Unmarshal(b, &envelope); err != nil {
			t.Fatal(err)
		}
		out := make(map[string]mcp.Tool)
		for _, tool := range envelope.Result.Tools {
			out[tool.Name] = tool
		}
		return out
	}
	for range 2 {
		tools := catalog(actor)
		if len(tools) != 10 {
			t.Fatalf("expected only the two reply tools and eight notice tools, found %d", len(tools))
		}
		for _, name := range []string{"send_chat_message", "get_chat_message_status"} {
			reply := tools[name].InputSchema
			if !slices.Contains(reply.Required, "event_id") || reply.Properties["recipient_phone"] != nil || reply.Properties["chat_id"] != nil {
				t.Fatal("existing replies lost their event binding")
			}
		}
		for _, name := range []string{noticeRecipientsTool, ownerMessageTool, prepareNoticeTool, confirmNoticeTool, sendNoticeTool, noticeStatusTool, listNoticesTool, cancelNoticeTool} {
			tool, ok := tools[name]
			if !ok || tool.InputSchema.AdditionalProperties != false {
				t.Fatalf("missing or open tool %s", name)
			}
			for _, forbidden := range []string{"account_id", "recipient_phone", "chat_id", "requested_by", "owner_approved", "sender_phone", "phone", "sender_id"} {
				if tool.InputSchema.Properties[forbidden] != nil {
					t.Errorf("%s exposes %s", name, forbidden)
				}
			}
			if tool.Meta == nil || tool.Meta.AdditionalFields["securitySchemes"] == nil {
				t.Fatalf("%s does not declare OAuth", name)
			}
			read := name == noticeRecipientsTool || name == listNoticesTool || name == noticeStatusTool
			hints := tool.Annotations
			if hints.ReadOnlyHint == nil || *hints.ReadOnlyHint != read || hints.OpenWorldHint == nil || *hints.OpenWorldHint != (name == sendNoticeTool || name == ownerMessageTool) {
				t.Errorf("unexpected tool annotations on %s", name)
			}
			schema := tool.InputSchema
			if name == ownerMessageTool && (tool.Meta.AdditionalFields["openai/fileParams"] == nil || schema.Properties["file"] == nil || schema.Properties["event_id"] != nil || !slices.Equal(schema.Required, []string{"recipient_id", "idempotency_key"})) {
				t.Fatal("invalid owner delivery catalog")
			}
			if name == prepareNoticeTool || name == confirmNoticeTool {
				if strings.Contains(tool.Description, "CONFIRMAR") || !strings.Contains(tool.Description, "«OK»") || !strings.Contains(tool.Description, "«sí»") {
					t.Errorf("%s must ask for a short WhatsApp reply", name)
				}
			}
			if (name == sendNoticeTool || name == noticeStatusTool) && (!slices.Equal(schema.Required, []string{"notice_id"}) || len(schema.Properties) != 1) {
				t.Errorf("%s must use only the fixed notice", name)
			}
		}
		for _, revoke := range []func(*MCPPrincipal){
			func(p *MCPPrincipal) { p.Notices = false },
			func(p *MCPPrincipal) { p.EventRepliesOnly = false },
			func(p *MCPPrincipal) { p.GrantedScopes = []string{"mcp:read", "mcp:send:authorized_outbound"} },
		} {
			p := actor
			revoke(&p)
			other := catalog(p)
			for name := range noticeTools {
				if _, exists := other[name]; exists || p.canUseChatTool(name) {
					t.Fatalf("unexpected access to %s", name)
				}
				ctx := context.WithValue(context.Background(), ctxKeyPrincipal, &p)
				var req mcp.CallToolRequest
				req.Params.Name = name
				result, err := s.handleNoticeTool(ctx, req)
				if err != nil || !result.IsError {
					t.Fatalf("notice handler must reject %s before repository access", name)
				}
			}
		}
	}
}

func TestNoticePreparationContracts(t *testing.T) {
	event, member, key := "evt_"+uuid.NewString(), uuid.NewString(), uuid.NewString()
	base := map[string]any{"body": "La clase es a las tres.", "purpose": "reminder", "recipient_id": member, "idempotency_key": key, "event_id": event}
	prepare := func(changes map[string]any, omit ...string) (noticeArgs, error) {
		args := maps.Clone(base)
		maps.Copy(args, changes)
		for _, k := range omit {
			delete(args, k)
		}
		return parseNoticeTool(prepareNoticeTool, args)
	}
	individual, err := prepare(nil)
	if err != nil || individual.EventID != event || individual.RecipientID.String() != member || individual.Team || individual.Key.String() != key || individual.SendAt != nil {
		t.Fatal("individual notice lost a binding", err)
	}
	team, err := prepare(map[string]any{"purpose": "team_notice", "team": true, "send_at": "2027-02-13T15:00:00-05:00"}, "recipient_id")
	if err != nil || !team.Team || team.RecipientID != uuid.Nil || team.SendAt == nil || team.SendAt.UTC().Hour() != 20 {
		t.Fatal("incorrect team or Lima date", err)
	}
	personal := map[string]any{"self": true, "send_at": "2027-02-13T15:00:00-05:00"}
	self, err := prepare(personal, "recipient_id")
	if err != nil || !self.Self || self.RecipientID != uuid.Nil || self.EventID != event || self.SendAt == nil {
		t.Fatal("personal reminder lost its private source", err)
	}
	if _, err := prepare(personal); err == nil {
		t.Fatal("explicit recipient accepted with self")
	}
	for _, bad := range []map[string]any{{"self": "true"}, {"team": true}, {"purpose": "team_notice"}, {"purpose": "work_suggestion"}} {
		args := maps.Clone(personal)
		maps.Copy(args, bad)
		if _, err := prepare(args, "recipient_id"); err == nil {
			t.Error("accepted malformed personal reminder", bad)
		}
	}
	for _, omitted := range []string{"event_id", "send_at"} {
		if _, err := prepare(personal, "recipient_id", omitted); err == nil {
			t.Error("accepted personal reminder without", omitted)
		}
	}
	for _, purpose := range []string{"test", "work_suggestion"} {
		dot, err := prepare(map[string]any{"purpose": purpose, "body": "Test de prueba"}, "event_id")
		if err != nil || dot.EventID != "" || dot.Team {
			t.Fatal("proactive individual should not require an event", err)
		}
		if _, err = prepare(map[string]any{"purpose": purpose, "body": "Test de prueba", "team": true}, "event_id", "recipient_id"); err == nil {
			t.Fatal("proactive team send allowed")
		}
		if _, err = prepare(map[string]any{"purpose": purpose, "body": "Test de prueba", "send_at": "2027-02-13T15:00:00-05:00"}, "event_id"); err == nil {
			t.Fatal("unexpected future proactive notice")
		}
	}
	for _, omitted := range []string{"purpose", "event_id", "recipient_id", "body", "idempotency_key"} {
		if _, err := prepare(nil, omitted); err == nil {
			t.Error("accepted missing field", omitted)
		}
	}
	if _, err := prepare(map[string]any{"purpose": "test"}, "event_id"); err == nil {
		t.Error("accepted arbitrary test body")
	}
	for _, bad := range []map[string]any{
		{"event_id": "bad/id"}, {"event_id": false}, {"body": ""}, {"body": "   "}, {"body": "x\x00y"}, {"body": strings.Repeat("á", 3001)},
		{"recipient_id": uuid.Nil.String()}, {"idempotency_key": "123"}, {"team": true}, {"team": "true"}, {"purpose": "work_suggestion"},
		{"purpose": "unsupported"}, {"send_at": "2027-02-13T15:00:00"}, {"send_at": "2027-02-13T15:00:00+24:00"},
		{"requested_by": "Ana"}, {"owner_approved": true}, {"account_id": uuid.NewString()}, {"chat_id": uuid.NewString()},
		{"recipient_phone": "+12025550101"}, {"recipients": []any{member}}, {"name": "Ana"},
	} {
		if _, err := prepare(bad); err == nil {
			t.Errorf("unexpected accepted field %v", slices.Collect(maps.Keys(bad)))
		}
	}
}

func TestNoticeActionArguments(t *testing.T) {
	id, event := uuid.NewString(), "evt_"+uuid.NewString()
	for _, test := range []struct {
		name string
		args map[string]any
	}{
		{noticeRecipientsTool, map[string]any{}},
		{confirmNoticeTool, map[string]any{"notice_id": id, "event_id": event}},
		{cancelNoticeTool, map[string]any{"notice_id": id, "event_id": event}},
		{listNoticesTool, map[string]any{"event_id": event}},
		{noticeStatusTool, map[string]any{"notice_id": id}},
		{sendNoticeTool, map[string]any{"notice_id": id}},
	} {
		if _, err := parseNoticeTool(test.name, test.args); err != nil {
			t.Error(test.name, err)
		}
		for field := range test.args {
			args := maps.Clone(test.args)
			delete(args, field)
			if _, err := parseNoticeTool(test.name, args); err == nil {
				t.Error("missing", field, test.name)
			}
		}
		for _, extra := range []string{"event_id", "body", "notice_id", "team", "owner_approved", "recipient_id"} {
			if _, exists := test.args[extra]; exists {
				continue
			}
			args := maps.Clone(test.args)
			args[extra] = id
			if _, err := parseNoticeTool(test.name, args); err == nil {
				t.Error("unexpected", extra, test.name)
			}
		}
	}
}
