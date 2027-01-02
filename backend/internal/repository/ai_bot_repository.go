package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/naperu/clarin/internal/domain"
)

var (
	ErrAIBotDenied      = errors.New("Solo los administradores activos de esta cuenta pueden gestionar asistentes.")
	ErrAIBotConflict    = errors.New("Cambió el asistente, la línea o la clave. Actualiza los datos antes de continuar.")
	ErrAIBotLine        = errors.New("La línea no está disponible o ya tiene otro asistente activo.")
	ErrAIBotTest        = errors.New("Guarda un perfil completo y prueba esta versión con la clave actual.")
	ErrAIBotLimit       = errors.New("Se alcanzó el límite de consultas de Clarín.")
	ErrAIPrivateDaily   = fmt.Errorf("%w El cupo diario se renueva a las 00:00 UTC. Esta consulta no se envió a OpenAI.", ErrAIBotLimit)
	ErrAIPrivateRate    = fmt.Errorf("%w Espera un minuto y vuelve a probar. Esta consulta no se envió a OpenAI.", ErrAIBotLimit)
	ErrAILimitsConflict = errors.New("Los límites o la publicación cambiaron. Actualiza los datos antes de guardar.")
	ErrAILimitsInvalid  = errors.New("Revisa los límites. El cupo del agente y los límites privados deben respetar los de la cuenta.")
	ErrAIBotCount       = errors.New("Puedes guardar hasta 20 asistentes por cuenta.")
)

type AIBotActor struct{ Account, User uuid.UUID }

type AIBotOverview struct {
	CatalogEnabled bool               `json:"catalog_enabled,omitempty"`
	Limits         domain.AIBotLimits `json:"-"`
	Bots           []domain.AIBot     `json:"bots"`
	Lines          []domain.AIBotLine `json:"lines"`
	KeyRevision    int64              `json:"key_revision"`
	Configured     bool               `json:"configured"`
	Requests       int                `json:"requests"`
	Trials         int                `json:"trials"`
}

type AIBotChange struct {
	LimitsRevision    int64
	KeepMemoryEnabled bool
	ID                uuid.UUID
	Revision          int64
	KeyRevision       int64
	PublicationID     *uuid.UUID
}

const aiBotAdminSQL = `SELECT ua.account_id,ua.user_id,ua.id AS membership
    FROM user_accounts ua JOIN accounts a ON a.id=ua.account_id AND a.is_active
    JOIN users u ON u.id=ua.user_id AND u.is_active
    WHERE ua.role IN ('admin','super_admin')`

func (r *BotRepository) CanManageAI(ctx context.Context, actor AIBotActor) (bool, error) {
	var ok bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS (`+aiBotAdminSQL+` AND ua.account_id=$1 AND ua.user_id=$2)`,
		actor.Account, actor.User).Scan(&ok)
	return ok, err
}

// Current device authority. A saved phone alone cannot authorize a different
// QR session, owner, Cloud channel or disconnected device after a reconnect.
// Cloud must meet the same requirements as manual sends (activeCloudLine).
// Bind approval to the WABA and enrollment as well as the token generation.
// seedExistingCloudLine represents an existing line without a new grant.
// Retain its original empty generation component before and after that seed.
const aiBotLinesSQL = `SELECT d.account_id,d.id,coalesce(d.name,'') AS name,d.provider,
    regexp_replace(coalesce(d.phone,''),'[^0-9]','','g') AS phone,
    CASE WHEN d.provider='whatsapp_web' THEN coalesce(e.id::text,'') ELSE coalesce(d.phone_number_id,'') END AS binding,
    coalesce(e.session_fingerprint,'') AS session,
    CASE WHEN d.provider='whatsapp_web' THEN coalesce(e.session_fingerprint,'')
         ELSE concat(d.waba_id,':',nullif(enrollment.generation,d.id),':',extract(epoch FROM cloud.updated_at)) END AS generation,
    CASE
      WHEN d.delete_operation_id IS NOT NULL OR d.status IS DISTINCT FROM 'connected' THEN 'Sin conexión'
      WHEN d.receive_messages IS NOT TRUE THEN 'Recepción desactivada'
      WHEN d.provider='whatsapp_web' AND (e.id IS NULL OR e.session_fingerprint='' OR
        o.own_pn IS DISTINCT FROM regexp_replace(coalesce(d.phone,''),'[^0-9]','','g')||'@s.whatsapp.net')
        THEN 'Sesión QR sin verificar'
      WHEN d.provider='whatsapp_cloud_api' AND (
        coalesce(d.phone_number_id,'') !~ '^[0-9]{5,100}$' OR coalesce(d.waba_id,'') !~ '^[0-9]{5,100}$' OR
        coalesce(d.api_webhook_status,'') NOT IN ('subscribed','receiving') OR
        (enrollment.device_id IS NOT NULL AND enrollment.lifecycle IS DISTINCT FROM 'connected') OR
        d.api_sending_enabled IS NOT TRUE OR d.jid IS DISTINCT FROM regexp_replace(coalesce(d.phone,''),'[^0-9]','','g')||'@s.whatsapp.net'
        OR cloud.device_id IS NULL OR coalesce(cloud.token_expires_at<=now()+interval '1 minute',false))
        THEN 'Envío por API no disponible'
      WHEN regexp_replace(coalesce(d.phone,''),'[^0-9]','','g') !~ '^[1-9][0-9]{6,14}$' THEN 'Número sin verificar'
      ELSE '' END AS reason
    FROM devices d
    LEFT JOIN whatsapp_cloud_credentials cloud ON cloud.account_id=d.account_id AND cloud.device_id=d.id
    LEFT JOIN cloud_coexistence enrollment ON enrollment.account_id=d.account_id AND enrollment.device_id=d.id
    LEFT JOIN whatsapp_device_owner_epochs e ON e.account_id=d.account_id AND e.device_id=d.id AND e.ended_at IS NULL
    LEFT JOIN whatsapp_conversation_owners o ON o.account_id=d.account_id AND o.id=e.owner_id
    WHERE d.provider IN ('whatsapp_web','whatsapp_cloud_api')`

// Model selection lives in the revisioned profile. A publication is its own
// snapshot, even if the operator has edited the draft since publishing it.
const aiDraftModelSQL = `coalesce(nullif(b.profile->>'model',''),'` + domain.DefaultAIBotModel + `')`
const aiPublishedModelSQL = `p.model=coalesce(nullif(p.profile->>'model',''),'` + domain.DefaultAIBotModel + `')`

// Each regeneration replaces the original run's request timestamp. Include
// the prior, already billed attempts in both limits and operator counters.
const aiConsumptionSQL = `(SELECT account_id,bot_id,publication_id,chat_id,requested_at FROM ai_bot_runs
   UNION ALL SELECT c.account_id,r.bot_id,r.publication_id,r.chat_id,c.requested_at
     FROM ai_suggestion_costs c JOIN ai_bot_runs r ON r.account_id=c.account_id AND r.id=c.run_id)`

const aiBotToday = `(date_trunc('day',now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC')`

func (r *BotRepository) AIOverview(ctx context.Context, actor AIBotActor) (*AIBotOverview, error) {
	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	view := &AIBotOverview{Bots: []domain.AIBot{}, Lines: []domain.AIBotLine{}}
	l := &view.Limits
	err = tx.QueryRow(ctx, `SELECT coalesce(k.revision,0),k.ciphertext IS NOT NULL,`+aiLimitsColumns+`,
        (SELECT count(*) FROM `+aiConsumptionSQL+` r WHERE r.account_id=a.account_id AND requested_at>=`+aiBotToday+`),
        (SELECT count(*) FROM ai_bot_runs r WHERE r.account_id=a.account_id AND requested_at>=`+aiBotToday+` AND publication_id IS NULL),
        (SELECT ai_nueva_acropolis_enabled FROM accounts WHERE id=a.account_id)
        FROM (`+aiBotAdminSQL+`) a LEFT JOIN ai_bot_credentials k ON k.account_id=a.account_id
        WHERE a.account_id=$1 AND a.user_id=$2`, actor.Account, actor.User).
		Scan(&view.KeyRevision, &view.Configured, &l.Revision, &l.AccountDaily, &l.PrivateDaily,
			&l.AccountMinute, &l.PrivateMinute, &l.ChatTenMinutes, &view.Requests, &view.Trials, &view.CatalogEnabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrAIBotDenied
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT d.id,d.name,d.provider,d.phone,d.binding,d.session,d.generation,d.reason,p.bot_id
        FROM (`+aiBotLinesSQL+`) d
        LEFT JOIN ai_bot_publications p ON p.account_id=d.account_id AND p.line_phone=d.phone AND p.active
        WHERE d.account_id=$1 ORDER BY (d.reason='') DESC, d.name,d.id LIMIT 200`, actor.Account)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var line domain.AIBotLine
		if err = rows.Scan(&line.DeviceID, &line.Name, &line.Provider, &line.Phone, &line.Binding, &line.Session, &line.Generation, &line.Reason, &line.ActiveBotID); err != nil {
			rows.Close()
			return nil, err
		}
		line.Ready = line.Reason == ""
		if !domain.SafeAIBotText(line.Name, 160) {
			line.Name = "Línea de WhatsApp"
		}
		view.Lines = append(view.Lines, line)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `SELECT b.id,b.profile,b.revision,b.updated_at,
        coalesce(b.tested_revision=b.revision AND b.tested_key_revision=$2::bigint AND b.tested_model=`+aiDraftModelSQL+` AND b.tested_model=ANY($4::text[]),false),
        CASE WHEN p.bot_id IS NOT NULL THEN jsonb_build_object(
           'id',p.id,'name',coalesce((SELECT name FROM devices v WHERE v.account_id=p.account_id AND v.id=p.device_id),p.line_phone),
           'revision',p.revision,'active',p.active,'model',p.model,
           'device_id',p.device_id,'provider',p.provider,'phone',p.line_phone,
           'audience',p.audience,'pilot_phones',p.pilot_phones,'daily_limit',p.daily_limit,'allow_private_ids',p.allow_private_ids,
           'activated_at',p.activated_at,'ready',p.key_revision=$2::bigint AND `+aiPublishedModelSQL+` AND p.model=ANY($4::text[]) AND EXISTS (
            SELECT FROM (`+aiBotAdminSQL+`) admin WHERE admin.membership=p.activated_membership AND admin.account_id=p.account_id AND admin.user_id=p.activated_by))
        END,p.line_binding,p.line_generation,coalesce(spend.requests,0),stats.sent,stats.handoffs,stats.incidents,coalesce(latest.state,''),latest.created_at
        FROM ai_bots b LEFT JOIN ai_bot_publications p ON p.account_id=b.account_id AND p.bot_id=b.id
        -- A message queued yesterday can consume today's allowance.
        LEFT JOIN (
          SELECT bot_id,count(*) AS requests FROM `+aiConsumptionSQL+` usage
          WHERE account_id=$1 AND requested_at>=`+aiBotToday+` AND publication_id IS NOT NULL
          GROUP BY bot_id
        ) spend ON spend.bot_id=b.id
        CROSS JOIN LATERAL (
          SELECT count(*) FILTER (WHERE state='sent') AS sent,
            count(*) FILTER (WHERE state='handoff') AS handoffs,
            count(*) FILTER (WHERE state IN ('provider_error','uncertain','limit') OR reply_fallback<>'') AS incidents
          FROM ai_bot_runs r WHERE r.account_id=b.account_id AND r.bot_id=b.id
            AND r.publication_id IS NOT NULL AND r.created_at>=`+aiBotToday+`
        ) stats
        LEFT JOIN LATERAL (
          SELECT state,created_at FROM ai_bot_runs r WHERE r.account_id=b.account_id AND r.bot_id=b.id
            AND r.publication_id IS NOT NULL ORDER BY r.created_at DESC LIMIT 1
        ) latest ON true
        WHERE b.account_id=$1 ORDER BY b.updated_at DESC,b.id LIMIT $3`, actor.Account, view.KeyRevision, domain.AIBotMaxBots, domain.AIBotModels())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var b domain.AIBot
		var binding, generation *string
		u := &b.Usage
		if err = rows.Scan(&b.ID, &b.Profile, &b.Revision, &b.UpdatedAt, &b.Tested, &b.Publication, &binding, &generation, &u.Requests, &u.Sent, &u.Handoffs, &u.Incidents, &u.LastState, &u.LastAt); err != nil {
			return nil, err
		}
		b.Tested = b.Tested && view.Configured
		if p := b.Publication; p != nil {
			if !domain.SafeAIBotText(p.Name, 160) {
				p.Name = "Línea de WhatsApp"
			}
			matched := false
			for _, line := range view.Lines {
				if line.DeviceID == p.DeviceID && line.Provider == p.Provider && line.Phone == p.Phone &&
					binding != nil && generation != nil && line.Binding == *binding && line.Generation == *generation && line.Ready {
					matched = true
					break
				}
			}
			p.Ready = p.Ready && matched && view.Configured
		}
		view.Bots = append(view.Bots, b)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return view, tx.Commit(ctx)
}

// Serialize key changes, publication changes and spend reservations on one
// account row. Never hold these locks across an HTTP/provider request.
func (r *BotRepository) aiWrite(ctx context.Context, actor AIBotActor, fn func(pgx.Tx) error) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var account, user, membership uuid.UUID
	err = tx.QueryRow(ctx, aiBotAdminSQL+` AND ua.account_id=$1 AND ua.user_id=$2 FOR SHARE OF ua,u,a`, actor.Account, actor.User).Scan(&account, &user, &membership)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrAIBotDenied
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO ai_bot_credentials(account_id,updated_by) VALUES ($1,$2) ON CONFLICT DO NOTHING`, actor.Account, actor.User)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `SELECT FROM ai_bot_credentials WHERE account_id=$1 FOR UPDATE`, actor.Account); err != nil {
		return err
	}
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func aiChanged(result pgconn.CommandTag, err error) error {
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return ErrAIBotConflict
	}
	return nil
}

func (r *BotRepository) ReplaceAIKey(ctx context.Context, actor AIBotActor, revision int64, ciphertext []byte) error {
	return r.aiWrite(ctx, actor, func(tx pgx.Tx) error {
		err := aiChanged(tx.Exec(ctx, `UPDATE ai_bot_credentials SET ciphertext=$3,revision=revision+1,updated_by=$4,updated_at=now()
            WHERE account_id=$1 AND revision=$2`, actor.Account, revision, ciphertext, actor.User))
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE ai_bot_publications SET active=false,id=gen_random_uuid()
            WHERE account_id=$1 AND active`, actor.Account)
		return err
	})
}

func (r *BotRepository) SaveAIProfile(ctx context.Context, actor AIBotActor, change AIBotChange, profile domain.AIBotProfile) (uuid.UUID, error) {
	id := change.ID
	err := r.aiWrite(ctx, actor, func(tx pgx.Tx) error {
		if id != uuid.Nil && profile.NeedsPinnedVoice() {
			err := tx.QueryRow(ctx, `SELECT coalesce(profile->>'voice','') FROM ai_bots
				WHERE account_id=$1 AND id=$2 AND revision=$3 FOR UPDATE`, actor.Account, id, change.Revision).Scan(&profile.Voice)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrAIBotConflict
			}
			if err != nil {
				return err
			}
		}
		if profile.Validate(false) != nil {
			return ErrAIBotTest
		}
		// Only the catalogue and the verified file importer can install a
		// versioned voice. A plain form may retain its own pinned revision.
		if id == uuid.Nil && profile.Voice != "" {
			return ErrAIBotDenied
		}
		if err := checkAgentEvents(ctx, tx, actor.Account, profile.EventIDs); err != nil {
			return err
		}
		if err := checkAgentImages(ctx, tx, actor.Account, profile); err != nil {
			return err
		}
		if id == uuid.Nil {
			if change.Revision != 0 {
				return ErrAIBotConflict
			}
			id = uuid.New()
			tag, err := tx.Exec(ctx, `INSERT INTO ai_bots(account_id,id,profile,updated_by)
                SELECT $1,$2,$3,$4 WHERE (SELECT count(*) FROM ai_bots WHERE account_id=$1)<$5`, actor.Account, id, profile, actor.User, domain.AIBotMaxBots)
			if err == nil && tag.RowsAffected() == 0 {
				return ErrAIBotCount
			}
			return err
		}
		// Legacy clients omit model or instructions. Merge supplied keys in
		// the revision-checked write so an explicit [] can still clear rows.
		var saved domain.AIBotProfile
		err := tx.QueryRow(ctx, `UPDATE ai_bots SET profile=profile || ($4::jsonb
                - CASE WHEN $4::jsonb ? 'handoff_mode' THEN ARRAY[]::text[] ELSE ARRAY['handoff_prompt','handoff_notice'] END
                - CASE WHEN $6::boolean THEN ARRAY['memory_enabled'] ELSE ARRAY[]::text[] END),
            revision=revision+1,updated_by=$5,updated_at=now(),
            tested_revision=NULL,tested_key_revision=NULL,tested_model=NULL WHERE account_id=$1 AND id=$2 AND revision=$3
            AND (NOT ($4::jsonb ? 'voice') OR profile->>'voice'=$4::jsonb->>'voice')
            AND ($4::jsonb ? 'request_policy' OR NOT (profile ? 'request_policy')
                 OR NOT ($4::jsonb ? 'instructions') OR profile->'instructions'=$4::jsonb->'instructions')
            RETURNING profile`,
			actor.Account, id, change.Revision, profile, actor.User, change.KeepMemoryEnabled).Scan(&saved)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrAIBotConflict
		}
		if err != nil {
			return err
		}
		// Validate the merged value too. A stale client must not combine a
		// legacy block with knowledge entries or silently grant capabilities.
		if saved.Validate(false) != nil {
			return ErrAIBotConflict
		}
		return nil
	})
	return id, err
}

func (r *BotRepository) DeleteAIProfile(ctx context.Context, actor AIBotActor, change AIBotChange) error {
	return r.aiWrite(ctx, actor, func(tx pgx.Tx) error {
		return aiChanged(tx.Exec(ctx, `DELETE FROM ai_bots b WHERE b.account_id=$1 AND b.id=$2 AND b.revision=$3
            AND NOT EXISTS(SELECT FROM ai_bot_publications p WHERE p.account_id=b.account_id AND p.bot_id=b.id AND p.active)`,
			actor.Account, change.ID, change.Revision))
	})
}

func (r *BotRepository) PauseAI(ctx context.Context, actor AIBotActor, change AIBotChange) error {
	return r.aiWrite(ctx, actor, func(tx pgx.Tx) error {
		return aiChanged(tx.Exec(ctx, `UPDATE ai_bot_publications SET active=false,id=gen_random_uuid()
            WHERE account_id=$1 AND bot_id=$2 AND id=$3 AND active`, actor.Account, change.ID, change.PublicationID))
	})
}

func (r *BotRepository) ActivateAI(ctx context.Context, actor AIBotActor, change AIBotChange, settings domain.AIBotActivation, line domain.AIBotLine) error {
	if !settings.Valid() || !line.Ready || settings.DeviceID != line.DeviceID || settings.Phone != line.Phone || settings.Provider != line.Provider {
		return ErrAIBotLine
	}
	if settings.PilotPhones == nil {
		settings.PilotPhones = []string{}
	}
	return r.aiWrite(ctx, actor, func(tx pgx.Tx) error {
		var current *uuid.UUID
		var tested bool
		var draft domain.AIBotProfile
		var limitsRevision int64
		var capDaily int
		err := tx.QueryRow(ctx, `SELECT b.profile,p.id,k.limits_revision,k.account_daily_limit,coalesce(b.revision=b.tested_revision AND k.revision=b.tested_key_revision
           AND k.revision=$4 AND b.tested_model=`+aiDraftModelSQL+` AND b.tested_model=ANY($5::text[]) AND k.ciphertext IS NOT NULL,false)
           FROM ai_bots b JOIN ai_bot_credentials k ON k.account_id=b.account_id
           LEFT JOIN ai_bot_publications p ON p.account_id=b.account_id AND p.bot_id=b.id
           WHERE b.account_id=$1 AND b.id=$2 AND b.revision=$3`, actor.Account, change.ID, change.Revision, change.KeyRevision, domain.AIBotModels()).Scan(&draft, &current, &limitsRevision, &capDaily, &tested)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrAIBotConflict
		}
		if err != nil {
			return err
		}
		if (current == nil) != (change.PublicationID == nil) || (current != nil && *current != *change.PublicationID) {
			return ErrAIBotConflict
		}
		if limitsRevision != change.LimitsRevision {
			return ErrAILimitsConflict
		}
		if settings.DailyLimit > capDaily {
			return ErrAILimitsInvalid
		}
		if !tested {
			return ErrAIBotTest
		}
		if draft.Validate(true) != nil {
			return ErrAIBotTest
		}
		if err = checkAgentImages(ctx, tx, actor.Account, draft); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO ai_bot_publications(account_id,bot_id,profile,revision,key_revision,device_id,provider,
            line_phone,line_binding,audience,pilot_phones,daily_limit,active,activated_by,activated_membership,line_generation,model,allow_private_ids)
            SELECT b.account_id,b.id,b.profile,b.revision,b.tested_key_revision,d.id,d.provider,d.phone,d.binding,$7,$8,$9,true,$10,ua.id,d.generation,b.tested_model,$12
            FROM ai_bots b JOIN (`+aiBotLinesSQL+`) d ON d.account_id=b.account_id AND d.id=$3
            JOIN user_accounts ua ON ua.account_id=b.account_id AND ua.user_id=$10
            WHERE b.account_id=$1 AND b.id=$2 AND d.reason='' AND d.provider=$4 AND d.phone=$5 AND d.binding=$6 AND d.generation=$11
            ON CONFLICT (account_id,bot_id) DO UPDATE SET id=EXCLUDED.id,profile=EXCLUDED.profile,revision=EXCLUDED.revision,
              key_revision=EXCLUDED.key_revision,device_id=EXCLUDED.device_id,provider=EXCLUDED.provider,line_phone=EXCLUDED.line_phone,
              line_binding=EXCLUDED.line_binding,line_generation=EXCLUDED.line_generation,model=EXCLUDED.model,
              activated_membership=EXCLUDED.activated_membership,audience=EXCLUDED.audience,pilot_phones=EXCLUDED.pilot_phones,
              allow_private_ids=EXCLUDED.allow_private_ids,daily_limit=EXCLUDED.daily_limit,active=true,activated_by=EXCLUDED.activated_by,activated_at=clock_timestamp()`,
			actor.Account, change.ID, settings.DeviceID, settings.Provider, settings.Phone, line.Binding, settings.Audience, settings.PilotPhones, settings.DailyLimit, actor.User, line.Generation, settings.AllowPrivateIDs)
		var pg *pgconn.PgError
		if (errors.As(err, &pg) && pg.Code == "23505") || (err == nil && tag.RowsAffected() != 1) {
			return ErrAIBotLine
		}
		if err != nil {
			return err
		}
		// A deliberate publication with memory off erases saved preferences.
		// Never resurrect them if the administrator later opts back in.
		_, err = tx.Exec(ctx, `DELETE FROM ai_agent_memory m USING ai_bot_publications p
            WHERE p.account_id=$1 AND p.bot_id=$2 AND p.active AND m.account_id=p.account_id AND m.bot_id=p.bot_id
              AND coalesce(p.profile->>'memory_enabled','false')<>'true'`, actor.Account, change.ID)
		return err
	})
}

// Count attempts rather than successful completions, including ambiguous
// outcomes. The key-row lock serializes reservations across replicas.
func aiBudget(ctx context.Context, tx pgx.Tx, account, bot uuid.UUID, chat *uuid.UUID, daily int) error {
	return aiBudgetFor(ctx, tx, account, bot, chat, daily, 1)
}

// Check all three daily slots before starting a deep review. Actual phases
// still reserve and account separately under the account lock.
func (r *BotRepository) CheckReviewBudget(ctx context.Context, actor AIBotActor) error {
	return r.aiWrite(ctx, actor, func(tx pgx.Tx) error {
		return aiBudgetFor(ctx, tx, actor.Account, uuid.Nil, nil, 0, 3)
	})
}
func aiBudgetFor(ctx context.Context, tx pgx.Tx, account, bot uuid.UUID, chat *uuid.UUID, daily, slots int) error {
	// Evaluate rolling windows after acquiring the account lock, even if a
	// competing reservation held it across midnight. Read limits and usage
	// together so the hot path has no extra round trip.
	var l domain.AIBotLimits
	var total, private, published, minute, privateMinute, conversation int
	err := tx.QueryRow(ctx, `WITH bounds AS (
	    SELECT statement_timestamp()-interval '1 minute' AS short,
		statement_timestamp()-interval '10 minutes' AS long,
		date_trunc('day',statement_timestamp() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC' AS today
	), usage AS (
	    SELECT count(*) FILTER (WHERE requested_at>=today) AS total,
		count(*) FILTER (WHERE requested_at>=today AND publication_id IS NULL) AS private,
		count(*) FILTER (WHERE requested_at>=today AND publication_id IS NOT NULL AND bot_id=$2) AS published,
		count(*) FILTER (WHERE requested_at>=short) AS minute_count,
		count(*) FILTER (WHERE requested_at>=short AND publication_id IS NULL) AS private_minute,
		count(*) FILTER (WHERE requested_at>=long AND chat_id=$3::uuid) AS conversation
	    FROM `+aiConsumptionSQL+` costs CROSS JOIN bounds WHERE account_id=$1 AND requested_at>=least(today,long)
	)
	SELECT `+aiLimitsColumns+`,total,private,published,minute_count,private_minute,conversation
	FROM usage LEFT JOIN ai_bot_credentials k ON k.account_id=$1`, account, bot, chat).
		Scan(&l.Revision, &l.AccountDaily, &l.PrivateDaily, &l.AccountMinute, &l.PrivateMinute, &l.ChatTenMinutes,
			&total, &private, &published, &minute, &privateMinute, &conversation)
	if err != nil {
		return err
	}
	if chat == nil {
		if l.AccountDaily-total < slots || l.PrivateDaily-private < slots {
			return ErrAIPrivateDaily
		}
		if slots == 1 && (minute >= l.AccountMinute || privateMinute >= l.PrivateMinute) {
			return ErrAIPrivateRate
		}
	} else if total >= l.AccountDaily || published >= daily || minute >= l.AccountMinute || conversation >= l.ChatTenMinutes {
		return ErrAIBotLimit
	}
	return nil
}

type AIBotTrial struct {
	KnowledgeVersion string
	Run              uuid.UUID
	Profile          domain.AIBotProfile
	Ciphertext       []byte `json:"-"`
}

func (r *BotRepository) ReserveAITrial(ctx context.Context, actor AIBotActor, change AIBotChange) (*AIBotTrial, error) {
	trial := &AIBotTrial{Run: uuid.New()}
	err := r.aiWrite(ctx, actor, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT b.profile,k.ciphertext FROM ai_bots b
            JOIN ai_bot_credentials k ON k.account_id=b.account_id AND k.ciphertext IS NOT NULL
            WHERE b.account_id=$1 AND b.id=$2 AND b.revision=$3 AND k.revision=$4`,
			actor.Account, change.ID, change.Revision, change.KeyRevision).Scan(&trial.Profile, &trial.Ciphertext)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrAIBotConflict
		}
		if err != nil {
			return err
		}
		if trial.Profile.Validate(true) != nil {
			return ErrAIBotTest
		}
		if _, trial.KnowledgeVersion, err = resolveAgentKnowledge(ctx, tx, actor.Account, &trial.Profile, time.Now()); err != nil {
			return err
		}
		if err = aiBudget(ctx, tx, actor.Account, change.ID, nil, 0); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO ai_bot_runs(account_id,id,bot_id,actor_id,requested_at,state)
            VALUES ($1,$2,$3,$4,clock_timestamp(),'generating')`, actor.Account, trial.Run, change.ID, actor.User)
		return err
	})
	return trial, err
}

func aiTrialState(reply domain.AIBotReply, providerErr error) string {
	switch {
	case providerErr != nil:
		return "provider_error"
	case reply.Handoff || reply.AwaitingConfirmation || reply.HandoffReason != "":
		return "handoff"
	case strings.TrimSpace(reply.Text) == "":
		return "provider_error"
	default:
		return "tested"
	}
}

// Every provider attempt counts, but only a reply validates the draft. A
// simulated handoff must neither grant nor revoke a previous successful test.
func (r *BotRepository) CompleteAITrial(ctx context.Context, actor AIBotActor, change AIBotChange, run uuid.UUID, reply domain.AIBotReply, providerErr error) error {
	return r.completeAITrial(ctx, actor, change, run, reply, providerErr, true)
}

// A quality comparison uses the usual budget and revision guards. It
// cannot certify a draft for publication, even when the answer matched.
func (r *BotRepository) CompleteAIComparison(ctx context.Context, actor AIBotActor, change AIBotChange, run uuid.UUID, reply domain.AIBotReply, providerErr error) error {
	return r.completeAITrial(ctx, actor, change, run, reply, providerErr, false)
}

func (r *BotRepository) completeAITrial(ctx context.Context, actor AIBotActor, change AIBotChange, run uuid.UUID, reply domain.AIBotReply, providerErr error, certify bool) error {
	if change.ID == uuid.Nil {
		return ErrAIBotConflict
	}
	state := aiTrialState(reply, providerErr)
	return r.aiWrite(ctx, actor, func(tx pgx.Tx) error {
		err := aiChanged(tx.Exec(ctx, `UPDATE ai_bot_runs r SET state=$5::text WHERE r.account_id=$1 AND r.id=$2 AND r.bot_id=$3
           AND r.actor_id=$4 AND r.state='generating' AND r.publication_id IS NULL
           AND ($5::text = 'provider_error' OR EXISTS (
               SELECT FROM ai_bots b JOIN ai_bot_credentials k ON k.account_id=b.account_id
               WHERE b.account_id=r.account_id AND b.id=r.bot_id AND b.revision=$6 AND k.revision=$7 AND k.ciphertext IS NOT NULL
           ))`, actor.Account, run, change.ID, actor.User, state, change.Revision, change.KeyRevision))
		if err != nil || state != "tested" || !certify {
			return err
		}
		return aiChanged(tx.Exec(ctx, `UPDATE ai_bots b SET tested_revision=b.revision,tested_key_revision=k.revision,tested_model=`+aiDraftModelSQL+`
            FROM ai_bot_credentials k WHERE b.account_id=$1 AND b.id=$2 AND b.revision=$3
            AND k.account_id=b.account_id AND k.revision=$4 AND k.ciphertext IS NOT NULL
            AND `+aiDraftModelSQL+`=ANY($5::text[])`,
			actor.Account, change.ID, change.Revision, change.KeyRevision, domain.AIBotModels()))
	})
}

const aiBotFresh = 5 * time.Minute
