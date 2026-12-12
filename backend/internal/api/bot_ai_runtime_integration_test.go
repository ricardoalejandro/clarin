package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/pkg/database"
)

// Only the two external transports are synthetic. Use an isolated database
// because the queue claims are deliberately shared across worker instances.
func TestBotAIRuntimeIntegration(t *testing.T) {
	raw := os.Getenv("BOT_AI_RUNTIME_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("requires isolated clarin_bot_runtime_tests PostgreSQL")
	}
	opts, err := pgxpool.ParseConfig(raw)
	if err != nil || opts.ConnConfig.Database != "clarin_bot_runtime_tests" || (opts.ConnConfig.Host != "127.0.0.1" && !strings.HasPrefix(opts.ConnConfig.Host, "/")) {
		t.Fatal("requires a local disposable database")
	}
	ctx := context.Background()
	db, err := pgxpool.NewWithConfig(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err = database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, e := db.Exec(ctx, q, args...); e != nil {
			t.Fatal(e)
		}
	}
	account, bot, device, event := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO accounts(id,name) VALUES($1,'Runtime QA')`, account)
	t.Cleanup(func() { exec(`DELETE FROM accounts WHERE id=$1`, account) })
	provider := domain.DeviceProviderWhatsAppWeb
	exec(`INSERT INTO devices(id,account_id,status,provider,phone)
	 VALUES($1,$2,'connected',$3,'51900000001')`, device, account, provider)
	s := &Server{repos: repository.NewRepositories(db)}
	if _, err = s.repos.Chat.BindWhatsAppOwner(ctx, account, device, "51900000001@s.whatsapp.net", "", "runtime-test"); err != nil {
		t.Fatal(err)
	}
	chat, err := s.repos.Chat.GetOrCreate(ctx, account, device, "51900000002@s.whatsapp.net", "QA")
	if err != nil || chat.ContactID == nil {
		t.Fatal("missing contact", err)
	}
	exec(`INSERT INTO bot_ai_configs(account_id,id,device_id,name,enabled,followup_minutes,followup_message,followup_start,followup_end)
	 VALUES ($1,$2,$3,'Atención',true,30,'¿Dudas?',0,24)`, account, bot, device)
	// Make this a secondary line. The bot's primary number must never be
	// used to send a message or make changes on the customer's behalf.
	primary := uuid.New()
	exec(`INSERT INTO devices(id,account_id,status,provider,phone) VALUES($1,$2,'connected',$3,'51900000003')`, primary, account, provider)
	exec(`UPDATE bot_ai_configs SET device_id=$2 WHERE account_id=$1`, account, primary)
	exec(`INSERT INTO bot_ai_lines(account_id,bot_id,device_id) VALUES($1,$2,$3)`, account, bot, device)
	exec(`UPDATE contacts SET name='',custom_name=NULL,last_name=NULL,phone='51900000002' WHERE account_id=$1 AND id=$2`, account, chat.ContactID)
	exec(`INSERT INTO events(account_id,id,name,event_date,status) VALUES($1,$2,'Taller',now()+interval '1 month','active')`, account, event)
	exec(`INSERT INTO event_bot_profiles(account_id,event_id,enabled,registration_open,description) VALUES($1,$2,true,true,'Público')`, account, event)
	exec(`INSERT INTO bot_ai_events(account_id,bot_id,event_id,can_register) VALUES($1,$2,$3,true)`, account, bot, event)
	botAITestCipher(t)
	cipher, err := botAICipher()
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := cipher.Seal(botAITestKey(), botAIKeyScope(account))
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO bot_ai_providers(account_id,encrypted_key,model,enabled,monthly_token_limit)
	  VALUES($1,$2,$3,true,500000)`, account, sealed, botAIDefaultModel)
	calls := 0
	wantBurst := ""
	next := BotAIDecision{Action: "register", EventID: event.String(), Reply: "ignorar"}
	s.botAIHTTPClient = &http.Client{Transport: botAITransportFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		in, err := io.ReadAll(r.Body)
		if err != nil || bytes.Contains(in, []byte(chat.JID)) || !bytes.Contains(in, []byte(event.String())) {
			t.Error("unexpected AI context")
		}
		if wantBurst != "" {
			var payload struct {
				Messages []BotAIMessage `json:"messages"`
			}
			if json.Unmarshal(in, &payload) != nil || len(payload.Messages) == 0 || payload.Messages[len(payload.Messages)-1].Content != wantBurst {
				t.Error("provider did not get the burst as one message")
			}
		}
		d, _ := json.Marshal(next)
		result, _ := json.Marshal(fiber.Map{"choices": []fiber.Map{{"finish_reason": "stop", "message": fiber.Map{"content": string(d)}}}, "usage": fiber.Map{"total_tokens": 100}})
		return botAIFakeResponse(200, string(result)), nil
	})}
	app := fiber.New()
	active := account
	app.Use(func(c *fiber.Ctx) error { c.Locals("account_id", active); return c.Next() })
	app.Post("/:id/simulate", s.handleSimulateBotAI)
	app.Get("/:id/reviews", s.handleListBotAIReviews)
	app.Post("/:id/reviews/:session/resume", s.handleResumeBotAIReview)
	request := func(endpoint string, body any, status int) []byte {
		t.Helper()
		method := "GET"
		if body != nil {
			method = "POST"
		}
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "/"+bot.String()+"/"+endpoint, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		res, err := app.Test(req, 5000)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		resp, _ := io.ReadAll(res.Body)
		if res.StatusCode != status {
			t.Fatalf("%s status %d, want %d: %s", endpoint, res.StatusCode, status, resp)
		}
		return resp
	}
	check := func(q string, want int) {
		t.Helper()
		var n int
		if err := db.QueryRow(ctx, q, account).Scan(&n); err != nil || n != want {
			t.Fatalf("expected %d, got %d: %v in %s", want, n, err, q)
		}
	}
	transcript := []BotAIMessage{{Role: "user", Content: "Quiero inscribirme"}}
	var p botAIPlan
	if err := json.Unmarshal(request("simulate", fiber.Map{"messages": transcript}, 200), &p); err != nil || p.Action != "registering" || !strings.Contains(p.Reply, "nombre completo, número de celular, correo electrónico y edad") {
		t.Fatalf("preview: %+v %v", p, err)
	}
	next.Contact = BotAIContactData{Name: "Luz", LastName: "Paz", Age: 35}
	transcript = append(transcript, BotAIMessage{Role: "assistant", Content: p.Reply}, BotAIMessage{Role: "user", Content: "Soy Luz Paz y tengo 35 años"})
	if err := json.Unmarshal(request("simulate", fiber.Map{"messages": transcript}, 200), &p); err != nil || p.Action != "registering" || !strings.HasPrefix(p.Reply, "¡Gracias!") || !strings.Contains(p.Reply, "número de celular y correo electrónico") || strings.Contains(p.Reply, "edad") {
		t.Fatalf("partial preview: %+v %v", p, err)
	}
	next.Contact = BotAIContactData{Phone: "51900000002", Email: "luz@example.com"}
	transcript = append(transcript, BotAIMessage{Role: "assistant", Content: p.Reply}, BotAIMessage{Role: "user", Content: "51900000002, luz@example.com"})
	if err := json.Unmarshal(request("simulate", fiber.Map{"messages": transcript}, 200), &p); err != nil || p.Action != "confirm" {
		t.Fatalf("complete preview: %+v %v", p, err)
	}
	transcript = append(transcript, BotAIMessage{Role: "assistant", Content: p.Reply}, BotAIMessage{Role: "user", Content: "Sí, confirmo"})
	if err := json.Unmarshal(request("simulate", fiber.Map{"messages": transcript}, 200), &p); err != nil || p.Action != "confirmed" {
		t.Fatalf("preview consent: %+v %v", p, err)
	}
	check(`SELECT count(*) FROM event_bot_interests WHERE account_id=$1`, 0)
	check(`SELECT count(*) FROM bot_ai_sessions WHERE account_id=$1`, 0)
	check(`SELECT count(*) FROM bot_ai_deliveries WHERE account_id=$1`, 0)
	check(`SELECT count(*) FROM bot_ai_profile_updates WHERE account_id=$1`, 0)
	active = uuid.New()
	request("reviews", nil, 404)
	active = account
	makeMessage := func(body string) *domain.Message {
		return &domain.Message{AccountID: account, DeviceID: &device, ChatID: chat.ID, Provider: &provider, MessageType: strPtr("text"), MessageID: uuid.NewString(), Body: &body, Timestamp: time.Now().UTC()}
	}
	var replies []string
	dispatch := func(ctx context.Context, in botAIInbound, body string) error {
		t.Helper()
		target, err := s.repos.Bot.AITarget(ctx, in)
		if err != nil || target == nil {
			t.Fatalf("target: %+v err=%v", target, err)
		}
		msg := makeMessage(body)
		msg.IsFromMe = true
		if err = s.repos.Bot.ReserveAIDelivery(ctx, in, *target, msg.MessageID); err != nil {
			return err
		}
		send := domain.WithMessageSendContext(ctx, domain.MessageSendContext{AccountID: account, ChatID: chat.ID, OperationID: &in.ID, Sender: domain.MessageSender{Origin: "bot_ai", Name: "QA"}})
		replies = append(replies, body)
		return s.repos.Message.Create(send, msg)
	}
	turn := func(body string, human bool) botAIInbound {
		t.Helper()
		msg := makeMessage(body)
		if human {
			msg.IsFromMe = true
			msg.Sender = &domain.MessageSender{Origin: "whatsapp_external"}
		}
		if err := s.repos.Message.Create(repository.WithBotAILiveMessage(ctx), msg); err != nil {
			t.Fatal(err)
		}
		exec(`UPDATE bot_ai_inbox SET available_at=NOW() WHERE account_id=$1 AND state='pending'`, account)
		job, err := s.repos.Bot.ClaimAIJob(ctx)
		if err != nil || job == nil || job.MessageID != msg.ID {
			t.Fatal("missing inbound", err)
		}
		if ok, e := s.repos.Bot.LoadAIJob(ctx, job); !ok || e != nil {
			t.Fatal("not eligible", e)
		}
		if e := s.runBotAITurn(ctx, job.BotAIInbound, dispatch); e != nil {
			t.Fatal(e)
		}
		if e := s.repos.Bot.FinishAIJob(ctx, job, "done"); e != nil {
			t.Fatal(e)
		}
		return job.BotAIInbound
	}
	next = BotAIDecision{Action: "inquiry", Reply: "Tenemos un taller."}
	turn("¿Qué hay?", false)
	check(`SELECT count(*) FROM bot_ai_sessions WHERE account_id=$1 AND followup_at IS NOT NULL`, 0)
	replies = nil
	next.Followup = "allow"
	first := turn("Recuérdame mañana", false)
	check(`SELECT count(*) FROM bot_ai_sessions WHERE account_id=$1 AND followup_at IS NOT NULL`, 1)
	check(`SELECT count(*) FROM event_bot_interests WHERE account_id=$1`, 0)
	exec(`UPDATE bot_ai_sessions SET followup_at=NOW() WHERE account_id=$1`, account)
	jobs, err := s.claimBotAIFollowups(ctx)
	if err != nil || len(jobs) != 1 || jobs[0].in.MessageID != first.MessageID {
		t.Fatal("claim", err)
	}
	if more, e := s.claimBotAIFollowups(ctx); e != nil || len(more) != 0 {
		t.Fatal("claimed twice", e)
	}
	if err = s.dispatchBotAIFollowup(ctx, jobs[0], dispatch); err != nil || len(replies) != 2 || replies[1] != "¿Dudas?" {
		t.Fatalf("followup %q, err %v", replies, err)
	}
	next.Followup = "allow"
	turn("Recuérdame mañana", false)
	check(`SELECT count(*) FROM bot_ai_sessions WHERE account_id=$1 AND followup_at IS NOT NULL`, 0)
	next.Followup = "second"
	turn("Envíame un segundo recordatorio", false)
	check(`SELECT count(*) FROM bot_ai_sessions WHERE account_id=$1 AND followup_at IS NOT NULL`, 1)
	exec(`UPDATE bot_ai_sessions SET followup_at=NOW() WHERE account_id=$1`, account)
	more, err := s.claimBotAIFollowups(ctx)
	if err != nil || len(more) != 1 || !more[0].second {
		t.Fatal("second reminder", err)
	}
	if err = s.dispatchBotAIFollowup(ctx, more[0], dispatch); err != nil || len(replies) != 5 {
		t.Fatal("second dispatch", err)
	}
	check(`SELECT count(*) FROM bot_ai_contact_followups WHERE account_id=$1 AND previous_at IS NOT NULL`, 1)
	turn("Envíame otro recordatorio", false)
	check(`SELECT count(*) FROM bot_ai_sessions WHERE account_id=$1 AND followup_at IS NOT NULL`, 0)
	replies = replies[:1] // subsequent assertions count direct replies only
	next = BotAIDecision{Action: "register", EventID: event.String()}
	ask := turn("Quiero inscribirme", false)
	if len(replies) != 2 || !strings.Contains(replies[1], "nombre completo, correo electrónico y edad") || strings.Contains(replies[1], "celular") {
		t.Fatalf("wrong reply %q", replies)
	}
	check(`SELECT count(*) FROM bot_ai_sessions WHERE account_id=$1 AND followup_at IS NOT NULL`, 0)
	next = BotAIDecision{Action: "answer", Reply: "Gracias", Contact: BotAIContactData{Name: "Luz", LastName: "Paz", Age: 35}}
	turn("Soy Luz Paz, tengo 35 años", false)
	if len(replies) != 3 || !strings.Contains(replies[2], "tu correo electrónico?") || strings.Contains(replies[2], "edad") {
		t.Fatalf("partial data %q", replies)
	}
	next.Contact = BotAIContactData{Name: "Luz", LastName: "Paz", Phone: "51900000002", Age: 35, Email: "luz@example.com", DNI: "12345678", Address: "Av. Lima 23"}
	for _, body := range []string{"Luz Paz", "51900000002", "35 años"} {
		if err := s.repos.Message.Create(repository.WithBotAILiveMessage(ctx), makeMessage(body)); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE bot_ai_inbox SET state='ignored' WHERE account_id=$1 AND state='pending'`, account)
	wantBurst = "Luz Paz\n51900000002\n35 años\nluz@example.com, DNI 12345678, Av. Lima 23"
	turn("luz@example.com, DNI 12345678, Av. Lima 23", false)
	wantBurst = ""
	if len(replies) != 4 || !strings.Contains(replies[3], "¿Confirmas tu inscripción") {
		t.Fatalf("data completed %q", replies)
	}
	check(`SELECT count(*) FROM contacts WHERE account_id=$1 AND age=35 AND last_name='Paz' AND email='luz@example.com' AND dni='12345678' AND address='Av. Lima 23'`, 1)
	next.Contact = BotAIContactData{Email: "nueva@example.com"}
	turn("Cambia mi correo a nueva@example.com", false)
	if len(replies) != 5 || !strings.Contains(replies[4], "actualizar correo electrónico") {
		t.Fatalf("change prompt %q", replies)
	}
	check(`SELECT count(*) FROM contacts WHERE account_id=$1 AND email='luz@example.com'`, 1)
	check(`SELECT count(*) FROM bot_ai_sessions WHERE account_id=$1 AND memory::text LIKE '%example.com%'`, 0)
	turn("Sí, confirmo", false)
	check(`SELECT count(*) FROM contacts WHERE account_id=$1 AND email='nueva@example.com'`, 1)
	if len(replies) != 6 || !strings.Contains(replies[5], "¿Confirmas tu inscripción") {
		t.Fatalf("missing separate confirmation %q", replies)
	}
	replies = replies[len(replies)-2:]
	if s.currentBotAIInbound(ctx, jobs[0].in) {
		t.Fatal("stale follow-up still eligible")
	}
	check(`SELECT count(*) FROM event_bot_interests WHERE account_id=$1 AND status='registering'`, 1)
	check(`SELECT count(*) FROM event_participants p JOIN events e ON e.id=p.event_id WHERE e.account_id=$1 AND p.status='confirmed'`, 0)
	before := calls
	confirmed := turn("Sí, confirmo", false)
	if open, e := s.botAIInterestOpen(ctx, confirmed); e != nil || open {
		t.Fatal("follow-up after signup", e)
	}
	if len(replies) != 3 || !strings.Contains(replies[2], "está confirmada") || calls != before {
		t.Fatalf("confirmation: %q calls=%d/%d", replies, calls, before)
	}
	check(`SELECT count(*) FROM event_participants p JOIN events e ON e.id=p.event_id WHERE e.account_id=$1 AND p.status='confirmed'`, 1)
	check(`SELECT count(*) FROM bot_ai_sessions WHERE account_id=$1 AND followup_at IS NOT NULL`, 0)
	exec(`UPDATE messages SET is_revoked=true WHERE account_id=$1 AND id=$2`, account, ask.MessageID)
	if history, err := s.botAIHistory(ctx, ask, []uuid.UUID{ask.MessageID}); err != nil || len(history) != 0 {
		t.Fatal("revoked content returned", err)
	}
	turn("Intervención del equipo", true)
	turn("Hola", false)
	if calls != before || len(replies) != 3 {
		t.Fatal("bot replied after handoff")
	}
	var page struct {
		Total   int
		Reviews []struct {
			ID        string
			Reason    string
			UpdatedAt time.Time `json:"updated_at"`
			CanResume bool      `json:"can_resume"`
		}
	}
	if err := json.Unmarshal(request("reviews", nil, 200), &page); err != nil || page.Total != 1 || page.Reviews[0].Reason != "human" || !page.Reviews[0].CanResume {
		t.Fatalf("review: %+v %v", page, err)
	}
	endpoint := "reviews/" + page.Reviews[0].ID + "/resume"
	request(endpoint, fiber.Map{"updated_at": time.Now().Add(time.Hour)}, 409)
	request(endpoint, fiber.Map{"updated_at": page.Reviews[0].UpdatedAt}, 200)
	turn("No me escriban más", false)
	check(`SELECT count(*) FROM contacts WHERE account_id=$1 AND do_not_contact`, 1)
	check(`SELECT count(*) FROM bot_ai_sessions WHERE account_id=$1 AND paused AND reason='opt_out'`, 1)
	if len(replies) != 3 || calls != before {
		t.Fatal("unexpected response to opt-out")
	}
}
