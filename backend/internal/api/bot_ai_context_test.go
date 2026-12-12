package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

func TestBotAIProfileConsent(t *testing.T) {
	old := BotAIContactData{Name: "Ana", Phone: "51999999999"}
	data := BotAIContactData{LastName: "López", Age: 26, Phone: "988777666", Email: "ana@example.org"}
	p, v, fields := botAIProfilePatch(old, data, "")
	if len(fields) != 0 || p.PhoneSet || len(v.Changes) != 1 || v.Changes[0] != "celular" || v.Revision == "" {
		t.Fatal("missing explicit consent")
	}
	p, v2, fields := botAIProfilePatch(old, data, v.Revision)
	if !v2.HasEmail || !v2.HasName || !v2.HasAge || !v2.HasPhone || len(fields) != 4 || !p.PhoneSet || *p.Phone != "51988777666" {
		t.Fatal("incomplete profile")
	}
	old.Email = "other@example.org"
	_, v2, fields = botAIProfilePatch(old, data, v.Revision)
	if !v2.Conflict || len(fields) > 0 {
		t.Fatal("stale approval applied")
	}
	_, v2, _ = botAIProfilePatch(BotAIContactData{}, BotAIContactData{Name: "Luis", Email: "not-an-address", Age: 500, Phone: "192837@lid"}, "")
	if v2.HasAge || v2.HasName || v2.HasEmail || v2.HasPhone {
		t.Fatal("invalid data should not satisfy registration")
	}
}

func TestBotAICompactCatalog(t *testing.T) {
	var cards []domain.EventBotCard
	for i := range 25 {
		c := domain.EventBotCard{EventID: uuid.New(), Name: "Taller de letras", Description: strings.Repeat("letras ", 600)}
		if i == 21 {
			c.Name = "Taller de fotografía"
		}
		cards = append(cards, c)
	}
	mem := botAIMemory{Registration: &botAIConfirmation{EventID: cards[23].EventID, ExpiresAt: time.Now().Add(time.Hour)}}
	short, rest := botAICompactEvents(cards, mem, "Me interesa fotografia")
	if len(short) > 5 || short[0].EventID != cards[23].EventID || short[1].EventID != cards[21].EventID || rest == "" {
		t.Fatal("lost pin, relevant match, or catalog overview")
	}
	if len(short[0].Description) >= len(cards[23].Description) || !strings.HasSuffix(short[0].Description, "…") {
		t.Fatal("unbounded or mutated catalog")
	}
}

func TestBotAISharedKnowledgePostgres(t *testing.T) {
	db := forwardingAPIPool(t)
	ctx := context.Background()
	s := &Server{repos: repository.NewRepositories(db)}
	account, other, bot, second, contact, event := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO accounts(id,name) VALUES ($1,'Library QA'),($2,'Other QA')", account, other)
	t.Cleanup(func() { exec("DELETE FROM accounts WHERE id IN ($1,$2)", account, other) })
	exec("INSERT INTO bot_ai_configs(id,account_id,name) VALUES ($1,$2,'A'),($3,$2,'B')", bot, account, second)
	exec("INSERT INTO contacts(id,account_id,jid) VALUES ($1,$2,'900000000@lid')", contact, account)
	exec("INSERT INTO events(id,account_id,name,event_date,status) VALUES ($1,$2,'Arte',now()-interval '2 years','completed')", event, account)
	exec("INSERT INTO event_bot_profiles(event_id,account_id,description,enabled) VALUES ($1,$2,'Taller',true)", event, account)
	exec("INSERT INTO bot_ai_events(event_id,account_id,bot_id) VALUES ($1,$2,$3)", event, account, bot)
	exec("INSERT INTO event_participants(event_id,contact_id,name,status,attended_at) VALUES ($1,$2,'QA','attended',now()-interval '2 years')", event, contact)
	app := fiber.New()
	scope := account
	app.Use(func(c *fiber.Ctx) error { c.Locals("account_id", scope); return c.Next() })
	app.Get("/", s.handleBotAILibrary)
	app.Post("/", s.handleBotAIArticle)
	app.Put("/:id", s.handleBotAIArticle)
	app.Delete("/:id", s.handleBotAIArticle)
	call := func(method, path string, a botAIArticle, want int) botAIArticle {
		t.Helper()
		raw, _ := json.Marshal(a)
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		res, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out struct {
			Article  botAIArticle
			Articles []botAIArticle
			Error    string
		}
		if json.NewDecoder(res.Body).Decode(&out) != nil || res.StatusCode != want {
			t.Fatalf("%s status %d want %d %s", method, res.StatusCode, want, out.Error)
		}
		if scope == other && len(out.Articles) > 0 {
			t.Fatal("cross-account listing")
		}
		return out.Article
	}
	a := call("POST", "/", botAIArticle{AccountID: account, Title: "Becas", Content: strings.Repeat("Cultura ", 520) + "Becas disponibles para estudiantes."}, 200)
	path := "/" + a.ID.String()
	exec("INSERT INTO bot_ai_knowledge(account_id,bot_id,article_id) VALUES($1,$2,$3)", account, bot, a.ID)
	call("DELETE", path, a, 409) // The audience changed after opening the dialog.
	a.BotCount = 1
	scope = other
	call("GET", "/", botAIArticle{}, 200)
	call("PUT", path, a, 400)
	wrong := a
	wrong.AccountID = other
	call("DELETE", path, wrong, 409)
	scope = account
	b := &botAIConfig{AccountID: account, ID: bot, KnowledgeIDs: []uuid.UUID{a.ID}}
	ask := func() string {
		t.Helper()
		in, err := s.prepareBotAIInput(ctx, b, nil, botAIMemory{ContactID: contact}, "¿Hay becas? ¿A qué eventos asistí?")
		if err != nil {
			t.Fatal(err)
		}
		return in.Context
	}
	if v := ask(); !strings.Contains(v, "Becas disponibles") || strings.Contains(v, "Arte") || len(v) > 3500 {
		t.Fatal("bad retrieval scope or unbounded result")
	}
	b.Personality.History = true
	if !strings.Contains(ask(), "Asistió a Arte") {
		t.Fatal("missing attendance")
	}
	b.ID = second
	if v := ask(); strings.Contains(v, "Arte") || strings.Contains(v, "Becas") {
		t.Fatal("grants crossed bots")
	}
	b.ID = bot
	exec("UPDATE event_bot_profiles SET enabled=false WHERE account_id=$1", account)
	a.Content = "Becas cerradas"
	fresh := call("PUT", path, a, 200)
	call("PUT", path, a, 409)
	if v := ask(); strings.Contains(v, "Arte") || !strings.Contains(v, "cerradas") {
		t.Fatal("stale or private context")
	}
	call("DELETE", path, fresh, 200)
	if strings.Contains(ask(), "Becas") {
		t.Fatal("deleted source still visible")
	}
}

func TestBotAIAttendanceQuestion(t *testing.T) {
	now := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	msg := "¿Recuerdas el taller al que asistí hace dos años?"
	if !botAIPastQuestion(msg) || !botAIHistoryTerms(msg, now)["2024"] {
		t.Fatal("missing past request")
	}
	for _, msg := range []string{"Quiero asistir", "¿Puedo participar?", "Mi asistencia está por confirmar", "¿Asistió alguien de mi familia?"} {
		if botAIPastQuestion(msg) {
			t.Errorf("unexpected attendance disclosure for %q", msg)
		}
	}
}
