package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/kommo"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/whatsapp"
	"github.com/naperu/clarin/internal/ws"
	"github.com/naperu/clarin/pkg/cache"
	"golang.org/x/crypto/bcrypt"
)

type Services struct {
	Auth             *AuthService
	Account          *AccountService
	Subscription     *SubscriptionService
	Device           *DeviceService
	Chat             *ChatService
	Contact          *ContactService
	ContactProfile   *ContactProfileService
	Lead             *LeadService
	Pipeline         *PipelineService
	Tag              *TagService
	Campaign         *CampaignService
	Event            *EventService
	Interaction      *InteractionService
	QuickReply       *QuickReplyService
	Program          *ProgramService
	Role             *RoleService
	Automation       *AutomationService
	Survey           *SurveyService
	SurveyTemplate   *SurveyTemplateService
	Task             *TaskService
	TaskAccess       *TaskAccessService
	DocumentTemplate *DocumentTemplateService
	Whiteboard       *WhiteboardService
	Report           *ReportService
}

func NewServices(repos *repository.Repositories, pool *whatsapp.DevicePool, hub *ws.Hub) *Services {
	return &Services{
		Auth:             &AuthService{repos: repos},
		Account:          &AccountService{repos: repos},
		Subscription:     NewSubscriptionService(repos),
		Device:           &DeviceService{repos: repos, pool: pool, hub: hub},
		Chat:             &ChatService{repos: repos, pool: pool},
		Contact:          &ContactService{repos: repos, pool: pool},
		ContactProfile:   NewContactProfileService(repos),
		Lead:             &LeadService{repos: repos},
		Pipeline:         &PipelineService{repos: repos},
		Tag:              &TagService{repos: repos},
		Campaign:         &CampaignService{repos: repos, pool: pool, hub: hub},
		Event:            &EventService{repos: repos, hub: hub},
		Interaction:      &InteractionService{repos: repos, hub: hub},
		QuickReply:       &QuickReplyService{repos: repos},
		Program:          NewProgramService(repos),
		Role:             &RoleService{repos: repos},
		Automation:       NewAutomationService(repos, pool, hub, nil), // cache injected after Init
		Survey:           NewSurveyService(repos),
		SurveyTemplate:   NewSurveyTemplateService(repos),
		Task:             NewTaskService(repos, hub),
		TaskAccess:       NewTaskAccessService(repos),
		DocumentTemplate: NewDocumentTemplateService(repos),
		Whiteboard:       NewWhiteboardService(repos),
		Report:           NewReportService(repos, pool),
	}
}

type authCache interface {
	Get(ctx context.Context, key string) ([]byte, error)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error
	Del(ctx context.Context, keys ...string) error
	UpdateAuthSession(ctx context.Context, sessionKey, markerKey string, expected []byte, marker string, deadline time.Time, value []byte, expiresAt time.Time) (bool, error)
	RotateAuthCredential(ctx context.Context, rotation cache.AuthCredentialRotation) (bool, error)
}

// AuthService handles authentication
type AuthService struct {
	repos *repository.Repositories
	cache authCache
}

// SetCache injects the Redis cache into AuthService (for refresh tokens, blacklist, rate limiting)
func (s *AuthService) SetCache(c *cache.Cache) {
	s.cache = c
}

const (
	jwtAccessTTL                 = 1 * time.Hour      // Access token lives 1 hour
	refreshTokenTTL              = 30 * 24 * time.Hour // Upper bound for revocation markers and trusted logins
	loginLockoutTTL              = 15 * time.Minute   // Lockout after max failed attempts
	maxLoginAttempts             = 5                  // Failed attempts before lockout
	refreshTokenKeyPrefix        = "refresh:"         // Redis key prefix for refresh tokens
	jwtBlacklistKeyPrefix        = "jwtblk:"          // Redis key prefix for JWT blacklist
	loginFailuresKeyPrefix       = "loginfail:"       // Redis key prefix for login failures
	userInvalidatedPrefix        = "userinv:"         // Redis key prefix for invalidated users
	userSessionInvalidatedPrefix = "usersessinv:"     // Generation marker for long-lived login sessions
	sessionKeyPrefix             = "session:"         // Redis key prefix for active login sessions
)

// Keep the existing cap for legacy and shared sessions. An explicit trusted
// login may renew its inactivity window, never its original absolute deadline.
const AuthSessionAbsoluteLifetime = 7 * 24 * time.Hour

var (
	// ErrAuthSessionExpired identifies a terminal authentication-session state:
	// missing, malformed, too old, invalidated or bound to another user.
	ErrAuthSessionExpired = errors.New("auth session expired")
	// ErrAuthSessionUnavailable identifies a transient failure while reading the
	// authentication-session authority. Callers may retry without revoking ACLs.
	ErrAuthSessionUnavailable = errors.New("auth session unavailable")
)

type JWTClaims struct {
	UserID       uuid.UUID `json:"user_id"`
	AccountID    uuid.UUID `json:"account_id"`
	SessionID    string    `json:"session_id"`
	Username     string    `json:"username"`
	DisplayName  string    `json:"-"` // Resolved at request time, never persisted in a token.
	IsAdmin      bool      `json:"is_admin"`
	IsSuperAdmin bool      `json:"is_super_admin"`
	Incognito    bool      `json:"incognito,omitempty"`
	Role         string    `json:"role"`
	Permissions  []string  `json:"permissions"`
	jwt.RegisteredClaims
}

type authSessionData struct {
	UserID             string `json:"user_id"`
	AccountID          string `json:"account_id"`
	Username           string `json:"username"`
	CreatedAt          int64  `json:"created_at"`
	LastSeen           int64  `json:"last_seen"`
	IdleTimeoutMinutes int    `json:"idle_timeout_minutes,omitempty"`
	TrustedDevice      bool   `json:"trusted_device,omitempty"`
	Incognito          bool   `json:"incognito,omitempty"`
	InvalidationMarker string `json:"invalidation_marker,omitempty"`
}

type refreshTokenData struct {
	UserID    string `json:"user_id"`
	AccountID string `json:"account_id"`
	Username  string `json:"username"`
	SessionID string `json:"session_id"`
	CreatedAt int64  `json:"created_at"`
}

// AuthSessionIdentity is the stable identity recovered from a canonical
// refresh credential. It intentionally carries no role or permission snapshot;
// callers must resolve current membership and resource authorization.
type AuthSessionIdentity struct {
	UserID    uuid.UUID
	AccountID uuid.UUID
	SessionID string
	Username  string
	CreatedAt time.Time
	AbsoluteExpiresAt time.Time
}

// accountSessionAuthority derives an access-token authority snapshot from the
// selected account membership. user.IsAdmin is intentionally ignored: that
// legacy mirror belongs to the default account and must not follow the user
// when they switch to another account.
func accountSessionAuthority(user *domain.User, membership *domain.UserAccount) (bool, []string) {
	if user == nil || membership == nil {
		return false, nil
	}
	isAdmin := domain.HasAccountAdminAuthority(membership.Role, user.IsSuperAdmin)
	if isAdmin {
		return true, []string{domain.PermAll}
	}
	return false, append([]string(nil), membership.Permissions...)
}

func (s *AuthService) storeRefreshCredential(ctx context.Context, refreshToken string, payload []byte, deadline time.Time) error {
	if s.cache == nil {
		return fmt.Errorf("%w: cache not configured", ErrAuthSessionUnavailable)
	}
	ttl := time.Until(deadline)
	if ttl <= 0 {
		return ErrAuthSessionExpired
	}
	if err := s.cache.Set(ctx, refreshTokenKeyPrefix+refreshToken, payload, ttl); err != nil {
		return fmt.Errorf("%w: refresh credential write failed: %v", ErrAuthSessionUnavailable, err)
	}
	return nil
}

func (s *AuthService) Login(ctx context.Context, username, password, jwtSecret string, restrictions ...OfflineReauthIdentity) (string, string, *domain.User, int, AuthSessionSnapshot, *repository.WhiteboardAuthorityMutationEffect, error) {
	return s.LoginWithOptions(ctx, username, password, jwtSecret, LoginOptions{}, restrictions...)
}

func (s *AuthService) LoginWithOptions(ctx context.Context, username, password, jwtSecret string, options LoginOptions, restrictions ...OfflineReauthIdentity) (string, string, *domain.User, int, AuthSessionSnapshot, *repository.WhiteboardAuthorityMutationEffect, error) {
	if len(restrictions) > 1 {
		return "", "", nil, 0, AuthSessionSnapshot{}, nil, ErrOfflineIdentityMismatch
	}
	if s.cache == nil {
		return "", "", nil, 0, AuthSessionSnapshot{}, nil, fmt.Errorf("session service unavailable")
	}

	// Check login rate limiting
	if s.cache != nil {
		failKey := loginFailuresKeyPrefix + strings.ToLower(username)
		data, _ := s.cache.Get(ctx, failKey)
		if data != nil {
			var failures int
			if err := json.Unmarshal(data, &failures); err == nil && failures >= maxLoginAttempts {
				return "", "", nil, 0, AuthSessionSnapshot{}, nil, fmt.Errorf("cuenta bloqueada temporalmente, intente en 15 minutos")
			}
		}
	}

	user, err := s.repos.User.GetByUsername(ctx, username)
	if err != nil {
		s.recordLoginFailure(ctx, username)
		return "", "", nil, 0, AuthSessionSnapshot{}, nil, fmt.Errorf("invalid credentials")
	}
	if user == nil {
		s.recordLoginFailure(ctx, username)
		return "", "", nil, 0, AuthSessionSnapshot{}, nil, fmt.Errorf("invalid credentials")
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		s.recordLoginFailure(ctx, username)
		return "", "", nil, 0, AuthSessionSnapshot{}, nil, fmt.Errorf("invalid credentials")
	}
	if !user.IsActive {
		return "", "", nil, 0, AuthSessionSnapshot{}, nil, fmt.Errorf("invalid credentials")
	}
	// Check the requested continuation only after verifying the real password,
	// but before account normalization, session writes or token issuance.
	if len(restrictions) == 1 {
		if err := restrictions[0].validateUser(user); err != nil {
			return "", "", nil, 0, AuthSessionSnapshot{}, nil, err
		}
	}

	// Clear login failures on success
	if s.cache != nil {
		failKey := loginFailuresKeyPrefix + strings.ToLower(username)
		_ = s.cache.Del(ctx, failKey)
	}

	// Get user's account assignments
	authorityEffect, err := s.repos.UserAccount.NormalizeForUserWithAuthorityImpact(ctx, user.ID)
	if err != nil {
		return "", "", nil, 0, AuthSessionSnapshot{}, nil, fmt.Errorf("failed to normalize user accounts: %w", err)
	}
	// Normalization can repair legacy global role/admin mirrors. Reload before
	// minting claims so this login cannot carry the pre-repair authority.
	user, err = s.repos.User.GetByID(ctx, user.ID)
	if err != nil || user == nil || !user.IsActive {
		return "", "", nil, 0, AuthSessionSnapshot{}, authorityEffect, fmt.Errorf("failed to reload normalized user authority")
	}
	var membership *domain.UserAccount
	if len(restrictions) == 1 {
		if err := restrictions[0].validateUser(user); err != nil {
			return "", "", nil, 0, AuthSessionSnapshot{}, authorityEffect, err
		}
		membership, err = s.repos.UserAccount.GetByUserAndAccount(ctx, user.ID, restrictions[0].AccountID)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && membership == nil {
			return "", "", nil, 0, AuthSessionSnapshot{}, authorityEffect, ErrOfflineIdentityMismatch
		}
		if err == nil {
			active, accountErr := s.repos.Account.IsActive(ctx, restrictions[0].AccountID)
			if accountErr == nil && !active {
				return "", "", nil, 0, AuthSessionSnapshot{}, authorityEffect, ErrOfflineIdentityMismatch
			}
			if accountErr != nil {
				return "", "", nil, 0, AuthSessionSnapshot{}, authorityEffect, fmt.Errorf("%w: account validation failed", ErrAuthSessionUnavailable)
			}
		}
	} else {
		membership, err = s.repos.UserAccount.GetPreferredByUserID(ctx, user.ID)
	}
	if err != nil {
		if len(restrictions) == 1 {
			return "", "", nil, 0, AuthSessionSnapshot{}, authorityEffect, fmt.Errorf("%w: membership validation failed", ErrAuthSessionUnavailable)
		}
		return "", "", nil, 0, AuthSessionSnapshot{}, authorityEffect, fmt.Errorf("no account assignment available: %w", err)
	}
	accountCount, err := s.repos.UserAccount.CountByUserID(ctx, user.ID)
	if err != nil {
		return "", "", nil, 0, AuthSessionSnapshot{}, authorityEffect, fmt.Errorf("failed to count account assignments: %w", err)
	}
	activeAccountID := membership.AccountID
	activeRole := membership.Role

	// Generate JWT with default account
	// Admins/super_admins get wildcard; agents get their role's permissions
	isAdmin, permissions := accountSessionAuthority(user, membership)

	policy, err := s.browserPolicy(ctx, activeAccountID, user.IsSuperAdmin, options)
	if err != nil {
		return "", "", nil, 0, AuthSessionSnapshot{}, authorityEffect, err
	}
	sessionID, session, err := s.createSession(ctx, user.ID, activeAccountID, user.Username, policy)
	if err != nil {
		return "", "", nil, 0, AuthSessionSnapshot{}, authorityEffect, err
	}

	jti := uuid.New().String()
	claims := &JWTClaims{
		UserID:       user.ID,
		AccountID:    activeAccountID,
		SessionID:    sessionID,
		Username:     user.Username,
		IsAdmin:      isAdmin,
		IsSuperAdmin: user.IsSuperAdmin,
		Incognito:    session.Incognito,
		Role:         activeRole,
		Permissions:  permissions,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        jti,
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(jwtAccessTTL)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Issuer:    "clarin",
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenString, err := token.SignedString([]byte(jwtSecret))
	if err != nil {
		return "", "", nil, 0, AuthSessionSnapshot{}, authorityEffect, fmt.Errorf("failed to sign token: %w", err)
	}

	// Generate refresh token and store in Redis
	refreshToken := uuid.New().String()
	rtData := refreshTokenData{
		UserID:    user.ID.String(),
		AccountID: activeAccountID.String(),
		Username:  user.Username,
		SessionID: sessionID,
		CreatedAt: session.CreatedAt,
	}
	rtJSON, _ := json.Marshal(rtData)
	if err := s.storeRefreshCredential(ctx, refreshToken, rtJSON, session.absoluteDeadline()); err != nil {
		_ = s.cache.Del(ctx, sessionKeyPrefix+sessionID)
		return "", "", nil, 0, AuthSessionSnapshot{}, authorityEffect, err
	}

	// Update user fields to match active account
	user.AccountID = activeAccountID
	user.Role = activeRole
	user.AccountName = membership.AccountName
	if err := s.repos.UserAccount.MarkSelected(ctx, user.ID, activeAccountID); err != nil {
		_ = s.cache.Del(ctx, refreshTokenKeyPrefix+refreshToken)
		_ = s.cache.Del(ctx, sessionKeyPrefix+sessionID)
		return "", "", nil, 0, AuthSessionSnapshot{}, authorityEffect, fmt.Errorf("failed to remember selected account: %w", err)
	}

	return tokenString, refreshToken, user, accountCount, session.snapshot(sessionID, activeAccountID), authorityEffect, nil
}

func (s *AuthService) SwitchAccount(ctx context.Context, source *JWTClaims, targetAccountID uuid.UUID, oldRefreshToken, jwtSecret string) (string, string, *domain.User, AuthSessionSnapshot, error) {
	return s.SwitchAccountWithMode(ctx, source, targetAccountID, oldRefreshToken, jwtSecret, nil)
}

func (s *AuthService) SwitchAccountWithMode(ctx context.Context, source *JWTClaims, targetAccountID uuid.UUID, oldRefreshToken, jwtSecret string, incognito *bool) (string, string, *domain.User, AuthSessionSnapshot, error) {
	if source == nil || source.SessionID == "" {
		return "", "", nil, AuthSessionSnapshot{}, ErrAuthSessionExpired
	}
	userID := source.UserID
	oldRefreshToken = strings.TrimSpace(oldRefreshToken)
	credential, raw, err := s.readRefreshCredential(ctx, oldRefreshToken)
	if err != nil {
		return "", "", nil, AuthSessionSnapshot{}, err
	}
	if credential.UserID != userID.String() || credential.AccountID != source.AccountID.String() || credential.SessionID != source.SessionID {
		recordAuthSessionDiagnostic(source.SessionID, userID, source.AccountID, nil, "scope_changed")
		return "", "", nil, AuthSessionSnapshot{}, ErrAuthSessionScopeChanged
	}
	previous, _, err := s.loadSession(ctx, source.SessionID, userID, source.AccountID)
	if err != nil {
		return "", "", nil, AuthSessionSnapshot{}, err
	}
	if credential.CreatedAt != previous.CreatedAt {
		return "", "", nil, AuthSessionSnapshot{}, ErrAuthSessionExpired
	}

	// Verify user exists
	user, err := s.repos.User.GetByID(ctx, userID)
	if err != nil {
		return "", "", nil, AuthSessionSnapshot{}, fmt.Errorf("%w: user lookup failed", ErrAuthSessionUnavailable)
	}
	if user == nil || !user.IsActive {
		return "", "", nil, AuthSessionSnapshot{}, ErrAuthSessionExpired
	}

	// Resolve the exact membership instead of loading every assigned account.
	membership, err := s.repos.UserAccount.GetByUserAndAccount(ctx, userID, targetAccountID)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return "", "", nil, AuthSessionSnapshot{}, fmt.Errorf("%w: membership lookup failed", ErrAuthSessionUnavailable)
		}
		return "", "", nil, AuthSessionSnapshot{}, fmt.Errorf("no tiene acceso a esta cuenta")
	}
	accountRole := membership.Role
	accountName := membership.AccountName
	options := LoginOptions{TrustedDevice: previous.TrustedDevice, Incognito: previous.Incognito}
	if incognito != nil {
		options.Incognito = *incognito
	}
	policy, err := s.browserPolicy(ctx, targetAccountID, user.IsSuperAdmin, options)
	if err != nil {
		return "", "", nil, AuthSessionSnapshot{}, err
	}
	sessionID := uuid.NewString()
	session := &authSessionData{
		UserID: userID.String(), AccountID: targetAccountID.String(), Username: user.Username,
		CreatedAt: previous.CreatedAt, LastSeen: time.Now().Unix(), IdleTimeoutMinutes: policy.minutes,
		TrustedDevice: policy.trusted, Incognito: policy.incognito,
		InvalidationMarker: previous.InvalidationMarker,
	}

	if err := session.validateTime(time.Now()); err != nil {
		return "", "", nil, AuthSessionSnapshot{}, fmt.Errorf("vuelve a iniciar sesión para acceder con el plazo de la cuenta elegida")
	}

	// Generate new JWT for the target account
	isAdmin, permissions := accountSessionAuthority(user, membership)

	jti := uuid.New().String()
	claims := &JWTClaims{
		UserID:       user.ID,
		AccountID:    targetAccountID,
		SessionID:    sessionID,
		Username:     user.Username,
		IsAdmin:      isAdmin,
		IsSuperAdmin: user.IsSuperAdmin,
		Incognito:    session.Incognito,
		Role:         accountRole,
		Permissions:  permissions,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        jti,
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(jwtAccessTTL)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Issuer:    "clarin",
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenString, err := token.SignedString([]byte(jwtSecret))
	if err != nil {
		return "", "", nil, AuthSessionSnapshot{}, fmt.Errorf("failed to sign token: %w", err)
	}

	// Generate refresh token
	refreshToken := uuid.New().String()
	rtData := refreshTokenData{
		UserID:    user.ID.String(),
		AccountID: targetAccountID.String(),
		Username:  user.Username,
		SessionID: sessionID,
		CreatedAt: session.CreatedAt,
	}

	// Update user object to reflect active account
	user.AccountID = targetAccountID
	user.Role = accountRole
	user.AccountName = accountName
	snapshot, err := s.replaceRefreshCredential(ctx, oldRefreshToken, refreshToken, raw, rtData, source.SessionID, source.AccountID, session)
	if err != nil {
		return "", "", nil, AuthSessionSnapshot{}, err
	}
	// Only the winning switch updates the recent-account preference. A failed
	// preference write cannot undo the Redis credential swap.
	if err := s.repos.UserAccount.MarkSelected(ctx, userID, targetAccountID); err != nil {
		log.Printf("[Auth] failed to remember selected account %s: %v", targetAccountID, err)
	}
	recordAuthSessionDiagnostic(source.SessionID, userID, source.AccountID, previous, "account_switch")
	return tokenString, refreshToken, user, snapshot, nil
}

func (s *AuthService) GetUserAccounts(ctx context.Context, userID uuid.UUID) ([]*domain.UserAccount, error) {
	return s.repos.UserAccount.GetByUserID(ctx, userID)
}

func validateJWTIdentityClaims(claims *JWTClaims, now time.Time) error {
	if claims == nil || claims.UserID == uuid.Nil || claims.AccountID == uuid.Nil {
		return fmt.Errorf("invalid token identity")
	}
	if _, err := uuid.Parse(strings.TrimSpace(claims.SessionID)); err != nil {
		return fmt.Errorf("invalid token session")
	}
	if _, err := uuid.Parse(strings.TrimSpace(claims.ID)); err != nil {
		return fmt.Errorf("invalid token id")
	}
	if claims.Issuer != "clarin" || claims.ExpiresAt == nil || claims.IssuedAt == nil {
		return fmt.Errorf("invalid token claims")
	}
	if claims.IssuedAt.Time.After(now.Add(time.Minute)) || claims.ExpiresAt.Time.Before(claims.IssuedAt.Time) {
		return fmt.Errorf("invalid token lifetime")
	}
	return nil
}

func (s *AuthService) validateTokenCredential(ctx context.Context, tokenString, jwtSecret string) (*JWTClaims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &JWTClaims{}, func(token *jwt.Token) (interface{}, error) {
		// Verify the signing method to prevent algorithm confusion attacks
		if token.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return []byte(jwtSecret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithIssuer("clarin"), jwt.WithExpirationRequired())
	if err != nil {
		return nil, fmt.Errorf("invalid token: %w", err)
	}

	claims, ok := token.Claims.(*JWTClaims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid token claims")
	}
	if err := validateJWTIdentityClaims(claims, time.Now()); err != nil {
		return nil, err
	}

	// Check JWT blacklist (revoked tokens)
	if s.cache == nil {
		return nil, fmt.Errorf("%w: cache not configured", ErrAuthSessionUnavailable)
	}
	data, err := s.cache.Get(ctx, jwtBlacklistKeyPrefix+claims.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: token revocation read failed: %v", ErrAuthSessionUnavailable, err)
	}
	if data != nil {
		return nil, fmt.Errorf("token has been revoked")
	}
	return claims, nil
}

func (s *AuthService) ValidateToken(tokenString, jwtSecret string) (*JWTClaims, error) {
	return s.ValidateTokenReadOnly(context.Background(), tokenString, jwtSecret)
}

// ValidateTokenReadOnly authenticates a signed access token and its canonical
// session without changing the idle deadline.
func (s *AuthService) ValidateTokenReadOnly(ctx context.Context, tokenString, jwtSecret string) (*JWTClaims, error) {
	claims, _, err := s.ValidateTokenWithSession(ctx, tokenString, jwtSecret)
	return claims, err
}

func (s *AuthService) ValidateTokenWithSession(ctx context.Context, tokenString, jwtSecret string) (*JWTClaims, AuthSessionSnapshot, error) {
	claims, err := s.validateTokenCredential(ctx, tokenString, jwtSecret)
	if err != nil {
		return nil, AuthSessionSnapshot{}, err
	}
	snapshot, err := s.SessionSnapshot(ctx, claims.SessionID, claims.UserID, claims.AccountID)
	if err != nil {
		return nil, AuthSessionSnapshot{}, err
	}
	if snapshot.Incognito != claims.Incognito || (snapshot.Incognito && !claims.IsSuperAdmin) {
		return nil, AuthSessionSnapshot{}, errAuthSessionIdentityMismatch
	}
	invalidated, err := s.checkUserSessionInvalidated(ctx, claims)
	if err != nil {
		recordAuthSessionDiagnostic(claims.SessionID, claims.UserID, claims.AccountID, nil, authSessionDiagnosticReason(err))
		return nil, AuthSessionSnapshot{}, err
	}
	if invalidated {
		recordAuthSessionDiagnostic(claims.SessionID, claims.UserID, claims.AccountID, nil, "revoked")
		return nil, AuthSessionSnapshot{}, errAuthSessionRevoked
	}
	return claims, snapshot, nil
}

// ValidateRefreshTokenReadOnly authenticates a path-limited whiteboard
// reconnect credential without rotating it, updating LastSeen or extending any
// Redis TTL. It is not a general replacement for access-token authentication.
func (s *AuthService) ValidateRefreshTokenReadOnly(ctx context.Context, refreshToken string) (*AuthSessionIdentity, error) {
	if s.cache == nil {
		return nil, fmt.Errorf("%w: cache not configured", ErrAuthSessionUnavailable)
	}
	refreshToken = strings.TrimSpace(refreshToken)
	if parsed, err := uuid.Parse(refreshToken); err != nil || parsed == uuid.Nil {
		return nil, fmt.Errorf("%w: invalid refresh credential", ErrAuthSessionExpired)
	}
	data, err := s.cache.Get(ctx, refreshTokenKeyPrefix+refreshToken)
	if err != nil {
		return nil, fmt.Errorf("%w: refresh credential read failed: %v", ErrAuthSessionUnavailable, err)
	}
	if data == nil {
		return nil, fmt.Errorf("%w: refresh credential missing", ErrAuthSessionExpired)
	}
	var credential refreshTokenData
	if err := json.Unmarshal(data, &credential); err != nil {
		return nil, fmt.Errorf("%w: malformed refresh credential", ErrAuthSessionExpired)
	}
	userID, userErr := uuid.Parse(strings.TrimSpace(credential.UserID))
	accountID, accountErr := uuid.Parse(strings.TrimSpace(credential.AccountID))
	if userErr != nil || accountErr != nil || userID == uuid.Nil || accountID == uuid.Nil {
		return nil, fmt.Errorf("%w: invalid refresh identity", ErrAuthSessionExpired)
	}
	if _, err := uuid.Parse(strings.TrimSpace(credential.SessionID)); err != nil {
		return nil, fmt.Errorf("%w: invalid refresh session", ErrAuthSessionExpired)
	}
	now := time.Now()
	createdAt := time.Unix(credential.CreatedAt, 0)
	if credential.CreatedAt <= 0 || createdAt.After(now.Add(time.Minute)) || now.Sub(createdAt) > refreshTokenTTL {
		return nil, fmt.Errorf("%w: refresh credential lifetime exceeded", ErrAuthSessionExpired)
	}
	session, _, err := s.loadSession(ctx, credential.SessionID, userID, accountID)
	if err != nil {
		return nil, err
	}
	if session.CreatedAt != credential.CreatedAt {
		return nil, fmt.Errorf("%w: refresh session mismatch", ErrAuthSessionExpired)
	}
	invalidated, err := s.checkUserSessionInvalidated(ctx, &JWTClaims{
		UserID: userID,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt: jwt.NewNumericDate(createdAt),
		},
	})
	if err != nil {
		recordAuthSessionDiagnostic(credential.SessionID, userID, accountID, session, authSessionDiagnosticReason(err))
		return nil, err
	}
	if invalidated {
		recordAuthSessionDiagnostic(credential.SessionID, userID, accountID, session, "revoked")
		return nil, errAuthSessionRevoked
	}
	return &AuthSessionIdentity{
		UserID: userID, AccountID: accountID, SessionID: credential.SessionID,
		Username: credential.Username, CreatedAt: createdAt, AbsoluteExpiresAt: session.absoluteDeadline(),
	}, nil
}

func (s *AuthService) GetUser(ctx context.Context, userID uuid.UUID) (*domain.User, error) {
	return s.repos.User.GetByID(ctx, userID)
}

// Logout revokes the current JWT and deletes the refresh token from Redis
func (s *AuthService) Logout(ctx context.Context, claims *JWTClaims, refreshToken string) {
	if s.cache == nil {
		if claims != nil {
			recordAuthSessionDiagnostic(claims.SessionID, claims.UserID, claims.AccountID, nil, "unavailable")
		}
		return
	}
	// Blacklist the JWT by its jti for its remaining lifetime
	if claims != nil && claims.ID != "" && claims.ExpiresAt != nil {
		remaining := time.Until(claims.ExpiresAt.Time)
		if remaining > 0 {
			_ = s.cache.Set(ctx, jwtBlacklistKeyPrefix+claims.ID, []byte("1"), remaining)
		}
	}
	// Delete the refresh token
	if refreshToken != "" {
		_ = s.cache.Del(ctx, refreshTokenKeyPrefix+refreshToken)
	}
	if claims != nil && claims.SessionID != "" {
		if err := s.cache.Del(ctx, sessionKeyPrefix+claims.SessionID); err != nil {
			recordAuthSessionDiagnostic(claims.SessionID, claims.UserID, claims.AccountID, nil, "unavailable")
		} else {
			recordAuthSessionDiagnostic(claims.SessionID, claims.UserID, claims.AccountID, nil, "logout")
		}
	}
}

func (s *AuthService) LogoutByRefreshToken(ctx context.Context, refreshToken string) {
	if s.cache == nil || refreshToken == "" {
		return
	}
	data, _ := s.cache.Get(ctx, refreshTokenKeyPrefix+refreshToken)
	if data != nil {
		var rt refreshTokenData
		if err := json.Unmarshal(data, &rt); err == nil && rt.SessionID != "" {
			userID, _ := uuid.Parse(rt.UserID)
			accountID, _ := uuid.Parse(rt.AccountID)
			if err := s.cache.Del(ctx, sessionKeyPrefix+rt.SessionID); err != nil {
				recordAuthSessionDiagnostic(rt.SessionID, userID, accountID, nil, "unavailable")
			} else {
				recordAuthSessionDiagnostic(rt.SessionID, userID, accountID, nil, "logout")
			}
		}
	}
	_ = s.cache.Del(ctx, refreshTokenKeyPrefix+refreshToken)
}

// BlacklistJTI blacklists a JWT's JTI for its remaining lifetime (used on token refresh)
func (s *AuthService) BlacklistJTI(claims *JWTClaims) {
	if s.cache == nil || claims == nil || claims.ID == "" || claims.ExpiresAt == nil {
		return
	}
	remaining := time.Until(claims.ExpiresAt.Time)
	if remaining > 0 {
		_ = s.cache.Set(context.Background(), jwtBlacklistKeyPrefix+claims.ID, []byte("1"), remaining)
	}
}

// InvalidateUserSessions marks a user as invalidated so all their existing tokens are rejected.
func (s *AuthService) InvalidateUserSessions(userID uuid.UUID) {
	if s.cache == nil {
		return
	}
	// Preserve the existing JWT-issued-at marker and add a generation marker
	// covering the maximum login-session lifetime. The generation avoids
	// same-second timestamp ambiguity for long-lived transports.
	_ = s.cache.Set(context.Background(), userInvalidatedPrefix+userID.String(), []byte(fmt.Sprintf("%d", time.Now().Unix())), jwtAccessTTL)
	_ = s.cache.Set(context.Background(), userSessionInvalidatedPrefix+userID.String(), []byte(uuid.NewString()), refreshTokenTTL)
}

// checkUserSessionInvalidated reads the legacy issued-at invalidation marker.
// Long-lived session generation remains the primary exact revocation gate.
func (s *AuthService) checkUserSessionInvalidated(ctx context.Context, claims *JWTClaims) (bool, error) {
	if s.cache == nil {
		return false, fmt.Errorf("%w: cache not configured", ErrAuthSessionUnavailable)
	}
	if claims == nil || claims.UserID == uuid.Nil {
		return true, nil
	}
	data, err := s.cache.Get(ctx, userInvalidatedPrefix+claims.UserID.String())
	if err != nil {
		return false, fmt.Errorf("%w: user invalidation read failed: %v", ErrAuthSessionUnavailable, err)
	}
	if data == nil {
		return false, nil
	}
	// If the invalidation happened after the token was issued, reject.
	invalidatedAt, err := strconv.ParseInt(string(data), 10, 64)
	if err != nil {
		return true, nil // corrupted data = reject
	}
	if claims.IssuedAt != nil && claims.IssuedAt.Time.Unix() < invalidatedAt {
		return true, nil
	}
	return false, nil
}

// RefreshToken validates a refresh token and issues a new JWT + rotated refresh token
func (s *AuthService) RefreshToken(ctx context.Context, oldRefreshToken, jwtSecret string) (string, string, AuthSessionSnapshot, error) {
	oldRefreshToken = strings.TrimSpace(oldRefreshToken)
	rtData, raw, err := s.readRefreshCredential(ctx, oldRefreshToken)
	if err != nil {
		return "", "", AuthSessionSnapshot{}, err
	}
	userID, userErr := uuid.Parse(rtData.UserID)
	accountID, accountErr := uuid.Parse(rtData.AccountID)
	if userErr != nil || accountErr != nil || userID == uuid.Nil || accountID == uuid.Nil {
		return "", "", AuthSessionSnapshot{}, ErrAuthSessionExpired
	}
	sessionData, _, err := s.loadSession(ctx, rtData.SessionID, userID, accountID)
	if err != nil {
		if errors.Is(err, ErrAuthSessionExpired) {
			// A concurrent switch may have replaced the session after we read
			// its refresh credential. Preserve the winning browser cookies.
			if _, _, credentialErr := s.readRefreshCredential(ctx, oldRefreshToken); errors.Is(credentialErr, ErrAuthSessionScopeChanged) || errors.Is(credentialErr, ErrAuthSessionUnavailable) {
				return "", "", AuthSessionSnapshot{}, credentialErr
			}
		}
		return "", "", AuthSessionSnapshot{}, err
	}
	if sessionData.CreatedAt != rtData.CreatedAt {
		return "", "", AuthSessionSnapshot{}, ErrAuthSessionExpired
	}

	// Verify user still exists and is active
	user, err := s.repos.User.GetByID(ctx, userID)
	if err != nil {
		return "", "", AuthSessionSnapshot{}, fmt.Errorf("%w: user lookup failed", ErrAuthSessionUnavailable)
	}
	if user == nil || !user.IsActive || (sessionData.Incognito && !user.IsSuperAdmin) {
		return "", "", AuthSessionSnapshot{}, ErrAuthSessionExpired
	}
	active, err := s.repos.Account.IsActive(ctx, accountID)
	if err != nil {
		return "", "", AuthSessionSnapshot{}, fmt.Errorf("%w: account lookup failed", ErrAuthSessionUnavailable)
	}
	if !active {
		return "", "", AuthSessionSnapshot{}, ErrAuthSessionExpired
	}

	// Resolve current role directly for the active account.
	membership, err := s.repos.UserAccount.GetByUserAndAccount(ctx, userID, accountID)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return "", "", AuthSessionSnapshot{}, fmt.Errorf("%w: membership lookup failed", ErrAuthSessionUnavailable)
		}
		return "", "", AuthSessionSnapshot{}, fmt.Errorf("account access revoked")
	}
	accountRole := membership.Role

	// Get current permissions — per-account admin gets full access
	isAdmin, permissions := accountSessionAuthority(user, membership)

	// Generate new JWT
	jti := uuid.New().String()
	claims := &JWTClaims{
		UserID:       user.ID,
		AccountID:    accountID,
		SessionID:    rtData.SessionID,
		Username:     user.Username,
		IsAdmin:      isAdmin,
		IsSuperAdmin: user.IsSuperAdmin,
		Incognito:    sessionData.Incognito,
		Role:         accountRole,
		Permissions:  permissions,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        jti,
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(jwtAccessTTL)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Issuer:    "clarin",
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenString, err := token.SignedString([]byte(jwtSecret))
	if err != nil {
		return "", "", AuthSessionSnapshot{}, fmt.Errorf("failed to sign token: %w", err)
	}

	newRefreshToken := uuid.NewString()
	newRTData := refreshTokenData{
		UserID: user.ID.String(), AccountID: accountID.String(), Username: user.Username,
		SessionID: rtData.SessionID, CreatedAt: sessionData.CreatedAt,
	}
	snapshot, err := s.replaceRefreshCredential(ctx, oldRefreshToken, newRefreshToken, raw, newRTData, rtData.SessionID, accountID, nil)
	if err != nil {
		return "", "", AuthSessionSnapshot{}, err
	}
	return tokenString, newRefreshToken, snapshot, nil
}

func (s *AuthService) createSession(ctx context.Context, userID, accountID uuid.UUID, username string, policy browserSessionPolicy) (string, *authSessionData, error) {
	if s.cache == nil || !validBrowserTimeout(policy.minutes, policy.trusted) {
		return "", nil, fmt.Errorf("%w: session policy unavailable", ErrAuthSessionUnavailable)
	}
	now := time.Now()
	sessionID := uuid.NewString()
	invalidationMarker, err := s.cache.Get(ctx, userSessionInvalidatedPrefix+userID.String())
	if err != nil {
		return "", nil, fmt.Errorf("%w: failed to read session invalidation state", ErrAuthSessionUnavailable)
	}
	data := &authSessionData{
		UserID: userID.String(), AccountID: accountID.String(), Username: username,
		CreatedAt: now.Unix(), LastSeen: now.Unix(), IdleTimeoutMinutes: policy.minutes,
		TrustedDevice: policy.trusted, Incognito: policy.incognito,
		InvalidationMarker: string(invalidationMarker),
	}
	raw, _ := json.Marshal(data)
	if err := s.cache.Set(ctx, sessionKeyPrefix+sessionID, raw, data.deadline().Add(authSessionReasonRetention).Sub(now)); err != nil {
		return "", nil, fmt.Errorf("%w: failed to create session", ErrAuthSessionUnavailable)
	}
	return sessionID, data, nil
}

func (s *AuthService) validateSessionInvalidationGeneration(ctx context.Context, session *authSessionData) error {
	if s.cache == nil {
		return fmt.Errorf("%w: cache not configured", ErrAuthSessionUnavailable)
	}
	if session == nil {
		return fmt.Errorf("%w: missing session data", ErrAuthSessionExpired)
	}
	userID, err := uuid.Parse(strings.TrimSpace(session.UserID))
	if err != nil || userID == uuid.Nil {
		return fmt.Errorf("%w: invalid session user", ErrAuthSessionExpired)
	}
	marker, err := s.cache.Get(ctx, userSessionInvalidatedPrefix+userID.String())
	if err != nil {
		return fmt.Errorf("%w: invalidation read failed: %v", ErrAuthSessionUnavailable, err)
	}
	// A missing marker accepts legacy sessions and sessions whose generation
	// marker has outlived every older session. A present marker must match.
	if marker != nil && session.InvalidationMarker != string(marker) {
		return errAuthSessionRevoked
	}
	return nil
}

// ValidateSessionReadOnly checks Redis without extending the session.
func (s *AuthService) ValidateSessionReadOnly(ctx context.Context, sessionID string, expectedUserID, expectedAccountID uuid.UUID) error {
	_, _, err := s.loadSession(ctx, sessionID, expectedUserID, expectedAccountID)
	return err
}

// ChangePassword validates the current password and updates to the new one
func (s *AuthService) ChangePassword(ctx context.Context, userID uuid.UUID, currentPassword, newPassword string) error {
	user, err := s.repos.User.GetByID(ctx, userID)
	if err != nil || user == nil {
		return fmt.Errorf("user not found")
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(currentPassword)); err != nil {
		return fmt.Errorf("contraseña actual incorrecta")
	}

	if err := ValidateStrongPassword(newPassword); err != nil {
		return err
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("failed to hash password: %w", err)
	}

	return s.repos.User.UpdatePassword(ctx, userID, string(hashedPassword))
}

// recordLoginFailure increments the failed login counter for a username
func (s *AuthService) recordLoginFailure(ctx context.Context, username string) {
	if s.cache == nil {
		return
	}
	failKey := loginFailuresKeyPrefix + strings.ToLower(username)
	data, _ := s.cache.Get(ctx, failKey)
	failures := 0
	if data != nil {
		_ = json.Unmarshal(data, &failures)
	}
	failures++
	countJSON, _ := json.Marshal(failures)
	_ = s.cache.Set(ctx, failKey, countJSON, loginLockoutTTL)
}

// AccountService handles account management (super admin)
type AccountService struct {
	repos *repository.Repositories
}

func (s *AccountService) GetAll(ctx context.Context) ([]*domain.Account, error) {
	return s.repos.Account.GetAll(ctx)
}

func (s *AccountService) GetByID(ctx context.Context, id uuid.UUID) (*domain.Account, error) {
	return s.repos.Account.GetByID(ctx, id)
}

func (s *AccountService) Create(ctx context.Context, a *domain.Account) error {
	return s.repos.Account.Create(ctx, a)
}

func (s *AccountService) Update(ctx context.Context, a *domain.Account) error {
	return s.repos.Account.Update(ctx, a)
}

func (s *AccountService) ToggleActive(ctx context.Context, id uuid.UUID) error {
	return s.repos.Account.ToggleActive(ctx, id)
}

func (s *AccountService) Delete(ctx context.Context, id uuid.UUID) error {
	return s.repos.Account.Delete(ctx, id)
}

func (s *AccountService) GetUsers(ctx context.Context, accountID *uuid.UUID) ([]*domain.User, error) {
	if accountID != nil {
		return s.repos.User.GetByAccountID(ctx, *accountID)
	}
	return s.repos.User.GetAll(ctx)
}

func (s *AccountService) UpdateUser(ctx context.Context, user *domain.User) error {
	return s.repos.User.Update(ctx, user)
}

func (s *AccountService) UpdateUserWithAuthorityImpact(ctx context.Context, user *domain.User) (*repository.WhiteboardAuthorityMutationEffect, error) {
	return s.repos.User.UpdateWithAuthorityImpact(ctx, user)
}

func (s *AccountService) ResetPassword(ctx context.Context, userID uuid.UUID, password string) error {
	if err := ValidateStrongPassword(password); err != nil {
		return err
	}
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("failed to hash password: %w", err)
	}
	return s.repos.User.UpdatePassword(ctx, userID, string(hashedPassword))
}

func (s *AccountService) ToggleUserActiveWithAuthorityImpact(ctx context.Context, userID uuid.UUID) (*repository.WhiteboardAuthorityMutationEffect, error) {
	return s.repos.User.ToggleActiveWithAuthorityImpact(ctx, userID)
}

func (s *AccountService) DeleteUserAsWithAuthorityImpact(ctx context.Context, userID, actorID uuid.UUID) (*repository.WhiteboardAuthorityMutationEffect, error) {
	return s.repos.User.DeleteWithActorAndAuthorityImpact(ctx, userID, actorID)
}

func (s *AccountService) AssignUserAccountWithAuthorityImpact(ctx context.Context, ua *domain.UserAccount) (*repository.WhiteboardAuthorityMutationEffect, error) {
	return s.repos.UserAccount.AssignAndNormalize(ctx, ua)
}

func (s *AccountService) RemoveUserAccountAsWithAuthorityImpact(ctx context.Context, userID, accountID, actorID uuid.UUID) (*repository.WhiteboardAuthorityMutationEffect, error) {
	return s.repos.UserAccount.RemoveWithActorAndNormalize(ctx, userID, accountID, actorID)
}

func (s *AccountService) GetUserAccountAssignments(ctx context.Context, userID uuid.UUID) ([]*domain.UserAccount, error) {
	return s.repos.UserAccount.GetByUserID(ctx, userID)
}

// DeviceService handles WhatsApp devices
type DeviceService struct {
	repos *repository.Repositories
	pool  *whatsapp.DevicePool
	hub   *ws.Hub
}

func (s *DeviceService) Create(ctx context.Context, accountID uuid.UUID, name string) (*domain.Device, error) {
	return s.pool.CreateDevice(ctx, accountID, name)
}

func (s *DeviceService) Connect(ctx context.Context, deviceID uuid.UUID) error {
	return s.pool.ConnectDevice(ctx, deviceID)
}

func (s *DeviceService) Disconnect(ctx context.Context, deviceID uuid.UUID) error {
	return s.pool.DisconnectDevice(ctx, deviceID)
}

func (s *DeviceService) Reset(ctx context.Context, deviceID uuid.UUID) error {
	return s.pool.ResetDevice(ctx, deviceID)
}

func (s *DeviceService) Delete(ctx context.Context, accountID, deviceID uuid.UUID) (*domain.DeviceDeletionResult, error) {
	return s.pool.DeleteDevice(ctx, accountID, deviceID)
}

func (s *DeviceService) GetByAccountID(ctx context.Context, accountID uuid.UUID) ([]*domain.Device, error) {
	devices, err := s.repos.Device.GetByAccountID(ctx, accountID)
	if err != nil {
		return nil, err
	}

	// Add live status from pool
	for _, device := range devices {
		if device.Deletion != nil {
			device.HydrateDeletion()
			continue
		}
		if device.Provider != nil && *device.Provider == domain.DeviceProviderWhatsAppCloudAPI {
			device.RuntimeCapabilities = &domain.DeviceRuntimeCapabilities{}
			continue
		}
		status, qr := s.pool.DeviceConnectionState(device.AccountID, device.ID)
		device.Status, device.QRCode = &status, qr
		connected := status == domain.DeviceStatusConnected
		device.RuntimeCapabilities = &domain.DeviceRuntimeCapabilities{
			CanStartChat:           connected,
			CanForwardNative:       connected && s.pool.NativeForwardingEnabledForDevice(device.ID),
			CanListGroups:          connected && s.pool.GroupsEnabledForAccount(device.AccountID),
			CanSendGroupMessages:   connected && s.pool.GroupsEnabledForAccount(device.AccountID),
			CanCheckWhatsApp:       connected,
			CanSendReaction:        connected,
			CanSendSticker:         connected,
			CanSendAnimatedSticker: false,
			CanPublishStatus:       false,
			CanSyncOwnStatus:       false,
		}
	}

	return devices, nil
}

func (s *DeviceService) GetByID(ctx context.Context, deviceID uuid.UUID) (*domain.Device, error) {
	device, err := s.repos.Device.GetByID(ctx, deviceID)
	if err != nil || device == nil {
		return nil, err
	}
	if device.Deletion != nil {
		device.HydrateDeletion()
		return device, nil
	}
	if device.Provider != nil && *device.Provider == domain.DeviceProviderWhatsAppCloudAPI {
		device.RuntimeCapabilities = &domain.DeviceRuntimeCapabilities{}
		return device, nil
	}

	status, qr := s.pool.DeviceConnectionState(device.AccountID, device.ID)
	device.Status, device.QRCode = &status, qr
	connected := status == domain.DeviceStatusConnected
	device.RuntimeCapabilities = &domain.DeviceRuntimeCapabilities{
		CanStartChat:           connected,
		CanForwardNative:       connected && s.pool.NativeForwardingEnabledForDevice(device.ID),
		CanListGroups:          connected && s.pool.GroupsEnabledForAccount(device.AccountID),
		CanSendGroupMessages:   connected && s.pool.GroupsEnabledForAccount(device.AccountID),
		CanCheckWhatsApp:       connected,
		CanSendReaction:        connected,
		CanSendSticker:         connected,
		CanSendAnimatedSticker: false,
		CanPublishStatus:       false,
		CanSyncOwnStatus:       false,
	}

	return device, nil
}

// ChatService handles chat operations
type ChatService struct {
	repos *repository.Repositories
	pool  *whatsapp.DevicePool
}

func (s *ChatService) ensureWhatsAppWebOutbound(ctx context.Context, deviceID uuid.UUID) error {
	device, err := s.repos.Device.GetByID(ctx, deviceID)
	if err != nil {
		return err
	}
	if device == nil {
		return fmt.Errorf("device not found")
	}
	if device.Provider != nil && *device.Provider == domain.DeviceProviderWhatsAppCloudAPI {
		return fmt.Errorf("canal API Oficial en modo configuracion: envio bloqueado hasta activar facturacion y reglas de plantillas")
	}
	return nil
}

func (s *ChatService) GetByAccountID(ctx context.Context, accountID uuid.UUID) ([]*domain.Chat, error) {
	return s.repos.Chat.GetByAccountID(ctx, accountID)
}

func (s *ChatService) GetByAccountIDWithFilters(ctx context.Context, accountID uuid.UUID, filter domain.ChatFilter) ([]*domain.Chat, int, error) {
	if !s.pool.GroupsEnabledForAccount(accountID) {
		if filter.Kind == "group" {
			return []*domain.Chat{}, 0, nil
		}
		filter.Kind = "direct"
	}
	chats, total, err := s.repos.Chat.GetByAccountIDWithFilters(ctx, accountID, filter)
	if err == nil {
		started := time.Now()
		err = s.repos.Chat.HydrateGroups(ctx, accountID, chats)
		if elapsed := time.Since(started); elapsed >= time.Second {
			log.Printf("[ChatListSlow] hydrate_ms=%d page_size=%d", elapsed.Milliseconds(), len(chats))
		}
	}
	return chats, total, err
}

func (s *ChatService) GetByID(ctx context.Context, chatID uuid.UUID) (*domain.Chat, error) {
	return s.repos.Chat.GetByID(ctx, chatID)
}

func (s *ChatService) GetChatDetails(ctx context.Context, chatID uuid.UUID) (*domain.ChatDetails, error) {
	chat, err := s.repos.Chat.GetByID(ctx, chatID)
	if err != nil || chat == nil {
		return nil, err
	}

	details := &domain.ChatDetails{
		Chat: chat,
	}

	if domain.IsGroupJID(chat.JID) {
		if !s.pool.GroupsEnabledForAccount(chat.AccountID) {
			return nil, nil
		}
		if err := s.repos.Chat.HydrateGroups(ctx, chat.AccountID, []*domain.Chat{chat}); err != nil {
			return nil, err
		}
		details.Opportunities = []*domain.OpportunitySummary{}
		if chat.DeviceID != nil {
			details.Device, _ = s.repos.Device.GetByID(ctx, *chat.DeviceID)
		}
		return details, nil
	}

	// Contact is the parent entity. Resolve the explicit relationship first;
	// JID lookup is only a compatibility fallback for older rows.
	var contact *domain.Contact
	if chat.ContactID != nil {
		candidate, contactErr := s.repos.Contact.GetByID(ctx, *chat.ContactID)
		if contactErr != nil {
			return nil, contactErr
		}
		if candidate != nil && candidate.AccountID == chat.AccountID {
			contact = candidate
		}
	}
	if contact == nil {
		contact, err = s.repos.Contact.GetByJID(ctx, chat.AccountID, chat.JID)
		if err != nil {
			return nil, err
		}
	}
	if contact != nil {
		details.Contact = contact
		opportunities, opportunitiesErr := s.repos.Lead.GetSummariesByContactID(ctx, chat.AccountID, contact.ID)
		if opportunitiesErr != nil {
			return nil, opportunitiesErr
		}
		details.Opportunities = opportunities
	}
	if details.Opportunities == nil {
		details.Opportunities = []*domain.OpportunitySummary{}
	}

	// Keep the legacy lead field temporarily, but derive it from the same
	// ordered opportunity collection so the panel has one stable identity.
	var lead *domain.Lead
	if len(details.Opportunities) > 0 {
		candidate, leadErr := s.repos.Lead.GetByID(ctx, details.Opportunities[0].ID)
		if leadErr != nil {
			return nil, leadErr
		}
		if candidate != nil && candidate.AccountID == chat.AccountID {
			lead = candidate
		}
	} else {
		lead, err = s.repos.Lead.GetByJID(ctx, chat.AccountID, chat.JID)
		if err != nil {
			return nil, err
		}
	}
	if lead != nil {
		details.Lead = lead
		details.ActiveOpportunityID = &lead.ID
	}
	if chat.DeviceID != nil {
		device, deviceErr := s.repos.Device.GetByID(ctx, *chat.DeviceID)
		if deviceErr != nil {
			return nil, deviceErr
		}
		if device != nil && device.AccountID == chat.AccountID {
			details.Device = device
		}
	}

	return details, nil
}

func (s *ChatService) FindByJID(ctx context.Context, accountID uuid.UUID, jid string) (*domain.Chat, error) {
	return s.repos.Chat.FindByJID(ctx, accountID, jid)
}

func (s *ChatService) CreateNewChat(ctx context.Context, accountID, deviceID uuid.UUID, phone string) (*domain.Chat, error) {
	// Normalize phone number to JID
	jid := phone
	if !strings.Contains(phone, "@") {
		phone = kommo.NormalizePhone(phone)
		jid = phone + "@s.whatsapp.net"
	}

	// Create or get existing chat
	chat, err := s.repos.Chat.GetOrCreate(ctx, accountID, deviceID, jid, "")
	if err != nil {
		return nil, err
	}

	return chat, nil
}

func (s *ChatService) CreateNewChatForContact(ctx context.Context, accountID, deviceID, contactID uuid.UUID, jid, phone, name string) (*domain.Chat, error) {
	return s.repos.Chat.GetOrCreateForContact(ctx, accountID, deviceID, contactID, jid, phone, name)
}

func (s *ChatService) LinkContact(ctx context.Context, accountID, chatID, contactID uuid.UUID) error {
	return s.repos.Chat.LinkContact(ctx, accountID, chatID, contactID)
}

func (s *ChatService) CreateAndLinkContact(ctx context.Context, accountID, chatID uuid.UUID, name string) (uuid.UUID, error) {
	return s.repos.Chat.CreateAndLinkContact(ctx, accountID, chatID, name)
}

func (s *ChatService) GetMessages(ctx context.Context, chatID uuid.UUID, limit, offset int) ([]*domain.Message, error) {
	limit, offset = NormalizeMessagePagination(limit, offset)
	return s.repos.Message.GetByChatID(ctx, chatID, limit, offset)
}

func (s *ChatService) SearchMessages(ctx context.Context, accountID, chatID uuid.UUID, query string, limit, offset int) ([]*domain.Message, int, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	return s.repos.Message.SearchByChat(ctx, accountID, chatID, query, limit, offset)
}

func (s *ChatService) GetMessageHistoryOffset(ctx context.Context, accountID, chatID, messageID uuid.UUID) (int, error) {
	return s.repos.Message.GetHistoryOffset(ctx, accountID, chatID, messageID)
}

func (s *ChatService) RequestHistorySync(ctx context.Context, accountID, deviceID, chatID, requestID uuid.UUID, chatJID string) error {
	return s.pool.RequestHistorySync(ctx, accountID, deviceID, chatID, requestID, chatJID)
}

func (s *ChatService) SendMessage(ctx context.Context, deviceID uuid.UUID, to, body string) (*domain.Message, error) {
	if err := s.ensureWhatsAppWebOutbound(ctx, deviceID); err != nil {
		return nil, err
	}
	return s.pool.SendMessage(ctx, deviceID, to, body)
}

func (s *ChatService) SendMediaMessage(ctx context.Context, deviceID uuid.UUID, to, caption, mediaURL, mediaType string) (*domain.Message, error) {
	return s.SendMediaMessageWithFilename(ctx, deviceID, to, caption, mediaURL, mediaType, "")
}

func (s *ChatService) SendMediaMessageWithFilename(ctx context.Context, deviceID uuid.UUID, to, caption, mediaURL, mediaType, mediaFilename string) (*domain.Message, error) {
	if err := s.ensureWhatsAppWebOutbound(ctx, deviceID); err != nil {
		return nil, err
	}
	return s.pool.SendMediaMessageWithFilename(ctx, deviceID, to, caption, mediaURL, mediaType, mediaFilename)
}

func (s *ChatService) SendMediaReplyMessageWithFilename(ctx context.Context, deviceID uuid.UUID, to, caption, mediaURL, mediaType, mediaFilename, quotedID, quotedBody, quotedSender string, quotedIsFromMe bool) (*domain.Message, error) {
	if err := s.ensureWhatsAppWebOutbound(ctx, deviceID); err != nil {
		return nil, err
	}
	return s.pool.SendMediaReplyMessageWithFilename(ctx, deviceID, to, caption, mediaURL, mediaType, mediaFilename, quotedID, quotedBody, quotedSender, quotedIsFromMe)
}

func (s *ChatService) SendReplyMessage(ctx context.Context, deviceID uuid.UUID, to, body, quotedID, quotedBody, quotedSender string, quotedIsFromMe bool) (*domain.Message, error) {
	if err := s.ensureWhatsAppWebOutbound(ctx, deviceID); err != nil {
		return nil, err
	}
	return s.pool.SendReplyMessage(ctx, deviceID, to, body, quotedID, quotedBody, quotedSender, quotedIsFromMe)
}

func (s *ChatService) ForwardMessage(ctx context.Context, deviceID uuid.UUID, to string, originalMsg *domain.Message) (*domain.Message, error) {
	if err := s.ensureWhatsAppWebOutbound(ctx, deviceID); err != nil {
		return nil, err
	}
	return s.pool.ForwardMessage(ctx, deviceID, to, originalMsg)
}

func (s *ChatService) SendReaction(ctx context.Context, deviceID, chatID uuid.UUID, to, targetMessageID, targetSenderJID, emoji string, targetFromMe bool, operationID string) (*domain.MessageReactionMutation, error) {
	if err := s.ensureWhatsAppWebOutbound(ctx, deviceID); err != nil {
		return nil, err
	}
	return s.pool.SendReaction(ctx, deviceID, chatID, to, targetMessageID, targetSenderJID, emoji, targetFromMe, operationID)
}

func (s *ChatService) SendPoll(ctx context.Context, deviceID uuid.UUID, to, question string, options []string, maxSelections int) (*domain.Message, error) {
	if err := s.ensureWhatsAppWebOutbound(ctx, deviceID); err != nil {
		return nil, err
	}
	return s.pool.SendPoll(ctx, deviceID, to, question, options, maxSelections)
}

func (s *ChatService) SendContactMessage(ctx context.Context, deviceID uuid.UUID, to, contactName, contactPhone string) (*domain.Message, error) {
	if err := s.ensureWhatsAppWebOutbound(ctx, deviceID); err != nil {
		return nil, err
	}
	return s.pool.SendContactMessage(ctx, deviceID, to, contactName, contactPhone)
}

func (s *ChatService) GetReactions(ctx context.Context, accountID, chatID uuid.UUID) ([]*domain.MessageReaction, error) {
	return s.repos.Reaction.GetByChatID(ctx, accountID, chatID)
}

// AttachReactions enriches any message projection (history, search or quoted
// context) from the same account-scoped reaction source of truth.
func (s *ChatService) AttachReactions(ctx context.Context, accountID, chatID uuid.UUID, messages []*domain.Message) error {
	if err := s.repos.Message.HydrateMentions(ctx, accountID, chatID, messages); err != nil {
		return err
	}
	messageIDs := make([]string, 0, len(messages))
	seen := make(map[string]struct{}, len(messages))
	for _, message := range messages {
		if message == nil || message.AccountID != accountID || message.ChatID != chatID || strings.TrimSpace(message.MessageID) == "" {
			continue
		}
		if _, exists := seen[message.MessageID]; exists {
			continue
		}
		seen[message.MessageID] = struct{}{}
		messageIDs = append(messageIDs, message.MessageID)
	}
	reactions, err := s.repos.Reaction.GetByChatMessageIDs(ctx, accountID, chatID, messageIDs)
	if err != nil {
		return err
	}
	attachReactionsToMessages(accountID, chatID, messages, reactions)
	return nil
}

func attachReactionsToMessages(accountID, chatID uuid.UUID, messages []*domain.Message, reactions []*domain.MessageReaction) {
	reactionsByMessage := make(map[string][]*domain.MessageReaction)
	for _, reaction := range reactions {
		if reaction == nil || reaction.AccountID != accountID || reaction.ChatID != chatID {
			continue
		}
		reactionsByMessage[reaction.TargetMessageID] = append(reactionsByMessage[reaction.TargetMessageID], reaction)
	}
	for _, message := range messages {
		if message == nil || message.AccountID != accountID || message.ChatID != chatID {
			continue
		}
		message.Reactions = reactionsByMessage[message.MessageID]
	}
}

func (s *ChatService) GetPollData(ctx context.Context, messageID uuid.UUID) ([]*domain.PollOption, []*domain.PollVote, error) {
	options, err := s.repos.Poll.GetOptions(ctx, messageID)
	if err != nil {
		return nil, nil, err
	}
	votes, err := s.repos.Poll.GetVotes(ctx, messageID)
	if err != nil {
		return nil, nil, err
	}
	return options, votes, nil
}

func (s *ChatService) GetMessageByID(ctx context.Context, chatID uuid.UUID, messageID string) (*domain.Message, error) {
	return s.repos.Message.GetByMessageID(ctx, chatID, messageID)
}

func (s *ChatService) MarkAsRead(ctx context.Context, accountID, chatID uuid.UUID, throughMessageID string) (int, string, error) {
	return s.repos.Chat.MarkAsRead(ctx, accountID, chatID, throughMessageID)
}

func (s *ChatService) SendChatPresence(ctx context.Context, deviceID uuid.UUID, to string, composing bool, media string) error {
	if err := s.ensureWhatsAppWebOutbound(ctx, deviceID); err != nil {
		return err
	}
	return s.pool.SendChatPresence(ctx, deviceID, to, composing, media)
}

func (s *ChatService) SendReadReceipt(ctx context.Context, deviceID uuid.UUID, chatJID, senderJID string, messageIDs []string) error {
	if err := s.ensureWhatsAppWebOutbound(ctx, deviceID); err != nil {
		return err
	}
	return s.pool.SendReadReceipt(ctx, deviceID, chatJID, senderJID, messageIDs)
}

func (s *ChatService) IsOnWhatsApp(ctx context.Context, deviceID uuid.UUID, phones []string) ([]domain.WhatsAppCheckResult, error) {
	return s.pool.IsOnWhatsApp(ctx, deviceID, phones)
}

func (s *ChatService) RevokeMessage(ctx context.Context, deviceID uuid.UUID, chatJID, senderJID, messageID string, isFromMe bool) error {
	if err := s.ensureWhatsAppWebOutbound(ctx, deviceID); err != nil {
		return err
	}
	return s.pool.RevokeMessage(ctx, deviceID, chatJID, senderJID, messageID, isFromMe)
}

func (s *ChatService) EditMessage(ctx context.Context, deviceID uuid.UUID, chatJID, messageID, newBody string) error {
	if err := s.ensureWhatsAppWebOutbound(ctx, deviceID); err != nil {
		return err
	}
	return s.pool.EditMessage(ctx, deviceID, chatJID, messageID, newBody)
}

func (s *ChatService) Delete(ctx context.Context, accountID, chatID uuid.UUID) error {
	return s.repos.Chat.Delete(ctx, accountID, chatID)
}

func (s *ChatService) DeleteBatch(ctx context.Context, accountID uuid.UUID, ids []uuid.UUID) error {
	return s.repos.Chat.DeleteBatch(ctx, accountID, ids)
}

func (s *ChatService) DeleteAll(ctx context.Context, accountID uuid.UUID) error {
	return s.repos.Chat.DeleteAll(ctx, accountID)
}

func (s *ChatService) GetContacts(ctx context.Context, accountID uuid.UUID) ([]*domain.Contact, error) {
	return s.repos.Contact.GetByAccountID(ctx, accountID)
}

func (s *ChatService) GetRecentStickers(ctx context.Context, accountID uuid.UUID) ([]string, error) {
	return s.repos.Message.GetRecentStickers(ctx, accountID, 50)
}

func (s *ChatService) GetSavedStickers(ctx context.Context, accountID uuid.UUID) ([]string, error) {
	return s.repos.SavedSticker.GetAll(ctx, accountID)
}

func (s *ChatService) SaveSticker(ctx context.Context, accountID uuid.UUID, mediaURL string) error {
	return s.repos.SavedSticker.Save(ctx, accountID, mediaURL)
}

func (s *ChatService) DeleteSavedSticker(ctx context.Context, accountID uuid.UUID, mediaURL string) error {
	return s.repos.SavedSticker.Delete(ctx, accountID, mediaURL)
}

// ContactService handles contact operations
type ContactService struct {
	repos *repository.Repositories
	pool  *whatsapp.DevicePool
}

func (s *ContactService) GetByAccountID(ctx context.Context, accountID uuid.UUID) ([]*domain.Contact, error) {
	return s.repos.Contact.GetByAccountID(ctx, accountID)
}

func (s *ContactService) GetOrCreate(ctx context.Context, accountID uuid.UUID, deviceID *uuid.UUID, jid, phone, name, pushName string, isGroup bool) (*domain.Contact, error) {
	return s.repos.Contact.GetOrCreate(ctx, accountID, deviceID, jid, phone, name, pushName, isGroup)
}

func (s *ContactService) GetByAccountIDWithFilters(ctx context.Context, accountID uuid.UUID, filter domain.ContactFilter) ([]*domain.Contact, int, error) {
	return s.repos.Contact.GetByAccountIDWithFilters(ctx, accountID, filter)
}

func (s *ContactService) GetByID(ctx context.Context, contactID uuid.UUID) (*domain.Contact, error) {
	contact, err := s.repos.Contact.GetByID(ctx, contactID)
	if err != nil || contact == nil {
		return nil, err
	}

	// Load device names
	deviceNames, err := s.repos.ContactDeviceName.GetByContactID(ctx, contactID)
	if err == nil {
		contact.DeviceNames = deviceNames
	}

	return contact, nil
}

// GetByIDForAccount keeps tenant isolation in the repository query itself for
// request paths that already own an explicit account context.
func (s *ContactService) GetByIDForAccount(ctx context.Context, accountID, contactID uuid.UUID) (*domain.Contact, error) {
	contact, err := s.repos.Contact.GetByIDForAccount(ctx, accountID, contactID)
	return contact, err
}

func (s *ContactService) Update(ctx context.Context, contact *domain.Contact) error {
	return s.repos.Contact.Update(ctx, contact)
}

func (s *ContactService) SyncToParticipants(ctx context.Context, contact *domain.Contact) error {
	return s.repos.Contact.SyncToParticipants(ctx, contact)
}

func (s *ContactService) SyncToLead(ctx context.Context, contact *domain.Contact) error {
	return s.repos.Contact.SyncToLead(ctx, contact)
}

func (s *ContactService) Delete(ctx context.Context, accountID, id uuid.UUID) error {
	return s.repos.Contact.Delete(ctx, accountID, id)
}

func (s *ContactService) DeleteBatch(ctx context.Context, accountID uuid.UUID, ids []uuid.UUID) error {
	return s.repos.Contact.DeleteBatch(ctx, accountID, ids)
}

func (s *ContactService) DeleteAll(ctx context.Context, accountID uuid.UUID) error {
	return s.repos.Contact.DeleteAll(ctx, accountID)
}

func (s *ContactService) FindDuplicates(ctx context.Context, accountID uuid.UUID) ([][]*domain.Contact, error) {
	return s.repos.Contact.FindDuplicates(ctx, accountID)
}

func (s *ContactService) GetDuplicateLeadsCount(ctx context.Context, accountID uuid.UUID) (int, error) {
	return s.repos.Contact.GetContactsWithDuplicateLeads(ctx, accountID)
}

func (s *ContactService) FindDuplicateGroups(ctx context.Context, accountID uuid.UUID) ([]*domain.ContactDuplicateGroup, error) {
	return s.repos.Contact.FindDuplicateGroups(ctx, accountID)
}

func (s *ContactService) FindDuplicateGroupsForActor(ctx context.Context, accountID, actorID uuid.UUID, taskDataAllowed bool) ([]*domain.ContactDuplicateGroup, error) {
	return s.repos.Contact.FindDuplicateGroupsForActor(ctx, accountID, actorID, taskDataAllowed)
}

func (s *ContactService) PreviewMergeContacts(ctx context.Context, accountID, keepID uuid.UUID, mergeIDs []uuid.UUID) (*domain.ContactMergePreview, error) {
	return s.repos.Contact.PreviewMergeContacts(ctx, accountID, keepID, mergeIDs)
}

func (s *ContactService) PreviewMergeContactsForActor(ctx context.Context, accountID, actorID uuid.UUID, taskDataAllowed bool, keepID uuid.UUID, mergeIDs []uuid.UUID) (*domain.ContactMergePreview, error) {
	return s.repos.Contact.PreviewMergeContactsForActor(ctx, accountID, actorID, taskDataAllowed, keepID, mergeIDs)
}

func (s *ContactService) MergeContacts(ctx context.Context, accountID, keepID uuid.UUID, mergeIDs []uuid.UUID, mergedBy *uuid.UUID) (*domain.ContactMergeResult, error) {
	return s.repos.Contact.MergeContacts(ctx, accountID, keepID, mergeIDs, mergedBy)
}

func (s *ContactService) MergeContactsForActor(ctx context.Context, accountID, actorID uuid.UUID, taskDataAllowed bool, keepID uuid.UUID, mergeIDs []uuid.UUID, mergedBy *uuid.UUID) (*domain.ContactMergeResult, error) {
	return s.repos.Contact.MergeContactsForActor(ctx, accountID, actorID, taskDataAllowed, keepID, mergeIDs, mergedBy)
}

func (s *ContactService) ResetFromDevice(ctx context.Context, contactID uuid.UUID) error {
	contact, err := s.repos.Contact.GetByID(ctx, contactID)
	if err != nil || contact == nil {
		return fmt.Errorf("contact not found")
	}

	// Get latest device name
	deviceNames, err := s.repos.ContactDeviceName.GetByContactID(ctx, contactID)
	if err != nil || len(deviceNames) == 0 {
		return fmt.Errorf("no device names available to reset from")
	}

	// Use the first (most recent) device name
	latest := deviceNames[0]
	contact.CustomName = nil // Clear custom name
	if latest.Name != nil {
		contact.Name = latest.Name
	}
	if latest.PushName != nil {
		contact.PushName = latest.PushName
	}

	return s.repos.Contact.Update(ctx, contact)
}

func (s *ContactService) SyncDevice(ctx context.Context, accountID, deviceID uuid.UUID) error {
	return s.pool.SyncDeviceContacts(ctx, accountID, deviceID)
}

// LeadService handles lead operations
type LeadService struct {
	repos *repository.Repositories
}

func (s *LeadService) GetByAccountID(ctx context.Context, accountID uuid.UUID) ([]*domain.Lead, error) {
	return s.repos.Lead.GetByAccountID(ctx, accountID)
}

func (s *LeadService) GetByID(ctx context.Context, leadID uuid.UUID) (*domain.Lead, error) {
	return s.repos.Lead.GetByID(ctx, leadID)
}

func (s *LeadService) Create(ctx context.Context, lead *domain.Lead) error {
	return s.repos.Lead.Create(ctx, lead)
}

func (s *LeadService) Update(ctx context.Context, lead *domain.Lead) error {
	return s.repos.Lead.Update(ctx, lead)
}

func (s *LeadService) SyncToContact(ctx context.Context, lead *domain.Lead) error {
	return s.repos.Lead.SyncToContact(ctx, lead)
}

func (s *LeadService) UpdateStatus(ctx context.Context, leadID uuid.UUID, status string) error {
	return s.repos.Lead.UpdateStatus(ctx, leadID, status)
}

func (s *LeadService) UpdateStage(ctx context.Context, leadID uuid.UUID, stageID *uuid.UUID) error {
	return s.repos.Lead.UpdateStage(ctx, leadID, stageID)
}

func (s *LeadService) GetByJID(ctx context.Context, accountID uuid.UUID, jid string) (*domain.Lead, error) {
	return s.repos.Lead.GetByJID(ctx, accountID, jid)
}

func (s *LeadService) Delete(ctx context.Context, accountID, id uuid.UUID) error {
	return s.repos.Lead.Delete(ctx, accountID, id)
}

func (s *LeadService) DeleteBatch(ctx context.Context, accountID uuid.UUID, ids []uuid.UUID) error {
	return s.repos.Lead.DeleteBatch(ctx, accountID, ids)
}

func (s *LeadService) DeleteAll(ctx context.Context, accountID uuid.UUID) error {
	return s.repos.Lead.DeleteAll(ctx, accountID)
}

func (s *LeadService) ArchiveLead(ctx context.Context, id uuid.UUID, archive bool, reason string) error {
	// Archiving is visual organization only. Contact tags and event
	// participation are independent history and must never be changed here.
	return s.repos.Lead.ArchiveLead(ctx, id, archive, reason)
}

func (s *LeadService) ArchiveLeadsBatch(ctx context.Context, ids []uuid.UUID, archive bool, reason string) error {
	return s.repos.Lead.ArchiveLeadsBatch(ctx, ids, archive, reason)
}

func (s *LeadService) BlockLead(ctx context.Context, id uuid.UUID, block bool, reason string) error {
	return s.repos.Lead.BlockLead(ctx, id, block, reason)
}

func (s *LeadService) BlockLeadsBatch(ctx context.Context, ids []uuid.UUID, block bool, reason string) error {
	return s.repos.Lead.BlockLeadsBatch(ctx, ids, block, reason)
}

func (s *LeadService) GetArchivedBlockedCounts(ctx context.Context, accountID uuid.UUID) (int, int, int, error) {
	return s.repos.Lead.GetArchivedBlockedCounts(ctx, accountID)
}

// PipelineService handles pipeline operations
type PipelineService struct {
	repos *repository.Repositories
}

func (s *PipelineService) GetByAccountID(ctx context.Context, accountID uuid.UUID) ([]*domain.Pipeline, error) {
	return s.repos.Pipeline.GetByAccountID(ctx, accountID)
}

func (s *PipelineService) GetByID(ctx context.Context, id uuid.UUID) (*domain.Pipeline, error) {
	return s.repos.Pipeline.GetByID(ctx, id)
}

func (s *PipelineService) GetDefaultPipeline(ctx context.Context, accountID uuid.UUID) (*domain.Pipeline, error) {
	return s.repos.Pipeline.GetDefaultPipeline(ctx, accountID)
}

func (s *PipelineService) Create(ctx context.Context, pipeline *domain.Pipeline) error {
	return s.repos.Pipeline.Create(ctx, pipeline)
}

func (s *PipelineService) Update(ctx context.Context, pipeline *domain.Pipeline) error {
	return s.repos.Pipeline.Update(ctx, pipeline)
}

func (s *PipelineService) Delete(ctx context.Context, id uuid.UUID) error {
	return s.repos.Pipeline.Delete(ctx, id)
}

func (s *PipelineService) DeleteForAccount(ctx context.Context, id, accountID uuid.UUID) error {
	return s.repos.Pipeline.DeleteForAccount(ctx, id, accountID)
}

func (s *PipelineService) CreateStage(ctx context.Context, stage *domain.PipelineStage) error {
	return s.repos.Pipeline.CreateStage(ctx, stage)
}

func (s *PipelineService) UpdateStage(ctx context.Context, stage *domain.PipelineStage) error {
	return s.repos.Pipeline.UpdateStage(ctx, stage)
}

func (s *PipelineService) DeleteStage(ctx context.Context, id uuid.UUID) error {
	return s.repos.Pipeline.DeleteStage(ctx, id)
}

func (s *PipelineService) ReorderStages(ctx context.Context, pipelineID uuid.UUID, stageIDs []uuid.UUID) error {
	return s.repos.Pipeline.ReorderStages(ctx, pipelineID, stageIDs)
}

// TagService handles tag operations
type TagService struct {
	repos *repository.Repositories
}

func (s *TagService) GetByAccountID(ctx context.Context, accountID uuid.UUID) ([]*domain.Tag, error) {
	return s.repos.Tag.GetByAccountID(ctx, accountID)
}

func (s *TagService) ListPaginated(ctx context.Context, accountID uuid.UUID, search string, limit, offset int) ([]*domain.Tag, int, error) {
	return s.repos.Tag.ListPaginated(ctx, accountID, search, limit, offset)
}

func (s *TagService) Create(ctx context.Context, tag *domain.Tag) error {
	return s.repos.Tag.Create(ctx, tag)
}

func (s *TagService) Update(ctx context.Context, tag *domain.Tag) error {
	return s.repos.Tag.Update(ctx, tag)
}

func (s *TagService) Delete(ctx context.Context, id uuid.UUID) error {
	return s.repos.Tag.Delete(ctx, id)
}

func (s *TagService) DeleteAll(ctx context.Context, accountID uuid.UUID) error {
	return s.repos.Tag.DeleteAll(ctx, accountID)
}

func (s *TagService) Assign(ctx context.Context, entityType string, entityID, tagID uuid.UUID) error {
	switch entityType {
	case "contact":
		return s.repos.Tag.AssignToContact(ctx, entityID, tagID)
	case "lead":
		return s.repos.Tag.AssignToLead(ctx, entityID, tagID)
	case "chat":
		return s.repos.Tag.AssignToChat(ctx, entityID, tagID)
	case "participant":
		return s.repos.Tag.AssignToParticipant(ctx, entityID, tagID)
	default:
		return fmt.Errorf("invalid entity type: %s", entityType)
	}
}

func (s *TagService) Remove(ctx context.Context, entityType string, entityID, tagID uuid.UUID) error {
	switch entityType {
	case "contact":
		return s.repos.Tag.RemoveFromContact(ctx, entityID, tagID)
	case "lead":
		return s.repos.Tag.RemoveFromLead(ctx, entityID, tagID)
	case "chat":
		return s.repos.Tag.RemoveFromChat(ctx, entityID, tagID)
	case "participant":
		return s.repos.Tag.RemoveFromParticipant(ctx, entityID, tagID)
	default:
		return fmt.Errorf("invalid entity type: %s", entityType)
	}
}

func (s *TagService) GetByEntity(ctx context.Context, entityType string, entityID uuid.UUID) ([]*domain.Tag, error) {
	switch entityType {
	case "contact":
		return s.repos.Tag.GetByContact(ctx, entityID)
	case "lead":
		return s.repos.Tag.GetByLead(ctx, entityID)
	case "chat":
		return s.repos.Tag.GetByChat(ctx, entityID)
	case "participant":
		return s.repos.Tag.GetByParticipant(ctx, entityID)
	default:
		return nil, fmt.Errorf("invalid entity type: %s", entityType)
	}
}

// CampaignService handles campaign operations
type CampaignService struct {
	repos      *repository.Repositories
	pool       *whatsapp.DevicePool
	hub        *ws.Hub
	mediaCache sync.Map // map[string]*whatsapp.PreUploadedMedia — keyed by mediaURL
}

func (s *CampaignService) validateRecipientPrivacy(ctx context.Context, campaign *domain.Campaign, rec *domain.CampaignRecipient) (*domain.Contact, error) {
	if strings.HasSuffix(strings.ToLower(strings.TrimSpace(rec.JID)), "@g.us") {
		return nil, fmt.Errorf("destinatario omitido: los grupos no son destinatarios de campañas")
	}
	if rec.ContactID == nil {
		return nil, fmt.Errorf("destinatario omitido: no está vinculado a un contacto vigente")
	}
	contact, err := s.repos.Contact.GetByID(ctx, *rec.ContactID)
	if err != nil || contact == nil || contact.AccountID != campaign.AccountID {
		return nil, fmt.Errorf("destinatario omitido: el contacto ya no existe en esta cuenta")
	}
	if contact.IsGroup {
		return nil, fmt.Errorf("destinatario omitido: los grupos no son destinatarios de campañas")
	}
	blocked, err := s.repos.Contact.IsOutboundSuppressed(ctx, campaign.AccountID, []string{rec.JID, stringValue(rec.Phone), contact.JID, stringValue(contact.Phone)})
	if err != nil {
		return nil, fmt.Errorf("destinatario omitido: no se pudo validar su preferencia de contacto: %w", err)
	}
	if contact.DoNotContact || blocked {
		return nil, fmt.Errorf("destinatario omitido: contacto marcado como no contactar")
	}
	if campaign.EventID != nil {
		var active bool
		if err := s.repos.DB().QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM event_participants ep JOIN events e ON e.id=ep.event_id WHERE ep.event_id=$1 AND ep.contact_id=$2 AND ep.membership_state='active' AND e.account_id=$3)`, *campaign.EventID, contact.ID, campaign.AccountID).Scan(&active); err != nil {
			return nil, fmt.Errorf("destinatario omitido: no se pudo validar la membresía del evento: %w", err)
		}
		if !active {
			return nil, fmt.Errorf("destinatario omitido: ya no pertenece al evento")
		}
	}
	return contact, nil
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (s *CampaignService) Create(ctx context.Context, campaign *domain.Campaign) error {
	return s.repos.Campaign.Create(ctx, campaign)
}

func (s *CampaignService) GetByAccountID(ctx context.Context, accountID uuid.UUID) ([]*domain.Campaign, error) {
	return s.repos.Campaign.GetByAccountID(ctx, accountID)
}

func (s *CampaignService) GetByID(ctx context.Context, id uuid.UUID) (*domain.Campaign, error) {
	return s.repos.Campaign.GetByID(ctx, id)
}

func (s *CampaignService) Update(ctx context.Context, campaign *domain.Campaign) error {
	return s.repos.Campaign.Update(ctx, campaign)
}

func (s *CampaignService) Delete(ctx context.Context, id uuid.UUID) error {
	return s.repos.Campaign.Delete(ctx, id)
}

func (s *CampaignService) AddRecipients(ctx context.Context, recipients []*domain.CampaignRecipient) error {
	return s.repos.Campaign.AddRecipients(ctx, recipients)
}

func (s *CampaignService) GetRecipients(ctx context.Context, campaignID uuid.UUID) ([]*domain.CampaignRecipient, error) {
	return s.repos.Campaign.GetRecipients(ctx, campaignID)
}

func (s *CampaignService) DeleteRecipient(ctx context.Context, campaignID, recipientID uuid.UUID) error {
	campaign, err := s.repos.Campaign.GetByID(ctx, campaignID)
	if err != nil {
		return fmt.Errorf("campaign not found")
	}
	if campaign.Status != domain.CampaignStatusDraft && campaign.Status != domain.CampaignStatusScheduled {
		return fmt.Errorf("can only remove recipients from draft or scheduled campaigns")
	}
	return s.repos.Campaign.DeleteRecipient(ctx, campaignID, recipientID)
}

func (s *CampaignService) UpdateRecipientData(ctx context.Context, campaignID, recipientID uuid.UUID, name *string, phone *string, metadata map[string]interface{}) (*domain.CampaignRecipient, error) {
	campaign, err := s.repos.Campaign.GetByID(ctx, campaignID)
	if err != nil {
		return nil, fmt.Errorf("campaign not found")
	}
	if campaign.Status != domain.CampaignStatusDraft && campaign.Status != domain.CampaignStatusScheduled {
		return nil, fmt.Errorf("can only edit recipients in draft or scheduled campaigns")
	}
	return s.repos.Campaign.UpdateRecipientData(ctx, campaignID, recipientID, name, phone, metadata)
}

func (s *CampaignService) Start(ctx context.Context, campaignID uuid.UUID, startedBy *uuid.UUID) error {
	campaign, err := s.repos.Campaign.GetByID(ctx, campaignID)
	if err != nil {
		return err
	}
	if campaign.Status != domain.CampaignStatusDraft && campaign.Status != domain.CampaignStatusPaused && campaign.Status != domain.CampaignStatusScheduled {
		return fmt.Errorf("campaign cannot be started from status: %s", campaign.Status)
	}
	now := time.Now()
	campaign.Status = domain.CampaignStatusRunning
	campaign.StartedAt = &now
	campaign.StartedBy = startedBy
	return s.repos.Campaign.Update(ctx, campaign)
}

func (s *CampaignService) Pause(ctx context.Context, campaignID uuid.UUID) error {
	campaign, err := s.repos.Campaign.GetByID(ctx, campaignID)
	if err != nil {
		return err
	}
	if campaign.Status != domain.CampaignStatusRunning {
		return fmt.Errorf("campaign is not running")
	}
	campaign.Status = domain.CampaignStatusPaused
	return s.repos.Campaign.Update(ctx, campaign)
}

func (s *CampaignService) Cancel(ctx context.Context, campaignID uuid.UUID) error {
	campaign, err := s.repos.Campaign.GetByID(ctx, campaignID)
	if err != nil {
		return err
	}
	switch campaign.Status {
	case domain.CampaignStatusDraft, domain.CampaignStatusScheduled, domain.CampaignStatusRunning, domain.CampaignStatusPaused:
		campaign.Status = domain.CampaignStatusCancelled
		now := time.Now()
		campaign.CompletedAt = &now
		return s.repos.Campaign.Update(ctx, campaign)
	default:
		return fmt.Errorf("campaign cannot be cancelled in status: %s", campaign.Status)
	}
}

func (s *CampaignService) GetRunningCampaigns(ctx context.Context) ([]*domain.Campaign, error) {
	return s.repos.Campaign.GetRunningCampaigns(ctx)
}

func (s *CampaignService) RetryRecipient(ctx context.Context, campaignID uuid.UUID, recipientID uuid.UUID) error {
	campaign, err := s.repos.Campaign.GetByID(ctx, campaignID)
	if err != nil {
		return fmt.Errorf("campaign not found: %w", err)
	}

	rec, err := s.repos.Campaign.GetRecipientByID(ctx, recipientID)
	if err != nil {
		return fmt.Errorf("recipient not found: %w", err)
	}
	if rec.CampaignID != campaignID {
		return fmt.Errorf("recipient does not belong to this campaign")
	}
	if rec.Status != "failed" {
		return fmt.Errorf("recipient status is '%s', only 'failed' can be retried", rec.Status)
	}

	// A campaign recipient is always a live Contact. Historical snapshots are
	// useful for audit, never as permission to contact someone.
	contact, privacyErr := s.validateRecipientPrivacy(ctx, campaign, rec)
	if privacyErr != nil {
		errMsg := privacyErr.Error()
		_ = s.repos.Campaign.UpdateRecipientStatus(ctx, rec.ID, "skipped", &errMsg, nil)
		return privacyErr
	}
	var lead *domain.Lead
	if rec.JID != "" {
		lead, _ = s.repos.Lead.GetByJID(ctx, campaign.AccountID, rec.JID)
	}

	msg := personalizeText(campaign.MessageTemplate, rec, contact, lead)

	var sendErr error
	attachments, _ := s.repos.CampaignAttachment.GetByCampaignID(ctx, campaignID)

	if len(attachments) > 0 {
		if msg != "" {
			if len(attachments) == 1 && attachments[0].Caption == "" {
				_, sendErr = s.pool.SendMediaMessage(ctx, campaign.DeviceID, rec.JID, msg, attachments[0].MediaURL, attachments[0].MediaType)
			} else {
				_, sendErr = s.pool.SendMessage(ctx, campaign.DeviceID, rec.JID, msg)
				if sendErr == nil {
					for _, att := range attachments {
						time.Sleep(1500 * time.Millisecond)
						caption := personalizeText(att.Caption, rec, contact, lead)
						_, err := s.pool.SendMediaMessage(ctx, campaign.DeviceID, rec.JID, caption, att.MediaURL, att.MediaType)
						if err != nil {
							sendErr = err
							break
						}
					}
				}
			}
		} else {
			for i, att := range attachments {
				if i > 0 {
					time.Sleep(1500 * time.Millisecond)
				}
				caption := personalizeText(att.Caption, rec, contact, lead)
				_, err := s.pool.SendMediaMessage(ctx, campaign.DeviceID, rec.JID, caption, att.MediaURL, att.MediaType)
				if err != nil {
					sendErr = err
					break
				}
			}
		}
	} else if campaign.MediaURL != nil && *campaign.MediaURL != "" && campaign.MediaType != nil {
		_, sendErr = s.pool.SendMediaMessage(ctx, campaign.DeviceID, rec.JID, msg, *campaign.MediaURL, *campaign.MediaType)
	} else {
		_, sendErr = s.pool.SendMessage(ctx, campaign.DeviceID, rec.JID, msg)
	}

	if sendErr != nil {
		errMsg := sendErr.Error()
		if errors.Is(sendErr, whatsapp.ErrOutboundSuppressed) {
			s.repos.Campaign.UpdateRecipientStatus(ctx, rec.ID, "skipped", &errMsg, nil)
			return sendErr
		}
		s.repos.Campaign.UpdateRecipientStatus(ctx, rec.ID, "failed", &errMsg, nil)
		return fmt.Errorf("envío fallido: %s", errMsg)
	}

	// Mark as sent and update counters
	s.repos.Campaign.UpdateRecipientStatus(ctx, rec.ID, "sent", nil, nil)
	s.repos.Campaign.IncrementSentCount(ctx, campaignID)
	// Decrement failed count
	s.repos.Campaign.DecrementFailedCount(ctx, campaignID)

	return nil
}

func (s *CampaignService) Duplicate(ctx context.Context, campaignID uuid.UUID, newMessage *string) (*domain.Campaign, error) {
	original, err := s.repos.Campaign.GetByID(ctx, campaignID)
	if err != nil {
		return nil, fmt.Errorf("campaign not found: %w", err)
	}

	newCampaign := &domain.Campaign{
		AccountID:       original.AccountID,
		DeviceID:        original.DeviceID,
		Name:            original.Name + " (copia)",
		MessageTemplate: original.MessageTemplate,
		MediaURL:        original.MediaURL,
		MediaType:       original.MediaType,
		Settings:        original.Settings,
		EventID:         original.EventID,
		Source:          original.Source,
	}
	if newMessage != nil && *newMessage != "" {
		newCampaign.MessageTemplate = *newMessage
	}

	if err := s.repos.Campaign.Create(ctx, newCampaign); err != nil {
		return nil, err
	}

	// Copy recipients with pending status
	origRecipients, err := s.repos.Campaign.GetRecipients(ctx, campaignID)
	if err != nil {
		return newCampaign, nil // campaign created but recipients failed to copy
	}

	var newRecipients []*domain.CampaignRecipient
	for _, r := range origRecipients {
		newRecipients = append(newRecipients, &domain.CampaignRecipient{
			CampaignID: newCampaign.ID,
			ContactID:  r.ContactID,
			JID:        r.JID,
			Name:       r.Name,
			Phone:      r.Phone,
			Status:     "pending",
			Metadata:   r.Metadata,
		})
	}
	if len(newRecipients) > 0 {
		s.repos.Campaign.AddRecipients(ctx, newRecipients)
	}

	// Copy attachments
	origAttachments, _ := s.repos.CampaignAttachment.GetByCampaignID(ctx, campaignID)
	if len(origAttachments) > 0 {
		var newAttachments []*domain.CampaignAttachment
		for _, a := range origAttachments {
			newAttachments = append(newAttachments, &domain.CampaignAttachment{
				MediaURL:  a.MediaURL,
				MediaType: a.MediaType,
				Caption:   a.Caption,
				FileName:  a.FileName,
				FileSize:  a.FileSize,
				Position:  a.Position,
			})
		}
		s.repos.CampaignAttachment.CreateBatch(ctx, newCampaign.ID, newAttachments)
	}

	// Re-fetch to get updated total_recipients
	newCampaign, _ = s.repos.Campaign.GetByID(ctx, newCampaign.ID)
	return newCampaign, nil
}

func personalizeText(text string, rec *domain.CampaignRecipient, contact *domain.Contact, lead *domain.Lead) string {
	if text == "" {
		return text
	}
	if rec.Name != nil && *rec.Name != "" {
		text = strings.Replace(text, "{{nombre}}", *rec.Name, -1)
		text = strings.Replace(text, "{{name}}", *rec.Name, -1)
	}
	if rec.Phone != nil {
		text = strings.Replace(text, "{{telefono}}", *rec.Phone, -1)
		text = strings.Replace(text, "{{phone}}", *rec.Phone, -1)
		text = strings.Replace(text, "{{celular}}", *rec.Phone, -1)
	}

	// Resolve nombre_corto: check recipient metadata first (event participant override),
	// then contact, then lead
	shortName := ""
	if rec.Metadata != nil {
		if v, ok := rec.Metadata["nombre_corto"]; ok {
			if s, ok := v.(string); ok && s != "" {
				shortName = s
			}
		}
	}
	if shortName == "" && contact != nil && contact.ShortName != nil && *contact.ShortName != "" {
		shortName = *contact.ShortName
	}
	if shortName == "" && lead != nil && lead.ShortName != nil && *lead.ShortName != "" {
		shortName = *lead.ShortName
	}
	if shortName != "" {
		text = strings.Replace(text, "{{nombre_corto}}", shortName, -1)
	}

	// Resolve nombre_completo: try contact first, then lead
	fullName := ""
	if contact != nil {
		if contact.CustomName != nil && *contact.CustomName != "" {
			fullName = *contact.CustomName
		} else {
			parts := []string{}
			if contact.Name != nil && *contact.Name != "" {
				parts = append(parts, *contact.Name)
			}
			if contact.LastName != nil && *contact.LastName != "" {
				parts = append(parts, *contact.LastName)
			}
			if len(parts) > 0 {
				fullName = strings.Join(parts, " ")
			}
		}
	}
	if fullName == "" && lead != nil {
		parts := []string{}
		if lead.Name != nil && *lead.Name != "" {
			parts = append(parts, *lead.Name)
		}
		if lead.LastName != nil && *lead.LastName != "" {
			parts = append(parts, *lead.LastName)
		}
		if len(parts) > 0 {
			fullName = strings.Join(parts, " ")
		}
	}
	if fullName != "" {
		text = strings.Replace(text, "{{nombre_completo}}", fullName, -1)
	}

	// Resolve custom metadata variables (e.g. {{empresa}}, {{ciudad}})
	if rec.Metadata != nil {
		for key, val := range rec.Metadata {
			if str, ok := val.(string); ok && str != "" {
				text = strings.Replace(text, "{{"+key+"}}", str, -1)
			}
		}
	}

	// Clean up any remaining unresolved placeholders (e.g. {{nombre_corto}} when no data exists)
	re := regexp.MustCompile(`\{\{[a-zA-Z0-9_]+\}\}`)
	text = re.ReplaceAllString(text, "")

	return text
}

// getOrUploadMedia returns cached pre-uploaded media or uploads it once.
func (s *CampaignService) getOrUploadMedia(ctx context.Context, deviceID uuid.UUID, mediaURL, mediaType string) (*whatsapp.PreUploadedMedia, error) {
	if val, ok := s.mediaCache.Load(mediaURL); ok {
		return val.(*whatsapp.PreUploadedMedia), nil
	}
	media, err := s.pool.UploadMedia(ctx, deviceID, mediaURL, mediaType)
	if err != nil {
		return nil, err
	}
	s.mediaCache.Store(mediaURL, media)
	log.Printf("[Campaign] Cached media upload: %s (%s)", mediaURL, mediaType)
	return media, nil
}

// sendWithRetry wraps a send function with retry logic for WhatsApp error 475 (anti-spam).
// Retries up to 3 times with exponential backoff: 10s, 20s, 40s.
func sendWithRetry(campaignID uuid.UUID, recipientJID string, sendFunc func() error) error {
	var err error
	for attempt := 0; attempt < 4; attempt++ { // 1 initial + 3 retries
		err = sendFunc()
		if err == nil {
			return nil
		}
		// Only retry on error 475 (WhatsApp anti-spam rate limit)
		if !strings.Contains(err.Error(), "475") {
			return err
		}
		if attempt < 3 {
			backoff := time.Duration(10*(1<<attempt)) * time.Second // 10s, 20s, 40s
			log.Printf("[Campaign %s] Error 475 for %s, retrying in %v (attempt %d/3)", campaignID, recipientJID, backoff, attempt+1)
			time.Sleep(backoff)
		}
	}
	return err
}

func (s *CampaignService) ProcessNextRecipient(ctx context.Context, campaignID uuid.UUID, waitTimeMs *int) (bool, error) {
	campaign, err := s.repos.Campaign.GetByID(ctx, campaignID)
	if err != nil {
		return false, err
	}
	if campaign.Status != domain.CampaignStatusRunning {
		return false, nil
	}

	rec, err := s.repos.Campaign.GetNextPendingRecipient(ctx, campaignID)
	if err != nil {
		// No more recipients
		now := time.Now()
		campaign.Status = domain.CampaignStatusCompleted
		campaign.CompletedAt = &now
		s.repos.Campaign.Update(ctx, campaign)
		return false, nil
	}

	// Verify WhatsApp number before sending
	if rec.JID != "" && s.pool != nil {
		// Extract phone from JID (format: 51999999999@s.whatsapp.net)
		phone := strings.Split(rec.JID, "@")[0]
		results, verifyErr := s.pool.IsOnWhatsApp(ctx, campaign.DeviceID, []string{"+" + phone})
		if verifyErr != nil {
			log.Printf("[Campaign %s] WA verify error for %s: %v (proceeding with send)", campaignID, rec.JID, verifyErr)
		} else if len(results) > 0 && !results[0].IsOnWhatsApp {
			errMsg := "Número no disponible en WhatsApp"
			log.Printf("[Campaign %s] SKIPPED %s: %s", campaignID, rec.JID, errMsg)
			s.repos.Campaign.UpdateRecipientStatus(ctx, rec.ID, "failed", &errMsg, waitTimeMs)
			s.repos.Campaign.IncrementFailedCount(ctx, campaignID)
			return true, nil
		}
	}

	// Revalidate the live Contact immediately before every delivery. Deletion,
	// DNC changes and historical orphan snapshots therefore fail closed.
	contact, privacyErr := s.validateRecipientPrivacy(ctx, campaign, rec)
	if privacyErr != nil {
		errMsg := privacyErr.Error()
		log.Printf("[Campaign %s] SKIPPED %s: %s", campaignID, rec.JID, errMsg)
		s.repos.Campaign.UpdateRecipientStatus(ctx, rec.ID, "skipped", &errMsg, waitTimeMs)
		return true, nil
	}

	// Also look up lead for additional data (nombre_corto, nombre_completo fallback)
	var lead *domain.Lead
	if rec.JID != "" {
		lead, _ = s.repos.Lead.GetByJID(ctx, campaign.AccountID, rec.JID)
	}

	// Personalize message
	msg := personalizeText(campaign.MessageTemplate, rec, contact, lead)

	// Send message with retry on error 475 and pre-uploaded media cache
	var sendErr error

	// Load attachments for this campaign
	attachments, _ := s.repos.CampaignAttachment.GetByCampaignID(ctx, campaignID)

	if len(attachments) > 0 {
		if msg != "" {
			if len(attachments) == 1 && attachments[0].Caption == "" {
				// Single attachment with text as caption — use pre-uploaded media
				media, uploadErr := s.getOrUploadMedia(ctx, campaign.DeviceID, attachments[0].MediaURL, attachments[0].MediaType)
				if uploadErr != nil {
					sendErr = uploadErr
				} else {
					sendErr = sendWithRetry(campaignID, rec.JID, func() error {
						_, err := s.pool.SendPreUploadedMediaMessage(ctx, campaign.DeviceID, rec.JID, msg, media)
						return err
					})
				}
			} else {
				// Text + multiple attachments: send text first, then each attachment
				sendErr = sendWithRetry(campaignID, rec.JID, func() error {
					_, err := s.pool.SendMessage(ctx, campaign.DeviceID, rec.JID, msg)
					return err
				})
				if sendErr == nil {
					for _, att := range attachments {
						time.Sleep(1500 * time.Millisecond)
						caption := personalizeText(att.Caption, rec, contact, lead)
						media, uploadErr := s.getOrUploadMedia(ctx, campaign.DeviceID, att.MediaURL, att.MediaType)
						if uploadErr != nil {
							sendErr = uploadErr
							break
						}
						sendErr = sendWithRetry(campaignID, rec.JID, func() error {
							_, err := s.pool.SendPreUploadedMediaMessage(ctx, campaign.DeviceID, rec.JID, caption, media)
							return err
						})
						if sendErr != nil {
							break
						}
					}
				}
			}
		} else {
			// No text, only attachments
			for i, att := range attachments {
				if i > 0 {
					time.Sleep(1500 * time.Millisecond)
				}
				caption := personalizeText(att.Caption, rec, contact, lead)
				media, uploadErr := s.getOrUploadMedia(ctx, campaign.DeviceID, att.MediaURL, att.MediaType)
				if uploadErr != nil {
					sendErr = uploadErr
					break
				}
				sendErr = sendWithRetry(campaignID, rec.JID, func() error {
					_, err := s.pool.SendPreUploadedMediaMessage(ctx, campaign.DeviceID, rec.JID, caption, media)
					return err
				})
				if sendErr != nil {
					break
				}
			}
		}
	} else if campaign.MediaURL != nil && *campaign.MediaURL != "" && campaign.MediaType != nil {
		// Legacy media field — also use cached upload
		media, uploadErr := s.getOrUploadMedia(ctx, campaign.DeviceID, *campaign.MediaURL, *campaign.MediaType)
		if uploadErr != nil {
			sendErr = uploadErr
		} else {
			sendErr = sendWithRetry(campaignID, rec.JID, func() error {
				_, err := s.pool.SendPreUploadedMediaMessage(ctx, campaign.DeviceID, rec.JID, msg, media)
				return err
			})
		}
	} else {
		// Text-only message
		sendErr = sendWithRetry(campaignID, rec.JID, func() error {
			_, err := s.pool.SendMessage(ctx, campaign.DeviceID, rec.JID, msg)
			return err
		})
	}

	if sendErr != nil {
		errMsg := sendErr.Error()
		if errors.Is(sendErr, whatsapp.ErrOutboundSuppressed) {
			log.Printf("[Campaign %s] SKIPPED %s: %s", campaignID, rec.JID, errMsg)
			s.repos.Campaign.UpdateRecipientStatus(ctx, rec.ID, "skipped", &errMsg, waitTimeMs)
			return true, nil
		}
		log.Printf("[Campaign %s] FAILED %s: %s", campaignID, rec.JID, errMsg)
		s.repos.Campaign.UpdateRecipientStatus(ctx, rec.ID, "failed", &errMsg, waitTimeMs)
		s.repos.Campaign.IncrementFailedCount(ctx, campaignID)
	} else {
		log.Printf("[Campaign %s] SENT to %s", campaignID, rec.JID)
		s.repos.Campaign.UpdateRecipientStatus(ctx, rec.ID, "sent", nil, waitTimeMs)
		s.repos.Campaign.IncrementSentCount(ctx, campaignID)
	}

	return true, sendErr
}

// EventService handles event operations
type EventService struct {
	repos *repository.Repositories
	hub   *ws.Hub
}

func (s *EventService) Create(ctx context.Context, event *domain.Event) error {
	return s.repos.Event.Create(ctx, event)
}

func (s *EventService) DuplicateWithStageConfig(ctx context.Context, sourceID, accountID uuid.UUID, createdBy *uuid.UUID) (*domain.Event, error) {
	return s.repos.Event.DuplicateWithStageConfig(ctx, sourceID, accountID, createdBy)
}

func (s *EventService) GetByAccountID(ctx context.Context, accountID uuid.UUID, filter domain.EventFilter) ([]*domain.Event, int, error) {
	return s.repos.Event.GetByAccountID(ctx, accountID, filter)
}

func (s *EventService) GetByID(ctx context.Context, id uuid.UUID) (*domain.Event, error) {
	return s.repos.Event.GetByID(ctx, id)
}

func (s *EventService) Update(ctx context.Context, event *domain.Event) error {
	return s.repos.Event.Update(ctx, event)
}

func (s *EventService) UpdateWithExpectedStatus(ctx context.Context, event *domain.Event, expectedStatus string) (bool, error) {
	return s.repos.Event.UpdateWithExpectedStatus(ctx, event, expectedStatus)
}

func (s *EventService) ActivateAndReconcile(ctx context.Context, event *domain.Event, actor *uuid.UUID) (repository.EventMembershipImpact, error) {
	return s.repos.Event.ActivateEventAndReconcile(ctx, event, actor)
}

func (s *EventService) Delete(ctx context.Context, id uuid.UUID) error {
	return s.repos.Event.Delete(ctx, id)
}

func (s *EventService) GetByContactID(ctx context.Context, accountID, contactID uuid.UUID) ([]*domain.Event, error) {
	return s.repos.Event.GetByContactID(ctx, accountID, contactID)
}

func (s *EventService) GetParticipants(ctx context.Context, eventID uuid.UUID, search, status string, tagIDs []uuid.UUID, hasPhone *bool) ([]*domain.EventParticipant, error) {
	return s.repos.Participant.GetByEventID(ctx, eventID, search, status, tagIDs, hasPhone)
}

func (s *EventService) AddParticipant(ctx context.Context, p *domain.EventParticipant) error {
	return s.repos.Participant.Add(ctx, p)
}

func (s *EventService) GetParticipantCandidates(ctx context.Context, accountID, eventID uuid.UUID, filter repository.EventParticipantCandidateFilter) (repository.EventParticipantCandidatePage, error) {
	return s.repos.Event.ListParticipantCandidates(ctx, accountID, eventID, filter)
}

func (s *EventService) AddParticipantsStrict(ctx context.Context, accountID, eventID uuid.UUID, participants []*domain.EventParticipant, actor *uuid.UUID) (repository.EventParticipantAddSummary, error) {
	return s.repos.Participant.AddStrict(ctx, accountID, eventID, participants, actor)
}

func (s *EventService) ValidateParticipantMembership(ctx context.Context, accountID, eventID, contactID uuid.UUID) error {
	hasRules, matches, err := s.repos.Event.ContactMatchesEventRule(ctx, eventID, accountID, contactID)
	if err != nil {
		return err
	}
	if hasRules && !matches {
		return fmt.Errorf("EVENT_RULE_NOT_MATCHED")
	}
	return nil
}

func (s *EventService) BulkAddParticipants(ctx context.Context, eventID uuid.UUID, participants []*domain.EventParticipant) error {
	return s.repos.Participant.BulkAdd(ctx, eventID, participants)
}

func (s *EventService) GetParticipant(ctx context.Context, id uuid.UUID) (*domain.EventParticipant, error) {
	return s.repos.Participant.GetByID(ctx, id)
}

func (s *EventService) GetParticipantForEvent(ctx context.Context, accountID, eventID, participantID uuid.UUID) (*domain.EventParticipant, error) {
	participant, err := s.repos.Participant.GetForEvent(ctx, accountID, eventID, participantID)
	if err != nil || participant == nil {
		return participant, err
	}
	if err := s.repos.Participant.EnrichRelatedLeads(ctx, accountID, []*domain.EventParticipant{participant}); err != nil {
		return nil, err
	}
	return participant, nil
}

func (s *EventService) UpdateParticipant(ctx context.Context, accountID uuid.UUID, p *domain.EventParticipant) error {
	return s.repos.Participant.Update(ctx, accountID, p)
}

func (s *EventService) SyncParticipantToContact(ctx context.Context, p *domain.EventParticipant) error {
	return s.repos.Participant.SyncToContact(ctx, p)
}

func (s *EventService) UpdateParticipantStatus(ctx context.Context, accountID, eventID, id uuid.UUID, status string) (int64, error) {
	return s.repos.Participant.UpdateStatus(ctx, accountID, eventID, id, status)
}

func (s *EventService) BulkUpdateParticipantStatus(ctx context.Context, accountID, eventID uuid.UUID, ids []uuid.UUID, status string) (int64, error) {
	return s.repos.Participant.BulkUpdateStatus(ctx, accountID, eventID, ids, status)
}

func (s *EventService) DeleteParticipant(ctx context.Context, id uuid.UUID) error {
	return s.repos.Participant.Delete(ctx, id)
}

func (s *EventService) GetUpcomingActions(ctx context.Context, accountID uuid.UUID, limit int) ([]*domain.EventParticipant, error) {
	return s.repos.Participant.GetUpcomingActions(ctx, accountID, limit)
}

func (s *EventService) GetFolders(ctx context.Context, accountID uuid.UUID) ([]*domain.EventFolder, error) {
	return s.repos.EventFolder.GetByAccountID(ctx, accountID)
}

func (s *EventService) GetFolderByID(ctx context.Context, id uuid.UUID) (*domain.EventFolder, error) {
	return s.repos.EventFolder.GetByID(ctx, id)
}

func (s *EventService) CreateFolder(ctx context.Context, folder *domain.EventFolder) error {
	return s.repos.EventFolder.Create(ctx, folder)
}

func (s *EventService) UpdateFolder(ctx context.Context, folder *domain.EventFolder) error {
	return s.repos.EventFolder.Update(ctx, folder)
}

func (s *EventService) DeleteFolder(ctx context.Context, id uuid.UUID) error {
	return s.repos.EventFolder.Delete(ctx, id)
}

func (s *EventService) MoveEventToFolder(ctx context.Context, eventID uuid.UUID, folderID *uuid.UUID) error {
	return s.repos.EventFolder.MoveEvent(ctx, eventID, folderID)
}

// Pipeline methods
func (s *EventService) GetPipelines(ctx context.Context, accountID uuid.UUID) ([]*domain.EventPipeline, error) {
	return s.repos.EventPipeline.GetByAccountID(ctx, accountID)
}

func (s *EventService) GetPipeline(ctx context.Context, id uuid.UUID) (*domain.EventPipeline, error) {
	return s.repos.EventPipeline.GetByID(ctx, id)
}

func (s *EventService) GetDefaultPipeline(ctx context.Context, accountID uuid.UUID) (*domain.EventPipeline, error) {
	return s.repos.EventPipeline.GetDefaultByAccountID(ctx, accountID)
}

func (s *EventService) CreatePipeline(ctx context.Context, p *domain.EventPipeline) error {
	return s.repos.EventPipeline.Create(ctx, p)
}

func (s *EventService) UpdatePipeline(ctx context.Context, p *domain.EventPipeline) error {
	return s.repos.EventPipeline.Update(ctx, p)
}

func (s *EventService) DeletePipeline(ctx context.Context, id uuid.UUID) error {
	return s.repos.EventPipeline.Delete(ctx, id)
}

func (s *EventService) EnsureDedicatedPipelineForEvent(ctx context.Context, eventID, accountID, pipelineID uuid.UUID, eventName string) (uuid.UUID, map[uuid.UUID]uuid.UUID, error) {
	return s.repos.EventPipeline.EnsureDedicatedForEvent(ctx, eventID, accountID, pipelineID, eventName)
}

func (s *EventService) CreatePipelineStage(ctx context.Context, stage *domain.EventPipelineStage) error {
	return s.repos.EventPipeline.CreateStage(ctx, stage)
}

func (s *EventService) UpdatePipelineStage(ctx context.Context, pipelineID, stageID uuid.UUID, name, color *string) (*domain.EventPipelineStage, error) {
	return s.repos.EventPipeline.UpdateStage(ctx, pipelineID, stageID, name, color)
}

func (s *EventService) DeletePipelineStageForEvent(ctx context.Context, eventID, pipelineID, stageID uuid.UUID) error {
	return s.repos.EventPipeline.DeleteStageForEvent(ctx, eventID, pipelineID, stageID)
}

func (s *EventService) SavePipelineStageLayoutForEvent(ctx context.Context, eventID, pipelineID uuid.UUID, stages []repository.EventStageLayoutStage, deletions []repository.EventStageLayoutDeletion) error {
	return s.repos.EventPipeline.SaveStageLayoutForEvent(ctx, eventID, pipelineID, stages, deletions)
}

func (s *EventService) ReplaceStages(ctx context.Context, pipelineID uuid.UUID, stages []*domain.EventPipelineStage) error {
	return s.repos.EventPipeline.ReplaceStages(ctx, pipelineID, stages)
}

func (s *EventService) GetPipelineStages(ctx context.Context, pipelineID uuid.UUID) ([]*domain.EventPipelineStage, error) {
	return s.repos.EventPipeline.GetStagesByPipelineID(ctx, pipelineID)
}

func (s *EventService) GetParticipantCountsByStage(ctx context.Context, eventID uuid.UUID) (map[uuid.UUID]int, int, error) {
	return s.repos.EventPipeline.GetParticipantCountsByStage(ctx, eventID)
}

func (s *EventService) UpdateParticipantStage(ctx context.Context, accountID, eventID, id uuid.UUID, stageID *uuid.UUID) (int64, error) {
	return s.repos.Participant.UpdateStage(ctx, accountID, eventID, id, stageID)
}

func (s *EventService) BulkUpdateParticipantStage(ctx context.Context, accountID, eventID uuid.UUID, ids []uuid.UUID, stageID *uuid.UUID) (int64, error) {
	return s.repos.Participant.BulkUpdateStage(ctx, accountID, eventID, ids, stageID)
}

// ── Event Tag Auto-Sync Methods ──────────────────────────────────────────────

func (s *EventService) PreviewEventRule(ctx context.Context, eventID, accountID uuid.UUID, cfg repository.EventRuleConfig) (repository.EventMembershipImpact, error) {
	return s.repos.Event.PreviewEventRule(ctx, eventID, accountID, cfg)
}

func (s *EventService) SaveEventRule(ctx context.Context, eventID, accountID uuid.UUID, cfg repository.EventRuleConfig, expectedRevision int64, fingerprint string, actor *uuid.UUID) (repository.EventMembershipImpact, error) {
	return s.repos.Event.SaveEventRule(ctx, eventID, accountID, cfg, expectedRevision, fingerprint, actor)
}

func (s *EventService) ReconcileCurrentEvent(ctx context.Context, eventID, accountID uuid.UUID, apply, enableStrict bool, source string, actor *uuid.UUID) (repository.EventMembershipImpact, error) {
	return s.repos.Event.ReconcileCurrentEvent(ctx, eventID, accountID, apply, enableStrict, source, actor)
}

func (s *EventService) GetMembershipPolicy(ctx context.Context, accountID uuid.UUID) (string, error) {
	return s.repos.Event.GetMembershipPolicy(ctx, accountID)
}

func (s *EventService) GetMembershipHistory(ctx context.Context, eventID, accountID uuid.UUID, limit, offset int) ([]repository.EventMembershipAuditEntry, error) {
	return s.repos.Event.GetMembershipHistory(ctx, eventID, accountID, limit, offset)
}

func (s *EventService) SoftRemoveParticipant(ctx context.Context, accountID, eventID, participantID uuid.UUID, actor *uuid.UUID) error {
	return s.repos.Event.SoftRemoveParticipant(ctx, accountID, eventID, participantID, actor)
}

func (s *EventService) RecordManualMembership(ctx context.Context, accountID, eventID, participantID uuid.UUID, actor *uuid.UUID) error {
	return s.repos.Event.RecordManualMembership(ctx, accountID, eventID, participantID, actor)
}

// GetEventTags returns the tags configured for auto-sync on an event (with negate flag).
func (s *EventService) GetEventTags(ctx context.Context, eventID uuid.UUID) ([]*domain.Tag, error) {
	return s.repos.Event.GetEventTags(ctx, eventID)
}

// GetEventTagEntries returns include/exclude tag ID lists for an event.
func (s *EventService) GetEventTagEntries(ctx context.Context, eventID uuid.UUID) (includes []uuid.UUID, excludes []uuid.UUID, err error) {
	return s.repos.Event.GetEventTagEntries(ctx, eventID)
}

// ReconcileEventParticipants synchronizes participants for an event based on its configured tags and formula mode.
// Supports AND/OR include tags plus exclusions, evaluated on contacts.
// Returns (added, removed, error).
func (s *EventService) ReconcileEventParticipants(ctx context.Context, eventID uuid.UUID, accountID uuid.UUID, mode string, includes []uuid.UUID, excludes []uuid.UUID, defaultStageID *uuid.UUID) (int, int, error) {
	impact, err := s.repos.Event.ReconcileCurrentEvent(ctx, eventID, accountID, true, false, "worker", nil)
	if errors.Is(err, repository.ErrEventMembershipAuditOnly) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	return impact.Created + impact.Activated, impact.Deactivated, nil
}

// ReconcileEventParticipantsAdvanced synchronizes participants using a text-based formula.
func (s *EventService) ReconcileEventParticipantsAdvanced(ctx context.Context, eventID uuid.UUID, accountID uuid.UUID, formulaText string, defaultStageID *uuid.UUID) (int, int, error) {
	return s.ReconcileEventParticipants(ctx, eventID, accountID, "", nil, nil, defaultStageID)
}

// reconcileWithMatchedContacts is retained for compatibility with old callers.
// Authoritative reconciliation is performed from the persisted event rule.
func (s *EventService) reconcileWithMatchedContacts(ctx context.Context, eventID, accountID uuid.UUID, defaultStageID *uuid.UUID, matchedContactIDs []uuid.UUID) (int, int, error) {
	return s.ReconcileEventParticipants(ctx, eventID, accountID, "", nil, nil, defaultStageID)
}

// ReconcileContactsEventMembership evaluates only the Contacts that changed,
// aggregates impacts per event, and emits at most one notification per changed
// event. Full reconciliation remains the recovery/rule-change path.
func (s *EventService) ReconcileContactsEventMembership(ctx context.Context, accountID uuid.UUID, contactIDs []uuid.UUID) (int, error) {
	type aggregate struct {
		added   int
		removed int
	}
	byEvent := make(map[uuid.UUID]aggregate)
	seen := make(map[uuid.UUID]struct{}, len(contactIDs))
	for _, contactID := range contactIDs {
		if _, duplicate := seen[contactID]; duplicate {
			continue
		}
		seen[contactID] = struct{}{}
		impacts, err := s.repos.Event.ReconcileContactMembership(ctx, accountID, contactID, "contact_tag_change")
		if err != nil {
			return 0, err
		}
		for _, impact := range impacts {
			current := byEvent[impact.EventID]
			current.added += impact.Created + impact.Reactivated
			current.removed += impact.Deactivated
			byEvent[impact.EventID] = current
		}
	}
	addedTotal := 0
	for eventID, impact := range byEvent {
		addedTotal += impact.added
		if s.hub != nil && (impact.added > 0 || impact.removed > 0) {
			s.hub.BroadcastToAccount(accountID, ws.EventEventParticipantUpdate, map[string]interface{}{
				"event_id": eventID,
				"action":   "tag_sync_reconcile",
				"added":    impact.added,
				"removed":  impact.removed,
			})
		}
	}
	return addedTotal, nil
}

func (s *EventService) ReconcileContactEventMembership(ctx context.Context, accountID, contactID uuid.UUID) (int, error) {
	return s.ReconcileContactsEventMembership(ctx, accountID, []uuid.UUID{contactID})
}

// HandleLeadTagAssigned is called when a tag is assigned to a lead.
// It checks if any active events have this tag configured and, depending on formula mode,
// adds the lead as participant only if it matches the full formula.
func (s *EventService) HandleLeadTagAssigned(ctx context.Context, accountID, leadID, tagID uuid.UUID) {
	lead, err := s.repos.Lead.GetByID(ctx, leadID)
	if err != nil || lead == nil || lead.AccountID != accountID || lead.ContactID == nil {
		return
	}
	s.HandleContactTagAssigned(ctx, accountID, *lead.ContactID, tagID)
}

func (s *EventService) HandleContactTagAssigned(ctx context.Context, accountID, contactID, tagID uuid.UUID) {
	if _, err := s.ReconcileContactEventMembership(ctx, accountID, contactID); err != nil {
		log.Printf("[EVENT-SYNC] tag assignment reconciliation failed for contact %s: %v", contactID, err)
	}
}

// HandleLeadTagRemoved is called when a tag is removed from a lead.
// Checks if the lead should be removed from any event that uses this tag (formula-aware).
func (s *EventService) HandleLeadTagRemoved(ctx context.Context, accountID, leadID, tagID uuid.UUID) {
	lead, err := s.repos.Lead.GetByID(ctx, leadID)
	if err != nil || lead == nil || lead.AccountID != accountID || lead.ContactID == nil {
		return
	}
	if _, err := s.ReconcileContactEventMembership(ctx, accountID, *lead.ContactID); err != nil {
		log.Printf("[EVENT-SYNC] tag removal reconciliation failed for contact %s: %v", *lead.ContactID, err)
	}
}

// InteractionService handles interaction operations
// ReconcileAllAccountEvents reconciles participants for ALL active events in an account.
// Called after bulk tag changes (Kommo sync, CSV import, tag deletion).
func (s *EventService) ReconcileAllAccountEvents(ctx context.Context, accountID uuid.UUID) {
	eventsWithTags, err := s.repos.Event.GetActiveEventsWithTags(ctx)
	if err != nil {
		log.Printf("[EVENT-SYNC] Error fetching events for account %s: %v", accountID, err)
		return
	}
	for _, ewt := range eventsWithTags {
		if ewt.Event.AccountID != accountID {
			continue
		}
		impact, reconcileErr := s.repos.Event.ReconcileCurrentEvent(ctx, ewt.Event.ID, ewt.Event.AccountID, true, false, "account_recovery", nil)
		if errors.Is(reconcileErr, repository.ErrEventMembershipAuditOnly) {
			continue
		}
		added, removed := impact.Created+impact.Activated, impact.Deactivated
		if reconcileErr != nil {
			log.Printf("[EVENT-SYNC] Error reconciling event '%s': %v", ewt.Event.Name, reconcileErr)
			continue
		}
		if added > 0 || removed > 0 {
			log.Printf("[EVENT-SYNC] Account %s event '%s': +%d added, -%d removed", accountID, ewt.Event.Name, added, removed)
			if s.hub != nil {
				s.hub.BroadcastToAccount(ewt.Event.AccountID, "event_participant_update", map[string]interface{}{
					"event_id": ewt.Event.ID,
					"action":   "tag_sync_reconcile",
					"added":    added,
					"removed":  removed,
				})
			}
		}
	}
}

type InteractionService struct {
	repos *repository.Repositories
	hub   *ws.Hub
}

func (s *InteractionService) LogInteraction(ctx context.Context, interaction *domain.Interaction) error {
	if err := s.repos.Interaction.Create(ctx, interaction); err != nil {
		return err
	}

	var participant *domain.EventParticipant
	if interaction.ParticipantID != nil {
		participant, _ = s.repos.Participant.GetByID(ctx, *interaction.ParticipantID)
	}

	// Auto-update participant status based on outcome
	if participant != nil && interaction.Outcome != nil {
		switch *interaction.Outcome {
		case domain.InteractionOutcomeConfirmed:
			_, _ = s.repos.Participant.UpdateStatus(ctx, interaction.AccountID, participant.EventID, participant.ID, domain.ParticipantStatusConfirmed)
		case domain.InteractionOutcomeDeclined:
			_, _ = s.repos.Participant.UpdateStatus(ctx, interaction.AccountID, participant.EventID, participant.ID, domain.ParticipantStatusDeclined)
		case domain.InteractionOutcomeAnswered, domain.InteractionOutcomeCallback, domain.InteractionOutcomeRescheduled:
			// Move to contacted if still invited
			if participant.Status == domain.ParticipantStatusInvited {
				_, _ = s.repos.Participant.UpdateStatus(ctx, interaction.AccountID, participant.EventID, participant.ID, domain.ParticipantStatusContacted)
			}
		}
	}

	// Update next_action on participant if provided
	if participant != nil && (interaction.NextAction != nil || interaction.NextActionDate != nil) {
		participant.NextAction = interaction.NextAction
		participant.NextActionDate = interaction.NextActionDate
		_ = s.repos.Participant.Update(ctx, interaction.AccountID, participant)
	}

	return nil
}

func (s *InteractionService) GetByParticipantID(ctx context.Context, accountID, participantID uuid.UUID) ([]*domain.Interaction, error) {
	return s.repos.Interaction.GetByParticipantID(ctx, accountID, participantID)
}

func (s *InteractionService) GetByContactID(ctx context.Context, accountID, contactID uuid.UUID, limit, offset int) ([]*domain.Interaction, error) {
	return s.repos.Interaction.GetByContactID(ctx, accountID, contactID, limit, offset)
}

func (s *InteractionService) GetByEventID(ctx context.Context, accountID, eventID uuid.UUID, limit, offset int) ([]*domain.Interaction, error) {
	return s.repos.Interaction.GetByEventID(ctx, accountID, eventID, limit, offset)
}

func (s *InteractionService) GetByLeadID(ctx context.Context, accountID, leadID uuid.UUID, limit, offset int) ([]*domain.Interaction, error) {
	return s.repos.Interaction.GetByLeadID(ctx, accountID, leadID, limit, offset)
}

func (s *InteractionService) Delete(ctx context.Context, id uuid.UUID) error {
	return s.repos.Interaction.Delete(ctx, id)
}

// QuickReplyService handles quick reply / canned response operations
type QuickReplyService struct {
	repos *repository.Repositories
}

var ErrQuickReplyValidation = errors.New("invalid quick reply")

func (s *QuickReplyService) GetByAccountID(ctx context.Context, accountID uuid.UUID) ([]*domain.QuickReply, error) {
	return s.repos.QuickReply.GetByAccountID(ctx, accountID)
}

func (s *QuickReplyService) List(ctx context.Context, accountID uuid.UUID, filter repository.QuickReplyListFilter) (*repository.QuickReplyListResult, error) {
	return s.repos.QuickReply.List(ctx, accountID, filter)
}

func (s *QuickReplyService) GetByID(ctx context.Context, accountID, id uuid.UUID) (*domain.QuickReply, error) {
	return s.repos.QuickReply.GetByID(ctx, accountID, id)
}

func (s *QuickReplyService) Create(ctx context.Context, quickReply *domain.QuickReply) (*domain.QuickReply, error) {
	if err := prepareQuickReply(quickReply); err != nil {
		return nil, err
	}
	return s.repos.QuickReply.Create(ctx, quickReply)
}

func (s *QuickReplyService) Update(ctx context.Context, accountID uuid.UUID, expectedUpdatedAt time.Time, quickReply *domain.QuickReply) (*domain.QuickReply, error) {
	if err := prepareQuickReply(quickReply); err != nil {
		return nil, err
	}
	return s.repos.QuickReply.Update(ctx, accountID, expectedUpdatedAt, quickReply)
}

func (s *QuickReplyService) Delete(ctx context.Context, accountID, id uuid.UUID) error {
	return s.repos.QuickReply.Delete(ctx, accountID, id)
}

func (s *QuickReplyService) GetAttachmentForSend(ctx context.Context, accountID, quickReplyID, attachmentID uuid.UUID) (*domain.QuickReplyAttachment, error) {
	return s.repos.QuickReply.GetAttachmentForSend(ctx, accountID, quickReplyID, attachmentID)
}

func (s *QuickReplyService) ReleaseDraftMedia(ctx context.Context, accountID, assetID uuid.UUID) error {
	return s.repos.QuickReply.ReleaseDraftMedia(ctx, accountID, assetID)
}

func NormalizeQuickReplyShortcut(raw string) (string, error) {
	shortcut := strings.TrimSpace(raw)
	shortcut = strings.TrimPrefix(shortcut, "/")
	shortcut = strings.ToLower(shortcut)
	if shortcut == "" || utf8.RuneCountInString(shortcut) > 100 {
		return "", ErrQuickReplyValidation
	}
	for _, character := range shortcut {
		if unicode.IsLetter(character) || unicode.IsNumber(character) || character == '_' || character == '-' {
			continue
		}
		return "", ErrQuickReplyValidation
	}
	return shortcut, nil
}

func prepareQuickReply(quickReply *domain.QuickReply) error {
	if err := prepareQuickReplyItems(quickReply); err != nil {
		return err
	}
	shortcut, err := NormalizeQuickReplyShortcut(quickReply.Shortcut)
	if err != nil {
		return err
	}
	quickReply.Shortcut = shortcut
	quickReply.Title = strings.TrimSpace(quickReply.Title)
	quickReply.Body = strings.TrimSpace(quickReply.Body)
	if utf8.RuneCountInString(quickReply.Title) > 255 || len(quickReply.Attachments) > 5 || (quickReply.Body == "" && len(quickReply.Attachments) == 0) {
		return ErrQuickReplyValidation
	}
	for position := range quickReply.Attachments {
		attachment := &quickReply.Attachments[position]
		if (attachment.MediaAssetID == nil || *attachment.MediaAssetID == uuid.Nil) && attachment.ID == uuid.Nil {
			return ErrQuickReplyValidation
		}
		attachment.Position = position
		attachment.Caption = strings.TrimSpace(attachment.Caption)
	}
	return nil
}

// RoleService handles RBAC role management
type RoleService struct {
	repos *repository.Repositories
}

func (s *RoleService) GetAll(ctx context.Context) ([]*domain.Role, error) {
	return s.repos.Role.GetAll(ctx)
}

func (s *RoleService) GetByID(ctx context.Context, id uuid.UUID) (*domain.Role, error) {
	return s.repos.Role.GetByID(ctx, id)
}

func (s *RoleService) Create(ctx context.Context, role *domain.Role) error {
	role.Name = strings.TrimSpace(role.Name)
	return s.repos.Role.Create(ctx, role)
}

func (s *RoleService) UpdateWithAuthorityImpact(ctx context.Context, role *domain.Role) (*repository.WhiteboardAuthorityMutationEffect, error) {
	role.Name = strings.TrimSpace(role.Name)
	return s.repos.Role.UpdateWithAuthorityImpact(ctx, role)
}

func (s *RoleService) DeleteWithAuthorityImpact(ctx context.Context, id uuid.UUID) (*repository.WhiteboardAuthorityMutationEffect, error) {
	return s.repos.Role.DeleteWithAuthorityImpact(ctx, id)
}
