package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/pkg/database"
	"golang.org/x/crypto/bcrypt"
)

func TestTrustedSessionRollingDeadlineAndAbsoluteCap(t *testing.T) {
	const day = 24 * time.Hour
	now := time.Now().UTC().Truncate(time.Second)
	userID, accountID, sessionID := uuid.New(), uuid.New(), uuid.NewString()
	base := authSessionData{UserID: userID.String(), AccountID: accountID.String(),
		CreatedAt: now.Add(-12 * day).Unix(), LastSeen: now.Add(-6 * day).Unix(),
		IdleTimeoutMinutes: 10080, TrustedDevice: true}
	if err := base.validateTime(now); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(base.validateTime(now.Add(day)), ErrAuthSessionIdleExpired) {
		t.Fatal("a full week without activity should end a trusted session")
	}
	shared := base
	shared.TrustedDevice = false
	if !errors.Is(shared.validateTime(now), ErrAuthSessionExpired) {
		t.Fatal("trusted policy leaked to a shared login")
	}
	raw, _ := json.Marshal(base)
	store := &authSessionFakeCache{values: map[string][]byte{sessionKeyPrefix + sessionID: raw}}
	auth := &AuthService{cache: store}
	ctx := context.Background()
	claims := &JWTClaims{SessionID: sessionID, UserID: userID, AccountID: accountID}
	if err := auth.ValidateSessionReadOnly(ctx, sessionID, userID, uuid.New()); !errors.Is(err, ErrAuthSessionExpired) {
		t.Fatal("trusted login accepted in another account")
	}
	before, err := auth.SessionSnapshot(ctx, sessionID, userID, accountID)
	if err != nil || !before.TrustedDevice || !before.IdleExpiresAt.Equal(now.Add(day)) {
		t.Fatalf("passive verification moved the window: %v", err)
	}
	after, err := auth.RecordSessionActivity(ctx, claims, before.Scope)
	if err != nil || !after.TrustedDevice || after.IdleExpiresAt.Before(now.Add(7*day)) ||
		!after.AbsoluteExpiresAt.Equal(before.AbsoluteExpiresAt) || !after.AbsoluteExpiresAt.Equal(now.Add(18*day)) {
		t.Fatalf("incorrect renewal: %v", err)
	}
	base.LastSeen = after.AbsoluteExpiresAt.Add(-time.Second).Unix()
	if !errors.Is(base.validateTime(after.AbsoluteExpiresAt), errAuthSessionAbsoluteExpired) {
		t.Fatal("renewal survived the thirtieth day")
	}
	auth.InvalidateUserSessions(userID)
	if err := auth.ValidateSessionReadOnly(ctx, sessionID, userID, accountID); !errors.Is(err, errAuthSessionRevoked) {
		t.Fatal("revoked session was accepted")
	}
	if store.setTTLs[len(store.setTTLs)-1] < 30*day {
		t.Fatal("revocation generation cannot expire before its longest session")
	}
}

func TestTrustedSessionPostgres(t *testing.T) {
	url := os.Getenv("TRUSTED_SESSION_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TRUSTED_SESSION_TEST_DATABASE_URL is required")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal("cannot open the isolated test database")
	}
	defer pool.Close()
	if err := database.Migrate(pool); err != nil {
		t.Fatal(err)
	}
	userID, a, b, foreign := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	username := "qa-trusted-" + userID.String()
	const password, secret = "qa-trusted-password", "qa-trusted-key"
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO accounts(id,name) VALUES ($1,'A'),($2,'B'),($3,'Foreign')`, a, b, foreign)
	exec(`INSERT INTO users(id,account_id,username,email,password_hash,display_name,role,is_active,is_admin,is_super_admin)
		VALUES($1,$2,$3,$4,$5,'QA','agent',TRUE,FALSE,FALSE)`, userID, a, username, userID.String()+"@example.invalid", string(hash))
	exec(`INSERT INTO user_accounts(user_id,account_id,role,is_default) VALUES($1,$2,'agent',TRUE),($1,$3,'agent',FALSE)`, userID, a, b)
	repos := repository.NewRepositories(pool)
	newAccount := &domain.Account{Name: "QA trusted", Slug: "qa-" + uuid.NewString(), Plan: "free", IsActive: true, MaxDevices: 1}
	if err := repos.Account.CreateWithSubscription(ctx, newAccount); err != nil || newAccount.TrustedSessionIdleMinutes != 43200 {
		t.Fatalf("new account missing default trusted policy: %v", err)
	}
	cache := &authSessionFakeCache{}
	auth := &AuthService{repos: repos, cache: cache}
	if _, _, _, _, _, _, err := auth.LoginWithOptions(ctx, username, password, secret, LoginOptions{Incognito: true}); !errors.Is(err, ErrIncognitoNotAllowed) {
		t.Fatalf("non-global incognito permission: %v", err)
	}
	token, refresh, _, _, snap, _, err := auth.LoginWithOptions(ctx, username, password, secret, LoginOptions{TrustedDevice: true})
	if err != nil || !snap.TrustedDevice || snap.AccountID != a || snap.IdleTimeoutMinutes != 43200 || snap.Incognito {
		t.Fatalf("default trusted login: %v", err)
	}
	if ttl := cache.setTTLs[len(cache.setTTLs)-1]; ttl < 29*24*time.Hour || ttl > 30*24*time.Hour {
		t.Fatal("trusted refresh credential must survive idle renewals")
	}
	first, err := auth.ValidateToken(token, secret)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err := auth.SwitchAccount(ctx, first, foreign, refresh, secret); err == nil {
		t.Fatal("trusted session switched to an unrelated tenant")
	}
	for _, configured := range []int{10080, 25000, 43200} {
		if _, err := repos.Account.UpdateSessionPolicy(ctx, b, userID, 30, &configured); err != nil {
			t.Fatal(err)
		}
		other, err := repos.Account.GetByID(ctx, b)
		if err != nil || other.TrustedSessionIdleMinutes != configured {
			t.Fatalf("account detail lost trusted policy %d: %v", configured, err)
		}
		if _, actual, err := repos.Account.SessionPolicy(ctx, b); err != nil || actual != configured {
			t.Fatalf("policy read lost trusted policy %d: %v", configured, err)
		}
	}
	// Failure of the audit insert must also roll back both policy writes.
	rejected := 12500
	if _, err := repos.Account.UpdateSessionPolicy(ctx, b, uuid.New(), 18, &rejected); err == nil {
		t.Fatal("policy was changed without an audit actor")
	}
	if shared, trusted, err := repos.Account.SessionPolicy(ctx, b); err != nil || shared != 30 || trusted != 43200 {
		t.Fatalf("failed transaction leaked a policy change: %v", err)
	}
	var compatible bool
	if err := pool.QueryRow(ctx, `SELECT a.trusted_session_idle_timeout_minutes=10080 AND p.extended_idle_minutes=43200
		FROM accounts a JOIN account_trusted_session_policies p ON p.account_id=a.id WHERE a.id=$1`, b).Scan(&compatible); err != nil || !compatible {
		t.Fatalf("legacy and extended policies disagree: %v", err)
	}
	disable := 0
	if _, err := repos.Account.UpdateSessionPolicy(ctx, b, userID, 15, &disable); err != nil {
		t.Fatal(err)
	}
	if kept, err := repos.Account.UpdateSessionPolicy(ctx, b, userID, 16, nil); err != nil || kept != 0 {
		t.Fatal("legacy update restored trust")
	}
	if shared, trusted, err := repos.Account.SessionPolicy(ctx, a); err != nil || shared != 30 || trusted != 43200 {
		t.Fatalf("wrong tenant updated: %v", err)
	}
	var audited bool
	if err := pool.QueryRow(ctx, `SELECT count(*)=2 FROM security_events WHERE type='account_session_policy_changed' AND account_id=$1 AND user_id=$2 AND metadata->>'trusted_idle_timeout_minutes'='0'`, b, userID).Scan(&audited); err != nil || !audited {
		t.Fatalf("missing audit: %v", err)
	}
	short := 60
	if _, err := repos.Account.UpdateSessionPolicy(ctx, a, userID, 30, &short); err != nil {
		t.Fatal(err)
	}
	nextToken, nextRefresh, renewed, err := auth.RefreshToken(ctx, refresh, secret)
	if err != nil || !renewed.TrustedDevice || renewed.IdleTimeoutMinutes != 43200 || renewed.Scope != snap.Scope || !renewed.IdleExpiresAt.Equal(snap.IdleExpiresAt) || !renewed.AbsoluteExpiresAt.Equal(snap.AbsoluteExpiresAt) {
		t.Fatalf("refresh changed the original policy: %v", err)
	}
	next, err := auth.ValidateToken(nextToken, secret)
	if err != nil {
		t.Fatal(err)
	}
	bToken, bRefresh, _, selected, err := auth.SwitchAccount(ctx, next, b, nextRefresh, secret)
	if err != nil || selected.TrustedDevice || selected.IdleTimeoutMinutes != 16 || selected.Scope == snap.Scope || !selected.AbsoluteExpiresAt.Equal(snap.AbsoluteExpiresAt.Add(-23*24*time.Hour)) {
		t.Fatalf("target did not reset trust: %v", err)
	}
	if _, err := auth.ValidateToken(nextToken, secret); !errors.Is(err, ErrAuthSessionExpired) {
		t.Fatal("prior session accepted")
	}
	bClaims, err := auth.ValidateToken(bToken, secret)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, returned, err := auth.SwitchAccount(ctx, bClaims, a, bRefresh, secret); err != nil || returned.TrustedDevice || returned.IdleTimeoutMinutes != 30 {
		t.Fatalf("switch re-enabled trust: %v", err)
	}
	exec(`UPDATE users SET is_super_admin=TRUE WHERE id=$1`, userID)
	_, privateRefresh, _, _, private, _, err := auth.LoginWithOptions(ctx, username, password, secret, LoginOptions{Incognito: true, TrustedDevice: true})
	if err != nil || !private.Incognito || !private.TrustedDevice || private.IdleTimeoutMinutes != 60 {
		t.Fatalf("superadmin login: %v", err)
	}
	privateToken, privateRefresh, private, err := auth.RefreshToken(ctx, privateRefresh, secret)
	if err != nil || !private.Incognito {
		t.Fatalf("incognito refresh: %v", err)
	}
	privateClaims, err := auth.ValidateToken(privateToken, secret)
	if err != nil || !privateClaims.Incognito {
		t.Fatal("incognito claim changed on refresh")
	}
	visible := false
	_, _, _, changed, err := auth.SwitchAccountWithMode(ctx, privateClaims, b, privateRefresh, secret, &visible)
	if err != nil || changed.Incognito || changed.TrustedDevice {
		t.Fatalf("mode change or account boundary failed: %v", err)
	}
}

func TestTrustedThirtyDayDeadlineSurvivesActivityAndResume(t *testing.T) {
	const day = 24 * time.Hour
	start := time.Now().UTC().Truncate(time.Second)
	session := authSessionData{CreatedAt: start.Unix(), LastSeen: start.Unix(), TrustedDevice: true, IdleTimeoutMinutes: 43200}
	for _, age := range []time.Duration{3 * time.Hour, 7 * day, 29 * day, 30*day - time.Second} {
		if err := session.validateTime(start.Add(age)); err != nil {
			t.Errorf("trusted session expired early at %v: %v", age, err)
		}
	}
	session.LastSeen = start.Add(30*day - time.Second).Unix()
	if !errors.Is(session.validateTime(start.Add(30*day)), errAuthSessionAbsoluteExpired) ||
		!session.snapshot(uuid.NewString(), uuid.New()).Deadline().Equal(start.Add(30*day)) {
		t.Error("late activity extended trusted absolute deadline")
	}
	session.IdleTimeoutMinutes++
	if err := session.validateTime(start.Add(30*day - time.Second)); err == nil {
		t.Error("invalid trusted policy accepted")
	}
}

func TestLoginTicketRejectsMalformedExpiredRevokedAndCacheFailures(t *testing.T) {
	ticket := uuid.NewString()
	userID := uuid.New()
	key := loginTicketKey(ticket)
	state := pendingLogin{UserID: userID, PreferredAccountID: uuid.New(), ExpiresAt: time.Now().Add(-time.Second)}
	c := &authSessionFakeCache{values: map[string][]byte{}}
	auth := &AuthService{cache: c}
	check := func(ticket string, expected error) {
		t.Helper()
		user, account, err := auth.LoginSelectionScope(context.Background(), ticket)
		if user != uuid.Nil || account != uuid.Nil || !errors.Is(err, expected) {
			t.Fatalf("expected failed login selection: %v", err)
		}
	}
	check("invalid", ErrLoginTicketExpired)
	check(ticket, ErrLoginTicketExpired)
	c.values[key], _ = json.Marshal(state)
	check(ticket, ErrLoginTicketExpired)
	state.ExpiresAt = time.Now().Add(time.Minute)
	c.values[key], _ = json.Marshal(state)
	c.values[userSessionInvalidatedPrefix+userID.String()] = []byte("new marker")
	check(ticket, ErrLoginTicketExpired)
	c.errors = map[string]error{key: errors.New("unavailable")}
	check(ticket, ErrAuthSessionUnavailable)
}
