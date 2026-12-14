package whatsapp

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
)

func TestSessionAvatarQueueBoundsWorkersAndDropsRetiredJobs(t *testing.T) {
	var queue automaticAvatarQueue
	var launched int
	first := uuid.New()
	for i := range 10000 {
		id := uuid.New()
		if i == 0 {
			id = first
		}
		if queue.enqueue(automaticAvatarJob{contactID: id}) {
			launched++
		}
	}
	if launched != automaticAvatarWorkers {
		t.Fatalf("launched %d workers", launched)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if job, ok := queue.next(ctx); !ok || job.contactID != first {
		t.Fatal("first avatar job was lost")
	}
	cancel()
	for range launched {
		if _, ok := queue.next(ctx); ok {
			t.Fatal("dispatched retired job")
		}
	}
	if queue.running != 0 || queue.pending != nil {
		t.Fatal("retired workers or payloads still referenced")
	}
}

func TestSessionBackgroundRejectsNewPairingWithSameDeviceID(t *testing.T) {
	old := &DeviceInstance{ID: uuid.New(), AccountID: uuid.New(), Client: whatsmeow.NewClient(deletionTestStore(), nil)}
	p := &DevicePool{devices: map[uuid.UUID]*DeviceInstance{old.ID: old}}
	work, finish, err := p.startSessionWork(context.Background(), old)
	if err != nil {
		t.Fatal(err)
	}
	defer finish()
	current := &DeviceInstance{ID: old.ID, AccountID: old.AccountID, Client: whatsmeow.NewClient(deletionTestStore(), nil)}
	p.devices[old.ID] = current
	if _, err = p.syncSessionGroups(work, old); err == nil {
		t.Fatal("old group sync accepted")
	}
	if _, err = p.saveGroupInfo(work, current, &types.GroupInfo{}, false, nil); err == nil {
		t.Fatal("old group data accepted by new session")
	}
	if err = p.reconcileDeviceChatContinuity(work, old); err == nil {
		t.Fatal("old reconciliation accepted")
	}
	if _, _, err = p.sessionContactStore(work, old); err == nil {
		t.Fatal("old contact import accepted")
	}
	if _, _, err = p.identityLookupWork(work, current, "old"); err == nil {
		t.Fatal("identity verification of old generation accepted")
	}
	newWork, newFinish, err := p.startSessionWork(context.Background(), current)
	if err != nil {
		t.Fatal(err)
	}
	defer newFinish()
	p.cancelSessionWork(old)
	if err := p.validateSessionWork(newWork, current); err != nil {
		t.Fatal("old cancellation invalidated current pairing", err)
	}
}

func TestPeerIdentitySnapshotRejectsRetirement(t *testing.T) {
	store := deletionTestStore()
	d := &DeviceInstance{ID: uuid.New(), AccountID: uuid.New(), Client: whatsmeow.NewClient(store, nil)}
	p := &DevicePool{devices: map[uuid.UUID]*DeviceInstance{d.ID: d}}
	d.sessionContainer = newActiveDeviceContainer(p, d.AccountID, d.ID, store)
	_, fingerprint := d.companionIdentity()
	if err := p.requirePeerIdentitySession(d, fingerprint); err != nil {
		t.Fatal(err)
	}
	d.stopRevokedSession()
	if !errors.Is(p.requirePeerIdentitySession(d, fingerprint), repository.ErrWhatsAppIdentitySessionChanged) {
		t.Fatal("captured identity leaked into retired background task")
	}
}

type slowSessionContacts struct {
	store.ContactStore
	entered   chan struct{}
	cancelled chan struct{}
	resume    chan struct{}
}

func (s *slowSessionContacts) GetAllContacts(ctx context.Context) (map[types.JID]types.ContactInfo, error) {
	close(s.entered)
	<-ctx.Done()
	close(s.cancelled)
	<-s.resume // delayed provider cleanup must not delay the administrative request
	return nil, ctx.Err()
}

func TestSessionContactDiscoveryDoesNotHoldDeviceGate(t *testing.T) {
	raw := os.Getenv("DEVICE_DELETION_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("dedicated PostgreSQL 16 database required")
	}
	cfg, err := pgxpool.ParseConfig(raw)
	if err != nil || cfg.ConnConfig.Database != "clarin_device_deletion_test" {
		t.Fatal("requires clarin_device_deletion_test")
	}
	cfg.MaxConns = 1
	cfg.ConnConfig.RuntimeParams["search_path"] = "pg_temp,pg_catalog"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("cannot open test pool")
	}
	defer db.Close()
	cache := &slowSessionContacts{entered: make(chan struct{}), cancelled: make(chan struct{}), resume: make(chan struct{})}
	defer close(cache.resume)
	device := deletionTestStore()
	device.Contacts = cache
	d := &DeviceInstance{ID: uuid.New(), AccountID: uuid.New(), Status: domain.DeviceStatusConnected, Client: whatsmeow.NewClient(device, nil)}
	_, err = db.Exec(ctx, "CREATE TEMP TABLE devices AS SELECT $1::uuid AS id, $2::uuid AS account_id, NULL::uuid AS delete_operation_id", d.ID, d.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	p := &DevicePool{devices: map[uuid.UUID]*DeviceInstance{d.ID: d}, repos: repository.NewRepositories(db)}
	work, finish, err := p.startSessionWork(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	defer finish()
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.syncContacts(work, d)
	}()
	select {
	case <-cache.entered:
	case <-done:
		t.Fatal("contact discovery did not start")
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	admission, stop := context.WithTimeout(ctx, time.Second)
	defer stop()
	release, err := p.beginDeviceChange(admission, d.AccountID, d.ID)
	if err != nil {
		t.Fatal("provider read blocked device administration", err)
	}
	release()
	select {
	case <-cache.cancelled:
	case <-ctx.Done():
		t.Fatal("contact lookup was not cancelled")
	}
	if !errors.Is(work.Err(), context.Canceled) {
		t.Fatal("session survived interruption")
	}
	cache.resume <- struct{}{}
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("contact work failed to finish")
	}
}
