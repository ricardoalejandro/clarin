package api

import (
	"context"
	"errors"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/repository"
)

const botAIFollowupWindow = 72 * time.Hour

// The provider proposes timing. Require the customer's words as additional
// evidence, particularly before granting a second contact in the same window.
var (
	botAIRequestRE      = regexp.MustCompile(`\b(recuerdame|recuerdenme|recordarme|recordatorio[s]?|avisame|avisenme|avisarme|escribeme|escribanme|escribirme|contactame|contactenme|contactarme)\b`)
	botAISecondRE       = regexp.MustCompile(`\b(dos|2) (veces|recordatorios|avisos|mensajes)\b|\b(segundo|otro) (recordatorio|aviso|mensaje)\b|\b(una segunda vez|mañana y pasado mañana|mañana y pasado)\b`)
	botAIDenyReminderRE = regexp.MustCompile(`\b(no|nunca|cancelar|cancela|sin|deja|dejen|basta|pares?|deten)\b`)
)

func botAIFollowupRequest(body, request string) string {
	words := strings.Trim(botAIWords(body), "¿? ")
	if request == "stop" || (botAIRequestRE.MatchString(words) && botAIDenyReminderRE.MatchString(words)) {
		return "stop"
	}
	if (request != "allow" && request != "second") || !botAIRequestRE.MatchString(words) {
		return ""
	}
	if request == "second" && botAISecondRE.MatchString(words) {
		return "second"
	}
	return "allow"
}

func botAIReminder(now time.Time, cfg *botAIConfig, p botAIPlan) *time.Time {
	if !botAIShouldFollowUp(p) {
		return nil
	}
	next := botAINextFollowup(now, cfg)
	if next == nil {
		return nil
	}
	if p.followup == "allow" || p.followup == "second" {
		// An explicit request is a reminder for tomorrow, in local time.
		tomorrow := now.In(next.Location()).AddDate(0, 0, 1)
		day := time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), cfg.FollowupStart, 0, 0, 0, next.Location())
		if next.Before(day) {
			next = &day
		}
	}
	if next.After(now.Add(botAIFollowupWindow)) {
		return nil
	}
	return next
}

// Times are local to the configured location, including daylight-saving days.
func botAINextFollowup(now time.Time, cfg *botAIConfig) *time.Time {
	if cfg.FollowupMinutes <= 0 || cfg.FollowupMessage == "" || cfg.FollowupStart >= cfg.FollowupEnd {
		return nil
	}
	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		return nil
	}
	next := now.Add(time.Duration(cfg.FollowupMinutes) * time.Minute).In(loc)
	if next.Hour() < cfg.FollowupStart || next.Hour() >= cfg.FollowupEnd {
		day := next.Day()
		if next.Hour() >= cfg.FollowupEnd {
			day++
		}
		next = time.Date(next.Year(), next.Month(), day, cfg.FollowupStart, 0, 0, 0, loc)
		// Some local hours may not exist on a clock-change day.
		if next.Hour() < cfg.FollowupStart {
			next = next.Add(time.Hour)
		}
	}
	if next.Hour() < cfg.FollowupStart || next.Hour() >= cfg.FollowupEnd || !next.After(now) {
		return nil
	}
	return &next
}

type botAIFollowup struct {
	in       botAIInbound
	configAt time.Time
	key      string
	due      time.Time
	second   bool
}

func (s *Server) claimBotAIFollowups(ctx context.Context) ([]botAIFollowup, error) {
	// Clear before dispatch. An ambiguous provider result must never trigger
	// a duplicate; every delivery additionally has a stable operation ID.
	rows, err := s.repos.DB().Query(ctx, `
		WITH due AS (
		 SELECT account_id,id,followup_at FROM bot_ai_sessions
		 WHERE NOT paused AND followup_at<=NOW()
		 ORDER BY followup_at,id LIMIT 16 FOR UPDATE SKIP LOCKED
		)
		UPDATE bot_ai_sessions s SET followup_at=NULL
		FROM due WHERE s.account_id=due.account_id AND s.id=due.id
		RETURNING s.account_id,s.bot_id,s.device_id,s.chat_id,s.contact_id,s.last_message_id,
		    s.last_message_at,s.config_at,COALESCE(s.memory->>'catalog',''),due.followup_at,
		    COALESCE((s.memory->>'second_reminder')::boolean,false)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var due []botAIFollowup
	for rows.Next() {
		var job botAIFollowup
		in := &job.in
		if err := rows.Scan(&in.AccountID, &in.BotID, &in.DeviceID, &in.ChatID, &in.ContactID, &in.MessageID,
			&in.Timestamp, &job.configAt, &job.key, &job.due, &job.second); err != nil {
			return nil, err
		}
		in.ID = uuid.NewSHA1(in.MessageID, []byte("bot-ai-followup:"+in.BotID.String()+":"+job.due.UTC().Format(time.RFC3339Nano)))
		due = append(due, job)
	}
	return due, rows.Err()
}

func (s *Server) processBotAIFollowups(ctx context.Context) {
	jobs, err := s.claimBotAIFollowups(ctx)
	if err != nil && ctx.Err() == nil {
		log.Print("[bots] no se pudo consultar el seguimiento programado")
		return
	}
	for _, job := range jobs {
		if ctx.Err() != nil {
			return
		}
		work, cancel := context.WithTimeout(ctx, 45*time.Second)
		err := s.dispatchBotAIFollowup(work, job, s.sendBotAIText)
		cancel()
		if err != nil {
			log.Print("[bots] no se pudo procesar un seguimiento")
		}
	}
}

// The contact might have been registered manually, declined in a second
// channel or left the roster while the reminder was waiting.
func (s *Server) botAIInterestOpen(ctx context.Context, in botAIInbound) (bool, error) {
	var open bool
	err := s.repos.DB().QueryRow(ctx, `SELECT EXISTS(
		SELECT FROM bot_ai_sessions s
		WHERE s.account_id=$1 AND s.bot_id=$2 AND s.device_id=$3 AND s.chat_id=$4
		  AND s.contact_id=$5 AND s.last_message_id=$6 AND NOT s.paused
		  AND s.last_message_at>NOW()-INTERVAL '72 hours'
		  AND NOT EXISTS(
		    SELECT FROM bot_ai_inbox i JOIN bot_ai_inbox newer ON newer.account_id=i.account_id
		      AND newer.contact_id=i.contact_id AND newer.seq>i.seq
		    WHERE i.account_id=s.account_id AND i.contact_id=s.contact_id AND i.message_id=s.last_message_id
		  )
		  AND NOT EXISTS(
		    SELECT FROM bot_ai_events l
		    LEFT JOIN event_bot_interests i ON i.account_id=l.account_id AND i.event_id=l.event_id AND i.contact_id=s.contact_id
		    LEFT JOIN event_participants p ON p.event_id=l.event_id AND p.contact_id=s.contact_id
		    WHERE l.account_id=s.account_id AND l.bot_id=s.bot_id
		      AND (i.status IN ('confirmed','declined') OR p.status IN ('confirmed','declined','attended','no_show')
		           OR p.membership_state='inactive')
		      AND ((s.memory->>'followup_event')::uuid=l.event_id
		           OR (NOT (s.memory ? 'followup_event') AND GREATEST(i.updated_at,p.updated_at)>=s.last_message_at))
		  )
	)`, in.AccountID, in.BotID, in.DeviceID, in.ChatID, in.ContactID, in.MessageID).Scan(&open)
	return open, err
}

func (s *Server) dispatchBotAIFollowup(ctx context.Context, job botAIFollowup, dispatch botAIDispatch) error {
	in := job.in
	defer s.refreshBotAIInterests(ctx, in)
	cfg, err := s.getBotAIConfig(ctx, in.AccountID, in.BotID)
	if err != nil {
		return err
	}
	if !cfg.Enabled || !cfg.hasDevice(in.DeviceID) || !cfg.UpdatedAt.Equal(job.configAt) ||
		cfg.FollowupMinutes <= 0 || cfg.FollowupMessage == "" || time.Since(job.due) > time.Hour || time.Since(in.Timestamp) >= botAIFollowupWindow {
		return nil
	}
	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		return err
	}
	hour := time.Now().In(loc).Hour()
	if hour < cfg.FollowupStart || hour >= cfg.FollowupEnd {
		return nil
	}
	ready, err := s.botAIProviderReady(ctx, in.AccountID)
	if err != nil || !ready {
		return err
	}
	cards, err := s.repos.Event.ListEventBotCatalog(ctx, in.AccountID, in.BotID)
	if err != nil {
		return err
	}
	if botAICatalogKey(cards) != job.key || !s.currentBotAIInbound(ctx, in) {
		return nil
	}
	if open, err := s.botAIInterestOpen(ctx, in); err != nil || !open {
		return err
	}
	// Serialize the rolling quota across all bots and lines in this account.
	// Claiming also retires any unanswered yes/no prompt. A reply to this
	// reminder must never confirm an older registration or data change.
	var first bool
	err = s.repos.DB().QueryRow(ctx, `
		WITH active AS (
		  UPDATE bot_ai_sessions s SET last_followup_at=now(),memory=memory-'pending'-'change',updated_at=clock_timestamp()
		  WHERE s.account_id=$1 AND s.bot_id=$2 AND s.device_id=$3 AND s.chat_id=$4
		   AND s.contact_id=$5 AND s.last_message_id=$6 AND NOT s.paused
		   AND s.config_at=$7 AND s.last_message_at>now()-interval '72 hours'
		  RETURNING s.account_id,s.contact_id
		)
		INSERT INTO bot_ai_contact_followups AS f(account_id,contact_id,latest_at)
		SELECT account_id,contact_id,now() FROM active
		ON CONFLICT(account_id,contact_id) DO UPDATE SET previous_at=f.latest_at, latest_at=EXCLUDED.latest_at
		WHERE f.latest_at<=now()-interval '72 hours'
		 OR ($8::boolean AND (f.previous_at IS NULL OR f.previous_at<=now()-interval '72 hours'))
		RETURNING previous_at IS NULL OR previous_at<=now()-interval '72 hours'`, in.AccountID, in.BotID, in.DeviceID, in.ChatID, in.ContactID, in.MessageID, job.configAt, job.second).Scan(&first)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := dispatch(ctx, in, cfg.FollowupMessage); err != nil {
		if errors.Is(err, repository.ErrChatBindingChanged) {
			return nil
		}
		return s.pauseBotAI(ctx, in, "delivery")
	}
	if job.second && first {
		next := botAIReminder(time.Now(), cfg, botAIPlan{Action: "answer", followup: "allow"})
		if next != nil && next.Before(in.Timestamp.Add(botAIFollowupWindow)) {
			_, err = s.repos.DB().Exec(ctx, `UPDATE bot_ai_sessions s SET followup_at=$7,updated_at=clock_timestamp()
			 WHERE s.account_id=$1 AND s.bot_id=$2 AND s.device_id=$3 AND s.chat_id=$4
			 AND s.contact_id=$5 AND s.last_message_id=$6 AND NOT s.paused AND s.config_at=$8
			 AND EXISTS(SELECT FROM bot_ai_configs b WHERE b.account_id=s.account_id AND b.id=s.bot_id AND b.enabled AND b.updated_at=s.config_at)
			 AND NOT EXISTS(SELECT FROM bot_ai_inbox i JOIN bot_ai_inbox newer ON newer.account_id=i.account_id AND newer.contact_id=i.contact_id AND newer.seq>i.seq
			   WHERE i.account_id=s.account_id AND i.contact_id=s.contact_id AND i.message_id=s.last_message_id)`,
				in.AccountID, in.BotID, in.DeviceID, in.ChatID, in.ContactID, in.MessageID, next, job.configAt)
			return err
		}
	}
	return nil
}

func botAIShouldFollowUp(p botAIPlan) bool {
	if p.followup == "stop" {
		return false
	}
	switch p.Action {
	case "registering", "confirm":
		return p.card != nil
	case "answer", "interested", "evaluating":
		return p.followup == "allow" || p.followup == "second"
	}
	return false
}
