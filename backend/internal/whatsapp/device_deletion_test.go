package whatsapp

import (
	"context"
	"errors"
	"net"
	"net/http"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/naperu/clarin/internal/repository"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"go.mau.fi/whatsmeow/util/keys"
	waLog "go.mau.fi/whatsmeow/util/log"
)

type stalledDeletionTransport struct{}

func (stalledDeletionTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	<-req.Context().Done()
	return nil, req.Context().Err()
}

func TestDeletionStalledWebsocketLeavesSessionUntouched(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		device, calls := deletionTestStore(), []string{}
		fingerprint := deviceSessionFingerprint(device)
		device.Container = checkpointStoreFake{calls: &calls}
		shared := &store.NoopStore{Error: errors.New("shared mapping store not allowed")}
		device.LIDs = shared
		client := newDeletionClient(device, nil)
		defer client.Disconnect()
		if isolated, ok := client.Store.LIDs.(*store.NoopStore); !ok || isolated == shared || isolated.Error != nil {
			t.Fatal("logout connection retained the shared mapping store")
		}
		err := connectDeletionClient(ctx, client, stalledDeletionTransport{})
		if !client.ManualHistorySyncDownload || client.DisableManualHistorySyncReceipt {
			t.Fatal("cleanup must suppress background history downloads and keep provider receipts")
		}
		if !errors.Is(err, errDeletionConnection) || deletionFailureCode(err) != "whatsapp_cleanup_timeout" || time.Since(start) != 20*time.Second || ctx.Err() != nil {
			t.Fatalf("upgrade took %s, failure %v", time.Since(start), err)
		}
		if deviceSessionFingerprint(device) != fingerprint || len(calls) != 0 || client.EnableAutoReconnect {
			t.Fatal("failed upgrade affected the stored session or scheduled another client")
		}
	})
}

func TestDeletionAttemptTimeoutIncludesLifecycleWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		id := uuid.New()
		current := &DeviceInstance{ID: id}
		pool := &DevicePool{devices: map[uuid.UUID]*DeviceInstance{id: current}}
		gate := pool.deviceLifecycleLock(id)
		gate.RLock()
		defer gate.RUnlock()
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		var timing deletionTiming
		_, err := pool.runDeletionAttempt(ctx, &repository.DeviceDeletion{DeviceID: id}, &timing)
		timing.finish()
		if !errors.Is(err, context.DeadlineExceeded) || timing.failureCode(err) != "whatsapp_cleanup_lifecycle_timeout" || timing.ms["lifecycle"] != 40000 {
			t.Fatalf("lifecycle wait exceeded the attempt budget: %v", err)
		}
		if current.retired || pool.devices[id] != current {
			t.Fatal("cancelled wait retired the active device")
		}
	})
}

func TestDeletionAttemptDiagnostics(t *testing.T) {
	for _, tt := range []struct {
		stage string
		cause error
		want  string
	}{
		{"provider", whatsmeow.ErrIQTimedOut, "whatsapp_cleanup_provider_timeout"},
		{"finalize", context.DeadlineExceeded, "whatsapp_cleanup_sql_timeout"},
		{"finalize", &pgconn.PgError{Code: "55P03"}, "whatsapp_cleanup_sql_lock"},
		{"finalize", &pgconn.PgError{Code: "57014"}, "whatsapp_cleanup_sql_cancelled"},
		{"store", context.DeadlineExceeded, "whatsapp_cleanup_storage_timeout"},
		{"reservation", context.DeadlineExceeded, "whatsapp_cleanup_reservation_timeout"},
		{"reservation", errDeletionReservation, "whatsapp_cleanup_reservation_busy"},
		{"reservation", repository.ErrDeviceDeletionLeaseLost, "whatsapp_cleanup_lease_lost"},
	} {
		timing := deletionTiming{stage: tt.stage}
		if code := timing.failureCode(tt.cause); code != tt.want {
			t.Errorf("stage %s: got %s, want %s", tt.stage, code, tt.want)
		}
	}
}

func TestDeletionWaitsForStoreAfterProviderLogout(t *testing.T) {
	storageFailure := errors.New("synthetic checkpoint error")
	for _, tc := range []struct {
		name         string
		event        any
		storageErr   error
		expectLogout bool
	}{
		{"revoked_by_phone", &events.LoggedOut{}, nil, false},
		{"already_revoked_on_connect", &events.LoggedOut{OnConnect: true}, nil, false},
		{"failed_checkpoint", &events.LoggedOut{}, storageFailure, false},
		{"normal_logout", &events.Connected{}, nil, true},
		{"logout_checkpoint_failed", &events.Connected{}, storageFailure, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			device, calls := deletionTestStore(), []string{}
			checkpoint := &deletionCheckpointContainer{
				DeviceContainer: checkpointStoreFake{calls: &calls},
				repo:            checkpointRepositoryFake{calls: &calls, checkpointErr: tc.storageErr},
				job:             &repository.DeviceDeletion{Fingerprint: deviceSessionFingerprint(device)},
				removed:         make(chan error, 1),
			}
			ready := make(chan error, 1)
			publishDeletionReadiness(ready, tc.event)
			if !tc.expectLogout {
				// The provider emits the event before the store operation. It
				// must not be treated as an authentication or failure signal.
				if len(ready) != 0 {
					t.Fatal("advanced before the checkpoint")
				}
				if err := checkpoint.DeleteDevice(ctx, device); !errors.Is(err, tc.storageErr) {
					t.Fatal(err)
				}
			}
			called := false
			err := awaitDeletionLogout(ctx, ready, checkpoint.removed, func() error {
				called = true
				if err := checkpoint.DeleteDevice(ctx, device); err != nil {
					return errors.Join(errDeletionLogout, err)
				}
				return nil
			})
			if called != tc.expectLogout || err != tc.storageErr {
				t.Fatalf("requested logout=%v err=%v", called, err)
			}
			if err := checkpoint.PutDevice(ctx, device); !errors.Is(err, repository.ErrDeviceDeletionLeaseLost) {
				t.Fatal("late save bypassed checkpoint")
			}
			if err := checkpoint.DeleteDevice(ctx, device); !errors.Is(err, repository.ErrDeviceDeletionLeaseLost) {
				t.Fatal("late deletion bypassed checkpoint")
			}
			want := []string{"verify", "checkpoint"}
			if tc.storageErr == nil {
				want = append(want, "local_delete")
			}
			if !reflect.DeepEqual(calls, want) {
				t.Fatalf("unexpected callbacks %v", calls)
			}
		})
	}
}

func TestDeletionProviderFailuresNeverAuthorizeCleanup(t *testing.T) {
	for _, tc := range []struct {
		name  string
		event any
		code  string
	}{
		{"connection_dropped", &events.Disconnected{}, "whatsapp_cleanup_connection"},
		{"provider_stream_error", &events.StreamError{}, "whatsapp_cleanup_connection"},
		{"session_changed", &events.StreamReplaced{}, "whatsapp_session_identity_conflict"},
		{"client_rejected", &events.ClientOutdated{}, "whatsapp_cleanup_unavailable"},
		{"temporary_ban", &events.TemporaryBan{}, "whatsapp_cleanup_unavailable"},
		{"remote_unconfirmed", &events.LoggedOut{}, "whatsapp_cleanup_timeout"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			ready := make(chan error, 1)
			publishDeletionReadiness(ready, tc.event)
			err := awaitDeletionLogout(ctx, ready, make(chan error, 1), func() error {
				t.Fatal("attempted logout without connection")
				return nil
			})
			if err == nil || deletionFailureCode(err) != tc.code {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestDeletionCallbackWinsOverStaleConnection(t *testing.T) {
	for range 10 {
		ready, removed := make(chan error, 1), make(chan error, 1)
		publishDeletionReadiness(ready, &events.Connected{})
		removed <- nil
		if err := awaitDeletionLogout(context.Background(), ready, removed, func() error {
			t.Fatal("sent duplicate logout after confirmed removal")
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDeletionFailureScheduleAndClassification(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code string
	}{
		{errors.Join(errDeletionConnection, &net.DNSError{IsTimeout: true}), "whatsapp_cleanup_timeout"},
		{errors.Join(errDeletionLogout, whatsmeow.ErrIQTimedOut), "whatsapp_cleanup_timeout"},
		{errors.Join(errDeletionConnection, context.DeadlineExceeded), "whatsapp_cleanup_timeout"},
		{errDeletionLogout, "whatsapp_cleanup_logout"},
		{errors.New("synthetic persistence error"), "whatsapp_cleanup_storage"},
	} {
		if code := deletionFailureCode(tc.err); code != tc.code {
			t.Fatalf("got %s for %v", code, tc.err)
		}
	}
	now := time.Now()
	if next := nextDeletionRetry(4, now, 0.5); !next.Equal(now.Add(5 * time.Minute)) {
		t.Fatalf("fourth failure resumed at %v", next)
	}
	for _, attempts := range []int{5, 6, 7, 100} {
		if !nextDeletionRetry(attempts, now, 0.5).IsZero() {
			t.Fatalf("did not pause at %d", attempts)
		}
	}
}

type checkpointRepositoryFake struct {
	calls                    *[]string
	verifyErr, checkpointErr error
}

func (f checkpointRepositoryFake) VerifyDeletion(context.Context, *repository.DeviceDeletion) error {
	*f.calls = append(*f.calls, "verify")
	return f.verifyErr
}
func (f checkpointRepositoryFake) CheckpointUnlinked(context.Context, *repository.DeviceDeletion) error {
	*f.calls = append(*f.calls, "checkpoint")
	return f.checkpointErr
}

type checkpointStoreFake struct {
	calls *[]string
	err   error
}

func (f checkpointStoreFake) PutDevice(context.Context, *store.Device) error {
	*f.calls = append(*f.calls, "local_put")
	return f.err
}
func (f checkpointStoreFake) DeleteDevice(context.Context, *store.Device) error {
	*f.calls = append(*f.calls, "local_delete")
	return f.err
}
func deletionTestStore() *store.Device {
	jid := types.NewADJID("51999000111", 0, 7)
	return &store.Device{ID: &jid, IdentityKey: keys.NewKeyPair(), NoiseKey: keys.NewKeyPair(), RegistrationID: 27}
}

func TestDeletionCheckpointPrecedesLocalStoreRemoval(t *testing.T) {
	for _, tc := range []struct {
		name                               string
		verifyErr, checkpointErr, localErr error
		want                               []string
	}{
		{"success", nil, nil, nil, []string{"verify", "checkpoint", "local_delete"}},
		{"database_checkpoint_failed", nil, errors.New("database failed"), nil, []string{"verify", "checkpoint"}},
		{"lease_lost", repository.ErrDeviceDeletionLeaseLost, nil, nil, []string{"verify"}},
		{"local_delete_failed", nil, nil, errors.New("local failed"), []string{"verify", "checkpoint", "local_delete"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := []string{}
			device := deletionTestStore()
			job := &repository.DeviceDeletion{Fingerprint: deviceSessionFingerprint(device)}
			container := &deletionCheckpointContainer{DeviceContainer: checkpointStoreFake{&calls, tc.localErr}, repo: checkpointRepositoryFake{&calls, tc.verifyErr, tc.checkpointErr}, job: job}
			err := container.DeleteDevice(context.Background(), device)
			if !reflect.DeepEqual(calls, tc.want) {
				t.Fatalf("calls=%v want %v", calls, tc.want)
			}
			wantErr := tc.verifyErr != nil || tc.checkpointErr != nil || tc.localErr != nil
			if (err != nil) != wantErr {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestDeletionNeverTouchesReplacedSession(t *testing.T) {
	calls := []string{}
	old := deletionTestStore()
	replacement := deletionTestStore()
	container := &deletionCheckpointContainer{DeviceContainer: checkpointStoreFake{calls: &calls}, repo: checkpointRepositoryFake{calls: &calls}, job: &repository.DeviceDeletion{Fingerprint: deviceSessionFingerprint(old)}}
	if err := container.DeleteDevice(context.Background(), replacement); !errors.Is(err, repository.ErrDeviceSessionConflict) {
		t.Fatalf("error=%v", err)
	}
	if len(calls) != 0 {
		t.Fatalf("replacement session was touched: %v", calls)
	}
	changedCompanion := *old
	jid := types.NewADJID(old.ID.User, 0, 8)
	changedCompanion.ID = &jid
	if deviceSessionFingerprint(&changedCompanion) == deviceSessionFingerprint(old) {
		t.Fatal("fingerprint discarded companion identity")
	}
}

func TestCleanupStoreSaveIsFencedByExactSessionAndLease(t *testing.T) {
	for _, tc := range []struct {
		name      string
		verifyErr error
		replaced  bool
		want      []string
	}{
		{"valid", nil, false, []string{"verify", "local_put"}},
		{"lease_lost", repository.ErrDeviceDeletionLeaseLost, false, []string{"verify"}},
		{"replaced_key", nil, true, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := []string{}
			original := deletionTestStore()
			device := original
			if tc.replaced {
				device = deletionTestStore()
			}
			container := &deletionCheckpointContainer{DeviceContainer: checkpointStoreFake{calls: &calls}, repo: checkpointRepositoryFake{calls: &calls, verifyErr: tc.verifyErr}, job: &repository.DeviceDeletion{Fingerprint: deviceSessionFingerprint(original)}}
			err := container.PutDevice(context.Background(), device)
			if !reflect.DeepEqual(calls, tc.want) {
				t.Fatalf("calls=%v want %v", calls, tc.want)
			}
			if (err != nil) != (tc.verifyErr != nil || tc.replaced) {
				t.Fatalf("error=%v", err)
			}
		})
	}
}

func TestDeletionBackoffIsBoundedAndDurableAttemptBased(t *testing.T) {
	for i, want := range []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute, 5 * time.Minute, 15 * time.Minute, 15 * time.Minute} {
		if got := deletionRetryDelay(i+1, 0.5); got != want {
			t.Fatalf("attempt %d=%s want %s", i+1, got, want)
		}
		if got := deletionRetryDelay(i+1, 0); got != time.Duration(float64(want)*0.8) {
			t.Fatalf("lower jitter=%s", got)
		}
		if got := deletionRetryDelay(i+1, 1); got != time.Duration(float64(want)*1.2) {
			t.Fatalf("upper jitter=%s", got)
		}
	}
}

func TestNestedDeviceOperationDoesNotReleaseOuterLock(t *testing.T) {
	p := &DevicePool{}
	id := uuid.New()
	lock := p.deviceLifecycleLock(id)
	lock.RLock()
	ctx := context.WithValue(context.Background(), deviceLifecycleContextKey{}, id)
	writerDone := make(chan struct{})
	go func() { lock.Lock(); defer lock.Unlock(); close(writerDone) }()
	// Nested helper calls made during a send/event retain the outer operation,
	// even when DELETE is waiting for the write lock. They never query again or
	// recursively RLock behind that writer.
	_, release, err := p.retainDeviceOperation(ctx, uuid.Nil, id)
	if err != nil {
		lock.RUnlock()
		t.Fatal(err)
	}
	release()
	select {
	case <-writerDone:
		t.Fatal("nested release ended the outer operation")
	default:
	}
	lock.RUnlock()
	select {
	case <-writerDone:
	case <-time.After(time.Second):
		t.Fatal("DELETE did not proceed after persistence released the outer lock")
	}
}

type pairedSessionRepositoryFake struct {
	calls                   *[]string
	reservationErr, bindErr error
	jid                     string
}

func (f *pairedSessionRepositoryFake) WithSessionReservation(ctx context.Context, accountID, deviceID uuid.UUID, jid string, action func(context.Context) error) error {
	*f.calls = append(*f.calls, "reserve")
	f.jid = jid
	if f.reservationErr != nil {
		return f.reservationErr
	}
	return action(ctx)
}

func (f *pairedSessionRepositoryFake) RememberPairedSession(context.Context, uuid.UUID, uuid.UUID, string) error {
	*f.calls = append(*f.calls, "bind")
	return f.bindErr
}

func TestPairingBindsIdentityBeforeStoreSaveAndRemoteAck(t *testing.T) {
	for _, tc := range []struct {
		name                              string
		reservationErr, bindErr, storeErr error
		want                              []string
	}{
		{"paired", nil, nil, nil, []string{"reserve", "bind", "local_put"}},
		{"persistence_failed", nil, errors.New("database unavailable"), nil, []string{"reserve", "bind"}},
		{"deleting", repository.ErrDeviceDeleting, nil, nil, []string{"reserve"}},
		{"store_failed", nil, nil, errors.New("store unavailable"), []string{"reserve", "bind", "local_put"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := []string{}
			repo := &pairedSessionRepositoryFake{calls: &calls, reservationErr: tc.reservationErr, bindErr: tc.bindErr}
			device := deletionTestStore()
			err := savePairedDevice(context.Background(), repo, checkpointStoreFake{&calls, tc.storeErr}, uuid.New(), uuid.New(), device)
			if !reflect.DeepEqual(calls, tc.want) {
				t.Fatalf("calls=%v want %v", calls, tc.want)
			}
			if (err != nil) != (tc.reservationErr != nil || tc.bindErr != nil || tc.storeErr != nil) {
				t.Fatalf("error=%v", err)
			}
			if repo.jid != device.ID.String() {
				t.Fatal("pairing reservation discarded companion identity")
			}
		})
	}
}

func TestDeletionDoesNotMistakePairingHandoffForEmptySession(t *testing.T) {
	paired := deletionTestStore()
	if err := requireDeletionSessionIdentity("", paired); !errors.Is(err, repository.ErrDeviceSessionConflict) {
		t.Fatalf("blank DB snapshot accepted paired store: %v", err)
	}
	if err := requireDeletionSessionIdentity(paired.ID.ToNonAD().String(), paired); !errors.Is(err, repository.ErrDeviceSessionConflict) {
		t.Fatal("companion identity was ignored")
	}
	if err := requireDeletionSessionIdentity(paired.ID.String(), paired); err != nil {
		t.Fatal(err)
	}
	if err := requireDeletionSessionIdentity("", &store.Device{}); err != nil {
		t.Fatal("truly unpaired device rejected")
	}
}

func TestDeletionLoginFailureDiagnosticOnlyClassifiesServiceErrors(t *testing.T) {
	const warning = "Got %d/%s connect failure, assuming automatic reconnect will handle it"
	for _, tc := range []struct {
		format string
		code   any
		want   string
	}{
		{warning, 500, "whatsapp_cleanup_provider"},
		{warning, 503, "whatsapp_cleanup_provider"},
		{warning, 401, "whatsapp_cleanup_connection"},
		{warning, "500", "whatsapp_cleanup_connection"},
		{"unrelated warning", 500, "whatsapp_cleanup_connection"},
	} {
		diagnostic := &deletionLoginDiagnostic{Logger: waLog.Noop}
		diagnostic.Warnf(warning)
		diagnostic.Warnf(tc.format, tc.code, "sensitive-payload-must-not-propagate")
		if got := deletionFailureCode(diagnostic.classify(errDeletionConnection)); got != tc.want {
			t.Fatalf("unexpected code %s", got)
		}
		for _, err := range []error{nil, context.DeadlineExceeded, repository.ErrDeviceSessionConflict, errDeletionLogout, errDeletionStoreRetained} {
			if diagnostic.classify(err) != err {
				t.Fatal("a log message changed the cleanup outcome")
			}
		}
	}
}
