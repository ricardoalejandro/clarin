package repository

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/aibot"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/pkg/database"
)

func TestAIBotTrialState(t *testing.T) {
	for _, tc := range []struct {
		reply domain.AIBotReply
		err   error
		want  string
	}{
		{domain.AIBotReply{Text: "Abrimos a las 9."}, nil, "tested"},
		{domain.AIBotReply{Handoff: true}, nil, "handoff"},
		{domain.AIBotReply{AwaitingConfirmation: true, Text: "¿Te paso con el equipo?"}, nil, "handoff"},
		{domain.AIBotPrivateReply(), nil, "handoff"},
		{domain.AIBotScopeReply(), nil, "handoff"},
		{domain.AIBotReply{Handoff: true, Text: "No enviar"}, nil, "handoff"},
		{domain.AIBotReply{Text: "No enviar"}, aibot.ErrUnsafe, "provider_error"},
		{domain.AIBotReply{Handoff: true}, aibot.ErrUnsafe, "provider_error"},
		{domain.AIBotReply{}, nil, "provider_error"},
		{domain.AIBotReply{Text: "  \t"}, nil, "provider_error"},
	} {
		if got := aiTrialState(tc.reply, tc.err); got != tc.want {
			t.Errorf("got %s, want %s", got, tc.want)
		}
	}
}

func TestAIBotConsentRequiresCurrentModelEvidence(t *testing.T) {
	job := AIDelivery{
		Run: AIRun{Account: uuid.New(), ID: uuid.New()}, PendingOffer: uuid.New(),
		IncomingIDs: []uuid.UUID{uuid.New(), uuid.New()}, Question: "Sí,\ncon el equipo, por favor.",
		Profile: domain.AIBotProfile{HandoffNotice: "Te atenderá el equipo en unos minutos."},
	}
	accept := domain.AIBotReply{Consent: "accept", Evidence: job.Question}
	notice := job.Profile.HandoffReply("accepted")
	job.Decision = job.ApplyModelReply(accept)
	if job.Decision != notice || !job.verifiesConsent(&job) {
		t.Fatal("the model's literal evidence did not authorize the configured notice")
	}
	for _, invalid := range []domain.AIBotReply{
		notice,
		{Handoff: true, HandoffReason: "accepted", Evidence: job.Question},
		{Handoff: true, HandoffReason: "accepted", Consent: "accept", Evidence: job.Question},
		{Consent: "accept"},
		{Consent: "accept", Evidence: "Sí,"},
		{Consent: "accept", Evidence: strings.ReplaceAll(job.Question, "\n", " ")},
		{Consent: "accept", Evidence: job.Question + " "},
		{Consent: "decline", Evidence: job.Question},
		{Consent: "unclear"},
	} {
		next := job
		if decision := next.ApplyModelReply(invalid); decision.Handoff || next.verifiesConsent(&next) {
			t.Fatal("invalid or superseded evidence authorized a handoff")
		}
	}
	noOffer := job
	noOffer.PendingOffer = uuid.Nil
	if decision := noOffer.ApplyModelReply(accept); decision.Handoff || noOffer.consent != nil {
		t.Fatal("consent without a pending offer authorized transfer")
	}
	local := job
	local.LocalReply = &domain.AIBotReply{Text: "Aviso local"}
	local.ApplyModelReply(accept)
	if local.consent != nil {
		t.Fatal("a local turn acquired model consent")
	}
	for name, mutate := range map[string]func(*AIDelivery){
		"account":  func(j *AIDelivery) { j.Run.Account = uuid.New() },
		"run":      func(j *AIDelivery) { j.Run.ID = uuid.New() },
		"offer":    func(j *AIDelivery) { j.PendingOffer = uuid.New() },
		"question": func(j *AIDelivery) { j.Question += " Espera." },
		"profile":  func(j *AIDelivery) { j.Profile.HandoffNotice += " Editado" },
	} {
		fresh := job
		mutate(&fresh)
		if fresh.verifiesConsent(&job) {
			t.Fatalf("consent survived a change of %s", name)
		}
	}
	job.IncomingIDs[0] = uuid.New()
	if job.verifiesConsent(&job) {
		t.Fatal("an in-place fragment replacement rewrote the evidence")
	}
}

func TestAIBotDeliveryPostgres(t *testing.T) {
	raw := os.Getenv("CLARIN_BOTS_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("requires a local disposable clarin_bots_test")
	}
	cfg, err := pgxpool.ParseConfig(raw)
	if err != nil || cfg.ConnConfig.Database != "clarin_bots_test" || cfg.ConnConfig.Host != "127.0.0.1" || raw == os.Getenv("DATABASE_URL") {
		t.Fatal("local disposable database required")
	}
	ctx := context.Background()
	root, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("database unavailable")
	}
	defer root.Close()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	databaseName := "clarin_bot_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err = root.Exec(ctx, "CREATE DATABASE "+databaseName)
	check(err)
	defer func() { _, err := root.Exec(ctx, "DROP DATABASE "+databaseName+" WITH (FORCE)"); check(err) }()
	cfg = cfg.Copy()
	cfg.ConnConfig.Database = databaseName
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	check(err)
	defer pool.Close()
	check(database.Migrate(pool))
	exec := func(sql string, params ...any) { t.Helper(); _, err := pool.Exec(ctx, sql, params...); check(err) }
	account, other, admin := uuid.New(), uuid.New(), uuid.New()
	actor := AIBotActor{Account: account, User: admin}
	repos := NewRepositories(pool)
	bots := repos.Bot
	web, cloud, foreign := uuid.New(), uuid.New(), uuid.New()
	linePhone := "51900000000"
	peer := "51900000001"
	jid := peer + "@s.whatsapp.net"
	epoch := "test-session-" + uuid.NewString()
	exec(`INSERT INTO accounts(id,name) VALUES ($1,'Bot fixture'),($2,'Other fixture')`, account, other)
	defer exec(`DELETE FROM accounts WHERE id IN ($1,$2)`, account, other)
	exec(`INSERT INTO users(id,account_id,username,email,password_hash,is_active) VALUES ($1,$2,$3,$4,'fixture',true)`,
		admin, account, admin.String(), admin.String()+"@example.invalid")
	exec(`INSERT INTO user_accounts(user_id,account_id,role) VALUES ($1,$2,'admin'),($1,$3,'agent')`, admin, account, other)
	exec(`INSERT INTO devices(account_id,id,provider,status,receive_messages,phone,jid,api_sending_enabled,phone_number_id)
          VALUES ($1,$2,'whatsapp_web','connected',true,$4,$5,false,NULL),
                 ($1,$3,'whatsapp_cloud_api','connected',true,$4,$5,true,$6),
                 ($7,$8,'whatsapp_web','connected',true,$4,$5,false,NULL)`,
		account, web, cloud, linePhone, linePhone+"@s.whatsapp.net", "373"+time.Now().Format("150405000"), other, foreign)
	exec(`UPDATE devices SET waba_id='80000000068',api_webhook_status='subscribed' WHERE account_id=$1 AND id=$2`, account, cloud)
	exec(`INSERT INTO whatsapp_cloud_credentials(account_id,device_id,access_token_encrypted) VALUES($1,$2,$3)`, account, cloud, []byte("fixture"))
	_, err = repos.Chat.BindWhatsAppOwner(ctx, account, web, linePhone+"@s.whatsapp.net", "9000000000001@lid", epoch)
	check(err)
	_, err = bots.AIOverview(ctx, AIBotActor{Account: other, User: admin})
	if !errors.Is(err, ErrAIBotDenied) {
		t.Fatal("role leaked to another account")
	}
	overview := func() *AIBotOverview { t.Helper(); o, err := bots.AIOverview(ctx, actor); check(err); return o }
	view := overview()
	if len(view.Bots) != 0 || len(view.Lines) != 2 || view.Configured || view.KeyRevision != 0 {
		t.Fatal("bad default account state")
	}
	var qr, api domain.AIBotLine
	for _, l := range view.Lines {
		if !l.Ready {
			t.Fatal(l.Reason)
		}
		if l.DeviceID == web {
			qr = l
		} else {
			api = l
		}
	}
	checkCloudReady := func(label string, ready bool) {
		t.Helper()
		lines := overview().Lines
		if len(lines) != 2 {
			t.Fatal("line selection changed")
		}
		for _, line := range lines {
			if line.Ready != (line.DeviceID == web || ready) {
				t.Fatalf("%s: provider=%s ready=%t", label, line.Provider, line.Ready)
			}
		}
	}
	exec(`UPDATE devices SET waba_id=NULL WHERE account_id=$1 AND id=$2`, account, cloud)
	checkCloudReady("missing WABA", false)
	exec(`UPDATE devices SET waba_id='80000000068',phone_number_id='1234' WHERE account_id=$1 AND id=$2`, account, cloud)
	checkCloudReady("malformed phone ID", false)
	exec(`UPDATE devices SET phone_number_id=$3 WHERE account_id=$1 AND id=$2`, account, cloud, api.Binding)
	exec(`INSERT INTO cloud_coexistence(account_id,device_id) VALUES($1,$2)`, account, cloud)
	checkCloudReady("connected coexistence", true)
	for _, state := range []string{"paused", "offboarded", "reconnect"} {
		exec(`UPDATE cloud_coexistence SET lifecycle=$3 WHERE account_id=$1 AND device_id=$2`, account, cloud, state)
		checkCloudReady(state, false)
	}
	exec(`DELETE FROM cloud_coexistence WHERE account_id=$1 AND device_id=$2`, account, cloud)
	check(bots.ReplaceAIKey(ctx, actor, 0, []byte(strings.Repeat("x", 64))))
	if !errors.Is(bots.ReplaceAIKey(ctx, actor, 0, nil), ErrAIBotConflict) {
		t.Fatal("stale key overwrite")
	}
	profile := domain.AIBotProfile{Name: "Luna", Tone: "friendly", Personality: "Atenta", Topics: "Horarios", Boundaries: "No cobrar", Knowledge: "De lunes a viernes"}
	draft := func() AIBotChange {
		id, err := bots.SaveAIProfile(ctx, actor, AIBotChange{}, profile)
		check(err)
		return AIBotChange{ID: id, Revision: 1, KeyRevision: 1}
	}
	try := func(change AIBotChange, reply domain.AIBotReply) uuid.UUID {
		t.Helper()
		trial, err := bots.ReserveAITrial(ctx, actor, change)
		check(err)
		check(bots.CompleteAITrial(ctx, actor, change, trial.Run, reply, nil))
		return trial.Run
	}
	settings := func(line domain.AIBotLine) domain.AIBotActivation {
		return domain.AIBotActivation{DeviceID: line.DeviceID, Provider: line.Provider, Phone: line.Phone, Audience: "pilot", PilotPhones: []string{peer}, DailyLimit: 100, Confirmed: true}
	}
	// New drafts select a model while pre-selector profiles retain Luna.
	profile.Model = "gpt-6.1-terra"
	profile.Instructions = []domain.AIBotInstruction{
		{ID: uuid.NewString(), Text: "Usa frases cortas."},
		{ID: uuid.NewString(), Text: "Ofrece un ejemplo.", Disabled: true},
	}
	published := profile.Clone()
	first := draft()
	t.Run("daily_private_allowance", func(t *testing.T) {
		if domain.AIBotTrialsDaily != 1000 || domain.AIBotAccountDaily != 1000 {
			t.Fatal("unexpected private or account daily limit")
		}
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		// During the first UTC minute the burst limit always takes precedence.
		var firstMinute bool
		if err := tx.QueryRow(ctx, `SELECT now() - `+aiBotToday+` < interval '1 minute'`).Scan(&firstMinute); err != nil {
			t.Fatal(err)
		}
		if firstMinute {
			t.Skip("daily window is still inside the first burst window")
		}
		_, err = tx.Exec(ctx, `INSERT INTO ai_bot_runs(account_id,bot_id,actor_id,requested_at,state)
			SELECT $1,$2,$3,`+aiBotToday+` - CASE WHEN i=0 THEN interval '1 day' ELSE interval '0' END,'generating'
			FROM generate_series(0,999) i`, account, first.ID, admin)
		if err != nil {
			t.Fatal(err)
		}
		if err := aiBudget(ctx, tx, account, first.ID, nil, 0); err != nil {
			t.Fatalf("the 1000th private request should still fit: %v", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ai_bot_runs(account_id,bot_id,actor_id,requested_at,state)
			VALUES($1,$2,$3,now(),'generating')`, account, first.ID, admin); err != nil {
			t.Fatal(err)
		}
		if aiBudget(ctx, tx, account, first.ID, nil, 0) != ErrAIPrivateDaily ||
			!errors.Is(aiBudget(ctx, tx, account, first.ID, &web, 100), ErrAIBotLimit) {
			t.Fatal("a private or published agent exceeded the shared daily account limit")
		}
		if err := aiBudget(ctx, tx, other, first.ID, nil, 0); err != nil {
			t.Fatal("another account was charged")
		}
	})
	answer := domain.AIBotReply{Text: "De lunes a viernes."}
	handoff := domain.AIBotReply{Handoff: true}
	redirected := try(first, handoff)
	var trialState string
	check(pool.QueryRow(ctx, `SELECT state FROM ai_bot_runs WHERE account_id=$1 AND id=$2 AND publication_id IS NULL`, account, redirected).Scan(&trialState))
	view = overview()
	if trialState != "handoff" || view.Trials != 1 || view.Requests != 1 || view.Bots[0].Tested || view.Bots[0].Usage != (domain.AIBotUsage{}) {
		t.Fatal("a private handoff should count only as a trial request")
	}
	if !errors.Is(bots.CompleteAITrial(ctx, actor, first, redirected, answer, nil), ErrAIBotConflict) ||
		!errors.Is(bots.ActivateAI(ctx, actor, first, settings(qr), qr), ErrAIBotTest) {
		t.Fatal("a private handoff allowed replay or activation")
	}
	try(first, answer)
	try(first, handoff)
	view = overview()
	if !view.Bots[0].Tested || view.Trials != 3 {
		t.Fatal("a subsequent private handoff invalidated a successful trial or lost usage")
	}
	profile.Model = ""
	profile.Instructions = nil
	second := draft()
	try(second, answer)
	check(bots.ActivateAI(ctx, actor, first, settings(qr), qr))
	if !errors.Is(bots.ActivateAI(ctx, actor, second, settings(api), api), ErrAIBotLine) {
		t.Fatal("QR+Cloud both active on the same line")
	}
	publication := func(change AIBotChange) *domain.AIBotPublication {
		t.Helper()
		for _, bot := range overview().Bots {
			if bot.ID == change.ID && bot.Publication != nil {
				return bot.Publication
			}
		}
		t.Fatal("missing publication")
		return nil
	}
	live := publication(first)
	if !live.Ready || !live.Active || live.Model != "gpt-6.1-terra" {
		t.Fatal("activation lost")
	}
	first.PublicationID = &live.ID
	t.Run("custom_limits", func(t *testing.T) {
		testAIBotCustomLimits(t, pool, bots, admin, other, first, *live)
	})
	if !errors.Is(bots.DeleteAIProfile(ctx, actor, first), ErrAIBotConflict) {
		t.Fatal("deleted active bot")
	}
	modified := profile
	modified.Name = "Otro borrador"
	modified.Model = "gpt-6.2-sol"
	_, err = bots.SaveAIProfile(ctx, actor, first, modified)
	check(err)
	revisedDraft := first
	revisedDraft.Revision++
	if !errors.Is(bots.ActivateAI(ctx, actor, revisedDraft, settings(qr), qr), ErrAIBotTest) {
		t.Fatal("model change did not require a new private test")
	}
	for _, b := range overview().Bots {
		if b.ID == first.ID {
			expected := modified
			expected.Instructions = published.Instructions
			if b.Tested || !b.Profile.Equal(expected) || b.Publication.Model != live.Model || !b.Publication.Ready {
				t.Fatal("a legacy update lost instructions or modified the publication")
			}
		} else if b.ID == second.ID && b.Profile.Instructions != nil {
			t.Fatal("instructions leaked across assistants")
		}
	}
	if _, err = bots.SaveAIProfile(ctx, actor, first, profile); !errors.Is(err, ErrAIBotConflict) {
		t.Fatal("stale draft overwrite")
	}
	cleared := modified
	cleared.Model = ""
	cleared.Instructions = []domain.AIBotInstruction{}
	_, err = bots.SaveAIProfile(ctx, actor, revisedDraft, cleared)
	check(err)
	for _, b := range overview().Bots {
		if b.ID == first.ID && (b.Revision != revisedDraft.Revision+1 || b.Profile.Model != modified.Model ||
			b.Profile.Instructions == nil || len(b.Profile.Instructions) != 0 || b.Tested || !b.Publication.Ready) {
			t.Fatal("explicit clear failed or reset the selected model")
		}
	}
	enqueue := func(line domain.AIBotLine, body string) *domain.Message {
		t.Helper()
		exec(`UPDATE ai_bot_publications SET activated_at=now()-interval '10 seconds' WHERE account_id=$1 AND active`, account)
		chat, err := repos.Chat.GetOrCreate(ctx, account, line.DeviceID, jid, "Contacto ficticio")
		check(err)
		kind, status := "text", "received"
		msg := &domain.Message{AccountID: account, DeviceID: &line.DeviceID, ChatID: chat.ID, MessageID: uuid.NewString(),
			FromJID: &jid, Body: &body, Provider: &line.Provider, MessageType: &kind, Timestamp: time.Now(), Status: &status,
			Forwarding: domain.MessageForwarding{State: domain.ForwardingNotForwarded}}
		event := ctx
		if line.DeviceID == web {
			event = WithCompanionSession(ctx, epoch)
		}
		check(repos.Message.Create(event, msg))
		if line.DeviceID == cloud {
			check(repos.WhatsAppAPI.UpdateChatServiceWindow(ctx, chat.ID, line.Provider, true, msg.Timestamp))
		}
		bots.EnqueueAI(event, msg, line.Provider, line.Session)
		bots.EnqueueAI(event, msg, line.Provider, line.Session)
		exec(`UPDATE ai_bot_runs SET created_at=now()-interval '3 seconds' WHERE account_id=$1 AND incoming_id=$2`, account, msg.ID)
		return msg
	}
	claim := func() *AIRun {
		t.Helper()
		run, err := bots.ClaimAI(ctx)
		check(err)
		if run == nil || run.Account != account {
			t.Fatal("no work for enrolled private reply")
		}
		return run
	}
	assertEmpty := func() {
		t.Helper()
		run, err := bots.ClaimAI(ctx)
		check(err)
		if run != nil {
			t.Fatal("duplicate or ineligible work")
		}
	}
	reserve := func() *AIDelivery {
		t.Helper()
		run := claim()
		job, err := bots.ReserveAI(ctx, *run)
		check(err)
		return job
	}
	skip := func(run AIRun) { t.Helper(); check(bots.FinishAI(ctx, run, "skipped", nil)) }
	assertBlocked := func(run AIRun) {
		t.Helper()
		if _, err := bots.ReserveAI(ctx, run); !errors.Is(err, ErrAIBotConflict) && !errors.Is(err, ErrAIBotDenied) {
			t.Fatalf("expected delivery denial, got %v", err)
		}
		skip(run)
	}
	cloudSibling := enqueue(api, "Cloud no habilitado")
	assertEmpty()
	in := enqueue(qr, "Hola")
	firstJob := reserve()
	verifyAgentSignalScope(t, repos, firstJob, in.MessageID)
	if firstJob.Incoming != in.ID || !firstJob.Profile.Equal(published) || firstJob.Line.Session != epoch {
		t.Fatal("new draft or wrong target escaped into publication")
	}
	assertEmpty()
	staleJob := *firstJob
	staleJob.Profile = firstJob.Profile.Clone()
	staleJob.Profile.Instructions[1].Disabled = false
	if !errors.Is(bots.BeginAISend(ctx, &staleJob), ErrAIBotConflict) {
		t.Fatal("an instruction changed between reservation and physical send")
	}
	check(bots.BeginAISend(ctx, firstJob))
	if err := bots.NoteAIManual(ctx, account, web, in.ChatID); !errors.Is(err, ErrAIBotSending) {
		t.Fatalf("QR operator bypassed the bot on the same line: %v", err)
	}
	if err := bots.NoteAIManual(ctx, account, cloud, cloudSibling.ChatID); !errors.Is(err, ErrAIBotSending) {
		t.Fatalf("manual Cloud send bypassed a QR bot already sending to the same peer: %v", err)
	}
	if !errors.Is(bots.BeginAISend(ctx, firstJob), ErrAIBotConflict) {
		t.Fatal("duplicate physical handoff")
	}
	// Exercise the echo-before-response race on the QR path.
	sent, body := "sent", "Hola, ¿en qué te ayudo?"
	reply := &domain.Message{AccountID: account, DeviceID: &web, ChatID: in.ChatID, MessageID: uuid.NewString(), Body: &body, MessageType: in.MessageType,
		IsFromMe: true, Status: &sent, Timestamp: time.Now(), Sender: &domain.MessageSender{Origin: "whatsapp_external"}}
	check(repos.Message.Create(ctx, reply))
	echo := reply.ID
	reply.ID = uuid.Nil
	sendCtx := domain.WithMessageSendContext(ctx, domain.MessageSendContext{AccountID: account, ChatID: in.ChatID,
		Sender: domain.MessageSender{Origin: "ai_bot", Name: profile.Name}, BeforeProviderSend: func(context.Context) error { return nil }})
	check(repos.Message.Create(sendCtx, reply))
	if reply.ID != echo {
		t.Fatal("did not attach attribution to existing echo")
	}
	check(bots.FinishAI(ctx, firstJob.Run, "sent", &reply.ID))
	enqueue(qr, "Horario")
	secondJob := reserve()
	if len(secondJob.History) != 1 || secondJob.History[0].Answer != body {
		t.Fatal("missing current-publication context")
	}
	latest := enqueue(qr, "¿El martes?")
	if !errors.Is(bots.BeginAISend(ctx, secondJob), ErrAIBotConflict) {
		t.Fatal("sent after a newer message")
	}
	skip(secondJob.Run)
	next := reserve()
	if next.Incoming != latest.ID {
		t.Fatal("latest turn was lost")
	}
	check(bots.PauseAI(ctx, actor, first))
	if _, err := bots.AgentSignals(ctx, next); !errors.Is(err, ErrAIBotConflict) {
		t.Fatalf("typing survived pause: %v", err)
	}
	if !errors.Is(bots.BeginAISend(ctx, next), ErrAIBotConflict) {
		t.Fatal("sent after pause")
	}
	skip(next.Run)
	check(bots.ActivateAI(ctx, actor, second, settings(qr), qr))
	enqueue(qr, "Mientras se reconecta")
	reconnect := reserve()
	_, err = repos.Chat.BindWhatsAppOwner(ctx, account, web, linePhone+"@s.whatsapp.net", "9000000000001@lid", "new-companion-fixture")
	check(err)
	if publication(second).Ready || !errors.Is(bots.BeginAISend(ctx, reconnect), ErrAIBotConflict) {
		t.Fatal("new QR session inherited approval")
	}
	skip(reconnect.Run)
	second.PublicationID = &publication(second).ID
	check(bots.PauseAI(ctx, actor, second))
	second.PublicationID = &publication(second).ID
	check(bots.ActivateAI(ctx, actor, second, settings(api), api))
	// The same inbound can arrive under a different provider message ID
	// immediately after the administrator switches from QR to Cloud.
	enqueue(api, "Hola")
	assertBlocked(*claim())
	// A line can lose its subscription before a worker spends a model call.
	enqueue(api, "Suscripción pendiente")
	exec(`UPDATE devices SET api_webhook_status='subscription_error' WHERE account_id=$1 AND id=$2`, account, cloud)
	if publication(second).Ready {
		t.Fatal("subscription failure still shown as ready")
	}
	assertBlocked(*claim())
	exec(`UPDATE devices SET api_webhook_status='receiving' WHERE account_id=$1 AND id=$2`, account, cloud)
	// A receipt can arrive before an outgoing message has been persisted.
	// Creating its queue on a pre-upgrade line must not revoke the bot or
	// give a regular Cloud line permission to request a historical import.
	sync := CloudSync{DB: pool}
	check(sync.QueueBatch(ctx, account, cloud, "mutation", "early-receipt", []byte("fixture")))
	var queued bool
	check(pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM cloud_sync_batches b JOIN cloud_coexistence c
		USING(account_id,device_id,generation) WHERE b.account_id=$1 AND b.device_id=$2
		AND b.kind='mutation' AND b.fingerprint='early-receipt' AND b.state='pending')`, account, cloud).Scan(&queued))
	if !queued || !publication(second).Ready {
		t.Fatal("queuing an early receipt changed the original bot binding")
	}
	count, err := sync.Request(ctx, account, cloud, false, true)
	check(err)
	if count != 0 {
		t.Fatal("queuing a receipt authorized an import on an ordinary Cloud line")
	}
	cloudIncoming := enqueue(api, "¿Abren?")
	cloudJob := reserve()
	verifyAgentSignalScope(t, repos, cloudJob, cloudIncoming.MessageID)
	if cloudJob.Line.DeviceID != cloud || len(cloudJob.History) != 0 {
		t.Fatal("Cloud selected another line's context")
	}
	checkStopped := func(reason string) {
		t.Helper()
		if publication(second).Ready || !errors.Is(bots.BeginAISend(ctx, cloudJob), ErrAIBotConflict) {
			t.Fatalf("approval survived %s after generation", reason)
		}
	}
	exec(`UPDATE devices SET api_webhook_status='subscription_error' WHERE account_id=$1 AND id=$2`, account, cloud)
	checkStopped("loss of subscription")
	exec(`UPDATE devices SET api_webhook_status='subscribed',waba_id='70000000068' WHERE account_id=$1 AND id=$2`, account, cloud)
	checkStopped("switch to another WABA")
	exec(`UPDATE devices SET waba_id='80000000068' WHERE account_id=$1 AND id=$2`, account, cloud)
	// Exercise the other lazy path on a legacy coexistence line, then a
	// real new enrolment under the same WABA and token.
	exec(`DELETE FROM cloud_coexistence WHERE account_id=$1 AND device_id=$2`, account, cloud)
	exec(`UPDATE devices SET capabilities='["coexistence"]'::jsonb WHERE account_id=$1 AND id=$2`, account, cloud)
	count, err = sync.Request(ctx, account, cloud, false, true)
	check(err)
	if count != 1 || !publication(second).Ready {
		t.Fatal("materializing the original import window changed the bot binding")
	}
	exec(`DELETE FROM cloud_coexistence WHERE account_id=$1 AND device_id=$2`, account, cloud)
	check(sync.Enrol(ctx, account, cloud))
	checkStopped("switch to coexistence")
	exec(`DELETE FROM cloud_coexistence WHERE account_id=$1 AND device_id=$2`, account, cloud)
	exec(`UPDATE devices SET capabilities=DEFAULT WHERE account_id=$1 AND id=$2`, account, cloud)
	if !publication(second).Ready {
		t.Fatal("ordinary Cloud line remained unavailable")
	}
	exec(`UPDATE chats SET customer_service_window_expires_at=now()-interval '1 second' WHERE account_id=$1 AND id=$2`, account, cloudJob.Chat)
	if !errors.Is(bots.BeginAISend(ctx, cloudJob), ErrAIBotConflict) {
		t.Fatal("expired window accepted")
	}
	skip(cloudJob.Run)
	enqueue(api, "Nueva consulta")
	active := reserve()
	exec(`UPDATE user_accounts SET role='agent' WHERE account_id=$1 AND user_id=$2`, account, admin)
	if !errors.Is(bots.BeginAISend(ctx, active), ErrAIBotConflict) {
		t.Fatal("revoked administrator still authorizes")
	}
	skip(active.Run)
	exec(`UPDATE user_accounts SET role='admin' WHERE account_id=$1 AND user_id=$2`, account, admin)
	if publication(second).Active {
		t.Fatal("restoring role silently reactivated publication")
	}
	enqueue(api, "Sin confirmar")
	assertEmpty()
	second.PublicationID = &publication(second).ID
	check(bots.ActivateAI(ctx, actor, second, settings(api), api))
	enqueue(api, "Cambio de acceso")
	deactivated := reserve()
	exec(`UPDATE users SET is_active=false WHERE id=$1`, admin)
	if _, err := bots.AIOverview(ctx, actor); !errors.Is(err, ErrAIBotDenied) {
		t.Fatal("disabled operator accessed reports")
	}
	exec(`UPDATE users SET is_active=true WHERE id=$1`, admin)
	if publication(second).Active || !errors.Is(bots.BeginAISend(ctx, deactivated), ErrAIBotConflict) {
		t.Fatal("restoring an operator reauthorized an old reply")
	}
	skip(deactivated.Run)
	second.PublicationID = &publication(second).ID
	check(bots.ActivateAI(ctx, actor, second, settings(api), api))
	enqueue(api, "Comprobar versión del modelo")
	modelRun := reserve()
	exec(`UPDATE ai_bot_publications SET model='previous' WHERE account_id=$1 AND bot_id=$2`, account, second.ID)
	if publication(second).Ready || !errors.Is(bots.BeginAISend(ctx, modelRun), ErrAIBotConflict) {
		t.Fatal("changed model inherited publication")
	}
	skip(modelRun.Run)
	exec(`UPDATE ai_bot_publications SET model=$3 WHERE account_id=$1 AND bot_id=$2`, account, second.ID, aibot.Model)
	exec(`UPDATE ai_bots SET tested_model='previous' WHERE account_id=$1 AND id=$2`, account, second.ID)
	second.PublicationID = &publication(second).ID
	if !errors.Is(bots.ActivateAI(ctx, actor, second, settings(api), api), ErrAIBotTest) {
		t.Fatal("accepted a trial against a different model")
	}
	exec(`UPDATE ai_bots SET tested_model=$3 WHERE account_id=$1 AND id=$2`, account, second.ID, aibot.Model)
	enqueue(api, "Otra")
	run := claim()
	exec(`UPDATE contacts SET do_not_contact=true WHERE account_id=$1 AND jid=$2`, account, jid)
	assertBlocked(*run)
	exec(`UPDATE contacts SET do_not_contact=false WHERE account_id=$1 AND jid=$2`, account, jid)
	// A matching companion echo must not silence Cloud for 24 hours.
	// A mobile message with different content on that same line still does.
	shadow := *reply
	shadow.MessageID, shadow.ID, shadow.Timestamp = uuid.NewString(), uuid.Nil, time.Now()
	shadow.Sender = &domain.MessageSender{Origin: "whatsapp_external"}
	check(repos.Message.Create(ctx, &shadow))
	enqueue(api, "Consulta tras el eco")
	skip(reserve().Run)
	exec(`UPDATE messages SET body='Interviene una persona desde el teléfono' WHERE account_id=$1 AND id=$2`, account, shadow.ID)
	enqueue(api, "Mensaje tras la respuesta del móvil")
	assertBlocked(*claim())
	exec(`UPDATE messages SET body=$3 WHERE account_id=$1 AND id=$2`, account, shadow.ID, body)
	// Race an operator on QR with a Cloud publication on the same number.
	// If the operator takes the lock first, no provider stanza exists yet:
	// the manual reservation alone must make the generated reply obsolete.
	// Keep only these four simulated attempts outside the ten-minute
	// per-conversation quota once they finish, like separate operator shifts.
	ageAttempt := func(run AIRun) {
		exec(`UPDATE ai_bot_runs SET requested_at=now()-interval '11 minutes' WHERE account_id=$1 AND id=$2`, account, run.ID)
	}
	for i := 0; i < 3; i++ {
		enqueue(api, "Confirmación del horario de mañana")
		job := reserve()
		manualResult, botResult := make(chan error, 1), make(chan error, 1)
		start := make(chan struct{})
		go func() { <-start; manualResult <- bots.NoteAIManual(ctx, account, web, shadow.ChatID) }()
		go func() { <-start; botResult <- bots.BeginAISend(ctx, job) }()
		close(start)
		humanErr, botErr := <-manualResult, <-botResult
		switch {
		case humanErr == nil && errors.Is(botErr, ErrAIBotConflict):
			skip(job.Run)
			exec(`DELETE FROM ai_bot_chat_controls WHERE account_id=$1 AND manual_at IS NOT NULL`, account)
		case errors.Is(humanErr, ErrAIBotSending) && botErr == nil:
			check(bots.FinishAI(ctx, job.Run, "provider_error", nil))
		default:
			t.Fatalf("expected one winner for the same peer: human=%v bot=%v", humanErr, botErr)
		}
		ageAttempt(job.Run)
	}
	enqueue(api, "¿El horario incluye los domingos?")
	manualFirst := reserve()
	check(bots.NoteAIManual(ctx, account, web, shadow.ChatID))
	if !errors.Is(bots.BeginAISend(ctx, manualFirst), ErrAIBotConflict) {
		t.Fatal("the QR reservation alone did not stop a generated Cloud reply")
	}
	skip(manualFirst.Run)
	ageAttempt(manualFirst.Run)
	exec(`DELETE FROM ai_bot_chat_controls WHERE account_id=$1 AND manual_at IS NOT NULL`, account)
	enqueue(api, "Enviando por QR")
	pending := reserve()
	manual := uuid.New()
	exec(`INSERT INTO chat_send_operations(account_id,id,user_id,request_hash,provider_chat_id)
         VALUES($1,$2,$3,'fixture',$4)`, account, manual, admin, shadow.ChatID)
	if !errors.Is(bots.BeginAISend(ctx, pending), ErrAIBotConflict) {
		t.Fatal("pending human send did not cancel bot")
	}
	skip(pending.Run)
	exec(`UPDATE chat_send_operations SET state='sent' WHERE account_id=$1 AND id=$2`, account, manual)
	enqueue(api, "Nueva sesión")
	oldLine := reserve()
	exec(`UPDATE whatsapp_cloud_credentials SET updated_at=clock_timestamp() WHERE account_id=$1 AND device_id=$2`, account, cloud)
	if publication(second).Ready || !errors.Is(bots.BeginAISend(ctx, oldLine), ErrAIBotConflict) {
		t.Fatal("cloud generation changed during turn")
	}
	skip(oldLine.Run)
	second.PublicationID = &publication(second).ID
	if !errors.Is(bots.ActivateAI(ctx, actor, second, settings(api), api), ErrAIBotLine) {
		t.Fatal("reused stale cloud credentials")
	}
	for _, line := range overview().Lines {
		if line.DeviceID == cloud {
			api = line
		}
	}
	check(bots.ActivateAI(ctx, actor, second, settings(api), api))
	exec(`UPDATE messages SET sender='{"origin":"manual"}'::jsonb WHERE account_id=$1 AND id=$2`, account, shadow.ID)
	previousTopic := enqueue(api, "¿También el jueves?")
	assertBlocked(*claim())
	exec(`UPDATE messages SET timestamp=now()-interval '25 hours' WHERE account_id=$1 AND id=$2`, account, shadow.ID)
	// This is a separate request, outside the six-second burst. A question
	// followed immediately by another sentence needs the contextual model.
	exec(`UPDATE messages SET timestamp=now()-interval '10 seconds' WHERE account_id=$1 AND id=$2`, account, previousTopic.ID)
	sendCloud := func(job *AIDelivery, source *domain.Message) *domain.Message {
		t.Helper()
		check(bots.BeginAISend(ctx, job))
		msg := &domain.Message{AccountID: account, DeviceID: &cloud, ChatID: source.ChatID, MessageID: uuid.NewString(),
			IsFromMe: true, MessageType: source.MessageType, Body: &job.Decision.Text, Status: &sent, Timestamp: time.Now(),
			Provider: &api.Provider, Sender: &domain.MessageSender{Origin: "ai_bot", Name: profile.Name}}
		check(repos.Message.Create(ctx, msg))
		check(bots.FinishAIDecision(ctx, job.Run, "sent", &msg.ID, job.Decision))
		return msg
	}
	// Simulate the same attempts in one shift. An exhausted quota cannot
	// offer a transfer it has no budget to confirm, nor pause the chat.
	exec(`UPDATE ai_bot_runs SET requested_at=now() WHERE account_id=$1 AND chat_id=$2 AND requested_at IS NOT NULL`, account, oldLine.Chat)
	quotaRequest := enqueue(api, "¿Podrían atenderme?")
	limited := reserve()
	if limited.LocalReply == nil || limited.Decision.ReplyFallback != "limit" || limited.Decision.Text == "" ||
		limited.Decision.Handoff || limited.Decision.AwaitingConfirmation || handoffAction(limited.Decision) != "" {
		t.Fatal("an unavailable model promised a transfer")
	}
	sendCloud(limited, quotaRequest)
	exec(`UPDATE ai_bot_runs SET requested_at=now()-interval '11 minutes'
		WHERE account_id=$1 AND chat_id=$2 AND requested_at IS NOT NULL`, account, oldLine.Chat)
	// The model's short history omits offers. An older answer can therefore
	// look like an immediate echo even when the customer just responded to
	// the real, more recent confirmation question.
	const confirmation = "Sí, por favor\ncomunícame con el equipo"
	source := enqueue(api, "¿Cómo puedo pedir que me atienda el equipo?")
	example := reserve()
	if len(example.History) != 0 || example.LocalReply != nil {
		t.Fatal("the limit notification must stay out of the model history")
	}
	example.Decision = example.ApplyModelReply(domain.AIBotReply{Text: confirmation})
	sendCloud(example, source)
	humanRequest := enqueue(api, "Quiero hablar con un asesor")
	offer := reserve()
	if offer.LocalReply != nil || offer.PendingOffer != uuid.Nil || len(offer.History) != 1 {
		t.Fatal("the initial request should reach the contextual model")
	}
	offer.Decision = offer.ApplyModelReply(domain.AIBotReply{Handoff: true, HandoffReason: "requested"})
	if offer.Decision.Handoff || !offer.Decision.AwaitingConfirmation || offer.Decision.Text != domain.AIHandoffPrompt {
		t.Fatalf("legacy publication bypassed confirmation for synthetic %q: %+v", offer.Question, offer.Decision)
	}
	forged := *offer
	forged.Decision = offer.Profile.HandoffReply("accepted")
	if !errors.Is(bots.FinishAI(ctx, offer.Run, "handoff", nil), ErrAIBotConflict) {
		t.Fatal("direct settlement manufactured a silent handoff")
	}
	if !errors.Is(bots.BeginAISend(ctx, &forged), ErrAIBotConflict) {
		t.Fatal("a worker decision manufactured consent")
	}
	prompt := sendCloud(offer, humanRequest)
	positive := enqueue(api, "Sí, por favor")
	enqueue(api, "comunícame con el equipo")
	setQuote := func(id string) {
		exec(`UPDATE messages SET quoted_message_id=$3 WHERE account_id=$1 AND id=$2`, account, positive.ID, id)
	}
	setQuote(prompt.MessageID)
	consent := reserve()
	if consent.LocalReply != nil || consent.PendingOffer != offer.Run.ID ||
		consent.Question != confirmation || !domain.AIBotReflected(consent.Question, consent.History) {
		t.Fatal("the full confirmation turn did not reach the contextual model")
	}
	var charged int
	check(pool.QueryRow(ctx, `SELECT count(*) FROM ai_bot_runs WHERE account_id=$1 AND id IN ($2,$3)
		AND requested_at IS NOT NULL`, account, offer.Run.ID, consent.Run.ID).Scan(&charged))
	if charged != 2 {
		t.Fatal("handoff turns were not accounted for as model calls")
	}
	rejectConsent := func(job *AIDelivery, reason string) {
		t.Helper()
		if err := bots.BeginAISend(ctx, job); !errors.Is(err, ErrAIBotConflict) {
			t.Fatalf("handoff with %s: expected a conflict, got %v", reason, err)
		}
	}
	forged = *consent
	forged.Decision = consent.Profile.HandoffReply("accepted")
	rejectConsent(&forged, "only a forged notice")
	forged.ApplyModelReply(domain.AIBotReply{Handoff: true, HandoffReason: "accepted"})
	rejectConsent(&forged, "an unsupported acceptance claim")
	forged.Decision = consent.Profile.ModelFailure(false)
	rejectConsent(&forged, "a repeated offer after a model failure during confirmation")
	consent.Decision = consent.ApplyModelReply(domain.AIBotReply{Consent: "accept", Evidence: consent.Question})
	if !consent.Decision.Handoff || consent.Decision.HandoffReason != "accepted" || consent.Decision.Text != domain.AIHandoffNotice {
		t.Fatal("legacy publication did not respect explicit consent")
	}
	forged = *consent
	forged.Decision.Text += " Otro aviso"
	rejectConsent(&forged, "an altered notice")
	exec(`UPDATE ai_bot_runs SET requested_at=NULL WHERE account_id=$1 AND id=$2`, account, consent.Run.ID)
	rejectConsent(consent, "no model reservation")
	exec(`UPDATE ai_bot_runs SET requested_at=now() WHERE account_id=$1 AND id=$2`, account, consent.Run.ID)
	exec(`UPDATE ai_bot_runs SET confirmation_expires_at=now()-interval '1 second' WHERE account_id=$1 AND id=$2`, account, offer.Run.ID)
	rejectConsent(consent, "an expired offer")
	exec(`UPDATE ai_bot_runs SET confirmation_expires_at=now()+interval '10 minutes' WHERE account_id=$1 AND id=$2`, account, offer.Run.ID)
	exec(`UPDATE messages SET is_revoked=true WHERE account_id=$1 AND id=$2`, account, prompt.ID)
	rejectConsent(consent, "a revoked offer")
	exec(`UPDATE messages SET is_revoked=false WHERE account_id=$1 AND id=$2`, account, prompt.ID)
	// A reply to another message, even in this same chat, is not an
	// answer to the offer. Recheck at the last step before WhatsApp.
	setQuote(previousTopic.MessageID)
	rejectConsent(consent, "a fragment quoting an unrelated message")
	setQuote(prompt.MessageID)
	check(bots.BeginAISend(ctx, consent))
	check(bots.FinishAIDecision(ctx, consent.Run, "provider_error", nil, consent.Decision))
	assertEmpty()
	enqueue(api, "¿Mañana?")
	assertBlocked(*claim())
	approved := publication(second)
	controls, err := bots.AIConversations(ctx, actor, second.ID, approved.ID, peer)
	check(err)
	if len(controls) != 1 || controls[0].State != "handoff" {
		t.Fatal("handoff missing")
	}
	verifyAgentConversationPages(t, actor, bots, controls[0], cloud)
	// A takeover dialog may stay open while the profile changes. Keep the
	// old thread readable but never resume automation for that generation.
	exec(`UPDATE chats SET cloud_address_retired_at=now() WHERE account_id=$1 AND id=$2`, account, controls[0].ID)
	retired, err := repos.Chat.GetByID(ctx, controls[0].ID)
	check(err)
	retiredRows, err := bots.AIConversations(ctx, actor, second.ID, approved.ID, peer)
	check(err)
	if retired == nil || retired.CloudAddressRetiredAt == nil || len(retiredRows) != 0 ||
		!errors.Is(bots.ControlAIConversation(ctx, actor, second.ID, approved.ID, controls[0].ID, controls[0].Version, false), ErrAIBotControl) {
		t.Fatal("retired address must be retained only for history")
	}
	exec(`UPDATE chats SET cloud_address_retired_at=NULL WHERE account_id=$1 AND id=$2`, account, controls[0].ID)
	foreignActor := AIBotActor{Account: other, User: admin}
	foreignRows, err := bots.AIConversations(ctx, foreignActor, second.ID, approved.ID, peer)
	check(err)
	if len(foreignRows) > 0 || !errors.Is(bots.ControlAIConversation(ctx, foreignActor, second.ID, approved.ID, controls[0].ID, controls[0].Version, false), ErrAIBotDenied) {
		t.Fatal("ownership crossed tenant")
	}
	// Admin authority on both accounts must not expose usage or a chat from
	// the first account to a request made in the context of the second one.
	exec(`UPDATE user_accounts SET role='admin' WHERE account_id=$1 AND user_id=$2`, other, admin)
	foreignView, err := bots.AIOverview(ctx, foreignActor)
	check(err)
	foreignRows, err = bots.AIConversations(ctx, foreignActor, second.ID, approved.ID, peer)
	check(err)
	if len(foreignRows) != 0 || len(foreignView.Bots) != 0 || foreignView.Requests != 0 || foreignView.Trials != 0 ||
		foreignView.Configured || len(foreignView.Lines) != 1 || foreignView.Lines[0].DeviceID != foreign ||
		!errors.Is(bots.ControlAIConversation(ctx, foreignActor, second.ID, approved.ID, controls[0].ID, controls[0].Version, false), ErrAIBotControl) {
		t.Fatal("another account's administrator could see or control this publication")
	}
	check(bots.ControlAIConversation(ctx, actor, second.ID, approved.ID, controls[0].ID, controls[0].Version, false))
	enqueue(api, "Cambio de clave")
	rotating := reserve()
	exec(`UPDATE ai_bot_runs SET requested_at=now()-interval '11 minutes' WHERE account_id=$1 AND publication_id IS NULL`, account)
	design, err := bots.ReserveAIDesign(ctx, actor, 1)
	check(err)
	if !errors.Is(bots.CompleteAIDesign(ctx, foreignActor, 1, design.Run, true), ErrAIBotConflict) ||
		!errors.Is(bots.CompleteAITrial(ctx, actor, second, design.Run, answer, nil), ErrAIBotConflict) {
		t.Fatal("a design consultation crossed account or draft boundaries")
	}
	inflight, err := bots.ReserveAITrial(ctx, actor, second)
	check(err)
	// Failed or incomplete trials count too. New attempts may not exhaust
	// the provider's project while a previous request is still running.
	exec(`INSERT INTO ai_bot_runs(account_id,bot_id,actor_id,requested_at,state)
	      SELECT $1,$2,$3,clock_timestamp(),'generating' FROM generate_series(1,5)`, account, second.ID, admin)
	if _, err = bots.ReserveAITrial(ctx, actor, second); err != ErrAIPrivateRate || !errors.Is(err, ErrAIBotLimit) {
		t.Fatal("allowed trial burst")
	}
	if _, err = bots.ReserveAIDesign(ctx, actor, 1); err != ErrAIPrivateRate || !errors.Is(err, ErrAIBotLimit) {
		t.Fatal("designer bypassed the shared quota")
	}
	check(bots.ReplaceAIKey(ctx, actor, 1, nil))
	if !errors.Is(bots.BeginAISend(ctx, rotating), ErrAIBotConflict) ||
		!errors.Is(bots.CompleteAIDesign(ctx, actor, 1, design.Run, true), ErrAIBotConflict) ||
		!errors.Is(bots.CompleteAITrial(ctx, actor, second, inflight.Run, handoff, nil), ErrAIBotConflict) ||
		!errors.Is(bots.CompleteAITrial(ctx, actor, second, inflight.Run, answer, nil), ErrAIBotConflict) {
		t.Fatal("revoking the key allowed an in-flight answer or trial")
	}
	skip(rotating.Run)
	if publication(second).Active || overview().Configured || overview().Bots[0].Tested {
		t.Fatal("revocation left an active bot or stale test")
	}
	check(bots.DeleteAIProfile(ctx, actor, second))
	if len(overview().Bots) != 1 {
		t.Fatal("delete did not persist")
	}
	check(bots.SweepAI(ctx))
	// A delayed offboarding can arrive after a receipt. Only a genuinely
	// newer authorization can supersede it, never the receipt itself.
	legacy := uuid.New()
	exec(`INSERT INTO devices(account_id,id,provider,status,created_at,capabilities,receive_messages,api_sending_enabled,api_webhook_status)
		VALUES($1,$2,'whatsapp_cloud_api','connected',now()-interval '3 days','["coexistence"]',true,true,'receiving')`, account, legacy)
	exec(`INSERT INTO whatsapp_cloud_credentials(account_id,device_id,access_token_encrypted,created_at,updated_at)
		VALUES($1,$2,'fixture',now()-interval '3 days',now()-interval '2 hours')`, account, legacy)
	check(sync.QueueBatch(ctx, account, legacy, "mutation", "legacy-receipt", []byte("fixture")))
	count, err = sync.Request(ctx, account, legacy, false, true)
	check(err)
	if count != 0 {
		t.Fatal("a recent credential or receipt reopened a three-day-old import window")
	}
	changed, err := sync.stop(ctx, account, legacy, "offboarded", time.Now().Add(-4*time.Hour), "")
	check(err)
	if changed {
		t.Fatal("offboarding predating the last grant superseded that grant")
	}
	changed, err = sync.stop(ctx, account, legacy, "offboarded", time.Now().Add(-time.Hour), "")
	check(err)
	if !changed {
		t.Fatal("a receipt suppressed a delayed offboarding after the last grant")
	}
}
