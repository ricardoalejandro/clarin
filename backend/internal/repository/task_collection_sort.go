package repository

import (
	"errors"
	"fmt"
	"strings"

	"github.com/naperu/clarin/internal/domain"
)

// TaskSort is a presentation choice. The zero value keeps the original
// collection order and its version-one cursors.
type TaskSort struct {
	By        string
	Direction string
}

var ErrTaskCursorStale = errors.New("task ordering changed")

func ParseTaskSort(by, direction string) (TaskSort, error) {
	if direction != "" && direction != "asc" && direction != "desc" {
		return TaskSort{}, errors.New("invalid task sort direction")
	}
	switch by {
	case "", "manual":
		if direction == "desc" {
			return TaskSort{}, errors.New("manual order cannot be reversed")
		}
		return TaskSort{}, nil
	case "priority":
		if direction == "" {
			direction = "desc"
		}
	case "title", "due_at":
		if direction == "" {
			direction = "asc"
		}
	default:
		return TaskSort{}, errors.New("invalid task sort field")
	}
	return TaskSort{By: by, Direction: direction}, nil
}

// Produce a Spanish-friendly key with a deterministic collation even on
// installations without Spanish locales. The client uses the same folds.
const taskTitleKeySQL = `replace(lower(translate(normalize(t.title, NFC),
	'ÁÉÍÓÚÜÑáéíóúü','aeiouuñaeiouu')), 'ñ', 'n~') COLLATE "C"`

const taskPriorityKeySQL = `CASE t.priority WHEN 'urgent' THEN 4 WHEN 'high' THEN 3 WHEN 'medium' THEN 2 WHEN 'low' THEN 1 ELSE 0 END`

const taskStatusKeySQL = `CASE t.status WHEN 'overdue' THEN 0 WHEN 'pending' THEN 1 WHEN 'completed' THEN 2 WHEN 'cancelled' THEN 3 ELSE 4 END`

func taskCursorForSort(task *domain.Task, sort TaskSort) *TaskPageCursor {
	cursor := TaskCursorFromTask(task)
	cursor.Sort = sort
	switch sort.By {
	case "priority":
		cursor.PriorityRank = map[string]int{
			domain.TaskPriorityUrgent: 4, domain.TaskPriorityHigh: 3,
			domain.TaskPriorityMedium: 2, domain.TaskPriorityLow: 1,
		}[task.Priority]
	case "title":
		cursor.AnchorVersion = task.Version
	}
	return cursor
}

// taskPageOrder appends the keyset predicate and its bind values in the same
// place that constructs ORDER BY. Only the primary key reverses direction.
// ID breaks manual position ties across different lists.
func taskPageOrder(sort TaskSort, cursor *TaskPageCursor, titleKey string, where string, args []any) (string, string, []any) {
	if sort.By == "" {
		order := taskStatusKeySQL + ", t.sort_order ASC, t.due_at ASC NULLS LAST, t.id ASC"
		if cursor == nil {
			return order, where, args
		}
		idx := len(args) + 1
		parts := []string{
			fmt.Sprintf("%s > $%d", taskStatusKeySQL, idx),
			fmt.Sprintf("(%s = $%d AND t.sort_order > $%d)", taskStatusKeySQL, idx, idx+1),
		}
		args = append(args, cursor.StatusRank, cursor.SortOrder)
		if cursor.DueAt == nil {
			parts = append(parts, fmt.Sprintf("(%s = $%d AND t.sort_order = $%d AND t.due_at IS NULL AND t.id > $%d)", taskStatusKeySQL, idx, idx+1, idx+2))
			args = append(args, cursor.ID)
		} else {
			parts = append(parts, fmt.Sprintf("(%s = $%d AND t.sort_order = $%d AND (t.due_at > $%d::timestamptz OR t.due_at IS NULL OR (t.due_at = $%d::timestamptz AND t.id > $%d)))", taskStatusKeySQL, idx, idx+1, idx+2, idx+2, idx+3))
			args = append(args, cursor.DueAt.UTC(), cursor.ID)
		}
		return order, where + " AND (" + strings.Join(parts, " OR ") + ")", args
	}

	key := taskPriorityKeySQL
	switch sort.By {
	case "due_at":
		key = "t.due_at"
	case "title":
		key = taskTitleKeySQL
	}
	direction, after := "ASC", ">"
	if sort.Direction == "desc" {
		direction, after = "DESC", "<"
	}
	order := key + " " + direction + " NULLS LAST, t.sort_order ASC, t.id ASC"
	if cursor == nil {
		return order, where, args
	}
	idx := len(args) + 1
	tie := fmt.Sprintf("(t.sort_order, t.id) > ($%d, $%d)", idx, idx+1)
	args = append(args, cursor.SortOrder, cursor.ID)
	var value any = cursor.PriorityRank
	switch sort.By {
	case "title":
		value = titleKey
	case "due_at":
		if cursor.DueAt == nil {
			return order, where + " AND t.due_at IS NULL AND " + tie, args
		}
		value = cursor.DueAt.UTC()
	}
	seek := fmt.Sprintf("%s %s $%d OR (%s = $%d AND %s)", key, after, idx+2, key, idx+2, tie)
	if sort.By == "due_at" {
		seek += " OR t.due_at IS NULL"
	}
	return order, where + " AND (" + seek + ")", append(args, value)
}
