package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func (p historyPair) enqueue(t *testing.T, r *ChatRepository, want int) {
	t.Helper()
	candidates, queued, err := r.QueuePrivateHistory(p.ctx, p.account, p.device, []uuid.UUID{p.old, p.root, p.root, uuid.New()})
	if err != nil || candidates != 1 || queued != want {
		t.Fatalf("queue candidates=%d queued=%d want=%d err=%v", candidates, queued, want, err)
	}
}

func (p historyPair) claim(t *testing.T, r *ChatRepository, project bool) uuid.UUID {
	t.Helper()
	token, ids, err := r.ClaimPrivateHistory(p.ctx, p.account, p.device, project)
	if err != nil || token == uuid.Nil || len(ids) != 1 || ids[0] != p.root {
		t.Fatalf("claim project=%v ids=%v err=%v", project, ids, err)
	}
	return token
}

func (p historyPair) state(t *testing.T, pool *pgxpool.Pool, want string, review, refresh int) {
	t.Helper()
	var state string
	var gotReview, gotRefresh int
	err := pool.QueryRow(p.ctx, `SELECT state,attempts,projection_attempts FROM whatsapp_private_history_jobs
 WHERE account_id=$1 AND device_id=$2 AND chat_id=$3 ORDER BY session_generation DESC,evidence_version DESC LIMIT 1`, p.account, p.device, p.root).Scan(&state, &gotReview, &gotRefresh)
	if err != nil || state != want || review != gotReview || refresh != gotRefresh {
		t.Fatalf("job status=%s attempts=%d/%d expected=%s %d/%d err=%v", state, gotReview, gotRefresh, want, review, refresh, err)
	}
}

func (p historyPair) makeDue(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	integrityExec(t, pool, `UPDATE whatsapp_private_history_jobs SET next_attempt_at=now()-interval '1 second'
 WHERE account_id=$1 AND device_id=$2 AND chat_id=$3`, p.account, p.device, p.root)
}

func TestPrivateHistoryJobsLeaseRestartAndProjection(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	p := setupHistoryPair(t, pool)
	r := NewRepositories(pool).Chat
	p.enqueue(t, r, 1)
	p.enqueue(t, r, 0)
	p.state(t, pool, "pending", 0, 0)
	abandoned := p.claim(t, r, false)
	if token, ids, err := r.ClaimPrivateHistory(p.ctx, p.account, p.device, false); err != nil || token != uuid.Nil || len(ids) != 0 {
		t.Fatal("duplicate lease", ids, err)
	}
	if delay, err := r.PrivateHistoryDelay(p.ctx, p.account, p.device); err != nil || delay <= 0 {
		t.Fatal("no lease recovery scheduled", delay, err)
	}
	p.makeDue(t, pool)
	restarted := NewRepositories(pool).Chat
	lease := p.claim(t, restarted, false)
	if _, err := r.RunPrivateHistory(p.ctx, p.account, p.device, abandoned, historyPN, historyLID); !errors.Is(err, ErrWhatsAppIdentitySessionChanged) {
		t.Fatal("stale worker accepted", err)
	}
	if err := r.FinishPrivateHistory(p.ctx, p.account, p.device, abandoned, context.DeadlineExceeded); !errors.Is(err, ErrWhatsAppIdentitySessionChanged) {
		t.Fatal("late worker replaced new state", err)
	}
	p.state(t, pool, "running", 2, 0)
	if state, err := restarted.RunPrivateHistory(p.ctx, p.account, p.device, lease, historyPN, historyLID); err != nil || state != "project" {
		t.Fatal("verified source was not linked", state, err)
	}
	p.state(t, pool, "project", 2, 0)
	if p.review(t, pool).decision != "linked" {
		t.Fatal("no durable link")
	}
	projection := p.claim(t, restarted, true)
	if err := restarted.FinishPrivateHistory(p.ctx, p.account, p.device, projection, context.DeadlineExceeded); err != nil {
		t.Fatal(err)
	}
	p.state(t, pool, "project", 2, 1)
	p.makeDue(t, pool)
	if _, ids, err := r.ClaimPrivateHistory(p.ctx, p.account, p.device, false); err != nil || len(ids) > 0 {
		t.Fatal("projection repeated the review")
	}
	if err := r.FinishPrivateHistory(p.ctx, p.account, p.device, p.claim(t, r, true), nil); err != nil {
		t.Fatal(err)
	}
	p.state(t, pool, "recovered", 2, 2)
	if delay, err := r.PrivateHistoryDelay(p.ctx, p.account, p.device); err != nil || delay != 0 {
		t.Fatal("worker polling when idle", delay, err)
	}
	var messages, aliases int
	err := pool.QueryRow(p.ctx, `SELECT (SELECT count(*) FROM messages WHERE account_id=$1),(SELECT count(*) FROM whatsapp_message_aliases WHERE account_id=$1)`, p.account).Scan(&messages, &aliases)
	if err != nil || messages != 5 || aliases != 1 {
		t.Fatal("physical messages or aliases changed on replay", messages, aliases, err)
	}
}

func TestPrivateHistoryJobsTimeoutLeavesOtherRootsRunnable(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	p := setupHistoryPair(t, pool)
	r := NewRepositories(pool).Chat
	p.enqueue(t, r, 1)
	first := p.claim(t, r, false)
	second, err := r.GetOrCreate(p.ctx, p.account, p.device, "51900000119@s.whatsapp.net", "")
	if err != nil {
		t.Fatal(err)
	}
	integrityExec(t, pool, `INSERT INTO chats(id,account_id,jid,contact_id,channel_key)
 SELECT $1,account_id,jid,contact_id,'whatsapp_web' FROM chats WHERE account_id=$2 AND id=$3`, uuid.New(), p.account, second.ID)
	q := p
	q.root = second.ID
	q.enqueue(t, r, 1)
	block, err := pool.Begin(p.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer block.Rollback(p.ctx)
	integrityExec(t, block, `SELECT id FROM chats WHERE account_id=$1 AND id=$2 FOR UPDATE`, p.account, p.root)
	short, cancel := context.WithTimeout(p.ctx, 100*time.Millisecond)
	defer cancel()
	if _, err = r.RunPrivateHistory(short, p.account, p.device, first, historyPN, historyLID); err == nil || !errors.Is(short.Err(), context.DeadlineExceeded) {
		t.Fatal("expected blocked transaction to expire", err)
	}
	if err = r.FinishPrivateHistory(p.ctx, p.account, p.device, first, short.Err()); err != nil {
		t.Fatal(err)
	}
	p.state(t, pool, "retry", 1, 0)
	if state, err := r.RunPrivateHistory(p.ctx, q.account, q.device, q.claim(t, r, false), historyPN, historyLID); err != nil || state != "empty" {
		t.Fatal("unrelated root skipped", state, err)
	}
	q.state(t, pool, "empty", 1, 0)
	if err = block.Rollback(p.ctx); err != nil {
		t.Fatal(err)
	}
	p.makeDue(t, pool)
	if state, err := r.RunPrivateHistory(p.ctx, p.account, p.device, p.claim(t, r, false), historyPN, historyLID); err != nil || state != "project" {
		t.Fatal("retry did not finish", state, err)
	}
	p.state(t, pool, "project", 2, 0)
}

func TestPrivateHistoryJobsScopeAndEvidence(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	p := setupHistoryPair(t, pool)
	r := NewRepositories(pool).Chat
	for _, bad := range []historyPair{
		{uuid.New(), p.device, p.root, p.old, p.ctx, p.at},
		{p.account, uuid.New(), p.root, p.old, p.ctx, p.at},
		{p.account, p.device, p.root, p.old, WithCompanionSession(p.ctx, "retired"), p.at},
	} {
		if _, queued, err := r.QueuePrivateHistory(bad.ctx, bad.account, bad.device, []uuid.UUID{p.root}); !errors.Is(err, ErrWhatsAppIdentitySessionChanged) || queued != 0 {
			t.Fatal("wrong session accepted", err)
		}
	}
	integrityExec(t, pool, `UPDATE messages SET quoted_message_id=NULL WHERE account_id=$1 AND chat_id=$2 AND message_id='m2'`, p.account, p.old)
	p.enqueue(t, r, 1)
	if state, err := r.RunPrivateHistory(p.ctx, p.account, p.device, p.claim(t, r, false), historyPN, historyLID); err != nil || state != "insufficient" {
		t.Fatal("unsafe link", state, err)
	}
	p.enqueue(t, r, 0)
	integrityExec(t, pool, `INSERT INTO messages(account_id,device_id,chat_id,message_id,from_jid,is_from_me,is_read,body,timestamp,provider)
 SELECT account_id,$3,$4,message_id,from_jid,is_from_me,true,body,timestamp,provider FROM messages WHERE account_id=$1 AND chat_id=$2 AND message_id='m1'`, p.account, p.old, p.device, p.root)
	p.enqueue(t, r, 1)
	lease := p.claim(t, r, false)
	for _, newFP := range []string{"retired", historySession} {
		if _, err := r.EnsureWhatsAppIdentitySession(p.ctx, p.account, p.device, newFP); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.RunPrivateHistory(p.ctx, p.account, p.device, lease, historyPN, historyLID); !errors.Is(err, ErrWhatsAppIdentitySessionChanged) {
		t.Fatal("old generation accepted after rebind", err)
	}
	if delay, err := r.PrivateHistoryDelay(p.ctx, p.account, p.device); err != nil || delay != 0 {
		t.Fatal("expired jobs still active", delay, err)
	}
	p.state(t, pool, "expired", 1, 0)
	if v := p.review(t, pool); v.decision == "linked" {
		t.Fatal("retired worker committed")
	}
	p.enqueue(t, r, 1)
	if state, err := r.RunPrivateHistory(p.ctx, p.account, p.device, p.claim(t, r, false), historyPN, historyLID); err != nil || state != "project" {
		t.Fatal("new proof did not reopen review", state, err)
	}
}
