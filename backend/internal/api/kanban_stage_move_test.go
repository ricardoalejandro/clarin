package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/pkg/config"
)

func TestKanbanScopeDoesNotWiden(t *testing.T) {
	id := uuid.New()
	selected := kanbanSelection{ID: id, StageID: json.RawMessage("null")}
	for _, req := range []kanbanRequest{
		{}, {Scope: "filtered"}, {Scope: "column", Columns: []*uuid.UUID{nil, &id}},
		{Scope: "selection", Items: []kanbanSelection{{ID: id}}},
		{Scope: "selection", Items: []kanbanSelection{selected, selected}},
		{Scope: "selection", Items: []kanbanSelection{selected}, Columns: []*uuid.UUID{nil}},
	} {
		if req.applyScope(&repository.KanbanMove{}) == nil {
			t.Fatalf("ambiguous scope accepted: %v", req)
		}
	}
	m := repository.KanbanMove{Where: "p.event_id=$1", Args: []any{id}, EventID: &id}
	if err := (kanbanRequest{Scope: "column", Columns: []*uuid.UUID{nil}}).applyScope(&m); err != nil || !strings.Contains(m.Where, "p.stage_id IS NULL") || m.Args[2] != true || len(m.Args[1].([]uuid.UUID)) != 0 {
		t.Fatal(m, err)
	}
}

func TestKanbanStageMoveIntegration(t *testing.T) {
	db := newFunctionalIntegrityIntegrationDB(t, "CLARIN_RUN_KANBAN_INTEGRATION", "clarin_kanban_qa_")
	ctx := context.Background()
	account, other, actor, pipe, from, to, lost := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	event, otherEvent, ep, estage := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	check := func(expected int, sql string, args ...any) {
		t.Helper()
		var count int
		if err := db.QueryRow(ctx, sql, args...).Scan(&count); err != nil || count != expected {
			t.Fatalf("count %d, expected %d, %v", count, expected, err)
		}
	}
	exec(`INSERT INTO accounts(id,name) VALUES($1,'QA'),($2,'Other')`, account, other)
	exec(`INSERT INTO users(id,account_id,username,email,password_hash) VALUES($1,$2,'qa','qa@test.invalid','fixture')`, actor, account)
	exec(`INSERT INTO pipelines(id,account_id,name) VALUES($1,$2,'QA')`, pipe, account)
	exec(`INSERT INTO pipeline_stages(id,pipeline_id,name,stage_type,position) VALUES($1,$2,'A','active',0),($3,$2,'B','active',1),($4,$2,'C','lost',2)`, from, pipe, to, lost)
	exec(`INSERT INTO contacts(account_id,jid,name) SELECT $1,n::text || '@test.invalid', CASE WHEN n<=55 THEN 'Demo' ELSE 'Outside' END FROM generate_series(1,56) n`, account)
	exec(`INSERT INTO leads(account_id,contact_id,pipeline_id,stage_id,status,jid,title) SELECT account_id,id,$2,$3,'open',jid,name FROM contacts WHERE account_id=$1`, account, pipe, from)
	exec(`INSERT INTO event_pipelines(id,account_id,name) VALUES($1,$2,'QA')`, ep, account)
	exec(`INSERT INTO event_pipeline_stages(id,pipeline_id,name) VALUES($1,$2,'A')`, estage, ep)
	exec(`INSERT INTO events(id,account_id,name,pipeline_id) VALUES($1,$2,'QA',$3),($4,$5,'Other',NULL)`, event, account, ep, otherEvent, other)
	exec(`INSERT INTO event_participants(event_id,contact_id,name) SELECT $1,id,name FROM contacts WHERE account_id=$2`, event, account)
	s := Server{repos: repository.NewRepositories(db), cfg: &config.Config{JWTSecret: "local-fixture"}}
	s.services = service.NewServices(s.repos, nil, nil)
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error { c.Locals("account_id", account); c.Locals("user_id", actor); return c.Next() })
	app.Get("/leads", s.handleGetLeadsPaginated)
	app.Get("/leads/:stageId", s.handleGetLeadsByStage)
	app.Get("/events/:id", s.handleGetEventParticipantsPaginated)
	app.Get("/events/:id/:stageId", s.handleGetEventParticipantsByStage)
	app.Post("/leads", s.handleKanbanMove(false, true))
	app.Patch("/leads", s.handleKanbanMove(false, false))
	app.Post("/events/:id", s.handleKanbanMove(true, true))
	app.Patch("/events/:id", s.handleBulkUpdateEventParticipantStage)
	call := func(method, path string, body fiber.Map, expected int) repository.KanbanResult {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		response, err := app.Test(req, 10000)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var data struct {
			Result repository.KanbanResult
			Error  string
		}
		if err = json.NewDecoder(response.Body).Decode(&data); err != nil || response.StatusCode != expected {
			t.Fatalf("status %d want %d: %s %v", response.StatusCode, expected, data.Error, err)
		}
		return data.Result
	}
	// Rows intentionally have the same creation timestamp. Pagination must
	// deliver each matching identity exactly once, including the final page.
	checkPages := func(board, stage, query, field string) {
		t.Helper()
		get := func(path string) map[string]any {
			t.Helper()
			res, err := app.Test(httptest.NewRequest("GET", path, nil), 10000)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			var data map[string]any
			if err = json.NewDecoder(res.Body).Decode(&data); err != nil || res.StatusCode != 200 || data["success"] != true {
				t.Fatalf("GET %s %d %v %v", path, res.StatusCode, err, data["error"])
			}
			return data
		}
		data := get(board + "?" + query)
		var first []any
		for _, v := range data["stages"].([]any) {
			col := v.(map[string]any)
			if col["id"] == stage {
				first = col[field].([]any)
			}
		}
		rest := get(board + "/" + stage + "?offset=50&" + query)[field].([]any)
		seen := map[string]bool{}
		for _, row := range append(first, rest...) {
			seen[row.(map[string]any)["id"].(string)] = true
		}
		if len(first) != 50 || len(rest) != 5 || len(seen) != 55 {
			t.Fatalf("pagination %s %d + %d = %d", field, len(first), len(rest), len(seen))
		}
	}
	checkPages("/leads", from.String(), "search=Demo&pipeline_id="+pipe.String(), "leads")
	url := "/leads?pipeline_id=" + pipe.String() + "&search=Demo"
	body := fiber.Map{"operation_id": uuid.New(), "scope": "column", "columns": []any{from}, "stage_id": lost}
	initial := call("POST", url, body, 200)
	if initial.Count != 55 || initial.Review == "" {
		t.Fatal(initial)
	}
	call("PATCH", url, body, 409)
	body["review"] = initial.Review
	call("PATCH", url, body, 422)
	body["close_reason"] = "QA"
	exec("UPDATE leads SET updated_at=updated_at+interval '1 second' WHERE account_id=$1", account)
	call("PATCH", url, body, 409)
	check(56, "SELECT count(*) FROM leads WHERE stage_id=$1", from)
	body["review"] = call("POST", url, body, 200).Review
	call("PATCH", url, body, 200)
	call("PATCH", url, body, 409)
	check(55, "SELECT count(*) FROM leads WHERE status='lost' AND stage_id=$1 AND closed_by=$2 AND close_reason='QA'", lost, actor)
	check(1, "SELECT count(*) FROM leads WHERE stage_id=$1", from)
	body = fiber.Map{"operation_id": uuid.New(), "scope": "filtered", "columns": []any{lost}, "stage_id": nil}
	url += "&lifecycle=lost"
	reopen := call("POST", url, body, 200)
	if reopen.Reopened != 55 {
		t.Fatal(reopen)
	}
	body["review"] = reopen.Review
	call("PATCH", url, body, 200)
	check(55, "SELECT count(*) FROM leads WHERE account_id=$1 AND stage_id IS NULL AND status='open' AND closed_by IS NULL AND closed_at IS NULL AND close_reason=''", account)
	var id uuid.UUID
	if err := db.QueryRow(ctx, "SELECT id FROM leads WHERE stage_id IS NULL AND account_id=$1 LIMIT 1", account).Scan(&id); err != nil {
		t.Fatal(err)
	}
	obj := fiber.Map{"id": id, "stage_id": nil}
	body = fiber.Map{"operation_id": uuid.New(), "scope": "selection", "items": []any{obj, fiber.Map{"id": uuid.New(), "stage_id": nil}}, "stage_id": to}
	url = "/leads?pipeline_id=" + pipe.String()
	call("PATCH", url, body, 409)
	check(0, "SELECT count(*) FROM leads WHERE stage_id=$1", to)
	body["items"] = []any{obj}
	call("PATCH", url, body, 200)
	call("PATCH", url, body, 409)
	check(1, "SELECT count(*) FROM leads WHERE stage_id=$1", to)

	url = "/events/" + event.String() + "?board=1&search=Demo"
	body = fiber.Map{"operation_id": uuid.New(), "scope": "column", "columns": []any{nil}, "stage_id": estage}
	call("POST", "/events/"+otherEvent.String(), body, 404)
	body["review"] = call("POST", url, body, 200).Review
	call("PATCH", url, body, 200)
	check(55, "SELECT count(*) FROM event_participants WHERE stage_id=$1", estage)
	checkPages("/events/"+event.String(), estage.String(), "search=Demo", "participants")
	exec("UPDATE events SET status='completed' WHERE id=$1", event)
	call("POST", url, body, 409)
}
