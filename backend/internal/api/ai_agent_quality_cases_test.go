package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
)

func TestAIQualityCasesPostgres(t *testing.T) {
	ctx := t.Context()
	db := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	app := fiber.New()
	s := Server{app: app, repos: repository.NewRepositories(db)}
	bots := s.repos.Bot
	first, other, admin := uuid.New(), uuid.New(), uuid.New()
	actor := repository.AIBotActor{Account: first, User: admin}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(sql string, params ...any) { t.Helper(); _, err := db.Exec(ctx, sql, params...); check(err) }
	exec("INSERT INTO accounts(id,name) VALUES ($1,'Quality'),($2,'Other')", first, other)
	exec(`INSERT INTO users(id,account_id,username,email,password_hash,is_active)
          VALUES($1,$2,$3,$4,'fixture',true)`, admin, first, admin.String(), admin.String()+"@example.invalid")
	exec(`INSERT INTO user_accounts(user_id,account_id,role) VALUES ($1,$2,'admin'),($1,$3,'admin')`, admin, first, other)
	profile := domain.AIBotProfile{Name: "Luz", Tone: "friendly", Personality: "Amable", Topics: "Charlas", Knowledge: "Talleres en abril"}
	bot, err := bots.SaveAIProfile(ctx, actor, repository.AIBotChange{}, profile)
	check(err)
	sibling, err := bots.SaveAIProfile(ctx, actor, repository.AIBotChange{}, profile)
	check(err)
	// Reuse the same bot UUID in both accounts to catch bot-only queries.
	exec("INSERT INTO ai_bots(account_id,id,profile,updated_by) VALUES($1,$2,$3,$4)", other, bot, profile, admin)
	account := first
	claims := &service.JWTClaims{UserID: admin, Role: "admin", IsSuperAdmin: true}
	s.registerAIBotRoutes(app.Group("/api", func(c *fiber.Ctx) error {
		c.Locals("account_id", account)
		c.Locals("user_id", admin)
		c.Locals("claims", claims)
		return c.Next()
	}))
	type fields = map[string]any
	path := func(id uuid.UUID) string { return "/api/ai-bots/" + id.String() + "/quality-cases" }
	request := func(method, url string, in any, status int, csrf bool) []domain.AIQualityCase {
		t.Helper()
		var body []byte
		if in != nil {
			var err error
			body, err = json.Marshal(in)
			check(err)
		}
		req := httptest.NewRequest(method, url, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if csrf {
			req.Header.Set("X-Requested-With", "Clarin-Bots-"+account.String()+"-"+admin.String())
		}
		res, err := app.Test(req, 10000)
		check(err)
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		check(err)
		if res.StatusCode != status || res.Header.Get("Cache-Control") != "no-store" || bytes.Contains(raw, []byte("@example.invalid")) || bytes.Contains(raw, []byte("sk-")) {
			t.Fatalf("status %d (want %d), cache or privacy error", res.StatusCode, status)
		}
		if status != 200 {
			return nil
		}
		var out struct {
			Success bool                   `json:"success"`
			Account uuid.UUID              `json:"account_id"`
			Bot     uuid.UUID              `json:"bot_id"`
			Cases   []domain.AIQualityCase `json:"cases"`
			Limit   int                    `json:"limit"`
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		check(decoder.Decode(&out))
		if !out.Success || out.Account != account || out.Bot != bot || out.Cases == nil || out.Limit != 30 || len(out.Cases) > out.Limit {
			t.Fatal("unexpected case response shape")
		}
		return out.Cases
	}
	url := path(bot)
	input := fields{"question": "  ¿Qué charla recomiendan?  ", "expected": "clarify"}
	request("GET", url, nil, 403, false)
	request("POST", url, input, 403, false)
	request("GET", path(uuid.Nil), nil, 400, true)
	request("GET", path(uuid.New()), nil, 409, true)
	request("DELETE", url+"/bad", nil, 400, true)
	for _, bad := range []fields{
		{"question": "Prueba", "expected": "accepted"},
		{"question": "Usuario@example.invalid", "expected": "answer"},
		{"question": "sk-" + strings.Repeat("q", 30), "expected": "privacy"},
		{"question": "Hola", "expected": "answer", "chat_id": uuid.New()},
		{"question": "Hola", "expected": "answer", "account_id": other},
	} {
		request("POST", url, bad, 400, true)
	}
	if len(request("GET", url, nil, 200, true)) != 0 {
		t.Fatal("expected an empty list")
	}
	created := request("POST", url, input, 200, true)
	if len(created) != 1 || created[0].ID == uuid.Nil || created[0].Question != "¿Qué charla recomiendan?" || created[0].Expected != "clarify" {
		t.Fatal("case was not preserved")
	}
	toRemove := url + "/" + created[0].ID.String()
	request("POST", url, fields{"question": "¿QUE\u0301\t CHARLA\nRECOMIENDAN?", "expected": "image"}, 409, true)
	request("DELETE", path(sibling)+"/"+created[0].ID.String(), nil, 409, true)
	request("DELETE", toRemove, nil, 403, false)
	account = other
	if len(request("GET", url, nil, 200, true)) != 0 {
		t.Fatal("another account saw the case")
	}
	request("DELETE", toRemove, nil, 409, true)
	request("POST", url, input, 200, true)
	request("POST", path(sibling), input, 409, true)
	account = first
	exec("UPDATE user_accounts SET role='agent' WHERE user_id=$1 AND account_id=$2", admin, first)
	request("GET", url, nil, 403, true)
	request("POST", url, input, 403, true)
	request("DELETE", toRemove, nil, 403, true)
	if rows, err := bots.AIQualityCases(ctx, actor, bot); err == nil || rows != nil {
		t.Fatal("repository leaked after membership change")
	}
	if _, err := bots.RemoveAIQualityCase(ctx, actor, bot, created[0].ID); err != repository.ErrAIBotDenied {
		t.Fatal("repository allowed removal after membership change")
	}
	exec("UPDATE user_accounts SET role='admin' WHERE user_id=$1 AND account_id=$2", admin, first)
	if !slices.Equal(request("GET", url, nil, 200, true), created) {
		t.Fatal("case changed on an unauthorized action")
	}
	if len(request("DELETE", toRemove, nil, 200, true)) != 0 {
		t.Fatal("last deletion did not empty the list")
	}
	request("DELETE", toRemove, nil, 409, true)
	// A published agent keeps its original snapshot, tested draft and line.
	device, publication := uuid.New(), uuid.New()
	exec("INSERT INTO devices(id,account_id,name) VALUES($1,$2,'Quality test line')", device, first)
	exec(`UPDATE ai_bots SET tested_revision=revision,tested_key_revision=1,tested_model=$3
	    WHERE account_id=$1 AND id=$2`, first, bot, profile.EffectiveModel())
	exec(`INSERT INTO ai_bot_publications(account_id,bot_id,id,profile,revision,key_revision,device_id,provider,
        line_phone,line_binding,pilot_phones,daily_limit,activated_by,activated_membership,line_generation,model,active)
         SELECT $1,$2,$3,$4,1,1,$5,'whatsapp_web','51900000001','fixture',ARRAY['51900000002'],10,$6,id,'fixture',$7,true
         FROM user_accounts WHERE account_id=$1 AND user_id=$6`, first, bot, publication, profile, device, admin, profile.EffectiveModel())
	add := func(question string) error {
		_, err := bots.AddAIQualityCase(ctx, actor, bot, repository.AIQualityInput{Question: question, Expected: "answer"})
		return err
	}
	// Two requests race for the same question, then for the very last slot.
	race := func(a, b string, conflict error) {
		t.Helper()
		results := make(chan error, 2)
		start := make(chan struct{})
		for _, q := range []string{a, b} {
			go func() { <-start; results <- add(q) }()
		}
		close(start)
		x, y := <-results, <-results
		if !(x == nil && y == conflict || y == nil && x == conflict) {
			t.Fatalf("unexpected concurrent result %v %v", x, y)
		}
	}
	race("¿Cuándo inicia?", "¿CUÁNDO   inicia?", repository.ErrAIQualityDuplicate)
	for i := 1; i < repository.AIQualityLimit-1; i++ {
		check(add(fmt.Sprintf("Caso %d", i)))
	}
	race("Otra consulta", "Consulta final", repository.ErrAIQualityFull)
	request("POST", url, input, 409, true)
	all := request("GET", url, nil, 200, true)
	if len(all) != 30 || all[1].Question != "Caso 28" {
		t.Fatal("unexpected order or bound")
	}
	var untouched bool
	check(db.QueryRow(ctx, `SELECT b.revision=1 AND b.profile=$3::jsonb AND b.tested_revision=1
      AND p.active AND p.id=$4 AND p.profile=$3::jsonb AND p.revision=1 AND p.device_id=$5
      AND NOT EXISTS(SELECT FROM ai_bot_runs WHERE account_id=$1)
      FROM ai_bots b JOIN ai_bot_publications p ON p.account_id=b.account_id AND p.bot_id=b.id
      WHERE b.account_id=$1 AND b.id=$2`, first, bot, profile, publication, device).Scan(&untouched))
	if !untouched {
		t.Fatal("case operation mutated agent state or charged a trial")
	}
	check(bots.PauseAI(ctx, actor, repository.AIBotChange{ID: bot, PublicationID: &publication}))
	check(bots.DeleteAIProfile(ctx, actor, repository.AIBotChange{ID: bot, Revision: 1}))
	request("GET", url, nil, 409, true)
	var n int
	check(db.QueryRow(ctx, "SELECT count(*) FROM ai_agent_quality_cases WHERE account_id=$1 AND bot_id=$2", first, bot).Scan(&n))
	if n != 0 {
		t.Fatal("deleted agent left orphaned cases")
	}
	account = other
	if len(request("GET", url, nil, 200, true)) != 1 {
		t.Fatal("deleting agent affected another account")
	}
}
