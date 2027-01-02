package repository

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/naperu/clarin/internal/aibot"
	"github.com/naperu/clarin/internal/domain"
)

type aiIntakeRuntime struct {
	contact, publication uuid.UUID
	peer                 []byte
	serviceVersion       int64
	generated            domain.AIBotReply
	plan                 *aibot.TurnPlan
	writeRejected        bool
	recalled             []uuid.UUID
	recallUnavailable    bool
}

func (j *AIDelivery) IntakeTurn() bool { return j.plan != nil && j.plan.Intake }
func (j *AIDelivery) RequestsChanged() bool {
	return !j.writeRejected && j.plan != nil && len(j.plan.Changes) > 0
}
func (j *AIDelivery) FinalReply(reply domain.AIBotReply) domain.AIBotReply {
	return aibot.Present(j.Profile, reply, j.generated.Observation.Neutral || j.LocalReply != nil)
}

var errIntakeRejected = errors.New("No se guardó la solicitud.")

func (j *AIDelivery) rejectionNotice() domain.AIBotReply {
	return aibot.Present(j.Profile, domain.AIBotReply{Text: "No pude guardar la solicitud. Disculpa el inconveniente. Podemos intentarlo de nuevo cuando quieras."}, true)
}

// A definitive statement rejection BEFORE COMMIT, never a network error,
// revision conflict or uncertain outcome. The original ack cannot be sent.
// The new text must pass the entire send gate on a fresh transaction.
func (j *AIDelivery) PrepareRejectionNotice(err error) bool {
	if !errors.Is(err, errIntakeRejected) || !j.RequestsChanged() {
		return false
	}
	j.writeRejected = true
	j.Decision = j.rejectionNotice()
	return true
}

func (j *AIDelivery) readServiceState(ctx context.Context, tx pgx.Tx) error {
	conv := &j.Profile.RuntimeConversation
	conv.Phone = "unknown"
	if phone, ok := strings.CutSuffix(j.JID, "@s.whatsapp.net"); ok && domain.ValidAIBotPhone(phone) {
		conv.Phone = "present"
	} else if j.Line.Provider == domain.DeviceProviderWhatsAppWeb && privateAIPeer.MatchString(j.JID) {
		// The delivery SQL requires the native incoming LID from the current
		// session and checks for a newly learned PN again before every send.
		conv.Phone = "absent"
	}
	if j.Profile.Voice == "" && j.Profile.EffectiveRequestPolicy() == nil {
		return nil
	}
	if err := tx.QueryRow(ctx, `SELECT array_agg(to_char(m.timestamp AT TIME ZONE 'America/Lima','YYYY-MM-DD') ORDER BY part.n)
		FROM unnest($3::uuid[]) WITH ORDINALITY part(id,n)
		JOIN messages m ON m.account_id=$1 AND m.chat_id=$2 AND m.id=part.id`,
		j.Run.Account, j.Chat, j.IncomingIDs).Scan(&conv.FragmentDates); err != nil {
		return err
	}
	if len(conv.FragmentDates) != len(j.IncomingIDs) {
		return ErrAIBotConflict
	}
	err := tx.QueryRow(ctx, `SELECT a.revision,a.introduced_at IS NOT NULL,
        CASE WHEN a.publication_id=$5 AND a.question_at>clock_timestamp()-interval '10 minutes'
            AND ($6::timestamptz IS NULL OR a.question_at>$6) AND a.question<>'' AND EXISTS (
              SELECT FROM messages reply JOIN messages incoming ON incoming.account_id=reply.account_id
                AND incoming.chat_id=reply.chat_id AND incoming.id=$7
              WHERE reply.account_id=a.account_id AND reply.chat_id=a.chat_id AND reply.id=a.outgoing_id
                AND reply.device_id=$8 AND reply.is_from_me AND reply.sender->>'origin'='ai_bot'
                AND NOT reply.is_edited AND NOT reply.is_revoked AND NOT reply.is_view_once
                AND reply.mcp_hide_after IS NULL AND reply.status<>'failed' AND reply.created_at<incoming.created_at
                AND NOT EXISTS(SELECT FROM messages m WHERE m.account_id=reply.account_id AND m.chat_id=reply.chat_id
                    AND m.timestamp>=date_trunc('second',reply.timestamp)
                    AND m.created_at>reply.created_at AND m.created_at<incoming.created_at AND m.id<>reply.id)
                AND NOT EXISTS(SELECT FROM messages q WHERE q.account_id=reply.account_id AND q.chat_id=reply.chat_id
                    AND q.id=ANY($9::uuid[]) AND nullif(q.quoted_message_id,'') IS NOT NULL
                    AND q.quoted_message_id IS DISTINCT FROM reply.message_id))
          THEN a.question ELSE '' END
        FROM ai_agent_context a WHERE a.account_id=$1 AND a.scope_id=$2 AND a.bot_id=$3 AND a.chat_id=$4`,
		j.Run.Account, j.scope, j.Bot, j.Chat, j.publication, j.contextAfter(), j.IncomingIDs[0], j.Line.DeviceID, j.IncomingIDs).
		Scan(&j.serviceVersion, &conv.Presented, &conv.LastQuestion)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}

func requestPurpose(p *domain.AIRequestPolicy) string {
	fields := slices.Clone(p.Required)
	slices.Sort(fields)
	return aiDigest([]byte(p.Purpose + "/" + strings.Join(fields, ",")))
}

// Do not reopen a retained operational record for a new, unrelated purpose.
// A forgotten or withdrawn source stays inaccessible regardless of the TTL
// of the preference cache. No address lookup ever runs across scopes.
func (j *AIDelivery) readParticipants(ctx context.Context, tx pgx.Tx, lock bool) error {
	policy := j.Profile.EffectiveRequestPolicy()
	if policy == nil {
		return nil
	}
	sql := `SELECT r.id::text,r.group_id::text,r.activity_key,r.activity_name,r.session_id,r.session_label,
        r.role,r.fields,r.offered,r.declined,r.sources,r.revision,r.state,r.kind,r.extra_dates,r.channel_consent,r.reserved,r.manual_reminder,
        NOT EXISTS(SELECT FROM jsonb_each_text(r.sources) AS src(field,msg)
          WHERE NOT EXISTS(SELECT FROM messages m WHERE m.account_id=r.account_id AND m.chat_id=r.chat_id
             AND m.id=src.msg::uuid AND m.device_id=r.device_id AND m.provider=$10 AND m.from_jid=$11
             AND NOT m.is_from_me AND m.message_type='text' AND m.body IS NOT NULL
             AND NOT m.is_revoked AND NOT m.is_edited AND NOT m.is_view_once AND m.mcp_hide_after IS NULL
             AND ($8::timestamptz IS NULL OR m.timestamp>$8 AND m.created_at>$8)
             AND NOT EXISTS (SELECT FROM whatsapp_message_aliases a WHERE a.account_id=m.account_id AND a.alias_message_id=m.id)))
        FROM ai_chat_requests r WHERE r.account_id=$1 AND r.scope_id=$2 AND r.chat_id=$3 AND r.device_id=$4 AND r.bot_id=$5
          AND r.contact_id=$6 AND r.binding_revision=$7 AND ($8::timestamptz IS NULL OR r.created_at>$8)
          AND r.policy_key=$9 AND (r.state<>'draft' OR least(r.expires_at,r.updated_at+interval '168 hours')>clock_timestamp())
          AND ($12::boolean OR r.role='primary')
          AND (r.activity_key=$13 OR r.activity_key=ANY($14::text[]))
        ORDER BY r.created_at,r.group_id,(r.role='primary') DESC,r.id LIMIT 13`
	if lock {
		sql += " FOR UPDATE OF r"
	}
	c := &j.Profile.RuntimeConversation
	keys := []string{}
	for _, s := range c.Sessions {
		keys = append(keys, s.ActivityID)
	}
	rows, err := tx.Query(ctx, sql, j.Run.Account, j.scope, j.Chat, j.Line.DeviceID, j.Bot, j.contact, j.BindingRevision, j.clearedAt, requestPurpose(policy), j.Line.Provider, j.JID, policy.AllowCompanions, policy.Purpose, keys)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r domain.AIRequestPerson
		var valid bool
		if err = rows.Scan(&r.ID, &r.Group, &r.Activity, &r.Title, &r.Session, &r.SessionLabel, &r.Role, &r.Fields, &r.Offered, &r.Declined, &r.Sources, &r.Revision, &r.State, &r.Kind, &r.ExtraDates, &r.ChannelConsent, &r.Reserved, &r.ManualReminder, &valid); err != nil {
			return err
		}
		if !valid || len(c.People) >= 12 {
			c.Blocked = true
			continue
		}
		for k := range r.Fields {
			if !policy.Allows(k) {
				delete(r.Fields, k)
			}
		}
		if len(r.Offered) == 0 {
			r.Offered = nil
		}
		if len(r.Declined) == 0 {
			r.Declined = nil
		}
		if r.Session == "" && r.State == "draft" {
			// Legacy drafts could retain a date after a schedule change.
			delete(r.Fields, "participation_date")
			r.ExtraDates = nil
		}
		if r.Session != "" {
			// Never advertise a cancelled, expired or rescheduled date from
			// the request. A fresh, explicit correction can select a new one.
			valid = false
			for _, s := range c.Sessions {
				if s.ActivityID == r.Activity && s.ID == r.Session {
					when, _ := time.Parse(time.RFC3339, s.StartsAt)
					if when.Format(time.DateOnly) == r.Fields["participation_date"] && strings.HasSuffix(r.SessionLabel, when.Format("15:04")) {
						valid = true
						r.Title = s.Title
					}
					break
				}
			}
			if valid {
				valid = r.CurrentDates(c.Sessions)
			}
			if !valid {
				// An expired choice does not invalidate the other dates. Keep
				// the original record in the send gate and the audit trail.
				if view, ok := aibot.PartialRequestView(*c, r); ok {
					valid = true
					r.Title = view.Title
				}
			}
			if !valid {
				r.ExtraDates = nil
				r.Session, r.SessionLabel = "", ""
				delete(r.Fields, "participation_date")
				if r.State != "draft" {
					c.Blocked = true
					continue
				}
			}
		}
		c.People = append(c.People, r)
	}
	return rows.Err()
}

func (j *AIDelivery) commitConversation(ctx context.Context, tx pgx.Tx, expected *AIDelivery) error {
	if j.serviceVersion != expected.serviceVersion || j.contact != expected.contact || j.publication != expected.publication ||
		!bytes.Equal(j.peer, expected.peer) || !reflect.DeepEqual(j.Profile.RuntimeConversation, expected.Profile.RuntimeConversation) ||
		!slices.Equal(j.recalled, expected.recalled) || !slices.Equal(j.History, expected.History) ||
		!slices.Equal(j.relay, expected.relay) {
		return ErrAIBotConflict
	}
	var question string
	if expected.IntakeTurn() {
		if j.LocalReply != nil {
			return ErrAIBotConflict
		}
		plan := aibot.ResolveTurn(j.Profile, expected.generated, j.Question)
		if !reflect.DeepEqual(&plan, expected.plan) {
			return ErrAIBotConflict
		}
		if expected.writeRejected {
			if len(plan.Changes) == 0 || expected.Decision != j.rejectionNotice() {
				return ErrAIBotConflict
			}
		} else {
			if expected.Decision != expected.FinalReply(plan.Reply) {
				return ErrAIBotConflict
			}
			if len(plan.Changes) > 0 {
				if err := j.applyParticipants(ctx, tx, plan); err != nil {
					var pg *pgconn.PgError
					if errors.As(err, &pg) && (pg.Code == "23514" || pg.Code == "22001") {
						return errIntakeRejected
					}
					return err
				}
			}
			question = plan.Question
		}
	}
	if expected.Decision.HandoffReason == "accepted" {
		_, err := tx.Exec(ctx, `INSERT INTO ai_agent_handoffs(account_id,peer_digest,chat_id,run_id) VALUES($1,$2,$3,$4)`,
			j.Run.Account, j.peer, j.Chat, j.Run.ID)
		if err != nil {
			return err
		}
	}
	if expected.IntakeTurn() || expected.Decision.HandoffReason != "" || expected.Decision.AwaitingConfirmation {
		// Gathered data travels in the minimized, current projection only.
		// A stale prompt, opt-out or protected input cannot reappear as
		// conversational evidence when the job queue is eventually pruned.
		if _, err := tx.Exec(ctx, `UPDATE messages SET ai_exclude_recall=true
			WHERE account_id=$1 AND chat_id=$2 AND id=ANY($3::uuid[]) AND NOT ai_exclude_recall`, j.Run.Account, j.Chat, j.IncomingIDs); err != nil {
			return err
		}
	}
	if j.Profile.Voice == "" && j.Profile.EffectiveRequestPolicy() == nil {
		return nil
	}
	return aiChanged(tx.Exec(ctx, `INSERT INTO ai_agent_context(account_id,bot_id,chat_id,scope_id,run_id,question,publication_id)
        VALUES($1,$2,$3,$4,$5,$6,$7)
        ON CONFLICT(account_id,scope_id) DO UPDATE SET question_at=NULL,outgoing_id=NULL,
            question=excluded.question,publication_id=excluded.publication_id,run_id=excluded.run_id,revision=ai_agent_context.revision+1
        WHERE ai_agent_context.revision=$8`, j.Run.Account, j.Bot, j.Chat, j.scope, j.Run.ID, question, j.publication, j.serviceVersion))
}

func (j *AIDelivery) applyParticipants(ctx context.Context, tx pgx.Tx, plan aibot.TurnPlan) error {
	policy := j.Profile.EffectiveRequestPolicy()
	if policy == nil || len(j.IncomingIDs) == 0 {
		return ErrAIBotConflict
	}
	var already bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM ai_chat_request_effects WHERE account_id=$1 AND scope_id=$2 AND incoming_id=ANY($3::uuid[]))`,
		j.Run.Account, j.scope, j.IncomingIDs).Scan(&already); err != nil {
		return err
	}
	if already {
		return ErrAIBotConflict
	}
	group := uuid.New()
	for _, change := range plan.Changes {
		person := plan.People[change.Slot].Clone()
		fresh := person.ID == ""
		if fresh {
			person.ID = uuid.NewString()
		}
		if person.Group == "" {
			person.Group = group.String()
		}
		if person.Sources == nil {
			person.Sources = map[string]string{}
		}
		if fresh {
			person.Sources["start"] = j.IncomingIDs[change.Input].String()
		}
		if person.Kind == "cancellation" {
			person.Sources["cancel"] = j.IncomingIDs[change.Input].String()
		}
		receipts := map[int]bool{change.Input: true}
		for k, i := range change.Fields {
			person.Sources[k] = j.IncomingIDs[i].String()
			receipts[i] = true
			delete(person.Sources, "shared_"+k)
			if from, shared := change.SharedFrom[k]; shared {
				// Preserve both pieces of proof even if the original participant
				// later corrects their own field. Revoking either removes access.
				origin := plan.People[from].Sources[k]
				for _, src := range plan.Changes {
					if src.Slot == from {
						if index, ok := src.Fields[k]; ok {
							origin = j.IncomingIDs[index].String()
						}
					}
				}
				if origin == "" || plan.People[from].Sources["shared_"+k] != "" {
					return ErrAIBotConflict
				}
				person.Sources["shared_"+k] = origin
			}
		}
		if person.Offered == nil {
			person.Offered = []string{}
		}
		if person.Declined == nil {
			person.Declined = []string{}
		}
		expires := time.Now().Add(7 * 24 * time.Hour)
		var end time.Time
		for _, s := range j.Profile.RuntimeConversation.Sessions {
			if s.ActivityID == person.Activity {
				t, _ := time.Parse(time.RFC3339, s.StartsAt)
				if t.After(end) {
					end = t
				}
			}
		}
		if !end.IsZero() && end.Before(expires) {
			expires = end
		}
		var expiry *time.Time
		if person.State == "draft" {
			expiry = &expires
		}
		// The binding and published policy have been rechecked and the
		// participant rows locked. Keep the last review in its audit ledger.
		args := []any{j.Run.Account, person.ID, j.scope, j.publication, person.Activity, person.Title, person.Session,
			person.SessionLabel, person.Fields, person.Offered, person.Declined, person.Sources,
			person.State, person.Kind, expiry, j.Run.ID}
		var err error
		if fresh {
			err = aiChanged(tx.Exec(ctx, `INSERT INTO ai_chat_requests(account_id,id,scope_id,publication_id,activity_key,activity_name,session_id,
                session_label,fields,offered,declined,sources,state,kind,expires_at,notice_run_id,bot_id,device_id,chat_id,contact_id,
                binding_revision,group_id,role,policy_key,notice_state,extra_dates,channel_consent,reserved,manual_reminder)
                VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,'sending',$25,$26,$27,$28)`,
				append(args, j.Bot, j.Line.DeviceID, j.Chat, j.contact, j.BindingRevision, person.Group, person.Role, requestPurpose(policy), person.ExtraDates, person.ChannelConsent, person.Reserved, person.ManualReminder)...))
		} else {
			err = aiChanged(tx.Exec(ctx, `UPDATE ai_chat_requests SET publication_id=$4,activity_key=$5,activity_name=$6,session_id=$7,
                session_label=$8,extra_dates=$19,channel_consent=$20,reserved=$21,manual_reminder=$22,
                fields=(CASE WHEN state='draft' AND $7='' THEN fields-'participation_date' ELSE fields END)||$9::jsonb,
                offered=$10,declined=$11,sources=$12,state=$13,kind=$14,
                expires_at=CASE WHEN $18::boolean OR $13<>'draft' THEN $15::timestamptz ELSE least(expires_at,updated_at+interval '168 hours') END,
                notice_run_id=$16,notice_state='sending',notice_outgoing_id=NULL,revision=revision+1,updated_at=clock_timestamp()
                WHERE account_id=$1 AND id=$2 AND scope_id=$3 AND revision=$17`,
				append(args, person.Revision-1, change.Progress, person.ExtraDates, person.ChannelConsent, person.Reserved, person.ManualReminder)...))
		}
		if err != nil {
			return err
		}
		for index := range receipts {
			if _, err = tx.Exec(ctx, `INSERT INTO ai_chat_request_effects(account_id,scope_id,incoming_id,request_id,slot,resulting_revision)
                VALUES($1,$2,$3,$4,$5,$6)`, j.Run.Account, j.scope, j.IncomingIDs[index], person.ID, change.Slot, person.Revision); err != nil {
				return err
			}
		}
	}
	return nil
}
