package repository

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/storage"
)

const MCPAssistantMessageEvent = "whatsapp.assistant.message.received"

var (
	ErrMCPEventUnauthorized           = errors.New("MCP event access unavailable")
	ErrMCPEventTemporarilyUnavailable = errors.New("MCP event line temporarily unavailable")
	ErrMCPEventConflict               = errors.New("a different MCP event destination is already active")
	ErrMCPEventSender                 = errors.New("Elige la línea del asistente y autoriza números distintos de esa línea.")
	ErrMCPEventSharedProfile          = errors.New("Para permitir varios números, menciones en grupos o avisos privados, desactiva el acceso al historial.")
	ErrMCPEventSettingsConflict       = errors.New("La configuración de Dot cambió. Actualiza la conexión y revisa los integrantes y permisos antes de guardar.")
)

type MCPEventAuthority struct {
	Revision          int64
	DeviceID, EpochID uuid.UUID
	AuthorizedPhones  []string
}

type MCPEventSubscription struct {
	ID, CallbackURL, SecretCiphertext, PreviousSecretCiphertext string
	SecretRotatedAt                                             *time.Time
	ExpiresAt                                                   time.Time
}

type MCPEventDelivery struct {
	ID, LeaseID  uuid.UUID
	EventID      string
	Actor        MCPChatActor
	Subscription MCPEventSubscription
	Attempts     int
}

type MCPEventAttachment struct {
	Group        bool      `json:"-"`
	ID           uuid.UUID `json:"attachment_id"`
	Kind         string    `json:"kind"`
	Filename     string    `json:"filename"`
	MIMEType     string    `json:"mime_type"`
	SizeBytes    int64     `json:"size_bytes"`
	Availability string    `json:"availability"`
	ObjectKey    string    `json:"-"`
}

type MCPEventPayload struct {
	SenderPhone string               `json:"-"`
	SenderName  string               `json:"-"`
	SenderEmail string               `json:"-"`
	Group       bool                 `json:"is_group,omitempty"`
	ChatID      uuid.UUID            `json:"chat_id"`
	MessageID   uuid.UUID            `json:"message_id"`
	Timestamp   time.Time            `json:"timestamp"`
	Type        string               `json:"type"`
	Text        string               `json:"text"`
	ReplyTo     *MCPChatQuote        `json:"reply_to,omitempty"`
	Attachments []MCPEventAttachment `json:"attachments"`
}

type mcpLiveIncomingKey struct{}
type mcpEventReceiptKey struct{}

// WithMCPEventReceiptTime marks provider ingress for timing only. It grants
// no publishing authority and never uses a sender-controlled timestamp.
func WithMCPEventReceiptTime(ctx context.Context) context.Context {
	return context.WithValue(ctx, mcpEventReceiptKey{}, time.Now())
}

// Only the provider's live receive paths may set this marker. History
// synchronization and generic Message.Create callers must never publish events.
func WithMCPEventIncoming(ctx context.Context) context.Context {
	return context.WithValue(ctx, mcpLiveIncomingKey{}, true)
}

func eligibleMCPEventIncoming(ctx context.Context, msg *domain.Message) bool {
	live, _ := ctx.Value(mcpLiveIncomingKey{}).(bool)
	fingerprint, scoped := ctx.Value(companionSessionKey{}).(string)
	return live && scoped && fingerprint != "" && msg != nil && !msg.IsFromMe && !msg.IsRevoked && !msg.IsViewOnce &&
		msg.DeviceID != nil && msg.FromJID != nil && canonicalPeerAddress(*msg.FromJID) != "" && (msg.Provider == nil || *msg.Provider == "" || *msg.Provider == domain.DeviceProviderWhatsAppWeb) &&
		(msg.MCPHideAfter == nil || msg.MCPHideAfter.After(time.Now()))
}

// The legacy trigger also rejects selecting an existing authorized number
// as the new assistant line, before the rest of the settings are applied.
func mcpMapEventConstraint(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23514" && (pg.ConstraintName == "mcp_event_phones_check" || pg.Message == "MCP event configuration is invalid") {
		return ErrMCPEventSender
	}
	return err
}

func setMCPEventSettingsTx(ctx context.Context, tx pgx.Tx, account, client, user uuid.UUID, settings MCPClientSettings) error {
	if settings.EventsEnabled == nil && settings.EventsGroupMentions == nil && settings.EventsAuthorizedPhone == nil && settings.EventsAuthorizedPhones == nil && !settings.editsNotices() {
		return nil
	}
	var on, sendOnly, groups bool
	var phones []string
	var senderPhone string
	var sender *uuid.UUID
	var current domain.MCPClient
	if err := tx.QueryRow(ctx, `SELECT events_enabled,events_authorized_phones,COALESCE(sender_phone,''),sender_device_id,send_only,events_group_mentions,
        notice_proactive,notice_delegated,notice_team,`+mcpNoticeMembersSQL+`
        FROM mcp_clients c WHERE account_id=$1 AND id=$2 FOR UPDATE OF c`, account, client).Scan(
		&on, &phones, &senderPhone, &sender, &sendOnly, &groups,
		&current.NoticeProactive, &current.NoticeDelegated, &current.NoticeTeam, &current.NoticeMembers); err != nil {
		return err
	}
	wasEnabled, previous, wasGroup := on, phones, groups
	if settings.EventsEnabled != nil {
		on = *settings.EventsEnabled
	}
	if settings.EventsGroupMentions != nil {
		groups = *settings.EventsGroupMentions
	}
	if settings.SendOnly != nil {
		sendOnly = *settings.SendOnly
	}
	if settings.EventsAuthorizedPhone != nil {
		if settings.EventsAuthorizedPhones != nil {
			return domain.ErrMCPEventPhoneList
		}
		if len(phones) > 1 || groups {
			return ErrMCPEventSettingsConflict
		}
		phone, err := domain.NormalizeMCPEventPhone(*settings.EventsAuthorizedPhone)
		if err != nil {
			return err
		}
		phones = []string{}
		if phone != "" {
			phones = append(phones, phone)
		}
	}
	if settings.EventsAuthorizedPhones != nil {
		var err error
		phones, err = domain.NormalizeMCPEventPhones(*settings.EventsAuthorizedPhones)
		if err != nil {
			return err
		}
	}
	if on && len(phones) == 0 {
		return domain.ErrMCPEventPhone
	}
	if on && (sender == nil || senderPhone == "" || slices.Contains(phones, senderPhone)) {
		return ErrMCPEventSender
	}
	if on && (groups || len(phones) > 1) && !sendOnly {
		return ErrMCPEventSharedProfile
	}
	notices, err := settings.applyNoticeSettings(current, on, sendOnly, phones)
	if err != nil {
		return err
	}
	membersChanged := !slices.EqualFunc(current.NoticeMembers, notices.NoticeMembers, sameNoticeMember)
	legacy := ""
	if len(phones) > 0 {
		legacy = phones[0]
	}
	// The existing events trigger watches the scalar and the enable flag.
	// Retire the previous selection before replacing a policy if neither
	// field would change. Both writes run under the same row lock and
	// transaction. This also revokes in-flight deliveries for a removed peer.
	if wasEnabled == on && len(previous) > 0 && previous[0] == legacy &&
		(wasGroup != groups || !slices.Equal(previous, phones)) {
		if _, err := tx.Exec(ctx, `UPDATE mcp_clients SET events_enabled=false,events_authorized_phone='',
            events_phone_list=NULL,events_group_mentions=false,events_replies_only=false
            WHERE account_id=$1 AND id=$2`, account, client); err != nil {
			return err
		}
	}
	var list []string
	if groups || len(phones) > 1 {
		list = phones
	}
	if _, err := tx.Exec(ctx, `UPDATE mcp_clients SET events_enabled=$3,events_authorized_phone=$4,
        events_phone_list=$5::text[],send_only=$6,events_group_mentions=$7,
        notice_proactive=$8,notice_delegated=$9,notice_team=$10,
        events_replies_only=$3 AND ($5::text[] IS NOT NULL OR $8 OR $9 OR $10),
        notice_members_revision=notice_members_revision+CASE WHEN $11::bool THEN 1 ELSE 0 END,
        updated_at=NOW() WHERE account_id=$1 AND id=$2`,
		account, client, on, legacy, list, sendOnly, groups, notices.NoticeProactive, notices.NoticeDelegated, notices.NoticeTeam, membersChanged); err != nil {
		return mcpMapEventConstraint(err)
	}
	if membersChanged || !slices.Equal(noticePurposes(current), noticePurposes(notices)) {
		if err := replaceMCPNoticeMembersTx(ctx, tx, account, client, user, current, notices); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO mcp_audit_events(client_id,event_type,account_ids,metadata)
        VALUES($1,'events_configuration_updated',ARRAY[$2::text],jsonb_build_object('actor_id',$3::uuid,'enabled',$4::boolean,'phone_count',$5::int,'group_mentions',$6::boolean,
            'notice_proactive',$7::boolean,'notice_delegated',$8::boolean,'notice_team',$9::boolean,'notice_members_changed',$10::boolean,'consent_recorded',$11::boolean))`,
		client, account.String(), user, on, len(phones), groups, notices.NoticeProactive, notices.NoticeDelegated, notices.NoticeTeam, membersChanged, noticeAudienceExpanded(current, notices))
	return err
}

// createMCPEventCodeGrantTx captures the consent revision inside code creation.
// It never grants history and cannot be retrofitted to an existing session.
func createMCPEventCodeGrantTx(ctx context.Context, tx pgx.Tx, codeID uuid.UUID, actor MCPChatActor, revision int64, binding []byte) error {
	tag, err := tx.Exec(ctx, `INSERT INTO mcp_event_code_grants(code_id,account_id,client_id,user_id,events_revision,device_id,epoch_id,event_replies_only,include_sender_identity,include_member_services,reconnect_binding)
	 SELECT oc.id,c.account_id,c.id,oc.user_id,c.events_revision,line.device_id,line.epoch_id,c.events_replies_only,true,true,$6
	 FROM mcp_oauth_codes oc JOIN mcp_clients c ON c.id=oc.client_id
	 JOIN mcp_chat_account_admins a ON a.account_id=c.account_id AND a.user_id=oc.user_id
	 JOIN mcp_verified_chat_lines line ON line.account_id=c.account_id AND line.device_id=c.sender_device_id AND line.epoch_id=c.sender_epoch_id AND line.owner_id=c.sender_owner_id AND line.phone=c.sender_phone
	 WHERE oc.id=$1 AND c.account_id=$2 AND c.id=$3 AND oc.user_id=$4 AND c.status='active' AND c.events_enabled
	 AND c.events_revision=$5 AND line.device_status='connected' AND 'mcp:send'=ANY(string_to_array(oc.scope,' '))`, codeID, actor.Account, actor.Client, actor.User, revision, binding)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrMCPEventUnauthorized
	}
	return nil
}

func ExchangeMCPEventCodeGrantTx(ctx context.Context, tx pgx.Tx, codeID, sessionID uuid.UUID) error {
	// A revoked code grant is retained as a revoked session snapshot. It must
	// never inherit a newer client configuration during refresh. Identity
	// disclosure belongs to the actual approval, including pre-upgrade codes.
	_, err := tx.Exec(ctx, `INSERT INTO mcp_event_session_grants(session_id,account_id,client_id,user_id,events_revision,device_id,epoch_id,include_sender_identity,include_member_services,revoked_at)
	 SELECT s.id,g.account_id,g.client_id,g.user_id,g.events_revision,g.device_id,g.epoch_id,
	 g.include_sender_identity AND g.revoked_at IS NULL AND c.events_enabled AND g.events_revision=c.events_revision,
	 g.include_member_services AND g.include_sender_identity AND g.revoked_at IS NULL AND c.events_enabled AND g.events_revision=c.events_revision,
	 CASE WHEN g.revoked_at IS NULL AND c.events_enabled AND g.events_revision=c.events_revision THEN NULL ELSE COALESCE(g.revoked_at,NOW()) END
	 FROM mcp_event_code_grants g JOIN mcp_clients c ON c.id=g.client_id AND c.account_id=g.account_id
	 JOIN mcp_sessions s ON s.id=$2 AND s.client_id=g.client_id AND s.user_id=g.user_id WHERE g.code_id=$1`, codeID, sessionID)
	return err
}

func (r *MCPRepository) GetMCPEventAuthority(ctx context.Context, actor MCPChatActor) (*MCPEventAuthority, error) {
	a := &MCPEventAuthority{}
	err := r.db.QueryRow(ctx, `SELECT g.events_revision,g.device_id,g.epoch_id,c.events_authorized_phones FROM mcp_active_event_grants g
        JOIN mcp_clients c ON c.id=g.client_id AND c.account_id=g.account_id
        WHERE g.account_id=$1 AND g.client_id=$2 AND g.user_id=$3 AND g.session_id=$4`, actor.Account, actor.Client, actor.User, actor.Session).Scan(&a.Revision, &a.DeviceID, &a.EpochID, &a.AuthorizedPhones)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrMCPEventUnauthorized
	}
	return a, err
}

func (r *MCPRepository) HasMCPEventGrant(ctx context.Context, actor MCPChatActor) (bool, error) {
	_, err := r.GetMCPEventAuthority(ctx, actor)
	if errors.Is(err, ErrMCPEventUnauthorized) {
		return false, nil
	}
	return err == nil, err
}

func (r *MCPRepository) UpsertMCPEventSubscription(ctx context.Context, actor MCPChatActor, sub MCPEventSubscription) (*MCPEventSubscription, error) {
	if sub.ID == "" || sub.CallbackURL == "" || sub.SecretCiphertext == "" || !sub.ExpiresAt.After(time.Now()) || sub.ExpiresAt.After(time.Now().Add(25*time.Hour)) {
		return nil, ErrMCPEventUnauthorized
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var revision int64
	if err = tx.QueryRow(ctx, `SELECT g.events_revision FROM mcp_clients c JOIN mcp_active_event_grants g ON g.client_id=c.id WHERE g.account_id=$1 AND g.client_id=$2 AND g.user_id=$3 AND g.session_id=$4 FOR UPDATE OF c`, actor.Account, actor.Client, actor.User, actor.Session).Scan(&revision); err != nil {
		return nil, ErrMCPEventUnauthorized
	}
	// Expiration can remove authority without changing session.status, so no
	// retirement trigger has run. Release only durably invalid destinations;
	// a temporary disconnect must preserve their exclusive subscription.
	if _, err = tx.Exec(ctx, `WITH retired AS (
	 UPDATE mcp_event_subscriptions s SET status='closed',updated_at=NOW()
	 WHERE s.client_id=$1 AND s.account_id=$2 AND s.status='active'
	 AND (s.expires_at<=NOW() OR NOT EXISTS(SELECT FROM mcp_authorized_event_grants g
	  WHERE g.account_id=s.account_id AND g.client_id=s.client_id AND g.user_id=s.user_id
	  AND g.session_id=s.session_id AND g.events_revision=s.events_revision))
	 RETURNING s.id,s.account_id
	) UPDATE mcp_event_outbox o SET status='cancelled',lease_until=NULL,lease_id=NULL,last_error='authorization_revoked'
	 FROM retired s WHERE o.subscription_id=s.id AND o.account_id=s.account_id AND o.status IN ('pending','retry','sending')`, actor.Client, actor.Account); err != nil {
		return nil, err
	}
	// A delayed subscribe from the previous session must not take the
	// verified destination back, even after its new owner unsubscribes.
	var existing string
	var stale bool
	err = tx.QueryRow(ctx, `SELECT s.id, s.session_id<>incoming.id AND incoming.first_seen_at<=owner.first_seen_at
	 FROM mcp_event_subscriptions s
	 JOIN mcp_sessions owner ON owner.client_id=s.client_id AND owner.id=s.session_id
	 JOIN mcp_sessions incoming ON incoming.client_id=s.client_id AND incoming.id=$3
	 WHERE s.account_id=$1 AND s.client_id=$2 AND (s.status='active' OR s.id=$4)
	 ORDER BY (s.status='active') DESC LIMIT 1`,
		actor.Account, actor.Client, actor.Session, sub.ID).Scan(&existing, &stale)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if existing != "" && existing != sub.ID {
		return nil, ErrMCPEventConflict
	}
	if stale {
		return nil, ErrMCPEventUnauthorized
	}
	// ID is not authority. An existing ID must belong to this exact principal.
	var storedOwner bool
	if err = tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM mcp_event_subscriptions WHERE id=$1 AND (account_id<>$2 OR client_id<>$3 OR user_id<>$4 OR callback_url<>$5 OR event_name<>$6))`, sub.ID, actor.Account, actor.Client, actor.User, sub.CallbackURL, MCPAssistantMessageEvent).Scan(&storedOwner); err != nil {
		return nil, err
	}
	if !storedOwner {
		return nil, ErrMCPEventUnauthorized
	}
	err = tx.QueryRow(ctx, `INSERT INTO mcp_event_subscriptions(id,account_id,client_id,user_id,session_id,events_revision,event_name,callback_url,secret_ciphertext,expires_at)
	 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
	 ON CONFLICT(id) DO UPDATE SET session_id=EXCLUDED.session_id,events_revision=EXCLUDED.events_revision,
	 previous_secret_ciphertext=CASE WHEN mcp_event_subscriptions.secret_ciphertext<>EXCLUDED.secret_ciphertext THEN mcp_event_subscriptions.secret_ciphertext ELSE mcp_event_subscriptions.previous_secret_ciphertext END,
	 secret_rotated_at=CASE WHEN mcp_event_subscriptions.secret_ciphertext<>EXCLUDED.secret_ciphertext THEN NOW() ELSE mcp_event_subscriptions.secret_rotated_at END,
	 secret_ciphertext=EXCLUDED.secret_ciphertext,expires_at=EXCLUDED.expires_at,status='active',last_error='',updated_at=NOW()
	 RETURNING id,callback_url,secret_ciphertext,previous_secret_ciphertext,secret_rotated_at,expires_at`, sub.ID, actor.Account, actor.Client, actor.User, actor.Session, revision, MCPAssistantMessageEvent, sub.CallbackURL, sub.SecretCiphertext, sub.ExpiresAt).Scan(&sub.ID, &sub.CallbackURL, &sub.SecretCiphertext, &sub.PreviousSecretCiphertext, &sub.SecretRotatedAt, &sub.ExpiresAt)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &sub, nil
}

func (r *MCPRepository) UnsubscribeMCPEventSubscription(ctx context.Context, actor MCPChatActor, id string) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var client uuid.UUID
	if err = tx.QueryRow(ctx, `SELECT c.id FROM mcp_clients c JOIN mcp_active_chat_grants_v2 g ON g.client_id=c.id WHERE g.account_id=$1 AND g.client_id=$2 AND g.user_id=$3 AND g.session_id=$4 FOR UPDATE OF c`, actor.Account, actor.Client, actor.User, actor.Session).Scan(&client); err != nil {
		return ErrMCPEventUnauthorized
	}
	closed, err := tx.Exec(ctx, `UPDATE mcp_event_subscriptions SET status='closed',updated_at=NOW()
	 WHERE id=$1 AND account_id=$2 AND client_id=$3 AND user_id=$4 AND session_id=$5`,
		id, actor.Account, actor.Client, actor.User, actor.Session)
	if err != nil {
		return err
	}
	if closed.RowsAffected() == 0 {
		return ErrMCPEventUnauthorized
	}
	if _, err = tx.Exec(ctx, `UPDATE mcp_event_outbox SET status='cancelled',lease_until=NULL,lease_id=NULL,last_error='unsubscribed'
	 WHERE subscription_id=$1 AND account_id=$2 AND grant_session_id=$3 AND status IN ('pending','retry','sending')`,
		id, actor.Account, actor.Session); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// The sender predicate is repeated for enqueue, delivery and attachment access.
// PN is provider evidence; LID only resolves inside this device's live generation.
const mcpEventMessageJoinPrefix = ` JOIN messages m ON m.id=o.message_id AND m.account_id=o.account_id
 JOIN chats ch ON ch.id=m.chat_id AND ch.account_id=m.account_id
 JOIN mcp_event_subscriptions s ON s.id=o.subscription_id AND s.account_id=o.account_id `

// Resolve one subscription's grant separately. OFFSET 0 deliberately prevents
// PostgreSQL flattening the permission views into the message/identity joins.
// No grant or permission is cached between enqueue, claim and disclosure.
const mcpGrantForSubscription = ` grant_row
 WHERE grant_row.account_id=s.account_id AND grant_row.client_id=s.client_id
 AND grant_row.user_id=s.user_id AND grant_row.session_id=s.session_id
 AND grant_row.events_revision=s.events_revision OFFSET 0) g ON true `
const mcpLiveGrantJoin = ` JOIN LATERAL (SELECT grant_row.* FROM mcp_active_event_grants ` + mcpGrantForSubscription
const mcpDurableGrantJoin = ` JOIN LATERAL (SELECT grant_row.* FROM mcp_authorized_event_grants ` + mcpGrantForSubscription

const mcpEventIdentityJoins = ` JOIN mcp_clients event_client ON event_client.id=g.client_id AND event_client.account_id=g.account_id
 LEFT JOIN whatsapp_identity_scopes scope ON scope.account_id=g.account_id AND scope.device_id=g.device_id AND scope.session_fingerprint=g.session_fingerprint AND scope.session_generation>0
 LEFT JOIN whatsapp_peer_identity_aliases pair ON pair.account_id=scope.account_id AND pair.device_id=scope.device_id AND pair.session_generation=scope.session_generation AND pair.lid_jid=m.from_jid
 LEFT JOIN whatsapp_peer_identity_aliases chat_pair ON chat_pair.account_id=scope.account_id AND chat_pair.device_id=scope.device_id AND chat_pair.session_generation=scope.session_generation AND chat_pair.lid_jid=ch.jid `

const mcpEventMessageJoins = mcpEventMessageJoinPrefix + mcpLiveGrantJoin + mcpEventIdentityJoins

// This projection is used only to retain or retire queued work. It never
// supplies message contents, attachments or an outbound delivery payload.
const mcpAuthorizedEventMessageJoins = mcpEventMessageJoinPrefix + mcpDurableGrantJoin + mcpEventIdentityJoins

// An allowed sender in a different authorized chat is still invalid.
// Resolve both sides independently using the live companion generation.
const mcpEventSenderPN = `(CASE WHEN m.from_jid ~ '^[1-9][0-9]{6,14}@s[.]whatsapp[.]net$' THEN m.from_jid ELSE pair.pn_jid END)`

// A group message has two independent identities. The author must be in the
// account's allowlist and the actual mention metadata must name the verified
// line (PN or LID). Never infer either from text, contact names or a quote.
// EXISTS keeps a repeated mention from duplicating an event.
const mcpEventSenderMatch = ` ('+'||split_part(` + mcpEventSenderPN + `,'@',1)=ANY(event_client.events_authorized_phones)

 AND (m.wa_inbound_lid IS NULL OR EXISTS(
   SELECT FROM whatsapp_peer_identity_aliases native_pair
   WHERE native_pair.account_id=scope.account_id AND native_pair.device_id=scope.device_id
   AND native_pair.session_generation=scope.session_generation AND native_pair.lid_jid=m.wa_inbound_lid
   AND native_pair.pn_jid=` + mcpEventSenderPN + ` AND native_pair.observed_at IS NOT NULL AND native_pair.source_priority>=80
 )) AND (
   (ch.jid ~ '@(s[.]whatsapp[.]net|lid)$'
    AND ` + mcpEventSenderPN + `=(CASE WHEN ch.jid LIKE '%@s.whatsapp.net' THEN ch.jid ELSE chat_pair.pn_jid END))
   OR (
    ch.jid LIKE '%@g.us' AND event_client.events_group_mentions AND event_client.send_only
    AND ch.binding_state='verified_continuity' AND NOT COALESCE(m.is_edited,false)
    AND NOT EXISTS(SELECT FROM chat_group_hidden h WHERE h.account_id=ch.account_id AND h.jid=ch.jid AND h.channel_key=ch.channel_key)
    AND EXISTS(SELECT FROM chat_groups grp WHERE grp.account_id=ch.account_id AND grp.chat_id=ch.id
        AND grp.membership_status='member' AND NOT grp.suspended AND (NOT grp.announce OR grp.is_admin))
    AND EXISTS(SELECT FROM whatsapp_conversation_owners own WHERE own.account_id=g.account_id AND own.id=g.owner_id
        AND ((NULLIF(own.own_pn,'') IS NOT NULL AND m.group_mentions @> jsonb_build_array(jsonb_build_object('jid',own.own_pn)))
          OR (NULLIF(own.own_lid,'') IS NOT NULL AND m.group_mentions @> jsonb_build_array(jsonb_build_object('jid',own.own_lid)))))
   )
 )) `

const mcpEventMessageEligible = ` s.status='active' AND s.expires_at>NOW()
 AND ch.canonical_chat_id IS NULL AND ch.device_id=g.device_id AND ch.whatsapp_owner_id=g.owner_id AND m.device_id=g.device_id
 AND ch.channel_key=clarin_device_chat_channel(g.account_id,g.device_id)
 AND COALESCE(m.provider,'whatsapp_web')='whatsapp_web' AND NOT COALESCE(m.is_from_me,false)
 AND NOT mcp_chat_message_hidden(m.account_id,m.id,m.is_revoked,m.is_view_once,m.mcp_hide_after)
 AND NOT EXISTS(SELECT FROM whatsapp_message_aliases ma WHERE ma.account_id=m.account_id AND ma.alias_message_id=m.id)
 AND o.source_fingerprint=g.session_fingerprint
 AND o.grant_session_id=g.session_id AND o.events_revision=g.events_revision
 AND ` + mcpEventSenderMatch

func enqueueMCPIncomingEventTx(ctx context.Context, tx pgx.Tx, msg *domain.Message) ([]uuid.UUID, error) {
	if !eligibleMCPEventIncoming(ctx, msg) {
		return nil, nil
	}
	fingerprint, _ := ctx.Value(companionSessionKey{}).(string)
	// Serialize enqueue with configuration changes. An unauthorized sender
	// reaches no event/outbox INSERT at all, rather than asking Dot to filter.
	rows, err := tx.Query(ctx, `SELECT c.id FROM mcp_clients c WHERE c.account_id=$1 AND c.sender_device_id=$2 AND c.events_enabled FOR SHARE`, msg.AccountID, *msg.DeviceID)
	if err != nil {
		return nil, err
	}
	configured := false
	for rows.Next() {
		configured = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	if !configured {
		return nil, nil
	}
	inserted, err := tx.Query(ctx, `INSERT INTO mcp_event_outbox(account_id,subscription_id,message_id,event_id,source_fingerprint,grant_session_id,events_revision)
	 SELECT m.account_id,s.id,m.id,'evt_'||gen_random_uuid()::text,$3::text,g.session_id,g.events_revision
	 FROM messages m JOIN chats ch ON ch.id=m.chat_id AND ch.account_id=m.account_id
	 JOIN mcp_event_subscriptions s ON s.account_id=m.account_id
	`+mcpLiveGrantJoin+mcpEventIdentityJoins+`
	 WHERE m.account_id=$1 AND m.id=$2 AND g.device_id=m.device_id AND s.status='active' AND s.expires_at>NOW()
	 AND ch.canonical_chat_id IS NULL AND ch.device_id=g.device_id AND ch.whatsapp_owner_id=g.owner_id AND ch.channel_key=clarin_device_chat_channel(g.account_id,g.device_id)
	 AND g.session_fingerprint=$3 AND COALESCE(m.provider,'whatsapp_web')='whatsapp_web'
	 AND NOT COALESCE(m.is_from_me,false) AND NOT mcp_chat_message_hidden(m.account_id,m.id,m.is_revoked,m.is_view_once,m.mcp_hide_after)
	 AND NOT EXISTS(SELECT FROM whatsapp_message_aliases ma WHERE ma.account_id=m.account_id AND ma.alias_message_id=m.id)
	 AND `+mcpEventSenderMatch+`
	 ON CONFLICT(subscription_id,message_id) DO NOTHING RETURNING id`, msg.AccountID, msg.ID, fingerprint)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(inserted, pgx.RowTo[uuid.UUID])
}

// RetireInvalidMCPEvents is maintenance, never a prerequisite to dispatch.
// Recheck durable consent even for offline lines, delayed retries and leases.
// Limit writes and skip locked rows so maintenance cannot stall a fresh claim.
func (r *MCPRepository) RetireInvalidMCPEvents(ctx context.Context) (int64, error) {
	var queued bool
	if err := r.db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM mcp_event_outbox WHERE status IN ('pending','retry','sending'))`).Scan(&queued); err != nil || !queued {
		return 0, err
	}
	tag, err := r.db.Exec(ctx, `WITH retired AS (
	SELECT target.id FROM mcp_event_outbox target
	WHERE target.status IN ('pending','retry','sending') AND NOT EXISTS(
	  SELECT FROM mcp_event_outbox o `+mcpAuthorizedEventMessageJoins+` WHERE o.id=target.id AND `+mcpEventMessageEligible+`)
	ORDER BY target.created_at,target.id LIMIT 100 FOR UPDATE OF target SKIP LOCKED)
	UPDATE mcp_event_outbox o SET status='cancelled',lease_until=NULL,lease_id=NULL,last_error='authorization_revoked'
	FROM retired WHERE o.id=retired.id`)
	return tag.RowsAffected(), err
}

const mcpEventDue = `((o.status IN ('pending','retry') AND o.next_attempt_at<=NOW()) OR (o.status='sending' AND o.lease_until<NOW()))`

func (r *MCPRepository) ClaimMCPEventDeliveries(ctx context.Context, limit int) ([]MCPEventDelivery, error) {
	if limit < 1 || limit > 10 {
		limit = 1
	}
	// A single statement locks and leases the eligible heads. Avoid planning
	// the permission views for an empty queue or future retries.
	var due bool
	if err := r.db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM mcp_event_outbox o WHERE `+mcpEventDue+`)`).Scan(&due); err != nil || !due {
		return nil, err
	}
	rows, err := r.db.Query(ctx, `WITH selected AS (
	 SELECT o.id FROM mcp_event_outbox o `+mcpEventMessageJoins+`
	 WHERE `+mcpEventDue+`
	 AND `+mcpEventMessageEligible+`
	 AND NOT EXISTS(SELECT FROM mcp_event_outbox earlier WHERE earlier.subscription_id=o.subscription_id AND earlier.status IN ('pending','retry','sending') AND (earlier.created_at,earlier.id)<(o.created_at,o.id))
	 ORDER BY o.created_at,o.id FOR UPDATE OF o SKIP LOCKED LIMIT $1
	), claimed AS (UPDATE mcp_event_outbox o SET status='sending',attempts=attempts+1,lease_until=NOW()+INTERVAL '60 seconds',lease_id=gen_random_uuid() FROM selected WHERE o.id=selected.id RETURNING o.*)
	 SELECT o.id,o.lease_id,o.event_id,o.account_id,s.client_id,s.user_id,s.session_id,o.attempts,
	 s.id,s.callback_url,s.secret_ciphertext,s.previous_secret_ciphertext,s.secret_rotated_at,s.expires_at
	 FROM claimed o JOIN mcp_event_subscriptions s ON s.id=o.subscription_id AND s.account_id=o.account_id`, limit)
	if err != nil {
		return nil, err
	}
	out := []MCPEventDelivery{}
	for rows.Next() {
		var d MCPEventDelivery
		if err = rows.Scan(&d.ID, &d.LeaseID, &d.EventID, &d.Actor.Account, &d.Actor.Client, &d.Actor.User, &d.Actor.Session, &d.Attempts, &d.Subscription.ID, &d.Subscription.CallbackURL, &d.Subscription.SecretCiphertext, &d.Subscription.PreviousSecretCiphertext, &d.Subscription.SecretRotatedAt, &d.Subscription.ExpiresAt); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, d)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (r *MCPRepository) GetMCPEventPayload(ctx context.Context, id uuid.UUID, leaseIDs ...uuid.UUID) (*MCPEventPayload, error) {
	var lease *uuid.UUID
	if len(leaseIDs) > 0 {
		lease = &leaseIDs[0]
	}
	p := &MCPEventPayload{Attachments: []MCPEventAttachment{}}
	var attachment *uuid.UUID
	var mime, name, kind string
	var size int64
	var mediaDeleted bool
	err := r.db.QueryRow(ctx, `SELECT ch.id,m.id,ch.jid LIKE '%@g.us',
     CASE WHEN eg.include_sender_identity THEN '+'||split_part(`+mcpEventSenderPN+`,'@',1) ELSE '' END,
     COALESCE(member.name,''),COALESCE(member.email,''),m.timestamp,COALESCE(m.message_type,'text'),COALESCE(m.body,''),m.media_asset_id,COALESCE(m.media_mimetype,''),COALESCE(m.media_filename,''),COALESCE(m.media_size,0),COALESCE(m.media_deleted,false),
	 (SELECT jsonb_build_object('id',q.id,'author',CASE WHEN q.is_from_me THEN 'Clarín' ELSE 'Usuario autorizado' END,'body',COALESCE(q.body,''),'type',COALESCE(q.message_type,'text'))
	  FROM messages q WHERE ch.jid NOT LIKE '%@g.us' AND q.account_id=m.account_id AND q.chat_id=m.chat_id AND q.message_id=m.quoted_message_id
	  AND NOT mcp_chat_message_hidden(q.account_id,q.id,q.is_revoked,q.is_view_once,q.mcp_hide_after)
	  AND (m.quoted_is_from_me IS NULL OR m.quoted_is_from_me=q.is_from_me)
	  AND (NULLIF(m.quoted_sender,'') IS NULL OR m.quoted_sender=q.from_jid) LIMIT 1)
	 FROM mcp_event_outbox o `+mcpEventMessageJoins+`
	 JOIN mcp_event_session_grants eg ON eg.session_id=g.session_id AND eg.account_id=g.account_id
	     AND eg.client_id=g.client_id AND eg.user_id=g.user_id AND eg.events_revision=g.events_revision AND eg.revoked_at IS NULL
	 LEFT JOIN mcp_notice_members member ON eg.include_sender_identity AND eg.include_member_services
	     AND member.account_id=g.account_id AND member.client_id=g.client_id AND member.phone='+'||split_part(`+mcpEventSenderPN+`,'@',1)
	 WHERE o.id=$1 AND `+mcpEventMessageEligible+`
	 AND ($2::uuid IS NULL OR (o.status='sending' AND o.lease_id=$2 AND o.lease_until>NOW()))`, id, lease).Scan(&p.ChatID, &p.MessageID, &p.Group, &p.SenderPhone, &p.SenderName, &p.SenderEmail,
		&p.Timestamp, &p.Type, &p.Text, &attachment, &mime, &name, &size, &mediaDeleted, &p.ReplyTo)
	if errors.Is(err, pgx.ErrNoRows) {
		// Only a worker holding the current, unexpired lease can distinguish a
		// transient read failure. The line may already have reconnected between
		// snapshots; durable eligibility still means retry, without content.
		// External reads without a worker lease retain their strict denial.
		if lease != nil {
			var authorized bool
			if err := r.db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM mcp_event_outbox o `+mcpAuthorizedEventMessageJoins+`
			 WHERE o.id=$1 AND o.status='sending' AND o.lease_id=$2 AND o.lease_until>NOW()
			 AND `+mcpEventMessageEligible+`)`, id, *lease).Scan(&authorized); err != nil {
				return nil, err
			}
			if authorized {
				return nil, ErrMCPEventTemporarilyUnavailable
			}
		}
		return nil, ErrMCPEventUnauthorized
	}
	if err != nil {
		return nil, err
	}
	kind = p.Type
	if kind == domain.MessageTypeImage || kind == domain.MessageTypeVideo || kind == domain.MessageTypeAudio || kind == domain.MessageTypeDocument || kind == domain.MessageTypeGIF || kind == domain.MessageTypeSticker {
		a := MCPEventAttachment{Kind: kind, Filename: name, MIMEType: mime, SizeBytes: size, Availability: "unavailable"}
		if attachment != nil {
			a.ID = *attachment
			var active bool
			if !mediaDeleted {
				if err = r.db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM media_assets WHERE id=$1 AND account_id=(SELECT account_id FROM mcp_event_outbox WHERE id=$2) AND status='active' AND deleted_at IS NULL)`, a.ID, id).Scan(&active); err != nil {
					return nil, err
				}
			}
			if active {
				a.Availability = "available"
			}
		}
		p.Attachments = append(p.Attachments, a)
	}
	return p, nil
}

func (r *MCPRepository) GetMCPEventAttachment(ctx context.Context, actor MCPChatActor, eventID string, attachmentID uuid.UUID) (*MCPEventAttachment, error) {
	a := &MCPEventAttachment{Availability: "available"}
	err := r.db.QueryRow(ctx, `SELECT asset.id,ch.jid LIKE '%@g.us',COALESCE(m.message_type,''),COALESCE(asset.filename,''),asset.content_type,asset.size_bytes,asset.object_key
	 FROM mcp_event_outbox o `+mcpEventMessageJoins+`
	 JOIN media_assets asset ON asset.account_id=m.account_id AND asset.id=m.media_asset_id AND asset.status='active' AND asset.deleted_at IS NULL
	 WHERE o.event_id=$1 AND asset.id=$2 AND g.account_id=$3 AND g.client_id=$4 AND g.user_id=$5 AND g.session_id=$6
	 AND o.status IN ('sending','delivered') AND NOT COALESCE(m.media_deleted,false) AND `+mcpEventMessageEligible, eventID, attachmentID, actor.Account, actor.Client, actor.User, actor.Session).Scan(&a.ID, &a.Group, &a.Kind, &a.Filename, &a.MIMEType, &a.SizeBytes, &a.ObjectKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrMCPEventUnauthorized
	}
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(a.ObjectKey, actor.Account.String()+"/") || storage.IsPrivateObjectKey(a.ObjectKey) || storage.IsAccountStatusObjectKey(actor.Account, a.ObjectKey) {
		return nil, ErrMCPEventUnauthorized
	}
	return a, nil
}

func (r *MCPRepository) GetMCPEventMessage(ctx context.Context, actor MCPChatActor, eventID string) (*MCPEventPayload, error) {
	var id uuid.UUID
	err := r.db.QueryRow(ctx, `SELECT o.id FROM mcp_event_outbox o `+mcpEventMessageJoins+` WHERE o.event_id=$1 AND g.account_id=$2 AND g.client_id=$3 AND g.user_id=$4 AND g.session_id=$5 AND o.status IN ('sending','delivered') AND `+mcpEventMessageEligible, eventID, actor.Account, actor.Client, actor.User, actor.Session).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrMCPEventUnauthorized
	}
	if err != nil {
		return nil, err
	}
	return r.GetMCPEventPayload(ctx, id)
}

// DeferMCPEventDelivery releases a worker's exact lease after an offline read,
// without consuming a callback attempt. A concurrent revocation/private-message
// change permanently cancels the row instead; cancelled or newer leases cannot
// be revived. No subscription state or external reading permission is changed.
func (r *MCPRepository) DeferMCPEventDelivery(ctx context.Context, id, leaseID uuid.UUID, nextAttempt time.Time) error {
	_, err := r.db.Exec(ctx, `WITH validity AS (
	 SELECT EXISTS(SELECT FROM mcp_event_outbox o `+mcpAuthorizedEventMessageJoins+` WHERE o.id=$1 AND `+mcpEventMessageEligible+`) AS authorized
	) UPDATE mcp_event_outbox o SET status=CASE WHEN v.authorized THEN 'retry' ELSE 'cancelled' END,
	 attempts=CASE WHEN v.authorized THEN GREATEST(o.attempts-1,0) ELSE o.attempts END,
	 last_error=CASE WHEN v.authorized THEN 'line_unavailable' ELSE 'authorization_revoked' END,
	 next_attempt_at=$3,lease_until=NULL,lease_id=NULL
	 FROM validity v WHERE o.id=$1 AND o.lease_id=$2 AND o.status='sending'`, id, leaseID, nextAttempt)
	return err
}

func (r *MCPRepository) FinishMCPEventDelivery(ctx context.Context, id, leaseID uuid.UUID, status, lastError string, nextAttempt time.Time) error {
	if status != "delivered" && status != "retry" && status != "failed" && status != "cancelled" {
		return errors.New("invalid MCP event delivery status")
	}
	allowed := map[string]bool{"": true, "connection_refused": true, "database_error": true, "database_timeout": true, "database_cancelled": true, "timeout": true, "tls_error": true, "http_4xx": true, "http_5xx": true, "challenge_failed": true, "authorization_revoked": true, "payload_too_large": true, "gone": true}
	if !allowed[lastError] {
		lastError = "http_4xx"
	}
	// Exhausted local read failures retire this event only. They say nothing
	// about the remote subscription and must not cancel unrelated queued work.
	// A response may have arrived during the HTTP request. Never reopen it.
	_, err := r.db.Exec(ctx, `WITH finished AS(UPDATE mcp_event_outbox SET status=$3,last_error=$4,next_attempt_at=$5,lease_until=NULL,lease_id=NULL,
     delivered_at=CASE WHEN $3='delivered' THEN NOW() ELSE delivered_at END,
     task_status=CASE WHEN $3='delivered' THEN COALESCE(task_status,'processing') ELSE task_status END,
     task_updated_at=CASE WHEN $3='delivered' THEN COALESCE(task_updated_at,NOW()) ELSE task_updated_at END
     WHERE id=$1 AND lease_id=$2 AND status='sending' RETURNING subscription_id)
	 UPDATE mcp_event_subscriptions s SET last_delivered_at=CASE WHEN $3='delivered' THEN NOW() ELSE last_delivered_at END,last_error=$4,updated_at=NOW(),status=CASE WHEN $3='failed'
     AND $4 NOT IN ('database_error','database_timeout','database_cancelled') THEN 'error' ELSE status END FROM finished WHERE s.id=finished.subscription_id`, id, leaseID, status, lastError, nextAttempt)
	return err
}
