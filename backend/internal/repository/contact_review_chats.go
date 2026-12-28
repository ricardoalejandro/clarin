package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

// ReviewConversation describes a logical destination. Neither an opaque LID nor
// an authenticated session identifier is a contact phone or a display value.
type ReviewOrigin struct {
	ChatID    uuid.UUID `json:"chat_id"`
	ContactID uuid.UUID `json:"contact_id"`
}
type ReviewConversation struct {
	Origins     []ReviewOrigin `json:"origins"`
	SourceIDs   []uuid.UUID    `json:"source_ids"`
	RootID      uuid.UUID      `json:"root_id"`
	Line        string         `json:"line"`
	Destination string         `json:"destination"`
	Sources     int            `json:"sources"`
	Messages    int            `json:"messages"`
	Visible     int            `json:"visible"`
	Conflict    string         `json:"conflict,omitempty"`
	Verified    bool           `json:"verified"`
	Version     string         `json:"version"`
	Ambiguous   int            `json:"ambiguous,omitempty"`
}

// Acquire the same barriers as peer observations and private opens, before the
// caller locks Contacts. No provider lookup or transport write is performed.
func lockReviewConversationScopes(ctx context.Context, tx pgx.Tx, accountID uuid.UUID, ids []uuid.UUID) error {
	rows, err := tx.Query(ctx, `SELECT d.id FROM devices d WHERE d.account_id=$1 AND d.id IN (
      SELECT device_id FROM chats WHERE account_id=$1 AND contact_id=ANY($2::uuid[])
      UNION SELECT device_id FROM contacts WHERE account_id=$1 AND id=ANY($2::uuid[]))
      AND coalesce(nullif(d.provider,''),'whatsapp_web')='whatsapp_web'
      ORDER BY d.id FOR SHARE OF d`, accountID, ids)
	if err != nil {
		return err
	}
	devices, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	for _, id := range devices {
		if err = lockWhatsAppIdentityScope(ctx, tx, accountID, id); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `SELECT device_id FROM whatsapp_device_owner_epochs WHERE account_id=$1 AND device_id=ANY($2::uuid[]) AND ended_at IS NULL ORDER BY device_id FOR SHARE`, accountID, devices)
	return err
}

type reviewChat struct {
	id, contact, root, device, owner              uuid.UUID
	jid, channel, line, state, pn, lid, tpn, tlid string
	revision, generation                          int64
	active, dated, external                       bool
}

func (c reviewChat) paired() bool {
	return c.active && c.dated && c.pn != "" && c.lid != "" && c.pn == c.tpn && c.lid == c.tlid
}

func (c reviewChat) partition() uuid.UUID {
	if c.root != uuid.Nil {
		return c.root
	}
	return c.id
}

// Resolve both directions, including a *different* current counterpart. A
// query for the requested PN/LID pair alone would miss a reassigned number.
const reviewChatsSQL = `SELECT c.id,c.contact_id,coalesce(c.canonical_chat_id,$3::uuid),
 coalesce(c.device_id,$3::uuid),coalesce(c.whatsapp_owner_id,$3::uuid),
 lower(trim(c.jid)),c.channel_key,coalesce(nullif(trim(d.name),''),'Sin dispositivo'),c.binding_state,
 coalesce(a.pn_jid,''),coalesce(a.lid_jid,''),coalesce(t.pn_jid,''),coalesce(t.lid_jid,''),
 c.binding_revision,coalesce(s.session_generation,0),
 coalesce(s.session_generation>0 AND d.status='connected' AND e.owner_id=c.whatsapp_owner_id
   AND c.binding_state='verified_continuity' AND c.channel_key='whatsapp_web_owner:'||c.whatsapp_owner_id::text,false),
 coalesce(a.source_priority>=80 AND a.observed_at IS NOT NULL,false),
 EXISTS(SELECT FROM chats other WHERE other.account_id=c.account_id AND other.canonical_chat_id=c.id
   AND (other.contact_id IS NULL OR other.contact_id<>ALL($2::uuid[])))
 FROM chats c
 LEFT JOIN devices d ON d.account_id=c.account_id AND d.id=c.device_id AND d.delete_operation_id IS NULL
 LEFT JOIN whatsapp_identity_scopes s ON s.account_id=d.account_id AND s.device_id=d.id
   AND s.session_generation>0 AND s.session_fingerprint<>'' AND coalesce(nullif(d.provider,''),'whatsapp_web')='whatsapp_web'
 LEFT JOIN whatsapp_device_owner_epochs e ON e.account_id=s.account_id AND e.device_id=s.device_id
   AND e.ended_at IS NULL AND e.session_fingerprint=s.session_fingerprint
 LEFT JOIN whatsapp_peer_identity_aliases a ON a.account_id=s.account_id AND a.device_id=s.device_id
   AND a.session_generation=s.session_generation AND c.jid IN (a.pn_jid,a.lid_jid)
 LEFT JOIN whatsapp_transport_pairs t ON t.account_id=s.account_id AND t.device_id=s.device_id
   AND t.session_generation=s.session_generation AND c.jid IN (t.pn_jid,t.lid_jid)
 WHERE c.account_id=$1 AND c.contact_id=ANY($2::uuid[])
   AND (c.jid LIKE '%@lid' OR c.jid LIKE '%@s.whatsapp.net') ORDER BY c.id`

const reviewRouteConflict = "La identidad de WhatsApp cambió o contradice el historial. Revisa la línea y el destinatario."

type reviewChatGroup struct {
	root     reviewChat
	chats    []reviewChat
	merge    bool
	conflict bool
}

func groupReviewChats(chats []reviewChat) ([]*reviewChatGroup, error) {
	roots := map[uuid.UUID]*reviewChatGroup{}
	for _, c := range chats {
		if c.root == uuid.Nil {
			roots[c.id] = &reviewChatGroup{root: c, conflict: c.external || c.state == "conflict" ||
				(c.pn != "" && c.tpn != "" && (c.pn != c.tpn || c.lid != c.tlid))}
		}
	}
	for _, c := range chats {
		if roots[c.partition()] == nil {
			return nil, ErrChatBindingChanged
		}
	}
	// Distinct PN destinations are independent even when the Contact is the
	// same. A LID must have exactly one compatible counterpart on this line.
	for _, l := range roots {
		if !strings.HasSuffix(l.root.jid, "@lid") || l.root.owner == uuid.Nil {
			continue
		}
		var match *reviewChatGroup
		var contrary bool
		for _, p := range roots {
			if l.root.owner != p.root.owner || !strings.HasSuffix(p.root.jid, "@s.whatsapp.net") || p.root.channel != l.root.channel {
				continue
			}
			if l.root.device == p.root.device && l.root.paired() && p.root.paired() &&
				p.root.lid == l.root.jid && l.root.pn == p.root.jid {
				match = p
				continue
			}
			if (p.root.lid != "" && p.root.lid != l.root.jid) || (p.root.tlid != "" && p.root.tlid != l.root.jid) ||
				(l.root.pn != "" && l.root.pn != p.root.jid) || (l.root.tpn != "" && l.root.tpn != p.root.jid) {
				contrary = true
			}
		}
		if match == nil {
			if contrary {
				l.conflict = true
			}
			continue
		}
		match.merge = true
		match.conflict = match.conflict || l.conflict
		roots[l.root.id] = match
	}
	for _, c := range chats {
		group := roots[c.partition()]
		if c.root != uuid.Nil && (c.owner != group.root.owner ||
			(group.merge && c.jid != group.root.pn && c.jid != group.root.lid) ||
			(c.channel == group.root.channel && (!c.paired() || !group.root.paired() ||
				c.device != group.root.device || c.pn != group.root.pn || c.lid != group.root.lid))) {
			group.conflict = true
		}
		group.chats = append(group.chats, c)
	}
	groups := []*reviewChatGroup{}
	for id, g := range roots {
		if id == g.root.id {
			groups = append(groups, g)
		}
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].root.id.String() < groups[j].root.id.String() })
	return groups, nil
}

// The class consists of a provider stanza in a single proven conversation,
// with a resolved author, exact time and matching context. A shared stanza
// with inconsistent metadata stays visible. Do not form pairwise joins for
// histories with more than two physical sources.
const reviewMessageClassesSQL = `WITH physical AS (
 SELECT m.id,m.chat_id,m.device_id,m.message_id,m.timestamp,m.is_from_me,m.is_read,m.provider,m.created_at,
   m.wa_inbound_lid,coalesce(m.is_revoked,false) revoked,
   m.message_type,m.body,m.quoted_message_id,m.quoted_is_from_me,
   m.media_mimetype,m.media_size,m.media_asset_id,coalesce(m.media_deleted,false) removed,
   nullif(m.media_url,'') IS NOT NULL has_media,coalesce(m.media_asset_id::text,nullif(m.media_url,'')) media_origin,
   regexp_replace(lower(trim(m.from_jid)),':[0-9]+@','@') author,
   m.contact_phone,m.poll_question,m.latitude,m.longitude,
   a.canonical_message_id prior
 FROM messages m LEFT JOIN whatsapp_message_aliases a ON a.account_id=m.account_id AND a.alias_message_id=m.id
 WHERE m.account_id=$1 AND m.chat_id=ANY($2::uuid[]) AND ($7::text='' OR m.message_id=$7)
), evidence AS (
 SELECT p.*,
    coalesce(p.author=ANY(CASE WHEN p.is_from_me THEN ARRAY[o.own_pn,o.own_lid]
      ELSE ARRAY[$4::text,$5::text] END),false) AS known_author
 FROM physical p JOIN whatsapp_conversation_owners o ON o.account_id=$1 AND o.id=$3
 WHERE p.prior IS NULL AND $4::text<>'' AND trim(p.message_id)<>''
), repeated AS (
 SELECT message_id,
   count(*)<=cardinality($2::uuid[]) AND bool_and(known_author AND provider IS NOT DISTINCT FROM 'whatsapp_web')
   AND count(DISTINCT (is_from_me,timestamp,message_type,quoted_message_id,quoted_is_from_me,
       contact_phone,poll_question,latitude,longitude))=1
   AND count(DISTINCT ROW(body)) FILTER (WHERE NOT revoked)<=1
   AND count(DISTINCT media_mimetype)<=1 AND count(DISTINCT media_size)<=1
   AND count(DISTINCT media_origin)<=1 AS compatible
 FROM evidence GROUP BY message_id HAVING count(*)>1
), ranked AS (
 SELECT p.id,p.message_id,first_value(p.id) OVER (PARTITION BY p.message_id
   ORDER BY (p.id=$6::uuid), (NOT p.is_from_me AND NOT p.is_read) DESC,
     p.removed DESC,p.has_media DESC,p.created_at,p.id) AS keeper
 FROM evidence p JOIN repeated r ON p.message_id=r.message_id AND r.compatible
), copies AS (SELECT id,keeper FROM ranked WHERE id<>keeper) `

const reviewMessageSummarySQL = reviewMessageClassesSQL + `
 SELECT count(*),count(*) FILTER(WHERE prior IS NULL)-(SELECT count(*) FROM copies),
    (SELECT count(*) FROM repeated WHERE NOT compatible),
    coalesce(md5(string_agg(id::text||coalesce(prior::text,''),',' ORDER BY id)),''),
    coalesce((SELECT md5(string_agg(id::text||keeper::text,',' ORDER BY id)) FROM copies),''),
    EXISTS (SELECT FROM physical m JOIN whatsapp_conversation_owners o ON o.account_id=$1 AND o.id=$3
       WHERE $4::text<>'' AND (m.provider IS DISTINCT FROM 'whatsapp_web'
          OR (nullif(m.wa_inbound_lid,'') IS NOT NULL AND m.wa_inbound_lid<>$5)
          OR (m.is_from_me AND m.author ~ '^[0-9]+@(s[.]whatsapp[.]net|lid)$' AND m.author NOT IN (o.own_pn,o.own_lid))
          OR EXISTS (SELECT FROM whatsapp_device_owner_epochs epoch WHERE epoch.account_id=$1 AND epoch.device_id=m.device_id
              AND epoch.owner_id<>o.id AND epoch.started_at<=m.created_at AND (epoch.ended_at IS NULL OR epoch.ended_at>m.created_at))))
 FROM physical`

const reviewRecordCopiesSQL = reviewMessageClassesSQL + `,
 flattened AS (
    UPDATE whatsapp_message_aliases a SET canonical_message_id=k.keeper FROM copies k
    WHERE a.account_id=$1 AND a.canonical_message_id=k.id)
 INSERT INTO whatsapp_message_aliases(account_id,alias_message_id,canonical_message_id)
 SELECT $1,id,keeper FROM copies`

// Called only on confirmation, after the contact and identity locks. Chat
// locks prevent new inserts, message locks freeze edits during verification.
// The read-only preview uses a repeatable snapshot without these locks.
func lockReviewMessages(ctx context.Context, tx pgx.Tx, accountID uuid.UUID, ids []uuid.UUID) error {
	if _, err := tx.Exec(ctx, `SELECT id FROM chats WHERE account_id=$1 AND contact_id=ANY($2::uuid[])
      AND (jid LIKE '%@s.whatsapp.net' OR jid LIKE '%@lid') ORDER BY id FOR UPDATE`, accountID, ids); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `SELECT m.id FROM messages m JOIN chats c ON c.account_id=m.account_id AND c.id=m.chat_id
      WHERE c.account_id=$1 AND c.contact_id=ANY($2::uuid[]) AND (c.jid LIKE '%@s.whatsapp.net' OR c.jid LIKE '%@lid')
      ORDER BY m.id FOR UPDATE OF m`, accountID, ids)
	return err
}

func reviewConversations(ctx context.Context, tx pgx.Tx, accountID uuid.UUID, ids []uuid.UUID, apply bool) ([]ReviewConversation, error) {
	rows, err := tx.Query(ctx, reviewChatsSQL, accountID, ids, uuid.Nil)
	if err != nil {
		return nil, err
	}
	chats, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (reviewChat, error) {
		var c reviewChat
		err := row.Scan(&c.id, &c.contact, &c.root, &c.device, &c.owner, &c.jid, &c.channel, &c.line, &c.state,
			&c.pn, &c.lid, &c.tpn, &c.tlid, &c.revision, &c.generation, &c.active, &c.dated, &c.external)
		return c, err
	})
	if err != nil {
		return nil, err
	}
	groups, err := groupReviewChats(chats)
	if err != nil {
		return nil, err
	}
	names := map[string]uuid.UUID{}
	for _, g := range groups {
		c := g.root
		if id, ok := names[c.line]; ok && id != c.device {
			names[c.line] = uuid.Nil
		} else {
			names[c.line] = c.device
		}
	}
	result := make([]ReviewConversation, 0, len(groups))
	for _, g := range groups {
		root := g.root
		plan := ReviewConversation{RootID: root.id, SourceIDs: []uuid.UUID{}, Line: root.line, Destination: "Perfil sin número", Verified: g.merge && !g.conflict}
		if names[root.line] == uuid.Nil && root.device != uuid.Nil {
			plan.Line += " · " + root.device.String()[:8]
		}
		if phone := phoneFromJID(root.jid); strings.HasSuffix(root.jid, "@s.whatsapp.net") && phone != "" {
			plan.Destination = "+" + phone
		}
		if g.conflict {
			plan.Conflict = reviewRouteConflict
		}
		if !plan.Verified {
			plan.Destination += " · Independiente"
		}
		hash := sha256.New()
		all := make([]uuid.UUID, 0, len(g.chats))
		for _, c := range g.chats {
			fmt.Fprintf(hash, "%v\n", c)
			all = append(all, c.id)
			plan.Origins = append(plan.Origins, ReviewOrigin{ChatID: c.id, ContactID: c.contact})
			if c.root == uuid.Nil {
				plan.Sources++
				if c.id != root.id {
					plan.SourceIDs = append(plan.SourceIDs, c.id)
				}
			}
		}
		pn, lid := "", ""
		if plan.Verified {
			pn, lid = root.pn, root.lid
		}
		args := []any{accountID, all, root.owner, pn, lid, uuid.Nil, ""}
		var originals, copies string
		var historicalConflict bool
		if err = tx.QueryRow(ctx, reviewMessageSummarySQL, args...).Scan(&plan.Messages, &plan.Visible, &plan.Ambiguous, &originals, &copies, &historicalConflict); err != nil {
			return nil, err
		}
		if historicalConflict {
			plan.Conflict = reviewRouteConflict
			plan.Verified = false
		}
		fmt.Fprint(hash, originals, copies)
		plan.Version = hex.EncodeToString(hash.Sum(nil))
		if apply {
			if plan.Conflict != "" {
				return nil, ErrChatBindingChanged
			}
			if plan.Verified {
				if err = applyReviewChatGroup(ctx, tx, accountID, all, plan, args); err != nil {
					return nil, err
				}
			}
		}
		result = append(result, plan)
	}
	return result, nil
}

func applyReviewChatGroup(ctx context.Context, tx pgx.Tx, account uuid.UUID, all []uuid.UUID, plan ReviewConversation, args []any) error {
	root := plan.RootID
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text,71141))`, account.String()+":"+root.String()); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `WITH prior AS (
        SELECT max(binding_revision)+1 revision,bool_and(is_archived) archived FROM chats
        WHERE account_id=$1 AND id=ANY($2::uuid[]))
      UPDATE chats SET canonical_chat_id=CASE WHEN id=$3 THEN NULL ELSE $3::uuid END,
        is_archived=CASE WHEN id=$3 THEN prior.archived ELSE is_archived END,
        binding_revision=prior.revision,state_version=state_version+1,updated_at=now()
      FROM prior WHERE account_id=$1 AND id=ANY($2::uuid[])`, account, all, root); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO chat_tags(chat_id,tag_id)
      SELECT $3,t.id FROM tags t JOIN chat_tags ct ON ct.tag_id=t.id
      WHERE t.account_id=$1 AND ct.chat_id=ANY($2::uuid[]) ON CONFLICT DO NOTHING`, account, all, root); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, reviewRecordCopiesSQL, args...); err != nil {
		return err
	}
	if err := protectConversationReplicas(ctx, tx, account, root, ""); err != nil {
		return err
	}
	var physical, visible int
	if err := tx.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE a.alias_message_id IS NULL)
      FROM messages m LEFT JOIN whatsapp_message_aliases a ON a.account_id=m.account_id AND a.alias_message_id=m.id
      WHERE m.account_id=$1 AND m.chat_id=ANY($2::uuid[])`, account, all).Scan(&physical, &visible); err != nil {
		return err
	}
	if physical != plan.Messages || visible != plan.Visible {
		return ErrChatBindingChanged
	}
	_, err := tx.Exec(ctx, `WITH visible AS (
      SELECT m.* FROM messages m WHERE m.account_id=$1 AND m.chat_id=ANY($2::uuid[])
      AND NOT EXISTS(SELECT FROM whatsapp_message_aliases a WHERE a.account_id=$1 AND a.alias_message_id=m.id)
     ),latest AS (
        SELECT timestamp,CASE WHEN is_revoked OR is_view_once OR (message_type='audio' AND audio_ptt)
        THEN NULL ELSE body END preview FROM visible ORDER BY timestamp DESC,id DESC LIMIT 1)
     UPDATE chats c SET last_message=(SELECT preview FROM latest),last_message_at=(SELECT timestamp FROM latest),
       last_inbound_at=(SELECT max(timestamp) FROM visible WHERE NOT is_from_me),
       last_outbound_at=(SELECT max(timestamp) FROM visible WHERE is_from_me)
     WHERE c.account_id=$1 AND c.id=$3`, account, all, root)
	return err
}

// A manual CRM operation never grants permanent authorization to redirect a
// send. If a reviewed pair ceases to be corroborated by both current maps,
// keep the history readable but stop using the old binding, including PN
// sends to a number that now belongs to someone else. Do not affect older
// history-only sources (whatsapp_web) or group continuity.
const reviewedChatInvalidSQL = `EXISTS (
 SELECT FROM chats src
 WHERE src.account_id=c.account_id AND src.canonical_chat_id=c.id
 AND src.channel_key=c.channel_key AND c.jid LIKE '%@s.whatsapp.net'
 AND starts_with(c.channel_key,'whatsapp_web_owner:')
 AND NOT EXISTS (
    SELECT FROM devices d JOIN whatsapp_identity_scopes s ON s.account_id=d.account_id AND s.device_id=d.id
    JOIN whatsapp_device_owner_epochs e ON e.account_id=s.account_id AND e.device_id=s.device_id
      AND e.ended_at IS NULL AND e.owner_id=c.whatsapp_owner_id AND e.session_fingerprint=s.session_fingerprint
    JOIN whatsapp_peer_identity_aliases a ON a.account_id=s.account_id AND a.device_id=s.device_id
      AND a.session_generation=s.session_generation AND a.source_priority>=80 AND a.observed_at IS NOT NULL
    JOIN whatsapp_transport_pairs t ON t.account_id=a.account_id AND t.device_id=a.device_id
      AND t.session_generation=a.session_generation AND t.pn_jid=a.pn_jid AND t.lid_jid=a.lid_jid
    WHERE d.account_id=c.account_id AND d.id=c.device_id AND d.delete_operation_id IS NULL
      AND coalesce(nullif(d.provider,''),'whatsapp_web')='whatsapp_web'
      AND s.session_fingerprint<>'' AND s.session_generation>0
      AND a.pn_jid=c.jid AND a.lid_jid=src.jid AND src.contact_id=c.contact_id
      AND src.whatsapp_owner_id=c.whatsapp_owner_id AND src.device_id=c.device_id
      AND c.binding_state='verified_continuity' AND src.binding_state='verified_continuity'
 ))`

// Resolve a reviewed pair before contact selection, including the old exact
// JID. The scope lock held by verifiedPrivatePeerTx also serializes review.
func resolveReviewedPeerTx(ctx context.Context, tx pgx.Tx, accountID, deviceID uuid.UUID, peer *verifiedPrivatePeer) error {
	if !strings.HasPrefix(peer.channel, "whatsapp_web_owner:") {
		return nil
	}
	var route string
	var valid bool
	err := tx.QueryRow(ctx, `SELECT c.jid,coalesce(c.device_id=$4 AND NOT `+reviewedChatInvalidSQL+`,false)
        FROM chats c JOIN chats src ON src.account_id=c.account_id AND src.canonical_chat_id=c.id AND src.channel_key=c.channel_key
        WHERE c.account_id=$1 AND c.channel_key=$2 AND c.canonical_chat_id IS NULL
          AND (c.jid=ANY($3::text[]) OR src.jid=ANY($3::text[]))
          AND c.jid LIKE '%@s.whatsapp.net' ORDER BY c.id LIMIT 1`, accountID, peer.channel, privatePeerAddresses(peer), deviceID).Scan(&route, &valid)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if !valid || !peer.verified || route != peer.pn {
		return ErrChatBindingChanged
	}
	peer.requested = route
	return nil
}

// A private inbound can have obtained its physical chat immediately before a
// review committed. Re-check the source and lock the *current* root. Never
// redirect a composer operation, an old owner, or an orphan history write.
func lockMessageTargetTx(ctx context.Context, tx pgx.Tx, msg *domain.Message) (string, bool, error) {
	err := LockMessageConversationTx(ctx, tx, msg.AccountID, msg.ChatID)
	if err != nil && !errors.Is(err, ErrChatBindingChanged) {
		return "", false, err
	}
	var id uuid.UUID
	var jid string
	var reviewed, invalid bool
	fp, _ := ctx.Value(companionSessionKey{}).(string)
	send, outgoing := domain.MessageSendContextFrom(ctx)
	if err == nil {
		var revision int64
		var device *uuid.UUID
		err = tx.QueryRow(ctx, `SELECT c.id,c.jid,c.device_id,c.binding_revision,EXISTS(SELECT FROM chats src
            WHERE src.account_id=c.account_id AND src.canonical_chat_id=c.id AND src.channel_key=c.channel_key
            AND c.jid LIKE '%@s.whatsapp.net'),`+reviewedChatInvalidSQL+`
            FROM chats c WHERE c.account_id=$1 AND c.id=$2 AND c.canonical_chat_id IS NULL FOR UPDATE OF c`, msg.AccountID, msg.ChatID).Scan(&id, &jid, &device, &revision, &reviewed, &invalid)
		if err == nil {
			if invalid || reviewed && (msg.DeviceID == nil || device == nil || *device != *msg.DeviceID ||
				outgoing && (send.AccountID != msg.AccountID || send.ChatID != msg.ChatID || send.BindingRevision != nil && *send.BindingRevision != revision)) {
				return "", false, ErrChatBindingChanged
			}
			if reviewed && (fp != "" || msg.InboundLID != "") {
				var current bool
				if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM chats src JOIN whatsapp_identity_scopes s
				 ON s.account_id=src.account_id AND s.device_id=src.device_id
				 WHERE src.account_id=$1 AND src.canonical_chat_id=$2 AND src.device_id=$3
				   AND ($4::text='' OR s.session_fingerprint=$4) AND ($5::text='' OR src.jid=$5))`,
					msg.AccountID, msg.ChatID, device, fp, msg.InboundLID).Scan(&current); err != nil {
					return "", false, err
				}
				if !current {
					return "", false, ErrChatBindingChanged
				}
			}
			return jid, reviewed, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return "", false, err
		}
	}
	if outgoing || msg.DeviceID == nil || msg.FromJID == nil ||
		msg.Sender != nil && msg.Sender.UserID != nil {
		return "", false, ErrChatBindingChanged
	}
	err = tx.QueryRow(ctx, `SELECT c.id,c.jid FROM chats src
        JOIN chats c ON c.account_id=src.account_id AND c.id=src.canonical_chat_id
        JOIN whatsapp_conversation_owners o ON o.account_id=c.account_id AND o.id=c.whatsapp_owner_id
        JOIN whatsapp_device_owner_epochs e ON e.account_id=c.account_id AND e.device_id=c.device_id AND e.owner_id=o.id AND e.ended_at IS NULL
        WHERE src.account_id=$1 AND src.id=$2 AND c.device_id=$3 AND c.canonical_chat_id IS NULL
          AND src.channel_key=c.channel_key AND c.jid LIKE '%@s.whatsapp.net' AND src.jid LIKE '%@lid'
          AND ($6::text='' OR e.session_fingerprint=$6) AND ($7::text='' OR src.jid=$7)
          AND $4::text=ANY(CASE WHEN $5::boolean THEN ARRAY[o.own_pn,o.own_lid] ELSE ARRAY[c.jid,src.jid] END)
          AND NOT `+reviewedChatInvalidSQL+` FOR UPDATE OF c`, msg.AccountID, msg.ChatID, msg.DeviceID, normalizeOwnJID(*msg.FromJID), msg.IsFromMe, fp, msg.InboundLID).Scan(&id, &jid)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, ErrChatBindingChanged
	}
	if err != nil {
		return "", false, err
	}
	msg.ChatID = id
	return jid, true, nil
}

// The provider may replay an older stanza stored only under the retired JID.
// Keep both physical UUIDs and all privacy restrictions, but do not notify or
// enqueue that stanza twice. An incompatible copy remains visible.
func reviewedMessageReplayTx(ctx context.Context, tx pgx.Tx, msg *domain.Message) (bool, error) {
	if msg.MessageID == "" {
		return false, nil
	}
	var owner uuid.UUID
	var pn, lid string
	var ids []uuid.UUID
	err := tx.QueryRow(ctx, `SELECT c.whatsapp_owner_id,c.jid,src.jid,
      ARRAY(SELECT id FROM chats WHERE account_id=$1 AND (id=c.id OR canonical_chat_id=c.id))
      FROM chats c JOIN chats src ON src.account_id=c.account_id AND src.canonical_chat_id=c.id AND src.channel_key=c.channel_key
      WHERE c.account_id=$1 AND c.id=$2 AND EXISTS (
       SELECT FROM messages m JOIN chats s ON s.account_id=m.account_id AND s.id=m.chat_id
       WHERE m.account_id=$1 AND s.canonical_chat_id=c.id AND m.message_id=$3)`, msg.AccountID, msg.ChatID, msg.MessageID).Scan(&owner, &pn, &lid, &ids)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	tag, err := tx.Exec(ctx, reviewRecordCopiesSQL, msg.AccountID, ids, owner, pn, lid, msg.ID, msg.MessageID)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	return true, protectConversationReplicas(ctx, tx, msg.AccountID, msg.ChatID, msg.MessageID)
}
