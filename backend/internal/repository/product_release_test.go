package repository

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestProductReleasePostgres(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	repo := NewRepositories(pool).User
	a, b := integrityProgram(t, pool), integrityProgram(t, pool)
	integrityExec(t, pool, `UPDATE users SET display_name='Synthetic member' WHERE id=$1 AND account_id=$2`, a.user, a.account)
	for _, f := range []integrityProgramFixture{a, b} {
		integrityExec(t, pool, `INSERT INTO user_accounts(user_id,account_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, f.user, f.account)
	}
	ctx := context.Background()
	if claimed, err := repo.ClaimProductRelease(ctx, b.account, a.user, 70); err != nil || claimed {
		t.Fatal("cross-account claim accepted", err)
	}
	integrityExec(t, pool, `INSERT INTO user_accounts(user_id,account_id) VALUES($1,$2)`, a.user, b.account)
	results := make(chan bool, 12)
	for i := 0; i < cap(results); i++ {
		go func(account uuid.UUID) {
			claimed, err := repo.ClaimProductRelease(ctx, account, a.user, 70)
			if err != nil {
				t.Error(err)
			}
			results <- claimed
		}([]uuid.UUID{a.account, b.account}[i%2])
	}
	count := 0
	for i := 0; i < cap(results); i++ {
		if <-results {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected exactly one winner, got %d", count)
	}
	if older, err := repo.ClaimProductRelease(ctx, a.account, a.user, 69); err != nil || older {
		t.Fatal("rollback reset marker", err)
	}
	if other, err := repo.ClaimProductRelease(ctx, b.account, b.user, 70); err != nil || !other {
		t.Fatal("other user lost their notice", err)
	}
	if next, err := repo.ClaimProductRelease(ctx, a.account, a.user, 71); err != nil || !next {
		t.Fatal("newer release unavailable", err)
	}
	if u, err := repo.GetByID(ctx, a.user); err != nil || u == nil || u.SeenProductRelease != 71 {
		t.Fatal("marker not read by account owner", err)
	}
}
