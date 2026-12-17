package repository

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/pkg/database"
)

func checkSenderIdentityGrant(t *testing.T, f timeQueryFixture, session uuid.UUID, want bool) {
	t.Helper()
	var got bool
	if err := f.db.QueryRow(f.ctx, `SELECT include_sender_identity FROM mcp_event_session_grants WHERE session_id=$1 AND revoked_at IS NULL`, session).Scan(&got); err != nil || got != want {
		t.Fatalf("sender identity consent: want %t, got %t (%v)", want, got, err)
	}
}

// Exchange an actual code using synthetic one-use values and the current list
// revision. This tests the persisted scope, not a test-only principal.
func phoneEventSession(t *testing.T, f timeQueryFixture, line timeQueryLine, client *domain.MCPClient, legacy bool) (timeQueryLine, MCPTokenExchange) {
	t.Helper()
	code := &domain.MCPOAuthCode{ID: uuid.New(), CodeHash: uuid.NewString(), ClientID: client.ID, UserID: line.actor.User,
		RedirectURI: client.OAuthRedirectURI, CodeChallenge: uuid.NewString(), Resource: "https://example.invalid/mcp", Scope: "mcp:send", ExpiresAt: time.Now().Add(time.Minute)}
	revisions := []int64{client.EventsRevision}
	if legacy {
		revisions = nil
	}
	if err := f.repos.MCP.CreateMessagingCode(f.ctx, code, uuid.NewString(), client.SenderRevision, revisions...); err != nil {
		t.Fatal(err)
	}
	if legacy {
		// A pre-upgrade worker authorizes the old event fields, without the
		// identity statement on the consent screen or extra grant columns.
		f.exec(t, `INSERT INTO mcp_event_code_grants(code_id,account_id,client_id,user_id,events_revision,device_id,epoch_id)
            VALUES ($1,$2,$3,$4,$5,$6,$7)`, code.ID, line.actor.Account, client.ID, line.actor.User, client.EventsRevision, line.device, line.epoch)
	}
	pair := MCPTokenExchange{ClientID: client.ID, CodeHash: code.CodeHash, Resource: code.Resource, Challenge: code.CodeChallenge, RedirectURI: code.RedirectURI,
		AccessHash: uuid.NewString(), NextRefreshHash: uuid.NewString(), AccessUntil: time.Now().Add(time.Hour), RefreshUntil: time.Now().Add(2 * time.Hour)}
	shared := client.EventsGroupMentions || len(client.EventsAuthorizedPhones) > 1
	grant, err := f.repos.MCP.ExchangeMessagingTokens(f.ctx, pair)
	if err != nil || !grant.EventsAuthorized || grant.EventRepliesOnly != shared || grant.Scope != "mcp:send" {
		t.Fatal("event grant incorrect", err)
	}
	auth, err := f.repos.MCP.AuthenticateMessagingToken(f.ctx, pair.AccessHash, pair.Resource)
	if err != nil || auth.EventRepliesOnly != shared || auth.SessionID != grant.SessionID || auth.Scope != "mcp:send" {
		t.Fatal("event grant not enforced on use", err)
	}
	checkSenderIdentityGrant(t, f, grant.SessionID, !legacy)
	line.actor.Client = client.ID
	line.actor.Session = grant.SessionID
	return line, pair
}

func TestMCPEventsSenderIdentityRequiresNewConsent(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := eventTestLine(t, f)
	email := "ana@example.org"
	members := []domain.MCPNoticeMember{{Name: "Ana", Phone: "+51900000001", Email: &email}}
	if err := f.repos.MCP.ChangeMessagingClient(f.ctx, line.actor.Account, line.actor.User, line.actor.Client,
		"", "", nil, MCPClientSettings{NoticeMembers: &members}); err != nil {
		t.Fatal(err)
	}
	client, err := f.repos.MCP.GetMessagingClient(f.ctx, line.actor.Account, line.actor.Client)
	if err != nil {
		t.Fatal(err)
	}
	checkSenderIdentityGrant(t, f, line.actor.Session, false)
	for _, legacy := range []bool{true, false} {
		authorized, pair := phoneEventSession(t, f, line, client, legacy)
		pair.CodeHash, pair.RefreshHash = "", pair.NextRefreshHash
		pair.NextRefreshHash, pair.AccessHash = uuid.NewString(), uuid.NewString()
		rotated, err := f.repos.MCP.ExchangeMessagingTokens(f.ctx, pair)
		if err != nil || !rotated.EventsAuthorized || rotated.SessionID != authorized.actor.Session {
			t.Fatal("token rotation changed the event grant", err)
		}
		checkSenderIdentityGrant(t, f, rotated.SessionID, !legacy)
		sub := eventTestSubscribe(t, f, authorized, uuid.NewString())
		eventTestMessage(t, f, authorized, "51900000001", true, nil)
		claims, err := f.repos.MCP.ClaimMCPEventDeliveries(f.ctx, 1)
		if err != nil || len(claims) != 1 {
			t.Fatal("missing delivery after rotation", err)
		}
		wantPhone, wantName, wantEmail := members[0].Phone, members[0].Name, email
		if legacy {
			wantPhone, wantName, wantEmail = "", "", ""
		}
		callback, err := f.repos.MCP.GetMCPEventPayload(f.ctx, claims[0].ID, claims[0].LeaseID)
		if err != nil || callback.SenderPhone != wantPhone || callback.SenderName != wantName || callback.SenderEmail != wantEmail {
			t.Fatal("callback ignored sender identity consent", err)
		}
		message, err := f.repos.MCP.GetMCPEventMessage(f.ctx, authorized.actor, claims[0].EventID)
		if err != nil || message.SenderPhone != wantPhone || message.SenderName != wantName || message.SenderEmail != wantEmail {
			t.Fatal("event read ignored sender identity consent", err)
		}
		if !legacy {
			// The preceding release disclosed the verified phone only.
			f.exec(t, `UPDATE mcp_event_session_grants SET include_member_services=false WHERE session_id=$1 AND account_id=$2`,
				authorized.actor.Session, authorized.actor.Account)
			message, err = f.repos.MCP.GetMCPEventMessage(f.ctx, authorized.actor, claims[0].EventID)
			if err != nil || message.SenderPhone != wantPhone || message.SenderName != "" || message.SenderEmail != "" {
				t.Fatal("old phone-only grant acquired profile access", err)
			}
		}
		if err := f.repos.MCP.UnsubscribeMCPEventSubscription(f.ctx, authorized.actor, sub.ID); err != nil {
			t.Fatal(err)
		}
	}
	checkSenderIdentityGrant(t, f, line.actor.Session, false)
}

func TestMCPEventsPhoneSetAdmissionAndRevocation(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := eventTestLine(t, f)
	old := line.actor
	eventTestSubscribe(t, f, line, "sub-before-list")
	single, err := f.repos.MCP.GetMessagingClient(f.ctx, old.Account, old.Client)
	if err != nil || len(single.EventsAuthorizedPhones) != 1 || single.EventsAuthorizedPhone != single.EventsAuthorizedPhones[0] || single.EventsGroupMentions {
		t.Fatal("single-number projection lost", err)
	}
	update := func(settings MCPClientSettings) error {
		t.Helper()
		return f.repos.MCP.ChangeMessagingClient(f.ctx, old.Account, old.User, old.Client, "", "", nil, settings)
	}
	get := func() *domain.MCPClient {
		t.Helper()
		client, err := f.repos.MCP.GetMessagingClient(f.ctx, old.Account, old.Client)
		if err != nil {
			t.Fatal(err)
		}
		return client
	}
	on, off := true, false
	numbers := make([]string, 20)
	for i := range numbers {
		numbers[i] = fmt.Sprintf("+519000000%02d", i+1)
	}
	duplicates := []string{numbers[0], "+51 (900) 000-001"}
	own := []string{numbers[0], "+51900000000"}
	tooMany := append(slices.Clone(numbers), "+51900000021")
	empty := []string{}
	for _, tc := range []struct {
		settings MCPClientSettings
		want     error
	}{
		{MCPClientSettings{EventsAuthorizedPhones: &duplicates}, domain.ErrMCPEventPhoneDuplicate},
		{MCPClientSettings{EventsAuthorizedPhones: &own}, ErrMCPEventSender},
		{MCPClientSettings{EventsAuthorizedPhones: &tooMany}, domain.ErrMCPEventPhoneLimit},
		{MCPClientSettings{EventsAuthorizedPhones: &empty}, domain.ErrMCPEventPhone},
		{MCPClientSettings{EventsAuthorizedPhones: &numbers, SendOnly: &off}, ErrMCPEventSharedProfile},
	} {
		if err := update(tc.settings); !errors.Is(err, tc.want) {
			t.Fatal("invalid change accepted", err)
		}
	}
	if c := get(); c.EventsRevision != single.EventsRevision || c.EventsStatus != "active" {
		t.Fatal("failed mutation affected existing consent")
	}
	profiles := make([]domain.MCPNoticeMember, len(numbers))
	for i, phone := range numbers {
		email := fmt.Sprintf("miembro%d@example.org", i)
		profiles[i] = domain.MCPNoticeMember{Name: fmt.Sprintf("Miembro %d", i), Phone: phone, Email: &email}
	}
	if err := update(MCPClientSettings{EventsAuthorizedPhones: &numbers, EventsRevision: &single.EventsRevision, NoticeMembers: &profiles}); err != nil {
		t.Fatal(err)
	}
	shared := get()
	if !slices.Equal(shared.EventsAuthorizedPhones, numbers) || shared.EventsAuthorizedPhone != "" || shared.EventsStatus != "pending" ||
		shared.EventsRevision != single.EventsRevision+2 || shared.SenderRevision != single.SenderRevision+1 {
		t.Fatal("incorrect transition to shared list")
	}
	if ok, err := f.repos.MCP.HasMCPEventGrant(f.ctx, old); err != nil || ok {
		t.Fatal("old session survived shared transition", err)
	}
	if err := update(MCPClientSettings{EventsAuthorizedPhone: &numbers[0]}); !errors.Is(err, ErrMCPEventSettingsConflict) {
		t.Fatal("old scalar editor replaced list", err)
	}
	if err := update(MCPClientSettings{EventsRevision: &single.EventsRevision, EventsEnabled: &off}); !errors.Is(err, ErrMCPEventSettingsConflict) {
		t.Fatal("stale editor replaced list", err)
	}
	if err := update(MCPClientSettings{SendOnly: &off}); !errors.Is(err, ErrMCPEventSharedProfile) {
		t.Fatal("shared reader accepted", err)
	}
	if _, err := f.db.Exec(f.ctx, `UPDATE mcp_clients SET events_enabled=false WHERE account_id=$1 AND id=$2`, old.Account, old.Client); !mcpPhoneConstraintError(err) {
		t.Fatal("legacy writer widened an event-only grant")
	}
	if _, err := f.db.Exec(f.ctx, `UPDATE mcp_clients SET events_authorized_phone='+12025550100' WHERE account_id=$1 AND id=$2`, old.Account, old.Client); err == nil {
		t.Fatal("legacy UPDATE replaced shared list")
	}
	if _, err := f.db.Exec(f.ctx, `UPDATE mcp_clients SET events_phone_list=array_append(events_phone_list,'+51900000021') WHERE account_id=$1 AND id=$2`, old.Account, old.Client); err == nil {
		t.Fatal("DB accepted a 21st number")
	}
	// Old screens do not disclose shared delivery. Their event grants have the
	// scalar default, which the new database must refuse for this profile.
	if _, err := f.db.Exec(f.ctx, `INSERT INTO mcp_event_code_grants(code_id,account_id,client_id,user_id,events_revision,device_id,epoch_id)
        VALUES(gen_random_uuid(),$1,$2,$3,$4,$5,$6)`, old.Account, old.Client, old.User, shared.EventsRevision, line.device, line.epoch); !mcpPhoneConstraintError(err) {
		t.Fatal("legacy event authorization was not rejected by the profile guard", err)
	}
	line, pair := phoneEventSession(t, f, line, shared, false)
	eventTestSubscribe(t, f, line, "sub-after-list")
	reversed := slices.Clone(numbers)
	slices.Reverse(reversed)
	reversed[0] = "+51 (900) 000-020"
	if err := update(MCPClientSettings{EventsAuthorizedPhones: &reversed}); err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(f.db); err != nil {
		t.Fatal("restart", err)
	}
	if c := get(); c.EventsRevision != shared.EventsRevision || c.EventsStatus != "active" || !slices.Equal(c.EventsAuthorizedPhones, numbers) {
		t.Fatal("restart or reformat disrupted existing consent")
	}
	// Both numbers are allowed, but the sender must own this exact direct chat.
	eventTestMessage(t, f, line, numbers[0][1:], true, func(m *domain.Message) { wrong := numbers[1][1:] + "@s.whatsapp.net"; m.FromJID = &wrong })
	eventTestMessage(t, f, line, "51900000021", true, nil)
	eventTestMessage(t, f, line, numbers[1][1:], false, nil)
	if eventTestCount(t, f) != 0 {
		t.Fatal("ineligible message reached Dot")
	}
	for _, number := range numbers {
		eventTestMessage(t, f, line, number[1:], true, nil)
	}
	if n := eventTestCount(t, f); n != 20 {
		t.Fatalf("want 20 unique authorized chats, got %d", n)
	}
	claimed, err := f.repos.MCP.ClaimMCPEventDeliveries(f.ctx, 2)
	if err != nil || len(claimed) != 1 {
		t.Fatal("expected one active lease per subscription", err)
	}
	first, err := f.repos.MCP.GetMCPEventMessage(f.ctx, line.actor, claimed[0].EventID)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.repos.MCP.FinishMCPEventDelivery(f.ctx, claimed[0].ID, claimed[0].LeaseID, "delivered", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	next, err := f.repos.MCP.ClaimMCPEventDeliveries(f.ctx, 2)
	if err != nil || len(next) != 1 {
		t.Fatal("second chat not delivered", err)
	}
	second, err := f.repos.MCP.GetMCPEventMessage(f.ctx, line.actor, next[0].EventID)
	if err != nil || first.ChatID == second.ChatID || first.SenderPhone == second.SenderPhone ||
		!slices.Contains(numbers, first.SenderPhone) || !slices.Contains(numbers, second.SenderPhone) {
		t.Fatal("mixed chat payloads", err)
	}
	for _, event := range []*MCPEventPayload{first, second} {
		expected := profiles[slices.Index(numbers, event.SenderPhone)]
		if event.SenderEmail != *expected.Email || event.SenderName != expected.Name {
			t.Fatal("event disclosed another member's profile")
		}
	}
	// A previous binary omits event_reply_id. It must never gain free sending.
	if _, err := f.db.Exec(f.ctx, `INSERT INTO mcp_direct_sends(id,account_id,client_id,user_id,session_id,idempotency_key,request_hash,chat_id,device_id,sender_epoch_id,sender_revision,reserved_at,state)
        VALUES(gen_random_uuid(),$1,$2,$3,$4,gen_random_uuid(),'x',$5,$6,$7,$8,NOW(),'sending')`, old.Account, old.Client, old.User, line.actor.Session, first.ChatID, line.device, line.epoch, shared.SenderRevision); !mcpPhoneConstraintError(err) {
		t.Fatal("legacy send accepted without an event", err)
	}
	subset := numbers[:19] // the scalar projection stays unchanged
	if err := update(MCPClientSettings{EventsAuthorizedPhones: &subset}); err != nil {
		t.Fatal(err)
	}
	if c := get(); c.EventsRevision != shared.EventsRevision+2 || c.EventsStatus != "pending" {
		t.Fatal("membership-only change failed to retire the subscription")
	}
	if _, err := f.repos.MCP.GetMCPEventMessage(f.ctx, line.actor, claimed[0].EventID); !errors.Is(err, ErrMCPEventUnauthorized) {
		t.Fatal("retired message is still visible", err)
	}
	var allClosed bool
	if err := f.db.QueryRow(f.ctx, `SELECT count(*) FILTER (WHERE status='cancelled')=19 AND count(*) FILTER (WHERE status='delivered')=1 FROM mcp_event_outbox WHERE account_id=$1`, old.Account).Scan(&allClosed); err != nil || !allClosed {
		t.Fatal("pending or leased deliveries survived a list change", err)
	}
	remaining := numbers[:1]
	if err := update(MCPClientSettings{EventsAuthorizedPhones: &remaining, SendOnly: &off}); err != nil {
		t.Fatal("could not opt back into an individual connection", err)
	}
	if _, err := f.repos.MCP.AuthenticateMessagingToken(f.ctx, pair.AccessHash, pair.Resource); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("a scoped reply token became a free send grant", err)
	}
	if err := update(MCPClientSettings{EventsGroupMentions: &on}); !errors.Is(err, ErrMCPEventSharedProfile) {
		t.Fatal("group permission granted alongside history", err)
	}
	if err := update(MCPClientSettings{EventsGroupMentions: &on, SendOnly: &on}); err != nil {
		t.Fatal(err)
	}
	if c := get(); !c.EventsGroupMentions || len(c.EventsAuthorizedPhones) != 1 || !c.SendOnly {
		t.Fatal("partial group edit lost existing phone")
	}
	_, pair = phoneEventSession(t, f, line, get(), false)
	if err := update(MCPClientSettings{EventsEnabled: &off}); err != nil {
		t.Fatal(err)
	}
	if c := get(); !c.EventsGroupMentions || c.EventsEnabled || len(c.EventsAuthorizedPhones) != 1 {
		t.Fatal("disabled Dot lost the saved configuration")
	}
	if _, err := f.repos.MCP.AuthenticateMessagingToken(f.ctx, pair.AccessHash, pair.Resource); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("disabled group token survived", err)
	}
}

func mcpPhoneConstraintError(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23514"
}

func TestMCPEventsPhoneListSerializesEditorsAndTenants(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := f.line(t, nil, "51900000000")
	other := f.line(t, nil, "51900000004")
	p := line.actor
	on := true
	phones := []string{"+51900000001", "+51900000002"}
	client, err := f.repos.MCP.CreateMessagingClient(f.ctx, p.Account, p.User, "Shared QA", "https://chatgpt.com/connector/oauth/phone-list",
		&MCPSenderSelection{DeviceID: line.device, EpochID: line.epoch}, MCPClientSettings{SendOnly: &on, EventsEnabled: &on, EventsAuthorizedPhones: &phones})
	if err != nil || !slices.Equal(client.EventsAuthorizedPhones, phones) || client.EventsAuthorizedPhone != "" || client.EventsGroupMentions {
		t.Fatal("list not saved on client creation", err)
	}
	if _, err := f.repos.MCP.GetMessagingClient(f.ctx, other.actor.Account, client.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("another account read authorized phones", err)
	}
	if err := f.repos.MCP.ChangeMessagingClient(f.ctx, other.actor.Account, other.actor.User, client.ID, "", "", nil, MCPClientSettings{EventsGroupMentions: &on}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("another account changed authorized groups", err)
	}
	results := make(chan error, 2)
	for _, last := range []string{"+51900000003", "+51900000005"} {
		go func(tail string) {
			list := []string{phones[0], tail}
			results <- f.repos.MCP.ChangeMessagingClient(f.ctx, p.Account, p.User, client.ID, "", "", nil, MCPClientSettings{EventsAuthorizedPhones: &list, EventsRevision: &client.EventsRevision})
		}(last)
	}
	a, b := <-results, <-results
	if !((a == nil && errors.Is(b, ErrMCPEventSettingsConflict)) || (b == nil && errors.Is(a, ErrMCPEventSettingsConflict))) {
		t.Fatal("exactly one simultaneous editor should save", a, b)
	}
	persisted, err := f.repos.MCP.GetMessagingClient(f.ctx, p.Account, client.ID)
	if err != nil || len(persisted.EventsAuthorizedPhones) != 2 || persisted.EventsRevision <= client.EventsRevision {
		t.Fatal("partial list or revision mismatch", err)
	}
	var private bool
	if err := f.db.QueryRow(f.ctx, `SELECT bool_and(metadata::text NOT LIKE '%51900000%') FROM mcp_audit_events WHERE client_id=$1`, client.ID).Scan(&private); err != nil || !private {
		t.Fatal("list leaked to audit", err)
	}
}
