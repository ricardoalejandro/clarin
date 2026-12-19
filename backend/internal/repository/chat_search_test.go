package repository

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

func TestChatSearchText(t *testing.T) {
	if key := ChatSearchKey("¿Muñoz, INE\u0301S?"); key != "munozines" {
		t.Fatal(key)
	}
	words, number := ChatSearchTerms("Inés +51 922-111 222")
	if len(words) != 1 || words[0] != "%ines%" || number != "51922111222" {
		t.Fatal(words, number)
	}
	got := chatSnippet(strings.Repeat("😀", 500)+"¡Inés, Muñoz!", "inesmunoz")
	if !strings.Contains(got, "¡Inés, Muñoz!") || len([]rune(got)) > 202 {
		t.Fatal(got)
	}
}

func TestChatSearchPostgres(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	ctx := context.Background()
	f, foreign := conversationActionTree(t, pool), conversationActionTree(t, pool)
	r := NewRepositories(pool)
	at := time.Now().UTC().Truncate(time.Second)
	for _, tree := range []conversationActionFixture{f, foreign} {
		conversationActionMessage(t, pool, tree, tree.root, uuid.New(), "one", at)
		conversationActionMessage(t, pool, tree, tree.alias, uuid.New(), "two", at)
		conversationActionMessage(t, pool, tree, tree.alias, uuid.New(), "hidden", at)
		conversationActionMessage(t, pool, tree, tree.alias, uuid.New(), "once", at)
		conversationActionMessage(t, pool, tree, tree.alias, uuid.New(), "echo", at)
		integrityExec(t, pool, `UPDATE chats SET channel_key='whatsapp_web',name='Sábado: Música' WHERE id=$1`, tree.root)
		integrityExec(t, pool, `UPDATE messages SET body='¡Inés,  Muñoz!',is_revoked=message_id='hidden',is_view_once=message_id='once' WHERE account_id=$1`, tree.account)
		integrityExec(t, pool, `INSERT INTO whatsapp_message_aliases(account_id,alias_message_id,canonical_message_id)
            SELECT a.account_id,a.id,m.id FROM messages a JOIN messages m ON a.account_id=m.account_id WHERE a.account_id=$1 AND a.message_id='echo' AND m.message_id='one'`, tree.account)
	}
	filter := domain.ChatFilter{Provider: domain.DeviceProviderWhatsAppWeb, DeviceIDs: []uuid.UUID{f.device}, Search: "ines-munoz", Limit: 1}
	first, more, err := r.Message.SearchInboxMessages(ctx, f.account, filter)
	if err != nil || len(first) != 1 || !more || first[0].ChatID != f.root || first[0].Snippet != "¡Inés,  Muñoz!" {
		t.Fatal(first, more, err)
	}
	filter.ListCursor = &domain.ChatListCursor{SortAt: &first[0].Timestamp, ID: first[0].ID}
	second, more, err := r.Message.SearchInboxMessages(ctx, f.account, filter)
	if err != nil || len(second) != 1 || more || second[0].ID == first[0].ID || second[0].ChatID != f.root {
		t.Fatal(second, more, err)
	}
	msgs, count, err := r.Message.SearchByChat(ctx, f.account, f.alias, "Ines munoz", 20, 0)
	if err != nil || len(msgs) != 2 || count != 2 {
		t.Fatal(err, count)
	}
	_, count, err = r.Message.SearchByChat(ctx, f.account, f.alias, "%%", 20, 0)
	if err != nil || count != 0 {
		t.Fatal(err, count)
	}
	filter.ListCursor = nil
	filter.DeviceIDs = []uuid.UUID{foreign.device}
	if hits, _, err := r.Message.SearchInboxMessages(ctx, f.account, filter); err != nil || len(hits) != 0 {
		t.Fatal(hits, err)
	}
	filter.DeviceIDs = nil
	filter.Limit = 20
	private, contact := uuid.New(), uuid.New()
	integrityExec(t, pool, `INSERT INTO contacts(id,account_id,jid,name,phone) VALUES ($1,$2,'51999999991@s.whatsapp.net','Ángel','51999999991')`, contact, f.account)
	integrityExec(t, pool, `INSERT INTO chats(id,account_id,contact_id,jid,channel_key) VALUES ($1,$2,$3,'51999999991@s.whatsapp.net','whatsapp_web')`, private, f.account, contact)
	check := func(query string, n int) {
		t.Helper()
		filter.Search = query
		rows, total, err := r.Chat.GetByAccountIDWithFilters(ctx, f.account, filter)
		if err != nil || total != n || len(rows) != n {
			t.Fatalf("query %q: %d %d %v", query, total, len(rows), err)
		}
	}
	check("", 1)
	check("12009999", 0)
	check("musica sabado", 1)
	check("angel +51 999", 1)
	filter.WithoutDevice = true
	check("musica", 0)
	check("angeL", 1)
	check("", 0)
	user := uuid.New()
	integrityExec(t, pool, `INSERT INTO users(id,account_id,username,email,password_hash) VALUES($1,$2,$3,$4,'test')`, user, f.account, user.String(), user.String()+"@example.invalid")
	if _, err := r.Chat.SetUserPin(ctx, f.account, user, private, true); err != nil {
		t.Fatal(err)
	}
	filter.ActorID = user
	check("", 1)
	filter.ActorID = uuid.New()
	check("", 0)
}

// The probe may be sufficient, partially filled or empty. A partial page must
// be replaced, not appended, and the cursor must still reach the oldest hit.
func TestChatSearchPostgresRecentAndHistoricalPages(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	ctx := context.Background()
	f := conversationActionTree(t, pool)
	r := NewRepositories(pool)
	integrityExec(t, pool, `UPDATE chats SET channel_key='whatsapp_web' WHERE id=$1`, f.root)
	integrityExec(t, pool, `INSERT INTO messages(account_id,chat_id,device_id,message_id,message_type,body,is_from_me,is_read,timestamp)
		SELECT $1,$2,$3,'page-'||n,'text',
		CASE WHEN n<=23 OR n IN (350,680) THEN 'Asisténcia '||n ELSE 'Otro asunto' END,
		FALSE,FALSE,now() - interval '1 second' * n FROM generate_series(1,680)n`, f.account, f.root, f.device)
	filter := domain.ChatFilter{Provider: domain.DeviceProviderWhatsAppWeb, DeviceIDs: []uuid.UUID{f.device}, Search: "asistencia", Limit: 10}
	for i, want := range [][]string{
		{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10"},
		{"11", "12", "13", "14", "15", "16", "17", "18", "19", "20"},
		{"21", "22", "23", "350", "680"},
	} {
		page, more, err := r.Message.SearchInboxMessages(ctx, f.account, filter)
		if err != nil || len(page) != len(want) || more != (i < 2) {
			t.Fatalf("page %d: %d hits, more=%v, err=%v", i, len(page), more, err)
		}
		for j, suffix := range want {
			if page[j].Snippet != "Asisténcia "+suffix || page[j].ChatID != f.root {
				t.Fatalf("page %d row %d: %v", i, j, page[j])
			}
		}
		last := page[len(page)-1]
		filter.ListCursor = &domain.ChatListCursor{SortAt: &last.Timestamp, ID: last.ID}
	}
}
