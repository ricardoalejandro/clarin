package repository

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

func TestHistoryWindowBounds(t *testing.T) {
	for _, tc := range []struct {
		sources, offset, sourceLimit, sourceOffset, mergedOffset int
	}{
		{1, 0, 50, 0, 0},
		{1, 15000, 50, 15000, 0},
		{2, 0, 50, 0, 0},
		{3, 15000, 15050, 0, 15000},
		{2, math.MaxInt, math.MaxInt, 0, math.MaxInt},
	} {
		size, skip, merged := historyWindowBounds(tc.sources, 50, tc.offset)
		if size != tc.sourceLimit || skip != tc.sourceOffset || merged != tc.mergedOffset {
			t.Errorf("sources=%d offset=%d: got %d,%d,%d", tc.sources, tc.offset, size, skip, merged)
		}
	}
}

func TestChronologicalWindowsAcrossAliasesPostgres(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	ctx := context.Background()
	f, other := conversationActionTree(t, pool), conversationActionTree(t, pool)
	repos := NewRepositories(pool)
	at := time.Date(2026, 10, 25, 10, 0, 0, 0, time.UTC)
	// Four messages per timestamp. UUIDs break ties across physical chats.
	ids := make([]uuid.UUID, 72)
	providerUUID := uuid.NewString()
	for i := range ids {
		ids[i] = uuid.New()
		ids[i][0] = byte(i + 1)
		provider := fmt.Sprintf("window-%d", i)
		if i == 2 {
			provider = providerUUID
		}
		if i == 3 {
			provider = ids[0].String()
		}
		physical := []uuid.UUID{f.alias, f.root}[i%2]
		conversationActionMessage(t, pool, f, physical, ids[i], provider, at.Add(time.Duration(i/4)*time.Second))
	}
	hidden := uuid.New()
	conversationActionMessage(t, pool, f, f.alias, hidden, "echo", at.Add(time.Minute))
	integrityExec(t, pool, `INSERT INTO whatsapp_message_aliases(account_id,alias_message_id,canonical_message_id) VALUES($1,$2,$3)`, f.account, hidden, ids[41])
	integrityExec(t, pool, `UPDATE messages SET is_revoked=TRUE WHERE account_id=$1 AND id=$2`, f.account, ids[71])
	integrityExec(t, pool, `UPDATE messages SET is_from_me=TRUE WHERE account_id=$1 AND id=$2`, f.account, ids[70])
	conversationActionMessage(t, pool, other, other.root, uuid.New(), "window-1", at)
	state, err := repos.Chat.State(ctx, f.account, f.alias)
	if err != nil || state.LastIncomingMessageID == nil || *state.LastIncomingMessageID != ids[69] {
		t.Fatalf("incorrect latest visible incoming message: %+v %v", state, err)
	}
	check := func(got []*domain.Message, start, end int) {
		t.Helper()
		if got == nil || len(got) != end-start {
			t.Fatalf("got %d rows, want [%d,%d)", len(got), start, end)
		}
		for i, row := range got {
			if row.ID != ids[start+i] || row.AccountID != f.account || row.ChatID != f.root {
				t.Fatalf("wrong ID or projection at %d, got %s", start+i, row.ID)
			}
			if row.ID == ids[71] && (!row.IsRevoked || row.Body != nil) {
				t.Fatal("revoked text was exposed")
			}
		}
	}
	for offset := 0; offset <= 80; offset += 10 {
		rows, err := repos.Message.GetWindowByChatID(ctx, f.account, f.alias, 10, offset)
		if err != nil {
			t.Fatal(err)
		}
		end := max(0, len(ids)-offset)
		check(rows, max(0, end-10), end)
	}
	for ref, index := range map[string]int{ids[0].String(): 0, providerUUID: 2, "window-4": 4, hidden.String(): 41, "window-47": 47, "window-71": 71} {
		target, err := repos.Message.GetVisibleByReference(ctx, f.account, f.alias, ref)
		if err != nil || target.ID != ids[index] {
			t.Fatalf("target %d: %v", index, err)
		}
		offset, err := repos.Message.GetHistoryOffset(ctx, f.account, f.alias, target.ID)
		if err != nil || offset != len(ids)-1-index {
			t.Fatalf("index %d: history offset %d: %v", index, offset, err)
		}
		newer := min(25, offset)
		rows, err := repos.Message.GetWindowAroundMessage(ctx, f.account, f.root, target, 60, newer)
		if err != nil {
			t.Fatal(err)
		}
		end := index + newer + 1
		check(rows, max(0, end-60), end)
		if _, err = repos.Message.GetWindowAroundMessage(ctx, other.account, other.root, target, 60, newer); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal("foreign target admitted", err)
		}
	}
	if _, err := repos.Message.GetWindowByChatID(ctx, other.account, f.alias, 10, 0); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("foreign chat admitted", err)
	}
	// An arrival between the offset lookup and fetching context must not
	// displace the target or change which 25 newer messages are closest.
	target, err := repos.Message.GetVisibleByReference(ctx, f.account, f.root, ids[41].String())
	if err != nil {
		t.Fatal(err)
	}
	conversationActionMessage(t, pool, f, f.alias, uuid.New(), "late", at.Add(2*time.Minute))
	rows, err := repos.Message.GetWindowAroundMessage(ctx, f.account, f.alias, target, 60, 25)
	if err != nil {
		t.Fatal(err)
	}
	check(rows, 7, 67)
}

func TestUnreadFilterScopesVisibleAliasMessagesPostgres(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	ctx := context.Background()
	f, other := conversationActionTree(t, pool), conversationActionTree(t, pool)
	repos := NewRepositories(pool)
	at := time.Date(2026, 10, 25, 10, 0, 0, 0, time.UTC)
	active, echo, keeper, revoked, outgoing := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	conversationActionMessage(t, pool, other, other.alias, uuid.New(), "active", at)
	conversationActionMessage(t, pool, f, f.root, keeper, "keeper", at)
	conversationActionMessage(t, pool, f, f.alias, echo, "echo", at)
	conversationActionMessage(t, pool, f, f.alias, revoked, "revoked", at)
	conversationActionMessage(t, pool, f, f.alias, outgoing, "outgoing", at)
	integrityExec(t, pool, `UPDATE messages SET is_read=(id=$2),is_revoked=(id=$3),is_from_me=(id=$4) WHERE account_id=$1`, f.account, keeper, revoked, outgoing)
	integrityExec(t, pool, `INSERT INTO whatsapp_message_aliases(account_id,alias_message_id,canonical_message_id) VALUES($1,$2,$3)`, f.account, echo, keeper)
	integrityExec(t, pool, `UPDATE chats SET unread_count=99 WHERE account_id=$1`, f.account)
	filter := domain.ChatFilter{UnreadOnly: true, UseCursor: true, Limit: 1}
	list := func(total int, expected uuid.UUID) {
		t.Helper()
		rows, n, err := repos.Chat.GetByAccountIDWithFilters(ctx, f.account, filter)
		if err != nil || n != total {
			t.Fatalf("got %d unread chats, want %d: %v", n, total, err)
		}
		if expected == uuid.Nil {
			if len(rows) != 0 {
				t.Fatal("expected empty page")
			}
			return
		}
		if len(rows) != 1 || rows[0].ID != expected {
			t.Fatal("wrong unread chat or order")
		}
		filter.ListCursor = &domain.ChatListCursor{ID: rows[0].ID, SortAt: rows[0].LastMessageAt}
	}
	list(0, uuid.Nil)
	conversationActionMessage(t, pool, f, f.alias, active, "active", at)
	integrityExec(t, pool, `UPDATE chats SET unread_count=0,last_message_at=$2 WHERE account_id=$1`, f.account, at)
	direct, err := repos.Chat.GetOrCreate(ctx, f.account, f.device, "51999990001@s.whatsapp.net", "Independent")
	if err != nil {
		t.Fatal(err)
	}
	integrityExec(t, pool, `UPDATE chats SET unread_count=1,last_message_at=$3 WHERE account_id=$1 AND id=$2`, f.account, direct.ID, at.Add(-time.Minute))
	list(2, f.root)
	list(2, direct.ID)
	list(2, uuid.Nil)
}
