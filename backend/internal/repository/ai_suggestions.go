package repository

import (
	"bytes"
	"context"
	"encoding/gob"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/whatsappcloud"
)

// Only the single-chat read may include a proposed answer. The approval
// endpoint accepts an ID, not model decisions, participant records or actions.
type AISuggestion struct {
	ID         uuid.UUID `json:"id"`
	Text       string    `json:"text"`
	ExpiresAt  time.Time `json:"expires_at"`
	ImageID    string    `json:"image_id,omitempty"`
	Effect     string    `json:"effect,omitempty"`
	Regenerate bool      `json:"regenerate"`
	Editable   bool      `json:"editable"`
}

type AISuggestionAction struct {
	Publication uuid.UUID `json:"publication_id"`
	ID          uuid.UUID `json:"id"`
	Version     string    `json:"version"`
	Action      string    `json:"action"`
	Text        string    `json:"text,omitempty"`
	Confirmed   bool      `json:"confirmed"`
}

// The AEAD binds each short-lived envelope to a single account/chat/run.
// Never store the API key, raw transcript or echoed consent. Reproduce a
// previously verified consent only against the exact same validated input.
type suggestionEnvelope struct {
	Snapshot                                    string
	Decision, Generated                         domain.AIBotReply
	Verified, FollowVerified, RecallUnavailable bool
}

type suggestionApproval struct {
	suggestionEnvelope
	Actor                      AIBotActor
	Chat, Publication, Bot, ID uuid.UUID
	Version                    string
}

func (j *AIDelivery) suggestionSnapshot() (string, error) {
	b, err := json.Marshal([]any{j.Run, j.Bot, j.Chat, j.Incoming, j.IncomingIDs, j.Line, j.PendingOffer, j.ResumedAt, j.BindingRevision,
		j.JID, j.Question, j.scope, j.contact, j.publication, j.peer, j.Profile, j.Profile.RuntimeConversation,
		j.Profile.RuntimeConversation.Summary, j.Profile.RuntimePreferences, j.History, j.relay, j.recalled, j.knowledgeVersion, j.serviceVersion, j.memoryVersion,
		j.clearedAt, j.historyAfter, j.LocalReply})
	if err != nil {
		return "", err
	}
	return aiDigest(b), nil
}

func suggestionAAD(run AIRun, chat, id uuid.UUID) []byte {
	return []byte("clarin-suggestion/v1/" + run.Account.String() + "/" + chat.String() + "/" + run.ID.String() + "/" + id.String())
}

func (r *BotRepository) SaveAISuggestion(ctx context.Context, cipher *whatsappcloud.TokenCipher, j *AIDelivery) error {
	if !j.Suggestions || j.suggestionApproval != nil || strings.TrimSpace(j.Decision.Text) == "" || !domain.SafeAIBotText(j.Decision.Text, domain.AIBotMaxReply) {
		return ErrAIBotControl
	}
	digest, err := j.suggestionSnapshot()
	if err != nil {
		return err
	}
	envelope := suggestionEnvelope{Snapshot: digest, Decision: j.Decision, Generated: j.generated, Verified: j.consent != nil, RecallUnavailable: j.recallUnavailable}
	envelope.Generated.Evidence = ""
	envelope.FollowVerified = envelope.Generated.Observation.Follow.Evidence != "" && envelope.Generated.Observation.Follow.Evidence == j.Question
	envelope.Generated.Observation.Follow.Evidence = ""
	var buf bytes.Buffer
	if err = gob.NewEncoder(&buf).Encode(envelope); err != nil {
		return err
	}
	id := uuid.New()
	sealed, err := cipher.Seal(buf.String(), suggestionAAD(j.Run, j.Chat, id))
	if err != nil {
		return err
	}
	// The worker settles as skipped, freeing this chat for newer input.
	// Older drafts can never displace a more recent run. Eligibility and
	// content are reconstructed again for every preview and approval.
	return aiChanged(r.db.Exec(ctx, `INSERT INTO ai_agent_suggestions(account_id,run_id,id,chat_id,payload,expires_at)
      SELECT r.account_id,r.id,$3,r.chat_id,$4,least(m.timestamp+interval '5 minutes',clock_timestamp()+interval '5 minutes')
      FROM ai_bot_runs r JOIN messages m ON m.account_id=r.account_id AND m.chat_id=r.chat_id AND m.id=r.incoming_id
      JOIN ai_bot_publications p ON p.account_id=r.account_id AND p.id=r.publication_id AND p.active
      JOIN ai_bot_chat_controls h ON h.account_id=r.account_id AND h.peer_digest=$5 AND h.paused
        AND h.publication_id=r.publication_id AND h.chat_id=r.chat_id AND h.contact_id=r.contact_id
        AND h.binding_revision=r.binding_revision AND h.suggesting_since=$6
      WHERE r.account_id=$1 AND r.id=$2 AND r.state='generating' AND NOT m.is_edited AND NOT m.is_revoked
        AND m.timestamp>clock_timestamp()-interval '5 minutes'
      ON CONFLICT(account_id,chat_id) DO UPDATE SET run_id=EXCLUDED.run_id,id=EXCLUDED.id,payload=EXCLUDED.payload,
        expires_at=EXCLUDED.expires_at`, j.Run.Account, j.Run.ID, id, sealed, j.peer, j.ResumedAt))
}

// The read never trusts an operator-supplied identity. Use the same actor,
// account, publication and live conversation revision again at actual send.
func (a *suggestionApproval) authorize(ctx context.Context, tx pgx.Tx, j *AIDelivery, consume bool) error {
	rows, err := aiConversations(ctx, tx, a.Actor, a.Bot, a.Publication, "", &a.Chat)
	if err != nil {
		return err
	}
	if len(rows) != 1 || rows[0].Version != a.Version || !rows[0].Suggestions || rows[0].State != "automatic" || rows[0].Processing {
		return ErrAIBotControl
	}
	if !consume {
		return nil
	}
	return aiChanged(tx.Exec(ctx, `DELETE FROM ai_agent_suggestions WHERE account_id=$1 AND chat_id=$2 AND id=$3 AND run_id=$4 AND expires_at>clock_timestamp()`,
		a.Actor.Account, a.Chat, a.ID, j.Run.ID))
}

func (a *suggestionApproval) restore(j *AIDelivery) error {
	snapshot, err := j.suggestionSnapshot()
	if err != nil {
		return err
	}
	if snapshot != a.Snapshot {
		return ErrAIBotConflict
	}
	if j.LocalReply == nil && a.Decision.ReplyFallback != "model" {
		generated := a.Generated
		if a.Verified {
			generated.Evidence = j.Question
		}
		if a.FollowVerified {
			generated.Observation.Follow.Evidence = j.Question
		}
		j.ApplyModelReply(generated)
	}
	j.Decision = a.Decision
	j.suggestionApproval = a
	return nil
}

func (r *BotRepository) pendingAISuggestion(ctx context.Context, cipher *whatsappcloud.TokenCipher, actor AIBotActor, row *AIBotConversation) (*AIDelivery, error) {
	if row == nil || !row.Suggestions || row.State != "automatic" || row.Processing {
		return nil, ErrAIBotControl
	}
	run := AIRun{Account: actor.Account}
	a := &suggestionApproval{Actor: actor, Chat: row.ID, Publication: row.PublicationID, Bot: row.BotID, Version: row.Version}
	var enc []byte
	var expires time.Time
	err := r.db.QueryRow(ctx, `SELECT id,run_id,payload,expires_at FROM ai_agent_suggestions WHERE account_id=$1 AND chat_id=$2 AND expires_at>clock_timestamp()`, actor.Account, row.ID).Scan(&a.ID, &run.ID, &enc, &expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrAIBotControl
	}
	if err != nil {
		return nil, err
	}
	clear, err := cipher.Open(enc, suggestionAAD(run, a.Chat, a.ID))
	if err != nil || gob.NewDecoder(strings.NewReader(clear)).Decode(&a.suggestionEnvelope) != nil {
		return nil, ErrAIBotConflict
	}
	j, err := r.prepareAIReview(ctx, run, nil, a)
	if err != nil {
		return nil, err
	}
	draft := &AISuggestion{ID: a.ID, Text: a.Decision.Text, ExpiresAt: expires, ImageID: a.Decision.ImageID, Regenerate: j.LocalReply == nil}
	switch {
	case j.Decision.Handoff:
		draft.Effect = "handoff"
	case j.Decision.AwaitingConfirmation:
		draft.Effect = "offer"
	case j.IntakeTurn():
		draft.Effect = "request"
	}
	draft.Editable = draft.Effect == "" && j.LocalReply == nil && j.Decision.ReplyFallback == ""
	row.Suggestion = draft
	return j, nil
}

func (r *BotRepository) AttachAISuggestion(ctx context.Context, cipher *whatsappcloud.TokenCipher, actor AIBotActor, row *AIBotConversation) error {
	_, err := r.pendingAISuggestion(ctx, cipher, actor, row)
	if errors.Is(err, ErrAIBotConflict) || errors.Is(err, ErrAIBotControl) || errors.Is(err, ErrAIBotDenied) || errors.Is(err, ErrAIBotOptOut) || errors.Is(err, ErrAIBotLoop) {
		return nil
	}
	return err
}

func (r *BotRepository) ReviewAISuggestion(ctx context.Context, cipher *whatsappcloud.TokenCipher, actor AIBotActor, bot, chat uuid.UUID, in AISuggestionAction) (*AIDelivery, error) {
	if in.ID == uuid.Nil || in.Publication == uuid.Nil || bot == uuid.Nil || chat == uuid.Nil || !in.Confirmed || len(in.Version) != 64 ||
		(in.Action != "approve" && in.Action != "discard" && in.Action != "regenerate") || (in.Text != "" && (in.Action != "approve" || strings.TrimSpace(in.Text) == "" || !domain.SafeAIBotText(in.Text, domain.AIBotMaxReply))) {
		return nil, ErrAIBotControl
	}
	row := &AIBotConversation{State: "automatic", Suggestions: true, BotID: bot, PublicationID: in.Publication, ID: chat, Version: in.Version}
	j, err := r.pendingAISuggestion(ctx, cipher, actor, row)
	if err != nil {
		return nil, err
	}
	if row.Suggestion.ID != in.ID {
		return nil, ErrAIBotControl
	}
	if in.Action == "approve" {
		if in.Text != "" && in.Text != j.Decision.Text {
			// An edit is the operator's own text. It cannot claim the
			// customer's consent, attach media or commit a changed request.
			if row.Suggestion.Effect != "" || j.LocalReply != nil || j.Decision.ReplyFallback != "" {
				return nil, ErrAIBotControl
			}
			j.Decision = domain.AIBotReply{Text: in.Text}
			j.plan = nil
			j.generated = domain.AIBotReply{}
			j.consent = nil
		}
		return j, nil
	}
	return nil, r.aiWrite(ctx, actor, func(tx pgx.Tx) error {
		if err := j.suggestionApproval.authorize(ctx, tx, j, true); err != nil {
			return err
		}
		if in.Action == "discard" {
			// Discarded turns cannot return in the next multi-message burst.
			_, err = tx.Exec(ctx, `UPDATE ai_bot_runs SET state='skipped',handoff_reason='declined' WHERE account_id=$1 AND id=$2 AND state='skipped'`, actor.Account, j.Run.ID)
			return err
		}
		if !row.Suggestion.Regenerate {
			return ErrAIBotControl
		}
		if err := aiBudget(ctx, tx, actor.Account, j.Bot, &j.Chat, j.DailyLimit); err != nil {
			return err
		}
		return aiChanged(tx.Exec(ctx, `WITH charged AS (
            INSERT INTO ai_suggestion_costs(account_id,run_id,id,requested_at)
            SELECT account_id,id,$3,requested_at FROM ai_bot_runs
            WHERE account_id=$1 AND id=$2 AND state='skipped' AND requested_at IS NOT NULL
            RETURNING account_id,run_id)
            UPDATE ai_bot_runs r SET requested_at=NULL,state='queued'
            FROM charged x WHERE r.account_id=x.account_id AND r.id=x.run_id`, actor.Account, j.Run.ID, in.ID))
	})
}
