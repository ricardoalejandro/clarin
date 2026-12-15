package mcp

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

type eventReadAuditFixture struct {
	mismatch bool
	err      error
	actors   []repository.MCPChatActor
	events   []*domain.MCPAuditEvent
}

func (f *eventReadAuditFixture) MCPEventSubscriptionSessionMismatch(ctx context.Context, actor repository.MCPChatActor) (bool, error) {
	f.actors = append(f.actors, actor)
	return f.mismatch, f.err
}

func (f *eventReadAuditFixture) RecordAuditEvent(ctx context.Context, event *domain.MCPAuditEvent) error {
	f.events = append(f.events, event)
	return errors.New("synthetic audit failure")
}

func TestMCPEventReadDenialRecordsOnlyFixedReasons(t *testing.T) {
	p := &MCPPrincipal{AccountID: uuid.New(), ClientID: uuid.New(), SessionID: uuid.New(), UserID: uuid.New(), IPHash: "omit", UserAgentHash: "omit"}
	const event = "evt_11111111-aaaa-4444-8888-111111111111"
	const message = "get_assistant_event_message"
	denied := repository.ErrMCPEventUnauthorized
	failure := errors.New("synthetic private details " + event)
	for _, tc := range []struct {
		name, tool string
		cause      error
		mismatch   bool
		checkErr   error
		checks     int
		want       string
	}{
		{"other session", message, mcpEventReadLookupError(event, denied), true, nil, 1, "subscription_other_session"},
		{"unavailable", message, mcpEventReadLookupError(event, denied), false, nil, 1, "content_unavailable"},
		{"unknown subscription", message, mcpEventReadLookupError(event, denied), true, failure, 1, "internal_error"},
		{"message UUID", message, mcpEventReadLookupError(event[4:], denied), true, nil, 0, "noncanonical_event_id"},
		{"noncanonical UUID", message, mcpEventReadLookupError(strings.ToUpper(event), denied), true, nil, 0, "noncanonical_event_id"},
		{"invalid suffix", message, mcpEventReadLookupError("evt_dummy", denied), true, nil, 0, "noncanonical_event_id"},
		{"failed content query", message, mcpEventReadLookupError(event, failure), true, nil, 0, "internal_error"},
		{"failed discovery", message, failure, true, nil, 0, "internal_error"},
		{"offline", message, repository.ErrMCPEventTemporarilyUnavailable, true, nil, 0, "offline"},
		{"no permission", "resources/read", errMCPEventReadPermission, true, nil, 0, "permission_denied"},
		{"attachment", "get_assistant_event_attachment", errMCPEventReadUnavailable, true, nil, 0, "content_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &eventReadAuditFixture{mismatch: tc.mismatch, err: tc.checkErr}
			recordMCPEventReadDenial(context.Background(), store, p, tc.tool, tc.cause)
			if len(store.actors) != tc.checks || (tc.checks == 1 && store.actors[0] != mcpEventActor(p)) {
				t.Fatal("unexpected diagnostic query or actor")
			}
			want := &domain.MCPAuditEvent{
				ClientID: &p.ClientID, SessionID: &p.SessionID, AccountIDs: []string{p.AccountID.String()},
				EventType: "event_content_read_denied", ToolName: tc.tool,
				Metadata: map[string]any{"reason": tc.want, "user_id": p.UserID.String()},
			}
			if len(store.events) != 1 || !reflect.DeepEqual(store.events[0], want) {
				t.Fatal("denial must record exactly one scoped audit with no extra fields")
			}
			if rpcErr := mcpEventReadRPCError(tc.cause); !reflect.DeepEqual(rpcErr, mcpEventForbidden()) {
				t.Fatal("internal diagnosis reached the client")
			}
		})
	}
}

func TestMCPEventReadDenialSkipsUntrustedOrCompletedRequests(t *testing.T) {
	store := &eventReadAuditFixture{}
	p := &MCPPrincipal{AccountID: uuid.New(), ClientID: uuid.New(), SessionID: uuid.New(), UserID: uuid.New()}
	const tool = "get_assistant_event_message"
	ctx, cancel := context.WithCancel(context.Background())
	recordMCPEventReadDenial(ctx, store, p, tool, nil)
	recordMCPEventReadDenial(ctx, store, p, "untrusted input", repository.ErrMCPEventUnauthorized)
	recordMCPEventReadDenial(ctx, store, &MCPPrincipal{}, tool, repository.ErrMCPEventUnauthorized)
	cancel()
	recordMCPEventReadDenial(ctx, store, p, tool, repository.ErrMCPEventUnauthorized)
	if len(store.actors)+len(store.events) != 0 {
		t.Fatal("unexpected lookup or audit write")
	}
}
