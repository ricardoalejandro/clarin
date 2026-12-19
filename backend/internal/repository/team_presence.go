package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type TeamPresenceSample struct {
	AccountID      uuid.UUID
	UserID         uuid.UUID
	ObservedAt     time.Time
	LastActivityAt time.Time
	Active         bool
}

// A sample is idempotent even if another tab, process or delayed write marks
// the same minute. The membership check also covers a revoke during WS close.
func (r *Repositories) RecordTeamPresence(ctx context.Context, sample TeamPresenceSample) error {
	_, err := r.db.Exec(ctx, `
		WITH observed AS (SELECT $3::timestamptz AT TIME ZONE 'America/Lima' AS t),
		moment AS (SELECT t::date AS day,
			set_bit(B'0'::bit(1440), floor(extract(epoch FROM t::time) / 60)::integer, 1) AS mask FROM observed)
		INSERT INTO team_presence_days AS p (account_id, user_id, day, connected, active, last_activity_at)
		SELECT ua.account_id, ua.user_id, m.day, m.mask, CASE WHEN $4 THEN m.mask ELSE B'0'::bit(1440) END, $5
		FROM user_accounts ua CROSS JOIN moment m
		WHERE ua.account_id=$1 AND ua.user_id=$2
		ON CONFLICT (account_id, day, user_id) DO UPDATE SET
			connected=p.connected | excluded.connected,
			active=p.active | excluded.active,
			last_activity_at=greatest(p.last_activity_at,excluded.last_activity_at)
	`, sample.AccountID, sample.UserID, sample.ObservedAt, sample.Active, sample.LastActivityAt)
	return err
}

type TeamPresenceSummary struct {
	UserID           uuid.UUID `json:"user_id"`
	Name             string    `json:"name"`
	ConnectedMinutes int       `json:"connected_minutes"`
	ActiveMinutes    int       `json:"active_minutes"`
	LastActivityAt   time.Time `json:"last_activity_at"`
}

type TeamLastInteraction struct {
	UserID         uuid.UUID
	Name           string
	LastActivityAt time.Time
}

// Only the roster dialog needs this projection. Join from visible observations
// (never Redis sessions, auth or audit logs) so private logins leave it unchanged.
func (r *Repositories) TeamLastInteractions(ctx context.Context, accountID uuid.UUID) ([]TeamLastInteraction, error) {
	rows, err := r.db.Query(ctx, `
		SELECT p.user_id, COALESCE(NULLIF(trim(u.display_name),''),u.username), max(p.last_activity_at)
		FROM team_presence_days p JOIN users u ON u.id=p.user_id
		WHERE p.account_id=$1 AND u.is_active
		GROUP BY p.user_id,u.id
	`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var interactions []TeamLastInteraction
	for rows.Next() {
		var item TeamLastInteraction
		if err := rows.Scan(&item.UserID, &item.Name, &item.LastActivityAt); err != nil {
			return nil, err
		}
		interactions = append(interactions, item)
	}
	return interactions, rows.Err()
}

func (r *Repositories) TeamPresenceReport(ctx context.Context, accountID uuid.UUID, now time.Time, days int) ([]TeamPresenceSummary, error) {
	rows, err := r.db.Query(ctx, `
		WITH local_day AS (SELECT ($2::timestamptz AT TIME ZONE 'America/Lima')::date AS today)
		SELECT p.user_id, COALESCE(NULLIF(trim(u.display_name),''),u.username),
			sum(bit_count(p.connected)), sum(bit_count(p.active)), max(p.last_activity_at)
		FROM team_presence_days p JOIN users u ON u.id=p.user_id CROSS JOIN local_day
		WHERE p.account_id=$1 AND p.day BETWEEN today-($3::int-1) AND today
		GROUP BY p.user_id,u.id
		ORDER BY max(p.last_activity_at) DESC,p.user_id
	`, accountID, now, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	report := []TeamPresenceSummary{}
	for rows.Next() {
		var item TeamPresenceSummary
		if err := rows.Scan(&item.UserID, &item.Name, &item.ConnectedMinutes, &item.ActiveMinutes, &item.LastActivityAt); err != nil {
			return nil, err
		}
		report = append(report, item)
	}
	return report, rows.Err()
}
