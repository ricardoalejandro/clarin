package repository

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/aibot"
	"github.com/naperu/clarin/internal/domain"
)

// The source must settle as sent before any schedule can be displayed or
// claimed. Model output cannot choose a recipient, publication, or channel.
func (j *AIDelivery) stageFollow(ctx context.Context, tx pgx.Tx, expected *AIDelivery) error {
	cfg := j.Profile.FollowUp
	if !cfg.Enabled {
		return nil
	}
	sig := expected.generated.Observation.Follow
	d := expected.Decision
	if d.Handoff || d.AwaitingConfirmation || d.ReplyFallback != "" || d.HandoffReason != "" || expected.writeRejected || expected.PendingOffer != uuid.Nil || expected.LocalReply != nil {
		return nil
	}
	switch sig.Status {
	case "waiting", "incomplete", "accepted", "declined", "other", "closed":
	default:
		return nil
	}
	if sig.Session < 0 || sig.Session > len(j.Profile.RuntimeConversation.Sessions) {
		return nil
	}
	var origin, now time.Time
	if err := tx.QueryRow(ctx, "SELECT timestamp,clock_timestamp() FROM messages WHERE account_id=$1 AND chat_id=$2 AND id=$3", j.Run.Account, j.Chat, j.Incoming).Scan(&origin, &now); err != nil {
		return err
	}
	expires := origin.Add(time.Duration(j.Profile.ContextLimits().Minutes) * time.Minute)
	activity, session, title := "", "", "Consulta"
	if sig.Session > 0 {
		s := j.Profile.RuntimeConversation.Sessions[sig.Session-1]
		activity, session, title = s.ActivityID, s.ID, s.Title
		start, err := time.Parse(time.RFC3339, s.StartsAt)
		if err != nil {
			return nil
		}
		if start.Before(expires) {
			expires = start
		}
	}
	if j.Line.Provider == domain.DeviceProviderWhatsAppCloudAPI && expires.After(origin.Add(24*time.Hour)) {
		expires = origin.Add(24 * time.Hour)
	}
	if !now.Before(expires) {
		return nil
	}
	if expected.plan != nil {
		for _, p := range expected.plan.People {
			if (p.State == "pending" || p.State == "reviewed") && (p.Activity == activity || activity == "") && (sig.Status == "waiting" || sig.Status == "incomplete") {
				sig.Status = "accepted"
				break
			}
		}
	}
	var due *time.Time
	reason := "resolved"
	if sig.Status == "waiting" || sig.Status == "incomplete" {
		reason = "permission"
		if sig.Evidence != "" && sig.Evidence == j.Question && len(j.IncomingIDs) == 1 {
			var requested time.Time
			var err error
			if sig.When != "" {
				requested, err = time.Parse(time.RFC3339, sig.When)
			}
			reason = "window"
			if err == nil {
				t := cfg.Next(origin, now, expires, 0, requested)
				if !t.IsZero() {
					due = &t
					reason = "requested"
				}
			}
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO ai_agent_followups(account_id,publication_id,chat_id,run_id,activity,session_key,title,
 status,reason,due_at,expires_at,once_only,timeline)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,true,jsonb_build_array(jsonb_build_object('at',now(),'event',$9::text)))
 ON CONFLICT(account_id,publication_id,chat_id,activity) DO UPDATE SET
 run_id=excluded.run_id,id=excluded.id,version=excluded.version,session_key=excluded.session_key,title=excluded.title,
 status=excluded.status,reason=excluded.reason,due_at=excluded.due_at,expires_at=excluded.expires_at,once_only=true,
 timeline=excluded.timeline,attempts=0,last_sent=null,worker_id=null,updated_at=now(),authorized_by=null`,
		j.Run.Account, j.publication, j.Chat, j.Run.ID, activity, session, title, sig.Status, reason, due, expires)
	return err
}

// Use the same verified address, line, operator, publication, audience,
// exclusions and WhatsApp delivery rules as a reply. No pending work can
// outlive a newer customer message, another sender, a reset or revocation.
const followSourceSQL = aiBotSourceSQL + `
 AND gate.mode='automatic' AND m.from_jid=c.jid AND NOT m.is_from_me AND m.sender IS NULL
 AND m.provider=p.provider AND m.message_type='text' AND length(m.body) BETWEEN 1 AND 2000
 AND NOT coalesce(m.is_revoked,false) AND NOT coalesce(m.is_edited,false) AND NOT coalesce(m.is_view_once,false) AND m.mcp_hide_after IS NULL
 AND m.media_url IS NULL AND m.timestamp>=p.activated_at
 AND ` + aiExclusionAllowsSQL + `
 AND (h.manual_at IS NULL OR least(m.timestamp,m.created_at)>h.manual_at)
 AND NOT EXISTS(SELECT FROM whatsapp_message_aliases a WHERE a.account_id=c.account_id AND a.alias_message_id=m.id)
 AND NOT EXISTS(SELECT FROM messages n WHERE n.account_id=c.account_id AND n.chat_id=ANY(pair.ids)
   AND n.id<>m.id AND (n.created_at>m.created_at OR n.timestamp>m.timestamp)
   AND NOT (n.is_from_me AND n.chat_id=c.id AND n.sender->>'origin'='ai_bot'
     AND (n.id=r.outgoing_id OR n.id IN (SELECT u.outgoing_id FROM ai_bot_runs u
       WHERE u.account_id=r.account_id AND u.chat_id=c.id AND u.publication_id=p.id AND u.state='sent'
         AND u.created_at>r.created_at AND u.incoming_id=u.id))))
 ` + aiBotRouteSQL

type AIFollowJob struct {
	Delivery        *AIDelivery
	Review          aibot.FollowReview
	Source, Worker  AIRun
	id              uuid.UUID
	origin, expires time.Time
	once            bool
}

// Claim without holding any row locks over model or provider I/O. The
// unique busy-chat index serializes this with the normal inbound worker.
func (r *BotRepository) ClaimFollow(ctx context.Context) (*AIFollowJob, error) {
	return nextDueFollow(ctx, r.claimFollowCandidate)
}

const followCandidateLimit = 10

// A discarded entry is queue progress, not an empty queue. Each candidate
// has a separate transaction so an expired backlog cannot hold account locks.
// Stop on contention, failure or an empty queue instead of busy-polling.
func nextDueFollow(ctx context.Context, claim func(context.Context) (*AIFollowJob, bool, error)) (*AIFollowJob, error) {
	for i := 0; i < followCandidateLimit; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		job, discarded, err := claim(ctx)
		if err != nil || !discarded {
			return job, err
		}
	}
	return nil, nil
}

// The second result is true only after persisting a discard.
func (r *BotRepository) claimFollowCandidate(ctx context.Context) (*AIFollowJob, bool, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback(ctx)
	f := new(AIFollowJob)
	err = tx.QueryRow(ctx, `SELECT account_id,id,run_id FROM ai_agent_followups WHERE due_at<=now()
 ORDER BY due_at,id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&f.Source.Account, &f.id, &f.Source.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	// Do not invert the usual account -> chat -> follow-up lock order.
	var lock uuid.UUID
	err = tx.QueryRow(ctx, "SELECT account_id FROM ai_bot_credentials WHERE account_id=$1 FOR UPDATE SKIP LOCKED", f.Source.Account).Scan(&lock)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	f.Worker = AIRun{Account: f.Source.Account, ID: uuid.New()}
	err = f.validate(ctx, tx, false)
	if err == nil {
		j := f.Delivery
		err = aiBudget(ctx, tx, j.Run.Account, j.Bot, &j.Chat, j.DailyLimit)
	}
	if err != nil {
		reason := "changed"
		if errors.Is(err, ErrAIBotLimit) {
			reason = "limit"
		} else if !errors.Is(err, ErrAIBotConflict) && !errors.Is(err, pgx.ErrNoRows) && !errors.Is(err, ErrAIBotDenied) {
			return nil, false, err
		}
		if _, err = tx.Exec(ctx, `UPDATE ai_agent_followups SET reason=$3,due_at=null,version=gen_random_uuid(),updated_at=now()
 WHERE account_id=$1 AND id=$2`, f.Source.Account, f.id, reason); err != nil {
			return nil, false, err
		}
		err = tx.Commit(ctx)
		return nil, err == nil, err
	}
	j := f.Delivery
	// Synthetic cost record, never enqueued and never presented as a new
	// customer message. The source and every real outgoing remain distinct.
	tag, err := tx.Exec(ctx, `INSERT INTO ai_bot_runs(account_id,id,bot_id,publication_id,chat_id,contact_id,binding_revision,incoming_id,incoming_digest,state,requested_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$2,sha256(uuid_send($2)),'generating',clock_timestamp()) ON CONFLICT DO NOTHING`,
		f.Source.Account, f.Worker.ID, j.Bot, j.publication, j.Chat, j.contact, j.BindingRevision)
	if err != nil || tag.RowsAffected() != 1 {
		return nil, false, err
	}
	if err = aiChanged(tx.Exec(ctx, `UPDATE ai_agent_followups SET worker_id=$3,due_at=null,reason='checking',version=gen_random_uuid(),updated_at=now() WHERE account_id=$1 AND id=$2`, f.Source.Account, f.id, f.Worker.ID)); err != nil {
		return nil, false, err
	}
	return f, false, tx.Commit(ctx)
}

func (f *AIFollowJob) validate(ctx context.Context, tx pgx.Tx, sending bool) error {
	j := &AIDelivery{Run: f.Source}
	line := &j.Line
	err := tx.QueryRow(ctx, followSourceSQL, f.Source.Account, f.Source.ID, "sent", domain.AIBotModels()).Scan(&j.Bot, &j.Chat, &j.Incoming, &j.BindingRevision,
		&line.DeviceID, &line.Provider, &line.Phone, &line.Binding, &line.Session, &line.Generation, &j.ResumedAt, &j.Profile, &j.Ciphertext, &j.JID, &j.Question, &j.DailyLimit, &j.contact, &j.publication, &j.peer, &j.Suggestions)
	if err != nil {
		return err
	}
	if j.Profile.Validate(true) != nil || !j.Profile.FollowUp.Enabled {
		return ErrAIBotConflict
	}
	if b, err := aiRecipientSuppressed(ctx, tx, j.Run.Account, j.JID); err != nil {
		return err
	} else if b {
		return ErrAIBotDenied
	}
	if err = j.resolveMemoryBoundary(ctx, tx); err != nil {
		return err
	}
	var sessionID, version string
	var now time.Time
	var review aibot.FollowReview
	err = tx.QueryRow(ctx, `SELECT f.title,f.status,f.session_key,f.attempts+1,f.expires_at,f.once_only,m.timestamp,
 coalesce(a.body,''),coalesce(b.body,''),r.knowledge_version,clock_timestamp()
 FROM ai_agent_followups f JOIN ai_bot_runs r ON r.account_id=f.account_id AND r.id=f.run_id AND r.chat_id=f.chat_id AND r.publication_id=f.publication_id
 JOIN messages m ON m.account_id=f.account_id AND m.id=r.incoming_id
 JOIN messages a ON a.account_id=f.account_id AND a.chat_id=f.chat_id AND a.id=r.outgoing_id
 JOIN messages b ON b.account_id=f.account_id AND b.chat_id=f.chat_id AND b.id=coalesce(f.last_sent,r.outgoing_id)
 WHERE f.account_id=$1 AND f.id=$2 AND f.run_id=$3 AND f.expires_at>clock_timestamp()
 AND f.status IN('incomplete','waiting') AND f.attempts<3
 AND (($4 AND f.worker_id=$5) OR (NOT $4 AND f.due_at<=now() AND f.due_at>now()-interval '30 minutes'))
 AND a.provider=m.provider AND b.provider=m.provider AND a.device_id=m.device_id AND b.device_id=m.device_id
 AND a.is_from_me AND a.sender->>'origin'='ai_bot' AND a.status<>'failed' AND NOT a.is_revoked AND NOT a.is_edited AND a.mcp_hide_after IS NULL
 AND b.is_from_me AND b.sender->>'origin'='ai_bot' AND b.status<>'failed' AND NOT b.is_revoked AND NOT b.is_edited AND b.mcp_hide_after IS NULL
 AND NOT EXISTS (SELECT FROM ai_chat_requests req WHERE req.account_id=f.account_id AND req.chat_id=f.chat_id AND req.bot_id=r.bot_id
  AND req.contact_id=r.contact_id AND req.state IN ('pending','reviewed') AND (f.activity='' OR req.activity_key=f.activity)
  AND req.updated_at>=r.created_at)
 FOR UPDATE OF f`, j.Run.Account, f.id, j.Run.ID, sending, f.Worker.ID).Scan(&review.Topic, &review.Status, &sessionID, &review.Attempt, &f.expires, &f.once, &f.origin, &review.Original, &review.Previous, &version, &now)
	if err != nil {
		return err
	}
	if !j.Profile.FollowUp.Open(now) || j.clearedAt != nil && !f.origin.After(*j.clearedAt) {
		return ErrAIBotConflict
	}
	_, versions, err := resolveAgentSnapshot(ctx, tx, j.Run.Account, &j.Profile, now, true)
	if err != nil {
		return err
	}
	if !slices.Contains(versions, version) || sessionID != "" && !slices.ContainsFunc(j.Profile.RuntimeConversation.Sessions, func(s domain.AIAgentSession) bool { return s.ID == sessionID && s.Title == review.Topic }) {
		return ErrAIBotConflict
	}
	j.knowledgeVersion = versions[0]
	review.Question = j.Question
	for _, txt := range []*string{&review.Question, &review.Original, &review.Previous} {
		if aibot.PrivateHistoryText(*txt) || !domain.SafeAIBotText(*txt, 2000) {
			*txt = "[dato privado omitido]"
		}
	}
	if sending {
		old := f.Delivery
		if old.Line != j.Line || old.Chat != j.Chat || old.JID != j.JID || old.knowledgeVersion != j.knowledgeVersion || old.BindingRevision != j.BindingRevision || f.Review != review || !old.Profile.Equal(j.Profile) {
			return ErrAIBotConflict
		}
	} else {
		f.Delivery = j
		f.Review = review
	}
	return nil
}

func (r *BotRepository) BeginFollow(ctx context.Context, f *AIFollowJob) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT FROM ai_bot_credentials WHERE account_id=$1 FOR UPDATE", f.Source.Account); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "SELECT FROM chats WHERE account_id=$1 AND id=$2 FOR UPDATE", f.Source.Account, f.Delivery.Chat); err != nil {
		return err
	}
	if err = f.validate(ctx, tx, true); err != nil {
		return err
	}
	if err = aiChanged(tx.Exec(ctx, `UPDATE ai_bot_runs SET state='sending' WHERE account_id=$1 AND id=$2 AND state='generating'`, f.Source.Account, f.Worker.ID)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *BotRepository) FinishFollow(ctx context.Context, f *AIFollowJob, state, reason string, outgoing *uuid.UUID) error {
	if err := r.FinishAI(ctx, f.Worker, state, outgoing); err != nil {
		return err
	}
	var due *time.Time
	status := f.Review.Status
	if state == "sent" {
		if !f.once {
			at := f.Delivery.Profile.FollowUp.Next(f.origin, time.Now().Add(time.Hour), f.expires, f.Review.Attempt, time.Time{})
			if !at.IsZero() {
				due = &at
			}
		}
		if due == nil {
			status = "unanswered"
		}
	} else if reason == "closed" {
		status = "closed"
	}
	_, err := r.db.Exec(ctx, `UPDATE ai_agent_followups SET last_sent=coalesce($4,last_sent),attempts=attempts+CASE WHEN $4::uuid IS NULL THEN 0 ELSE 1 END,
 worker_id=null,due_at=$5,reason=$6,status=$7,version=gen_random_uuid(),updated_at=now(),
 timeline=timeline||jsonb_build_array(jsonb_build_object('at',clock_timestamp(),'event',$6::text))
 WHERE account_id=$1 AND id=$2 AND worker_id=$3`, f.Source.Account, f.id, f.Worker.ID, outgoing, due, reason, status)
	return err
}

func (r *BotRepository) SweepFollows(ctx context.Context) error {
	_, err := r.db.Exec(ctx, `WITH recover AS (
 UPDATE ai_agent_followups SET worker_id=null,reason='interrupted',version=gen_random_uuid(),updated_at=now()
 WHERE worker_id IS NOT NULL AND updated_at<now()-interval '7 minutes')
 DELETE FROM ai_agent_followups WHERE (account_id,id) IN (SELECT account_id,id FROM ai_agent_followups
 WHERE expires_at<=now() AND worker_id IS NULL ORDER BY expires_at LIMIT 500 FOR UPDATE SKIP LOCKED)`)
	return err
}
