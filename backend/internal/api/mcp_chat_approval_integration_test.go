package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/pkg/config"
	"github.com/naperu/clarin/pkg/database"
)

// Disposable PostgreSQL and a counting in-process provider. No live WhatsApp
// device, contact, or service credential is loaded by this test.
func TestMCPChatMessagingIntegration(t *testing.T) {
	if os.Getenv("CLARIN_RUN_MCP_CHAT_INTEGRATION") != "1" {
		t.Skip("requires disposable PostgreSQL")
	}
	u, e := url.Parse(os.Getenv("DATABASE_URL"))
	if e != nil || u.Host == "" {
		t.Fatal("disposable DATABASE_URL required")
	}
	ctx := context.Background()
	u.Path = "/postgres"
	admin, e := pgxpool.New(ctx, u.String())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(admin.Close)
	name := "clarin_qa_mcpchat_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, e = admin.Exec(ctx, "CREATE DATABASE "+name); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		if _, e := admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)"); e != nil {
			t.Error(e)
		}
	})
	u.Path = "/" + name
	db, e := pgxpool.New(ctx, u.String())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(db.Close)
	if e = database.Migrate(db); e != nil {
		t.Fatal(e)
	}
	repos := repository.NewRepositories(db)
	account, user, device, client, session, other := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, e := db.Exec(ctx, q, args...); e != nil {
			t.Fatal(e)
		}
	}
	exec(`INSERT INTO accounts(id,name) VALUES($1,'Synthetic QA'),($2,'Foreign QA')`, account, other)
	exec(`INSERT INTO users(id,account_id,username,email,password_hash) VALUES($1,$2,'qa','qa@example.invalid','unused')`, user, account)
	exec(`INSERT INTO user_accounts(user_id,account_id,role) VALUES($1,$2,'admin') ON CONFLICT(user_id,account_id) DO UPDATE SET role='admin'`, user, account)
	exec(`INSERT INTO devices(id,account_id,name,status) VALUES($1,$2,'Synthetic device','connected')`, device, account)
	exec(`INSERT INTO mcp_clients(id,account_id,name,token_hash,allow_write) VALUES($1,$2,'QA integration','unused',true)`, client, account)
	exec(`INSERT INTO mcp_sessions(id,client_id,user_id,session_key_hash,scope,expires_at) VALUES($1,$2,$3,'synthetic','mcp:read mcp:write',NOW()+interval '1 hour')`, session, client, user)
	deviceOwner := uuid.New()
	epoch := uuid.New()
	exec(`INSERT INTO whatsapp_conversation_owners(id,account_id,own_lid) VALUES($1,$2,'qa-owner@lid')`, deviceOwner, account)
	exec(`INSERT INTO whatsapp_device_owner_epochs(id,account_id,device_id,owner_id,session_fingerprint) VALUES($1,$2,$3,$4,'qa-sender-fp')`, epoch, account, device, deviceOwner)
	p := repository.MCPChatActor{Account: account, User: user, Client: client, Session: session}
	chat, e := repos.Chat.GetOrCreate(ctx, account, device, "12@s.whatsapp.net", "Test direct")
	if e != nil {
		t.Fatal(e)
	}
	t.Run("provider destination evidence is scoped to exact chat device and session", func(t *testing.T) {
		otherDevice := uuid.New()
		exec(`INSERT INTO devices(id,account_id,name) VALUES($1,$2,'second synthetic device')`, otherDevice, account)
		insertFacts := func(dev uuid.UUID, fp, lid string) {
			exec(`INSERT INTO whatsapp_identity_scopes(account_id,device_id,session_fingerprint,session_generation) VALUES($1,$2,$3,4)`, account, dev, fp)
			exec(`INSERT INTO whatsapp_peer_identity_aliases(account_id,device_id,pn_jid,lid_jid,source,source_priority,received_at,session_generation) VALUES($1,$2,$3,$4,'provider',1,NOW(),4)`, account, dev, chat.JID, lid)
		}
		read := func(ac, d, id uuid.UUID, rev int64, fp string) (string, error) {
			_, found, e := repos.Chat.MCPChatPeerPair(ctx, ac, d, id, rev, chat.JID, fp)
			return found, e
		}
		insertFacts(otherDevice, "foreign-session", "55@lid")
		if found, e := read(account, device, chat.ID, chat.BindingRevision, "qa"); e != nil || found != "" {
			t.Fatal("unrelated device alias used")
		}
		insertFacts(device, "qa", "88@lid")
		if found, e := read(account, device, chat.ID, chat.BindingRevision, "qa"); e != nil || found != "88@lid" {
			t.Fatalf("current scoped alias missing %v", e)
		}
		if found, e := read(account, device, chat.ID, chat.BindingRevision, "old"); e != nil || found != "" {
			t.Fatal("wrong session authorized")
		}
		for _, q := range []struct {
			a, d, c uuid.UUID
			r       int64
		}{{other, device, chat.ID, chat.BindingRevision}, {account, otherDevice, chat.ID, chat.BindingRevision}, {account, device, uuid.New(), chat.BindingRevision}, {account, device, chat.ID, chat.BindingRevision + 1}} {
			if _, e := read(q.a, q.d, q.c, q.r, "qa"); e == nil {
				t.Fatal("wrong chat binding authorized")
			}
		}
		exec(`UPDATE whatsapp_identity_scopes SET session_generation=5 WHERE account_id=$1 AND device_id=$2`, account, device)
		if found, e := read(account, device, chat.ID, chat.BindingRevision, "qa"); e != nil || found != "" {
			t.Fatal("old generation authorized")
		}
	})
	group, e := repos.Chat.GetOrCreateGroup(ctx, account, device, "11@g.us", "Test group")
	if e != nil {
		t.Fatal(e)
	}
	cloud, foreignChat := uuid.New(), uuid.New()
	foreignContact := uuid.New()
	exec(`INSERT INTO contacts(id,account_id,jid,name) VALUES($1,$2,'13@s.whatsapp.net','Foreign')`, foreignContact, other)
	exec(`INSERT INTO chats(id,account_id,contact_id,channel_key,jid,name) VALUES($1,$2,$5,'whatsapp_cloud_api:qa','12@s.whatsapp.net','Cloud'),($3,$4,$6,'whatsapp_web','13@s.whatsapp.net','Foreign')`, cloud, account, foreignChat, other, chat.ContactID, foreignContact)
	exec(`INSERT INTO chat_groups(account_id,chat_id,subject,membership_status,participants) VALUES($1,$2,'Test group','member','[{"jid":"qa@lid","name":"Autor grupal"}]'::jsonb) ON CONFLICT(account_id,chat_id) DO UPDATE SET subject=excluded.subject,participants=excluded.participants`, account, group.ID)
	base := time.Now().UTC().Truncate(time.Second)
	for i, m := range []struct {
		chat, account   uuid.UUID
		body            string
		hidden, revoked bool
	}{
		{chat.ID, account, "visible direct", false, false}, {group.ID, account, "visible group", false, false}, {group.ID, account, "visible secret once", true, false}, {group.ID, account, "visible revoked", false, true}, {cloud, account, "visible cloud", false, false}, {foreignChat, other, "visible foreign", false, false},
	} {
		exec(`INSERT INTO messages(account_id,chat_id,message_id,from_jid,body,is_from_me,is_view_once,is_revoked,timestamp) VALUES($1,$2,$3,'qa@lid',$4,false,$5,$6,$7)`, m.account, m.chat, fmt.Sprint(i), m.body, m.hidden, m.revoked, base)
	}
	page, cursor, e := repos.MCPListChats(ctx, account, true, "all", "", 1, repository.MCPChatCursor{})
	if e != nil || len(page) != 1 || cursor == "" {
		t.Fatalf("chat pagination %d %v", len(page), e)
	}
	cr, e := repository.ParseMCPChatCursor(cursor)
	if e != nil {
		t.Fatal(e)
	}
	page2, cursor, e := repos.MCPListChats(ctx, account, true, "all", "", 1, cr)
	if e != nil || len(page2) != 1 || page2[0].ID == page[0].ID || cursor != "" {
		t.Fatalf("chat final page %v", e)
	}
	msgs, _, e := repos.MCPChatMessages(ctx, account, true, nil, "visible", 20, repository.MCPChatCursor{})
	if e != nil || len(msgs) != 2 {
		t.Fatalf("global search %v count %d", e, len(msgs))
	}
	found := false
	for _, m := range msgs {
		if m.ChatID == group.ID {
			found = m.Author == "Autor grupal"
		}
	}
	if !found {
		t.Fatal("group sender projection missing")
	}
	msgs, next, e := repos.MCPChatMessages(ctx, account, true, &group.ID, "", 2, repository.MCPChatCursor{})
	if e != nil || len(msgs) != 2 || next == "" {
		t.Fatalf("history page %v", e)
	}
	cr, e = repository.ParseMCPChatCursor(next)
	if e != nil {
		t.Fatal(e)
	}
	rest, _, e := repos.MCPChatMessages(ctx, account, true, &group.ID, "", 2, cr)
	if e != nil || len(rest) != 1 {
		t.Fatalf("final history page %v", e)
	}
	hidden := 0
	for _, m := range append(msgs, rest...) {
		if m.Unavailable {
			hidden++
			if m.Body != "" {
				t.Fatal("private content returned")
			}
		}
	}
	if hidden != 2 {
		t.Fatal("hidden projection missing")
	}
	for _, id := range []uuid.UUID{foreignChat, cloud, group.ID} {
		if _, _, e = repos.MCPChatMessages(ctx, account, false, &id, "", 10, repository.MCPChatCursor{}); e == nil {
			t.Fatal("out-of-scope conversation returned")
		}
	}

	t.Run("same group name on two devices", func(t *testing.T) {
		second := uuid.New()
		exec(`INSERT INTO devices(id,account_id,name) VALUES($1,$2,'Synthetic other')`, second, account)
		independent, err := repos.Chat.GetOrCreateGroup(ctx, account, second, group.JID, "Test group")
		if err != nil || independent.ID == group.ID {
			t.Fatalf("group isolation %v", err)
		}
		matches, _, err := repos.MCPListChats(ctx, account, true, "group", "Test group", 20, repository.MCPChatCursor{})
		if err != nil || len(matches) != 2 || matches[0].ID == matches[1].ID || matches[0].DeviceName == matches[1].DeviceName {
			t.Fatalf("two device labels %v", err)
		}
		for id, want := range map[uuid.UUID]string{group.ID: repository.OwnerGroupChannelKey(deviceOwner), independent.ID: repository.GroupChannelKey(second), chat.ID: "whatsapp_web"} {
			var channel string
			if e := db.QueryRow(ctx, `SELECT channel_key FROM chats WHERE account_id=$1 AND id=$2`, account, id).Scan(&channel); e != nil || channel != want {
				t.Fatalf("unexpected provider fixture format %v", e)
			}
		}
		native, total, err := repos.Chat.GetByAccountIDWithFilters(ctx, account, domain.ChatFilter{ActorID: user, Provider: domain.DeviceProviderWhatsAppWeb, Limit: 20})
		if err != nil || total != 3 || len(native) != 3 {
			t.Fatalf("native WhatsApp Web chat list differs from MCP: total=%d err=%v", total, err)
		}
		wantIDs := map[uuid.UUID]bool{group.ID: true, independent.ID: true, chat.ID: true}
		for _, item := range native {
			if !wantIDs[item.ID] {
				t.Fatal("foreign, Cloud or duplicate native conversation")
			}
			delete(wantIDs, item.ID)
		}
		history, _, err := repos.MCPChatMessages(ctx, account, true, &independent.ID, "", 50, repository.MCPChatCursor{})
		if err != nil || len(history) != 0 {
			t.Fatal("device history mixed")
		}
	})
	t.Run("scoped sender labels and disappearing messages", func(t *testing.T) {
		for i, jid := range []string{"aa@lid", "aa@lid", "bb@lid"} {
			exec(`INSERT INTO messages(account_id,chat_id,message_id,from_jid,body,timestamp) VALUES($1,$2,$3,$4,'anonymousQA',$5)`, account, group.ID, fmt.Sprintf("anonymous-%d", i), jid, base.Add(time.Duration(i)*time.Second))
		}
		rows, _, err := repos.MCPChatMessages(ctx, account, true, &group.ID, "anonymousQA", 20, repository.MCPChatCursor{})
		if err != nil || len(rows) != 3 || rows[2].Author != rows[1].Author || rows[0].Author == rows[1].Author || !strings.HasPrefix(rows[0].Author, "Participante ") || strings.Contains(rows[0].Author, "lid") {
			t.Fatalf("anonymous group labels %v", err)
		}
		var otherLabel string
		if e := db.QueryRow(ctx, `SELECT mcp_chat_participant_label($1,$2,'aa@lid')`, account, uuid.New()).Scan(&otherLabel); e != nil || otherLabel == rows[2].Author {
			t.Fatal("sender identity linkable across chats")
		}
		expiry := base.Add(-time.Hour)
		message := &domain.Message{AccountID: account, ChatID: chat.ID, MessageID: "expiredQA", DeviceID: &device, Body: strPtr("disappearingQA"), MessageType: strPtr("text"), Timestamp: base}
		if e := repos.Message.Create(ctx, message); e != nil {
			t.Fatal(e)
		}
		message.MCPHideAfter = &expiry
		_ = repos.Message.Create(ctx, message) // provider replay can add privacy metadata
		rows, _, err = repos.MCPChatMessages(ctx, account, true, &chat.ID, "disappearingQA", 20, repository.MCPChatCursor{})
		if err != nil || len(rows) != 0 {
			t.Fatalf("expired body searchable %v", err)
		}
		if _, err = repos.MCPPrepareChat(ctx, p, chat.ID, uuid.New(), "reply", true, message.ID); err == nil {
			t.Fatal("expired quote available")
		}
	})
	prepare := func() (uuid.UUID, uuid.UUID) {
		t.Helper()
		k := uuid.New()
		id, e := repos.MCPPrepareChat(ctx, p, chat.ID, k, "  texto exacto\n", true)
		if e != nil {
			t.Fatal(e)
		}
		return id, k
	}
	id, key := prepare()
	if same, e := repos.MCPPrepareChat(ctx, p, chat.ID, key, "  texto exacto\n", true); e != nil || same != id {
		t.Fatalf("idempotent prepare %v", e)
	}
	if _, e := repos.MCPPrepareChat(ctx, p, chat.ID, key, "texto distinto", true); e == nil {
		t.Fatal("idempotency collision")
	}
	claims := service.JWTClaims{AccountID: account, UserID: user, Role: "admin", SessionID: "dashboard-session"}
	s := &Server{cfg: &config.Config{JWTSecret: "synthetic-qa-only"}, repos: repos, services: service.NewServices(repos, nil, nil)}
	manual := func(c context.Context, ac, id uuid.UUID) (*domain.Device, error) {
		d, e := repos.Device.GetByID(c, id)
		if e != nil || !deviceBelongsToAccount(d, ac) || !deviceCanSendManual(d) {
			return nil, fmt.Errorf("offline synthetic device")
		}
		return d, nil
	}
	var sends atomic.Int32
	var uncertain atomic.Bool
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		actor := claims
		switch c.Get("X-QA-Actor") {
		case "foreign":
			actor.AccountID = other
		case "other_user":
			actor.UserID = uuid.Nil
		case "other_session":
			actor.SessionID = "other"
		case "agent":
			actor.Role = "agent"
		}
		c.Locals("claims", &actor)
		return c.Next()
	})
	app.Get("/approvals/:id", s.handleMCPChatApproval)
	app.Post("/approvals/:id/decision", func(c *fiber.Ctx) error {
		return s.mcpChatDecisionWith(c, func(ctx context.Context, actor *service.JWTClaims, a *repository.MCPChatApproval) (string, *uuid.UUID) {
			return s.dispatchMCPChatVia(ctx, actor, a, manual, nil, func(deliver context.Context, d uuid.UUID, jid, body string, q *repository.MCPChatQuote) (*domain.Message, error) {
				if e := domain.ValidateMessageSendAuthorization(deliver); e != nil {
					return nil, e
				}
				sends.Add(1)
				sender, ok := domain.MessageSendContextFrom(deliver)
				if !ok || sender.DeviceSessionFingerprint != "qa-sender-fp" || sender.AccountID != account || sender.ChatID != chat.ID || sender.Sender.Origin != "mcp" || sender.Sender.UserID == nil || *sender.Sender.UserID != user || sender.OperationID == nil || *sender.OperationID != a.ID || !sender.DeferAttention || body != "  texto exacto\n" || d != device || jid != chat.JID {
					return nil, fmt.Errorf("incorrect dispatch context")
				}
				if uncertain.Load() {
					return nil, context.DeadlineExceeded
				}
				return &domain.Message{ID: uuid.New(), ChatID: chat.ID, AccountID: account}, nil
			})
		})
	})
	type response struct {
		Approval repository.MCPChatApproval `json:"approval"`
		Token    string                     `json:"csrf_token"`
	}
	request := func(method string, ref uuid.UUID, actor, body, token string) (int, response, error) {
		path := "/approvals/" + ref.String()
		if method == "POST" {
			path += "/decision"
		}
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-QA-Actor", actor)
		req.Header.Set("X-MCP-CSRF", token)
		reply, e := app.Test(req, -1)
		if e != nil {
			return 0, response{}, e
		}
		defer reply.Body.Close()
		var result response
		if reply.StatusCode == 200 {
			e = json.NewDecoder(reply.Body).Decode(&result)
		}
		return reply.StatusCode, result, e
	}
	code, review, e := request("GET", id, "", "", "")
	if e != nil || code != 200 || review.Approval.Body != "  texto exacto\n" || review.Token == "" || sends.Load() != 0 {
		t.Fatalf("preview %d %v", code, e)
	}
	for _, try := range []struct{ actor, token string }{{"foreign", review.Token}, {"agent", review.Token}, {"other_user", review.Token}, {"other_session", review.Token}, {"", "fake"}} {
		code, _, e = request("POST", id, try.actor, `{"decision":"approve"}`, try.token)
		if e != nil || code < 400 {
			t.Fatalf("scope/csrf %d %v", code, e)
		}
	}
	exec(`UPDATE subscriptions SET status='suspended' WHERE account_id=$1`, account)
	code, _, e = request("GET", id, "", "", "")
	if e != nil || code != 403 {
		t.Fatalf("suspended preview %d %v", code, e)
	}
	code, _, e = request("POST", id, "", `{"decision":"approve"}`, review.Token)
	if e != nil || code != 403 {
		t.Fatalf("suspended decision %d %v", code, e)
	}
	exec(`UPDATE subscriptions SET status='active' WHERE account_id=$1`, account)
	if sends.Load() != 0 {
		t.Fatal("forged confirmation sent")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, _, e := request(http.MethodPost, id, "", `{"decision":"approve"}`, review.Token)
			if e != nil || code != 200 {
				t.Errorf("duplicate approval %d %v", code, e)
			}
		}()
	}
	wg.Wait()
	code, result, e := request("GET", id, "", "", "")
	if e != nil || code != 200 || result.Approval.State != "sent" || result.Approval.Body != "" || sends.Load() != 1 {
		t.Fatalf("once/terminal %d %v", code, e)
	}
	t.Run("quoted group message and per-destination guards", func(t *testing.T) {
		owner := deviceOwner
		exec(`UPDATE chats SET whatsapp_owner_id=$3,binding_state='verified_continuity',binding_revision=4 WHERE account_id=$1 AND id=$2`, account, group.ID, owner)
		var original, hidden, foreign uuid.UUID
		for _, v := range []struct {
			a, c uuid.UUID
			id   string
			dst  *uuid.UUID
		}{{account, group.ID, "1", &original}, {account, group.ID, "2", &hidden}, {account, chat.ID, "0", &foreign}} {
			if e := db.QueryRow(ctx, `SELECT id FROM messages WHERE account_id=$1 AND chat_id=$2 AND message_id=$3`, v.a, v.c, v.id).Scan(v.dst); e != nil {
				t.Fatal(e)
			}
		}
		for _, quoted := range []uuid.UUID{hidden, foreign} {
			if _, e := repos.MCPPrepareChat(ctx, p, group.ID, uuid.New(), "result", true, quoted); e == nil {
				t.Fatal("unsafe citation")
			}
		}
		if _, e := repos.MCPPrepareChat(ctx, p, group.ID, uuid.New(), "result", false, original); e == nil {
			t.Fatal("group feature disabled")
		}
		key := uuid.New()
		ref, e := repos.MCPPrepareChat(ctx, p, group.ID, key, "result", true, original)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = repos.MCPPrepareChat(ctx, p, group.ID, key, "result", true); e == nil {
			t.Fatal("changed quote reused key")
		}
		a, e := repos.MCPGetApproval(ctx, account, user, ref, &client, &session)
		if e != nil || a.ReplyTo == nil || a.ReplyTo.Author != "Autor grupal" || a.ReplyTo.Body != "visible group" {
			t.Fatalf("quote preview %v", e)
		}
		claimed, e := repos.MCPClaimApproval(ctx, account, user, ref, true)
		if e != nil || !claimed {
			t.Fatalf("group claim %v", e)
		}
		var checks, calls int
		groupCheck := func(ctx context.Context, ac, dev, ch uuid.UUID, jid string, _ []domain.MessageMention, requires bool) (context.Context, error) {
			checks++
			if ac != account || dev != device || ch != group.ID || jid != group.JID || !requires {
				return nil, fmt.Errorf("invalid group validation")
			}
			return ctx, nil
		}
		send := func(ctx context.Context, dev uuid.UUID, jid, body string, q *repository.MCPChatQuote) (*domain.Message, error) {
			calls++
			if dev != device || jid != group.JID || q == nil || q.ProviderID != "1" || q.SenderJID != "qa@lid" || q.Author != "Autor grupal" || q.FromMe {
				return nil, fmt.Errorf("wrong quoted participant")
			}
			sender := q.SenderJID
			fromMe := q.FromMe
			quotedBody := q.TransportBody()
			msg := &domain.Message{AccountID: account, ChatID: group.ID, DeviceID: &device, MessageID: "qa-outbound-reply", Timestamp: base.Add(time.Second), IsFromMe: true, Body: &body, MessageType: strPtr("text"), QuotedBody: &quotedBody, QuotedMessageID: &q.ProviderID, QuotedSender: &sender, QuotedIsFromMe: &fromMe}
			e := repos.Message.Create(ctx, msg)
			return msg, e
		}
		state, mid := s.dispatchMCPChatVia(ctx, &claims, a, manual, groupCheck, send)
		if state != "sent" || mid == nil || checks != 1 || calls != 1 {
			t.Fatalf("group dispatch state=%s checks=%d sends=%d", state, checks, calls)
		}
		// Recheck right at provider egress even if an external lease delayed it after dispatch.
		delayed, e := repos.MCPPrepareChat(ctx, p, group.ID, uuid.New(), "delayed", true)
		if e != nil {
			t.Fatal(e)
		}
		waiting, e := repos.MCPGetApproval(ctx, account, user, delayed, nil, nil)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = repos.MCPClaimApproval(ctx, account, user, delayed, true); e != nil {
			t.Fatal(e)
		}
		delayedState, _ := s.dispatchMCPChatVia(ctx, &claims, waiting, manual, groupCheck, func(ctx context.Context, dev uuid.UUID, jid, body string, q *repository.MCPChatQuote) (*domain.Message, error) {
			exec(`UPDATE mcp_clients SET allow_write=FALSE WHERE id=$1`, client)
			return nil, domain.ValidateMessageSendAuthorization(ctx)
		})
		exec(`UPDATE mcp_clients SET allow_write=TRUE WHERE id=$1`, client)
		// The approved body must still be held back if billing access changes
		// after the initial check, immediately before contacting the provider.
		blockedState, _ := s.dispatchMCPChatVia(ctx, &claims, waiting, manual, groupCheck, func(c context.Context, _ uuid.UUID, _, _ string, _ *repository.MCPChatQuote) (*domain.Message, error) {
			exec(`UPDATE subscriptions SET status='suspended' WHERE account_id=$1`, account)
			if authErr := domain.ValidateMessageSendAuthorization(c); authErr != nil {
				return nil, authErr
			}
			t.Fatal("suspended grant reached the provider")
			return nil, nil
		})
		exec(`UPDATE subscriptions SET status='active' WHERE account_id=$1`, account)
		if blockedState != "failed" {
			t.Fatalf("subscription egress status %s", blockedState)
		}
		if delayedState != "failed" {
			t.Fatal("egress revocation missed")
		}
		if e = repos.MCPFinishApproval(ctx, account, user, ref, state, mid); e != nil {
			t.Fatal(e)
		}
		reloaded, _, e := repos.MCPChatMessages(ctx, account, true, &group.ID, "result", 10, repository.MCPChatCursor{})
		if e != nil || len(reloaded) != 1 || reloaded[0].ReplyTo == nil || reloaded[0].ReplyTo.ID != original || reloaded[0].ReplyTo.Author != "Autor grupal" {
			t.Fatalf("quote after reload %v", e)
		}
		changed, e := repos.MCPPrepareChat(ctx, p, group.ID, uuid.New(), "never send", true, original)
		if e != nil {
			t.Fatal(e)
		}
		a, e = repos.MCPGetApproval(ctx, account, user, changed, nil, nil)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = repos.MCPClaimApproval(ctx, account, user, changed, true); e != nil {
			t.Fatal(e)
		}
		exec(`UPDATE messages SET is_revoked=TRUE WHERE id=$1 AND account_id=$2`, original, account)
		state, _ = s.dispatchMCPChatVia(ctx, &claims, a, manual, groupCheck, send)
		if state != "failed" || calls != 1 {
			t.Fatal("revoked original sent")
		}
		reloaded, _, e = repos.MCPChatMessages(ctx, account, true, &group.ID, "result", 10, repository.MCPChatCursor{})
		if e != nil || len(reloaded) != 1 || reloaded[0].ReplyTo != nil {
			t.Fatal("cached revoked quote leaked")
		}
		race, e := repos.MCPPrepareChat(ctx, p, group.ID, uuid.New(), "race", true)
		if e != nil {
			t.Fatal(e)
		}
		a, e = repos.MCPGetApproval(ctx, account, user, race, nil, nil)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = repos.MCPClaimApproval(ctx, account, user, race, true); e != nil {
			t.Fatal(e)
		}
		state, _ = s.dispatchMCPChatVia(ctx, &claims, a, manual, func(c context.Context, ac, dev, ch uuid.UUID, j string, m []domain.MessageMention, r bool) (context.Context, error) {
			exec(`UPDATE mcp_clients SET allow_write=FALSE WHERE id=$1`, client)
			return c, nil
		}, send)
		if state != "failed" || calls != 1 {
			t.Fatal("revoked during group safety check")
		}
		exec(`UPDATE mcp_clients SET allow_write=TRUE WHERE id=$1`, client)
	})
	t.Run("re-pairing and historical approvals never change the sending identity", func(t *testing.T) {
		otherOwner := uuid.New()
		exec(`INSERT INTO whatsapp_conversation_owners(id,account_id,own_lid) VALUES($1,$2,'qa-new-owner@lid')`, otherOwner, account)
		for _, newOwner := range []uuid.UUID{deviceOwner, otherOwner} {
			ref, _ := prepare()
			_, preview, e := request("GET", ref, "", "", "")
			if e != nil || preview.Approval.SenderUnavailable {
				t.Fatalf("initial sender proof %v", e)
			}
			exec(`UPDATE whatsapp_device_owner_epochs SET ended_at=NOW() WHERE id=$1`, epoch)
			newEpoch := uuid.New()
			exec(`INSERT INTO whatsapp_device_owner_epochs(id,account_id,device_id,owner_id,session_fingerprint) VALUES($1,$2,$3,$4,$5)`, newEpoch, account, device, newOwner, newEpoch.String())
			before := sends.Load()
			_, unavailable, e := request("GET", ref, "", "", "")
			if e != nil || !unavailable.Approval.SenderUnavailable {
				t.Fatal("changed sender visible as current")
			}
			code, review, e := request("POST", ref, "", `{"decision":"approve"}`, preview.Token)
			if e != nil || code != 200 || review.Approval.State != "failed" || sends.Load() != before {
				t.Fatalf("changed origin dispatched %d %v", code, e)
			}
			exec(`UPDATE whatsapp_device_owner_epochs SET ended_at=NOW() WHERE id=$1`, newEpoch)
			exec(`UPDATE whatsapp_device_owner_epochs SET ended_at=NULL WHERE id=$1`, epoch)
			_, review, e = request("GET", ref, "", "", "")
			if e != nil || review.Approval.State != "failed" {
				t.Fatal("failed approval revived")
			}
		}
		ref, _ := prepare()
		exec(`UPDATE mcp_chat_approvals SET sender_owner_id=NULL,sender_epoch_id=NULL WHERE id=$1`, ref)
		_, preview, _ := request("GET", ref, "", "", "")
		before := sends.Load()
		_, out, e := request("POST", ref, "", `{"decision":"approve"}`, preview.Token)
		if e != nil || out.Approval.State != "failed" || sends.Load() != before {
			t.Fatal("legacy unbound approval authorized")
		}
	})
	for _, decision := range []string{"cancel", "expire", "uncertain", "revoke"} {
		ref, _ := prepare()
		_, v, _ := request("GET", ref, "", "", "")
		switch decision {
		case "cancel":
			_, v, e = request("POST", ref, "", `{"decision":"cancel"}`, v.Token)
			if e != nil || v.Approval.State != "cancelled" {
				t.Fatal("cancel")
			}
		case "expire":
			exec(`UPDATE mcp_chat_approvals SET expires_at=NOW()-interval '1 second' WHERE id=$1`, ref)
			_, v, e = request("POST", ref, "", `{"decision":"approve"}`, v.Token)
			if e != nil || v.Approval.State != "expired" {
				t.Fatal("expiry")
			}
			if e = repos.MCPExpireChatDrafts(ctx); e != nil {
				t.Fatal(e)
			}
			var blank bool
			if e = db.QueryRow(ctx, `SELECT body='' AND state='expired' FROM mcp_chat_approvals WHERE id=$1`, ref).Scan(&blank); e != nil || !blank {
				t.Fatal("expired plaintext retention")
			}
		case "uncertain":
			uncertain.Store(true)
			for range 2 {
				_, result, e = request("POST", ref, "", `{"decision":"approve"}`, v.Token)
				if e != nil || result.Approval.State != "uncertain" {
					t.Fatal("uncertain state")
				}
			}
		case "revoke":
			exec(`UPDATE mcp_sessions SET status='closed' WHERE id=$1`, session)
			code, _, e = request("POST", ref, "", `{"decision":"approve"}`, v.Token)
			if e != nil || code != 404 {
				t.Fatalf("revoked %d %v", code, e)
			}
		}
	}
	if sends.Load() != 2 {
		t.Fatalf("sent %d times", sends.Load())
	}
}
