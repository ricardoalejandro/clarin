package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var ErrUnsafeMembershipRollout = errors.New("automatic rollout cannot deactivate or reactivate participants")

type MembershipRollout struct {
	Mode        string         `json:"mode"`
	Events      []RolloutEvent `json:"events"`
	Fingerprint string         `json:"fingerprint"`
	Enabled     bool           `json:"enabled"`
}

type RolloutEvent struct {
	EventID uuid.UUID `json:"event_id"`
	EventMembershipImpact
}

// A rollout changes the policy once, including for accounts with no events.
// Let the existing periodic worker perform enrollment so each change uses the
// normal audit, cache invalidation and account-scoped WebSocket notification.
func (r *EventRepository) EnableAutomaticMembership(ctx context.Context, accountID uuid.UUID, confirmation string) (MembershipRollout, error) {
	var empty MembershipRollout
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	if confirmation != "" {
		opts = pgx.TxOptions{IsoLevel: pgx.Serializable}
	}
	tx, err := r.db.BeginTx(ctx, opts)
	if err != nil {
		return empty, err
	}
	defer tx.Rollback(ctx)
	if confirmation != "" {
		// A blocking lock can outlive this transaction's original snapshot.
		// Require another review instead of applying from that old snapshot.
		var locked bool
		if err = tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtext($1::text))", accountID).Scan(&locked); err != nil {
			return empty, err
		}
		if !locked {
			return empty, ErrEventRulePreviewStale
		}
	}
	var updated time.Time
	review := MembershipRollout{Events: []RolloutEvent{}}
	err = tx.QueryRow(ctx, `
		SELECT p.mode,p.updated_at FROM event_membership_policy_state p
		JOIN accounts a ON a.id=p.account_id WHERE a.id=$1 AND a.is_active
	`, accountID).Scan(&review.Mode, &updated)
	if err != nil {
		return empty, err
	}
	if review.Mode == "strict" {
		return review, nil
	}
	if review.Mode != "audit_only" {
		return empty, errors.New("unexpected account policy")
	}
	rows, err := tx.Query(ctx, `
		SELECT e.id,e.rule_revision,e.tag_formula_type,e.tag_formula_mode,e.tag_formula,
		  COALESCE(array_agg(et.tag_id ORDER BY et.tag_id) FILTER (WHERE NOT et.negate),'{}'::uuid[]),
		  COALESCE(array_agg(et.tag_id ORDER BY et.tag_id) FILTER (WHERE et.negate),'{}'::uuid[])
		FROM events e LEFT JOIN event_tags et ON et.event_id=e.id
		WHERE e.account_id=$1 AND e.status='active'
		  AND (et.event_id IS NOT NULL OR (e.tag_formula_type='advanced' AND btrim(e.tag_formula)<>''))
		GROUP BY e.id ORDER BY e.id
	`, accountID)
	if err != nil {
		return empty, err
	}
	type rule struct {
		id       uuid.UUID
		revision int64
		cfg      EventRuleConfig
	}
	rules, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (rule, error) {
		var x rule
		err := row.Scan(&x.id, &x.revision, &x.cfg.FormulaType, &x.cfg.FormulaMode, &x.cfg.Formula, &x.cfg.Includes, &x.cfg.Excludes)
		return x, err
	})
	if err != nil {
		return empty, err
	}
	for _, x := range rules {
		cfg := normalizeRuleConfig(x.cfg)
		matched, err := queryMatchedContactIDs(ctx, tx, accountID, cfg)
		if err != nil {
			return empty, err
		}
		impact, err := previewMembershipTx(ctx, tx, accountID, x.id, cfg, matched, x.revision, "active")
		if err != nil {
			return empty, err
		}
		review.Events = append(review.Events, RolloutEvent{EventID: x.id, EventMembershipImpact: impact})
	}
	payload, err := json.Marshal([]any{accountID, updated.UTC(), review})
	if err != nil {
		return empty, err
	}
	sum := sha256.Sum256(payload)
	review.Fingerprint = hex.EncodeToString(sum[:])
	if confirmation == "" {
		return review, nil
	}
	if confirmation != review.Fingerprint {
		return empty, ErrEventRulePreviewStale
	}
	for _, impact := range review.Events {
		if impact.Activated != 0 || impact.Deactivated != 0 {
			return empty, ErrUnsafeMembershipRollout
		}
	}
	result, err := tx.Exec(ctx, `
		UPDATE event_membership_policy_state
		SET mode='strict',audited_at=now(),enabled_at=now(),enabled_by=NULL,updated_at=now()
		WHERE account_id=$1 AND mode='audit_only' AND updated_at=$2
	`, accountID, updated)
	if err != nil {
		return empty, err
	}
	if result.RowsAffected() != 1 {
		return empty, ErrEventRulePreviewStale
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO crm_audit_events(account_id,category,action,actor_type,source,before_state,after_state,metadata)
		VALUES ($1,'event_membership_policy','enabled','system','event_membership_cli',
		'{"mode":"audit_only"}','{"mode":"strict"}',jsonb_build_object('preview',$2::text,'events',$3::int))
	`, accountID, confirmation, len(review.Events)); err != nil {
		return empty, err
	}
	if err := tx.Commit(ctx); err != nil {
		return empty, err
	}
	review.Mode, review.Enabled = "strict", true
	return review, nil
}
