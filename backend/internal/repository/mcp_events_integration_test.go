package repository

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/pkg/database"
)

func TestMCPEventsConcurrentDuplicateAndClaim(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := eventTestLine(t, f)
	eventTestSubscribe(t, f, line, "sub-concurrent")
	chat := f.chat(t, line, "51900000001@s.whatsapp.net", "QA concurrente")
	providerID := uuid.NewString()
	at := time.Now()
	writeStarted := time.Now()
	ctx, cancel := context.WithTimeout(f.ctx, 10*time.Second)
	defer cancel()
	ctx = WithMCPEventIncoming(WithCompanionSession(ctx, line.epoch.String()))

	const concurrent = 4
	start := make(chan struct{})
	results := make(chan error, concurrent)
	var writers sync.WaitGroup
	for i := 0; i < concurrent; i++ {
		writers.Add(1)
		go func() {
			defer writers.Done()
			<-start
			// Each call owns all mutable message fields. Only the provider's
			// immutable identity is shared, as with concurrent duplicate events.
			device := line.device
			jid, body, kind, status := "51900000001@s.whatsapp.net", "duplicado ficticio", "text", "received"
			message := &domain.Message{AccountID: line.actor.Account, DeviceID: &device, ChatID: chat,
				MessageID: providerID, FromJID: &jid, Body: &body, MessageType: &kind, Status: &status, Timestamp: at}
			results <- f.repos.Message.Create(ctx, message)
		}()
	}
	close(start)
	inserted, duplicates := 0, 0
	for i := 0; i < concurrent; i++ {
		select {
		case err := <-results:
			if err == nil {
				inserted++
			} else if errors.Is(err, pgx.ErrNoRows) {
				duplicates++
			} else {
				t.Fatalf("concurrent message write failed: %v", err)
			}
		case <-ctx.Done():
			t.Fatal("concurrent message writes exceeded the 10-second deadline")
		}
	}
	writers.Wait()
	writeElapsed := time.Since(writeStarted)
	t.Logf("concurrent duplicate writes completed in %s", writeElapsed)
	if inserted != 1 || duplicates != concurrent-1 {
		t.Fatalf("concurrent inserts=%d duplicates=%d", inserted, duplicates)
	}
	var messages int
	if err := f.db.QueryRow(ctx, `SELECT count(*) FROM messages WHERE account_id=$1 AND chat_id=$2 AND message_id=$3`, line.actor.Account, chat, providerID).Scan(&messages); err != nil {
		t.Fatal(err)
	}
	if messages != 1 || eventTestCount(t, f) != 1 {
		t.Fatal("concurrent duplicate ingestion created multiple messages or outbox entries")
	}

	type claimResult struct {
		deliveries []MCPEventDelivery
		err        error
		elapsed    time.Duration
	}
	claimStart := make(chan struct{})
	claims := make(chan claimResult, concurrent)
	var claimers sync.WaitGroup
	for i := 0; i < concurrent; i++ {
		claimers.Add(1)
		go func() {
			defer claimers.Done()
			<-claimStart
			started := time.Now()
			deliveries, err := f.repos.MCP.ClaimMCPEventDeliveries(ctx, 1)
			claims <- claimResult{deliveries: deliveries, err: err, elapsed: time.Since(started)}
		}()
	}
	claimStarted := time.Now()
	close(claimStart)
	total := 0
	seen := make(map[uuid.UUID]bool)
	for i := 0; i < concurrent; i++ {
		select {
		case result := <-claims:
			t.Logf("concurrent claim returned %d deliveries in %s", len(result.deliveries), result.elapsed)
			if result.err != nil {
				t.Fatalf("concurrent claim failed: %v", result.err)
			}
			for _, delivery := range result.deliveries {
				total++
				if seen[delivery.ID] || delivery.LeaseID == uuid.Nil {
					t.Fatal("concurrent claim duplicated a delivery or returned an invalid lease")
				}
				seen[delivery.ID] = true
			}
		case <-ctx.Done():
			t.Fatalf("concurrent claims exceeded the shared 10-second deadline: writes=%s claims=%s completed=%d/%d", writeElapsed, time.Since(claimStarted), i, concurrent)
		}
	}
	claimers.Wait()
	if total != 1 {
		t.Fatalf("concurrent claims returned %d deliveries, want exactly one", total)
	}
}

func eventTestLine(t *testing.T, f timeQueryFixture) timeQueryLine {
	t.Helper()
	line := f.line(t, nil, "51900000000")
	on := true
	phone := "+51900000001"
	err := f.repos.MCP.ChangeMessagingClient(f.ctx, line.actor.Account, line.actor.User, line.actor.Client, "", "", &MCPSenderSelection{DeviceID: line.device, EpochID: line.epoch}, MCPClientSettings{SendOnly: &on, EventsEnabled: &on, EventsAuthorizedPhone: &phone})
	if err != nil {
		t.Fatal(err)
	}
	line.actor.Session = uuid.New()
	f.exec(t, `INSERT INTO mcp_sessions(id,client_id,user_id,session_key_hash,scope,expires_at) VALUES($1::uuid,$2::uuid,$3::uuid,$1::uuid::text,'mcp:send',NOW()+INTERVAL '1 hour')`, line.actor.Session, line.actor.Client, line.actor.User)
	f.exec(t, `INSERT INTO mcp_event_session_grants(session_id,account_id,client_id,user_id,events_revision,device_id,epoch_id) SELECT $1::uuid,account_id,id,$2::uuid,events_revision,sender_device_id,sender_epoch_id FROM mcp_clients WHERE id=$3::uuid`, line.actor.Session, line.actor.User, line.actor.Client)
	return line
}

func eventTestSubscribe(t *testing.T, f timeQueryFixture, line timeQueryLine, id string) *MCPEventSubscription {
	t.Helper()
	sub, err := f.repos.MCP.UpsertMCPEventSubscription(f.ctx, line.actor, MCPEventSubscription{ID: id, CallbackURL: "https://receiver.example.invalid/" + id, SecretCiphertext: "encrypted-synthetic-secret", ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	return sub
}

func eventTestMessage(t *testing.T, f timeQueryFixture, line timeQueryLine, phone string, live bool, modify func(*domain.Message)) *domain.Message {
	t.Helper()
	jid := phone + "@s.whatsapp.net"
	chat := f.chat(t, line, jid, "QA")
	typeText, status, body := "text", "received", "mensaje ficticio"
	m := &domain.Message{AccountID: line.actor.Account, DeviceID: &line.device, ChatID: chat, MessageID: uuid.NewString(), FromJID: &jid, Body: &body, MessageType: &typeText, Status: &status, Timestamp: time.Now()}
	if modify != nil {
		modify(m)
	}
	ctx := WithCompanionSession(f.ctx, line.epoch.String())
	if live {
		ctx = WithMCPEventIncoming(ctx)
	}
	if err := f.repos.Message.Create(ctx, m); err != nil {
		t.Fatal(err)
	}
	return m
}

func eventTestCount(t *testing.T, f timeQueryFixture) int {
	t.Helper()
	var n int
	if err := f.db.QueryRow(f.ctx, `SELECT count(*) FROM mcp_event_outbox`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestMCPEventsFiltersBeforeOutboxAndDeduplicates(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := eventTestLine(t, f)
	eventTestSubscribe(t, f, line, "sub-test")
	other := eventTestMessage(t, f, line, "51900000002", true, nil)
	// Editing the Contact telephone cannot turn another provider sender into us.
	f.exec(t, `UPDATE contacts SET phone='+51900000001' WHERE id=(SELECT contact_id FROM chats WHERE id=$1)`, other.ChatID)
	eventTestMessage(t, f, line, "51900000002", true, nil)
	eventTestMessage(t, f, line, "51900000001", false, nil)
	eventTestMessage(t, f, line, "51900000001", true, func(m *domain.Message) { m.IsFromMe = true })
	eventTestMessage(t, f, line, "51900000001", true, func(m *domain.Message) { m.IsViewOnce = true })
	if n := eventTestCount(t, f); n != 0 {
		t.Fatalf("outsider/history/echo/private generated %d events", n)
	}
	select {
	case <-f.repos.MCP.EventDeliveriesReady():
		t.Fatal("filtered message woke delivery")
	default:
	}
	m := eventTestMessage(t, f, line, "51900000001", true, nil)
	select {
	case <-f.repos.MCP.EventDeliveriesReady():
	default:
		t.Fatal("missing wake after inserting an event")
	}
	ctx := WithMCPEventIncoming(WithCompanionSession(f.ctx, line.epoch.String()))
	if err := f.repos.Message.Create(ctx, m); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("duplicate: %v", err)
	}
	select {
	case <-f.repos.MCP.EventDeliveriesReady():
		t.Fatal("duplicate woke delivery")
	default:
	}
	if n := eventTestCount(t, f); n != 1 {
		t.Fatalf("expected single authorized event, got %d", n)
	}
	deliveries, err := f.repos.MCP.ClaimMCPEventDeliveries(f.ctx, 1)
	if err != nil || len(deliveries) != 1 {
		t.Fatalf("claim count=%d error=%v", len(deliveries), err)
	}
	d := deliveries[0]
	p, err := f.repos.MCP.GetMCPEventPayload(f.ctx, d.ID, d.LeaseID)
	if err != nil || p.MessageID != m.ID || p.Text != "mensaje ficticio" {
		t.Fatalf("payload error=%v", err)
	}
	if _, err = f.repos.MCP.GetMCPEventPayload(f.ctx, d.ID, uuid.New()); !errors.Is(err, ErrMCPEventUnauthorized) {
		t.Fatal("wrong lease read payload")
	}
	wrong := line.actor
	wrong.Client = uuid.New()
	if _, err = f.repos.MCP.GetMCPEventMessage(f.ctx, wrong, d.EventID); !errors.Is(err, ErrMCPEventUnauthorized) {
		t.Fatal("different connection read event")
	}
	f.exec(t, `UPDATE messages SET is_revoked=true WHERE id=$1`, m.ID)
	if _, err = f.repos.MCP.GetMCPEventPayload(f.ctx, d.ID, d.LeaseID); !errors.Is(err, ErrMCPEventUnauthorized) {
		t.Fatal("revoked message exposed")
	}
}

func TestMCPEventsDisableDoesNotRevokeSendOrReviveOnEnable(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := eventTestLine(t, f)
	eventTestSubscribe(t, f, line, "sub-toggle")
	eventTestMessage(t, f, line, "51900000001", true, nil)
	off, on := false, true
	if err := f.repos.MCP.ChangeMessagingClient(f.ctx, line.actor.Account, line.actor.User, line.actor.Client, "", "", nil, MCPClientSettings{EventsEnabled: &off}); err != nil {
		t.Fatal(err)
	}
	if ok, err := f.repos.MCP.HasMCPEventGrant(f.ctx, line.actor); err != nil || ok {
		t.Fatalf("events after off %v %v", ok, err)
	}
	var base string
	if err := f.db.QueryRow(f.ctx, `SELECT scope FROM mcp_active_chat_grants_v2 WHERE session_id=$1`, line.actor.Session).Scan(&base); err != nil || base != "mcp:send" {
		t.Fatalf("send grant lost: %q %v", base, err)
	}
	var state string
	if err := f.db.QueryRow(f.ctx, `SELECT status FROM mcp_event_outbox`).Scan(&state); err != nil || state != "cancelled" {
		t.Fatalf("pending delivery survived off: %q %v", state, err)
	}
	if err := f.repos.MCP.ChangeMessagingClient(f.ctx, line.actor.Account, line.actor.User, line.actor.Client, "", "", nil, MCPClientSettings{EventsEnabled: &on}); err != nil {
		t.Fatal(err)
	}
	if ok, err := f.repos.MCP.HasMCPEventGrant(f.ctx, line.actor); err != nil || ok {
		t.Fatalf("old consent revived: %v %v", ok, err)
	}
	f.exec(t, `UPDATE mcp_sessions SET expires_at=NOW()+INTERVAL '2 hours' WHERE id=$1`, line.actor.Session)
	if ok, _ := f.repos.MCP.HasMCPEventGrant(f.ctx, line.actor); ok {
		t.Fatal("refresh revived old consent")
	}
	if err := database.Migrate(f.db); err != nil {
		t.Fatal("repeat migration", err)
	}
	if ok, _ := f.repos.MCP.HasMCPEventGrant(f.ctx, line.actor); ok {
		t.Fatal("repeat migration revived consent")
	}
}

func TestMCPEventsSubscriptionConflictExpiryAndLease(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := eventTestLine(t, f)
	eventTestSubscribe(t, f, line, "sub-first")
	_, err := f.repos.MCP.UpsertMCPEventSubscription(f.ctx, line.actor, MCPEventSubscription{ID: "sub-other", CallbackURL: "https://receiver.example.invalid/other", SecretCiphertext: "encrypted", ExpiresAt: time.Now().Add(time.Hour)})
	if !errors.Is(err, ErrMCPEventConflict) {
		t.Fatalf("second destination: %v", err)
	}
	m := eventTestMessage(t, f, line, "51900000001", true, nil)
	ds, err := f.repos.MCP.ClaimMCPEventDeliveries(f.ctx, 1)
	if err != nil || len(ds) != 1 {
		t.Fatal("initial claim", err)
	}
	first := ds[0]
	if err = f.repos.MCP.FinishMCPEventDelivery(f.ctx, first.ID, uuid.New(), "delivered", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE mcp_event_outbox SET lease_until=NOW()-INTERVAL '1 second' WHERE message_id=$1`, m.ID)
	ds, err = f.repos.MCP.ClaimMCPEventDeliveries(f.ctx, 1)
	if err != nil || len(ds) != 1 || ds[0].LeaseID == first.LeaseID || ds[0].EventID != first.EventID {
		t.Fatal("lease recovery changed event identity", err)
	}
	if err = f.repos.MCP.FinishMCPEventDelivery(f.ctx, first.ID, first.LeaseID, "delivered", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	var status string
	if err = f.db.QueryRow(f.ctx, `SELECT status FROM mcp_event_outbox WHERE id=$1`, first.ID).Scan(&status); err != nil || status != "sending" {
		t.Fatal("stale worker finished new lease", err)
	}
	f.exec(t, `UPDATE mcp_event_subscriptions SET expires_at=NOW()-INTERVAL '1 second'`)
	if _, err = f.repos.MCP.GetMCPEventPayload(f.ctx, ds[0].ID, ds[0].LeaseID); !errors.Is(err, ErrMCPEventUnauthorized) {
		t.Fatal("expired subscription exposed payload")
	}
}

func TestMCPEventsLIDNeedsVerifiedAliasFromCurrentDeviceGeneration(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := eventTestLine(t, f)
	eventTestSubscribe(t, f, line, "sub-lid")
	lid := "90000000000001@lid"
	fromLID := func(m *domain.Message) { m.FromJID = &lid }
	eventTestMessage(t, f, line, "51900000001", true, fromLID)
	if n := eventTestCount(t, f); n != 0 {
		t.Fatal("unknown LID entered outbox")
	}
	if _, err := f.repos.Chat.EnsureWhatsAppIdentitySession(f.ctx, line.actor.Account, line.device, line.epoch.String()); err != nil {
		t.Fatal(err)
	}
	_, err := f.repos.Chat.ObserveWhatsAppPeersForSession(f.ctx, line.actor.Account, line.device, line.epoch.String(), []domain.WhatsAppPeerObservation{{JID: lid, LID: lid, PN: "51900000001@s.whatsapp.net", Source: "message", ReceivedAt: time.Now()}})
	if err != nil {
		t.Fatal(err)
	}
	eventTestMessage(t, f, line, "51900000001", true, fromLID)
	if n := eventTestCount(t, f); n != 1 {
		t.Fatalf("verified LID generated %d events", n)
	}
	// A stale alias, even if its digits match, cannot authorize another pairing.
	f.exec(t, `UPDATE whatsapp_identity_scopes SET session_generation=session_generation+1 WHERE account_id=$1 AND device_id=$2`, line.actor.Account, line.device)
	eventTestMessage(t, f, line, "51900000001", true, fromLID)
	if n := eventTestCount(t, f); n != 1 {
		t.Fatal("stale alias entered outbox")
	}
}

func TestMCPEventsAttachmentRequiresExactEventAndLiveConsent(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := eventTestLine(t, f)
	eventTestSubscribe(t, f, line, "sub-attachment")
	asset, err := f.repos.MediaAsset.Upsert(f.ctx, MediaAssetUpsert{AccountID: line.actor.Account, ContentHash: uuid.NewString(), ObjectKey: line.actor.Account.String() + "/media/qa.pdf", MediaType: "document", ContentType: "application/pdf", Filename: "qa.pdf", SizeBytes: 17})
	if err != nil {
		t.Fatal(err)
	}
	m := eventTestMessage(t, f, line, "51900000001", true, func(m *domain.Message) {
		kind, mime, name := "document", "application/pdf", "qa.pdf"
		size := int64(17)
		m.MessageType = &kind
		m.MediaAssetID = &asset.ID
		m.MediaMimetype = &mime
		m.MediaFilename = &name
		m.MediaSize = &size
	})
	ds, err := f.repos.MCP.ClaimMCPEventDeliveries(f.ctx, 1)
	if err != nil || len(ds) != 1 {
		t.Fatal("attachment claim", err)
	}
	d := ds[0]
	a, err := f.repos.MCP.GetMCPEventAttachment(f.ctx, line.actor, d.EventID, asset.ID)
	if err != nil || a.ObjectKey != asset.ObjectKey || a.SizeBytes != 17 {
		t.Fatal("attachment unavailable", err)
	}
	wrong := line.actor
	wrong.Account = uuid.New()
	if _, err = f.repos.MCP.GetMCPEventAttachment(f.ctx, wrong, d.EventID, asset.ID); !errors.Is(err, ErrMCPEventUnauthorized) {
		t.Fatal("cross-account attachment accessible")
	}
	if _, err = f.repos.MCP.GetMCPEventAttachment(f.ctx, line.actor, d.EventID, uuid.New()); !errors.Is(err, ErrMCPEventUnauthorized) {
		t.Fatal("arbitrary attachment accessible")
	}
	f.exec(t, `UPDATE messages SET media_deleted=true WHERE id=$1`, m.ID)
	if _, err = f.repos.MCP.GetMCPEventAttachment(f.ctx, line.actor, d.EventID, asset.ID); !errors.Is(err, ErrMCPEventUnauthorized) {
		t.Fatal("deleted attachment accessible")
	}
	p, err := f.repos.MCP.GetMCPEventPayload(f.ctx, d.ID, d.LeaseID)
	if err != nil || len(p.Attachments) != 1 || p.Attachments[0].Availability != "unavailable" {
		t.Fatal("deleted attachment incorrectly advertised", err)
	}
}

func TestMCPEventsNewConsentCannotReopenPreviousEvent(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := eventTestLine(t, f)
	eventTestSubscribe(t, f, line, "sub-renew")
	eventTestMessage(t, f, line, "51900000001", true, nil)
	ds, err := f.repos.MCP.ClaimMCPEventDeliveries(f.ctx, 1)
	if err != nil || len(ds) != 1 {
		t.Fatal("claim", err)
	}
	old := ds[0]
	if err = f.repos.MCP.FinishMCPEventDelivery(f.ctx, old.ID, old.LeaseID, "delivered", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, on := range []bool{false, true} {
		if err = f.repos.MCP.ChangeMessagingClient(f.ctx, line.actor.Account, line.actor.User, line.actor.Client, "", "", nil, MCPClientSettings{EventsEnabled: &on}); err != nil {
			t.Fatal(err)
		}
	}
	line.actor.Session = uuid.New()
	f.exec(t, `INSERT INTO mcp_sessions(id,client_id,user_id,session_key_hash,scope,expires_at) VALUES($1::uuid,$2::uuid,$3::uuid,$1::uuid::text,'mcp:send',NOW()+INTERVAL '1 hour')`, line.actor.Session, line.actor.Client, line.actor.User)
	f.exec(t, `INSERT INTO mcp_event_session_grants(session_id,account_id,client_id,user_id,events_revision,device_id,epoch_id) SELECT $1::uuid,account_id,id,$2::uuid,events_revision,sender_device_id,sender_epoch_id FROM mcp_clients WHERE id=$3::uuid`, line.actor.Session, line.actor.User, line.actor.Client)
	eventTestSubscribe(t, f, line, "sub-renew")
	if _, err = f.repos.MCP.GetMCPEventMessage(f.ctx, line.actor, old.EventID); !errors.Is(err, ErrMCPEventUnauthorized) {
		t.Fatal("old event reopened under new consent")
	}
}

// A deferred error occurs after the outbox INSERT. Neither an orphaned hint
// nor an event should survive the rolled-back message.
func TestMCPEventsCommitFailureDoesNotWake(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := eventTestLine(t, f)
	eventTestSubscribe(t, f, line, "sub-rollback")
	f.exec(t, `CREATE FUNCTION reject_event_commit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test rollback'; END $$`)
	f.exec(t, `CREATE CONSTRAINT TRIGGER rollback_event AFTER INSERT ON mcp_event_outbox DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION reject_event_commit()`)
	jid, body, kind, state := "51900000001@s.whatsapp.net", "test", "text", "received"
	msg := &domain.Message{AccountID: line.actor.Account, DeviceID: &line.device, ChatID: f.chat(t, line, jid, "QA"), MessageID: uuid.NewString(), FromJID: &jid, Body: &body, MessageType: &kind, Status: &state, Timestamp: time.Now()}
	ctx := WithMCPEventIncoming(WithCompanionSession(f.ctx, line.epoch.String()))
	if err := f.repos.Message.Create(ctx, msg); err == nil || !strings.Contains(err.Error(), "test rollback") {
		t.Fatal("deferred rollback did not run", err)
	}
	if eventTestCount(t, f) != 0 {
		t.Fatal("outbox survived rollback")
	}
	select {
	case <-f.repos.MCP.EventDeliveriesReady():
		t.Fatal("worker woke before commit")
	default:
	}
}

func TestMCPEventsReadFailureDoesNotCancelQueue(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := eventTestLine(t, f)
	eventTestSubscribe(t, f, line, "sub-read-failure")
	first := eventTestMessage(t, f, line, "51900000001", true, nil)
	second := eventTestMessage(t, f, line, "51900000001", true, nil)
	repo := f.repos.MCP
	items, err := repo.ClaimMCPEventDeliveries(f.ctx, 1)
	if err != nil || len(items) != 1 || items[0].ID != eventRecoveryState(t, f, first.ID).ID {
		t.Fatal("claim failed", err)
	}
	if err = repo.FinishMCPEventDelivery(f.ctx, items[0].ID, items[0].LeaseID, "failed", "database_timeout", time.Now()); err != nil {
		t.Fatal(err)
	}
	if n, err := repo.RetireInvalidMCPEvents(f.ctx); err != nil || n != 0 {
		t.Fatal("lost remaining queue after local timeout", err)
	}
	items, err = repo.ClaimMCPEventDeliveries(f.ctx, 1)
	if err != nil || len(items) != 1 || items[0].ID != eventRecoveryState(t, f, second.ID).ID {
		t.Fatal("following event blocked", err)
	}
}

func TestMCPEventsNativeSenderMustStillMatch(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := eventTestLine(t, f)
	eventTestSubscribe(t, f, line, "native-sender")
	const pn = "51900000001"
	const lid = "880000001@lid"
	incoming := func(m *domain.Message) { m.InboundLID = lid }
	f.exec(t, `INSERT INTO whatsapp_identity_scopes(account_id,device_id,session_fingerprint,session_generation) VALUES($1,$2,$3,1)`, line.actor.Account, line.device, line.epoch.String())
	f.exec(t, `INSERT INTO whatsapp_peer_identity_aliases(account_id,device_id,pn_jid,lid_jid,source,source_priority,received_at,session_generation)
        VALUES($1,$2,$3,$4,'history_contact',30,now(),1)`, line.actor.Account, line.device, pn+"@s.whatsapp.net", lid)
	eventTestMessage(t, f, line, pn, true, incoming)
	if eventTestCount(t, f) != 0 {
		t.Fatal("history-only alias authorized event")
	}
	f.exec(t, `UPDATE whatsapp_peer_identity_aliases SET observed_at=now(), source='message',source_priority=80 WHERE device_id=$1`, line.device)
	eventTestMessage(t, f, line, pn, true, incoming)
	if eventTestCount(t, f) != 1 {
		t.Fatal("direct event missing")
	}
	f.exec(t, `UPDATE whatsapp_peer_identity_aliases SET lid_jid='880000002@lid' WHERE device_id=$1`, line.device)
	eventTestMessage(t, f, line, pn, true, incoming)
	if eventTestCount(t, f) != 1 {
		t.Fatal("new person inherited old authorization")
	}
	var allowed bool
	if err := f.db.QueryRow(f.ctx, `SELECT EXISTS(SELECT FROM mcp_event_outbox o `+mcpEventMessageJoins+` WHERE `+mcpEventMessageEligible+`)`).Scan(&allowed); err != nil || allowed {
		t.Fatal("old event eligible after reassignment", err)
	}
	ctx := context.WithValue(f.ctx, mcpEventReplyKey{}, mcpEventReply{inboundLID: lid})
	if !MCPEventPeerMatches(ctx, lid) || MCPEventPeerMatches(ctx, "880000002@lid") {
		t.Fatal("event redirected")
	}
}
