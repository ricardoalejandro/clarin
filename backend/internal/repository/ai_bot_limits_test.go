package repository

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
)

// Use a separate account so filling the ledger cannot affect other cases.
func testAIBotCustomLimits(t *testing.T, pool *pgxpool.Pool, bots *BotRepository, admin, other uuid.UUID, foreign AIBotChange, publication domain.AIBotPublication) {
	ctx := context.Background()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(sql string, args ...any) { t.Helper(); _, err := pool.Exec(ctx, sql, args...); check(err) }
	account := uuid.New()
	exec("INSERT INTO accounts(id,name) VALUES($1,'Custom limits')", account)
	defer exec("DELETE FROM accounts WHERE id=$1", account)
	exec("INSERT INTO user_accounts(user_id,account_id,role) VALUES($1,$2,'admin')", admin, account)
	actor := AIBotActor{Account: account, User: admin}
	check(bots.ReplaceAIKey(ctx, actor, 0, []byte(strings.Repeat("x", 64))))
	limits := domain.AIBotLimits{AccountDaily: 5000, PrivateDaily: 5000, AccountMinute: 30, PrivateMinute: 6, ChatTenMinutes: 12}
	if err := bots.SetAILimits(ctx, AIBotActor{Account: other, User: admin}, limits, nil); err != ErrAIBotDenied {
		t.Fatal("non-admin changed limits")
	}
	agent := domain.AIPublicationLimit{BotID: foreign.ID, PublicationID: publication.ID, Previous: publication.DailyLimit, Daily: 5000}
	if err := bots.SetAILimits(ctx, actor, limits, &agent); err != ErrAILimitsConflict {
		t.Fatal("foreign publication allowed")
	}
	view, err := bots.AIOverview(ctx, actor)
	check(err)
	if view.Limits != domain.DefaultAIBotLimits() {
		t.Fatal("partial update committed")
	}
	// Two editors started at revision zero. At most one may commit.
	writes := make(chan error, 2)
	for range 2 {
		go func() { writes <- bots.SetAILimits(ctx, actor, limits, nil) }()
	}
	a, b := <-writes, <-writes
	if !(a == nil && b == ErrAILimitsConflict || b == nil && a == ErrAILimitsConflict) {
		t.Fatal("limits write conflict not detected")
	}
	limits.Revision++
	profile := domain.AIBotProfile{Name: "Luna", Model: "gpt-6.1-terra", Tone: "friendly", Personality: "Atenta", Topics: "Horarios", Boundaries: "No cobrar", Knowledge: "De lunes a viernes"}
	bot, err := bots.SaveAIProfile(ctx, actor, AIBotChange{}, profile)
	check(err)
	change := AIBotChange{ID: bot, Revision: 1, KeyRevision: 1}
	// Actual competing reservations. No provider or device is contacted.
	burst := func(want int, reject error) {
		t.Helper()
		const n = 16
		results := make(chan error, n)
		start := make(chan struct{})
		for range n {
			go func() { <-start; _, err := bots.ReserveAITrial(ctx, actor, change); results <- err }()
		}
		close(start)
		count := 0
		for range n {
			if err := <-results; err == nil {
				count++
			} else if err != reject {
				t.Errorf("unexpected rejection %v", err)
			}
		}
		if count != want {
			t.Fatalf("reserved %d instead of %d", count, want)
		}
	}
	burst(6, ErrAIPrivateRate)
	// Populate 4,999 private charges, then race for the last slot. In
	// the first UTC minute older rows cannot exist within the same day.
	var canSeed bool
	check(pool.QueryRow(ctx, "SELECT now()-"+aiBotToday+" >= interval '1 minute'").Scan(&canSeed))
	if canSeed {
		exec("UPDATE ai_bot_runs SET requested_at="+aiBotToday+" WHERE account_id=$1", account)
		exec(`INSERT INTO ai_bot_runs(account_id,bot_id,actor_id,requested_at,state)
			SELECT $1,$2,$3,`+aiBotToday+`,'tested' FROM generate_series(1,4993)`, account, bot, admin)
		burst(1, ErrAIPrivateDaily)
		view, err = bots.AIOverview(ctx, actor)
		check(err)
		if view.Requests != 5000 || view.Trials != 5000 || view.Limits != limits || view.KeyRevision != 1 {
			t.Fatal("quota or revision changed")
		}
		if _, err := bots.ReserveAIDesign(ctx, actor, 1); err != ErrAIPrivateDaily {
			t.Fatal("design bypassed daily budget")
		}
	}
	// Exercise per-conversation and aggregate windows independently.
	exec("DELETE FROM ai_bot_runs WHERE account_id=$1", account)
	chat, otherChat := uuid.New(), uuid.New()
	incoming := `INSERT INTO ai_bot_runs(account_id,bot_id,publication_id,chat_id,contact_id,binding_revision,incoming_id,incoming_digest,requested_at,state)
		SELECT $1,$2,gen_random_uuid(),$3,gen_random_uuid(),1,gen_random_uuid(),decode(md5(i::text)||md5(i::text),'hex'),clock_timestamp(),'sent'
		FROM generate_series($4::int,$5::int) i`
	exec(incoming, account, bot, chat, 1, 11)
	// Yesterday's queue can spend today's quota. The dashboard must
	// count the same reservations as aiBudget, even across midnight UTC.
	exec("UPDATE ai_bot_runs SET created_at="+aiBotToday+"-interval '1 second' WHERE account_id=$1", account)
	view, err = bots.AIOverview(ctx, actor)
	check(err)
	if view.Requests != 11 || view.Trials != 0 || len(view.Bots) != 1 || view.Bots[0].Usage.Requests != 11 {
		t.Fatal("agent and account counters disagree across midnight")
	}
	budget := func(id uuid.UUID, daily int, want error) {
		t.Helper()
		tx, err := pool.Begin(ctx)
		check(err)
		defer tx.Rollback(ctx)
		if got := aiBudget(ctx, tx, account, bot, &id, daily); got != want {
			t.Fatalf("budget=%v, want %v", got, want)
		}
	}
	budget(chat, 5000, nil)
	budget(chat, 11, ErrAIBotLimit)
	exec(incoming, account, bot, chat, 12, 12)
	budget(chat, 5000, ErrAIBotLimit)
	budget(otherChat, 5000, nil)
	exec(incoming, account, bot, chat, 13, 29)
	budget(otherChat, 5000, nil)
	exec(incoming, account, bot, chat, 30, 30)
	budget(otherChat, 5000, ErrAIBotLimit)
	if _, err := bots.ReserveAITrial(ctx, actor, change); err != ErrAIPrivateRate {
		t.Fatal("private call bypassed account burst")
	}
	// Reducing the shared account budget below current spend must not
	// reset the counter or allow calls through the private route.
	limits.AccountDaily, limits.PrivateDaily = 28, 28
	check(bots.SetAILimits(ctx, actor, limits, nil))
	if _, err := bots.ReserveAITrial(ctx, actor, change); err != ErrAIPrivateDaily {
		t.Fatal("account limit bypassed")
	}
	if canSeed {
		limits.AccountDaily, limits.PrivateDaily = 5000, 1000
		limits.Revision++
		check(bots.SetAILimits(ctx, actor, limits, nil))
		exec(incoming, account, bot, chat, 31, 4999)
		exec("UPDATE ai_bot_runs SET requested_at="+aiBotToday+" WHERE account_id=$1", account)
		budget(otherChat, 5000, nil)
		budget(otherChat, 4999, ErrAIBotLimit)
		exec(incoming, account, bot, otherChat, 5000, 5000)
		budget(otherChat, 5000, ErrAIBotLimit)
		if _, err := bots.ReserveAITrial(ctx, actor, change); err != ErrAIPrivateDaily {
			t.Fatal("private call bypassed shared limit after 5000 WhatsApp charges")
		}
	}
}
