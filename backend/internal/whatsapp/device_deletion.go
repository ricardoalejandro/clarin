package whatsapp

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/ws"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
)

var (
	ErrDeviceDisconnected    = errors.New("dispositivo desconectado")
	errDeletionStoreRetained = errors.New("deletion session store still present")
	errDeletionConnection    = errors.New("deletion connection failed")
	errDeletionProvider      = errors.New("WhatsApp service error during login")
	errDeletionUnavailable   = errors.New("deletion provider unavailable")
	errDeletionLogout        = errors.New("deletion logout failed")
	errDeletionReservation   = errors.New("companion reservation busy")
)

func (p *DevicePool) acquireDeviceOperation(ctx context.Context, accountID, deviceID uuid.UUID) (func(), error) {
	if held, ok := ctx.Value(deviceLifecycleContextKey{}).(uuid.UUID); ok && held == deviceID {
		return func() {}, nil // The outer operation owns this same resource lock.
	}
	lock := p.deviceLifecycleLock(deviceID)
	if err := lock.permits.Acquire(ctx, 1); err != nil {
		return nil, err
	}
	if err := p.repos.Device.Active(ctx, accountID, deviceID); err != nil {
		lock.RUnlock()
		return nil, err
	}
	return lock.RUnlock, nil
}

func (p *DevicePool) retainDeviceOperation(ctx context.Context, accountID, deviceID uuid.UUID) (context.Context, func(), error) {
	release, err := p.acquireDeviceOperation(ctx, accountID, deviceID)
	if err != nil {
		return ctx, nil, err
	}
	return context.WithValue(ctx, deviceLifecycleContextKey{}, deviceID), release, nil
}

func deviceSessionFingerprint(device *store.Device) string {
	if device == nil || device.ID == nil || device.IdentityKey == nil || device.NoiseKey == nil {
		return ""
	}
	data := []byte(device.ID.String()) // Full companion identity, never ToNonAD().
	data = append(data, device.IdentityKey.Pub[:]...)
	data = append(data, device.NoiseKey.Pub[:]...)
	data = binary.BigEndian.AppendUint32(data, device.RegistrationID)
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func requireDeletionSessionIdentity(jid string, liveStore *store.Device) error {
	if liveStore != nil && liveStore.ID != nil && liveStore.ID.String() != jid {
		return repository.ErrDeviceSessionConflict
	}
	return nil
}

func deletionRetryDelay(attempt int, jitter float64) time.Duration {
	delays := []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute, 5 * time.Minute, 15 * time.Minute}
	if attempt < 1 {
		attempt = 1
	}
	if attempt > len(delays) {
		attempt = len(delays)
	}
	if jitter < 0 {
		jitter = 0
	}
	if jitter > 1 {
		jitter = 1
	}
	return time.Duration(float64(delays[attempt-1]) * (0.8 + 0.4*jitter))
}

func deletionFailureCode(err error) string {
	var networkErr net.Error
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, repository.ErrDeviceDeletionLeaseLost):
		return "whatsapp_cleanup_lease_lost"
	case errors.Is(err, errDeletionReservation):
		return "whatsapp_cleanup_reservation_busy"
	case errors.As(err, &pgErr) && pgErr.Code == "55P03":
		return "whatsapp_cleanup_sql_lock"
	case errors.As(err, &pgErr) && pgErr.Code == "57014":
		return "whatsapp_cleanup_sql_cancelled"
	case errors.Is(err, repository.ErrDeviceSessionConflict):
		return "whatsapp_session_identity_conflict"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, whatsmeow.ErrIQTimedOut), errors.As(err, &networkErr) && networkErr.Timeout():
		return "whatsapp_cleanup_timeout"
	case errors.Is(err, errDeletionProvider):
		return "whatsapp_cleanup_provider"
	case errors.Is(err, errDeletionConnection):
		return "whatsapp_cleanup_connection"
	case errors.Is(err, errDeletionUnavailable):
		return "whatsapp_cleanup_unavailable"
	case errors.Is(err, errDeletionLogout):
		return "whatsapp_cleanup_logout"
	default:
		return "whatsapp_cleanup_storage"
	}
}

func nextDeletionRetry(attempts int, now time.Time, jitter float64) time.Time {
	if attempts >= domain.MaxAutomaticDeletionAttempts {
		return time.Time{} // Paused until a human requests another attempt.
	}
	return now.Add(deletionRetryDelay(attempts, jitter))
}

func (p *DevicePool) DeleteDevice(ctx context.Context, accountID, deviceID uuid.UUID) (*domain.DeviceDeletionResult, error) {
	// Reserve a small part of the same request budget to reconcile a lost
	// COMMIT acknowledgment. Neither context can start work after its expiry.
	deadline, stop := context.WithTimeout(ctx, DeviceAdmissionTimeout)
	defer stop()
	until, _ := deadline.Deadline()
	admission, cancel := context.WithDeadline(deadline, until.Add(-250*time.Millisecond))
	defer cancel()
	start := time.Now()
	result, err := p.admitDeletion(admission, deadline, accountID, deviceID)
	if err != nil && !errors.Is(err, repository.ErrDeviceCommitUnknown) && (errors.Is(err, context.DeadlineExceeded) || admission.Err() != nil) {
		err = ErrDeviceLifecycleBusy
	}
	var operation uuid.UUID
	if result != nil {
		operation = result.OperationID
	}
	log.Printf("[DeviceDelete] admission operation=%s elapsed_ms=%d accepted=%t busy=%t", operation, time.Since(start).Milliseconds(), err == nil, errors.Is(err, ErrDeviceLifecycleBusy))
	return result, err
}

func (p *DevicePool) admitDeletion(ctx, deadline context.Context, accountID, deviceID uuid.UUID) (*domain.DeviceDeletionResult, error) {
	// Repeated requests for an already committed operation do not wait for
	// resource locks or restart any provider work during finalization.
	if pending, err := p.repos.Device.PendingDeletion(ctx, accountID, deviceID); err != nil || pending != nil {
		return pending, err
	}
	release, err := p.beginDeviceChange(ctx, accountID, deviceID)
	if err != nil {
		return nil, err
	}
	defer release()
	// The first request may have committed while duplicates were queued.
	if pending, err := p.repos.Device.PendingDeletion(ctx, accountID, deviceID); err != nil || pending != nil {
		return pending, err
	}
	device, err := p.repos.Device.GetByID(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	if device == nil || device.AccountID != accountID {
		return nil, repository.ErrDeviceNotFound
	}
	if device.Provider != nil && *device.Provider == domain.DeviceProviderWhatsAppCloudAPI {
		return nil, repository.ErrDeviceDeletionUnsupported
	}
	jid := ""
	if device.JID != nil {
		jid = *device.JID
	}
	// A pairing callback assigns Store.ID just before its guarded Save. Never
	// classify that handoff window as an unpaired device eligible for deletion.
	instance := p.GetDevice(deviceID)
	liveJID, liveFingerprint := instance.companionIdentity()
	if device.Deletion == nil && instance != nil && instance.Client != nil {
		if liveJID != "" && liveJID != jid {
			return nil, repository.ErrDeviceSessionConflict
		}
		if liveJID == "" {
			if identityErr := requireDeletionSessionIdentity(jid, instance.Client.Store); identityErr != nil {
				return nil, identityErr
			}
		}
	}
	fingerprint := ""
	if device.Deletion == nil && jid != "" {
		parsed, parseErr := types.ParseJID(jid)
		if parseErr != nil {
			return nil, repository.ErrDeviceSessionConflict
		}
		waDevice, readErr := p.store.GetDevice(ctx, parsed)
		if readErr != nil {
			return nil, readErr
		}
		if waDevice == nil && p.hasAvailableSession(jid) {
			return nil, repository.ErrDeviceSessionConflict
		}
		fingerprint = deviceSessionFingerprint(waDevice)
		if waDevice != nil && liveFingerprint != "" && liveFingerprint != fingerprint {
			return nil, repository.ErrDeviceSessionConflict
		}
		// Preserve only the authenticated ownership ledger before the session is
		// removed. History reconciliation is a separate connection/sync operation.
		if waDevice != nil && waDevice.ID != nil {
			if _, err = p.repos.Chat.BindWhatsAppOwner(ctx, accountID, deviceID, waDevice.ID.ToNonAD().String(), waDevice.LID.ToNonAD().String(), fingerprint); err != nil {
				return nil, err
			}
		}
	}
	result, err := p.repos.Device.BeginDeletion(ctx, accountID, deviceID, jid, fingerprint)
	if errors.Is(err, repository.ErrDeviceCommitUnknown) {
		if known, readErr := p.repos.Device.PendingDeletion(deadline, accountID, deviceID); readErr == nil && known != nil {
			result, err = known, nil
		}
	}
	if err != nil {
		return nil, err
	}
	// No provider or pool changes before durable commit.
	p.suspendDeletedDevice(deviceID, result.OperationID)
	p.broadcastDeviceDeletion(accountID, result)
	p.startDeletionWorkers()
	return result, nil
}

// A database store can be missing while a client still retains session keys.
// Local-only cleanup must never discard or take ownership of that session.
func (p *DevicePool) hasAvailableSession(jid string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, instance := range p.devices {
		if instance.sessionContainer.revocationRecorded() {
			continue
		}
		if liveJID, _ := instance.companionIdentity(); liveJID == jid && jid != "" {
			return true
		}
	}
	return false
}

func finishMissingDeviceSession(job *repository.DeviceDeletion, available bool, checkpoint func() error, finish func() (*domain.DeviceDeletionResult, error)) (*domain.DeviceDeletionResult, error) {
	if available || (job.Fingerprint != "" && job.Phase != "remote_unlinked") {
		return nil, repository.ErrDeviceSessionConflict
	}
	if job.Phase != "remote_unlinked" {
		if err := checkpoint(); err != nil {
			return nil, err
		}
		job.Phase = "local_detached"
	}
	return finish()
}

func (p *DevicePool) suspendDeletedDevice(deviceID, operationID uuid.UUID) {
	p.mu.Lock()
	instance := p.devices[deviceID]
	delete(p.devices, deviceID)
	target := p.onDemandSyncTargets[deviceID]
	if target != nil {
		target.stop()
	}
	delete(p.onDemandSyncTargets, deviceID)
	p.mu.Unlock()
	if instance != nil {
		instance.mu.Lock()
		instance.retired = true
		instance.revocationOperationID = operationID
		p.cancelSessionWork(instance)
		instance.Status = domain.DeviceStatusDeleting
		instance.clearPairingLocked()
		instance.ReceiveMessages = false
		if instance.stopReconnect != nil {
			close(instance.stopReconnect)
			instance.stopReconnect = nil
		}
		instance.reconnecting = false
		instance.mu.Unlock()
		if instance.Client != nil && !p.holdForLogout(operationID, instance.Client) {
			go instance.Client.Disconnect()
		}
	}
	if target != nil && p.hub != nil {
		p.hub.TryBroadcast(&ws.Message{AccountID: target.AccountID.String(), RequiredPermission: domain.PermChats, Event: ws.EventHistorySyncComplete, Data: target.event(true, "El dispositivo se está eliminando.")})
	}
}

func (p *DevicePool) broadcastDeviceDeletion(accountID uuid.UUID, result *domain.DeviceDeletionResult) {
	if p.hub != nil {
		p.hub.TryBroadcast(&ws.Message{AccountID: accountID.String(), Event: "device_deletion", Data: result})
	}
	if p.cache != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = p.cache.DelPattern(ctx, "chats:"+accountID.String()+":*")
			_ = p.cache.DelPattern(ctx, "contacts:"+accountID.String()+":*")
		}()
	}
}

func (p *DevicePool) startDeletionWorkers() {
	p.deletionOnce.Do(func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.shuttingDown {
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		p.deletionCancel = cancel
		for i := 0; i < 2; i++ {
			p.deletionWG.Add(1)
			go func() { defer p.deletionWG.Done(); p.deletionWorker(ctx) }()
		}
	})
}

func (p *DevicePool) deletionWorker(ctx context.Context) {
	var claimFailureLogged bool
	for {
		if ctx.Err() != nil {
			return
		}
		claimCtx, claimCancel := context.WithTimeout(ctx, 5*time.Second)
		job, err := p.repos.Device.ClaimDeletion(claimCtx)
		claimCancel()
		if err != nil && !claimFailureLogged && ctx.Err() == nil {
			log.Print("[DeviceDelete] cannot claim deletion, retrying")
		}
		claimFailureLogged = err != nil
		if err != nil || job == nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
			continue
		}
		started := time.Now()
		var timing deletionTiming
		attemptCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
		result, cleanupErr := p.runDeletionAttempt(attemptCtx, job, &timing)
		cancel()
		timing.finish()
		if cleanupErr == nil {
			timing.log(job, time.Since(started), "completed", false, true)
			p.broadcastDeviceDeletion(job.AccountID, result)
			continue
		}
		code := timing.failureCode(cleanupErr)
		next := nextDeletionRetry(job.Attempts, time.Now(), rand.Float64())
		if ctx.Err() != nil {
			// A shutdown must not leave the operation waiting for user input.
			next, code = time.Now(), ""
		}
		retryCtx, retryCancel := context.WithTimeout(context.Background(), 5*time.Second)
		err = p.repos.Device.RetryDeletion(retryCtx, job, next, code)
		retryCancel()
		timing.log(job, time.Since(started), code, next.IsZero(), err == nil)
	}
}

// Only fixed stage names and an opaque operation ID enter diagnostics. Never
// log raw database/provider errors, session identifiers or credentials.
type deletionTiming struct {
	stage string
	since time.Time
	ms    map[string]int64
}

func (t *deletionTiming) enter(stage string) {
	if t.ms == nil {
		t.ms = make(map[string]int64)
	} else {
		t.finish()
	}
	t.stage, t.since = stage, time.Now()
}

func (t *deletionTiming) finish() {
	t.ms[t.stage] += time.Since(t.since).Milliseconds()
}

func (t *deletionTiming) failureCode(err error) string {
	code := deletionFailureCode(err)
	if code != "whatsapp_cleanup_timeout" {
		return code
	}
	switch t.stage {
	case "lifecycle":
		return "whatsapp_cleanup_lifecycle_timeout"
	case "provider":
		return "whatsapp_cleanup_provider_timeout"
	case "finalize":
		return "whatsapp_cleanup_sql_timeout"
	case "reservation":
		return "whatsapp_cleanup_reservation_timeout"
	case "store":
		return "whatsapp_cleanup_storage_timeout"
	}
	return code
}

func (t *deletionTiming) log(job *repository.DeviceDeletion, elapsed time.Duration, code string, paused, recorded bool) {
	log.Printf("[DeviceDelete] operation=%s attempt=%d stage=%s code=%s elapsed_ms=%d total_ms=%d queue_ms=%d lifecycle_ms=%d reservation_ms=%d store_ms=%d provider_ms=%d finalize_ms=%d delete_sql_ms=%d commit_ms=%d paused=%t recorded=%t",
		job.OperationID, job.Attempts, t.stage, code, elapsed.Milliseconds(), job.AgeAtClaimMS+elapsed.Milliseconds(), job.QueueMS, t.ms["lifecycle"], t.ms["reservation"], t.ms["store"], t.ms["provider"], t.ms["finalize"], job.DeleteSQLMS, job.CommitMS, paused, recorded)
}

// Checkpoint before DeleteDevice is essential: Logout calls this public
// Container interface only after the remote ACK. A restart can consequently
// distinguish an already removed store from an unverified missing session.
type deletionCheckpointContainer struct {
	store.DeviceContainer
	repo    deletionCheckpointRepository
	job     *repository.DeviceDeletion
	ctx     context.Context
	mu      sync.Mutex
	closed  bool
	removed chan error
}

type deletionCheckpointRepository interface {
	VerifyDeletion(context.Context, *repository.DeviceDeletion) error
	CheckpointUnlinked(context.Context, *repository.DeviceDeletion) error
}

// Reconnection also saves push-name/account state through this interface.
// A late callback must not overwrite a replacement session after its lease
// or bounded cleanup attempt expires.
func (c *deletionCheckpointContainer) PutDevice(ctx context.Context, device *store.Device) error {
	if c.ctx != nil {
		ctx = c.ctx
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return repository.ErrDeviceDeletionLeaseLost
	}
	if deviceSessionFingerprint(device) != c.job.Fingerprint {
		return repository.ErrDeviceSessionConflict
	}
	if err := c.repo.VerifyDeletion(ctx, c.job); err != nil {
		return err
	}
	return c.DeviceContainer.PutDevice(ctx, device)
}

func (c *deletionCheckpointContainer) DeleteDevice(ctx context.Context, device *store.Device) (err error) {
	if c.ctx != nil {
		ctx = c.ctx
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return repository.ErrDeviceDeletionLeaseLost
	}
	c.closed = true
	if c.removed != nil {
		defer func() { c.removed <- err }()
	}
	if deviceSessionFingerprint(device) != c.job.Fingerprint {
		return repository.ErrDeviceSessionConflict
	}
	if err := c.repo.VerifyDeletion(ctx, c.job); err != nil {
		return err
	}
	if err := c.repo.CheckpointUnlinked(ctx, c.job); err != nil {
		return err
	}
	return c.DeviceContainer.DeleteDevice(ctx, device)
}

// Stop callbacks before releasing the session reservation. In particular a
// late push-name save cannot recreate keys after confirmed removal.
func (c *deletionCheckpointContainer) stop() {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
}

func publishDeletionReadiness(ready chan<- error, event any) {
	var err error
	switch event.(type) {
	case *events.Connected:
	case *events.LoggedOut:
		// Whatsmeow dispatches LoggedOut concurrently with Store.Delete.
		// Only the checkpoint container can confirm the deletion has finished.
		return
	case *events.StreamReplaced:
		err = repository.ErrDeviceSessionConflict
	case *events.StreamError, *events.Disconnected:
		err = errDeletionConnection
	case events.PermanentDisconnect:
		err = errDeletionUnavailable
	default:
		return
	}
	select {
	case ready <- err:
	default:
	}
}

// The pinned Whatsmeow client reports 500/503 login failures only through
// Warnf followed by Disconnected. Capture a boolean for the user-facing
// diagnosis. Never forward log arguments or use this hint to authorize a
// deletion. If the library changes the template, keep the generic error.
type deletionLoginDiagnostic struct {
	waLog.Logger
	providerError atomic.Bool
}

func (d *deletionLoginDiagnostic) Warnf(format string, args ...any) {
	if format != "Got %d/%s connect failure, assuming automatic reconnect will handle it" || len(args) == 0 {
		return
	}
	if code, ok := args[0].(int); ok && (code == int(events.ConnectFailureInternalServerError) || code == int(events.ConnectFailureServiceUnavailable)) {
		d.providerError.Store(true)
	}
}

func (d *deletionLoginDiagnostic) classify(err error) error {
	if err == errDeletionConnection && d.providerError.Load() {
		return errDeletionProvider
	}
	return err
}

func newDeletionClient(device *store.Device, logger waLog.Logger) *whatsmeow.Client {
	// The short-lived connection is for logout only. Its login must not
	// import peer mappings into a shared SQL store.
	device.LIDs = &store.NoopStore{}
	return whatsmeow.NewClient(device, logger)
}

// Limit the HTTP upgrade independently of the overall cleanup budget. Do
// not use a short-lived ConnectContext child: it also owns the live socket.
func connectDeletionClient(ctx context.Context, client *whatsmeow.Client, transport http.RoundTripper) error {
	client.EnableAutoReconnect = false
	// This socket exists only to unlink. Never let a history notification
	// spawn detached writes against a store being removed. Keep SDK receipts.
	client.ManualHistorySyncDownload = true
	client.SetWebsocketHTTPClient(&http.Client{Timeout: 20 * time.Second, Transport: transport})
	if err := client.ConnectContext(ctx); err != nil {
		return errors.Join(errDeletionConnection, err)
	}
	return nil
}

func awaitDeletionLogout(ctx context.Context, ready, removed <-chan error, logout func() error) error {
	select {
	case err := <-removed:
		return err // External revocation confirmed through the guarded store.
	case err := <-ready:
		if err != nil {
			return err
		}
	case <-ctx.Done():
		return ctx.Err()
	}
	// If both callbacks arrived before the worker ran, prefer the completed
	// store operation over a queued Connected event from the same socket.
	select {
	case err := <-removed:
		return err
	case <-ctx.Done():
		return ctx.Err()
	default:
	}
	if err := logout(); err != nil {
		// Logout wraps errors from the store, including a concurrent external
		// revocation. Preserve the checkpoint outcome when one is available.
		select {
		case storeErr := <-removed:
			return storeErr
		default:
			return err
		}
	}
	select {
	case err := <-removed:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *DevicePool) cleanupDeletedDevice(ctx context.Context, job *repository.DeviceDeletion) (*domain.DeviceDeletionResult, error) {
	return p.runDeletionAttempt(ctx, job, &deletionTiming{})
}

func (p *DevicePool) runDeletionAttempt(ctx context.Context, job *repository.DeviceDeletion, timing *deletionTiming) (*domain.DeviceDeletionResult, error) {
	// The lifecycle wait must consume the same attempt budget as the rest of
	// cleanup. A worker that waited behind a new lease cannot retire its client.
	timing.enter("lifecycle")
	lock := p.deviceLifecycleLock(job.DeviceID)
	if err := lock.lockContext(ctx); err != nil {
		return nil, err
	}
	timing.enter("reservation")
	if err := p.repos.Device.VerifyDeletion(ctx, job); err != nil {
		lock.Unlock()
		return nil, err
	}
	p.suspendDeletedDevice(job.DeviceID, job.OperationID)
	lock.Unlock()
	live := p.takeLogoutClient(job.OperationID)
	if live != nil {
		defer live.Disconnect()
		container, ok := live.Store.Container.(*activeDeviceContainer)
		if !ok || container == nil || container.device != live.Store || container.accountID != job.AccountID || container.deviceID != job.DeviceID {
			return nil, repository.ErrDeviceSessionConflict
		}
		s := container.identity.Load()
		if s == nil || job.JID == "" || job.Fingerprint == "" || s.jid != job.JID || s.fingerprint != job.Fingerprint {
			return nil, repository.ErrDeviceSessionConflict
		}
		if container.revocationRecorded() {
			live = nil // The checkpoint, not this obsolete socket, now owns cleanup.
		}
	}
	// Session-level reservation also fences a late worker whose lease expired.
	conn, err := p.repos.DB().Acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()
	session := p.repos.Device.DeletionSession(conn)
	if job.JID != "" {
		var locked bool
		if err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1::text,71127))`, job.JID).Scan(&locked); err != nil {
			return nil, err
		}
		if !locked {
			return nil, errDeletionReservation
		}
		defer func() {
			unlockCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if _, unlockErr := conn.Exec(unlockCtx, `SELECT pg_advisory_unlock(hashtextextended($1::text,71127))`, job.JID); unlockErr != nil {
				_ = conn.Conn().Close(context.Background())
			}
		}()
		if err = session.VerifyDeletion(ctx, job); err != nil {
			return nil, err
		}
	}
	if job.JID == "" {
		timing.enter("finalize")
		return p.repos.Device.FinishLocalDeletion(ctx, job, conn)
	}
	timing.enter("store")
	jid, err := types.ParseJID(job.JID)
	if err != nil {
		return nil, repository.ErrDeviceSessionConflict
	}
	waDevice, err := p.store.GetDevice(ctx, jid)
	if err != nil {
		return nil, err
	}
	if waDevice == nil {
		return finishMissingDeviceSession(job, live != nil || p.hasAvailableSession(job.JID), func() error {
			return p.repos.Device.CheckpointLocalDetachment(ctx, job, conn)
		}, func() (*domain.DeviceDeletionResult, error) {
			timing.enter("finalize")
			if job.Phase == "local_detached" {
				return p.repos.Device.FinishLocalDeletion(ctx, job, conn)
			}
			return session.FinishRemoteDeletion(ctx, job)
		})
	}
	if job.Phase == "local_detached" {
		return nil, repository.ErrDeviceSessionConflict
	}
	if job.Fingerprint == "" || deviceSessionFingerprint(waDevice) != job.Fingerprint {
		return nil, repository.ErrDeviceSessionConflict
	}
	checkpoint := &deletionCheckpointContainer{DeviceContainer: waDevice.Container, repo: session, job: job, ctx: ctx, removed: make(chan error, 1)}
	waDevice.Container = checkpoint
	defer checkpoint.stop()
	if job.Phase == "remote_unlinked" {
		if err = waDevice.Delete(ctx); err != nil {
			return nil, err
		}
		return p.finishConfirmedDeletion(ctx, job, jid, session, timing)
	}
	if live != nil {
		if live.IsLoggedIn() && live.IsConnected() {
			if err := session.VerifyDeletion(ctx, job); err != nil {
				return nil, err
			}
			timing.enter("provider")
			if err := p.logoutLiveDevice(ctx, job, live.Store, checkpoint, live.Logout); err != nil {
				return nil, err
			}
			return p.finishConfirmedDeletion(ctx, job, jid, session, timing)
		}
		// The socket closed while queued. Stop any reconnect before dialing.
		live.Disconnect()
	}
	configureDeviceProps()
	diagnostic := &deletionLoginDiagnostic{Logger: waLog.Noop}
	client := newDeletionClient(waDevice, diagnostic)
	defer client.Disconnect()
	ready := make(chan error, 1)
	client.AddEventHandler(func(evt interface{}) { publishDeletionReadiness(ready, evt) })
	timing.enter("provider")
	if err = connectDeletionClient(ctx, client, nil); err != nil {
		return nil, err
	}
	err = awaitDeletionLogout(ctx, ready, checkpoint.removed, func() error {
		if verifyErr := session.VerifyDeletion(ctx, job); verifyErr != nil {
			return verifyErr
		}
		if logoutErr := client.Logout(ctx); logoutErr != nil {
			return errors.Join(errDeletionLogout, logoutErr)
		}
		return nil
	})
	if err != nil {
		return nil, diagnostic.classify(err)
	}
	return p.finishConfirmedDeletion(ctx, job, jid, session, timing)
}

func (p *DevicePool) finishConfirmedDeletion(ctx context.Context, job *repository.DeviceDeletion, jid types.JID, session *repository.DeviceDeletionSession, timing *deletionTiming) (*domain.DeviceDeletionResult, error) {
	timing.enter("store")
	// Library-confirmed revocation also traverses the checkpoint wrapper. No
	// session is erased on a transport/auth error merely to make progress.
	if err := session.Unlinked(ctx, job); err != nil {
		return nil, err
	}
	remaining, err := p.store.GetDevice(ctx, jid)
	if err != nil {
		return nil, err
	}
	if remaining != nil {
		if deviceSessionFingerprint(remaining) != job.Fingerprint {
			return nil, repository.ErrDeviceSessionConflict
		}
		return nil, errDeletionStoreRetained
	}
	timing.enter("finalize")
	return session.FinishRemoteDeletion(ctx, job)
}
