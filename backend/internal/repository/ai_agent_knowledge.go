package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

// The selector and the response resolver share this deliberately narrow
// projection. Descriptions, recipients, tags, activity and notes stay in CRM.
type agentEventDate struct {
	ID       string     `json:"-"`
	StartsAt time.Time  `json:"starts_at"`
	EndsAt   *time.Time `json:"ends_at,omitempty"`
}
type AIAgentEvent struct {
	Dates     []agentEventDate `json:"session_dates,omitempty"`
	ID        string           `json:"id,omitempty"`
	Name      string           `json:"name"`
	EventDate time.Time        `json:"event_date"`
	EventEnd  *time.Time       `json:"event_end,omitempty"`
	Location  string           `json:"location,omitempty"`
	Started   bool             `json:"started,omitempty"`
}

// The released editor currently has one explicit business timezone.
var aiLima = func() *time.Location {
	z, err := time.LoadLocation("America/Lima")
	if err != nil {
		return time.FixedZone("America/Lima", -5*3600)
	}
	return z
}()

func agentEventIDs(input []string) ([]uuid.UUID, error) {
	if len(input) > 12 {
		return nil, ErrAIBotConflict
	}
	ids := make([]uuid.UUID, 0, len(input))
	seen := map[uuid.UUID]bool{}
	for _, raw := range input {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil || id.String() != raw || seen[id] {
			return nil, ErrAIBotConflict
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids, nil
}

// Reject links to another account, but allow an already-ended event to
// remain in a draft. Its public data will not enter active knowledge.
func checkAgentEvents(ctx context.Context, tx pgx.Tx, account uuid.UUID, selected []string) error {
	if len(selected) == 0 {
		return nil
	}
	ids, err := agentEventIDs(selected)
	if err != nil {
		return err
	}
	var count int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM events WHERE account_id=$1 AND id=ANY($2::uuid[])`, account, ids).Scan(&count); err != nil {
		return err
	}
	if count != len(ids) {
		return ErrAIBotConflict
	}
	return nil
}

func (r *BotRepository) AIAgentEvents(ctx context.Context, actor AIBotActor, search string, ids []string) ([]AIAgentEvent, error) {
	if ok, err := r.CanManageAI(ctx, actor); err != nil {
		return nil, err
	} else if !ok {
		return nil, ErrAIBotDenied
	}
	return agentEvents(ctx, r.db, actor.Account, search, ids, time.Now())
}

func agentEvents(ctx context.Context, q aiBotControlQuery, account uuid.UUID, search string, selected []string, now time.Time) ([]AIAgentEvent, error) {
	ids, err := agentEventIDs(selected)
	if err != nil {
		return nil, err
	}
	// Keep the hot path indexable by (account_id,id) even after PostgreSQL
	// promotes the prepared statement to a generic plan.
	const active = `SELECT id::text,name,event_date,event_end,coalesce(location,''),session_dates
        FROM events WHERE account_id=$1 AND status='active' AND event_date IS NOT NULL
          AND coalesce(event_end,event_date)>$2::timestamptz AND (event_end IS NULL OR event_end>=event_date)`
	const ordered = ` ORDER BY event_date,id LIMIT 25`
	var rows pgx.Rows
	if len(ids) > 0 {
		rows, err = q.Query(ctx, active+` AND id=ANY($3::uuid[])`+ordered, account, now, ids)
	} else {
		rows, err = q.Query(ctx, active+` AND ($3::text='' OR strpos(lower(name),lower($3::text))>0)`+ordered, account, now, strings.TrimSpace(search))
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]AIAgentEvent, 0, 12)
	for rows.Next() {
		var e AIAgentEvent
		var dates []domain.EventSession
		if err = rows.Scan(&e.ID, &e.Name, &e.EventDate, &e.EventEnd, &e.Location, &dates); err != nil {
			return nil, err
		}
		e.Name = strings.TrimSpace(e.Name)
		e.Location = strings.TrimSpace(e.Location)
		if e.Name == "" || !domain.SafeAIBotText(e.Name, 255) || !domain.SafeAIBotText(e.Location, 500) {
			continue
		}
		// Descriptions and identifiers stay out of the public knowledge.
		// An interval spanning sparse dates must never imply a continuous event.
		if len(dates) > 0 {
			for _, d := range dates {
				if !d.StartsAt.After(now) && (d.EndsAt == nil || !d.EndsAt.After(now)) {
					continue
				}
				slot := agentEventDate{ID: d.ID.String(), StartsAt: d.StartsAt.In(aiLima)}
				if d.EndsAt != nil {
					end := d.EndsAt.In(aiLima)
					slot.EndsAt = &end
				}
				e.Dates = append(e.Dates, slot)
			}
			if len(e.Dates) == 0 {
				continue
			}
			e.EventDate, e.EventEnd = e.Dates[0].StartsAt, e.Dates[0].EndsAt
		}
		e.EventDate = e.EventDate.In(aiLima)
		e.Started = !now.Before(e.EventDate)
		if e.EventEnd != nil {
			end := e.EventEnd.In(aiLima)
			e.EventEnd = &end
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

func aiDigest(input []byte) string {
	hash := sha256.Sum256(input)
	return hex.EncodeToString(hash[:])
}

// Evaluate on the server for trials, live requests and again at the physical
// send boundary. A midnight cutoff, cancellation, reschedule or location edit
// still invalidates an in-flight answer. Only the historical read can
// match an earlier day, and only with identical resolved knowledge.
func resolveAgentKnowledge(ctx context.Context, q aiBotControlQuery, account uuid.UUID, p *domain.AIBotProfile, now time.Time) ([]AIAgentEvent, string, error) {
	events, versions, err := resolveAgentSnapshot(ctx, q, account, p, now, false)
	if err != nil {
		return nil, "", err
	}
	return events, versions[0], nil
}

// The first stamp is today's exact version for sending. Recompute past
// stamps from today's eligible data only. Never load archived content,
// relax the live send gate or change what is stored in the database.
func resolveAgentSnapshot(ctx context.Context, q aiBotControlQuery, account uuid.UUID, p *domain.AIBotProfile, now time.Time, includePast bool) ([]AIAgentEvent, []string, error) {
	events := []AIAgentEvent{}
	if len(p.EventIDs) > 0 {
		var err error
		events, err = agentEvents(ctx, q, account, "", p.EventIDs, now)
		if err != nil {
			return nil, nil, err
		}
	}
	day := now.In(aiLima).Format(time.DateOnly)
	conv := &p.RuntimeConversation
	conv.Today = day
	conv.Sessions = nil
	for _, slot := range p.Sessions {
		at, err := time.Parse(time.RFC3339, slot.StartsAt)
		if !slot.Disabled && err == nil && at.After(now) {
			slot.StartsAt = at.In(aiLima).Format(time.RFC3339)
			conv.Sessions = append(conv.Sessions, slot)
		}
	}
	type article struct {
		Title      string `json:"title"`
		Text       string `json:"text"`
		MediaIndex int    `json:"media_index,omitempty"`
		SendWhen   string `json:"send_when,omitempty"`
	}
	data := struct {
		Today    string         `json:"today_lima"`
		Articles []article      `json:"articles"`
		Events   []AIAgentEvent `json:"events"`
	}{day, []article{}, []AIAgentEvent{}}
	p.RuntimeImageIDs = nil
	for _, a := range p.Articles {
		if !a.Disabled && a.From <= day && (a.Until == "" || a.Until >= day) {
			entry := article{Title: a.Title, Text: a.Text}
			if a.ImageID != "" {
				p.RuntimeImageIDs = append(p.RuntimeImageIDs, a.ImageID)
				entry.MediaIndex = len(p.RuntimeImageIDs)
				entry.SendWhen = a.SendWhen
			}
			data.Articles = append(data.Articles, entry)
		}
	}
	for _, e := range events {
		if len(e.Dates) > 0 {
			for _, d := range e.Dates {
				if d.StartsAt.After(now) {
					conv.Sessions = append(conv.Sessions, domain.AIAgentSession{
						ID: d.ID, ActivityID: "event/" + e.ID, Title: e.Name, Location: e.Location, StartsAt: d.StartsAt.Format(time.RFC3339),
					})
				}
			}
		} else if e.EventDate.After(now) {
			conv.Sessions = append(conv.Sessions, domain.AIAgentSession{
				ID: e.ID, ActivityID: "event/" + e.ID, Title: e.Name, Location: e.Location, StartsAt: e.EventDate.Format(time.RFC3339),
			})
		}
		e.ID = ""
		data.Events = append(data.Events, e)
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, nil, err
	}
	p.RuntimeKnowledge = string(raw)
	if len(p.Articles)+len(p.EventIDs)+len(p.Sessions)+len(p.KnowledgeEntries) == 0 {
		return events, []string{""}, nil
	}
	resolved, err := json.Marshal([]any{conv.Sessions, p.KnowledgeEntries})
	if err != nil {
		return nil, nil, err
	}
	// A replacement with identical captions must still invalidate history.
	if len(p.RuntimeImageIDs) > 0 {
		resolved = append(resolved, strings.Join(p.RuntimeImageIDs, ",")...)
	}
	versions := []string{aiDigest(append(raw, resolved...))}
	if includePast {
		local := now.In(aiLima)
		first := local.Add(-time.Duration(p.ContextLimits().Minutes) * time.Minute).Format(time.DateOnly)
		for d := local.AddDate(0, 0, -1); d.Format(time.DateOnly) >= first; d = d.AddDate(0, 0, -1) {
			data.Today = d.Format(time.DateOnly)
			previous, err := json.Marshal(data)
			if err != nil {
				return nil, nil, err
			}
			versions = append(versions, aiDigest(append(previous, resolved...)))
		}
	}
	return events, versions, nil
}
