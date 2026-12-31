package repository

import (
	"context"
	"crypto/sha256"
	"errors"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/naperu/clarin/internal/aibot"
	"github.com/naperu/clarin/internal/domain"
)

// Called ONLY by the two live ingress paths after a successful new message
// insert. Historical sync, retries of an existing row and the ordinary
// Message.Create path cannot enlist work. An unavailable bot must never
// prevent a WhatsApp message from reaching Chats.
func (r *BotRepository) EnqueueAI(ctx context.Context, msg *domain.Message, provider, session string) {
	if provider == domain.DeviceProviderWhatsAppWeb && ctx.Value(companionSessionKey{}) != session {
		return
	}
	if !eligibleAIIncoming(msg, provider, session, time.Now()) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	digest := sha256.Sum256([]byte(msg.MessageID))
	reason := domain.AIHandoffReason(*msg.Body)
	_, err := r.db.Exec(ctx, `WITH enlisted AS (INSERT INTO ai_bot_runs
        (account_id,bot_id,publication_id,chat_id,contact_id,binding_revision,incoming_id,incoming_digest,state,hard_stop,handoff_reason)
        SELECT p.account_id,p.bot_id,p.id,c.id,c.contact_id,c.binding_revision,m.id,$7,
            CASE WHEN $8::text='opt_out' THEN 'handoff' ELSE 'queued' END,
            $10,$8::text
        FROM ai_bot_publications p
        JOIN chats c ON c.account_id=p.account_id AND c.device_id=p.device_id AND c.id=$3
        JOIN messages m ON m.account_id=c.account_id AND m.chat_id=c.id AND m.device_id=c.device_id AND m.id=$4
        JOIN contacts ct ON ct.account_id=c.account_id AND ct.id=c.contact_id
        WHERE p.account_id=$1 AND p.device_id=$2 AND p.active AND p.provider=$5
          AND NOT ct.is_group AND NOT ct.do_not_contact AND c.canonical_chat_id IS NULL AND NOT c.is_archived
          AND c.cloud_address_retired_at IS NULL
          AND `+aiBotAudienceSQL+` AND m.from_jid=c.jid
          AND (c.jid NOT LIKE '%@lid' OR m.wa_inbound_lid=c.jid)
          AND m.provider=p.provider AND m.message_id=$9 AND NOT m.is_from_me AND m.message_type='text'
          AND m.timestamp>=p.activated_at AND m.created_at>=p.activated_at
          -- Hard stops are safety records only. They can never be answered.
          AND ($10::boolean OR `+aiExclusionAllowsSQL+`)
          AND (p.provider='whatsapp_cloud_api' OR EXISTS (
            SELECT FROM whatsapp_device_owner_epochs e WHERE e.account_id=p.account_id AND e.device_id=p.device_id
              AND e.id::text=p.line_binding AND e.ended_at IS NULL AND e.session_fingerprint=$6::text))
        ON CONFLICT DO NOTHING RETURNING account_id,chat_id,publication_id)
        UPDATE ai_agent_followups f SET due_at=NULL,worker_id=NULL,version=gen_random_uuid(),updated_at=now(),
          reason='changed',status=CASE WHEN f.status='unanswered' THEN 'waiting' ELSE f.status END
        FROM enlisted x WHERE f.account_id=x.account_id AND f.chat_id=x.chat_id AND f.publication_id=x.publication_id
          AND (f.due_at IS NOT NULL OR f.worker_id IS NOT NULL OR f.status='unanswered' OR f.reason='permission')`, msg.AccountID, *msg.DeviceID, msg.ChatID, msg.ID, provider, session, digest[:], reason, msg.MessageID, reason == "opt_out")
	if err != nil {
		log.Printf("[AI bots] queue unavailable account=%s (%T)", msg.AccountID, err)
	}
}

func eligibleAIIncoming(msg *domain.Message, provider, session string, now time.Time) bool {
	if msg == nil || msg.AccountID == uuid.Nil || msg.ID == uuid.Nil || msg.ChatID == uuid.Nil ||
		msg.DeviceID == nil || *msg.DeviceID == uuid.Nil || msg.MessageID == "" || msg.IsFromMe ||
		msg.IsRevoked || msg.IsViewOnce || msg.IsEdited || msg.MCPHideAfter != nil || msg.RepairedPlaceholder ||
		msg.Body == nil || strings.TrimSpace(*msg.Body) == "" || msg.MessageType == nil || *msg.MessageType != domain.MessageTypeText ||
		msg.Sender != nil || msg.FromJID == nil || msg.Timestamp.Before(now.Add(-aiBotFresh)) || msg.Timestamp.After(now.Add(15*time.Second)) {
		return false
	}
	phone, private := strings.CutSuffix(*msg.FromJID, "@s.whatsapp.net")
	if (!private || !domain.ValidAIBotPhone(phone)) && (provider != domain.DeviceProviderWhatsAppWeb || msg.InboundLID != *msg.FromJID || !privateAIPeer.MatchString(*msg.FromJID)) {
		return false
	}
	switch provider {
	case domain.DeviceProviderWhatsAppWeb:
		return session != "" && (msg.Provider == nil || *msg.Provider == provider) && msg.Forwarding.State == domain.ForwardingNotForwarded
	case domain.DeviceProviderWhatsAppCloudAPI:
		return msg.Provider != nil && *msg.Provider == provider
	default:
		return false
	}
}

type AIRun struct{ Account, ID uuid.UUID }

type AIDelivery struct {
	Suggestions        bool
	suggestionApproval *suggestionApproval
	aiMemoryRuntime
	aiIntakeRuntime
	consent             *aiHandoffConsent
	IncomingIDs         []uuid.UUID
	LocalReply          *domain.AIBotReply
	PendingOffer        uuid.UUID
	Decision            domain.AIBotReply
	Run                 AIRun
	Bot, Chat, Incoming uuid.UUID
	BindingRevision     int64
	ResumedAt           *time.Time
	Line                domain.AIBotLine
	Profile             domain.AIBotProfile
	Ciphertext          []byte `json:"-"`
	JID, Question       string
	History             []domain.AIBotTurn
	DailyLimit          int
}

// Kept only for this in-flight delivery. A writable Decision, even an exact
// copy of the configured notice, is not evidence of the customer's consent.
type aiHandoffConsent struct {
	run      AIRun
	offer    uuid.UUID
	inputs   []uuid.UUID
	evidence string
	notice   domain.AIBotReply
}

// ApplyModelReply resolves a model proposal against the current publication.
// A newer proposal always supersedes any evidence from an earlier one.
func (j *AIDelivery) ApplyModelReply(generated domain.AIBotReply) domain.AIBotReply {
	j.consent = nil
	j.Profile.RuntimeOfferPending = j.PendingOffer != uuid.Nil
	j.generated = generated
	plan := aibot.ResolveTurn(j.Profile, generated, j.Question)
	j.plan = &plan
	decision := plan.Reply
	if generated.Consent == "accept" && generated.Evidence != "" && generated.Evidence == j.Question &&
		j.PendingOffer != uuid.Nil && j.LocalReply == nil && decision == j.Profile.HandoffReply("accepted") {
		j.consent = &aiHandoffConsent{
			run: j.Run, offer: j.PendingOffer, inputs: slices.Clone(j.IncomingIDs),
			evidence: generated.Evidence, notice: decision,
		}
	}
	return decision
}

// Compare the model's literal evidence with the freshly reconstructed turn.
// classifyTurn has checked the prompt, its expiry and every quoted message.
func (j *AIDelivery) verifiesConsent(expected *AIDelivery) bool {
	proof := expected.consent
	return proof != nil && j.LocalReply == nil && j.PendingOffer != uuid.Nil &&
		proof.run == j.Run && proof.offer == j.PendingOffer && proof.evidence == j.Question &&
		slices.Equal(proof.inputs, j.IncomingIDs) && proof.notice == expected.Decision &&
		expected.Decision == j.Profile.HandoffReply("accepted")
}

// Reserve one conversation. SKIP LOCKED and the partial unique index also
// arbitrate concurrent replicas. A claimed delivery is never replayed.
func (r *BotRepository) ClaimAI(ctx context.Context) (*AIRun, error) {
	var run AIRun
	err := r.db.QueryRow(ctx, `WITH candidate AS (
        SELECT q.account_id,q.id FROM ai_bot_runs q WHERE q.state='queued'
          AND q.created_at<now()-interval '1200 milliseconds'
          AND NOT EXISTS (SELECT FROM ai_bot_runs newer WHERE newer.account_id=q.account_id AND newer.chat_id=q.chat_id
             AND newer.state='queued' AND (newer.created_at,newer.id)>(q.created_at,q.id))
          AND NOT EXISTS (SELECT FROM ai_bot_runs other WHERE other.account_id=q.account_id
            AND other.chat_id=q.chat_id AND other.state IN ('processing','generating','sending'))
        ORDER BY q.created_at,q.id LIMIT 1 FOR UPDATE OF q SKIP LOCKED
    )
    UPDATE ai_bot_runs r SET state='processing' FROM candidate x WHERE r.account_id=x.account_id AND r.id=x.id
    RETURNING r.account_id,r.id`).Scan(&run.Account, &run.ID)
	var pg *pgconn.PgError
	if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "ai_bot_busy_chat") {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &run, nil
}

// Re-evaluate all authority before disclosing any text to OpenAI and again
// immediately before WhatsApp handoff. A different epoch, publication,
// Contact, channel, membership, revoked message or newer turn cancels it.
// Cloud chat rows use the exact device channel; the QR binding state applies
// only to verified owner channels (Cloud defaults to 'pending' in chats).
// Use the other channel on this exact number/peer only to suppress unsafe
// sends. Its messages can never enter the model's conversation history.
const aiBotSourceSQL = `SELECT p.bot_id,c.id,m.id,c.binding_revision,d.id,d.provider,d.phone,d.binding,d.session,d.generation,ctl.resumed_at,
    p.profile,k.ciphertext,c.jid,m.body,p.daily_limit,c.contact_id,p.id,` + aiBotPeerSQL + `,ctl.suggestions
    FROM ai_bot_runs r
    JOIN ai_bot_publications p ON p.account_id=r.account_id AND p.id=r.publication_id AND p.bot_id=r.bot_id AND p.active AND ` + aiPublishedModelSQL + ` AND p.model=ANY($4::text[])
    JOIN ai_bot_credentials k ON k.account_id=p.account_id AND k.revision=p.key_revision AND k.ciphertext IS NOT NULL
    JOIN (` + aiBotAdminSQL + `) admin ON admin.account_id=p.account_id AND admin.user_id=p.activated_by AND admin.membership=p.activated_membership
    JOIN (` + aiBotLinesSQL + `) d ON d.account_id=p.account_id AND d.id=p.device_id AND d.provider=p.provider
        AND d.phone=p.line_phone AND d.binding=p.line_binding AND d.generation=p.line_generation AND d.reason=''
    JOIN chats c ON c.account_id=r.account_id AND c.id=r.chat_id AND c.device_id=p.device_id
        AND c.binding_revision=r.binding_revision AND c.contact_id=r.contact_id
    JOIN contacts ct ON ct.account_id=r.account_id AND ct.id=r.contact_id
    JOIN messages m ON m.account_id=r.account_id AND m.id=r.incoming_id AND m.chat_id=c.id AND m.device_id=p.device_id
` + aiBotControlScopeSQL + `
    WHERE r.account_id=$1 AND r.id=$2 AND r.state=$3
      AND c.id=ANY(pair.ids)
      AND ` + aiBotEligibleChatSQL + `
`

const aiBotRouteSQL = `      AND ((p.provider='whatsapp_cloud_api' AND c.channel_key='whatsapp_cloud_api:'||p.device_id::text
            AND c.binding_state<>'conflict' AND c.cloud_address_retired_at IS NULL AND c.last_inbound_at>=m.timestamp
            AND c.customer_service_window_expires_at>clock_timestamp()+interval '10 seconds'
            AND c.customer_service_window_expires_at<=c.last_inbound_at+interval '24 hours')
        OR (p.provider='whatsapp_web' AND c.binding_state='verified_continuity'
            AND c.channel_key='whatsapp_web_owner:'||c.whatsapp_owner_id::text AND NOT ` + reviewedChatInvalidSQL + `
            AND EXISTS (SELECT FROM whatsapp_device_owner_epochs e
                WHERE e.account_id=c.account_id AND e.device_id=c.device_id AND e.owner_id=c.whatsapp_owner_id
                  AND e.id::text=p.line_binding AND e.ended_at IS NULL)
            AND ((c.jid LIKE '%@lid' AND m.wa_inbound_lid=c.jid) OR (c.jid NOT LIKE '%@lid' AND (m.wa_inbound_lid IS NULL OR EXISTS (
                SELECT FROM whatsapp_identity_scopes s
                JOIN whatsapp_transport_pairs t ON t.account_id=s.account_id AND t.device_id=s.device_id
                    AND t.session_generation=s.session_generation AND t.pn_jid=c.jid AND t.lid_jid=m.wa_inbound_lid
                WHERE s.account_id=c.account_id AND s.device_id=c.device_id AND s.session_fingerprint=d.session
            ))))
        ))`

const aiBotDeliverySQL = aiBotSourceSQL + `      AND m.from_jid=c.jid AND c.waiting_since IS NOT NULL
      AND m.provider=p.provider AND m.message_type='text' AND m.sender IS NULL AND NOT m.is_from_me
      AND NOT coalesce(m.is_revoked,false) AND NOT coalesce(m.is_view_once,false) AND NOT coalesce(m.is_edited,false)
      AND m.mcp_hide_after IS NULL AND m.media_url IS NULL
      AND length(m.body) BETWEEN 1 AND CASE WHEN r.handoff_reason='unsafe' THEN 65536 ELSE 2000 END
      AND m.timestamp>=p.activated_at AND m.timestamp BETWEEN clock_timestamp()-interval '5 minutes' AND clock_timestamp()+interval '15 seconds'
      AND NOT EXISTS(SELECT FROM whatsapp_message_aliases a WHERE a.account_id=c.account_id AND a.alias_message_id=m.id)
      AND NOT EXISTS(SELECT FROM messages next WHERE next.account_id=c.account_id AND next.chat_id=c.id
            AND next.timestamp>=m.timestamp AND (next.timestamp,next.created_at,next.id)>(m.timestamp,m.created_at,m.id)
            -- Inbound WhatsApp times have second precision. A reply to our
            -- already-recorded notice can arrive within the same second.
            AND NOT (next.is_from_me AND coalesce(next.sender->>'origin','')='ai_bot'
                AND next.created_at<m.created_at AND date_trunc('second',next.timestamp)=date_trunc('second',m.timestamp)))
      AND gate.mode='automatic'
      AND (agent_exclusion.changed_at IS NULL OR (m.timestamp>agent_exclusion.changed_at AND m.created_at>agent_exclusion.changed_at))
      AND (ctl.resumed_at IS NULL OR (m.timestamp>ctl.resumed_at AND m.created_at>ctl.resumed_at))
      AND NOT EXISTS(SELECT FROM ai_bot_runs other JOIN messages prior
            ON prior.account_id=other.account_id AND prior.id=other.incoming_id
            WHERE other.account_id=r.account_id AND other.chat_id=ANY(pair.ids) AND other.chat_id<>c.id
              AND other.created_at>=now()-interval '6 minutes'
              AND (other.state='sending' OR (other.state='sent' AND prior.body=m.body
                AND prior.timestamp BETWEEN m.timestamp-interval '15 seconds' AND m.timestamp+interval '15 seconds')))
` + aiBotRouteSQL

func (r *BotRepository) prepareAI(ctx context.Context, run AIRun, expected *AIDelivery) (*AIDelivery, error) {
	return r.prepareAIReview(ctx, run, expected, nil)
}

func (r *BotRepository) prepareAIReview(ctx context.Context, run AIRun, expected *AIDelivery, review *suggestionApproval) (*AIDelivery, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT FROM ai_bot_credentials WHERE account_id=$1 FOR UPDATE`, run.Account); err != nil {
		return nil, err
	}
	state := "processing"
	if expected != nil {
		state = "generating"
		// Serialize the very last read with reviewer and identity changes.
		// Never hold this lock during model generation or provider I/O.
		if _, err = tx.Exec(ctx, `SELECT FROM chats WHERE account_id=$1 AND id=$2 FOR UPDATE`, run.Account, expected.Chat); err != nil {
			return nil, err
		}
	}
	if expected != nil {
		review = expected.suggestionApproval
	}
	if review != nil {
		state = "skipped"
	}
	j := &AIDelivery{Run: run}
	line := &j.Line
	err = tx.QueryRow(ctx, aiBotDeliverySQL, run.Account, run.ID, state, domain.AIBotModels()).Scan(&j.Bot, &j.Chat, &j.Incoming, &j.BindingRevision,
		&line.DeviceID, &line.Provider, &line.Phone, &line.Binding, &line.Session, &line.Generation, &j.ResumedAt, &j.Profile, &j.Ciphertext, &j.JID, &j.Question, &j.DailyLimit, &j.contact, &j.publication, &j.peer, &j.Suggestions)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrAIBotConflict
	}
	if err != nil {
		return nil, err
	}
	// A pending suggestion can never pass the automatic send path, even
	// when the operator changes the mode while generation is in flight.
	if review != nil {
		if !j.Suggestions || review.Chat != j.Chat || review.Publication != j.publication || review.Bot != j.Bot {
			return nil, ErrAIBotConflict
		}
		if err = review.authorize(ctx, tx, j, expected != nil); err != nil {
			return nil, err
		}
	}
	if expected != nil && (j.Suggestions != expected.Suggestions || j.Suggestions != (review != nil)) {
		return nil, ErrAIBotConflict
	}
	if j.Profile.Validate(true) != nil {
		return nil, ErrAIBotDenied
	}
	blocked, err := aiRecipientSuppressed(ctx, tx, run.Account, j.JID)
	if err != nil {
		return nil, err
	}
	if blocked {
		return nil, ErrAIBotDenied
	}
	if err = j.resolveMemoryBoundary(ctx, tx); err != nil {
		return nil, err
	}
	if err = j.collectBurst(ctx, tx); err != nil {
		return nil, err
	}
	if err = j.readServiceState(ctx, tx); err != nil {
		return nil, err
	}
	if err = j.classifyTurn(ctx, tx); err != nil {
		return nil, err
	}
	if expected != nil && j.PendingOffer != expected.PendingOffer {
		return nil, ErrAIBotConflict
	}
	if j.LocalReply == nil {
		budget := expected
		if review != nil && budget == nil {
			budget = &AIDelivery{Decision: review.Decision}
		}
		if err = j.checkAIBudget(ctx, tx, budget); err != nil {
			return nil, err
		}
	}
	if j.LocalReply == nil {
		if err = j.resolveAgentContext(ctx, tx, expected); err != nil {
			return nil, err
		}
		if err = j.readParticipants(ctx, tx, expected != nil); err != nil {
			return nil, err
		}
	}
	// Repeat the history check at the send boundary for a local offer. A
	// reset or edit must not turn a stale repeat into a fresh invitation.
	if j.LocalReply == nil {
		if err = j.loadHistory(ctx, tx); err != nil {
			return nil, err
		}
		// History deliberately omits invitations. During a pending offer
		// classifyTurn already checked for an echo of the actual last
		// message. An older answer cannot silence the new confirmation.
		if j.PendingOffer == uuid.Nil {
			if domain.AIBotReflected(j.Question, j.relay) {
				return nil, ErrAIBotLoop
			}
			if domain.AIBotLoop(j.Question, j.relay) && j.Profile.EffectiveRequestPolicy() == nil {
				offer := j.Profile.HandoffReply("loop")
				j.LocalReply = &offer
			}
		}
	}
	if j.LocalReply == nil && ((expected != nil && expected.recallUnavailable) || (review != nil && review.RecallUnavailable)) {
		j.recallUnavailable = true
	} else if j.LocalReply == nil {
		if err = j.attachRecall(ctx, tx); err != nil {
			return nil, err
		}
	}
	if review != nil && expected == nil {
		if err = review.restore(j); err != nil {
			return nil, err
		}
		return j, nil
	}
	if expected != nil {
		if expected.Decision.ReplyFallback == "model" {
			fallback := j.Profile.ModelFailure(j.PendingOffer != uuid.Nil)
			if j.LocalReply != nil || expected.Decision != aibot.Present(j.Profile, fallback, true) {
				return nil, ErrAIBotConflict
			}
		}
		if image := expected.Decision.ImageID; image != "" {
			if j.LocalReply != nil || expected.Decision.Handoff || expected.Decision.AwaitingConfirmation || expected.Decision.HandoffReason != "" || !slices.Contains(j.Profile.RuntimeImageIDs, image) {
				return nil, ErrAIBotConflict
			}
			if err := checkAgentImages(ctx, tx, run.Account, domain.AIBotProfile{Articles: []domain.AIAgentArticle{{ImageID: image}}}); err != nil {
				return nil, err
			}
		}
		if (expected.consent != nil || expected.Decision.Handoff || expected.Decision.HandoffReason == "accepted") &&
			!j.verifiesConsent(expected) {
			return nil, ErrAIBotConflict
		}
		if expected.Decision.HandoffReason == "loop" {
			var alreadyAsked bool
			err = tx.QueryRow(ctx, `SELECT EXISTS (
				SELECT FROM ai_bot_runs src JOIN ai_bot_runs r
				  ON r.account_id=src.account_id AND r.publication_id=src.publication_id
				  AND r.chat_id=src.chat_id AND r.contact_id=src.contact_id AND r.binding_revision=src.binding_revision
				WHERE src.account_id=$1 AND src.id=$2 AND r.created_at>=now()-interval '30 minutes'
				  AND r.state='sent' AND r.handoff_reason='loop' AND r.handoff_action='prompt'
				  AND ($3::timestamptz IS NULL OR r.created_at>$3))`, run.Account, run.ID, j.contextAfter()).Scan(&alreadyAsked)
			if err != nil {
				return nil, err
			}
			if alreadyAsked {
				return nil, ErrAIBotLoop
			}
		}
		if expected.Bot != j.Bot || !slices.Equal(expected.IncomingIDs, j.IncomingIDs) || j.PendingOffer != expected.PendingOffer ||
			(j.LocalReply == nil) != (expected.LocalReply == nil) || j.LocalReply != nil && *expected.LocalReply != *j.LocalReply ||
			expected.JID != j.JID || expected.Question != j.Question || expected.Incoming != j.Incoming ||
			expected.Chat != j.Chat || expected.BindingRevision != j.BindingRevision || expected.Line != j.Line ||
			!expected.Profile.Equal(j.Profile) {
			return nil, ErrAIBotConflict
		}
		if err = j.commitConversation(ctx, tx, expected); err != nil {
			return nil, err
		}
		if err = j.stageFollow(ctx, tx, expected); err != nil {
			return nil, err
		}
		err = aiChanged(tx.Exec(ctx, `UPDATE ai_bot_runs SET state='sending',handoff_reason=$3,handoff_action=$4,reply_fallback=$5
            WHERE account_id=$1 AND id=$2 AND state=$6 AND ($4::text<>'notice' OR requested_at IS NOT NULL)`,
			run.Account, run.ID, expected.Decision.HandoffReason, handoffAction(expected.Decision), expected.Decision.ReplyFallback, state))
	} else {
		if j.LocalReply != nil {
			j.Decision = *j.LocalReply
		}
		if len(j.IncomingIDs) > 1 {
			// Drain these exact older fragments under the same reservation. New
			// input remains queued and will supersede the in-flight answer.
			if _, err = tx.Exec(ctx, `UPDATE ai_bot_runs SET state='skipped'
                WHERE account_id=$1 AND chat_id=$2 AND incoming_id=ANY($3::uuid[]) AND state='queued'`,
				run.Account, j.Chat, j.IncomingIDs[:len(j.IncomingIDs)-1]); err != nil {
				return nil, err
			}
		}
		err = aiChanged(tx.Exec(ctx, `UPDATE ai_bot_runs SET state='generating',knowledge_version=$3,
            requested_at=CASE WHEN $4::boolean THEN clock_timestamp() END,handoff_reason=$5,handoff_action=$6,
            burst_inputs=CASE WHEN cardinality($7::uuid[])>1 THEN $7::uuid[] END,reply_fallback=$8
            WHERE account_id=$1 AND id=$2 AND state='processing'`, run.Account, run.ID, j.knowledgeVersion, j.LocalReply == nil, j.Decision.HandoffReason, handoffAction(j.Decision), j.IncomingIDs, j.Decision.ReplyFallback))
	}
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return j, nil
}

// The limit applies to all model calls, including consent decisions.
// A local fallback may never authorize a transfer or bypass the budget.
func (j *AIDelivery) checkAIBudget(ctx context.Context, tx pgx.Tx, expected *AIDelivery) error {
	if expected == nil {
		err := aiBudget(ctx, tx, j.Run.Account, j.Bot, &j.Chat, j.DailyLimit)
		if !errors.Is(err, ErrAIBotLimit) {
			return err
		}
		var asked bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(
     SELECT FROM ai_bot_runs r WHERE r.account_id=$1 AND r.bot_id=$2 AND r.chat_id=$3
       AND r.reply_fallback='limit' AND r.created_at>=now()-interval '10 minutes'
       AND r.state IN ('sent','uncertain','provider_error'))`, j.Run.Account, j.Bot, j.Chat).Scan(&asked); err != nil {
			return err
		}
		if asked {
			return ErrAIBotLimit
		}
	} else {
		if expected.Decision.ReplyFallback != "limit" {
			return nil
		}
		var authorized bool
		if err := tx.QueryRow(ctx, `SELECT requested_at IS NULL AND reply_fallback='limit' FROM ai_bot_runs WHERE account_id=$1 AND id=$2 AND state IN ('generating','skipped')`, j.Run.Account, j.Run.ID).Scan(&authorized); err != nil {
			return err
		}
		if !authorized {
			return ErrAIBotConflict
		}
	}
	reply := j.Profile.HandoffReply("limit")
	reply.ReplyFallback = "limit"
	if expected != nil && expected.Decision != aibot.Present(j.Profile, reply, true) {
		return ErrAIBotConflict
	}
	j.LocalReply = &reply
	return nil
}

func (r *BotRepository) ReserveAI(ctx context.Context, run AIRun) (*AIDelivery, error) {
	return r.prepareAI(ctx, run, nil)
}

func (r *BotRepository) BeginAISend(ctx context.Context, job *AIDelivery) error {
	_, err := r.prepareAI(ctx, job.Run, job)
	return err
}

// The loop guard is intentionally independent of configurable memory. A
// question repeated yesterday must not trigger a handoff, and a small context
// must not let two auto-responders keep buying answers.
const relayTurnCount = 3

func (j *AIDelivery) RepeatsAnswer(answer string) bool {
	n := len(j.relay)
	if n < 2 {
		return false
	}
	normalize := func(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }
	current := normalize(answer)
	return current == normalize(j.relay[n-1].Answer) && current == normalize(j.relay[n-2].Answer)
}

// Anchor the window to this incoming turn for both generation and recheck.
// The inspector has no incoming turn and uses the current time. No history
// crosses a publication, identity, eligibility or knowledge boundary.
func (j *AIDelivery) loadHistory(ctx context.Context, tx pgx.Tx) error {
	limits := j.Profile.ContextLimits()
	count := max(relayTurnCount, limits.Rows())
	rows, err := tx.Query(ctx, `SELECT coalesce(fragments.body,q.body),a.body,
        r.created_at >= current_run.created_at-interval '30 minutes',
        coalesce(r.burst_inputs, ARRAY[r.incoming_id]),q.timestamp
        FROM ai_bot_runs current_run
        JOIN ai_bot_runs r ON r.account_id=current_run.account_id AND r.publication_id=current_run.publication_id
            AND r.chat_id=current_run.chat_id AND r.binding_revision=current_run.binding_revision AND r.contact_id=current_run.contact_id
        JOIN messages q ON q.account_id=r.account_id AND q.id=r.incoming_id AND q.chat_id=r.chat_id
        JOIN messages a ON a.account_id=r.account_id AND a.id=r.outgoing_id AND a.chat_id=q.chat_id AND a.device_id=q.device_id
        JOIN LATERAL (
            SELECT string_agg(msg.body,chr(10) ORDER BY fragment.ordinal) AS body
            FROM unnest(r.burst_inputs) WITH ORDINALITY fragment(id,ordinal)
            JOIN messages msg ON msg.account_id=r.account_id AND msg.chat_id=r.chat_id AND msg.id=fragment.id
              AND msg.device_id=q.device_id AND msg.provider=q.provider AND msg.from_jid=$5 AND NOT msg.is_from_me
              AND msg.sender IS NULL AND msg.message_type='text' AND msg.body IS NOT NULL AND NOT msg.ai_exclude_recall
              AND NOT msg.is_revoked AND NOT msg.is_edited AND NOT msg.is_view_once AND msg.mcp_hide_after IS NULL
              AND msg.timestamp>=now()-interval '168 hours'
            JOIN ai_bot_runs part ON part.account_id=r.account_id AND part.publication_id=r.publication_id
              AND part.chat_id=r.chat_id AND part.contact_id=r.contact_id AND part.binding_revision=r.binding_revision
              AND part.incoming_id=fragment.id AND NOT part.hard_stop AND part.state IN ('skipped','sent')
            HAVING count(*)=coalesce(cardinality(r.burst_inputs),0)
        ) fragments ON TRUE
        WHERE current_run.account_id=$1 AND current_run.id=$2 AND r.state='sent' AND NOT r.hard_stop
          AND r.created_at >= (CASE WHEN $10::boolean THEN now() ELSE current_run.created_at END) - make_interval(mins => $9::integer)
          AND ($10::boolean OR r.created_at <= current_run.created_at)
          AND q.timestamp>=now()-interval '168 hours' AND r.created_at>=now()-interval '168 hours'
          AND NOT q.is_from_me AND q.sender IS NULL AND q.from_jid=$5 AND a.is_from_me AND a.sender->>'origin'='ai_bot'
          AND NOT q.ai_exclude_recall AND NOT a.ai_exclude_recall
          AND length(coalesce(fragments.body,q.body)) <= $3::integer AND length(a.body) <= $8::integer
          AND q.message_type='text' AND (a.message_type='text' OR (a.message_type='image' AND NOT coalesce(a.media_deleted,false))) AND q.body IS NOT NULL AND a.body IS NOT NULL
          AND NOT q.is_revoked AND NOT a.is_revoked AND NOT q.is_edited AND NOT a.is_edited
          AND NOT q.is_view_once AND NOT a.is_view_once AND q.mcp_hide_after IS NULL AND a.mcp_hide_after IS NULL
          AND a.status<>'failed' AND ($6::timestamptz IS NULL OR r.created_at>$6)
          AND r.knowledge_version=ANY($7::text[]) AND r.handoff_action='' AND r.handoff_reason=''
          AND r.reply_fallback NOT IN ('limit','model')
        ORDER BY r.created_at DESC,r.id DESC LIMIT $4`, j.Run.Account, j.Run.ID, aibot.MaxHistoryQuestion, count, j.JID, j.contextAfter(),
		j.historyVersions, aibot.MaxHistoryAnswer, limits.Minutes, j.Incoming == uuid.Nil)
	if err != nil {
		return err
	}
	defer rows.Close()
	turns := make([]domain.AIBotTurn, 0, count)
	for rows.Next() {
		var t domain.AIBotTurn
		var withinGuard bool
		var ids []uuid.UUID
		var at time.Time
		if err = rows.Scan(&t.Question, &t.Answer, &withinGuard, &ids, &at); err != nil {
			return err
		}
		if withinGuard && len(j.relay) < relayTurnCount {
			j.relay = append(j.relay, t)
		}
		if len(turns) < limits.Rows() {
			if day := at.In(aiLima).Format(time.DateOnly); day < j.Profile.RuntimeConversation.Today {
				t.Day = day
			}
			turns = append(turns, t)
			j.historyInputs = append(j.historyInputs, ids...)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	slices.Reverse(turns)
	slices.Reverse(j.relay)
	j.History, j.Profile.RuntimeConversation.Summary = aibot.CompactHistory(j.Profile, j.Question, turns)
	return nil
}

func (r *BotRepository) FinishAI(ctx context.Context, run AIRun, state string, outgoing *uuid.UUID) error {
	return r.FinishAIDecision(ctx, run, state, outgoing, domain.AIBotReply{})
}

// A notice transfers control even when WhatsApp definitively refuses it.
// The provider's ambiguous result retains priority and is never retried.
func (r *BotRepository) FinishAIDecision(ctx context.Context, run AIRun, state string, outgoing *uuid.UUID, decision domain.AIBotReply) error {
	return aiChanged(r.db.Exec(ctx, `WITH settled AS (UPDATE ai_bot_runs SET
          state=CASE WHEN handoff_action='notice' AND $3::text IN ('sent','provider_error') THEN 'handoff' ELSE $3::text END,
          confirmation_expires_at=CASE WHEN handoff_action IN ('offer','prompt') AND $3::text='sent' AND $4::uuid IS NOT NULL
             THEN clock_timestamp()+interval '10 minutes' END,
          outgoing_id=$4::uuid,
          hard_stop=hard_stop OR $5::text='opt_out',
          handoff_reason=coalesce(nullif($5::text,''),handoff_reason)
       WHERE account_id=$1 AND id=$2 AND publication_id IS NOT NULL AND (
        (state='sending' AND $3::text IN ('sent','uncertain','provider_error')) OR
        (state IN ('processing','generating') AND ($3::text IN ('skipped','limit','provider_error')
           OR ($3::text='handoff' AND $5::text='opt_out')))
       ) RETURNING account_id,id,bot_id,publication_id,state,chat_id,outgoing_id),
       context AS (
         UPDATE ai_agent_context a SET outgoing_id=x.outgoing_id,
            introduced_at=CASE WHEN p.profile->>'voice' IS NOT NULL AND (x.state='uncertain' OR x.outgoing_id IS NOT NULL)
               THEN coalesce(a.introduced_at,clock_timestamp()) ELSE a.introduced_at END,
            question_at=CASE WHEN x.state='sent' AND x.outgoing_id IS NOT NULL AND a.question<>'' THEN clock_timestamp() END
         FROM settled x JOIN ai_bot_publications p ON p.account_id=x.account_id AND p.bot_id=x.bot_id AND p.id=x.publication_id
         WHERE a.account_id=x.account_id AND a.run_id=x.id AND a.chat_id=x.chat_id
       ), notices AS (
         UPDATE ai_chat_requests r SET notice_outgoing_id=x.outgoing_id,
            notice_state=CASE WHEN x.state='uncertain' THEN 'uncertain' WHEN x.outgoing_id IS NOT NULL THEN 'sent' ELSE 'failed' END
         FROM settled x WHERE r.account_id=x.account_id AND r.notice_run_id=x.id AND r.chat_id=x.chat_id
       ), transfers AS (
         UPDATE ai_agent_handoffs t SET outgoing_id=x.outgoing_id,
            notice=CASE WHEN x.state='uncertain' THEN 'uncertain' WHEN x.outgoing_id IS NOT NULL THEN 'notified' ELSE 'failed' END
         FROM settled x WHERE t.account_id=x.account_id AND t.run_id=x.id AND t.chat_id=x.chat_id
       ) SELECT id FROM settled`, run.Account, run.ID, state, outgoing, decision.HandoffReason))
}

// Never redrive an ambiguous send after a restart. Sweep by bounded batches.
func (r *BotRepository) SweepAI(ctx context.Context) error {
	_, err := r.db.Exec(ctx, `WITH expired AS (
        SELECT account_id,id FROM ai_bot_runs WHERE created_at<now()-interval '6 minutes'
         AND state IN ('processing','generating','sending','queued') ORDER BY created_at LIMIT 500 FOR UPDATE SKIP LOCKED
    ), closed AS (UPDATE ai_bot_runs r SET state=CASE WHEN r.state='sending' THEN 'uncertain' ELSE 'skipped' END
       FROM expired x WHERE x.account_id=r.account_id AND x.id=r.id RETURNING r.account_id,r.id)
       UPDATE ai_chat_requests q SET notice_state='uncertain' FROM closed x
       WHERE q.account_id=x.account_id AND q.notice_run_id=x.id AND q.notice_state='sending'`)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(ctx, `WITH stale AS (SELECT account_id,id FROM ai_chat_requests
       WHERE state='draft' AND (expires_at<=now() OR updated_at<=now()-interval '168 hours') ORDER BY expires_at LIMIT 500 FOR UPDATE SKIP LOCKED)
       DELETE FROM ai_chat_requests q USING stale x WHERE q.account_id=x.account_id AND q.id=x.id`)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(ctx, `WITH retired AS (
        SELECT account_id,id FROM ai_bot_runs WHERE created_at<now()-interval '7 days' ORDER BY created_at LIMIT 1000 FOR UPDATE SKIP LOCKED
    ) DELETE FROM ai_bot_runs r USING retired x WHERE x.account_id=r.account_id AND x.id=r.id`)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(ctx, `WITH retired AS (
        SELECT account_id,peer_digest FROM ai_bot_chat_controls WHERE NOT paused AND updated_at<now()-interval '7 days'
        ORDER BY updated_at LIMIT 500 FOR UPDATE SKIP LOCKED
    ) DELETE FROM ai_bot_chat_controls h USING retired x WHERE h.account_id=x.account_id AND h.peer_digest=x.peer_digest`)
	if err == nil {
		err = r.sweepAIMemory(ctx)
	}
	if err == nil {
		err = r.sweepAIExclusions(ctx)
	}
	if err == nil {
		_, err = r.db.Exec(ctx, `DELETE FROM ai_agent_suggestions WHERE (account_id,id) IN (
        SELECT account_id,id FROM ai_agent_suggestions WHERE expires_at<=now() ORDER BY expires_at LIMIT 500 FOR UPDATE SKIP LOCKED)`)
	}
	return err
}

// An ordinary from-me event can beat the HTTP/QR response to the INSERT.
// Reconcile only a verified automatic send, never a human-attributed row.
func aiBotEcho(ctx context.Context, msg *domain.Message) bool {
	sent, ok := domain.MessageSendContextFrom(ctx)
	return ok && sent.Sender.Origin == "ai_bot" && sent.BeforeProviderSend != nil && sent.AccountID == msg.AccountID &&
		sent.ChatID == msg.ChatID && msg.IsFromMe && msg.DeviceID != nil && msg.MessageID != "" && msg.Body != nil
}

func attachAIBotEcho(ctx context.Context, tx pgx.Tx, msg *domain.Message) error {
	provider := domain.DeviceProviderWhatsAppWeb
	if msg.Provider != nil {
		provider = *msg.Provider
	}
	return tx.QueryRow(ctx, `UPDATE messages SET sender=$6 WHERE account_id=$1 AND chat_id=$2 AND device_id=$3
       AND message_id=$4 AND provider=$5 AND is_from_me AND body=$7 AND message_type=coalesce($8::text,'text') AND message_type IN ('text','image')
       AND NOT coalesce(is_revoked,false) AND NOT coalesce(is_edited,false) AND send_operation_id IS NULL
       AND sender->>'user_id' IS NULL AND coalesce(sender->>'origin','') IN ('','automation','whatsapp_external')
       RETURNING id,created_at,timestamp,status`, msg.AccountID, msg.ChatID, msg.DeviceID, msg.MessageID, provider, msg.Sender, msg.Body, msg.MessageType).
		Scan(&msg.ID, &msg.CreatedAt, &msg.Timestamp, &msg.Status)
}
