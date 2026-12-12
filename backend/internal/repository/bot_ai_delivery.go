package repository

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

type botAILiveMessageKey struct{}

// WithBotAILiveMessage is deliberately opt-in. Replays, synchronized history,
// repairs and ordinary Message.Create callers cannot wake a conversational bot.
func WithBotAILiveMessage(ctx context.Context) context.Context {
	return context.WithValue(ctx, botAILiveMessageKey{}, true)
}

func botAIMessageEligible(ctx context.Context, m *domain.Message) bool {
	if m == nil || m.DeviceID == nil || *m.DeviceID == uuid.Nil || m.AccountID == uuid.Nil ||
		m.ChatID == uuid.Nil || (m.Provider != nil && *m.Provider != domain.DeviceProviderWhatsAppWeb) || m.IsRevoked || m.IsEdited || m.IsViewOnce || strings.TrimSpace(m.MessageID) == "" {
		return false
	}
	live, _ := ctx.Value(botAILiveMessageKey{}).(bool)
	if !m.IsFromMe {
		return live && m.Sender == nil
	}
	if m.Sender == nil {
		return false
	}
	switch m.Sender.Origin {
	case "manual", "quick_reply":
		return m.Sender.UserID != nil
	case "whatsapp_external":
		return live
	default:
		return false
	}
}

// The same gate is used on arrival, at claim time and at the dispatch boundary.
// A new companion, an alias or an account change must not retarget an old job.
const botAIDirectChat = `
 c.canonical_chat_id IS NULL AND c.channel_key=clarin_device_chat_channel(c.account_id,c.device_id)
 AND c.jid ~ '^[0-9]+@(s[.]whatsapp[.]net|lid)$' AND NOT COALESCE(ct.is_group,false)
 AND d.delete_operation_id IS NULL AND d.receive_messages
 AND d.provider='whatsapp_web' AND c.binding_state='verified_continuity' AND c.whatsapp_owner_id IS NOT NULL
 AND c.jid <> COALESCE(d.jid,'')
 AND split_part(c.jid,'@',1)<>regexp_replace(COALESCE(d.phone,''),'[^0-9]','','g')
 AND NOT EXISTS (SELECT 1 FROM whatsapp_conversation_owners ow
   WHERE ow.account_id=c.account_id AND ow.id=c.whatsapp_owner_id AND (c.jid=ow.own_pn OR c.jid=ow.own_lid))`

// MessageRepository.Create already holds the canonical Chat lock. Insert only
// after successful message insertion and use that same transaction and clock.
func enqueueBotAIMessageTx(ctx context.Context, tx pgx.Tx, m *domain.Message) error {
	if !botAIMessageEligible(ctx, m) {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO bot_ai_inbox
	 (account_id,bot_id,device_id,chat_id,contact_id,binding_revision,message_id,provider_id,human,available_at)
	 SELECT c.account_id,b.id,d.id,c.id,ct.id,c.binding_revision,m.id,m.message_id,m.is_from_me,
	   clock_timestamp()+CASE WHEN m.is_from_me THEN INTERVAL '0 seconds' ELSE INTERVAL '3 seconds' END
	 FROM messages m
	 JOIN chats c ON c.account_id=m.account_id AND c.id=m.chat_id AND c.device_id=m.device_id
	 JOIN contacts ct ON ct.account_id=c.account_id AND ct.id=c.contact_id
	 JOIN devices d ON d.account_id=c.account_id AND d.id=c.device_id AND d.provider=m.provider
	 JOIN bot_ai_lines l ON l.account_id=c.account_id AND l.device_id=d.id
	 JOIN bot_ai_configs b ON b.account_id=l.account_id AND b.id=l.bot_id AND b.enabled
	 WHERE m.account_id=$1 AND m.id=$2 AND m.device_id=$3 AND m.chat_id=$4 AND `+botAIDirectChat+`
	   AND (m.is_from_me OR NOT ct.do_not_contact)
	   AND (m.mcp_hide_after IS NULL OR m.mcp_hide_after>NOW())
	   AND NOT EXISTS (SELECT FROM bot_ai_deliveries x WHERE x.account_id=m.account_id AND x.device_id=d.id AND x.provider_id=m.message_id)
	 ON CONFLICT DO NOTHING`, m.AccountID, m.ID, *m.DeviceID, m.ChatID)
	return err
}

func botAIOutgoing(m *domain.Message) bool {
	return m.IsFromMe && m.Sender != nil && m.Sender.Origin == "bot_ai" && m.SendOperationID != nil && m.DeviceID != nil
}

// A confirmed provider echo can reach the message store before the original
// send returns. Only the matching, server-reserved operation can own that row.
func confirmBotAIDeliveryTx(ctx context.Context, tx pgx.Tx, m *domain.Message) error {
	tag, err := tx.Exec(ctx, `UPDATE bot_ai_deliveries x SET state='sent',provider_id=$4::text
	 FROM bot_ai_inbox i WHERE x.account_id=$1 AND x.operation_id=$2 AND x.device_id=$3
	 AND x.provider_id=$4::text
	 AND i.account_id=x.account_id AND i.message_id=x.source_id AND i.chat_id=$5 AND i.device_id=x.device_id`,
		m.AccountID, *m.SendOperationID, *m.DeviceID, m.MessageID, m.ChatID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrChatBindingChanged
	}
	_, err = tx.Exec(ctx, `DELETE FROM bot_ai_inbox WHERE account_id=$1 AND device_id=$2 AND chat_id=$3
	   AND message_id=$4 AND provider_id=$5 AND human`, m.AccountID, *m.DeviceID, m.ChatID, m.ID, m.MessageID)
	return err
}

// BotAIInbound.ID is also the default dispatch idempotency key. Follow-ups use
// their own stable operation ID and the original inbound MessageID.
type BotAIInbound struct {
	ID, AccountID, BotID, DeviceID, ChatID, ContactID, MessageID uuid.UUID
	Body                                                         string
	Previous                                                     []string
	Timestamp                                                    time.Time
	Human                                                        bool
}

type BotAIJob struct {
	BotAIInbound
	LeaseID  uuid.UUID
	Attempts int
}

type BotAITarget struct {
	Name, JID, Provider string
	BindingRevision     int64
}

// Only one message per chat can be claimed at a time. Lost claims expire;
// a reservation from a previous provider call, however, never expires.
func (r *BotRepository) ClaimAIJob(ctx context.Context) (*BotAIJob, error) {
	var job BotAIJob
	err := r.db.QueryRow(ctx, `WITH next AS (
	 SELECT i.id,i.account_id FROM bot_ai_inbox i WHERE i.state IN ('pending','processing') AND i.available_at<=NOW()
	 AND NOT EXISTS(SELECT FROM bot_ai_inbox old WHERE old.account_id=i.account_id AND old.chat_id=i.chat_id
	     AND old.state IN ('pending','processing') AND old.seq<i.seq)
	 ORDER BY i.available_at,i.seq FOR UPDATE OF i SKIP LOCKED LIMIT 1)
	 UPDATE bot_ai_inbox i SET state='processing',lease_id=gen_random_uuid(),attempts=attempts+1,available_at=NOW()+INTERVAL '2 minutes'
	 FROM next WHERE next.account_id=i.account_id AND next.id=i.id
	 RETURNING i.id,i.account_id,i.bot_id,i.device_id,i.chat_id,i.contact_id,i.message_id,i.human,i.lease_id,i.attempts`).
		Scan(&job.ID, &job.AccountID, &job.BotID, &job.DeviceID, &job.ChatID, &job.ContactID, &job.MessageID, &job.Human, &job.LeaseID, &job.Attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &job, err
}

const botAIJobSource = `
 FROM bot_ai_inbox i
 JOIN bot_ai_lines l ON l.account_id=i.account_id AND l.bot_id=i.bot_id AND l.device_id=i.device_id
 JOIN bot_ai_configs b ON b.account_id=i.account_id AND b.id=i.bot_id AND b.enabled
 JOIN chats c ON c.account_id=i.account_id AND c.id=i.chat_id AND c.device_id=i.device_id
    AND c.contact_id=i.contact_id AND c.binding_revision=i.binding_revision
 JOIN contacts ct ON ct.account_id=i.account_id AND ct.id=i.contact_id
 JOIN devices d ON d.account_id=i.account_id AND d.id=i.device_id
 JOIN messages m ON m.account_id=i.account_id AND m.id=i.message_id AND m.chat_id=i.chat_id AND m.device_id=i.device_id
   AND m.message_id=i.provider_id AND m.provider=d.provider AND m.is_from_me=i.human
 WHERE i.account_id=$1 AND i.bot_id=$2 AND i.device_id=$3 AND i.chat_id=$4 AND i.contact_id=$5 AND i.message_id=$6
 AND ` + botAIDirectChat + `
 AND (i.human OR (NOT ct.do_not_contact AND NOT COALESCE(m.is_edited,false)
    AND NOT mcp_chat_message_hidden(m.account_id,m.id,m.is_revoked,m.is_view_once,m.mcp_hide_after)
    AND i.created_at>=b.updated_at))
 AND NOT EXISTS(SELECT FROM whatsapp_message_aliases ma WHERE ma.account_id=m.account_id AND ma.alias_message_id=m.id)`

const botAIJobJoins = botAIJobSource + `
 AND (i.human OR NOT EXISTS(SELECT FROM bot_ai_inbox newer
   WHERE newer.account_id=i.account_id AND newer.chat_id=i.chat_id AND newer.seq>i.seq))`

func (in BotAIInbound) args() []any {
	return []any{in.AccountID, in.BotID, in.DeviceID, in.ChatID, in.ContactID, in.MessageID}
}

const botAIPreviousBodies = `ARRAY(SELECT COALESCE(prev.body,'') FROM bot_ai_inbox p
	  JOIN messages prev ON prev.account_id=p.account_id AND prev.id=p.message_id AND prev.chat_id=p.chat_id
	    AND prev.device_id=p.device_id AND prev.message_id=p.provider_id AND NOT prev.is_from_me
	    AND NOT EXISTS(SELECT FROM whatsapp_message_aliases ma WHERE ma.account_id=prev.account_id AND ma.alias_message_id=prev.id)
	  WHERE NOT i.human AND p.account_id=i.account_id AND p.chat_id=i.chat_id AND p.bot_id=i.bot_id AND p.contact_id=i.contact_id
	    AND p.device_id=i.device_id AND p.seq<i.seq AND p.created_at>=i.created_at-INTERVAL '1 minute'
	    AND NOT p.human AND p.state='ignored' AND p.binding_revision=i.binding_revision AND p.created_at>=b.updated_at
	    AND prev.message_type='text' AND NOT COALESCE(prev.is_edited,false)
	    AND NOT mcp_chat_message_hidden(prev.account_id,prev.id,prev.is_revoked,prev.is_view_once,prev.mcp_hide_after)
	    AND NOT EXISTS(SELECT FROM bot_ai_inbox barrier WHERE barrier.account_id=i.account_id AND barrier.chat_id=i.chat_id
	      AND barrier.seq>p.seq AND barrier.seq<i.seq AND (barrier.human OR barrier.state<>'ignored'))
	  ORDER BY p.seq DESC LIMIT 32)`

// AIRecentBodies rechecks the exact conversation and visibility of each
// fragment when confirming data from an earlier, already answered turn.
func (r *BotRepository) AIRecentBodies(ctx context.Context, in BotAIInbound) ([]string, error) {
	var previous []string
	var body string
	err := r.db.QueryRow(ctx, `SELECT m.body,`+botAIPreviousBodies+botAIJobSource+`
	  AND NOT i.human AND m.message_type='text' AND m.body IS NOT NULL`, in.args()...).Scan(&body, &previous)
	if err != nil {
		return nil, err
	}
	slices.Reverse(previous)
	return append(previous, body), nil
}

// A burst produces one reply. The last message is kept separate from context
// so that a previous "sí" cannot be mistaken for the customer's current answer.
func (r *BotRepository) LoadAIJob(ctx context.Context, job *BotAIJob) (bool, error) {
	err := r.db.QueryRow(ctx, `SELECT m.timestamp,CASE WHEN NOT i.human AND m.message_type='text' THEN COALESCE(m.body,'') ELSE '' END,
	 `+botAIPreviousBodies+botAIJobJoins+`
	 AND i.lease_id=$7 AND i.state='processing' AND i.available_at>NOW()
	 AND NOT EXISTS (SELECT FROM bot_ai_deliveries x WHERE x.account_id=i.account_id AND x.operation_id=i.id)
	 AND (NOT i.human OR COALESCE(m.sender->>'origin','') IN ('manual','quick_reply','whatsapp_external'))`,
		append(job.args(), job.LeaseID)...).Scan(&job.Timestamp, &job.Body, &job.Previous)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	slices.Reverse(job.Previous)
	return true, nil
}

func (r *BotRepository) FinishAIJob(ctx context.Context, job *BotAIJob, state string) error {
	_, err := r.db.Exec(ctx, `UPDATE bot_ai_inbox i SET state=CASE
	   WHEN EXISTS(SELECT FROM bot_ai_deliveries x WHERE x.account_id=i.account_id AND x.operation_id=i.id)
	     THEN CASE WHEN $4::text='ignored' THEN 'failed' ELSE $4::text END
	   WHEN NOT i.human AND EXISTS(SELECT FROM bot_ai_inbox newer WHERE newer.account_id=i.account_id
	     AND newer.chat_id=i.chat_id AND newer.seq>i.seq) THEN 'ignored'
	   WHEN $4::text='failed' AND attempts<3 THEN 'pending' ELSE $4::text END, lease_id=NULL,available_at=NOW()+attempts*INTERVAL '5 seconds'
	  WHERE account_id=$1 AND id=$2 AND lease_id=$3 AND state='processing'`, job.AccountID, job.ID, job.LeaseID, state)
	return err
}

const botAIAvailableSession = `
 AND NOT i.human AND d.status='connected'
 AND EXISTS(SELECT FROM bot_ai_sessions s WHERE s.account_id=i.account_id AND s.bot_id=i.bot_id AND s.device_id=i.device_id
      AND s.chat_id=i.chat_id AND s.contact_id=i.contact_id AND s.last_message_id=i.message_id AND NOT s.paused AND s.config_at=b.updated_at)`

func (r *BotRepository) AITarget(ctx context.Context, in BotAIInbound) (*BotAITarget, error) {
	var t BotAITarget
	err := r.db.QueryRow(ctx, `SELECT b.name,c.jid,d.provider,c.binding_revision`+botAIJobJoins+botAIAvailableSession, in.args()...).
		Scan(&t.Name, &t.JID, &t.Provider, &t.BindingRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &t, err
}

// Recheck the target after model latency, when claiming the one-way transition
// to a provider attempt. This is shared by direct responses and follow-ups.
func (r *BotRepository) ReserveAIDelivery(ctx context.Context, in BotAIInbound, target BotAITarget, providerID string) error {
	if in.ID == uuid.Nil || in.Human || providerID == "" || target.Provider != domain.DeviceProviderWhatsAppWeb {
		return ErrChatBindingChanged
	}
	tag, err := r.db.Exec(ctx, `INSERT INTO bot_ai_deliveries(account_id,operation_id,source_id,device_id,provider_id)
	  SELECT i.account_id,$7::uuid,i.message_id,i.device_id,$8::text`+botAIJobJoins+botAIAvailableSession+`
	  AND c.jid=$9 AND c.binding_revision=$10 AND d.provider=$11
	  AND (i.id=$7 OR NOT EXISTS(SELECT FROM bot_ai_inbox newer WHERE newer.account_id=i.account_id
	       AND newer.contact_id=i.contact_id AND newer.seq>i.seq))
	  ON CONFLICT DO NOTHING`,
		append(in.args(), in.ID, providerID, target.JID, target.BindingRevision, target.Provider)...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrChatBindingChanged
	}
	return nil
}

// AcknowledgeAIReply advances the local attention watermark only for a
// confirmed direct reply. Follow-ups, failed/uncertain operations and human
// handoffs cannot clear Pendientes. No read receipt or unread flag changes.
func (r *BotRepository) AcknowledgeAIReply(ctx context.Context, in BotAIInbound) (bool, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	// Serialize with incoming persistence. A new customer message arriving
	// while the model or WhatsApp is responding must still require attention.
	var locked uuid.UUID
	err = tx.QueryRow(ctx, `SELECT id FROM chats WHERE account_id=$1 AND id=$2 AND device_id=$3 AND contact_id=$4
	    AND canonical_chat_id IS NULL FOR UPDATE`, in.AccountID, in.ChatID, in.DeviceID, in.ContactID).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	tag, err := tx.Exec(ctx, `WITH replied AS (
	  SELECT m.timestamp`+botAIJobJoins+`
	  AND NOT i.human AND i.id=$7 AND EXISTS(SELECT FROM bot_ai_deliveries x
	    WHERE x.account_id=i.account_id AND x.source_id=i.message_id AND x.operation_id=i.id AND x.state='sent')
	 ), boundary AS (
	  SELECT m.timestamp,m.id FROM messages m,replied
	  WHERE m.account_id=$1 AND m.chat_id=$4 AND NOT m.is_from_me AND NOT COALESCE(m.is_revoked,false)
	    AND COALESCE(m.sender->>'origin','')<>'history' AND m.timestamp<=replied.timestamp
	  ORDER BY m.timestamp DESC,m.id DESC LIMIT 1
	 )
	 UPDATE chats c SET attention_through_at=boundary.timestamp,attention_through_id=boundary.id,
	   waiting_since=(SELECT MIN(m.timestamp) FROM messages m WHERE m.account_id=c.account_id AND m.chat_id=c.id
	    AND NOT m.is_from_me AND NOT COALESCE(m.is_revoked,false) AND COALESCE(m.sender->>'origin','')<>'history'
	    AND (m.timestamp,m.id)>(boundary.timestamp,boundary.id)),
	   state_version=state_version+1,updated_at=NOW()
	 FROM boundary WHERE c.account_id=$1 AND c.id=$4 AND (c.attention_through_at IS NULL
	   OR (c.attention_through_at,c.attention_through_id)<(boundary.timestamp,boundary.id))`,
		append(in.args(), in.ID)...)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, tx.Commit(ctx)
}
