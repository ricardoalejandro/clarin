package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/pkg/database"
)

type timeQueryFixture struct {
	ctx   context.Context
	db    *pgxpool.Pool
	repos *Repositories
}

type timeQueryLine struct {
	actor                MCPChatActor
	device, owner, epoch uuid.UUID
}

func newTimeQueryFixture(t *testing.T) timeQueryFixture {
	t.Helper()
	raw := os.Getenv("MCP_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("requires MCP_TEST_DATABASE_URL pointing to disposable PostgreSQL")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		t.Fatal("invalid QA database URL")
	}
	ctx := context.Background()
	u.Path = "/postgres"
	admin, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal("cannot access QA database")
	}
	t.Cleanup(admin.Close)
	name := "clarin_mcp_time_qa_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, e := admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)"); e != nil {
			t.Error(e)
		}
	})
	u.Path = "/" + name
	db, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal("cannot open disposable QA database")
	}
	t.Cleanup(db.Close)
	if err = database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	return timeQueryFixture{ctx, db, NewRepositories(db)}
}

func (f timeQueryFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.db.Exec(f.ctx, sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (f timeQueryFixture) line(t *testing.T, existing *timeQueryLine, pn string) timeQueryLine {
	t.Helper()
	a := MCPChatActor{Account: uuid.New(), User: uuid.New(), Session: uuid.New()}
	if existing == nil {
		f.exec(t, `INSERT INTO accounts(id,name) VALUES($1,'Cuenta QA')`, a.Account)
		f.exec(t, `INSERT INTO users(id,account_id,username,email,password_hash) VALUES($1,$2,$3,$4,'unused')`,
			a.User, a.Account, a.User.String(), a.User.String()+"@example.invalid")
		f.exec(t, `INSERT INTO user_accounts(user_id,account_id,role) VALUES($1,$2,'admin')`, a.User, a.Account)
	} else {
		a.Account, a.User = existing.actor.Account, existing.actor.User
	}
	dev, owner, epoch := uuid.New(), uuid.New(), uuid.New()
	f.exec(t, `INSERT INTO devices(id,account_id,name,status) VALUES ($1,$2,'Línea QA','connected')`, dev, a.Account)
	f.exec(t, `INSERT INTO whatsapp_conversation_owners(id,account_id,own_pn) VALUES($1,$2,$3)`, owner, a.Account, pn+"@s.whatsapp.net")
	f.exec(t, `INSERT INTO whatsapp_device_owner_epochs(id,account_id,device_id,owner_id,session_fingerprint,started_at)
		VALUES($1,$2,$3,$4,$5,now()-interval '90 days')`, epoch, a.Account, dev, owner, epoch.String())
	client, err := f.repos.MCP.CreateMessagingClient(f.ctx, a.Account, a.User, "Test QA", "https://chatgpt.com/connector/oauth/fixture",
		&MCPSenderSelection{DeviceID: dev, EpochID: epoch, ReadOnly: true}, MCPClientSettings{})
	if err != nil {
		t.Fatal(err)
	}
	a.Client = client.ID
	f.exec(t, `INSERT INTO mcp_sessions(id,client_id,user_id,session_key_hash,scope,expires_at)
		VALUES($1,$2,$3,$4,'mcp:read',now()+interval '1 hour')`, a.Session, a.Client, a.User, a.Session.String())
	return timeQueryLine{a, dev, owner, epoch}
}

func (f timeQueryFixture) chat(t *testing.T, l timeQueryLine, jid, name string) uuid.UUID {
	t.Helper()
	c, err := f.repos.Chat.GetOrCreate(f.ctx, l.actor.Account, l.device, jid, name)
	if err != nil {
		t.Fatal(err)
	}
	return c.ID
}

func (f timeQueryFixture) message(t *testing.T, l timeQueryLine, chat uuid.UUID, at time.Time, kind, status, body string, own bool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	f.exec(t, `INSERT INTO messages(id,account_id,chat_id,device_id,message_id,from_jid,from_name,body,is_from_me,message_type,status,timestamp)
		VALUES($1,$2,$3,$4,$5,'synthetic@lid','Participante QA',$6,$7,$8,$9,$10)`, id, l.actor.Account, chat, l.device, id.String(), body, own, kind, status, at)
	return id
}

func (f timeQueryFixture) page(t *testing.T, actor MCPChatActor, groups bool, q MCPTimeQuery) *MCPTimePage {
	t.Helper()
	p, err := f.repos.MCPChatMessagesByTime(f.ctx, actor, groups, q)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (f timeQueryFixture) denied(t *testing.T, actor MCPChatActor, groups bool, q MCPTimeQuery, want error) {
	t.Helper()
	p, err := f.repos.MCPChatMessagesByTime(f.ctx, actor, groups, q)
	if p != nil || err == nil || (want != nil && !errors.Is(err, want)) {
		t.Fatalf("expected request to fail with %v, got error %v and page present %t", want, err, p != nil)
	}
}

type timeQueryMessageJSON struct {
	ID          uuid.UUID `json:"id"`
	ChatID      uuid.UUID `json:"chat_id"`
	ChatName    string    `json:"chat_name"`
	Kind        string    `json:"chat_kind"`
	Direction   string    `json:"direction"`
	Sender      string    `json:"sender_name"`
	Time        time.Time `json:"timestamp"`
	Text        *string   `json:"text"`
	Attachment  *string   `json:"attachment_type"`
	Unavailable bool      `json:"unavailable"`
}

func timeQueryMessages(t *testing.T, p *MCPTimePage) []timeQueryMessageJSON {
	t.Helper()
	raw, err := json.Marshal(p.Messages)
	if err != nil {
		t.Fatal(err)
	}
	var msgs []timeQueryMessageJSON
	if err = json.Unmarshal(raw, &msgs); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "@s.whatsapp.net") || strings.Contains(string(raw), "@lid") ||
		strings.Contains(string(raw), "private-media.invalid") || strings.Contains(string(raw), "fixture-secret-filename") {
		t.Fatal("response exposed transport or media metadata")
	}
	return msgs
}

func (f timeQueryFixture) explain(t *testing.T, label, sql string, args ...any) {
	t.Helper()
	var raw []byte
	err := f.db.QueryRow(f.ctx, "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) "+sql, args...).Scan(&raw)
	if err != nil {
		t.Fatal(err)
	}
	type planNode struct {
		Rows     int        `json:"Actual Rows"`
		Hits     int        `json:"Shared Hit Blocks"`
		Reads    int        `json:"Shared Read Blocks"`
		Relation string     `json:"Relation Name"`
		Alias    string     `json:"Alias"`
		Loops    int        `json:"Actual Loops"`
		Index    string     `json:"Index Name"`
		Type     string     `json:"Node Type"`
		Children []planNode `json:"Plans"`
	}
	var plans []struct {
		Execution float64  `json:"Execution Time"`
		Plan      planNode `json:"Plan"`
	}
	if err := json.Unmarshal(raw, &plans); err != nil || len(plans) != 1 {
		t.Fatal("missing PostgreSQL execution plan")
	}
	var scans []string
	nodes := []planNode{plans[0].Plan}
	for len(nodes) > 0 {
		n := nodes[len(nodes)-1]
		nodes = append(nodes[:len(nodes)-1], n.Children...)
		if n.Relation == "messages" || n.Index != "" {
			scans = append(scans, fmt.Sprintf("%s/%s/%s/%s(loops=%d)", n.Relation, n.Alias, n.Type, n.Index, n.Loops))
		}
	}
	sort.Strings(scans)
	// Only print access paths and metrics, never query text or payloads.
	t.Logf("%s rows=%d exec_ms=%.3f shared_hits=%d shared_reads=%d scans=%s", label,
		plans[0].Plan.Rows, plans[0].Execution, plans[0].Plan.Hits, plans[0].Plan.Reads, strings.Join(scans, ","))
}

func TestMCPChatMessagesByTimeIntegration(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := f.line(t, nil, "12025550101")
	other := f.line(t, &line, "12025550102")
	foreign := f.line(t, nil, "12025550103")
	direct := f.chat(t, line, "12025550180@s.whatsapp.net", "Directo QA")
	group := f.chat(t, line, "120363000000000001@g.us", "Archivo QA")
	otherChat := f.chat(t, other, "12025550181@s.whatsapp.net", "Otra línea QA")
	foreignChat := f.chat(t, foreign, "12025550182@s.whatsapp.net", "Otro tenant QA")
	// Reproduce the legacy shared projection. Its message rows still need
	// individual origin checks when another line wrote to this conversation.
	f.exec(t, `UPDATE chats SET whatsapp_owner_id=NULL,channel_key='whatsapp_web' WHERE id=$1`, direct)
	f.exec(t, `UPDATE chats SET is_archived=true WHERE id=$1 AND whatsapp_owner_id=$2`, group, line.owner)
	var archived bool
	if err := f.db.QueryRow(f.ctx, `SELECT is_archived FROM chats WHERE id=$1`, group).Scan(&archived); err != nil || !archived {
		t.Fatalf("archived owner-bound group fixture: %v", err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	from := now.Add(-36 * 24 * time.Hour)
	f.exec(t, `INSERT INTO messages(account_id,chat_id,device_id,message_id,from_jid,from_name,body,is_from_me,message_type,timestamp)
		SELECT $1,CASE WHEN i%2=0 THEN $2::uuid ELSE $3::uuid END,$4,'bulk-'||i,'synthetic@lid','Participante QA','Texto ficticio',i%3=0,'text',
		       $5::timestamptz+((i-1)/2)*interval '36 minutes'
		FROM generate_series(1,2475) i`, line.actor.Account, direct, group, line.device, from)
	f.message(t, line, direct, from.Add(-time.Microsecond), "text", "received", "Anterior", false)
	f.message(t, line, direct, now.Add(time.Hour), "text", "received", "Futuro", false)
	f.message(t, line, direct, now.Add(-time.Minute), "protocol", "received", "Interno", false)
	f.message(t, line, direct, now.Add(-time.Minute), "text", "failed", "No enviado", true)
	f.message(t, other, otherChat, now.Add(-time.Minute), "text", "received", "Otra línea", false)
	f.message(t, other, direct, now.Add(-time.Minute), "text", "received", "Fila de otra línea en chat compartido", false)
	f.message(t, foreign, foreignChat, now.Add(-time.Minute), "text", "received", "Otro tenant", false)
	first := f.page(t, line.actor, true, MCPTimeQuery{From: from, Kind: "all", Page: 1, PageSize: 50})
	if first.TotalMessages != 2475 || first.TotalPages != 50 || first.PageSize != 50 || len(first.Messages) != 50 || first.QueryID == uuid.Nil {
		t.Fatalf("first page: %d messages, %d pages, %d rows", first.TotalMessages, first.TotalPages, len(first.Messages))
	}
	readPage := func(t *testing.T, n int) *MCPTimePage {
		t.Helper()
		p := f.page(t, line.actor, true, MCPTimeQuery{QueryID: first.QueryID, Page: n})
		if p.QueryID != first.QueryID || p.Page != n || p.PageSize != 50 || p.TotalMessages != 2475 || p.TotalPages != 50 ||
			!reflect.DeepEqual(p.From, first.From) || !reflect.DeepEqual(p.To, first.To) {
			t.Fatalf("page %d changed snapshot metadata", n)
		}
		return p
	}
	t.Run("random access and complete stable order", func(t *testing.T) {
		expectedRows, err := f.db.Query(f.ctx, `SELECT id FROM messages WHERE account_id=$1 AND message_id LIKE 'bulk-%' ORDER BY timestamp DESC,id DESC`, line.actor.Account)
		if err != nil {
			t.Fatal(err)
		}
		expected, err := pgx.CollectRows(expectedRows, pgx.RowTo[uuid.UUID])
		if err != nil {
			t.Fatal(err)
		}
		f.message(t, line, group, from.Add(8*time.Hour), "text", "received", "Sincronización atrasada", false)
		if len(readPage(t, 50).Messages) != 25 || !reflect.DeepEqual(first.Messages, readPage(t, 1).Messages) {
			t.Fatal("last page or replay changed")
		}
		seen := make([]uuid.UUID, 0, len(expected))
		modes := map[string]bool{}
		for n := 1; n <= 50; n++ {
			for _, m := range timeQueryMessages(t, readPage(t, n)) {
				seen = append(seen, m.ID)
				modes[m.Kind+"/"+m.Direction] = true
				if m.ChatName == "" || m.Time.Before(from) || m.Text == nil || *m.Text != "Texto ficticio" || m.Unavailable {
					t.Fatal("missing visible message fields")
				}
			}
		}
		if !reflect.DeepEqual(seen, expected) || len(modes) != 4 {
			t.Fatal("missing, duplicate, misordered message or chat direction")
		}
		f.denied(t, line.actor, true, MCPTimeQuery{QueryID: first.QueryID, Page: 51}, ErrMCPTimePage)
		f.denied(t, line.actor, true, MCPTimeQuery{From: from, Page: 2}, ErrMCPTimePage)
		f.denied(t, line.actor, true, MCPTimeQuery{QueryID: first.QueryID, Page: 2, Kind: "group"}, ErrMCPTimeFilter)
		f.denied(t, line.actor, true, MCPTimeQuery{From: now.Add(24 * time.Hour)}, ErrMCPTimeFilter)
	})
	t.Run("short windows filters and attachment without fetching", func(t *testing.T) {
		boundary := now.Add(-5 * time.Minute)
		newGroup := f.chat(t, line, "120363000000000002@g.us", "Nuevo grupo QA")
		photo := f.message(t, line, newGroup, boundary, "image", "received", "Pie de foto", false)
		f.exec(t, `UPDATE messages SET media_url='https://private-media.invalid/image',media_filename='fixture-secret-filename' WHERE id=$1`, photo)
		f.message(t, line, newGroup, boundary.Add(-time.Microsecond), "text", "received", "Fuera de cinco minutos", false)
		f.message(t, line, direct, boundary, "text", "sent", "Desde mi otro dispositivo", true)
		for _, tc := range []struct {
			kind    string
			chats   []uuid.UUID
			minutes int
			count   int
		}{
			{"all", nil, 5, 2}, {"direct", nil, 5, 1}, {"group", nil, 5, 1}, {"all", []uuid.UUID{newGroup}, 5, 1},
			{"all", []uuid.UUID{newGroup}, 30, 2}, {"all", []uuid.UUID{newGroup}, 60, 2}, {"all", []uuid.UUID{group}, 5, 0},
		} {
			p := f.page(t, line.actor, true, MCPTimeQuery{From: now.Add(-time.Duration(tc.minutes) * time.Minute), Kind: tc.kind, ChatIDs: tc.chats, Page: 1, PageSize: 50})
			msgs := timeQueryMessages(t, p)
			if p.Page != 1 || p.TotalMessages != tc.count || len(msgs) != tc.count || (tc.count == 0 && (p.TotalPages != 0 || msgs == nil)) || (tc.count > 0 && p.TotalPages != 1) {
				t.Fatalf("filter %s/%d minutes: got %d messages, %d pages", tc.kind, tc.minutes, p.TotalMessages, p.TotalPages)
			}
			if tc.kind == "group" {
				m := msgs[0]
				if m.ID != photo || m.ChatName != "Nuevo grupo QA" || m.ChatID != newGroup || m.Sender != "Participante QA" ||
					m.Direction != "incoming" || m.Text == nil || *m.Text != "Pie de foto" || m.Attachment == nil || *m.Attachment != "image" || !m.Time.Equal(boundary) {
					t.Fatal("incorrect attachment metadata or original timestamp")
				}
			}
		}
		p := f.page(t, line.actor, false, MCPTimeQuery{From: boundary, Kind: "all", Page: 1, PageSize: 50})
		if p.TotalMessages != 1 || timeQueryMessages(t, p)[0].Kind != "direct" {
			t.Fatal("groups feature gate leaked a group")
		}
		var read bool
		if err := f.db.QueryRow(f.ctx, "SELECT is_read FROM messages WHERE id=$1", photo).Scan(&read); err != nil || read {
			t.Fatalf("read receipt changed: %v", err)
		}
	})
	t.Run("tenant grant session and line isolation", func(t *testing.T) {
		q := MCPTimeQuery{QueryID: first.QueryID, Page: 1}
		for _, a := range []MCPChatActor{other.actor, foreign.actor, {Account: foreign.actor.Account, Client: line.actor.Client, Session: line.actor.Session, User: line.actor.User},
			{Account: line.actor.Account, Client: line.actor.Client, Session: line.actor.Session, User: foreign.actor.User}} {
			f.denied(t, a, true, q, nil)
		}
		newSession := line.actor
		newSession.Session = uuid.New()
		f.exec(t, `INSERT INTO mcp_sessions(id,client_id,user_id,session_key_hash,scope,expires_at) VALUES($1,$2,$3,$4,'mcp:read',now()+interval '1 hour')`,
			newSession.Session, newSession.Client, newSession.User, newSession.Session.String())
		f.denied(t, newSession, true, q, ErrMCPTimeQueryUnavailable)
		for _, chat := range []uuid.UUID{otherChat, foreignChat} {
			f.denied(t, line.actor, true, MCPTimeQuery{From: from, Kind: "all", ChatIDs: []uuid.UUID{chat}, Page: 1, PageSize: 50}, ErrMCPTimeFilter)
		}
		f.exec(t, `UPDATE devices SET status='disconnected' WHERE id=$1`, line.device)
		readPage(t, 50)
		f.exec(t, `UPDATE devices SET status='connected' WHERE id=$1`, line.device)
	})
	t.Run("line reuse excludes previous owner's messages and internal or hidden content", func(t *testing.T) {
		c := f.chat(t, line, "12025550183@s.whatsapp.net", "Titular actual QA")
		at := now.Add(-2 * time.Hour)
		f.exec(t, `INSERT INTO whatsapp_device_owner_epochs(id,account_id,device_id,owner_id,session_fingerprint,started_at,ended_at)
			VALUES(gen_random_uuid(),$1,$2,$3,'previous-fixture',now()-interval '150 days',now()-interval '90 days')`, line.actor.Account, line.device, other.owner)
		stale := f.message(t, line, c, at, "text", "received", "Propietario anterior", false)
		f.exec(t, "UPDATE messages SET created_at=now()-interval '120 days' WHERE id=$1", stale)
		valid := f.message(t, line, c, at, "text", "received", "Sincronizado por el titular", false)
		alias := f.message(t, line, c, at, "text", "received", "Duplicado", false)
		f.exec(t, `INSERT INTO whatsapp_message_aliases(account_id,alias_message_id,canonical_message_id) VALUES($1,$2,$3)`, line.actor.Account, alias, valid)
		sensitive := f.message(t, line, c, at, "image", "received", "Una sola vista", false)
		f.exec(t, "UPDATE messages SET is_view_once=true WHERE id=$1", sensitive)
		f.message(t, line, c, at, "text", "received", "", false)
		f.message(t, line, c, at, "protocol", "received", "Evento interno", false)
		p := f.page(t, line.actor, true, MCPTimeQuery{From: at, ChatIDs: []uuid.UUID{c}})
		if p.TotalMessages != 1 || len(p.Messages) != 1 || p.Messages[0].ID != valid || p.PageSize != 50 || p.Page != 1 {
			t.Fatal("incorrect origin, alias, privacy or default selection")
		}
	})
	t.Run("period boundaries and plan", func(t *testing.T) {
		// Add planner statistics for older rows. Skip the unrelated projection
		// that rewrites one chat's attention counters on every insert. Actual
		// test messages above and below go through all normal DB triggers.
		tx, err := f.db.Begin(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(f.ctx)
		if _, err = tx.Exec(f.ctx, "ALTER TABLE messages DISABLE TRIGGER chat_message_insert"); err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(f.ctx, `INSERT INTO messages(account_id,device_id,chat_id,message_id,message_type,body,timestamp)
			SELECT $1,$2,$3,'old-'||i,'text','Histórico ficticio',$4::timestamptz-i*interval '1 minute'
			FROM generate_series(1,12000) i`, line.actor.Account, line.device, direct, from.Add(-24*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(f.ctx, "ALTER TABLE messages ENABLE TRIGGER chat_message_insert"); err != nil {
			t.Fatal(err)
		}
		if err = tx.Commit(f.ctx); err != nil {
			t.Fatal(err)
		}
		f.exec(t, "ANALYZE messages")
		f.exec(t, "ANALYZE chats")
		// Exercise the very same WHERE clause with deterministic server-time boundaries.
		upper := first.To
		lower := upper.Add(-time.Second)
		startID := f.message(t, line, group, lower, "text", "received", "Incluido", false)
		f.message(t, line, group, upper, "text", "received", "Siguiente intervalo", false)
		rows, err := f.db.Query(f.ctx, mcpTimeSelectionSQL, line.actor.Account, line.device, line.owner, true, []uuid.UUID{group}, "group", lower, upper)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var id, chat uuid.UUID
		var at time.Time
		if !rows.Next() {
			t.Fatal("inclusive lower boundary not found")
		}
		if err := rows.Scan(&id, &chat, &at); err != nil {
			t.Fatal(err)
		}
		if id != startID || chat != group || !at.Equal(lower) || rows.Next() || rows.Err() != nil {
			t.Fatal("wrong half-open timestamp interval")
		}
		rows.Close()
		for _, span := range []time.Duration{5 * time.Minute, 36 * 24 * time.Hour} {
			f.explain(t, "selection "+span.String(), mcpTimeSelectionSQL, line.actor.Account, line.device, line.owner, true, nil, "all", now.Add(-span), upper)
		}
		f.exec(t, "ANALYZE mcp_time_query_items")
		f.explain(t, "page 50", mcpTimePageSQL, line.actor.Account, line.device, line.owner, true, first.QueryID, 2451, 2475)
		f.explain(t, "expiration lookup", `SELECT id FROM mcp_time_queries WHERE account_id=$1 AND expires_at<=now() ORDER BY expires_at LIMIT 16`, line.actor.Account)
	})
	t.Run("hiding any included chat invalidates the whole query", func(t *testing.T) {
		one := f.chat(t, line, "120363000000000005@g.us", "Temporal QA")
		stamp := now.Add(-15 * time.Minute)
		f.message(t, line, one, stamp, "text", "received", "Temporal", false)
		p := f.page(t, line.actor, true, MCPTimeQuery{From: stamp, ChatIDs: []uuid.UUID{direct, one}, PageSize: 1})
		if p.TotalPages < 2 || p.Messages[0].ChatID == one {
			t.Fatal("fixture missing independent first page")
		}
		f.exec(t, `INSERT INTO chat_group_hidden(account_id,channel_key,jid)
			SELECT account_id,channel_key,jid FROM chats WHERE id=$1`, one)
		f.denied(t, line.actor, true, MCPTimeQuery{QueryID: p.QueryID, Page: 1}, ErrMCPTimeQueryInvalidated)
		f.exec(t, `DELETE FROM chat_group_hidden h USING chats c
			WHERE c.id=$1 AND c.account_id=h.account_id AND c.channel_key=h.channel_key AND c.jid=h.jid`, one)
		f.denied(t, line.actor, true, MCPTimeQuery{QueryID: p.QueryID, Page: 1}, ErrMCPTimeQueryUnavailable)
	})
	t.Run("deleted or revoked texts retain only their slot", func(t *testing.T) {
		q := MCPTimeQuery{From: from, Kind: "direct", ChatIDs: []uuid.UUID{direct}, PageSize: 2, Page: 1}
		p := f.page(t, line.actor, true, q)
		old := timeQueryMessages(t, p)
		if len(old) != 2 {
			t.Fatal("missing deletion fixtures")
		}
		f.exec(t, `UPDATE messages SET is_revoked=true WHERE id=$1`, old[0].ID)
		f.exec(t, `DELETE FROM messages WHERE id=$1`, old[1].ID)
		next := f.page(t, line.actor, true, MCPTimeQuery{QueryID: p.QueryID, Page: 1})
		if next.TotalMessages != p.TotalMessages || next.TotalPages != p.TotalPages {
			t.Fatal("deleted message shifted pagination")
		}
		for i, m := range timeQueryMessages(t, next) {
			if !m.Unavailable || m.ID != old[i].ID || m.Text != nil || m.Attachment != nil || m.Sender != "" {
				t.Fatal("deleted content remained available or changed position")
			}
		}
	})
	t.Run("expired or revoked authority invalidates pagination", func(t *testing.T) {
		q := MCPTimeQuery{From: from, Kind: "all", Page: 1, PageSize: 1}
		exp := f.page(t, line.actor, true, q)
		var ttl bool
		if err := f.db.QueryRow(f.ctx, `SELECT expires_at-to_at=interval '30 minutes' FROM mcp_time_queries WHERE id=$1`, exp.QueryID).Scan(&ttl); err != nil || !ttl {
			t.Fatalf("expiry not anchored to the original 30-minute window: %v", err)
		}
		f.exec(t, `UPDATE mcp_time_queries SET expires_at=now()-interval '1 second' WHERE id=$1`, exp.QueryID)
		f.denied(t, line.actor, true, MCPTimeQuery{QueryID: exp.QueryID, Page: 1}, ErrMCPTimeQueryUnavailable)
		f.denied(t, line.actor, false, MCPTimeQuery{QueryID: first.QueryID, Page: 50}, ErrMCPTimeQueryInvalidated)
		otherSnapshot := f.page(t, other.actor, true, q)
		f.exec(t, `UPDATE mcp_sessions SET status='closed' WHERE id=$1`, other.actor.Session)
		f.denied(t, other.actor, true, MCPTimeQuery{QueryID: otherSnapshot.QueryID, Page: 1}, nil)
		foreignSnapshot := f.page(t, foreign.actor, true, q)
		f.exec(t, `UPDATE user_accounts SET role='agent' WHERE account_id=$1 AND user_id=$2`, foreign.actor.Account, foreign.actor.User)
		f.denied(t, foreign.actor, true, MCPTimeQuery{QueryID: foreignSnapshot.QueryID, Page: 1}, nil)
		changed := f.page(t, line.actor, true, q)
		if err := f.repos.MCP.ChangeMessagingClient(f.ctx, line.actor.Account, line.actor.User, line.actor.Client, "", "", &MCPSenderSelection{DeviceID: other.device, EpochID: other.epoch, ReadOnly: true}, MCPClientSettings{}); err != nil {
			t.Fatal(err)
		}
		f.denied(t, line.actor, true, MCPTimeQuery{QueryID: changed.QueryID, Page: 1}, nil)
	})
}
