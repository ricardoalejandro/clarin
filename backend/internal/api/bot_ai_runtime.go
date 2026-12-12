package api

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/ws"
)

// The inbox serializes turns per chat. Claiming a turn cancels its predecessor's
// reminder immediately. No database lock is held over an AI or WhatsApp call.
func (s *Server) beginBotAITurn(ctx context.Context, in botAIInbound, cfg *botAIConfig) (botAIMemory, error) {
	var memory botAIMemory
	// A reply on another managed number, even one already in human
	// attention, cancels older reminders for this contact.
	tag, err := s.repos.DB().Exec(ctx, `UPDATE bot_ai_sessions s SET followup_at=NULL,updated_at=clock_timestamp()
		WHERE s.account_id=$1 AND s.contact_id=$2 AND s.followup_at IS NOT NULL AND EXISTS (
			SELECT FROM bot_ai_inbox i JOIN bot_ai_inbox older ON older.account_id=i.account_id
			 AND older.contact_id=i.contact_id AND older.message_id=s.last_message_id AND older.seq<=i.seq
			WHERE i.account_id=$1 AND i.contact_id=$2 AND i.message_id=$3
		)`, in.AccountID, in.ContactID, in.MessageID)
	if err != nil {
		return memory, err
	}
	if tag.RowsAffected() > 0 || in.Human {
		defer s.refreshBotAIInterests(ctx, in)
	}
	err = s.repos.DB().QueryRow(ctx, `
		INSERT INTO bot_ai_sessions AS t
		  (account_id,bot_id,device_id,chat_id,contact_id,last_message_id,last_message_at,config_at,paused,reason)
		SELECT c.account_id,b.id,c.device_id,c.id,ct.id,$6,$7,b.updated_at,$9::boolean,
		       CASE WHEN $9::boolean THEN 'human' ELSE '' END
		FROM chats c JOIN contacts ct ON ct.account_id=c.account_id AND ct.id=c.contact_id
		JOIN bot_ai_lines l ON l.account_id=c.account_id AND l.device_id=c.device_id
		JOIN bot_ai_configs b ON b.account_id=l.account_id AND b.id=l.bot_id
		WHERE c.account_id=$1 AND b.id=$2 AND c.device_id=$3 AND c.id=$4 AND ct.id=$5
		  AND b.enabled AND b.updated_at=$8 AND NOT ct.is_group AND c.jid NOT LIKE '%@g.us'
		  AND NOT ct.do_not_contact
		ON CONFLICT(account_id,bot_id,device_id,chat_id,contact_id) DO UPDATE SET
		    paused=EXCLUDED.paused, reason=EXCLUDED.reason, followup_at=NULL,
		    memory=CASE WHEN NOT EXCLUDED.paused AND t.config_at=EXCLUDED.config_at
		                       AND t.last_message_at>NOW()-INTERVAL '30 days'
		                THEN t.memory ELSE '{}'::jsonb END,
		    last_message_id=EXCLUDED.last_message_id, last_message_at=EXCLUDED.last_message_at,
		    config_at=EXCLUDED.config_at, updated_at=clock_timestamp()
		WHERE NOT t.paused
		RETURNING memory`, in.AccountID, in.BotID, in.DeviceID, in.ChatID, in.ContactID, in.MessageID, in.Timestamp, cfg.UpdatedAt, in.Human).Scan(&memory)
	return memory, err
}

// Persist message references only. Never recreate a private, disappeared,
// revoked or edited message from a second copy of its body.
func (s *Server) botAIHistory(ctx context.Context, in botAIInbound, ids []uuid.UUID) ([]BotAIMessage, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := s.repos.DB().Query(ctx, `
		SELECT m.body,a.body FROM bot_ai_inbox i
		JOIN bot_ai_deliveries d ON d.account_id=i.account_id AND d.source_id=i.message_id
		     AND d.device_id=i.device_id AND d.state='sent' AND d.operation_id=i.id
		JOIN messages m ON m.account_id=i.account_id AND m.id=i.message_id AND m.chat_id=i.chat_id AND m.device_id=i.device_id
		JOIN messages a ON a.account_id=i.account_id AND a.message_id=d.provider_id AND a.chat_id=i.chat_id AND a.device_id=i.device_id
		JOIN chats c ON c.account_id=i.account_id AND c.id=i.chat_id AND c.contact_id=i.contact_id
		     AND c.device_id=i.device_id AND c.binding_revision=i.binding_revision
		WHERE i.account_id=$1 AND i.bot_id=$2 AND i.chat_id=$3 AND i.device_id=$4 AND i.contact_id=$5
		  AND i.message_id=ANY($6::uuid[]) AND NOT i.human AND NOT m.is_from_me AND a.is_from_me
		  AND i.created_at>NOW()-INTERVAL '30 days' AND m.body<>'' AND a.body<>''
		  AND NOT COALESCE(m.is_edited,false) AND NOT COALESCE(a.is_edited,false)
		  AND NOT mcp_chat_message_hidden(m.account_id,m.id,m.is_revoked,m.is_view_once,m.mcp_hide_after)
		  AND NOT mcp_chat_message_hidden(a.account_id,a.id,a.is_revoked,a.is_view_once,a.mcp_hide_after)
		ORDER BY i.seq`, in.AccountID, in.BotID, in.ChatID, in.DeviceID, in.ContactID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var history []BotAIMessage
	for rows.Next() {
		var message, reply string
		if err := rows.Scan(&message, &reply); err != nil {
			return nil, err
		}
		history = botAIAppend(history, "user", message)
		history = botAIAppend(history, "assistant", reply)
	}
	return history, rows.Err()
}

func (s *Server) pauseBotAI(ctx context.Context, in botAIInbound, reason string) error {
	defer s.refreshBotAIInterests(ctx, in)
	_, err := s.repos.DB().Exec(ctx, `UPDATE bot_ai_sessions SET paused=true,reason=$7,
		memory='{}'::jsonb,followup_at=NULL,updated_at=clock_timestamp()
		WHERE account_id=$1 AND bot_id=$2 AND device_id=$3 AND chat_id=$4 AND contact_id=$5
		AND last_message_id=$6 AND NOT paused`, in.AccountID, in.BotID, in.DeviceID, in.ChatID, in.ContactID, in.MessageID, reason)
	return err
}

func (s *Server) stopBotAIContact(ctx context.Context, in botAIInbound) error {
	defer s.refreshBotAIInterests(ctx, in)
	// Revalidate the same direct identity even when the chat is paused.
	// In particular, a contact re-link cannot redirect an old opt-out.
	var eligible bool
	err := s.repos.DB().QueryRow(ctx, `SELECT EXISTS(
		SELECT FROM bot_ai_inbox i
		JOIN chats c ON c.account_id=i.account_id AND c.id=i.chat_id AND c.contact_id=i.contact_id
		 AND c.device_id=i.device_id AND c.binding_revision=i.binding_revision AND c.canonical_chat_id IS NULL
		JOIN contacts ct ON ct.account_id=i.account_id AND ct.id=i.contact_id AND NOT ct.is_group
		JOIN messages m ON m.account_id=i.account_id AND m.id=i.message_id AND m.chat_id=i.chat_id
		 AND m.device_id=i.device_id AND NOT COALESCE(m.is_edited,false)
		 AND NOT mcp_chat_message_hidden(m.account_id,m.id,m.is_revoked,m.is_view_once,m.mcp_hide_after)
		WHERE i.account_id=$1 AND i.bot_id=$2 AND i.device_id=$3 AND i.chat_id=$4
		AND i.contact_id=$5 AND i.message_id=$6 AND NOT i.human AND NOT m.is_from_me
	)`, in.AccountID, in.BotID, in.DeviceID, in.ChatID, in.ContactID, in.MessageID).Scan(&eligible)
	if err != nil || !eligible {
		return err
	}
	if err := s.repos.Contact.SetDoNotContact(ctx, in.AccountID, in.ContactID, true, "Solicitud expresa de no recibir más mensajes por WhatsApp", nil); err != nil {
		return err
	}
	s.invalidateContactsCache(in.AccountID)
	s.invalidateLeadsCache(in.AccountID)
	s.invalidateEventsCache(in.AccountID)
	s.invalidateLeadDetailsForContacts(ctx, in.AccountID, []uuid.UUID{in.ContactID})
	if s.hub != nil {
		s.hub.BroadcastToAccountWithPermission(in.AccountID, domain.PermContacts, ws.EventContactUpdate, map[string]any{"action": "do_not_contact_changed", "contact_id": in.ContactID})
	}
	_, err = s.repos.DB().Exec(ctx, `UPDATE bot_ai_sessions SET paused=true,reason='opt_out',
		memory='{}'::jsonb,followup_at=NULL,updated_at=clock_timestamp()
		WHERE account_id=$1 AND contact_id=$2`, in.AccountID, in.ContactID)
	return err
}

func (s *Server) applyBotAIPlan(ctx context.Context, in botAIInbound, p botAIPlan) botAIPlan {
	status := p.Action
	switch p.Action {
	case "confirm", "confirm_profile":
		if p.card == nil || (p.Action == "confirm_profile" && !p.registering) {
			return p
		}
		status = "registering"
	case "interested", "evaluating", "confirmed", "declined", "registering":
	default:
		return p
	}
	if p.card == nil {
		return botAIUnavailable()
	}
	if status == "confirmed" && p.card.ScheduleMode == "legacy" && len(p.card.Sessions) == 1 {
		// The legacy date lives on the event, outside the public profile's
		// revision. Its generated slot ID changes with the start instant.
		p.sessionID = &p.card.Sessions[0].ID
	}
	a := domain.EventBotAction{
		AccountID: in.AccountID, BotID: in.BotID, ChatID: in.ChatID, ContactID: in.ContactID, MessageID: in.MessageID,
		EventID: p.card.EventID, Status: status, SessionID: p.sessionID, ExplicitConfirmation: status == "confirmed", ExpectedRevision: p.card.Revision, Summary: p.Summary,
	}
	receipt, err := s.repos.Event.ApplyEventBotAction(ctx, a)
	if err != nil || receipt == nil || (status == "confirmed" && (receipt.Status != "confirmed" || receipt.ParticipantID == nil)) {
		switch {
		case errors.Is(err, repository.ErrEventBotFull):
			return botAIPlan{Action: "answer", Reply: "Ese turno ya se llenó. ¿Quieres consultar otras fechas?"}
		case errors.Is(err, repository.ErrEventBotUnavailable), errors.Is(err, repository.ErrEventBotSession), errors.Is(err, repository.ErrEventBotConflict):
			return botAIUnavailable()
		default:
			return botAIPlan{Action: "registration", Reply: "El equipo necesita revisar tu solicitud. Te dejo en contacto con una persona."}
		}
	}
	if receipt.Changed {
		s.invalidateEventsCache(in.AccountID)
		if s.hub != nil {
			s.hub.BroadcastToAccountWithPermission(in.AccountID, domain.PermEvents, "event_update", map[string]any{"action": "bot_interest", "event_id": a.EventID})
			if receipt.ParticipantID != nil {
				s.hub.BroadcastToAccountWithPermission(in.AccountID, domain.PermEvents, ws.EventEventParticipantUpdate, map[string]any{"action": "updated", "event_id": a.EventID, "participant_id": *receipt.ParticipantID})
			}
		}
	}
	if status != "confirmed" && receipt.Status == "confirmed" {
		// Never downgrade or automatically rebook an existing registration.
		return botAIPlan{Action: "answer", Reply: "Ya tienes una inscripción confirmada en «" + p.card.Name + "». ¿Quieres hablar con el equipo para revisarla?"}
	}
	return p
}

type botAIDispatch func(context.Context, botAIInbound, string) error

func (s *Server) processBotAIInbound(ctx context.Context, in botAIInbound) error {
	return s.runBotAITurn(ctx, in, s.sendBotAIText)
}

func (s *Server) runBotAITurn(ctx context.Context, in botAIInbound, dispatch botAIDispatch) error {
	cfg, err := s.getActiveBotAIConfig(ctx, in.AccountID, in.DeviceID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && cfg.ID != in.BotID) {
		return nil
	}
	if err != nil {
		return err
	}
	stop := !in.Human && botAIExplicitStop(in.Body)
	for _, prev := range in.Previous {
		stop = stop || (!in.Human && botAIExplicitStop(prev))
	}
	memory, err := s.beginBotAITurn(ctx, in, cfg)
	if errors.Is(err, pgx.ErrNoRows) {
		if stop {
			// A paused chat may still request a global opt-out.
			return s.stopBotAIContact(ctx, in)
		}
		return nil
	}
	if err != nil || in.Human {
		return err
	}
	if stop {
		return s.stopBotAIContact(ctx, in)
	}
	if !s.currentBotAIInbound(ctx, in) {
		return nil
	}
	// Group the burst as a single, bounded message for extraction. Consent,
	// however, must be an unambiguous reply on its own.
	body := strings.Join(append(in.Previous, in.Body), "\n")
	if strings.TrimSpace(in.Body) == "" || len([]rune(body)) > 4096 {
		return s.pauseBotAI(ctx, in, "review")
	}
	cards, err := s.repos.Event.ListEventBotCatalog(ctx, in.AccountID, in.BotID)
	if err != nil {
		return err
	}
	key := botAICatalogKey(cards)
	if memory.Catalog != key {
		// Never feed the provider data from a now-private event. A pending
		// yes must not get reassigned to some other event after a change.
		if (memory.Pending != nil || memory.Change != nil) && botAIExplicitYes(in.Body) {
			return s.replyBotAI(ctx, in, cfg, botAIMemory{Catalog: key}, botAIUnavailable(), dispatch)
		}
		memory = botAIMemory{Catalog: key}
	}
	memory.Messages, err = s.botAIHistory(ctx, in, memory.Sources)
	if err != nil {
		return err
	}
	if len(memory.Messages) != 2*len(memory.Sources) {
		memory = botAIMemory{Catalog: key}
	}
	if len(in.Previous) > 0 {
		memory.Pending = nil
		memory.Change = nil
	}
	if (memory.Pending != nil || memory.Change != nil) && botAIExplicitYes(in.Body) && len(memory.Sources) > 0 {
		// Require the reply to post-date the actual question. An old quote
		// (or an earlier yes delivered late) is not consent for this turn.
		var matches bool
		err = s.repos.DB().QueryRow(ctx, `SELECT EXISTS (
		    SELECT FROM messages m JOIN bot_ai_deliveries d ON d.account_id=m.account_id AND d.device_id=m.device_id
		    JOIN bot_ai_inbox i ON i.account_id=d.account_id AND i.id=d.operation_id AND i.message_id=d.source_id
		    JOIN messages a ON a.account_id=d.account_id AND a.device_id=d.device_id
		        AND a.message_id=d.provider_id AND a.chat_id=m.chat_id AND a.is_from_me
		    WHERE m.account_id=$1 AND m.device_id=$2 AND m.chat_id=$3 AND m.id=$4
		      AND d.source_id=$5 AND d.state='sent' AND a.created_at<m.created_at
		      AND m.timestamp>=date_trunc('second',a.timestamp)
		      AND (COALESCE(m.quoted_message_id,'')='' OR m.quoted_message_id=d.provider_id)
		)`, in.AccountID, in.DeviceID, in.ChatID, in.MessageID, memory.Sources[len(memory.Sources)-1]).Scan(&matches)
		if err != nil {
			return err
		}
		if !matches {
			return s.replyBotAI(ctx, in, cfg, botAIMemory{Catalog: key}, botAIUnavailable(), dispatch)
		}
	}
	memory.ContactID = in.ContactID
	plan, err := s.planBotAITurn(ctx, cfg, cards, memory, body)
	if err != nil {
		return s.pauseBotAI(ctx, in, "provider")
	}
	// Re-check all grants and visibility after model latency. Changes to a
	// different event can invalidate an answer listing the whole catalog.
	fresh, err := s.repos.Event.ListEventBotCatalog(ctx, in.AccountID, in.BotID)
	if err != nil {
		return err
	}
	if !s.currentBotAIInbound(ctx, in) {
		return nil
	}
	if key != botAICatalogKey(fresh) {
		plan = botAIUnavailable()
		memory = botAIMemory{Catalog: botAICatalogKey(fresh)}
	} else {
		plan = s.applyBotAIProfile(ctx, in, memory, plan)
		plan = s.applyBotAIPlan(ctx, in, plan)
	}
	return s.replyBotAI(ctx, in, cfg, memory, plan, dispatch)
}

func (s *Server) replyBotAI(ctx context.Context, in botAIInbound, cfg *botAIConfig, memory botAIMemory, p botAIPlan, dispatch botAIDispatch) error {
	if p.Reply != "" {
		if err := dispatch(ctx, in, p.Reply); err != nil {
			if errors.Is(err, repository.ErrChatBindingChanged) && !s.currentBotAIInbound(ctx, in) {
				return nil
			}
			return s.pauseBotAI(ctx, in, "delivery")
		}
	}
	switch p.Action {
	case "handoff", "review", "registration":
		return s.pauseBotAI(ctx, in, p.Action)
	}
	now := time.Now()
	if p.Reply != "" {
		memory.Sources = append(memory.Sources, in.MessageID)
	}
	// Profile data already lives in the CRM. Avoid retransmitting raw data
	// with every subsequent turn just to remember a completed field.
	if p.contact != (BotAIContactData{}) && p.Reply != "" {
		memory.ProfileSources = append(memory.ProfileSources, in.MessageID)
	}
	if p.Summary != "" {
		memory.Summary = p.Summary
	}
	if len(memory.Sources) > botAIHistoryLimit/2 {
		memory.Sources = memory.Sources[len(memory.Sources)-botAIHistoryLimit/2:]
	}
	if len(memory.ProfileSources) > botAIHistoryLimit/2 {
		memory.ProfileSources = memory.ProfileSources[len(memory.ProfileSources)-botAIHistoryLimit/2:]
	}
	memory.Pending = nil
	memory.Change = p.change
	if p.Action == "registering" || p.Action == "confirm" || p.Action == "confirm_profile" && p.registering {
		memory.Registration = &botAIConfirmation{EventID: p.card.EventID, SessionID: p.sessionID, ExpiresAt: now.Add(botAIFollowupWindow)}
	} else if p.Action != "answer" || (p.card != nil && memory.Registration != nil && p.card.EventID != memory.Registration.EventID) {
		memory.Registration = nil
	}
	if p.Action == "confirm" {
		memory.Pending = &botAIConfirmation{EventID: p.card.EventID, SessionID: p.sessionID, ExpiresAt: now.Add(botAIConfirmTTL)}
	}
	next := botAIReminder(in.Timestamp, cfg, p)
	memory.FollowupEvent = nil
	memory.SecondReminder = next != nil && p.followup == "second"
	if next != nil && p.card != nil {
		memory.FollowupEvent = &p.card.EventID
	}
	_, err := s.repos.DB().Exec(ctx, `UPDATE bot_ai_sessions s SET memory=$7,
		followup_at=CASE WHEN $8::timestamptz IS NOT NULL AND NOT EXISTS (
		 SELECT FROM bot_ai_contact_followups f WHERE f.account_id=s.account_id AND f.contact_id=s.contact_id
		 AND (f.previous_at>NOW()-INTERVAL '72 hours' OR (NOT $10::boolean AND f.latest_at>NOW()-INTERVAL '72 hours'))
		) AND NOT EXISTS(
		 SELECT FROM bot_ai_inbox i JOIN bot_ai_inbox newer ON newer.account_id=i.account_id AND newer.contact_id=i.contact_id AND newer.seq>i.seq
		 WHERE i.account_id=s.account_id AND i.contact_id=s.contact_id AND i.message_id=s.last_message_id
		) THEN $8::timestamptz END,
		updated_at=clock_timestamp()
		WHERE account_id=$1 AND bot_id=$2 AND device_id=$3 AND chat_id=$4 AND contact_id=$5
		AND last_message_id=$6 AND NOT paused AND config_at=$9 AND EXISTS(
		  SELECT FROM bot_ai_configs b WHERE b.account_id=s.account_id AND b.id=s.bot_id
		  AND b.enabled AND b.updated_at=s.config_at AND EXISTS (SELECT FROM bot_ai_lines l WHERE l.account_id=b.account_id AND l.bot_id=b.id AND l.device_id=s.device_id)
		)`, in.AccountID, in.BotID, in.DeviceID, in.ChatID, in.ContactID, in.MessageID, memory, next, cfg.UpdatedAt, memory.SecondReminder)
	if err == nil && next != nil {
		s.refreshBotAIInterests(ctx, in)
	}
	if err == nil && p.Reply != "" {
		return s.acknowledgeBotAIReply(ctx, in)
	}
	return err
}

func (s *Server) refreshBotAIInterests(ctx context.Context, in botAIInbound) {
	if s.hub == nil {
		return
	}
	rows, err := s.repos.DB().Query(ctx, `SELECT event_id FROM event_bot_interests WHERE account_id=$1 AND contact_id=$2`, in.AccountID, in.ContactID)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		if rows.Scan(&id) == nil {
			s.hub.BroadcastToAccountWithPermission(in.AccountID, domain.PermEvents, "event_update", map[string]any{"action": "bot_interest", "event_id": id})
		}
	}
}
