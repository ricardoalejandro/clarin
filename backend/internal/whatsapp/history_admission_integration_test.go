package whatsapp

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/ws"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waAdv"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// Signal the first real identity transaction. A separate connection holds
// its advisory lock until after admission so progress requires cancellation.
type historyAdmissionTrace struct {
	entered chan struct{}
	once    sync.Once
}

func (tr *historyAdmissionTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if strings.Contains(q.SQL, "pg_advisory_xact_lock") && len(q.Args) > 0 {
		if arg, _ := q.Args[0].(string); strings.HasPrefix(arg, "wa-peer|") {
			tr.once.Do(func() { close(tr.entered) })
		}
	}
	return ctx
}
func (*historyAdmissionTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestHistoryAdmissionPostgres(t *testing.T) {
	if os.Getenv("CLARIN_RUN_DEVICE_DELETION_INTEGRATION") != "1" {
		t.Skip("requires isolated device deletion database")
	}
	raw := os.Getenv("DEVICE_DELETION_TEST_DATABASE_URL")
	if u, err := url.Parse(raw); err != nil || u.Path != "/clarin_device_deletion_test" {
		t.Fatal("requires dedicated deletion test database")
	}
	for _, n := range []int{400, 5000, 10000} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			cfg, err := pgxpool.ParseConfig(raw)
			if err != nil {
				t.Fatal("invalid database config")
			}
			trace := &historyAdmissionTrace{entered: make(chan struct{})}
			cfg.ConnConfig.Tracer = trace
			cfg.MaxConns = 16
			db, err := pgxpool.NewWithConfig(ctx, cfg)
			if err != nil {
				t.Fatal("open database")
			}
			defer db.Close()
			container, err := sqlstore.New(ctx, "pgx", raw, nil)
			if err != nil {
				t.Fatal("create synthetic provider store")
			}
			defer container.Close()
			paired := container.NewDevice()
			jid := types.NewADJID(fmt.Sprintf("1555%010d", uuid.New().ID()), 0, 7)
			paired.ID = &jid
			paired.Account = &waAdv.ADVSignedDeviceIdentity{Details: []byte{1}, AccountSignature: make([]byte, 64), AccountSignatureKey: make([]byte, 32), DeviceSignature: make([]byte, 64)}
			if err = container.PutDevice(ctx, paired); err != nil {
				t.Fatal(err)
			}
			defer container.DeleteDevice(context.Background(), paired)
			a, id, other := uuid.New(), uuid.New(), uuid.New()
			if _, err = db.Exec(ctx, "INSERT INTO accounts(id,name) VALUES ($1,'History admission QA')", a); err != nil {
				t.Fatal(err)
			}
			defer db.Exec(context.Background(), "DELETE FROM accounts WHERE id=$1", a)
			if _, err = db.Exec(ctx, "INSERT INTO devices(id,account_id,name,status,jid) VALUES ($1,$2,'Synthetic','connected',$3), ($4,$2,'Second','disconnected',NULL)", id, a, jid.String(), other); err != nil {
				t.Fatal(err)
			}
			p := &DevicePool{repos: repository.NewRepositories(db), hub: ws.NewHub(), store: container, devices: map[uuid.UUID]*DeviceInstance{}}
			// Keep a pending operation for inspection, never start a real dial.
			p.deletionOnce.Do(func() {})
			active := newActiveDeviceContainer(p, a, id, paired)
			paired.Container = active
			d := &DeviceInstance{ID: id, AccountID: a, Client: whatsmeow.NewClient(paired, nil), sessionContainer: active, ReceiveMessages: true, Status: domain.DeviceStatusConnected}
			p.devices[id] = d
			if _, err = p.repos.Chat.EnsureWhatsAppIdentitySession(ctx, a, id, deviceSessionFingerprint(paired)); err != nil {
				t.Fatal(err)
			}
			data := &waHistorySync.HistorySync{SyncType: waHistorySync.HistorySync_INITIAL_BOOTSTRAP.Enum()}
			for i := 0; i < n; i++ {
				user, j := "Synthetic", fmt.Sprintf("155500%05d@s.whatsapp.net", i)
				data.Conversations = append(data.Conversations, &waHistorySync.Conversation{ID: &j, Username: &user})
			}
			blocker, err := db.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer blocker.Rollback(context.Background())
			if _, err = blocker.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1::text,0))", "wa-peer|"+a.String()+"|"+id.String()); err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			if n == 5000 {
				wire, err := proto.Marshal(data)
				if err != nil {
					t.Fatal(err)
				}
				var compressed bytes.Buffer
				writer := zlib.NewWriter(&compressed)
				if _, err = writer.Write(wire); err != nil {
					t.Fatal(err)
				}
				if err = writer.Close(); err != nil {
					t.Fatal(err)
				}
				notif := &waE2E.HistorySyncNotification{InitialHistBootstrapInlinePayload: compressed.Bytes()}
				go func() { defer close(done); p.processNotification(d, historyNotification{notification: notif}) }()
			} else {
				go func() { defer close(done); p.handleEvent(ctx, d, &events.HistorySync{Data: data}) }()
			}
			select {
			case <-trace.entered:
			case <-done:
				t.Fatal("history never reached SQL")
			case <-ctx.Done():
				t.Fatal("history did not start")
			}
			release, err := p.acquireDeviceOperation(ctx, a, other)
			if err != nil {
				t.Fatal(err)
			}
			release()
			start := time.Now()
			type action struct {
				result *domain.DeviceDeletionResult
				err    error
			}
			results := make(chan action, 4)
			disconnected := make(chan error, 6)
			for range 4 {
				go func() { r, e := p.DeleteDevice(ctx, a, id); results <- action{r, e} }()
			}
			for range 6 {
				go func() { disconnected <- p.DisconnectDevice(ctx, id) }()
			}
			var op uuid.UUID
			for range 4 {
				answer := <-results
				if answer.err != nil {
					t.Fatal(answer.err)
				}
				if op == uuid.Nil {
					op = answer.result.OperationID
				}
				if op == uuid.Nil || answer.result.OperationID != op || answer.result.DeletionStatus != "pending" {
					t.Fatal("inconsistent deletion")
				}
			}
			for range 6 {
				if e := <-disconnected; e != nil && !errors.Is(e, repository.ErrDeviceDeleting) {
					t.Fatal(e)
				}
			}
			select {
			case <-done:
			case <-ctx.Done():
				t.Fatal("history still waiting")
			}
			if elapsed := time.Since(start); elapsed >= DeviceAdmissionTimeout {
				t.Fatalf("slow admission %v", elapsed)
			} else {
				t.Logf("all ten calls and history cancellation completed in %v", elapsed)
			}
			if pending, e := p.repos.Device.PendingDeletion(ctx, a, id); e != nil || pending == nil || pending.OperationID != op {
				t.Fatal("missing durable operation")
			}
			if saved, e := container.GetDevice(ctx, jid); e != nil || saved == nil {
				t.Fatal("provider session removed without acknowledgment")
			}
			if err = p.repos.Device.Active(ctx, a, other); err != nil {
				t.Fatal(err)
			}
		})
	}
}
