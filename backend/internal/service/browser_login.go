package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"golang.org/x/crypto/bcrypt"
)

const LoginTicketLifetime = 3 * time.Minute

var (
	ErrLoginTicketExpired      = errors.New("La selección ha caducado. Vuelve a iniciar sesión.")
	ErrLoginAccountUnavailable = errors.New("La cuenta ya no está disponible.")
	errInvalidCredentials      = errors.New("invalid credentials")
)

// BrowserLoginResult is never sent directly to the client. Credentials only
// leave the API in HttpOnly cookies, after the final account is known.
type BrowserLoginResult struct {
	Token        string       `json:"-"`
	RefreshToken string       `json:"-"`
	User         *domain.User `json:"-"`
	AccountCount int
	Permissions  []string
	Session      AuthSessionSnapshot
	Selection    *LoginSelection `json:"-"`
}

type LoginSelection struct {
	Ticket             string `json:"-"`
	UserID             uuid.UUID
	PreferredAccountID uuid.UUID
}

// The ticket is separate from all access, refresh and offline credentials.
// Redis holds only a digest of the random handle and the minimum state needed
// to verify that the same administrator can still complete this login.
type pendingLogin struct {
	cacheKey           string
	UserID             uuid.UUID
	PreferredAccountID uuid.UUID
	UpdatedAt          time.Time
	Generation         string
	TrustedDevice      bool
	ExpiresAt          time.Time
}

func (s *AuthService) BeginBrowserLogin(ctx context.Context, username, password, jwtSecret string, options LoginOptions, restrictions ...OfflineReauthIdentity) (BrowserLoginResult, *repository.WhiteboardAuthorityMutationEffect, error) {
	return s.beginLogin(ctx, username, password, jwtSecret, options, true, restrictions...)
}

func (s *AuthService) beginLogin(ctx context.Context, username, password, jwtSecret string, options LoginOptions, browser bool, restrictions ...OfflineReauthIdentity) (BrowserLoginResult, *repository.WhiteboardAuthorityMutationEffect, error) {
	if len(restrictions) > 1 {
		return BrowserLoginResult{}, nil, ErrOfflineIdentityMismatch
	}
	user, effect, err := s.verifyLogin(ctx, username, password, restrictions)
	if err != nil {
		return BrowserLoginResult{}, effect, err
	}
	var membership *domain.UserAccount
	switch {
	case len(restrictions) == 1:
		if browser && options.Incognito {
			return BrowserLoginResult{}, effect, ErrIncognitoNotAllowed
		}
		// Offline reauthentication can only resume the exact previously
		// established identity. It never receives an account selection ticket.
		membership, err = s.repos.UserAccount.GetByUserAndAccount(ctx, user.ID, restrictions[0].AccountID)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && membership == nil {
			return BrowserLoginResult{}, effect, ErrOfflineIdentityMismatch
		}
		// Older installed clients cannot consume a selection ticket. Preserve
	// their existing verified, preferred-account login. This negotiates UI
	// only: neither path can grant a role or bypass account/session policy.
	case browser && user.IsSuperAdmin && options.SupportsAccountSelection:
		selection, err := s.prepareLoginSelection(ctx, user, options.TrustedDevice)
		return BrowserLoginResult{Selection: selection}, effect, err
	default:
		membership, err = s.repos.UserAccount.GetPreferredByUserID(ctx, user.ID)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return BrowserLoginResult{}, effect, ErrLoginAccountUnavailable
	}
	if err != nil || membership == nil {
		return BrowserLoginResult{}, effect, ErrAuthSessionUnavailable
	}
	result, err := s.openLogin(ctx, user, membership, jwtSecret, options, nil)
	if len(restrictions) == 1 && errors.Is(err, ErrLoginAccountUnavailable) {
		err = ErrOfflineIdentityMismatch
	}
	return result, effect, err
}

func (s *AuthService) verifyLogin(ctx context.Context, username, password string, restrictions []OfflineReauthIdentity) (*domain.User, *repository.WhiteboardAuthorityMutationEffect, error) {
	if s.cache == nil {
		return nil, nil, ErrAuthSessionUnavailable
	}
	failKey := loginFailuresKeyPrefix + strings.ToLower(username)
	raw, err := s.cache.Get(ctx, failKey)
	var failures int
	if err != nil || len(raw) > 0 && json.Unmarshal(raw, &failures) != nil {
		return nil, nil, ErrAuthSessionUnavailable
	}
	if failures >= maxLoginAttempts {
		return nil, nil, errors.New("cuenta bloqueada temporalmente, intente en 15 minutos")
	}

	user, err := s.repos.User.GetByUsername(ctx, username)
	if err != nil {
		return nil, nil, ErrAuthSessionUnavailable
	}
	if user == nil || !user.IsActive || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		s.recordLoginFailure(ctx, username)
		return nil, nil, errInvalidCredentials
	}
	if len(restrictions) == 1 {
		if err := restrictions[0].validateUser(user); err != nil {
			return nil, nil, err
		}
	}
	if err := s.cache.Del(ctx, failKey); err != nil {
		return nil, nil, ErrAuthSessionUnavailable
	}
	effect, err := s.repos.UserAccount.NormalizeForUserWithAuthorityImpact(ctx, user.ID)
	if err != nil {
		return nil, nil, ErrAuthSessionUnavailable
	}
	// Normalization can repair legacy global role/admin mirrors. Re-read
	// authority before starting either phase of the browser login.
	current, err := s.repos.User.GetByID(ctx, user.ID)
	if err != nil {
		return nil, effect, ErrAuthSessionUnavailable
	}
	if current == nil || !current.IsActive || current.PasswordHash != user.PasswordHash {
		return nil, effect, errInvalidCredentials
	}
	return current, effect, nil
}

func loginTicketKey(ticket string) string {
	digest := sha256.Sum256([]byte(ticket))
	return "login-selection:" + hex.EncodeToString(digest[:])
}

func (s *AuthService) prepareLoginSelection(ctx context.Context, user *domain.User, trusted bool) (*LoginSelection, error) {
	recent, err := s.repos.UserAccount.ListRecentForUser(ctx, user.ID, uuid.Nil, 1)
	if err != nil {
		return nil, ErrAuthSessionUnavailable
	}
	if len(recent) == 0 {
		return nil, ErrLoginAccountUnavailable
	}
	marker, err := s.cache.Get(ctx, userSessionInvalidatedPrefix+user.ID.String())
	if err != nil {
		return nil, ErrAuthSessionUnavailable
	}
	selection := &LoginSelection{Ticket: uuid.NewString(), UserID: user.ID, PreferredAccountID: recent[0].AccountID}
	state := pendingLogin{
		UserID: user.ID, PreferredAccountID: selection.PreferredAccountID, TrustedDevice: trusted,
		Generation: string(marker), UpdatedAt: user.UpdatedAt, ExpiresAt: time.Now().Add(LoginTicketLifetime),
	}
	value, err := json.Marshal(state)
	if err != nil || s.cache.Set(ctx, loginTicketKey(selection.Ticket), value, LoginTicketLifetime) != nil {
		return nil, ErrAuthSessionUnavailable
	}
	return selection, nil
}

func (s *AuthService) readLoginSelection(ctx context.Context, ticket string) (*pendingLogin, *domain.User, error) {
	if len(ticket) != 36 || uuid.Validate(ticket) != nil {
		return nil, nil, ErrLoginTicketExpired
	}
	if s.cache == nil {
		return nil, nil, ErrAuthSessionUnavailable
	}
	value, err := s.cache.Get(ctx, loginTicketKey(ticket))
	if err != nil {
		return nil, nil, ErrAuthSessionUnavailable
	}
	var state pendingLogin
	if json.Unmarshal(value, &state) != nil || state.UserID == uuid.Nil || state.PreferredAccountID == uuid.Nil || !time.Now().Before(state.ExpiresAt) {
		return nil, nil, ErrLoginTicketExpired
	}
	marker, err := s.cache.Get(ctx, userSessionInvalidatedPrefix+state.UserID.String())
	if err != nil {
		return nil, nil, ErrAuthSessionUnavailable
	}
	if string(marker) != state.Generation {
		return nil, nil, ErrLoginTicketExpired
	}
	user, err := s.repos.User.GetByID(ctx, state.UserID)
	if err != nil {
		return nil, nil, ErrAuthSessionUnavailable
	}
	if user == nil || !user.IsActive || !user.IsSuperAdmin || !user.UpdatedAt.Equal(state.UpdatedAt) {
		return nil, nil, ErrLoginTicketExpired
	}
	state.cacheKey = loginTicketKey(ticket)
	return &state, user, nil
}

func (s *AuthService) LoginSelectionScope(ctx context.Context, ticket string) (uuid.UUID, uuid.UUID, error) {
	state, _, err := s.readLoginSelection(ctx, ticket)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	return state.UserID, state.PreferredAccountID, nil
}

func (s *AuthService) SelectLoginAccount(ctx context.Context, ticket string, accountID uuid.UUID, incognito bool, jwtSecret string) (BrowserLoginResult, error) {
	state, user, err := s.readLoginSelection(ctx, ticket)
	if err != nil {
		return BrowserLoginResult{}, err
	}
	membership, err := s.repos.UserAccount.GetByUserAndAccount(ctx, user.ID, accountID)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && membership == nil {
		return BrowserLoginResult{}, ErrLoginAccountUnavailable
	}
	if err != nil {
		return BrowserLoginResult{}, ErrAuthSessionUnavailable
	}
	options := LoginOptions{TrustedDevice: state.TrustedDevice, Incognito: incognito}
	return s.openLogin(ctx, user, membership, jwtSecret, options, state)
}

// Consume only after confirming the account is active and authorized. A
// rejected selection can be corrected without disclosing credentials again.
// Redis GETDEL elects a single winner across requests and backend replicas.
func (s *AuthService) consumeLoginSelection(ctx context.Context, state *pendingLogin) error {
	raw, err := s.cache.Take(ctx, state.cacheKey)
	if err != nil {
		return ErrAuthSessionUnavailable
	}
	if len(raw) == 0 || !time.Now().Before(state.ExpiresAt) {
		return ErrLoginTicketExpired
	}
	return nil
}
