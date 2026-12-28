package repository

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
)

// Opt in only on a dedicated disposable database. Measure the full repository
// path, including counts, hydration, access checks and transaction overhead.
func TestIdentifyPerformance(t *testing.T) {
	if os.Getenv("CLARIN_CONTACT_SEARCH_BENCHMARK") != "1" {
		t.Skip("opt-in synthetic performance run")
	}
	db := programSurveyIntegrityPool(t)
	account, _ := privatePeerFixture(t, db)
	// Isolate synthetic reads in a session-local copy with the same indexes.
	// Avoid triggering unrelated offline queues and deleting 100k rows.
	cfg := db.Config()
	cfg.MaxConns = 1
	p, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	integrityExec(t, p, `CREATE TEMP TABLE contacts (LIKE public.contacts INCLUDING ALL)`)
	a := ReviewAccess{Account: account, Chats: true, Leads: true}
	ctx := context.Background()
	r := NewRepositories(p).Contact
	prev := 0
	for _, size := range []int{1000, 10000, 100000} {
		integrityExec(t, p, `INSERT INTO contacts(account_id,jid,name,last_name,phone,email,company)
 SELECT $1,'synthetic-'||n||'@manual',CASE WHEN n=3 THEN 'José Prueba' ELSE 'Persona '||n END,'Pérez','519'||lpad(n::text,8,'0'),
 'contacto'||n||'@example.invalid',CASE WHEN n%10=0 THEN 'Empresa' END FROM generate_series($2::int,$3::int) n`, account, prev+1, size)
		prev = size
		integrityExec(t, p, `ANALYZE contacts`)
		var id string
		if err := p.QueryRow(ctx, "SELECT id::text FROM contacts WHERE account_id=$1 AND jid='synthetic-3@manual'", account).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if size == 100000 && os.Getenv("CLARIN_CONTACT_SEARCH_EXPLAIN") == "1" {
			identifyExplain(t, p, a)
		}
		for _, search := range []string{id, "id:" + id[:8], "", "prueba jose", "+51 900 000 003", "51900000003", "@perfil_qa_83", "0003", "persona"} {
			f := domain.ContactFilter{Search: search, Limit: 50}
			var elapsed []time.Duration
			var total int
			n := 10
			if search == "persona" {
				n = 1
			} // stress the near-100% result set once
			for i := 0; i <= n; i++ {
				start := time.Now()
				page, err := r.IdentifyContacts(ctx, a, f, IdentifyOptions{IncludeRelated: true})
				if err != nil {
					t.Fatal(err)
				}
				if i > 0 {
					elapsed = append(elapsed, time.Since(start))
				}
				total = page.Total
			}
			if n == 1 {
				t.Logf("size=%d search=%q matched=%d stress=%v", size, search, total, elapsed[0].Round(time.Microsecond))
				continue
			}
			slices.Sort(elapsed)
			t.Logf("size=%d search=%q matched=%d p50=%v p95=%v", size, search, total, elapsed[(n-1)/2].Round(time.Microsecond), elapsed[n-1].Round(time.Microsecond))
		}
	}
}

// Include query plans only in opted-in local runs. Use generated values
// and no stored user search terms.
func identifyExplain(t *testing.T, p *pgxpool.Pool, a ReviewAccess) {
	ctx := context.Background()
	for _, search := range []string{"prueba", "+51 900 000 003"} {
		f := domain.ContactFilter{Search: search, Limit: 50}
		o := IdentifyOptions{}
		b := identifySQL{args: []any{a.Account}}
		where, err := b.filters(a, f, o, nil)
		if err != nil {
			t.Fatal(err)
		}
		terms, err := identifyTerms(search, "")
		if err != nil {
			t.Fatal(err)
		}
		q := b.indexSQL(a, f, o, where, terms, nil)
		rows, err := p.Query(ctx, "EXPLAIN (ANALYZE,BUFFERS,COSTS OFF) "+q, b.args...)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var line string
			if err = rows.Scan(&line); err != nil {
				t.Fatal(err)
			}
			t.Log(line)
		}
		if rows.Err() != nil {
			t.Fatal(rows.Err())
		}
		rows.Close()
	}
}
