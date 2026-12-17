package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

func eventSubscriptionFixture() map[string]any {
	return map[string]any{"name": mcpAssistantEventName, "arguments": map[string]any{}, "delivery": map[string]any{"mode": "webhook", "url": "https://receiver.example/callback", "secret": eventTestSecret}, "cursor": nil}
}

func TestMCPEventSubscriptionCannotSelectSenderOrAccount(t *testing.T) {
	valid, _ := json.Marshal(eventSubscriptionFixture())
	if _, err := parseMCPEventSubscription(valid, true); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"account_id", "sender_phone", "recipient_phone", "chat_id", "device_id", "jid"} {
		fixture := eventSubscriptionFixture()
		fixture["arguments"] = map[string]any{field: "attacker-selected"}
		raw, _ := json.Marshal(fixture)
		if _, err := parseMCPEventSubscription(raw, true); err == nil {
			t.Fatalf("subscription accepted authority selector %s", field)
		}
		fixture = eventSubscriptionFixture()
		fixture[field] = "attacker-selected"
		raw, _ = json.Marshal(fixture)
		if _, err := parseMCPEventSubscription(raw, true); err == nil {
			t.Fatalf("subscription accepted extra authority property %s", field)
		}
	}
}

func TestMCPEventSubscriptionLifecycleValidation(t *testing.T) {
	for _, modification := range []func(map[string]any){
		func(v map[string]any) { v["name"] = "unrelated.event" },
		func(v map[string]any) { v["cursor"] = "replay-not-supported" },
		func(v map[string]any) { v["ttlMs"] = 0 },
		func(v map[string]any) { v["ttlMs"] = -1 },
		func(v map[string]any) { v["ttlMs"] = 1.5 },
		func(v map[string]any) { v["delivery"].(map[string]any)["mode"] = "streaming" },
		func(v map[string]any) { v["delivery"].(map[string]any)["url"] = "http://receiver.example/" },
		func(v map[string]any) { delete(v["delivery"].(map[string]any), "secret") },
	} {
		fixture := eventSubscriptionFixture()
		modification(fixture)
		raw, _ := json.Marshal(fixture)
		if _, err := parseMCPEventSubscription(raw, true); err == nil {
			t.Fatal("accepted invalid subscription")
		}
	}
	fixture := eventSubscriptionFixture()
	fixture["_meta"] = map[string]any{"client_metadata": true}
	fixture["ttlMs"] = nil
	raw, _ := json.Marshal(fixture)
	if _, err := parseMCPEventSubscription(raw, true); err != nil {
		t.Fatal("rejected ordinary MCP metadata or nullable TTL")
	}
	delete(fixture, "cursor")
	delete(fixture, "ttlMs")
	delete(fixture["delivery"].(map[string]any), "secret")
	delete(fixture["delivery"].(map[string]any), "mode")
	raw, _ = json.Marshal(fixture)
	if _, err := parseMCPEventSubscription(raw, false); err != nil {
		t.Fatal("unsubscribe should accept the standard callback identity without a secret")
	}
}

func TestMCPEventSubscriptionIdentityIsStableAndPrincipalBound(t *testing.T) {
	actor := repository.MCPChatActor{Account: uuid.New(), Client: uuid.New(), User: uuid.New(), Session: uuid.New()}
	id := mcpEventSubscriptionID(actor, "https://receiver.example/callback")
	actor.Session = uuid.New()
	if mcpEventSubscriptionID(actor, "https://receiver.example/callback") != id {
		t.Fatal("changing a token session must not duplicate the same subscription identity")
	}
	for _, change := range []func(*repository.MCPChatActor){
		func(v *repository.MCPChatActor) { v.Account = uuid.New() },
		func(v *repository.MCPChatActor) { v.Client = uuid.New() },
		func(v *repository.MCPChatActor) { v.User = uuid.New() },
	} {
		other := actor
		change(&other)
		if mcpEventSubscriptionID(other, "https://receiver.example/callback") == id {
			t.Fatal("subscription identity crossed a principal boundary")
		}
	}
	if mcpEventSubscriptionID(actor, "https://receiver.example/other") == id {
		t.Fatal("callback destination is missing from subscription identity")
	}
}

func TestMCPEventAdapterFailsClosedAndPreservesLegacyMetadata(t *testing.T) {
	s := New(nil, nil, "", "test")
	called := 0
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"capabilities":{"tools":{}},"tools":[]}}`))
	})
	handler := s.eventsHTTPHandler(next)
	p := &MCPPrincipal{AccountID: uuid.New(), ClientID: uuid.New(), UserID: uuid.New(), SessionID: uuid.New(), GrantedScopes: []string{"mcp:send"}}
	for _, method := range []string{"events/list", "events/subscribe", "events/unsubscribe"} {
		req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":{}}`))
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(context.WithValue(req.Context(), ctxKeyPrincipal, p))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if !strings.Contains(rec.Body.String(), `"code":-32024`) || called != 0 {
			t.Fatal("event operation bypassed an explicit event grant")
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`))
	req = req.WithContext(context.WithValue(req.Context(), ctxKeyPrincipal, p))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if called != 1 || strings.Contains(rec.Body.String(), `"events"`) || strings.Contains(rec.Body.String(), `get_assistant_event`) {
		t.Fatal("an existing sending grant silently acquired event capability")
	}
}

func TestMCPEventAdapterNotificationsNeverMutate(t *testing.T) {
	s := New(nil, nil, "", "test")
	handler := s.eventsHTTPHandler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("unexpected SDK dispatch") }))
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","method":"events/subscribe","params":{}}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted || rec.Body.Len() != 0 {
		t.Fatal("a notification must not create a subscription")
	}
	for _, id := range []string{`null`, `true`, `{}`, `[]`, `1.5`} {
		if validMCPEventRequestID(json.RawMessage(id)) {
			t.Fatalf("accepted invalid request ID %s", id)
		}
	}
}

func TestMCPEventContentReferencesNeverExposeStorage(t *testing.T) {
	eventID := "evt_" + uuid.NewString()
	attachmentID := uuid.New()
	uri := mcpEventAttachmentURI(eventID, attachmentID)
	event, id, err := parseMCPEventAttachmentURI(uri)
	if err != nil || event != eventID || id != attachmentID {
		t.Fatal("event resource reference failed to round trip")
	}
	for _, raw := range []string{uri + "?account_id=other", uri + "#fragment", "clarin-event://other/" + eventID + "/" + attachmentID.String(), "file:///secret", "clarin-event://attachment/../../secret", "clarin-event://user@attachment/" + eventID + "/" + attachmentID.String()} {
		if _, _, err := parseMCPEventAttachmentURI(raw); err == nil {
			t.Fatal("accepted an arbitrary resource selector")
		}
	}
	payload := &repository.MCPEventPayload{ChatID: uuid.New(), MessageID: uuid.New(), Timestamp: time.Now(), Type: "image", Text: strings.Repeat("á", 20000), Attachments: []repository.MCPEventAttachment{{ID: attachmentID, ObjectKey: "private-must-never-leak", Kind: "image", Filename: "../../test.png", MIMEType: "image/png", SizeBytes: 10, Availability: "available"}}}
	data := mcpEventPayloadData(payload, true)
	serialized, _ := json.Marshal(data)
	if !data["text_truncated"].(bool) || !utf8.ValidString(data["text"].(string)) || bytes.Contains(serialized, []byte("private-must-never-leak")) || bytes.Contains(serialized, []byte("../")) {
		t.Fatal("event projection leaked storage or produced unsafe truncation")
	}
	if mcpEventPayloadData(payload, false)["text"] != payload.Text {
		t.Fatal("event read tool must retain the complete authorized message")
	}
}

func TestMCPEventDeliveryResponseAndRetryPolicy(t *testing.T) {
	for _, test := range []struct {
		code, attempt  int
		status, reason string
	}{
		{200, 1, "delivered", ""}, {204, 1, "delivered", ""},
		{410, 1, "failed", "gone"}, {413, 1, "failed", "payload_too_large"},
		{302, 1, "failed", "http_4xx"}, {400, 1, "failed", "http_4xx"},
		{429, 1, "retry", "http_4xx"}, {401, 1, "retry", "http_4xx"},
		{503, 1, "retry", "http_5xx"}, {503, mcpEventMaxAttempts, "failed", "http_5xx"},
	} {
		status, reason := mcpEventDeliveryDisposition(test.code, test.attempt)
		if status != test.status || reason != test.reason {
			t.Fatalf("status %d attempt %d: %s/%s", test.code, test.attempt, status, reason)
		}
	}
	if mcpEventRetryDelay(1) != 5*time.Second || mcpEventRetryDelay(2) != 10*time.Second || mcpEventRetryDelay(1000000) != 5*time.Minute {
		t.Fatal("retry backoff is not bounded")
	}
}

func TestMCPEventConnectionReferenceIsPerAuthorizedResponse(t *testing.T) {
	a := MCPPrincipal{AccountID: uuid.New(), ClientID: uuid.New(), UserID: uuid.New(), SessionID: uuid.New(), GrantedScopes: []string{"mcp:send"}}
	b := a
	b.ClientID, b.SessionID = uuid.New(), uuid.New()
	refA := domain.DotConnectionRef(a.AccountID, a.ClientID)
	refB := domain.DotConnectionRef(b.AccountID, b.ClientID)
	if refA == "" || refB == "" || refA == refB {
		t.Fatal("distinct clients require distinct references")
	}

	// Reuse the same SDK response across clients and an incremental consent.
	base := []byte(`{"jsonrpc":"2.0","id":1,"result":{"tools":[{"name":"send_chat_message","description":"original"}]}}`)
	for _, method := range []string{"initialize", "server/discover", "tools/list"} {
		for _, tc := range []struct {
			principal *MCPPrincipal
			expected  string
		}{{&a, refA}, {&b, refB}, {&a, ""}, {&a, refA}} {
			state := &repository.MCPEventConsentState{BaseScope: mcpOAuthSendScope, Connected: true, Consented: tc.expected != ""}
			output, changed := rewriteMCPEventMetadata(base, "application/json", func(result map[string]any) {
				applyMCPEventMetadata(result, method, tc.principal, state)
			})
			var response struct {
				Result struct {
					Instructions string
					Tools        []struct{ Name, Description string }
				}
			}
			if !changed || json.Unmarshal(output, &response) != nil || len(response.Result.Tools) == 0 || response.Result.Tools[0].Description != "original" {
				t.Fatal("modified unrelated SDK metadata")
			}
			text := response.Result.Instructions
			if method == "tools/list" {
				for _, tool := range response.Result.Tools {
					if tool.Name == dotTaskTool {
						text = tool.Description
					}
				}
			}
			if text == "" || (tc.expected != "" && !strings.HasPrefix(text, "Referencia de conexión de Clarín "+tc.expected+". ")) {
				t.Fatalf("%s returned the wrong Dot connection reference", method)
			}
			for _, value := range []string{refA, refB, a.AccountID.String(), a.ClientID.String(), b.ClientID.String(), a.UserID.String(), tc.principal.SessionID.String()} {
				if bytes.Contains(output, []byte(value)) != (value == tc.expected) {
					t.Fatalf("%s exposed another identity or missed the selected connection", method)
				}
			}
		}
	}
}

func TestMCPEventVoiceInstructionsAcrossProfiles(t *testing.T) {
	for _, p := range []*MCPPrincipal{{}, {EventRepliesOnly: true}, {EventRepliesOnly: true, Notices: true}} {
		state := &repository.MCPEventConsentState{BaseScope: mcpOAuthSendScope, Connected: true, Consented: true}
		for _, method := range []string{"initialize", "server/discover"} {
			result := map[string]any{}
			applyMCPEventMetadata(result, method, p, state)
			guidance, _ := result["instructions"].(string)
			for _, want := range []string{"aunque el texto esté vacío", "get_assistant_event_attachment", "eventId como event_id y el attachment_id", "get_assistant_event_message", "ni envíes el audio a otros servicios", "Solo si no puedes abrirlo o entenderlo"} {
				if !strings.Contains(guidance, want) {
					t.Fatalf("%s missing voice guidance %q", method, want)
				}
			}
			if strings.Contains(guidance, "Astra") || strings.Contains(guidance, "Whisper") {
				t.Fatal("voice guidance must not require a specific model or transcription service")
			}
		}
		result := map[string]any{"tools": []any{}}
		applyMCPEventMetadata(result, "tools/list", p, state)
		descriptions := map[string]string{}
		for _, raw := range result["tools"].([]any) {
			tool := raw.(map[string]any)
			descriptions[tool["name"].(string)] = tool["description"].(string)
		}
		if !strings.Contains(descriptions["get_assistant_event_message"], "get_assistant_event_attachment") ||
			!strings.Contains(descriptions["get_assistant_event_attachment"], "escuchar el audio") {
			t.Fatal("tool discovery did not distinguish message references from playable attachments")
		}
	}
}

func TestMCPEventMetadataPreservesJSONAndSSEEnvelopes(t *testing.T) {
	for _, test := range []struct{ contentType, body string }{
		{"application/json", `{"jsonrpc":"2.0","id":"metadata","result":{"capabilities":{"tools":{}}}}`},
		{"text/event-stream", "event: message\nid: event_1\ndata: {\"jsonrpc\":\"2.0\",\"id\":\"metadata\",\"result\":{\"capabilities\":{\"tools\":{}}}}\n\n"},
	} {
		output, changed := rewriteMCPEventMetadata([]byte(test.body), test.contentType, func(result map[string]any) {
			result["capabilities"].(map[string]any)["events"] = map[string]any{}
		})
		if !changed || !bytes.Contains(output, []byte(`"events":{}`)) || !bytes.Contains(output, []byte(`"id":"metadata"`)) {
			t.Fatal("event capability missing from negotiated metadata format")
		}
		if test.contentType == "text/event-stream" && (!bytes.HasPrefix(output, []byte("event: message\nid: event_1\ndata: ")) || !bytes.HasSuffix(output, []byte("\n\n"))) {
			t.Fatal("SSE metadata framing was not preserved")
		}
	}
}

func TestMCPEventModernHTTPErrorsMatchSDKWithoutChangingLegacy(t *testing.T) {
	for _, test := range []struct{ code, modernStatus int }{
		{mcp.METHOD_NOT_FOUND, http.StatusNotFound},
		{mcp.HEADER_MISMATCH, http.StatusBadRequest},
		{mcp.MISSING_REQUIRED_CLIENT_CAPABILITY, http.StatusBadRequest},
		{mcp.UNSUPPORTED_PROTOCOL_VERSION, http.StatusBadRequest},
		{mcp.INVALID_REQUEST, http.StatusBadRequest},
		{mcp.INVALID_PARAMS, http.StatusBadRequest},
		{mcp.PARSE_ERROR, http.StatusBadRequest},
		{mcp.INTERNAL_ERROR, http.StatusOK},
		{-32024, http.StatusOK},
		{-32015, http.StatusOK},
	} {
		for _, version := range []string{"", "2025-03-26", "2025-11-25", mcp.ProtocolVersion20260728} {
			req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
			if version != "" {
				req.Header.Set("MCP-Protocol-Version", version)
			}
			rec := httptest.NewRecorder()
			mcpEventRPCReply(mcpEventResponseWriter(rec, req), json.RawMessage(`"request-id"`), nil, &mcpEventRPCError{Code: test.code, Message: "fixture"})
			expected := http.StatusOK
			if version == mcp.ProtocolVersion20260728 {
				expected = test.modernStatus
			}
			if rec.Code != expected || !strings.Contains(rec.Body.String(), `"id":"request-id"`) {
				t.Fatalf("protocol %q code %d: HTTP %d, expected %d", version, test.code, rec.Code, expected)
			}
		}
	}
	for _, version := range []string{"2025-11-25", mcp.ProtocolVersion20260728} {
		req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":true,"method":"events/list"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("MCP-Protocol-Version", version)
		rec := httptest.NewRecorder()
		New(nil, nil, "", "test").eventsHTTPHandler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("extension error incorrectly delegated to SDK") })).ServeHTTP(rec, req)
		expected := http.StatusOK
		if version == mcp.ProtocolVersion20260728 {
			expected = http.StatusBadRequest
		}
		if rec.Code != expected || !strings.Contains(rec.Body.String(), `"code":-32600`) {
			t.Fatal("event dispatch did not apply protocol-specific HTTP error mapping")
		}
	}
}

func TestMCPEventOfflineRenewalRequiresSameSigningKey(t *testing.T) {
	ciphertext, err := sealMCPEventSecret(eventTestMaster, "sub_test", eventTestSecret)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{eventTestSecret, strings.TrimSuffix(eventTestSecret, "=")} {
		if !sameMCPEventSecret(eventTestMaster, "sub_test", ciphertext, secret) {
			t.Fatal("could not match the existing key")
		}
	}
	if sameMCPEventSecret(eventTestMaster, "sub_test", ciphertext, strings.Replace(eventTestSecret, "AAEC", "BAEC", 1)) ||
		sameMCPEventSecret(eventTestMaster, "sub_other", ciphertext, eventTestSecret) ||
		sameMCPEventSecret(eventTestMaster, "sub_test", "malformed", eventTestSecret) ||
		sameMCPEventSecret(eventTestMaster, "sub_test", ciphertext, "") {
		t.Fatal("matched a changed or malformed key or the wrong subscription")
	}
}
