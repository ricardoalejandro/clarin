package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

// Real PostgreSQL, message admission, worker and signing. Stop the clock at the
// HTTP transport boundary, before DNS, the remote response or any Dot execution.
func TestMCPEventCommitToWebhook(t *testing.T) {
	checkCommitToWebhook(t, false)
}

// Exercise the normal inbound path with a full shared directory and all three
// private-notice permissions. This must keep the original latency budget.
func TestMCPEventCommitToWebhookWithNotices(t *testing.T) {
	checkCommitToWebhook(t, true)
}

func checkCommitToWebhook(t *testing.T, withNotices bool) {
	if os.Getenv("MCP_TEST_DATABASE_URL") == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	h := newDotCompatibilityHarness(t, ctx, "https://qa.example.invalid", "synthetic-delivery-latency")
	client, err := h.registerClient(ctx, "https://chatgpt.com/connector/oauth/latency-"+uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	if withNotices {
		phones := make([]string, domain.MaxMCPEventPhones)
		members := make([]domain.MCPNoticeMember, len(phones))
		for i := range phones {
			phones[i] = fmt.Sprintf("+120255501%02d", i+1)
			email := fmt.Sprintf("equipo%d@example.invalid", i+1)
			members[i] = domain.MCPNoticeMember{Name: fmt.Sprintf("Integrante %d", i+1), Phone: phones[i], Email: &email}
		}
		yes := true
		settings := repository.MCPClientSettings{EventsAuthorizedPhones: &phones, NoticeMembers: &members,
			NoticeProactive: &yes, NoticeDelegated: &yes, NoticeTeam: &yes, NoticeConsent: &yes}
		if err := h.server.repos.MCP.ChangeMessagingClient(ctx, h.account, h.user, client.ID, "", "", nil, settings); err != nil {
			t.Fatal(err)
		}
	}
	actor := repository.MCPChatActor{Account: h.account, Client: client.ID, User: h.user, Session: uuid.New()}
	if _, err = h.db.Exec(ctx, `INSERT INTO mcp_sessions(id,client_id,user_id,session_key_hash,scope,expires_at)
		VALUES($1::uuid,$2,$3,$1::uuid::text,'mcp:send',NOW()+INTERVAL '1 hour')`, actor.Session, actor.Client, actor.User); err != nil {
		t.Fatal(err)
	}
	if _, err = h.db.Exec(ctx, `INSERT INTO mcp_event_session_grants(session_id,account_id,client_id,user_id,events_revision,device_id,epoch_id,include_sender_identity,include_member_services)
		SELECT $1,account_id,id,$2,events_revision,sender_device_id,sender_epoch_id,true,true FROM mcp_clients WHERE id=$3 AND account_id=$4`,
		actor.Session, actor.User, actor.Client, actor.Account); err != nil {
		t.Fatal(err)
	}
	if withNotices {
		if _, err = h.db.Exec(ctx, `INSERT INTO mcp_notice_grants(session_id,account_id,client_id,user_id,notice_revision)
			SELECT $1,account_id,id,$2,notice_revision FROM mcp_clients WHERE id=$3 AND account_id=$4`,
			actor.Session, actor.User, actor.Client, actor.Account); err != nil {
			t.Fatal(err)
		}
	}
	const callback = "https://receiver.example.invalid/dot"
	id := mcpEventSubscriptionID(actor, callback)
	secret, err := sealMCPEventSecret(h.server.jwtSecret, id, eventTestSecret)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.server.repos.MCP.UpsertMCPEventSubscription(ctx, actor, repository.MCPEventSubscription{
		ID: id, CallbackURL: callback, SecretCiphertext: secret, ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}

	if !withNotices {
		measureInboundMessages(t, ctx, h, actor, id, callback)
		return
	}

	// Keep the outgoing provider call pending on the very same private chat.
	// The webhook worker must still publish all inbound messages before that
	// call returns. Use real notice, recipient and account quota reservations.
	repos := h.server.repos
	d, err := repos.NoticeMembers(ctx, actor)
	if err != nil || len(d.Recipients) != domain.MaxMCPEventPhones {
		t.Fatal("incomplete notice directory", err)
	}
	var recipient uuid.UUID
	for _, member := range d.Recipients {
		if member.Name == "Integrante 1" {
			recipient = member.ID
		}
	}
	n, err := repos.PrepareNotice(ctx, actor, repository.NoticeInput{
		RecipientID: recipient, Key: uuid.New(), Body: "Test de prueba", Purpose: "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	measured := false
	send := func(sendCtx context.Context, p repository.MCPChatActor, chat, key uuid.UUID, body string, groups bool, replies ...uuid.UUID) (*repository.MCPSendResult, error) {
		target, err := repos.MCPResolveSendTarget(sendCtx, p, chat, groups)
		if err != nil {
			t.Fatal(err)
		}
		op := uuid.New()
		prior, err := repos.MCPAdmitSend(sendCtx, p, target, op, chat, key, body, groups)
		if err != nil || prior != nil {
			t.Fatal("notice reservation failed", err)
		}
		measureInboundMessages(t, ctx, h, actor, id, callback)
		measured = true
		return repos.MCPFinishSend(sendCtx, p, op, nil)
	}
	if _, err := repos.DispatchNotice(ctx, actor, n.ID, h.server.ResolveSendPhone, send); err != nil || !measured {
		t.Fatal("notice dispatch failed", err)
	}
}

func measureInboundMessages(t *testing.T, parent context.Context, h *dotCompatibilityHarness, actor repository.MCPChatActor, id, callback string) {
	t.Helper()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	type dispatch struct {
		at   time.Time
		Data struct {
			MessageID uuid.UUID `json:"message_id"`
		} `json:"data"`
	}
	const samples = 20
	observed := make(chan dispatch, samples+4)
	transport := mcpEventTestTransport(func(req *http.Request) (*http.Response, error) {
		d := dispatch{at: time.Now()}
		defer req.Body.Close()
		if req.Method != http.MethodPost || req.URL.String() != callback || req.Header.Get("webhook-signature") == "" ||
			req.Header.Get("X-MCP-Subscription-Id") != id || json.NewDecoder(req.Body).Decode(&d) != nil {
			t.Error("invalid signed webhook")
		}
		select {
		case observed <- d:
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
		return &http.Response{StatusCode: http.StatusNoContent, Body: http.NoBody}, nil
	})
	// Include the active receipt/typing worker in both latency scenarios.
	h.server.SendDotSignal = func(context.Context, uuid.UUID, uuid.UUID, string, string, string, bool) error { return nil }
	signalsDone := make(chan struct{})
	go func() {
		defer close(signalsDone)
		h.server.runDotActivity(ctx)
	}()
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.server.runEventDeliveryWorker(ctx, time.Minute, &http.Client{Transport: transport})
	}()
	defer func() {
		cancel()
		<-done
		<-signalsDone
	}()
	live := repository.WithMCPEventIncoming(repository.WithCompanionSession(ctx, h.epoch.String()))
	send := func() (uuid.UUID, time.Time) {
		t.Helper()
		author, body, kind, state := "12025550101@s.whatsapp.net", "synthetic", "text", "received"
		msg := &domain.Message{AccountID: h.account, DeviceID: &h.device, ChatID: h.chat, MessageID: uuid.NewString(),
			FromJID: &author, Body: &body, MessageType: &kind, Status: &state, Timestamp: time.Now()}
		start := time.Now()
		if err := h.server.repos.Message.Create(repository.WithMCPEventReceiptTime(live), msg); err != nil {
			t.Fatal(err)
		}
		return msg.ID, start
	}
	receive := func(want uuid.UUID) time.Time {
		t.Helper()
		select {
		case d := <-observed:
			if d.Data.MessageID != want {
				t.Fatal("unexpected, duplicate or out-of-order delivery")
			}
			return d.at
		case <-time.After(5 * time.Second):
			t.Fatal("no dispatch before fallback poll")
			return time.Time{}
		}
	}
	awaitAcknowledged := func(want int) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			var count int
			if err := h.db.QueryRow(ctx, `SELECT count(*) FROM mcp_event_outbox WHERE account_id=$1 AND subscription_id=$2
			AND status='delivered' AND delivered_at IS NOT NULL AND attempts=1`, actor.Account, id).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count == want {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("only %d events acknowledged on first attempt", count)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	durations := make([]time.Duration, samples)
	for i := range durations {
		messageID, start := send()
		durations[i] = receive(messageID).Sub(start)
		awaitAcknowledged(i + 1)
	}
	slices.Sort(durations)
	t.Logf("Message.Create to HTTP start, n=%d p50=%s p95=%s max=%s", samples, durations[9], durations[18], durations[19])
	if durations[18] >= 500*time.Millisecond {
		t.Errorf("p95 missed the 500ms target")
	}

	// A burst must drain in order, even when several wakeups are coalesced.
	var burst [4]uuid.UUID
	for i := range burst {
		burst[i], _ = send()
	}
	for _, messageID := range burst {
		receive(messageID)
	}
	awaitAcknowledged(samples + len(burst))
}
