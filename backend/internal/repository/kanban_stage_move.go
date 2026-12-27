package repository

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

var ErrKanbanConflict = errors.New("el tablero cambió, revisa el movimiento")

// KanbanMove is built server-side. Where is the same parameterized predicate
// used for loading this board, including any active search and tag filters.
type KanbanMove struct {
	AccountID, ActorID                 uuid.UUID
	EventID, PipelineID, Target        *uuid.UUID
	Where                              string
	Args                               []any
	Selection                          map[uuid.UUID]*uuid.UUID
	Scope, OperationID, Review, Reason string
	Preview                            bool
}

type KanbanResult struct {
	Matched    int         `json:"matched"`
	Count      int         `json:"count"`
	Reopened   int         `json:"reopened"`
	StageID    *uuid.UUID  `json:"stage_id"`
	StageName  string      `json:"stage_name"`
	StageColor string      `json:"stage_color"`
	StageType  string      `json:"stage_type"`
	Review     string      `json:"review,omitempty"`
	IDs        []uuid.UUID `json:"-"`
}

func sameKanbanStage(a, b *uuid.UUID) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// A preview does not persist a selection. The actor-bound review covers the
// exact, ordered row identities, versions and destination. Re-evaluate it under
// locks before committing. Even a same-count replacement invalidates review.
func (r *Repositories) MoveKanban(ctx context.Context, m KanbanMove, signingKey []byte) (KanbanResult, error) {
	var result KanbanResult
	if m.AccountID == uuid.Nil || m.ActorID == uuid.Nil || len(signingKey) == 0 || m.Where == "" || len(m.Args) == 0 ||
		(m.EventID == nil) == (m.PipelineID == nil) || (m.Scope == "selection") != (len(m.Selection) > 0) {
		return result, ErrKanbanConflict
	}

	var tx pgx.Tx
	var err error
	if m.EventID != nil {
		tx, err = r.Participant.beginWritableEventParticipantMutation(ctx, m.AccountID, *m.EventID)
	} else {
		tx, err = r.db.Begin(ctx)
	}
	if err != nil {
		return result, err
	}
	defer tx.Rollback(ctx)
	result.StageID = m.Target
	result.StageName = "Sin etapa"
	result.StageType = domain.PipelineStageTypeActive
	var query string
	if m.EventID != nil {
		if m.Target != nil {
			err = tx.QueryRow(ctx, `SELECT s.name,s.color FROM events e JOIN event_pipeline_stages s ON s.pipeline_id=e.pipeline_id
				WHERE e.account_id=$1 AND e.id=$2 AND s.id=$3 FOR SHARE OF s`, m.AccountID, *m.EventID, *m.Target).Scan(&result.StageName, &result.StageColor)
			if errors.Is(err, pgx.ErrNoRows) {
				return result, ErrEventStageMismatch
			}
			if err != nil {
				return result, err
			}
		}
		query = fmt.Sprintf(`SELECT p.id,p.stage_id,p.updated_at,''::text
			FROM event_participants p
			JOIN events event_scope ON event_scope.id=p.event_id
			LEFT JOIN leads l ON l.id=p.lead_id AND l.account_id=event_scope.account_id
			LEFT JOIN contacts contact ON contact.id=COALESCE(p.contact_id,l.contact_id) AND contact.account_id=event_scope.account_id
			WHERE (%s) AND event_scope.account_id=$%d AND p.event_id=$%d AND p.membership_state='active' ORDER BY p.id`,
			m.Where, len(m.Args)+1, len(m.Args)+2)
		m.Args = append(m.Args, m.AccountID, *m.EventID)
		if !m.Preview {
			query += " FOR UPDATE OF p"
		}
	} else {
		if err = requireLeadPolicyTx(ctx, tx, m.AccountID); err != nil {
			return result, err
		}
		if m.Target != nil {
			err = tx.QueryRow(ctx, `SELECT ps.name,ps.color,ps.stage_type FROM pipeline_stages ps JOIN pipelines pipe ON pipe.id=ps.pipeline_id
				WHERE pipe.account_id=$1 AND pipe.id=$2 AND ps.id=$3 FOR SHARE OF ps`, m.AccountID, *m.PipelineID, *m.Target).Scan(&result.StageName, &result.StageColor, &result.StageType)
		} else {
			var id uuid.UUID
			err = tx.QueryRow(ctx, `SELECT id FROM pipelines WHERE account_id=$1 AND id=$2 FOR SHARE`, m.AccountID, *m.PipelineID).Scan(&id)
		}
		if err != nil {
			return result, err
		}
		query = fmt.Sprintf(`SELECT l.id,l.stage_id,l.updated_at,l.status FROM leads l
			JOIN contacts c ON c.id=l.contact_id AND c.account_id=l.account_id
			WHERE (%s) AND l.account_id=$%d AND l.pipeline_id=$%d AND l.deleted_at IS NULL ORDER BY l.id`,
			m.Where, len(m.Args)+1, len(m.Args)+2)
		m.Args = append(m.Args, m.AccountID, *m.PipelineID)
		if !m.Preview {
			query += " FOR UPDATE OF l"
		}
	}

	digest := hmac.New(sha256.New, signingKey)
	fmt.Fprintf(digest, "kanban/v1/%s/%s/%v/%v/%s/%s/%v/%s/%q\n", m.AccountID, m.ActorID, m.EventID, m.PipelineID, m.Scope, m.OperationID, m.Target, result.StageType, result.StageName)
	rows, err := tx.Query(ctx, query, m.Args...)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var stage *uuid.UUID
		var updated time.Time
		var status string
		if err = rows.Scan(&id, &stage, &updated, &status); err != nil {
			return result, err
		}
		if m.Scope == "selection" {
			if expected, ok := m.Selection[id]; !ok || !sameKanbanStage(expected, stage) {
				return result, ErrKanbanConflict
			}
		}
		result.Matched++
		fmt.Fprintf(digest, "%s/%v/%d/%s\n", id, stage, updated.UnixMicro(), status)
		if sameKanbanStage(stage, m.Target) {
			continue
		}
		if m.EventID == nil {
			if status != domain.LeadStatusOpen && status != domain.LeadStatusLost && status != domain.LeadStatusWon {
				return result, ErrKanbanConflict
			}
			if status != domain.LeadStatusOpen && result.StageType == domain.PipelineStageTypeActive {
				result.Reopened++
			}
		}
		result.Count++
		if !m.Preview {
			result.IDs = append(result.IDs, id)
		}
	}
	if err = rows.Err(); err != nil {
		return result, err
	}
	if m.Scope == "selection" && result.Matched != len(m.Selection) {
		return result, ErrKanbanConflict
	}
	token := hex.EncodeToString(digest.Sum(nil))
	if m.Preview {
		result.Review = token
		return result, nil
	}
	// Only explicit drags of active cards between active stages are direct.
	if result.Count == 0 || (m.Review != "" || m.Scope != "selection" || result.Reopened > 0 || result.StageType != domain.PipelineStageTypeActive) && !hmac.Equal([]byte(m.Review), []byte(token)) {
		return result, ErrKanbanConflict
	}
	if m.EventID != nil {
		tag, err := tx.Exec(ctx, `UPDATE event_participants SET stage_id=$1,updated_at=NOW()
			WHERE event_id=$2 AND membership_state='active' AND id=ANY($3::uuid[]) AND stage_id IS DISTINCT FROM $1::uuid`, m.Target, *m.EventID, result.IDs)
		if err != nil {
			return result, err
		}
		if tag.RowsAffected() != int64(result.Count) {
			return result, ErrKanbanConflict
		}
	} else {
		status := domain.LeadStatusOpen
		reason := strings.TrimSpace(m.Reason)
		switch result.StageType {
		case domain.PipelineStageTypeActive:
			reason = ""
		case domain.PipelineStageTypeWon:
			status = domain.LeadStatusWon
		case domain.PipelineStageTypeLost:
			status = domain.LeadStatusLost
			if reason == "" {
				return result, ErrLostReasonRequired
			}
		default:
			return result, ErrKanbanConflict
		}
		tag, err := tx.Exec(ctx, `UPDATE leads SET stage_id=$1::uuid,status=$2::text,close_reason=$3,
			closed_at=CASE WHEN $2::text='open' THEN NULL ELSE NOW() END,
			closed_by=CASE WHEN $2::text='open' THEN NULL ELSE $4::uuid END,updated_at=NOW()
			WHERE account_id=$5 AND pipeline_id=$6 AND id=ANY($7::uuid[]) AND deleted_at IS NULL AND stage_id IS DISTINCT FROM $1::uuid`,
			m.Target, status, reason, m.ActorID, m.AccountID, *m.PipelineID, result.IDs)
		if err != nil {
			return result, err
		}
		if tag.RowsAffected() != int64(result.Count) {
			return result, ErrKanbanConflict
		}
	}
	return result, tx.Commit(ctx)
}
