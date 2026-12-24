package whatsapp

import (
	"context"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/pkg/database"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func privateHistoryFixture(t *testing.T) (*DevicePool, *DeviceInstance, *pgxpool.Pool, context.Context) {
	t.Helper()
	raw := os.Getenv("INTEGRITY_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("requires isolated integrity database")
	}
	if u, err := url.Parse(raw); err != nil || u.Path != "/program_survey_integrity_test" {
		t.Fatal("requires disposable program_survey_integrity_test")
	}
	db, err := pgxpool.New(t.Context(), raw)
	if err != nil {
		t.Fatal("opening test database")
	}
	t.Cleanup(db.Close)
	if err = database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	p, d := workFixture()
	p.repos = repository.NewRepositories(db)
	d.Client.Store.LID = types.NewJID("745217", types.HiddenUserServer)
	d.Status = domain.DeviceStatusConnected
	d.ReceiveMessages = true
	if _, err = db.Exec(t.Context(), "INSERT INTO accounts(id,name) VALUES($1,'Synthetic private sync')", d.AccountID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		p.cancelSessionWork(d)
		if _, err := db.Exec(context.Background(), "DELETE FROM accounts WHERE id=$1", d.AccountID); err != nil {
			t.Error(err)
		}
	})
	if _, err = db.Exec(t.Context(), "INSERT INTO devices(id,account_id,name,jid,status) VALUES($1,$2,'Synthetic',$3,'connected')", d.ID, d.AccountID, d.Client.Store.ID.String()); err != nil {
		t.Fatal(err)
	}
	ctx, finish, err := p.startSessionWork(t.Context(), d)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(finish)
	_, fp := d.companionIdentity()
	if _, err = p.repos.Chat.EnsureWhatsAppIdentitySession(ctx, d.AccountID, d.ID, fp); err != nil {
		t.Fatal(err)
	}
	if _, err = p.repos.Chat.BindWhatsAppOwner(ctx, d.AccountID, d.ID, d.Client.Store.ID.ToNonAD().String(), d.Client.Store.LID.ToNonAD().String(), fp); err != nil {
		t.Fatal(err)
	}
	return p, d, db, ctx
}

func TestPrivateHistorySyncCreatesRootOnlyForPersistableContent(t *testing.T) {
	p, d, db, ctx := privateHistoryFixture(t)
	const jid = "51900000118@s.whatsapp.net"
	web := func(id string, body *waE2E.Message) *waHistorySync.HistorySyncMsg {
		return &waHistorySync.HistorySyncMsg{Message: &waWeb.WebMessageInfo{Key: &waCommon.MessageKey{ID: &id, RemoteJID: proto.String(jid)}, Message: body, MessageTimestamp: proto.Uint64(uint64(time.Now().Unix()))}}
	}
	page := func(msgs ...*waHistorySync.HistorySyncMsg) bool {
		return p.handleHistorySync(ctx, d, &events.HistorySync{Data: &waHistorySync.HistorySync{SyncType: waHistorySync.HistorySync_RECENT.Enum(), Conversations: []*waHistorySync.Conversation{{ID: proto.String(jid), Messages: msgs}}}})
	}
	assertCount := func(label string, want int) {
		t.Helper()
		var roots, messages, leads int
		if err := db.QueryRow(ctx, `SELECT (SELECT count(*) FROM chats WHERE account_id=$1),(SELECT count(*) FROM messages WHERE account_id=$1),(SELECT count(*) FROM leads WHERE account_id=$1)`, d.AccountID).Scan(&roots, &messages, &leads); err != nil {
			t.Fatal(err)
		}
		if roots != want || messages != want || leads != 0 {
			t.Errorf("%s roots=%d messages=%d leads=%d, want %d/%d/0", label, roots, messages, leads, want, want)
		}
	}
	technical := web("technical", &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_EPHEMERAL_SETTING.Enum()}})
	reaction := web("reaction", &waE2E.Message{ReactionMessage: &waE2E.ReactionMessage{Text: proto.String("ok")}})
	text := web("m1", &waE2E.Message{Conversation: proto.String("synthetic")})
	if !page() {
		t.Fatal("empty conversation failed")
	}
	assertCount("empty page", 0)
	if !page(technical) {
		t.Fatal("technical page failed")
	}
	assertCount("technical page", 0)
	if !page(reaction, web("unsupported", &waE2E.Message{})) {
		t.Fatal("technical entries failed")
	}
	assertCount("other skipped entries", 0)
	if page(nil) {
		t.Fatal("invalid entry completed a page")
	}
	assertCount("nil entry", 0)
	if page(web("", &waE2E.Message{Conversation: proto.String("missing identity")})) {
		t.Fatal("missing message ID completed a page")
	}
	assertCount("missing ID", 0)
	if !page(technical, text, reaction) || !page(text, text) {
		t.Fatal("mixed or replayed page failed")
	}
	assertCount("replay", 1)
	lid := "745218@lid"
	hidden := &events.HistorySync{Data: &waHistorySync.HistorySync{
		SyncType:      waHistorySync.HistorySync_FULL.Enum(),
		Conversations: []*waHistorySync.Conversation{{ID: &lid, Messages: []*waHistorySync.HistorySyncMsg{technical}}},
	}}
	if !p.handleHistorySync(ctx, d, hidden) {
		t.Fatal("technical LID page failed")
	}
	assertCount("technical LID", 1)
	hiddenText := web("lid-1", &waE2E.Message{Conversation: proto.String("unresolved peer")})
	hiddenText.Message.Key.RemoteJID = &lid
	hidden.Data.Conversations[0].Messages = []*waHistorySync.HistorySyncMsg{hiddenText}
	if !p.handleHistorySync(ctx, d, hidden) || !p.handleHistorySync(ctx, d, hidden) {
		t.Fatal("unresolved LID was dropped")
	}
	assertCount("real unresolved LID", 2)
}

func TestPrivateHistoryWorkerDoesNotBlockPageOrReplayMessages(t *testing.T) {
	p, d, db, ctx := privateHistoryFixture(t)
	const jid = "51900000118@s.whatsapp.net"
	root, err := p.repos.Chat.GetOrCreate(ctx, d.AccountID, d.ID, jid, "")
	if err != nil {
		t.Fatal(err)
	}
	old := uuid.New()
	if _, err = db.Exec(ctx, `INSERT INTO chats(id,account_id,jid,contact_id,channel_key)
	SELECT $1,account_id,jid,contact_id,'whatsapp_web' FROM chats WHERE account_id=$2 AND id=$3`, old, d.AccountID, root.ID); err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().UTC().Truncate(time.Second)
	if _, err = db.Exec(ctx, `INSERT INTO messages(account_id,chat_id,message_id,from_jid,is_from_me,is_read,body,timestamp,provider)
	VALUES ($1,$2,'m1',$3,false,true,'synthetic',$4,'whatsapp_web'),
	($1,$2,'m2','745217@lid',true,true,'own message',$4,'whatsapp_web')`, d.AccountID, old, jid, stamp); err != nil {
		t.Fatal(err)
	}

	msg := &waHistorySync.HistorySyncMsg{Message: &waWeb.WebMessageInfo{
		Key:     &waCommon.MessageKey{ID: proto.String("m1"), RemoteJID: proto.String(jid)},
		Message: &waE2E.Message{Conversation: proto.String("synthetic")}, MessageTimestamp: proto.Uint64(uint64(stamp.Unix())),
	}}
	event := &events.HistorySync{Data: &waHistorySync.HistorySync{
		SyncType:      waHistorySync.HistorySync_INITIAL_BOOTSTRAP.Enum(),
		Conversations: []*waHistorySync.Conversation{{ID: proto.String(jid), Messages: []*waHistorySync.HistorySyncMsg{msg}}},
	}}

	block, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer block.Rollback(ctx)
	if _, err = block.Exec(ctx, `SELECT id FROM chats WHERE account_id=$1 AND id=$2 FOR UPDATE`, d.AccountID, old); err != nil {
		t.Fatal(err)
	}
	page, cancel := context.WithTimeout(ctx, 5*time.Second)
	if !p.handleHistorySync(page, d, event) {
		cancel()
		t.Fatal("page blocked by independent continuity work")
	}
	cancel()
	waitFor := func(state string) {
		t.Helper()
		until := time.Now().Add(5 * time.Second)
		var actual string
		for time.Now().Before(until) {
			if err := db.QueryRow(ctx, `SELECT state FROM whatsapp_private_history_jobs WHERE account_id=$1 AND device_id=$2 AND chat_id=$3`, d.AccountID, d.ID, root.ID).Scan(&actual); err != nil {
				t.Fatal(err)
			}
			if actual == state {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("worker %s, want %s", actual, state)
	}
	waitFor("running")
	if err = block.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor("recovered")
	if !p.handleHistorySync(ctx, d, event) {
		t.Fatal("replay failed")
	}
	var messages, aliases, jobs int
	if err = db.QueryRow(ctx, `SELECT (SELECT count(*) FROM messages WHERE account_id=$1),
	 (SELECT count(*) FROM whatsapp_message_aliases WHERE account_id=$1),
	 (SELECT count(*) FROM whatsapp_private_history_jobs WHERE account_id=$1)`, d.AccountID).Scan(&messages, &aliases, &jobs); err != nil {
		t.Fatal(err)
	}
	if messages != 3 || aliases != 1 || jobs != 1 {
		t.Fatal("replay duplicated work", messages, aliases, jobs)
	}
}

func TestPrivateHistoryWorkerResumesAfterRejectedChange(t *testing.T) {
	p, d, db, ctx := privateHistoryFixture(t)
	root, err := p.repos.Chat.GetOrCreate(ctx, d.AccountID, d.ID, "51900000119@s.whatsapp.net", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO chats(id,account_id,jid,contact_id,channel_key)
	SELECT $1,account_id,jid,contact_id,'whatsapp_web' FROM chats WHERE account_id=$2 AND id=$3`, uuid.New(), d.AccountID, root.ID); err != nil {
		t.Fatal(err)
	}
	if _, queued, err := p.repos.Chat.QueuePrivateHistory(ctx, d.AccountID, d.ID, []uuid.UUID{root.ID}); err != nil || queued != 1 {
		t.Fatal(queued, err)
	}
	if _, err = db.Exec(ctx, `UPDATE whatsapp_private_history_jobs SET next_attempt_at=now()+interval '5 minutes'
	WHERE account_id=$1 AND device_id=$2`, d.AccountID, d.ID); err != nil {
		t.Fatal(err)
	}
	p.wakePrivateHistory(ctx, d)
	resume, err := p.beginDeviceChange(t.Context(), d.AccountID, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(t.Context(), `UPDATE whatsapp_private_history_jobs SET next_attempt_at=now()
	WHERE account_id=$1 AND device_id=$2`, d.AccountID, d.ID)
	resume()
	if err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(5 * time.Second)
	for time.Now().Before(until) {
		var state string
		if err = db.QueryRow(t.Context(), `SELECT state FROM whatsapp_private_history_jobs WHERE account_id=$1 AND device_id=$2`, d.AccountID, d.ID).Scan(&state); err != nil {
			t.Fatal(err)
		}
		if state == "empty" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("paused worker did not resume without another provider page")
}
