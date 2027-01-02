package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/aibot"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/pkg/config"
)

func designFixtureImage(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	buf.WriteString("deliberately private trailing metadata")
	return buf.Bytes()
}
func TestAIBotDesignScreensAndOwnership(t *testing.T) {
	raw := designFixtureImage(t)
	clean, ok := cleanDesignImage(raw, ".png")
	if !ok || bytes.Contains(clean, []byte("private")) {
		t.Fatal("metadata not stripped")
	}
	if _, ok = cleanDesignImage(raw, ".jpg"); ok {
		t.Fatal("invalid format accepted")
	}
	if _, ok = cleanDesignImage(raw[:32], ".png"); ok {
		t.Fatal("truncated image accepted")
	}
	var jobs aiDesignJobs
	owner := designOwner{actor: repository.AIBotActor{Account: uuid.New(), User: uuid.New()}}
	id, ok := jobs.storeImage(owner, clean, len(raw))
	if !ok {
		t.Fatal("stage")
	}
	claim := func(o designOwner, ids ...uuid.UUID) bool {
		jobs.mu.Lock()
		defer jobs.mu.Unlock()
		_, ok := jobs.claimImages(o, ids)
		return ok
	}
	other := owner
	other.actor.Account = uuid.New()
	if claim(other, id) || jobs.discardImage(other, id) {
		t.Fatal("cross-account access")
	}
	other = owner
	other.scope[0] = 1
	if claim(other, id) || jobs.discardImage(other, id) {
		t.Fatal("cross-session access")
	}
	other = owner
	other.actor.User = uuid.New()
	if claim(other, id) || claim(owner, id, id) || !claim(owner, id) || claim(owner, id) {
		t.Fatal("image not single use")
	}
	expire, _ := jobs.storeImage(owner, clean, len(raw))
	jobs.mu.Lock()
	img := jobs.images[expire]
	img.expires = time.Now().Add(-time.Second)
	jobs.images[expire] = img
	jobs.mu.Unlock()
	if claim(owner, expire) || !jobs.discardImage(owner, expire) || !bytes.Equal(clean, make([]byte, len(clean))) {
		t.Fatal("stale image or bytes retained")
	}
}

func TestAIBotDesignReviewIdempotenceAndCancellation(t *testing.T) {
	for _, mode := range []string{"complete", "failed", "partial", "cancelled", "stale"} {
		t.Run(mode, func(t *testing.T) {
			var jobs aiDesignJobs
			owner := designOwner{actor: repository.AIBotActor{Account: uuid.New(), User: uuid.New()}}
			in := designInput{ID: uuid.New(), Question: "Primera"}
			job, ctx, _, err := jobs.claim(owner, in, true)
			if err != nil || ctx == nil {
				t.Fatal("new job")
			}
			retry, other, _, err := jobs.claim(owner, in, true)
			if retry != job || other != nil || err != nil {
				t.Fatal("repeated job charged")
			}
			in.Question = "Otra"
			if _, _, _, err := jobs.claim(owner, in, true); err != errDesignReplay {
				t.Fatal("same key, different draft")
			}
			in.ID = uuid.New()
			if _, _, _, err := jobs.claim(owner, in, true); err != errDesignBusy {
				t.Fatal("concurrent budget bypass")
			}
			var calls atomic.Int32
			entered := make(chan bool, 2)
			release := make(chan bool)
			done := make(chan bool, 1)
			go func() {
				jobs.execute(ctx, job, aibot.DesignOptions{}, true, func(ctx context.Context, o aibot.DesignOptions) (aibot.Design, error) {
					calls.Add(1)
					if o.Phase == aibot.Synthesize {
						if len(o.Findings) != 1 {
							t.Error("duplicate or missing finding")
						}
						return aibot.Design{Message: "Una propuesta."}, nil
					}
					entered <- true
					select {
					case <-release:
					case <-ctx.Done():
						return aibot.Design{}, ctx.Err()
					}
					if mode == "failed" || mode == "partial" && o.Phase == aibot.CheckRules {
						return aibot.Design{}, aibot.ErrTimeout
					}
					return aibot.Design{Findings: []aibot.Finding{{Source: "knowledge", Evidence: "9 h"}}}, nil
				})
				done <- true
			}()
			for range 2 {
				select {
				case <-entered:
				case <-time.After(time.Second):
					t.Fatal("reviewers did not run concurrently")
				}
			}
			if mode == "cancelled" || mode == "stale" {
				jobs.stop(job, mode)
			}
			close(release)
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("failed to stop")
			}
			state := jobs.view(job)
			valid := mode == "partial" || mode == "complete"
			want := int32(2)
			if valid {
				want++
			}
			if state.Status != mode || (state.Proposal != nil) != valid || calls.Load() != want || mode == "partial" && state.Missing != aibot.CheckRules {
				t.Fatal("incorrect state", state.Status, calls.Load())
			}
			if valid {
				jobs.stop(job, "cancelled")
				jobs.stop(job, "cancelled") // DELETE must remain idempotent.
				out := jobs.view(job)
				if out.Status != "discarded" || out.Proposal != nil || out.Findings != nil {
					t.Fatal("a late cancellation must clear a completed result")
				}
			}
		})
	}
}

func TestAIBotDesignSimultaneousClaimsAndLateCancellation(t *testing.T) {
	for _, deep := range []bool{false, true} {
		var jobs aiDesignJobs
		owner := designOwner{actor: repository.AIBotActor{Account: uuid.New(), User: uuid.New()}}
		image := designFixtureImage(t)
		id, ok := jobs.storeImage(owner, image, len(image))
		if !ok {
			t.Fatal("stage screenshot")
		}
		in := designInput{ID: uuid.New(), Question: "Contrasta mis reglas.", Attachments: []uuid.UUID{id}}
		start := make(chan struct{})
		inFlight := make(chan *designJob, 1)
		stop := make(chan struct{})
		var calls, owners atomic.Int32
		var launched, final sync.WaitGroup
		// Concurrent clicks from the same editor must share a single task and
		// a single claim on the screenshot. Hold the last response in flight.
		for range 24 {
			launched.Add(1)
			go func() {
				defer launched.Done()
				<-start
				job, ctx, files, err := jobs.claim(owner, in, deep)
				if err != nil || job == nil {
					t.Error("concurrent retry rejected", err)
					return
				}
				if ctx == nil {
					if len(files) != 0 {
						t.Error("duplicate screenshot")
					}
					return
				}
				if owners.Add(1) != 1 || len(files) != 1 {
					t.Error("duplicate execution")
					return
				}
				final.Add(1)
				go func() {
					defer final.Done()
					jobs.execute(ctx, job, aibot.DesignOptions{Screens: files}, deep, func(_ context.Context, o aibot.DesignOptions) (aibot.Design, error) {
						calls.Add(1)
						if o.Phase == aibot.CheckRules || o.Phase == aibot.CheckScenarios {
							return aibot.Design{Findings: []aibot.Finding{}}, nil
						}
						inFlight <- job
						<-stop
						return aibot.Design{Message: "Resultado tardío."}, nil
					})
				}()
			}()
		}
		close(start)
		launched.Wait()
		var job *designJob
		select {
		case job = <-inFlight:
		case <-time.After(2 * time.Second):
			close(stop)
			t.Fatal("final request never issued")
		}
		jobs.stop(job, "cancelled")
		jobs.stop(job, "cancelled")
		close(stop)
		final.Wait()
		want := int32(1)
		if deep {
			want = 3
		}
		state := jobs.view(job)
		if calls.Load() != want || owners.Load() != 1 || state.Status != "cancelled" || state.Proposal != nil || state.Findings != nil {
			t.Fatal("cancelled task retained a result or ran more than once", state.Status, calls.Load(), owners.Load())
		}
		if !bytes.Equal(image, make([]byte, len(image))) {
			t.Fatal("cancelled screenshot not erased")
		}
	}
}

// A disposable, migrated database verifies the private ledger end to end.
// Provider, account, sessions, key and image all belong to this fixture.
func TestAIBotDesignHTTPPostgres(t *testing.T) {
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	ctx := t.Context()
	account, user := uuid.New(), uuid.New()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO accounts(id,name) VALUES($1,'Design fixture')", account)
	exec("INSERT INTO users(id,account_id,username,email,password_hash,is_active) VALUES ($1,$2,$3,$4,'fixture',true)", user, account, user.String(), user.String()+"@example.invalid")
	exec("INSERT INTO user_accounts(user_id,account_id,role) VALUES ($1,$2,'admin')", user, account)
	other, event, foreign := uuid.New(), uuid.New(), uuid.New()
	exec("INSERT INTO accounts(id,name) VALUES($1,'Other fixture')", other)
	exec(`INSERT INTO events(account_id,id,name,description,event_date,location,status) VALUES
		($1,$2,'Taller abierto','private note',now()+interval '2 days','Sala A','active'),
		($3,$4,'Evento ajeno','private note',now()+interval '1 day','Other','active')`, account, event, other, foreign)
	app := fiber.New()
	s := &Server{app: app, repos: repository.NewRepositories(pool), cfg: &config.Config{WhatsAppCloudTokenEncryptionKey: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x37}, 32))}}
	protected := app.Group("/api", func(c *fiber.Ctx) error {
		c.Locals("user_id", user)
		c.Locals("account_id", account)
		c.Locals("auth_session", service.AuthSessionSnapshot{Scope: c.Get("Test-Session"), AccountID: account})
		c.Locals("claims", &service.JWTClaims{UserID: user, AccountID: account, Role: "admin", Permissions: []string{domain.PermBots, domain.PermChats}})
		return c.Next()
	})
	var charges atomic.Int32
	s.registerAIBotProvider(protected, nil, func(ctx context.Context, key string, p domain.AIBotProfile, q string, h []domain.AIBotTurn) (aibot.Design, error) {
		charges.Add(1)
		o := aibot.CurrentDesignOptions(ctx)
		if len(o.Screens) != 1 || bytes.Contains(o.Screens[0], []byte("private")) || o.Engine.Effort != "low" || o.Engine.Model != "gpt-6.3-astra" || p.Model != "gpt-6-luna" {
			return aibot.Design{}, aibot.ErrUnsafe
		}
		agenda, _ := json.Marshal(o.Agenda)
		if o.Agenda == nil || len(o.Agenda.Items) != 3 || !bytes.Contains(agenda, []byte("Sala A")) ||
			!bytes.Contains(agenda, []byte("Lunes")) || !bytes.Contains(agenda, []byte("Sesión local")) ||
			bytes.Contains(agenda, []byte("ajeno")) || bytes.Contains(agenda, []byte("private")) ||
			bytes.Contains(agenda, []byte(event.String())) || bytes.Contains(agenda, []byte(p.Sessions[0].ID)) {
			return aibot.Design{}, aibot.ErrUnsafe
		}
		if o.Phase == aibot.CheckRules || o.Phase == aibot.CheckScenarios {
			return aibot.Design{Findings: []aibot.Finding{{Source: "agenda", Number: 1, Evidence: "Lunes", Effect: "Falta fecha.", Suggestion: "Indica la vigencia."}}}, nil
		}
		if o.Phase != aibot.Synthesize || len(o.Findings) != 1 {
			return aibot.Design{}, aibot.ErrUnsafe
		}
		p.Name = "Sol"
		return aibot.Design{Message: "Revisa la vigencia.", Profile: p}, nil
	})
	request := func(method, path, session string, body any, status int) []byte {
		t.Helper()
		raw, _ := json.Marshal(body)
		mime := "application/json"
		if path == "/design/attachments" {
			var buf bytes.Buffer
			writer := multipart.NewWriter(&buf)
			file, _ := writer.CreateFormFile("file", "captura.png")
			if _, err := file.Write(designFixtureImage(t)); err != nil {
				t.Fatal(err)
			}
			writer.Close()
			mime = writer.FormDataContentType()
			raw = buf.Bytes()
		}
		req := httptest.NewRequest(method, "/api/ai-bots"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", mime)
		req.Header.Set("X-Requested-With", "Clarin-Bots-"+account.String()+"-"+user.String())
		req.Header.Set("Test-Session", session)
		res, err := app.Test(req, 3000)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		if res.StatusCode != status {
			t.Fatalf("%s status %d: %s", path, res.StatusCode, data)
		}
		return data
	}
	request("PUT", "/openai", "first", fiber.Map{"key_revision": 0, "key": "sk-" + strings.Repeat("k", 32), "confirmed": true}, 200)
	var upload struct{ ID uuid.UUID }
	if err := json.Unmarshal(request("POST", "/design/attachments", "first", nil, 200), &upload); err != nil {
		t.Fatal(err)
	}
	in := designInput{KeyRevision: 1, Question: "Revisar todo.", ID: uuid.New(), Confirmed: true,
		Profile: domain.AIBotProfile{Model: "gpt-6-luna", Tone: "friendly", Knowledge: "Abierto"}, Attachments: []uuid.UUID{upload.ID}}
	in.Profile.EventIDs = []string{event.String()}
	in.Profile.Articles = []domain.AIAgentArticle{
		{ID: uuid.NewString(), Title: "Horas", Text: "Lunes a las seis."},
		{ID: uuid.NewString(), Title: "private", Text: "private", Disabled: true},
		{ID: uuid.NewString(), Title: "private", Text: "private", Until: "2010-01-01"},
	}
	in.Profile.Sessions = []domain.AIAgentSession{{
		ID: uuid.NewString(), ActivityID: uuid.NewString(), Title: "Sesión local",
		StartsAt: time.Now().UTC().Add(time.Hour).Truncate(time.Minute).Format(time.RFC3339),
	}}
	if _, err := s.repos.Bot.DesignAgenda(ctx, repository.AIBotActor{Account: other, User: user}, in.Profile); err != repository.ErrAIBotDenied {
		t.Fatal("agenda read without account membership")
	}
	request("POST", "/design", "first", in, 400)
	request("POST", "/design/reviews", "other", in, 422)
	for _, engine := range []aibot.DesignEngine{{Model: "gpt-6.3-astra"}, {Effort: "low"}, {Model: "gpt-6.3-astra", Effort: "unknown"}} {
		invalid := in
		invalid.Engine = engine
		request("POST", "/design/reviews", "first", invalid, 400)
	}
	if charges.Load() != 0 {
		t.Fatal("charged before validation")
	}
	tampered := in
	tampered.Profile.Voice = domain.AcroVoiceID
	request("POST", "/design/reviews", "first", tampered, 409)
	tampered = in
	tampered.Profile.EventIDs = []string{foreign.String()}
	request("POST", "/design/reviews", "first", tampered, 409)
	request("POST", "/design/reviews", "first", in, 202)
	request("POST", "/design/reviews", "first", in, 202)
	path := "/design/reviews/" + in.ID.String()
	request("GET", path, "other", nil, 404)
	var state designState
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		state = designState{}
		if err := json.Unmarshal(request("GET", path, "first", nil, 200), &state); err != nil {
			t.Fatal(err)
		}
		if state.Status != "reviewing" && state.Status != "synthesizing" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if state.Status != "complete" || state.Proposal == nil || state.Proposal.Profile.Name != "Sol" || charges.Load() != 3 {
		t.Fatalf("bad design result %+v, calls=%d", state, charges.Load())
	}
	request("DELETE", "/design/attachments/"+upload.ID.String(), "first", nil, 404)
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ai_bot_runs WHERE account_id=$1 AND actor_id=$2 AND bot_id=$3 AND publication_id IS NULL AND state='tested'`, account, user, uuid.Nil).Scan(&count); err != nil || count != 3 {
		t.Fatal("review did not charge exactly three private consultations", err, count)
	}
	exec("UPDATE ai_bot_credentials SET private_daily_limit=5 WHERE account_id=$1", account)
	limited := in
	limited.ID = uuid.New()
	limited.Attachments = nil
	var denied designState
	if err := json.Unmarshal(request("POST", "/design/reviews", "first", limited, 202), &denied); err != nil || denied.Status != "failed" || denied.Detail != errReviewBudget.Error() || charges.Load() != 3 {
		t.Fatal("started partial review with two calls left", err, denied)
	}
	exec("UPDATE ai_bot_credentials SET revision=revision+1 WHERE account_id=$1", account)
	state = designState{}
	if err := json.Unmarshal(request("GET", path, "first", nil, 200), &state); err != nil || state.Status != "stale" || state.Proposal != nil {
		t.Fatal("old key returned content")
	}
	if requestID := s.designJobs.lookup(in.ID, designOwner{}); requestID != nil {
		t.Fatal("another actor gained access")
	}
}

func TestAIBotDeepReviewWaitsOnlyForLocalCapacity(t *testing.T) {
	for _, scenario := range []string{"capacity", "cancel", "window", "daily", "network", "conflict", "provider quota"} {
		t.Run(scenario, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var jobs aiDesignJobs
				job, ctx, _, err := jobs.claim(designOwner{}, designInput{ID: uuid.New(), Question: "Revisa la solicitud"}, true)
				if err != nil {
					t.Fatal(err)
				}
				start := time.Now()
				var reviewers, attempts, external atomic.Int32
				go jobs.execute(ctx, job, aibot.DesignOptions{}, true, func(ctx context.Context, opts aibot.DesignOptions) (aibot.Design, error) {
					if opts.Phase != aibot.Synthesize {
						reviewers.Add(1)
						return aibot.Design{Findings: []aibot.Finding{{Source: "knowledge", Evidence: "Entrada libre"}}}, nil
					}
					attempts.Add(1)
					switch scenario {
					case "daily":
						return aibot.Design{}, repository.ErrAIPrivateDaily
					case "network":
						external.Add(1)
						return aibot.Design{}, aibot.ErrNetwork
					case "provider quota":
						external.Add(1)
						return aibot.Design{}, aibot.ErrQuota
					case "conflict":
						if attempts.Load() > 1 {
							return aibot.Design{}, repository.ErrAIBotConflict
						}
					}
					if time.Since(start) <= time.Minute || scenario == "window" {
						return aibot.Design{}, repository.ErrAIPrivateRate
					}
					external.Add(1)
					return aibot.Design{Message: "Listo"}, nil
				})
				synctest.Wait()
				s := jobs.view(job)
				if reviewers.Load() != 2 || s.Rules != "complete" || s.Scenarios != "complete" {
					t.Fatalf("lost reviewer: %+v", s)
				}
				switch scenario {
				case "daily", "network", "provider quota":
					if s.Waiting || s.Status != "failed" || attempts.Load() != 1 || s.Proposal != nil {
						t.Fatalf("repeated a non-local failure: %+v", s)
					}
					return
				}
				if !s.Waiting || s.Status != "synthesizing" || len(s.Findings) != 1 {
					t.Fatalf("waiting state: %+v", s)
				}
				if scenario == "cancel" {
					jobs.stop(job, "cancelled")
				}
				time.Sleep(70 * time.Second)
				synctest.Wait()
				s = jobs.view(job)
				if s.Waiting || reviewers.Load() != 2 {
					t.Fatal(s)
				}
				switch scenario {
				case "capacity":
					if s.Status != "complete" || s.Proposal == nil || s.Proposal.Message != "Listo" || external.Load() != 1 {
						t.Fatal(s)
					}
				case "cancel":
					if s.Status != "cancelled" || attempts.Load() != 1 || external.Load() != 0 || s.Proposal != nil {
						t.Fatal(s)
					}
				case "conflict":
					if s.Status != "stale" || attempts.Load() != 2 || external.Load() != 0 || len(s.Findings) != 0 {
						t.Fatal(s)
					}
				case "window":
					if s.Status != "failed" || external.Load() != 0 || attempts.Load() > 22 || s.Proposal != nil {
						t.Fatal(s)
					}
				}
			})
		})
	}
}
