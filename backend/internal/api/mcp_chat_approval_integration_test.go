package api

import (
	"context"
	"errors"
	"fmt"
	"io"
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
	exec(`INSERT INTO mcp_sessions(id,client_id,user_id,session_key_hash,scope,expires_at) VALUES($1,$2,$3,'synthetic','mcp:read mcp:send',NOW()+interval '1 hour')`, session, client, user)
	deviceOwner := uuid.New()
	epoch := uuid.New()
	exec(`INSERT INTO whatsapp_conversation_owners(id,account_id,own_lid,own_pn) VALUES($1,$2,'qa-owner@lid','15550100000@s.whatsapp.net')`, deviceOwner, account)
	exec(`INSERT INTO whatsapp_device_owner_epochs(id,account_id,device_id,owner_id,session_fingerprint) VALUES($1,$2,$3,$4,'qa-sender-fp')`, epoch, account, device, deviceOwner)
	exec(`UPDATE mcp_clients SET sender_device_id=$2,sender_owner_id=$3,sender_epoch_id=$4,sender_phone='+15550100000',sender_revision=1 WHERE id=$1`, client, device, deviceOwner, epoch)
	t.Run("device impact requires admin authority in the selected account", func(t *testing.T) {
		server := &Server{repos: repos}
		for _, tc := range []struct {
			actor, tenant uuid.UUID
			id            string
			status        int
			visible       bool
		}{
			{user, account, device.String(), 200, true},
			{user, account, uuid.NewString(), 200, false},
			{user, account, "invalid", 400, false},
			{user, other, device.String(), 403, false},
			{uuid.New(), account, device.String(), 403, false},
			{uuid.Nil, account, device.String(), 401, false},
		} {
			app := fiber.New()
			app.Get("/device-impact", func(c *fiber.Ctx) error {
				c.Locals("account_id", tc.tenant)
				c.Locals("user_id", tc.actor)
				return c.Next()
			}, server.messagingAdminMiddleware, server.handleMessagingDeviceImpact)
			res, err := app.Test(httptest.NewRequest("GET", "/device-impact?device_id="+tc.id, nil))
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(res.Body)
			res.Body.Close()
			if err != nil || res.StatusCode != tc.status || strings.Contains(string(body), client.String()) != tc.visible ||
				strings.Contains(string(body), "15550100000") || strings.Contains(string(body), session.String()) ||
				(tc.visible && res.Header.Get("Cache-Control") != "no-store") {
				t.Fatalf("unexpected device impact status or disclosure (%d)", res.StatusCode)
			}
		}
	})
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
	page, cursor, e := repos.MCPListChats(ctx, p, true, "all", "", 1, repository.MCPChatCursor{})
	if e != nil || len(page) != 1 || cursor == "" {
		t.Fatalf("chat pagination %d %v", len(page), e)
	}
	cr, e := repository.ParseMCPChatCursor(cursor)
	if e != nil {
		t.Fatal(e)
	}
	page2, cursor, e := repos.MCPListChats(ctx, p, true, "all", "", 1, cr)
	if e != nil || len(page2) != 1 || page2[0].ID == page[0].ID || cursor != "" {
		t.Fatalf("chat final page %v", e)
	}
	msgs, _, e := repos.MCPChatMessages(ctx, p, true, nil, "visible", 20, repository.MCPChatCursor{})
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
	msgs, next, e := repos.MCPChatMessages(ctx, p, true, &group.ID, "", 2, repository.MCPChatCursor{})
	if e != nil || len(msgs) != 2 || next == "" {
		t.Fatalf("history page %v", e)
	}
	cr, e = repository.ParseMCPChatCursor(next)
	if e != nil {
		t.Fatal(e)
	}
	rest, _, e := repos.MCPChatMessages(ctx, p, true, &group.ID, "", 2, cr)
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
		if _, _, e = repos.MCPChatMessages(ctx, p, false, &id, "", 10, repository.MCPChatCursor{}); e == nil {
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
		matches, _, err := repos.MCPListChats(ctx, p, true, "group", "Test group", 20, repository.MCPChatCursor{})
		if err != nil || len(matches) != 2 || matches[0].ID == matches[1].ID || matches[0].DeviceName == matches[1].DeviceName {
			t.Fatalf("two device labels %v", err)
		}
		for id, want := range map[uuid.UUID]string{group.ID: repository.OwnerGroupChannelKey(deviceOwner), independent.ID: repository.GroupChannelKey(second), chat.ID: repository.OwnerGroupChannelKey(deviceOwner)} {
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
		history, _, err := repos.MCPChatMessages(ctx, p, true, &independent.ID, "", 50, repository.MCPChatCursor{})
		if err != nil || len(history) != 0 {
			t.Fatal("device history mixed")
		}
	})
	t.Run("scoped sender labels and disappearing messages", func(t *testing.T) {
		for i, jid := range []string{"aa@lid", "aa@lid", "bb@lid"} {
			exec(`INSERT INTO messages(account_id,chat_id,message_id,from_jid,body,timestamp) VALUES($1,$2,$3,$4,'anonymousQA',$5)`, account, group.ID, fmt.Sprintf("anonymous-%d", i), jid, base.Add(time.Duration(i)*time.Second))
		}
		rows, _, err := repos.MCPChatMessages(ctx, p, true, &group.ID, "anonymousQA", 20, repository.MCPChatCursor{})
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
		rows, _, err = repos.MCPChatMessages(ctx, p, true, &chat.ID, "disappearingQA", 20, repository.MCPChatCursor{})
		if err != nil || len(rows) != 0 {
			t.Fatalf("expired body searchable %v", err)
		}
		if _, err = repos.MCPSendQuote(ctx, account, chat.ID, message.ID); err == nil {
			t.Fatal("expired quote available")
		}
	})
	s := &Server{repos: repos, services: service.NewServices(repos, nil, nil)}
	manual := func(c context.Context, ac, id uuid.UUID) (*domain.Device, error) {
		d, err := repos.Device.GetByID(c, id)
		if err != nil || !deviceBelongsToAccount(d, ac) || !deviceCanSendManual(d) {
			return nil, errors.New("offline synthetic device")
		}
		return d, nil
	}
	var sends atomic.Int32
	provider := func(c context.Context, d uuid.UUID, jid, body string, q *repository.MCPChatQuote) (*domain.Message, error) {
		from, ok := domain.MessageSendContextFrom(c)
		if !ok || from.OperationID == nil || from.BindingRevision == nil || from.Sender.UserID == nil || *from.Sender.UserID != user || from.Sender.Origin != "mcp" || from.DeviceSessionFingerprint != "qa-sender-fp" || d != device {
			return nil, errors.New("invalid synthetic transport context")
		}
		if err := domain.ValidateMessageSendAuthorization(c); err != nil {
			return nil, err
		}
		sends.Add(1)
		m := &domain.Message{AccountID: account, ChatID: from.ChatID, DeviceID: &d, MessageID: from.OperationID.String(), SendOperationID: from.OperationID, Sender: &from.Sender, Timestamp: time.Now(), IsFromMe: true, Body: &body, MessageType: strPtr("text")}
		if q != nil {
			if jid != group.JID || q.ProviderID != "1" || q.Author != "Autor grupal" || q.SenderJID != "qa@lid" || q.FromMe {
				return nil, errors.New("incorrect quote")
			}
			m.QuotedBody = strPtr(q.TransportBody())
			m.QuotedMessageID = &q.ProviderID
			m.QuotedSender = &q.SenderJID
			m.QuotedIsFromMe = &q.FromMe
		}
		return m, repos.Message.Create(c, m)
	}
	send := func(actor repository.MCPChatActor, key uuid.UUID, body string, transport mcpSendText) (*repository.MCPSendResult, error) {
		return s.sendMCPChatVia(ctx, actor, chat.ID, key, body, true, manual, nil, transport)
	}

	// Initialize the synthetic trial before racing requests on this account.
	if allowed, err := s.services.ChatGrantAccessAllowed(ctx, account); err != nil || !allowed {
		t.Fatalf("fixture subscription: %v", err)
	}
	t.Run("native file account storage and replay", func(t *testing.T) {
		testMCPChatFileDelivery(t, s, p, chat.ID, device, manual)
	})
	t.Run("verified connected line, new recipient and stable key", func(t *testing.T) {
		line, err := repos.MCPConnectedLine(ctx, p)
		if err != nil || line.Name != "Synthetic device" || line.Phone != "+15550100000" {
			t.Fatalf("unverified connected line: %v", err)
		}
		checks := 0
		phone := "+15550100009"
		lookup := func(c context.Context, d uuid.UUID, phones []string) ([]domain.WhatsAppCheckResult, error) {
			if len(phones) != 1 || phones[0] != phone || d != device {
				t.Fatal("wrong provider lookup")
			}
			checks++
			return []domain.WhatsAppCheckResult{{IsOnWhatsApp: true, Phone: phone, JID: "15550100009@s.whatsapp.net"}}, nil
		}
		key := uuid.New()
		newChat, err := s.resolveMCPSendPhoneVia(ctx, p, phone, key, lookup)
		if err != nil || newChat == uuid.Nil {
			t.Fatal("new recipient", err)
		}
		target, err := repos.MCPResolveSendTarget(ctx, p, newChat, false)
		if err != nil || target.DeviceID != device {
			t.Fatal("wrong connected sender", err)
		}
		operation := uuid.New()
		defer exec(`DELETE FROM mcp_direct_sends WHERE id=$1`, operation)
		if old, e := repos.MCPAdmitSend(ctx, p, target, operation, newChat, key, "synthetic", false); e != nil || old != nil {
			t.Fatal("admission", e)
		}
		again, err := s.resolveMCPSendPhoneVia(ctx, p, phone, key, lookup)
		if err != nil || again != newChat || checks != 1 {
			t.Fatal("phone retry called provider or changed chat", err)
		}
		record, err := repos.MCPFindSend(ctx, p, newChat, key, "synthetic")
		if err != nil || record == nil || record.OperationID != operation {
			t.Fatal("chat-ID retry did not recover phone operation", err)
		}
		if _, err = s.resolveMCPSendPhoneVia(ctx, p, "+15550100010", key, lookup); !errors.Is(err, repository.ErrMCPSendConflict) {
			t.Fatal("changed destination reused the key", err)
		}
		self, err := repos.Chat.GetOrCreate(ctx, account, device, "15550100000@s.whatsapp.net", "Synthetic self")
		if err != nil {
			t.Fatal(err)
		}
		list, _, err := repos.MCPListChats(ctx, p, false, "direct", "", 50, repository.MCPChatCursor{})
		if err != nil {
			t.Fatal(err)
		}
		verified := map[uuid.UUID]bool{newChat: false, self.ID: true}
		for _, item := range list {
			if want, ok := verified[item.ID]; ok {
				if item.ContactPhone == nil || item.IsSelfChat == nil || *item.IsSelfChat != want || (want && *item.ContactPhone != line.Phone) || (!want && *item.ContactPhone != phone) {
					t.Fatal("incorrect personal/recipient phone")
				}
				delete(verified, item.ID)
			}
		}
		if len(verified) != 0 {
			t.Fatal("private chats missing")
		}
		readonly := p
		readonly.Session = uuid.New()
		exec(`INSERT INTO mcp_sessions(id,client_id,user_id,session_key_hash,scope,expires_at) VALUES($1,$2,$3,'phone-readonly','mcp:read',now()+interval '1 hour')`, readonly.Session, client, user)
		if info, err := repos.MCPConnectedLine(ctx, readonly); err != nil || info.Phone != line.Phone {
			t.Fatal("read-only session cannot see its own selected line", err)
		}
		if _, err = s.resolveMCPSendPhoneVia(ctx, readonly, phone, uuid.New(), lookup); err == nil || checks != 1 {
			t.Fatal("read-only grant reached provider")
		}
		blockedPhone := "+15550100010"
		blockedJID := "15550100010@s.whatsapp.net"
		exec(`INSERT INTO contact_suppressions(account_id,identity_type,normalized_value) VALUES($1,'jid',$2)`, account, blockedJID)
		if _, err = s.resolveMCPSendPhoneVia(ctx, p, blockedPhone, uuid.New(), lookup); err == nil || checks != 1 {
			t.Fatal("suppressed recipient reached provider")
		}
		exec(`DELETE FROM contact_suppressions WHERE account_id=$1 AND normalized_value=$2`, account, blockedJID)
		mismatch := func(context.Context, uuid.UUID, []string) ([]domain.WhatsAppCheckResult, error) {
			return []domain.WhatsAppCheckResult{{IsOnWhatsApp: true, JID: "15550100011@s.whatsapp.net"}}, nil
		}
		if _, err = s.resolveMCPSendPhoneVia(ctx, p, blockedPhone, uuid.New(), mismatch); err == nil {
			t.Fatal("provider resolved a different recipient")
		}
		if c, err := repos.Chat.FindByDeviceJID(ctx, account, device, blockedJID); err != nil || c != nil {
			t.Fatal("an unverified or suppressed recipient acquired a chat", err)
		}
	})
	second := p
	second.Client = uuid.New()
	second.Session = uuid.New()
	exec(`INSERT INTO mcp_clients(id,account_id,name,token_hash,sender_device_id,sender_owner_id,sender_epoch_id,sender_phone,sender_revision)
	      SELECT $1,account_id,'second QA','second-unused',sender_device_id,sender_owner_id,sender_epoch_id,sender_phone,sender_revision FROM mcp_clients WHERE id=$2`, second.Client, client)
	exec(`INSERT INTO mcp_sessions(id,client_id,user_id,session_key_hash,scope,expires_at)
	      VALUES($1,$2,$3,'second synthetic','mcp:read mcp:send',NOW()+interval '1 hour')`, second.Session, second.Client, user)
	t.Run("duplicate deliveries and operation visibility", func(t *testing.T) {
		key := uuid.New()
		start := make(chan struct{})
		var wg sync.WaitGroup
		ids := make(chan uuid.UUID, 8)
		before := sends.Load()
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				result, err := send(p, key, "  same text\n", provider)
				if err != nil || result == nil {
					t.Errorf("duplicate: %v", err)
					return
				}
				ids <- result.OperationID
			}()
		}
		close(start)
		wg.Wait()
		close(ids)
		var id uuid.UUID
		for candidate := range ids {
			if id == uuid.Nil {
				id = candidate
			}
			if candidate != id {
				t.Error("duplicate operation")
			}
		}
		if sends.Load() != before+1 {
			t.Fatalf("provider calls=%d", sends.Load()-before)
		}
		res, err := repos.MCPSendStatus(ctx, p, id)
		if err != nil || res.State != "sent" || res.MessageID == nil {
			t.Fatalf("status: %+v %v", res, err)
		}
		if _, err := send(p, key, "same text", provider); !errors.Is(err, repository.ErrMCPSendConflict) {
			t.Fatalf("changed intent: %v", err)
		}
		actors := []repository.MCPChatActor{second, p, p, p}
		actors[1].User = uuid.New()
		actors[2].Account = other
		actors[3].Session = uuid.New()
		for _, actor := range actors {
			if _, err := repos.MCPSendStatus(ctx, actor, id); err == nil {
				t.Fatal("foreign operation disclosed")
			}
		}
		exec(`UPDATE mcp_sessions SET scope='mcp:read' WHERE id=$1`, session)
		if _, err := repos.MCPSendStatus(ctx, p, id); err == nil {
			t.Fatal("read-only grant read direct operation")
		}
		exec(`UPDATE mcp_sessions SET scope='mcp:read mcp:send' WHERE id=$1`, session)
	})

	t.Run("exact group, privacy and quoted reply", func(t *testing.T) {
		exec(`UPDATE chats SET whatsapp_owner_id=$3,binding_state='verified_continuity',binding_revision=4 WHERE account_id=$1 AND id=$2`, account, group.ID, deviceOwner)
		var original, hidden, foreign uuid.UUID
		for _, v := range []struct {
			chat     uuid.UUID
			provider string
			id       *uuid.UUID
		}{{group.ID, "1", &original}, {group.ID, "2", &hidden}, {chat.ID, "0", &foreign}} {
			if err := db.QueryRow(ctx, `SELECT id FROM messages WHERE account_id=$1 AND chat_id=$2 AND message_id=$3`, account, v.chat, v.provider).Scan(v.id); err != nil {
				t.Fatal(err)
			}
		}
		groupCheck := func(c context.Context, ac, d, ch uuid.UUID, jid string, _ []domain.MessageMention, required bool) (context.Context, error) {
			if ac != account || d != device || ch != group.ID || jid != group.JID || !required {
				return nil, errors.New("wrong group")
			}
			return c, nil
		}
		groupSend := func(id uuid.UUID, allowed bool, quote uuid.UUID) (*repository.MCPSendResult, error) {
			return s.sendMCPChatVia(ctx, p, group.ID, id, "QA group reply", allowed, manual, groupCheck, provider, quote)
		}
		before := sends.Load()
		for _, quote := range []uuid.UUID{hidden, foreign} {
			if _, err := groupSend(uuid.New(), true, quote); err == nil {
				t.Fatal("unsafe quote authorized")
			}
		}
		if _, err := groupSend(uuid.New(), false, original); err == nil {
			t.Fatal("groups disabled")
		}
		res, err := groupSend(uuid.New(), true, original)
		if err != nil || res.State != "sent" || sends.Load() != before+1 {
			t.Fatalf("group send: %+v %v", res, err)
		}
		rows, _, err := repos.MCPChatMessages(ctx, p, true, &group.ID, "QA group reply", 10, repository.MCPChatCursor{})
		if err != nil || len(rows) != 1 || rows[0].ReplyTo == nil || rows[0].ReplyTo.ID != original {
			t.Fatalf("persisted quote: %v", err)
		}
	})

	t.Run("suppressed contact and off-account chats cannot dispatch", func(t *testing.T) {
		exec(`INSERT INTO contact_suppressions(account_id,identity_type,normalized_value) VALUES($1,'jid',$2)`, account, chat.JID)
		defer exec(`DELETE FROM contact_suppressions WHERE account_id=$1 AND normalized_value=$2`, account, chat.JID)
		before := sends.Load()
		for _, dest := range []uuid.UUID{chat.ID, foreignChat, cloud} {
			_, err := s.sendMCPChatVia(ctx, p, dest, uuid.New(), "blocked", true, manual, nil, provider)
			var blocked *repository.MCPSendUnavailable
			if !errors.As(err, &blocked) {
				t.Fatalf("missing rejection: %v", err)
			}
		}
		if sends.Load() != before {
			t.Fatal("unauthorized destination reached provider")
		}
	})
	t.Run("authorization changes during preflight do not reserve or send", func(t *testing.T) {
		tests := []struct {
			name, change, restore string
			target                uuid.UUID
		}{
			{"sender changed and restored", `UPDATE mcp_clients SET sender_revision=sender_revision+2 WHERE id=$1`, "", client},
			{"offline", `UPDATE devices SET status='disconnected' WHERE id=$1`, `UPDATE devices SET status='connected' WHERE id=$1`, device},
			{"line epoch ended", `UPDATE whatsapp_device_owner_epochs SET ended_at=now() WHERE id=$1`, `UPDATE whatsapp_device_owner_epochs SET ended_at=NULL WHERE id=$1`, epoch},
			{"read-only consent", `UPDATE mcp_sessions SET scope='mcp:read' WHERE id=$1`, `UPDATE mcp_sessions SET scope='mcp:read mcp:send' WHERE id=$1`, session},
			{"revoked session", `UPDATE mcp_sessions SET status='closed' WHERE id=$1`, `UPDATE mcp_sessions SET status='active' WHERE id=$1`, session},
			{"billing suspended", `UPDATE subscriptions SET status='suspended' WHERE account_id=$1`, `UPDATE subscriptions SET status='active' WHERE account_id=$1`, account},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				key := uuid.New()
				before := sends.Load()
				guarded := func(c context.Context, d uuid.UUID, jid, body string, q *repository.MCPChatQuote) (*domain.Message, error) {
					exec(tc.change, tc.target)
					if tc.restore != "" {
						defer exec(tc.restore, tc.target)
					}
					return provider(c, d, jid, body, q)
				}
				_, err := send(p, key, "blocked", guarded)
				var rejected *repository.MCPSendUnavailable
				if !errors.As(err, &rejected) || sends.Load() != before {
					t.Fatalf("egress allowed: %v", err)
				}
				var count int
				if err := db.QueryRow(ctx, `SELECT count(*) FROM mcp_direct_sends WHERE idempotency_key=$1`, key).Scan(&count); err != nil || count != 0 {
					t.Fatalf("reserved for rejection: %d %v", count, err)
				}
			})
		}
	})
	t.Run("timeout after admission stays uncertain without resending", func(t *testing.T) {
		key := uuid.New()
		before := sends.Load()
		timeout := func(c context.Context, _ uuid.UUID, _, _ string, _ *repository.MCPChatQuote) (*domain.Message, error) {
			if err := domain.ValidateMessageSendAuthorization(c); err != nil {
				return nil, err
			}
			sends.Add(1)
			return nil, context.DeadlineExceeded
		}
		res, err := send(p, key, "timeout", timeout)
		if err != nil || res.State != "uncertain" {
			t.Fatalf("timeout: %+v %v", res, err)
		}
		retry, err := send(p, key, "timeout", provider)
		if err != nil || retry.State != "uncertain" || retry.OperationID != res.OperationID || sends.Load() != before+1 {
			t.Fatalf("uncertain replay: %+v %v", retry, err)
		}
	})
	t.Run("owner native PNG delivery", func(t *testing.T) {
		testMCPOwnerFileDelivery(t, s, p, manual)
	})
	t.Run("200 per rolling minute across connections", func(t *testing.T) {
		const accountLimit = 200
		const remaining = 8
		exec(`UPDATE mcp_direct_sends SET reserved_at=clock_timestamp()-interval '2 minutes' WHERE account_id=$1`, account)
		// Exercise concurrent admission at the rolling boundary without requiring
		// a burst of 200 provider calls to finish before their transport timeout.
		exec(`INSERT INTO mcp_direct_sends(id,account_id,client_id,user_id,session_id,idempotency_key,
		        request_hash,chat_id,device_id,sender_epoch_id,sender_revision,reserved_at,state)
		    SELECT gen_random_uuid(),account_id,id,$3,$4,gen_random_uuid(),sha256('synthetic'::bytea),
		        $5,sender_device_id,sender_epoch_id,sender_revision,now(),'sent'
		    FROM mcp_clients CROSS JOIN generate_series(1,$6::int) WHERE account_id=$1 AND id=$2`,
			account, client, user, session, chat.ID, accountLimit-remaining)
		keys := make([]uuid.UUID, remaining+1)
		actors := []repository.MCPChatActor{p, second}
		type outcome struct {
			i   int
			res *repository.MCPSendResult
			err error
		}
		out := make(chan outcome, len(keys))
		start := make(chan struct{})
		before := sends.Load()
		for i := range keys {
			keys[i] = uuid.New()
			go func(i int) {
				<-start
				res, err := send(actors[i%2], keys[i], "quota QA", provider)
				out <- outcome{i, res, err}
			}(i)
		}
		close(start)
		accepted, rejected, denied, successful := 0, 0, -1, -1
		for range keys {
			o := <-out
			var limit *repository.MCPRateLimitError
			switch {
			case o.err == nil && o.res != nil && o.res.State == "sent":
				accepted++
				successful = o.i
			case errors.As(o.err, &limit) && limit.RetryAfterSeconds >= 1 && limit.RetryAfterSeconds <= 60:
				rejected++
				denied = o.i
			default:
				t.Errorf("unexpected quota result: %+v %v", o.res, o.err)
			}
		}
		if accepted != remaining || rejected != 1 || sends.Load() != before+remaining {
			t.Fatalf("accepted=%d rejected=%d provider=%d", accepted, rejected, sends.Load()-before)
		}
		t.Run("another account still has a full budget", func(t *testing.T) {
			tenant := repository.MCPChatActor{Account: other, User: user, Client: uuid.New(), Session: uuid.New()}
			otherLine, otherOwner, otherEpoch := uuid.New(), uuid.New(), uuid.New()
			exec(`INSERT INTO user_accounts(user_id,account_id,role) VALUES ($1,$2,'admin')`, user, other)
			exec(`INSERT INTO devices(id,account_id,name,status) VALUES ($1,$2,'Other line','connected')`, otherLine, other)
			exec(`INSERT INTO whatsapp_conversation_owners(id,account_id,own_pn) VALUES ($1,$2,'15550100001@s.whatsapp.net')`, otherOwner, other)
			exec(`INSERT INTO whatsapp_device_owner_epochs(id,account_id,device_id,owner_id,session_fingerprint) VALUES ($1,$2,$3,$4,'qa-other')`, otherEpoch, other, otherLine, otherOwner)
			exec(`UPDATE chats SET device_id=$3,channel_key=clarin_device_chat_channel($1,$3) WHERE account_id=$1 AND id=$2`, other, foreignChat, otherLine)
			exec(`INSERT INTO mcp_clients(id,account_id,name,token_hash,sender_device_id,sender_owner_id,sender_epoch_id,sender_phone,sender_revision)
			      VALUES ($1,$2,'Other tenant','other-tenant-unused',$3,$4,$5,'+15550100001',1)`, tenant.Client, other, otherLine, otherOwner, otherEpoch)
			exec(`INSERT INTO mcp_sessions(id,client_id,user_id,session_key_hash,scope,expires_at)
			      VALUES ($1,$2,$3,'other-tenant','mcp:read mcp:send',NOW()+interval '1 hour')`, tenant.Session, tenant.Client, user)
			target, err := repos.MCPResolveSendTarget(ctx, tenant, foreignChat, false)
			if err != nil {
				t.Fatal(err)
			}
			id := uuid.New()
			if prior, err := repos.MCPAdmitSend(ctx, tenant, target, id, foreignChat, uuid.New(), "other", false); err != nil || prior != nil {
				t.Fatalf("another account throttled: %v", err)
			}
			exec(`UPDATE mcp_direct_sends SET reserved_at=NOW()-interval '3 minutes' WHERE id=$1`, id)
			res, err := repos.MCPSendStatus(ctx, tenant, id)
			if err != nil || res.State != "uncertain" {
				t.Fatalf("crash before response: %+v %v", res, err)
			}
		})
		if _, err := send(actors[successful%2], keys[successful], "quota QA", provider); err != nil || sends.Load() != before+remaining {
			t.Fatalf("quota on duplicate: %v", err)
		}
		var inWindow int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM mcp_direct_sends WHERE account_id=$1 AND reserved_at>clock_timestamp()-interval '60 seconds'`, account).Scan(&inWindow); err != nil || inWindow != accountLimit {
			t.Fatalf("window rows=%d %v", inWindow, err)
		}
		exec(`UPDATE mcp_direct_sends SET reserved_at=clock_timestamp()-interval '55 seconds' WHERE account_id=$1 AND idempotency_key=$2`, account, keys[successful])
		var limit *repository.MCPRateLimitError
		if _, err := send(actors[denied%2], keys[denied], "quota QA", provider); !errors.As(err, &limit) || limit.RetryAfterSeconds > 5 {
			t.Fatalf("window precise wait: %v", err)
		}
		exec(`UPDATE mcp_direct_sends SET reserved_at=clock_timestamp()-interval '60 seconds' WHERE account_id=$1 AND idempotency_key=$2`, account, keys[successful])
		res, err := send(actors[denied%2], keys[denied], "quota QA", provider)
		if err != nil || res.State != "sent" || sends.Load() != before+remaining+1 {
			t.Fatalf("rolling boundary retry: %+v %v", res, err)
		}
	})
	t.Run("legacy pending approvals are retired without a send", func(t *testing.T) {
		key, id := uuid.New(), uuid.New()
		before := sends.Load()
		exec(`INSERT INTO mcp_chat_approvals(id,account_id,session_id,client_id,user_id,chat_id,device_id,jid,binding_revision,chat_name,device_name,idempotency_key,request_hash,body)
			VALUES ($1,$2,$3,$4,$5,$6,$7,'12@s.whatsapp.net',1,'QA','QA',$8,'old','pending synthetic text')`, id, account, session, client, user, chat.ID, device, key)
		if err := database.Migrate(db); err != nil {
			t.Fatal(err)
		}
		var state, body string
		if err := db.QueryRow(ctx, `SELECT state,body FROM mcp_chat_approvals WHERE id=$1`, id).Scan(&state, &body); err != nil || state != "cancelled" || body != "" {
			t.Fatalf("legacy pending state: %q %v", state, err)
		}
		if op, err := repos.MCPFindSend(ctx, p, chat.ID, key, "pending synthetic text"); err != nil || op != nil || sends.Load() != before {
			t.Fatalf("legacy approval turned into direct operation: %v", err)
		}
	})
}
