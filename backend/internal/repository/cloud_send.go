package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

var (
	ErrCloudMarketingOptInRequired = errors.New("marketing requires explicit WhatsApp consent")
	ErrCloudUtilityOptInRequired   = errors.New("imported conversation requires explicit WhatsApp consent")
	ErrCloudOptInRequired          = errors.New("no active WhatsApp consent for this recipient")
	ErrCloudContactSuppressed      = errors.New("WhatsApp contact suppressed")
	ErrCloudPhoneRetired           = errors.New("WhatsApp number has changed on this line")
)

type CloudWindowClosed struct{ ExpiresAt *time.Time }

func (*CloudWindowClosed) Error() string { return "no current WhatsApp service conversation" }

// CloudOptInEvidence is an explicit statement by the authenticated operator.
// Receipt of an inbound message is never a source of marketing authorization.
type CloudOptInEvidence struct {
	Actor        uuid.UUID
	Source, Note string
}

func manualCloudConsentSource(source string) bool {
	switch source {
	case "website_form", "in_person", "phone_call", "contract", "imported_evidence":
		return true
	default:
		return false
	}
}

func (e CloudOptInEvidence) Valid() bool {
	return e.Actor != uuid.Nil && manualCloudConsentSource(e.Source)
}

// Recheck the line after any network access. In particular a catalog refresh
// must never turn an unsuccessful subscription, pause or offboarding into
// authority to send. Neither a phone number nor an account alone identifies it.
const cloudLineIdentity = ` d.account_id=$1 AND d.id=$2 AND d.provider='whatsapp_cloud_api'
 AND d.waba_id=$3 AND d.phone_number_id=$4 AND d.delete_operation_id IS NULL
 AND NOT EXISTS (SELECT FROM cloud_coexistence x WHERE x.account_id=d.account_id
   AND x.device_id=d.id AND x.lifecycle<>'connected')
 AND EXISTS (SELECT FROM whatsapp_cloud_credentials k WHERE k.account_id=d.account_id
   AND k.device_id=d.id AND (k.token_expires_at IS NULL OR k.token_expires_at>now()+interval '1 minute'))`

const activeCloudLine = cloudLineIdentity + ` AND d.status='connected' AND d.api_sending_enabled
 AND d.api_webhook_status IN ('subscribed','receiving')`

// StoreCloudCatalog commits a complete snapshot, or leaves the previous one
// intact. Signup and explicit reconnection activate the line separately, after
// subscribing the app. A standalone refresh can only enable templates.
func (r CloudSync) StoreCloudCatalog(ctx context.Context, d *domain.Device, templates []*domain.WhatsAppMessageTemplate, refresh bool) error {
	tx, err := r.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	query := `SELECT id FROM devices d WHERE ` + cloudLineIdentity + ` FOR UPDATE`
	if refresh {
		query = `UPDATE devices d SET api_templates_enabled=TRUE,updated_at=now()
 WHERE ` + activeCloudLine + ` RETURNING id`
	}
	var id uuid.UUID
	if err = tx.QueryRow(ctx, query, d.AccountID, d.ID, d.WABAID, d.PhoneNumberID).Scan(&id); err != nil {
		return err
	}
	api := &WhatsAppAPIRepository{db: tx}
	active := make([]string, 0, len(templates))
	for _, t := range templates {
		if t.AccountID != d.AccountID || t.DeviceID == nil || *t.DeviceID != d.ID || t.MetaTemplateID == nil {
			return ErrChatBindingChanged
		}
		if err = api.UpsertSyncedTemplate(ctx, t); err != nil {
			return err
		}
		active = append(active, *t.MetaTemplateID)
	}
	if err = api.DeleteStaleSyncedTemplates(ctx, d.AccountID, d.ID, active); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Imported messages identify an existing conversation. They never grant
// permission or open a service window, even if they arrived recently.
const cloudImportedConversation = `EXISTS (SELECT FROM messages h
 WHERE h.account_id=c.account_id AND h.device_id=c.device_id AND h.chat_id=c.id
 AND h.provider='whatsapp_cloud_api' AND h.sender->>'origin'='history')`

// CheckCloudConversation requires an exact, current account/line/chat/contact
// binding. A masked identifier is never a telephone opt-in. Its single-use
// utility confirmation also requires a live inbound message on this line.
func (r CloudSync) CheckCloudConversation(ctx context.Context, d *domain.Device, chat *domain.Chat, recipient string, template *domain.WhatsAppMessageTemplate) error {
	private := strings.HasSuffix(chat.JID, "@bsuid")
	var permitted, recent, validTemplate, requestUtilityConsent bool
	var consentSource *string
	var expires *time.Time
	var templateID *uuid.UUID
	var category, name, language string
	var metaID *string
	if template != nil {
		templateID, category, name, language, metaID = &template.ID, template.Category, template.Name, template.Language, template.MetaTemplateID
	}
	err := r.DB.QueryRow(ctx, `SELECT
    CASE WHEN $9::uuid IS NULL THEN true
      WHEN $8::bool THEN NOT EXISTS (SELECT FROM whatsapp_opt_ins i
        WHERE i.account_id=c.account_id AND i.contact_id=c.contact_id AND i.revoked_at IS NOT NULL)
      ELSE consent.revoked_at IS NULL AND (consent.contact_id IS NULL OR consent.contact_id=c.contact_id) END,
    CASE WHEN consent.contact_id=c.contact_id AND consent.consented_at<=now() THEN consent.source END,
    ($9::uuid IS NOT NULL AND NOT $8::bool) OR (coalesce(c.customer_service_window_expires_at>now(),false)
       AND ($9::uuid IS NULL OR EXISTS (SELECT FROM messages m
          WHERE m.account_id=c.account_id AND m.device_id=c.device_id AND m.chat_id=c.id
          AND m.provider=d.provider AND m.from_jid=c.jid AND m.is_from_me=false
          AND NOT coalesce(m.is_revoked,false) AND coalesce(m.sender->>'origin','')<>'history'
          AND m.timestamp>now()-interval '24 hours' AND m.timestamp<=now()))),
    $9::uuid IS NULL OR (d.api_templates_enabled AND EXISTS (SELECT FROM whatsapp_message_templates t
       WHERE t.account_id=d.account_id AND t.device_id=d.id AND t.id=$9 AND lower(t.status)='approved'
       AND t.category=$11 AND t.name=$12 AND t.language=$13 AND t.meta_template_id=$14)),
    c.customer_service_window_expires_at,
    CASE WHEN NOT $8::bool AND $9::uuid IS NOT NULL AND upper($11::text)='UTILITY'
      AND consent.phone IS NULL AND c.jid=$10::text||'@s.whatsapp.net'
      THEN `+cloudImportedConversation+` ELSE false END
 FROM devices d JOIN chats c ON c.account_id=d.account_id AND c.device_id=d.id
 JOIN contacts peer ON peer.account_id=c.account_id AND peer.id=c.contact_id
 LEFT JOIN whatsapp_opt_ins consent ON NOT $8::bool AND consent.account_id=c.account_id AND consent.phone=$10
 WHERE `+activeCloudLine+` AND c.id=$5 AND c.jid=$6 AND c.contact_id=$7
 AND c.canonical_chat_id IS NULL AND c.cloud_address_retired_at IS NULL AND c.channel_key='whatsapp_cloud_api:'||d.id::text
 AND NOT peer.is_group AND NOT coalesce(peer.do_not_contact,false)
 AND (NOT $8::bool OR EXISTS (SELECT FROM cloud_peer_addresses p WHERE p.account_id=d.account_id
   AND p.device_id=d.id AND p.retired_at IS NULL AND p.waba_id=d.waba_id AND p.peer_jid=c.jid AND p.bsuid=$10))`,
		d.AccountID, d.ID, d.WABAID, d.PhoneNumberID, chat.ID, chat.JID, chat.ContactID,
		private, templateID, recipient, category, name, language, metaID).Scan(&permitted, &consentSource, &recent, &validTemplate, &expires, &requestUtilityConsent)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrChatBindingChanged
	case err != nil:
		return err
	case !validTemplate:
		return ErrChatBindingChanged
	case !permitted:
		return ErrCloudOptInRequired
	case requestUtilityConsent:
		return ErrCloudUtilityOptInRequired
	case !private && strings.EqualFold(category, "MARKETING"):
		if err := cloudMarketingPermission(ctx, r.DB, d, recipient, chat.ContactID); err != nil {
			return err
		}
		if consentSource == nil {
			return ErrCloudMarketingOptInRequired
		}
	case !private && template != nil && consentSource == nil:
		return ErrCloudOptInRequired
	case !recent:
		return &CloudWindowClosed{ExpiresAt: expires}
	}
	return nil
}

// PrepareCloudTemplate is called only after validating the request, operator,
// suppression, template, credential and rate limits. Keep consent and creation
// atomic. An explicit opt-out must survive another attempt to open a chat.
func (r CloudSync) PrepareCloudTemplate(ctx context.Context, d *domain.Device, template *domain.WhatsAppMessageTemplate, existing *domain.Chat, phone string, evidence CloudOptInEvidence) (*domain.Chat, error) {
	if !evidence.Valid() || template == nil || phone == "" || strings.Trim(phone, "0123456789") != "" {
		return nil, ErrCloudOptInRequired
	}
	tx, err := r.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	jid := phone + "@s.whatsapp.net"
	if err = lockPrivatePeerAddress(ctx, tx, d.AccountID, jid); err != nil {
		return nil, err
	}
	var id uuid.UUID
	var retired bool
	err = tx.QueryRow(ctx, `SELECT t.id, EXISTS(SELECT FROM cloud_retired_phones p WHERE p.account_id=d.account_id
 AND p.device_id=d.id AND p.waba_id=d.waba_id AND p.peer_jid=$10)
 FROM devices d JOIN whatsapp_message_templates t
 ON t.account_id=d.account_id AND t.device_id=d.id
 WHERE `+activeCloudLine+` AND d.api_templates_enabled AND t.id=$5 AND lower(t.status)='approved'
 AND t.meta_template_id=$6 AND t.category=$7 AND t.name=$8 AND t.language=$9
 FOR SHARE OF d,t`,
		d.AccountID, d.ID, d.WABAID, d.PhoneNumberID, template.ID, template.MetaTemplateID, template.Category, template.Name, template.Language, jid).Scan(&id, &retired)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrChatBindingChanged
	}
	if err != nil {
		return nil, err
	}
	if retired {
		return nil, ErrCloudPhoneRetired
	}
	var owner *uuid.UUID
	// A utility challenge was issued only for a previously absent grant.
	// Never overwrite a grant or revocation recorded after that check.
	importedUtility := existing != nil && strings.EqualFold(template.Category, "UTILITY")
	err = tx.QueryRow(ctx, `INSERT INTO whatsapp_opt_ins AS i
 (account_id,phone,source,proof_note,consented_at,created_by) VALUES($1,$2,$3,$4,now(),$5)
 ON CONFLICT(account_id,phone) DO UPDATE SET source=EXCLUDED.source,proof_note=EXCLUDED.proof_note,
 consented_at=now(),created_by=EXCLUDED.created_by,updated_at=now() WHERE i.revoked_at IS NULL AND NOT $6::boolean
 RETURNING contact_id`, d.AccountID, phone, evidence.Source, evidence.Note, evidence.Actor, importedUtility).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrCloudOptInRequired
	}
	if err != nil {
		return nil, err
	}
	var contact uuid.UUID
	var name string
	if existing != nil {
		// An existing conversation must not be recreated if its ownership
		// changed while the operator confirmed consent.
		err = tx.QueryRow(ctx, `SELECT c.contact_id FROM chats c
 JOIN contacts p ON p.account_id=c.account_id AND p.id=c.contact_id
 WHERE c.account_id=$1 AND c.device_id=$2 AND c.id=$3 AND c.contact_id=$4 AND c.jid=$5
 AND c.channel_key='whatsapp_cloud_api:'||$2::uuid::text AND c.canonical_chat_id IS NULL AND c.cloud_address_retired_at IS NULL
 AND NOT p.is_group AND NOT p.do_not_contact
 AND (NOT $6::boolean OR `+cloudImportedConversation+`) FOR SHARE OF c,p`, d.AccountID, d.ID, existing.ID, existing.ContactID, jid, importedUtility).Scan(&contact)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrChatBindingChanged
		}
		if err != nil {
			return nil, err
		}
		if owner != nil && *owner != contact {
			return nil, ErrCloudOptInRequired
		}
		if importedUtility {
			// Enforce the same unambiguous telephone ownership as a new
			// conversation, without creating a second contact or chat.
			if _, _, err = cloudContactForPhone(ctx, tx, d, jid, phone, &contact); err != nil {
				return nil, err
			}
		} else if blocked, err := isOutboundSuppressed(ctx, tx, d.AccountID, []string{jid}); err != nil {
			return nil, err
		} else if blocked {
			return nil, ErrCloudContactSuppressed
		}
	} else {
		contact, name, err = cloudContactForPhone(ctx, tx, d, jid, phone, owner)
		if err != nil {
			return nil, err
		}
	}
	if owner == nil {
		if _, err = tx.Exec(ctx, `UPDATE whatsapp_opt_ins SET contact_id=$3 WHERE account_id=$1 AND phone=$2`, d.AccountID, phone, contact); err != nil {
			return nil, err
		}
	}
	if strings.EqualFold(template.Category, "MARKETING") {
		if err := recordCloudMarketingConsent(ctx, tx, d, phone, contact, evidence); err != nil {
			return nil, err
		}
	}
	if existing != nil {
		return existing, tx.Commit(ctx)
	}
	_, err = tx.Exec(ctx, `INSERT INTO chats(account_id,device_id,contact_id,jid,name,channel_key)
 VALUES($1,$2,$3,$4,$5,'whatsapp_cloud_api:'||$2::uuid::text)
 ON CONFLICT(account_id,channel_key,jid) DO NOTHING`, d.AccountID, d.ID, contact, jid, name)
	if err != nil {
		return nil, err
	}
	chat := &domain.Chat{}
	err = tx.QueryRow(ctx, `SELECT id,account_id,device_id,contact_id,jid,name,last_message,last_message_at,
 unread_count,is_archived,is_pinned,created_at,updated_at
 FROM chats c WHERE c.account_id=$1 AND c.device_id=$2 AND c.contact_id=$3 AND c.jid=$4
 AND c.channel_key='whatsapp_cloud_api:'||$2::uuid::text AND c.canonical_chat_id IS NULL
 AND c.cloud_address_retired_at IS NULL FOR SHARE`,
		d.AccountID, d.ID, contact, jid).Scan(&chat.ID, &chat.AccountID, &chat.DeviceID, &chat.ContactID, &chat.JID, &chat.Name,
		&chat.LastMessage, &chat.LastMessageAt, &chat.UnreadCount, &chat.IsArchived, &chat.IsPinned, &chat.CreatedAt, &chat.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrChatBindingChanged
	}
	if err != nil {
		return nil, err
	}
	setChatIdentityState(chat)
	return chat, tx.Commit(ctx)
}

// Reuse an unambiguous CRM owner without overwriting any contact fields with
// the number typed into the composer. Never infer a private ID from a phone.
func cloudContactForPhone(ctx context.Context, tx pgx.Tx, d *domain.Device, jid, phone string, owner *uuid.UUID) (uuid.UUID, string, error) {
	type contactOwner struct {
		id        uuid.UUID
		jid, name string
	}
	rows, err := tx.Query(ctx, `SELECT c.id,c.jid,coalesce(nullif(trim(c.name),''),nullif(trim(c.push_name),''),$3::text)
 FROM contacts c WHERE c.account_id=$1 AND NOT c.is_group AND (
    lower(btrim(c.jid))=$2 OR clarin_peer_lookup_phone(c.phone)=$3
    OR c.id IN (SELECT contact_id FROM contact_phones WHERE clarin_peer_lookup_phone(phone)=$3)
    OR c.id IN (SELECT contact_id FROM contact_aliases WHERE account_id=$1 AND
      ((alias_type='jid' AND normalized_value=$2) OR (alias_type='phone' AND normalized_value=$3))))
 ORDER BY c.id LIMIT 2 FOR UPDATE`, d.AccountID, jid, phone)
	if err != nil {
		return uuid.Nil, "", err
	}
	candidate, err := pgx.CollectExactlyOneRow(rows, func(row pgx.CollectableRow) (contactOwner, error) {
		var c contactOwner
		err := row.Scan(&c.id, &c.jid, &c.name)
		return c, err
	})
	if errors.Is(err, pgx.ErrTooManyRows) {
		return uuid.Nil, "", ErrContactIdentityConflict
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, "", err
	}
	id, contactJID, name := candidate.id, candidate.jid, candidate.name
	if owner != nil && *owner != id {
		return uuid.Nil, "", ErrCloudOptInRequired
	}
	if id != uuid.Nil && !strings.EqualFold(contactJID, jid) {
		// Do not turn an ambiguous number on a private profile into proof of
		// ownership. Only reuse a previously linked CRM alias or a manual card.
		if strings.HasSuffix(contactJID, "@bsuid") || strings.HasSuffix(contactJID, "@lid") {
			return uuid.Nil, "", ErrContactIdentityConflict
		}
		alias, err := findContactAliasID(ctx, tx, d.AccountID, jid, phone)
		if err != nil {
			return uuid.Nil, "", err
		}
		if alias == nil && strings.HasSuffix(contactJID, "@clarin.contact") {
			tag, err := tx.Exec(ctx, `INSERT INTO contact_aliases(account_id,contact_id,alias_type,alias_value,normalized_value)
 VALUES($1,$2,'jid',$3::text,$3::text) ON CONFLICT DO NOTHING`, d.AccountID, id, jid)
			if err != nil {
				return uuid.Nil, "", err
			}
			if tag.RowsAffected() != 1 {
				return uuid.Nil, "", ErrContactIdentityConflict
			}
		} else if alias == nil || *alias != id {
			return uuid.Nil, "", ErrContactIdentityConflict
		}
	}
	blocked, err := isOutboundSuppressed(ctx, tx, d.AccountID, []string{jid, contactJID})
	if err != nil {
		return uuid.Nil, "", err
	}
	if blocked {
		return uuid.Nil, "", ErrCloudContactSuppressed
	}
	if id == uuid.Nil {
		name = phone
		err = tx.QueryRow(ctx, `INSERT INTO contacts(account_id,device_id,jid,phone,name,is_group)
 VALUES($1,$2,$3,$4::text,$4::text,false) ON CONFLICT(account_id,jid) DO NOTHING RETURNING id`,
			d.AccountID, d.ID, jid, phone).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, "", ErrContactIdentityConflict
		}
	}
	return id, name, err
}
