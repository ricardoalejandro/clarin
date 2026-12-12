package repository

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/pkg/database"
)

func TestBotAIMessageEligibility(t *testing.T) {
	ctx := context.Background()
	id := uuid.New()
	for _, tc := range []struct {
		name      string
		live, own bool
		origin    string
		want      bool
	}{
		{"sync", false, false, "", false},
		{"direct", true, false, "", true},
		{"history", true, false, "history", false},
		{"outgoing_history", false, true, "whatsapp_external", false},
		{"external", true, true, "whatsapp_external", true},
		{"manual", false, true, "manual", true},
		{"quick_reply", false, true, "quick_reply", true},
		{"own_bot", true, true, "bot_ai", false},
		{"automation", false, true, "automation", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := ctx
			if tc.live {
				work = WithBotAILiveMessage(ctx)
			}
			m := &domain.Message{AccountID: id, DeviceID: &id, ChatID: id, MessageID: "fixture", IsFromMe: tc.own}
			if tc.origin != "" {
				m.Sender = &domain.MessageSender{Origin: tc.origin, UserID: &id}
			}
			if got := botAIMessageEligible(work, m); got != tc.want {
				t.Fatalf("eligible=%v, want %v", got, tc.want)
			}
			cloud := domain.DeviceProviderWhatsAppCloudAPI
			m.Provider = &cloud
			if botAIMessageEligible(work, m) {
				t.Fatal("Cloud API is not a supported bot provider")
			}
			m.Provider = nil
			m.IsRevoked = true
			if botAIMessageEligible(work, m) {
				t.Fatal("revoked message")
			}
			m.IsRevoked = false
			m.IsViewOnce = true
			if botAIMessageEligible(work, m) {
				t.Fatal("view once message")
			}
		})
	}
}

func TestBotAIDeliveryIntegration(t *testing.T) {
	raw := os.Getenv("BOT_AI_DELIVERY_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("requires disposable clarin_bot_delivery_tests database")
	}
	config, err := pgxpool.ParseConfig(raw)
	if err != nil || config.ConnConfig.Database != "clarin_bot_delivery_tests" ||
		(config.ConnConfig.Host != "127.0.0.1" && config.ConnConfig.Host != "localhost" && !strings.HasPrefix(config.ConnConfig.Host, "/")) {
		t.Fatal("expected disposable clarin_bot_delivery_tests database")
	}
	ctx := context.Background()
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err = database.Migrate(pool); err != nil {
		t.Fatal(err)
	}
	provider := domain.DeviceProviderWhatsAppWeb
	t.Run(provider, func(t *testing.T) {
		a, d, b := uuid.New(), uuid.New(), uuid.New()
		repos := NewRepositories(pool)
		exec := func(q string, args ...any) { t.Helper(); integrityExec(t, pool, q, args...) }
		exec(`INSERT INTO accounts(id,name) VALUES($1,'Synthetic delivery test')`, a)
		t.Cleanup(func() { exec(`DELETE FROM accounts WHERE id=$1`, a) })
		primary := uuid.New()
		exec(`INSERT INTO devices(id,account_id,provider,status,phone)
			  VALUES ($1,$2,$3,'connected','51900000001'), ($4,$2,$3,'connected','51900000010')`, d, a, provider, primary)
		if _, err := repos.Chat.BindWhatsAppOwner(ctx, a, d, "51900000001@s.whatsapp.net", "", "test-fingerprint"); err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO bot_ai_configs(id,account_id,device_id,name,enabled) VALUES($1,$2,$3,'Synthetic',true)`, b, a, primary)
		exec(`INSERT INTO bot_ai_lines(account_id,bot_id,device_id) VALUES($1,$2,$3)`, a, b, d)
		var lines int
		if e := pool.QueryRow(ctx, `SELECT COUNT(*) FROM bot_ai_lines WHERE account_id=$1 AND bot_id=$2`, a, b).Scan(&lines); e != nil || lines != 2 {
			t.Fatalf("missing primary line or secondary: %v / %d", e, lines)
		}
		c, err := repos.Chat.GetOrCreate(ctx, a, d, "51900000002@s.whatsapp.net", "test")
		if err != nil || c == nil || c.ContactID == nil {
			t.Fatalf("chat: %v", err)
		}
		live := WithBotAILiveMessage(ctx)
		text := domain.MessageTypeText
		msg := func(id, body string) *domain.Message {
			return &domain.Message{AccountID: a, DeviceID: &d, ChatID: c.ID, MessageID: id, Provider: &provider, MessageType: &text, Body: &body, Timestamp: time.Now()}
		}
		create := func(work context.Context, m *domain.Message) {
			t.Helper()
			if err := repos.Message.Create(work, m); err != nil {
				t.Fatal(err)
			}
		}
		claim := func() *BotAIJob {
			t.Helper()
			exec(`UPDATE bot_ai_inbox SET available_at=NOW() WHERE account_id=$1 AND state='pending'`, a)
			j, e := repos.Bot.ClaimAIJob(ctx)
			if e != nil {
				t.Fatal(e)
			}
			return j
		}
		load := func(j *BotAIJob, expected bool) {
			t.Helper()
			if j == nil {
				t.Fatal("expected a job")
			}
			ok, e := repos.Bot.LoadAIJob(ctx, j)
			if e != nil || ok != expected {
				t.Fatalf("load=%v expected=%v err=%v", ok, expected, e)
			}
		}
		finish := func(j *BotAIJob, state string) {
			t.Helper()
			if err := repos.Bot.FinishAIJob(ctx, j, state); err != nil {
				t.Fatal(err)
			}
		}
		create(ctx, msg("old", "old"))
		if claim() != nil {
			t.Fatal("history must not enqueue")
		}
		create(live, msg("first", "hola"))
		fragment := msg("fragment", "me llamo Ana")
		create(live, fragment)
		var debounced bool
		if e := pool.QueryRow(ctx, `SELECT bool_and(available_at-created_at BETWEEN interval '2 seconds' AND interval '4 seconds')
			 FROM bot_ai_inbox WHERE account_id=$1`, a).Scan(&debounced); e != nil || !debounced {
			t.Fatalf("missing burst delay: %v", e)
		}
		newest := msg("second", "horarios")
		create(live, newest)
		if e := repos.Message.Create(live, msg("second", "duplicate")); !errors.Is(e, pgx.ErrNoRows) {
			t.Fatalf("duplicate: %v", e)
		}
		first := claim()
		load(first, false)
		if claim() != nil {
			t.Fatal("overlapping claims for one conversation")
		}
		finish(first, "ignored")
		middle := claim()
		load(middle, false)
		finish(middle, "ignored")
		next := claim()
		load(next, true)
		if next.MessageID != newest.ID || next.Body != "horarios" || !slices.Equal(next.Previous, []string{"hola", "me llamo Ana"}) {
			t.Fatal("lost burst or wrong latest message")
		}
		exec(`INSERT INTO bot_ai_sessions(account_id,bot_id,device_id,chat_id,contact_id,last_message_id,last_message_at,config_at)
			 SELECT account_id,id,$6,$3,$4,$5,NOW(),updated_at FROM bot_ai_configs WHERE account_id=$1 AND id=$2`, a, b, c.ID, *c.ContactID, newest.ID, d)
		in := next.BotAIInbound
		target := func(src BotAIInbound, want bool) *BotAITarget {
			t.Helper()
			dest, e := repos.Bot.AITarget(ctx, src)
			if e != nil || (dest != nil) != want {
				t.Fatalf("dispatch eligibility expected=%v err=%v target=%v", want, e, dest)
			}
			return dest
		}
		dest := target(in, true)
		foreign := in
		foreign.AccountID = uuid.New()
		target(foreign, false)
		foreign = in
		foreign.ContactID = uuid.New()
		target(foreign, false)
		foreign = in
		foreign.DeviceID = uuid.New()
		target(foreign, false)
		exec(`UPDATE contacts SET do_not_contact=true WHERE account_id=$1 AND id=$2`, a, *c.ContactID)
		target(in, false)
		exec(`UPDATE contacts SET do_not_contact=false WHERE account_id=$1 AND id=$2`, a, *c.ContactID)
		exec(`UPDATE bot_ai_sessions SET paused=true WHERE account_id=$1`, a)
		target(in, false)
		exec(`UPDATE bot_ai_sessions SET paused=false WHERE account_id=$1`, a)
		if parts, e := repos.Bot.AIRecentBodies(ctx, in); e != nil || !slices.Equal(parts, []string{"hola", "me llamo Ana", "horarios"}) {
			t.Fatalf("incorrect grouped source %v %v", parts, e)
		}
		exec(`UPDATE messages SET is_revoked=true WHERE account_id=$1 AND id=$2`, a, fragment.ID)
		if parts, e := repos.Bot.AIRecentBodies(ctx, in); e != nil || !slices.Equal(parts, []string{"hola", "horarios"}) {
			t.Fatalf("revoked fragment returned %v %v", parts, e)
		}
		pid := "provider-id"
		if err := repos.Bot.ReserveAIDelivery(ctx, in, *dest, pid); err != nil {
			t.Fatal(err)
		}
		if err := repos.Bot.ReserveAIDelivery(ctx, in, *dest, pid); !errors.Is(err, ErrChatBindingChanged) {
			t.Fatalf("duplicate attempted: %v", err)
		}
		if changed, err := repos.Bot.AcknowledgeAIReply(ctx, in); err != nil || changed {
			t.Fatalf("unconfirmed delivery acknowledged: %v", err)
		}
		echo := msg(pid, "reply")
		echo.IsFromMe = true
		echo.Sender = &domain.MessageSender{Origin: "whatsapp_external"}
		create(live, echo)
		bot := domain.WithMessageSendContext(ctx, domain.MessageSendContext{AccountID: a, ChatID: c.ID, OperationID: &in.ID, Sender: domain.MessageSender{Origin: "bot_ai", Name: "Bot IA"}})
		m := msg(pid, "reply")
		m.IsFromMe = true
		create(bot, m)
		if m.ID != echo.ID {
			t.Fatal("expected echo reconciliation")
		}
		var sent bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM bot_ai_deliveries x JOIN messages m ON
			 m.account_id=x.account_id AND m.send_operation_id=x.operation_id AND m.sender->>'origin'='bot_ai'
			 WHERE x.account_id=$1 AND x.state='sent' AND x.provider_id=$2)`, a, pid).Scan(&sent); err != nil || !sent {
			t.Fatalf("receipt missing: %v", err)
		}
		before, e := repos.Chat.State(ctx, a, c.ID)
		if e != nil || !before.NeedsReply || before.UnreadCount == 0 {
			t.Fatalf("before attention: %v %v", before, e)
		}
		if changed, e := repos.Bot.AcknowledgeAIReply(ctx, in); e != nil || !changed {
			t.Fatalf("confirmed delivery failed to resolve attention: %v", e)
		}
		after, e := repos.Chat.State(ctx, a, c.ID)
		if e != nil || after.NeedsReply || after.UnreadCount != before.UnreadCount {
			t.Fatalf("attention changed unread state: %v %v", after, e)
		}
		finish(next, "done")
		if claim() != nil {
			t.Fatal("own outgoing message caused human handoff")
		}
		target(in, true)
		// A new conversation with this same contact on the other Web line
		// must supersede an old reminder without changing the original chat.
		if _, err := repos.Chat.BindWhatsAppOwner(ctx, a, primary, "51900000010@s.whatsapp.net", "", "test-primary"); err != nil {
			t.Fatal(err)
		}
		otherChat, err := repos.Chat.GetOrCreateForContact(ctx, a, primary, *c.ContactID, "51900000002@s.whatsapp.net", "51900000002", "test")
		if err != nil || otherChat.ID == c.ID {
			t.Fatalf("expected a second line-specific chat: %v", err)
		}
		otherMsg := msg("other-web-line", "tengo otra pregunta")
		otherMsg.DeviceID = &primary
		otherMsg.ChatID = otherChat.ID
		create(live, otherMsg)
		otherJob := claim()
		load(otherJob, true)
		if otherJob.DeviceID != primary || otherJob.ContactID != in.ContactID || len(otherJob.Previous) != 0 {
			t.Fatal("mixed line or source")
		}
		finish(otherJob, "done")
		target(in, true)
		reminder := in
		reminder.ID = uuid.New()
		if err := repos.Bot.ReserveAIDelivery(ctx, reminder, *dest, "reminder"); !errors.Is(err, ErrChatBindingChanged) {
			t.Fatalf("stale cross-line reminder: %v", err)
		}
		human := msg("human", "manual")
		human.IsFromMe = true
		human.Sender = &domain.MessageSender{Origin: "whatsapp_external"}
		create(live, human)
		target(in, false)
		agent := claim()
		load(agent, true)
		if !agent.Human || agent.Body != "" {
			t.Fatal("expected handoff without human content")
		}
		finish(agent, "failed")
		retry := claim()
		if retry == nil || retry.ID != agent.ID || retry.LeaseID == agent.LeaseID || retry.Attempts != 2 {
			t.Fatal("invalid retry")
		}
		finish(agent, "done")
		load(retry, true)
		finish(retry, "failed")
		retry = claim()
		load(retry, true)
		finish(retry, "failed")
		if claim() != nil {
			t.Fatal("unbounded retries")
		}
	})
}
