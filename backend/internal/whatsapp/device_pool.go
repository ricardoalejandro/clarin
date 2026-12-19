package whatsapp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib" // PostgreSQL driver for whatsmeow sqlstore
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/storage"
	"github.com/naperu/clarin/internal/ws"
	"github.com/naperu/clarin/pkg/cache"
	"github.com/naperu/clarin/pkg/config"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
)

// ErrOutboundSuppressed is returned before any WhatsApp transmission when the
// recipient identity is protected by Contact DNC or its durable tombstone.
var ErrOutboundSuppressed = errors.New("contacto marcado como no contactar")

// ErrHistorySyncInProgress protects a WhatsApp Web device from overlapping
// on-demand history requests, which cannot be correlated safely by the
// protocol when they run concurrently.
var ErrHistorySyncInProgress = errors.New("ya hay una recuperación de historial activa en este dispositivo")

// ErrHistorySyncReceiveDisabled avoids reserving a protocol request that the
// device is configured to discard when its response arrives.
var ErrHistorySyncReceiveDisabled = errors.New("la recepción de mensajes está desactivada en este dispositivo")

// strPtr returns a pointer to a string
func strPtr(s string) *string {
	return &s
}

func boolPtr(value bool) *bool {
	return &value
}

func canonicalReactionSenderJID(raw string) string {
	raw = strings.TrimSpace(raw)
	jid, err := types.ParseJID(raw)
	if err != nil || jid.User == "" {
		return raw
	}
	return jid.ToNonAD().String()
}

func ownReactionSenderJID(instance *DeviceInstance) string {
	if instance != nil && instance.Client != nil && instance.Client.Store != nil && instance.Client.Store.ID != nil {
		return instance.Client.Store.ID.ToNonAD().String()
	}
	if instance == nil {
		return ""
	}
	return canonicalReactionSenderJID(instance.JID)
}

func reactionEventPayload(chatID uuid.UUID, targetMessageID, senderJID, senderName, emoji string, isFromMe bool, timestamp time.Time, provider, operationID string) map[string]interface{} {
	payload := map[string]interface{}{
		"chat_id":           chatID.String(),
		"target_message_id": targetMessageID,
		"sender_jid":        senderJID,
		"sender_name":       senderName,
		"emoji":             emoji,
		"is_from_me":        isFromMe,
		"removed":           emoji == "",
		"timestamp":         timestamp,
		"provider":          provider,
	}
	if operationID != "" {
		payload["operation_id"] = operationID
	}
	return payload
}

func reactionTargetSenderJID(chat types.JID, targetSenderJID string, targetFromMe bool) (types.JID, error) {
	if targetFromMe {
		return types.EmptyJID, nil
	}
	if targetSenderJID = strings.TrimSpace(targetSenderJID); targetSenderJID != "" {
		sender, err := types.ParseJID(targetSenderJID)
		if err != nil || sender.User == "" {
			return types.EmptyJID, fmt.Errorf("invalid reaction target sender JID")
		}
		return sender.ToNonAD(), nil
	}
	if chat.Server == types.GroupServer {
		return types.EmptyJID, fmt.Errorf("reaction target sender JID is required for group messages")
	}
	return chat.ToNonAD(), nil
}

func reactionEventTimestamp(fallback time.Time, senderTimestampMS int64) time.Time {
	if senderTimestampMS > 0 {
		return time.UnixMilli(senderTimestampMS)
	}
	return fallback
}

// DeviceHealthMetrics tracks health-related counters per device
type DeviceHealthMetrics struct {
	DisconnectCount  int64     `json:"disconnect_count"`
	ReconnectCount   int64     `json:"reconnect_count"`
	SendErrorCount   int64     `json:"send_error_count"`
	SendSuccessCount int64     `json:"send_success_count"`
	LastConnected    time.Time `json:"last_connected"`
	LastDisconnected time.Time `json:"last_disconnected"`
	LastSendError    time.Time `json:"last_send_error,omitempty"`
	LastSendSuccess  time.Time `json:"last_send_success,omitempty"`
	UptimeStart      time.Time `json:"uptime_start"`
}

// DeviceHealthSummary is returned by the health endpoint
type DeviceHealthSummary struct {
	ID        uuid.UUID           `json:"id"`
	JID       string              `json:"jid"`
	Status    string              `json:"status"`
	Connected bool                `json:"connected"`
	Metrics   DeviceHealthMetrics `json:"metrics"`
}

// DeviceInstance represents a single WhatsApp connection
type DeviceInstance struct {
	work                  sessionWork
	ID                    uuid.UUID
	AccountID             uuid.UUID
	Client                *whatsmeow.Client
	JID                   string
	Status                string
	QRCode                string
	ReceiveMessages       bool // when false, incoming messages are silently dropped
	dotReceipts           bool // force delivery receipts only for a live Dot subscription
	InitialPairing        bool // consumes contact import only for the first QR pairing, never a resumed session
	Metrics               DeviceHealthMetrics
	mu                    sync.RWMutex
	connectionEvents      sync.Mutex // Orders login, disconnection and logout callbacks.
	sessionContainer      *activeDeviceContainer
	revocationOperationID uuid.UUID // Set only when this exact client is retired for deletion.
	// reconnect control
	reconnecting  bool
	stopReconnect chan struct{}
	stopPairing   chan struct{}
	retired       bool
}

// A stored companion session is a restart/reconnection, never a request to
// import contacts or collapse CRM records based on newly learned identities.
func deviceNeedsInitialContactSync(device *store.Device) bool {
	return device != nil && device.ID == nil
}
func (instance *DeviceInstance) consumeInitialPairingContactSync() bool {
	instance.mu.Lock()
	defer instance.mu.Unlock()
	initial := instance.InitialPairing
	instance.InitialPairing = false
	return initial
}

// DevicePool manages multiple WhatsApp connections
// onDemandSyncTarget tracks a pending on-demand history sync request
type onDemandSyncTarget struct {
	AccountID    uuid.UUID
	DeviceID     uuid.UUID
	ChatID       uuid.UUID
	ChatJID      string
	RequestID    uuid.UUID
	Saved        int
	Hydrated     int
	Repaired     int
	Anchor       *types.MessageInfo
	sameSecond   map[types.MessageID]bool
	waiting      bool
	processing   bool
	phoneDone    bool
	noAccess     bool
	providerID   types.MessageID
	deadline     time.Time
	timer        *time.Timer
	generation   *workGeneration
	stopWatching func() bool
}

type DevicePool struct {
	devices             map[uuid.UUID]*DeviceInstance
	store               *sqlstore.Container
	repos               *repository.Repositories
	hub                 *ws.Hub
	cfg                 *config.Config
	storage             *storage.Storage
	cache               *cache.Cache
	mu                  sync.RWMutex
	startTime           time.Time
	onDemandSyncTargets map[uuid.UUID]*onDemandSyncTarget // one active request per device
	lifecycleLocks      sync.Map
	groupSyncLocks      sync.Map
	logoutClients       map[uuid.UUID]*whatsmeow.Client
	deletionOnce        sync.Once
	deletionCancel      context.CancelFunc
	deletionWG          sync.WaitGroup
	shuttingDown        bool
	dotReceiptsWake     chan struct{}
}

// NewDevicePool creates a new device pool
func NewDevicePool(cfg *config.Config, repos *repository.Repositories, hub *ws.Hub) (*DevicePool, error) {
	// Initialize whatsmeow store with PostgreSQL
	dbLog := waLog.Stdout("Database", "DEBUG", true)
	container, err := sqlstore.New(context.Background(), "pgx", cfg.DatabaseURL, dbLog)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize whatsmeow store: %w", err)
	}

	// Warm up LID mapping cache for @lid -> phone resolution
	if container.LIDMap != nil {
		if err := container.LIDMap.FillCache(context.Background()); err != nil {
			log.Printf("[DevicePool] Warning: failed to fill LID cache: %v", err)
		} else {
			log.Printf("[DevicePool] LID mapping cache loaded")
		}
	}

	return &DevicePool{
		devices:             make(map[uuid.UUID]*DeviceInstance),
		store:               container,
		repos:               repos,
		hub:                 hub,
		cfg:                 cfg,
		startTime:           time.Now(),
		onDemandSyncTargets: make(map[uuid.UUID]*onDemandSyncTarget),
		dotReceiptsWake:     make(chan struct{}, 1),
	}, nil
}

// SetStorage sets the storage instance for media handling
func (p *DevicePool) SetStorage(s *storage.Storage) {
	p.storage = s
}

// SetCache sets the Redis cache for invalidation on data changes
func (p *DevicePool) SetCache(c *cache.Cache) {
	p.cache = c
}

func (p *DevicePool) invalidateChatCaches(accountID, chatID uuid.UUID) {
	if p.hub != nil {
		if state, err := p.repos.Chat.State(context.Background(), accountID, chatID); err == nil {
			p.hub.BroadcastToAccountWithPermission(accountID, domain.PermChats, ws.EventChatUpdate, state)
		}
	}
	if p.cache == nil {
		return
	}
	_ = p.cache.DelPattern(context.Background(), "chats:"+accountID.String()+":*")
	_ = p.cache.DelPattern(context.Background(), "messages:"+accountID.String()+":"+chatID.String()+":*")
}

func (p *DevicePool) invalidateAccountMessageCaches(accountID uuid.UUID) {
	if p.cache == nil {
		return
	}
	_ = p.cache.DelPattern(context.Background(), "messages:"+accountID.String()+":*")
}

// SetReceiveMessages updates the in-memory receive flag for a connected device
func (p *DevicePool) SetReceiveMessages(deviceID uuid.UUID, value bool) {
	p.mu.RLock()
	instance, ok := p.devices[deviceID]
	p.mu.RUnlock()
	if ok {
		instance.mu.Lock()
		instance.ReceiveMessages = value
		if !value {
			instance.setDotReceiptsLocked(false)
		}
		instance.mu.Unlock()
	}
}

// LoadExistingDevices loads all existing devices and connects them
func (p *DevicePool) LoadExistingDevices(ctx context.Context) error {
	p.startDeletionWorkers()

	devices, err := p.repos.Device.GetAll(ctx)
	if err != nil {
		return fmt.Errorf("failed to get devices: %w", err)
	}

	for _, device := range devices {
		if device.Deletion != nil {
			continue
		}
		if device.Provider != nil && *device.Provider == domain.DeviceProviderWhatsAppCloudAPI {
			continue
		}
		if device.JID != nil && *device.JID != "" {
			// Device was previously connected, try to reconnect
			go func(d *domain.Device) {
				if err := p.ConnectDevice(ctx, d.ID); err != nil {
					log.Printf("[DevicePool] Failed to reconnect device %s: %v", d.ID, err)
				}
			}(device)
		} else if device.QRCode != nil || (device.Status != nil && *device.Status == domain.DeviceStatusConnecting) {
			// An unpaired challenge belongs to the previous process's socket.
			if err := p.repos.Device.UpdateStatus(ctx, device.AccountID, device.ID, domain.DeviceStatusDisconnected); err != nil {
				log.Printf("[QR] Failed to clear expired pairing device=%s", device.ID)
			}
		}
	}

	return nil
}

// CreateDevice creates a new device entry and returns it
func (p *DevicePool) CreateDevice(ctx context.Context, accountID uuid.UUID, name string) (*domain.Device, error) {
	status := domain.DeviceStatusDisconnected
	device := &domain.Device{
		AccountID: accountID,
		Name:      &name,
		Status:    &status,
	}

	if err := p.repos.Device.Create(ctx, device); err != nil {
		return nil, fmt.Errorf("failed to create device: %w", err)
	}

	return device, nil
}

var configureDeviceProps = sync.OnceFunc(func() {
	store.DeviceProps.Os = proto.String("Clarin CRM")
	store.DeviceProps.RequireFullSync = proto.Bool(true)
	store.DeviceProps.HistorySyncConfig.OnDemandReady = proto.Bool(true)
	store.DeviceProps.HistorySyncConfig.CompleteOnDemandReady = proto.Bool(true)
})

// ConnectDevice initializes and connects a WhatsApp client for a device.
func (p *DevicePool) ConnectDevice(ctx context.Context, deviceID uuid.UUID) error {
	return p.connectDevice(ctx, deviceID, nil)
}

func (p *DevicePool) connectDevice(ctx context.Context, deviceID uuid.UUID, retry *DeviceInstance) error {
	// Serialize dial, cancellation and provider callbacks for this device only.
	// A slow network handshake must not block the entire pool.
	lock := p.deviceLifecycleLock(deviceID)
	lock.Lock()
	defer lock.Unlock()
	device, err := p.repos.Device.GetByID(ctx, deviceID)
	if err != nil {
		return fmt.Errorf("failed to get device: %w", err)
	}
	if device == nil {
		return repository.ErrDeviceNotFound
	}
	if device.Deletion != nil {
		return repository.ErrDeviceDeleting
	}
	if device.Provider != nil && *device.Provider == domain.DeviceProviderWhatsAppCloudAPI {
		return repository.ErrDeviceDeletionUnsupported
	}
	previous := p.GetDevice(deviceID)
	if retry != nil {
		retry.mu.RLock()
		active := retry.reconnecting
		retry.mu.RUnlock()
		if retry != previous || !active {
			return nil // A newer attempt or explicit disconnect superseded this supervisor.
		}
	}
	if previous != nil && !previous.isRetired() && previous.Client.IsConnected() {
		return nil // Includes the existing socket waiting for a QR scan.
	}

	waDevice, err := resolveCompanion(ctx, p.store, device.JID)
	if err != nil {
		if errors.Is(err, ErrDeviceRelinkRequired) {
			if previous != nil {
				_ = p.stopDeviceConnection(previous, p.repos.Device)
			} else {
				_ = p.repos.Device.UpdateStatus(ctx, device.AccountID, deviceID, domain.DeviceStatusDisconnected)
			}
		}
		return fmt.Errorf("lookup companion session: %w", err)
	}

	configureDeviceProps()

	// Create client
	clientLog := waLog.Stdout("Client", "INFO", true)
	sessionContainer := newActiveDeviceContainer(p, device.AccountID, deviceID, waDevice)
	waDevice.Container = sessionContainer
	guardHistoryContacts(waDevice)
	client := whatsmeow.NewClient(waDevice, clientLog)
	client.ManualHistorySyncDownload = true
	client.EnableAutoReconnect = true
	client.AutoTrustIdentity = true
	client.EmitAppStateEventsOnFullSync = true
	// The websocket dialer applies this timeout only to the HTTP upgrade.
	dialClient := &http.Client{Timeout: 20 * time.Second}
	client.SetPreLoginHTTPClient(dialClient)
	client.SetWebsocketHTTPClient(dialClient)

	// Configure media HTTP client with SOCKS5 proxy to bypass CDN throttling.
	// WhatsApp CDN rate-limits/blocks large uploads (>100KB) from certain IPs.
	// Route media uploads through Cloudflare WARP SOCKS5 proxy for a clean IP.
	mediaTransport := &http.Transport{
		DisableKeepAlives:     true,
		ForceAttemptHTTP2:     false,
		TLSNextProto:          make(map[string]func(authority string, c *tls.Conn) http.RoundTripper),
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		DialContext: (&net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: -1,
		}).DialContext,
		TLSClientConfig: &tls.Config{
			NextProtos: []string{"http/1.1"},
		},
	}
	// If MEDIA_SOCKS5_PROXY is set (e.g. socks5://172.23.0.1:40001), route CDN uploads through it
	if proxyURL := os.Getenv("MEDIA_SOCKS5_PROXY"); proxyURL != "" {
		if parsed, err := url.Parse(proxyURL); err == nil {
			mediaTransport.Proxy = http.ProxyURL(parsed)
			log.Printf("[DevicePool] Media uploads will use SOCKS5 proxy: %s", proxyURL)
		} else {
			log.Printf("[DevicePool] WARNING: Invalid MEDIA_SOCKS5_PROXY URL: %s (%v)", proxyURL, err)
		}
	}
	client.SetMediaHTTPClient(&http.Client{
		Timeout:   120 * time.Second,
		Transport: mediaTransport,
	})

	// Create device instance
	instance := &DeviceInstance{
		ID:               deviceID,
		AccountID:        device.AccountID,
		Client:           client,
		Status:           domain.DeviceStatusConnecting,
		ReceiveMessages:  device.ReceiveMessages,
		InitialPairing:   deviceNeedsInitialContactSync(client.Store),
		sessionContainer: sessionContainer,
		work:             sessionWork{awaitingBinding: true},
	}
	// Never retain a recycled Fiber request in a long-lived provider callback.
	client.AddEventHandler(func(evt interface{}) {
		p.handleEvent(context.Background(), instance, evt)
	})

	// Fence cached provider facts before this paired session can emit events.
	if client.Store.ID != nil {
		if _, err = p.repos.Chat.BindWhatsAppOwner(ctx, instance.AccountID, instance.ID, client.Store.ID.ToNonAD().String(), client.Store.LID.ToNonAD().String(), deviceSessionFingerprint(client.Store)); err != nil {
			return fmt.Errorf("initialize conversation owner: %w", err)
		}
		if _, err = p.repos.Chat.EnsureWhatsAppIdentitySession(ctx, instance.AccountID, instance.ID, deviceSessionFingerprint(client.Store)); err != nil {
			return fmt.Errorf("initialize scoped identity session: %w", err)
		}
		// Keep an existing paired but offline device visible as waiting. No
		// inventory/provider work runs until the current client connects.
		if p.GroupsEnabledForAccount(instance.AccountID) && instance.ReceiveMessages {
			if _, err = p.repos.Chat.EnqueueWhatsAppIdentityRecovery(ctx, instance.AccountID, instance.ID, deviceSessionFingerprint(client.Store), "paired", nil); err != nil {
				log.Printf("[PeerIdentity] paired recovery enqueue unavailable account=%s device=%s", instance.AccountID, instance.ID)
			}
		}
	}
	return p.startDeviceConnection(ctx, instance, p.repos.Device)
}

// handleEvent processes WhatsApp events
func (p *DevicePool) handleEvent(ctx context.Context, instance *DeviceInstance, rawEvt interface{}) {
	if msg, ok := rawEvt.(*events.Message); ok {
		ctx = repository.WithMCPEventReceiptTime(ctx)
		if p.queueHistoryNotification(instance, msg) {
			return
		}
	}
	if history, ok := rawEvt.(*events.HistorySync); ok {
		// History has its own short leases, including the identity pre-pass.
		p.runHistoryEvent(ctx, instance, history)
		return
	}
	// A revoked client may already have left the pool for a pending deletion.
	// Going through Active here would discard the provider's confirmation.
	if evt, ok := rawEvt.(*events.LoggedOut); ok {
		p.handleLoggedOut(ctx, instance, evt)
		return
	}
	switch rawEvt.(type) {
	case *events.PairSuccess, *events.Connected:
		if instance.sessionContainer != nil {
			instance.sessionContainer.paired.Store(true)
		}
	}
	// Terminal events need the exclusive lifecycle lock, before taking a read lease.
	if p.handleTerminalConnectionEvent(instance, p.repos.Device, rawEvt) {
		return
	}
	switch rawEvt.(type) {
	case *events.Connected, *events.Disconnected:
		// Provider events may arrive on different goroutines. Serialize their
		// database writes and broadcasts without blocking unrelated devices.
		instance.connectionEvents.Lock()
		defer instance.connectionEvents.Unlock()
	}
	// Group metadata can require provider I/O. Only its database writes
	// belong under the device read lease.
	switch evt := rawEvt.(type) {
	case *events.JoinedGroup:
		p.handleJoinedGroup(ctx, instance, evt)
		return
	case *events.GroupInfo:
		p.handleGroupInfo(ctx, instance, evt)
		return
	}
	ctx, release, err := p.retainDeviceOperation(ctx, instance.AccountID, instance.ID)
	if err != nil {
		recordPeerIdentityPersistence(instance, err)
		return
	}
	defer release()
	if p.GetDevice(instance.ID) != instance || instance.isRetired() {
		return // A replaced client cannot mutate the new session.
	}
	switch rawEvt.(type) {
	case *events.Message, *events.Receipt:
		if instance.Client == nil || instance.Client.Store == nil {
			return
		}
		ctx = repository.WithCompanionSession(ctx, deviceSessionFingerprint(instance.Client.Store))
	}
	switch evt := rawEvt.(type) {
	case *events.Connected:
		p.handleConnected(ctx, instance)

	case *events.Disconnected:
		p.handleDisconnected(ctx, instance, p.repos.Device)

	case *events.Message:
		p.observePeerMessage(ctx, instance, evt)
		p.handleMessage(ctx, instance, evt)

	case *events.Receipt:
		p.handleReceipt(ctx, instance, evt)

	case *events.ChatPresence:
		p.handleChatPresence(ctx, instance, evt)

	case *events.Presence:
		p.handlePresence(ctx, instance, evt)

	case *events.PushName:
		p.observePeerPushName(ctx, instance, evt)
		p.handlePushName(ctx, instance, evt)

	case *events.BusinessName:
		p.observePeerBusinessName(ctx, instance, evt)
	case *events.AppState:
		p.observePeerIdentities(ctx, instance, peerAppStateObservations(evt))
	case *events.AppStateSyncComplete:
		recordPeerIdentitySyncComplete(instance, evt.Name)
	case *events.AppStateSyncError:
		recordPeerIdentitySyncError(instance, evt.Name, evt.Error)
	case *events.Contact:
		if err := p.observePeerIdentities(ctx, instance, peerContactObservation(evt)); err == nil {
			p.handleContactEvent(ctx, instance, evt)
		}

	case *events.NotifyAccountReachoutTimelock:
		endsAt := "unknown"
		if !evt.TimeEnforcementEnds.IsZero() {
			endsAt = evt.TimeEnforcementEnds.UTC().Format(time.RFC3339)
		}
		log.Printf("[Device %s] WhatsApp reachout timelock: active=%t enforcement_type=%q ends_at=%s",
			instance.ID, evt.IsActive, evt.EnforcementType, endsAt)
	}
}

// handleConnected processes connection events
func (p *DevicePool) handleConnected(ctx context.Context, instance *DeviceInstance) {
	if !instance.authenticated() || instance.Client.Store.ID == nil {
		return
	}

	// handleEvent holds the device lease through these writes. Replacements
	// need the same device's write lock, not a pool-wide lock during SQL.
	if p.GetDevice(instance.ID) != instance {
		return
	}
	jid := instance.Client.Store.ID.String()
	phone := strings.Split(instance.Client.Store.ID.User, "@")[0]

	// Update database
	if err := p.repos.Device.UpdateJID(ctx, instance.ID, jid, phone); err != nil {
		_ = p.stopDeviceConnection(instance, p.repos.Device)
		return
	}

	if _, err := p.repos.Chat.EnsureWhatsAppIdentitySession(ctx, instance.AccountID, instance.ID, deviceSessionFingerprint(instance.Client.Store)); err != nil {
		_ = p.stopDeviceConnection(instance, p.repos.Device)
		log.Printf("[PeerIdentity] session initialization unavailable account=%s device=%s", instance.AccountID, instance.ID)
		return
	}
	if _, err := p.repos.Chat.BindWhatsAppOwner(ctx, instance.AccountID, instance.ID, instance.Client.Store.ID.ToNonAD().String(), instance.Client.Store.LID.ToNonAD().String(), deviceSessionFingerprint(instance.Client.Store)); err != nil {
		_ = p.stopDeviceConnection(instance, p.repos.Device)
		log.Printf("[ChatContinuity] owner initialization unavailable account=%s device=%s", instance.AccountID, instance.ID)
		return
	}
	// A socket can close while the identity writes above are in progress.
	// Reconcile the durable status before exposing a connected line.
	if !instance.authenticated() {
		p.handleDisconnected(ctx, instance, p.repos.Device)
		return
	}
	instance.mu.Lock()
	if instance.retired || instance.Status == domain.DeviceStatusLoggedOut || !p.finishSessionBinding(instance) {
		instance.mu.Unlock()
		return
	}
	instance.JID = jid
	instance.Status = domain.DeviceStatusConnected
	instance.clearPairingLocked()
	instance.Metrics.LastConnected = time.Now()
	instance.Metrics.UptimeStart = time.Now()
	// Stop any active reconnect supervisor since we're connected now
	if instance.reconnecting {
		instance.reconnecting = false
		if instance.stopReconnect != nil {
			close(instance.stopReconnect)
			instance.stopReconnect = nil
		}
	}
	instance.mu.Unlock()

	syncInitialContacts := instance.consumeInitialPairingContactSync()
	select {
	case p.dotReceiptsWake <- struct{}{}:
	default:
	}
	if p.GroupsEnabledForAccount(instance.AccountID) {
		if err := p.EnqueueIdentityRecovery(ctx, instance.AccountID, instance.ID, "connected"); err != nil {
			log.Printf("[PeerIdentity] recovery enqueue unavailable account=%s device=%s", instance.AccountID, instance.ID)
		}
	}
	// Broadcast status
	p.hub.BroadcastDeviceStatus(instance.AccountID, instance.ID, domain.DeviceStatusConnected, "")

	log.Printf("[Device %s] Connected as %s", instance.ID, jid)

	// Bind every follow-up to this connection before scheduling it. Never
	// resolve a replacement client by device ID in a delayed callback.
	work, finish, err := p.startSessionWork(context.Background(), instance)
	if err != nil {
		return
	}
	go func() {
		defer finish()
		if err := p.reconcileDeviceChatContinuity(work, instance); err != nil && work.Err() == nil {
			log.Printf("[ChatContinuity] historical proof reconciliation unavailable account=%s device=%s", instance.AccountID, instance.ID)
		}
		if syncInitialContacts && work.Err() == nil {
			p.syncContacts(work, instance)
		}
		if work.Err() == nil && p.GroupsEnabledForAccount(instance.AccountID) {
			if _, err := p.syncSessionGroups(work, instance); err != nil && work.Err() == nil {
				log.Printf("[Groups] discovery unavailable device=%s", instance.ID)
			}
		}
	}()
}

// handleDisconnected processes disconnection events
func (p *DevicePool) handleDisconnected(ctx context.Context, instance *DeviceInstance, repo deviceConnectionStore) {
	instance.mu.Lock()
	if instance.retired || instance.Status == domain.DeviceStatusLoggedOut {
		instance.mu.Unlock()
		return
	}
	if instance.stopPairing != nil {
		// A cut can race the QR terminal event or follow PairSuccess, when
		// the channel is already closed. End this attempt exactly once.
		instance.mu.Unlock()
		_ = p.stopDeviceConnection(instance, repo)
		return
	}
	instance.clearPairingLocked()
	instance.Status = domain.DeviceStatusDisconnected
	instance.setDotReceiptsLocked(false)
	instance.work.endSocket(true)
	instance.Metrics.DisconnectCount++
	instance.Metrics.LastDisconnected = time.Now()
	alreadyReconnecting := instance.reconnecting
	instance.mu.Unlock()

	_ = repo.UpdateStatus(ctx, instance.AccountID, instance.ID, domain.DeviceStatusDisconnected)
	p.hub.BroadcastDeviceStatus(instance.AccountID, instance.ID, domain.DeviceStatusDisconnected, "")

	log.Printf("[Device %s] Disconnected (total disconnects: %d)", instance.ID, instance.Metrics.DisconnectCount)

	// Launch reconnect supervisor if not already running.
	// whatsmeow has EnableAutoReconnect, but if it gives up, this supervisor
	// provides an additional safety net with exponential backoff.
	if !alreadyReconnecting {
		go p.reconnectSupervisor(instance)
	}
}

// reconnectSupervisor attempts to reconnect a device with exponential backoff.
// It stops on: successful connect, explicit logout/delete, or pool shutdown.
func (p *DevicePool) reconnectSupervisor(instance *DeviceInstance) {
	instance.mu.Lock()
	// Guard: if already reconnecting or logged out, don't start
	if instance.retired || instance.reconnecting || instance.Status == domain.DeviceStatusLoggedOut {
		instance.mu.Unlock()
		return
	}
	instance.reconnecting = true
	instance.stopReconnect = make(chan struct{})
	stopCh := instance.stopReconnect
	instance.mu.Unlock()

	const (
		initialBackoff = 5 * time.Second
		maxBackoff     = 5 * time.Minute
		maxAttempts    = 50 // ~2.5 hours at max backoff
	)

	backoff := initialBackoff

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		// Wait with backoff, respecting stop signal
		select {
		case <-stopCh:
			log.Printf("[Reconnect %s] Supervisor stopped (attempt %d)", instance.ID, attempt)
			return
		case <-time.After(backoff):
		}

		// Check if device still exists and isn't logged out
		instance.mu.RLock()
		if instance.Status == domain.DeviceStatusConnected {
			// whatsmeow reconnected on its own
			instance.mu.RUnlock()
			log.Printf("[Reconnect %s] Already connected, supervisor exiting", instance.ID)
			return
		}
		if instance.Status == domain.DeviceStatusLoggedOut {
			instance.mu.RUnlock()
			log.Printf("[Reconnect %s] Device logged out, supervisor exiting", instance.ID)
			return
		}
		instance.mu.RUnlock()

		// Check if device was deleted from the pool
		p.mu.RLock()
		current := p.devices[instance.ID]
		p.mu.RUnlock()
		if current != instance {
			log.Printf("[Reconnect %s] Device removed from pool, supervisor exiting", instance.ID)
			return
		}

		log.Printf("[Reconnect %s] Attempt %d/%d (backoff: %v)", instance.ID, attempt, maxAttempts, backoff)

		instance.mu.Lock()
		instance.Metrics.ReconnectCount++
		instance.mu.Unlock()

		err := p.connectDevice(context.Background(), instance.ID, instance)
		if err == nil {
			log.Printf("[Reconnect %s] ✅ Reconnected successfully on attempt %d", instance.ID, attempt)
			return
		}

		if errors.Is(err, ErrDeviceRelinkRequired) {
			return // The user must explicitly re-link this device.
		}
		log.Printf("[Reconnect %s] Attempt %d failed: %v", instance.ID, attempt, err)

		// Exponential backoff: 5s, 10s, 20s, 40s, 80s, 160s, 300s (capped)
		backoff = backoff * 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}

	log.Printf("[Reconnect %s] ❌ Gave up after %d attempts", instance.ID, maxAttempts)
	instance.mu.Lock()
	instance.reconnecting = false
	instance.stopReconnect = nil
	instance.mu.Unlock()
}

// messageContentResult holds extracted message content fields
type messageContentResult struct {
	MediaUnavailableReason string
	Body                   string
	MessageType            string
	MediaURL               *string
	MediaMimetype          *string
	MediaFilename          *string
	MediaSize              *int64
	MediaAssetID           *uuid.UUID
	Latitude               *float64
	Longitude              *float64
	ContactName            *string
	ContactPhone           *string
	ContactVCard           *string
	IsViewOnce             bool
}

type storedMediaResult struct {
	URL        string
	AssetID    *uuid.UUID
	SizeBytes  int64
	ObjectKey  string
	Hash       string
	Deduped    bool
	MediaType  string
	Filename   string
	ContentTyp string
}

// extractMessageContent extracts body, type, and media info from a waE2E.Message.
// Used by both handleMessage (live) and handleHistorySync (historical).
// If instance is nil, media download is skipped (metadata-only extraction).
func (p *DevicePool) extractMessageContent(ctx context.Context, instance *DeviceInstance, waMsg *waE2E.Message, chatJID, msgID string) messageContentResult {
	r := messageContentResult{MessageType: domain.MessageTypeText}

	if waMsg == nil {
		return r
	}

	if waMsg.GetConversation() != "" {
		r.Body = waMsg.GetConversation()
	} else if waMsg.GetExtendedTextMessage() != nil {
		r.Body = waMsg.GetExtendedTextMessage().GetText()
	} else if imgMsg := waMsg.GetImageMessage(); imgMsg != nil {
		r.Body = imgMsg.GetCaption()
		r.MessageType = domain.MessageTypeImage
		r.MediaMimetype = strPtr(imgMsg.GetMimetype())
		if p.storage != nil && instance != nil {
			stored, err := p.downloadAndStoreMedia(ctx, instance, imgMsg, chatJID, msgID, imgMsg.GetMimetype(), ".jpg")
			if err == nil {
				r.MediaURL = &stored.URL
				r.MediaAssetID = stored.AssetID
				r.MediaSize = &stored.SizeBytes
			}
		}
	} else if vidMsg := waMsg.GetVideoMessage(); vidMsg != nil {
		r.Body = vidMsg.GetCaption()
		r.MessageType = domain.MessageTypeVideo
		if vidMsg.GetGifPlayback() {
			r.MessageType = domain.MessageTypeGIF
		}
		r.MediaMimetype = strPtr(vidMsg.GetMimetype())
		if p.storage != nil && instance != nil {
			stored, err := p.downloadAndStoreMedia(ctx, instance, vidMsg, chatJID, msgID, vidMsg.GetMimetype(), ".mp4")
			if err == nil {
				r.MediaURL = &stored.URL
				r.MediaAssetID = stored.AssetID
				r.MediaSize = &stored.SizeBytes
			}
		}
	} else if audMsg := waMsg.GetAudioMessage(); audMsg != nil {
		r.MessageType = domain.MessageTypeAudio
		r.MediaMimetype = strPtr(audMsg.GetMimetype())
		ext := ".ogg"
		if p.storage != nil && instance != nil {
			stored, err := p.downloadAndStoreMedia(ctx, instance, audMsg, chatJID, msgID, audMsg.GetMimetype(), ext)
			if err == nil {
				r.MediaURL = &stored.URL
				r.MediaAssetID = stored.AssetID
				r.MediaSize = &stored.SizeBytes
			}
		}
	} else if docMsg := waMsg.GetDocumentMessage(); docMsg != nil {
		r.Body = docMsg.GetFileName()
		r.MessageType = domain.MessageTypeDocument
		r.MediaMimetype = strPtr(docMsg.GetMimetype())
		r.MediaFilename = strPtr(docMsg.GetFileName())
		if docMsg.FileLength != nil {
			size := int64(*docMsg.FileLength)
			r.MediaSize = &size
		}
		ext := filepath.Ext(docMsg.GetFileName())
		if ext == "" {
			ext = ".bin"
		}
		if p.storage != nil && instance != nil {
			stored, err := p.downloadAndStoreMedia(ctx, instance, docMsg, chatJID, msgID, docMsg.GetMimetype(), ext)
			if err == nil {
				r.MediaURL = &stored.URL
				r.MediaAssetID = stored.AssetID
				r.MediaSize = &stored.SizeBytes
			}
		}
	} else if stickerMsg := waMsg.GetStickerMessage(); stickerMsg != nil {
		r.MessageType = domain.MessageTypeSticker
		r.MediaMimetype = strPtr(stickerMsg.GetMimetype())
		if p.storage != nil && instance != nil {
			stored, err := p.downloadAndStoreMedia(ctx, instance, stickerMsg, chatJID, msgID, stickerMsg.GetMimetype(), ".webp")
			if err == nil {
				r.MediaURL = &stored.URL
				r.MediaAssetID = stored.AssetID
				r.MediaSize = &stored.SizeBytes
			}
		}
	} else if locMsg := waMsg.GetLocationMessage(); locMsg != nil {
		r.MessageType = domain.MessageTypeLocation
		r.Body = locMsg.GetName()
		if r.Body == "" {
			r.Body = locMsg.GetAddress()
		}
		lat := locMsg.GetDegreesLatitude()
		lng := locMsg.GetDegreesLongitude()
		r.Latitude = &lat
		r.Longitude = &lng
	} else if contactMsg := waMsg.GetContactMessage(); contactMsg != nil {
		r.MessageType = domain.MessageTypeContact
		r.Body = contactMsg.GetDisplayName()
		r.ContactName = strPtr(contactMsg.GetDisplayName())
		r.ContactVCard = strPtr(contactMsg.GetVcard())
		if phone := extractPhoneFromVCard(contactMsg.GetVcard()); phone != "" {
			r.ContactPhone = strPtr(phone)
		}
	}

	// Handle view-once messages
	if viewOnce := waMsg.GetViewOnceMessage(); viewOnce != nil {
		r.IsViewOnce = true
		if inner := viewOnce.GetMessage(); inner != nil {
			if imgMsg := inner.GetImageMessage(); imgMsg != nil {
				r.MessageType = domain.MessageTypeImage
				r.Body = imgMsg.GetCaption()
				r.MediaMimetype = strPtr(imgMsg.GetMimetype())
				if p.storage != nil && instance != nil {
					stored, err := p.downloadAndStoreMedia(ctx, instance, imgMsg, chatJID, msgID, imgMsg.GetMimetype(), ".jpg")
					if err == nil {
						r.MediaURL = &stored.URL
						r.MediaAssetID = stored.AssetID
						r.MediaSize = &stored.SizeBytes
					}
				}
			} else if vidMsg := inner.GetVideoMessage(); vidMsg != nil {
				r.MessageType = domain.MessageTypeVideo
				if vidMsg.GetGifPlayback() {
					r.MessageType = domain.MessageTypeGIF
				}
				r.Body = vidMsg.GetCaption()
				r.MediaMimetype = strPtr(vidMsg.GetMimetype())
				if p.storage != nil && instance != nil {
					stored, err := p.downloadAndStoreMedia(ctx, instance, vidMsg, chatJID, msgID, vidMsg.GetMimetype(), ".mp4")
					if err == nil {
						r.MediaURL = &stored.URL
						r.MediaAssetID = stored.AssetID
						r.MediaSize = &stored.SizeBytes
					}
				}
			}
		}
	}
	if viewOnce := waMsg.GetViewOnceMessageV2(); viewOnce != nil {
		r.IsViewOnce = true
		if inner := viewOnce.GetMessage(); inner != nil {
			if imgMsg := inner.GetImageMessage(); imgMsg != nil {
				r.MessageType = domain.MessageTypeImage
				r.Body = imgMsg.GetCaption()
				r.MediaMimetype = strPtr(imgMsg.GetMimetype())
				if p.storage != nil && instance != nil {
					stored, err := p.downloadAndStoreMedia(ctx, instance, imgMsg, chatJID, msgID, imgMsg.GetMimetype(), ".jpg")
					if err == nil {
						r.MediaURL = &stored.URL
						r.MediaAssetID = stored.AssetID
						r.MediaSize = &stored.SizeBytes
					}
				}
			} else if vidMsg := inner.GetVideoMessage(); vidMsg != nil {
				r.MessageType = domain.MessageTypeVideo
				if vidMsg.GetGifPlayback() {
					r.MessageType = domain.MessageTypeGIF
				}
				r.Body = vidMsg.GetCaption()
				r.MediaMimetype = strPtr(vidMsg.GetMimetype())
				if p.storage != nil && instance != nil {
					stored, err := p.downloadAndStoreMedia(ctx, instance, vidMsg, chatJID, msgID, vidMsg.GetMimetype(), ".mp4")
					if err == nil {
						r.MediaURL = &stored.URL
						r.MediaAssetID = stored.AssetID
						r.MediaSize = &stored.SizeBytes
					}
				}
			}
		}
	}

	return r
}

// handleMessage processes incoming messages
func (p *DevicePool) handleMessage(ctx context.Context, instance *DeviceInstance, evt *events.Message) {
	// The album envelope only announces its children. Saving it as a blank
	// text would create an extra unread row and split a chronological album.
	if evt.Message.GetAlbumMessage() != nil {
		return
	}
	if evt.Info.Chat.Server == types.GroupServer {
		p.handleGroupMessage(ctx, instance, evt)
		return
	}
	leadPolicy, leadPolicyErr := p.repos.Account.GetLeadPolicy(ctx, instance.AccountID)
	// Statuses are a separate domain. Persist only statuses sent by this
	// account's own device and deliberately discard every contact status. A
	// revoke is processed before the broadcast early return so remote deletion
	// also removes the corresponding local own-status row.
	if evt.Info.Chat.Server == types.BroadcastServer {
		if evt.Info.Chat.User == types.StatusBroadcastJID.User {
			if protocolMessage := evt.Message.GetProtocolMessage(); protocolMessage != nil && protocolMessage.GetType() == waE2E.ProtocolMessage_REVOKE {
				p.handleOwnStatusRevoke(ctx, instance, protocolMessage.GetKey().GetID())
				return
			}
			if p.cfg != nil && p.cfg.WhatsAppStatusEnabled && p.cfg.WhatsAppStatusSyncEnabled && evt.Info.IsFromMe {
				p.handleOwnStatus(ctx, instance, evt)
			}
		}
		return
	}

	// Skip group messages - only process 1-to-1 chats
	if evt.Info.Chat.Server == "g.us" {
		return
	}

	// Skip newsletter/channel messages
	if evt.Info.Chat.Server == "newsletter" {
		return
	}

	// If receive_messages is disabled, silently drop incoming messages (but allow sent messages through)
	if !evt.Info.IsFromMe && !instance.ReceiveMessages {
		return
	}

	// Handle reactions separately — they are NOT regular messages
	if reactionMsg := evt.Message.GetReactionMessage(); reactionMsg != nil {
		p.handleReaction(ctx, instance, evt, reactionMsg)
		return
	}

	// Handle poll creation messages
	if pollMsg := evt.Message.GetPollCreationMessage(); pollMsg != nil {
		p.handlePollCreation(ctx, instance, evt, pollMsg)
		return
	}

	// Handle poll vote updates
	if pollUpdate := evt.Message.GetPollUpdateMessage(); pollUpdate != nil {
		p.handlePollUpdate(ctx, instance, evt, pollUpdate)
		return
	}

	// Handle protocol messages (revoke, edit, etc.)
	if protocolMsg := groupEventProtocol(evt); protocolMsg != nil {
		if protocolMsg.GetType() == waE2E.ProtocolMessage_REVOKE {
			revokedID := protocolMsg.GetKey().GetID()
			chat, err := p.repos.Chat.FindByDeviceJID(ctx, instance.AccountID, instance.ID, evt.Info.Chat.ToNonAD().String())
			if err != nil || chat == nil {
				return
			}
			if err := p.repos.Message.MarkAsRevoked(ctx, instance.AccountID, chat.ID, revokedID); err != nil {
				log.Printf("[Revoke] Failed to persist revocation: %v", err)
				return
			}
			p.invalidateChatCaches(instance.AccountID, chat.ID)
			chatJID := chat.JID
			// Broadcast revocation to frontend
			p.hub.BroadcastToAccountWithPermission(instance.AccountID, domain.PermChats, ws.EventMessageRevoked, map[string]interface{}{
				"chat_id": chat.ID, "device_id": instance.ID,
				"chat_jid":   chatJID,
				"message_id": revokedID,
				"is_from_me": evt.Info.IsFromMe,
			})

			log.Printf("[Revoke] Message %s revoked in chat %s", revokedID, chatJID)
			return
		}

		if protocolMsg.GetType() == waE2E.ProtocolMessage_MESSAGE_EDIT {
			editedMsgID := protocolMsg.GetKey().GetID()
			chat, _, identityErr := p.getOrCreateMessageChat(ctx, instance, evt.Info.MessageSource, "")
			if identityErr != nil || chat == nil {
				return
			}
			content := p.extractMessageContent(ctx, nil, protocolMsg.GetEditedMessage(), chat.JID, editedMsgID)
			edited := &domain.Message{AccountID: instance.AccountID, Body: &content.Body}
			p.attachReceivedLinkPreview(ctx, edited, protocolMsg.GetEditedMessage(), evt.IsViewOnce)
			if err := p.repos.Message.EditInChatWithLinkPreview(ctx, instance.AccountID, chat.ID, editedMsgID, content.Body, edited.LinkPreview, edited.LinkPreviewMediaAssetID, edited); err != nil {
				return
			}
			p.invalidateChatCaches(instance.AccountID, chat.ID)
			p.hub.BroadcastToAccountWithPermission(instance.AccountID, domain.PermChats, ws.EventMessageEdited, map[string]interface{}{
				"chat_id": chat.ID, "device_id": instance.ID, "chat_jid": chat.JID, "message_id": editedMsgID, "new_body": content.Body, "link_preview": edited.LinkPreview, "link_preview_version": edited.LinkPreviewVersion, "is_from_me": evt.Info.IsFromMe,
			})
			return
		}

		// Other protocol messages (ephemeral settings, etc.) — skip
		return
	}

	// Get message content
	body := ""
	msgType := domain.MessageTypeText
	var mediaURL, mediaMimetype, mediaFilename *string
	var mediaSize *int64
	var mediaAssetID *uuid.UUID

	if evt.Message.GetConversation() != "" {
		body = evt.Message.GetConversation()
	} else if evt.Message.GetExtendedTextMessage() != nil {
		body = evt.Message.GetExtendedTextMessage().GetText()
	} else if imgMsg := evt.Message.GetImageMessage(); imgMsg != nil {
		body = imgMsg.GetCaption()
		msgType = domain.MessageTypeImage
		mediaMimetype = strPtr(imgMsg.GetMimetype())
		// Download and store the image
		if p.storage != nil {
			stored, err := p.downloadAndStoreMedia(ctx, instance, imgMsg, evt.Info.Chat.ToNonAD().String(), evt.Info.ID, imgMsg.GetMimetype(), ".jpg")
			if err == nil {
				mediaURL = &stored.URL
				mediaAssetID = stored.AssetID
				mediaSize = &stored.SizeBytes
			}
		}
	} else if vidMsg := evt.Message.GetVideoMessage(); vidMsg != nil {
		body = vidMsg.GetCaption()
		msgType = domain.MessageTypeVideo
		if vidMsg.GetGifPlayback() {
			msgType = domain.MessageTypeGIF
		}
		mediaMimetype = strPtr(vidMsg.GetMimetype())
		if p.storage != nil {
			stored, err := p.downloadAndStoreMedia(ctx, instance, vidMsg, evt.Info.Chat.ToNonAD().String(), evt.Info.ID, vidMsg.GetMimetype(), ".mp4")
			if err == nil {
				mediaURL = &stored.URL
				mediaAssetID = stored.AssetID
				mediaSize = &stored.SizeBytes
			}
		}
	} else if audMsg := evt.Message.GetAudioMessage(); audMsg != nil {
		msgType = domain.MessageTypeAudio
		mediaMimetype = strPtr(audMsg.GetMimetype())
		ext := ".ogg"
		if audMsg.GetPTT() {
			ext = ".ogg"
		}
		if p.storage != nil {
			stored, err := p.downloadAndStoreMedia(ctx, instance, audMsg, evt.Info.Chat.ToNonAD().String(), evt.Info.ID, audMsg.GetMimetype(), ext)
			if err == nil {
				mediaURL = &stored.URL
				mediaAssetID = stored.AssetID
				mediaSize = &stored.SizeBytes
			}
		}
	} else if docMsg := evt.Message.GetDocumentMessage(); docMsg != nil {
		body = docMsg.GetFileName()
		msgType = domain.MessageTypeDocument
		mediaMimetype = strPtr(docMsg.GetMimetype())
		mediaFilename = strPtr(docMsg.GetFileName())
		if docMsg.FileLength != nil {
			size := int64(*docMsg.FileLength)
			mediaSize = &size
		}
		ext := filepath.Ext(docMsg.GetFileName())
		if ext == "" {
			ext = ".bin"
		}
		if p.storage != nil {
			stored, err := p.downloadAndStoreMedia(ctx, instance, docMsg, evt.Info.Chat.ToNonAD().String(), evt.Info.ID, docMsg.GetMimetype(), ext)
			if err == nil {
				mediaURL = &stored.URL
				mediaAssetID = stored.AssetID
				mediaSize = &stored.SizeBytes
			}
		}
	} else if stickerMsg := evt.Message.GetStickerMessage(); stickerMsg != nil {
		msgType = domain.MessageTypeSticker
		mediaMimetype = strPtr(stickerMsg.GetMimetype())
		if p.storage != nil {
			stored, err := p.downloadAndStoreMedia(ctx, instance, stickerMsg, evt.Info.Chat.ToNonAD().String(), evt.Info.ID, stickerMsg.GetMimetype(), ".webp")
			if err == nil {
				mediaURL = &stored.URL
				mediaAssetID = stored.AssetID
				mediaSize = &stored.SizeBytes
			}
		}
	} else if locMsg := evt.Message.GetLocationMessage(); locMsg != nil {
		msgType = domain.MessageTypeLocation
		body = locMsg.GetName()
		if body == "" {
			body = locMsg.GetAddress()
		}
	} else if contactMsg := evt.Message.GetContactMessage(); contactMsg != nil {
		msgType = domain.MessageTypeContact
		body = contactMsg.GetDisplayName()
	}

	// Resolve the peer before any CRM identity write. WhatsApp may address the
	// same person by LID while providing the phone JID in SenderAlt/RecipientAlt.
	senderJID := evt.Info.Sender.ToNonAD().String()
	senderName := evt.Info.PushName
	isFromMe := evt.Info.IsFromMe

	// Get or create chat - only use sender name for incoming messages (not our own)
	chatName := ""
	if !isFromMe {
		chatName = senderName
	}
	chat, identity, err := p.getOrCreateMessageChat(ctx, instance, evt.Info.MessageSource, chatName)
	if err != nil {
		log.Printf("[Message] Failed to get/create chat: %v", err)
		return
	}
	chatJID := identity.JID.ToNonAD().String()
	if !isFromMe && !identity.JID.IsEmpty() {
		senderJID = identity.JID.ToNonAD().String()
	}

	quote := p.extractMessageQuote(ctx, instance, chat.ID, evt.Message)
	quotedMessageID, quotedBody, quotedSender, quotedIsFromMe := quote.MessageID, quote.Body, quote.Sender, quote.IsFromMe

	// Create message
	msg := &domain.Message{
		AccountID:     instance.AccountID,
		DeviceID:      &instance.ID,
		ChatID:        chat.ID,
		MessageID:     evt.Info.ID,
		FromJID:       strPtr(senderJID),
		FromName:      strPtr(senderName),
		Body:          strPtr(body),
		MessageType:   strPtr(msgType),
		MediaURL:      mediaURL,
		MediaMimetype: mediaMimetype,
		MediaFilename: mediaFilename,
		MediaSize:     mediaSize,
		MediaAssetID:  mediaAssetID,
		IsFromMe:      isFromMe,
		Status: strPtr(func() string {
			if isFromMe {
				return "sent"
			}
			return "received"
		}()),
		Timestamp:       evt.Info.Timestamp,
		QuotedMessageID: quotedMessageID,
		QuotedBody:      quotedBody,
		QuotedSender:    quotedSender,
		QuotedIsFromMe:  quotedIsFromMe,
	}

	markMCPDisappearing(msg, evt)
	applyProviderEventForwarding(msg, evt)
	applyMediaAlbum(msg, evt)
	msg.IsViewOnce = msg.IsViewOnce || evt.IsViewOnce

	// Populate location data
	if locMsg := evt.Message.GetLocationMessage(); locMsg != nil {
		lat := locMsg.GetDegreesLatitude()
		lng := locMsg.GetDegreesLongitude()
		msg.Latitude = &lat
		msg.Longitude = &lng
	}

	// Populate contact card data
	if contactMsg := evt.Message.GetContactMessage(); contactMsg != nil {
		msg.ContactName = strPtr(contactMsg.GetDisplayName())
		msg.ContactVCard = strPtr(contactMsg.GetVcard())
		// Extract phone from vCard
		vcard := contactMsg.GetVcard()
		if phone := extractPhoneFromVCard(vcard); phone != "" {
			msg.ContactPhone = strPtr(phone)
		}
	}

	// Handle view-once messages (wrapped in ViewOnceMessage or ViewOnceMessageV2)
	if viewOnce := evt.Message.GetViewOnceMessage(); viewOnce != nil {
		msg.IsViewOnce = true
		// Process the inner message for media
		if inner := viewOnce.GetMessage(); inner != nil {
			if imgMsg := inner.GetImageMessage(); imgMsg != nil {
				msg.MessageType = strPtr(domain.MessageTypeImage)
				msg.Body = strPtr(imgMsg.GetCaption())
				mediaMimetype = strPtr(imgMsg.GetMimetype())
				msg.MediaMimetype = mediaMimetype
				if p.storage != nil {
					stored, err := p.downloadAndStoreMedia(ctx, instance, imgMsg, evt.Info.Chat.ToNonAD().String(), evt.Info.ID, imgMsg.GetMimetype(), ".jpg")
					if err == nil {
						msg.MediaURL = &stored.URL
						msg.MediaAssetID = stored.AssetID
						msg.MediaSize = &stored.SizeBytes
					}
				}
			} else if vidMsg := inner.GetVideoMessage(); vidMsg != nil {
				messageType := domain.MessageTypeVideo
				if vidMsg.GetGifPlayback() {
					messageType = domain.MessageTypeGIF
				}
				msg.MessageType = strPtr(messageType)
				msg.Body = strPtr(vidMsg.GetCaption())
				mediaMimetype = strPtr(vidMsg.GetMimetype())
				msg.MediaMimetype = mediaMimetype
				if p.storage != nil {
					stored, err := p.downloadAndStoreMedia(ctx, instance, vidMsg, evt.Info.Chat.ToNonAD().String(), evt.Info.ID, vidMsg.GetMimetype(), ".mp4")
					if err == nil {
						msg.MediaURL = &stored.URL
						msg.MediaAssetID = stored.AssetID
						msg.MediaSize = &stored.SizeBytes
					}
				}
			}
		}
	}
	if viewOnce := evt.Message.GetViewOnceMessageV2(); viewOnce != nil {
		msg.IsViewOnce = true
		if inner := viewOnce.GetMessage(); inner != nil {
			if imgMsg := inner.GetImageMessage(); imgMsg != nil {
				msg.MessageType = strPtr(domain.MessageTypeImage)
				msg.Body = strPtr(imgMsg.GetCaption())
				mediaMimetype = strPtr(imgMsg.GetMimetype())
				msg.MediaMimetype = mediaMimetype
				if p.storage != nil {
					stored, err := p.downloadAndStoreMedia(ctx, instance, imgMsg, evt.Info.Chat.ToNonAD().String(), evt.Info.ID, imgMsg.GetMimetype(), ".jpg")
					if err == nil {
						msg.MediaURL = &stored.URL
						msg.MediaAssetID = stored.AssetID
						msg.MediaSize = &stored.SizeBytes
					}
				}
			} else if vidMsg := inner.GetVideoMessage(); vidMsg != nil {
				messageType := domain.MessageTypeVideo
				if vidMsg.GetGifPlayback() {
					messageType = domain.MessageTypeGIF
				}
				msg.MessageType = strPtr(messageType)
				msg.Body = strPtr(vidMsg.GetCaption())
				mediaMimetype = strPtr(vidMsg.GetMimetype())
				msg.MediaMimetype = mediaMimetype
				if p.storage != nil {
					stored, err := p.downloadAndStoreMedia(ctx, instance, vidMsg, evt.Info.Chat.ToNonAD().String(), evt.Info.ID, vidMsg.GetMimetype(), ".mp4")
					if err == nil {
						msg.MediaURL = &stored.URL
						msg.MediaAssetID = stored.AssetID
						msg.MediaSize = &stored.SizeBytes
					}
				}
			}
		}
	}

	if msg.IsFromMe && msg.Sender == nil {
		msg.Sender = &domain.MessageSender{Origin: "whatsapp_external"}
	}
	p.attachReceivedLinkPreview(ctx, msg, evt.Message, evt.IsViewOnce)
	// Only a newly delivered provider event can enter the Dot bridge. History
	// synchronization and unavailable-message repairs use the ordinary store path.
	if !evt.Info.IsFromMe && evt.SourceWebMsg == nil && evt.UnavailableRequestID == "" && !evt.IsEdit {
		ctx = repository.WithMCPEventIncoming(ctx)
	}
	if err := p.repos.Message.Create(ctx, msg); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			p.broadcastForwardingHydration(ctx, instance, msg)
			p.enrichReceivedLinkPreview(ctx, instance, msg)
			p.hydrateMessageQuote(ctx, instance.AccountID, chat.ID, msg.MessageID, quote)
		}
		log.Printf("[Message] Failed to save message: %v", err)
		return
	}

	// Update chat last message
	_ = p.repos.Chat.UpdateLastMessage(ctx, instance.AccountID, chat.ID, body, evt.Info.Timestamp, !isFromMe)

	p.invalidateChatCaches(instance.AccountID, chat.ID)

	// Chat.GetOrCreate already creates or links the peer Contact. Reuse that
	// account-scoped parent instead of upserting evt.Info.Sender: for outgoing
	// messages Sender is our own PN/LID while phone belongs to the recipient.
	contactJID := chatJID
	var contact *domain.Contact
	var contactErr error
	if chat.ContactID != nil {
		contact, contactErr = p.repos.Contact.GetByIDForAccount(ctx, instance.AccountID, *chat.ContactID)
		if contactErr != nil {
			log.Printf("[Contact] Failed to load chat contact account=%s contact=%s: %v", instance.AccountID, *chat.ContactID, contactErr)
		}
	}
	// Sync contact name/fields to linked lead (if lead exists)
	if contact != nil {
		_ = p.repos.Contact.SyncToLead(ctx, contact)
	}

	// Automatic profile-photo retrieval is a one-shot creation behavior. The
	// repository claim rejects existing contacts and duplicate incoming events;
	// every later refresh must be explicitly requested by a user.
	if contact != nil && chat.ContactCreated && !isFromMe {
		p.queueInitialContactAvatar(instance, contact.ID, contactJID)
	}

	// Automatic opportunity work is optional; never interrupt message persistence/broadcast.
	if !isFromMe && leadPolicyErr == nil && leadPolicy.AllowsAutomaticEvent(leadPolicy.Version, evt.Info.Timestamp) && chat.ContactID != nil {
		newLead := &domain.Lead{AccountID: instance.AccountID, ContactID: chat.ContactID, JID: contactJID, Source: strPtr("whatsapp")}
		if pipelineID, stageID, err := p.repos.Pipeline.ResolveIncomingLeadDestination(ctx, instance.AccountID); err == nil {
			newLead.PipelineID = pipelineID
			newLead.StageID = stageID
		}
		created, err := p.repos.Lead.EnsureAutomaticLead(ctx, newLead, leadPolicy.Version, evt.Info.Timestamp)
		if err != nil {
			log.Printf("[Lead] Automatic opportunity skipped account=%s: %v", instance.AccountID, err)
		}
		if created {
			if p.cache != nil {
				_ = p.cache.Del(context.Background(), "leads:"+instance.AccountID.String())
			}
			p.hub.BroadcastToAccountWithPermission(instance.AccountID, domain.PermLeads, ws.EventLeadUpdate, map[string]interface{}{"action": "created", "lead_id": newLead.ID, "policy_version": leadPolicy.Version})
		}
	}

	// Broadcast to frontend
	p.hub.BroadcastToAccountWithPermission(instance.AccountID, domain.PermChats, ws.EventNewMessage, map[string]interface{}{
		"chat_id":     chat.ID.String(),
		"message":     msg,
		"chat_jid":    chatJID,
		"sender_name": senderName,
		"is_from_me":  isFromMe,
	})

	log.Printf("[Message] stored account=%s device=%s message=%s from_me=%t", instance.AccountID, instance.ID, msg.ID, msg.IsFromMe)
}

func (p *DevicePool) handleOwnStatus(ctx context.Context, instance *DeviceInstance, evt *events.Message) bool {
	if instance == nil || evt == nil || evt.Message == nil || p.repos == nil || p.repos.WhatsAppStatus == nil {
		return false
	}
	// The event callback is independent of the initial HTTP request. Keep
	// history cancellation connected through both download and persistence.
	statusCtx, statusCancel := context.WithTimeout(ctx, 2*time.Minute)
	defer statusCancel()
	messageID := string(evt.Info.ID)
	sentAt := evt.Info.Timestamp
	if sentAt.IsZero() {
		sentAt = time.Now()
	}
	status := &domain.WhatsAppStatus{
		AccountID:         instance.AccountID,
		DeviceID:          instance.ID,
		WhatsAppMessageID: &messageID,
		Source:            "device",
		Kind:              "text",
		Status:            "sent",
		SentAt:            &sentAt,
		ExpiresAt:         sentAt.Add(24 * time.Hour),
	}

	mediaOK := true
	switch {
	case evt.Message.GetExtendedTextMessage() != nil:
		textMessage := evt.Message.GetExtendedTextMessage()
		text := textMessage.GetText()
		background := int64(textMessage.GetBackgroundArgb())
		font := int(textMessage.GetFont())
		status.Text = &text
		status.BackgroundARGB = &background
		status.FontStyle = &font
	case evt.Message.GetConversation() != "":
		text := evt.Message.GetConversation()
		status.Text = &text
	case evt.Message.GetImageMessage() != nil:
		imageMessage := evt.Message.GetImageMessage()
		status.Kind = "image"
		caption := imageMessage.GetCaption()
		status.Caption = &caption
		mimetype := imageMessage.GetMimetype()
		status.MediaMimetype = &mimetype
		if p.storage != nil {
			stored, err := p.downloadAndStoreMediaWithSource(statusCtx, instance, imageMessage, types.StatusBroadcastJID.String(), messageID, mimetype, ".jpg", "whatsapp_status")
			mediaOK = err == nil
			if err == nil {
				status.MediaURL = &stored.URL
				status.MediaAssetID = stored.AssetID
				status.MediaSize = &stored.SizeBytes
			}
		}
	case evt.Message.GetVideoMessage() != nil:
		videoMessage := evt.Message.GetVideoMessage()
		status.Kind = "video"
		caption := videoMessage.GetCaption()
		status.Caption = &caption
		mimetype := videoMessage.GetMimetype()
		status.MediaMimetype = &mimetype
		if p.storage != nil {
			stored, err := p.downloadAndStoreMediaWithSource(statusCtx, instance, videoMessage, types.StatusBroadcastJID.String(), messageID, mimetype, ".mp4", "whatsapp_status")
			mediaOK = err == nil
			if err == nil {
				status.MediaURL = &stored.URL
				status.MediaAssetID = stored.AssetID
				status.MediaSize = &stored.SizeBytes
			}
		}
	default:
		return true // Unsupported status types are intentionally ignored.
	}

	// A live event already owns a lease. Historical media is downloaded
	// outside the gate and must revalidate the session before attachment.
	if _, history := ctx.Value(workGenerationKey{}).(*workGeneration); history {
		leased, release, err := p.retainSessionBatch(statusCtx, instance)
		if err != nil {
			return false
		}
		defer release()
		statusCtx = leased
	}
	if err := p.repos.WhatsAppStatus.UpsertOwnDeviceStatus(statusCtx, status); err != nil {
		log.Printf("[WhatsAppStatus] failed to persist own status for account %s: %v", instance.AccountID, err)
		return false
	}
	if p.hub != nil {
		presentedStatus := *status
		if status.MediaURL != nil && strings.TrimSpace(*status.MediaURL) != "" {
			protectedURL := fmt.Sprintf("/api/whatsapp/statuses/%s/media", status.ID)
			presentedStatus.MediaURL = &protectedURL
		}
		p.hub.BroadcastToAccountWithPermission(instance.AccountID, domain.PermChats, ws.EventWhatsAppStatus, map[string]interface{}{
			"action":    "upsert",
			"device_id": instance.ID,
			"status":    &presentedStatus,
		})
	}
	return mediaOK
}

func (p *DevicePool) handleOwnStatusRevoke(ctx context.Context, instance *DeviceInstance, messageID string) bool {
	messageID = strings.TrimSpace(messageID)
	if instance == nil || messageID == "" || p.repos == nil || p.repos.WhatsAppStatus == nil {
		return false
	}
	statusCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	deleted, err := p.repos.WhatsAppStatus.DeleteByWhatsAppMessageID(statusCtx, instance.AccountID, instance.ID, messageID)
	if err != nil {
		log.Printf("[WhatsAppStatus] failed to reconcile remote status deletion account=%s device=%s: %v", instance.AccountID, instance.ID, err)
		return false
	}
	if deleted == nil {
		return true
	}
	if deleted.MediaAssetID != nil {
		if _, err := p.repos.WhatsAppStatus.ScheduleMediaCleanup(statusCtx, deleted.AccountID, *deleted.MediaAssetID, time.Now()); err != nil {
			log.Printf("[WhatsAppStatus] failed to schedule revoked status media cleanup account=%s: %v", deleted.AccountID, err)
		}
	} else if p.storage != nil && strings.TrimSpace(deleted.MediaURL) != "" {
		if objectKey, extractErr := p.storage.ExtractObjectKey(deleted.MediaURL); extractErr == nil {
			objectKey = strings.TrimPrefix(objectKey, "/")
			if _, err := p.repos.WhatsAppStatus.ScheduleLegacyObjectCleanup(statusCtx, deleted.AccountID, objectKey, time.Now()); err != nil {
				log.Printf("[WhatsAppStatus] failed to schedule revoked legacy media cleanup account=%s: %v", deleted.AccountID, err)
			}
		}
	}
	if p.hub != nil {
		p.hub.BroadcastToAccountWithPermission(deleted.AccountID, domain.PermChats, ws.EventWhatsAppStatus, map[string]interface{}{
			"action":    "deleted",
			"device_id": deleted.DeviceID,
			"status": &domain.WhatsAppStatus{
				ID: deleted.ID, AccountID: deleted.AccountID, DeviceID: deleted.DeviceID, Status: "deleted",
			},
		})
	}
	return true
}

func (p *DevicePool) canonicalStatusViewerJID(ctx context.Context, instance *DeviceInstance, evt *events.Receipt) string {
	if instance == nil || evt == nil {
		return ""
	}
	candidates := []types.JID{
		evt.MessageSource.SenderAlt,
		evt.MessageSource.Sender,
		evt.MessageSource.BroadcastListOwner,
		evt.MessageSender,
		evt.MessageSource.RecipientAlt,
	}
	isOwn := func(jid types.JID) bool {
		jid = jid.ToNonAD()
		if jid.IsEmpty() || jid.User == types.StatusBroadcastJID.User {
			return true
		}
		if instance.Client != nil && instance.Client.Store != nil {
			if instance.Client.Store.ID != nil && jid.User == instance.Client.Store.ID.ToNonAD().User {
				return true
			}
			if !instance.Client.Store.LID.IsEmpty() && jid.User == instance.Client.Store.LID.ToNonAD().User {
				return true
			}
		}
		return false
	}
	// Prefer an explicit phone-number JID over a LID. This also handles the
	// common Sender=LID/SenderAlt=PN receipt without a database lookup.
	for _, candidate := range candidates {
		candidate = candidate.ToNonAD()
		if candidate.Server == types.DefaultUserServer && !isOwn(candidate) {
			return candidate.String()
		}
	}
	for _, candidate := range candidates {
		candidate = candidate.ToNonAD()
		if candidate.Server != types.HiddenUserServer || isOwn(candidate) || p.store == nil || p.store.LIDMap == nil {
			continue
		}
		pnJID, err := p.store.LIDMap.GetPNForLID(ctx, candidate)
		if err == nil && !pnJID.IsEmpty() && pnJID.Server == types.DefaultUserServer && !isOwn(pnJID) {
			return pnJID.ToNonAD().String()
		}
	}
	return ""
}

func (p *DevicePool) handleOwnStatusReceipt(_ context.Context, instance *DeviceInstance, evt *events.Receipt) {
	if instance == nil || evt == nil || p.repos == nil || p.repos.WhatsAppStatus == nil || len(evt.MessageIDs) == 0 {
		return
	}
	receiptType := string(evt.Type)
	if receiptType != "read" && receiptType != "played" {
		return
	}
	receiptCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	viewerJID := p.canonicalStatusViewerJID(receiptCtx, instance, evt)
	if viewerJID == "" {
		return
	}
	contactID, err := p.repos.WhatsAppStatus.FindExistingContactForStatusViewer(receiptCtx, instance.AccountID, viewerJID)
	if err != nil {
		log.Printf("[WhatsAppStatus] failed to match existing viewer contact account=%s: %v", instance.AccountID, err)
		contactID = nil
	}
	viewedAt := evt.Timestamp
	if viewedAt.IsZero() {
		viewedAt = time.Now()
	}
	for _, rawMessageID := range evt.MessageIDs {
		view, err := p.repos.WhatsAppStatus.UpsertView(receiptCtx, repository.WhatsAppStatusViewUpsert{
			AccountID: instance.AccountID, DeviceID: instance.ID,
			MessageID: string(rawMessageID), ViewerJID: viewerJID, ContactID: contactID,
			ReceiptType: receiptType, ViewedAt: viewedAt,
		})
		if err != nil {
			log.Printf("[WhatsAppStatus] failed to persist status viewer account=%s device=%s: %v", instance.AccountID, instance.ID, err)
			continue
		}
		if view == nil || p.hub == nil {
			continue
		}
		viewCount, countErr := p.repos.WhatsAppStatus.CountViews(receiptCtx, instance.AccountID, view.StatusID)
		if countErr != nil {
			viewCount = 0
		}
		p.hub.BroadcastToAccountWithPermission(instance.AccountID, domain.PermChats, ws.EventWhatsAppStatus, map[string]interface{}{
			"action": "viewer_added", "device_id": instance.ID,
			"status_id": view.StatusID, "viewer": view, "view_count": viewCount,
		})
	}
}

// downloadAndStoreMedia downloads chat media and stores one canonical object
// per account/content hash.
func (p *DevicePool) downloadAndStoreMedia(ctx context.Context, instance *DeviceInstance, msg whatsmeow.DownloadableMessage, chatJID, msgID, mimetype, extension string) (*storedMediaResult, error) {
	return p.downloadAndStoreMediaWithSource(ctx, instance, msg, chatJID, msgID, mimetype, extension, "chat")
}

// downloadAndStoreMediaWithSource keeps storage inventory accurate for media
// domains that are not chat messages (for example own WhatsApp statuses).
func (p *DevicePool) downloadAndStoreMediaWithSource(ctx context.Context, instance *DeviceInstance, msg whatsmeow.DownloadableMessage, chatJID, msgID, mimetype, extension, source string) (*storedMediaResult, error) {
	if p.storage == nil {
		return nil, fmt.Errorf("storage not configured")
	}

	// Group traffic shares a bounded live/recovery budget. Direct messages and
	// own statuses retain their existing provider path.
	var data []byte
	var err error
	if source == "chat" && domain.IsGroupJID(chatJID) {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 40*time.Second)
		defer cancel()
		release, slotErr := acquireGroupMediaSlot(ctx, groupMediaSlots)
		if slotErr != nil {
			return nil, slotErr
		}
		defer release() // Retain the slot through hash, upload and inventory work.
		data, err = downloadGroupMedia(ctx, instance.Client, msg)
	} else {
		data, err = instance.Client.Download(ctx, msg)
	}
	if err != nil {
		log.Printf("[Media] Failed to download: %v", err)
		return nil, err
	}
	hashBytes := sha256.Sum256(data)
	rawContentHash := fmt.Sprintf("%x", hashBytes[:])
	contentHash := rawContentHash
	mediaType := strings.TrimPrefix(strings.ToLower(extension), ".")
	if mediaType == "" {
		mediaType = "bin"
	}
	// Upload to a unique candidate key. The media_assets upsert below picks one
	// canonical object per hash and removes concurrent losers. This prevents a
	// new download from overwriting an object already staged for retention.
	filename := rawContentHash + "-" + uuid.NewString() + extension
	objectKey := fmt.Sprintf("%s/media/%s/%s", instance.AccountID.String(), mediaType, filename)
	if source == "whatsapp_status" {
		contentHash = domain.MediaAssetHashWhatsAppStatusPrefix + rawContentHash
		objectKey = storage.PrivateObjectKey(instance.AccountID, "statuses", filename)
	}
	proxyURL := "/api/media/file/" + objectKey
	sizeBytes := int64(len(data))

	if p.repos != nil && p.repos.MediaAsset != nil {
		existing, lookupErr := p.repos.MediaAsset.GetByHash(ctx, instance.AccountID, contentHash)
		if lookupErr == nil && existing != nil && source != "whatsapp_status" &&
			(storage.IsAccountStatusObjectKey(instance.AccountID, existing.ObjectKey) || storage.IsProtectedTaskObjectKey(existing.ObjectKey)) {
			contentHash = domain.MediaAssetHashNonStatusFallback + rawContentHash
			existing, lookupErr = p.repos.MediaAsset.GetByHash(ctx, instance.AccountID, contentHash)
		}
		if lookupErr != nil {
			return nil, fmt.Errorf("look up media asset: %w", lookupErr)
		}
		if lookupErr == nil && existing != nil {
			if source != "whatsapp_status" {
				_, _ = p.repos.DB().Exec(ctx, `UPDATE storage_objects
					SET source=CASE WHEN source='whatsapp_status' THEN $3 ELSE source END,
					    status='active',deleted_at=NULL,updated_at=NOW()
					WHERE account_id=$1 AND object_key=$2`, instance.AccountID, existing.ObjectKey, source)
			}
			existingURL := "/api/media/file/" + existing.ObjectKey
			log.Printf("[Media] Reused %s for message %s (%d bytes)", existingURL, msgID, existing.SizeBytes)
			return &storedMediaResult{
				URL:        existingURL,
				AssetID:    &existing.ID,
				SizeBytes:  existing.SizeBytes,
				ObjectKey:  existing.ObjectKey,
				Hash:       existing.ContentHash,
				Deduped:    true,
				MediaType:  existing.MediaType,
				Filename:   existing.Filename,
				ContentTyp: existing.ContentType,
			}, nil
		}
	}

	if p.repos != nil && p.storage != nil {
		if account, accErr := p.repos.Account.GetByID(ctx, instance.AccountID); accErr == nil && account != nil && account.StorageLimitBytes > 0 {
			used, _, usageErr := p.storage.UsagePrefix(ctx, instance.AccountID.String()+"/")
			if usageErr == nil && used+sizeBytes > account.StorageLimitBytes {
				log.Printf("[Media] Storage quota reached for account %s; skipping media %s (%d bytes)", instance.AccountID, msgID, len(data))
				return nil, fmt.Errorf("storage limit reached")
			}
		}
	}
	if source == "whatsapp_status" {
		if p.repos == nil || p.repos.WhatsAppStatus == nil {
			return nil, fmt.Errorf("status media repository not configured")
		}
		if err := p.repos.WhatsAppStatus.PrepareMediaUpload(ctx, instance.AccountID, objectKey, mediaType, mimetype, filename, sizeBytes, time.Now()); err != nil {
			return nil, fmt.Errorf("prepare status media upload: %w", err)
		}
	}

	if _, err = p.storage.UploadObject(ctx, objectKey, data, mimetype); err != nil {
		log.Printf("[Media] Failed to upload: %v", err)
		return nil, err
	}

	var assetID *uuid.UUID
	deduped := false
	if p.repos != nil && p.repos.MediaAsset != nil {
		uploadedObjectKey := objectKey
		asset, assetErr := p.repos.MediaAsset.Upsert(ctx, repository.MediaAssetUpsert{
			AccountID:   instance.AccountID,
			ContentHash: contentHash,
			ObjectKey:   objectKey,
			MediaType:   mediaType,
			ContentType: mimetype,
			Filename:    filename,
			SizeBytes:   sizeBytes,
		})
		if assetErr != nil {
			log.Printf("[Media] Failed to upsert media asset: %v", assetErr)
			if source == "whatsapp_status" {
				if deleteErr := p.storage.DeleteFile(ctx, uploadedObjectKey); deleteErr != nil {
					log.Printf("[WhatsAppStatus] Failed to remove untracked media %s: %v", uploadedObjectKey, deleteErr)
				}
				return nil, fmt.Errorf("persist status media asset: %w", assetErr)
			}
		} else if asset != nil {
			assetID = &asset.ID
			objectKey = asset.ObjectKey
			proxyURL = "/api/media/file/" + objectKey
			sizeBytes = asset.SizeBytes
			mediaType = asset.MediaType
			filename = asset.Filename
			mimetype = asset.ContentType
			if uploadedObjectKey != asset.ObjectKey {
				deduped = true
				if deleteErr := p.storage.DeleteFile(ctx, uploadedObjectKey); deleteErr != nil {
					log.Printf("[Media] Failed to remove concurrent duplicate %s: %v", uploadedObjectKey, deleteErr)
				}
			}
		}
	}

	if strings.TrimSpace(source) == "" {
		source = "unknown"
	}
	_, _ = p.repos.DB().Exec(ctx, `
		INSERT INTO storage_objects (account_id, object_key, media_type, content_type, filename, size_bytes, source, status, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'active', NOW())
		ON CONFLICT (account_id, object_key) DO UPDATE
		SET size_bytes = EXCLUDED.size_bytes, content_type = EXCLUDED.content_type, status = 'active', updated_at = NOW()
	`, instance.AccountID, objectKey, mediaType, mimetype, filename, sizeBytes, source)

	log.Printf("[Media] Stored %s (%d bytes)", proxyURL, len(data))
	return &storedMediaResult{
		URL:        proxyURL,
		AssetID:    assetID,
		SizeBytes:  sizeBytes,
		ObjectKey:  objectKey,
		Hash:       contentHash,
		Deduped:    deduped,
		MediaType:  mediaType,
		Filename:   filename,
		ContentTyp: mimetype,
	}, nil
}

// handleReceipt processes delivery/read receipts
func (p *DevicePool) handleReceipt(ctx context.Context, instance *DeviceInstance, evt *events.Receipt) {
	if evt.Chat.Server == types.GroupServer {
		p.handleGroupReceipt(ctx, instance, evt)
		return
	}
	// Status read/played receipts identify viewers of the device owner's own
	// status. They must never flow into chat message delivery state.
	if evt != nil && evt.Chat.Server == types.BroadcastServer && evt.Chat.User == types.StatusBroadcastJID.User {
		if p.cfg != nil && p.cfg.WhatsAppStatusEnabled && (evt.Type == types.ReceiptTypeRead || evt.Type == types.ReceiptTypePlayed) {
			p.handleOwnStatusReceipt(ctx, instance, evt)
		}
		return
	}
	// Determine status from receipt type
	var status string
	switch evt.Type {
	case types.ReceiptTypeRead:
		status = "read"
	case types.ReceiptTypePlayed:
		status = "read" // played media = read
	case types.ReceiptTypeDelivered:
		status = "delivered"
	case types.ReceiptTypeReadSelf, types.ReceiptTypePlayedSelf:
		chat, err := p.repos.Chat.FindByDeviceJID(ctx, instance.AccountID, instance.ID, evt.Chat.ToNonAD().String())
		if err == nil && chat != nil {
			for _, id := range evt.MessageIDs {
				_, _, _ = p.repos.Chat.MarkAsRead(ctx, instance.AccountID, chat.ID, id)
			}
			p.invalidateChatCaches(instance.AccountID, chat.ID)
		}
		return
	case types.ReceiptTypeSender:
		return // confirmation for our other devices — ignore
	case types.ReceiptTypeRetry:
		return // decryption retry — not a delivery status
	case types.ReceiptTypeServerError:
		return // server error — not a delivery status
	case types.ReceiptTypeInactive:
		return // inactive notification — not a delivery status
	default:
		// Unknown receipt type — log and ignore to avoid wrongly setting "delivered"
		log.Printf("[Receipt] Ignoring unknown receipt type=%q chat=%s msgs=%v", evt.Type, evt.Chat.ToNonAD().String(), evt.MessageIDs)
		return
	}

	chat, err := p.repos.Chat.FindByDeviceJID(ctx, instance.AccountID, instance.ID, evt.Chat.ToNonAD().String())
	if err != nil || chat == nil {
		return
	}
	chatJID := chat.JID

	log.Printf("[Receipt] type=%s status=%s chat=%s msgs=%v", evt.Type, status, chatJID, evt.MessageIDs)

	// Persist receipt status in database (only upgrade: sent→delivered→read)
	if len(evt.MessageIDs) > 0 {
		for _, msgID := range evt.MessageIDs {
			if err := p.repos.Message.UpdateStatusUpgrade(ctx, instance.AccountID, chat.ID, msgID, status, evt.Timestamp); err != nil {
				log.Printf("[Receipt] Failed to update status for %s: %v", msgID, err)
			}
		}
	}

	// Broadcast receipt status to frontend
	p.hub.BroadcastToAccountWithPermission(instance.AccountID, domain.PermChats, ws.EventMessageStatus, map[string]interface{}{
		"chat_id": chat.ID, "device_id": instance.ID,
		"message_ids": evt.MessageIDs,
		"chat_jid":    chatJID,
		"status":      status,
		"timestamp":   evt.Timestamp,
	})
}

// handleChatPresence processes typing/recording indicators from contacts
func (p *DevicePool) handleChatPresence(ctx context.Context, instance *DeviceInstance, evt *events.ChatPresence) {
	if instance == nil || evt == nil || evt.IsFromMe || !instance.ReceiveMessages ||
		(evt.IsGroup && !p.GroupsEnabledForAccount(instance.AccountID)) {
		return
	}
	identity := p.resolveMessagePeerIdentity(ctx, instance, evt.MessageSource)
	jid := identity.JID.ToNonAD().String()
	senderJID := evt.MessageSource.Sender.ToNonAD().String()

	media := "text"
	if evt.Media == types.ChatPresenceMediaAudio {
		media = "audio"
	}

	p.hub.BroadcastToAccountWithPermission(instance.AccountID, domain.PermChats, ws.EventTyping, map[string]interface{}{
		"account_id": instance.AccountID,
		"device_id":  instance.ID,
		"jid":        jid,
		"sender":     senderJID,
		"composing":  evt.State == types.ChatPresenceComposing,
		"media":      media,
	})
}

// handlePresence processes presence updates
func (p *DevicePool) handlePresence(ctx context.Context, instance *DeviceInstance, evt *events.Presence) {
	p.hub.BroadcastToAccount(instance.AccountID, ws.EventPresence, map[string]interface{}{
		"jid":          evt.From.ToNonAD().String(),
		"available":    evt.Unavailable == false,
		"last_seen_at": evt.LastSeen,
	})
}

// handleContactEvent processes contact update events from WhatsApp
// events.Contact comes from app state sync and has Action (*waSyncAction.ContactAction)
// with GetFullName() and GetFirstName() methods (no BusinessName/PushName here)
func (p *DevicePool) handleContactEvent(ctx context.Context, instance *DeviceInstance, evt *events.Contact) {
	if !contactEventMayMutateCRM(evt) {
		return
	}
	if evt.JID.Server != types.DefaultUserServer && evt.JID.Server != types.HiddenUserServer {
		return
	}
	jid := evt.JID.ToNonAD().String()
	phone := evt.JID.User
	lidJID := ""

	// Resolve LID
	if evt.JID.Server == types.HiddenUserServer {
		lidJID = evt.JID.ToNonAD().String()
		if pnJID := p.scopedPeerPhoneJID(ctx, instance, evt.JID); !pnJID.IsEmpty() {
			jid = pnJID.User + "@s.whatsapp.net"
			phone = pnJID.User
		} else {
			// A contact-list LID without a proven PN must not create a fake phone
			// Contact. A real message will create a visible pending identity.
			return
		}
	}

	name := evt.Action.GetFullName()
	if name == "" {
		name = evt.Action.GetFirstName()
	}

	contact, err := p.repos.Contact.GetOrCreate(ctx, instance.AccountID, &instance.ID, jid, phone, name, "", false)
	if err != nil {
		log.Printf("[ContactEvent] Failed to upsert contact %s: %v", jid, err)
		return
	}
	contact = p.reconcileMappedLIDContact(ctx, instance.AccountID, lidJID, contact)

	// Update per-device name
	cdn := &domain.ContactDeviceName{
		ContactID: contact.ID,
		DeviceID:  instance.ID,
		Name:      strPtr(name),
	}
	_ = p.repos.ContactDeviceName.Upsert(ctx, cdn)

	log.Printf("[ContactEvent] Updated contact %s: %s", jid, name)
}

// handlePushName processes push name updates
func (p *DevicePool) handlePushName(ctx context.Context, instance *DeviceInstance, evt *events.PushName) {
	p.updateGroupParticipantNames(ctx, instance, evt.JID)
	if evt.Message != nil && evt.Message.Chat.Server == types.GroupServer {
		return
	}
	jid := evt.JID.ToNonAD().String()
	log.Printf("[PushName] %s -> %s", jid, evt.NewPushName)

	// Update contact push name
	contact, _ := p.repos.Contact.GetByJID(ctx, instance.AccountID, jid)
	if contact != nil {
		// Update the per-device name
		cdn := &domain.ContactDeviceName{
			ContactID: contact.ID,
			DeviceID:  instance.ID,
			PushName:  strPtr(evt.NewPushName),
		}
		_ = p.repos.ContactDeviceName.Upsert(ctx, cdn)
	}
}

// handleHistorySync authorizes provider media cleanup only after the full
// page is handled. Preserve successful rows on partial failure, but never
// advance an on-demand cursor or discard the remote blob in that case.
func (p *DevicePool) handleHistorySync(work context.Context, instance *DeviceInstance, evt *events.HistorySync) (completed bool) {
	if evt == nil || evt.Data == nil {
		return false
	}
	syncType := evt.Data.GetSyncType().String()
	var target *onDemandSyncTarget
	claimed := false
	if syncType == "ON_DEMAND" {
		target = p.historyTarget(work, instance)
		// A queued response can become obsolete during download. Never
		// apply it as generic history or complete a replacement request.
		if target == nil || !target.accepts(evt.Notification) {
			return false
		}
		// Once a writer claims the page, cancellation still bounds its SQL
		// work but final accounting belongs to the writer, not the timer.
		var cancel context.CancelFunc
		work, cancel = context.WithDeadline(work, target.deadline)
		defer cancel()
	}
	defer func() {
		if !completed && target != nil && !claimed {
			p.interruptHistoryTarget(target, errHistoryInterrupted.Error())
		}
	}()
	if err := p.observeHistoryIdentities(work, instance, evt.Data); err != nil {
		return false
	}
	partial := !p.updateHistoricalGroupParticipantNames(work, instance, evt.Data.GetPushnames())
	batch := p.newHistoryBatch(work, instance)
	defer batch.close()
	// StatusV3Messages may contain statuses from many contacts. Parse and
	// persist only the device owner's active statuses; every other status is
	// intentionally ignored and no CRM entity is created. This runs before the
	// receive_messages gate because own statuses are not incoming CRM chats.
	if p.cfg != nil && p.cfg.WhatsAppStatusEnabled && p.cfg.WhatsAppStatusSyncEnabled {
		for _, webMessage := range evt.Data.GetStatusV3Messages() {
			ctx, err := batch.next()
			if err != nil {
				return false
			}
			if webMessage == nil {
				continue
			}
			parsedEvent, err := instance.Client.ParseWebMessage(types.StatusBroadcastJID, webMessage)
			if err != nil || parsedEvent == nil || parsedEvent.Message == nil {
				if webMessage.GetKey().GetFromMe() {
					partial = true
				}
				continue
			}
			// Explicit revokes are authoritative even though an historical status
			// list is not. Process the revoke, but never infer deletion merely from
			// a status being absent from this batch.
			if protocolMessage := parsedEvent.Message.GetProtocolMessage(); protocolMessage != nil && protocolMessage.GetType() == waE2E.ProtocolMessage_REVOKE {
				if !p.handleOwnStatusRevoke(ctx, instance, protocolMessage.GetKey().GetID()) {
					partial = true
				}
				continue
			}
			if !parsedEvent.Info.IsFromMe {
				continue
			}
			if parsedEvent.Info.Timestamp.Before(time.Now().Add(-24 * time.Hour)) {
				continue
			}
			batch.close()
			if !p.handleOwnStatus(work, instance, parsedEvent) {
				partial = true
			}
		}
		batch.close()
	}

	// If receive_messages is disabled, skip importing historical conversations
	// after recovering the device owner's statuses above.
	instance.mu.RLock()
	receiveMessages := instance.ReceiveMessages
	instance.mu.RUnlock()
	if !receiveMessages {
		log.Printf("[HistorySync] Skipping history conversations for device %s (receive_messages disabled)", instance.ID)
		p.interruptHistoryTarget(target, "Activa la recepción de mensajes del dispositivo para recuperar el historial.")
		return false
	}

	conversations := evt.Data.GetConversations()
	var requestedChat *domain.Chat
	if target != nil {
		var err error
		requestedChat, conversations, err = p.requestedHistoryChat(work, target, conversations)
		if err != nil {
			return false
		}
		if (len(evt.Data.GetConversations()) != 0 && requestedChat == nil) || !p.claimHistoryPage(target) {
			// A delayed page for a different chat must not consume this request.
			target = nil
			return false
		}
		claimed = true
		target.phoneDone, target.noAccess = historyPageBoundary(conversations)
	}
	totalConversations := len(conversations)
	log.Printf("[HistorySync] Received %d conversations for device %s (type=%s)", totalConversations, instance.ID, syncType)

	totalSaved := 0
	totalDuplicates := 0
	totalQuotesHydrated := 0
	totalContentHydrated := 0
	totalGroups := 0
	totalLIDFail := 0
	totalEmpty := 0
	totalProtocol := 0
	totalParseErr := 0
	batchAnchors := map[uuid.UUID]*types.MessageInfo{}

	defer func() {
		batch.close()
		// Committed messages must remain visible even if the next batch is
		// cancelled. Cache eviction carries no session write authority.
		if p.cache != nil && (totalSaved > 0 || totalQuotesHydrated > 0 || totalContentHydrated > 0) {
			cacheCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = p.cache.DelPattern(cacheCtx, "chats:"+instance.AccountID.String()+":*")
			_ = p.cache.DelPattern(cacheCtx, "messages:"+instance.AccountID.String()+":*")
		}
		// Publish only after invalidation. A later parse/write failure cannot
		// roll back messages committed earlier in this same page.
		if claimed {
			p.finishHistoryPage(work, target, batchAnchors[target.ChatID], totalSaved, totalDuplicates, totalQuotesHydrated, totalContentHydrated, completed)
		}
	}()
	for _, conv := range conversations {
		if work.Err() != nil {
			return false
		}
		convJID := conv.GetID()
		if convJID == "" {
			partial = true
			continue
		}

		// Private and group history only.
		parsed, err := types.ParseJID(convJID)
		if err != nil {
			partial = true
			continue
		}
		if parsed.Server != types.DefaultUserServer && parsed.Server != types.HiddenUserServer && parsed.Server != types.GroupServer {
			totalGroups += len(conv.Messages)
			continue // broadcast, newsletter
		}

		if parsed.Server == types.GroupServer && !p.GroupsEnabledForAccount(instance.AccountID) {
			continue
		}

		if len(conv.Messages) == 0 {
			continue
		}
		ctx, err := batch.next()
		if err != nil {
			return false
		}
		// Resolve LID when the durable provider map is available. Unresolved
		// conversations are still imported into a visible pending chat.
		chatJID := parsed.ToNonAD().String()
		if parsed.Server == types.HiddenUserServer {
			if pnJID := p.scopedPeerPhoneJID(ctx, instance, parsed); !pnJID.IsEmpty() {
				chatJID = pnJID.User + "@s.whatsapp.net"
			} else {
				totalLIDFail += len(conv.Messages)
			}
		}

		// Hidden groups stay deleted until new activity, not a history/catalog replay.
		if parsed.Server == types.GroupServer {
			hidden, e := p.repos.Chat.GroupHidden(ctx, instance.AccountID, instance.ID, chatJID)
			if e != nil {
				return false
			}
			if hidden {
				if target != nil {
					return false
				}
				continue
			}
		}
		chat := requestedChat
		if chat == nil {
			chat, err = p.repos.Chat.GetOrCreate(ctx, instance.AccountID, instance.ID, chatJID, "")
		}
		if err != nil {
			if work.Err() != nil || target != nil {
				return false
			}
			partial = true
			log.Printf("[HistorySync] Could not open historical chat device=%s", instance.ID)
			continue
		}

		if parsed.Server == types.GroupServer {
			p.queueInitialGroupAvatar(instance, chat)
		}

		messages := conv.Messages
		if parsed.Server == types.GroupServer {
			batch.close()
			messages = orderedGroupHistory(messages)
		}
		for _, histMsg := range messages {
			ctx, err := batch.next()
			if err != nil {
				return false
			}
			webMsg := histMsg.GetMessage()
			if webMsg == nil {
				partial = true
				continue
			}

			// Parse the web message into a standard events.Message
			parsedEvt, err := instance.Client.ParseWebMessage(parsed, webMsg)
			if err != nil {
				totalParseErr++
				continue
			}

			if old := batchAnchors[chat.ID]; old == nil || parsedEvt.Info.Timestamp.Before(old.Timestamp) ||
				(target != nil && parsedEvt.Info.Timestamp.Equal(old.Timestamp) && old.ID == target.Anchor.ID) {
				anchor := parsedEvt.Info
				if rawID := webMsg.GetKey().GetID(); rawID != "" {
					anchor.ID = rawID
				}
				batchAnchors[chat.ID] = &anchor
			}

			// Skip reactions, polls, protocol messages — only regular content
			if parsedEvt.Message == nil {
				totalProtocol++
				continue
			}
			if parsed.Server == types.GroupServer {
				historyCtx := context.WithValue(ctx, groupHistoryContextKey{}, true)
				if reaction := parsedEvt.Message.GetReactionMessage(); reaction != nil {
					if !p.handleReaction(historyCtx, instance, parsedEvt, reaction) {
						partial = true
					}
					continue
				}
				if poll := groupPollCreation(parsedEvt.Message); poll != nil {
					if err := p.handlePollCreation(historyCtx, instance, parsedEvt, poll); err != nil && !errors.Is(err, pgx.ErrNoRows) {
						partial = true
						if target != nil || work.Err() != nil {
							return false
						}
					}
					continue
				}
				if vote := parsedEvt.Message.GetPollUpdateMessage(); vote != nil {
					if !p.handlePollUpdate(historyCtx, instance, parsedEvt, vote) {
						partial = true
					}
					continue
				}
				if protocol := groupEventProtocol(parsedEvt); protocol != nil {
					if protocol.GetType() == waE2E.ProtocolMessage_MESSAGE_EDIT {
						// Edited previews may upload a thumbnail. Reacquire only
						// for applying the edited projection after the upload.
						batch.close()
						historyCtx = context.WithValue(work, groupHistoryContextKey{}, true)
					}
					if !p.applyGroupProtocol(historyCtx, instance, chat, protocol) {
						partial = true
					}
					continue
				}
			}
			if parsedEvt.Message.GetReactionMessage() != nil ||
				parsedEvt.Message.GetPollCreationMessage() != nil ||
				parsedEvt.Message.GetPollUpdateMessage() != nil ||
				parsedEvt.Message.GetProtocolMessage() != nil {
				totalProtocol++
				continue
			}

			if target == nil && strings.HasSuffix(strings.ToLower(chatJID), "@lid") {
				resolvedChat, resolvedIdentity, resolveErr := p.getOrCreateMessageChat(ctx, instance, parsedEvt.Info.MessageSource, "")
				if resolveErr == nil && resolvedChat != nil && !resolvedIdentity.JID.IsEmpty() {
					chat = resolvedChat
					chatJID = resolvedIdentity.JID.ToNonAD().String()
				}
			}

			// Extract message content — pass nil for instance to SKIP media downloads during history sync.
			// Media downloads block the event handler for too long with hundreds of conversations.
			// Messages will have type/mimetype metadata but no media URL.
			content := p.extractMessageContent(ctx, nil, parsedEvt.Message, chatJID, parsedEvt.Info.ID)
			if parsedEvt.Info.Chat.Server == types.GroupServer {
				content, _ = p.extractGroupMessageContent(ctx, nil, parsedEvt.Message, chatJID, parsedEvt.Info.ID, parsedEvt.IsViewOnce)
			}

			// Skip empty text messages (media messages without URL are kept — they have type info)
			if content.Body == "" && content.MessageType == domain.MessageTypeText {
				totalEmpty++
				continue
			}

			senderJID := parsedEvt.Info.Sender.ToNonAD().String()
			if !parsedEvt.Info.IsFromMe {
				resolvedIdentity := p.resolveMessagePeerIdentity(ctx, instance, parsedEvt.Info.MessageSource)
				if !resolvedIdentity.JID.IsEmpty() {
					senderJID = resolvedIdentity.JID.ToNonAD().String()
					if parsedEvt.Info.Chat.Server == types.GroupServer {
						senderJID = groupSenderIdentity(parsedEvt.Info.MessageSource).String()
					}
				}
			}

			isFromMe := parsedEvt.Info.IsFromMe
			status := "received"
			if isFromMe {
				status = "sent"
			}

			msg := &domain.Message{
				AccountID:              instance.AccountID,
				DeviceID:               &instance.ID,
				ChatID:                 chat.ID,
				MessageID:              parsedEvt.Info.ID,
				FromJID:                strPtr(senderJID),
				FromName:               strPtr(parsedEvt.Info.PushName),
				Body:                   strPtr(content.Body),
				MessageType:            strPtr(content.MessageType),
				MediaURL:               content.MediaURL,
				MediaMimetype:          content.MediaMimetype,
				MediaFilename:          content.MediaFilename,
				MediaSize:              content.MediaSize,
				MediaUnavailableReason: content.MediaUnavailableReason,
				IsFromMe:               isFromMe,
				Status:                 strPtr(status),
				Timestamp:              parsedEvt.Info.Timestamp,
				Latitude:               content.Latitude,
				Longitude:              content.Longitude,
				ContactName:            content.ContactName,
				ContactPhone:           content.ContactPhone,
				ContactVCard:           content.ContactVCard,
				IsViewOnce:             content.IsViewOnce || parsedEvt.IsViewOnce,
			}

			markMCPDisappearing(msg, parsedEvt)
			applyProviderEventForwarding(msg, parsedEvt)
			applyMediaAlbum(msg, parsedEvt)
			quote := p.extractMessageQuote(ctx, instance, chat.ID, parsedEvt.Message)
			quote.Apply(msg)
			if parsedEvt.Info.Chat.Server == types.GroupServer {
				msg.Mentions = groupMessageMentions(parsedEvt.Message)
			}
			msg.IsRead = true
			msg.Sender = &domain.MessageSender{Origin: "history"}
			if historyLinkPreviewAllowed(parsedEvt) {
				preview, thumbnail := receivedLinkPreview(parsedEvt.Message, msg.IsViewOnce)
				msg.LinkPreview = preview
				if preview != nil && len(thumbnail) > 0 && p.storage != nil {
					batch.close()
					p.attachReceivedLinkPreview(work, msg, parsedEvt.Message, parsedEvt.IsViewOnce)
					ctx, err = batch.next()
					if err != nil {
						return false
					}
				}
			}
			if err := p.repos.Message.Create(ctx, msg); err != nil {
				if work.Err() != nil {
					return false
				}
				if !errors.Is(err, pgx.ErrNoRows) {
					partial = true
					log.Printf("[HistorySync] Message persistence failed device=%s", instance.ID)
					if target != nil {
						return false
					}
					continue
				}
				totalDuplicates++
				p.broadcastForwardingHydration(ctx, instance, msg)
				p.enrichReceivedLinkPreview(ctx, instance, msg)
				if parsed.Server == types.GroupServer {
					p.rememberGroupMedia(ctx, instance.AccountID, chat.ID, parsedEvt)
				}
				if p.hydrateMessageQuote(ctx, instance.AccountID, chat.ID, msg.MessageID, quote) {
					totalQuotesHydrated++
				}
				continue
			}

			if parsed.Server == types.GroupServer {
				p.rememberGroupMedia(ctx, instance.AccountID, chat.ID, parsedEvt)
			}
			if msg.RepairedPlaceholder {
				totalContentHydrated++
				_ = p.repos.Message.HydrateMentions(ctx, instance.AccountID, chat.ID, []*domain.Message{msg})
				p.broadcastGroupMessageRepair(ctx, instance, msg)
				continue
			}
			totalSaved++
		}
	}
	batch.close()
	if p.validateSessionWork(work, instance) != nil {
		return false
	}
	log.Printf("[HistorySync] Processed: saved=%d duplicates=%d groups=%d lidFail=%d empty=%d protocol=%d parseErr=%d conversations=%d",
		totalSaved, totalDuplicates, totalGroups, totalLIDFail, totalEmpty, totalProtocol, totalParseErr, totalConversations)

	if partial || totalParseErr > 0 {
		return false
	}
	if target == nil && (syncType == "FULL" || syncType == "RECENT" || syncType == "INITIAL_BOOTSTRAP") {
		seen := make([]uuid.UUID, 0, len(batchAnchors))
		for id, anchor := range batchAnchors {
			if anchor != nil && !anchor.IsGroup {
				seen = append(seen, id)
			}
		}
		p.recoverPrivateHistories(work, instance, seen)
	}
	return true
}

// RequestHistorySync sends an on-demand history sync request for a specific chat.
// It finds the oldest message timestamp and requests messages before that point.
// deviceID specifies which device to use (must be the device that owns the chat).
func (p *DevicePool) RequestHistorySync(ctx context.Context, accountID, deviceID, chatID, requestID uuid.UUID, chatJID string) (err error) {
	if domain.IsGroupJID(chatJID) && !p.GroupsEnabledForAccount(accountID) {
		return fmt.Errorf("los grupos todavía no están habilitados para esta cuenta")
	}
	instance := p.GetDevice(deviceID)
	if instance == nil || instance.AccountID != accountID || instance.Client == nil || !instance.Client.IsConnected() {
		return ErrDeviceDisconnected
	}
	ctx, finish, err := p.startSessionWork(ctx, instance)
	if err != nil {
		return err
	}
	defer finish()
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	target, err := p.reserveHistoryTarget(ctx, instance, chatID, requestID, chatJID)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			p.removeHistoryTarget(target)
		}
	}()

	// Parse chat JID
	targetJID, err := types.ParseJID(chatJID)
	if err != nil {
		return fmt.Errorf("invalid chat JID: %w", err)
	}

	// Find the oldest message in this chat to paginate before it
	oldestMsg, err := p.repos.Message.GetOldestByChatID(ctx, chatID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return errHistoryInterrupted
	}
	if targetJID.Server == types.GroupServer {
		// A known empty transport placeholder needs an authoritative page that
		// includes it. Subsequent batches still advance through normal anchors.
		recoveryAnchor, anchorErr := p.repos.Message.GetGroupHistoryRecoveryAnchor(ctx, accountID, deviceID, chatID)
		if anchorErr != nil {
			return fmt.Errorf("resolve group history anchor: %w", anchorErr)
		}
		if recoveryAnchor != nil {
			oldestMsg, err = recoveryAnchor, nil
		}
	}

	var msgInfo *types.MessageInfo
	if err == nil && oldestMsg != nil {
		// Build message info from oldest known message
		msgInfo = &types.MessageInfo{
			MessageSource: types.MessageSource{
				Chat:     targetJID,
				IsFromMe: oldestMsg.IsFromMe,
			},
			ID:        oldestMsg.MessageID,
			Timestamp: oldestMsg.Timestamp,
		}
		if oldestMsg.IsFromMe {
			own, _ := instance.companionIdentity()
			jid, parseErr := types.ParseJID(own)
			if parseErr != nil || jid.IsEmpty() {
				return ErrDeviceDisconnected
			}
			msgInfo.Sender = jid.ToNonAD()
		} else {
			msgInfo.Sender = targetJID
			if targetJID.Server == types.GroupServer && oldestMsg.FromJID != nil {
				if sender, parseErr := types.ParseJID(*oldestMsg.FromJID); parseErr == nil {
					msgInfo.Sender = sender.ToNonAD()
				}
			}
		}
	}

	if msgInfo == nil {
		msgInfo = &types.MessageInfo{MessageSource: types.MessageSource{Chat: targetJID, IsGroup: targetJID.Server == types.GroupServer}, Timestamp: time.Now()}
	}
	target.Anchor = msgInfo
	return p.sendHistoryPage(ctx, target)
}

// handleReaction processes incoming reaction messages
func (p *DevicePool) handleReaction(ctx context.Context, instance *DeviceInstance, evt *events.Message, reactionMsg *waE2E.ReactionMessage) bool {
	key := reactionMsg.GetKey()
	if key == nil {
		return false
	}

	targetMsgID := key.GetID()
	emoji := reactionMsg.GetText()
	eventTimestamp := reactionEventTimestamp(evt.Info.Timestamp, reactionMsg.GetSenderTimestampMS())
	senderJID := canonicalReactionSenderJID(evt.Info.Sender.String())
	isFromMe := evt.Info.IsFromMe
	if isFromMe {
		senderJID = ownReactionSenderJID(instance)
	}

	chat, identity, err := p.getOrCreateMessageChat(ctx, instance, evt.Info.MessageSource, "")
	if err != nil {
		log.Printf("[Reaction] Failed to get chat: %v", err)
		return false
	}
	if !isFromMe && !identity.JID.IsEmpty() {
		senderJID = canonicalReactionSenderJID(identity.JID.ToNonAD().String())
		if evt.Info.Chat.Server == types.GroupServer {
			senderJID = groupSenderIdentity(evt.Info.MessageSource).String()
		}
	}

	changed := false
	if emoji == "" {
		// Remove reaction
		changed, err = p.repos.Reaction.Delete(ctx, instance.AccountID, chat.ID, targetMsgID, senderJID, eventTimestamp)
		if err != nil {
			log.Printf("[Reaction] Failed to remove reaction: %v", err)
			return false
		}
		if changed {
			log.Printf("[Reaction] %s removed reaction from %s", senderJID, targetMsgID)
		}
	} else {
		// Upsert reaction
		reaction := &domain.MessageReaction{
			AccountID:       instance.AccountID,
			ChatID:          chat.ID,
			TargetMessageID: targetMsgID,
			SenderJID:       senderJID,
			SenderName:      strPtr(evt.Info.PushName),
			Emoji:           emoji,
			IsFromMe:        isFromMe,
			Timestamp:       eventTimestamp,
		}
		changed, err = p.repos.Reaction.Upsert(ctx, reaction)
		if err != nil {
			log.Printf("[Reaction] Failed to save reaction: %v", err)
			return false
		}
		if changed {
			log.Printf("[Reaction] %s reacted %s to %s", senderJID, emoji, targetMsgID)
		}
	}
	if !changed {
		return true
	}
	p.invalidateChatCaches(instance.AccountID, chat.ID)

	// Broadcast to frontend
	p.hub.BroadcastToAccountWithPermission(
		instance.AccountID,
		domain.PermChats,
		ws.EventMessageReaction,
		reactionEventPayload(chat.ID, targetMsgID, senderJID, evt.Info.PushName, emoji, isFromMe, eventTimestamp, domain.DeviceProviderWhatsAppWeb, ""),
	)
	return true
}

// handlePollCreation processes incoming poll creation messages
func (p *DevicePool) handlePollCreation(ctx context.Context, instance *DeviceInstance, evt *events.Message, pollMsg *waE2E.PollCreationMessage) error {
	senderJID := evt.Info.Sender.ToNonAD().String()
	isFromMe := evt.Info.IsFromMe

	chatName := ""
	if !isFromMe {
		chatName = evt.Info.PushName
	}
	chat, identity, err := p.getOrCreateMessageChat(ctx, instance, evt.Info.MessageSource, chatName)
	if err != nil {
		log.Printf("[Poll] Could not open chat device=%s", instance.ID)
		return err
	}
	chatJID := identity.JID.ToNonAD().String()
	if !isFromMe && !identity.JID.IsEmpty() {
		senderJID = identity.JID.ToNonAD().String()
		if evt.Info.Chat.Server == types.GroupServer {
			senderJID = groupSenderIdentity(evt.Info.MessageSource).String()
		}
	}

	question := pollMsg.GetName()
	var optionNames []string
	for _, opt := range pollMsg.GetOptions() {
		optionNames = append(optionNames, opt.GetOptionName())
	}
	maxSelections := int(pollMsg.GetSelectableOptionsCount())
	if maxSelections <= 0 {
		maxSelections = 1
	}

	// Build display body
	body := "📊 " + question
	for i, opt := range optionNames {
		body += fmt.Sprintf("\n%d. %s", i+1, opt)
	}

	msg := &domain.Message{
		AccountID:   instance.AccountID,
		DeviceID:    &instance.ID,
		ChatID:      chat.ID,
		MessageID:   evt.Info.ID,
		FromJID:     strPtr(senderJID),
		FromName:    strPtr(evt.Info.PushName),
		Body:        strPtr(body),
		MessageType: strPtr(domain.MessageTypePoll),
		IsFromMe:    isFromMe,
		Status: strPtr(func() string {
			if isFromMe {
				return "sent"
			}
			return "received"
		}()),
		Timestamp:         evt.Info.Timestamp,
		PollQuestion:      strPtr(question),
		PollMaxSelections: maxSelections,
	}

	markMCPDisappearing(msg, evt)
	history, _ := ctx.Value(groupHistoryContextKey{}).(bool)
	if history {
		msg.IsRead = true
		msg.Sender = &domain.MessageSender{Origin: "history"}
		err = p.repos.Message.CreateHistoricalPoll(ctx, msg, optionNames)
	} else {
		err = p.repos.Message.Create(ctx, msg)
	}
	if err != nil {
		if ctx.Err() == nil && !errors.Is(err, pgx.ErrNoRows) {
			log.Printf("[Poll] Could not persist poll device=%s", instance.ID)
		}
		return err
	}
	p.invalidateChatCaches(instance.AccountID, chat.ID)

	if !history {
		if err := p.repos.Poll.CreateOptions(ctx, msg.ID, optionNames); err != nil {
			log.Printf("[Poll] Failed to save options: %v", err)
		}
	}

	// Load options for response
	msg.PollOptions, _ = p.repos.Poll.GetOptions(ctx, msg.ID)
	if msg.RepairedPlaceholder {
		p.broadcastGroupMessageRepair(ctx, instance, msg)
		return nil
	}

	_ = p.repos.Chat.UpdateLastMessage(ctx, instance.AccountID, chat.ID, "📊 "+question, evt.Info.Timestamp, !history && !isFromMe)

	p.hub.BroadcastToAccountWithPermission(instance.AccountID, domain.PermChats, ws.EventNewMessage, map[string]interface{}{
		"chat_id":     chat.ID.String(),
		"message":     msg,
		"chat_jid":    chatJID,
		"sender_name": evt.Info.PushName,
		"is_from_me":  isFromMe,
	})

	return nil
}

// handlePollUpdate processes incoming poll vote updates
func (p *DevicePool) handlePollUpdate(ctx context.Context, instance *DeviceInstance, evt *events.Message, pollUpdate *waE2E.PollUpdateMessage) bool {
	chat, identity, err := p.getOrCreateMessageChat(ctx, instance, evt.Info.MessageSource, "")
	if err != nil {
		log.Printf("[PollVote] Failed to get chat: %v", err)
		return false
	}

	// Get the poll message stanza ID from the vote's key
	pollKey := pollUpdate.GetPollCreationMessageKey()
	if pollKey == nil {
		log.Printf("[PollVote] No poll key in update")
		return false
	}
	pollStanzaID := pollKey.GetID()

	// Decrypt poll vote
	decrypted, err := instance.Client.DecryptPollVote(ctx, evt)
	if err != nil {
		log.Printf("[PollVote] Failed to decrypt vote: %v", err)
		return false
	}

	// Find the poll message in DB
	pollMsg, err := p.repos.Message.GetByMessageID(ctx, chat.ID, pollStanzaID)
	if err != nil || pollMsg == nil {
		log.Printf("[PollVote] Poll message not found: %s", pollStanzaID)
		return false
	}

	// Match selected option hashes to option names
	// decrypted.GetSelectedOptions() returns SHA256 hashes of option names
	var selectedNames []string
	pollOptions, err := p.repos.Poll.GetOptions(ctx, pollMsg.ID)
	if err != nil {
		return false
	}

	for _, hashBytes := range decrypted.GetSelectedOptions() {
		for _, opt := range pollOptions {
			optHash := sha256.Sum256([]byte(opt.Name))
			if string(hashBytes) == string(optHash[:]) {
				selectedNames = append(selectedNames, opt.Name)
				break
			}
		}
	}

	voterJID := evt.Info.Sender.ToNonAD().String()
	if !evt.Info.IsFromMe && !identity.JID.IsEmpty() {
		voterJID = identity.JID.ToNonAD().String()
		if evt.Info.Chat.Server == types.GroupServer {
			voterJID = groupSenderIdentity(evt.Info.MessageSource).String()
		}
	}
	vote := &domain.PollVote{
		MessageID:     pollMsg.ID,
		VoterJID:      voterJID,
		SelectedNames: selectedNames,
		Timestamp:     evt.Info.Timestamp,
	}
	if err := p.repos.Poll.UpsertVote(ctx, vote); err != nil {
		log.Printf("[PollVote] Failed to save vote: %v", err)
		return false
	}

	// Recalculate vote counts
	countsErr := p.repos.Poll.RecalculateVoteCounts(ctx, pollMsg.ID)

	// Load updated data
	updatedOptions, _ := p.repos.Poll.GetOptions(ctx, pollMsg.ID)
	allVotes, _ := p.repos.Poll.GetVotes(ctx, pollMsg.ID)

	// Broadcast to frontend
	p.hub.BroadcastToAccountWithPermission(instance.AccountID, domain.PermChats, ws.EventPollUpdate, map[string]interface{}{
		"chat_id":    chat.ID.String(),
		"message_id": pollMsg.MessageID,
		"options":    updatedOptions,
		"votes":      allVotes,
		"voter_jid":  voterJID,
	})

	log.Printf("[PollVote] %s voted on poll %s: %v", voterJID, pollStanzaID, selectedNames)
	return countsErr == nil
}

// syncContacts syncs all contacts from a WhatsApp device
func (p *DevicePool) syncContacts(ctx context.Context, instance *DeviceInstance) {
	if err := p.validateSessionWork(ctx, instance); err != nil {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[ContactSync] Panic for device %s: %v", instance.ID, r)
		}
	}()

	contacts, _, err := p.sessionContactStore(ctx, instance)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("[ContactSync] Device %s: no contact store available", instance.ID)
		}
		return
	}

	allContacts, err := contacts.GetAllContacts(ctx)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("[ContactSync] Failed to get contacts for device %s", instance.ID)
		}
		return
	}

	log.Printf("[ContactSync] Device %s: syncing %d contacts", instance.ID, len(allContacts))
	identityJIDs := make([]string, 0, len(allContacts))
	for jid := range allContacts {
		if ctx.Err() != nil {
			return
		}
		if jid.Server == types.HiddenUserServer {
			identityJIDs = append(identityJIDs, jid.ToNonAD().String())
		}
	}
	peerAliases, aliasErr := p.repos.Chat.WhatsAppPeerAliases(ctx, instance.AccountID, instance.ID, identityJIDs)
	if aliasErr != nil {
		return
	}

	// Provider push names include group-only authors. Only address-book entries
	// or an existing direct conversation may flow into personal CRM contacts.
	directPeers := map[string]bool{}
	rows, peerErr := p.repos.DB().Query(ctx, `SELECT jid FROM chats WHERE account_id=$1 AND channel_key=clarin_device_chat_channel($1,$2) AND jid NOT LIKE '%@g.us'`, instance.AccountID, instance.ID)
	if peerErr != nil {
		return
	}
	for rows.Next() {
		var peer string
		if rows.Scan(&peer) == nil {
			directPeers[peer] = true
		}
	}
	rows.Close()
	if rows.Err() != nil {
		return
	}
	synced := 0
	for jid, info := range allContacts {
		if ctx.Err() != nil {
			return
		}
		// Skip non-user contacts (groups, broadcasts, etc.)
		if jid.Server != "s.whatsapp.net" && jid.Server != types.HiddenUserServer {
			continue
		}

		normalizedJID := jid.ToNonAD().String()
		phone := jid.User
		lidJID := ""

		// Resolve LID to phone JID if possible
		if jid.Server == types.HiddenUserServer {
			lidJID = jid.ToNonAD().String()
			if pnJID, err := types.ParseJID(peerAliases.PNForLID[jid.ToNonAD().String()]); err == nil && !phoneIdentityJID(pnJID).IsEmpty() {
				normalizedJID = pnJID.User + "@s.whatsapp.net"
				phone = pnJID.User
			} else {
				continue
			}
		}

		if !shouldSyncProviderContact(info, directPeers[normalizedJID] || directPeers[lidJID]) {
			continue
		}

		// Determine best name
		name := info.FullName
		if name == "" {
			name = info.FirstName
		}
		if name == "" {
			name = info.BusinessName
		}
		pushName := info.PushName

		blocked := false
		func() {
			ctx, release, err := p.retainSessionBatch(ctx, instance)
			if err != nil {
				blocked = true
				return
			}
			defer release()
			// Get or create the contact
			contact, err := p.repos.Contact.GetOrCreate(ctx, instance.AccountID, &instance.ID, normalizedJID, phone, name, pushName, false)
			if err != nil {
				if ctx.Err() == nil {
					log.Printf("[ContactSync] Failed to upsert contact device=%s", instance.ID)
				}
				return
			}
			contact = p.reconcileMappedLIDContact(ctx, instance.AccountID, lidJID, contact)

			// Upsert the per-device name
			cdn := &domain.ContactDeviceName{
				ContactID: contact.ID,
				DeviceID:  instance.ID,
				Name:      strPtr(name),
				PushName:  strPtr(pushName),
			}
			if info.BusinessName != "" {
				cdn.BusinessName = strPtr(info.BusinessName)
			}
			_ = p.repos.ContactDeviceName.Upsert(ctx, cdn)

			synced++
		}()
		if blocked {
			return
		}
	}

	if p.validateSessionWork(ctx, instance) != nil {
		return
	}
	log.Printf("[ContactSync] Device %s: synced %d contacts", instance.ID, synced)

	// Notify frontend that contacts were updated
	p.hub.BroadcastToAccount(instance.AccountID, "contacts_synced", map[string]interface{}{
		"device_id": instance.ID.String(),
		"count":     synced,
	})
}

// SyncDeviceContacts is a public method to trigger contact sync for a device
func (p *DevicePool) SyncDeviceContacts(ctx context.Context, accountID, deviceID uuid.UUID) error {
	if err := p.repos.Device.Active(ctx, accountID, deviceID); err != nil {
		return err
	}
	p.mu.RLock()
	instance, exists := p.devices[deviceID]
	p.mu.RUnlock()

	if exists && instance.AccountID != accountID {
		return repository.ErrDeviceNotFound
	}
	if !exists || instance.Client == nil || !instance.Client.IsConnected() {
		return ErrDeviceDisconnected
	}

	work, finish, err := p.startSessionWork(context.Background(), instance)
	if err != nil {
		return err
	}
	go func() {
		defer finish()
		syncCtx, cancel := context.WithTimeout(work, 5*time.Minute)
		defer cancel()
		p.syncContacts(syncCtx, instance)
	}()
	return nil
}

// SendChatPresence sends a typing or recording indicator to a chat
func (p *DevicePool) SendChatPresence(ctx context.Context, deviceID uuid.UUID, to string, composing bool, media string) error {
	release, lifecycleErr := p.acquireDeviceOperation(ctx, uuid.Nil, deviceID)
	if lifecycleErr != nil {
		return lifecycleErr
	}
	defer release()
	p.mu.RLock()
	instance, exists := p.devices[deviceID]
	p.mu.RUnlock()

	if !exists || instance.Client == nil {
		return fmt.Errorf("device not connected: %s", deviceID)
	}

	// Parse recipient JID
	var jid types.JID
	if strings.Contains(to, "@") {
		var err error
		jid, err = types.ParseJID(to)
		if err != nil {
			return fmt.Errorf("invalid JID: %s", to)
		}
	} else {
		jid = types.NewJID(to, types.DefaultUserServer)
	}

	// Determine presence state
	state := types.ChatPresencePaused
	if composing {
		state = types.ChatPresenceComposing
	}

	// Determine media type
	mediaType := types.ChatPresenceMediaText
	if media == "audio" {
		mediaType = types.ChatPresenceMediaAudio
	}

	if jid.Server == types.GroupServer {
		if err := p.requireGroupSend(ctx, instance, jid); err != nil {
			return err
		}
	}
	return instance.Client.SendChatPresence(ctx, jid, state, mediaType)
}

// SendReadReceipt sends read receipts (blue ticks) for messages in a chat
func (p *DevicePool) SendReadReceipt(ctx context.Context, deviceID uuid.UUID, chatJID string, senderJID string, messageIDs []string) error {
	release, lifecycleErr := p.acquireDeviceOperation(ctx, uuid.Nil, deviceID)
	if lifecycleErr != nil {
		return lifecycleErr
	}
	defer release()
	p.mu.RLock()
	instance, exists := p.devices[deviceID]
	p.mu.RUnlock()

	if !exists || instance.Client == nil {
		return fmt.Errorf("device not connected: %s", deviceID)
	}

	// Parse chat JID
	var chat types.JID
	if strings.Contains(chatJID, "@") {
		var err error
		chat, err = types.ParseJID(chatJID)
		if err != nil {
			return fmt.Errorf("invalid chat JID: %s", chatJID)
		}
	} else {
		chat = types.NewJID(chatJID, types.DefaultUserServer)
	}

	if chat.Server == types.GroupServer {
		return p.sendGroupReadReceipt(ctx, instance, chat, messageIDs)
	}

	// Parse sender JID (empty for 1-on-1 chats)
	var sender types.JID
	if senderJID != "" {
		var err error
		sender, err = types.ParseJID(senderJID)
		if err != nil {
			return fmt.Errorf("invalid sender JID: %s", senderJID)
		}
	}

	// Build message ID list
	ids := make([]types.MessageID, len(messageIDs))
	for i, id := range messageIDs {
		ids[i] = types.MessageID(id)
	}

	return instance.Client.MarkRead(ctx, ids, time.Now(), chat, sender)
}

// IsOnWhatsApp checks if phone numbers are registered on WhatsApp
func (p *DevicePool) IsOnWhatsApp(ctx context.Context, deviceID uuid.UUID, phones []string) ([]domain.WhatsAppCheckResult, error) {
	release, lifecycleErr := p.acquireDeviceOperation(ctx, uuid.Nil, deviceID)
	if lifecycleErr != nil {
		return nil, lifecycleErr
	}
	defer release()
	p.mu.RLock()
	instance, exists := p.devices[deviceID]
	p.mu.RUnlock()

	if !exists || instance.Client == nil {
		return nil, fmt.Errorf("device not connected: %s", deviceID)
	}

	fingerprint := deviceSessionFingerprint(instance.Client.Store)
	results, err := instance.Client.IsOnWhatsApp(ctx, phones)
	if err != nil {
		return nil, fmt.Errorf("failed to check WhatsApp: %w", err)
	}

	if err := p.requirePeerIdentitySession(instance, fingerprint); err != nil {
		return nil, err
	}
	if err := p.observePeerIdentitiesForSession(ctx, instance, fingerprint, peerIsOnWhatsAppObservations(results)); err != nil {
		return nil, err
	}
	checkResults := make([]domain.WhatsAppCheckResult, 0, len(results))
	for _, r := range results {
		var mappedPhone types.JID
		if r.JID.Server == types.HiddenUserServer && phoneIdentityJID(r.PhoneNumber).IsEmpty() {
			mappedPhone = p.scopedPeerPhoneJID(ctx, instance, r.JID)
		}
		checkResults = append(checkResults, whatsAppCheckResult(r, mappedPhone))
	}

	return checkResults, nil
}

// RevokeMessage deletes/revokes a message for everyone
func (p *DevicePool) RevokeMessage(ctx context.Context, deviceID uuid.UUID, chatJID string, senderJID string, messageID string, isFromMe bool) error {
	release, lifecycleErr := p.acquireDeviceOperation(ctx, uuid.Nil, deviceID)
	if lifecycleErr != nil {
		return lifecycleErr
	}
	defer release()
	p.mu.RLock()
	instance, exists := p.devices[deviceID]
	p.mu.RUnlock()

	if !exists || instance.Client == nil {
		return fmt.Errorf("device not connected: %s", deviceID)
	}

	// Parse chat JID
	var chat types.JID
	if strings.Contains(chatJID, "@") {
		var err error
		chat, err = types.ParseJID(chatJID)
		if err != nil {
			return fmt.Errorf("invalid chat JID: %s", chatJID)
		}
	} else {
		chat = types.NewJID(chatJID, types.DefaultUserServer)
	}

	if chat.Server == types.GroupServer {
		if err := p.requireGroupSend(ctx, instance, chat); err != nil {
			return err
		}
	}
	_, err := instance.Client.RevokeMessage(ctx, chat, messageID)
	if err != nil {
		return fmt.Errorf("failed to revoke message: %w", err)
	}

	return nil
}

// EditMessage edits a previously sent text message
func (p *DevicePool) EditMessage(ctx context.Context, deviceID uuid.UUID, chatJID string, messageID string, newBody string) error {
	release, lifecycleErr := p.acquireDeviceOperation(ctx, uuid.Nil, deviceID)
	if lifecycleErr != nil {
		return lifecycleErr
	}
	defer release()
	p.mu.RLock()
	instance, exists := p.devices[deviceID]
	p.mu.RUnlock()

	if !exists || instance.Client == nil {
		return fmt.Errorf("device not connected: %s", deviceID)
	}

	// Parse chat JID
	var chat types.JID
	if strings.Contains(chatJID, "@") {
		var err error
		chat, err = types.ParseJID(chatJID)
		if err != nil {
			return fmt.Errorf("invalid chat JID: %s", chatJID)
		}
	} else {
		chat = types.NewJID(chatJID, types.DefaultUserServer)
	}
	if err := p.ensureOutboundAllowed(ctx, instance, chat); err != nil {
		return err
	}

	editedContent := &waE2E.Message{Conversation: proto.String(newBody)}
	applyOutboundGroupMentions(ctx, chat, editedContent)
	editedMsg := instance.Client.BuildEdit(chat, messageID, editedContent)

	_, err := instance.Client.SendMessage(ctx, chat, editedMsg)
	if err != nil {
		return fmt.Errorf("failed to edit message: %w", err)
	}

	log.Printf("[Edit] Successfully edited message %s in chat %s", messageID, chatJID)
	return nil
}

// SendMessage sends a text message
func (p *DevicePool) SendMessage(ctx context.Context, deviceID uuid.UUID, to, body string) (*domain.Message, error) {
	ctx, release, lifecycleErr := p.retainDeviceOperation(ctx, uuid.Nil, deviceID)
	if lifecycleErr != nil {
		return nil, lifecycleErr
	}
	defer release()
	p.mu.RLock()
	instance, exists := p.devices[deviceID]
	p.mu.RUnlock()

	if !exists || instance.Client == nil {
		return nil, fmt.Errorf("device not connected: %s", deviceID)
	}

	// Parse recipient JID - construct directly for phone numbers to avoid ParseJID misparse
	var jid types.JID
	if strings.Contains(to, "@") {
		var err error
		jid, err = types.ParseJID(to)
		if err != nil {
			return nil, fmt.Errorf("invalid JID: %s", to)
		}
	} else {
		jid = types.NewJID(to, types.DefaultUserServer)
	}

	// Create message
	msg := &waE2E.Message{
		Conversation: proto.String(body),
	}

	// Send message
	resp, _, err := p.sendMessageWithLIDFallback(ctx, instance, jid, msg, "SendMessage")
	if err != nil {
		instance.mu.Lock()
		instance.Metrics.SendErrorCount++
		instance.Metrics.LastSendError = time.Now()
		instance.mu.Unlock()
		return nil, fmt.Errorf("failed to send message: %w", err)
	}
	instance.mu.Lock()
	instance.Metrics.SendSuccessCount++
	instance.Metrics.LastSendSuccess = time.Now()
	instance.mu.Unlock()

	chat, err := p.outgoingMessageChat(ctx, instance, jid)
	if err != nil {
		return nil, domain.ErrSendOutcomePending
	}

	// Create message record
	message := &domain.Message{
		AccountID:        instance.AccountID,
		DeviceID:         &instance.ID,
		ChatID:           chat.ID,
		MessageID:        resp.ID,
		FromJID:          strPtr(instance.JID),
		FromName:         strPtr("Me"),
		Body:             strPtr(body),
		MessageType:      strPtr(domain.MessageTypeText),
		IsFromMe:         true,
		Forwarding:       originalForwarding(),
		ForwardingSource: "clarin",
		Status:           strPtr("sent"),
		Timestamp:        resp.Timestamp,
	}

	if err := p.repos.Message.Create(ctx, message); err != nil {
		return nil, domain.ErrSendOutcomePending
	}
	confirmManualSend(ctx, message)
	p.invalidateChatCaches(instance.AccountID, chat.ID)

	// Update chat
	_ = p.repos.Chat.UpdateLastMessage(ctx, instance.AccountID, chat.ID, body, resp.Timestamp, false)

	// Broadcast to frontend
	p.hub.BroadcastToAccountWithPermission(instance.AccountID, domain.PermChats, ws.EventMessageSent, map[string]interface{}{
		"chat_id": chat.ID.String(),
		"message": message,
	})

	return message, nil
}

func (p *DevicePool) sendMessageWithLIDFallback(ctx context.Context, instance *DeviceInstance, jid types.JID, msg *waE2E.Message, label string) (whatsmeow.SendResponse, types.JID, error) {
	ctx, release, lifecycleErr := p.retainDeviceOperation(ctx, instance.AccountID, instance.ID)
	if lifecycleErr != nil {
		return whatsmeow.SendResponse{}, types.EmptyJID, lifecycleErr
	}
	defer release()
	if _, err := p.outgoingChatContext(ctx, instance, jid); err != nil {
		return whatsmeow.SendResponse{}, jid, err
	}
	if err := p.ensureOutboundAllowed(ctx, instance, jid); err != nil {
		return whatsmeow.SendResponse{}, jid, err
	}
	applyOutboundGroupMentions(ctx, jid, msg)
	request := whatsmeow.SendRequestExtra{ID: instance.Client.GenerateMessageID()}
	if actor, ok := domain.MessageSendContextFrom(ctx); ok && actor.Sender.Origin == "mcp" {
		return deliverMCPChatOnce(jid, func(lookup bool) (types.JID, error) { return p.mcpTransportTarget(ctx, instance, jid, lookup) },
			func(to types.JID) error {
				if err := p.ensureOutboundAllowed(ctx, instance, to); err != nil {
					return err
				}
				return nil
			}, func(to types.JID) (whatsmeow.SendResponse, error) {
				if err := domain.ValidateMessageSendAuthorization(ctx); err != nil {
					return whatsmeow.SendResponse{}, err
				}
				return instance.Client.SendMessage(ctx, to, msg, request)
			})
	}
	if err := p.validateManualHandoff(ctx, instance); err != nil {
		return whatsmeow.SendResponse{}, jid, err
	}
	if send, ok := domain.MessageSendContextFrom(ctx); ok && send.RecordProviderAttempt != nil {
		if err := send.RecordProviderAttempt(ctx, instance.ID, request.ID); err != nil {
			return whatsmeow.SendResponse{}, jid, err
		}
	}
	resp, err := instance.Client.SendMessage(ctx, jid, msg, request)
	if err == nil {
		return resp, p.sentMessageChatIdentity(ctx, instance, jid, resp), nil
	}

	if !shouldRetrySendViaLID(jid, resp, err) || p.store == nil || p.store.LIDMap == nil {
		return resp, jid, err
	}

	lidJID, lidErr := p.store.LIDMap.GetLIDForPN(ctx, jid.ToNonAD())
	if lidErr != nil || lidJID.IsEmpty() {
		if lidErr != nil {
			log.Printf("[%s] WhatsApp returned 463 for %s and LID lookup failed: %v", label, jid.ToNonAD().String(), lidErr)
		}
		return resp, jid, err
	}
	if guardErr := p.ensureOutboundAllowed(ctx, instance, lidJID); guardErr != nil {
		return resp, jid, guardErr
	}
	if actor, ok := domain.MessageSendContextFrom(ctx); ok && actor.DeviceSessionFingerprint != "" {
		// The original saved chat must still have the same sender and revision
		// after the first attempt, even if transport now uses a verified LID.
		if _, chatErr := p.outgoingChatContext(ctx, instance, jid); chatErr != nil {
			return resp, jid, chatErr
		}
	}

	log.Printf("[%s] WhatsApp returned 463 for %s, retrying via LID %s", label, jid.ToNonAD().String(), lidJID.ToNonAD().String())
	if authErr := p.validateManualHandoff(ctx, instance); authErr != nil {
		return resp, jid, authErr
	}
	lidResp, retryErr := instance.Client.SendMessage(ctx, lidJID, msg, request)
	if retryErr != nil {
		return resp, jid, fmt.Errorf("%w; LID retry to %s also failed: %v", err, lidJID.ToNonAD().String(), retryErr)
	}
	return lidResp, p.sentMessageChatIdentity(ctx, instance, jid, lidResp), nil
}

// ensureOutboundAllowed is the final fail-closed guard shared by manual sends,
// campaigns, automations and dynamic activities. Handler checks remain useful
// for friendly UX, but no caller can bypass this point by invoking DevicePool.
func (p *DevicePool) ensureOutboundAllowed(ctx context.Context, instance *DeviceInstance, recipient types.JID) error {
	if recipient.Server == types.GroupServer {
		return p.requireGroupSend(ctx, instance, recipient)
	}
	if instance == nil || instance.AccountID == uuid.Nil {
		return fmt.Errorf("no se pudo validar la cuenta del dispositivo")
	}
	if instance.Client == nil || instance.Client.Store == nil || instance.Client.Store.ID == nil {
		return repository.ErrChatBindingChanged
	}
	var active bool
	err := p.repos.DB().QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM whatsapp_device_owner_epochs e JOIN whatsapp_conversation_owners o
	 ON o.account_id=e.account_id AND o.id=e.owner_id WHERE e.account_id=$1 AND e.device_id=$2 AND e.ended_at IS NULL
	 AND e.session_fingerprint=$3 AND o.own_pn=$4)`, instance.AccountID, instance.ID, deviceSessionFingerprint(instance.Client.Store), instance.Client.Store.ID.ToNonAD().String()).Scan(&active)
	if err != nil {
		return err
	}
	if !active {
		return repository.ErrChatBindingChanged
	}
	identities := []string{recipient.ToNonAD().String(), recipient.User}
	if p.store != nil && p.store.LIDMap != nil {
		switch recipient.Server {
		case types.HiddenUserServer:
			if phoneJID, err := p.store.LIDMap.GetPNForLID(ctx, recipient.ToNonAD()); err == nil && !phoneJID.IsEmpty() {
				identities = append(identities, phoneJID.ToNonAD().String(), phoneJID.User)
			}
		case types.DefaultUserServer:
			if lidJID, err := p.store.LIDMap.GetLIDForPN(ctx, recipient.ToNonAD()); err == nil && !lidJID.IsEmpty() {
				identities = append(identities, lidJID.ToNonAD().String(), lidJID.User)
			}
		}
	}
	blocked, err := p.repos.Contact.IsOutboundSuppressed(ctx, instance.AccountID, identities)
	if err != nil {
		return fmt.Errorf("no se pudo verificar la preferencia de contacto: %w", err)
	}
	if blocked {
		return ErrOutboundSuppressed
	}
	return nil
}

// SendReplyMessage sends a text message as a reply to another message
func (p *DevicePool) SendReplyMessage(ctx context.Context, deviceID uuid.UUID, to, body, quotedID, quotedBody, quotedSender string, quotedIsFromMe bool) (*domain.Message, error) {
	ctx, release, lifecycleErr := p.retainDeviceOperation(ctx, uuid.Nil, deviceID)
	if lifecycleErr != nil {
		return nil, lifecycleErr
	}
	defer release()
	p.mu.RLock()
	instance, exists := p.devices[deviceID]
	p.mu.RUnlock()

	if !exists || instance.Client == nil {
		return nil, fmt.Errorf("device not connected: %s", deviceID)
	}

	// Parse recipient JID - construct directly for phone numbers to avoid ParseJID misparse
	var jid types.JID
	if strings.Contains(to, "@") {
		var err error
		jid, err = types.ParseJID(to)
		if err != nil {
			return nil, fmt.Errorf("invalid JID: %s", to)
		}
	} else {
		jid = types.NewJID(to, types.DefaultUserServer)
	}

	// Build the quoted sender JID for ContextInfo
	var quotedParticipant *string
	if quotedSender != "" {
		quotedParticipant = proto.String(quotedSender)
	}

	// Build quoted message proto
	quotedMsg := &waE2E.Message{
		Conversation: proto.String(quotedBody),
	}

	// Create message with ContextInfo for reply
	msg := &waE2E.Message{
		ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text: proto.String(body),
			ContextInfo: &waE2E.ContextInfo{
				StanzaID:      proto.String(quotedID),
				Participant:   quotedParticipant,
				QuotedMessage: quotedMsg,
			},
		},
	}

	// Send message
	resp, _, err := p.sendMessageWithLIDFallback(ctx, instance, jid, msg, "SendReplyMessage")
	if err != nil {
		return nil, fmt.Errorf("failed to send reply: %w", err)
	}

	chat, err := p.outgoingMessageChat(ctx, instance, jid)
	if err != nil {
		return nil, domain.ErrSendOutcomePending
	}

	// Create message record
	message := &domain.Message{
		AccountID:        instance.AccountID,
		DeviceID:         &instance.ID,
		ChatID:           chat.ID,
		MessageID:        resp.ID,
		FromJID:          strPtr(instance.JID),
		FromName:         strPtr("Me"),
		Body:             strPtr(body),
		MessageType:      strPtr(domain.MessageTypeText),
		IsFromMe:         true,
		Forwarding:       originalForwarding(),
		ForwardingSource: "clarin",
		Status:           strPtr("sent"),
		Timestamp:        resp.Timestamp,
		QuotedMessageID:  strPtr(quotedID),
		QuotedBody:       strPtr(quotedBody),
		QuotedSender:     strPtr(quotedSender),
		QuotedIsFromMe:   boolPtr(quotedIsFromMe),
	}

	if err := p.repos.Message.Create(ctx, message); err != nil {
		return nil, domain.ErrSendOutcomePending
	}
	confirmManualSend(ctx, message)
	p.invalidateChatCaches(instance.AccountID, chat.ID)

	// Update chat
	_ = p.repos.Chat.UpdateLastMessage(ctx, instance.AccountID, chat.ID, body, resp.Timestamp, false)

	// Broadcast to frontend
	p.hub.BroadcastToAccountWithPermission(instance.AccountID, domain.PermChats, ws.EventMessageSent, map[string]interface{}{
		"chat_id": chat.ID.String(),
		"message": message,
	})

	return message, nil
}

// ForwardMessage forwards a message to another chat
func (p *DevicePool) ForwardMessage(ctx context.Context, deviceID uuid.UUID, to string, originalMsg *domain.Message) (*domain.Message, error) {
	id, err := p.NewWhatsAppMessageID(deviceID)
	if err != nil {
		return nil, err
	}
	return p.ForwardMessageWithID(ctx, deviceID, to, originalMsg, id)
}

// SendReaction sends a reaction emoji to a message
func (p *DevicePool) SendReaction(ctx context.Context, deviceID, chatID uuid.UUID, to, targetMessageID, targetSenderJID, emoji string, targetFromMe bool, operationID string) (*domain.MessageReactionMutation, error) {
	release, lifecycleErr := p.acquireDeviceOperation(ctx, uuid.Nil, deviceID)
	if lifecycleErr != nil {
		return nil, lifecycleErr
	}
	defer release()
	p.mu.RLock()
	instance, exists := p.devices[deviceID]
	p.mu.RUnlock()

	if !exists || instance.Client == nil {
		return nil, fmt.Errorf("device not connected: %s", deviceID)
	}

	var jid types.JID
	if strings.Contains(to, "@") {
		var err error
		jid, err = types.ParseJID(to)
		if err != nil {
			return nil, fmt.Errorf("invalid JID: %s", to)
		}
	} else {
		jid = types.NewJID(to, types.DefaultUserServer)
	}
	if err := p.ensureOutboundAllowed(ctx, instance, jid); err != nil {
		return nil, err
	}

	targetSender, err := reactionTargetSenderJID(jid, targetSenderJID, targetFromMe)
	if err != nil {
		return nil, err
	}
	msg := instance.Client.BuildReaction(
		jid,
		targetSender,
		types.MessageID(targetMessageID),
		emoji,
	)

	sendResp, err := instance.Client.SendMessage(ctx, jid, msg)
	if err != nil {
		return nil, fmt.Errorf("failed to send reaction: %w", err)
	}

	senderJID := ownReactionSenderJID(instance)
	eventTimestamp := reactionEventTimestamp(sendResp.Timestamp, msg.GetReactionMessage().GetSenderTimestampMS())
	reaction := &domain.MessageReaction{
		AccountID:       instance.AccountID,
		ChatID:          chatID,
		TargetMessageID: targetMessageID,
		SenderJID:       senderJID,
		SenderName:      strPtr("Me"),
		Emoji:           emoji,
		IsFromMe:        true,
		Timestamp:       eventTimestamp,
	}
	mutation := &domain.MessageReactionMutation{
		Reaction:    reaction,
		Removed:     emoji == "",
		Timestamp:   eventTimestamp,
		Provider:    domain.DeviceProviderWhatsAppWeb,
		OperationID: operationID,
	}
	changed := false
	if emoji == "" {
		changed, err = p.repos.Reaction.Delete(ctx, instance.AccountID, chatID, targetMessageID, senderJID, eventTimestamp)
	} else {
		changed, err = p.repos.Reaction.Upsert(ctx, reaction)
	}
	if err != nil {
		return mutation, fmt.Errorf("reaction sent but failed to persist: %w", err)
	}
	if !changed {
		return mutation, nil
	}
	p.invalidateChatCaches(instance.AccountID, chatID)

	// Broadcast
	p.hub.BroadcastToAccountWithPermission(
		instance.AccountID,
		domain.PermChats,
		ws.EventMessageReaction,
		reactionEventPayload(chatID, targetMessageID, senderJID, "Me", emoji, true, eventTimestamp, domain.DeviceProviderWhatsAppWeb, operationID),
	)

	log.Printf("[Reaction] Sent %s to %s on %s", emoji, targetMessageID, to)
	return mutation, nil
}

// SendPoll sends a poll creation message
func (p *DevicePool) SendPoll(ctx context.Context, deviceID uuid.UUID, to, question string, options []string, maxSelections int) (*domain.Message, error) {
	ctx, release, lifecycleErr := p.retainDeviceOperation(ctx, uuid.Nil, deviceID)
	if lifecycleErr != nil {
		return nil, lifecycleErr
	}
	defer release()
	p.mu.RLock()
	instance, exists := p.devices[deviceID]
	p.mu.RUnlock()

	if !exists || instance.Client == nil {
		return nil, fmt.Errorf("device not connected: %s", deviceID)
	}

	var jid types.JID
	if strings.Contains(to, "@") {
		var err error
		jid, err = types.ParseJID(to)
		if err != nil {
			return nil, fmt.Errorf("invalid JID: %s", to)
		}
	} else {
		jid = types.NewJID(to, types.DefaultUserServer)
	}

	if maxSelections <= 0 {
		maxSelections = 1
	}

	var pollOptions []*waE2E.PollCreationMessage_Option
	for _, opt := range options {
		pollOptions = append(pollOptions, &waE2E.PollCreationMessage_Option{
			OptionName: proto.String(opt),
		})
	}

	msg := &waE2E.Message{
		PollCreationMessage: &waE2E.PollCreationMessage{
			Name:                   proto.String(question),
			Options:                pollOptions,
			SelectableOptionsCount: proto.Uint32(uint32(maxSelections)),
		},
	}

	resp, _, err := p.sendMessageWithLIDFallback(ctx, instance, jid, msg, "SendPoll")
	if err != nil {
		return nil, fmt.Errorf("failed to send poll: %w", err)
	}

	// Build display body
	body := "📊 " + question
	for i, opt := range options {
		body += fmt.Sprintf("\n%d. %s", i+1, opt)
	}

	chat, err := p.outgoingMessageChat(ctx, instance, jid)
	if err != nil {
		return nil, domain.ErrSendOutcomePending
	}

	message := &domain.Message{
		AccountID:         instance.AccountID,
		DeviceID:          &instance.ID,
		ChatID:            chat.ID,
		MessageID:         resp.ID,
		FromJID:           strPtr(instance.JID),
		FromName:          strPtr("Me"),
		Body:              strPtr(body),
		MessageType:       strPtr(domain.MessageTypePoll),
		IsFromMe:          true,
		Forwarding:        originalForwarding(),
		ForwardingSource:  "clarin",
		Status:            strPtr("sent"),
		Timestamp:         resp.Timestamp,
		PollQuestion:      strPtr(question),
		PollMaxSelections: maxSelections,
	}

	if err := p.repos.Message.Create(ctx, message); err != nil {
		return nil, domain.ErrSendOutcomePending
	}
	p.invalidateChatCaches(instance.AccountID, chat.ID)

	// Create poll options
	_ = p.repos.Poll.CreateOptions(ctx, message.ID, options)

	// Load options for response
	message.PollOptions, _ = p.repos.Poll.GetOptions(ctx, message.ID)

	_ = p.repos.Chat.UpdateLastMessage(ctx, instance.AccountID, chat.ID, "📊 "+question, resp.Timestamp, false)

	// Broadcast
	p.hub.BroadcastToAccountWithPermission(instance.AccountID, domain.PermChats, ws.EventMessageSent, map[string]interface{}{
		"chat_id": chat.ID.String(),
		"message": message,
	})

	log.Printf("[SendPoll] Sent poll '%s' to %s", question, to)
	return message, nil
}

// publicToProxyURL converts a MinIO public URL to a backend proxy URL
func (p *DevicePool) publicToProxyURL(publicURL string) string {
	if strings.HasPrefix(publicURL, "/api/media/") {
		return publicURL // Already a proxy URL
	}
	// Extract path after bucket name: https://host/bucket/objectKey -> /api/media/file/objectKey
	bucketPrefix := fmt.Sprintf("%s/%s/", p.cfg.MinioPublicURL, p.cfg.MinioBucket)
	if strings.HasPrefix(publicURL, bucketPrefix) {
		objectPath := strings.TrimPrefix(publicURL, bucketPrefix)
		return "/api/media/file/" + objectPath
	}
	// Fallback: try to find bucket name in URL
	marker := "/" + p.cfg.MinioBucket + "/"
	if idx := strings.Index(publicURL, marker); idx >= 0 {
		objectPath := publicURL[idx+len(marker):]
		return "/api/media/file/" + objectPath
	}
	return publicURL
}

// SendMediaMessage sends a media message (image, video, audio, document)
// PreUploadedMedia contains the WhatsApp upload metadata for reuse across multiple recipients.
// Upload once, send many — avoids re-uploading the same file per recipient during campaigns.
type PreUploadedMedia struct {
	URL                   string
	DirectPath            string
	MediaKey              []byte
	FileEncSHA256         []byte
	FileSHA256            []byte
	FileLength            uint64
	Mimetype              string
	MediaType             string // domain.MessageType*
	OriginalURL           string // original media URL for proxy URL resolution
	OriginalFilename      string // user-visible filename for document messages
	OriginalMimetype      string // MIME type of the stored source before WhatsApp conversion
	StickerAnimated       bool
	StickerAnimationKnown bool
	Audio                 *preparedAudio // verified metadata of the unchanged uploaded bytes
}

// StatusPublishRequest describes an own ephemeral WhatsApp status. Statuses
// are sent directly to status@broadcast and are never persisted as chats.
type StatusPublishRequest struct {
	Kind           string
	Text           string
	Caption        string
	MediaURL       string
	BackgroundARGB uint32
	FontStyle      int32
}

type StatusPublishResult struct {
	MessageID string
	SentAt    time.Time
	Privacy   string
}

// GetStatusPrivacy returns a human-readable summary of the privacy configured
// on WhatsApp. Clarin deliberately does not override that audience.
func (p *DevicePool) GetStatusPrivacy(ctx context.Context, deviceID uuid.UUID) (string, error) {
	release, lifecycleErr := p.acquireDeviceOperation(ctx, uuid.Nil, deviceID)
	if lifecycleErr != nil {
		return "", lifecycleErr
	}
	defer release()
	p.mu.RLock()
	instance, exists := p.devices[deviceID]
	p.mu.RUnlock()
	if !exists || instance.Client == nil {
		return "", fmt.Errorf("device not connected: %s", deviceID)
	}
	privacy, err := instance.Client.GetStatusPrivacy(ctx)
	if err != nil {
		return "", err
	}
	if len(privacy) == 0 {
		return string(types.StatusPrivacyTypeContacts), nil
	}
	return string(privacy[0].Type), nil
}

// StatusReadReceiptsEnabled reports whether WhatsApp can report who viewed
// statuses. When disabled, the viewer list is necessarily incomplete.
func (p *DevicePool) StatusReadReceiptsEnabled(ctx context.Context, deviceID uuid.UUID) (bool, error) {
	release, lifecycleErr := p.acquireDeviceOperation(ctx, uuid.Nil, deviceID)
	if lifecycleErr != nil {
		return false, lifecycleErr
	}
	defer release()
	p.mu.RLock()
	instance, exists := p.devices[deviceID]
	p.mu.RUnlock()
	if !exists || instance.Client == nil {
		return false, fmt.Errorf("device not connected: %s", deviceID)
	}
	settings, err := instance.Client.TryFetchPrivacySettings(ctx, false)
	if err != nil {
		return false, err
	}
	return settings.ReadReceipts != types.PrivacySettingNone, nil
}

// RevokeStatus removes a previously published own status from WhatsApp. Local
// metadata is deleted separately after the server acknowledges this revoke.
func (p *DevicePool) RevokeStatus(ctx context.Context, deviceID uuid.UUID, messageID string) error {
	release, lifecycleErr := p.acquireDeviceOperation(ctx, uuid.Nil, deviceID)
	if lifecycleErr != nil {
		return lifecycleErr
	}
	defer release()
	messageID = strings.TrimSpace(messageID)
	if messageID == "" {
		return fmt.Errorf("status message ID is required")
	}
	p.mu.RLock()
	instance, exists := p.devices[deviceID]
	p.mu.RUnlock()
	if !exists || instance.Client == nil {
		return fmt.Errorf("device not connected: %s", deviceID)
	}
	if _, err := instance.Client.SendMessage(ctx, types.StatusBroadcastJID,
		instance.Client.BuildRevoke(types.StatusBroadcastJID, types.EmptyJID, types.MessageID(messageID))); err != nil {
		return fmt.Errorf("failed to revoke WhatsApp status: %w", err)
	}
	return nil
}

// PublishStatus sends a text, image, or video status through WhatsApp Web.
// It does not create Contact, Lead, Chat, or Message rows.
func (p *DevicePool) PublishStatus(ctx context.Context, deviceID uuid.UUID, req StatusPublishRequest) (*StatusPublishResult, error) {
	p.mu.RLock()
	instance, exists := p.devices[deviceID]
	p.mu.RUnlock()
	if !exists || instance.Client == nil {
		return nil, fmt.Errorf("device not connected: %s", deviceID)
	}

	privacy, err := p.GetStatusPrivacy(ctx, deviceID)
	if err != nil {
		return nil, fmt.Errorf("failed to read status privacy: %w", err)
	}

	var message *waE2E.Message
	switch req.Kind {
	case "text":
		text := strings.TrimSpace(req.Text)
		if text == "" {
			return nil, fmt.Errorf("status text is required")
		}
		background := req.BackgroundARGB
		if background == 0 {
			background = 0xff0f766e
		}
		textColor := uint32(0xffffffff)
		font := waE2E.ExtendedTextMessage_FontType(req.FontStyle)
		if req.FontStyle < int32(waE2E.ExtendedTextMessage_SYSTEM) || req.FontStyle > int32(waE2E.ExtendedTextMessage_COURIERPRIME_BOLD) {
			font = waE2E.ExtendedTextMessage_SYSTEM
		}
		message = &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text:           proto.String(text),
			TextArgb:       proto.Uint32(textColor),
			BackgroundArgb: proto.Uint32(background),
			Font:           &font,
		}}
	case "image", "video":
		if strings.TrimSpace(req.MediaURL) == "" {
			return nil, fmt.Errorf("status media is required")
		}
		mediaType := domain.MessageTypeImage
		if req.Kind == "video" {
			mediaType = domain.MessageTypeVideo
		}
		media, uploadErr := p.UploadMedia(ctx, deviceID, req.MediaURL, mediaType)
		if uploadErr != nil {
			return nil, uploadErr
		}
		if req.Kind == "image" {
			message = &waE2E.Message{ImageMessage: &waE2E.ImageMessage{
				URL:           proto.String(media.URL),
				DirectPath:    proto.String(media.DirectPath),
				MediaKey:      media.MediaKey,
				Mimetype:      proto.String(media.Mimetype),
				FileEncSHA256: media.FileEncSHA256,
				FileSHA256:    media.FileSHA256,
				FileLength:    proto.Uint64(media.FileLength),
				Caption:       proto.String(req.Caption),
			}}
		} else {
			message = &waE2E.Message{VideoMessage: &waE2E.VideoMessage{
				URL:           proto.String(media.URL),
				DirectPath:    proto.String(media.DirectPath),
				MediaKey:      media.MediaKey,
				Mimetype:      proto.String(media.Mimetype),
				FileEncSHA256: media.FileEncSHA256,
				FileSHA256:    media.FileSHA256,
				FileLength:    proto.Uint64(media.FileLength),
				Caption:       proto.String(req.Caption),
			}}
		}
	default:
		return nil, fmt.Errorf("unsupported status kind: %s", req.Kind)
	}

	release, lifecycleErr := p.acquireDeviceOperation(ctx, instance.AccountID, instance.ID)
	if lifecycleErr != nil {
		return nil, lifecycleErr
	}
	defer release()
	response, err := instance.Client.SendMessage(ctx, types.StatusBroadcastJID, message)
	if err != nil {
		return nil, fmt.Errorf("failed to publish WhatsApp status: %w", err)
	}
	sentAt := response.Timestamp
	if sentAt.IsZero() {
		sentAt = time.Now()
	}
	return &StatusPublishResult{
		MessageID: response.ID,
		SentAt:    sentAt,
		Privacy:   privacy,
	}, nil
}

func mediaDisplayFilename(preferred, rawURL string) string {
	filename := strings.TrimSpace(preferred)
	if filename == "" {
		if parsed, err := url.Parse(rawURL); err == nil {
			filename = parsed.Path
		} else {
			filename = rawURL
		}
	}
	filename = strings.ReplaceAll(filename, `\`, "/")
	filename = filepath.Base(filename)
	if filename == "" || filename == "." || filename == "/" {
		return "documento"
	}
	return filename
}

// UploadMedia downloads a file from storage/URL and uploads it to WhatsApp ONCE.
// Returns a PreUploadedMedia that can be reused with SendPreUploadedMediaMessage for many recipients.
func (p *DevicePool) UploadMedia(ctx context.Context, deviceID uuid.UUID, mediaURL, mediaType string) (*PreUploadedMedia, error) {
	return p.uploadMedia(ctx, deviceID, mediaURL, mediaType, nil)
}

// requiredPTT is supplied only by an original audio copy/forward. Ordinary
// attachments do not acquire voice-note semantics from an extension or MIME.
func (p *DevicePool) uploadMedia(ctx context.Context, deviceID uuid.UUID, mediaURL, mediaType string, requiredPTT *bool) (*PreUploadedMedia, error) {
	release, lifecycleErr := p.acquireDeviceOperation(ctx, uuid.Nil, deviceID)
	if lifecycleErr != nil {
		return nil, lifecycleErr
	}
	defer release()
	p.mu.RLock()
	instance, exists := p.devices[deviceID]
	p.mu.RUnlock()

	if !exists || instance.Client == nil {
		return nil, fmt.Errorf("device not connected: %s", deviceID)
	}

	data, mimetype, err := p.loadMediaForUpload(ctx, instance.AccountID, mediaURL)
	if err != nil {
		return nil, fmt.Errorf("failed to load media: %w", err)
	}
	originalMimetype := mimetype
	file, mcpFile := domain.MCPChatFileFromContext(ctx)
	if mcpFile {
		// Bind the inventoried source. A GIF will subsequently be converted to
		// the MP4 rendition required by WhatsApp, which has a different digest.
		digest := sha256.Sum256(data)
		if !bytes.Equal(file.ContentSHA256, digest[:]) {
			return nil, ErrMCPDestinationUnverified
		}
	}
	var audio *preparedAudio
	if mediaType == domain.MessageTypeAudio {
		audio, err = prepareAudioForUpload(ctx, data)
		if err != nil {
			return nil, err
		}
		if requiredPTT != nil && *requiredPTT && !audio.VoiceCompatible {
			return nil, audioPreparationError("audio_voice_codec_unsupported", "Esta nota de voz no tiene un formato Opus compatible. Elige enviar una copia como archivo adjunto.")
		}
		mimetype, originalMimetype = audio.Mimetype, audio.Mimetype
	}
	stickerAnimated, stickerKnown := false, false
	if mediaType == domain.MessageTypeSticker {
		stickerAnimated, err = stickerWebPAnimation(data)
		if err != nil {
			return nil, err
		}
		stickerKnown = true
	}
	if mediaType == domain.MessageTypeGIF {
		if isGIF(data) {
			data, err = convertGIFToWhatsAppVideo(ctx, data)
			if err != nil {
				return nil, err
			}
			mimetype = "video/mp4"
		} else if !strings.EqualFold(mimetype, "video/mp4") {
			return nil, fmt.Errorf("el GIF almacenado no tiene un formato compatible")
		}
	}

	// Determine the correct WhatsApp media type for upload
	var waMediaType whatsmeow.MediaType
	switch mediaType {
	case domain.MessageTypeImage:
		waMediaType = whatsmeow.MediaImage
	case domain.MessageTypeVideo, domain.MessageTypeGIF:
		waMediaType = whatsmeow.MediaVideo
	case domain.MessageTypeAudio:
		waMediaType = whatsmeow.MediaAudio
	case domain.MessageTypeDocument:
		waMediaType = whatsmeow.MediaDocument
	case domain.MessageTypeSticker:
		waMediaType = whatsmeow.MediaImage
	default:
		return nil, fmt.Errorf("unsupported media type: %s", mediaType)
	}

	// Upload to WhatsApp with retry for transient network errors
	if mcpFile {
		actor, ok := domain.MessageSendContextFrom(ctx)
		if !ok || actor.AccountID != instance.AccountID || actor.Sender.Origin != "mcp" || instance.Client.Store == nil ||
			file.AssetID == uuid.Nil || file.MediaURL != mediaURL || file.MediaType != mediaType ||
			actor.DeviceSessionFingerprint == "" || deviceSessionFingerprint(instance.Client.Store) != actor.DeviceSessionFingerprint ||
			p.requirePeerIdentitySession(instance, actor.DeviceSessionFingerprint) != nil || file.BeforeUpload == nil {
			return nil, ErrMCPDestinationUnverified
		}
	} else {
		log.Printf("[UploadMedia] Uploading %s (%d bytes)", mediaType, len(data))
	}
	var uploaded whatsmeow.UploadResponse
	var uploadErr error
	for attempt := 0; attempt < 5; attempt++ {
		if mcpFile {
			if err := file.BeforeUpload(ctx); err != nil {
				return nil, err
			}
		} else if err := p.validateManualHandoff(ctx, instance); err != nil {
			return nil, err
		}
		uploaded, uploadErr = instance.Client.Upload(ctx, data, waMediaType)
		if uploadErr == nil || mcpFile {
			break
		}
		errStr := uploadErr.Error()
		isTransient := strings.Contains(errStr, "connection reset by peer") ||
			strings.Contains(errStr, "EOF") ||
			strings.Contains(errStr, "timeout") ||
			strings.Contains(errStr, "connection refused") ||
			strings.Contains(errStr, "broken pipe")
		if !isTransient || attempt == 4 {
			break
		}
		backoff := time.Duration(250<<attempt) * time.Millisecond
		log.Printf("[UploadMedia] Upload attempt %d failed (retrying in %v): %v", attempt+1, backoff, uploadErr)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(backoff):
		}
		if err := p.validateManualHandoff(ctx, instance); err != nil {
			return nil, err
		}
		if _, err := instance.Client.DangerousInternals().RefreshMediaConn(ctx, true); err != nil {
			log.Printf("[UploadMedia] Failed to refresh media connection: %v", err)
		} else {
			log.Printf("[UploadMedia] Refreshed media connection for retry %d", attempt+2)
		}
	}
	if uploadErr != nil {
		return nil, fmt.Errorf("failed to upload to WhatsApp: %w", uploadErr)
	}

	if !mcpFile {
		log.Printf("[UploadMedia] Upload complete: %s (%d bytes)", mediaType, len(data))
	}
	return &PreUploadedMedia{
		URL:              uploaded.URL,
		DirectPath:       uploaded.DirectPath,
		MediaKey:         uploaded.MediaKey,
		FileEncSHA256:    uploaded.FileEncSHA256,
		FileSHA256:       uploaded.FileSHA256,
		FileLength:       uint64(len(data)),
		Mimetype:         mimetype,
		MediaType:        mediaType,
		OriginalURL:      mediaURL,
		OriginalMimetype: originalMimetype,
		StickerAnimated:  stickerAnimated, StickerAnimationKnown: stickerKnown,
		Audio: audio,
	}, nil
}

type outboundMediaQuote struct {
	messageID string
	body      string
	sender    string
	isFromMe  bool
}

// SendPreUploadedMediaMessage sends a pre-uploaded media to a recipient, without re-downloading/re-uploading.
// Used by campaign worker to send the same media to many recipients efficiently.
func (p *DevicePool) SendPreUploadedMediaMessage(ctx context.Context, deviceID uuid.UUID, to, caption string, media *PreUploadedMedia) (*domain.Message, error) {
	return p.sendPreUploadedMediaMessage(ctx, deviceID, to, caption, media, nil)
}

// SendPreUploadedMediaReplyMessage preserves WhatsApp's native reply context
// for images, videos, audio, documents and stickers.
func (p *DevicePool) SendPreUploadedMediaReplyMessage(ctx context.Context, deviceID uuid.UUID, to, caption string, media *PreUploadedMedia, quotedID, quotedBody, quotedSender string, quotedIsFromMe bool) (*domain.Message, error) {
	return p.sendPreUploadedMediaMessage(ctx, deviceID, to, caption, media, &outboundMediaQuote{
		messageID: quotedID,
		body:      quotedBody,
		sender:    quotedSender,
		isFromMe:  quotedIsFromMe,
	})
}

func (p *DevicePool) sendPreUploadedMediaMessage(ctx context.Context, deviceID uuid.UUID, to, caption string, media *PreUploadedMedia, quote *outboundMediaQuote) (*domain.Message, error) {
	if media == nil {
		return nil, fmt.Errorf("el archivo no está disponible")
	}
	if err := ValidateAudioCaption(media.MediaType, caption); err != nil {
		return nil, err
	}
	ctx, release, lifecycleErr := p.retainDeviceOperation(ctx, uuid.Nil, deviceID)
	if lifecycleErr != nil {
		return nil, lifecycleErr
	}
	defer release()
	p.mu.RLock()
	instance, exists := p.devices[deviceID]
	p.mu.RUnlock()

	if !exists || instance.Client == nil {
		return nil, fmt.Errorf("device not connected: %s", deviceID)
	}

	// Parse recipient JID
	var jid types.JID
	if strings.Contains(to, "@") {
		var err error
		jid, err = types.ParseJID(to)
		if err != nil {
			return nil, fmt.Errorf("invalid JID: %s", to)
		}
	} else {
		jid = types.NewJID(to, types.DefaultUserServer)
	}

	// Build one payload kind; audio attachments keep explicit PTT=false.
	documentFilename := mediaDisplayFilename(media.OriginalFilename, media.OriginalURL)
	msg, err := buildOutboundMediaMessage(caption, media)
	if err != nil {
		return nil, err
	}
	if quote != nil {
		quotedParticipant := (*string)(nil)
		if strings.TrimSpace(quote.sender) != "" {
			quotedParticipant = proto.String(quote.sender)
		}
		contextInfo := &waE2E.ContextInfo{
			StanzaID:      proto.String(quote.messageID),
			Participant:   quotedParticipant,
			QuotedMessage: &waE2E.Message{Conversation: proto.String(quote.body)},
		}
		switch {
		case msg.ImageMessage != nil:
			msg.ImageMessage.ContextInfo = contextInfo
		case msg.VideoMessage != nil:
			msg.VideoMessage.ContextInfo = contextInfo
		case msg.AudioMessage != nil:
			msg.AudioMessage.ContextInfo = contextInfo
		case msg.DocumentMessage != nil:
			msg.DocumentMessage.ContextInfo = contextInfo
		case msg.StickerMessage != nil:
			msg.StickerMessage.ContextInfo = contextInfo
		}
	}

	// Send message
	sendResp, _, err := p.sendMessageWithLIDFallback(ctx, instance, jid, msg, "SendPreUploadedMedia")
	if err != nil {
		return nil, fmt.Errorf("failed to send message: %w", err)
	}

	chat, err := p.outgoingMessageChat(ctx, instance, jid)
	if err != nil {
		return nil, domain.ErrSendOutcomePending
	}

	// Create message record
	proxyMediaURL := p.publicToProxyURL(media.OriginalURL)
	size := int64(media.FileLength)
	message := &domain.Message{
		AccountID:        instance.AccountID,
		DeviceID:         &instance.ID,
		ChatID:           chat.ID,
		MessageID:        sendResp.ID,
		FromJID:          strPtr(instance.JID),
		FromName:         strPtr("Me"),
		Body:             strPtr(caption),
		MessageType:      strPtr(media.MediaType),
		MediaURL:         strPtr(proxyMediaURL),
		MediaMimetype:    strPtr(media.OriginalMimetype),
		MediaSize:        &size,
		IsFromMe:         true,
		Forwarding:       originalForwarding(),
		ForwardingSource: "clarin",
		Status:           strPtr("sent"),
		Timestamp:        sendResp.Timestamp,
	}
	if media.MediaType == domain.MessageTypeDocument {
		message.MediaFilename = strPtr(documentFilename)
	}
	if file, ok := domain.MCPChatFileFromContext(ctx); ok && file.AssetID != uuid.Nil && file.MediaURL == media.OriginalURL {
		message.MediaAssetID = &file.AssetID
	}
	if quote != nil {
		message.QuotedMessageID = strPtr(quote.messageID)
		message.QuotedBody = strPtr(quote.body)
		message.QuotedSender = strPtr(quote.sender)
		message.QuotedIsFromMe = boolPtr(quote.isFromMe)
	}

	if media.MediaType == domain.MessageTypeAudio {
		message.AudioPTT = proto.Bool(false)
		message.MediaMimetype = proto.String(media.Audio.Mimetype)
	}

	if err := p.repos.Message.Create(ctx, message); err != nil {
		return nil, domain.ErrSendOutcomePending
	}
	confirmManualSend(ctx, message)
	p.invalidateChatCaches(instance.AccountID, chat.ID)

	lastMsg := caption
	if lastMsg == "" {
		lastMsg = fmt.Sprintf("[%s]", media.MediaType)
	}
	_ = p.repos.Chat.UpdateLastMessage(ctx, instance.AccountID, chat.ID, lastMsg, sendResp.Timestamp, false)

	p.hub.BroadcastToAccountWithPermission(instance.AccountID, domain.PermChats, ws.EventMessageSent, map[string]interface{}{
		"chat_id": chat.ID.String(),
		"message": message,
	})

	if _, mcpFile := domain.MCPChatFileFromContext(ctx); !mcpFile {
		log.Printf("[SendPreUploadedMedia] %s -> %s: [%s]", instance.JID, jid.String(), media.MediaType)
	}
	return message, nil
}

// SendMediaMessage sends a media message (downloads, uploads, and sends in one call).
// For bulk sends, prefer UploadMedia + SendPreUploadedMediaMessage to avoid redundant uploads.
func (p *DevicePool) SendMediaMessage(ctx context.Context, deviceID uuid.UUID, to, caption, mediaURL, mediaType string) (*domain.Message, error) {
	return p.SendMediaMessageWithFilename(ctx, deviceID, to, caption, mediaURL, mediaType, "")
}

// SendMediaMessageWithFilename preserves the user-visible filename even though
// Clarin stores uploads under content-addressed object keys.
func (p *DevicePool) SendMediaMessageWithFilename(ctx context.Context, deviceID uuid.UUID, to, caption, mediaURL, mediaType, mediaFilename string) (*domain.Message, error) {
	return prepareAndSendMedia(mediaType, caption, mediaFilename, mediaURL,
		func() (*PreUploadedMedia, error) { return p.UploadMedia(ctx, deviceID, mediaURL, mediaType) },
		func(media *PreUploadedMedia) (*domain.Message, error) {
			return p.SendPreUploadedMediaMessage(ctx, deviceID, to, caption, media)
		},
	)
}

// SendMediaReplyMessageWithFilename downloads/uploads the media once and then
// sends it with an authoritative WhatsApp reply context.
func (p *DevicePool) SendMediaReplyMessageWithFilename(ctx context.Context, deviceID uuid.UUID, to, caption, mediaURL, mediaType, mediaFilename, quotedID, quotedBody, quotedSender string, quotedIsFromMe bool) (*domain.Message, error) {
	return prepareAndSendMedia(mediaType, caption, mediaFilename, mediaURL,
		func() (*PreUploadedMedia, error) { return p.UploadMedia(ctx, deviceID, mediaURL, mediaType) },
		func(media *PreUploadedMedia) (*domain.Message, error) {
			return p.SendPreUploadedMediaReplyMessage(ctx, deviceID, to, caption, media, quotedID, quotedBody, quotedSender, quotedIsFromMe)
		},
	)
}

// SendContactMessage sends a contact vCard message
func (p *DevicePool) SendContactMessage(ctx context.Context, deviceID uuid.UUID, to, contactName, contactPhone string) (*domain.Message, error) {
	ctx, release, lifecycleErr := p.retainDeviceOperation(ctx, uuid.Nil, deviceID)
	if lifecycleErr != nil {
		return nil, lifecycleErr
	}
	defer release()
	p.mu.RLock()
	instance, exists := p.devices[deviceID]
	p.mu.RUnlock()

	if !exists || instance.Client == nil {
		return nil, fmt.Errorf("device not connected: %s", deviceID)
	}

	// Parse recipient JID
	var jid types.JID
	if strings.Contains(to, "@") {
		var err error
		jid, err = types.ParseJID(to)
		if err != nil {
			return nil, fmt.Errorf("invalid JID: %s", to)
		}
	} else {
		jid = types.NewJID(to, types.DefaultUserServer)
	}

	// Build vCard
	// Clean phone number - ensure it has country code prefix
	phone := strings.ReplaceAll(contactPhone, " ", "")
	phone = strings.ReplaceAll(phone, "-", "")
	phone = strings.ReplaceAll(phone, "+", "")
	if len(phone) == 9 && strings.HasPrefix(phone, "9") {
		phone = "51" + phone
	}
	if !strings.HasPrefix(phone, "+") {
		phone = "+" + phone
	}

	vcard := fmt.Sprintf("BEGIN:VCARD\nVERSION:3.0\nFN:%s\nTEL;type=CELL;type=VOICE;waid=%s:%s\nEND:VCARD",
		contactName,
		strings.TrimPrefix(phone, "+"),
		phone,
	)

	msg := &waE2E.Message{
		ContactMessage: &waE2E.ContactMessage{
			DisplayName: proto.String(contactName),
			Vcard:       proto.String(vcard),
		},
	}

	sendResp, _, err := p.sendMessageWithLIDFallback(ctx, instance, jid, msg, "SendContactMessage")
	if err != nil {
		return nil, fmt.Errorf("failed to send contact message: %w", err)
	}

	chat, err := p.outgoingMessageChat(ctx, instance, jid)
	if err != nil {
		return nil, domain.ErrSendOutcomePending
	}

	// Create message record
	dbMsg := &domain.Message{
		AccountID:        instance.AccountID,
		DeviceID:         &instance.ID,
		ChatID:           chat.ID,
		MessageID:        sendResp.ID,
		FromJID:          strPtr(instance.Client.Store.ID.ToNonAD().String()),
		Body:             strPtr(contactName),
		MessageType:      strPtr(domain.MessageTypeContact),
		IsFromMe:         true,
		Forwarding:       originalForwarding(),
		ForwardingSource: "clarin",
		Status:           strPtr("sent"),
		Timestamp:        sendResp.Timestamp,
		ContactName:      strPtr(contactName),
		ContactPhone:     strPtr(strings.TrimPrefix(phone, "+")),
		ContactVCard:     strPtr(vcard),
	}

	if err := p.repos.Message.Create(ctx, dbMsg); err != nil {
		return nil, domain.ErrSendOutcomePending
	}
	confirmManualSend(ctx, dbMsg)
	p.invalidateChatCaches(instance.AccountID, chat.ID)

	// Broadcast via WebSocket
	if p.hub != nil {
		p.hub.BroadcastToAccountWithPermission(instance.AccountID, domain.PermChats, "new_message", map[string]interface{}{
			"chat_id": chat.ID.String(),
			"message": dbMsg,
		})
	}

	return dbMsg, nil
}

// GetDevice returns a device instance by ID
func (p *DevicePool) GetDevice(deviceID uuid.UUID) *DeviceInstance {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.devices[deviceID]
}

// DeviceConnectionState returns one atomic snapshot. A persisted QR is never
// a fallback: only the current live pairing can provide a usable code.
func (p *DevicePool) DeviceConnectionState(accountID, deviceID uuid.UUID) (string, *string) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	instance := p.devices[deviceID]
	if instance == nil || instance.AccountID != accountID {
		return domain.DeviceStatusDisconnected, nil
	}
	instance.mu.RLock()
	defer instance.mu.RUnlock()
	if instance.Status == domain.DeviceStatusConnecting && instance.stopPairing != nil && instance.QRCode != "" {
		code := instance.QRCode
		return instance.Status, &code
	}
	return instance.Status, nil
}

// DisconnectDevice disconnects a device
func (p *DevicePool) DisconnectDevice(ctx context.Context, deviceID uuid.UUID) error {
	ctx, cancel := context.WithTimeout(ctx, DeviceAdmissionTimeout)
	defer cancel()
	release, err := p.beginDeviceChange(ctx, uuid.Nil, deviceID)
	if err != nil {
		return err
	}
	defer release()
	if err = p.repos.Device.Active(ctx, uuid.Nil, deviceID); err != nil {
		return err
	}
	instance := p.GetDevice(deviceID)
	if instance == nil || instance.isRetired() {
		return nil
	}
	// Persist first. Disconnect is a local stop, never a remote logout.
	if err = p.repos.Device.UpdateStatus(ctx, instance.AccountID, deviceID, domain.DeviceStatusDisconnected); err != nil {
		return err
	}
	p.retireConnection(instance)
	go instance.Client.Disconnect()
	p.hub.TryBroadcast(&ws.Message{AccountID: instance.AccountID.String(), Event: ws.EventDeviceStatus, Data: map[string]any{"device_id": deviceID.String(), "status": domain.DeviceStatusDisconnected, "qr_code": ""}})
	return nil
}

// ResetDevice forces a device re-pair by logging out from WhatsApp and clearing the session.
// After reset, the device must be reconnected (which will generate a new QR code for pairing).
// This is needed when DeviceProps change (e.g. enabling OnDemandReady, RequireFullSync)
// since those are only sent during the initial pairing handshake.
func (p *DevicePool) ResetDevice(ctx context.Context, deviceID uuid.UUID) error {
	ctx, cancel := context.WithTimeout(ctx, DeviceAdmissionTimeout)
	defer cancel()
	release, err := p.beginDeviceChange(ctx, uuid.Nil, deviceID)
	if err != nil {
		return err
	}
	defer release()
	if err = p.repos.Device.Active(ctx, uuid.Nil, deviceID); err != nil {
		return err
	}
	ctx = context.WithValue(ctx, deviceLifecycleContextKey{}, deviceID)
	p.mu.Lock()
	instance, exists := p.devices[deviceID]
	p.mu.Unlock()

	if exists && instance.Client != nil {
		if err := p.logoutAndDeleteClientStore(ctx, instance.Client, fmt.Sprintf("device %s reset", deviceID)); err != nil {
			return err
		}

		// Remove from pool
		p.retireConnection(instance)
		p.mu.Lock()
		delete(p.devices, deviceID)
		p.mu.Unlock()
		instance.mu.Lock()
		instance.clearPairingLocked()
		instance.mu.Unlock()
	}

	// Clear JID in database so next connect generates QR
	device, err := p.repos.Device.GetByID(ctx, deviceID)
	if err != nil {
		return err
	}
	if err = p.repos.Chat.EndWhatsAppOwnerEpoch(ctx, device.AccountID, deviceID); err != nil {
		return err
	}
	if err = p.repos.Device.UpdateJID(ctx, deviceID, "", ""); err != nil {
		return err
	}
	if err = p.repos.Device.UpdateStatus(ctx, device.AccountID, deviceID, domain.DeviceStatusDisconnected); err != nil {
		return err
	}

	log.Printf("[DevicePool] Device %s reset — needs re-pairing via QR code", deviceID)
	return nil
}

func (p *DevicePool) logoutAndDeleteClientStore(ctx context.Context, client *whatsmeow.Client, label string) error {
	if client == nil {
		return nil
	}
	if client.Store == nil || client.Store.ID == nil {
		client.Disconnect()
		return nil
	}
	if err := client.Logout(context.WithValue(ctx, resetLogoutKey{}, client.Store)); err != nil {
		client.Disconnect()
		return err
	}
	log.Printf("[DevicePool] Session cleanup completed for %s", label)
	return nil
}

// Shutdown closes all connections gracefully
func (p *DevicePool) Shutdown() {
	p.mu.Lock()
	p.shuttingDown = true
	cancelDeletion := p.deletionCancel
	pendingLogouts := p.logoutClients
	p.logoutClients = nil
	p.mu.Unlock()
	for _, client := range pendingLogouts {
		client.Disconnect()
	}
	if cancelDeletion != nil {
		cancelDeletion()
	}
	p.deletionWG.Wait()
	p.mu.Lock()
	defer p.mu.Unlock()

	for id, instance := range p.devices {
		p.cancelSessionWork(instance)
		// Stop reconnect supervisor
		instance.mu.Lock()
		instance.clearPairingLocked()
		if instance.reconnecting && instance.stopReconnect != nil {
			close(instance.stopReconnect)
			instance.stopReconnect = nil
			instance.reconnecting = false
		}
		instance.mu.Unlock()

		if instance.Client != nil {
			instance.Client.Disconnect()
		}
		log.Printf("[DevicePool] Disconnected device %s", id)
	}
}

// GetConnectedCount returns the number of connected devices
func (p *DevicePool) GetConnectedCount() int {
	p.mu.RLock()
	defer p.mu.RUnlock()

	count := 0
	for _, instance := range p.devices {
		if instance.authenticated() {
			count++
		}
	}
	return count
}

// IsDeviceConnected checks if a specific device is connected
func (p *DevicePool) IsDeviceConnected(deviceID uuid.UUID) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()

	instance, exists := p.devices[deviceID]
	return exists && instance.authenticated()
}

// GetFirstConnectedDeviceForAccount returns the ID of the first connected device for a given account
func (p *DevicePool) GetFirstConnectedDeviceForAccount(accountID uuid.UUID) (uuid.UUID, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	for _, instance := range p.devices {
		if instance.AccountID == accountID && instance.authenticated() {
			return instance.ID, nil
		}
	}
	return uuid.Nil, fmt.Errorf("no connected device found for account %s", accountID)
}

// GetTotalCount returns the total number of devices in the pool
func (p *DevicePool) GetTotalCount() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return len(p.devices)
}

// GetStartTime returns when the pool was started
func (p *DevicePool) GetStartTime() time.Time {
	return p.startTime
}

// GetHealthSummary returns health metrics for all devices
func (p *DevicePool) GetHealthSummary() []DeviceHealthSummary {
	p.mu.RLock()
	defer p.mu.RUnlock()

	summaries := make([]DeviceHealthSummary, 0, len(p.devices))
	for _, instance := range p.devices {
		instance.mu.RLock()
		connected := instance.authenticated()
		s := DeviceHealthSummary{
			ID:        instance.ID,
			JID:       instance.JID,
			Status:    instance.Status,
			Connected: connected,
			Metrics:   instance.Metrics,
		}
		instance.mu.RUnlock()
		summaries = append(summaries, s)
	}
	return summaries
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

// extractPhoneFromVCard extracts the first phone number from a vCard string
func extractPhoneFromVCard(vcard string) string {
	for _, line := range strings.Split(vcard, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToUpper(line), "TEL") {
			// TEL;type=CELL:+51993738489 or TEL:+51993738489
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				phone := strings.TrimSpace(parts[1])
				// Remove common formatting characters
				phone = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "", "+", "").Replace(phone)
				return phone
			}
		}
	}
	return ""
}
