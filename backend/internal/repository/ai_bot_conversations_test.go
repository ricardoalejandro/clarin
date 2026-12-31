package repository

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestAgentConversationFilter(t *testing.T) {
	for _, bad := range []AgentConversationFilter{{Search: strings.Repeat("a", 101)}, {Filter: "any"}, {Cursor: &AgentConversationCursor{}}} {
		if bad.Valid() {
			t.Fatal("accepted malformed filters")
		}
	}
}

// A throwaway transaction inside TestAIBotDeliveryPostgres. Activity can
// have the same timestamp or no timestamp; both must page without repeats.
func verifyAgentConversationPages(t *testing.T, actor AIBotActor, r *BotRepository, row AIBotConversation, device uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	if row.PauseUntil != nil || row.ChangedAt == nil || row.HandoffReason != "accepted" {
		t.Fatal("an accepted transfer must wait for an explicit resume")
	}
	tx, err := r.db.Begin(ctx)
	check(err)
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `WITH people AS (INSERT INTO contacts(account_id,jid,name)
    SELECT $1,(51911111000+n)::text||'@s.whatsapp.net','María Núñez '||n FROM generate_series(1,30) n RETURNING id,jid)
    INSERT INTO chats(account_id,device_id,contact_id,jid,channel_key,last_message_at)
    SELECT $1,$2::uuid,id,jid,'whatsapp_cloud_api:'||$2::uuid::text,CASE WHEN right(split_part(jid,'@',1),1)='0' THEN null ELSE now() END FROM people`, actor.Account, device)
	check(err)
	search := func(f AgentConversationFilter) []AIBotConversation {
		t.Helper()
		rows, e := agentConversationRows(ctx, tx, actor, row.BotID, row.PublicationID, "", nil, f)
		check(e)
		return rows
	}
	f := AgentConversationFilter{Search: "maria nunez", Filter: "automatic"}
	if len(search(f)) != 0 {
		t.Fatal("outside pilot audience")
	}
	_, err = tx.Exec(ctx, `UPDATE ai_bot_publications SET audience='all',pilot_phones='{}' WHERE account_id=$1 AND id=$2`, actor.Account, row.PublicationID)
	check(err)
	rows := search(f)
	if len(rows) != 26 {
		t.Fatalf("expected bounded results with extra row, got %d", len(rows))
	}
	f.Cursor = &AgentConversationCursor{ID: rows[24].ID, LastAt: rows[24].LastAt}
	next := search(f)
	if len(next) != 5 || next[0].ID != rows[25].ID || next[4].LastAt != nil {
		t.Fatal("inconsistent cursor")
	}
	f.Cursor = &AgentConversationCursor{ID: next[2].ID, LastAt: next[2].LastAt}
	if len(search(f)) != 2 {
		t.Fatal("null date cursor")
	}
	if rows = search(AgentConversationFilter{Filter: "team"}); len(rows) != 1 || rows[0].ID != row.ID || rows[0].Version != row.Version {
		t.Fatal("missing team conversation")
	}
	if len(search(AgentConversationFilter{Search: "%"})) != 0 {
		t.Fatal("wildcard interpreted as search syntax")
	}
	if len(search(AgentConversationFilter{Search: "+51 911 111 007"})) != 1 {
		t.Fatal("missing formatted phone")
	}
	// A failed request for consent does not put the chat in the team's queue.
	// It is distinguishable from an accepted transfer whose final notice failed.
	if row.HandoffStatus != "failed" {
		t.Fatal("missing failed transfer notice")
	}
	_, err = tx.Exec(ctx, `SAVEPOINT aged_handoff`)
	check(err)
	_, err = tx.Exec(ctx, `UPDATE ai_agent_handoffs SET started_at=now()-interval '8 days' WHERE account_id=$1 AND chat_id=$2`, actor.Account, row.ID)
	check(err)
	_, err = tx.Exec(ctx, `DELETE FROM ai_bot_runs WHERE account_id=$1 AND chat_id=$2`, actor.Account, row.ID)
	check(err)
	if rows = search(AgentConversationFilter{Filter: "team"}); len(rows) != 1 || rows[0].State != "handoff" || rows[0].HandoffStatus != "failed" || rows[0].PauseUntil != nil {
		t.Fatal("queue retention released a confirmed handoff or hid an undelivered notice")
	}
	_, err = tx.Exec(ctx, `ROLLBACK TO aged_handoff`)
	check(err)
	_, err = tx.Exec(ctx, `SAVEPOINT failed_prompt`)
	check(err)
	_, err = tx.Exec(ctx, `DELETE FROM ai_agent_handoffs WHERE account_id=$1 AND chat_id=$2`, actor.Account, row.ID)
	check(err)
	_, err = tx.Exec(ctx, `UPDATE ai_bot_runs SET state='provider_error',handoff_action='prompt',handoff_reason='requested'
       WHERE account_id=$1 AND publication_id=$2 AND chat_id=$3 AND state='handoff'`, actor.Account, row.PublicationID, row.ID)
	check(err)
	if rows = search(AgentConversationFilter{Search: row.Phone, Filter: "automatic"}); len(rows) != 1 || rows[0].HandoffStatus != "failed" || rows[0].PauseUntil != nil {
		t.Fatal("failed prompt should remain visible without a takeover")
	}
	_, err = tx.Exec(ctx, `ROLLBACK TO failed_prompt`)
	check(err)
	_, err = tx.Exec(ctx, `INSERT INTO ai_agent_exclusions(account_id,bot_id,phone,blocked) VALUES($1,$2,$3,true)`, actor.Account, row.BotID, row.Phone)
	check(err)
	if rows = search(AgentConversationFilter{Filter: "excluded"}); len(rows) != 1 || rows[0].Version == row.Version || rows[0].ID != row.ID || rows[0].PauseUntil != nil {
		t.Fatal("excluded chat still resumable")
	}
}

func TestAIConversationManualControlPolicy(t *testing.T) {
	for _, tc := range []struct {
		state            string
		takeover, resume bool
	}{
		{"automatic", true, false}, {"paused", false, true},
		{"human", true, true}, {"handoff", true, true},
		{"excluded", false, false}, {"protected", false, false}, {"pending", false, false},
		{"", false, false}, {"unsupported", false, false},
	} {
		if canChangeAIConversation(tc.state, true) != tc.takeover || canChangeAIConversation(tc.state, false) != tc.resume {
			t.Errorf("unexpected reply controls for %q", tc.state)
		}
	}
}
