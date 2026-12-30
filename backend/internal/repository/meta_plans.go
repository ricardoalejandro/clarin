package repository

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// A plan is part of an operator's private workspace. Membership of a plan
// never grants access to Meta, changes publication state or renews a review.
type MetaPlanBrief struct {
	Name string `json:"name"`
	Goal string `json:"goal,omitempty"`
}

type MetaPlan struct {
	ID       uuid.UUID `json:"id"`
	Revision int64     `json:"revision"`
	MetaPlanBrief
	Created   time.Time  `json:"created_at"`
	Updated   time.Time  `json:"updated_at"`
	Total     int        `json:"total"`
	Social    int        `json:"social"`
	Completed int        `json:"completed"`
	Scheduled int        `json:"scheduled"`
	Attention int        `json:"attention"`
	Drafts    int        `json:"drafts"`
	Pending   int        `json:"pending"`
	Cancelled int        `json:"cancelled"`
	Next      *time.Time `json:"next,omitempty"`
}

type MetaPlanItem struct {
	ID       uuid.UUID `json:"id"`
	Revision int64     `json:"revision"`
}

type MetaPlanChange struct {
	ID       uuid.UUID `json:"id"`
	Revision int64     `json:"revision"`
	Action   string    `json:"action"`
	MetaPlanBrief
	Items []MetaPlanItem `json:"items,omitempty"`
}

// Limit plans first. Each aggregate uses the account/user/plan partial
// index, independently from the recent activity loaded by the browser.
const metaPlanSQL = `WITH page AS MATERIALIZED (
 SELECT id,revision,brief,created_at,updated_at FROM meta_studio_plans
 WHERE account_id=$1 AND user_id=$2 AND ($3::uuid IS NULL OR id=$3)
   AND (created_at,id)<($4::timestamptz,$5) ORDER BY created_at DESC,id DESC LIMIT $6
)
SELECT p.*,stats.* FROM page p CROSS JOIN LATERAL (
 SELECT count(*),count(*) FILTER(WHERE provider='social'),
  count(*) FILTER(WHERE state='completed'),count(*) FILTER(WHERE state='scheduled'),
  count(*) FILTER(WHERE state IN ('failed','unknown')),count(*) FILTER(WHERE state IN ('draft','review')),
  count(*) FILTER(WHERE state IN ('running','waiting','queued')),count(*) FILTER(WHERE state='cancelled'),
  min(scheduled_at) FILTER(WHERE state='scheduled')
 FROM meta_studio_operations WHERE account_id=$1 AND user_id=$2 AND plan_id=p.id
) stats ORDER BY p.created_at DESC,p.id DESC`

func (r MetaStore) scanPlan(a MetaActor, row pgx.Row) (MetaPlan, error) {
	var p MetaPlan
	var sealed []byte
	err := row.Scan(&p.ID, &p.Revision, &sealed, &p.Created, &p.Updated, &p.Total, &p.Social, &p.Completed, &p.Scheduled, &p.Attention, &p.Drafts, &p.Pending, &p.Cancelled, &p.Next)
	if err != nil {
		return p, err
	}
	plain, err := r.Open(a, "plan", p.ID, sealed)
	if err != nil {
		return p, err
	}
	err = json.Unmarshal([]byte(plain), &p.MetaPlanBrief)
	return p, err
}

func (r MetaStore) Plans(ctx context.Context, a MetaActor, limit int, before time.Time, after uuid.UUID) ([]MetaPlan, error) {
	rows, err := r.DB.Query(ctx, metaPlanSQL, a.Account, a.User, nil, before, after, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (MetaPlan, error) { return r.scanPlan(a, row) })
}

func (r MetaStore) PlanPage(ctx context.Context, a MetaActor, id uuid.UUID, limit int, before time.Time, after uuid.UUID) (MetaPlan, []MetaOperation, error) {
	var p MetaPlan
	var items []MetaOperation
	err := pgx.BeginTxFunc(ctx, r.DB, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		p, err = r.scanPlan(a, tx.QueryRow(ctx, metaPlanSQL, a.Account, a.User, id, time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC), uuid.Nil, 1))
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+opColumns+` FROM meta_studio_operations
   WHERE account_id=$1 AND user_id=$2 AND plan_id=$3 AND (updated_at,id)<($4::timestamptz,$5)
   ORDER BY updated_at DESC,id DESC LIMIT $6`, a.Account, a.User, id, before, after, limit)
		if err != nil {
			return err
		}
		items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (MetaOperation, error) {
			var o MetaOperation
			err := row.Scan(o.fields()...)
			return r.withTitle(a, o, err)
		})
		return err
	})
	return p, items, err
}

// Plan revisions are independent from operation revisions. Validate every
// selected operation in the same transaction, in deterministic lock order.
// A concurrent regroup, stale version or ID outside this workspace rolls
// back the entire selection, including a newly created plan.
func (r MetaStore) ChangePlan(ctx context.Context, a MetaActor, change MetaPlanChange) error {
	if change.ID == uuid.Nil || a.User == uuid.Nil || a.Account == uuid.Nil {
		return ErrMetaConflict
	}
	var brief []byte
	if change.Action == "create" || change.Action == "edit" {
		data, err := json.Marshal(change.MetaPlanBrief)
		if err != nil {
			return err
		}
		brief, err = r.Seal(a, "plan", change.ID, string(data))
		if err != nil {
			return err
		}
	}
	return pgx.BeginFunc(ctx, r.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout='3s'"); err != nil {
			return err
		}
		var sql string
		args := []any{a.Account, a.User, change.ID, change.Revision}
		switch change.Action {
		case "create":
			if change.Revision != 0 {
				return ErrMetaConflict
			}
			sql = `INSERT INTO meta_studio_plans(account_id,user_id,id,brief)
       VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`
			args[3] = brief
		case "add", "remove":
			sql = `UPDATE meta_studio_plans SET revision=revision+1,updated_at=now()
       WHERE account_id=$1 AND user_id=$2 AND id=$3 AND revision=$4`
		case "edit":
			sql = `UPDATE meta_studio_plans SET brief=$5,revision=revision+1,updated_at=now()
       WHERE account_id=$1 AND user_id=$2 AND id=$3 AND revision=$4`
			args = append(args, brief)
		case "delete":
			sql = `DELETE FROM meta_studio_plans WHERE account_id=$1 AND user_id=$2 AND id=$3 AND revision=$4
       AND NOT EXISTS(SELECT FROM meta_studio_operations WHERE account_id=$1 AND user_id=$2 AND plan_id=$3)`
		default:
			return ErrMetaConflict
		}
		cmd, err := tx.Exec(ctx, sql, args...)
		if err != nil {
			return err
		}
		if cmd.RowsAffected() != 1 {
			return ErrMetaConflict
		}
		if change.Action == "edit" || change.Action == "delete" {
			return nil
		}
		if len(change.Items) == 0 || len(change.Items) > 100 {
			return ErrMetaConflict
		}
		ids := make([]uuid.UUID, len(change.Items))
		revisions := make([]int64, len(change.Items))
		for i, item := range change.Items {
			ids[i] = item.ID
			revisions[i] = item.Revision
		}
		var from, to *uuid.UUID
		if change.Action == "remove" {
			from = &change.ID
		} else {
			to = &change.ID
		}
		cmd, err = tx.Exec(ctx, `WITH matches AS MATERIALIZED (
      SELECT o.id FROM meta_studio_operations o JOIN unnest($3::uuid[],$4::bigint[]) AS i(id,revision)
       ON o.id=i.id AND o.revision=i.revision
      WHERE o.account_id=$1 AND o.user_id=$2 AND o.plan_id IS NOT DISTINCT FROM $5::uuid
      ORDER BY o.id FOR UPDATE OF o
     )
     UPDATE meta_studio_operations o SET plan_id=$6 FROM matches m
     WHERE o.account_id=$1 AND o.user_id=$2 AND o.id=m.id`, a.Account, a.User, ids, revisions, from, to)
		if err != nil {
			return err
		}
		if cmd.RowsAffected() != int64(len(change.Items)) {
			return ErrMetaConflict
		}
		return nil
	})
}
