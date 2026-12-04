package repository

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	ErrMCPTimeLine             = errors.New("Configura una línea de WhatsApp verificable para esta conexión en Clarín.")
	ErrMCPTimeQueryUnavailable = errors.New("La consulta venció, no existe o no pertenece a esta sesión. Inicia una consulta nueva con from.")
	ErrMCPTimeQueryInvalidated = errors.New("Cambió el acceso a la línea o a uno de los chats. Inicia una consulta nueva con from.")
	ErrMCPTimePage             = errors.New("La página solicitada está fuera de rango.")
	ErrMCPTimeFilter           = errors.New("El intervalo, los filtros o el tamaño de página no son válidos para esta consulta.")
)

type MCPTimeQuery struct {
	From     time.Time
	Kind     string
	ChatIDs  []uuid.UUID
	PageSize int
	QueryID  uuid.UUID
	Page     int
}

type MCPTimePage struct {
	QueryID       uuid.UUID        `json:"query_id"`
	From          time.Time        `json:"from"`
	To            time.Time        `json:"to"`
	Page          int              `json:"page"`
	PageSize      int              `json:"page_size"`
	TotalMessages int              `json:"total_messages"`
	TotalPages    int              `json:"total_pages"`
	Messages      []MCPTimeMessage `json:"messages"`
}

type MCPTimeMessage struct {
	ID             uuid.UUID `json:"id"`
	ChatID         uuid.UUID `json:"chat_id"`
	ChatName       string    `json:"chat_name"`
	ChatKind       string    `json:"chat_kind"`
	Direction      string    `json:"direction,omitempty"`
	SenderName     *string   `json:"sender_name,omitempty"`
	Timestamp      time.Time `json:"timestamp"`
	Text           *string   `json:"text"`
	AttachmentType *string   `json:"attachment_type"`
	Unavailable    bool      `json:"unavailable"`
}

type mcpTimeLine struct {
	device, owner, epoch uuid.UUID
	revision             int64
}

func mcpTimeCurrentLine(ctx context.Context, tx pgx.Tx, actor MCPChatActor) (mcpTimeLine, error) {
	var l mcpTimeLine
	err := tx.QueryRow(ctx, `SELECT l.device_id,l.owner_id,l.epoch_id,l.line_revision
		FROM mcp_selected_chat_lines l JOIN mcp_active_direct_chat_grants g USING(account_id,client_id)
		WHERE l.account_id=$1 AND l.client_id=$2 AND g.user_id=$3 AND g.session_id=$4
		AND 'mcp:read'=ANY(string_to_array(g.scope,' '))`, actor.Account, actor.Client, actor.User, actor.Session).
		Scan(&l.device, &l.owner, &l.epoch, &l.revision)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrMCPTimeLine
	}
	return l, err
}

func (r *Repositories) MCPChatMessagesByTime(ctx context.Context, actor MCPChatActor, groups bool, q MCPTimeQuery) (*MCPTimePage, error) {
	if q.Page == 0 {
		q.Page = 1
	}
	if q.Page < 1 || (q.QueryID == uuid.Nil && q.Page != 1) {
		return nil, ErrMCPTimePage
	}
	if q.QueryID == uuid.Nil {
		created, err := r.mcpTimeCreate(ctx, actor, groups, q)
		if err != nil {
			return nil, err
		}
		// Retention uses a fresh read-committed statement. Another creation can
		// skip this sweep; cancellation is retried on the next request.
		_, _ = r.DB().Exec(ctx, `DELETE FROM mcp_time_queries q USING (
			SELECT account_id,id FROM mcp_time_queries WHERE account_id=$1 AND expires_at<=now()
			ORDER BY expires_at LIMIT 16 FOR UPDATE SKIP LOCKED
		) expired WHERE q.account_id=expired.account_id AND q.id=expired.id`, actor.Account)
		q = MCPTimeQuery{QueryID: created.QueryID, Page: 1}
	} else if !q.From.IsZero() || q.Kind != "" || q.ChatIDs != nil || q.PageSize != 0 {
		return nil, ErrMCPTimeFilter
	}
	// Even the first page must see revocations or deletes committed while a
	// long initial period was being materialized.
	tx, err := r.DB().BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	page, line, err := mcpTimeContinue(ctx, tx, actor, groups, q)
	if errors.Is(err, ErrMCPTimeQueryInvalidated) {
		// Make loss of access permanent for this ID, even if access is restored.
		if _, delErr := tx.Exec(ctx, `DELETE FROM mcp_time_queries WHERE account_id=$1 AND client_id=$2 AND user_id=$3 AND session_id=$4 AND id=$5`,
			actor.Account, actor.Client, actor.User, actor.Session, q.QueryID); delErr != nil {
			var pgErr *pgconn.PgError
			if errors.As(delErr, &pgErr) && pgErr.Code == "40001" {
				// A concurrent invalidation or expiry sweep removed the same header.
				return nil, ErrMCPTimeQueryInvalidated
			}
			return nil, delErr
		}
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return nil, commitErr
		}
	}
	if err != nil {
		return nil, err
	}
	if page.TotalMessages > 0 {
		page.TotalPages = 1 + (page.TotalMessages-1)/page.PageSize
	}
	if (page.TotalPages == 0 && page.Page != 1) || (page.TotalPages != 0 && page.Page > page.TotalPages) {
		return nil, ErrMCPTimePage
	}
	page.Messages = []MCPTimeMessage{}
	if page.TotalMessages > 0 {
		if err = mcpTimeReadPage(ctx, tx, actor.Account, line, groups, page); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return page, nil
}

func (r *Repositories) mcpTimeCreate(ctx context.Context, actor MCPChatActor, groups bool, q MCPTimeQuery) (*MCPTimePage, error) {
	if q.Kind == "" {
		q.Kind = "all"
	}
	if q.PageSize == 0 {
		q.PageSize = 50
	}
	if (q.Kind != "all" && q.Kind != "direct" && q.Kind != "group") || q.PageSize < 1 || q.PageSize > 50 {
		return nil, ErrMCPTimeFilter
	}
	tx, err := r.DB().BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	line, err := mcpTimeCurrentLine(ctx, tx, actor)
	if err != nil {
		return nil, err
	}
	page := &MCPTimePage{QueryID: uuid.New(), PageSize: q.PageSize, Page: 1, From: q.From.UTC()}
	// transaction_timestamp also anchors row visibility and the upper boundary.
	if err := tx.QueryRow(ctx, `SELECT transaction_timestamp()`).Scan(&page.To); err != nil {
		return nil, err
	}
	page.To = page.To.UTC()
	if q.From.IsZero() || q.From.After(page.To) {
		return nil, ErrMCPTimeFilter
	}
	if q.ChatIDs != nil {
		var visible bool
		err := tx.QueryRow(ctx, mcpTimeChatsVisibleSQL, actor.Account, line.device, line.owner, groups, q.ChatIDs).Scan(&visible)
		if err != nil {
			return nil, err
		}
		if !visible {
			return nil, ErrMCPTimeFilter
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO mcp_time_queries(id,account_id,client_id,user_id,session_id,
		device_id,owner_id,epoch_id,line_revision,from_rfc3339,to_at,expires_at,page_size)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$11::timestamptz+interval '30 minutes',$12)`,
		page.QueryID, actor.Account, actor.Client, actor.User, actor.Session, line.device, line.owner, line.epoch, line.revision,
		page.From.Format(time.RFC3339Nano), page.To, q.PageSize)
	if err != nil {
		return nil, err
	}

	// PostgreSQL ranks the complete selection once. Only references enter the
	// snapshot. The primary key can seek directly to page N by ordinal.
	tag, err := tx.Exec(ctx, `INSERT INTO mcp_time_query_items(account_id,query_id,ordinal,message_id,chat_id,message_time)
		SELECT $1,$9,row_number() OVER (ORDER BY candidate.timestamp DESC,candidate.id DESC),
			candidate.id,candidate.chat_id,candidate.timestamp FROM (`+mcpTimeSelectionSQL+`) candidate`,
		actor.Account, line.device, line.owner, groups, q.ChatIDs, q.Kind, messageWindowSQLTime(q.From), page.To, page.QueryID)
	if err != nil {
		return nil, err
	}
	page.TotalMessages = int(tag.RowsAffected())
	_, err = tx.Exec(ctx, `UPDATE mcp_time_queries SET total_messages=$3,included_chat_ids=ARRAY(
		SELECT chat_id FROM mcp_time_query_items WHERE account_id=$1 AND query_id=$2
		UNION SELECT unnest($4::uuid[])
	) WHERE account_id=$1 AND id=$2`, actor.Account, page.QueryID, page.TotalMessages, q.ChatIDs)
	if err != nil {
		return nil, err
	}
	return page, tx.Commit(ctx)
}

func mcpTimeContinue(ctx context.Context, tx pgx.Tx, actor MCPChatActor, groups bool, q MCPTimeQuery) (*MCPTimePage, mcpTimeLine, error) {
	page := &MCPTimePage{QueryID: q.QueryID, Page: q.Page}
	var line mcpTimeLine
	var from string
	err := tx.QueryRow(ctx, `SELECT device_id,owner_id,epoch_id,line_revision,from_rfc3339,to_at,page_size,total_messages
		FROM mcp_time_queries WHERE account_id=$1 AND client_id=$2 AND user_id=$3 AND session_id=$4 AND id=$5 AND expires_at>now()`,
		actor.Account, actor.Client, actor.User, actor.Session, q.QueryID).
		Scan(&line.device, &line.owner, &line.epoch, &line.revision, &from, &page.To, &page.PageSize, &page.TotalMessages)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, line, ErrMCPTimeQueryUnavailable
	}
	if err != nil {
		return nil, line, err
	}
	current, err := mcpTimeCurrentLine(ctx, tx, actor)
	if errors.Is(err, ErrMCPTimeLine) || (err == nil && current != line) {
		return nil, line, ErrMCPTimeQueryInvalidated
	}
	if err != nil {
		return nil, line, err
	}
	var visible bool
	err = tx.QueryRow(ctx, mcpTimeSnapshotVisibleSQL, actor.Account, line.device, line.owner, groups, page.QueryID).Scan(&visible)
	if err != nil {
		return nil, line, err
	}
	if !visible {
		return nil, line, ErrMCPTimeQueryInvalidated
	}
	page.From, err = time.Parse(time.RFC3339Nano, from)
	page.To = page.To.UTC()
	return page, line, err
}

var mcpTimePhoneLabel = regexp.MustCompile(`^(?:[+().[:space:]-]*[0-9]){7,}[+().[:space:]-]*$`)

func mcpTimeDisplayName(candidates []*string) string {
	for _, raw := range candidates {
		if raw == nil {
			continue
		}
		name := strings.TrimSpace(*raw)
		jid := strings.ToLower(name)
		if name != "" && !strings.Contains(jid, "@s.whatsapp.net") && !strings.Contains(jid, "@lid") && !strings.Contains(jid, "@g.us") && !mcpTimePhoneLabel.MatchString(name) {
			return name
		}
	}
	return ""
}

func mcpTimeReadPage(ctx context.Context, tx pgx.Tx, account uuid.UUID, line mcpTimeLine, groups bool, page *MCPTimePage) error {
	start := (int64(page.Page)-1)*int64(page.PageSize) + 1
	rows, err := tx.Query(ctx, mcpTimePageSQL, account, line.device, line.owner, groups, page.QueryID, start, start+int64(page.PageSize)-1)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var m MCPTimeMessage
		var group bool
		var direction *string
		var chatNames, senderNames []*string
		if err = rows.Scan(&m.ID, &m.ChatID, &chatNames, &group, &m.Timestamp, &m.Unavailable, &direction, &senderNames, &m.Text, &m.AttachmentType); err != nil {
			return err
		}
		m.Timestamp = m.Timestamp.UTC()
		m.ChatKind = "direct"
		if group {
			m.ChatKind = "group"
		}
		m.ChatName = mcpTimeDisplayName(chatNames)
		if direction != nil {
			m.Direction = *direction
			name := mcpTimeDisplayName(senderNames)
			if name == "" && m.Direction == "incoming" && !group {
				name = m.ChatName
			}
			if name != "" {
				m.SenderName = &name
			}
		}
		if m.ChatName == "" {
			m.ChatName = "Conversación"
			if group {
				m.ChatName = "Grupo"
			}
		}
		page.Messages = append(page.Messages, m)
	}
	return rows.Err()
}
