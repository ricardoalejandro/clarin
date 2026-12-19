package repository

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestParseTaskSort(t *testing.T) {
	for _, tc := range []struct {
		field, direction string
		want             TaskSort
	}{
		{"", "", TaskSort{}},
		{"manual", "asc", TaskSort{}},
		{"priority", "", TaskSort{By: "priority", Direction: "desc"}},
		{"priority", "asc", TaskSort{By: "priority", Direction: "asc"}},
		{"title", "", TaskSort{By: "title", Direction: "asc"}},
		{"due_at", "desc", TaskSort{By: "due_at", Direction: "desc"}},
	} {
		got, err := ParseTaskSort(tc.field, tc.direction)
		if err != nil || got != tc.want {
			t.Fatalf("%s/%s: got %+v, %v", tc.field, tc.direction, got, err)
		}
	}
	for _, in := range [][2]string{{"title", "ascending"}, {"unknown", "asc"}, {"manual", "desc"}} {
		if _, err := ParseTaskSort(in[0], in[1]); err == nil {
			t.Fatalf("accepted %v", in)
		}
	}
}

func TestTaskSortActorCursor(t *testing.T) {
	f := newTaskIntegrityFixture(t)
	repo, ctx := &TaskRepository{db: f.pool}, context.Background()
	early := time.Date(2027, time.January, 2, 8, 15, 30, 123000, time.UTC)
	late := early.Add(time.Hour)
	records := []struct {
		title, priority string
		due             *time.Time
	}{
		{"Órbita", "medium", nil},
		{"Árbol", "high", &late},
		{"arbo\u0301l", "urgent", &early},
		{"Nube", "urgent", &early},
		{"Ñandú", "low", nil},
	}
	for _, row := range records {
		task := f.task(row.title)
		task.Priority, task.DueAt = row.priority, row.due
		if err := repo.Create(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		field, direction string
		want             []int
	}{
		{"priority", "desc", []int{2, 3, 1, 0, 4}},
		{"priority", "asc", []int{4, 0, 1, 2, 3}},
		{"due_at", "asc", []int{2, 3, 1, 0, 4}},
		{"due_at", "desc", []int{1, 2, 3, 0, 4}},
		{"title", "asc", []int{1, 2, 3, 4, 0}},
		{"title", "desc", []int{0, 4, 3, 1, 2}},
		{"manual", "asc", []int{0, 1, 2, 3, 4}},
	} {
		t.Run(tc.field+"/"+tc.direction, func(t *testing.T) {
			filters := map[string]string{"environment_id": f.environment.String(), "sort_by": tc.field, "sort_direction": tc.direction}
			var cursor *TaskPageCursor
			for index, expected := range tc.want {
				page, count, next, err := repo.GetByAccountForActorCursor(ctx, f.account, f.actor, filters, 1, cursor)
				if err != nil || len(page) != 1 || count != len(records) || page[0].Title != records[expected].title || (next == nil) != (index == len(records)-1) {
					t.Fatalf("index %d: expected %q, got %+v total=%d next=%+v error=%v", index, records[expected].title, page, count, next, err)
				}
				cursor = next
			}
		})
	}
	filters := map[string]string{"sort_by": "title", "environment_id": f.environment.String()}
	_, _, cursor, err := repo.GetByAccountForActorCursor(ctx, f.account, f.actor, filters, 1, nil)
	if err != nil || cursor == nil {
		t.Fatal("missing title cursor", err)
	}
	// An anchor outside the authorized result set must never supply title data.
	filters["search"] = "Nube"
	if _, _, _, err = repo.GetByAccountForActorCursor(ctx, f.account, f.actor, filters, 1, cursor); !errors.Is(err, ErrTaskCursorStale) {
		t.Fatalf("invisible anchor was accepted: %v", err)
	}
	delete(filters, "search")
	filters["sort_direction"] = "desc"
	if _, _, _, err = repo.GetByAccountForActorCursor(ctx, f.account, f.actor, filters, 1, cursor); !errors.Is(err, ErrTaskCursorStale) {
		t.Fatalf("mismatched direction was accepted: %v", err)
	}
}

func TestTaskSortPrecedesPagination(t *testing.T) {
	f := newTaskIntegrityFixture(t)
	repo, ctx := &TaskRepository{db: f.pool}, context.Background()
	if _, err := f.pool.Exec(ctx, `INSERT INTO tasks(account_id,created_by,assigned_to,title,type,priority,status,status_id,list_id,sort_order)
		SELECT $1,$2,$2,'Item '||n,'reminder',CASE WHEN n=53 THEN 'urgent' ELSE 'medium' END,'pending',$3,$4,n*1024
		FROM generate_series(1,53) n`, f.account, f.actor, f.status, f.list); err != nil {
		t.Fatal(err)
	}
	filters := map[string]string{"sort_by": "priority", "list_id": f.list.String()}
	first, total, cursor, err := repo.GetByAccountForActorCursor(ctx, f.account, f.actor, filters, 50, nil)
	if err != nil || len(first) != 50 || total != 53 || cursor == nil || first[0].Title != "Item 53" || first[49].Title != "Item 49" {
		t.Fatalf("first page len=%d total=%d cursor=%+v err=%v", len(first), total, cursor, err)
	}
	last, total, cursor, err := repo.GetByAccountForActorCursor(ctx, f.account, f.actor, filters, 50, cursor)
	if err != nil || len(last) != 3 || total != 53 || cursor != nil || last[0].Title != "Item 50" || last[2].Title != "Item 52" {
		t.Fatalf("last page len=%d total=%d cursor=%+v err=%v", len(last), total, cursor, err)
	}
}
