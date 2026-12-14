package whatsapp

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/ws"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

type pairingStoreStub struct {
	accountID, deviceID uuid.UUID
	statuses            []string
	qr                  string
	qrErr               error
}

func (s *pairingStoreStub) UpdateStatus(ctx context.Context, accountID, deviceID uuid.UUID, status string) error {
	if s.accountID != accountID || s.deviceID != deviceID || ctx.Err() != nil {
		return errors.New("wrong scope or canceled")
	}
	s.statuses = append(s.statuses, status)
	s.qr = ""
	return nil
}

func (s *pairingStoreStub) UpdateQRCode(ctx context.Context, accountID, deviceID uuid.UUID, qr string) error {
	if s.accountID != accountID || s.deviceID != deviceID || ctx.Err() != nil {
		return errors.New("wrong scope or canceled")
	}
	if s.qrErr != nil {
		return s.qrErr
	}
	s.qr = qr
	return nil
}

func newPairingFixture() (*DevicePool, *DeviceInstance, *pairingStoreStub) {
	instance := &DeviceInstance{
		ID: uuid.New(), AccountID: uuid.New(), Status: domain.DeviceStatusConnecting,
		InitialPairing: true, stopPairing: make(chan struct{}),
	}
	p := &DevicePool{devices: map[uuid.UUID]*DeviceInstance{instance.ID: instance}, hub: ws.NewHub()}
	return p, instance, &pairingStoreStub{accountID: instance.AccountID, deviceID: instance.ID}
}

type failedPairingTransport struct{ cancel context.CancelFunc }

func (f failedPairingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	f.cancel()
	return nil, errors.New("network failure with private-material")
}

func TestDevicePairingDialFailureRollsBackAfterRequestCancellation(t *testing.T) {
	p, original, repo := newPairingFixture()
	original.QRCode = "stale"
	other := &DeviceInstance{ID: uuid.New(), AccountID: uuid.New(), Status: domain.DeviceStatusConnected}
	p.devices[other.ID] = other
	for i := 0; i < 2; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		client := whatsmeow.NewClient(&store.Device{}, nil)
		client.SetPreLoginHTTPClient(&http.Client{Transport: failedPairingTransport{cancel}})
		attempt := &DeviceInstance{ID: original.ID, AccountID: original.AccountID, Status: domain.DeviceStatusConnecting, InitialPairing: true, Client: client}
		err := p.startDeviceConnection(ctx, attempt, repo)
		if !errors.Is(err, ErrDeviceConnectionFailed) || strings.Contains(err.Error(), "private-material") || ctx.Err() == nil {
			cancel()
			t.Fatal("dial failure was not returned safely")
		}
		cancel()
		if status, qr := p.DeviceConnectionState(original.AccountID, original.ID); status != domain.DeviceStatusDisconnected || qr != nil || !attempt.retired {
			t.Fatal("failed attempt kept the QR or left the device connecting")
		}
		if other.Status != domain.DeviceStatusConnected || !slices.Equal(repo.statuses, []string{"connecting", "disconnected"}) {
			t.Fatal("wrong failure transitions", repo.statuses)
		}
		repo.statuses = nil
	}
}

func TestDevicePairingRejectsLateAndForeignQR(t *testing.T) {
	p, live, repo := newPairingFixture()
	old := &DeviceInstance{ID: live.ID, AccountID: live.AccountID, Status: domain.DeviceStatusConnecting, stopPairing: make(chan struct{})}
	code := whatsmeow.QRChannelItem{Event: whatsmeow.QRChannelEventCode, Code: "synthetic"}
	if !p.applyPairingEvent(live, repo, code) {
		t.Fatal("pairing did not start")
	}
	status, qr := p.DeviceConnectionState(live.AccountID, live.ID)
	if status != "connecting" || qr == nil || !strings.HasPrefix(*qr, "data:image/png;base64,") || *qr != repo.qr || p.IsDeviceConnected(live.ID) {
		t.Fatal("unscanned QR must be visible only as pending")
	}
	if _, foreignQR := p.DeviceConnectionState(uuid.New(), live.ID); foreignQR != nil {
		t.Fatal("cross-account QR")
	}
	if p.applyPairingEvent(old, repo, whatsmeow.QRChannelTimeout) || p.applyPairingEvent(old, repo, code) || len(repo.statuses) > 0 || *qr != repo.qr {
		t.Fatal("expired attempt affected a newer pairing")
	}
	if !p.applyPairingEvent(live, repo, whatsmeow.QRChannelSuccess) || repo.qr != "" || live.QRCode != "" || live.Status != "connecting" {
		t.Fatal("success must consume the QR and wait for authenticated connection")
	}
	live.Status = domain.DeviceStatusConnected
	if p.applyPairingEvent(live, repo, whatsmeow.QRChannelTimeout) || live.Status != "connected" {
		t.Fatal("late timeout broke connected session")
	}
}

func TestDevicePairingCleanup(t *testing.T) {
	for _, event := range []string{"timeout", "error", "err-client-outdated", "passkey-request", "disconnect", "closed", "stalled", "persistence_failure"} {
		t.Run(event, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p, live, repo := newPairingFixture()
				live.QRCode, repo.qr = "previous", "previous"
				done := live.stopPairing
				ch := make(chan whatsmeow.QRChannelItem, 1)
				switch event {
				case "disconnect":
					if err := p.stopDeviceConnection(live, repo); err != nil {
						t.Fatal(err)
					}
				case "closed":
					close(ch)
				case "stalled":
					// The synthetic clock advances directly to the watchdog.
				case "persistence_failure":
					repo.qrErr = errors.New("storage unavailable")
					ch <- whatsmeow.QRChannelItem{Event: whatsmeow.QRChannelEventCode, Code: "synthetic", Timeout: time.Minute}
				default:
					ch <- whatsmeow.QRChannelItem{Event: event}
				}
				p.handleQRChannel(live, repo, ch, done)
				if live.Status != "disconnected" || live.QRCode != "" || repo.qr != "" || !slices.Equal(repo.statuses, []string{"disconnected"}) {
					t.Fatal("pairing failure did not clean up exactly once")
				}
				if p.applyPairingEvent(live, repo, whatsmeow.QRChannelItem{Event: "code", Code: "stale"}) {
					t.Fatal("a late QR restarted the device")
				}
			})
		})
	}
}

func TestDevicePairingLateScanCannotBindCanceledOrReplacedClient(t *testing.T) {
	p, live, repo := newPairingFixture()
	device := deletionTestStore()
	live.Client = whatsmeow.NewClient(device, nil)
	container := activeDeviceContainer{pool: p, accountID: live.AccountID, deviceID: live.ID}
	ctx := context.WithValue(context.Background(), deviceLifecycleContextKey{}, live.ID)
	if err := container.PutDevice(ctx, deletionTestStore()); !errors.Is(err, repository.ErrDeviceSessionConflict) {
		t.Fatal("another client's late scan could replace the current pairing")
	}
	if err := p.stopDeviceConnection(live, repo); err != nil {
		t.Fatal(err)
	}
	if err := container.PutDevice(ctx, device); !errors.Is(err, repository.ErrDeviceSessionConflict) {
		t.Fatal("canceled pairing could save a companion session")
	}
}

func TestDevicePairingWatchdogExtendsOnRotation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, live, repo := newPairingFixture()
		ch := make(chan whatsmeow.QRChannelItem, 1)
		done := live.stopPairing
		go p.handleQRChannel(live, repo, ch, done)
		ch <- whatsmeow.QRChannelItem{Event: "code", Code: "synthetic-one", Timeout: time.Minute}
		synctest.Wait()
		first := repo.qr
		time.Sleep(time.Minute)
		ch <- whatsmeow.QRChannelItem{Event: "code", Code: "synthetic-two", Timeout: 20 * time.Second}
		synctest.Wait()
		time.Sleep(10 * time.Second)
		// A virtual clock advances time, but does not synchronize these
		// reads with the next watchdog write. Use the same gate as the writer.
		gate := p.deviceLifecycleLock(live.ID)
		gate.RLock()
		qr, status := repo.qr, live.Status
		gate.RUnlock()
		if qr == "" || qr == first || status != "connecting" {
			t.Fatal("rotation failed to renew the challenge")
		}
		<-done
		synctest.Wait()
		if repo.qr != "" || live.Status != "disconnected" {
			t.Fatal("stalled rotation retained an expired QR")
		}
	})
}

func TestTerminalConnectionEventsStopPairedDeviceOnce(t *testing.T) {
	for name, event := range map[string]any{
		"outdated": &events.ClientOutdated{},
		"ban":      &events.TemporaryBan{},
		"failure":  &events.ConnectFailure{Reason: events.ConnectFailureBadUserAgent, Message: "private-material"},
		"stream":   &events.StreamReplaced{},
		"refresh":  &events.CATRefreshError{Error: errors.New("private-material")},
	} {
		t.Run(name, func(t *testing.T) {
			p, live, repo := newPairingFixture()
			live.InitialPairing, live.stopPairing = false, nil
			live.Client = whatsmeow.NewClient(deletionTestStore(), nil)
			if name == "stream" {
				live.Status = domain.DeviceStatusConnected
			}
			stop := make(chan struct{})
			live.reconnecting, live.stopReconnect = true, stop
			stale := &DeviceInstance{ID: live.ID, AccountID: live.AccountID, Status: domain.DeviceStatusConnected}
			if !p.handleTerminalConnectionEvent(stale, repo, event) || len(repo.statuses) != 0 || live.isRetired() {
				t.Fatal("stale client interrupted a newer connection")
			}
			for range 2 {
				if !p.handleTerminalConnectionEvent(live, repo, event) {
					t.Fatal("missed terminal failure")
				}
			}
			select {
			case <-stop:
			default:
				t.Fatal("supervisor not stopped")
			}
			if live.reconnecting || !live.isRetired() || live.Client.Store.ID == nil || live.Status != "disconnected" || !slices.Equal(repo.statuses, []string{"disconnected"}) {
				t.Fatal("terminal event did not leave one disconnected, still paired session")
			}
		})
	}
}

func TestTerminalConnectionEventsPreserveLogoutAndRecovery(t *testing.T) {
	p, live, repo := newPairingFixture()
	for _, event := range []any{&events.Disconnected{}, &events.LoggedOut{}, &events.Connected{}, &events.Message{}} {
		if p.handleTerminalConnectionEvent(live, repo, event) || len(repo.statuses) > 0 || live.isRetired() {
			t.Fatalf("unexpected terminal handling for %T", event)
		}
	}
}

type companionStub struct {
	existing *store.Device
	err      error
	created  int
}

func (s *companionStub) GetDevice(context.Context, types.JID) (*store.Device, error) {
	return s.existing, s.err
}
func (s *companionStub) NewDevice() *store.Device { s.created++; return &store.Device{} }

func TestDevicePairingRequiresExplicitRelinkForMissingCompanion(t *testing.T) {
	saved := deletionTestStore()
	jid := saved.ID.String()
	source := &companionStub{}
	ctx := context.Background()
	if got, err := resolveCompanion(ctx, source, &jid); !errors.Is(err, ErrDeviceRelinkRequired) || got != nil || source.created != 0 {
		t.Fatal("missing stored identity silently started another pairing")
	}
	source.err = errors.New("database unavailable")
	if _, err := resolveCompanion(ctx, source, &jid); !errors.Is(err, source.err) || source.created != 0 {
		t.Fatal("database failure incorrectly prompted re-link")
	}
	source.err, source.existing = nil, saved
	if got, err := resolveCompanion(ctx, source, &jid); err != nil || got != saved || source.created != 0 {
		t.Fatal("valid stored session was not preserved")
	}
	if got, err := resolveCompanion(ctx, source, nil); err != nil || got == nil || source.created != 1 {
		t.Fatal("new device could not create its first session")
	}
}

func TestDevicePairingSocketCutAfterScanCannotBeReversedByLateConnected(t *testing.T) {
	p, live, repo := newPairingFixture()
	live.Client = whatsmeow.NewClient(deletionTestStore(), nil)
	if !p.applyPairingEvent(live, repo, whatsmeow.QRChannelSuccess) {
		t.Fatal("scan not accepted")
	}
	p.handleDisconnected(context.Background(), live, repo)
	p.handleConnected(context.Background(), live)
	if live.Status != "disconnected" || live.reconnecting || !live.isRetired() || !slices.Equal(repo.statuses, []string{"connecting", "disconnected"}) {
		t.Fatal("lost socket cut or stale connected callback revived session")
	}
}
