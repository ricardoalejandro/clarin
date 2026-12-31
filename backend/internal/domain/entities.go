package domain

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Account represents a tenant in the multi-tenant system
type Account struct {
	ID                        uuid.UUID  `json:"id"`
	Name                      string     `json:"name"`
	Slug                      string     `json:"slug"`
	Plan                      string     `json:"plan"`
	MaxDevices                int        `json:"max_devices"`
	MaxUsersOverride          *int       `json:"max_users_override,omitempty"`
	MaxUsersEffective         int        `json:"max_users_effective,omitempty"`
	SessionIdleTimeoutMinutes int        `json:"session_idle_timeout_minutes"`
	TrustedSessionIdleMinutes int        `json:"trusted_session_idle_timeout_minutes"`
	StorageLimitBytes         int64      `json:"storage_limit_bytes"`
	IsActive                  bool       `json:"is_active"`
	KommoEnabled              bool       `json:"kommo_enabled"`
	AINuevaAcropolisEnabled   bool       `json:"ai_nueva_acropolis_enabled"`
	DefaultIncomingStageID    *uuid.UUID `json:"default_incoming_stage_id,omitempty"`
	CreatedAt                 time.Time  `json:"created_at"`
	UpdatedAt                 time.Time  `json:"updated_at"`

	// Google Contacts integration
	GoogleEmail          *string    `json:"google_email,omitempty"`
	GoogleAccessToken    *string    `json:"-"`
	GoogleRefreshToken   *string    `json:"-"`
	GoogleContactGroupID *string    `json:"google_contact_group_id,omitempty"`
	GoogleConnectedAt    *time.Time `json:"google_connected_at,omitempty"`
	GoogleSyncLimit      int        `json:"google_sync_limit"`

	// Populated on demand
	UserCount       int `json:"user_count,omitempty"`
	DeviceCount     int `json:"device_count,omitempty"`
	ChatCount       int `json:"chat_count,omitempty"`
	GoogleSyncCount int `json:"google_sync_count,omitempty"`

	// Subscription snapshot populated from subscriptions when available.
	SubscriptionStatus string     `json:"subscription_status,omitempty"`
	TrialEndsAt        *time.Time `json:"trial_ends_at,omitempty"`
	CurrentPeriodEnd   *time.Time `json:"current_period_end,omitempty"`
	GraceEndsAt        *time.Time `json:"grace_ends_at,omitempty"`
}

const (
	SubscriptionStatusTrialing   = "trialing"
	SubscriptionStatusActive     = "active"
	SubscriptionStatusPastDue    = "past_due"
	SubscriptionStatusGrace      = "grace"
	SubscriptionStatusSuspended  = "suspended"
	SubscriptionStatusCanceled   = "canceled"
	SubscriptionStatusIncomplete = "incomplete"
)

// Plan defines the commercial package available to an account.
type Plan struct {
	Code         string                     `json:"code"`
	Name         string                     `json:"name"`
	Description  string                     `json:"description"`
	TrialDays    int                        `json:"trial_days"`
	IsPublic     bool                       `json:"is_public"`
	SortOrder    int                        `json:"sort_order"`
	Entitlements map[string]json.RawMessage `json:"entitlements,omitempty"`
	CreatedAt    time.Time                  `json:"created_at"`
	UpdatedAt    time.Time                  `json:"updated_at"`
}

// PlanEntitlement stores a typed JSON value for a plan limit or feature flag.
type PlanEntitlement struct {
	PlanCode  string          `json:"plan_code"`
	Key       string          `json:"key"`
	ValueJSON json.RawMessage `json:"value_json"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// Subscription tracks the lifecycle of one account's SaaS access.
type Subscription struct {
	ID                     uuid.UUID       `json:"id"`
	AccountID              uuid.UUID       `json:"account_id"`
	PlanCode               string          `json:"plan_code"`
	Status                 string          `json:"status"`
	TrialStartedAt         *time.Time      `json:"trial_started_at,omitempty"`
	TrialEndsAt            *time.Time      `json:"trial_ends_at,omitempty"`
	CurrentPeriodStart     *time.Time      `json:"current_period_start,omitempty"`
	CurrentPeriodEnd       *time.Time      `json:"current_period_end,omitempty"`
	GraceEndsAt            *time.Time      `json:"grace_ends_at,omitempty"`
	CanceledAt             *time.Time      `json:"canceled_at,omitempty"`
	SuspendedAt            *time.Time      `json:"suspended_at,omitempty"`
	BillingProvider        string          `json:"billing_provider,omitempty"`
	ProviderCustomerID     string          `json:"provider_customer_id,omitempty"`
	ProviderSubscriptionID string          `json:"provider_subscription_id,omitempty"`
	Metadata               json.RawMessage `json:"metadata,omitempty"`
	CreatedAt              time.Time       `json:"created_at"`
	UpdatedAt              time.Time       `json:"updated_at"`
}

// SubscriptionUsage is an operational snapshot used for billing/admin screens.
type SubscriptionUsage struct {
	Users    int `json:"users"`
	Devices  int `json:"devices"`
	Contacts int `json:"contacts"`
	Leads    int `json:"leads"`
	Chats    int `json:"chats"`
}

// SubscriptionOverview combines commercial state with current account usage.
type SubscriptionOverview struct {
	Subscription *Subscription     `json:"subscription"`
	Plan         *Plan             `json:"plan"`
	Usage        SubscriptionUsage `json:"usage"`
	DaysLeft     *int              `json:"days_left,omitempty"`
	Entitlements map[string]any    `json:"entitlements,omitempty"`
	IsActive     bool              `json:"is_active"`
	IsTrial      bool              `json:"is_trial"`
	IsSuspended  bool              `json:"is_suspended"`
}

// User represents a user in the system
type User struct {
	ID               uuid.UUID `json:"id"`
	AccountID        uuid.UUID `json:"account_id"`
	Username         string    `json:"username"`
	Email            string    `json:"email"`
	PasswordHash     string    `json:"-"`
	DisplayName      string    `json:"display_name"`
	Role             string    `json:"role"` // super_admin, admin, agent
	IsAdmin          bool      `json:"is_admin"`
	IsSuperAdmin     bool      `json:"is_super_admin"`
	IsActive         bool      `json:"is_active"`
	ErosEnabled      bool      `json:"eros_enabled"`
	GroqAPIKey       string    `json:"-"`
	ErosModel        string    `json:"eros_model,omitempty"`
	ErosRole         string    `json:"eros_role,omitempty"`
	ErosInstructions string    `json:"eros_instructions,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`

	SeenProductRelease int64 `json:"-"`

	// Populated on demand
	AccountName string        `json:"account_name,omitempty"`
	Accounts    []UserAccount `json:"accounts,omitempty"`
}

// User role constants
const (
	RoleSuperAdmin = "super_admin"
	RoleAdmin      = "admin"
	RoleAgent      = "agent"
)

// Permission module constants
const (
	PermChats        = "chats"
	PermContacts     = "contacts"
	PermPrograms     = "programs"
	PermDevices      = "devices"
	PermLeads        = "leads"
	PermEvents       = "events"
	PermBroadcasts   = "broadcasts"
	PermTags         = "tags"
	PermSettings     = "settings"
	PermIntegrations = "integrations"
	PermMeta         = "meta"
	PermMetaPublish  = "meta.publish"
	PermAutomations  = "automations"
	PermBots         = "bots"
	PermSurveys      = "surveys"
	PermDynamics     = "dynamics"
	PermTasks        = "tasks"
	// PermTaskEnvironmentsCreate is an additive Clarin Work capability. It is
	// checked only after PermTasks, so granting it never opens the module by
	// itself. Account administrators always bypass the capability check.
	PermTaskEnvironmentsCreate = "tasks.environments.create"
	PermDocuments              = "documents"
	PermUtilities              = "utilities"
	PermWhiteboards            = "whiteboards"
	PermReports                = "reports"
	PermQuickRepliesManage     = "quick_replies_manage"
	PermAll                    = "*"
)

// AllPermissions contains all available permission modules in display order
var AllPermissions = []string{
	PermChats, PermContacts, PermLeads, PermPrograms,
	PermAutomations, PermBots, PermDevices, PermEvents,
	PermBroadcasts, PermSurveys, PermTasks, PermTaskEnvironmentsCreate, PermDynamics,
	PermDocuments, PermWhiteboards, PermReports, PermTags, PermUtilities, PermSettings, PermIntegrations, PermMeta, PermMetaPublish,
	PermQuickRepliesManage,
}

// Role represents a named set of module permissions
type Role struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	IsSystem    bool      `json:"is_system"`
	Permissions []string  `json:"permissions"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// UserAccount represents a user's assignment to an account (many-to-many)
type UserAccount struct {
	ID             uuid.UUID  `json:"id"`
	UserID         uuid.UUID  `json:"user_id"`
	AccountID      uuid.UUID  `json:"account_id"`
	Role           string     `json:"role"`
	RoleID         *uuid.UUID `json:"role_id,omitempty"`
	IsDefault      bool       `json:"is_default"`
	CreatedAt      time.Time  `json:"created_at"`
	LastSelectedAt *time.Time `json:"last_selected_at,omitempty"`

	// Populated on demand
	AccountName string   `json:"account_name,omitempty"`
	AccountSlug string   `json:"account_slug,omitempty"`
	RoleName    string   `json:"role_name,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
}

// Integration providers and scopes.
const (
	IntegrationProviderKommo     = "kommo"
	IntegrationScopeGlobal       = "global"
	IntegrationScopeMultiAccount = "multi_account"
	IntegrationScopeAccount      = "account"

	IntegrationStatusActive = "active"
	IntegrationStatusPaused = "paused"
	IntegrationStatusError  = "error"
)

// IntegrationInstance represents one configured external integration instance.
// For Kommo, one instance maps to one Kommo license/subdomain and may serve many accounts.
type IntegrationInstance struct {
	ID            uuid.UUID       `json:"id"`
	Provider      string          `json:"provider"`
	Scope         string          `json:"scope"`
	Name          string          `json:"name"`
	Status        string          `json:"status"`
	IsActive      bool            `json:"is_active"`
	Subdomain     string          `json:"subdomain,omitempty"`
	ClientID      string          `json:"client_id,omitempty"`
	ClientSecret  string          `json:"-"`
	AccessToken   string          `json:"-"`
	RefreshToken  string          `json:"-"`
	RedirectURI   string          `json:"redirect_uri,omitempty"`
	WebhookSecret string          `json:"-"`
	Config        json.RawMessage `json:"config,omitempty"`
	LastSyncAt    *time.Time      `json:"last_sync_at,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`

	Accounts []IntegrationInstanceAccount `json:"accounts,omitempty"`
}

// IntegrationInstanceAccount links a shared integration instance to a Clarin account.
type IntegrationInstanceAccount struct {
	ID                    uuid.UUID  `json:"id"`
	IntegrationInstanceID uuid.UUID  `json:"integration_instance_id"`
	AccountID             uuid.UUID  `json:"account_id"`
	Enabled               bool       `json:"enabled"`
	LastSyncedAt          *time.Time `json:"last_synced_at,omitempty"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`

	AccountName string `json:"account_name,omitempty"`
	AccountSlug string `json:"account_slug,omitempty"`
}

// Device represents a WhatsApp connection
type Device struct {
	ID                  uuid.UUID                  `json:"id"`
	AccountID           uuid.UUID                  `json:"account_id"`
	Name                *string                    `json:"name,omitempty"`
	Phone               *string                    `json:"phone,omitempty"`
	JID                 *string                    `json:"jid,omitempty"`
	Status              *string                    `json:"status,omitempty"` // disconnected, connecting, connected, logged_out
	QRCode              *string                    `json:"qr_code,omitempty"`
	ReceiveMessages     bool                       `json:"receive_messages"`
	Provider            *string                    `json:"provider,omitempty"`
	WABAID              *string                    `json:"waba_id,omitempty"`
	PhoneNumberID       *string                    `json:"phone_number_id,omitempty"`
	APIDisplayPhone     *string                    `json:"api_display_phone,omitempty"`
	APIWebhookStatus    *string                    `json:"api_webhook_status,omitempty"`
	APIBillingStatus    *string                    `json:"api_billing_status,omitempty"`
	APISendingEnabled   bool                       `json:"api_sending_enabled"`
	APITemplatesEnabled bool                       `json:"api_templates_enabled"`
	Capabilities        json.RawMessage            `json:"capabilities,omitempty"`
	RuntimeCapabilities *DeviceRuntimeCapabilities `json:"runtime_capabilities,omitempty"`
	LastSeenAt          *time.Time                 `json:"last_seen_at,omitempty"`
	CreatedAt           time.Time                  `json:"created_at"`
	UpdatedAt           time.Time                  `json:"updated_at"`
	Deletion            *DeviceDeletionStatus      `json:"deletion,omitempty"`
	DeletionOperationID *uuid.UUID                 `json:"-"`
	DeletionPhase       *string                    `json:"-"`
	DeletionAttempts    int                        `json:"-"`
	DeletionNextRetryAt *time.Time                 `json:"-"`
	DeletionErrorCode   *string                    `json:"-"`
	DeletionRequestedAt *time.Time                 `json:"-"`
	DeletionWorking     bool                       `json:"-"`
}

// DeviceRuntimeCapabilities exposes actions that are actually available for
// the device's provider and current connection state. It intentionally lives
// alongside the legacy provider capabilities JSON to keep older API clients
// compatible.
type DeviceRuntimeCapabilities struct {
	CanForwardNative       bool `json:"can_forward_native"`
	CanListGroups          bool `json:"can_list_groups"`
	CanSendGroupMessages   bool `json:"can_send_group_messages"`
	CanStartChat           bool `json:"can_start_chat"`
	CanCheckWhatsApp       bool `json:"can_check_whatsapp"`
	CanSendReaction        bool `json:"can_send_reaction"`
	CanSendSticker         bool `json:"can_send_sticker"`
	CanSendAnimatedSticker bool `json:"can_send_animated_sticker"`
	CanPublishStatus       bool `json:"can_publish_status"`
	CanPublishStatusLink   bool `json:"can_publish_status_link"`
	CanSyncOwnStatus       bool `json:"can_sync_own_status"`
	CanViewContactStatuses bool `json:"can_view_contact_statuses"`
	CanReplyContactStatus  bool `json:"can_reply_contact_status"`
}

// Device provider constants
const (
	DeviceProviderWhatsAppWeb          = "whatsapp_web"
	DeviceProviderWhatsAppCloudAPI     = "whatsapp_cloud_api"
	MediaAssetHashWhatsAppStatusPrefix = "whatsapp_status:"
	MediaAssetHashNonStatusFallback    = "media:"
	MediaAssetHashTaskAttachmentPrefix = "task:"
	MediaAssetHashWhiteboardPrefix     = "whiteboard:"
)

// DeviceStatus constants
const (
	DeviceStatusDisconnected = "disconnected"
	DeviceStatusConnecting   = "connecting"
	DeviceStatusConnected    = "connected"
	DeviceStatusLoggedOut    = "logged_out"
)

// Contact represents a WhatsApp contact
type Contact struct {
	WhatsAppHandle
	ID                 uuid.UUID  `json:"id"`
	AccountID          uuid.UUID  `json:"account_id"`
	DeviceID           *uuid.UUID `json:"device_id,omitempty"`
	JID                string     `json:"jid"`
	Phone              *string    `json:"phone,omitempty"`
	Name               *string    `json:"name,omitempty"`
	LastName           *string    `json:"last_name,omitempty"`
	ShortName          *string    `json:"short_name,omitempty"`
	CustomName         *string    `json:"custom_name,omitempty"`
	PushName           *string    `json:"push_name,omitempty"`
	AvatarURL          *string    `json:"avatar_url,omitempty"`
	AvatarCheckedAt    *time.Time `json:"avatar_checked_at,omitempty"`
	AvatarMediaAssetID *uuid.UUID `json:"avatar_media_asset_id,omitempty"`
	AvatarSource       *string    `json:"avatar_source,omitempty"`
	AvatarUpdatedAt    *time.Time `json:"avatar_updated_at,omitempty"`
	AvatarRevision     int64      `json:"avatar_revision"`
	Email              *string    `json:"email,omitempty"`
	Company            *string    `json:"company,omitempty"`
	Age                *int       `json:"age,omitempty"`
	DNI                *string    `json:"dni,omitempty"`
	BirthDate          *time.Time `json:"birth_date,omitempty"`
	Address            *string    `json:"address,omitempty"`
	Distrito           *string    `json:"distrito,omitempty"`
	Ocupacion          *string    `json:"ocupacion,omitempty"`
	Tags               []string   `json:"tags,omitempty"`
	Notes              *string    `json:"notes,omitempty"`
	Source             *string    `json:"source,omitempty"`
	IsGroup            bool       `json:"is_group"`
	KommoID            *int64     `json:"kommo_id,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	LastActivity       *time.Time `json:"last_activity,omitempty"`
	LeadCount          int        `json:"lead_count"`
	DoNotContact       bool       `json:"do_not_contact"`
	DoNotContactAt     *time.Time `json:"do_not_contact_at,omitempty"`
	DoNotContactBy     *uuid.UUID `json:"do_not_contact_by,omitempty"`
	DoNotContactReason string     `json:"do_not_contact_reason,omitempty"`

	// Google Contacts sync
	GoogleSync         bool       `json:"google_sync"`
	GoogleResourceName *string    `json:"google_resource_name,omitempty"`
	GoogleSyncedAt     *time.Time `json:"google_synced_at,omitempty"`
	GoogleSyncError    *string    `json:"google_sync_error,omitempty"`

	// Relations (populated on demand)
	DeviceNames       []ContactDeviceName `json:"device_names,omitempty"`
	StructuredTags    []*Tag              `json:"structured_tags,omitempty"`
	HasExtraPhone     *bool               `json:"has_extra_phone,omitempty"`
	ExtraPhones       []ContactPhone      `json:"extra_phones,omitempty"`
	CustomFieldValues []*CustomFieldValue `json:"custom_field_values,omitempty"`
}

// ContactPhone represents an additional phone number for a contact
type ContactPhone struct {
	ID        uuid.UUID `json:"id"`
	ContactID uuid.UUID `json:"contact_id"`
	Phone     string    `json:"phone"`
	Label     string    `json:"label"`
	CreatedAt time.Time `json:"created_at"`
}

type ContactRelationCounts struct {
	Leads              int `json:"leads"`
	Chats              int `json:"chats"`
	Tasks              int `json:"tasks"`
	Interactions       int `json:"interactions"`
	Events             int `json:"events"`
	Programs           int `json:"programs"`
	CampaignRecipients int `json:"campaign_recipients"`
	CustomFields       int `json:"custom_fields"`
	Tags               int `json:"tags"`
}

type ContactDuplicateCandidate struct {
	Contact *Contact              `json:"contact"`
	Counts  ContactRelationCounts `json:"counts"`
}

type ContactDuplicateGroup struct {
	Kind              string                       `json:"kind"`
	Dismissed         bool                         `json:"dismissed"`
	GroupKey          string                       `json:"group_key"`
	NormalizedPhone   string                       `json:"normalized_phone"`
	Confidence        string                       `json:"confidence"`
	Reason            string                       `json:"reason"`
	RecommendedKeepID uuid.UUID                    `json:"recommended_keep_id"`
	Contacts          []*ContactDuplicateCandidate `json:"contacts"`
}

type ContactMergeFieldPreview struct {
	Field      string     `json:"field"`
	Label      string     `json:"label"`
	FinalValue *string    `json:"final_value,omitempty"`
	Conflict   bool       `json:"conflict"`
	Candidates []string   `json:"candidates,omitempty"`
	SourceID   *uuid.UUID `json:"source_id,omitempty"`
}

type ContactMergeLeadPreview struct {
	ID           uuid.UUID `json:"id"`
	ContactID    uuid.UUID `json:"contact_id"`
	Name         *string   `json:"name,omitempty"`
	Phone        *string   `json:"phone,omitempty"`
	PipelineName *string   `json:"pipeline_name,omitempty"`
	StageName    *string   `json:"stage_name,omitempty"`
	IsArchived   bool      `json:"is_archived"`
	IsBlocked    bool      `json:"is_blocked"`
	CreatedAt    time.Time `json:"created_at"`
}

type ContactMergePreview struct {
	KeepID   uuid.UUID                  `json:"keep_id"`
	MergeIDs []uuid.UUID                `json:"merge_ids"`
	Fields   []ContactMergeFieldPreview `json:"fields"`
	Leads    []ContactMergeLeadPreview  `json:"leads"`
	Counts   ContactRelationCounts      `json:"counts"`
	Warnings []string                   `json:"warnings"`
}

type ContactMergeResult struct {
	MergedContact *Contact              `json:"merged_contact"`
	MovedCounts   ContactRelationCounts `json:"moved_counts"`
	Warnings      []string              `json:"warnings"`
}

// DisplayName returns the best available name for the contact
func (c *Contact) DisplayName() string {
	if c.CustomName != nil && *c.CustomName != "" {
		return *c.CustomName
	}
	if c.Name != nil && *c.Name != "" {
		return *c.Name
	}
	if c.PushName != nil && *c.PushName != "" {
		return *c.PushName
	}
	if c.Phone != nil && *c.Phone != "" {
		return *c.Phone
	}
	return c.JID
}

// ContactDeviceName stores the name a device has for a contact
type ContactDeviceName struct {
	ID           uuid.UUID `json:"id"`
	ContactID    uuid.UUID `json:"contact_id"`
	DeviceID     uuid.UUID `json:"device_id"`
	Name         *string   `json:"name,omitempty"`
	PushName     *string   `json:"push_name,omitempty"`
	BusinessName *string   `json:"business_name,omitempty"`
	SyncedAt     time.Time `json:"synced_at"`

	// Populated on demand
	DeviceName *string `json:"device_name,omitempty"`
}

// ContactFilter defines filter options for listing contacts
type ContactFilter struct {
	Search             string
	DeviceID           *uuid.UUID
	HasPhone           bool
	IsGroup            bool
	Tags               []string
	TagIDs             []uuid.UUID
	TagNames           []string
	ExcludeTagNames    []string
	TagMode            string      // OR or AND
	MatchingContactIDs []uuid.UUID // pre-computed from formula
	CfFilterContactIDs []uuid.UUID // pre-computed from custom field filters
	WithoutActiveLead  bool
	DateField          string
	DateFrom           string
	DateTo             string
	SortBy             string // name, lead_count, created_at
	SortOrder          string // asc, desc
	Limit              int
	Offset             int
}

// Chat represents a conversation
type Chat struct {
	WhatsAppHandle
	CanonicalChatID                *uuid.UUID  `json:"canonical_chat_id,omitempty"`
	AliasChatIDs                   []uuid.UUID `json:"alias_chat_ids,omitempty"`
	WhatsAppOwnerID                *uuid.UUID  `json:"-"`
	BindingRevision                int64       `json:"binding_revision,omitempty"`
	BindingState                   string      `json:"binding_state,omitempty"`
	Kind                           string      `json:"kind"`
	Group                          *ChatGroup  `json:"group,omitempty"`
	WaitingSince                   *time.Time  `json:"waiting_since"`
	NeedsReply                     bool        `json:"needs_reply"`
	StateVersion                   int64       `json:"state_version"`
	ID                             uuid.UUID   `json:"id"`
	AccountID                      uuid.UUID   `json:"account_id"`
	DeviceID                       *uuid.UUID  `json:"device_id,omitempty"`
	ContactID                      *uuid.UUID  `json:"contact_id,omitempty"`
	ContactCreated                 bool        `json:"-"`
	JID                            string      `json:"jid"`
	Name                           *string     `json:"name,omitempty"`
	LastMessageFromName            *string     `json:"last_message_from_name,omitempty"`
	LastMessageFromMe              *bool       `json:"last_message_from_me,omitempty"`
	LastMessageType                string      `json:"last_message_type,omitempty"`
	LastMessage                    *string     `json:"last_message,omitempty"`
	LastMessageAt                  *time.Time  `json:"last_message_at,omitempty"`
	UnreadCount                    int         `json:"unread_count"`
	IsArchived                     bool        `json:"is_archived"`
	IsPinned                       bool        `json:"is_pinned"`
	PinnedAt                       *time.Time  `json:"pinned_at"`
	PinVersion                     int64       `json:"pin_version"`
	LastInboundAt                  *time.Time  `json:"last_inbound_at,omitempty"`
	LastOutboundAt                 *time.Time  `json:"last_outbound_at,omitempty"`
	CustomerServiceWindowExpiresAt *time.Time  `json:"customer_service_window_expires_at,omitempty"`
	CloudAddressRetiredAt          *time.Time  `json:"cloud_address_retired_at,omitempty"`
	LastMessageProvider            *string     `json:"last_message_provider,omitempty"`
	CreatedAt                      time.Time   `json:"created_at"`
	UpdatedAt                      time.Time   `json:"updated_at"`

	// Device info (populated on demand)
	DeviceName   *string `json:"device_name,omitempty"`
	DevicePhone  *string `json:"device_phone,omitempty"`
	DeviceStatus *string `json:"device_status,omitempty"`

	// Contact info (populated via JOIN)
	ContactPhone      *string `json:"contact_phone,omitempty"`
	ContactAvatarURL  *string `json:"contact_avatar_url,omitempty"`
	ContactCustomName *string `json:"contact_custom_name,omitempty"`
	ContactName       *string `json:"contact_name,omitempty"`

	// Lead blocked status (populated via JOIN on JID)
	LeadIsBlocked bool `json:"lead_is_blocked"`
	// IdentityPending is true when WhatsApp supplied only its private LID and
	// the corresponding phone-number JID has not been resolved yet. Pending
	// chats stay visible, but callers must not present LID digits as a phone.
	IdentityPending bool `json:"identity_pending"`

	// Relations (populated on demand)
	Contact  *Contact   `json:"contact,omitempty"`
	Messages []*Message `json:"messages,omitempty"`
}

// ChatFilter defines filter options for listing chats
type ChatFilter struct {
	Kind           string
	ActorID        uuid.UUID
	UseCursor      bool
	ListCursor     *ChatListCursor
	PendingOnly    bool
	RequestsOnly   bool
	AfterWaitingAt *time.Time
	AfterID        uuid.UUID
	WithoutDevice  bool
	DeviceIDs      []uuid.UUID
	Provider       string
	TagIDs         []uuid.UUID
	UnreadOnly     bool
	Archived       bool
	Search         string
	Limit          int
	Offset         int

	// Reaction-based filtering
	HasReaction    bool       // when true, only chats with at least one reaction matching the criteria below
	ReactionFromMe *bool      // nil = either, true = operator's reactions, false = client's reactions
	ReactionEmojis []string   // empty = any emoji, otherwise whitelist
	ReactionSince  *time.Time // optional lower bound on reaction timestamp
	ReactionUntil  *time.Time // optional upper bound on reaction timestamp
}

// ChatDetails contains full chat information with related data
type ChatDetails struct {
	Chat                *Chat                 `json:"chat"`
	Contact             *Contact              `json:"contact,omitempty"`
	Lead                *Lead                 `json:"lead,omitempty"`
	Opportunities       []*OpportunitySummary `json:"opportunities"`
	ActiveOpportunityID *uuid.UUID            `json:"active_opportunity_id,omitempty"`
	Device              *Device               `json:"device,omitempty"`
}

type OpportunitySummary struct {
	ID           uuid.UUID  `json:"id"`
	ContactID    *uuid.UUID `json:"contact_id,omitempty"`
	Title        string     `json:"title"`
	Status       string     `json:"status"`
	PipelineID   *uuid.UUID `json:"pipeline_id,omitempty"`
	PipelineName *string    `json:"pipeline_name,omitempty"`
	StageID      *uuid.UUID `json:"stage_id,omitempty"`
	StageName    *string    `json:"stage_name,omitempty"`
	StageColor   *string    `json:"stage_color,omitempty"`
	StageType    *string    `json:"stage_type,omitempty"`
	IsArchived   bool       `json:"is_archived"`
	DeletedAt    *time.Time `json:"deleted_at,omitempty"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// Message represents a WhatsApp message
type Message struct {
	InboundLID              string                `json:"-"` // Native private sender before phone normalization, never inferred.
	AlbumID                 *string               `json:"album_id,omitempty"`
	AlbumIndex              *int32                `json:"album_index,omitempty"`
	MCPHideAfter            *time.Time            `json:"-"`
	SharingLimits           *MessageSharingLimits `json:"sharing_limits,omitempty"`
	Forwarding              MessageForwarding     `json:"forwarding"`
	ForwardingSource        string                `json:"-"`
	ForwardingHydrated      bool                  `json:"-"`
	AudioPTT                *bool                 `json:"audio_ptt,omitempty"`
	LinkPreview             *MessageLinkPreview   `json:"link_preview"`
	LinkPreviewVersion      int64                 `json:"link_preview_version"`
	LinkPreviewMediaAssetID *uuid.UUID            `json:"-"`
	RepairedPlaceholder     bool                  `json:"-"`
	MediaRecoverable        bool                  `json:"media_recoverable,omitempty"`
	MediaUnavailableReason  string                `json:"media_unavailable_reason,omitempty"`
	Mentions                []MessageMention      `json:"mentions,omitempty"`
	Sender                  *MessageSender        `json:"sender,omitempty"`
	AttentionThroughAt      *time.Time            `json:"-"`
	AttentionThroughID      *uuid.UUID            `json:"-"`
	DeferAttention          bool                  `json:"-"`
	SendOperationID         *uuid.UUID            `json:"-"`
	ID                      uuid.UUID             `json:"id"`
	AccountID               uuid.UUID             `json:"account_id"`
	DeviceID                *uuid.UUID            `json:"device_id,omitempty"`
	ChatID                  uuid.UUID             `json:"chat_id"`
	MessageID               string                `json:"message_id"`
	FromJID                 *string               `json:"from_jid,omitempty"`
	FromName                *string               `json:"from_name,omitempty"`
	Body                    *string               `json:"body,omitempty"`
	MessageType             *string               `json:"message_type,omitempty"` // text, image, video, gif, audio, document, sticker, location, contact
	MediaURL                *string               `json:"media_url,omitempty"`
	MediaMimetype           *string               `json:"media_mimetype,omitempty"`
	MediaFilename           *string               `json:"media_filename,omitempty"`
	MediaSize               *int64                `json:"media_size,omitempty"`
	MediaAssetID            *uuid.UUID            `json:"media_asset_id,omitempty"`
	MediaDeleted            bool                  `json:"media_deleted"`
	IsFromMe                bool                  `json:"is_from_me"`
	IsRead                  bool                  `json:"is_read"`
	IsRevoked               bool                  `json:"is_revoked"`
	IsEdited                bool                  `json:"is_edited"`
	CloudMutationAt         *time.Time            `json:"cloud_mutation_at,omitempty"`
	IsViewOnce              bool                  `json:"is_view_once"`
	Status                  *string               `json:"status,omitempty"` // sent, delivered, read, failed
	DeliveredAt             *time.Time            `json:"delivered_at,omitempty"`
	ReadAt                  *time.Time            `json:"read_at,omitempty"`
	Provider                *string               `json:"provider,omitempty"`
	TemplateName            *string               `json:"template_name,omitempty"`
	Timestamp               time.Time             `json:"timestamp"`
	CreatedAt               time.Time             `json:"created_at"`

	// Quoted/reply fields
	QuotedMessageID  *string `json:"quoted_message_id,omitempty"`
	QuotedBody       *string `json:"quoted_body,omitempty"`
	QuotedSenderName *string `json:"quoted_sender_name,omitempty"`
	QuotedSender     *string `json:"quoted_sender,omitempty"`
	QuotedIsFromMe   *bool   `json:"quoted_is_from_me,omitempty"`

	// Location data (when message_type = location)
	Latitude  *float64 `json:"latitude,omitempty"`
	Longitude *float64 `json:"longitude,omitempty"`

	// Contact card data (when message_type = contact)
	ContactName  *string `json:"contact_name,omitempty"`
	ContactPhone *string `json:"contact_phone,omitempty"`
	ContactVCard *string `json:"contact_vcard,omitempty"`

	// Reactions (populated on demand)
	Reactions []*MessageReaction `json:"reactions,omitempty"`

	// Poll data (populated when message_type = poll)
	PollQuestion      *string       `json:"poll_question,omitempty"`
	PollOptions       []*PollOption `json:"poll_options,omitempty"`
	PollVotes         []*PollVote   `json:"poll_votes,omitempty"`
	PollMaxSelections int           `json:"poll_max_selections,omitempty"`
}

type MediaAsset struct {
	ID          uuid.UUID  `json:"id"`
	AccountID   uuid.UUID  `json:"account_id"`
	ContentHash string     `json:"content_hash"`
	ObjectKey   string     `json:"object_key"`
	MediaType   string     `json:"media_type"`
	ContentType string     `json:"content_type"`
	Filename    string     `json:"filename"`
	SizeBytes   int64      `json:"size_bytes"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	DeletedAt   *time.Time `json:"deleted_at,omitempty"`
}

// MessageType constants
const (
	MessageTypeText     = "text"
	MessageTypeImage    = "image"
	MessageTypeVideo    = "video"
	MessageTypeGIF      = "gif"
	MessageTypeAudio    = "audio"
	MessageTypeDocument = "document"
	MessageTypeSticker  = "sticker"
	MessageTypeLocation = "location"
	MessageTypeContact  = "contact"
	MessageTypePoll     = "poll"
	MessageTypeReaction = "reaction"
)

// MessageReaction represents an emoji reaction on a message
type MessageReaction struct {
	ID              uuid.UUID `json:"id"`
	AccountID       uuid.UUID `json:"account_id"`
	ChatID          uuid.UUID `json:"chat_id"`
	TargetMessageID string    `json:"target_message_id"` // WhatsApp stanza ID of the reacted message
	SenderJID       string    `json:"sender_jid"`
	SenderName      *string   `json:"sender_name,omitempty"`
	Emoji           string    `json:"emoji"`
	IsFromMe        bool      `json:"is_from_me"`
	Timestamp       time.Time `json:"timestamp"`
	CreatedAt       time.Time `json:"created_at"`
}

// MessageReactionMutation is the canonical result of an outbound reaction
// mutation. OperationID lets clients deduplicate their optimistic mutation
// from its WebSocket echo without suppressing later provider truth.
type MessageReactionMutation struct {
	Reaction    *MessageReaction `json:"reaction,omitempty"`
	Removed     bool             `json:"removed"`
	Timestamp   time.Time        `json:"timestamp"`
	Provider    string           `json:"provider"`
	OperationID string           `json:"operation_id"`
}

// PollOption represents one option in a poll message
type PollOption struct {
	ID        uuid.UUID `json:"id"`
	MessageID uuid.UUID `json:"message_id"` // DB ID of the poll message
	Name      string    `json:"name"`
	VoteCount int       `json:"vote_count"`
}

// PollVote represents a user's vote on a poll
type PollVote struct {
	ID            uuid.UUID `json:"id"`
	MessageID     uuid.UUID `json:"message_id"` // DB ID of the poll message
	VoterJID      string    `json:"voter_jid"`
	SelectedNames []string  `json:"selected_names"` // Option names selected
	Timestamp     time.Time `json:"timestamp"`
}

// WhatsAppMessageTemplate represents an official WhatsApp Cloud API template.
type WhatsAppMessageTemplate struct {
	ID              uuid.UUID       `json:"id"`
	AccountID       uuid.UUID       `json:"account_id"`
	DeviceID        *uuid.UUID      `json:"device_id,omitempty"`
	Name            string          `json:"name"`
	Language        string          `json:"language"`
	Category        string          `json:"category"`
	Status          string          `json:"status"`
	Components      json.RawMessage `json:"components"`
	MetaTemplateID  *string         `json:"meta_template_id,omitempty"`
	RejectionReason *string         `json:"rejection_reason,omitempty"`
	LastSyncedAt    *time.Time      `json:"last_synced_at,omitempty"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

// WhatsAppWebhookEvent stores raw Cloud API webhooks for auditing and replay.
type WhatsAppWebhookEvent struct {
	ID            uuid.UUID       `json:"id"`
	AccountID     *uuid.UUID      `json:"account_id,omitempty"`
	DeviceID      *uuid.UUID      `json:"device_id,omitempty"`
	PhoneNumberID string          `json:"phone_number_id"`
	EventID       string          `json:"-"`
	EventType     string          `json:"event_type"`
	Payload       json.RawMessage `json:"-"`
	Processed     bool            `json:"processed"`
	ErrorMessage  *string         `json:"error_message,omitempty"`
	ReceivedAt    time.Time       `json:"received_at"`
}

// WhatsAppConversationWindow summarizes the 24-hour official API service window.
type WhatsAppConversationWindow struct {
	ChatID                         uuid.UUID  `json:"chat_id"`
	AccountID                      uuid.UUID  `json:"account_id"`
	DeviceID                       *uuid.UUID `json:"device_id,omitempty"`
	JID                            string     `json:"jid"`
	Name                           *string    `json:"name,omitempty"`
	DeviceName                     *string    `json:"device_name,omitempty"`
	Provider                       string     `json:"provider"`
	LastInboundAt                  *time.Time `json:"last_inbound_at,omitempty"`
	LastOutboundAt                 *time.Time `json:"last_outbound_at,omitempty"`
	CustomerServiceWindowExpiresAt *time.Time `json:"customer_service_window_expires_at,omitempty"`
	CanReply                       bool       `json:"can_reply"`
}

// AIQualityCase is a synthetic example for a private, single-question test.
// It never becomes part of the agent's instructions or customer memory.
type AIQualityCase struct {
	ID       uuid.UUID `json:"id"`
	Question string    `json:"question"`
	Expected string    `json:"expected"`
}

// BotFlow represents a lead/chat bot definition independent from legacy automations.
type BotFlow struct {
	ID               uuid.UUID              `json:"id"`
	AccountID        uuid.UUID              `json:"account_id"`
	Name             string                 `json:"name"`
	Description      string                 `json:"description"`
	Channel          string                 `json:"channel"`
	TriggerType      string                 `json:"trigger_type"`
	TriggerConfig    map[string]interface{} `json:"trigger_config"`
	Graph            json.RawMessage        `json:"graph"`
	IsActive         bool                   `json:"is_active"`
	IsPublished      bool                   `json:"is_published"`
	DraftVersion     int                    `json:"draft_version"`
	PublishedVersion int                    `json:"published_version"`
	ExecutionCount   int                    `json:"execution_count"`
	LastTriggeredAt  *time.Time             `json:"last_triggered_at,omitempty"`
	PublishedAt      *time.Time             `json:"published_at,omitempty"`
	CreatedAt        time.Time              `json:"created_at"`
	UpdatedAt        time.Time              `json:"updated_at"`
}

// BotFlowVersion stores immutable published bot versions.
type BotFlowVersion struct {
	ID        uuid.UUID       `json:"id"`
	FlowID    uuid.UUID       `json:"flow_id"`
	Version   int             `json:"version"`
	Graph     json.RawMessage `json:"graph"`
	CreatedBy *uuid.UUID      `json:"created_by,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
}

// BotSession tracks a conversation currently handled by a bot.
type BotSession struct {
	ID            uuid.UUID              `json:"id"`
	AccountID     uuid.UUID              `json:"account_id"`
	FlowID        uuid.UUID              `json:"flow_id"`
	ChatID        *uuid.UUID             `json:"chat_id,omitempty"`
	ContactID     *uuid.UUID             `json:"contact_id,omitempty"`
	LeadID        *uuid.UUID             `json:"lead_id,omitempty"`
	Status        string                 `json:"status"`
	CurrentNodeID string                 `json:"current_node_id"`
	ContextData   map[string]interface{} `json:"context_data"`
	StartedAt     time.Time              `json:"started_at"`
	UpdatedAt     time.Time              `json:"updated_at"`
	EndedAt       *time.Time             `json:"ended_at,omitempty"`
}

// BotExecutionLog records a simulated or real bot step.
type BotExecutionLog struct {
	ID        uuid.UUID              `json:"id"`
	AccountID uuid.UUID              `json:"account_id"`
	FlowID    uuid.UUID              `json:"flow_id"`
	SessionID *uuid.UUID             `json:"session_id,omitempty"`
	NodeID    string                 `json:"node_id"`
	NodeType  string                 `json:"node_type"`
	Status    string                 `json:"status"`
	Input     map[string]interface{} `json:"input"`
	Output    map[string]interface{} `json:"output"`
	Error     string                 `json:"error,omitempty"`
	CreatedAt time.Time              `json:"created_at"`
}

type BotSimulationStep struct {
	NodeID   string                 `json:"node_id"`
	NodeType string                 `json:"node_type"`
	Label    string                 `json:"label"`
	Status   string                 `json:"status"`
	Output   map[string]interface{} `json:"output"`
}

type BotSimulationResult struct {
	FlowID uuid.UUID           `json:"flow_id"`
	Steps  []BotSimulationStep `json:"steps"`
	Ended  bool                `json:"ended"`
	Error  string              `json:"error,omitempty"`
}

const (
	WhatsAppTemplateStatusDraft    = "draft"
	WhatsAppTemplateStatusPending  = "pending"
	WhatsAppTemplateStatusApproved = "approved"
	WhatsAppTemplateStatusRejected = "rejected"

	BotChannelWhatsApp        = "whatsapp"
	BotTriggerMessageReceived = "message_received"
	BotTriggerManual          = "manual"
	BotSessionActive          = "active"
	BotSessionCompleted       = "completed"
	BotSessionPaused          = "paused"
)

// Lead represents a potential customer
type Lead struct {
	WhatsAppHandle
	ID             uuid.UUID              `json:"id"`
	AccountID      uuid.UUID              `json:"account_id"`
	ContactID      *uuid.UUID             `json:"contact_id,omitempty"`
	Title          string                 `json:"title"`
	JID            string                 `json:"jid"`
	Name           *string                `json:"name,omitempty"`
	LastName       *string                `json:"last_name,omitempty"`
	ShortName      *string                `json:"short_name,omitempty"`
	Phone          *string                `json:"phone,omitempty"`
	Email          *string                `json:"email,omitempty"`
	Company        *string                `json:"company,omitempty"`
	Age            *int                   `json:"age,omitempty"`
	DNI            *string                `json:"dni,omitempty"`
	BirthDate      *time.Time             `json:"birth_date,omitempty"`
	Address        *string                `json:"address,omitempty"`
	Distrito       *string                `json:"distrito,omitempty"`
	Ocupacion      *string                `json:"ocupacion,omitempty"`
	Status         *string                `json:"status,omitempty"` // open, won, lost
	PipelineID     *uuid.UUID             `json:"pipeline_id,omitempty"`
	StageID        *uuid.UUID             `json:"stage_id"`
	Source         *string                `json:"source,omitempty"`
	Notes          *string                `json:"notes,omitempty"`
	Tags           []string               `json:"tags,omitempty"`
	CustomFields   map[string]interface{} `json:"custom_fields,omitempty"`
	AssignedTo     *uuid.UUID             `json:"assigned_to,omitempty"`
	KommoID        *int64                 `json:"kommo_id,omitempty"`
	IsArchived     bool                   `json:"is_archived"`
	ArchivedAt     *time.Time             `json:"archived_at,omitempty"`
	ArchiveReason  string                 `json:"archive_reason,omitempty"`
	IsBlocked      bool                   `json:"is_blocked"`
	BlockedAt      *time.Time             `json:"blocked_at,omitempty"`
	BlockReason    string                 `json:"block_reason,omitempty"`
	KommoDeletedAt *time.Time             `json:"kommo_deleted_at,omitempty"`
	ClosedAt       *time.Time             `json:"closed_at,omitempty"`
	ClosedBy       *uuid.UUID             `json:"closed_by,omitempty"`
	CloseReason    string                 `json:"close_reason,omitempty"`
	DeletedAt      *time.Time             `json:"deleted_at,omitempty"`
	DeletedBy      *uuid.UUID             `json:"deleted_by,omitempty"`
	DeleteReason   string                 `json:"delete_reason,omitempty"`
	CreatedAt      time.Time              `json:"created_at"`
	UpdatedAt      time.Time              `json:"updated_at"`

	// Relations (populated on demand)
	Contact              *Contact            `json:"contact,omitempty"`
	StructuredTags       []*Tag              `json:"structured_tags,omitempty"`
	CustomFieldValues    []*CustomFieldValue `json:"custom_field_values,omitempty"`
	StageName            *string             `json:"stage_name,omitempty"`
	StageColor           *string             `json:"stage_color,omitempty"`
	StagePosition        *int                `json:"stage_position,omitempty"`
	PersonalFieldChanges map[string]bool     `json:"-"`
}

// LeadStatus constants
const (
	LeadStatusOpen      = "open"
	LeadStatusNew       = "new"
	LeadStatusContacted = "contacted"
	LeadStatusQualified = "qualified"
	LeadStatusProposal  = "proposal"
	LeadStatusWon       = "won"
	LeadStatusLost      = "lost"
)

// Pipeline represents a sales pipeline
type Pipeline struct {
	ID          uuid.UUID        `json:"id"`
	AccountID   uuid.UUID        `json:"account_id"`
	Name        string           `json:"name"`
	Description *string          `json:"description,omitempty"`
	IsDefault   bool             `json:"is_default"`
	KommoID     *int64           `json:"kommo_id,omitempty"`
	Stages      []*PipelineStage `json:"stages,omitempty"`
	CreatedAt   time.Time        `json:"created_at"`
	UpdatedAt   time.Time        `json:"updated_at"`
}

// PipelineStage represents a stage in a pipeline
type PipelineStage struct {
	ID         uuid.UUID `json:"id"`
	PipelineID uuid.UUID `json:"pipeline_id"`
	Name       string    `json:"name"`
	Color      string    `json:"color"`
	Position   int       `json:"position"`
	StageType  string    `json:"stage_type"`
	KommoID    *int64    `json:"kommo_id,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	LeadCount  int       `json:"lead_count,omitempty"`
}

const (
	PipelineStageTypeActive = "active"
	PipelineStageTypeWon    = "won"
	PipelineStageTypeLost   = "lost"
)

// PipelineTemplate is an immutable, versioned suggestion used by the pipeline
// creation wizard. Templates are application metadata, never tenant data.
type PipelineTemplate struct {
	ID          string                  `json:"id"`
	Name        string                  `json:"name"`
	Description string                  `json:"description"`
	Stages      []PipelineTemplateStage `json:"stages"`
}

type PipelineTemplateStage struct {
	Name      string `json:"name"`
	Color     string `json:"color"`
	StageType string `json:"stage_type"`
}

// LeadFilter defines filter options for listing leads
type LeadFilter struct {
	Search     string
	PipelineID *uuid.UUID
	StageID    *uuid.UUID
	TagIDs     []uuid.UUID
	Limit      int
	Offset     int
}

// Person represents a unified search result from contacts and leads
type Person struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	Phone      string    `json:"phone,omitempty"`
	Email      string    `json:"email,omitempty"`
	SourceType string    `json:"source_type"` // "contact" or "lead"
	Tags       []*Tag    `json:"tags,omitempty"`
}

// Tag represents a global label with color
type Tag struct {
	ID        uuid.UUID `json:"id"`
	AccountID uuid.UUID `json:"account_id"`
	Name      string    `json:"name"`
	Color     string    `json:"color"`
	KommoID   *int64    `json:"kommo_id,omitempty"`
	Negate    bool      `json:"negate,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Campaign represents a mass messaging campaign
type Campaign struct {
	ID              uuid.UUID              `json:"id"`
	AccountID       uuid.UUID              `json:"account_id"`
	DeviceID        uuid.UUID              `json:"device_id"`
	EventID         *uuid.UUID             `json:"event_id,omitempty"`
	Source          *string                `json:"source,omitempty"` // contacts, event
	Name            string                 `json:"name"`
	MessageTemplate string                 `json:"message_template"`
	MediaURL        *string                `json:"media_url,omitempty"`
	MediaType       *string                `json:"media_type,omitempty"` // text, image, video, document, audio
	Status          string                 `json:"status"`               // draft, scheduled, running, paused, completed, failed
	ScheduledAt     *time.Time             `json:"scheduled_at,omitempty"`
	StartedAt       *time.Time             `json:"started_at,omitempty"`
	CompletedAt     *time.Time             `json:"completed_at,omitempty"`
	TotalRecipients int                    `json:"total_recipients"`
	SentCount       int                    `json:"sent_count"`
	FailedCount     int                    `json:"failed_count"`
	Settings        map[string]interface{} `json:"settings"`
	CreatedBy       *uuid.UUID             `json:"created_by,omitempty"`
	StartedBy       *uuid.UUID             `json:"started_by,omitempty"`
	CreatedAt       time.Time              `json:"created_at"`
	UpdatedAt       time.Time              `json:"updated_at"`

	// Populated on demand
	DeviceName    *string               `json:"device_name,omitempty"`
	CreatedByName *string               `json:"created_by_name,omitempty"`
	StartedByName *string               `json:"started_by_name,omitempty"`
	Attachments   []*CampaignAttachment `json:"attachments,omitempty"`
}

// CampaignAttachment represents a media file attached to a campaign
type CampaignAttachment struct {
	ID         uuid.UUID `json:"id"`
	CampaignID uuid.UUID `json:"campaign_id"`
	MediaURL   string    `json:"media_url"`
	MediaType  string    `json:"media_type"` // image, video, audio, document
	Caption    string    `json:"caption"`
	FileName   string    `json:"file_name"`
	FileSize   int64     `json:"file_size"`
	Position   int       `json:"position"`
	CreatedAt  time.Time `json:"created_at"`
}

// CampaignRecipient represents a single recipient in a campaign
type CampaignRecipient struct {
	ID           uuid.UUID              `json:"id"`
	CampaignID   uuid.UUID              `json:"campaign_id"`
	ContactID    *uuid.UUID             `json:"contact_id,omitempty"`
	JID          string                 `json:"jid"`
	Name         *string                `json:"name,omitempty"`
	Phone        *string                `json:"phone,omitempty"`
	Status       string                 `json:"status"` // pending, sent, delivered, failed, skipped
	SentAt       *time.Time             `json:"sent_at,omitempty"`
	ErrorMessage *string                `json:"error_message,omitempty"`
	WaitTimeMs   *int                   `json:"wait_time_ms,omitempty"`
	Metadata     map[string]interface{} `json:"metadata,omitempty"`
}

// Campaign status constants
const (
	CampaignStatusDraft     = "draft"
	CampaignStatusScheduled = "scheduled"
	CampaignStatusRunning   = "running"
	CampaignStatusPaused    = "paused"
	CampaignStatusCompleted = "completed"
	CampaignStatusCancelled = "cancelled"
	CampaignStatusFailed    = "failed"
)

// EventPipeline represents a pipeline for tracking event participant progression
type EventPipeline struct {
	ID          uuid.UUID             `json:"id"`
	AccountID   uuid.UUID             `json:"account_id"`
	Name        string                `json:"name"`
	Description *string               `json:"description,omitempty"`
	IsDefault   bool                  `json:"is_default"`
	Stages      []*EventPipelineStage `json:"stages,omitempty"`
	CreatedAt   time.Time             `json:"created_at"`
	UpdatedAt   time.Time             `json:"updated_at"`
}

// EventPipelineStage represents a stage in an event pipeline
type EventPipelineStage struct {
	ID               uuid.UUID `json:"id"`
	PipelineID       uuid.UUID `json:"pipeline_id"`
	Name             string    `json:"name"`
	Color            string    `json:"color"`
	Position         int       `json:"position"`
	CreatedAt        time.Time `json:"created_at"`
	ParticipantCount int       `json:"participant_count,omitempty"`
}

// Event represents an activity/event to track contact interactions
type Event struct {
	ExpectedUpdatedAt  *time.Time     `json:"-"`
	ID                 uuid.UUID      `json:"id"`
	AccountID          uuid.UUID      `json:"account_id"`
	FolderID           *uuid.UUID     `json:"folder_id,omitempty"`
	PipelineID         *uuid.UUID     `json:"pipeline_id,omitempty"`
	Name               string         `json:"name"`
	Description        *string        `json:"description,omitempty"`
	EventDate          *time.Time     `json:"event_date,omitempty"`
	SessionDates       []EventSession `json:"session_dates,omitempty"`
	EventEnd           *time.Time     `json:"event_end,omitempty"`
	Location           *string        `json:"location,omitempty"`
	Status             string         `json:"status"` // draft, active, completed, cancelled
	Color              string         `json:"color"`
	TagFormulaMode     string         `json:"tag_formula_mode"` // OR, AND (used in simple mode)
	TagFormula         string         `json:"tag_formula"`      // text-based formula (advanced mode)
	TagFormulaType     string         `json:"tag_formula_type"` // simple, advanced
	RuleRevision       int64          `json:"rule_revision"`
	HasMembershipRules bool           `json:"has_membership_rules"`
	CreatedBy          *uuid.UUID     `json:"created_by,omitempty"`
	CreatedAt          time.Time      `json:"created_at"`
	UpdatedAt          time.Time      `json:"updated_at"`

	// Populated on demand
	ParticipantCounts map[string]int      `json:"participant_counts,omitempty"`
	StageCounts       map[string]int      `json:"stage_counts,omitempty"`
	StageSummary      []EventStageSummary `json:"stage_summary"`
	TotalParticipants int                 `json:"total_participants"`
	PipelineName      *string             `json:"pipeline_name,omitempty"`
	Tags              []*Tag              `json:"tags,omitempty"`
}

// EventFolder represents a folder for organising events (Windows Explorer style)
type EventFolder struct {
	ID        uuid.UUID  `json:"id"`
	AccountID uuid.UUID  `json:"account_id"`
	ParentID  *uuid.UUID `json:"parent_id,omitempty"`
	Name      string     `json:"name"`
	Color     string     `json:"color"`
	Icon      string     `json:"icon"`
	Position  int        `json:"position"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`

	// Populated on demand
	EventCount int `json:"event_count,omitempty"`
}

// Event status constants
const (
	EventStatusDraft     = "draft"
	EventStatusActive    = "active"
	EventStatusCompleted = "completed"
	EventStatusCancelled = "cancelled"
)

func IsValidEventStatus(status string) bool {
	switch status {
	case EventStatusDraft, EventStatusActive, EventStatusCompleted, EventStatusCancelled:
		return true
	default:
		return false
	}
}

func CanTransitionEventStatus(from, to string) bool {
	if from == to {
		return IsValidEventStatus(from)
	}
	switch from {
	case EventStatusDraft:
		return to == EventStatusActive || to == EventStatusCancelled
	case EventStatusActive:
		return to == EventStatusCompleted || to == EventStatusCancelled
	default:
		return false
	}
}

// EventParticipant represents a contact participating in an event
type EventParticipant struct {
	WhatsAppHandle
	ID                  uuid.UUID  `json:"id"`
	EventID             uuid.UUID  `json:"event_id"`
	ContactID           *uuid.UUID `json:"contact_id,omitempty"`
	LeadID              *uuid.UUID `json:"lead_id,omitempty"`
	StageID             *uuid.UUID `json:"stage_id"`
	Name                string     `json:"name"`
	LastName            *string    `json:"last_name,omitempty"`
	ShortName           *string    `json:"short_name,omitempty"`
	Phone               *string    `json:"phone,omitempty"`
	Email               *string    `json:"email,omitempty"`
	Age                 *int       `json:"age,omitempty"`
	Company             *string    `json:"company,omitempty"`
	DNI                 *string    `json:"dni,omitempty"`
	BirthDate           *time.Time `json:"birth_date,omitempty"`
	Address             *string    `json:"address,omitempty"`
	Distrito            *string    `json:"distrito,omitempty"`
	Ocupacion           *string    `json:"ocupacion,omitempty"`
	Status              string     `json:"status"` // invited, contacted, confirmed, declined, attended, no_show
	Notes               *string    `json:"notes,omitempty"`
	NextAction          *string    `json:"next_action,omitempty"`
	NextActionDate      *time.Time `json:"next_action_date,omitempty"`
	InvitedAt           *time.Time `json:"invited_at,omitempty"`
	ConfirmedAt         *time.Time `json:"confirmed_at,omitempty"`
	AttendedAt          *time.Time `json:"attended_at,omitempty"`
	AutoTagSync         bool       `json:"auto_tag_sync"`
	MembershipState     string     `json:"membership_state"`
	MembershipReason    string     `json:"membership_reason,omitempty"`
	MembershipSource    string     `json:"membership_source"`
	MembershipChangedAt *time.Time `json:"membership_changed_at,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`

	// Populated on demand
	LastInteraction *Interaction `json:"last_interaction,omitempty"`
	Tags            []*Tag       `json:"tags,omitempty"`
	StageName       *string      `json:"stage_name,omitempty"`
	StageColor      *string      `json:"stage_color,omitempty"`
	// Lead pipeline info (populated on demand)
	LeadPipelineID   *uuid.UUID                      `json:"lead_pipeline_id,omitempty"`
	LeadPipelineName *string                         `json:"lead_pipeline_name,omitempty"`
	LeadStageID      *uuid.UUID                      `json:"lead_stage_id,omitempty"`
	LeadStageName    *string                         `json:"lead_stage_name,omitempty"`
	LeadStageColor   *string                         `json:"lead_stage_color,omitempty"`
	RelatedLeads     *[]*EventParticipantRelatedLead `json:"related_leads,omitempty"`
	ActiveLeadCount  *int                            `json:"active_lead_count,omitempty"`
	// Lead archive/block status (populated on demand)
	IsArchived bool `json:"is_archived,omitempty"`
	IsBlocked  bool `json:"is_blocked,omitempty"`
	// Duplicate detection (populated on demand)
	DuplicateContact bool `json:"duplicate_contact,omitempty"`
	// PersonalFieldChanges records field presence in participant PATCH requests.
	// It prevents event-only edits—or editing just one personal field—from
	// overwriting unrelated Contact source-of-truth values.
	PersonalFieldChanges map[string]bool `json:"-"`
}

// EventParticipantRelatedLead is a read-only opportunity summary derived from
// the participant's Contact. Event membership remains Contact-first: this does
// not make a Lead the participant's owner or provenance.
type EventParticipantRelatedLead struct {
	ID           uuid.UUID  `json:"id"`
	Title        string     `json:"title"`
	Status       string     `json:"status"`
	PipelineID   *uuid.UUID `json:"pipeline_id,omitempty"`
	PipelineName *string    `json:"pipeline_name,omitempty"`
	StageID      *uuid.UUID `json:"stage_id,omitempty"`
	StageName    *string    `json:"stage_name,omitempty"`
	StageColor   *string    `json:"stage_color,omitempty"`
	IsArchived   bool       `json:"is_archived"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// EventParticipantCandidate describes one account Contact in the context of a
// specific event. Existing participants remain visible so clients can explain
// why a contact cannot be added instead of presenting a false empty result.
type EventParticipantCandidate struct {
	Contact          *Contact   `json:"contact"`
	MembershipStatus string     `json:"membership_status"`
	Eligibility      string     `json:"eligibility"`
	RuleMatch        bool       `json:"rule_match"`
	CanAdd           bool       `json:"can_add"`
	ParticipantID    *uuid.UUID `json:"participant_id,omitempty"`
	StageID          *uuid.UUID `json:"stage_id,omitempty"`
	StageName        *string    `json:"stage_name,omitempty"`
	StageColor       *string    `json:"stage_color,omitempty"`
	MembershipSource *string    `json:"membership_source,omitempty"`
	MembershipReason *string    `json:"membership_reason,omitempty"`
}

// Participant status constants
const (
	ParticipantStatusInvited   = "invited"
	ParticipantStatusContacted = "contacted"
	ParticipantStatusConfirmed = "confirmed"
	ParticipantStatusDeclined  = "declined"
	ParticipantStatusAttended  = "attended"
	ParticipantStatusNoShow    = "no_show"
)

// Interaction represents a communication log entry with a contact
type Interaction struct {
	ID                   uuid.UUID  `json:"id"`
	AccountID            uuid.UUID  `json:"account_id"`
	ContactID            *uuid.UUID `json:"contact_id,omitempty"`
	LeadID               *uuid.UUID `json:"lead_id,omitempty"`
	EventID              *uuid.UUID `json:"event_id,omitempty"`
	ParticipantID        *uuid.UUID `json:"participant_id,omitempty"`
	ProgramID            *uuid.UUID `json:"program_id,omitempty"`
	ProgramSessionID     *uuid.UUID `json:"program_session_id,omitempty"`
	ProgramParticipantID *uuid.UUID `json:"program_participant_id,omitempty"`
	SourceLabel          string     `json:"source_label,omitempty"`
	Type                 string     `json:"type"`                // call, whatsapp, note, email, meeting
	Direction            *string    `json:"direction,omitempty"` // inbound, outbound
	Outcome              *string    `json:"outcome,omitempty"`   // answered, no_answer, voicemail, busy, confirmed, declined, rescheduled, callback
	Notes                *string    `json:"notes,omitempty"`
	Formatted            bool       `json:"formatted,omitempty"`
	NextAction           *string    `json:"next_action,omitempty"`
	NextActionDate       *time.Time `json:"next_action_date,omitempty"`
	CreatedBy            *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
	UpdatedBy            *uuid.UUID `json:"updated_by,omitempty"`
	UpdatedByName        *string    `json:"updated_by_name,omitempty"`
	IsPinned             bool       `json:"is_pinned"`
	PinnedAt             *time.Time `json:"pinned_at,omitempty"`
	PinnedBy             *uuid.UUID `json:"pinned_by,omitempty"`
	CanEdit              bool       `json:"can_edit"`
	CanPin               bool       `json:"can_pin"`
	CanDelete            bool       `json:"can_delete"`
	KommoCallSlot        *int       `json:"kommo_call_slot,omitempty"`

	// Populated on demand
	CreatedByName *string `json:"created_by_name,omitempty"`
	EventName     *string `json:"event_name,omitempty"`
}

// Interaction type constants
const (
	InteractionTypeCall       = "call"
	InteractionTypeWhatsApp   = "whatsapp"
	InteractionTypeNote       = "note"
	InteractionTypeEmail      = "email"
	InteractionTypeMeeting    = "meeting"
	InteractionTypeAttendance = "attendance"
)

// Interaction outcome constants
const (
	InteractionOutcomeAnswered    = "answered"
	InteractionOutcomeNoAnswer    = "no_answer"
	InteractionOutcomeVoicemail   = "voicemail"
	InteractionOutcomeBusy        = "busy"
	InteractionOutcomeConfirmed   = "confirmed"
	InteractionOutcomeDeclined    = "declined"
	InteractionOutcomeRescheduled = "rescheduled"
	InteractionOutcomeCallback    = "callback"
)

const (
	TaskAccessNone    = "none"
	TaskAccessView    = "view"
	TaskAccessComment = "comment"
	TaskAccessEdit    = "edit"
	TaskAccessFull    = "full"
)

const (
	TaskAccessTargetEnvironment = "environment"
	TaskAccessTargetFolder      = "folder"
	TaskAccessTargetList        = "list"
	TaskAccessTargetTask        = "task"
)

// TaskEffectiveAccess is the canonical capability set returned by the backend.
// Clients must render from these flags instead of inferring privileges from an
// account role or from a resource's visibility.
type TaskEffectiveAccess struct {
	Level           string `json:"level"`
	CanView         bool   `json:"can_view"`
	CanComment      bool   `json:"can_comment"`
	CanEdit         bool   `json:"can_edit"`
	CanDelete       bool   `json:"can_delete"`
	CanArchive      bool   `json:"can_archive"`
	CanTrash        bool   `json:"can_trash"`
	CanRestore      bool   `json:"can_restore"`
	CanManageAccess bool   `json:"can_manage_access"`
	InheritedFrom   string `json:"inherited_from,omitempty"`
}

const (
	TaskLifecycleActive   = "active"
	TaskLifecycleArchived = "archived"
	TaskLifecycleTrash    = "trash"
)

func taskContainerLifecycle(archivedAt, deletedAt *time.Time) string {
	if deletedAt != nil {
		return TaskLifecycleTrash
	}
	if archivedAt != nil {
		return TaskLifecycleArchived
	}
	return TaskLifecycleActive
}

// taskAccessPresentation keeps the explicit ACL DTO aliases backed by the
// same actor-scoped capability object. `permissions` remains available for
// existing clients while the public Work contract can consume
// effective_access_level, can_manage_access and capabilities directly.
func taskAccessPresentation(access *TaskEffectiveAccess) (string, *bool, *TaskEffectiveAccess) {
	if access == nil {
		return "", nil, nil
	}
	canManageAccess := access.CanManageAccess
	return access.Level, &canManageAccess, access
}

// TaskContainerLifecycleConstraints are full-tree facts, separate from the
// actor-visible badge counts. They are never serialized: a private descendant
// may prevent a lifecycle action without disclosing its identity or count.
type TaskContainerLifecycleConstraints struct {
	HasRetainedTasks      bool
	HasOpenTasks          bool
	HasRetainedWorkEvents bool
	HasFutureWorkEvents   bool
	RestrictedDescendants bool
}

func applyTaskContainerLifecycleAccess(access *TaskEffectiveAccess, lifecycle string, immutable bool, taskCount, openTaskCount int, constraints *TaskContainerLifecycleConstraints) {
	if access == nil {
		return
	}
	retained, open, events, future, restricted := taskCount > 0, openTaskCount > 0, false, false, false
	if constraints != nil {
		retained = retained || constraints.HasRetainedTasks
		open = open || constraints.HasOpenTasks
		events, future, restricted = constraints.HasRetainedWorkEvents, constraints.HasFutureWorkEvents, constraints.RestrictedDescendants
	}
	managed := access.Level == TaskAccessFull && !immutable && !restricted
	access.CanArchive = managed && lifecycle == TaskLifecycleActive && !open && !future
	access.CanTrash = managed && lifecycle != TaskLifecycleTrash && !retained && !events
	access.CanRestore = managed && lifecycle != TaskLifecycleActive
	access.CanDelete = access.CanTrash
}

// TaskEnvironment is the top-level collaboration boundary inside one account.
// It intentionally does not replace accounts: one account owns any number of
// environments, each with its own hierarchy, workflows and access policy.
type TaskEnvironment struct {
	ID                   uuid.UUID            `json:"id"`
	AccountID            uuid.UUID            `json:"account_id"`
	Name                 string               `json:"name"`
	Description          string               `json:"description,omitempty"`
	Color                string               `json:"color"`
	Icon                 string               `json:"icon"`
	SortOrder            int                  `json:"sort_order"`
	Visibility           string               `json:"visibility"`
	DefaultAccessLevel   string               `json:"default_access_level"`
	IsDefault            bool                 `json:"is_default"`
	CreatedBy            *uuid.UUID           `json:"created_by,omitempty"`
	ArchivedAt           *time.Time           `json:"archived_at,omitempty"`
	DeletedAt            *time.Time           `json:"deleted_at,omitempty"`
	DeletedBy            *uuid.UUID           `json:"deleted_by,omitempty"`
	TrashOperationID     *uuid.UUID           `json:"-"`
	Lifecycle            string               `json:"lifecycle"`
	Version              int64                `json:"version"`
	AccessRevision       int64                `json:"access_revision"`
	CreatedAt            time.Time            `json:"created_at"`
	UpdatedAt            time.Time            `json:"updated_at"`
	EffectiveAccessLevel string               `json:"effective_access_level,omitempty"`
	CanManageAccess      *bool                `json:"can_manage_access,omitempty"`
	Capabilities         *TaskEffectiveAccess `json:"capabilities,omitempty"`
	Permissions          *TaskEffectiveAccess `json:"permissions,omitempty"`
	FolderCount          int                  `json:"folder_count"`
	ListCount            int                  `json:"list_count"`
	TaskCount            int                  `json:"task_count"`
	WhiteboardCount      int                  `json:"whiteboard_count"`
	OpenTaskCount        int                  `json:"open_task_count"`
	CompletedTaskCount   int                  `json:"completed_task_count"`
	CancelledTaskCount   int                  `json:"cancelled_task_count"`

	LifecycleConstraints *TaskContainerLifecycleConstraints `json:"-"`
}

func (environment *TaskEnvironment) SetEffectiveAccess(access *TaskEffectiveAccess) {
	environment.EffectiveAccessLevel, environment.CanManageAccess, environment.Capabilities = taskAccessPresentation(access)
	environment.Permissions = access
}

func (environment *TaskEnvironment) SetLifecycle() {
	environment.Lifecycle = taskContainerLifecycle(environment.ArchivedAt, environment.DeletedAt)
	applyTaskContainerLifecycleAccess(environment.Capabilities, environment.Lifecycle, environment.IsDefault, environment.TaskCount, environment.OpenTaskCount, environment.LifecycleConstraints)
}

type TaskAccessGrant struct {
	UserID          uuid.UUID  `json:"user_id"`
	DisplayName     string     `json:"display_name,omitempty"`
	Username        string     `json:"username,omitempty"`
	AccessLevel     string     `json:"access_level"`
	CanManageAccess bool       `json:"can_manage_access"`
	CreatedBy       *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type TaskSharedResource struct {
	Type                 string               `json:"type"`
	ID                   uuid.UUID            `json:"id"`
	EnvironmentID        uuid.UUID            `json:"environment_id"`
	Name                 string               `json:"name"`
	Color                string               `json:"color,omitempty"`
	Icon                 string               `json:"icon,omitempty"`
	AccessMode           string               `json:"access_mode,omitempty"`
	EffectiveAccessLevel string               `json:"effective_access_level"`
	Capabilities         *TaskEffectiveAccess `json:"capabilities"`
}

// TaskList represents a named grouping for tasks
type TaskList struct {
	ID                   uuid.UUID            `json:"id"`
	AccountID            uuid.UUID            `json:"account_id"`
	EnvironmentID        uuid.UUID            `json:"environment_id"`
	FolderID             *uuid.UUID           `json:"folder_id,omitempty"`
	WorkflowID           *uuid.UUID           `json:"workflow_id,omitempty"`
	WorkflowInherited    bool                 `json:"workflow_inherited"`
	IsDefault            bool                 `json:"is_default"`
	Name                 string               `json:"name"`
	Description          string               `json:"description,omitempty"`
	Color                string               `json:"color,omitempty"`
	Icon                 string               `json:"icon"`
	SortOrder            int                  `json:"sort_order"`
	CreatedBy            uuid.UUID            `json:"created_by"`
	ArchivedAt           *time.Time           `json:"archived_at,omitempty"`
	ArchivedWithFolder   bool                 `json:"archived_with_folder"`
	DeletedAt            *time.Time           `json:"deleted_at,omitempty"`
	DeletedBy            *uuid.UUID           `json:"deleted_by,omitempty"`
	DeletedWithFolder    bool                 `json:"deleted_with_folder"`
	Lifecycle            string               `json:"lifecycle"`
	AccessMode           string               `json:"access_mode"`
	AccessRevision       int64                `json:"access_revision"`
	CreatedAt            time.Time            `json:"created_at"`
	UpdatedAt            time.Time            `json:"updated_at"`
	TaskCount            int                  `json:"task_count"`
	WhiteboardCount      int                  `json:"whiteboard_count"`
	OpenTaskCount        int                  `json:"open_task_count"`
	CompletedTaskCount   int                  `json:"completed_task_count"`
	CancelledTaskCount   int                  `json:"cancelled_task_count"`
	EffectiveAccessLevel string               `json:"effective_access_level,omitempty"`
	CanManageAccess      *bool                `json:"can_manage_access,omitempty"`
	Capabilities         *TaskEffectiveAccess `json:"capabilities,omitempty"`
	Permissions          *TaskEffectiveAccess `json:"permissions,omitempty"`

	LifecycleConstraints *TaskContainerLifecycleConstraints `json:"-"`
}

func (list *TaskList) SetEffectiveAccess(access *TaskEffectiveAccess) {
	list.EffectiveAccessLevel, list.CanManageAccess, list.Capabilities = taskAccessPresentation(access)
	list.Permissions = access
}

func (list *TaskList) SetLifecycle() {
	list.Lifecycle = taskContainerLifecycle(list.ArchivedAt, list.DeletedAt)
	applyTaskContainerLifecycleAccess(list.Capabilities, list.Lifecycle, list.IsDefault, list.TaskCount, list.OpenTaskCount, list.LifecycleConstraints)
}

// TaskTrashPolicy is the account-wide manual trash policy. A nil retention
// disables permanent deletion without changing what is already in Trash.
type TaskTrashPolicy struct {
	RetentionDays *int `json:"retention_days"`
	CanManage     bool `json:"can_manage"`
}

// TaskTrashContainer is a deleted environment, list or folder rendered by
// Clarin Work. Eligibility is derived only from Trash timestamps and policy.
type TaskTrashContainer struct {
	ID                 uuid.UUID  `json:"id"`
	Type               string     `json:"type"`
	Name               string     `json:"name"`
	Color              string     `json:"color"`
	Icon               string     `json:"icon"`
	DeletedAt          time.Time  `json:"deleted_at"`
	OriginalFolderID   *uuid.UUID `json:"original_folder_id,omitempty"`
	OriginalFolderName string     `json:"original_folder_name,omitempty"`
	ArchivedWithFolder bool       `json:"archived_with_folder,omitempty"`
	DeletedWithFolder  bool       `json:"deleted_with_folder"`
	ArchivedAt         *time.Time `json:"archived_at,omitempty"`
	Lifecycle          string     `json:"lifecycle"`
	Version            int64      `json:"version,omitempty"`
	ListCount          int        `json:"list_count"`
	TaskCount          int        `json:"task_count"`
	WhiteboardCount    int        `json:"whiteboard_count"`
	NextEligibleAt     *time.Time `json:"next_eligible_at,omitempty"`
	CanPurge           bool       `json:"can_purge"`
	CanRestore         bool       `json:"can_restore"`
	RestoreBlocked     bool       `json:"restore_blocked"`
}

type TaskTrashPurgeResult struct {
	Tasks        int `json:"tasks"`
	Lists        int `json:"lists"`
	Folders      int `json:"folders"`
	Environments int `json:"environments"`
	Whiteboards  int `json:"whiteboards"`
	// WhiteboardIDs is the exact transaction-locked purge set used only for
	// post-commit room invalidation. Purged identifiers are never serialized.
	WhiteboardIDs []uuid.UUID `json:"-"`
	ViewerUserIDs []uuid.UUID `json:"-"`
}

type TaskMediaGCJob struct {
	ID           uuid.UUID
	AccountID    uuid.UUID
	MediaAssetID uuid.UUID
	ObjectKey    string
	ClaimToken   uuid.UUID
}

// TaskWorkflow owns an ordered set of task statuses. Lists inherit their
// folder workflow unless they explicitly point at another one.
type TaskWorkflow struct {
	ID            uuid.UUID     `json:"id"`
	AccountID     uuid.UUID     `json:"account_id"`
	EnvironmentID uuid.UUID     `json:"environment_id"`
	Name          string        `json:"name"`
	IsDefault     bool          `json:"is_default"`
	CreatedBy     *uuid.UUID    `json:"created_by,omitempty"`
	CreatedAt     time.Time     `json:"created_at"`
	UpdatedAt     time.Time     `json:"updated_at"`
	Statuses      []*TaskStatus `json:"statuses"`
}

type TaskStatus struct {
	ID         uuid.UUID `json:"id"`
	AccountID  uuid.UUID `json:"account_id"`
	WorkflowID uuid.UUID `json:"workflow_id"`
	Name       string    `json:"name"`
	Color      string    `json:"color"`
	Category   string    `json:"category"`
	SortOrder  int       `json:"sort_order"`
	IsDefault  bool      `json:"is_default"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type TaskFolder struct {
	ID                   uuid.UUID            `json:"id"`
	AccountID            uuid.UUID            `json:"account_id"`
	EnvironmentID        uuid.UUID            `json:"environment_id"`
	WorkflowID           *uuid.UUID           `json:"workflow_id,omitempty"`
	WorkflowInherited    bool                 `json:"workflow_inherited"`
	Name                 string               `json:"name"`
	Description          string               `json:"description,omitempty"`
	Color                string               `json:"color"`
	Icon                 string               `json:"icon"`
	SortOrder            int                  `json:"sort_order"`
	CreatedBy            uuid.UUID            `json:"created_by"`
	ArchivedAt           *time.Time           `json:"archived_at,omitempty"`
	DeletedAt            *time.Time           `json:"deleted_at,omitempty"`
	DeletedBy            *uuid.UUID           `json:"deleted_by,omitempty"`
	Lifecycle            string               `json:"lifecycle"`
	AccessMode           string               `json:"access_mode"`
	AccessRevision       int64                `json:"access_revision"`
	CreatedAt            time.Time            `json:"created_at"`
	UpdatedAt            time.Time            `json:"updated_at"`
	TaskCount            int                  `json:"task_count"`
	WhiteboardCount      int                  `json:"whiteboard_count"`
	OpenTaskCount        int                  `json:"open_task_count"`
	CompletedTaskCount   int                  `json:"completed_task_count"`
	CancelledTaskCount   int                  `json:"cancelled_task_count"`
	Lists                []*TaskList          `json:"lists"`
	EffectiveAccessLevel string               `json:"effective_access_level,omitempty"`
	CanManageAccess      *bool                `json:"can_manage_access,omitempty"`
	Capabilities         *TaskEffectiveAccess `json:"capabilities,omitempty"`
	Permissions          *TaskEffectiveAccess `json:"permissions,omitempty"`

	LifecycleConstraints *TaskContainerLifecycleConstraints `json:"-"`
}

func (folder *TaskFolder) SetEffectiveAccess(access *TaskEffectiveAccess) {
	folder.EffectiveAccessLevel, folder.CanManageAccess, folder.Capabilities = taskAccessPresentation(access)
	folder.Permissions = access
}

func (folder *TaskFolder) SetLifecycle() {
	folder.Lifecycle = taskContainerLifecycle(folder.ArchivedAt, folder.DeletedAt)
	applyTaskContainerLifecycleAccess(folder.Capabilities, folder.Lifecycle, false, folder.TaskCount, folder.OpenTaskCount, folder.LifecycleConstraints)
}

// TaskHierarchyCounts is the canonical account-scoped count snapshot returned
// after task mutations. task_count remains the total active top-level count;
// open_task_count excludes completed and cancelled workflow categories.
type TaskHierarchyCounts struct {
	// Revision is the database-wide monotonic transaction revision assigned
	// after the canonical count query. It lets clients reject a delayed HTTP or
	// WebSocket snapshot without relying on wall-clock ordering.
	Revision           int64                     `json:"revision"`
	CapturedAt         time.Time                 `json:"captured_at"`
	TaskCount          int                       `json:"task_count"`
	OpenTaskCount      int                       `json:"open_task_count"`
	CompletedTaskCount int                       `json:"completed_task_count"`
	CancelledTaskCount int                       `json:"cancelled_task_count"`
	Lists              []TaskListCountSnapshot   `json:"lists"`
	Folders            []TaskFolderCountSnapshot `json:"folders"`
}

type TaskListCountSnapshot struct {
	ID                 uuid.UUID `json:"id"`
	TaskCount          int       `json:"task_count"`
	OpenTaskCount      int       `json:"open_task_count"`
	CompletedTaskCount int       `json:"completed_task_count"`
	CancelledTaskCount int       `json:"cancelled_task_count"`
}

type TaskFolderCountSnapshot struct {
	ID                 uuid.UUID `json:"id"`
	TaskCount          int       `json:"task_count"`
	OpenTaskCount      int       `json:"open_task_count"`
	CompletedTaskCount int       `json:"completed_task_count"`
	CancelledTaskCount int       `json:"cancelled_task_count"`
}

// Task represents a scheduled action (call, follow-up, meeting, reminder)
type Task struct {
	ID                       uuid.UUID   `json:"id"`
	AccountID                uuid.UUID   `json:"account_id"`
	CreatedBy                uuid.UUID   `json:"created_by"`
	AssignedTo               uuid.UUID   `json:"assigned_to"`
	Title                    string      `json:"title"`
	Description              string      `json:"description,omitempty"`
	Type                     string      `json:"type"` // call, whatsapp, meeting, reminder
	StartAt                  *time.Time  `json:"start_at,omitempty"`
	DueAt                    *time.Time  `json:"due_at,omitempty"`
	DueEndAt                 *time.Time  `json:"due_end_at,omitempty"`
	IsAllDay                 bool        `json:"is_all_day"`
	Priority                 string      `json:"priority"` // low, medium, high, urgent
	Status                   string      `json:"status"`   // pending, completed, overdue, cancelled
	StatusID                 *uuid.UUID  `json:"status_id,omitempty"`
	CompletedAt              *time.Time  `json:"completed_at,omitempty"`
	CompletedBy              *uuid.UUID  `json:"completed_by,omitempty"`
	LeadID                   *uuid.UUID  `json:"lead_id,omitempty"`
	EventID                  *uuid.UUID  `json:"event_id,omitempty"`
	ProgramID                *uuid.UUID  `json:"program_id,omitempty"`
	ContactID                *uuid.UUID  `json:"contact_id,omitempty"`
	ListID                   *uuid.UUID  `json:"list_id,omitempty"`
	EnvironmentID            *uuid.UUID  `json:"environment_id,omitempty"`
	AccessMode               string      `json:"access_mode"`
	ParentTaskID             *uuid.UUID  `json:"parent_task_id,omitempty"`
	Starred                  bool        `json:"starred"`
	SortOrder                int         `json:"sort_order"`
	Progress                 int         `json:"progress"`
	ProgressMode             string      `json:"progress_mode"`
	ManualProgress           int         `json:"manual_progress"`
	ProgressSource           string      `json:"progress_source"`
	IsMilestone              bool        `json:"is_milestone"`
	DeletedAt                *time.Time  `json:"deleted_at,omitempty"`
	DeletedBy                *uuid.UUID  `json:"deleted_by,omitempty"`
	Version                  int64       `json:"version"`
	RecurrenceRule           string      `json:"recurrence_rule,omitempty"`
	RecurrenceParentID       *uuid.UUID  `json:"recurrence_parent_id,omitempty"`
	ReminderMinutes          *int        `json:"reminder_minutes,omitempty"`
	Notes                    string      `json:"notes,omitempty"`
	Color                    *string     `json:"color,omitempty"`
	ResolvedColor            string      `json:"resolved_color"`
	ColorSource              string      `json:"color_source"`
	Placement                string      `json:"-"`
	CollaboratorIDs          []uuid.UUID `json:"-"`
	CollaboratorsSet         bool        `json:"-"`
	CollaboratorsActor       *uuid.UUID  `json:"-"`
	ConfirmParticipantGrants bool        `json:"-"`
	MutationActor            *uuid.UUID  `json:"-"`
	MutationOperationID      *uuid.UUID  `json:"-"`
	CreatePayloadHash        string      `json:"-"`
	CreateReplayed           bool        `json:"-"`
	CreatedAt                time.Time   `json:"created_at"`
	UpdatedAt                time.Time   `json:"updated_at"`

	// Populated on demand (JOINs)
	AssignedToName       string               `json:"assigned_to_name,omitempty"`
	CreatedByName        string               `json:"created_by_name,omitempty"`
	LeadName             string               `json:"lead_name,omitempty"`
	EventName            string               `json:"event_name,omitempty"`
	ProgramName          string               `json:"program_name,omitempty"`
	ContactName          string               `json:"contact_name,omitempty"`
	ListName             string               `json:"list_name,omitempty"`
	FolderID             *uuid.UUID           `json:"folder_id,omitempty"`
	FolderName           string               `json:"folder_name,omitempty"`
	StatusDetail         *TaskStatus          `json:"status_detail,omitempty"`
	Collaborators        []*TaskCollaborator  `json:"collaborators,omitempty"`
	EffectiveAccessLevel string               `json:"effective_access_level,omitempty"`
	CanManageAccess      *bool                `json:"can_manage_access,omitempty"`
	Capabilities         *TaskEffectiveAccess `json:"capabilities,omitempty"`
	Permissions          *TaskEffectiveAccess `json:"permissions,omitempty"`
	BreadcrumbsVisible   bool                 `json:"breadcrumbs_visible"`

	// Subtask counts (populated via subqueries)
	SubtaskCount    int `json:"subtask_count"`
	SubtaskDone     int `json:"subtask_done"`
	CommentCount    int `json:"comment_count"`
	AttachmentCount int `json:"attachment_count"`
}

const (
	WorkEventAvailabilityBusy = "busy"
	WorkEventAvailabilityFree = "free"
	WorkEventStatusScheduled  = "scheduled"
	WorkEventStatusCancelled  = "cancelled"
	WorkEventRSVPPending      = "pending"
	WorkEventRSVPAccepted     = "accepted"
	WorkEventRSVPTentative    = "tentative"
	WorkEventRSVPDeclined     = "declined"
)

// WorkEvent is a calendar-native item inside Clarin Work. It intentionally has
// no relationship with the CRM Event entity used for participants/campaigns.
type WorkEvent struct {
	ID               uuid.UUID             `json:"id"`
	AccountID        uuid.UUID             `json:"account_id"`
	ListID           uuid.UUID             `json:"-"`
	VisibleListID    *uuid.UUID            `json:"list_id,omitempty"`
	EnvironmentID    uuid.UUID             `json:"environment_id"`
	OrganizerID      uuid.UUID             `json:"organizer_id"`
	OrganizerName    string                `json:"organizer_name"`
	Title            string                `json:"title"`
	Description      string                `json:"description,omitempty"`
	Location         string                `json:"location,omitempty"`
	MeetingURL       string                `json:"meeting_url,omitempty"`
	Color            *string               `json:"color,omitempty"`
	ResolvedColor    string                `json:"resolved_color"`
	ColorSource      string                `json:"color_source"`
	ListColor        string                `json:"-"`
	Availability     string                `json:"availability"`
	IsAllDay         bool                  `json:"is_all_day"`
	StartAt          *time.Time            `json:"start_at,omitempty"`
	EndAt            *time.Time            `json:"end_at,omitempty"`
	StartDate        *string               `json:"start_date,omitempty"`
	EndDateExclusive *string               `json:"end_date_exclusive,omitempty"`
	Timezone         string                `json:"timezone"`
	RecurrenceRule   string                `json:"recurrence_rule,omitempty"`
	SeriesRootID     *uuid.UUID            `json:"series_root_id,omitempty"`
	Status           string                `json:"status"`
	CancelledAt      *time.Time            `json:"cancelled_at,omitempty"`
	CancelledBy      *uuid.UUID            `json:"cancelled_by,omitempty"`
	DeletedAt        *time.Time            `json:"deleted_at,omitempty"`
	DeletedBy        *uuid.UUID            `json:"deleted_by,omitempty"`
	Version          int64                 `json:"version"`
	OperationID      *uuid.UUID            `json:"operation_id,omitempty"`
	CreatedBy        uuid.UUID             `json:"created_by"`
	CreatedAt        time.Time             `json:"created_at"`
	UpdatedAt        time.Time             `json:"updated_at"`
	ListName         string                `json:"list_name,omitempty"`
	FolderID         *uuid.UUID            `json:"folder_id,omitempty"`
	FolderName       string                `json:"folder_name,omitempty"`
	ListVisible      bool                  `json:"list_visible"`
	ActorRSVP        string                `json:"actor_rsvp,omitempty"`
	Attendees        []*WorkEventAttendee  `json:"attendees"`
	Capabilities     WorkEventCapabilities `json:"capabilities"`
	AttendeesSet     bool                  `json:"-"`
}

type WorkEventAttendee struct {
	UserID          uuid.UUID `json:"user_id"`
	DisplayName     string    `json:"display_name"`
	Username        string    `json:"username"`
	AttendanceType  string    `json:"attendance_type"`
	RSVP            string    `json:"rsvp"`
	ReminderMinutes *int      `json:"reminder_minutes,omitempty"`
	Version         int64     `json:"version"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type WorkEventCapabilities struct {
	CanView        bool `json:"can_view"`
	CanEdit        bool `json:"can_edit"`
	CanInvite      bool `json:"can_invite"`
	CanCancel      bool `json:"can_cancel"`
	CanTrash       bool `json:"can_trash"`
	CanRestore     bool `json:"can_restore"`
	CanPurge       bool `json:"can_purge"`
	CanRespond     bool `json:"can_respond"`
	CanSetReminder bool `json:"can_set_reminder"`
}

type WorkEventOccurrence struct {
	Event            *WorkEvent `json:"event"`
	SeriesID         uuid.UUID  `json:"series_id"`
	OccurrenceKey    string     `json:"occurrence_key"`
	StartAt          *time.Time `json:"start_at,omitempty"`
	EndAt            *time.Time `json:"end_at,omitempty"`
	StartDate        *string    `json:"start_date,omitempty"`
	EndDateExclusive *string    `json:"end_date_exclusive,omitempty"`
	IsException      bool       `json:"is_exception"`
	OverrideVersion  int64      `json:"override_version,omitempty"`
}

type WorkEventReminderJob struct {
	ID            uuid.UUID  `json:"id"`
	AccountID     uuid.UUID  `json:"account_id"`
	EventID       uuid.UUID  `json:"event_id"`
	OccurrenceKey string     `json:"occurrence_key"`
	UserID        uuid.UUID  `json:"user_id"`
	ReminderAt    time.Time  `json:"reminder_at"`
	Title         string     `json:"title"`
	StartAt       *time.Time `json:"start_at,omitempty"`
	StartDate     *string    `json:"start_date,omitempty"`
}

func (task *Task) SetEffectiveAccess(access *TaskEffectiveAccess) {
	task.EffectiveAccessLevel, task.CanManageAccess, task.Capabilities = taskAccessPresentation(access)
	task.Permissions = access
}

// TaskSavedView is a private, account-scoped task view owned by one user.
// Filters stay as JSON so the UI can evolve its filter vocabulary without a
// schema migration while the owner/account boundary remains relational.
type TaskSavedView struct {
	ID                 uuid.UUID       `json:"id"`
	AccountID          uuid.UUID       `json:"account_id"`
	UserID             uuid.UUID       `json:"user_id"`
	Name               string          `json:"name"`
	ScopeType          string          `json:"scope_type"`
	ScopeID            *uuid.UUID      `json:"scope_id,omitempty"`
	ViewMode           string          `json:"view_mode"`
	Filters            json.RawMessage `json:"filters"`
	CollapsedStatusIDs []string        `json:"collapsed_status_ids"`
	GroupBy            string          `json:"group_by"`
	GroupDirection     string          `json:"group_direction"`
	CollapsedGroupKeys []string        `json:"collapsed_group_keys"`
	IsDefault          bool            `json:"is_default"`
	CreatedAt          time.Time       `json:"created_at"`
	UpdatedAt          time.Time       `json:"updated_at"`
}

type TaskCollaborator struct {
	UserID      uuid.UUID `json:"user_id"`
	DisplayName string    `json:"display_name"`
	Username    string    `json:"username"`
	CreatedAt   time.Time `json:"created_at"`
}

type TaskDependency struct {
	ID                uuid.UUID  `json:"id"`
	AccountID         uuid.UUID  `json:"account_id"`
	PredecessorTaskID uuid.UUID  `json:"predecessor_task_id"`
	SuccessorTaskID   uuid.UUID  `json:"successor_task_id"`
	DependencyType    string     `json:"dependency_type"`
	LagMinutes        int        `json:"lag_minutes"`
	PredecessorTitle  string     `json:"predecessor_title,omitempty"`
	SuccessorTitle    string     `json:"successor_title,omitempty"`
	CreatedBy         *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
}

type TaskComment struct {
	ID          uuid.UUID             `json:"id"`
	AccountID   uuid.UUID             `json:"account_id"`
	TaskID      uuid.UUID             `json:"task_id"`
	AuthorID    uuid.UUID             `json:"author_id"`
	AuthorName  string                `json:"author_name"`
	Body        string                `json:"body"`
	EditedAt    *time.Time            `json:"edited_at,omitempty"`
	CreatedAt   time.Time             `json:"created_at"`
	UpdatedAt   time.Time             `json:"updated_at"`
	Mentions    []*TaskCommentMention `json:"mentions"`
	Attachments []*TaskAttachment     `json:"attachments"`
	CanEdit     bool                  `json:"can_edit"`
	CanDelete   bool                  `json:"can_delete"`
}

type TaskCommentMention struct {
	UserID      uuid.UUID `json:"user_id"`
	DisplayName string    `json:"display_name"`
	Username    string    `json:"username"`
}

type TaskActivity struct {
	ID        uuid.UUID       `json:"id"`
	AccountID uuid.UUID       `json:"account_id"`
	TaskID    uuid.UUID       `json:"task_id"`
	ActorID   *uuid.UUID      `json:"actor_id,omitempty"`
	ActorName string          `json:"actor_name,omitempty"`
	Action    string          `json:"action"`
	Metadata  json.RawMessage `json:"metadata"`
	CreatedAt time.Time       `json:"created_at"`
}

type TaskAttachment struct {
	ID           uuid.UUID              `json:"id"`
	AccountID    uuid.UUID              `json:"account_id"`
	TaskID       uuid.UUID              `json:"task_id"`
	MediaAssetID uuid.UUID              `json:"media_asset_id"`
	Filename     string                 `json:"filename"`
	ContentType  string                 `json:"content_type"`
	MediaType    string                 `json:"media_type"`
	SizeBytes    int64                  `json:"size_bytes"`
	URL          string                 `json:"url"`
	Preview      *TaskAttachmentPreview `json:"preview,omitempty"`
	UploadedBy   *uuid.UUID             `json:"uploaded_by,omitempty"`
	CreatedAt    time.Time              `json:"created_at"`
}

type TaskAttachmentPreview struct {
	ID                uuid.UUID  `json:"id"`
	AccountID         uuid.UUID  `json:"account_id"`
	TaskID            uuid.UUID  `json:"task_id"`
	AttachmentID      uuid.UUID  `json:"attachment_id"`
	Kind              string     `json:"kind"`
	Status            string     `json:"status"`
	DerivativeAssetID *uuid.UUID `json:"derivative_asset_id,omitempty"`
	URL               string     `json:"url,omitempty"`
	PageCount         int        `json:"page_count"`
	Error             string     `json:"error,omitempty"`
	Version           int64      `json:"version"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

type TaskAttachmentComment struct {
	ID             uuid.UUID             `json:"id"`
	AccountID      uuid.UUID             `json:"account_id"`
	TaskID         uuid.UUID             `json:"task_id"`
	AttachmentID   uuid.UUID             `json:"attachment_id"`
	ParentID       *uuid.UUID            `json:"parent_id,omitempty"`
	AuthorID       uuid.UUID             `json:"author_id"`
	AuthorName     string                `json:"author_name"`
	Body           string                `json:"body"`
	Anchor         json.RawMessage       `json:"anchor"`
	ResolvedAt     *time.Time            `json:"resolved_at,omitempty"`
	ResolvedBy     *uuid.UUID            `json:"resolved_by,omitempty"`
	ResolvedByName string                `json:"resolved_by_name,omitempty"`
	EditedAt       *time.Time            `json:"edited_at,omitempty"`
	Deleted        bool                  `json:"deleted"`
	Version        int64                 `json:"version"`
	CreatedAt      time.Time             `json:"created_at"`
	UpdatedAt      time.Time             `json:"updated_at"`
	CanEdit        bool                  `json:"can_edit"`
	CanDelete      bool                  `json:"can_delete"`
	CanResolve     bool                  `json:"can_resolve"`
	Mentions       []*TaskCommentMention `json:"mentions"`
}

// TaskReminder represents a scheduled reminder for a task
type TaskReminder struct {
	ID          uuid.UUID  `json:"id"`
	TaskID      uuid.UUID  `json:"task_id"`
	AccountID   uuid.UUID  `json:"account_id"`
	AssignedTo  uuid.UUID  `json:"assigned_to"`
	ReminderAt  time.Time  `json:"reminder_at"`
	Delivered   bool       `json:"delivered"`
	DeliveredAt *time.Time `json:"delivered_at,omitempty"`
}

// Subtask represents a sub-item within a task
type Subtask struct {
	ID          uuid.UUID  `json:"id"`
	TaskID      uuid.UUID  `json:"task_id"`
	AccountID   uuid.UUID  `json:"account_id"`
	Title       string     `json:"title"`
	Completed   bool       `json:"completed"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	SortOrder   int        `json:"sort_order"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// Task type constants
const (
	TaskTypeCall     = "call"
	TaskTypeWhatsApp = "whatsapp"
	TaskTypeMeeting  = "meeting"
	TaskTypeReminder = "reminder"
)

const (
	TaskStatusCategoryNotStarted = "not_started"
	TaskStatusCategoryActive     = "active"
	TaskStatusCategoryDone       = "done"
	TaskStatusCategoryCancelled  = "cancelled"
)

// Task priority constants
const (
	TaskPriorityLow    = "low"
	TaskPriorityMedium = "medium"
	TaskPriorityHigh   = "high"
	TaskPriorityUrgent = "urgent"
)

// Task status constants
const (
	TaskStatusPending   = "pending"
	TaskStatusCompleted = "completed"
	TaskStatusOverdue   = "overdue"
	TaskStatusCancelled = "cancelled"
)

// EventFilter defines filter options for listing events
type EventFilter struct {
	SortBy           string
	SortDirection    string
	Search           string
	Status           string
	ExcludeCancelled bool   // Applies only when no specific status is selected.
	FolderFilter     string // "": all events, "root": folder_id IS NULL, "<uuid>": specific folder
	DateFrom         *time.Time
	DateTo           *time.Time
	Limit            int
	Offset           int
}

// InteractionFilter defines filter options for listing interactions
type InteractionFilter struct {
	ContactID     *uuid.UUID
	EventID       *uuid.UUID
	ParticipantID *uuid.UUID
	Type          string
	Limit         int
	Offset        int
}

// QuickReply represents a canned/predefined response
type QuickReply struct {
	Items         []QuickReplyItem       `json:"items"`
	ID            uuid.UUID              `json:"id"`
	AccountID     uuid.UUID              `json:"account_id"`
	Shortcut      string                 `json:"shortcut"`
	Title         string                 `json:"title"`
	Body          string                 `json:"body"`
	MediaURL      string                 `json:"media_url"`
	MediaType     string                 `json:"media_type"`
	MediaFilename string                 `json:"media_filename"`
	Attachments   []QuickReplyAttachment `json:"attachments"`
	CreatedAt     time.Time              `json:"created_at"`
	UpdatedAt     time.Time              `json:"updated_at"`
}

// QuickReplyAttachment represents a media attachment for a quick reply (up to 5)
type QuickReplyAttachment struct {
	ID            uuid.UUID  `json:"id"`
	QuickReplyID  uuid.UUID  `json:"quick_reply_id"`
	AccountID     uuid.UUID  `json:"account_id"`
	MediaAssetID  *uuid.UUID `json:"media_asset_id,omitempty"`
	MediaURL      string     `json:"media_url"`
	MediaType     string     `json:"media_type"`
	MediaFilename string     `json:"media_filename"`
	Caption       string     `json:"caption"`
	Position      int        `json:"position"`
}

// Default campaign settings (anti-ban)
func DefaultCampaignSettings() map[string]interface{} {
	return map[string]interface{}{
		"min_delay_seconds":   8,
		"max_delay_seconds":   15,
		"batch_size":          25,
		"batch_pause_minutes": 2,
		"daily_limit":         1000,
		"active_hours_start":  "07:00",
		"active_hours_end":    "22:00",
		"randomize_message":   true,
		"simulate_typing":     true,
	}
}

// --- Programs (Courses, Workshops, etc.) ---

// ProgramFolder represents a folder for organising programs
type ProgramFolder struct {
	ID        uuid.UUID  `json:"id"`
	AccountID uuid.UUID  `json:"account_id"`
	ParentID  *uuid.UUID `json:"parent_id,omitempty"`
	Name      string     `json:"name"`
	Color     string     `json:"color"`
	Icon      string     `json:"icon"`
	Position  int        `json:"position"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`

	// Populated on demand
	ProgramCount int `json:"program_count,omitempty"`
}

// Program represents an educational program, course, or workshop
type Program struct {
	AvatarMediaAssetID *uuid.UUID `json:"avatar_media_asset_id,omitempty"`
	AvatarURL          *string    `json:"avatar_url,omitempty"`
	AvatarRevision     int64      `json:"avatar_revision"`
	AvatarUpdatedAt    *time.Time `json:"avatar_updated_at,omitempty"`
	ArchivedFromStatus *string    `json:"archived_from_status,omitempty"`
	ID                 uuid.UUID  `json:"id"`
	AccountID          uuid.UUID  `json:"account_id"`
	FolderID           *uuid.UUID `json:"folder_id,omitempty"`
	Type               string     `json:"type"` // course; event is read-only legacy compatibility
	Name               string     `json:"name"`
	Description        *string    `json:"description,omitempty"`
	Status             string     `json:"status"` // active, completed, archived
	Color              string     `json:"color"`
	CreatedBy          *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	// HealthViewColumns stores the configurable columns shown in the Program
	// health roster. Participant identity and actions are intentionally fixed.
	HealthViewColumns []string   `json:"health_view_columns"`
	ExpectedUpdatedAt *time.Time `json:"-"`

	// Schedule fields for recurring sessions (course type)
	ScheduleStartDate *time.Time `json:"schedule_start_date,omitempty"`
	ScheduleEndDate   *time.Time `json:"schedule_end_date,omitempty"`
	ScheduleDays      []int      `json:"schedule_days,omitempty"`       // 0=Sun, 1=Mon, ..., 6=Sat
	ScheduleStartTime *string    `json:"schedule_start_time,omitempty"` // "HH:MM" format
	ScheduleEndTime   *string    `json:"schedule_end_time,omitempty"`   // "HH:MM" format

	// Legacy event-type fields are retained only for audited migration and
	// compatibility redirects into the independent Events module.
	PipelineID     *uuid.UUID `json:"pipeline_id,omitempty"`
	TagFormula     string     `json:"tag_formula,omitempty"`
	TagFormulaMode string     `json:"tag_formula_mode,omitempty"` // OR, AND
	TagFormulaType string     `json:"tag_formula_type,omitempty"` // simple, advanced
	EventDate      *time.Time `json:"event_date,omitempty"`
	EventEnd       *time.Time `json:"event_end,omitempty"`
	Location       *string    `json:"location,omitempty"`

	// Populated on demand
	ParticipantCount      int            `json:"participant_count"`
	SessionCount          int            `json:"session_count"`
	PipelineName          *string        `json:"pipeline_name,omitempty"`
	StageCounts           map[string]int `json:"stage_counts,omitempty"`
	MigratedEventID       *uuid.UUID     `json:"migrated_event_id,omitempty"`
	EventRetirementStatus *string        `json:"event_retirement_status,omitempty"`
	EventRetirementReason *string        `json:"event_retirement_reason,omitempty"`
}

// ProgramParticipant represents a contact enrolled in a program
type ProgramParticipant struct {
	WhatsAppHandle
	ID        uuid.UUID `json:"id"`
	ProgramID uuid.UUID `json:"program_id"`
	ContactID uuid.UUID `json:"contact_id"`
	// LeadID is retained for legacy database rows but is intentionally not part
	// of the participant API: a program participant is always a Contact.
	LeadID             *uuid.UUID `json:"-"`
	StageID            *uuid.UUID `json:"stage_id,omitempty"`
	Status             string     `json:"status"` // active, dropped, completed
	EnrolledAt         time.Time  `json:"enrolled_at"`
	DroppedAt          *time.Time `json:"dropped_at,omitempty"`
	DropReason         string     `json:"drop_reason,omitempty"`
	DropNotes          string     `json:"drop_notes,omitempty"`
	CompletedAt        *time.Time `json:"completed_at,omitempty"`
	TransferredToLevel string     `json:"transferred_to_level,omitempty"`
	TransferredAt      *time.Time `json:"transferred_at,omitempty"`
	AutoTagSync        bool       `json:"auto_tag_sync"`

	// Populated on demand
	ContactName    string  `json:"contact_name,omitempty"`
	ContactPhone   *string `json:"contact_phone,omitempty"`
	AvatarURL      *string `json:"avatar_url,omitempty"`
	AvatarRevision int64   `json:"avatar_revision"`
	StageName      *string `json:"stage_name,omitempty"`
	StageColor     *string `json:"stage_color,omitempty"`
}

// Course is a reusable class plan that can be assigned to one or more
// course-type programs. Position is populated when the course is returned as
// part of a program's academic configuration.
type Course struct {
	ID               uuid.UUID `json:"id"`
	AccountID        uuid.UUID `json:"account_id"`
	Name             string    `json:"name"`
	Description      *string   `json:"description"`
	Status           string    `json:"status"` // active | archived
	Position         int       `json:"position"`
	UsageCount       int       `json:"usage_count"`
	TopicCount       int       `json:"topic_count"`
	ActiveTopicCount int       `json:"active_topic_count"`
	TopicPreview     []string  `json:"topic_preview"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
	// ExpectedUpdatedAt is supplied only by update commands so concurrent
	// editors cannot replace a newer aggregate with stale topics.
	ExpectedUpdatedAt *time.Time     `json:"-"`
	Topics            []*CourseTopic `json:"topics"`
}

// CourseTopic is an ordered topic within a reusable Course plan.
type CourseTopic struct {
	ID          uuid.UUID `json:"id"`
	AccountID   uuid.UUID `json:"account_id"`
	CourseID    uuid.UUID `json:"course_id"`
	Title       string    `json:"title"`
	Description *string   `json:"description"`
	Status      string    `json:"status"` // active | archived
	Position    int       `json:"position"`
	UsageCount  int       `json:"usage_count"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// ProgramInstructor links a Contact to a course-type program as an
// instructor. Contact remains the single identity source of truth.
type ProgramInstructor struct {
	ContactID      uuid.UUID `json:"contact_id"`
	ContactName    string    `json:"contact_name"`
	ContactPhone   *string   `json:"contact_phone"`
	AvatarURL      *string   `json:"avatar_url"`
	AvatarRevision int64     `json:"avatar_revision"`
	Position       int       `json:"position"`
}

// ProgramAcademicConfig contains the reusable class plans and instructor
// Contacts assigned to a course-type program.
type ProgramAcademicConfig struct {
	ProgramID   uuid.UUID            `json:"program_id"`
	UpdatedAt   time.Time            `json:"updated_at"`
	Courses     []*Course            `json:"courses"`
	Instructors []*ProgramInstructor `json:"instructors"`
}

// ProgramSession represents a single class or session within a program
type ProgramSession struct {
	ID                     uuid.UUID                  `json:"id"`
	ProgramID              uuid.UUID                  `json:"program_id"`
	Date                   time.Time                  `json:"date"`
	Title                  string                     `json:"title"`
	TitleProvided          bool                       `json:"-"`
	Topic                  *string                    `json:"topic,omitempty"`
	CourseTopicID          *uuid.UUID                 `json:"course_topic_id"`
	SessionType            string                     `json:"session_type"`         // regular | recovery
	StartTime              *string                    `json:"start_time,omitempty"` // "HH:MM" format
	EndTime                *string                    `json:"end_time,omitempty"`   // "HH:MM" format
	Location               *string                    `json:"location,omitempty"`
	CreatedAt              time.Time                  `json:"created_at"`
	UpdatedAt              time.Time                  `json:"updated_at"`
	CourseID               *uuid.UUID                 `json:"course_id"`
	CourseName             *string                    `json:"course_name"`
	CourseTopicTitle       *string                    `json:"course_topic_title"`
	Topics                 []*ProgramSessionTopic     `json:"topics"`
	ObservationCount       int                        `json:"observation_count"`
	PinnedObservationCount int                        `json:"pinned_observation_count"`
	ObservationPreview     *ProgramSessionObservation `json:"observation_preview,omitempty"`

	// Populated on demand
	AttendanceStats map[string]int `json:"attendance_stats,omitempty"`
}

// ProgramSessionObservation is a general class log entry. It is deliberately
// separate from participant attendance observations.
type ProgramSessionObservation struct {
	ID            uuid.UUID  `json:"id"`
	AccountID     uuid.UUID  `json:"-"`
	SessionID     uuid.UUID  `json:"session_id"`
	Notes         string     `json:"notes"`
	Formatted     bool       `json:"formatted,omitempty"`
	CreatedBy     *uuid.UUID `json:"created_by,omitempty"`
	CreatedByName *string    `json:"created_by_name,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	UpdatedBy     *uuid.UUID `json:"updated_by,omitempty"`
	UpdatedByName *string    `json:"updated_by_name,omitempty"`
	IsPinned      bool       `json:"is_pinned"`
	PinnedAt      *time.Time `json:"pinned_at,omitempty"`
	PinnedBy      *uuid.UUID `json:"pinned_by,omitempty"`
	CanEdit       bool       `json:"can_edit"`
	CanPin        bool       `json:"can_pin"`
	CanDelete     bool       `json:"can_delete"`
}

type ProgramSessionRosterEntry struct {
	ParticipantID       uuid.UUID                       `json:"participant_id"`
	ContactID           uuid.UUID                       `json:"contact_id"`
	ContactName         string                          `json:"contact_name"`
	ContactPhone        *string                         `json:"contact_phone,omitempty"`
	AvatarURL           *string                         `json:"avatar_url,omitempty"`
	AvatarRevision      int64                           `json:"avatar_revision"`
	ParticipationStatus string                          `json:"participation_status"`
	EnrolledAt          time.Time                       `json:"enrolled_at"`
	DroppedAt           *time.Time                      `json:"dropped_at,omitempty"`
	CompletedAt         *time.Time                      `json:"completed_at,omitempty"`
	AttendanceStatus    string                          `json:"attendance_status"`
	ObservationCount    int                             `json:"observation_count"`
	ObservationPreview  []*ProgramAttendanceObservation `json:"observation_preview"`
}

// ProgramSessionTopic is the immutable topic snapshot attached to a session.
// A session either contains one free topic or one course topic per course.
type ProgramSessionTopic struct {
	ID                 uuid.UUID  `json:"id"`
	AccountID          uuid.UUID  `json:"-"`
	SessionID          uuid.UUID  `json:"session_id"`
	Kind               string     `json:"kind"` // course | free
	CourseID           *uuid.UUID `json:"course_id,omitempty"`
	CourseTopicID      *uuid.UUID `json:"course_topic_id,omitempty"`
	CourseNameSnapshot *string    `json:"course_name,omitempty"`
	TopicTitleSnapshot string     `json:"title"`
	Position           int        `json:"position"`
	CreatedAt          time.Time  `json:"created_at"`
}

// ProgramAttendance represents a participant's attendance record for a session
type ProgramAttendance struct {
	ID                 uuid.UUID                       `json:"id"`
	SessionID          uuid.UUID                       `json:"session_id"`
	ParticipantID      uuid.UUID                       `json:"participant_id"`
	Status             string                          `json:"status"` // confirmed, present, absent, late; empty means unmarked
	ExpectedStatus     *string                         `json:"-"`
	Notes              *string                         `json:"notes,omitempty"`
	ObservationCount   int                             `json:"observation_count"`
	ObservationPreview []*ProgramAttendanceObservation `json:"observation_preview"`
	CreatedAt          time.Time                       `json:"created_at"`
	UpdatedAt          time.Time                       `json:"updated_at"`

	// Populated on demand
	ParticipantName  string  `json:"participant_name,omitempty"`
	ParticipantPhone *string `json:"participant_phone,omitempty"`
}

// ProgramAttendanceObservation is an account-scoped, session-specific note
// that also appears in the Contact interaction history.
type ProgramAttendanceObservation struct {
	ID            uuid.UUID  `json:"id"`
	Notes         string     `json:"notes"`
	Formatted     bool       `json:"formatted,omitempty"`
	CreatedBy     *uuid.UUID `json:"created_by,omitempty"`
	CreatedByName *string    `json:"created_by_name,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	SourceLabel   string     `json:"source_label"`
}

// ProgramParticipantAttendanceHistorySummary describes attendance only for
// sessions held while the Contact was enrolled in this program. An unmarked
// eligible session is pending; it is never silently treated as an absence.
type ProgramParticipantAttendanceHistorySummary struct {
	GoalPercent      int      `json:"goal_percent"`
	EligibleSessions int      `json:"eligible_sessions"`
	MarkedSessions   int      `json:"marked_sessions"`
	Pending          int      `json:"pending"`
	Present          int      `json:"present"`
	Absent           int      `json:"absent"`
	Late             int      `json:"late"`
	AttendanceRate   *float64 `json:"attendance_rate"`
	PunctualityRate  *float64 `json:"punctuality_rate"`
	Health           string   `json:"health"` // green | amber | red | no_data
}

// ProgramParticipantAttendanceHistorySession is one held session in a
// participant's timeline. Historical is internal routing metadata used to
// separate real records outside the enrollment window from eligible sessions.
type ProgramParticipantAttendanceHistorySession struct {
	Ordinal            int                           `json:"ordinal"`
	SessionID          uuid.UUID                     `json:"session_id"`
	Title              string                        `json:"title"`
	Date               string                        `json:"date"`
	StartTime          *string                       `json:"start_time,omitempty"`
	EndTime            *string                       `json:"end_time,omitempty"`
	SessionType        string                        `json:"session_type"`
	Topics             []*ProgramSessionTopic        `json:"topics"`
	Status             *string                       `json:"status"`
	ObservationCount   int                           `json:"observation_count"`
	ObservationPreview *ProgramAttendanceObservation `json:"observation_preview,omitempty"`

	// Cursor fields are never serialized. They make keyset pagination stable
	// even when several sessions share a date and start time.
	CursorDate      time.Time `json:"-"`
	CursorStartTime string    `json:"-"`
	CursorCreatedAt time.Time `json:"-"`
	Historical      bool      `json:"-"`
}

// ProgramParticipantAttendanceHistory is the canonical paginated response
// rendered at the end of a participant's Program detail.
type ProgramParticipantAttendanceHistory struct {
	Summary            ProgramParticipantAttendanceHistorySummary    `json:"summary"`
	Sessions           []*ProgramParticipantAttendanceHistorySession `json:"sessions"`
	HistoricalSessions []*ProgramParticipantAttendanceHistorySession `json:"historical_sessions"`
	NextCursor         string                                        `json:"next_cursor,omitempty"`
}

// Attendance status constants
const (
	AttendanceStatusConfirmed = "confirmed"
	AttendanceStatusPresent   = "present"
	AttendanceStatusAbsent    = "absent"
	AttendanceStatusLate      = "late"
)

// ProgramAttendanceStatusConflict is returned when an attendance draft was
// based on a status that changed before the batch could be committed.
type ProgramAttendanceStatusConflict struct {
	ParticipantID uuid.UUID `json:"participant_id"`
	CurrentStatus string    `json:"current_status"`
}

// ProgramGoal stores attendance and transfer targets for a cuenta or one group.
type ProgramGoal struct {
	ID                    uuid.UUID  `json:"id"`
	AccountID             uuid.UUID  `json:"account_id"`
	ProgramID             *uuid.UUID `json:"program_id,omitempty"`
	AttendanceGoalPercent int        `json:"attendance_goal_percent"`
	TransferGoalPercent   int        `json:"transfer_goal_percent"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`
}

// ProgramParticipantNote is the course bitacora for a contact inside a group.
type ProgramParticipantNote struct {
	ID            uuid.UUID  `json:"id"`
	AccountID     uuid.UUID  `json:"account_id"`
	ProgramID     uuid.UUID  `json:"program_id"`
	ParticipantID uuid.UUID  `json:"participant_id"`
	ContactID     uuid.UUID  `json:"contact_id"`
	SessionID     *uuid.UUID `json:"session_id,omitempty"`
	Type          string     `json:"type"`
	Note          string     `json:"note"`
	Outcome       string     `json:"outcome,omitempty"`
	FollowUpAt    *time.Time `json:"follow_up_at,omitempty"`
	CreatedBy     *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`

	ParticipantName string `json:"participant_name,omitempty"`
	CreatedByName   string `json:"created_by_name,omitempty"`
}

type ProgramHealthParticipant struct {
	WhatsAppHandle
	ParticipantID      uuid.UUID  `json:"participant_id"`
	ContactID          uuid.UUID  `json:"contact_id"`
	Name               string     `json:"name"`
	Phone              *string    `json:"phone,omitempty"`
	AvatarURL          *string    `json:"avatar_url,omitempty"`
	AvatarRevision     int64      `json:"avatar_revision"`
	Status             string     `json:"status"`
	EnrolledAt         string     `json:"enrolled_at"`
	Health             string     `json:"health"`
	AttendanceRate     *float64   `json:"attendance_rate"`
	Present            int        `json:"present"`
	Late               int        `json:"late"`
	Absent             int        `json:"absent"`
	Excused            int        `json:"excused"`
	EligibleSessions   int        `json:"eligible_sessions"`
	MarkedSessions     int        `json:"marked_sessions"`
	Pending            int        `json:"pending"`
	RecoverySessions   int        `json:"recovery_sessions"`
	NotesCount         int        `json:"notes_count"`
	LastNoteAt         *time.Time `json:"last_note_at,omitempty"`
	TransferredToLevel string     `json:"transferred_to_level,omitempty"`
	Reasons            []string   `json:"reasons"`
}

type ProgramSessionAttendanceStat struct {
	SessionID uuid.UUID `json:"session_id"`
	Title     string    `json:"title"`
	Topic     string    `json:"topic"`
	Date      string    `json:"date"`
	Confirmed int       `json:"confirmed"`
	Present   int       `json:"present"`
	Absent    int       `json:"absent"`
	Late      int       `json:"late"`
	Excused   int       `json:"excused"`
}

type ProgramParticipantAttendanceStat struct {
	ParticipantID  uuid.UUID `json:"participant_id"`
	Name           string    `json:"name"`
	Present        int       `json:"present"`
	Absent         int       `json:"absent"`
	Late           int       `json:"late"`
	Excused        int       `json:"excused"`
	TotalSessions  int       `json:"total_sessions"`
	MarkedSessions int       `json:"marked_sessions"`
	Pending        int       `json:"pending"`
	Rate           *float64  `json:"rate"`
}

type ProgramHealthSummary struct {
	ProgramID             uuid.UUID                   `json:"program_id"`
	AsOfDate              string                      `json:"as_of_date"`
	AttendanceGoalPercent int                         `json:"attendance_goal_percent"`
	TransferGoalPercent   int                         `json:"transfer_goal_percent"`
	ParticipantCount      int                         `json:"participant_count"`
	ActiveCount           int                         `json:"active_count"`
	CompletedCount        int                         `json:"completed_count"`
	DroppedCount          int                         `json:"dropped_count"`
	TransferredCount      int                         `json:"transferred_count"`
	SessionCount          int                         `json:"session_count"`
	RecoverySessionCount  int                         `json:"recovery_session_count"`
	AttendanceRate        *float64                    `json:"attendance_rate"`
	TransferRate          float64                     `json:"transfer_rate"`
	Health                string                      `json:"health"`
	Reasons               []string                    `json:"reasons"`
	Participants          []*ProgramHealthParticipant `json:"participants"`
}

type ProgramDashboardGroup struct {
	ProgramID             uuid.UUID `json:"program_id"`
	Name                  string    `json:"name"`
	Status                string    `json:"status"`
	Color                 string    `json:"color"`
	ParticipantCount      int       `json:"participant_count"`
	ActiveCount           int       `json:"active_count"`
	CompletedCount        int       `json:"completed_count"`
	DroppedCount          int       `json:"dropped_count"`
	TransferredCount      int       `json:"transferred_count"`
	SessionCount          int       `json:"session_count"`
	AttendanceRate        *float64  `json:"attendance_rate"`
	TransferRate          float64   `json:"transfer_rate"`
	AttendanceGoalPercent int       `json:"attendance_goal_percent"`
	TransferGoalPercent   int       `json:"transfer_goal_percent"`
	AtRiskCount           int       `json:"at_risk_count"`
	Health                string    `json:"health"`
}

type ProgramDashboardSummary struct {
	From                  *time.Time               `json:"from,omitempty"`
	To                    *time.Time               `json:"to,omitempty"`
	AttendanceGoalPercent int                      `json:"attendance_goal_percent"`
	TransferGoalPercent   int                      `json:"transfer_goal_percent"`
	ProgramCount          int                      `json:"program_count"`
	ActiveProgramCount    int                      `json:"active_program_count"`
	ParticipantCount      int                      `json:"participant_count"`
	CompletedCount        int                      `json:"completed_count"`
	DroppedCount          int                      `json:"dropped_count"`
	TransferredCount      int                      `json:"transferred_count"`
	AttendanceRate        *float64                 `json:"attendance_rate"`
	TransferRate          float64                  `json:"transfer_rate"`
	GroupsBelowGoal       int                      `json:"groups_below_goal"`
	CriticalParticipants  int                      `json:"critical_participants"`
	Groups                []*ProgramDashboardGroup `json:"groups"`
}

// WhatsAppCheckResult represents the result of checking if a phone is on WhatsApp
type WhatsAppCheckResult struct {
	Phone        string `json:"phone"`
	IsOnWhatsApp bool   `json:"is_on_whatsapp"`
	JID          string `json:"jid,omitempty"`
	VerifiedName string `json:"verified_name,omitempty"`
}

// WhatsAppStatus is an account-scoped record of a status published by the
// selected device. Contact statuses are deliberately not persisted.
type WhatsAppStatus struct {
	ID                uuid.UUID  `json:"id"`
	AccountID         uuid.UUID  `json:"account_id"`
	DeviceID          uuid.UUID  `json:"device_id"`
	WhatsAppMessageID *string    `json:"whatsapp_message_id,omitempty"`
	Source            string     `json:"source"`
	Kind              string     `json:"kind"`
	Text              *string    `json:"text,omitempty"`
	Caption           *string    `json:"caption,omitempty"`
	BackgroundARGB    *int64     `json:"background_argb,omitempty"`
	FontStyle         *int       `json:"font_style,omitempty"`
	MediaURL          *string    `json:"media_url,omitempty"`
	MediaMimetype     *string    `json:"media_mimetype,omitempty"`
	MediaSize         *int64     `json:"media_size,omitempty"`
	MediaAssetID      *uuid.UUID `json:"media_asset_id,omitempty"`
	Status            string     `json:"status"`
	ErrorMessage      *string    `json:"error_message,omitempty"`
	Privacy           *string    `json:"privacy,omitempty"`
	SentAt            *time.Time `json:"sent_at,omitempty"`
	ExpiresAt         time.Time  `json:"expires_at"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	ViewCount         int        `json:"view_count"`
}

// WhatsAppStatusView is an account/device-scoped read or played receipt for
// one of the device owner's statuses. Viewer identity is linked to an existing
// Contact when possible, but receipt processing never creates CRM entities.
type WhatsAppStatusView struct {
	ID           uuid.UUID  `json:"id"`
	AccountID    uuid.UUID  `json:"account_id"`
	DeviceID     uuid.UUID  `json:"device_id"`
	StatusID     uuid.UUID  `json:"status_id"`
	ViewerJID    string     `json:"viewer_jid"`
	ContactID    *uuid.UUID `json:"contact_id,omitempty"`
	ViewerName   *string    `json:"viewer_name,omitempty"`
	ViewerPhone  *string    `json:"viewer_phone,omitempty"`
	ViewerAvatar *string    `json:"viewer_avatar,omitempty"`
	ReceiptType  string     `json:"receipt_type"`
	ViewedAt     time.Time  `json:"viewed_at"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// ── Event Logbooks (Bitácora) ──────────────────────────────────────────

// EventLogbook represents a snapshot of an event's state on a specific date
type EventLogbook struct {
	ID                uuid.UUID              `json:"id"`
	EventID           uuid.UUID              `json:"event_id"`
	AccountID         uuid.UUID              `json:"account_id"`
	Date              time.Time              `json:"date"`
	Title             string                 `json:"title"`
	Status            string                 `json:"status"` // pending, active, completed
	GeneralNotes      string                 `json:"general_notes"`
	StageSnapshot     map[string]interface{} `json:"stage_snapshot"`
	TotalParticipants int                    `json:"total_participants"`
	CapturedAt        *time.Time             `json:"captured_at,omitempty"`
	CreatedBy         *uuid.UUID             `json:"created_by,omitempty"`
	CapturedFilter    json.RawMessage        `json:"captured_filter,omitempty"`
	SavedFilter       json.RawMessage        `json:"saved_filter,omitempty"`
	CreatedAt         time.Time              `json:"created_at"`
	UpdatedAt         time.Time              `json:"updated_at"`

	Version           int64      `json:"version"`
	CapturedBy        *uuid.UUID `json:"captured_by,omitempty"`
	CompletedAt       *time.Time `json:"completed_at,omitempty"`
	CompletedBy       *uuid.UUID `json:"completed_by,omitempty"`
	EntriesNextCursor string     `json:"entries_next_cursor,omitempty"`
	// Populated on demand
	Entries       []*EventLogbookEntry `json:"entries,omitempty"`
	CreatedByName *string              `json:"created_by_name,omitempty"`
}

// EventLogbookEntry represents a participant's state snapshot in a logbook
type EventLogbookEntry struct {
	WhatsAppHandle
	ID              uuid.UUID  `json:"id"`
	LogbookID       uuid.UUID  `json:"logbook_id"`
	ParticipantID   uuid.UUID  `json:"participant_id"`
	StageID         *uuid.UUID `json:"stage_id,omitempty"`
	CaptureStageKey string     `json:"capture_stage_key"`
	StagePosition   *int       `json:"stage_position"`
	StageName       string     `json:"stage_name"`
	StageColor      string     `json:"stage_color"`
	Notes           string     `json:"notes"`
	CreatedAt       time.Time  `json:"created_at"`

	// Populated on demand
	ParticipantName  string  `json:"participant_name,omitempty"`
	ParticipantPhone *string `json:"participant_phone,omitempty"`
}

// Logbook status constants
const (
	LogbookStatusPending   = "pending"
	LogbookStatusActive    = "active"
	LogbookStatusCompleted = "completed"
)

// APIKey represents an API key for MCP / external integrations
type APIKey struct {
	ID          uuid.UUID  `json:"id"`
	AccountID   uuid.UUID  `json:"account_id"`
	Name        string     `json:"name"`
	KeyHash     string     `json:"-"`
	KeyPrefix   string     `json:"key_prefix"`
	Permissions string     `json:"permissions"`
	IsActive    bool       `json:"is_active"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// MCPEventsCheck is an administrative snapshot. It cannot grant access to events.
type MCPEventsCheck struct {
	State           string     `json:"state"`
	CheckedAt       time.Time  `json:"checked_at"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	LastDeliveredAt *time.Time `json:"last_delivered_at,omitempty"`
}

// MCPClient is a named connection owned by one account.
type MCPClient struct {
	ContactsOnly      bool     `json:"contacts_only"`
	ContactsConnected *bool    `json:"contacts_connected,omitempty"`
	ContactTools      []string `json:"contact_tools"`
	ContactRevision   int64    `json:"contact_revision"`
	DotConnectionRef  string   `json:"dot_connection_ref,omitempty"`
	MCPFilePolicy
	ChatGPTConnected       *bool              `json:"chatgpt_connected,omitempty"` // Only projected by the account dashboard.
	EventsCheck            *MCPEventsCheck    `json:"events_check,omitempty"`
	EventsEnabled          bool               `json:"events_enabled"`
	EventsGroupMentions    bool               `json:"events_group_mentions"`
	EventsAuthorizedPhone  string             `json:"events_authorized_phone"`
	EventsAuthorizedPhones []string           `json:"events_authorized_phones"`
	EventsRevision         int64              `json:"events_revision"`
	EventsRepliesOnly      bool               `json:"-"`
	NoticeMembersRevision  int64              `json:"notice_members_revision"`
	NoticeMembers          []MCPNoticeMember  `json:"notice_members"`
	NoticeProactive        bool               `json:"notice_proactive"`
	NoticeDelegated        bool               `json:"notice_delegated"`
	NoticeTeam             bool               `json:"notice_team"`
	NoticeRevision         int64              `json:"notice_revision"`
	EventsStatus           string             `json:"events_status"`
	EventsLastError        string             `json:"events_last_error,omitempty"`
	SendOnly               bool               `json:"send_only"`
	AccountID              uuid.UUID          `json:"account_id"`
	AllowSend              bool               `json:"allow_send"`
	SenderDeviceID         *uuid.UUID         `json:"sender_device_id,omitempty"`
	SenderEpochID          *uuid.UUID         `json:"sender_epoch_id,omitempty"`
	SenderPhone            string             `json:"sender_phone,omitempty"`
	SenderRevision         int64              `json:"-"`
	LineDeviceID           *uuid.UUID         `json:"line_device_id,omitempty"`
	LineEpochID            *uuid.UUID         `json:"line_epoch_id,omitempty"`
	LinePhone              string             `json:"line_phone,omitempty"`
	ID                     uuid.UUID          `json:"id"`
	Name                   string             `json:"name"`
	ClientKind             string             `json:"client_kind"`
	ScopeType              string             `json:"scope_type"`
	Status                 string             `json:"status"`
	TokenHash              string             `json:"-"`
	TokenPrefix            string             `json:"token_prefix"`
	OAuthRedirectURI       string             `json:"oauth_redirect_uri,omitempty"`
	OAuthClientID          string             `json:"oauth_client_id,omitempty"`
	CreatedByUserID        *uuid.UUID         `json:"created_by_user_id,omitempty"`
	CreatedAt              time.Time          `json:"created_at"`
	ActivatedAt            *time.Time         `json:"activated_at,omitempty"`
	LastSeenAt             *time.Time         `json:"last_seen_at,omitempty"`
	BlockedAt              *time.Time         `json:"blocked_at,omitempty"`
	BlockedReason          string             `json:"blocked_reason,omitempty"`
	ActiveSessions         int                `json:"active_sessions,omitempty"`
	AllowedAccounts        []MCPClientAccount `json:"allowed_accounts,omitempty"`
	AllowedAccountIDs      []uuid.UUID        `json:"-"`
}

// MCPOAuthCode is a short-lived authorization code for MCP OAuth.
type MCPOAuthCode struct {
	ContactRevision     *int64     `json:"-"`
	ReconnectBinding    []byte     `json:"-"`
	NoticeRevision      *int64     `json:"-"`
	ID                  uuid.UUID  `json:"id"`
	CodeHash            string     `json:"-"`
	ClientID            uuid.UUID  `json:"client_id"`
	RedirectURI         string     `json:"redirect_uri"`
	CodeChallenge       string     `json:"-"`
	CodeChallengeMethod string     `json:"-"`
	Resource            string     `json:"resource"`
	Scope               string     `json:"scope"`
	UserID              uuid.UUID  `json:"user_id"`
	ExpiresAt           time.Time  `json:"expires_at"`
	ConsumedAt          *time.Time `json:"consumed_at,omitempty"`
	IPHash              string     `json:"ip_hash,omitempty"`
	UserAgentHash       string     `json:"user_agent_hash,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
}

// MCPOAuthRefreshToken is a long-lived, single-use refresh token for MCP OAuth.
type MCPOAuthRefreshToken struct {
	ID         uuid.UUID  `json:"id"`
	TokenHash  string     `json:"-"`
	ClientID   uuid.UUID  `json:"client_id"`
	Resource   string     `json:"resource"`
	Scope      string     `json:"scope"`
	ExpiresAt  time.Time  `json:"expires_at"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

// MCPClientAccount is an account explicitly allowed for one MCP connection.
type MCPClientAccount struct {
	AccountID   uuid.UUID `json:"account_id"`
	AccountName string    `json:"account_name"`
	AccountSlug string    `json:"account_slug,omitempty"`
	IsActive    bool      `json:"is_active"`
}

// MCPSession represents a concrete MCP client session/endpoint.
type MCPSession struct {
	ContactTools    []string   `json:"contact_tools"`
	ID              uuid.UUID  `json:"id"`
	ClientID        uuid.UUID  `json:"client_id"`
	ClientName      string     `json:"client_name,omitempty"`
	Transport       string     `json:"transport"`
	SessionKeyHash  string     `json:"-"`
	IPHash          string     `json:"ip_hash,omitempty"`
	UserAgentHash   string     `json:"user_agent_hash,omitempty"`
	OriginHash      string     `json:"origin_hash,omitempty"`
	Status          string     `json:"status"`
	BlockReason     string     `json:"block_reason,omitempty"`
	FirstSeenAt     time.Time  `json:"first_seen_at"`
	LastSeenAt      time.Time  `json:"last_seen_at"`
	DisconnectedAt  *time.Time `json:"disconnected_at,omitempty"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	DotSubscription bool       `json:"dot_subscription,omitempty"`
}

// MCPAuditEvent captures auth and tool activity for MCP security review.
type MCPAuditEvent struct {
	ID            uuid.UUID      `json:"id"`
	ClientID      *uuid.UUID     `json:"client_id,omitempty"`
	ClientName    string         `json:"client_name,omitempty"`
	SessionID     *uuid.UUID     `json:"session_id,omitempty"`
	EventType     string         `json:"event_type"`
	ToolName      string         `json:"tool_name,omitempty"`
	AccountIDs    []string       `json:"account_ids,omitempty"`
	ResultCount   int            `json:"result_count,omitempty"`
	IPHash        string         `json:"ip_hash,omitempty"`
	UserAgentHash string         `json:"user_agent_hash,omitempty"`
	Metadata      map[string]any `json:"metadata,omitempty"`
	CreatedAt     time.Time      `json:"created_at"`
}

const (
	MCPClientKindChatGPT     = "chatgpt"
	MCPStatusPending         = "pending"
	MCPStatusActive          = "active"
	MCPStatusBlocked         = "blocked"
	MCPStatusRevoked         = "revoked"
	MCPScopeSelectedAccounts = "selected_accounts"
)

// ErosConversation represents a persistent chat conversation with Eros AI
type ErosConversation struct {
	ID            uuid.UUID `json:"id"`
	AccountID     uuid.UUID `json:"account_id"`
	UserID        uuid.UUID `json:"user_id"`
	Title         string    `json:"title"`
	Provider      string    `json:"provider"`
	CodexThreadID string    `json:"codex_thread_id,omitempty"`
	LastStatus    string    `json:"last_status,omitempty"`
	LastError     string    `json:"last_error,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
	// Populated on demand
	Messages []ErosMessage `json:"messages,omitempty"`
}

// ErosMessage represents a single message in an Eros conversation
type ErosMessage struct {
	ID              uuid.UUID       `json:"id"`
	ConversationID  uuid.UUID       `json:"conversation_id"`
	RunID           *uuid.UUID      `json:"run_id,omitempty"`
	Role            string          `json:"role"` // "user" or "assistant"
	Content         string          `json:"content"`
	CodexModel      string          `json:"codex_model,omitempty"`
	ReasoningEffort string          `json:"reasoning_effort,omitempty"`
	DurationMS      int64           `json:"duration_ms,omitempty"`
	Metadata        json.RawMessage `json:"metadata,omitempty"`
	ToolCalls       json.RawMessage `json:"tool_calls,omitempty"`
	Attachments     []ErosFile      `json:"attachments,omitempty"`
	CreatedAt       time.Time       `json:"created_at"`
}

const (
	ErosRunQueued          = "queued"
	ErosRunStarting        = "starting"
	ErosRunRunning         = "running"
	ErosRunWaitingForInput = "waiting_for_input"
	ErosRunCompleted       = "completed"
	ErosRunFailed          = "failed"
	ErosRunCancelled       = "cancelled"
)

// ErosRun is a durable, account-scoped execution. Chat and deterministic quick
// tasks share the same lifecycle so results survive navigation and reloads.
type ErosRun struct {
	ID              uuid.UUID       `json:"id"`
	AccountID       uuid.UUID       `json:"account_id,omitempty"`
	UserID          uuid.UUID       `json:"user_id,omitempty"`
	ConversationID  uuid.UUID       `json:"conversation_id"`
	ParentRunID     *uuid.UUID      `json:"parent_run_id,omitempty"`
	Kind            string          `json:"kind"`
	TaskKey         string          `json:"task_key,omitempty"`
	Parameters      json.RawMessage `json:"parameters,omitempty"`
	Permissions     []string        `json:"-"`
	Status          string          `json:"status"`
	Phase           string          `json:"phase,omitempty"`
	IdempotencyKey  string          `json:"-"`
	CodexThreadID   string          `json:"codex_thread_id,omitempty"`
	CodexTurnID     string          `json:"codex_turn_id,omitempty"`
	AttemptCount    int             `json:"attempt_count"`
	MaxAttempts     int             `json:"max_attempts"`
	NextAttemptAt   time.Time       `json:"next_attempt_at,omitempty"`
	LockedAt        *time.Time      `json:"-"`
	HeartbeatAt     *time.Time      `json:"-"`
	CancelRequested bool            `json:"cancel_requested,omitempty"`
	ErrorCode       string          `json:"error_code,omitempty"`
	SafeError       string          `json:"safe_error,omitempty"`
	Result          json.RawMessage `json:"result,omitempty"`
	CreatedAt       time.Time       `json:"created_at"`
	StartedAt       *time.Time      `json:"started_at,omitempty"`
	CompletedAt     *time.Time      `json:"completed_at,omitempty"`
	UpdatedAt       time.Time       `json:"updated_at"`
	Message         *ErosMessage    `json:"message,omitempty"`
}

// ErosResultSet stores only an ordered selection and query provenance. Live
// fields (phone, email, names) are deliberately never copied into this memory.
type ErosResultSet struct {
	ID             uuid.UUID       `json:"id"`
	AccountID      uuid.UUID       `json:"-"`
	UserID         uuid.UUID       `json:"-"`
	ConversationID uuid.UUID       `json:"conversation_id"`
	RunID          uuid.UUID       `json:"run_id"`
	EntityType     string          `json:"entity_type"`
	SourceTool     string          `json:"source_tool"`
	Fields         []string        `json:"fields"`
	Filters        json.RawMessage `json:"filters,omitempty"`
	ReturnedCount  int             `json:"returned_count"`
	HasMore        bool            `json:"has_more"`
	NextCursor     string          `json:"next_cursor,omitempty"`
	EntityIDs      []uuid.UUID     `json:"-"`
	CreatedAt      time.Time       `json:"created_at"`
}

// ErosFile is a downloadable attachment descriptor. The binary is rendered on demand.
type ErosFile struct {
	ID             uuid.UUID       `json:"id"`
	AccountID      uuid.UUID       `json:"account_id,omitempty"`
	UserID         uuid.UUID       `json:"user_id,omitempty"`
	ConversationID uuid.UUID       `json:"conversation_id,omitempty"`
	MessageID      uuid.UUID       `json:"message_id,omitempty"`
	Filename       string          `json:"filename"`
	Format         string          `json:"format"`
	ContentType    string          `json:"content_type"`
	Status         string          `json:"status"`
	SizeBytes      int64           `json:"size_bytes,omitempty"`
	Checksum       string          `json:"checksum,omitempty"`
	GenerationSpec json.RawMessage `json:"-"`
	ExpiresAt      time.Time       `json:"expires_at"`
	DeliveredAt    *time.Time      `json:"delivered_at,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

// ErosSettings stores non-secret global Eros configuration. Secrets stay in env.
type ErosSettings struct {
	ID                         int        `json:"id"`
	Enabled                    bool       `json:"enabled"`
	Provider                   string     `json:"provider"`
	BridgeURL                  string     `json:"bridge_url"`
	AuthMode                   string     `json:"auth_mode"`
	MCPBaseURL                 string     `json:"mcp_base_url"`
	CodexModel                 string     `json:"codex_model"`
	DefaultReasoningEffort     string     `json:"default_reasoning_effort"`
	AllowedReasoningEfforts    []string   `json:"allowed_reasoning_efforts"`
	AllowUserReasoningOverride bool       `json:"allow_user_reasoning_override"`
	GlobalInstructions         string     `json:"global_instructions"`
	MaxHistoryMessages         int        `json:"max_history_messages"`
	UpdatedByUserID            *uuid.UUID `json:"updated_by_user_id,omitempty"`
	CreatedAt                  time.Time  `json:"created_at"`
	UpdatedAt                  time.Time  `json:"updated_at"`
}

// AITokenLog represents a log of AI tokens consumed by a user
type AITokenLog struct {
	ID            uuid.UUID `json:"id"`
	AccountID     uuid.UUID `json:"account_id"`
	UserID        uuid.UUID `json:"user_id"`
	APIKeyPreview string    `json:"api_key_preview"`
	Model         string    `json:"model"`
	InputTokens   int       `json:"input_tokens"`
	OutputTokens  int       `json:"output_tokens"`
	TotalTokens   int       `json:"total_tokens"`
	CreatedAt     time.Time `json:"created_at"`
}

// ── Automations ───────────────────────────────────────────────────────────

// Automation trigger type constants
const (
	AutoTriggerLeadCreated      = "lead_created"
	AutoTriggerLeadStageChanged = "lead_stage_changed"
	AutoTriggerTagAssigned      = "tag_assigned"
	AutoTriggerTagRemoved       = "tag_removed"
	AutoTriggerMessageReceived  = "message_received"
	AutoTriggerManual           = "manual"
)

// Automation node type constants
const (
	AutoNodeSendWhatsApp = "send_whatsapp"
	AutoNodeChangeStage  = "change_stage"
	AutoNodeAssignTag    = "assign_tag"
	AutoNodeRemoveTag    = "remove_tag"
	AutoNodeDelay        = "delay"
	AutoNodeCondition    = "condition"
)

// Automation execution status constants
const (
	AutoExecPending   = "pending"
	AutoExecRunning   = "running"
	AutoExecPaused    = "paused"
	AutoExecCompleted = "completed"
	AutoExecFailed    = "failed"
)

// AutomationGraph is the ReactFlow-compatible graph stored as JSONB
type AutomationGraph struct {
	Nodes []AutomationNode `json:"nodes"`
	Edges []AutomationEdge `json:"edges"`
}

// AutomationNode represents a single node in the automation graph (ReactFlow format)
type AutomationNode struct {
	ID       string                 `json:"id"`
	Type     string                 `json:"type"`     // trigger, action, condition, delay
	Position map[string]float64     `json:"position"` // {x, y}
	Data     map[string]interface{} `json:"data"`     // node config: {nodeType, label, config}
}

// AutomationEdge represents a connection between nodes (ReactFlow format)
type AutomationEdge struct {
	ID           string `json:"id"`
	Source       string `json:"source"`
	Target       string `json:"target"`
	SourceHandle string `json:"sourceHandle,omitempty"` // "true" or "false" for condition nodes
}

// Automation represents a workflow automation definition
type Automation struct {
	ID              uuid.UUID              `json:"id"`
	AccountID       uuid.UUID              `json:"account_id"`
	Name            string                 `json:"name"`
	Description     string                 `json:"description"`
	TriggerType     string                 `json:"trigger"`
	TriggerConfig   map[string]interface{} `json:"trigger_config"`
	Config          AutomationGraph        `json:"graph"`
	IsActive        bool                   `json:"is_active"`
	ExecutionCount  int                    `json:"execution_count"`
	LastTriggeredAt *time.Time             `json:"last_triggered_at,omitempty"`
	CreatedAt       time.Time              `json:"created_at"`
	UpdatedAt       time.Time              `json:"updated_at"`
}

// AutomationExecution represents a single run of an automation for a lead
type AutomationExecution struct {
	ID             uuid.UUID              `json:"id"`
	AutomationID   uuid.UUID              `json:"automation_id"`
	AccountID      uuid.UUID              `json:"account_id"`
	LeadID         *uuid.UUID             `json:"lead_id,omitempty"`
	Status         string                 `json:"status"`
	CurrentNodeID  string                 `json:"current_node_id"`
	NextNodeID     string                 `json:"next_node_id,omitempty"`
	ResumeAt       *time.Time             `json:"resume_at,omitempty"`
	ConfigSnapshot *AutomationGraph       `json:"config_snapshot,omitempty"`
	ContextData    map[string]interface{} `json:"context_data"`
	ErrorMessage   string                 `json:"error_message,omitempty"`
	StartedAt      time.Time              `json:"started_at"`
	CompletedAt    *time.Time             `json:"completed_at,omitempty"`
	CreatedAt      time.Time              `json:"created_at"`

	// Populated on demand
	AutomationName string `json:"automation_name,omitempty"`
}

// AutomationExecutionLog records the result of each node execution
type AutomationExecutionLog struct {
	ID          uuid.UUID `json:"id"`
	ExecutionID uuid.UUID `json:"execution_id"`
	NodeID      string    `json:"node_id"`
	NodeType    string    `json:"node_type"`
	Status      string    `json:"status"` // success, failed, skipped
	DurationMs  int       `json:"duration_ms"`
	Error       string    `json:"error,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// AutomationStats summarizes an automation's execution history
type AutomationStats struct {
	TotalExecutions     int `json:"total_executions"`
	CompletedExecutions int `json:"completed"`
	FailedExecutions    int `json:"failed"`
	ActiveExecutions    int `json:"active"`
}

// ─── Surveys / Forms ──────────────────────────────────────────────────────────

// SurveyBranding holds visual customization for the public form
type SurveyBranding struct {
	LogoURL             string     `json:"logo_url,omitempty"`
	LogoMediaAssetID    *uuid.UUID `json:"logo_media_asset_id,omitempty"`
	LogoSize            string     `json:"logo_size,omitempty"` // sm, md, lg
	BgColor             string     `json:"bg_color,omitempty"`
	AccentColor         string     `json:"accent_color,omitempty"`
	BgImageURL          string     `json:"bg_image_url,omitempty"`
	BgImageMediaAssetID *uuid.UUID `json:"bg_image_media_asset_id,omitempty"`
	BgPosition          string     `json:"bg_position,omitempty"`    // top, center, bottom
	FontFamily          string     `json:"font_family,omitempty"`    // Inter, Poppins, Playfair Display, etc.
	TitleSize           string     `json:"title_size,omitempty"`     // sm, md, lg, xl
	TextColor           string     `json:"text_color,omitempty"`     // custom text color for titles
	ButtonStyle         string     `json:"button_style,omitempty"`   // rounded, pill, square
	BgOverlay           string     `json:"bg_overlay,omitempty"`     // overlay opacity: 0..0.8
	QuestionAlign       string     `json:"question_align,omitempty"` // left, center
}

// SurveyMeasurementConfig defines the explicit, reusable dimensions that an
// application snapshots from its template. Empty configuration means that the
// survey remains descriptive and must not receive inferred scores.
type SurveyMeasurementConfig struct {
	Dimensions []SurveyMeasurementDimension `json:"dimensions"`
}

type SurveyMeasurementDimension struct {
	Key                  string  `json:"key"`
	Name                 string  `json:"name"`
	Description          string  `json:"description,omitempty"`
	MinimumAnsweredRatio float64 `json:"minimum_answered_ratio"`
}

type SurveyQuestionMeasurement struct {
	DimensionKey string             `json:"dimension_key"`
	Weight       float64            `json:"weight"`
	Reverse      bool               `json:"reverse,omitempty"`
	OptionScores map[string]float64 `json:"option_scores,omitempty"`
}

// Survey represents a form/survey that can be shared via a public link
type Survey struct {
	ID                         uuid.UUID               `json:"id"`
	AccountID                  uuid.UUID               `json:"account_id"`
	Name                       string                  `json:"name"`
	Description                string                  `json:"description"`
	Slug                       string                  `json:"slug"`
	Status                     string                  `json:"status"` // draft, active, closed
	WelcomeTitle               string                  `json:"welcome_title"`
	WelcomeDescription         string                  `json:"welcome_description"`
	ThankYouTitle              string                  `json:"thank_you_title"`
	ThankYouMessage            string                  `json:"thank_you_message"`
	ThankYouRedirectURL        string                  `json:"thank_you_redirect_url"`
	Branding                   SurveyBranding          `json:"branding"`
	MeasurementConfig          SurveyMeasurementConfig `json:"measurement_config"`
	MeasurementSignature       string                  `json:"measurement_signature,omitempty"`
	AnalyticsTrackingStartedAt time.Time               `json:"analytics_tracking_started_at"`
	IsTemplate                 bool                    `json:"is_template"`
	TemplateID                 *uuid.UUID              `json:"template_id,omitempty"`
	TemplateRevision           int                     `json:"template_revision"`
	OriginType                 string                  `json:"origin_type,omitempty"`
	ProgramID                  *uuid.UUID              `json:"program_id,omitempty"`
	OriginLabel                string                  `json:"origin_label,omitempty"`
	AudienceMode               string                  `json:"audience_mode,omitempty"`
	OpensAt                    *time.Time              `json:"opens_at,omitempty"`
	ClosesAt                   *time.Time              `json:"closes_at,omitempty"`
	LegacyInstance             bool                    `json:"legacy_instance"`
	ArchivedAt                 *time.Time              `json:"archived_at,omitempty"`
	ArchivedBy                 *uuid.UUID              `json:"archived_by,omitempty"`
	ArchivedFromStatus         string                  `json:"archived_from_status,omitempty"`
	CreatedBy                  *uuid.UUID              `json:"created_by,omitempty"`
	CreatedAt                  time.Time               `json:"created_at"`
	UpdatedAt                  time.Time               `json:"updated_at"`
	// Populated on demand
	QuestionCount       int    `json:"question_count,omitempty"`
	ResponseCount       int    `json:"response_count,omitempty"`
	CanDelete           bool   `json:"can_delete"`
	CanArchive          bool   `json:"can_archive"`
	CanRestore          bool   `json:"can_restore"`
	DeletionBlockReason string `json:"deletion_block_reason,omitempty"`
}

// SurveyQuestionConfig holds type-specific configuration for a question
type SurveyQuestionConfig struct {
	Options      []string                   `json:"options,omitempty"`       // single_choice, multiple_choice
	MaxRating    int                        `json:"max_rating,omitempty"`    // rating (default 5)
	LikertScale  int                        `json:"likert_scale,omitempty"`  // likert scale points (default 5)
	LikertMin    string                     `json:"likert_min,omitempty"`    // likert min label
	LikertMax    string                     `json:"likert_max,omitempty"`    // likert max label
	AllowedTypes []string                   `json:"allowed_types,omitempty"` // file_upload mime types
	MaxSizeMB    int                        `json:"max_size_mb,omitempty"`   // file_upload max size
	Placeholder  string                     `json:"placeholder,omitempty"`   // text input placeholder
	Measurement  *SurveyQuestionMeasurement `json:"measurement,omitempty"`
}

// SurveyLogicRule defines a conditional jump based on an answer value
type SurveyLogicRule struct {
	Value    string    `json:"value"`              // answer value to match
	Operator string    `json:"operator,omitempty"` // eq, neq, contains, gt, lt (default: eq)
	JumpTo   uuid.UUID `json:"jump_to"`            // question ID to jump to
}

// SurveyQuestion represents a single question in a survey
type SurveyQuestion struct {
	ID          uuid.UUID            `json:"id"`
	SurveyID    uuid.UUID            `json:"survey_id"`
	OrderIndex  int                  `json:"order_index"`
	Type        string               `json:"type"` // short_text, long_text, single_choice, multiple_choice, rating, likert, date, email, phone, file_upload
	Title       string               `json:"title"`
	Description string               `json:"description"`
	Required    bool                 `json:"required"`
	Config      SurveyQuestionConfig `json:"config"`
	LogicRules  []SurveyLogicRule    `json:"logic_rules"`
	CreatedAt   time.Time            `json:"created_at"`
	UpdatedAt   time.Time            `json:"updated_at"`
}

// SurveyResponse represents a complete submission by one respondent
type SurveyResponse struct {
	ID                   uuid.UUID  `json:"id"`
	SurveyID             uuid.UUID  `json:"survey_id"`
	AccountID            uuid.UUID  `json:"account_id"`
	RespondentToken      string     `json:"respondent_token"`
	LeadID               *uuid.UUID `json:"lead_id,omitempty"`
	RecipientID          *uuid.UUID `json:"recipient_id,omitempty"`
	ContactID            *uuid.UUID `json:"contact_id,omitempty"`
	ProgramID            *uuid.UUID `json:"program_id,omitempty"`
	ProgramParticipantID *uuid.UUID `json:"program_participant_id,omitempty"`
	ContactName          string     `json:"contact_name,omitempty"`
	ContactPhone         string     `json:"contact_phone,omitempty"`
	Source               string     `json:"source,omitempty"` // direct, ws, ig, email, qr
	IPAddress            string     `json:"-"`
	UserAgent            string     `json:"-"`
	StartedAt            time.Time  `json:"started_at"`
	CompletedAt          *time.Time `json:"completed_at,omitempty"`
	CreatedAt            time.Time  `json:"created_at"`
	// Populated on demand
	Answers []SurveyAnswer `json:"answers,omitempty"`
}

// SurveyExportData is the deterministic, tabular representation used by CSV
// exports. Headers and row cells share the same positional contract so
// repeated question titles cannot overwrite one another.
type SurveyExportData struct {
	Headers []string
	Rows    [][]string
}

// SurveyReportResponse is one completed response projected for a visual XLSX
// report. Answers are keyed by immutable question ID so duplicate titles stay
// independent. Public reports render AnonymousIndex and never expose Token,
// IP address or user agent.
type SurveyReportResponse struct {
	ResponseID           uuid.UUID
	AnonymousIndex       int
	ContactID            *uuid.UUID
	ProgramParticipantID *uuid.UUID
	ContactName          string
	ContactPhone         string
	Source               string
	StartedAt            time.Time
	CompletedAt          time.Time
	Answers              map[uuid.UUID]string
}

type SurveyReportTextAnswer struct {
	AnonymousIndex       int
	ResponseID           uuid.UUID
	QuestionID           uuid.UUID
	QuestionTitle        string
	QuestionType         string
	Value                string
	CompletedAt          time.Time
	ContactID            *uuid.UUID
	ProgramParticipantID *uuid.UUID
	ContactName          string
}

// SurveyAnswer represents the answer to a single question within a response
type SurveyAnswer struct {
	ID         uuid.UUID  `json:"id"`
	ResponseID uuid.UUID  `json:"response_id"`
	QuestionID uuid.UUID  `json:"question_id"`
	Value      string     `json:"value"`
	FileURL    string     `json:"file_url,omitempty"`
	UploadID   *uuid.UUID `json:"upload_id,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

// SurveyTextAnswer is the bounded management projection used to inspect
// free-text answers without loading every answer into the analytics payload.
// Public applications intentionally leave ContactName empty.
type SurveyTextAnswer struct {
	ID                   uuid.UUID  `json:"id"`
	ResponseID           uuid.UUID  `json:"response_id"`
	Value                string     `json:"value"`
	CompletedAt          time.Time  `json:"completed_at"`
	ContactID            *uuid.UUID `json:"contact_id,omitempty"`
	ContactName          string     `json:"contact_name,omitempty"`
	ProgramParticipantID *uuid.UUID `json:"program_participant_id,omitempty"`
}

type SurveyTextAnswersPage struct {
	Items      []SurveyTextAnswer `json:"items"`
	Total      int                `json:"total"`
	NextCursor string             `json:"next_cursor,omitempty"`
}

// SurveyAnalytics holds aggregated data for a survey's results
type SurveyAnalytics struct {
	TotalResponses   int                         `json:"total_responses"`
	CompletionRate   *float64                    `json:"completion_rate"`
	AvgCompletionSec *float64                    `json:"avg_completion_seconds"`
	Funnel           SurveyFunnelAnalytics       `json:"funnel"`
	Measurement      *SurveyMeasurementAnalytics `json:"measurement,omitempty"`
	QuestionStats    []SurveyQuestionStats       `json:"question_stats"`
}

type SurveyFunnelAnalytics struct {
	TrackingStartedAt       time.Time                    `json:"tracking_started_at"`
	RecipientCount          *int                         `json:"recipient_count,omitempty"`
	OpenedCount             int                          `json:"opened_count"`
	StartedCount            int                          `json:"started_count"`
	CompletedCount          int                          `json:"completed_count"`
	AbandonedCount          int                          `json:"abandoned_count"`
	OpenToStartRate         *float64                     `json:"open_to_start_rate,omitempty"`
	StartToCompleteRate     *float64                     `json:"start_to_complete_rate,omitempty"`
	RecipientCompletionRate *float64                     `json:"recipient_completion_rate,omitempty"`
	MedianCompletionSec     *float64                     `json:"median_completion_seconds,omitempty"`
	QuestionDropoff         []SurveyQuestionDropoffStats `json:"question_dropoff"`
}

type SurveyQuestionDropoffStats struct {
	QuestionID    uuid.UUID `json:"question_id"`
	Title         string    `json:"title"`
	ReachedCount  int       `json:"reached_count"`
	AnsweredCount int       `json:"answered_count"`
	DropoffCount  int       `json:"dropoff_count"`
}

type SurveyMeasurementAnalytics struct {
	Signature  string                            `json:"signature"`
	Dimensions []SurveyMeasurementDimensionStats `json:"dimensions"`
}

type SurveyMeasurementDimensionStats struct {
	Key          string         `json:"key"`
	Name         string         `json:"name"`
	Description  string         `json:"description,omitempty"`
	SampleSize   int            `json:"sample_size"`
	Average      *float64       `json:"average,omitempty"`
	Median       *float64       `json:"median,omitempty"`
	Distribution map[string]int `json:"distribution"`
}

// SurveyQuestionStats holds per-question aggregated stats
type SurveyQuestionStats struct {
	QuestionID   uuid.UUID `json:"question_id"`
	QuestionType string    `json:"question_type"`
	Title        string    `json:"title"`
	TotalAnswers int       `json:"total_answers"`
	// For choice-based questions
	OptionCounts map[string]int `json:"option_counts,omitempty"`
	// For numeric questions (rating, likert)
	Average      *float64       `json:"average,omitempty"`
	Distribution map[string]int `json:"distribution,omitempty"`
}

// ─── Dynamics (Interactive Activities) ────────────────────────────────────────

// DynamicConfig holds visual configuration for a dynamic activity
type DynamicConfig struct {
	Title            string `json:"title"`
	ScratchColor     string `json:"scratch_color"`
	ScratchThreshold int    `json:"scratch_threshold"`
	ScratchSound     bool   `json:"scratch_sound"`
	ShowConfetti     bool   `json:"show_confetti"`
	VictorySound     bool   `json:"victory_sound"`
	OverlayImageURL  string `json:"overlay_image_url"`
	BgColor          string `json:"bg_color"`
}

// Dynamic represents an interactive activity (e.g. scratch card)
type Dynamic struct {
	ID          uuid.UUID     `json:"id"`
	AccountID   uuid.UUID     `json:"account_id"`
	Type        string        `json:"type"`
	Name        string        `json:"name"`
	Slug        string        `json:"slug"`
	Description string        `json:"description"`
	Config      DynamicConfig `json:"config"`
	IsActive    bool          `json:"is_active"`
	ItemCount   int           `json:"item_count"`
	CreatedAt   time.Time     `json:"created_at"`
	UpdatedAt   time.Time     `json:"updated_at"`
}

// DynamicItem represents a single item within a dynamic activity
type DynamicItem struct {
	ID          uuid.UUID   `json:"id"`
	DynamicID   uuid.UUID   `json:"dynamic_id"`
	OptionIDs   []uuid.UUID `json:"option_ids"`
	ImageURL    string      `json:"image_url"`
	ThoughtText string      `json:"thought_text"`
	Author      string      `json:"author"`
	Tipo        string      `json:"tipo"`
	FileSize    int64       `json:"file_size"`
	SortOrder   int         `json:"sort_order"`
	IsActive    bool        `json:"is_active"`
	CreatedAt   time.Time   `json:"created_at"`
}

// DynamicOption represents a selectable category for items within a dynamic
type DynamicOption struct {
	ID        uuid.UUID `json:"id"`
	DynamicID uuid.UUID `json:"dynamic_id"`
	Name      string    `json:"name"`
	Emoji     string    `json:"emoji"`
	SortOrder int       `json:"sort_order"`
	ItemCount int       `json:"item_count"`
	CreatedAt time.Time `json:"created_at"`
}

// DynamicLink represents a public link for a dynamic with its own WhatsApp config
type DynamicLink struct {
	ID                    uuid.UUID                `json:"id"`
	DynamicID             uuid.UUID                `json:"dynamic_id"`
	Slug                  string                   `json:"slug"`
	WhatsAppEnabled       bool                     `json:"whatsapp_enabled"`
	WhatsAppMessage       string                   `json:"whatsapp_message"`
	ExtraMessageText      string                   `json:"extra_message_text"`
	ExtraMessageMediaURL  string                   `json:"extra_message_media_url"`
	ExtraMessageMediaType string                   `json:"extra_message_media_type"`
	StartsAt              *time.Time               `json:"starts_at"`
	EndsAt                *time.Time               `json:"ends_at"`
	IsActive              bool                     `json:"is_active"`
	CreatedAt             time.Time                `json:"created_at"`
	ExtraMedia            []*DynamicLinkExtraMedia `json:"extra_media,omitempty"`
}

// DynamicLinkExtraMedia represents an additional image/video that is sent
// to the user after the main scratched-image message. Each item supports
// an optional caption with WhatsApp formatting. Up to 10 per link.
type DynamicLinkExtraMedia struct {
	ID        uuid.UUID `json:"id"`
	LinkID    uuid.UUID `json:"link_id"`
	URL       string    `json:"url"`
	MediaType string    `json:"media_type"`
	Caption   string    `json:"caption"`
	SortOrder int       `json:"sort_order"`
	CreatedAt time.Time `json:"created_at"`
}

// DynamicLinkRegistration represents a participant registration on a public link
type DynamicLinkRegistration struct {
	ID                     uuid.UUID  `json:"id"`
	LinkID                 uuid.UUID  `json:"link_id"`
	FullName               string     `json:"full_name"`
	Phone                  string     `json:"phone"`
	Age                    *int       `json:"age,omitempty"`
	ContactID              *uuid.UUID `json:"contact_id,omitempty"`
	LeadID                 *uuid.UUID `json:"lead_id,omitempty"`
	WhatsAppStatus         string     `json:"whatsapp_status"`
	WhatsAppError          string     `json:"whatsapp_error,omitempty"`
	SessionToken           string     `json:"session_token,omitempty"`
	SharedByRegistrationID *uuid.UUID `json:"shared_by_registration_id,omitempty"`
	CreatedAt              time.Time  `json:"created_at"`
}

// DynamicWhatsAppQueue represents a queued WhatsApp message for a dynamic
type DynamicWhatsAppQueue struct {
	ID             uuid.UUID  `json:"id"`
	DynamicID      uuid.UUID  `json:"dynamic_id"`
	AccountID      uuid.UUID  `json:"account_id"`
	LinkID         uuid.UUID  `json:"link_id"`
	Phone          string     `json:"phone"`
	ItemID         uuid.UUID  `json:"item_id"`
	ImageURL       string     `json:"image_url"`
	Caption        string     `json:"caption"`
	ExtraText      string     `json:"extra_text"`
	ExtraMediaURL  string     `json:"extra_media_url"`
	ExtraMediaType string     `json:"extra_media_type"`
	Status         string     `json:"status"`
	ErrorMsg       string     `json:"error_msg"`
	CreatedAt      time.Time  `json:"created_at"`
	SentAt         *time.Time `json:"sent_at"`
}

// DocumentTemplate represents a reusable document design template
type DocumentTemplate struct {
	Revision        int64           `json:"revision"`
	ID              uuid.UUID       `json:"id"`
	AccountID       uuid.UUID       `json:"account_id"`
	Name            string          `json:"name"`
	Description     string          `json:"description"`
	CanvasJSON      json.RawMessage `json:"canvas_json"`
	ThumbnailURL    string          `json:"thumbnail_url"`
	PageWidth       float64         `json:"page_width"`
	PageHeight      float64         `json:"page_height"`
	PageOrientation string          `json:"page_orientation"`
	FieldsUsed      []string        `json:"fields_used"`
	CreatedBy       *uuid.UUID      `json:"created_by,omitempty"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

// Whiteboard access levels are cumulative. Account administrators and the
// creator retain recovery access independently from explicit grants.
const (
	WhiteboardAccessNone   = "none"
	WhiteboardAccessView   = "view"
	WhiteboardAccessEdit   = "edit"
	WhiteboardAccessManage = "manage"

	WhiteboardAccessPrivate = "private"
	WhiteboardAccessAccount = "account"
)

// WhiteboardEffectiveAccess is the canonical capability contract returned by
// the backend. Clients must not infer permissions from ownership or visibility.
type WhiteboardEffectiveAccess struct {
	Level           string `json:"level"`
	InheritedFrom   string `json:"inherited_from"`
	CanView         bool   `json:"can_view"`
	CanComment      bool   `json:"can_comment"`
	CanEdit         bool   `json:"can_edit"`
	CanDelete       bool   `json:"can_delete"`
	CanManageAccess bool   `json:"can_manage_access"`
}

// WhiteboardFolder is an account-scoped organizational node. Folder names are
// visible to users with the Whiteboards module; board contents still require the
// board's actor-authorized access policy.
type WhiteboardFolder struct {
	ID          uuid.UUID  `json:"id"`
	AccountID   uuid.UUID  `json:"account_id"`
	ParentID    *uuid.UUID `json:"parent_id,omitempty"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	SortOrder   int64      `json:"sort_order"`
	Version     int64      `json:"version"`
	CreatedBy   *uuid.UUID `json:"created_by,omitempty"`
	ArchivedAt  *time.Time `json:"archived_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// Whiteboard stores the latest canonical Excalidraw-compatible scene. Binary
// files are never embedded here; they are linked through WhiteboardAsset.
type Whiteboard struct {
	ID                    uuid.UUID                  `json:"id"`
	AccountID             uuid.UUID                  `json:"account_id"`
	FolderID              *uuid.UUID                 `json:"folder_id,omitempty"`
	Name                  string                     `json:"name"`
	Description           string                     `json:"description"`
	SceneSchemaVersion    string                     `json:"scene_schema_version"`
	EditorVersion         string                     `json:"editor_version"`
	SceneSequence         int64                      `json:"scene_sequence"`
	Version               int64                      `json:"version"`
	AccessMode            string                     `json:"access_mode"`
	AccessRevision        int64                      `json:"access_revision"`
	ThumbnailMediaAssetID *uuid.UUID                 `json:"thumbnail_media_asset_id,omitempty"`
	ThumbnailAssetID      *uuid.UUID                 `json:"thumbnail_asset_id,omitempty"`
	ThumbnailURL          string                     `json:"thumbnail_url,omitempty"`
	CreatedBy             *uuid.UUID                 `json:"created_by,omitempty"`
	UpdatedBy             *uuid.UUID                 `json:"updated_by,omitempty"`
	ArchivedAt            *time.Time                 `json:"archived_at,omitempty"`
	CreatedAt             time.Time                  `json:"created_at"`
	UpdatedAt             time.Time                  `json:"updated_at"`
	EffectiveAccess       *WhiteboardEffectiveAccess `json:"effective_access,omitempty"`
	FolderName            string                     `json:"folder_name,omitempty"`
	OwnerName             string                     `json:"owner_name,omitempty"`
	UpdatedByName         string                     `json:"updated_by_name,omitempty"`
	Shared                bool                       `json:"shared"`
	Origin                string                     `json:"origin,omitempty"`
	WorkLocation          *WhiteboardWorkLocation    `json:"work_location,omitempty"`
}

type WhiteboardScene struct {
	BoardID            uuid.UUID       `json:"board_id"`
	Scene              json.RawMessage `json:"scene"`
	SceneSchemaVersion string          `json:"scene_schema_version"`
	EditorVersion      string          `json:"editor_version"`
	Sequence           int64           `json:"sequence"`
	UpdatedAt          time.Time       `json:"updated_at"`
}

type WhiteboardRevision struct {
	ID                  uuid.UUID       `json:"id"`
	AccountID           uuid.UUID       `json:"account_id"`
	BoardID             uuid.UUID       `json:"board_id"`
	RevisionNumber      int64           `json:"revision_number"`
	Sequence            int64           `json:"sequence"`
	OperationID         uuid.UUID       `json:"operation_id"`
	WriteKind           string          `json:"write_kind"`
	RevisionKind        string          `json:"revision_kind"`
	ExpiresAt           *time.Time      `json:"expires_at,omitempty"`
	Scene               json.RawMessage `json:"scene,omitempty"`
	SnapshotObjectKey   string          `json:"-"`
	SnapshotContentHash string          `json:"snapshot_content_hash,omitempty"`
	SnapshotSizeBytes   int64           `json:"snapshot_size_bytes"`
	SnapshotCompression string          `json:"snapshot_compression,omitempty"`
	SceneSchemaVersion  string          `json:"scene_schema_version"`
	EditorVersion       string          `json:"editor_version"`
	ActorID             *uuid.UUID      `json:"actor_id,omitempty"`
	GuestSessionID      *uuid.UUID      `json:"guest_session_id,omitempty"`
	CreatedAt           time.Time       `json:"created_at"`
}

type WhiteboardOperation struct {
	ID                 uuid.UUID       `json:"id"`
	AccountID          uuid.UUID       `json:"account_id"`
	BoardID            uuid.UUID       `json:"board_id"`
	BaseSequence       int64           `json:"base_sequence"`
	Sequence           int64           `json:"sequence"`
	OperationID        uuid.UUID       `json:"operation_id"`
	OperationKind      string          `json:"operation_kind"`
	Patch              json.RawMessage `json:"patch,omitempty"`
	RequestPayloadHash string          `json:"request_payload_hash,omitempty"`
	ResultSceneHash    string          `json:"result_scene_hash"`
	ActorID            *uuid.UUID      `json:"actor_id,omitempty"`
	GuestSessionID     *uuid.UUID      `json:"guest_session_id,omitempty"`
	CreatedAt          time.Time       `json:"created_at"`
}

// WhiteboardActivity is the immutable, account-scoped operational timeline.
// Details contain bounded metadata only; scene contents, passwords and share
// secrets never belong in this feed.
type WhiteboardActivity struct {
	ID               uuid.UUID       `json:"id"`
	AccountID        uuid.UUID       `json:"account_id"`
	BoardID          uuid.UUID       `json:"board_id"`
	ActorID          *uuid.UUID      `json:"actor_id,omitempty"`
	ActorName        string          `json:"actor_name,omitempty"`
	GuestSessionID   *uuid.UUID      `json:"guest_session_id,omitempty"`
	GuestDisplayName string          `json:"guest_display_name,omitempty"`
	Action           string          `json:"action"`
	Details          json.RawMessage `json:"details"`
	OperationID      *uuid.UUID      `json:"operation_id,omitempty"`
	CreatedAt        time.Time       `json:"created_at"`
}

type WhiteboardSceneWriteResult struct {
	Revision          *WhiteboardRevision `json:"revision"`
	Scene             *WhiteboardScene    `json:"scene"`
	OperationSequence int64               `json:"operation_sequence"`
	Idempotent        bool                `json:"idempotent"`
}

type WhiteboardGrant struct {
	ID              uuid.UUID  `json:"id"`
	AccountID       uuid.UUID  `json:"account_id"`
	BoardID         uuid.UUID  `json:"board_id"`
	UserID          uuid.UUID  `json:"user_id"`
	DisplayName     string     `json:"display_name,omitempty"`
	Email           string     `json:"email,omitempty"`
	AccessLevel     string     `json:"access_level"`
	CanManageAccess bool       `json:"can_manage_access"`
	CreatedBy       *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type WhiteboardAccessPolicy struct {
	BoardID         uuid.UUID                  `json:"board_id"`
	AccessMode      string                     `json:"access_mode"`
	AccessRevision  int64                      `json:"access_revision"`
	EffectiveAccess *WhiteboardEffectiveAccess `json:"effective_access"`
	Grants          []*WhiteboardGrant         `json:"grants"`
}

type WhiteboardShareLink struct {
	ID                uuid.UUID  `json:"id"`
	AccountID         uuid.UUID  `json:"account_id"`
	BoardID           uuid.UUID  `json:"board_id"`
	Label             string     `json:"label"`
	AccessLevel       string     `json:"access_level"`
	PasswordProtected bool       `json:"password_protected"`
	AllowExport       bool       `json:"allow_export"`
	ExpiresAt         *time.Time `json:"expires_at,omitempty"`
	MaxSessions       *int       `json:"max_sessions,omitempty"`
	SessionCount      int        `json:"session_count"`
	CreatedBy         *uuid.UUID `json:"created_by,omitempty"`
	RevokedAt         *time.Time `json:"revoked_at,omitempty"`
	LastUsedAt        *time.Time `json:"last_used_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

type WhiteboardGuestSession struct {
	ID          uuid.UUID  `json:"id"`
	AccountID   uuid.UUID  `json:"account_id"`
	BoardID     uuid.UUID  `json:"board_id"`
	ShareLinkID uuid.UUID  `json:"share_link_id"`
	DisplayName string     `json:"display_name"`
	AccessLevel string     `json:"access_level"`
	ExpiresAt   time.Time  `json:"expires_at"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
	LastSeenAt  *time.Time `json:"last_seen_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

type WhiteboardGuestContext struct {
	Session     *WhiteboardGuestSession `json:"session"`
	AllowExport bool                    `json:"allow_export"`
}

type WhiteboardAsset struct {
	ID             uuid.UUID  `json:"id"`
	AccountID      uuid.UUID  `json:"account_id"`
	BoardID        *uuid.UUID `json:"board_id,omitempty"`
	LibraryID      *uuid.UUID `json:"library_id,omitempty"`
	MediaAssetID   uuid.UUID  `json:"media_asset_id"`
	FileID         string     `json:"file_id"`
	Kind           string     `json:"kind"`
	Filename       string     `json:"filename"`
	ContentType    string     `json:"content_type"`
	MediaType      string     `json:"media_type"`
	SizeBytes      int64      `json:"size_bytes"`
	UploadedBy     *uuid.UUID `json:"uploaded_by,omitempty"`
	GuestSessionID *uuid.UUID `json:"guest_session_id,omitempty"`
	CommittedAt    *time.Time `json:"committed_at,omitempty"`
	DraftExpiresAt *time.Time `json:"draft_expires_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

type WhiteboardLibrary struct {
	ID               uuid.UUID       `json:"id"`
	AccountID        uuid.UUID       `json:"account_id"`
	Name             string          `json:"name"`
	Description      string          `json:"description"`
	LibraryJSON      json.RawMessage `json:"library_json,omitempty"`
	ItemCount        int             `json:"item_count"`
	ContentSizeBytes int64           `json:"content_size_bytes"`
	Visibility       string          `json:"visibility"`
	Version          int64           `json:"version"`
	CreatedBy        *uuid.UUID      `json:"created_by,omitempty"`
	UpdatedBy        *uuid.UUID      `json:"updated_by,omitempty"`
	ArchivedAt       *time.Time      `json:"archived_at,omitempty"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
}

// CustomFieldDefinition represents the schema/configuration of a custom field at account level
type CustomFieldDefinition struct {
	ID           uuid.UUID       `json:"id"`
	AccountID    uuid.UUID       `json:"account_id"`
	Name         string          `json:"name"`
	Slug         string          `json:"slug"`
	FieldType    string          `json:"field_type"`
	Config       json.RawMessage `json:"config"`
	IsRequired   bool            `json:"is_required"`
	DefaultValue *string         `json:"default_value"`
	SortOrder    int             `json:"sort_order"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

// CustomFieldValue represents a stored value of a custom field for a specific contact
type CustomFieldValue struct {
	ID          uuid.UUID       `json:"id"`
	FieldID     uuid.UUID       `json:"field_id"`
	ContactID   uuid.UUID       `json:"contact_id"`
	ValueText   *string         `json:"value_text,omitempty"`
	ValueNumber *float64        `json:"value_number,omitempty"`
	ValueDate   *time.Time      `json:"value_date,omitempty"`
	ValueBool   *bool           `json:"value_bool,omitempty"`
	ValueJSON   json.RawMessage `json:"value_json,omitempty"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`

	// Populated on demand (from JOIN with definition)
	FieldName string `json:"field_name,omitempty"`
	FieldSlug string `json:"field_slug,omitempty"`
	FieldType string `json:"field_type,omitempty"`
}
