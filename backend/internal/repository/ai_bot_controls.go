package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var ErrAIBotLoop = errors.New("El bot detectó una conversación repetitiva y la derivó al equipo.")
var ErrAIBotControl = errors.New("La conversación ha cambiado. Actualiza la lista antes de continuar.")
var ErrAIBotSending = errors.New("El asistente ya está respondiendo. Revisa la conversación antes de enviar otro mensaje.")

// Match the same verified private phone on QR and Cloud without copying
// contact data into control rows. Only the active publication may resume it.
const aiBotPeerSQL = `sha256(convert_to(p.account_id::text||':'||p.line_phone||':'||c.jid,'UTF8'))`

func (r *BotRepository) NoteAIManual(ctx context.Context, account, device, chat uuid.UUID) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Use the same lock as BeginAISend. A separate statement after the lock
	// observes the winner's commit, even when both replies started together.
	var locked uuid.UUID
	err = tx.QueryRow(ctx, `SELECT account_id FROM ai_bot_credentials WHERE account_id=$1 FOR UPDATE`, account).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // A never-configured account cannot have an automatic send.
	}
	if err != nil {
		return err
	}
	var sending bool
	err = tx.QueryRow(ctx, `SELECT EXISTS (
	    SELECT FROM chats peer
	    JOIN devices sibling ON sibling.account_id=peer.account_id AND sibling.id=peer.device_id
	    JOIN ai_bot_runs r ON r.account_id=peer.account_id AND r.chat_id=peer.id AND r.state='sending'
	    WHERE peer.account_id=c.account_id AND peer.jid=c.jid
	      AND sibling.provider IN ('whatsapp_web','whatsapp_cloud_api')
	      AND (sibling.id=d.id OR regexp_replace(sibling.phone,'[^0-9]','','g')=regexp_replace(d.phone,'[^0-9]','','g'))
	) FROM devices d JOIN chats c ON c.account_id=d.account_id AND c.device_id=d.id
	WHERE d.account_id=$1 AND d.id=$2 AND d.provider IN ('whatsapp_web','whatsapp_cloud_api') AND c.id=$3`,
		account, device, chat).Scan(&sending)
	if err != nil {
		return err
	}
	if sending {
		return ErrAIBotSending
	}
	_, err = tx.Exec(ctx, `INSERT INTO ai_bot_chat_controls(account_id,peer_digest,manual_at)
        SELECT p.account_id,`+aiBotPeerSQL+`,clock_timestamp()
        FROM ai_bot_publications p JOIN devices d ON d.account_id=p.account_id
          AND d.id=$2 AND d.provider IN ('whatsapp_web','whatsapp_cloud_api') AND regexp_replace(d.phone,'[^0-9]','','g')=p.line_phone
        JOIN chats c ON c.account_id=d.account_id AND c.device_id=d.id AND c.id=$3
        WHERE p.account_id=$1 AND p.active AND c.jid ~ '^[1-9][0-9]{6,14}@s[.]whatsapp[.]net$'
          AND (p.audience='all' OR split_part(c.jid,'@',1)=ANY(p.pilot_phones))
        ON CONFLICT(account_id,peer_digest) DO UPDATE SET manual_at=clock_timestamp(),
          updated_at=clock_timestamp(),revision=ai_bot_chat_controls.revision+1`, account, device, chat)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

const aiBotPeerLineSQL = `sibling.provider IN ('whatsapp_web','whatsapp_cloud_api')
          AND regexp_replace(sibling.phone,'[^0-9]','','g')=p.line_phone`

// Both the operator view and the two send checks evaluate this same gate.
// Scope old human activity across providers, but grant a resume exception
// only to the unchanged publication, contact, chat and channel binding.
const aiBotControlScopeSQL = ` CROSS JOIN LATERAL (
        SELECT array_agg(peer.id) AS ids FROM chats peer
        JOIN devices sibling ON sibling.account_id=peer.account_id AND sibling.id=peer.device_id
        WHERE peer.account_id=c.account_id AND peer.jid=c.jid
          AND ` + aiBotPeerLineSQL + `
    ) pair ` + aiBotControlChecksSQL

const aiBotControlChecksSQL = `
    LEFT JOIN ai_agent_exclusions agent_exclusion ON agent_exclusion.account_id=p.account_id
        AND agent_exclusion.bot_id=p.bot_id AND agent_exclusion.phone=split_part(c.jid,'@',1)
    LEFT JOIN ai_bot_chat_controls h ON h.account_id=p.account_id AND h.peer_digest=` + aiBotPeerSQL + `
    CROSS JOIN LATERAL (
        SELECT CASE WHEN h.publication_id=p.id AND h.chat_id=c.id AND h.contact_id=c.contact_id
            AND h.binding_revision=c.binding_revision THEN h.resumed_at END AS resumed_at
    ) ctl
    CROSS JOIN LATERAL (
        SELECT max(stop.created_at) FILTER (WHERE stop.state='handoff' AND NOT stop.hard_stop) AS handoff,
            max(stop.created_at) FILTER (WHERE stop.hard_stop OR stop.state='uncertain') AS restricted
        FROM ai_bot_runs stop WHERE stop.account_id=c.account_id AND stop.chat_id=ANY(pair.ids)
          AND stop.created_at>=now()-interval '24 hours' AND stop.state IN ('handoff','uncertain')
    ) stopped
    CROSS JOIN LATERAL (
        SELECT max(attempt.updated_at) AS inflight FROM chat_send_operations attempt
        WHERE attempt.account_id=c.account_id AND attempt.provider_chat_id IS NOT NULL
          AND attempt.provider_chat_id=ANY(pair.ids) AND attempt.state IN ('sending','uncertain')
          AND attempt.updated_at>=now()-interval '24 hours'
    ) pending
    CROSS JOIN LATERAL (
        SELECT max(greatest(human.timestamp,human.created_at)) AS last_action
        FROM messages human WHERE human.account_id=c.account_id AND human.chat_id=ANY(pair.ids)
          AND human.timestamp>=now()-interval '24 hours' AND human.is_from_me
          AND (human.chat_id=c.id OR human.sender->>'user_id' IS NOT NULL OR human.sender->>'origin' IN ('manual','quick_reply')
            OR (human.sender->>'origin'='whatsapp_external' AND NOT EXISTS (
                SELECT FROM messages sent WHERE sent.account_id=human.account_id AND sent.chat_id=ANY(pair.ids)
                  AND sent.is_from_me AND sent.sender->>'origin'='ai_bot'
                  AND sent.timestamp BETWEEN human.timestamp-interval '15 seconds' AND human.timestamp+interval '15 seconds'
                  AND (sent.message_id=human.message_id OR sent.body=human.body))))
          AND coalesce(human.sender->>'origin','') NOT IN ('ai_bot','history')
    ) staff
    CROSS JOIN LATERAL (
        SELECT CASE
          WHEN agent_exclusion.blocked THEN 'excluded'
          WHEN stopped.restricted IS NOT NULL THEN 'protected'
          WHEN pending.inflight IS NOT NULL OR h.manual_at>now()-interval '30 seconds' THEN 'pending'
          WHEN h.paused THEN 'paused'
          WHEN greatest(staff.last_action,h.manual_at)>=greatest(now()-interval '24 hours',ctl.resumed_at) THEN 'human'
          WHEN stopped.handoff>=greatest(now()-interval '24 hours',ctl.resumed_at) THEN 'handoff'
          ELSE 'automatic' END AS mode
    ) gate
`
