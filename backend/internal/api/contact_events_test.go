package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/pkg/database"
)

func TestContactMembershipsReadWithOrderedStages(t *testing.T) {
	raw := os.Getenv("EVENT_LOGBOOK_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("requires a disposable event database")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Path != "/event_logbook_integrity_test" {
		t.Fatal("wrong test database")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatal("unable to open disposable database")
	}
	defer pool.Close()
	if err := database.Migrate(pool); err != nil {
		t.Fatal(err)
	}
	account, contact, pipeline, event, participant := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO accounts(id,name) VALUES($1,'Membership test')", account)
	defer exec("DELETE FROM accounts WHERE id=$1", account)
	exec("INSERT INTO contacts(id,account_id,jid,name) VALUES($1,$2,'sample@example.invalid','Sample')", contact, account)
	exec("INSERT INTO event_pipelines(id,account_id,name) VALUES($1,$2,'Pipeline')", pipeline, account)
	exec("INSERT INTO event_pipeline_stages(id,pipeline_id,name,color,position) VALUES($1,$2,'Second','#000000',1),($3,$2,'First','#eeeeee',0)", uuid.New(), pipeline, uuid.New())
	exec("INSERT INTO events(id,account_id,name,status,pipeline_id) VALUES($1,$2,'Taller','active',$3)", event, account, pipeline)
	exec("INSERT INTO event_participants(id,event_id,contact_id,name) VALUES($1,$2,$3,'Sample')", participant, event, contact)
	s := Server{repos: repository.NewRepositories(pool)}
	for _, scope := range []uuid.UUID{account, uuid.New()} {
		app := fiber.New()
		app.Get("/contact/:contactID/memberships", func(c *fiber.Ctx) error { c.Locals("account_id", scope); return s.handleContactMemberships(c) })
		res, err := app.Test(httptest.NewRequest("GET", "/contact/"+contact.String()+"/memberships", nil))
		if err != nil {
			t.Fatal(err)
		}
		var body struct {
			Memberships []struct {
				ID     uuid.UUID               `json:"participant_id"`
				Stages []struct{ Name string } `json:"stages"`
			} `json:"memberships"`
		}
		err = json.NewDecoder(res.Body).Decode(&body)
		res.Body.Close()
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("HTTP %d: %v", res.StatusCode, err)
		}
		events, err := s.repos.Event.GetByContactID(ctx, scope, contact)
		if err != nil || len(events) != len(body.Memberships) {
			t.Fatalf("event projections: %v", err)
		}
		if scope != account {
			if len(body.Memberships) != 0 {
				t.Fatal("cross-account event in response")
			}
			continue
		}
		if len(body.Memberships) != 1 || body.Memberships[0].ID != participant || len(body.Memberships[0].Stages) != 2 || body.Memberships[0].Stages[0].Name != "First" {
			t.Fatalf("incorrect stages: %+v", body)
		}
	}
}
