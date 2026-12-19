package ws

import (
	"encoding/json"
	"log"
	"sync"
	"time"

	"github.com/gofiber/websocket/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

const (
	// Time allowed to write a message to the peer
	writeWait = 10 * time.Second

	// Time allowed to read the next pong message from the peer
	pongWait = 60 * time.Second

	// Send pings to peer with this interval (must be < pongWait)
	pingInterval = 30 * time.Second

	// Maximum WebSocket connections allowed per account
	// Prevents memory/goroutine exhaustion from too many open tabs
	maxConnectionsPerAccount = 20
)

// Event types for WebSocket communication
const (
	EventNewMessage                 = "new_message"
	EventMessageSent                = "message_sent"
	EventMessageSendAck             = "message_send_ack"
	EventMessageStatus              = "message_status"
	EventDeviceStatus               = "device_status"
	EventQRCode                     = "qr_code"
	EventChatUpdate                 = "chat_update"
	EventChatIdentityReconciled     = "chat_identity_reconciled"
	EventPresence                   = "presence"
	EventTyping                     = "typing"
	EventLeadUpdate                 = "lead_update"
	EventNotification               = "notification"
	EventMessageReaction            = "message_reaction"
	EventPollUpdate                 = "poll_update"
	EventInteractionUpdate          = "interaction_update"
	EventMessageRevoked             = "message_revoked"
	EventMessageEdited              = "message_edited"
	EventMessageUpdated             = "message_updated"
	EventEventParticipantUpdate     = "event_participant_update"
	EventHistorySyncComplete        = "history_sync_complete"
	EventLogbookUpdate              = "logbook_update"
	EventDynamicRegistration        = "dynamic_registration"
	EventContactUpdate              = "contact_update"
	EventVersionUpdate              = "version_update"
	EventTaskUpdate                 = "task_update"
	EventTaskReminder               = "task_reminder"
	EventTaskOverdue                = "task_overdue"
	EventTaskMention                = "task_mention"
	EventWorkEventUpdate            = "work_event_update"
	EventWorkEventInvitation        = "work_event_invitation"
	EventWorkEventRSVP              = "work_event_rsvp"
	EventWorkEventReminder          = "work_event_reminder"
	EventCustomFieldDefUpdate       = "custom_field_def_update"
	EventWhatsAppStatus             = "whatsapp_status"
	EventWhatsAppIdentityUpdated    = "whatsapp_identity_updated"
	EventWhatsAppCRMIdentityUpdated = "whatsapp_crm_identity_updated"
	EventQuickReplyUpdate           = "quick_reply_update"
)

// Message represents a WebSocket message
type Message struct {
	Event                  string      `json:"event"`
	AccountID              string      `json:"account_id,omitempty"`
	DeviceID               string      `json:"device_id,omitempty"`
	Data                   interface{} `json:"data"`
	RequiredPermission     string      `json:"-"`
	RequiredAnyPermissions []string    `json:"-"`
	TargetUserIDs          []uuid.UUID `json:"-"`
}

// Client represents a connected WebSocket client
type Client struct {
	ID           string
	AccountID    uuid.UUID
	UserID       uuid.UUID
	Conn         *websocket.Conn
	Send         chan []byte
	Hub          *Hub
	Permissions  map[string]bool
	sessionGuard *sessionGuard
}

// GuardSession binds this socket to the issuing session. The callback checks
// current server authority without reporting activity.
func (c *Client) GuardSession(deadline time.Time, validate func() (time.Time, int)) {
	c.sessionGuard = newSessionGuard(deadline, validate)
}

// AuthorityEpoch is the local registration barrier for long-lived account
// sockets. User revocations advance only User so the originating instance can
// disconnect the affected principal exactly. Cross-instance, account-scoped
// control signals advance Account because they intentionally carry no user
// identifiers.
type AuthorityEpoch struct {
	Account uint64
	User    uint64
}

func (c *Client) HasPermission(permission string) bool {
	if c == nil || permission == "" {
		return permission == ""
	}
	return c.Permissions[domain.PermAll] || c.Permissions[permission]
}

func clientCanReceive(client *Client, msg *Message) bool {
	if client == nil || msg == nil {
		return false
	}
	required := msg.RequiredPermission
	// Receipt IDs identify one user's pending send. Never broadcast an
	// accidentally unscoped receipt, even to an account administrator.
	if msg.Event == EventMessageSendAck {
		if msg.AccountID != client.AccountID.String() || len(msg.TargetUserIDs) != 1 || msg.TargetUserIDs[0] == uuid.Nil {
			return false
		}
		required = domain.PermChats
	}
	// WhatsApp status payloads contain message text/caption and are always part
	// of Chats, even if a future emitter forgets to annotate the event.
	if msg.Event == EventWhatsAppStatus {
		required = domain.PermChats
	}
	if !client.HasPermission(required) {
		return false
	}
	anyPermissions := msg.RequiredAnyPermissions
	if msg.Event == EventWhatsAppIdentityUpdated || msg.Event == EventWhatsAppCRMIdentityUpdated {
		anyPermissions = []string{domain.PermChats, domain.PermReports}
	}
	if len(anyPermissions) > 0 {
		allowed := false
		for _, permission := range anyPermissions {
			if permission != "" && client.HasPermission(permission) {
				allowed = true
				break
			}
		}
		if !allowed {
			return false
		}
	}
	if len(msg.TargetUserIDs) > 0 {
		for _, userID := range msg.TargetUserIDs {
			if client.UserID == userID {
				return true
			}
		}
		return false
	}
	return true
}

// Hub maintains the set of active clients and broadcasts messages
type Hub struct {
	// Registered clients
	clients map[*Client]bool

	// Clients indexed by account ID for targeted broadcasts
	accountClients map[uuid.UUID]map[*Client]bool

	// Monotonic, process-local authority barriers. They close the gap between
	// validating a session and registering the upgraded socket.
	accountAuthorityGenerations map[uuid.UUID]uint64
	userAuthorityGenerations    map[uuid.UUID]uint64

	// Inbound messages from clients
	broadcast chan *Message

	// Unregister requests from clients
	unregister chan *Client

	// Mutex for thread-safe operations
	mu sync.RWMutex
}

// NewHub creates a new Hub instance
func NewHub() *Hub {
	return &Hub{
		clients:                     make(map[*Client]bool),
		accountClients:              make(map[uuid.UUID]map[*Client]bool),
		accountAuthorityGenerations: make(map[uuid.UUID]uint64),
		userAuthorityGenerations:    make(map[uuid.UUID]uint64),
		broadcast:                   make(chan *Message, 256),
		unregister:                  make(chan *Client),
	}
}

// Run starts the hub's main loop
func (h *Hub) Run() {
	for {
		select {
		case client := <-h.unregister:
			h.mu.Lock()
			h.removeClientLocked(client)
			h.mu.Unlock()
			log.Printf("[WS Hub] Client unregistered: %s", client.ID)

		case message := <-h.broadcast:
			h.broadcastMessage(message)
		}
	}
}

func (h *Hub) registerClientLocked(client *Client) {
	if client == nil {
		return
	}
	if _, ok := h.accountClients[client.AccountID]; !ok {
		h.accountClients[client.AccountID] = make(map[*Client]bool)
	}
	// Enforce connection limit per account — evict oldest if at capacity.
	for len(h.accountClients[client.AccountID]) >= maxConnectionsPerAccount {
		for old := range h.accountClients[client.AccountID] {
			h.removeClientLocked(old)
			log.Printf("[WS Hub] Evicted client %s (account %s): connection limit %d reached", old.ID, client.AccountID, maxConnectionsPerAccount)
			break
		}
	}
	h.clients[client] = true
	h.accountClients[client.AccountID][client] = true
}

func (h *Hub) removeClientLocked(client *Client) {
	if client == nil || !h.clients[client] {
		return
	}
	delete(h.clients, client)
	if accountClients, ok := h.accountClients[client.AccountID]; ok {
		delete(accountClients, client)
		if len(accountClients) == 0 {
			delete(h.accountClients, client.AccountID)
		}
	}
	close(client.Send)
}

// broadcastMessage sends a message to relevant clients
func (h *Hub) broadcastMessage(msg *Message) {
	data, err := json.Marshal(msg)
	if err != nil {
		log.Printf("[WS Hub] Error marshaling message: %v", err)
		return
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	// If AccountID is specified, only send to that account's clients
	if msg.AccountID != "" {
		accountID, err := uuid.Parse(msg.AccountID)
		if err == nil {
			if clients, ok := h.accountClients[accountID]; ok {
				for client := range clients {
					if !clientCanReceive(client, msg) {
						continue
					}
					select {
					case client.Send <- data:
					default:
						// Client buffer full, remove it
						go func(c *Client) {
							h.unregister <- c
						}(client)
					}
				}
			}
		}
		return
	}

	// Broadcast to all clients
	for client := range h.clients {
		if !clientCanReceive(client, msg) {
			continue
		}
		select {
		case client.Send <- data:
		default:
			go func(c *Client) {
				h.unregister <- c
			}(client)
		}
	}
}

// AuthorityEpoch snapshots the process-local account and user barriers. The
// caller must take this snapshot before its final canonical authority read.
func (h *Hub) AuthorityEpoch(accountID, userID uuid.UUID) AuthorityEpoch {
	if h == nil {
		return AuthorityEpoch{}
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return AuthorityEpoch{
		Account: h.accountAuthorityGenerations[accountID],
		User:    h.userAuthorityGenerations[userID],
	}
}

// RegisterAtAuthorityEpoch atomically rejects an upgraded connection when an
// account or user authority signal raced its canonical session validation.
func (h *Hub) RegisterAtAuthorityEpoch(client *Client, expected AuthorityEpoch) bool {
	if h == nil || client == nil || client.AccountID == uuid.Nil || client.UserID == uuid.Nil {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.accountAuthorityGenerations[client.AccountID] != expected.Account ||
		h.userAuthorityGenerations[client.UserID] != expected.User {
		return false
	}
	h.registerClientLocked(client)
	return true
}

// Unregister removes a client from the hub
func (h *Hub) Unregister(client *Client) {
	h.unregister <- client
}

// DisconnectUsers immediately removes every live socket for the selected
// users, across all accounts. Authority mutations invalidate all of a user's
// sessions, so retaining a socket with its old account and permission snapshot
// would otherwise keep delivering tenant events until the browser reconnects.
func (h *Hub) DisconnectUsers(userIDs []uuid.UUID) {
	if h == nil || len(userIDs) == 0 {
		return
	}
	targets := make(map[uuid.UUID]struct{}, len(userIDs))
	for _, userID := range userIDs {
		if userID != uuid.Nil {
			targets[userID] = struct{}{}
		}
	}
	if len(targets) == 0 {
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	for userID := range targets {
		h.userAuthorityGenerations[userID]++
	}
	for client := range h.clients {
		if _, disconnect := targets[client.UserID]; !disconnect {
			continue
		}
		h.removeClientLocked(client)
	}
}

// DisconnectAccountForAuthority advances the tenant-wide registration barrier
// and removes every local account socket. It is used for account-wide changes
// and for payload-free authority signals received from another instance.
func (h *Hub) DisconnectAccountForAuthority(accountID uuid.UUID) {
	if h == nil || accountID == uuid.Nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.accountAuthorityGenerations[accountID]++
	clients := h.accountClients[accountID]
	for client := range clients {
		h.removeClientLocked(client)
	}
}

// Broadcast sends a message to all clients or specific account clients
func (h *Hub) Broadcast(msg *Message) {
	h.broadcast <- msg
}

// TryBroadcast queues a hint backed by a canonical HTTP snapshot. A slow
// socket hub must never keep a committed device operation waiting.
func (h *Hub) TryBroadcast(message *Message) bool {
	select {
	case h.broadcast <- message:
		return true
	default:
		return false
	}
}

// BroadcastToAccount sends a message to all clients of a specific account
func (h *Hub) BroadcastToAccount(accountID uuid.UUID, event string, data interface{}) {
	h.broadcast <- &Message{
		Event:     event,
		AccountID: accountID.String(),
		Data:      data,
	}
}

// BroadcastToAccountWithPermission sends sensitive module payloads only to
// sockets whose effective account role includes the required permission.
func (h *Hub) BroadcastToAccountWithPermission(accountID uuid.UUID, permission, event string, data interface{}) {
	h.broadcast <- &Message{
		Event:              event,
		AccountID:          accountID.String(),
		Data:               data,
		RequiredPermission: permission,
	}
}

// BroadcastToAccountWithAnyPermission delivers one minimal cross-module notice.
func (h *Hub) BroadcastToAccountWithAnyPermission(accountID uuid.UUID, permissions []string, event string, data interface{}) {
	h.broadcast <- &Message{Event: event, AccountID: accountID.String(), Data: data, RequiredAnyPermissions: append([]string(nil), permissions...)}
}

// BroadcastToAccountUsersWithPermission targets only the selected users in an
// account and still enforces the module permission on each live socket.
func (h *Hub) BroadcastToAccountUsersWithPermission(accountID uuid.UUID, userIDs []uuid.UUID, permission, event string, data interface{}) {
	h.broadcast <- &Message{
		Event:              event,
		AccountID:          accountID.String(),
		Data:               data,
		RequiredPermission: permission,
		TargetUserIDs:      userIDs,
	}
}

// BroadcastToAll sends a message to all connected clients across all accounts
func (h *Hub) BroadcastToAll(event string, data interface{}) {
	h.broadcast <- &Message{
		Event: event,
		Data:  data,
	}
}

// BroadcastDeviceStatus sends device status update to account clients
func (h *Hub) BroadcastDeviceStatus(accountID, deviceID uuid.UUID, status string, qrCode string) {
	h.BroadcastToAccount(accountID, EventDeviceStatus, map[string]interface{}{
		"device_id": deviceID.String(),
		"status":    status,
		"qr_code":   qrCode,
	})
}

// BroadcastNewMessage sends new message notification to account clients
func (h *Hub) BroadcastNewMessage(accountID uuid.UUID, message interface{}) {
	h.BroadcastToAccount(accountID, EventNewMessage, message)
}

// BroadcastQRCode sends QR code to account clients
func (h *Hub) BroadcastQRCode(accountID, deviceID uuid.UUID, qrCode string) {
	h.BroadcastToAccount(accountID, EventQRCode, map[string]interface{}{
		"device_id": deviceID.String(),
		"qr_code":   qrCode,
	})
}

// GetClientCount returns the total number of connected clients
func (h *Hub) GetClientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

// GetAccountClientCount returns the number of clients for a specific account
func (h *Hub) GetAccountClientCount(accountID uuid.UUID) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if clients, ok := h.accountClients[accountID]; ok {
		return len(clients)
	}
	return 0
}

// ReadPump reads messages from the WebSocket connection
func (c *Client) ReadPump() {
	defer func() {
		c.Hub.Unregister(c)
		c.Conn.Close()
	}()

	// Set read deadline — reset on every pong
	c.Conn.SetReadDeadline(time.Now().Add(pongWait))
	c.Conn.SetPongHandler(func(string) error {
		c.Conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	for {
		_, message, err := c.Conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure, websocket.CloseNoStatusReceived) {
				log.Printf("[WS Client] Read error: %v", err)
			}
			break
		}

		// Handle incoming messages from client
		var msg Message
		if err := json.Unmarshal(message, &msg); err != nil {
			log.Printf("[WS Client] Invalid message format: %v", err)
			continue
		}
		if !c.checkSession() {
			return
		}

		// Process client message (e.g., typing indicators, read receipts)
		c.handleMessage(&msg)
	}
}

// WritePump writes messages to the WebSocket connection
func (c *Client) WritePump() {
	ticker := time.NewTicker(pingInterval)
	var checkTimer *time.Timer
	var checkTime <-chan time.Time
	if c.sessionGuard != nil {
		checkTimer = time.NewTimer(c.sessionGuard.delay())
		checkTime = checkTimer.C
		defer checkTimer.Stop()
	}
	defer func() {
		ticker.Stop()
		c.Conn.Close()
	}()

	for {
		select {
		case message, ok := <-c.Send:
			c.Conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				// Hub closed the channel
				c.Conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if !c.checkSession() {
				return
			}

			if err := c.Conn.WriteMessage(websocket.TextMessage, message); err != nil {
				log.Printf("[WS Client] Write error: %v", err)
				return
			}

		case <-ticker.C:
			c.Conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.Conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				log.Printf("[WS Client] Ping error: %v", err)
				return
			}
		case <-checkTime:
			if !c.checkSession() {
				return
			}
			checkTimer.Reset(c.sessionGuard.delay())
		}
	}
}

func (c *Client) checkSession() bool {
	if c.sessionGuard == nil {
		return true
	}
	code := c.sessionGuard.check(time.Now())
	if code == 0 {
		return true
	}
	message := "session invalidated"
	if code == websocket.CloseTryAgainLater {
		message = "authorization unavailable"
	}
	_ = c.Conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, message), time.Now().Add(time.Second))
	return false
}

// handleMessage processes incoming messages from the client
func (c *Client) handleMessage(msg *Message) {
	switch msg.Event {
	case EventTyping:
		// Broadcast typing indicator to other clients
		c.Hub.BroadcastToAccount(c.AccountID, EventTyping, msg.Data)
	case "ping":
		// Respond to ping with pong
		c.Send <- []byte(`{"event":"pong"}`)
	case "subscribe_chat", "unsubscribe_chat":
		// Acknowledged — with shared WS singleton, server-side filtering
		// is not applied (one connection serves multiple UI components).
		// Client-side filtering handles chat-specific messages.
	default:
		log.Printf("[WS Client] Unknown event: %s", msg.Event)
	}
}
