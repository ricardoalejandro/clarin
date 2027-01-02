package repository

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

var (
	ErrChatRequestConflict = errors.New("La solicitud cambió. Revisa los datos actualizados antes de continuar.")
	ErrChatRequestMissing  = errors.New("La solicitud ya no está disponible en esta conversación.")
)

// The claims that opened a chat may be stale. Re-evaluate the actor inside
// each read/write snapshot and also when filtering the regular inbox.
const chatRequestActorSQL = `EXISTS (
	SELECT FROM user_accounts ua
	JOIN accounts account ON account.id=ua.account_id AND account.is_active
	JOIN users actor ON actor.id=ua.user_id AND actor.is_active
	LEFT JOIN roles role ON role.id=ua.role_id
	WHERE ua.account_id=$1 AND ua.user_id=$2 AND (
		ua.role IN ('admin','super_admin') OR actor.is_super_admin
		OR '*'=ANY(role.permissions) OR '` + domain.PermChats + `' = ANY(role.permissions)
	))`

// Review survives a pause, key rotation, or republication. A session that
// now belongs to someone else, a detached device, a merge, and a reassigned
// contact must never inherit the previous conversation's participants. This
// identity check works for both phone JIDs and verified WhatsApp LIDs.
const chatRequestSourceSQL = `
	FROM ai_chat_requests r
	JOIN chats c ON c.account_id=r.account_id AND c.id=r.chat_id
		AND c.contact_id=r.contact_id AND c.binding_revision=r.binding_revision
		AND c.device_id=r.device_id AND c.canonical_chat_id IS NULL
		AND c.jid NOT LIKE '%@g.us' AND c.jid NOT LIKE '%@newsletter' AND c.jid NOT LIKE '%@broadcast'
	JOIN contacts ct ON ct.account_id=r.account_id AND ct.id=r.contact_id AND NOT ct.is_group
	JOIN devices d ON d.account_id=r.account_id AND d.id=r.device_id AND d.delete_operation_id IS NULL
		AND (
			(d.provider='whatsapp_web' AND c.binding_state='verified_continuity'
				AND c.channel_key='whatsapp_web_owner:'||c.whatsapp_owner_id::text
				AND EXISTS(SELECT FROM whatsapp_device_owner_epochs e
					WHERE e.account_id=d.account_id AND e.device_id=d.id AND e.owner_id=c.whatsapp_owner_id AND e.ended_at IS NULL))
			OR (d.provider='whatsapp_cloud_api' AND c.cloud_address_retired_at IS NULL
				AND c.binding_state<>'conflict' AND c.channel_key='whatsapp_cloud_api:'||d.id::text)
		)`

const chatRequestScopeSQL = ` WHERE r.account_id=$1 AND ` + chatRequestActorSQL

func pendingRequestChatsSQL(actor int) string {
	scope := strings.Replace(chatRequestScopeSQL, "$2", "$"+strconv.Itoa(actor), 1)
	return " AND c.id IN (SELECT r.chat_id" + chatRequestSourceSQL + scope + " AND r.state='pending')"
}

func (r *ChatRepository) CanReviewChatRequests(ctx context.Context, actor AIBotActor) (bool, error) {
	var ok bool
	err := r.db.QueryRow(ctx, "SELECT "+chatRequestActorSQL, actor.Account, actor.User).Scan(&ok)
	return ok, err
}

// Never expose the raw JSON or internal scope, publication and evidence to the
// inbox. This allowlist also keeps future collection fields private by default.
type ChatRequestFields struct {
	FullName          string `json:"full_name,omitempty"`
	Email             string `json:"email,omitempty"`
	ParticipationDate string `json:"participation_date,omitempty"`
	Age               string `json:"age,omitempty"`
	Mobile            string `json:"mobile,omitempty"`
	City              string `json:"city,omitempty"`
	Service           string `json:"service,omitempty"`
	Quantity          string `json:"quantity,omitempty"`
}

type ChatRequest struct {
	Reserved       bool              `json:"reserved,omitempty"`
	ManualReminder bool              `json:"manual_reminder,omitempty"`
	ChannelConsent *bool             `json:"channel_consent,omitempty"`
	Dates          []string          `json:"participation_dates,omitempty"`
	ID             uuid.UUID         `json:"id"`
	ChatID         uuid.UUID         `json:"chat_id"`
	ChatName       string            `json:"chat_name"`
	DeviceID       uuid.UUID         `json:"device_id"`
	DeviceName     string            `json:"device_name"`
	Provider       string            `json:"provider"`
	BotID          uuid.UUID         `json:"bot_id"`
	AgentName      string            `json:"agent_name"`
	GroupID        uuid.UUID         `json:"group_id"`
	ActivityName   string            `json:"activity_name"`
	SessionLabel   string            `json:"session_label"`
	Role           string            `json:"role"`
	Fields         ChatRequestFields `json:"fields"`
	State          string            `json:"state"`
	Kind           string            `json:"kind"`
	Revision       int64             `json:"revision"`
	UpdatedAt      time.Time         `json:"updated_at"`
	ReviewedAt     *time.Time        `json:"reviewed_at,omitempty"`
	Reviewer       string            `json:"reviewer,omitempty"`
	Notice         string            `json:"notice"`
}

type ChatRequestQuery struct {
	Chat, Device, Bot, AfterID  uuid.UUID
	State, Kind, Activity, Date string
	After                       time.Time
	Limit                       int
}

type ChatRequestChoice struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
	Label string `json:"label"`
}

type ChatRequestPage struct {
	Rows    []ChatRequest `json:"rows"`
	Total   int           `json:"total"`
	Chats   int           `json:"chats"`
	Pending int           `json:"pending"`
	Next    string        `json:"next,omitempty"`
}

const chatRequestDeviceSQL = `COALESCE(NULLIF(TRIM(d.name),''), NULLIF(d.phone,''), CASE WHEN d.provider='whatsapp_cloud_api' THEN 'Chat API' ELSE 'WhatsApp' END)`
const chatRequestAgentSQL = `COALESCE(NULLIF(TRIM(b.profile->>'name'),''),'Agente anterior')`
const chatRequestProjectionSQL = `SELECT r.id,r.chat_id,COALESCE(NULLIF(TRIM(ct.name),''),NULLIF(TRIM(c.name),''),'Conversación'),
	r.device_id,` + chatRequestDeviceSQL + `,d.provider,r.bot_id,` + chatRequestAgentSQL + `,
	r.group_id,r.activity_name,COALESCE(r.session_label,''),r.extra_dates,r.channel_consent,r.reserved,r.manual_reminder,r.role,r.fields,r.state,r.kind,r.revision,r.updated_at,r.reviewed_at,
	COALESCE(reviewer.display_name,''),
	COALESCE((SELECT m.status FROM messages m WHERE m.account_id=r.account_id AND m.id=r.notice_outgoing_id
		AND m.chat_id=r.chat_id AND m.device_id=r.device_id AND m.is_from_me AND m.status IN ('delivered','read','failed')
		LIMIT 1),r.notice_state)` + chatRequestSourceSQL + `
	LEFT JOIN ai_bots b ON b.account_id=r.account_id AND b.id=r.bot_id
	LEFT JOIN user_accounts reviewer_access ON reviewer_access.account_id=r.account_id AND reviewer_access.user_id=r.reviewed_by
	LEFT JOIN users reviewer ON reviewer.id=reviewer_access.user_id` + chatRequestScopeSQL

func scanChatRequest(row pgx.Row) (item ChatRequest, err error) {
	var extra []domain.AIRequestDate
	err = row.Scan(&item.ID, &item.ChatID, &item.ChatName, &item.DeviceID, &item.DeviceName, &item.Provider, &item.BotID, &item.AgentName,
		&item.GroupID, &item.ActivityName, &item.SessionLabel, &extra, &item.ChannelConsent, &item.Reserved, &item.ManualReminder, &item.Role, &item.Fields, &item.State, &item.Kind, &item.Revision, &item.UpdatedAt,
		&item.ReviewedAt, &item.Reviewer, &item.Notice)
	if len(extra) > 0 {
		item.Dates = []string{item.Fields.ParticipationDate}
		for _, d := range extra {
			item.SessionLabel += " / " + d.Label
			item.Dates = append(item.Dates, d.Date)
		}
	}
	return
}

// Load options only when an operator opens the filters. Reduce participants
// to distinct relationships before accessing agent profiles or ordering names.
// This avoids sorting three copies of every submitted participant on each read.
func (r *ChatRepository) ChatRequestChoices(ctx context.Context, actor AIBotActor) ([]ChatRequestChoice, error) {
	rows, err := r.db.Query(ctx, `WITH available AS (
		SELECT r.device_id,r.bot_id,r.activity_key,r.activity_name,max(r.updated_at) AS latest
		`+chatRequestSourceSQL+chatRequestScopeSQL+` AND r.state IN ('pending','reviewed')
		GROUP BY r.device_id,r.bot_id,r.activity_key,r.activity_name
	), options AS (
		SELECT DISTINCT ON (o.kind,o.value) o.kind,o.value,o.label
		FROM available a
		JOIN devices d ON d.account_id=$1 AND d.id=a.device_id
		LEFT JOIN ai_bots b ON b.account_id=$1 AND b.id=a.bot_id
		CROSS JOIN LATERAL (VALUES
			('device',a.device_id::text,`+chatRequestDeviceSQL+`),
			('agent',a.bot_id::text,`+chatRequestAgentSQL+`),
			('activity',a.activity_key,COALESCE(NULLIF(trim(a.activity_name),''),'Solicitud general'))
		) o(kind,value,label)
		ORDER BY o.kind,o.value,a.latest DESC,o.label
	)
	SELECT kind,value,label FROM options ORDER BY kind,label,value`, actor.Account, actor.User)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ChatRequestChoice])
}

// Count and rows use the same snapshot. The keyset cursor is a
// boundary, never authority. An incomplete participant only appears in their
// own chat and never changes the pending badge.
func (r *ChatRepository) ChatRequests(ctx context.Context, actor AIBotActor, query ChatRequestQuery) (ChatRequestPage, error) {
	page := ChatRequestPage{}
	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return page, err
	}
	defer tx.Rollback(ctx)
	args := []any{actor.Account, actor.User}
	where := ""
	filter := func(predicate string, value any) {
		args = append(args, value)
		where += fmt.Sprintf(" AND "+predicate, len(args))
	}
	if query.Chat != uuid.Nil {
		filter("r.chat_id=$%d", query.Chat)
		where += " AND (r.state<>'draft' OR least(r.expires_at,r.updated_at+interval '168 hours')>now())"
	} else {
		switch query.State {
		case "all":
			where += " AND r.state IN ('pending','reviewed')"
		case "reviewed":
			where += " AND r.state='reviewed'"
		default:
			where += " AND r.state='pending'"
		}
		if query.Device != uuid.Nil {
			filter("r.device_id=$%d", query.Device)
		}
		if query.Bot != uuid.Nil {
			filter("r.bot_id=$%d", query.Bot)
		}
		if query.Kind != "" {
			filter("r.kind=$%d", query.Kind)
		}
		if query.Activity != "" {
			filter("r.activity_key=$%d", query.Activity)
		}
		if query.Date != "" {
			filter("(r.fields->>'participation_date'=$%[1]d::text OR r.extra_dates @> jsonb_build_array(jsonb_build_object('date',$%[1]d::text)))", query.Date)
		}
	}
	// Resolve membership once for totals and the page boundary. Project
	// fields, reviewer, profile and receipt only for the bounded page, never
	// for every participant ahead of a late cursor.
	cursor := ""
	if query.AfterID != uuid.Nil {
		cursor = fmt.Sprintf(" WHERE (updated_at,id)<($%d,$%d)", len(args)+1, len(args)+2)
		args = append(args, query.After, query.AfterID)
	}
	limit := min(max(1, query.Limit), 80)
	var ids []uuid.UUID
	err = tx.QueryRow(ctx, `WITH matched AS MATERIALIZED (
		SELECT r.id,r.chat_id,r.state,r.updated_at`+chatRequestSourceSQL+chatRequestScopeSQL+where+`
	)
	SELECT count(*),count(DISTINCT chat_id),count(*) FILTER(WHERE state='pending'),
		ARRAY(SELECT id FROM matched`+cursor+` ORDER BY updated_at DESC,id DESC LIMIT `+strconv.Itoa(limit+1)+`)
	FROM matched`, args...).Scan(&page.Total, &page.Chats, &page.Pending, &ids)
	if err != nil {
		return page, err
	}
	if len(ids) == 0 {
		page.Rows = []ChatRequest{}
		return page, tx.Commit(ctx)
	}
	rows, err := tx.Query(ctx, chatRequestProjectionSQL+" AND r.id=ANY($3::uuid[]) ORDER BY r.updated_at DESC,r.id DESC", actor.Account, actor.User, ids)
	if err != nil {
		return page, err
	}
	page.Rows, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (ChatRequest, error) { return scanChatRequest(row) })
	if err != nil {
		return page, err
	}
	if len(page.Rows) > limit {
		page.Rows = page.Rows[:limit]
		last := page.Rows[limit-1]
		page.Next = last.UpdatedAt.UTC().Format(time.RFC3339Nano) + "|" + last.ID.String()
	}
	return page, tx.Commit(ctx)
}

type ChatRequestMarkers struct {
	Counts map[uuid.UUID]int `json:"counts"`
	Chats  int               `json:"chats"`
	People int               `json:"people"`
}

// One bounded query, no lookup per row, no participant fields and no changes
// to the offline conversation projection. Always include the visible range
// first when an exceptionally busy line has more than 200 marked chats.
func (r *ChatRepository) ChatRequestSummary(ctx context.Context, actor AIBotActor, provider string, devices, visible []uuid.UUID) (ChatRequestMarkers, error) {
	summary := ChatRequestMarkers{Counts: map[uuid.UUID]int{}}
	rows, err := r.db.Query(ctx, `WITH marked AS (
		SELECT r.chat_id,count(*) AS n,max(r.updated_at) AS latest`+chatRequestSourceSQL+chatRequestScopeSQL+`
			AND r.state='pending' AND NOT c.is_archived AND d.provider=$3
			AND (coalesce(cardinality($4::uuid[]),0)=0 OR d.id=ANY($4))
		GROUP BY r.chat_id
	)
	SELECT chat_id,n,count(*) OVER(),sum(n) OVER()::bigint FROM marked
	ORDER BY (chat_id=ANY($5::uuid[])) DESC,latest DESC,chat_id LIMIT 200`, actor.Account, actor.User, provider, devices, visible)
	if err != nil {
		return summary, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var count int
		if err = rows.Scan(&id, &count, &summary.Chats, &summary.People); err != nil {
			return summary, err
		}
		summary.Counts[id] = count
	}
	return summary, rows.Err()
}

type ChatRequestReview struct {
	Row      ChatRequest `json:"row"`
	Pending  int         `json:"pending"`
	Replayed bool        `json:"replayed"`
}

// Keep the review entirely separate from reading messages, human attention,
// handoff, chat metadata and registration. The audit contains no participant
// fields. Two callers cannot both review the same revision.
func (r *ChatRepository) ReviewChatRequest(ctx context.Context, actor AIBotActor, chat, item, operation uuid.UUID, expected int64) (ChatRequestReview, error) {
	var result ChatRequestReview
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return result, err
	}
	defer tx.Rollback(ctx)
	if operation == uuid.Nil || expected < 1 {
		return result, ErrChatRequestConflict
	}

	// Serialize reviews of distinct participants in this chat as well, so
	// each successful action returns a deterministic remaining count. Always
	// lock the conversation before the child row, as in agent collection.
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", "chat-request-review:"+actor.Account.String()+":"+chat.String()); err != nil {
		return result, err
	}
	const target = " AND r.chat_id=$3 AND r.id=$4"
	args := []any{actor.Account, actor.User, chat, item}
	err = tx.QueryRow(ctx, "SELECT d.id"+chatRequestSourceSQL+chatRequestScopeSQL+target+" FOR SHARE OF c,d", args...).Scan(&result.Row.DeviceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return result, ErrChatRequestMissing
	}
	if err != nil {
		return result, err
	}
	result.Row, err = scanChatRequest(tx.QueryRow(ctx, chatRequestProjectionSQL+target+" FOR UPDATE OF r", args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return result, ErrChatRequestMissing
	}
	if err != nil {
		return result, err
	}

	var matches bool
	err = tx.QueryRow(ctx, `SELECT request_id=$3 AND reviewed_by=$4 AND resulting_revision=$5,resulting_pending_count
		FROM ai_chat_request_reviews WHERE account_id=$1 AND operation_id=$2`,
		actor.Account, operation, item, actor.User, expected+1).Scan(&matches, &result.Pending)
	if err == nil {
		// Never expose an outdated snapshot after a correction or cancellation.
		if !matches || result.Row.Revision != expected+1 || result.Row.State != "reviewed" {
			return result, ErrChatRequestConflict
		}
		result.Replayed = true
		return result, tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return result, err
	}
	if result.Row.State != "pending" || result.Row.Revision != expected {
		return result, ErrChatRequestConflict
	}
	tag, err := tx.Exec(ctx, `UPDATE ai_chat_requests SET state='reviewed',reviewed_at=now(),reviewed_by=$2,
		updated_at=now(),revision=revision+1 WHERE account_id=$1 AND chat_id=$3 AND id=$4 AND state='pending' AND revision=$5
		AND `+chatRequestActorSQL, actor.Account, actor.User, chat, item, expected)
	if err != nil {
		return result, err
	}
	if tag.RowsAffected() != 1 {
		return result, ErrChatRequestConflict
	}
	result.Row, err = scanChatRequest(tx.QueryRow(ctx, chatRequestProjectionSQL+target, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return result, ErrChatRequestMissing
	}
	if err != nil {
		return result, err
	}
	err = tx.QueryRow(ctx, "SELECT count(*)"+chatRequestSourceSQL+chatRequestScopeSQL+" AND r.chat_id=$3 AND r.state='pending'",
		actor.Account, actor.User, chat).Scan(&result.Pending)
	if err != nil {
		return result, err
	}

	tag, err = tx.Exec(ctx, `INSERT INTO ai_chat_request_reviews(account_id,request_id,operation_id,reviewed_by,resulting_revision,resulting_pending_count)
		VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(account_id,operation_id) DO NOTHING`,
		actor.Account, item, operation, actor.User, result.Row.Revision, result.Pending)
	if err != nil {
		return result, err
	}
	if tag.RowsAffected() != 1 {
		return result, ErrChatRequestConflict
	}
	return result, tx.Commit(ctx)
}
