package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/storage"
)

type Repositories struct {
	db                 *pgxpool.Pool
	User               *UserRepository
	UserAccount        *UserAccountRepository
	Account            *AccountRepository
	Subscription       *SubscriptionRepository
	Device             *DeviceRepository
	Chat               *ChatRepository
	Message            *MessageRepository
	Contact            *ContactRepository
	ContactProfile     *ContactProfileRepository
	ContactAvatar      *ContactAvatarRepository
	ContactDeviceName  *ContactDeviceNameRepository
	Lead               *LeadRepository
	Pipeline           *PipelineRepository
	Tag                *TagRepository
	Campaign           *CampaignRepository
	Event              *EventRepository
	EventFolder        *EventFolderRepository
	EventPipeline      *EventPipelineRepository
	Participant        *ParticipantRepository
	Interaction        *InteractionRepository
	SavedSticker       *SavedStickerRepository
	Reaction           *ReactionRepository
	Poll               *PollRepository
	CampaignAttachment *CampaignAttachmentRepository
	QuickReply         *QuickReplyRepository
	Program            *ProgramRepository
	ProgramFolder      *ProgramFolderRepository
	Role               *RoleRepository
	Logbook            *LogbookRepository
	APIKey             *APIKeyRepository
	MCP                *MCPRepository
	ErosSettings       *ErosSettingsRepository
	ErosConversation   *ErosConversationRepository
	ErosRun            *ErosRunRepository
	ErosResultSet      *ErosResultSetRepository
	ErosFile           *ErosFileRepository
	AIToken            *AITokenRepository
	Automation         *AutomationRepository
	Survey             *SurveyRepository
	SurveyTemplate     *SurveyTemplateRepository
	Dynamic            *DynamicRepository
	Task               *TaskRepository
	TaskWork           *TaskWorkRepository
	TaskLocationView   *TaskLocationViewRepository
	WorkEvent          *WorkEventRepository
	DocumentTemplate   *DocumentTemplateRepository
	Whiteboard         *WhiteboardRepository
	CustomField        *CustomFieldRepository
	WhatsAppAPI        *WhatsAppAPIRepository
	Bot                *BotRepository
	Integration        *IntegrationRepository
	MediaAsset         *MediaAssetRepository
	Report             *ReportRepository
	WhatsAppStatus     *WhatsAppStatusRepository
	Offline            *OfflineRepository
	OfflineV3          *OfflineV3Repository
	OfflineV4          *OfflineV4Repository
	OfflineV5          *OfflineV5Repository
}

func NewRepositories(db *pgxpool.Pool) *Repositories {
	// Only a hint. The committed PostgreSQL outbox remains authoritative.
	eventsReady := make(chan struct{}, 1)
	return &Repositories{
		db:                 db,
		User:               &UserRepository{db: db},
		UserAccount:        &UserAccountRepository{db: db},
		Account:            &AccountRepository{db: db},
		Subscription:       &SubscriptionRepository{db: db},
		Device:             &DeviceRepository{db: db},
		Chat:               &ChatRepository{db: db},
		Message:            &MessageRepository{db: db, eventsReady: eventsReady},
		Contact:            &ContactRepository{db: db},
		ContactProfile:     NewContactProfileRepository(db),
		ContactAvatar:      NewContactAvatarRepository(db),
		ContactDeviceName:  &ContactDeviceNameRepository{db: db},
		Lead:               &LeadRepository{db: db},
		Pipeline:           &PipelineRepository{db: db},
		Tag:                &TagRepository{db: db},
		Campaign:           &CampaignRepository{db: db},
		Event:              &EventRepository{db: db},
		EventFolder:        &EventFolderRepository{db: db},
		EventPipeline:      &EventPipelineRepository{db: db},
		Participant:        &ParticipantRepository{db: db},
		Interaction:        &InteractionRepository{db: db},
		SavedSticker:       &SavedStickerRepository{db: db},
		Reaction:           &ReactionRepository{db: db},
		Poll:               &PollRepository{db: db},
		CampaignAttachment: &CampaignAttachmentRepository{db: db},
		QuickReply:         &QuickReplyRepository{db: db},
		Program:            &ProgramRepository{db: db},
		ProgramFolder:      &ProgramFolderRepository{db: db},
		Role:               &RoleRepository{db: db},
		Logbook:            &LogbookRepository{db: db},
		APIKey:             &APIKeyRepository{db: db},
		MCP:                &MCPRepository{db: db, eventsReady: eventsReady},
		ErosSettings:       &ErosSettingsRepository{db: db},
		ErosConversation:   &ErosConversationRepository{db: db},
		ErosRun:            &ErosRunRepository{db: db},
		ErosResultSet:      &ErosResultSetRepository{db: db},
		ErosFile:           &ErosFileRepository{db: db},
		AIToken:            &AITokenRepository{db: db},
		Automation:         &AutomationRepository{db: db},
		Survey:             &SurveyRepository{db: db},
		SurveyTemplate:     NewSurveyTemplateRepository(db),
		Dynamic:            &DynamicRepository{db: db},
		Task:               &TaskRepository{db: db},
		TaskWork:           &TaskWorkRepository{db: db},
		TaskLocationView:   &TaskLocationViewRepository{db: db},
		WorkEvent:          &WorkEventRepository{db: db},
		DocumentTemplate:   &DocumentTemplateRepository{db: db},
		Whiteboard:         NewWhiteboardRepository(db),
		CustomField:        &CustomFieldRepository{db: db},
		WhatsAppAPI:        &WhatsAppAPIRepository{db: db},
		Bot:                &BotRepository{db: db},
		Integration:        &IntegrationRepository{db: db},
		MediaAsset:         &MediaAssetRepository{db: db},
		Report:             &ReportRepository{db: db},
		WhatsAppStatus:     &WhatsAppStatusRepository{db: db},
		Offline:            &OfflineRepository{db: db},
		OfflineV3:          &OfflineV3Repository{db: db},
		OfflineV4:          &OfflineV4Repository{db: db},
		OfflineV5:          &OfflineV5Repository{db: db},
	}
}

// DB returns the underlying database pool.
func (r *Repositories) DB() *pgxpool.Pool {
	return r.db
}

// UserRepository handles user data access
type UserRepository struct {
	db *pgxpool.Pool
}

func (r *UserRepository) GetByUsername(ctx context.Context, username string) (*domain.User, error) {
	user := &domain.User{}
	err := r.db.QueryRow(ctx, `
		SELECT u.id, u.account_id, u.username, u.email, u.password_hash, u.display_name, u.is_admin, u.is_active, u.is_super_admin, u.role, COALESCE(u.eros_enabled, false), u.created_at, u.updated_at, a.name
		FROM users u JOIN accounts a ON a.id = u.account_id
		WHERE u.username = $1 AND u.is_active = TRUE
	`, username).Scan(
		&user.ID, &user.AccountID, &user.Username, &user.Email, &user.PasswordHash,
		&user.DisplayName, &user.IsAdmin, &user.IsActive, &user.IsSuperAdmin, &user.Role, &user.ErosEnabled, &user.CreatedAt, &user.UpdatedAt, &user.AccountName,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return user, err
}

func (r *UserRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	user := &domain.User{}
	err := r.db.QueryRow(ctx, `
		SELECT u.id, u.account_id, u.username, u.email, u.password_hash, u.display_name, u.is_admin, u.is_active, u.is_super_admin, u.role, COALESCE(u.eros_enabled, false), u.created_at, u.updated_at, a.name, u.seen_product_release
		FROM users u JOIN accounts a ON a.id = u.account_id
		WHERE u.id = $1
	`, id).Scan(
		&user.ID, &user.AccountID, &user.Username, &user.Email, &user.PasswordHash,
		&user.DisplayName, &user.IsAdmin, &user.IsActive, &user.IsSuperAdmin, &user.Role, &user.ErosEnabled, &user.CreatedAt, &user.UpdatedAt, &user.AccountName, &user.SeenProductRelease,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return user, err
}

func (r *UserRepository) GetByAccountID(ctx context.Context, accountID uuid.UUID) ([]*domain.User, error) {
	rows, err := r.db.Query(ctx, `
		SELECT u.id, u.account_id, u.username, u.email, u.password_hash, u.display_name, u.is_admin, u.is_active, u.is_super_admin,
		       COALESCE(ua.role, u.role), COALESCE(u.eros_enabled, false), u.created_at, u.updated_at, a.name
		FROM user_accounts ua
		JOIN users u ON u.id = ua.user_id
		JOIN accounts a ON a.id = ua.account_id
		WHERE ua.account_id = $1
		ORDER BY u.created_at DESC
	`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []*domain.User
	for rows.Next() {
		user := &domain.User{}
		if err := rows.Scan(
			&user.ID, &user.AccountID, &user.Username, &user.Email, &user.PasswordHash,
			&user.DisplayName, &user.IsAdmin, &user.IsActive, &user.IsSuperAdmin, &user.Role, &user.ErosEnabled, &user.CreatedAt, &user.UpdatedAt, &user.AccountName,
		); err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, nil
}

func (r *UserRepository) GetAll(ctx context.Context) ([]*domain.User, error) {
	rows, err := r.db.Query(ctx, `
		SELECT u.id, u.account_id, u.username, u.email, u.password_hash, u.display_name, u.is_admin, u.is_active, u.is_super_admin, u.role, COALESCE(u.eros_enabled, false), u.created_at, u.updated_at, a.name
		FROM users u JOIN accounts a ON a.id = u.account_id
		ORDER BY u.created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []*domain.User
	for rows.Next() {
		user := &domain.User{}
		if err := rows.Scan(
			&user.ID, &user.AccountID, &user.Username, &user.Email, &user.PasswordHash,
			&user.DisplayName, &user.IsAdmin, &user.IsActive, &user.IsSuperAdmin, &user.Role, &user.ErosEnabled, &user.CreatedAt, &user.UpdatedAt, &user.AccountName,
		); err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, nil
}

func (r *UserRepository) Create(ctx context.Context, user *domain.User) error {
	return r.db.QueryRow(ctx, `
		INSERT INTO users (account_id, username, email, password_hash, display_name, is_admin, is_super_admin, role)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, is_active, created_at, updated_at
	`, user.AccountID, user.Username, user.Email, user.PasswordHash, user.DisplayName, user.IsAdmin, user.IsSuperAdmin, user.Role).Scan(
		&user.ID, &user.IsActive, &user.CreatedAt, &user.UpdatedAt,
	)
}

func (r *UserRepository) Update(ctx context.Context, user *domain.User) error {
	// Update is intentionally metadata-only. The only product caller is the
	// self-service profile endpoint; copying authority fields from its earlier
	// read would otherwise be able to overwrite a concurrent admin mutation.
	_, err := r.db.Exec(ctx, `UPDATE users SET username=$2,email=$3,display_name=$4,updated_at=NOW()
		WHERE id=$1`, user.ID, user.Username, user.Email, user.DisplayName)
	return err
}

func (r *UserRepository) UpdateWithAuthorityImpact(ctx context.Context, user *domain.User) (*WhiteboardAuthorityMutationEffect, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := lockUserAuthorityTx(ctx, tx, user.ID); err != nil {
		return nil, err
	}
	accountIDs, err := lockUserAuthorizationAccountsTx(ctx, tx, user.ID)
	if err != nil {
		return nil, err
	}
	// Bump before locking the global user row. Library callbacks lock a board
	// before revalidating the user, so user -> board would form an inverse lock
	// cycle. A metadata-only update may conservatively invalidate sockets; that
	// is preferable to retaining an ambiguous global-admin authorization.
	for _, accountID := range accountIDs {
		if err := bumpAllWhiteboardAccessRevisionTx(ctx, tx, accountID); err != nil {
			return nil, err
		}
	}
	command, err := tx.Exec(ctx, `UPDATE users SET username=$2,email=$3,display_name=$4,
		is_admin=$5,is_super_admin=$6,role=$7,updated_at=NOW() WHERE id=$1`, user.ID,
		user.Username, user.Email, user.DisplayName, user.IsAdmin, user.IsSuperAdmin, user.Role)
	if err != nil {
		return nil, err
	}
	if command.RowsAffected() == 0 {
		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}
		return &WhiteboardAuthorityMutationEffect{}, nil
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &WhiteboardAuthorityMutationEffect{AccountIDs: accountIDs, UserIDs: []uuid.UUID{user.ID}}, nil
}

func (r *UserRepository) UpdatePassword(ctx context.Context, userID uuid.UUID, passwordHash string) error {
	result, err := r.db.Exec(ctx, `UPDATE users SET password_hash = $2, updated_at = NOW() WHERE id = $1`, userID, passwordHash)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return ErrUserNotFound
	}
	return nil
}

func (r *UserRepository) ToggleActiveWithAuthorityImpact(ctx context.Context, userID uuid.UUID) (*WhiteboardAuthorityMutationEffect, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := lockUserAuthorityTx(ctx, tx, userID); err != nil {
		return nil, err
	}
	accountIDs, err := lockUserAuthorizationAccountsTx(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	for _, accountID := range accountIDs {
		if err := bumpAllWhiteboardAccessRevisionTx(ctx, tx, accountID); err != nil {
			return nil, err
		}
	}
	command, err := tx.Exec(ctx, `UPDATE users SET is_active=NOT is_active,updated_at=NOW() WHERE id=$1`, userID)
	if err != nil {
		return nil, err
	}
	if command.RowsAffected() == 0 {
		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}
		return &WhiteboardAuthorityMutationEffect{}, nil
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &WhiteboardAuthorityMutationEffect{AccountIDs: accountIDs, UserIDs: []uuid.UUID{userID}}, nil
}

func lockUserAuthorizationAccountsTx(ctx context.Context, tx pgx.Tx, userID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT account_id FROM user_accounts
		WHERE user_id=$1 ORDER BY account_id FOR SHARE`, userID)
	if err != nil {
		return nil, err
	}
	accountIDs := make([]uuid.UUID, 0)
	seen := make(map[uuid.UUID]struct{})
	for rows.Next() {
		var accountID uuid.UUID
		if err := rows.Scan(&accountID); err != nil {
			rows.Close()
			return nil, err
		}
		accountIDs = append(accountIDs, accountID)
		seen[accountID] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	var primaryAccountID uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT account_id FROM users WHERE id=$1`, userID).Scan(&primaryAccountID); err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	} else if _, exists := seen[primaryAccountID]; !exists {
		accountIDs = append(accountIDs, primaryAccountID)
	}
	sort.Slice(accountIDs, func(i, j int) bool { return accountIDs[i].String() < accountIDs[j].String() })
	return accountIDs, nil
}

func (r *UserRepository) SetErosEnabled(ctx context.Context, userID uuid.UUID, enabled bool) error {
	_, err := r.db.Exec(ctx, `UPDATE users SET eros_enabled = $2, updated_at = NOW() WHERE id = $1`, userID, enabled)
	return err
}

func (r *UserRepository) IsErosEnabled(ctx context.Context, userID uuid.UUID) (bool, error) {
	var enabled bool
	err := r.db.QueryRow(ctx, `SELECT COALESCE(eros_enabled, false) FROM users WHERE id = $1`, userID).Scan(&enabled)
	return enabled, err
}

func (r *UserRepository) DeleteWithActorAndAuthorityImpact(ctx context.Context, userID, actorID uuid.UUID) (*WhiteboardAuthorityMutationEffect, error) {
	return r.deleteWithTaskACLActor(ctx, userID, &actorID)
}

func (r *UserRepository) deleteWithTaskACLActor(ctx context.Context, userID uuid.UUID, actorID *uuid.UUID) (*WhiteboardAuthorityMutationEffect, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := lockUserAuthorityTx(ctx, tx, userID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT account_id FROM user_accounts WHERE user_id=$1 ORDER BY account_id FOR UPDATE`, userID)
	if err != nil {
		return nil, err
	}
	accountIDs := make([]uuid.UUID, 0)
	membershipAccounts := make(map[uuid.UUID]struct{})
	for rows.Next() {
		var accountID uuid.UUID
		if err := rows.Scan(&accountID); err != nil {
			rows.Close()
			return nil, err
		}
		accountIDs = append(accountIDs, accountID)
		membershipAccounts[accountID] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	var primaryAccountID uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT account_id FROM users WHERE id=$1`, userID).Scan(&primaryAccountID); err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	} else if _, exists := membershipAccounts[primaryAccountID]; !exists {
		accountIDs = append(accountIDs, primaryAccountID)
	}
	sort.Slice(accountIDs, func(i, j int) bool { return accountIDs[i].String() < accountIDs[j].String() })
	for _, accountID := range accountIDs {
		if _, hasMembership := membershipAccounts[accountID]; !hasMembership {
			if err := bumpAllWhiteboardAccessRevisionTx(ctx, tx, accountID); err != nil {
				return nil, err
			}
			continue
		}
		if err := removeTaskMembershipACLTx(ctx, tx, accountID, userID, actorID); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM users WHERE id=$1`, userID); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &WhiteboardAuthorityMutationEffect{AccountIDs: accountIDs, UserIDs: []uuid.UUID{userID}}, nil
}

func (r *UserRepository) GetGroqAPIKey(ctx context.Context, userID uuid.UUID) (string, error) {
	var key string
	err := r.db.QueryRow(ctx, `SELECT COALESCE(groq_api_key, '') FROM users WHERE id = $1`, userID).Scan(&key)
	return key, err
}

func (r *UserRepository) SetGroqAPIKey(ctx context.Context, userID uuid.UUID, key string) error {
	_, err := r.db.Exec(ctx, `UPDATE users SET groq_api_key = $2, updated_at = NOW() WHERE id = $1`, userID, key)
	return err
}

func (r *UserRepository) GetErosConfig(ctx context.Context, userID uuid.UUID) (model, role, instructions string, err error) {
	err = r.db.QueryRow(ctx, `SELECT COALESCE(eros_model, ''), COALESCE(eros_role, ''), COALESCE(eros_instructions, '') FROM users WHERE id = $1`, userID).Scan(&model, &role, &instructions)
	return
}

func (r *UserRepository) SetErosConfig(ctx context.Context, userID uuid.UUID, model, role, instructions string) error {
	_, err := r.db.Exec(ctx, `UPDATE users SET eros_model = $2, eros_role = $3, eros_instructions = $4, updated_at = NOW() WHERE id = $1`, userID, model, role, instructions)
	return err
}

// UserAccountRepository handles user-account assignments (many-to-many)
type UserAccountRepository struct {
	db *pgxpool.Pool
}

func (r *UserAccountRepository) GetByUserID(ctx context.Context, userID uuid.UUID) ([]*domain.UserAccount, error) {
	rows, err := r.db.Query(ctx, `
		SELECT ua.id, ua.user_id, ua.account_id, ua.role, ua.is_default, ua.created_at, ua.last_selected_at,
		       a.name, COALESCE(a.slug, ''),
		       ua.role_id, COALESCE(ro.name, ''), COALESCE(ro.permissions, '{}')
		FROM user_accounts ua
		JOIN accounts a ON a.id = ua.account_id
		LEFT JOIN roles ro ON ro.id = ua.role_id
		WHERE ua.user_id = $1
		ORDER BY ua.is_default DESC, a.name ASC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var accounts []*domain.UserAccount
	for rows.Next() {
		ua := &domain.UserAccount{}
		if err := rows.Scan(&ua.ID, &ua.UserID, &ua.AccountID, &ua.Role, &ua.IsDefault, &ua.CreatedAt, &ua.LastSelectedAt,
			&ua.AccountName, &ua.AccountSlug, &ua.RoleID, &ua.RoleName, &ua.Permissions); err != nil {
			return nil, err
		}
		accounts = append(accounts, ua)
	}
	return accounts, nil
}

const userAccountProjection = `
	SELECT ua.id,ua.user_id,ua.account_id,ua.role,ua.is_default,ua.created_at,ua.last_selected_at,
		a.name,COALESCE(a.slug,''),ua.role_id,COALESCE(ro.name,''),COALESCE(ro.permissions,'{}')
	FROM user_accounts ua
	JOIN accounts a ON a.id=ua.account_id
	LEFT JOIN roles ro ON ro.id=ua.role_id`

func scanUserAccount(row pgx.Row) (*domain.UserAccount, error) {
	item := &domain.UserAccount{}
	if err := row.Scan(&item.ID, &item.UserID, &item.AccountID, &item.Role, &item.IsDefault,
		&item.CreatedAt, &item.LastSelectedAt, &item.AccountName, &item.AccountSlug,
		&item.RoleID, &item.RoleName, &item.Permissions); err != nil {
		return nil, err
	}
	return item, nil
}

func (r *UserAccountRepository) GetByUserAndAccount(ctx context.Context, userID, accountID uuid.UUID) (*domain.UserAccount, error) {
	return scanUserAccount(r.db.QueryRow(ctx, userAccountProjection+`
		WHERE ua.user_id=$1 AND ua.account_id=$2`, userID, accountID))
}

func (r *UserAccountRepository) GetPreferredByUserID(ctx context.Context, userID uuid.UUID) (*domain.UserAccount, error) {
	return scanUserAccount(r.db.QueryRow(ctx, userAccountProjection+`
		WHERE ua.user_id=$1 AND a.is_active
		ORDER BY ua.is_default DESC,ua.created_at,ua.id
		LIMIT 1`, userID))
}

func (r *UserAccountRepository) MarkSelected(ctx context.Context, userID, accountID uuid.UUID) error {
	tag, err := r.db.Exec(ctx, `UPDATE user_accounts SET last_selected_at=NOW() WHERE user_id=$1 AND account_id=$2`, userID, accountID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	return nil
}

func (r *UserAccountRepository) ListRecentForUser(ctx context.Context, userID, activeAccountID uuid.UUID, limit int) ([]*domain.UserAccount, error) {
	rows, err := r.db.Query(ctx, userAccountProjection+`
		WHERE ua.user_id=$1 AND a.is_active
		ORDER BY (ua.account_id=$2) DESC,ua.last_selected_at DESC NULLS LAST,ua.is_default DESC,LOWER(a.name),ua.account_id
		LIMIT $3`, userID, activeAccountID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]*domain.UserAccount, 0, limit)
	for rows.Next() {
		item, scanErr := scanUserAccount(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

type UserAccountSearchCursor struct {
	Name string
	ID   uuid.UUID
}

func (r *UserAccountRepository) SearchForUser(ctx context.Context, userID uuid.UUID, search string, limit int, cursor *UserAccountSearchCursor) ([]*domain.UserAccount, error) {
	cursorName := ""
	cursorID := uuid.Nil
	if cursor != nil {
		cursorName = cursor.Name
		cursorID = cursor.ID
	}
	rows, err := r.db.Query(ctx, userAccountProjection+`
		WHERE ua.user_id=$1 AND a.is_active
		  AND (LOWER(a.name) LIKE '%'||LOWER($2::text)||'%' OR LOWER(COALESCE(a.slug,'')) LIKE '%'||LOWER($2::text)||'%')
		  AND ($3::text='' OR LOWER(a.name)>$3::text OR (LOWER(a.name)=$3::text AND ua.account_id>$4::uuid))
		ORDER BY LOWER(a.name),ua.account_id
		LIMIT $5`, userID, search, cursorName, cursorID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]*domain.UserAccount, 0, limit)
	for rows.Next() {
		item, scanErr := scanUserAccount(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *UserAccountRepository) GetByAccountID(ctx context.Context, accountID uuid.UUID) ([]*domain.UserAccount, error) {
	rows, err := r.db.Query(ctx, `
		SELECT ua.id, ua.user_id, ua.account_id, ua.role, ua.is_default, ua.created_at,
		       a.name, COALESCE(a.slug, ''),
		       ua.role_id, COALESCE(ro.name, ''), COALESCE(ro.permissions, '{}')
		FROM user_accounts ua
		JOIN accounts a ON a.id = ua.account_id
		LEFT JOIN roles ro ON ro.id = ua.role_id
		WHERE ua.account_id = $1
		ORDER BY ua.created_at ASC
	`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var accounts []*domain.UserAccount
	for rows.Next() {
		ua := &domain.UserAccount{}
		if err := rows.Scan(&ua.ID, &ua.UserID, &ua.AccountID, &ua.Role, &ua.IsDefault, &ua.CreatedAt,
			&ua.AccountName, &ua.AccountSlug, &ua.RoleID, &ua.RoleName, &ua.Permissions); err != nil {
			return nil, err
		}
		accounts = append(accounts, ua)
	}
	return accounts, nil
}

func (r *UserAccountRepository) Exists(ctx context.Context, userID, accountID uuid.UUID) (bool, error) {
	var count int
	err := r.db.QueryRow(ctx, `SELECT COUNT(*) FROM user_accounts WHERE user_id = $1 AND account_id = $2`, userID, accountID).Scan(&count)
	return count > 0, err
}

func (r *UserAccountRepository) CountByUserID(ctx context.Context, userID uuid.UUID) (int, error) {
	var count int
	err := r.db.QueryRow(ctx, `SELECT COUNT(*) FROM user_accounts ua JOIN accounts a ON a.id=ua.account_id WHERE ua.user_id=$1 AND a.is_active`, userID).Scan(&count)
	return count, err
}

// NormalizeForUserWithAuthorityImpact keeps the legacy users.account_id in
// sync with the default assignment and returns the exact committed accounts.
// Callers must publish that effect even if later login work fails.
func (r *UserAccountRepository) NormalizeForUserWithAuthorityImpact(ctx context.Context, userID uuid.UUID) (*WhiteboardAuthorityMutationEffect, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := lockUserAuthorityTx(ctx, tx, userID); err != nil {
		return nil, err
	}
	affectedAccountIDs, err := normalizeUserAccountsTx(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	for _, accountID := range affectedAccountIDs {
		if err := bumpAllWhiteboardAccessRevisionTx(ctx, tx, accountID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &WhiteboardAuthorityMutationEffect{
		AccountIDs: canonicalAuthorityUUIDs(affectedAccountIDs),
		UserIDs:    []uuid.UUID{userID},
	}, nil
}

func normalizeUserAccountsTx(ctx context.Context, tx pgx.Tx, userID uuid.UUID) ([]uuid.UUID, error) {
	insertResult, err := tx.Exec(ctx, `
		INSERT INTO user_accounts (user_id, account_id, role, is_default)
		SELECT id, account_id, COALESCE(NULLIF(role, ''), 'agent'), TRUE
		FROM users
		WHERE id = $1
		  AND account_id IS NOT NULL
		  AND NOT EXISTS (
		  	SELECT 1 FROM user_accounts existing WHERE existing.user_id = users.id
		  )
		ON CONFLICT (user_id, account_id) DO NOTHING
	`, userID)
	if err != nil {
		return nil, err
	}

	if _, err := tx.Exec(ctx, `
		WITH preferred AS (
			SELECT ua.id
			FROM user_accounts ua
			JOIN users u ON u.id = ua.user_id
			WHERE ua.user_id = $1
			ORDER BY ua.is_default DESC, (ua.account_id = u.account_id) DESC, ua.created_at ASC, ua.id ASC
			LIMIT 1
		)
		UPDATE user_accounts ua
		SET is_default = (ua.id = (SELECT id FROM preferred))
		WHERE ua.user_id = $1
	`, userID); err != nil {
		return nil, err
	}

	var currentAccountID, nextAccountID uuid.UUID
	var currentRole, nextRole string
	var currentAdmin, currentSuperAdmin, nextAdmin, nextSuperAdmin bool
	err = tx.QueryRow(ctx, `SELECT account_user.account_id,account_user.role,
		account_user.is_admin,account_user.is_super_admin,
		chosen.account_id,chosen.role,
		CASE WHEN account_user.is_super_admin THEN TRUE ELSE chosen.role IN ('admin','super_admin') END,
		account_user.is_super_admin
		FROM users account_user
		JOIN LATERAL (
			SELECT membership.account_id,COALESCE(NULLIF(membership.role,''),'agent') AS role
			FROM user_accounts membership
			WHERE membership.user_id=account_user.id AND membership.is_default
			ORDER BY membership.created_at,membership.id LIMIT 1
		) chosen ON TRUE
		WHERE account_user.id=$1`, userID).Scan(
		&currentAccountID, &currentRole, &currentAdmin, &currentSuperAdmin,
		&nextAccountID, &nextRole, &nextAdmin, &nextSuperAdmin,
	)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	globalAuthorityChanged := err == nil && (currentAccountID != nextAccountID || currentRole != nextRole ||
		currentAdmin != nextAdmin || currentSuperAdmin != nextSuperAdmin)
	affectedAccountIDs := make([]uuid.UUID, 0)
	if insertResult.RowsAffected() > 0 || globalAuthorityChanged {
		accountRows, queryErr := tx.Query(ctx, `SELECT account_id FROM user_accounts
			WHERE user_id=$1 ORDER BY account_id FOR SHARE`, userID)
		if queryErr != nil {
			return nil, queryErr
		}
		for accountRows.Next() {
			var accountID uuid.UUID
			if scanErr := accountRows.Scan(&accountID); scanErr != nil {
				accountRows.Close()
				return nil, scanErr
			}
			affectedAccountIDs = append(affectedAccountIDs, accountID)
		}
		if rowsErr := accountRows.Err(); rowsErr != nil {
			accountRows.Close()
			return nil, rowsErr
		}
		accountRows.Close()
	}
	if err == nil && globalAuthorityChanged {
		if _, err := tx.Exec(ctx, `UPDATE users SET account_id=$2,role=$3,is_admin=$4,is_super_admin=$5,updated_at=NOW()
			WHERE id=$1`, userID, nextAccountID, nextRole, nextAdmin, nextSuperAdmin); err != nil {
			return nil, err
		}
	}
	return affectedAccountIDs, nil
}

func (r *UserAccountRepository) AssignAndNormalize(ctx context.Context, ua *domain.UserAccount) (*WhiteboardAuthorityMutationEffect, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := lockRoleAuthorityReferenceTx(ctx, tx, ua.RoleID); err != nil {
		return nil, err
	}
	if err := lockUserAuthorityTx(ctx, tx, ua.UserID); err != nil {
		return nil, err
	}
	if err := assignUserAccountTx(ctx, tx, ua); err != nil {
		return nil, err
	}
	normalizedAccountIDs, err := normalizeUserAccountsTx(ctx, tx, ua.UserID)
	if err != nil {
		return nil, err
	}
	affectedAccountIDs := canonicalAuthorityUUIDs([]uuid.UUID{ua.AccountID}, normalizedAccountIDs)
	for _, accountID := range affectedAccountIDs {
		if err := bumpAllWhiteboardAccessRevisionTx(ctx, tx, accountID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &WhiteboardAuthorityMutationEffect{AccountIDs: affectedAccountIDs, UserIDs: []uuid.UUID{ua.UserID}}, nil
}

func assignUserAccountTx(ctx context.Context, tx pgx.Tx, ua *domain.UserAccount) error {
	if ua.IsDefault {
		if _, err := tx.Exec(ctx, `UPDATE user_accounts SET is_default = FALSE WHERE user_id = $1`, ua.UserID); err != nil {
			return err
		}
	}
	err := tx.QueryRow(ctx, `
		INSERT INTO user_accounts (user_id, account_id, role, role_id, is_default)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (user_id, account_id) DO UPDATE SET
			role = EXCLUDED.role,
			role_id = EXCLUDED.role_id,
			is_default = CASE WHEN EXCLUDED.is_default THEN TRUE ELSE user_accounts.is_default END
		RETURNING id, created_at
	`, ua.UserID, ua.AccountID, ua.Role, ua.RoleID, ua.IsDefault).Scan(&ua.ID, &ua.CreatedAt)
	if err != nil {
		return err
	}
	return nil
}

// GetUserPermissions returns the permissions slice for a user in a given account
// Returns empty slice if no role is assigned
func (r *UserAccountRepository) GetUserPermissions(ctx context.Context, userID, accountID uuid.UUID) ([]string, error) {
	var permissions []string
	err := r.db.QueryRow(ctx, `
		SELECT COALESCE(ro.permissions, '{}')
		FROM user_accounts ua
		LEFT JOIN roles ro ON ro.id = ua.role_id
		WHERE ua.user_id = $1 AND ua.account_id = $2
	`, userID, accountID).Scan(&permissions)
	if err != nil {
		return []string{}, nil
	}
	if permissions == nil {
		permissions = []string{}
	}
	return permissions, nil
}

func (r *UserAccountRepository) RemoveWithActorAndNormalize(ctx context.Context, userID, accountID, actorID uuid.UUID) (*WhiteboardAuthorityMutationEffect, error) {
	return r.removeAndNormalize(ctx, userID, accountID, &actorID)
}

func (r *UserAccountRepository) RemoveAndNormalize(ctx context.Context, userID, accountID uuid.UUID) (*WhiteboardAuthorityMutationEffect, error) {
	return r.removeAndNormalize(ctx, userID, accountID, nil)
}

func (r *UserAccountRepository) removeAndNormalize(ctx context.Context, userID, accountID uuid.UUID, actorID *uuid.UUID) (*WhiteboardAuthorityMutationEffect, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := lockUserAuthorityTx(ctx, tx, userID); err != nil {
		return nil, err
	}
	var membershipExists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM user_accounts WHERE user_id=$1 AND account_id=$2)`,
		userID, accountID).Scan(&membershipExists); err != nil {
		return nil, err
	}
	if !membershipExists {
		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}
		return &WhiteboardAuthorityMutationEffect{}, nil
	}
	var membershipCount int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM user_accounts WHERE user_id=$1`, userID).Scan(&membershipCount); err != nil {
		return nil, err
	}
	if membershipCount <= 1 {
		return nil, fmt.Errorf("el usuario debe conservar al menos una cuenta asignada")
	}
	if err := removeTaskMembershipACLTx(ctx, tx, accountID, userID, actorID); err != nil {
		return nil, err
	}
	normalizedAccountIDs, err := normalizeUserAccountsTx(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	for _, normalizedAccountID := range normalizedAccountIDs {
		if err := bumpAllWhiteboardAccessRevisionTx(ctx, tx, normalizedAccountID); err != nil {
			return nil, err
		}
	}
	affectedAccountIDs := canonicalAuthorityUUIDs([]uuid.UUID{accountID}, normalizedAccountIDs)
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &WhiteboardAuthorityMutationEffect{AccountIDs: affectedAccountIDs, UserIDs: []uuid.UUID{userID}}, nil
}

// AccountRepository handles account data access
type AccountRepository struct {
	db *pgxpool.Pool
}

func (r *AccountRepository) GetAll(ctx context.Context) ([]*domain.Account, error) {
	rows, err := r.db.Query(ctx, `
			SELECT a.id, a.name, COALESCE(a.slug, ''), COALESCE(s.plan_code, a.plan), a.max_devices,
				a.max_users_override, a.session_idle_timeout_minutes, `+trustedSessionIdleSQL+`,
				COALESCE(a.max_users_override, NULLIF(regexp_replace(pe.value_json #>> '{}', '[^0-9-]', '', 'g'), '')::int, 0) AS max_users_effective,
				COALESCE(a.storage_limit_bytes, 0), COALESCE(a.is_active, true), COALESCE(a.kommo_enabled, false), a.created_at, a.updated_at,
			COALESCE(s.status, 'active'), s.trial_ends_at, s.current_period_end, s.grace_ends_at,
			(SELECT COUNT(*) FROM user_accounts WHERE account_id = a.id) as user_count,
			(SELECT COUNT(*) FROM devices WHERE account_id = a.id) as device_count,
			(SELECT COUNT(*) FROM chats WHERE account_id = a.id) as chat_count
		FROM accounts a
		LEFT JOIN subscriptions s ON s.account_id = a.id
		LEFT JOIN plan_entitlements pe ON pe.plan_code = COALESCE(s.plan_code, a.plan) AND pe.key = 'max_users'
		ORDER BY a.created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var accounts []*domain.Account
	for rows.Next() {
		a := &domain.Account{}
		if err := rows.Scan(&a.ID, &a.Name, &a.Slug, &a.Plan, &a.MaxDevices, &a.MaxUsersOverride, &a.SessionIdleTimeoutMinutes, &a.TrustedSessionIdleMinutes, &a.MaxUsersEffective, &a.StorageLimitBytes, &a.IsActive, &a.KommoEnabled, &a.CreatedAt, &a.UpdatedAt,
			&a.SubscriptionStatus, &a.TrialEndsAt, &a.CurrentPeriodEnd, &a.GraceEndsAt,
			&a.UserCount, &a.DeviceCount, &a.ChatCount); err != nil {
			return nil, err
		}
		accounts = append(accounts, a)
	}
	return accounts, nil
}

func (r *AccountRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Account, error) {
	a := &domain.Account{}
	err := r.db.QueryRow(ctx, `
			SELECT a.id, a.name, COALESCE(a.slug, ''), COALESCE(s.plan_code, a.plan), a.max_devices,
				a.max_users_override, a.session_idle_timeout_minutes, `+trustedSessionIdleSQL+`,
				COALESCE(a.max_users_override, NULLIF(regexp_replace(pe.value_json #>> '{}', '[^0-9-]', '', 'g'), '')::int, 0) AS max_users_effective,
				COALESCE(a.storage_limit_bytes, 0), COALESCE(a.is_active, true), COALESCE(a.kommo_enabled, false), a.default_incoming_stage_id, a.created_at, a.updated_at,
			COALESCE(s.status, 'active'), s.trial_ends_at, s.current_period_end, s.grace_ends_at,
			(SELECT COUNT(*) FROM user_accounts WHERE account_id = a.id) as user_count,
			(SELECT COUNT(*) FROM devices WHERE account_id = a.id) as device_count,
			(SELECT COUNT(*) FROM chats WHERE account_id = a.id) as chat_count,
			a.google_email, a.google_contact_group_id, a.google_connected_at, COALESCE(a.google_sync_limit, 20000)
		FROM accounts a
		LEFT JOIN subscriptions s ON s.account_id = a.id
		LEFT JOIN plan_entitlements pe ON pe.plan_code = COALESCE(s.plan_code, a.plan) AND pe.key = 'max_users'
		WHERE a.id = $1
		`, id).Scan(&a.ID, &a.Name, &a.Slug, &a.Plan, &a.MaxDevices, &a.MaxUsersOverride, &a.SessionIdleTimeoutMinutes, &a.TrustedSessionIdleMinutes, &a.MaxUsersEffective, &a.StorageLimitBytes, &a.IsActive, &a.KommoEnabled, &a.DefaultIncomingStageID, &a.CreatedAt, &a.UpdatedAt,
		&a.SubscriptionStatus, &a.TrialEndsAt, &a.CurrentPeriodEnd, &a.GraceEndsAt,
		&a.UserCount, &a.DeviceCount, &a.ChatCount,
		&a.GoogleEmail, &a.GoogleContactGroupID, &a.GoogleConnectedAt, &a.GoogleSyncLimit)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return a, err
}

// IsActive is the lightweight tenant-lifecycle gate used by high-frequency
// authorization checks. A missing account is indistinguishable from an
// inactive one at this boundary and therefore cannot authorize data access.
func (r *AccountRepository) IsActive(ctx context.Context, id uuid.UUID) (bool, error) {
	var active bool
	err := r.db.QueryRow(ctx, `SELECT COALESCE(is_active,TRUE) FROM accounts WHERE id=$1`, id).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return active, err
}

func (r *AccountRepository) Create(ctx context.Context, a *domain.Account) error {
	return r.db.QueryRow(ctx, `
		INSERT INTO accounts (name, slug, plan, max_devices, max_users_override, storage_limit_bytes, is_active)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, created_at, updated_at
	`, a.Name, a.Slug, a.Plan, a.MaxDevices, a.MaxUsersOverride, a.StorageLimitBytes, a.IsActive).Scan(&a.ID, &a.CreatedAt, &a.UpdatedAt)
}

func (r *AccountRepository) Update(ctx context.Context, a *domain.Account) error {
	_, err := r.db.Exec(ctx, `
		UPDATE accounts SET name = $2, slug = $3, plan = $4, max_devices = $5, max_users_override = $6, storage_limit_bytes = $7, kommo_enabled = $8, updated_at = NOW()
		WHERE id = $1
	`, a.ID, a.Name, a.Slug, a.Plan, a.MaxDevices, a.MaxUsersOverride, a.StorageLimitBytes, a.KommoEnabled)
	return err
}

func (r *AccountRepository) ToggleActive(ctx context.Context, id uuid.UUID) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	result, err := tx.Exec(ctx, `UPDATE accounts SET is_active=NOT COALESCE(is_active,TRUE),updated_at=NOW() WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	if err := bumpAllWhiteboardAccessRevisionTx(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *AccountRepository) Delete(ctx context.Context, id uuid.UUID) error {
	_, err := r.db.Exec(ctx, `DELETE FROM accounts WHERE id = $1`, id)
	return err
}

// DeviceRepository handles device data access
type DeviceRepository struct {
	db *pgxpool.Pool
}

func deviceCapabilities(device *domain.Device) string {
	if device == nil || len(device.Capabilities) == 0 {
		return "[]"
	}
	return string(device.Capabilities)
}

func (r *DeviceRepository) Create(ctx context.Context, device *domain.Device) error {
	capabilities := deviceCapabilities(device)
	return r.db.QueryRow(ctx, `
		INSERT INTO devices (
			account_id, name, status, provider, phone, waba_id, phone_number_id, api_display_phone,
			api_webhook_status, api_billing_status, api_sending_enabled, api_templates_enabled, capabilities
		)
		VALUES (
			$1, $2, COALESCE($3::text, 'disconnected'), COALESCE(NULLIF($4::text, ''), 'whatsapp_web'), $5, $6, $7, $8,
			COALESCE(NULLIF($9::text, ''), 'not_configured'), COALESCE(NULLIF($10::text, ''), 'not_configured'), $11, $12, $13::jsonb
		)
		RETURNING id, account_id, name, phone, jid, status, qr_code, receive_messages, provider, waba_id,
			phone_number_id, api_display_phone, api_webhook_status, api_billing_status, api_sending_enabled,
			api_templates_enabled, capabilities, last_seen_at, created_at, updated_at
	`, device.AccountID, device.Name, device.Status, device.Provider, device.Phone, device.WABAID, device.PhoneNumberID,
		device.APIDisplayPhone, device.APIWebhookStatus, device.APIBillingStatus, device.APISendingEnabled,
		device.APITemplatesEnabled, capabilities).Scan(
		&device.ID, &device.AccountID, &device.Name, &device.Phone, &device.JID,
		&device.Status, &device.QRCode, &device.ReceiveMessages, &device.Provider, &device.WABAID,
		&device.PhoneNumberID, &device.APIDisplayPhone, &device.APIWebhookStatus, &device.APIBillingStatus,
		&device.APISendingEnabled, &device.APITemplatesEnabled, &device.Capabilities, &device.LastSeenAt,
		&device.CreatedAt, &device.UpdatedAt,
	)
}

func (r *DeviceRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Device, error) {
	device := &domain.Device{}
	err := r.db.QueryRow(ctx, `
		SELECT id, account_id, name, phone, jid, status, qr_code, receive_messages, provider, waba_id,
			phone_number_id, api_display_phone, api_webhook_status, api_billing_status, api_sending_enabled,
			api_templates_enabled, capabilities, last_seen_at, created_at, updated_at,
			delete_operation_id,delete_phase,delete_attempts,delete_next_attempt_at,delete_last_error_code,
			delete_requested_at,COALESCE(delete_lease_until>NOW(),FALSE)
		FROM devices WHERE id = $1
	`, id).Scan(
		&device.ID, &device.AccountID, &device.Name, &device.Phone, &device.JID,
		&device.Status, &device.QRCode, &device.ReceiveMessages, &device.Provider, &device.WABAID,
		&device.PhoneNumberID, &device.APIDisplayPhone, &device.APIWebhookStatus, &device.APIBillingStatus,
		&device.APISendingEnabled, &device.APITemplatesEnabled, &device.Capabilities, &device.LastSeenAt,
		&device.CreatedAt, &device.UpdatedAt,
		&device.DeletionOperationID, &device.DeletionPhase, &device.DeletionAttempts, &device.DeletionNextRetryAt, &device.DeletionErrorCode,
		&device.DeletionRequestedAt, &device.DeletionWorking,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	device.HydrateDeletion()
	return device, err
}

func (r *DeviceRepository) GetByAccountID(ctx context.Context, accountID uuid.UUID) ([]*domain.Device, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, account_id, name, phone, jid, status, qr_code, receive_messages, provider, waba_id,
			phone_number_id, api_display_phone, api_webhook_status, api_billing_status, api_sending_enabled,
			api_templates_enabled, capabilities, last_seen_at, created_at, updated_at,
			delete_operation_id,delete_phase,delete_attempts,delete_next_attempt_at,delete_last_error_code,
			delete_requested_at,COALESCE(delete_lease_until>NOW(),FALSE)
		FROM devices WHERE account_id = $1 ORDER BY created_at DESC
	`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var devices []*domain.Device
	for rows.Next() {
		device := &domain.Device{}
		if err := rows.Scan(
			&device.ID, &device.AccountID, &device.Name, &device.Phone, &device.JID,
			&device.Status, &device.QRCode, &device.ReceiveMessages, &device.Provider, &device.WABAID,
			&device.PhoneNumberID, &device.APIDisplayPhone, &device.APIWebhookStatus, &device.APIBillingStatus,
			&device.APISendingEnabled, &device.APITemplatesEnabled, &device.Capabilities, &device.LastSeenAt,
			&device.CreatedAt, &device.UpdatedAt,
			&device.DeletionOperationID, &device.DeletionPhase, &device.DeletionAttempts, &device.DeletionNextRetryAt, &device.DeletionErrorCode,
			&device.DeletionRequestedAt, &device.DeletionWorking,
		); err != nil {
			return nil, err
		}
		device.HydrateDeletion()
		devices = append(devices, device)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return devices, nil
}

func (r *DeviceRepository) GetAll(ctx context.Context) ([]*domain.Device, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, account_id, name, phone, jid, status, qr_code, receive_messages, provider, waba_id,
			phone_number_id, api_display_phone, api_webhook_status, api_billing_status, api_sending_enabled,
			api_templates_enabled, capabilities, last_seen_at, created_at, updated_at,
			delete_operation_id,delete_phase,delete_attempts,delete_next_attempt_at,delete_last_error_code,
			delete_requested_at,COALESCE(delete_lease_until>NOW(),FALSE)
		FROM devices ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var devices []*domain.Device
	for rows.Next() {
		device := &domain.Device{}
		if err := rows.Scan(
			&device.ID, &device.AccountID, &device.Name, &device.Phone, &device.JID,
			&device.Status, &device.QRCode, &device.ReceiveMessages, &device.Provider, &device.WABAID,
			&device.PhoneNumberID, &device.APIDisplayPhone, &device.APIWebhookStatus, &device.APIBillingStatus,
			&device.APISendingEnabled, &device.APITemplatesEnabled, &device.Capabilities, &device.LastSeenAt,
			&device.CreatedAt, &device.UpdatedAt,
			&device.DeletionOperationID, &device.DeletionPhase, &device.DeletionAttempts, &device.DeletionNextRetryAt, &device.DeletionErrorCode,
			&device.DeletionRequestedAt, &device.DeletionWorking,
		); err != nil {
			return nil, err
		}
		device.HydrateDeletion()
		devices = append(devices, device)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return devices, nil
}

func (r *DeviceRepository) UpdateStatus(ctx context.Context, accountID, id uuid.UUID, status string) error {
	// Even a new "connecting" attempt invalidates the previous challenge.
	ct, err := r.db.Exec(ctx, `UPDATE devices SET status=$3, qr_code=NULL, updated_at=NOW()
		WHERE account_id=$1 AND id=$2 AND delete_operation_id IS NULL`, accountID, id, status)
	if err == nil && ct.RowsAffected() == 0 {
		return r.Active(ctx, accountID, id)
	}
	return err
}

func (r *DeviceRepository) UpdateJID(ctx context.Context, id uuid.UUID, jid, phone string) error {
	return r.BindSession(ctx, id, jid, phone)
}

func (r *DeviceRepository) UpdateName(ctx context.Context, id uuid.UUID, name string) error {
	ct, err := r.db.Exec(ctx, `UPDATE devices SET name = $1, updated_at = NOW() WHERE id = $2 AND delete_operation_id IS NULL`, name, id)
	if err == nil && ct.RowsAffected() == 0 {
		return r.Active(ctx, uuid.Nil, id)
	}
	return err
}

func (r *DeviceRepository) UpdateReceiveMessages(ctx context.Context, id uuid.UUID, receive bool) error {
	ct, err := r.db.Exec(ctx, `UPDATE devices SET receive_messages = $1, updated_at = NOW() WHERE id = $2 AND delete_operation_id IS NULL`, receive, id)
	if err == nil && ct.RowsAffected() == 0 {
		return r.Active(ctx, uuid.Nil, id)
	}
	return err
}

func (r *DeviceRepository) UpdateCloudAPIConfig(ctx context.Context, id uuid.UUID, device *domain.Device) error {
	capabilities := deviceCapabilities(device)
	_, err := r.db.Exec(ctx, `
		UPDATE devices SET
			phone = $2,
			waba_id = $3,
			phone_number_id = $4,
			api_display_phone = $5,
			api_webhook_status = COALESCE(NULLIF($6::text, ''), 'not_configured'),
			api_billing_status = COALESCE(NULLIF($7::text, ''), 'not_configured'),
			api_sending_enabled = $8,
			api_templates_enabled = $9,
			capabilities = $10::jsonb,
			updated_at = NOW()
		WHERE id = $1
	`, id, device.Phone, device.WABAID, device.PhoneNumberID, device.APIDisplayPhone,
		device.APIWebhookStatus, device.APIBillingStatus, device.APISendingEnabled,
		device.APITemplatesEnabled, capabilities)
	return err
}

func (r *DeviceRepository) UpdateQRCode(ctx context.Context, accountID, id uuid.UUID, qrCode string) error {
	ct, err := r.db.Exec(ctx, `UPDATE devices SET qr_code=$3, updated_at=NOW()
		WHERE account_id=$1 AND id=$2 AND delete_operation_id IS NULL AND status='connecting'`, accountID, id, qrCode)
	if err == nil && ct.RowsAffected() == 0 {
		return ErrDeviceSessionConflict
	}
	return err
}

// ChatRepository handles chat data access
type ChatRepository struct {
	db *pgxpool.Pool
}

var (
	ErrChatContactConflict     = errors.New("chat already belongs to another contact")
	ErrContactIdentityConflict = errors.New("WhatsApp identity belongs to another contact")
)

func (r *ChatRepository) GetOrCreate(ctx context.Context, accountID, deviceID uuid.UUID, jid, name string) (*domain.Chat, error) {
	return r.getOrCreate(ctx, accountID, deviceID, jid, name, false)
}

// GetOrCreateFromMessage accepts a WhatsApp Web sender's push name. It may
// initialize an empty private chat or Contact name, never rename either one.
func (r *ChatRepository) GetOrCreateFromMessage(ctx context.Context, accountID, deviceID uuid.UUID, jid, pushName string) (*domain.Chat, error) {
	return r.getOrCreate(ctx, accountID, deviceID, jid, pushName, true)
}

func (r *ChatRepository) getOrCreate(ctx context.Context, accountID, deviceID uuid.UUID, jid, name string, preserveNames bool) (*domain.Chat, error) {
	if domain.IsGroupJID(jid) {
		return r.GetOrCreateGroup(ctx, accountID, deviceID, jid, name)
	}
	if preserveNames {
		name = strings.TrimSpace(name)
	}
	opts := privatePeerOptions{wantChat: true, preserveNames: preserveNames}
	if result, handled, err := createVerifiedPrivatePeer(ctx, r.db, accountID, deviceID, jid, name, name, opts); handled {
		if err != nil {
			return nil, err
		}
		return result.chat, nil
	}
	if strings.TrimSpace(jid) == "" {
		return nil, fmt.Errorf("chat jid is required")
	}
	channelKey, err := r.channelKeyForDevice(ctx, accountID, deviceID)
	if err != nil {
		return nil, err
	}
	phone := phoneFromJID(jid)
	isGroup := strings.HasSuffix(jid, "@g.us")
	if !isGroup {
		if aliasContactID, err := findContactAliasID(ctx, r.db, accountID, jid, phone); err != nil {
			return nil, err
		} else if aliasContactID != nil {
			conflict, err := contactIdentityConflictsWithOwner(ctx, r.db, accountID, *aliasContactID, jid, phone)
			if err != nil {
				return nil, err
			}
			if conflict {
				return nil, ErrContactIdentityConflict
			}
			if _, err := r.db.Exec(ctx, `
				UPDATE contacts
				SET device_id = COALESCE(device_id, $2),
				    name = CASE WHEN $6::bool AND BTRIM(name)<>'' THEN name ELSE COALESCE(NULLIF($3::text, ''), name) END,
				    push_name = COALESCE(NULLIF($3::text, ''), push_name),
				    phone = COALESCE(NULLIF(phone, ''), NULLIF($4, '')),
				    updated_at = NOW()
				WHERE account_id = $1 AND id = $5
			`, accountID, deviceID, name, phone, *aliasContactID, preserveNames); err != nil {
				return nil, err
			}
			chat := &domain.Chat{}
			err = r.db.QueryRow(ctx, `
				INSERT INTO chats (account_id, device_id, contact_id, jid, name, channel_key)
				VALUES ($1, $2, $3, $4, $5, $6)
				ON CONFLICT (account_id, channel_key, jid) DO UPDATE SET
					device_id = EXCLUDED.device_id,
					contact_id = EXCLUDED.contact_id,
					name = CASE WHEN $7::bool AND BTRIM(chats.name)<>'' THEN chats.name ELSE COALESCE(NULLIF(EXCLUDED.name,''), chats.name) END,
					updated_at = NOW()
				RETURNING id, account_id, device_id, contact_id, jid, name, last_message, last_message_at,
				          unread_count, is_archived, is_pinned, created_at, updated_at
			`, accountID, deviceID, *aliasContactID, jid, name, channelKey, preserveNames).Scan(
				&chat.ID, &chat.AccountID, &chat.DeviceID, &chat.ContactID, &chat.JID, &chat.Name,
				&chat.LastMessage, &chat.LastMessageAt, &chat.UnreadCount, &chat.IsArchived,
				&chat.IsPinned, &chat.CreatedAt, &chat.UpdatedAt,
			)
			if err == nil {
				setChatIdentityState(chat)
				if _, suppressionErr := applyDurableSuppressionToContact(ctx, r.db, accountID, *aliasContactID); suppressionErr != nil {
					return nil, suppressionErr
				}
			}
			return chat, err
		}
	}
	chat := &domain.Chat{}
	err = r.db.QueryRow(ctx, `
		WITH contact AS (
			INSERT INTO contacts (account_id, device_id, jid, phone, name, push_name, is_group)
			VALUES ($1, $2, $3, $5, $4, $4, $6)
			ON CONFLICT (account_id, jid) DO UPDATE SET
				device_id = COALESCE(contacts.device_id, EXCLUDED.device_id),
				name = CASE WHEN $8::bool AND BTRIM(contacts.name)<>'' THEN contacts.name ELSE COALESCE(NULLIF(EXCLUDED.name,''), contacts.name) END,
				push_name = COALESCE(NULLIF(EXCLUDED.push_name, ''), contacts.push_name),
				phone = COALESCE(NULLIF(EXCLUDED.phone, ''), contacts.phone),
				updated_at = NOW()
			RETURNING id, (xmax = 0) AS created
		), upserted_chat AS (
			INSERT INTO chats (account_id, device_id, contact_id, jid, name, channel_key)
			SELECT $1, $2, contact.id, $3, $4, $7 FROM contact
			ON CONFLICT (account_id, channel_key, jid) DO UPDATE SET
				device_id = EXCLUDED.device_id,
				contact_id = COALESCE(chats.contact_id, EXCLUDED.contact_id),
				name = CASE WHEN $8::bool AND BTRIM(chats.name)<>'' THEN chats.name ELSE COALESCE(NULLIF(EXCLUDED.name,''), chats.name) END
			RETURNING id, account_id, device_id, contact_id, jid, name, last_message, last_message_at,
			          unread_count, is_archived, is_pinned, created_at, updated_at
		)
		SELECT upserted_chat.id, upserted_chat.account_id, upserted_chat.device_id,
		       upserted_chat.contact_id, upserted_chat.jid, upserted_chat.name,
		       upserted_chat.last_message, upserted_chat.last_message_at,
		       upserted_chat.unread_count, upserted_chat.is_archived,
		       upserted_chat.is_pinned, upserted_chat.created_at, upserted_chat.updated_at,
		       contact.created
		FROM upserted_chat
		CROSS JOIN contact
	`, accountID, deviceID, jid, name, phone, isGroup, channelKey, preserveNames).Scan(
		&chat.ID, &chat.AccountID, &chat.DeviceID, &chat.ContactID, &chat.JID, &chat.Name,
		&chat.LastMessage, &chat.LastMessageAt, &chat.UnreadCount, &chat.IsArchived,
		&chat.IsPinned, &chat.CreatedAt, &chat.UpdatedAt, &chat.ContactCreated,
	)
	if err == nil && !isGroup && chat.ContactID != nil {
		setChatIdentityState(chat)
		if _, suppressionErr := applyDurableSuppressionToContact(ctx, r.db, accountID, *chat.ContactID); suppressionErr != nil {
			return nil, suppressionErr
		}
	}
	return chat, err
}

func (r *ChatRepository) channelKeyForDevice(ctx context.Context, accountID, deviceID uuid.UUID) (string, error) {
	return deviceChatChannel(ctx, r.db, accountID, deviceID)
}

type companionSessionKey struct{}

// Inbound provider events carry the originating session through all nested writes.
// A delayed event from a previous pairing must never attach to the new line.
func WithCompanionSession(ctx context.Context, fingerprint string) context.Context {
	return context.WithValue(ctx, companionSessionKey{}, fingerprint)
}

func deviceChatChannel(ctx context.Context, db contactIdentityQuerier, accountID, deviceID uuid.UUID) (string, error) {
	var channel string
	fingerprint, scoped := ctx.Value(companionSessionKey{}).(string)
	if scoped && fingerprint == "" {
		return "", ErrChatBindingChanged
	}
	err := db.QueryRow(ctx, `SELECT key FROM clarin_device_chat_channel($1,$2) key WHERE key IS NOT NULL
	 AND ($3::text='' OR EXISTS(SELECT 1 FROM whatsapp_device_owner_epochs e WHERE e.account_id=$1 AND e.device_id=$2 AND e.ended_at IS NULL AND e.session_fingerprint=$3))`, accountID, deviceID, fingerprint).Scan(&channel)
	return channel, err
}

// GetOrCreateForContact creates the canonical WhatsApp chat while preserving an
// explicitly selected Contact as its parent. The handler validates that the
// verified phone belongs to this Contact before calling this method. Aliases
// are written in the same transaction so a later inbound message cannot create
// a second Contact for the canonical WhatsApp JID.
func (r *ChatRepository) GetOrCreateForContact(ctx context.Context, accountID, deviceID, contactID uuid.UUID, jid, phone, name string) (*domain.Chat, error) {
	if strings.TrimSpace(jid) == "" {
		return nil, fmt.Errorf("chat jid is required")
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	var contactExists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM contacts WHERE id=$1 AND account_id=$2 AND is_group=FALSE)`, contactID, accountID).Scan(&contactExists); err != nil {
		return nil, err
	}
	if !contactExists {
		return nil, pgx.ErrNoRows
	}
	channelKey, err := deviceChatChannel(ctx, tx, accountID, deviceID)
	if err != nil {
		return nil, err
	}

	if chat, handled, err := reuseVerifiedPrivateChatForContact(ctx, tx, accountID, deviceID, contactID, jid, name); handled {
		if err != nil {
			return nil, err
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}
		if err := r.HydratePrivatePeerIdentity(ctx, accountID, []*domain.Chat{chat}); err != nil {
			return nil, err
		}
		return chat, nil
	}

	aliases := []struct {
		kind       string
		value      string
		normalized string
	}{
		{kind: "jid", value: strings.TrimSpace(jid), normalized: strings.ToLower(strings.TrimSpace(jid))},
		{kind: "phone", value: strings.TrimSpace(phone), normalized: normalizeAliasValue("phone", phone)},
	}
	for _, alias := range aliases {
		if alias.normalized == "" {
			continue
		}
		var ownerID uuid.UUID
		err := tx.QueryRow(ctx, `
			SELECT contact_id FROM contact_aliases
			WHERE account_id=$1 AND alias_type=$2 AND normalized_value=$3
		`, accountID, alias.kind, alias.normalized).Scan(&ownerID)
		if err != nil && err != pgx.ErrNoRows {
			return nil, err
		}
		if err == nil && ownerID != contactID {
			return nil, ErrContactIdentityConflict
		}
		if err == pgx.ErrNoRows {
			if _, err := tx.Exec(ctx, `
				INSERT INTO contact_aliases (account_id, contact_id, alias_type, alias_value, normalized_value)
				VALUES ($1,$2,$3,$4,$5)
				ON CONFLICT (account_id, alias_type, normalized_value) DO NOTHING
			`, accountID, contactID, alias.kind, alias.value, alias.normalized); err != nil {
				return nil, err
			}
		}
	}

	chat := &domain.Chat{}
	err = tx.QueryRow(ctx, `
		INSERT INTO chats (account_id, device_id, contact_id, jid, name, channel_key)
		VALUES ($1,$2,$3,$4,NULLIF($5,''),$6)
		ON CONFLICT (account_id, channel_key, jid) DO UPDATE SET
			device_id=EXCLUDED.device_id,
			contact_id=COALESCE(chats.contact_id, EXCLUDED.contact_id),
			name=COALESCE(NULLIF(EXCLUDED.name,''), chats.name),
			updated_at=NOW()
		RETURNING id, account_id, device_id, contact_id, jid, name, last_message, last_message_at,
		          unread_count, is_archived, is_pinned, created_at, updated_at
	`, accountID, deviceID, contactID, jid, name, channelKey).Scan(
		&chat.ID, &chat.AccountID, &chat.DeviceID, &chat.ContactID, &chat.JID, &chat.Name,
		&chat.LastMessage, &chat.LastMessageAt, &chat.UnreadCount, &chat.IsArchived,
		&chat.IsPinned, &chat.CreatedAt, &chat.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if chat.ContactID == nil || *chat.ContactID != contactID {
		return nil, ErrChatContactConflict
	}
	setChatIdentityState(chat)
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return chat, nil
}

func linkChatContactTx(ctx context.Context, tx pgx.Tx, accountID, chatID, contactID uuid.UUID) error {
	var jid string
	var deviceID, currentContactID *uuid.UUID
	if err := tx.QueryRow(ctx, `
		SELECT jid, device_id, contact_id
		FROM chats
		WHERE id=$1 AND account_id=$2
		FOR UPDATE
	`, chatID, accountID).Scan(&jid, &deviceID, &currentContactID); err != nil {
		return err
	}
	var isGroup bool
	if err := tx.QueryRow(ctx, `
		SELECT is_group FROM contacts
		WHERE id=$1 AND account_id=$2
		FOR UPDATE
	`, contactID, accountID).Scan(&isGroup); err != nil {
		return err
	}
	if isGroup {
		return pgx.ErrNoRows
	}
	if currentContactID != nil && *currentContactID != contactID {
		return ErrChatContactConflict
	}

	normalizedJID := strings.ToLower(strings.TrimSpace(jid))
	phone := phoneFromJID(jid)
	normalizedPhone := normalizeAliasValue("phone", phone)
	var conflictingContactID uuid.UUID
	conflictErr := tx.QueryRow(ctx, `
		SELECT c.id
		FROM contacts c
		WHERE c.account_id=$1 AND c.id<>$2
		  AND (
			LOWER(BTRIM(c.jid))=$3
			OR ($4<>'' AND REGEXP_REPLACE(COALESCE(c.phone,''), '[^0-9]', '', 'g')=$4)
			OR ($4<>'' AND EXISTS (
				SELECT 1 FROM contact_phones cp
				WHERE cp.contact_id=c.id
				  AND REGEXP_REPLACE(COALESCE(cp.phone,''), '[^0-9]', '', 'g')=$4
			))
			OR EXISTS (
				SELECT 1 FROM contact_aliases ca
				WHERE ca.account_id=c.account_id AND ca.contact_id=c.id
				  AND ((ca.alias_type='jid' AND ca.normalized_value=$3)
				    OR ($4<>'' AND ca.alias_type='phone' AND ca.normalized_value=$4))
			)
		  )
		LIMIT 1
		FOR UPDATE
	`, accountID, contactID, normalizedJID, normalizedPhone).Scan(&conflictingContactID)
	if conflictErr != nil && conflictErr != pgx.ErrNoRows {
		return conflictErr
	}
	if conflictErr == nil {
		return ErrContactIdentityConflict
	}

	aliases := []struct {
		kind       string
		value      string
		normalized string
	}{
		{kind: "jid", value: strings.TrimSpace(jid), normalized: normalizedJID},
		{kind: "phone", value: phone, normalized: normalizedPhone},
	}
	for _, alias := range aliases {
		if alias.normalized == "" {
			continue
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO contact_aliases (account_id,contact_id,alias_type,alias_value,normalized_value)
			VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (account_id,alias_type,normalized_value) DO NOTHING
		`, accountID, contactID, alias.kind, alias.value, alias.normalized); err != nil {
			return err
		}
		var ownerID uuid.UUID
		if err := tx.QueryRow(ctx, `
			SELECT contact_id FROM contact_aliases
			WHERE account_id=$1 AND alias_type=$2 AND normalized_value=$3
		`, accountID, alias.kind, alias.normalized).Scan(&ownerID); err != nil {
			return err
		}
		if ownerID != contactID {
			return ErrContactIdentityConflict
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE contacts
		SET device_id=COALESCE(device_id,$3),
		    phone=COALESCE(NULLIF(phone,''),NULLIF($4,'')),
		    updated_at=NOW()
		WHERE id=$1 AND account_id=$2
	`, contactID, accountID, deviceID, phone); err != nil {
		return err
	}
	command, err := tx.Exec(ctx, `
		UPDATE chats
		SET contact_id=$3, updated_at=NOW()
		WHERE id=$1 AND account_id=$2
		  AND (contact_id IS NULL OR contact_id=$3)
	`, chatID, accountID, contactID)
	if err != nil {
		return err
	}
	if command.RowsAffected() == 0 {
		return ErrChatContactConflict
	}
	return nil
}

// LinkContact attaches an existing unlinked chat to a Contact in the same
// account. It records the chat JID/phone as aliases in the same transaction so
// the next inbound message resolves to the same parent Contact.
func (r *ChatRepository) LinkContact(ctx context.Context, accountID, chatID, contactID uuid.UUID) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := linkChatContactTx(ctx, tx, accountID, chatID, contactID); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	_, err = applyDurableSuppressionToContact(ctx, r.db, accountID, contactID)
	return err
}

// CreateAndLinkContact performs the empty-state "Crear contacto" action as a
// single transaction. If the canonical chat identity already resolves to one
// Contact, that Contact is reused; ambiguous legacy duplicates fail closed.
func (r *ChatRepository) CreateAndLinkContact(ctx context.Context, accountID, chatID uuid.UUID, name string) (uuid.UUID, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var jid string
	var deviceID, currentContactID *uuid.UUID
	if err := tx.QueryRow(ctx, `
		SELECT jid,device_id,contact_id FROM chats
		WHERE id=$1 AND account_id=$2
		FOR UPDATE
	`, chatID, accountID).Scan(&jid, &deviceID, &currentContactID); err != nil {
		return uuid.Nil, err
	}
	if strings.HasSuffix(jid, "@g.us") {
		return uuid.Nil, pgx.ErrNoRows
	}
	if currentContactID != nil {
		return *currentContactID, nil
	}

	normalizedJID := strings.ToLower(strings.TrimSpace(jid))
	phone := phoneFromJID(jid)
	normalizedPhone := normalizeAliasValue("phone", phone)
	rows, err := tx.Query(ctx, `
		SELECT c.id
		FROM contacts c
		WHERE c.account_id=$1 AND c.is_group=FALSE
		  AND (
			LOWER(BTRIM(c.jid))=$2
			OR ($3<>'' AND REGEXP_REPLACE(COALESCE(c.phone,''), '[^0-9]', '', 'g')=$3)
			OR ($3<>'' AND EXISTS (
				SELECT 1 FROM contact_phones cp WHERE cp.contact_id=c.id
				  AND REGEXP_REPLACE(COALESCE(cp.phone,''), '[^0-9]', '', 'g')=$3
			))
			OR EXISTS (
				SELECT 1 FROM contact_aliases ca
				WHERE ca.account_id=c.account_id AND ca.contact_id=c.id
				  AND ((ca.alias_type='jid' AND ca.normalized_value=$2)
				    OR ($3<>'' AND ca.alias_type='phone' AND ca.normalized_value=$3))
			)
		  )
		ORDER BY CASE WHEN LOWER(BTRIM(c.jid))=$2 THEN 0 ELSE 1 END, c.created_at, c.id
		LIMIT 2
		FOR UPDATE
	`, accountID, normalizedJID, normalizedPhone)
	if err != nil {
		return uuid.Nil, err
	}
	matchingIDs := make([]uuid.UUID, 0, 2)
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return uuid.Nil, err
		}
		matchingIDs = append(matchingIDs, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return uuid.Nil, err
	}
	rows.Close()
	if len(matchingIDs) > 1 {
		return uuid.Nil, ErrContactIdentityConflict
	}

	// The operator supplied a CRM name, not a WhatsApp push name. A matching
	// Contact may already have a name chosen by another operator.
	name = strings.TrimSpace(name)
	var contactID uuid.UUID
	if len(matchingIDs) == 1 {
		contactID = matchingIDs[0]
		if _, err := tx.Exec(ctx, `
			UPDATE contacts SET custom_name=$3::text, updated_at=NOW()
			WHERE account_id=$1 AND id=$2 AND is_group=FALSE
			  AND NULLIF(BTRIM(custom_name),'') IS NULL AND $3::text<>''
		`, accountID, contactID, name); err != nil {
			return uuid.Nil, err
		}
	} else {
		if err := tx.QueryRow(ctx, `
			INSERT INTO contacts (account_id,device_id,jid,phone,name,custom_name,is_group)
			VALUES ($1,$2,$3,NULLIF($4,''),NULLIF($5::text,''),NULLIF($5::text,''),FALSE)
			ON CONFLICT (account_id,jid) DO UPDATE SET
				device_id=COALESCE(contacts.device_id,EXCLUDED.device_id),
				phone=COALESCE(NULLIF(contacts.phone,''),EXCLUDED.phone),
				name=COALESCE(NULLIF(contacts.name,''),EXCLUDED.name),
				custom_name=CASE WHEN NULLIF(BTRIM(contacts.custom_name),'') IS NULL
					THEN EXCLUDED.custom_name ELSE contacts.custom_name END,
				updated_at=NOW()
			RETURNING id
		`, accountID, deviceID, jid, phone, name).Scan(&contactID); err != nil {
			return uuid.Nil, err
		}
	}
	if err := linkChatContactTx(ctx, tx, accountID, chatID, contactID); err != nil {
		return uuid.Nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return uuid.Nil, err
	}
	if _, err := applyDurableSuppressionToContact(ctx, r.db, accountID, contactID); err != nil {
		return contactID, err
	}
	return contactID, nil
}

func phoneFromJID(jid string) string {
	if domain.IsGroupJID(jid) {
		return ""
	}
	if strings.HasSuffix(strings.ToLower(strings.TrimSpace(jid)), "@lid") {
		return ""
	}
	user := strings.Split(strings.TrimSpace(jid), "@")[0]
	if idx := strings.Index(user, ":"); idx >= 0 {
		user = user[:idx]
	}
	var b strings.Builder
	for _, r := range user {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func setChatIdentityState(chat *domain.Chat) {
	if chat == nil {
		return
	}
	chat.Kind = "direct"
	if domain.IsGroupJID(chat.JID) {
		chat.Kind = "group"
		chat.ContactPhone = nil
		chat.NeedsReply = false
		chat.WaitingSince = nil
	}
	chat.IdentityPending = strings.HasSuffix(strings.ToLower(strings.TrimSpace(chat.JID)), "@lid")
}

type contactIdentityQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func findContactAliasID(ctx context.Context, db contactIdentityQuerier, accountID uuid.UUID, jid, phone string) (*uuid.UUID, error) {
	normalizedJID := strings.ToLower(strings.TrimSpace(jid))
	normalizedPhone := normalizeAliasValue("phone", firstNonEmptyPlain(phone, phoneFromJID(jid)))
	if normalizedJID == "" && normalizedPhone == "" {
		return nil, nil
	}
	var contactID uuid.UUID
	err := db.QueryRow(ctx, `
		SELECT contact_id
		FROM contact_aliases
		WHERE account_id = $1
		  AND (
			(alias_type = 'jid' AND normalized_value = $2)
			OR (alias_type = 'phone' AND normalized_value = $3)
		  )
		ORDER BY CASE WHEN alias_type = 'jid' THEN 0 ELSE 1 END
		LIMIT 1
	`, accountID, normalizedJID, normalizedPhone).Scan(&contactID)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &contactID, nil
}

func contactIdentityConflictsWithOwner(ctx context.Context, db contactIdentityQuerier, accountID, ownerID uuid.UUID, jid, phone string) (bool, error) {
	normalizedJID := strings.ToLower(strings.TrimSpace(jid))
	normalizedPhone := normalizeAliasValue("phone", firstNonEmptyPlain(phone, phoneFromJID(jid)))
	if normalizedJID == "" && normalizedPhone == "" {
		return false, nil
	}
	var conflict bool
	err := db.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1
			FROM contacts c
			WHERE c.account_id=$1 AND c.id<>$2
			  AND (
				($3::text<>'' AND LOWER(BTRIM(c.jid))=$3::text)
				OR ($4::text<>'' AND CASE
					WHEN LENGTH(REGEXP_REPLACE(COALESCE(c.phone,''),'[^0-9]','','g'))=9
					 AND REGEXP_REPLACE(COALESCE(c.phone,''),'[^0-9]','','g') LIKE '9%'
					THEN '51'||REGEXP_REPLACE(COALESCE(c.phone,''),'[^0-9]','','g')
					ELSE REGEXP_REPLACE(COALESCE(c.phone,''),'[^0-9]','','g')
				END=$4::text)
				OR ($4::text<>'' AND EXISTS (
					SELECT 1 FROM contact_phones cp
					WHERE cp.contact_id=c.id
					  AND CASE
						WHEN LENGTH(REGEXP_REPLACE(COALESCE(cp.phone,''),'[^0-9]','','g'))=9
						 AND REGEXP_REPLACE(COALESCE(cp.phone,''),'[^0-9]','','g') LIKE '9%'
						THEN '51'||REGEXP_REPLACE(COALESCE(cp.phone,''),'[^0-9]','','g')
						ELSE REGEXP_REPLACE(COALESCE(cp.phone,''),'[^0-9]','','g')
					  END=$4::text
				))
				OR EXISTS (
					SELECT 1 FROM contact_aliases ca
					WHERE ca.account_id=$1 AND ca.contact_id=c.id
					  AND ((ca.alias_type='jid' AND ca.normalized_value=$3::text)
					    OR ($4::text<>'' AND ca.alias_type='phone' AND ca.normalized_value=$4::text))
				)
			  )
		)
	`, accountID, ownerID, normalizedJID, normalizedPhone).Scan(&conflict)
	return conflict, err
}

func firstNonEmptyPlain(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// A lookup without a selected line can only open an unambiguous conversation.
func (r *ChatRepository) FindByJID(ctx context.Context, accountID uuid.UUID, jid string) (*domain.Chat, error) {
	var id *uuid.UUID
	err := r.db.QueryRow(ctx, `SELECT CASE WHEN count(*)=1 THEN (array_agg(c.id))[1] END FROM chats c
	 WHERE c.account_id=$1 AND c.jid=$2 AND c.device_id IS NOT NULL AND c.canonical_chat_id IS NULL
	 AND c.channel_key=clarin_device_chat_channel(c.account_id,c.device_id)
	 AND c.channel_key NOT LIKE 'whatsapp_cloud_api:%'`, accountID, jid).Scan(&id)
	if err != nil || id == nil {
		return nil, err
	}
	return r.GetByID(ctx, *id)
}

func (r *ChatRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Chat, error) {
	chat := &domain.Chat{}
	err := r.db.QueryRow(ctx, `
		SELECT c.id, c.account_id, c.device_id, c.contact_id, c.jid, c.name, c.last_message, c.last_message_at,
		       c.unread_count, c.is_archived, c.is_pinned, c.created_at, c.updated_at,
		       d.name, d.phone,
		       ctc.phone, ctc.avatar_url, ctc.custom_name, ctc.name,COALESCE(ctc.whatsapp_username,''),`+chatObservedUsernameSQL+`, c.waiting_since,c.waiting_since IS NOT NULL,c.state_version
		FROM chats c
		LEFT JOIN devices d ON c.device_id = d.id
		LEFT JOIN contacts ctc ON ctc.id = c.contact_id AND ctc.account_id = c.account_id
		WHERE c.id = (SELECT COALESCE(source.canonical_chat_id,source.id) FROM chats source WHERE source.id=$1)
	`, id).Scan(
		&chat.ID, &chat.AccountID, &chat.DeviceID, &chat.ContactID, &chat.JID, &chat.Name,
		&chat.LastMessage, &chat.LastMessageAt, &chat.UnreadCount, &chat.IsArchived,
		&chat.IsPinned, &chat.CreatedAt, &chat.UpdatedAt,
		&chat.DeviceName, &chat.DevicePhone,
		&chat.ContactPhone, &chat.ContactAvatarURL, &chat.ContactCustomName, &chat.ContactName, &chat.WhatsAppUsername, &chat.ObservedUsername, &chat.WaitingSince, &chat.NeedsReply, &chat.StateVersion,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err == nil {
		setChatIdentityState(chat)
		err = r.HydrateContinuity(ctx, chat.AccountID, []*domain.Chat{chat})
	}
	return chat, err
}

func (r *ChatRepository) GetByAccountID(ctx context.Context, accountID uuid.UUID) ([]*domain.Chat, error) {
	rows, err := r.db.Query(ctx, `
		SELECT c.id, c.account_id, c.device_id, c.contact_id, c.jid, c.name, c.last_message, c.last_message_at,
		       c.unread_count, c.is_archived, c.is_pinned, c.created_at, c.updated_at,
		       d.name, d.phone,
		       ctc.phone, ctc.avatar_url, ctc.custom_name, ctc.name
		FROM chats c
		LEFT JOIN devices d ON c.device_id = d.id
		LEFT JOIN contacts ctc ON ctc.id = c.contact_id AND ctc.account_id = c.account_id
		WHERE c.account_id = $1 AND c.jid NOT LIKE '%@g.us' AND c.jid NOT LIKE '%@newsletter' AND c.jid NOT LIKE '%@broadcast'
		ORDER BY c.is_pinned DESC, c.last_message_at DESC NULLS LAST
	`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var chats []*domain.Chat
	for rows.Next() {
		chat := &domain.Chat{}
		if err := rows.Scan(
			&chat.ID, &chat.AccountID, &chat.DeviceID, &chat.ContactID, &chat.JID, &chat.Name,
			&chat.LastMessage, &chat.LastMessageAt, &chat.UnreadCount, &chat.IsArchived,
			&chat.IsPinned, &chat.CreatedAt, &chat.UpdatedAt,
			&chat.DeviceName, &chat.DevicePhone,
			&chat.ContactPhone, &chat.ContactAvatarURL, &chat.ContactCustomName, &chat.ContactName,
		); err != nil {
			return nil, err
		}
		setChatIdentityState(chat)
		chats = append(chats, chat)
	}
	return chats, nil
}

// Device-keyed history remains visible after detaching a companion. Owner-keyed
// conversations retain their authenticated line even while it is offline.
const whatsAppWebChannelSQL = `(c.channel_key='whatsapp_web'
 OR (c.jid NOT LIKE '%@g.us' AND (c.channel_key=('whatsapp_web_owner:'||c.whatsapp_owner_id::text)
 OR c.channel_key=('whatsapp_web_device:'||c.device_id::text)
 OR (c.device_id IS NULL AND c.channel_key ~ '^whatsapp_web_device:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$')))
 OR (c.jid LIKE '%@g.us' AND
 (c.channel_key ~ '^whatsapp_web_group:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
  OR c.channel_key=('whatsapp_web_owner:'||c.whatsapp_owner_id::text))))`

func chatMembership(accountID uuid.UUID, filter domain.ChatFilter) (string, []any) {
	// The count and page share only membership predicates. Joins used to display
	// each row belong after the page boundary and must not inflate the count.
	baseQuery := ` WHERE c.account_id=$1 AND c.canonical_chat_id IS NULL AND c.jid NOT LIKE '%@newsletter' AND c.jid NOT LIKE '%@broadcast'`
	args := []any{accountID}
	argNum := 2

	// Provider separation is based on the durable channel identity rather than
	// the current device row, which keeps historical chats correctly scoped if
	// a device is later removed.
	switch filter.Provider {
	case domain.DeviceProviderWhatsAppCloudAPI:
		baseQuery += " AND c.channel_key LIKE 'whatsapp_cloud_api:%'"
	case domain.DeviceProviderWhatsAppWeb:
		baseQuery += " AND " + whatsAppWebChannelSQL
	}

	if filter.Kind == "direct" {
		baseQuery += " AND c.jid NOT LIKE '%@g.us'"
	} else if filter.Kind == "group" {
		baseQuery += " AND c.jid LIKE '%@g.us'"
	}

	// Device filter
	if filter.WithoutDevice {
		baseQuery += " AND c.device_id IS NULL"
	}
	if len(filter.DeviceIDs) > 0 {
		baseQuery += fmt.Sprintf(" AND c.device_id = ANY($%d)", argNum)
		args = append(args, filter.DeviceIDs)
		argNum++
	}

	// Tag filter (filter by contact tags)
	if len(filter.TagIDs) > 0 {
		baseQuery += fmt.Sprintf(` AND EXISTS (SELECT 1 FROM contact_tags ct
			JOIN tags t ON t.id=ct.tag_id AND t.account_id=c.account_id
			JOIN contacts contact ON contact.id=ct.contact_id AND contact.account_id=c.account_id
			WHERE ct.contact_id=c.contact_id AND ct.tag_id=ANY($%d::uuid[]))`, argNum)
		args = append(args, filter.TagIDs)
		argNum++
	}

	// Keep the two membership sets independent of the candidate row. Postgres
	// can hash them once, skipping the message scan entirely for unlinked chats.
	if filter.UnreadOnly {
		baseQuery += ` AND CASE WHEN c.id IN (
			SELECT aliases.canonical_chat_id FROM chats aliases
			WHERE aliases.account_id=$1 AND aliases.canonical_chat_id IS NOT NULL
		) THEN c.id IN (
			SELECT COALESCE(source.canonical_chat_id,source.id)
			FROM messages m JOIN chats source ON source.account_id=m.account_id AND source.id=m.chat_id
			WHERE m.account_id=$1 AND NOT m.is_from_me AND NOT m.is_read AND NOT COALESCE(m.is_revoked,FALSE)
			  AND NOT EXISTS (SELECT 1 FROM whatsapp_message_aliases a WHERE a.account_id=m.account_id AND a.alias_message_id=m.id)
		) ELSE c.unread_count>0 END`
	}

	if filter.PendingOnly {
		// Pending is a direct-chat constraint independent of the selected kind.
		// Intersecting it with kind=group must be empty, never fall back to directs.
		baseQuery += " AND c.jid NOT LIKE '%@g.us' AND c.waiting_since IS NOT NULL"
	}
	// Archived filter
	if !filter.Archived {
		baseQuery += " AND c.is_archived = FALSE"
	}

	// Reaction filter — only chats that have at least one reaction matching the criteria
	if filter.HasReaction {
		// Match only the latest visible reaction for each author. A replaced
		// emoji on an older replica cannot put the chat back into the filter.
		reactionClause := " AND EXISTS (SELECT 1 FROM (" + strings.ReplaceAll(conversationReactionsSQL+conversationReactionOrder, "$2", "c.id") + ") mr WHERE mr.account_id=c.account_id"
		if filter.ReactionFromMe != nil {
			reactionClause += fmt.Sprintf(" AND mr.is_from_me = $%d", argNum)
			args = append(args, *filter.ReactionFromMe)
			argNum++
		}
		if len(filter.ReactionEmojis) > 0 {
			reactionClause += fmt.Sprintf(" AND mr.emoji = ANY($%d)", argNum)
			args = append(args, filter.ReactionEmojis)
			argNum++
		}
		if filter.ReactionSince != nil {
			reactionClause += fmt.Sprintf(" AND mr.timestamp >= $%d", argNum)
			args = append(args, *filter.ReactionSince)
			argNum++
		}
		if filter.ReactionUntil != nil {
			reactionClause += fmt.Sprintf(" AND mr.timestamp <= $%d", argNum)
			args = append(args, *filter.ReactionUntil)
			argNum++
		}
		reactionClause += ")"
		baseQuery += reactionClause
	}

	return baseQuery, args
}

func (r *ChatRepository) GetByAccountIDWithFilters(ctx context.Context, accountID uuid.UUID, filter domain.ChatFilter) ([]*domain.Chat, int, error) {
	baseQuery, args := chatMembership(accountID, filter)
	if filter.Search != "" {
		search, values := chatNamePredicate(filter.Search, len(args)+1)
		baseQuery += search
		args = append(args, values...)
	}
	argNum := len(args) + 1
	// Resolve only this actor's preferences once. An explicit canonical unpin
	// outranks an old alias pin, exactly as in SetUserPin and ApplyUserPins.
	prefs := fmt.Sprintf(`WITH prefs AS (
		SELECT DISTINCT ON (COALESCE(source.canonical_chat_id,source.id))
			COALESCE(source.canonical_chat_id,source.id) AS chat_id, p.is_pinned,p.pinned_at,p.version
		FROM chat_user_preferences p
		JOIN chats source ON source.account_id=p.account_id AND source.id=p.chat_id
		WHERE p.account_id=$1 AND p.user_id=$%d::uuid
		ORDER BY COALESCE(source.canonical_chat_id,source.id), (p.chat_id=COALESCE(source.canonical_chat_id,source.id)) DESC,
			p.version DESC,p.pinned_at DESC NULLS LAST,p.chat_id
	) `, argNum)
	prefArgs := append(args, filter.ActorID)
	countQuery, countArgs := "SELECT COUNT(*) FROM chats c", args
	if filter.Provider == domain.DeviceProviderWhatsAppWeb && filter.Search == "" {
		// Empty direct chats are still searchable and keep private pin precedence.
		// Legacy imports can have messages but no denormalized activity date.
		baseQuery += ` AND (c.jid LIKE '%@g.us' OR c.last_message_at IS NOT NULL
			OR c.id IN (SELECT chat_id FROM prefs WHERE is_pinned)
			OR EXISTS (SELECT FROM messages history WHERE history.account_id=c.account_id AND history.chat_id=c.id)
			OR c.id IN (SELECT source.canonical_chat_id FROM chats source
				WHERE source.account_id=$1 AND source.canonical_chat_id IS NOT NULL
				AND EXISTS (SELECT FROM messages history WHERE history.account_id=$1 AND history.chat_id=source.id)))`
		countQuery, countArgs = prefs+countQuery, prefArgs
	}
	var total int
	started := time.Now()
	if err := r.db.QueryRow(ctx, countQuery+baseQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, err
	}
	counted := time.Now()
	selectQuery := prefs + `, page AS MATERIALIZED (
		SELECT c.id, COALESCE(cp.is_pinned,FALSE) AS is_pinned,cp.pinned_at,COALESCE(cp.version,0) AS pin_version
		FROM chats c LEFT JOIN prefs cp ON cp.chat_id=c.id` + baseQuery
	args = prefArgs
	argNum++
	pageOrder := chatPinOrderSQL
	if filter.PendingOnly {
		if filter.AfterWaitingAt != nil {
			selectQuery += fmt.Sprintf(" AND (c.waiting_since,c.id)>($%d::timestamptz,$%d::uuid)", argNum, argNum+1)
			args = append(args, *filter.AfterWaitingAt, filter.AfterID)
		}
		pageOrder = "c.waiting_since,c.id"
	} else {
		cursorSQL, cursorArgs := chatListCursorSQL(filter.ListCursor, argNum)
		selectQuery += cursorSQL
		args = append(args, cursorArgs...)
	}
	selectQuery += " ORDER BY " + pageOrder

	// Apply pagination
	if filter.Limit > 0 {
		selectQuery += fmt.Sprintf(" LIMIT %d", filter.Limit)
		if filter.Offset > 0 && !filter.UseCursor {
			selectQuery += fmt.Sprintf(" OFFSET %d", filter.Offset)
		}
	}

	selectQuery += `) SELECT
		c.id,c.account_id,c.device_id,c.contact_id,c.jid,c.name,c.last_message,c.last_message_at,
		c.unread_count,c.is_archived,cp.is_pinned,cp.pinned_at,cp.pin_version,
		c.last_inbound_at,c.last_outbound_at,c.customer_service_window_expires_at,c.last_message_provider,
		c.created_at,c.updated_at,d.name,d.phone,ctc.phone,ctc.avatar_url,ctc.custom_name,ctc.name,COALESCE(ctc.whatsapp_username,''),` + chatObservedUsernameSQL + `,
		(c.jid NOT LIKE '%@g.us' AND EXISTS (SELECT 1 FROM leads l WHERE l.account_id=c.account_id AND l.jid=c.jid AND l.is_blocked)),
		c.waiting_since,c.waiting_since IS NOT NULL,c.state_version
		FROM page cp JOIN chats c ON c.account_id=$1 AND c.id=cp.id
		LEFT JOIN devices d ON d.account_id=c.account_id AND d.id=c.device_id
		LEFT JOIN contacts ctc ON ctc.account_id=c.account_id AND ctc.id=c.contact_id
		ORDER BY ` + pageOrder
	rows, err := r.db.Query(ctx, selectQuery, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	chats := []*domain.Chat{}
	for rows.Next() {
		chat := &domain.Chat{}
		if err := rows.Scan(
			&chat.ID, &chat.AccountID, &chat.DeviceID, &chat.ContactID, &chat.JID, &chat.Name,
			&chat.LastMessage, &chat.LastMessageAt, &chat.UnreadCount, &chat.IsArchived,
			&chat.IsPinned, &chat.PinnedAt, &chat.PinVersion, &chat.LastInboundAt, &chat.LastOutboundAt,
			&chat.CustomerServiceWindowExpiresAt, &chat.LastMessageProvider,
			&chat.CreatedAt, &chat.UpdatedAt,
			&chat.DeviceName, &chat.DevicePhone,
			&chat.ContactPhone, &chat.ContactAvatarURL, &chat.ContactCustomName, &chat.ContactName,
			&chat.WhatsAppUsername, &chat.ObservedUsername, &chat.LeadIsBlocked, &chat.WaitingSince, &chat.NeedsReply, &chat.StateVersion,
		); err != nil {
			return nil, 0, err
		}
		setChatIdentityState(chat)
		chats = append(chats, chat)
	}

	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if time.Since(started) >= time.Second {
		log.Printf("[ChatListSlow] count_ms=%d page_ms=%d device_filtered=%t cursor=%t",
			counted.Sub(started).Milliseconds(), time.Since(counted).Milliseconds(), len(filter.DeviceIDs) > 0, filter.ListCursor != nil || filter.AfterWaitingAt != nil)
	}
	return chats, total, nil
}

func (r *ChatRepository) UpdateLastMessage(ctx context.Context, accountID, chatID uuid.UUID, message string, timestamp time.Time, incrementUnread bool) error {
	// Message insertion owns unread_count, last_inbound_at and last_outbound_at atomically.
	_, err := r.db.Exec(ctx, `UPDATE chats SET last_message=$1,last_message_at=$2,updated_at=NOW()
 WHERE account_id=$3 AND id=$4 AND (last_message_at IS NULL OR last_message_at<=$2)`, message, timestamp, accountID, chatID)
	return err
}

func (r *ChatRepository) MarkAsRead(ctx context.Context, accountID, chatID uuid.UUID, throughMessageID string) (int, string, error) {
	return r.markConversationAsRead(ctx, accountID, chatID, throughMessageID)
}

func (r *ChatRepository) Delete(ctx context.Context, accountID, id uuid.UUID) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := requireUnlinkedChatDeletion(ctx, tx, accountID, []uuid.UUID{id}, false); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM messages WHERE account_id = $1 AND chat_id = $2`, accountID, id); err != nil {
		return err
	}
	cmd, err := tx.Exec(ctx, `DELETE FROM chats WHERE account_id = $1 AND id = $2`, accountID, id)
	if err != nil {
		return err
	}
	if cmd.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return tx.Commit(ctx)
}

func (r *ChatRepository) DeleteBatch(ctx context.Context, accountID uuid.UUID, ids []uuid.UUID) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := requireUnlinkedChatDeletion(ctx, tx, accountID, ids, false); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM messages WHERE account_id = $1 AND chat_id = ANY($2)`, accountID, ids); err != nil {
		return err
	}
	cmd, err := tx.Exec(ctx, `DELETE FROM chats WHERE account_id = $1 AND id = ANY($2)`, accountID, ids)
	if err != nil {
		return err
	}
	if cmd.RowsAffected() != int64(len(ids)) {
		return pgx.ErrNoRows
	}
	return tx.Commit(ctx)
}

func (r *ChatRepository) DeleteAll(ctx context.Context, accountID uuid.UUID) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := requireUnlinkedChatDeletion(ctx, tx, accountID, nil, true); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM messages WHERE account_id = $1`, accountID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM chats WHERE account_id = $1`, accountID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// MessageRepository handles message data access
type MessageRepository struct {
	eventsReady chan<- struct{}
	db          *pgxpool.Pool
}

type MediaAssetUpsert struct {
	AccountID   uuid.UUID
	ContentHash string
	ObjectKey   string
	MediaType   string
	ContentType string
	Filename    string
	SizeBytes   int64
}

type MediaAssetRepository struct {
	db *pgxpool.Pool
}

func (r *MediaAssetRepository) GetByHash(ctx context.Context, accountID uuid.UUID, contentHash string) (*domain.MediaAsset, error) {
	asset := &domain.MediaAsset{}
	err := r.db.QueryRow(ctx, `
		UPDATE media_assets
		SET updated_at=NOW()
		WHERE account_id = $1 AND content_hash = $2 AND status = 'active'
		RETURNING id, account_id, content_hash, object_key, media_type, content_type, filename, size_bytes, status, created_at, updated_at, deleted_at
	`, accountID, contentHash).Scan(
		&asset.ID, &asset.AccountID, &asset.ContentHash, &asset.ObjectKey, &asset.MediaType,
		&asset.ContentType, &asset.Filename, &asset.SizeBytes, &asset.Status, &asset.CreatedAt, &asset.UpdatedAt, &asset.DeletedAt,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return asset, nil
}

var ErrMediaAssetDeletionInProgress = errors.New("media deletion is still in progress")

func (r *MediaAssetRepository) Upsert(ctx context.Context, input MediaAssetUpsert) (*domain.MediaAsset, error) {
	asset := &domain.MediaAsset{}
	err := r.db.QueryRow(ctx, `
		INSERT INTO media_assets (account_id, content_hash, object_key, media_type, content_type, filename, size_bytes, status, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'active', NOW())
		ON CONFLICT (account_id, content_hash) DO UPDATE
		SET object_key = CASE WHEN media_assets.status='active' THEN media_assets.object_key ELSE EXCLUDED.object_key END,
		    media_type = CASE WHEN media_assets.status='active' THEN media_assets.media_type ELSE EXCLUDED.media_type END,
		    content_type = CASE WHEN media_assets.status='active' THEN media_assets.content_type ELSE EXCLUDED.content_type END,
		    filename = CASE WHEN media_assets.status='active' THEN media_assets.filename ELSE EXCLUDED.filename END,
		    size_bytes = CASE WHEN media_assets.status='active' THEN media_assets.size_bytes ELSE EXCLUDED.size_bytes END,
		    status = 'active',
		    deleted_at = NULL,
		    updated_at = NOW()
		WHERE media_assets.status NOT IN ('task_gc_deleting','whiteboard_gc_deleting','avatar_gc_deleting')
		RETURNING id, account_id, content_hash, object_key, media_type, content_type, filename, size_bytes, status, created_at, updated_at, deleted_at
	`, input.AccountID, input.ContentHash, input.ObjectKey, input.MediaType, input.ContentType, input.Filename, input.SizeBytes).Scan(
		&asset.ID, &asset.AccountID, &asset.ContentHash, &asset.ObjectKey, &asset.MediaType,
		&asset.ContentType, &asset.Filename, &asset.SizeBytes, &asset.Status, &asset.CreatedAt, &asset.UpdatedAt, &asset.DeletedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrMediaAssetDeletionInProgress
	}
	if err != nil {
		return nil, err
	}
	return asset, nil
}

func (r *MessageRepository) Create(ctx context.Context, msg *domain.Message) error {
	return r.createMessage(ctx, msg, nil)
}

// CreateHistoricalPoll commits the message (including a repaired placeholder)
// and all options together. Otherwise a cancelled import could leave a partial
// poll whose message ID prevents its options from being restored on replay.
func (r *MessageRepository) CreateHistoricalPoll(ctx context.Context, msg *domain.Message, options []string) error {
	if msg == nil || msg.DeviceID == nil || msg.Sender == nil || msg.Sender.Origin != "history" ||
		msg.MessageType == nil || *msg.MessageType != domain.MessageTypePoll || len(options) == 0 {
		return errors.New("invalid historical poll")
	}
	return r.createMessage(ctx, msg, options)
}

func insertHistoryPollOptionsTx(ctx context.Context, tx pgx.Tx, msg *domain.Message, options []string) error {
	if len(options) == 0 {
		return nil
	}
	tag, err := tx.Exec(ctx, `INSERT INTO poll_options(message_id, name)
		SELECT m.id, o.name FROM messages m
		JOIN chats c ON c.id=m.chat_id AND c.account_id=m.account_id AND c.device_id=m.device_id
		CROSS JOIN unnest($5::text[]) AS o(name)
		WHERE m.id=$1 AND m.account_id=$2 AND m.chat_id=$3 AND m.device_id=$4
		  AND c.jid LIKE '%@g.us' AND m.message_type='poll'`,
		msg.ID, msg.AccountID, msg.ChatID, msg.DeviceID, options)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(len(options)) {
		return errors.New("historical poll scope changed")
	}
	return nil
}

func (r *MessageRepository) createMessage(ctx context.Context, msg *domain.Message, historyPollOptions []string) error {
	msg.RepairedPlaceholder = false
	if msg.SharingLimits != nil && !msg.SharingLimits.Valid() {
		return fmt.Errorf("invalid message sharing limits")
	}
	msg.ForwardingHydrated = false
	msg.Forwarding = msg.Forwarding.Normalize()
	if msg.ForwardingSource == "" {
		msg.ForwardingSource = "legacy"
		if msg.Forwarding.State != domain.ForwardingUnknown {
			msg.ForwardingSource = "provider"
		}
	}
	applyMessageSendContext(ctx, msg)
	if len(msg.Mentions) == 0 {
		msg.Mentions = domain.MessageMentionsFrom(ctx)
	}
	if msg.Mentions == nil {
		msg.Mentions = []domain.MessageMention{}
	}
	insert := func(queryer interface {
		QueryRow(context.Context, string, ...any) pgx.Row
	}) error {
		return queryer.QueryRow(ctx, `
		INSERT INTO messages (account_id, device_id, chat_id, message_id, from_jid, from_name, body,
		                      message_type, media_url, media_mimetype, media_filename, media_size, media_asset_id,
		                      is_from_me, is_read, status, timestamp,
		                      quoted_message_id, quoted_body, quoted_sender, quoted_is_from_me,
		                      poll_question, poll_max_selections,
		                      is_revoked, is_view_once, latitude, longitude,
		                      contact_name, contact_phone, contact_vcard, provider, template_name, sender, attention_through_at, attention_through_id, defer_attention, send_operation_id, group_mentions, media_unavailable_reason,link_preview,link_preview_media_asset_id,forwarding,forwarding_source,audio_ptt,sharing_limits,mcp_hide_after,album_id,album_index,wa_inbound_lid)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21,
		        $22, $23, $24, $25, $26, $27, $28, $29, $30, COALESCE(NULLIF($31::text, ''), 'whatsapp_web'), $32, $33, $34, $35, $36, $37, $38::jsonb, $39,$40::jsonb,$41,$42::jsonb,$43::text,$44::boolean,$45::jsonb,$46::timestamptz,$47::text,$48::integer,NULLIF($49::text,''))
		ON CONFLICT (chat_id, message_id) DO NOTHING
		RETURNING id, created_at,body,is_revoked,is_edited,link_preview,link_preview_media_asset_id,link_preview_version
	`, msg.AccountID, msg.DeviceID, msg.ChatID, msg.MessageID, msg.FromJID, msg.FromName, msg.Body,
			msg.MessageType, msg.MediaURL, msg.MediaMimetype, msg.MediaFilename, msg.MediaSize, msg.MediaAssetID,
			msg.IsFromMe, msg.IsRead, msg.Status, msg.Timestamp,
			msg.QuotedMessageID, msg.QuotedBody, msg.QuotedSender, msg.QuotedIsFromMe,
			msg.PollQuestion, msg.PollMaxSelections,
			msg.IsRevoked, msg.IsViewOnce, msg.Latitude, msg.Longitude,
			msg.ContactName, msg.ContactPhone, msg.ContactVCard, msg.Provider, msg.TemplateName,
			msg.Sender, msg.AttentionThroughAt, msg.AttentionThroughID, msg.DeferAttention, msg.SendOperationID, msg.Mentions, msg.MediaUnavailableReason, msg.LinkPreview, msg.LinkPreviewMediaAssetID, msg.Forwarding, msg.ForwardingSource, msg.AudioPTT, msg.SharingLimits, msg.MCPHideAfter, msg.AlbumID, msg.AlbumIndex, msg.InboundLID,
		).Scan(&msg.ID, &msg.CreatedAt, &msg.Body, &msg.IsRevoked, &msg.IsEdited, &msg.LinkPreview, &msg.LinkPreviewMediaAssetID, &msg.LinkPreviewVersion)
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// A pending group edit may attach a preview in the INSERT trigger even
	// when the arriving original has none. Take the reference barrier first.
	if err := lockLinkPreviewReferenceWrite(ctx, tx, msg.AccountID); err != nil {
		return err
	}
	if err := LockMessageConversationTx(ctx, tx, msg.AccountID, msg.ChatID); err != nil {
		return err
	}
	var lockedChat uuid.UUID
	var lockedChatJID string
	if err := tx.QueryRow(ctx, `SELECT id,jid FROM chats WHERE account_id=$1 AND id=$2 AND canonical_chat_id IS NULL FOR UPDATE`, msg.AccountID, msg.ChatID).Scan(&lockedChat, &lockedChatJID); err != nil {
		return err
	}
	if msg.MediaAssetID != nil {
		var assetStatus, contentHash, objectKey string
		if err := tx.QueryRow(ctx, `
		SELECT status,content_hash,object_key FROM media_assets
		WHERE id=$1 AND account_id=$2
		FOR UPDATE
	`, *msg.MediaAssetID, msg.AccountID).Scan(&assetStatus, &contentHash, &objectKey); err != nil {
			return err
		}
		if assetStatus != "active" || strings.HasPrefix(contentHash, domain.MediaAssetHashWhatsAppStatusPrefix) ||
			strings.HasPrefix(contentHash, domain.MediaAssetHashWhiteboardPrefix) ||
			storage.IsAccountStatusObjectKey(msg.AccountID, objectKey) || storage.IsPrivateObjectKey(objectKey) {
			return fmt.Errorf("media asset is not active")
		}
	}
	if err := validateMessageLinkPreviewTx(ctx, tx, msg); err != nil {
		return err
	}
	if err := applyForwardOperationSharingLimitsTx(ctx, tx, msg); err != nil {
		return err
	}
	privacyChanged := false
	created := false
	if err := insert(tx); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			if msg.MCPHideAfter != nil {
				tag, e := tx.Exec(ctx, `UPDATE messages SET mcp_hide_after=$4 WHERE account_id=$1 AND chat_id=$2 AND message_id=$3 AND (mcp_hide_after IS NULL OR mcp_hide_after>$4)`, msg.AccountID, msg.ChatID, msg.MessageID, *msg.MCPHideAfter)
				if e != nil {
					return e
				}
				privacyChanged = tag.RowsAffected() > 0
			}
			changed, hydrateErr := hydrateMessageForwardingTx(ctx, tx, msg)
			if hydrateErr != nil {
				return hydrateErr
			}
			msg.ForwardingHydrated = changed

		}
		if errors.Is(err, pgx.ErrNoRows) && domain.IsGroupJID(lockedChatJID) {
			repaired, repairErr := repairGroupPlaceholderTx(ctx, tx, msg)
			if repairErr != nil {
				return repairErr
			}
			if repaired {
				msg.RepairedPlaceholder = true
				if err := insertHistoryPollOptionsTx(ctx, tx, msg, historyPollOptions); err != nil {
					return err
				}
				if err := ReconcileConversationMessageTx(ctx, tx, msg.AccountID, msg.ChatID, msg.MessageID); err != nil {
					return err
				}
				return tx.Commit(ctx)
			}
		}
		if !errors.Is(err, pgx.ErrNoRows) || msg.Sender == nil || msg.Sender.UserID == nil {
			if errors.Is(err, pgx.ErrNoRows) && (msg.ForwardingHydrated || privacyChanged) {
				if reconcileErr := ReconcileConversationMessageTx(ctx, tx, msg.AccountID, msg.ChatID, msg.MessageID); reconcileErr != nil {
					return reconcileErr
				}
				if commitErr := tx.Commit(ctx); commitErr != nil {
					return commitErr
				}
			}
			return err
		}
		// The provider echo can win the INSERT race. Attach verified attribution to that same message.
		var manualDevice *uuid.UUID
		if send, ok := domain.MessageSendContextFrom(ctx); ok && send.DeviceSessionFingerprint != "" &&
			(send.Sender.Origin == "manual" || send.Sender.Origin == "quick_reply") {
			if msg.DeviceID == nil {
				return ErrChatBindingChanged
			}
			manualDevice = msg.DeviceID
		}
		err = tx.QueryRow(ctx, `UPDATE messages SET sender=$4,send_operation_id=$5,
		 album_id=COALESCE(album_id,$7::text), album_index=CASE WHEN album_id IS NULL THEN $8::integer ELSE album_index END
		 WHERE account_id=$1 AND chat_id=$2 AND message_id=$3
		 AND ($6::uuid IS NULL OR (is_from_me AND device_id=$6::uuid AND provider='whatsapp_web'
		   AND (send_operation_id IS NULL OR send_operation_id=$5::uuid)))
		 AND (sender IS NULL OR sender->>'user_id' IS NULL) RETURNING id,created_at,body,is_revoked,is_edited,link_preview,link_preview_media_asset_id,link_preview_version,album_id,album_index`, msg.AccountID, msg.ChatID, msg.MessageID, msg.Sender, msg.SendOperationID, manualDevice, msg.AlbumID, msg.AlbumIndex).Scan(&msg.ID, &msg.CreatedAt, &msg.Body, &msg.IsRevoked, &msg.IsEdited, &msg.LinkPreview, &msg.LinkPreviewMediaAssetID, &msg.LinkPreviewVersion, &msg.AlbumID, &msg.AlbumIndex)
		if err != nil {
			return err
		}
		if !msg.DeferAttention {
			if err = acknowledgeAttentionTx(ctx, tx, msg.AccountID, msg.ChatID, msg.AttentionThroughAt, msg.AttentionThroughID); err != nil {
				return err
			}
		}
	} else {
		created = true
	}
	var queuedEvents []uuid.UUID
	if created {
		if err := insertHistoryPollOptionsTx(ctx, tx, msg, historyPollOptions); err != nil {
			return err
		}
		if queuedEvents, err = enqueueMCPIncomingEventTx(ctx, tx, msg); err != nil {
			return err
		}
	}
	if err := ReconcileConversationMessageTx(ctx, tx, msg.AccountID, msg.ChatID, msg.MessageID); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	if len(queuedEvents) > 0 {
		// Coalesce bursts without ever blocking a WhatsApp receive handler.
		select {
		case r.eventsReady <- struct{}{}:
		default:
		}
		if received, ok := ctx.Value(mcpEventReceiptKey{}).(time.Time); ok {
			for _, id := range queuedEvents {
				log.Printf("[MCP Events] outbox=%s received_at=%s commit_ms=%d", id, received.UTC().Format(time.RFC3339Nano), time.Since(received).Milliseconds())
			}
		}
	}
	return nil
}

func (r *MessageRepository) GetByChatID(ctx context.Context, chatID uuid.UUID, limit, offset int) ([]*domain.Message, error) {
	var accountID uuid.UUID
	if err := r.db.QueryRow(ctx, `SELECT account_id FROM chats WHERE id=$1`, chatID).Scan(&accountID); err != nil {
		return nil, err
	}
	return r.GetWindowByChatID(ctx, accountID, chatID, limit, offset)
}

func (r *MessageRepository) GetHistoryOffset(ctx context.Context, accountID, chatID, messageID uuid.UUID) (int, error) {
	_, ids, err := r.conversationScope(ctx, accountID, chatID)
	if err != nil {
		return 0, err
	}
	var offset int
	err = r.db.QueryRow(ctx, `SELECT COUNT(*) FROM messages newer
 JOIN messages target ON target.id=COALESCE((SELECT canonical_message_id FROM whatsapp_message_aliases WHERE account_id=$1 AND alias_message_id=$3),$3)
 AND target.account_id=$1 AND target.chat_id=ANY($2::uuid[])
 WHERE newer.account_id=$1 AND newer.chat_id=ANY($2::uuid[])
 AND NOT EXISTS(SELECT 1 FROM whatsapp_message_aliases aliases WHERE aliases.account_id=newer.account_id AND aliases.alias_message_id=newer.id)
 AND (newer.timestamp,newer.id)>(target.timestamp,target.id)`, accountID, ids, messageID).Scan(&offset)
	return offset, err
}

func (r *MessageRepository) SearchByChat(ctx context.Context, accountID, chatID uuid.UUID, query string, limit, offset int) ([]*domain.Message, int, error) {
	canonical, ids, err := r.conversationScope(ctx, accountID, chatID)
	if err != nil {
		return nil, 0, err
	}
	pattern, match := conversationMatch(query)
	var total int
	if err := r.db.QueryRow(ctx, `
		SELECT COUNT(*) FROM messages
		WHERE account_id=$1 AND chat_id=ANY($2::uuid[]) AND NOT EXISTS(SELECT 1 FROM whatsapp_message_aliases aliases WHERE aliases.account_id=messages.account_id AND aliases.alias_message_id=messages.id) AND `+searchableMessageSQL+` AND `+match+`
	`, accountID, ids, pattern).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.Query(ctx, `
		SELECT id, account_id, device_id, chat_id, message_id, from_jid, from_name, body,
		       message_type, media_url, media_mimetype, media_filename, media_size, media_asset_id,
		       is_from_me, is_read, status, delivered_at, read_at, COALESCE(is_edited, false), provider, template_name, timestamp, created_at,
		       quoted_message_id, quoted_body, quoted_sender, quoted_is_from_me,
		       COALESCE(is_revoked,false), COALESCE(is_view_once,false), COALESCE(media_deleted,false),
		       latitude, longitude, contact_name, contact_phone, contact_vcard, sender,link_preview,link_preview_media_asset_id,link_preview_version,forwarding,audio_ptt,sharing_limits,album_id,album_index
		FROM messages
		WHERE account_id=$1 AND chat_id=ANY($2::uuid[]) AND NOT EXISTS(SELECT 1 FROM whatsapp_message_aliases aliases WHERE aliases.account_id=messages.account_id AND aliases.alias_message_id=messages.id) AND `+searchableMessageSQL+` AND `+match+`
		ORDER BY timestamp DESC, id DESC LIMIT $4 OFFSET $5
	`, accountID, ids, pattern, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	messages := make([]*domain.Message, 0)
	for rows.Next() {
		msg := &domain.Message{}
		if err := rows.Scan(
			&msg.ID, &msg.AccountID, &msg.DeviceID, &msg.ChatID, &msg.MessageID, &msg.FromJID,
			&msg.FromName, &msg.Body, &msg.MessageType, &msg.MediaURL, &msg.MediaMimetype,
			&msg.MediaFilename, &msg.MediaSize, &msg.MediaAssetID, &msg.IsFromMe, &msg.IsRead, &msg.Status,
			&msg.DeliveredAt, &msg.ReadAt, &msg.IsEdited,
			&msg.Provider, &msg.TemplateName, &msg.Timestamp, &msg.CreatedAt,
			&msg.QuotedMessageID, &msg.QuotedBody, &msg.QuotedSender, &msg.QuotedIsFromMe,
			&msg.IsRevoked, &msg.IsViewOnce, &msg.MediaDeleted,
			&msg.Latitude, &msg.Longitude, &msg.ContactName, &msg.ContactPhone, &msg.ContactVCard, &msg.Sender, &msg.LinkPreview, &msg.LinkPreviewMediaAssetID, &msg.LinkPreviewVersion, &msg.Forwarding, &msg.AudioPTT, &msg.SharingLimits, &msg.AlbumID, &msg.AlbumIndex,
		); err != nil {
			return nil, 0, err
		}
		messages = append(messages, msg)
	}
	if err = r.hydrateConversationMediaRemoval(ctx, accountID, messages); err != nil {
		return nil, 0, err
	}
	projectConversationMessages(messages, canonical)
	return messages, total, rows.Err()
}

// GetByMessageID finds a message by its WhatsApp message_id within a chat
func (r *MessageRepository) GetByMessageID(ctx context.Context, chatID uuid.UUID, messageID string) (*domain.Message, error) {
	account, canonical, _, err := r.conversationScopeByID(ctx, chatID)
	if err != nil {
		return nil, err
	}
	message, err := r.GetVisibleByReference(ctx, account, canonical, messageID)
	if err == nil {
		message.ChatID = canonical
	}
	return message, err
}

// GetOldestByChatID returns the oldest message in a chat (for history sync pagination)
func (r *MessageRepository) GetOldestByChatID(ctx context.Context, chatID uuid.UUID) (*domain.Message, error) {
	_, canonical, ids, scopeErr := r.conversationScopeByID(ctx, chatID)
	if scopeErr != nil {
		return nil, scopeErr
	}
	msg := &domain.Message{}
	err := r.db.QueryRow(ctx, `
		SELECT id, account_id, device_id, chat_id, message_id, from_jid, from_name, body,
		       message_type, is_from_me, timestamp,sharing_limits
		FROM messages WHERE chat_id=ANY($1::uuid[]) AND NOT EXISTS(SELECT 1 FROM whatsapp_message_aliases aliases WHERE aliases.account_id=messages.account_id AND aliases.alias_message_id=messages.id)
		ORDER BY timestamp ASC LIMIT 1
	`, ids).Scan(
		&msg.ID, &msg.AccountID, &msg.DeviceID, &msg.ChatID, &msg.MessageID, &msg.FromJID,
		&msg.FromName, &msg.Body, &msg.MessageType, &msg.IsFromMe, &msg.Timestamp, &msg.SharingLimits,
	)
	if err != nil {
		return nil, err
	}
	msg.ChatID = canonical
	return msg, nil
}

// ContactRepository handles contact data access
type ContactRepository struct {
	db *pgxpool.Pool
}

// UpdateStatus updates the delivery status of a message by its WhatsApp message_id
func (r *MessageRepository) UpdateStatus(ctx context.Context, accountID, chatID uuid.UUID, messageID string, status string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE messages SET status = $1
		WHERE account_id = $2 AND message_id = $3 AND is_from_me = true
		AND chat_id=$4
	`, status, accountID, messageID, chatID)
	return err
}

// UpdateStatusUpgrade persists receipt timestamps while keeping status monotonic.
// A delayed delivered receipt may still fill delivered_at after read_at was seen,
// but it can never downgrade the visible state from read to delivered.
func (r *MessageRepository) UpdateStatusUpgrade(ctx context.Context, accountID, chatID uuid.UUID, messageID string, status string, receiptAt time.Time) error {
	_, err := r.db.Exec(ctx, `
		UPDATE messages
		SET status = CASE
				WHEN $1::text = 'read' THEN 'read'
				WHEN $1::text = 'delivered' AND status IN ('sending', 'sent') THEN 'delivered'
				WHEN $1::text = 'sent' AND status = 'sending' THEN 'sent'
				ELSE status
			END,
			delivered_at = CASE
				WHEN $1::text = 'delivered' THEN COALESCE(delivered_at, $5::timestamptz)
				ELSE delivered_at
			END,
			read_at = CASE
				WHEN $1::text = 'read' THEN COALESCE(read_at, $5::timestamptz)
				ELSE read_at
			END
		WHERE account_id = $2 AND message_id = $3 AND is_from_me = true
		AND chat_id=$4
		AND $1::text IN ('sent', 'delivered', 'read')
	`, status, accountID, messageID, chatID, receiptAt)
	return err
}

// MarkAsRevoked marks a message as revoked (deleted for everyone)
func (r *MessageRepository) MarkAsRevoked(ctx context.Context, accountID, chatID uuid.UUID, messageID string) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = lockLinkPreviewReferenceWrite(ctx, tx, accountID); err != nil {
		return err
	}
	var locked uuid.UUID
	if err = tx.QueryRow(ctx, `SELECT id FROM chats WHERE account_id=$1 AND id=$2 FOR UPDATE`, accountID, chatID).Scan(&locked); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE messages m SET is_revoked=true,body=NULL,link_preview=NULL,link_preview_media_asset_id=NULL WHERE m.account_id=$1 AND m.message_id=$3 AND `+privateMutationScopeSQL, accountID, chatID, messageID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE chats c SET
	 unread_count=(SELECT COUNT(*) FROM messages m WHERE m.account_id=c.account_id AND m.chat_id=c.id AND NOT m.is_from_me AND NOT m.is_read AND NOT COALESCE(m.is_revoked,FALSE)),
	 waiting_since=(SELECT MIN(timestamp) FROM messages m WHERE m.account_id=c.account_id AND m.chat_id=c.id AND NOT m.is_from_me AND NOT COALESCE(m.is_revoked,FALSE) AND COALESCE(m.sender->>'origin','')<>'history'
	 AND (c.attention_through_at IS NULL OR (m.timestamp,m.id)>(c.attention_through_at,c.attention_through_id))),state_version=state_version+1
	 WHERE c.account_id=$1 AND c.id=$2`, accountID, chatID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// UpdateBody updates the body text of an edited message
func (r *MessageRepository) UpdateBody(ctx context.Context, accountID, chatID uuid.UUID, messageID string, newBody string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE messages m SET body = $4, is_edited = true,link_preview=NULL,link_preview_media_asset_id=NULL
		WHERE m.account_id=$1 AND m.message_id=$3 AND NOT COALESCE(m.is_revoked,false)
		AND `+privateMutationScopeSQL, accountID, chatID, messageID, newBody)
	return err
}

func (r *MessageRepository) GetRecentStickers(ctx context.Context, accountID uuid.UUID, limit int) ([]string, error) {
	rows, err := r.db.Query(ctx, `
		SELECT media_url FROM messages
		WHERE account_id = $1 AND message_type = 'sticker' AND media_url IS NOT NULL AND media_url != ''
		GROUP BY media_url
		ORDER BY MAX(timestamp) DESC, media_url
		LIMIT $2
	`, accountID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var urls []string
	for rows.Next() {
		var url string
		if err := rows.Scan(&url); err != nil {
			return nil, err
		}
		urls = append(urls, url)
	}
	return urls, nil
}

func (r *ContactRepository) GetOrCreate(ctx context.Context, accountID uuid.UUID, deviceID *uuid.UUID, jid, phone, name, pushName string, isGroup bool) (*domain.Contact, error) {
	if !isGroup && deviceID != nil {
		if result, handled, err := createVerifiedPrivatePeer(ctx, r.db, accountID, *deviceID, jid, name, pushName, privatePeerOptions{}); handled {
			if err != nil {
				return nil, err
			}
			return r.GetByIDForAccount(ctx, accountID, result.contactID)
		}
	}
	if !isGroup {
		if aliasContactID, err := findContactAliasID(ctx, r.db, accountID, jid, phone); err != nil {
			return nil, err
		} else if aliasContactID != nil {
			conflict, err := contactIdentityConflictsWithOwner(ctx, r.db, accountID, *aliasContactID, jid, phone)
			if err != nil {
				return nil, err
			}
			if conflict {
				return nil, ErrContactIdentityConflict
			}
			if _, err := r.db.Exec(ctx, `
				UPDATE contacts
				SET device_id = COALESCE(device_id, $2),
				    name = COALESCE(NULLIF($3, ''), name),
				    push_name = COALESCE(NULLIF($4, ''), push_name),
				    phone = COALESCE(NULLIF(phone, ''), NULLIF($5, '')),
				    updated_at = NOW()
				WHERE account_id = $1 AND id = $6
			`, accountID, deviceID, name, pushName, phone, *aliasContactID); err != nil {
				return nil, err
			}
			if _, err := applyDurableSuppressionToContact(ctx, r.db, accountID, *aliasContactID); err != nil {
				return nil, err
			}
			return r.GetByIDForAccount(ctx, accountID, *aliasContactID)
		}
	}
	contact := &domain.Contact{}
	err := r.db.QueryRow(ctx, `
		INSERT INTO contacts (account_id, device_id, jid, phone, name, push_name, is_group)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (account_id, jid) DO UPDATE SET
			name = COALESCE(NULLIF(EXCLUDED.name, ''), contacts.name),
			push_name = COALESCE(NULLIF(EXCLUDED.push_name, ''), contacts.push_name),
			phone = COALESCE(NULLIF(EXCLUDED.phone, ''), contacts.phone),
			updated_at = NOW()
		RETURNING id, account_id, device_id, jid, phone, name, last_name, short_name, custom_name, push_name, avatar_url, avatar_checked_at,
		          email, company, age, dni, birth_date, address, distrito, ocupacion, tags, notes, source, is_group, created_at, updated_at,
		          do_not_contact, do_not_contact_at, do_not_contact_by, do_not_contact_reason
	`, accountID, deviceID, jid, phone, name, pushName, isGroup).Scan(
		&contact.ID, &contact.AccountID, &contact.DeviceID, &contact.JID, &contact.Phone,
		&contact.Name, &contact.LastName, &contact.ShortName, &contact.CustomName, &contact.PushName, &contact.AvatarURL, &contact.AvatarCheckedAt,
		&contact.Email, &contact.Company, &contact.Age, &contact.DNI, &contact.BirthDate, &contact.Address, &contact.Distrito, &contact.Ocupacion, &contact.Tags, &contact.Notes, &contact.Source,
		&contact.IsGroup, &contact.CreatedAt, &contact.UpdatedAt,
		&contact.DoNotContact, &contact.DoNotContactAt, &contact.DoNotContactBy, &contact.DoNotContactReason,
	)
	if err == nil && !isGroup {
		changed, suppressionErr := applyDurableSuppressionToContact(ctx, r.db, accountID, contact.ID)
		if suppressionErr != nil {
			return nil, suppressionErr
		}
		if changed {
			return r.GetByID(ctx, contact.ID)
		}
	}
	return contact, err
}

type contactCommandExecutor interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func applyDurableSuppressionToContact(ctx context.Context, db contactCommandExecutor, accountID, contactID uuid.UUID) (bool, error) {
	tag, err := db.Exec(ctx, `
		UPDATE contacts c SET
			do_not_contact=TRUE,
			do_not_contact_at=COALESCE(c.do_not_contact_at, (
				SELECT cs.created_at FROM contact_suppressions cs
				WHERE cs.account_id=$1 AND cs.active=TRUE AND cs.normalized_value IN (LOWER(BTRIM(c.jid)), REGEXP_REPLACE(COALESCE(c.phone,''), '[^0-9]', '', 'g'))
				ORDER BY cs.updated_at DESC, cs.created_at DESC LIMIT 1
			), NOW()),
			do_not_contact_reason=COALESCE(NULLIF(c.do_not_contact_reason,''), NULLIF((
				SELECT cs.reason FROM contact_suppressions cs
				WHERE cs.account_id=$1 AND cs.active=TRUE AND cs.normalized_value IN (LOWER(BTRIM(c.jid)), REGEXP_REPLACE(COALESCE(c.phone,''), '[^0-9]', '', 'g'))
				ORDER BY cs.updated_at DESC, cs.created_at DESC LIMIT 1
			),''), 'Supresión histórica por identidad'),
			updated_at=NOW()
		WHERE c.id=$2 AND c.account_id=$1 AND c.do_not_contact=FALSE
		  AND EXISTS (
			SELECT 1 FROM contact_suppressions cs WHERE cs.account_id=$1 AND cs.active=TRUE
			  AND cs.normalized_value IN (LOWER(BTRIM(c.jid)), REGEXP_REPLACE(COALESCE(c.phone,''), '[^0-9]', '', 'g'))
		  )
	`, accountID, contactID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (r *ContactRepository) GetByAccountID(ctx context.Context, accountID uuid.UUID) ([]*domain.Contact, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, account_id, device_id, jid, phone, name, last_name, short_name, custom_name, push_name, avatar_url,
		       avatar_media_asset_id,avatar_source,avatar_updated_at,COALESCE(avatar_revision,0),
		       email, company, age, dni, birth_date, address, distrito, ocupacion, tags, notes, source, is_group, created_at, updated_at,
		       do_not_contact, do_not_contact_at, do_not_contact_by, do_not_contact_reason
		FROM contacts WHERE account_id = $1 ORDER BY COALESCE(custom_name, name, push_name, phone) ASC
	`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var contacts []*domain.Contact
	for rows.Next() {
		contact := &domain.Contact{}
		if err := rows.Scan(
			&contact.ID, &contact.AccountID, &contact.DeviceID, &contact.JID, &contact.Phone,
			&contact.Name, &contact.LastName, &contact.ShortName, &contact.CustomName, &contact.PushName, &contact.AvatarURL,
			&contact.AvatarMediaAssetID, &contact.AvatarSource, &contact.AvatarUpdatedAt, &contact.AvatarRevision,
			&contact.Email, &contact.Company, &contact.Age, &contact.DNI, &contact.BirthDate, &contact.Address, &contact.Distrito, &contact.Ocupacion, &contact.Tags, &contact.Notes, &contact.Source,
			&contact.IsGroup, &contact.CreatedAt, &contact.UpdatedAt,
			&contact.DoNotContact, &contact.DoNotContactAt, &contact.DoNotContactBy, &contact.DoNotContactReason,
		); err != nil {
			return nil, err
		}
		contacts = append(contacts, contact)
	}
	return contacts, nil
}

func (r *ContactRepository) GetByAccountIDWithFilters(ctx context.Context, accountID uuid.UUID, filter domain.ContactFilter) ([]*domain.Contact, int, error) {
	baseQuery := `
		FROM contacts
		WHERE account_id = $1 AND is_group = $2
	`
	args := []interface{}{accountID, filter.IsGroup}
	argNum := 3

	if filter.Search != "" {
		baseQuery += fmt.Sprintf(` AND (
			name ILIKE $%d OR last_name ILIKE $%d OR short_name ILIKE $%d OR custom_name ILIKE $%d OR push_name ILIKE $%d OR
			phone ILIKE $%d OR jid ILIKE $%d OR email ILIKE $%d OR company ILIKE $%d
		)`, argNum, argNum, argNum, argNum, argNum, argNum, argNum, argNum, argNum)
		args = append(args, "%"+filter.Search+"%")
		argNum++
		if extra, value := usernameSearchClause(filter.Search, argNum, false); extra != "" {
			baseQuery = strings.TrimSuffix(baseQuery, ")") + extra + ")"
			args = append(args, value)
			argNum++
		}
	}

	if filter.DeviceID != nil {
		baseQuery += fmt.Sprintf(" AND device_id = $%d", argNum)
		args = append(args, *filter.DeviceID)
		argNum++
	}

	if filter.HasPhone {
		baseQuery += " AND phone IS NOT NULL AND phone != ''"
	}

	if len(filter.Tags) > 0 {
		baseQuery += fmt.Sprintf(" AND tags && $%d", argNum)
		args = append(args, filter.Tags)
		argNum++
	}

	if len(filter.TagIDs) > 0 {
		baseQuery += fmt.Sprintf(" AND id IN (SELECT contact_id FROM contact_tags WHERE tag_id = ANY($%d))", argNum)
		args = append(args, filter.TagIDs)
		argNum++
	}

	if len(filter.MatchingContactIDs) > 0 {
		baseQuery += fmt.Sprintf(" AND id = ANY($%d)", argNum)
		args = append(args, filter.MatchingContactIDs)
		argNum++
	}

	if len(filter.TagNames) > 0 {
		if filter.TagMode == "AND" {
			baseQuery += fmt.Sprintf(
				" AND id IN (SELECT ct.contact_id FROM contact_tags ct JOIN tags t ON t.id = ct.tag_id WHERE t.name = ANY($%d) GROUP BY ct.contact_id HAVING COUNT(DISTINCT t.name) = $%d)",
				argNum, argNum+1,
			)
			args = append(args, filter.TagNames, len(filter.TagNames))
			argNum += 2
		} else {
			baseQuery += fmt.Sprintf(
				" AND id IN (SELECT ct.contact_id FROM contact_tags ct JOIN tags t ON t.id = ct.tag_id WHERE t.name = ANY($%d))",
				argNum,
			)
			args = append(args, filter.TagNames)
			argNum++
		}
	}

	if len(filter.ExcludeTagNames) > 0 {
		baseQuery += fmt.Sprintf(
			" AND id NOT IN (SELECT ct.contact_id FROM contact_tags ct JOIN tags t ON t.id = ct.tag_id WHERE t.name = ANY($%d))",
			argNum,
		)
		args = append(args, filter.ExcludeTagNames)
		argNum++
	}

	if len(filter.CfFilterContactIDs) > 0 {
		baseQuery += fmt.Sprintf(" AND id = ANY($%d)", argNum)
		args = append(args, filter.CfFilterContactIDs)
		argNum++
	}

	if filter.WithoutActiveLead {
		baseQuery += ` AND NOT EXISTS (
			SELECT 1 FROM leads l
			WHERE l.account_id = contacts.account_id
			  AND l.contact_id = contacts.id
			  AND l.is_archived = false
			  AND l.status = 'open'
			  AND l.deleted_at IS NULL
		)`
	}

	if filter.DateField == "created_at" || filter.DateField == "updated_at" {
		if filter.DateFrom != "" {
			baseQuery += fmt.Sprintf(" AND %s >= $%d", filter.DateField, argNum)
			args = append(args, filter.DateFrom)
			argNum++
		}
		if filter.DateTo != "" {
			baseQuery += fmt.Sprintf(" AND %s < $%d", filter.DateField, argNum)
			args = append(args, filter.DateTo)
			argNum++
		}
	}

	// Count
	var total int
	if err := r.db.QueryRow(ctx, "SELECT COUNT(*) "+baseQuery, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	// Select with last activity from chats + lead count
	selectQuery := `
		SELECT c.id, c.account_id, c.device_id, c.jid, c.phone, c.name, c.last_name, c.short_name, c.custom_name, c.push_name, c.avatar_url,
		       c.email, c.company, c.age, c.dni, c.birth_date, c.address, c.distrito, c.ocupacion, c.tags, c.notes, c.source, c.is_group, c.created_at, c.updated_at,
		       c.google_sync, c.google_synced_at, c.google_sync_error,
		       c.do_not_contact, c.do_not_contact_at, c.do_not_contact_by, c.do_not_contact_reason,
		       ch_agg.last_activity,
		       COALESCE(lc.cnt, 0) AS lead_count,COALESCE(c.whatsapp_username,''),` + contactObservedUsernameSQL + `
		FROM contacts c
		LEFT JOIN (
			SELECT ch.contact_id, MAX(ch.last_message_at) AS last_activity
			FROM chats ch
			WHERE ch.account_id = $1
			GROUP BY ch.contact_id
		) ch_agg ON ch_agg.contact_id = c.id
		LEFT JOIN (
			SELECT contact_id, COUNT(*) AS cnt
			FROM leads
			WHERE account_id = $1 AND contact_id IS NOT NULL AND is_archived = false AND status = 'open' AND deleted_at IS NULL
			GROUP BY contact_id
		) lc ON lc.contact_id = c.id
		WHERE c.account_id = $1 AND c.is_group = $2
	`

	// Re-apply filters with c. prefix
	selectArgs := []interface{}{accountID, filter.IsGroup}
	selectArgNum := 3

	if filter.Search != "" {
		selectQuery += fmt.Sprintf(` AND (
			c.name ILIKE $%d OR c.last_name ILIKE $%d OR c.short_name ILIKE $%d OR c.custom_name ILIKE $%d OR c.push_name ILIKE $%d OR
			c.phone ILIKE $%d OR c.jid ILIKE $%d OR c.email ILIKE $%d OR c.company ILIKE $%d
		)`, selectArgNum, selectArgNum, selectArgNum, selectArgNum, selectArgNum, selectArgNum, selectArgNum, selectArgNum, selectArgNum)
		selectArgs = append(selectArgs, "%"+filter.Search+"%")
		selectArgNum++
		if extra, value := usernameSearchClause(filter.Search, selectArgNum, false); extra != "" {
			selectQuery = strings.TrimSuffix(selectQuery, ")") + extra + ")"
			selectArgs = append(selectArgs, value)
			selectArgNum++
		}
	}
	if filter.DeviceID != nil {
		selectQuery += fmt.Sprintf(" AND c.device_id = $%d", selectArgNum)
		selectArgs = append(selectArgs, *filter.DeviceID)
		selectArgNum++
	}
	if filter.HasPhone {
		selectQuery += " AND c.phone IS NOT NULL AND c.phone != ''"
	}
	if len(filter.Tags) > 0 {
		selectQuery += fmt.Sprintf(" AND c.tags && $%d", selectArgNum)
		selectArgs = append(selectArgs, filter.Tags)
		selectArgNum++
	}
	if len(filter.TagIDs) > 0 {
		selectQuery += fmt.Sprintf(" AND c.id IN (SELECT contact_id FROM contact_tags WHERE tag_id = ANY($%d))", selectArgNum)
		selectArgs = append(selectArgs, filter.TagIDs)
		selectArgNum++
	}

	if len(filter.MatchingContactIDs) > 0 {
		selectQuery += fmt.Sprintf(" AND c.id = ANY($%d)", selectArgNum)
		selectArgs = append(selectArgs, filter.MatchingContactIDs)
		selectArgNum++
	}

	if len(filter.TagNames) > 0 {
		if filter.TagMode == "AND" {
			selectQuery += fmt.Sprintf(
				" AND c.id IN (SELECT ct.contact_id FROM contact_tags ct JOIN tags t ON t.id = ct.tag_id WHERE t.name = ANY($%d) GROUP BY ct.contact_id HAVING COUNT(DISTINCT t.name) = $%d)",
				selectArgNum, selectArgNum+1,
			)
			selectArgs = append(selectArgs, filter.TagNames, len(filter.TagNames))
			selectArgNum += 2
		} else {
			selectQuery += fmt.Sprintf(
				" AND c.id IN (SELECT ct.contact_id FROM contact_tags ct JOIN tags t ON t.id = ct.tag_id WHERE t.name = ANY($%d))",
				selectArgNum,
			)
			selectArgs = append(selectArgs, filter.TagNames)
			selectArgNum++
		}
	}

	if len(filter.ExcludeTagNames) > 0 {
		selectQuery += fmt.Sprintf(
			" AND c.id NOT IN (SELECT ct.contact_id FROM contact_tags ct JOIN tags t ON t.id = ct.tag_id WHERE t.name = ANY($%d))",
			selectArgNum,
		)
		selectArgs = append(selectArgs, filter.ExcludeTagNames)
		selectArgNum++
	}

	if len(filter.CfFilterContactIDs) > 0 {
		selectQuery += fmt.Sprintf(" AND c.id = ANY($%d)", selectArgNum)
		selectArgs = append(selectArgs, filter.CfFilterContactIDs)
		selectArgNum++
	}

	if filter.WithoutActiveLead {
		selectQuery += ` AND NOT EXISTS (
			SELECT 1 FROM leads l
			WHERE l.account_id = c.account_id
			  AND l.contact_id = c.id
			  AND l.is_archived = false
			  AND l.status = 'open'
			  AND l.deleted_at IS NULL
		)`
	}

	if filter.DateField == "created_at" || filter.DateField == "updated_at" {
		if filter.DateFrom != "" {
			selectQuery += fmt.Sprintf(" AND c.%s >= $%d", filter.DateField, selectArgNum)
			selectArgs = append(selectArgs, filter.DateFrom)
			selectArgNum++
		}
		if filter.DateTo != "" {
			selectQuery += fmt.Sprintf(" AND c.%s < $%d", filter.DateField, selectArgNum)
			selectArgs = append(selectArgs, filter.DateTo)
			selectArgNum++
		}
	}
	_ = selectArgNum

	// Dynamic sort
	switch filter.SortBy {
	case "relevance":
		// Exact/prefix phone matches come first, followed by exact and prefix
		// identity matches. The original activity ordering remains the stable
		// fallback for broad substring results.
		selectArgs = append(selectArgs, strings.TrimSpace(filter.Search))
		searchArg := len(selectArgs)
		selectQuery += fmt.Sprintf(` ORDER BY CASE
			WHEN regexp_replace(COALESCE(c.phone,''), '[^0-9]', '', 'g') <> ''
			 AND regexp_replace(COALESCE(c.phone,''), '[^0-9]', '', 'g') = regexp_replace($%d, '[^0-9]', '', 'g') THEN 0
			WHEN regexp_replace($%d, '[^0-9]', '', 'g') <> ''
			 AND regexp_replace(COALESCE(c.phone,''), '[^0-9]', '', 'g') LIKE regexp_replace($%d, '[^0-9]', '', 'g') || '%%' THEN 1
			WHEN LOWER(COALESCE(c.custom_name, c.name, '')) = LOWER($%d) THEN 2
			WHEN LOWER(COALESCE(c.last_name,'')) = LOWER($%d) THEN 3
			WHEN LOWER(COALESCE(c.company,'')) = LOWER($%d) THEN 4
			WHEN LOWER(COALESCE(c.custom_name, c.name, '')) LIKE LOWER($%d) || '%%' THEN 5
			WHEN LOWER(COALESCE(c.last_name,'')) LIKE LOWER($%d) || '%%' THEN 6
			WHEN LOWER(COALESCE(c.company,'')) LIKE LOWER($%d) || '%%' THEN 7
			ELSE 8 END,
			ch_agg.last_activity DESC NULLS LAST, c.updated_at DESC`, searchArg, searchArg, searchArg,
			searchArg, searchArg, searchArg, searchArg, searchArg, searchArg)
	case "name":
		ord := "ASC"
		if filter.SortOrder == "desc" {
			ord = "DESC"
		}
		selectQuery += " ORDER BY LOWER(COALESCE(NULLIF(BTRIM(c.custom_name),''), NULLIF(BTRIM(c.name),''), NULLIF(BTRIM(c.push_name),''), NULLIF(BTRIM(c.phone),''), c.jid)) " + ord + ", c.id ASC"
	case "lead_count":
		ord := "DESC"
		if filter.SortOrder == "asc" {
			ord = "ASC"
		}
		selectQuery += " ORDER BY lead_count " + ord + " NULLS LAST, c.updated_at DESC"
	case "created_at":
		ord := "DESC"
		if filter.SortOrder == "asc" {
			ord = "ASC"
		}
		selectQuery += " ORDER BY c.created_at " + ord + ", c.updated_at DESC"
	default:
		selectQuery += " ORDER BY ch_agg.last_activity DESC NULLS LAST, c.updated_at DESC"
	}

	if filter.Limit > 0 {
		selectQuery += fmt.Sprintf(" LIMIT %d", filter.Limit)
		if filter.Offset > 0 {
			selectQuery += fmt.Sprintf(" OFFSET %d", filter.Offset)
		}
	}

	rows, err := r.db.Query(ctx, selectQuery, selectArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var contacts []*domain.Contact
	for rows.Next() {
		contact := &domain.Contact{}
		if err := rows.Scan(
			&contact.ID, &contact.AccountID, &contact.DeviceID, &contact.JID, &contact.Phone,
			&contact.Name, &contact.LastName, &contact.ShortName, &contact.CustomName, &contact.PushName, &contact.AvatarURL,
			&contact.Email, &contact.Company, &contact.Age, &contact.DNI, &contact.BirthDate, &contact.Address, &contact.Distrito, &contact.Ocupacion, &contact.Tags, &contact.Notes, &contact.Source,
			&contact.IsGroup, &contact.CreatedAt, &contact.UpdatedAt,
			&contact.GoogleSync, &contact.GoogleSyncedAt, &contact.GoogleSyncError,
			&contact.DoNotContact, &contact.DoNotContactAt, &contact.DoNotContactBy, &contact.DoNotContactReason,
			&contact.LastActivity,
			&contact.LeadCount, &contact.WhatsAppUsername, &contact.ObservedUsername,
		); err != nil {
			return nil, 0, err
		}
		contacts = append(contacts, contact)
	}
	return contacts, total, nil
}

func (r *ContactRepository) GetByJID(ctx context.Context, accountID uuid.UUID, jid string) (*domain.Contact, error) {
	contact := &domain.Contact{}
	err := r.db.QueryRow(ctx, `
		SELECT id, account_id, device_id, jid, phone, name, last_name, short_name, custom_name, push_name, avatar_url,
		       avatar_media_asset_id,avatar_source,avatar_updated_at,COALESCE(avatar_revision,0),
		       email, company, age, dni, birth_date, address, distrito, ocupacion, tags, notes, source, is_group, created_at, updated_at,
		       do_not_contact, do_not_contact_at, do_not_contact_by, do_not_contact_reason
		FROM contacts WHERE account_id = $1 AND jid = $2
	`, accountID, jid).Scan(
		&contact.ID, &contact.AccountID, &contact.DeviceID, &contact.JID, &contact.Phone,
		&contact.Name, &contact.LastName, &contact.ShortName, &contact.CustomName, &contact.PushName, &contact.AvatarURL,
		&contact.AvatarMediaAssetID, &contact.AvatarSource, &contact.AvatarUpdatedAt, &contact.AvatarRevision,
		&contact.Email, &contact.Company, &contact.Age, &contact.DNI, &contact.BirthDate, &contact.Address, &contact.Distrito, &contact.Ocupacion, &contact.Tags, &contact.Notes, &contact.Source,
		&contact.IsGroup, &contact.CreatedAt, &contact.UpdatedAt,
		&contact.DoNotContact, &contact.DoNotContactAt, &contact.DoNotContactBy, &contact.DoNotContactReason,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return contact, err
}

func (r *ContactRepository) GetByPhone(ctx context.Context, accountID uuid.UUID, phone string) (*domain.Contact, error) {
	contact := &domain.Contact{}
	err := r.db.QueryRow(ctx, `
		SELECT id, account_id, device_id, jid, phone, name, last_name, short_name, custom_name, push_name, avatar_url,
		       email, company, age, dni, birth_date, address, distrito, ocupacion, tags, notes, source, is_group, created_at, updated_at,
		       do_not_contact, do_not_contact_at, do_not_contact_by, do_not_contact_reason
		FROM contacts WHERE account_id = $1 AND phone = $2
		LIMIT 1
	`, accountID, phone).Scan(
		&contact.ID, &contact.AccountID, &contact.DeviceID, &contact.JID, &contact.Phone,
		&contact.Name, &contact.LastName, &contact.ShortName, &contact.CustomName, &contact.PushName, &contact.AvatarURL,
		&contact.Email, &contact.Company, &contact.Age, &contact.DNI, &contact.BirthDate, &contact.Address, &contact.Distrito, &contact.Ocupacion, &contact.Tags, &contact.Notes, &contact.Source,
		&contact.IsGroup, &contact.CreatedAt, &contact.UpdatedAt,
		&contact.DoNotContact, &contact.DoNotContactAt, &contact.DoNotContactBy, &contact.DoNotContactReason,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return contact, err
}

func (r *ContactRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Contact, error) {
	contact := &domain.Contact{}
	err := r.db.QueryRow(ctx, `
		SELECT id, account_id, device_id, jid, phone, name, last_name, short_name, custom_name, push_name, avatar_url,
		       email, company, age, dni, birth_date, address, distrito, ocupacion, tags, notes, source, is_group, created_at, updated_at,
		       google_sync, google_resource_name, google_synced_at, google_sync_error,
		       do_not_contact, do_not_contact_at, do_not_contact_by, do_not_contact_reason
		FROM contacts WHERE id = $1
	`, id).Scan(
		&contact.ID, &contact.AccountID, &contact.DeviceID, &contact.JID, &contact.Phone,
		&contact.Name, &contact.LastName, &contact.ShortName, &contact.CustomName, &contact.PushName, &contact.AvatarURL,
		&contact.Email, &contact.Company, &contact.Age, &contact.DNI, &contact.BirthDate, &contact.Address, &contact.Distrito, &contact.Ocupacion, &contact.Tags, &contact.Notes, &contact.Source,
		&contact.IsGroup, &contact.CreatedAt, &contact.UpdatedAt,
		&contact.GoogleSync, &contact.GoogleResourceName, &contact.GoogleSyncedAt, &contact.GoogleSyncError,
		&contact.DoNotContact, &contact.DoNotContactAt, &contact.DoNotContactBy, &contact.DoNotContactReason,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return contact, err
}

func (r *ContactRepository) GetByIDForAccount(ctx context.Context, accountID, id uuid.UUID) (*domain.Contact, error) {
	contact := &domain.Contact{}
	err := r.db.QueryRow(ctx, `
		SELECT id, account_id, device_id, jid, phone, name, last_name, short_name, custom_name, push_name, avatar_url,
		       email, company, age, dni, birth_date, address, distrito, ocupacion, tags, notes, source, is_group, created_at, updated_at,
		       google_sync, google_resource_name, google_synced_at, google_sync_error,
		       do_not_contact, do_not_contact_at, do_not_contact_by, do_not_contact_reason
		FROM contacts WHERE account_id = $1 AND id = $2
	`, accountID, id).Scan(
		&contact.ID, &contact.AccountID, &contact.DeviceID, &contact.JID, &contact.Phone,
		&contact.Name, &contact.LastName, &contact.ShortName, &contact.CustomName, &contact.PushName, &contact.AvatarURL,
		&contact.Email, &contact.Company, &contact.Age, &contact.DNI, &contact.BirthDate, &contact.Address, &contact.Distrito, &contact.Ocupacion, &contact.Tags, &contact.Notes, &contact.Source,
		&contact.IsGroup, &contact.CreatedAt, &contact.UpdatedAt,
		&contact.GoogleSync, &contact.GoogleResourceName, &contact.GoogleSyncedAt, &contact.GoogleSyncError,
		&contact.DoNotContact, &contact.DoNotContactAt, &contact.DoNotContactBy, &contact.DoNotContactReason,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return contact, err
}

func (r *ContactRepository) Update(ctx context.Context, contact *domain.Contact) error {
	_, err := r.db.Exec(ctx, `
		UPDATE contacts SET
			name = $1, last_name = $2, short_name = $3, custom_name = $4, push_name = $5,
			email = $6, company = $7, age = $8,
			tags = $9, notes = $10, phone = $11, dni = $12, birth_date = $13, address = $14, distrito = $15, ocupacion = $16, source = $17, updated_at = NOW()
		WHERE id = $18 AND account_id = $19
	`, contact.Name, contact.LastName, contact.ShortName, contact.CustomName, contact.PushName, contact.Email, contact.Company,
		contact.Age, contact.Tags, contact.Notes, contact.Phone, contact.DNI, contact.BirthDate, contact.Address, contact.Distrito, contact.Ocupacion, contact.Source, contact.ID, contact.AccountID)
	if err != nil {
		return err
	}
	changed, err := applyDurableSuppressionToContact(ctx, r.db, contact.AccountID, contact.ID)
	if err != nil {
		return err
	}
	if changed {
		fresh, err := r.GetByID(ctx, contact.ID)
		if err != nil {
			return err
		}
		if fresh != nil {
			*contact = *fresh
		}
	}
	return nil
}

// SyncToParticipants propagates contact fields to all linked event_participants and campaign_recipients
func (r *ContactRepository) SyncToParticipants(ctx context.Context, contact *domain.Contact) error {
	name := contact.DisplayName()
	_, participantErr := r.db.Exec(ctx, `
		UPDATE event_participants ep SET
			name = $2,
			last_name = $3,
			short_name = $4,
			phone = $5,
			email = $6,
			age = $7,
			company = $8,
			dni = $9,
			birth_date = $10,
			address = $11,
			distrito = $12,
			ocupacion = $13,
			updated_at = NOW()
		FROM events e
		WHERE ep.contact_id = $1 AND e.id=ep.event_id AND e.account_id=$14
	`, contact.ID, name, contact.LastName, contact.ShortName, contact.Phone, contact.Email, contact.Age,
		contact.Company, contact.DNI, contact.BirthDate, contact.Address, contact.Distrito, contact.Ocupacion, contact.AccountID)
	if participantErr != nil {
		log.Printf("[SYNC] Error syncing contact %s to event_participants: %v", contact.ID, participantErr)
	}
	_, campaignErr := r.db.Exec(ctx, `
		UPDATE campaign_recipients cr SET name=$2, phone=$3, jid=COALESCE(NULLIF($4,''),cr.jid)
		FROM campaigns campaign
		WHERE cr.contact_id=$1 AND campaign.id=cr.campaign_id AND campaign.account_id=$5
	`, contact.ID, name, contact.Phone, contact.JID, contact.AccountID)
	if campaignErr != nil {
		log.Printf("[SYNC] Error syncing contact %s to campaign_recipients: %v", contact.ID, campaignErr)
	}
	if participantErr != nil {
		return participantErr
	}
	return campaignErr
}

// SyncToLead removes legacy personal snapshots from linked opportunities.
// Reads hydrate profile data from Contact; copying values here would make a
// cleared Contact field reappear later through COALESCE fallback.
func (r *ContactRepository) SyncToLead(ctx context.Context, contact *domain.Contact) error {
	_, err := r.db.Exec(ctx, `
		UPDATE leads SET
			name=NULL, last_name=NULL, short_name=NULL, phone=NULL, email=NULL,
			company=NULL, age=NULL, dni=NULL, birth_date=NULL, address=NULL,
			distrito=NULL, ocupacion=NULL,
			updated_at = NOW()
		WHERE contact_id = $1 AND account_id = $2
		  AND (name IS NOT NULL OR last_name IS NOT NULL OR short_name IS NOT NULL
		       OR phone IS NOT NULL OR email IS NOT NULL OR company IS NOT NULL
		       OR age IS NOT NULL OR dni IS NOT NULL OR birth_date IS NOT NULL
		       OR address IS NOT NULL OR distrito IS NOT NULL OR ocupacion IS NOT NULL)
	`, contact.ID, contact.AccountID)
	if err != nil {
		log.Printf("[SYNC] Error syncing contact %s to leads: %v", contact.ID, err)
	}
	return nil
}

func (r *ContactRepository) ClaimAvatarRefresh(ctx context.Context, accountID uuid.UUID, jid string, ttl time.Duration) (bool, error) {
	if ttl <= 0 {
		ttl = 7 * 24 * time.Hour
	}
	var claimed bool
	err := r.db.QueryRow(ctx, `
		UPDATE contacts
		SET avatar_checked_at = NOW()
		WHERE account_id = $1
		  AND jid = $2
		  AND (avatar_checked_at IS NULL OR avatar_checked_at < NOW() - $3::interval)
		RETURNING TRUE
	`, accountID, jid, fmt.Sprintf("%d seconds", int(ttl.Seconds()))).Scan(&claimed)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	return claimed, err
}

func (r *ContactRepository) UpdateAvatarURL(ctx context.Context, accountID uuid.UUID, jid, avatarURL string) (bool, error) {
	var changed bool
	err := r.db.QueryRow(ctx, `
		WITH previous AS (
			SELECT avatar_url FROM contacts WHERE account_id = $2 AND jid = $3
		), updated AS (
			UPDATE contacts
			SET avatar_url = $1,
			    avatar_checked_at = NOW(),
			    updated_at = CASE WHEN avatar_url IS DISTINCT FROM $1 THEN NOW() ELSE updated_at END
			WHERE account_id = $2 AND jid = $3
			RETURNING TRUE
		)
		SELECT COALESCE((SELECT avatar_url FROM previous) IS DISTINCT FROM $1, FALSE)
	`, avatarURL, accountID, jid).Scan(&changed)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	return changed, err
}

func (r *ContactRepository) Delete(ctx context.Context, accountID, id uuid.UUID) error {
	return r.deleteTree(ctx, accountID, []uuid.UUID{id}, false)
}

func (r *ContactRepository) DeleteBatch(ctx context.Context, accountID uuid.UUID, ids []uuid.UUID) error {
	return r.deleteTree(ctx, accountID, ids, false)
}

func (r *ContactRepository) DeleteAll(ctx context.Context, accountID uuid.UUID) error {
	return r.deleteTree(ctx, accountID, nil, true)
}

func (r *ContactRepository) deleteTree(ctx context.Context, accountID uuid.UUID, ids []uuid.UUID, deleteAll bool) error {
	if !deleteAll && len(ids) == 0 {
		return nil
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	where := `account_id = $1`
	args := []interface{}{accountID}
	if !deleteAll {
		where += ` AND id = ANY($2)`
		args = append(args, ids)
	}

	contactSQL := fmt.Sprintf(`SELECT id, jid FROM contacts WHERE %s`, where)
	rows, err := tx.Query(ctx, contactSQL, args...)
	if err != nil {
		return err
	}
	contactIDs := make([]uuid.UUID, 0, len(ids))
	jids := make([]string, 0, len(ids))
	for rows.Next() {
		var id uuid.UUID
		var jid string
		if err := rows.Scan(&id, &jid); err != nil {
			rows.Close()
			return err
		}
		contactIDs = append(contactIDs, id)
		if strings.TrimSpace(jid) != "" {
			jids = append(jids, jid)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if len(contactIDs) == 0 {
		if !deleteAll && len(ids) == 1 {
			return pgx.ErrNoRows
		}
		return tx.Commit(ctx)
	}

	// Freeze every current identity of DNC contacts before deleting aliases,
	// chats or leads. This covers phone/JID edits made after the original block.
	if _, err := tx.Exec(ctx, `
		WITH blocked AS (
			SELECT id, COALESCE(NULLIF(do_not_contact_reason,''),'Contacto eliminado mientras estaba en DNC') AS reason, do_not_contact_by
			FROM contacts WHERE account_id=$1 AND id=ANY($2) AND do_not_contact=TRUE
		), identities AS (
			SELECT b.id AS contact_id, 'jid'::text AS identity_type, LOWER(BTRIM(c.jid)) AS normalized_value, b.reason, b.do_not_contact_by FROM blocked b JOIN contacts c ON c.id=b.id WHERE NULLIF(BTRIM(c.jid),'') IS NOT NULL
			UNION SELECT b.id, 'phone', REGEXP_REPLACE(c.phone, '[^0-9]', '', 'g'), b.reason, b.do_not_contact_by FROM blocked b JOIN contacts c ON c.id=b.id WHERE REGEXP_REPLACE(COALESCE(c.phone,''), '[^0-9]', '', 'g') <> ''
			UNION SELECT b.id, 'phone', REGEXP_REPLACE(cp.phone, '[^0-9]', '', 'g'), b.reason, b.do_not_contact_by FROM blocked b JOIN contact_phones cp ON cp.contact_id=b.id WHERE REGEXP_REPLACE(COALESCE(cp.phone,''), '[^0-9]', '', 'g') <> ''
			UNION SELECT b.id, CASE WHEN LOWER(ca.alias_type)='jid' OR ca.alias_value LIKE '%@%' THEN 'jid' ELSE 'phone' END, CASE WHEN LOWER(ca.alias_type)='jid' OR ca.alias_value LIKE '%@%' THEN LOWER(BTRIM(ca.alias_value)) ELSE REGEXP_REPLACE(ca.alias_value, '[^0-9]', '', 'g') END, b.reason, b.do_not_contact_by FROM blocked b JOIN contact_aliases ca ON ca.contact_id=b.id
			UNION SELECT b.id, 'jid', LOWER(BTRIM(ch.jid)), b.reason, b.do_not_contact_by FROM blocked b JOIN chats ch ON ch.contact_id=b.id AND ch.account_id=$1 WHERE NULLIF(BTRIM(ch.jid),'') IS NOT NULL
			UNION SELECT b.id, 'jid', LOWER(BTRIM(l.jid)), b.reason, b.do_not_contact_by FROM blocked b JOIN leads l ON l.contact_id=b.id AND l.account_id=$1 WHERE NULLIF(BTRIM(l.jid),'') IS NOT NULL
		)
		INSERT INTO contact_suppressions (account_id, contact_id, identity_type, normalized_value, reason, created_by)
		SELECT $1, contact_id, identity_type, normalized_value, reason, do_not_contact_by FROM identities WHERE NULLIF(BTRIM(normalized_value),'') IS NOT NULL
		ON CONFLICT (account_id, identity_type, normalized_value) DO UPDATE SET contact_id=EXCLUDED.contact_id, reason=EXCLUDED.reason, created_by=EXCLUDED.created_by, active=TRUE, updated_at=NOW(), released_at=NULL, released_by=NULL
	`, accountID, contactIDs); err != nil {
		return err
	}

	chatRows, err := tx.Query(ctx, `
		SELECT id
		FROM chats
		WHERE account_id = $1
		  AND (contact_id = ANY($2) OR jid = ANY($3))
	`, accountID, contactIDs, jids)
	if err != nil {
		return err
	}
	chatIDs := []uuid.UUID{}
	for chatRows.Next() {
		var id uuid.UUID
		if err := chatRows.Scan(&id); err != nil {
			chatRows.Close()
			return err
		}
		chatIDs = append(chatIDs, id)
	}
	if err := chatRows.Err(); err != nil {
		chatRows.Close()
		return err
	}
	chatRows.Close()

	if len(chatIDs) > 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM messages WHERE account_id = $1 AND chat_id = ANY($2)`, accountID, chatIDs); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM chats WHERE account_id = $1 AND id = ANY($2)`, accountID, chatIDs); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM leads WHERE account_id = $1 AND contact_id = ANY($2)`, accountID, contactIDs); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM contacts WHERE account_id = $1 AND id = ANY($2)`, accountID, contactIDs); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *ContactRepository) FindDuplicates(ctx context.Context, accountID uuid.UUID) ([][]*domain.Contact, error) {
	groups, err := r.FindDuplicateGroups(ctx, accountID)
	if err != nil {
		return nil, err
	}
	result := make([][]*domain.Contact, 0, len(groups))
	for _, group := range groups {
		contacts := make([]*domain.Contact, 0, len(group.Contacts))
		for _, candidate := range group.Contacts {
			contacts = append(contacts, candidate.Contact)
		}
		result = append(result, contacts)
	}
	return result, nil
}

func (r *ContactRepository) FindDuplicateGroups(ctx context.Context, accountID uuid.UUID) ([]*domain.ContactDuplicateGroup, error) {
	return r.FindDuplicateGroupsForActor(ctx, accountID, uuid.Nil, false)
}

func (r *ContactRepository) FindDuplicateGroupsForActor(ctx context.Context, accountID, actorID uuid.UUID, taskDataAllowed bool) ([]*domain.ContactDuplicateGroup, error) {
	rows, err := r.db.Query(ctx, `
		WITH normalized AS (
			SELECT c.id,
			       regexp_replace(COALESCE(NULLIF(c.phone, ''), split_part(c.jid, '@', 1)), '[^0-9]', '', 'g') AS normalized_phone
			FROM contacts c
			WHERE c.account_id = $1 AND c.is_group = FALSE
		), duplicate_keys AS (
			SELECT normalized_phone
			FROM normalized
			WHERE normalized_phone <> ''
			GROUP BY normalized_phone
			HAVING COUNT(*) > 1
		)
		SELECT c.id, c.account_id, c.device_id, c.jid, c.phone, c.name, c.last_name, c.short_name, c.custom_name, c.push_name,
		       c.avatar_url, c.email, c.company, c.age, c.dni, c.birth_date, c.address, c.distrito, c.ocupacion, c.tags, c.notes,
		       c.source, c.is_group, c.created_at, c.updated_at, c.google_sync, c.google_resource_name, c.google_synced_at, c.google_sync_error,
		       n.normalized_phone
		FROM contacts c
		JOIN normalized n ON n.id = c.id
		JOIN duplicate_keys dk ON dk.normalized_phone = n.normalized_phone
		WHERE c.account_id = $1 AND c.is_group = FALSE
		ORDER BY n.normalized_phone, c.updated_at DESC
	`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	grouped := map[string][]*domain.ContactDuplicateCandidate{}
	order := []string{}
	for rows.Next() {
		contact := &domain.Contact{}
		normalizedPhone := ""
		if err := rows.Scan(
			&contact.ID, &contact.AccountID, &contact.DeviceID, &contact.JID, &contact.Phone,
			&contact.Name, &contact.LastName, &contact.ShortName, &contact.CustomName, &contact.PushName, &contact.AvatarURL,
			&contact.Email, &contact.Company, &contact.Age, &contact.DNI, &contact.BirthDate, &contact.Address, &contact.Distrito, &contact.Ocupacion, &contact.Tags, &contact.Notes,
			&contact.Source, &contact.IsGroup, &contact.CreatedAt, &contact.UpdatedAt, &contact.GoogleSync, &contact.GoogleResourceName, &contact.GoogleSyncedAt, &contact.GoogleSyncError,
			&normalizedPhone,
		); err != nil {
			return nil, err
		}
		counts, _ := r.countContactRelations(ctx, accountID, actorID, taskDataAllowed, []uuid.UUID{contact.ID})
		if _, ok := grouped[normalizedPhone]; !ok {
			order = append(order, normalizedPhone)
		}
		grouped[normalizedPhone] = append(grouped[normalizedPhone], &domain.ContactDuplicateCandidate{Contact: contact, Counts: counts})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	groups := make([]*domain.ContactDuplicateGroup, 0, len(order))
	for _, phone := range order {
		candidates := grouped[phone]
		groups = append(groups, &domain.ContactDuplicateGroup{
			GroupKey:          "phone:" + phone,
			NormalizedPhone:   phone,
			Confidence:        "high",
			Reason:            "same_normalized_phone",
			RecommendedKeepID: recommendedContactToKeep(candidates),
			Contacts:          candidates,
		})
	}
	return groups, nil
}

func (r *ContactRepository) PreviewMergeContacts(ctx context.Context, accountID, keepID uuid.UUID, mergeIDs []uuid.UUID) (*domain.ContactMergePreview, error) {
	return r.PreviewMergeContactsForActor(ctx, accountID, uuid.Nil, false, keepID, mergeIDs)
}

func (r *ContactRepository) PreviewMergeContactsForActor(ctx context.Context, accountID, actorID uuid.UUID, taskDataAllowed bool, keepID uuid.UUID, mergeIDs []uuid.UUID) (*domain.ContactMergePreview, error) {
	mergeIDs = uniqueUUIDsExcluding(mergeIDs, keepID)
	if len(mergeIDs) == 0 {
		return nil, fmt.Errorf("provide merge_ids")
	}
	allIDs := append([]uuid.UUID{keepID}, mergeIDs...)
	contacts, err := r.getContactsByIDsForAccount(ctx, accountID, allIDs)
	if err != nil {
		return nil, err
	}
	if len(contacts) != len(allIDs) {
		return nil, fmt.Errorf("all contacts must exist in the selected account")
	}
	keep := contacts[keepID]
	if keep == nil {
		return nil, fmt.Errorf("contact to keep not found")
	}
	counts, _ := r.countContactRelations(ctx, accountID, actorID, taskDataAllowed, mergeIDs)
	leads, err := r.getMergeLeadPreview(ctx, accountID, allIDs)
	if err != nil {
		return nil, err
	}
	return &domain.ContactMergePreview{
		KeepID:   keepID,
		MergeIDs: mergeIDs,
		Fields:   buildMergeFieldPreview(keep, contacts, mergeIDs),
		Leads:    leads,
		Counts:   counts,
		Warnings: r.googleMergeWarnings(keep, contacts, mergeIDs),
	}, nil
}

// GetContactsWithDuplicateLeads returns contacts with genuinely probable
// duplicates: multiple open opportunities sharing the same normalized title.
func (r *ContactRepository) GetContactsWithDuplicateLeads(ctx context.Context, accountID uuid.UUID) (int, error) {
	var count int
	err := r.db.QueryRow(ctx, `
		SELECT COUNT(DISTINCT contact_id) FROM (
			SELECT contact_id, LOWER(REGEXP_REPLACE(BTRIM(title), '\s+', ' ', 'g')) AS normalized_title
			FROM leads
			WHERE account_id = $1 AND contact_id IS NOT NULL AND status='open' AND deleted_at IS NULL
			GROUP BY contact_id, LOWER(REGEXP_REPLACE(BTRIM(title), '\s+', ' ', 'g'))
			HAVING COUNT(*) > 1
		) dup
	`, accountID).Scan(&count)
	return count, err
}

func (r *ContactRepository) MergeContacts(ctx context.Context, accountID, keepID uuid.UUID, mergeIDs []uuid.UUID, mergedBy *uuid.UUID) (*domain.ContactMergeResult, error) {
	return r.MergeContactsForActor(ctx, accountID, uuid.Nil, false, keepID, mergeIDs, mergedBy)
}

func (r *ContactRepository) MergeContactsForActor(ctx context.Context, accountID, actorID uuid.UUID, taskDataAllowed bool, keepID uuid.UUID, mergeIDs []uuid.UUID, mergedBy *uuid.UUID) (*domain.ContactMergeResult, error) {
	mergeIDs = uniqueUUIDsExcluding(mergeIDs, keepID)
	if len(mergeIDs) == 0 {
		return nil, fmt.Errorf("provide merge_ids")
	}
	movedCounts, _ := r.countContactRelations(ctx, accountID, actorID, taskDataAllowed, mergeIDs)

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	allIDs := append([]uuid.UUID{keepID}, mergeIDs...)
	contacts, err := r.loadContactsForMerge(ctx, tx, accountID, allIDs)
	if err != nil {
		return nil, err
	}
	if len(contacts) != len(allIDs) {
		return nil, fmt.Errorf("all contacts must exist in the selected account")
	}
	keep := contacts[keepID]
	if keep == nil {
		return nil, fmt.Errorf("contact to keep not found")
	}

	if err := r.mergeContactProfile(ctx, tx, keep, contacts, mergeIDs); err != nil {
		return nil, err
	}
	if err := r.insertMergeAliases(ctx, tx, accountID, keepID, contacts, mergeIDs); err != nil {
		return nil, err
	}
	if err := r.mergeContactTags(ctx, tx, keepID, mergeIDs); err != nil {
		return nil, err
	}
	if err := r.mergeContactPhones(ctx, tx, keep, mergeIDs); err != nil {
		return nil, err
	}
	if err := r.mergeContactDeviceNames(ctx, tx, keepID, mergeIDs); err != nil {
		return nil, err
	}
	if err := r.mergeCustomFieldValues(ctx, tx, keepID, mergeIDs); err != nil {
		return nil, err
	}
	if err := r.mergeEventParticipants(ctx, tx, accountID, keepID, mergeIDs); err != nil {
		return nil, err
	}
	if err := r.mergeProgramParticipants(ctx, tx, accountID, keepID, mergeIDs); err != nil {
		return nil, err
	}
	if err := r.relinkContactReferences(ctx, tx, accountID, keepID, mergeIDs); err != nil {
		return nil, err
	}

	if _, err := tx.Exec(ctx, `DELETE FROM contacts WHERE account_id = $1 AND id = ANY($2)`, accountID, mergeIDs); err != nil {
		return nil, err
	}

	summary, _ := json.Marshal(map[string]interface{}{
		"moved_counts": movedCounts,
	})
	if _, err := tx.Exec(ctx, `
		INSERT INTO contact_merge_audit (account_id, keep_contact_id, merged_contact_ids, merged_by, summary)
		VALUES ($1, $2, $3, $4, $5)
	`, accountID, keepID, mergeIDs, mergedBy, summary); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	mergedContact, err := r.GetByID(ctx, keepID)
	if err != nil {
		return nil, err
	}
	return &domain.ContactMergeResult{
		MergedContact: mergedContact,
		MovedCounts:   movedCounts,
		Warnings:      r.googleMergeWarnings(keep, contacts, mergeIDs),
	}, nil
}

func uniqueUUIDsExcluding(ids []uuid.UUID, exclude uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{exclude: true}
	result := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if id == uuid.Nil || seen[id] {
			continue
		}
		seen[id] = true
		result = append(result, id)
	}
	return result
}

func recommendedContactToKeep(candidates []*domain.ContactDuplicateCandidate) uuid.UUID {
	var best *domain.ContactDuplicateCandidate
	bestScore := -1
	for _, c := range candidates {
		score := c.Counts.Leads*10 + c.Counts.Chats*8 + c.Counts.Interactions*3 + c.Counts.Tasks*2 + c.Counts.Events + c.Counts.Programs
		if c.Contact.CustomName != nil && strings.TrimSpace(*c.Contact.CustomName) != "" {
			score += 4
		}
		if c.Contact.Name != nil && strings.TrimSpace(*c.Contact.Name) != "" {
			score += 2
		}
		if best == nil || score > bestScore || (score == bestScore && c.Contact.UpdatedAt.After(best.Contact.UpdatedAt)) {
			best = c
			bestScore = score
		}
	}
	if best == nil {
		return uuid.Nil
	}
	return best.Contact.ID
}

func (r *ContactRepository) countContactRelations(ctx context.Context, accountID, actorID uuid.UUID, taskDataAllowed bool, contactIDs []uuid.UUID) (domain.ContactRelationCounts, error) {
	var counts domain.ContactRelationCounts
	if len(contactIDs) == 0 {
		return counts, nil
	}
	err := r.db.QueryRow(ctx, `
		SELECT
			(SELECT COUNT(*) FROM leads WHERE account_id = $1 AND contact_id = ANY($2)),
			(SELECT COUNT(*) FROM chats WHERE account_id = $1 AND contact_id = ANY($2)),
			(SELECT COUNT(*) FROM tasks task
			 JOIN task_lists task_list ON task_list.account_id=task.account_id AND task_list.id=task.list_id
			 WHERE task.account_id = $1 AND task.contact_id = ANY($2) AND task.deleted_at IS NULL
			   AND $3::boolean AND `+taskActorCanViewSQL("task", "task_list", "$4")+`),
			(SELECT COUNT(*) FROM interactions WHERE account_id = $1 AND contact_id = ANY($2)),
			(SELECT COUNT(*) FROM event_participants ep JOIN events e ON e.id = ep.event_id WHERE e.account_id = $1 AND ep.contact_id = ANY($2)),
			(SELECT COUNT(*) FROM program_participants pp JOIN programs p ON p.id = pp.program_id WHERE p.account_id = $1 AND pp.contact_id = ANY($2)),
			(SELECT COUNT(*) FROM campaign_recipients cr JOIN campaigns ca ON ca.id = cr.campaign_id WHERE ca.account_id = $1 AND cr.contact_id = ANY($2)),
			(SELECT COUNT(*) FROM custom_field_values WHERE contact_id = ANY($2)),
			(SELECT COUNT(*) FROM contact_tags WHERE contact_id = ANY($2))
	`, accountID, contactIDs, taskDataAllowed, actorID).Scan(
		&counts.Leads, &counts.Chats, &counts.Tasks, &counts.Interactions, &counts.Events,
		&counts.Programs, &counts.CampaignRecipients, &counts.CustomFields, &counts.Tags,
	)
	return counts, err
}

func (r *ContactRepository) getContactsByIDsForAccount(ctx context.Context, accountID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]*domain.Contact, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, account_id, device_id, jid, phone, name, last_name, short_name, custom_name, push_name, avatar_url,
		       avatar_media_asset_id,avatar_source,avatar_updated_at,COALESCE(avatar_revision,0),
		       email, company, age, dni, birth_date, address, distrito, ocupacion, tags, notes, source, is_group, created_at, updated_at,
		       google_sync, google_resource_name, google_synced_at, google_sync_error,
		       do_not_contact, do_not_contact_at, do_not_contact_by, do_not_contact_reason
		FROM contacts
		WHERE account_id = $1 AND id = ANY($2)
	`, accountID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanContactMap(rows)
}

func (r *ContactRepository) loadContactsForMerge(ctx context.Context, tx pgx.Tx, accountID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]*domain.Contact, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, account_id, device_id, jid, phone, name, last_name, short_name, custom_name, push_name, avatar_url,
		       avatar_media_asset_id,avatar_source,avatar_updated_at,COALESCE(avatar_revision,0),
		       email, company, age, dni, birth_date, address, distrito, ocupacion, tags, notes, source, is_group, created_at, updated_at,
		       google_sync, google_resource_name, google_synced_at, google_sync_error,
		       do_not_contact, do_not_contact_at, do_not_contact_by, do_not_contact_reason
		FROM contacts
		WHERE account_id = $1 AND id = ANY($2)
		FOR UPDATE
	`, accountID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanContactMap(rows)
}

func scanContactMap(rows pgx.Rows) (map[uuid.UUID]*domain.Contact, error) {
	contacts := map[uuid.UUID]*domain.Contact{}
	for rows.Next() {
		contact := &domain.Contact{}
		if err := rows.Scan(
			&contact.ID, &contact.AccountID, &contact.DeviceID, &contact.JID, &contact.Phone,
			&contact.Name, &contact.LastName, &contact.ShortName, &contact.CustomName, &contact.PushName, &contact.AvatarURL,
			&contact.AvatarMediaAssetID, &contact.AvatarSource, &contact.AvatarUpdatedAt, &contact.AvatarRevision,
			&contact.Email, &contact.Company, &contact.Age, &contact.DNI, &contact.BirthDate, &contact.Address, &contact.Distrito, &contact.Ocupacion, &contact.Tags, &contact.Notes, &contact.Source,
			&contact.IsGroup, &contact.CreatedAt, &contact.UpdatedAt,
			&contact.GoogleSync, &contact.GoogleResourceName, &contact.GoogleSyncedAt, &contact.GoogleSyncError,
			&contact.DoNotContact, &contact.DoNotContactAt, &contact.DoNotContactBy, &contact.DoNotContactReason,
		); err != nil {
			return nil, err
		}
		contacts[contact.ID] = contact
	}
	return contacts, rows.Err()
}

func (r *ContactRepository) getMergeLeadPreview(ctx context.Context, accountID uuid.UUID, contactIDs []uuid.UUID) ([]domain.ContactMergeLeadPreview, error) {
	rows, err := r.db.Query(ctx, `
		SELECT l.id, l.contact_id, COALESCE(c.custom_name,c.name,c.push_name), c.phone,
		       pp.name, ps.name, l.is_archived, l.is_blocked, l.created_at
		FROM leads l
		JOIN contacts c ON c.id = l.contact_id AND c.account_id = l.account_id
		LEFT JOIN pipelines pp ON pp.id = l.pipeline_id
		LEFT JOIN pipeline_stages ps ON ps.id = l.stage_id
		WHERE l.account_id = $1 AND l.contact_id = ANY($2)
		ORDER BY l.created_at DESC
	`, accountID, contactIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	leads := []domain.ContactMergeLeadPreview{}
	for rows.Next() {
		var lead domain.ContactMergeLeadPreview
		if err := rows.Scan(&lead.ID, &lead.ContactID, &lead.Name, &lead.Phone, &lead.PipelineName, &lead.StageName, &lead.IsArchived, &lead.IsBlocked, &lead.CreatedAt); err != nil {
			return nil, err
		}
		leads = append(leads, lead)
	}
	return leads, rows.Err()
}

func buildMergeFieldPreview(keep *domain.Contact, contacts map[uuid.UUID]*domain.Contact, mergeIDs []uuid.UUID) []domain.ContactMergeFieldPreview {
	type field struct {
		key   string
		label string
		value func(*domain.Contact) *string
	}
	fields := []field{
		{"custom_name", "Nombre visible", func(c *domain.Contact) *string { return c.CustomName }},
		{"name", "Nombre WhatsApp", func(c *domain.Contact) *string { return c.Name }},
		{"last_name", "Apellido", func(c *domain.Contact) *string { return c.LastName }},
		{"short_name", "Nombre corto", func(c *domain.Contact) *string { return c.ShortName }},
		{"phone", "Telefono", func(c *domain.Contact) *string { return c.Phone }},
		{"email", "Email", func(c *domain.Contact) *string { return c.Email }},
		{"company", "Cuenta/organizacion", func(c *domain.Contact) *string { return c.Company }},
		{"dni", "DNI", func(c *domain.Contact) *string { return c.DNI }},
		{"address", "Direccion", func(c *domain.Contact) *string { return c.Address }},
		{"distrito", "Distrito", func(c *domain.Contact) *string { return c.Distrito }},
		{"ocupacion", "Ocupacion", func(c *domain.Contact) *string { return c.Ocupacion }},
		{"notes", "Notas", func(c *domain.Contact) *string { return c.Notes }},
	}
	result := make([]domain.ContactMergeFieldPreview, 0, len(fields))
	for _, f := range fields {
		finalValue, sourceID := firstNonEmptyString(keep.ID, f.value(keep), contacts, mergeIDs, f.value)
		seen := map[string]bool{}
		candidates := []string{}
		for _, id := range append([]uuid.UUID{keep.ID}, mergeIDs...) {
			if c := contacts[id]; c != nil {
				if v := cleanStringPtr(f.value(c)); v != "" && !seen[strings.ToLower(v)] {
					seen[strings.ToLower(v)] = true
					candidates = append(candidates, v)
				}
			}
		}
		result = append(result, domain.ContactMergeFieldPreview{
			Field:      f.key,
			Label:      f.label,
			FinalValue: finalValue,
			Conflict:   len(candidates) > 1,
			Candidates: candidates,
			SourceID:   sourceID,
		})
	}
	return result
}

func firstNonEmptyString(keepID uuid.UUID, keepValue *string, contacts map[uuid.UUID]*domain.Contact, mergeIDs []uuid.UUID, getter func(*domain.Contact) *string) (*string, *uuid.UUID) {
	if v := cleanStringPtr(keepValue); v != "" {
		return &v, &keepID
	}
	for _, id := range mergeIDs {
		if c := contacts[id]; c != nil {
			if v := cleanStringPtr(getter(c)); v != "" {
				return &v, &id
			}
		}
	}
	return nil, nil
}

func cleanStringPtr(v *string) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(*v)
}

func firstStringPtr(current *string, contacts map[uuid.UUID]*domain.Contact, mergeIDs []uuid.UUID, getter func(*domain.Contact) *string) *string {
	if cleanStringPtr(current) != "" {
		return current
	}
	for _, id := range mergeIDs {
		if c := contacts[id]; c != nil {
			if v := cleanStringPtr(getter(c)); v != "" {
				return &v
			}
		}
	}
	return current
}

func firstIntPtr(current *int, contacts map[uuid.UUID]*domain.Contact, mergeIDs []uuid.UUID) *int {
	if current != nil {
		return current
	}
	for _, id := range mergeIDs {
		if c := contacts[id]; c != nil && c.Age != nil {
			v := *c.Age
			return &v
		}
	}
	return current
}

func firstTimePtr(current *time.Time, contacts map[uuid.UUID]*domain.Contact, mergeIDs []uuid.UUID, getter func(*domain.Contact) *time.Time) *time.Time {
	if current != nil {
		return current
	}
	for _, id := range mergeIDs {
		if c := contacts[id]; c != nil {
			if v := getter(c); v != nil {
				t := *v
				return &t
			}
		}
	}
	return current
}

func (r *ContactRepository) mergeContactProfile(ctx context.Context, tx pgx.Tx, keep *domain.Contact, contacts map[uuid.UUID]*domain.Contact, mergeIDs []uuid.UUID) error {
	tags := append([]string{}, keep.Tags...)
	seenTags := map[string]bool{}
	for _, tag := range tags {
		seenTags[strings.ToLower(strings.TrimSpace(tag))] = true
	}
	for _, id := range mergeIDs {
		if c := contacts[id]; c != nil {
			for _, tag := range c.Tags {
				key := strings.ToLower(strings.TrimSpace(tag))
				if key != "" && !seenTags[key] {
					seenTags[key] = true
					tags = append(tags, tag)
				}
			}
			if keep.GoogleResourceName == nil && c.GoogleResourceName != nil {
				keep.GoogleResourceName = c.GoogleResourceName
				keep.GoogleSyncedAt = c.GoogleSyncedAt
				keep.GoogleSyncError = c.GoogleSyncError
			}
			keep.GoogleSync = keep.GoogleSync || c.GoogleSync
			if c.DoNotContact && (!keep.DoNotContact || keep.DoNotContactAt == nil || (c.DoNotContactAt != nil && c.DoNotContactAt.After(*keep.DoNotContactAt))) {
				keep.DoNotContact = true
				keep.DoNotContactAt = c.DoNotContactAt
				keep.DoNotContactBy = c.DoNotContactBy
				keep.DoNotContactReason = c.DoNotContactReason
			}
		}
	}
	keep.Name = firstStringPtr(keep.Name, contacts, mergeIDs, func(c *domain.Contact) *string { return c.Name })
	keep.LastName = firstStringPtr(keep.LastName, contacts, mergeIDs, func(c *domain.Contact) *string { return c.LastName })
	keep.ShortName = firstStringPtr(keep.ShortName, contacts, mergeIDs, func(c *domain.Contact) *string { return c.ShortName })
	keep.CustomName = firstStringPtr(keep.CustomName, contacts, mergeIDs, func(c *domain.Contact) *string { return c.CustomName })
	keep.PushName = firstStringPtr(keep.PushName, contacts, mergeIDs, func(c *domain.Contact) *string { return c.PushName })
	keep.AvatarURL = firstStringPtr(keep.AvatarURL, contacts, mergeIDs, func(c *domain.Contact) *string { return c.AvatarURL })
	if keep.AvatarMediaAssetID == nil {
		for _, id := range mergeIDs {
			candidate := contacts[id]
			if candidate == nil || candidate.AvatarMediaAssetID == nil {
				continue
			}
			keep.AvatarMediaAssetID = candidate.AvatarMediaAssetID
			keep.AvatarSource = candidate.AvatarSource
			keep.AvatarUpdatedAt = candidate.AvatarUpdatedAt
			keep.AvatarRevision = candidate.AvatarRevision + 1
			avatarURL := fmt.Sprintf("/api/contact-avatars/%s/content?v=%d", keep.ID, keep.AvatarRevision)
			keep.AvatarURL = &avatarURL
			break
		}
	}
	keep.Phone = firstStringPtr(keep.Phone, contacts, mergeIDs, func(c *domain.Contact) *string { return c.Phone })
	keep.Email = firstStringPtr(keep.Email, contacts, mergeIDs, func(c *domain.Contact) *string { return c.Email })
	keep.Company = firstStringPtr(keep.Company, contacts, mergeIDs, func(c *domain.Contact) *string { return c.Company })
	keep.DNI = firstStringPtr(keep.DNI, contacts, mergeIDs, func(c *domain.Contact) *string { return c.DNI })
	keep.Address = firstStringPtr(keep.Address, contacts, mergeIDs, func(c *domain.Contact) *string { return c.Address })
	keep.Distrito = firstStringPtr(keep.Distrito, contacts, mergeIDs, func(c *domain.Contact) *string { return c.Distrito })
	keep.Ocupacion = firstStringPtr(keep.Ocupacion, contacts, mergeIDs, func(c *domain.Contact) *string { return c.Ocupacion })
	keep.Notes = firstStringPtr(keep.Notes, contacts, mergeIDs, func(c *domain.Contact) *string { return c.Notes })
	keep.Source = firstStringPtr(keep.Source, contacts, mergeIDs, func(c *domain.Contact) *string { return c.Source })
	keep.Age = firstIntPtr(keep.Age, contacts, mergeIDs)
	keep.BirthDate = firstTimePtr(keep.BirthDate, contacts, mergeIDs, func(c *domain.Contact) *time.Time { return c.BirthDate })
	keep.AvatarCheckedAt = firstTimePtr(keep.AvatarCheckedAt, contacts, mergeIDs, func(c *domain.Contact) *time.Time { return c.AvatarCheckedAt })
	keep.Tags = tags

	_, err := tx.Exec(ctx, `
		UPDATE contacts SET
			name = $1, last_name = $2, short_name = $3, custom_name = $4, push_name = $5,
			avatar_url = $6, avatar_checked_at = $7, phone = $8, email = $9, company = $10,
			age = $11, dni = $12, birth_date = $13, address = $14, distrito = $15, ocupacion = $16,
			tags = $17, notes = $18, source = $19, google_sync = $20, google_resource_name = $21,
			google_synced_at = $22, google_sync_error = $23,
			do_not_contact=$24, do_not_contact_at=$25, do_not_contact_by=$26, do_not_contact_reason=$27,
			updated_at = NOW()
		WHERE id = $28 AND account_id = $29
	`, keep.Name, keep.LastName, keep.ShortName, keep.CustomName, keep.PushName, keep.AvatarURL, keep.AvatarCheckedAt,
		keep.Phone, keep.Email, keep.Company, keep.Age, keep.DNI, keep.BirthDate, keep.Address, keep.Distrito, keep.Ocupacion,
		keep.Tags, keep.Notes, keep.Source, keep.GoogleSync, keep.GoogleResourceName, keep.GoogleSyncedAt, keep.GoogleSyncError,
		keep.DoNotContact, keep.DoNotContactAt, keep.DoNotContactBy, keep.DoNotContactReason,
		keep.ID, keep.AccountID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE contacts SET avatar_media_asset_id=$3,avatar_source=$4,
		avatar_updated_at=$5,avatar_revision=$6 WHERE id=$1 AND account_id=$2
	`, keep.ID, keep.AccountID, keep.AvatarMediaAssetID, keep.AvatarSource, keep.AvatarUpdatedAt, keep.AvatarRevision)
	return err
}

func (r *ContactRepository) insertMergeAliases(ctx context.Context, tx pgx.Tx, accountID, keepID uuid.UUID, contacts map[uuid.UUID]*domain.Contact, mergeIDs []uuid.UUID) error {
	for _, id := range mergeIDs {
		c := contacts[id]
		if c == nil {
			continue
		}
		if strings.TrimSpace(c.JID) != "" {
			if err := insertContactAlias(ctx, tx, accountID, keepID, "jid", c.JID, normalizeAliasValue("jid", c.JID), id); err != nil {
				return err
			}
		}
		if c.Phone != nil && strings.TrimSpace(*c.Phone) != "" {
			if err := insertContactAlias(ctx, tx, accountID, keepID, "phone", *c.Phone, normalizeAliasValue("phone", *c.Phone), id); err != nil {
				return err
			}
		}
	}
	rows, err := tx.Query(ctx, `SELECT contact_id, phone FROM contact_phones WHERE contact_id = ANY($1)`, mergeIDs)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var sourceID uuid.UUID
		var phone string
		if err := rows.Scan(&sourceID, &phone); err != nil {
			return err
		}
		if err := insertContactAlias(ctx, tx, accountID, keepID, "phone", phone, normalizeAliasValue("phone", phone), sourceID); err != nil {
			return err
		}
	}
	return rows.Err()
}

func insertContactAlias(ctx context.Context, tx pgx.Tx, accountID, keepID uuid.UUID, aliasType, aliasValue, normalized string, sourceID uuid.UUID) error {
	if strings.TrimSpace(normalized) == "" {
		return nil
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO contact_aliases (account_id, contact_id, alias_type, alias_value, normalized_value, source_contact_id)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (account_id, alias_type, normalized_value) DO UPDATE SET
			contact_id = EXCLUDED.contact_id,
			alias_value = EXCLUDED.alias_value,
			source_contact_id = EXCLUDED.source_contact_id
	`, accountID, keepID, aliasType, aliasValue, normalized, sourceID)
	return err
}

func normalizeAliasValue(aliasType, value string) string {
	value = strings.TrimSpace(value)
	if aliasType == "jid" {
		return strings.ToLower(value)
	}
	digits := phoneFromJID(value)
	if len(digits) == 9 && strings.HasPrefix(digits, "9") {
		return "51" + digits
	}
	return digits
}

func (r *ContactRepository) mergeContactTags(ctx context.Context, tx pgx.Tx, keepID uuid.UUID, mergeIDs []uuid.UUID) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO contact_tags (contact_id, tag_id)
		SELECT DISTINCT $1::uuid, tag_id
		FROM contact_tags
		WHERE contact_id = ANY($2::uuid[])
		ON CONFLICT DO NOTHING
	`, keepID, mergeIDs); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM contact_tags WHERE contact_id = ANY($1::uuid[])`, mergeIDs)
	return err
}

func (r *ContactRepository) mergeContactPhones(ctx context.Context, tx pgx.Tx, keep *domain.Contact, mergeIDs []uuid.UUID) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO contact_phones (contact_id, phone, label)
		SELECT $1::uuid, cp.phone, cp.label
		FROM contact_phones cp
		WHERE cp.contact_id = ANY($2::uuid[])
		  AND NOT EXISTS (
			SELECT 1 FROM contact_phones existing
			WHERE existing.contact_id = $1::uuid AND regexp_replace(existing.phone, '[^0-9]', '', 'g') = regexp_replace(cp.phone, '[^0-9]', '', 'g')
		  )
	`, keep.ID, mergeIDs); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO contact_phones (contact_id, phone, label)
		SELECT $1::uuid, c.phone, 'fusionado'
		FROM contacts c
		WHERE c.id = ANY($2::uuid[])
		  AND c.phone IS NOT NULL AND c.phone <> ''
		  AND regexp_replace(c.phone, '[^0-9]', '', 'g') <> regexp_replace(COALESCE($3, ''), '[^0-9]', '', 'g')
		  AND NOT EXISTS (
			SELECT 1 FROM contact_phones existing
			WHERE existing.contact_id = $1::uuid AND regexp_replace(existing.phone, '[^0-9]', '', 'g') = regexp_replace(c.phone, '[^0-9]', '', 'g')
		  )
	`, keep.ID, mergeIDs, keep.Phone); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM contact_phones WHERE contact_id = ANY($1::uuid[])`, mergeIDs)
	return err
}

func (r *ContactRepository) mergeContactDeviceNames(ctx context.Context, tx pgx.Tx, keepID uuid.UUID, mergeIDs []uuid.UUID) error {
	if _, err := tx.Exec(ctx, `
		UPDATE contact_device_names keep
		SET name = COALESCE(keep.name, src.name),
		    push_name = COALESCE(keep.push_name, src.push_name),
		    business_name = COALESCE(keep.business_name, src.business_name),
		    synced_at = GREATEST(keep.synced_at, src.synced_at)
		FROM contact_device_names src
		WHERE keep.contact_id = $1::uuid
		  AND src.contact_id = ANY($2::uuid[])
		  AND keep.device_id = src.device_id
	`, keepID, mergeIDs); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM contact_device_names src
		WHERE src.contact_id = ANY($2::uuid[])
		  AND EXISTS (
			SELECT 1 FROM contact_device_names keep
			WHERE keep.contact_id = $1::uuid AND keep.device_id = src.device_id
		  )
	`, keepID, mergeIDs); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE contact_device_names SET contact_id = $1::uuid WHERE contact_id = ANY($2::uuid[])`, keepID, mergeIDs)
	return err
}

func (r *ContactRepository) mergeCustomFieldValues(ctx context.Context, tx pgx.Tx, keepID uuid.UUID, mergeIDs []uuid.UUID) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO custom_field_values (field_id, contact_id, value_text, value_number, value_date, value_bool, value_json, created_at, updated_at)
		SELECT src.field_id, $1::uuid, src.value_text, src.value_number, src.value_date, src.value_bool, src.value_json, src.created_at, NOW()
		FROM custom_field_values src
		WHERE src.contact_id = ANY($2::uuid[])
		  AND NOT EXISTS (
			SELECT 1 FROM custom_field_values keep
			WHERE keep.field_id = src.field_id AND keep.contact_id = $1::uuid
		  )
	`, keepID, mergeIDs); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM custom_field_values WHERE contact_id = ANY($1::uuid[])`, mergeIDs)
	return err
}

func (r *ContactRepository) mergeEventParticipants(ctx context.Context, tx pgx.Tx, accountID, keepID uuid.UUID, mergeIDs []uuid.UUID) error {
	pairs := `
		WITH pairs AS (
			SELECT src.id AS src_id, dst.id AS dst_id
			FROM event_participants src
			JOIN events e ON e.id = src.event_id AND e.account_id = $1
			JOIN event_participants dst ON dst.event_id = src.event_id AND dst.contact_id = $2::uuid
			WHERE src.contact_id = ANY($3::uuid[])
		)
	`
	if _, err := tx.Exec(ctx, pairs+`
		UPDATE interactions i
		SET participant_id = pairs.dst_id, contact_id = COALESCE(i.contact_id,$2::uuid)
		FROM pairs
		WHERE i.account_id = $1 AND i.participant_id = pairs.src_id
	`, accountID, keepID, mergeIDs); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, pairs+`
		INSERT INTO participant_tags (participant_id, tag_id)
		SELECT DISTINCT pairs.dst_id, pt.tag_id
		FROM participant_tags pt
		JOIN pairs ON pairs.src_id = pt.participant_id
		ON CONFLICT DO NOTHING
	`, accountID, keepID, mergeIDs); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, pairs+`
		INSERT INTO event_logbook_entries (logbook_id, participant_id, stage_id, stage_name, stage_color, notes, created_at)
		SELECT ele.logbook_id, pairs.dst_id, ele.stage_id, ele.stage_name, ele.stage_color, ele.notes, ele.created_at
		FROM event_logbook_entries ele
		JOIN pairs ON pairs.src_id = ele.participant_id
		WHERE NOT EXISTS (
			SELECT 1 FROM event_logbook_entries existing
			WHERE existing.logbook_id = ele.logbook_id AND existing.participant_id = pairs.dst_id
		)
	`, accountID, keepID, mergeIDs); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, pairs+`DELETE FROM participant_tags pt USING pairs WHERE pt.participant_id = pairs.src_id`, accountID, keepID, mergeIDs); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, pairs+`DELETE FROM event_logbook_entries ele USING pairs WHERE ele.participant_id = pairs.src_id`, accountID, keepID, mergeIDs); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, pairs+`
		UPDATE event_participants dst
		SET lead_id = COALESCE(dst.lead_id, src.lead_id),
		    stage_id = COALESCE(dst.stage_id, src.stage_id),
		    notes = COALESCE(NULLIF(dst.notes, ''), src.notes),
		    updated_at = NOW()
		FROM event_participants src
		JOIN pairs ON pairs.src_id = src.id
		WHERE dst.id = pairs.dst_id
	`, accountID, keepID, mergeIDs); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, pairs+`DELETE FROM event_participants src USING pairs WHERE src.id = pairs.src_id`, accountID, keepID, mergeIDs); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		UPDATE event_participants ep
		SET contact_id = $2::uuid, updated_at = NOW()
		FROM events e
		WHERE ep.event_id = e.id AND e.account_id = $1 AND ep.contact_id = ANY($3::uuid[])
	`, accountID, keepID, mergeIDs)
	return err
}

// mergeSurveyProgramParticipantReferences preserves the immutable survey
// audience and every submitted answer while duplicate contacts are collapsed.
// The destination enrollment owns at most one active recipient per survey;
// additional duplicate responses remain historical rows linked to the same
// enrollment, with recipient_id cleared only when the unique recipient slot is
// already in use. Old recipient rows become token aliases to that survivor, so
// invitation URLs remain valid. Upload inventory is moved to the survivor
// before an alias releases its participant identity.
func (r *ContactRepository) mergeSurveyProgramParticipantReferences(ctx context.Context, tx pgx.Tx, accountID, keepID uuid.UUID, mergeIDs []uuid.UUID) error {
	lockRows, err := tx.Query(ctx, `
		SELECT p.id,pp.id
		FROM program_participants pp
		JOIN programs p ON p.id=pp.program_id AND p.account_id=$1
		WHERE pp.contact_id=$2 OR pp.contact_id=ANY($3::uuid[])
		ORDER BY p.id,pp.id
		FOR UPDATE OF p,pp
	`, accountID, keepID, mergeIDs)
	if err != nil {
		return err
	}
	for lockRows.Next() {
		var programID, participantID uuid.UUID
		if err := lockRows.Scan(&programID, &participantID); err != nil {
			lockRows.Close()
			return err
		}
	}
	if err := lockRows.Err(); err != nil {
		lockRows.Close()
		return err
	}
	lockRows.Close()

	if _, err := tx.Exec(ctx, `
		CREATE TEMP TABLE contact_merge_survey_recipient_map ON COMMIT DROP AS
		WITH ranked_participants AS (
			SELECT participant.id,participant.program_id,
				ROW_NUMBER() OVER (
					PARTITION BY participant.program_id
					ORDER BY (participant.contact_id=$2) DESC,participant.id
				) AS participant_rank
			FROM program_participants participant
			JOIN programs program ON program.id=participant.program_id AND program.account_id=$1
			WHERE participant.contact_id=$2 OR participant.contact_id=ANY($3::uuid[])
		), pairs AS (
			SELECT source.id AS source_participant_id,
				destination.id AS destination_participant_id,source.program_id
			FROM ranked_participants source
			JOIN ranked_participants destination
			  ON destination.program_id=source.program_id AND destination.participant_rank=1
			WHERE source.participant_rank>1
		), source_recipients AS (
			SELECT recipient.id AS source_recipient_id,recipient.survey_id,
				pairs.program_id,pairs.source_participant_id,pairs.destination_participant_id
			FROM pairs
			JOIN survey_instance_recipients recipient
			  ON recipient.account_id=$1
			 AND recipient.program_id=pairs.program_id
			 AND recipient.program_participant_id=pairs.source_participant_id
		), survivors AS (
			SELECT source.survey_id,source.program_id,source.destination_participant_id,
				COALESCE(
					(
						SELECT destination.id
						FROM survey_instance_recipients destination
						WHERE destination.account_id=$1
						  AND destination.survey_id=source.survey_id
						  AND destination.program_id=source.program_id
						  AND destination.program_participant_id=source.destination_participant_id
						ORDER BY destination.id LIMIT 1
					),
					(ARRAY_AGG(source.source_recipient_id ORDER BY source.source_recipient_id))[1]
				) AS survivor_recipient_id
			FROM source_recipients source
			GROUP BY source.survey_id,source.program_id,source.destination_participant_id
		)
		SELECT source.source_recipient_id,survivor.survivor_recipient_id,
			source.survey_id,source.program_id,source.source_participant_id,
			source.destination_participant_id
		FROM source_recipients source
		JOIN survivors survivor
		  ON survivor.survey_id=source.survey_id
		 AND survivor.program_id=source.program_id
		 AND survivor.destination_participant_id=source.destination_participant_id
	`, accountID, keepID, mergeIDs); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `CREATE UNIQUE INDEX ON contact_merge_survey_recipient_map(source_recipient_id)`); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, `
		WITH rollup AS (
			SELECT mapping.survivor_recipient_id,
				BOOL_OR(source.status='completed') AS has_completed,
				BOOL_OR(source.status='opened') AS has_opened,
				MIN(source.invited_at) AS invited_at,
				MIN(source.opened_at) AS opened_at,
				MIN(source.completed_at) AS completed_at
			FROM contact_merge_survey_recipient_map mapping
			JOIN survey_instance_recipients source
			  ON source.account_id=$1 AND source.id=mapping.source_recipient_id
			GROUP BY mapping.survivor_recipient_id
		)
		UPDATE survey_instance_recipients destination SET
			status=CASE
				WHEN destination.status='completed' OR rollup.has_completed THEN 'completed'
				WHEN destination.status='opened' OR rollup.has_opened THEN 'opened'
				ELSE 'pending'
			END,
			invited_at=CASE WHEN destination.invited_at IS NULL THEN rollup.invited_at
				WHEN rollup.invited_at IS NULL THEN destination.invited_at
				ELSE LEAST(destination.invited_at,rollup.invited_at) END,
			opened_at=CASE WHEN destination.opened_at IS NULL THEN rollup.opened_at
				WHEN rollup.opened_at IS NULL THEN destination.opened_at
				ELSE LEAST(destination.opened_at,rollup.opened_at) END,
			completed_at=CASE WHEN destination.completed_at IS NULL THEN rollup.completed_at
				WHEN rollup.completed_at IS NULL THEN destination.completed_at
				ELSE LEAST(destination.completed_at,rollup.completed_at) END,
			updated_at=NOW()
		FROM rollup
		WHERE destination.account_id=$1 AND destination.id=rollup.survivor_recipient_id
	`, accountID); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE survey_file_uploads upload SET recipient_id=mapping.survivor_recipient_id,updated_at=NOW()
		FROM contact_merge_survey_recipient_map mapping
		WHERE upload.account_id=$1 AND upload.survey_id=mapping.survey_id
		  AND upload.recipient_id=mapping.source_recipient_id
		  AND mapping.source_recipient_id<>mapping.survivor_recipient_id
	`, accountID); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, `
		WITH candidates AS (
			SELECT DISTINCT response.id,response.recipient_id,mapping.survivor_recipient_id,
				mapping.destination_participant_id,mapping.program_id
			FROM survey_responses response
			JOIN contact_merge_survey_recipient_map mapping
			  ON response.recipient_id=mapping.source_recipient_id
			  OR response.recipient_id=mapping.survivor_recipient_id
			WHERE response.account_id=$1 AND response.survey_id=mapping.survey_id
		), ranked AS (
			SELECT candidates.*,
				ROW_NUMBER() OVER (
					PARTITION BY survivor_recipient_id
					ORDER BY (recipient_id=survivor_recipient_id) DESC,id
				) AS recipient_rank
			FROM candidates
		)
		UPDATE survey_responses response SET
			recipient_id=CASE WHEN ranked.recipient_rank=1 THEN ranked.survivor_recipient_id ELSE NULL END,
			contact_id=$2,program_id=ranked.program_id,
			program_participant_id=ranked.destination_participant_id
		FROM ranked
		WHERE response.account_id=$1 AND response.id=ranked.id
	`, accountID, keepID); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE survey_instance_recipients recipient SET
			program_id=NULL,program_participant_id=NULL,contact_id=NULL,
			merged_into_recipient_id=mapping.survivor_recipient_id,
			updated_at=NOW()
		FROM contact_merge_survey_recipient_map mapping
		WHERE recipient.account_id=$1 AND recipient.id=mapping.source_recipient_id
		  AND mapping.source_recipient_id<>mapping.survivor_recipient_id
	`, accountID); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE survey_instance_recipients recipient SET
			program_participant_id=mapping.destination_participant_id,
			contact_id=$2,updated_at=NOW()
		FROM (
			SELECT DISTINCT survivor_recipient_id,destination_participant_id
			FROM contact_merge_survey_recipient_map
		) mapping
		WHERE recipient.account_id=$1 AND recipient.id=mapping.survivor_recipient_id
		  AND recipient.program_participant_id<>mapping.destination_participant_id
	`, accountID, keepID); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, `
		WITH ranked_participants AS (
			SELECT participant.id,participant.program_id,
				ROW_NUMBER() OVER (
					PARTITION BY participant.program_id
					ORDER BY (participant.contact_id=$2) DESC,participant.id
				) AS participant_rank
			FROM program_participants participant
			JOIN programs program ON program.id=participant.program_id AND program.account_id=$1
			WHERE participant.contact_id=$2 OR participant.contact_id=ANY($3::uuid[])
		), pairs AS (
			SELECT source.id AS source_participant_id,
				destination.id AS destination_participant_id,source.program_id
			FROM ranked_participants source
			JOIN ranked_participants destination
			  ON destination.program_id=source.program_id AND destination.participant_rank=1
			WHERE source.participant_rank>1
		)
		UPDATE survey_responses response SET contact_id=$2,
			program_participant_id=pairs.destination_participant_id
		FROM pairs
		WHERE response.account_id=$1 AND response.program_id=pairs.program_id
		  AND response.program_participant_id=pairs.source_participant_id
	`, accountID, keepID, mergeIDs); err != nil {
		return err
	}

	// Responses without a live recipient still retain canonical identity after
	// the source Contact is deleted.
	_, err = tx.Exec(ctx, `
		UPDATE survey_responses SET contact_id=$2
		WHERE account_id=$1 AND contact_id=ANY($3::uuid[])
	`, accountID, keepID, mergeIDs)
	return err
}

func (r *ContactRepository) mergeProgramParticipants(ctx context.Context, tx pgx.Tx, accountID, keepID uuid.UUID, mergeIDs []uuid.UUID) error {
	pairs := `
		WITH ranked_participants AS (
			SELECT participant.id,participant.program_id,
				ROW_NUMBER() OVER (
					PARTITION BY participant.program_id
					ORDER BY (participant.contact_id=$2::uuid) DESC,participant.id
				) AS participant_rank
			FROM program_participants participant
			JOIN programs program ON program.id=participant.program_id AND program.account_id=$1
			WHERE participant.contact_id=$2::uuid OR participant.contact_id=ANY($3::uuid[])
		), pairs AS (
			SELECT source.id AS src_id,destination.id AS dst_id
			FROM ranked_participants source
			JOIN ranked_participants destination
			  ON destination.program_id=source.program_id AND destination.participant_rank=1
			WHERE source.participant_rank>1
		)
		`
	if err := r.mergeSurveyProgramParticipantReferences(ctx, tx, accountID, keepID, mergeIDs); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, pairs+`
		UPDATE program_participant_notes pn
		SET participant_id = pairs.dst_id, contact_id = $2::uuid, updated_at = NOW()
		FROM pairs
		WHERE pn.account_id = $1 AND pn.participant_id = pairs.src_id
	`, accountID, keepID, mergeIDs); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, pairs+`
		UPDATE interactions i
		SET program_participant_id=pairs.dst_id, contact_id=$2::uuid
		FROM pairs
		WHERE i.account_id=$1 AND i.program_participant_id=pairs.src_id
		  AND (i.contact_id IS NULL OR i.contact_id=$2::uuid OR i.contact_id=ANY($3::uuid[]))
	`, accountID, keepID, mergeIDs); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, pairs+`
		UPDATE program_attendance dst
		SET notes = COALESCE(NULLIF(dst.notes, ''), src.notes),
		    instructor_notes = COALESCE(NULLIF(dst.instructor_notes, ''), src.instructor_notes),
		    instructor_status = COALESCE(NULLIF(dst.instructor_status, ''), src.instructor_status),
		    updated_at = NOW()
		FROM program_attendance src
		JOIN pairs ON pairs.src_id = src.participant_id
		WHERE dst.participant_id = pairs.dst_id AND dst.session_id = src.session_id
	`, accountID, keepID, mergeIDs); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, pairs+`
		DELETE FROM program_attendance src
		USING pairs
		WHERE src.participant_id = pairs.src_id
		  AND EXISTS (
			SELECT 1 FROM program_attendance dst
			WHERE dst.participant_id = pairs.dst_id AND dst.session_id = src.session_id
		  )
	`, accountID, keepID, mergeIDs); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, pairs+`
		UPDATE program_attendance pa
		SET participant_id = pairs.dst_id, updated_at = NOW()
		FROM pairs
		WHERE pa.participant_id = pairs.src_id
	`, accountID, keepID, mergeIDs); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, pairs+`
		UPDATE program_participants dst
		SET lead_id = COALESCE(dst.lead_id, src.lead_id),
		    stage_id = COALESCE(dst.stage_id, src.stage_id),
		    auto_tag_sync = COALESCE(dst.auto_tag_sync, FALSE) OR COALESCE(src.auto_tag_sync, FALSE)
		FROM program_participants src
		JOIN pairs ON pairs.src_id = src.id
		WHERE dst.id = pairs.dst_id
	`, accountID, keepID, mergeIDs); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, pairs+`DELETE FROM program_participants src USING pairs WHERE src.id = pairs.src_id`, accountID, keepID, mergeIDs); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE program_participant_notes
		SET contact_id = $2::uuid, updated_at = NOW()
		WHERE account_id = $1 AND contact_id = ANY($3::uuid[])
	`, accountID, keepID, mergeIDs); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		UPDATE program_participants pp
		SET contact_id = $2::uuid
		FROM programs p
		WHERE pp.program_id = p.id AND p.account_id = $1 AND pp.contact_id = ANY($3::uuid[])
	`, accountID, keepID, mergeIDs)
	return err
}

func (r *ContactRepository) relinkContactReferences(ctx context.Context, tx pgx.Tx, accountID, keepID uuid.UUID, mergeIDs []uuid.UUID) error {
	statements := []string{
		`UPDATE leads SET contact_id = $2::uuid, updated_at = NOW() WHERE account_id = $1 AND contact_id = ANY($3::uuid[])`,
		`UPDATE chats SET contact_id = $2::uuid, updated_at = NOW() WHERE account_id = $1 AND contact_id = ANY($3::uuid[])`,
		`UPDATE tasks SET contact_id = $2::uuid, updated_at = NOW() WHERE account_id = $1 AND contact_id = ANY($3::uuid[])`,
		`UPDATE interactions SET contact_id = $2::uuid WHERE account_id = $1 AND contact_id = ANY($3::uuid[])`,
		`UPDATE dynamic_link_registrations dlr SET contact_id = $2::uuid FROM dynamic_links dl JOIN dynamics d ON d.id = dl.dynamic_id WHERE dl.id = dlr.link_id AND d.account_id = $1 AND dlr.contact_id = ANY($3::uuid[])`,
		`UPDATE bot_sessions SET contact_id = $2::uuid, updated_at = NOW() WHERE account_id = $1 AND contact_id = ANY($3::uuid[])`,
		`UPDATE campaign_recipients cr SET contact_id = $2::uuid FROM campaigns ca WHERE ca.id = cr.campaign_id AND ca.account_id = $1 AND cr.contact_id = ANY($3::uuid[])`,
		`UPDATE survey_instance_recipients SET contact_id=$2::uuid,updated_at=NOW() WHERE account_id=$1 AND contact_id=ANY($3::uuid[])`,
		`UPDATE survey_responses SET contact_id=$2::uuid WHERE account_id=$1 AND contact_id=ANY($3::uuid[])`,
	}
	for _, stmt := range statements {
		if _, err := tx.Exec(ctx, stmt, accountID, keepID, mergeIDs); err != nil {
			return err
		}
	}
	return nil
}

func (r *ContactRepository) googleMergeWarnings(keep *domain.Contact, contacts map[uuid.UUID]*domain.Contact, mergeIDs []uuid.UUID) []string {
	warnings := []string{}
	for _, id := range mergeIDs {
		c := contacts[id]
		if c == nil {
			continue
		}
		if c.GoogleResourceName != nil && keep.GoogleResourceName != nil && *c.GoogleResourceName != *keep.GoogleResourceName {
			warnings = append(warnings, "Uno o mas contactos fusionados tenian registros distintos en Google Contacts; se conserva el registro del contacto elegido.")
			break
		}
	}
	return warnings
}

// ContactDeviceNameRepository handles per-device contact names
type ContactDeviceNameRepository struct {
	db *pgxpool.Pool
}

func (r *ContactDeviceNameRepository) Upsert(ctx context.Context, cdn *domain.ContactDeviceName) error {
	return r.db.QueryRow(ctx, `
		INSERT INTO contact_device_names (contact_id, device_id, name, push_name, business_name)
		SELECT c.id,d.id,$3::varchar,$4::varchar,$5::varchar
		FROM contacts c JOIN devices d ON d.id=$2 AND d.account_id=c.account_id AND d.delete_operation_id IS NULL
		WHERE c.id=$1 FOR KEY SHARE OF d
		ON CONFLICT (contact_id, device_id) DO UPDATE SET
			name = COALESCE(EXCLUDED.name, contact_device_names.name),
			push_name = COALESCE(EXCLUDED.push_name, contact_device_names.push_name),
			business_name = COALESCE(EXCLUDED.business_name, contact_device_names.business_name),
			synced_at = NOW()
		RETURNING id, synced_at
	`, cdn.ContactID, cdn.DeviceID, cdn.Name, cdn.PushName, cdn.BusinessName).Scan(&cdn.ID, &cdn.SyncedAt)
}

func (r *ContactDeviceNameRepository) GetByContactID(ctx context.Context, contactID uuid.UUID) ([]domain.ContactDeviceName, error) {
	rows, err := r.db.Query(ctx, `
		SELECT cdn.id, cdn.contact_id, cdn.device_id, cdn.name, cdn.push_name, cdn.business_name, cdn.synced_at,
		       d.name as device_name
		FROM contact_device_names cdn
		JOIN devices d ON d.id = cdn.device_id AND d.delete_operation_id IS NULL
		WHERE cdn.contact_id = $1
		ORDER BY cdn.synced_at DESC
	`, contactID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var names []domain.ContactDeviceName
	for rows.Next() {
		cdn := domain.ContactDeviceName{}
		if err := rows.Scan(
			&cdn.ID, &cdn.ContactID, &cdn.DeviceID, &cdn.Name, &cdn.PushName,
			&cdn.BusinessName, &cdn.SyncedAt, &cdn.DeviceName,
		); err != nil {
			return nil, err
		}
		names = append(names, cdn)
	}
	return names, nil
}

// LeadRepository handles lead data access
type LeadRepository struct {
	db *pgxpool.Pool
}

func (r *LeadRepository) Create(ctx context.Context, lead *domain.Lead) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = requireLeadPolicyTx(ctx, tx, lead.AccountID); err != nil {
		return err
	}
	if err = r.createLeadWith(ctx, tx, lead); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *LeadRepository) createLeadWith(ctx context.Context, q leadPolicyQueryer, lead *domain.Lead) error {
	if lead.ContactID == nil {
		return fmt.Errorf("lead contact_id is required")
	}
	var contactExists bool
	if err := q.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM contacts WHERE id = $1 AND account_id = $2 AND is_group=FALSE
		)
	`, *lead.ContactID, lead.AccountID).Scan(&contactExists); err != nil {
		return err
	}
	if !contactExists {
		return fmt.Errorf("lead contact_id does not belong to account")
	}
	lead.Title = strings.TrimSpace(lead.Title)
	if lead.Title == "" {
		lead.Title = "Oportunidad"
	}
	status := domain.LeadStatusOpen
	lead.Status = &status
	lead.ClosedAt = nil
	lead.ClosedBy = nil
	lead.CloseReason = ""
	if lead.StageID != nil {
		var pipelineID uuid.UUID
		var stageType string
		if err := q.QueryRow(ctx, `
			SELECT ps.pipeline_id, ps.stage_type FROM pipeline_stages ps JOIN pipelines p ON p.id=ps.pipeline_id
			WHERE ps.id=$1 AND p.account_id=$2
		`, *lead.StageID, lead.AccountID).Scan(&pipelineID, &stageType); err != nil {
			return fmt.Errorf("lead stage does not belong to account")
		}
		lead.PipelineID = &pipelineID
		switch stageType {
		case domain.PipelineStageTypeWon:
			status = domain.LeadStatusWon
			now := time.Now()
			lead.ClosedAt = &now
		case domain.PipelineStageTypeLost:
			status = domain.LeadStatusLost
			now := time.Now()
			lead.ClosedAt = &now
			if strings.TrimSpace(lead.CloseReason) == "" {
				lead.CloseReason = "Oportunidad importada como perdida"
			}
		}
		lead.Status = &status
	} else if lead.PipelineID != nil {
		var valid bool
		if err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pipelines WHERE id=$1 AND account_id=$2)`, *lead.PipelineID, lead.AccountID).Scan(&valid); err != nil {
			return err
		}
		if !valid {
			return fmt.Errorf("lead pipeline does not belong to account")
		}
	}
	if lead.AssignedTo != nil {
		var valid bool
		if err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM user_accounts WHERE account_id=$1 AND user_id=$2)`, lead.AccountID, *lead.AssignedTo).Scan(&valid); err != nil {
			return err
		}
		if !valid {
			return fmt.Errorf("lead assignee does not belong to account")
		}
	}
	return q.QueryRow(ctx, `
		INSERT INTO leads (account_id, contact_id, title, jid, name, phone, email, notes, dni, birth_date, status, source, pipeline_id, stage_id, tags, custom_fields, assigned_to, kommo_id, kommo_synced_tags, closed_at, closed_by, close_reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18,
		        CASE WHEN $18::bigint IS NOT NULL THEN COALESCE($15::text[], '{}'::text[]) ELSE '{}'::text[] END,
		        $19, $20, $21)
		RETURNING id, created_at, updated_at
	`, lead.AccountID, lead.ContactID, lead.Title, lead.JID, nil, nil, nil, lead.Notes, nil, nil, lead.Status, lead.Source, lead.PipelineID, lead.StageID, lead.Tags, lead.CustomFields, lead.AssignedTo,
		lead.KommoID, lead.ClosedAt, lead.ClosedBy, lead.CloseReason,
	).Scan(&lead.ID, &lead.CreatedAt, &lead.UpdatedAt)
}

func (r *LeadRepository) GetByAccountID(ctx context.Context, accountID uuid.UUID) ([]*domain.Lead, error) {
	rows, err := r.db.Query(ctx, `
		SELECT l.id, l.account_id, l.contact_id, l.jid,
		       CASE WHEN l.contact_id IS NULL THEN COALESCE(l.name,'') ELSE COALESCE(c.custom_name,c.name,c.push_name,c.phone,c.jid,'') END,
		       CASE WHEN l.contact_id IS NULL THEN l.last_name ELSE c.last_name END,
		       CASE WHEN l.contact_id IS NULL THEN l.short_name ELSE c.short_name END,
		       CASE WHEN l.contact_id IS NULL THEN l.phone ELSE c.phone END,
		       CASE WHEN l.contact_id IS NULL THEN l.email ELSE c.email END,
		       CASE WHEN l.contact_id IS NULL THEN l.company ELSE c.company END,
		       CASE WHEN l.contact_id IS NULL THEN l.age ELSE c.age END,
		       CASE WHEN l.contact_id IS NULL THEN l.dni ELSE c.dni END,
		       CASE WHEN l.contact_id IS NULL THEN l.birth_date ELSE c.birth_date END,
		       CASE WHEN l.contact_id IS NULL THEN l.address ELSE c.address END,
		       CASE WHEN l.contact_id IS NULL THEN NULLIF(l.distrito,'') ELSE NULLIF(c.distrito,'') END,
		       CASE WHEN l.contact_id IS NULL THEN NULLIF(l.ocupacion,'') ELSE NULLIF(c.ocupacion,'') END,
		       l.status, l.source, l.notes,
		       l.tags, l.custom_fields, l.assigned_to, l.pipeline_id, l.stage_id, l.created_at, l.updated_at,
		       ps.name, ps.color, ps.position, l.kommo_id,
		       l.is_archived,l.archived_at,
		       CASE WHEN l.contact_id IS NULL THEN COALESCE(l.is_blocked,FALSE) ELSE COALESCE(c.do_not_contact,FALSE) END,
		       CASE WHEN l.contact_id IS NULL THEN l.blocked_at ELSE c.do_not_contact_at END,
		       CASE WHEN l.contact_id IS NULL THEN l.block_reason ELSE c.do_not_contact_reason END,l.kommo_deleted_at,
		       l.title, l.closed_at, l.closed_by, l.close_reason, l.deleted_at, l.deleted_by, l.delete_reason
		FROM leads l
		LEFT JOIN contacts c ON c.id=l.contact_id AND c.account_id=l.account_id
		LEFT JOIN pipeline_stages ps ON ps.id = l.stage_id
		WHERE l.account_id = $1 AND l.deleted_at IS NULL ORDER BY l.created_at DESC
	`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var leads []*domain.Lead
	for rows.Next() {
		lead := &domain.Lead{}
		if err := rows.Scan(
			&lead.ID, &lead.AccountID, &lead.ContactID, &lead.JID, &lead.Name, &lead.LastName, &lead.ShortName, &lead.Phone,
			&lead.Email, &lead.Company, &lead.Age, &lead.DNI, &lead.BirthDate, &lead.Address, &lead.Distrito, &lead.Ocupacion, &lead.Status, &lead.Source, &lead.Notes, &lead.Tags,
			&lead.CustomFields, &lead.AssignedTo, &lead.PipelineID, &lead.StageID, &lead.CreatedAt, &lead.UpdatedAt,
			&lead.StageName, &lead.StageColor, &lead.StagePosition, &lead.KommoID,
			&lead.IsArchived, &lead.ArchivedAt, &lead.IsBlocked, &lead.BlockedAt, &lead.BlockReason, &lead.KommoDeletedAt,
			&lead.Title, &lead.ClosedAt, &lead.ClosedBy, &lead.CloseReason, &lead.DeletedAt, &lead.DeletedBy, &lead.DeleteReason,
		); err != nil {
			return nil, err
		}
		leads = append(leads, lead)
	}
	return leads, nil
}

func (r *LeadRepository) GetByJID(ctx context.Context, accountID uuid.UUID, jid string) (*domain.Lead, error) {
	lead := &domain.Lead{}
	err := r.db.QueryRow(ctx, `
		SELECT l.id, l.account_id, l.contact_id, l.jid,
		       CASE WHEN l.contact_id IS NULL THEN COALESCE(l.name,'') ELSE COALESCE(c.custom_name,c.name,c.push_name,c.phone,c.jid,'') END,
		       CASE WHEN l.contact_id IS NULL THEN l.last_name ELSE c.last_name END,
		       CASE WHEN l.contact_id IS NULL THEN l.short_name ELSE c.short_name END,
		       CASE WHEN l.contact_id IS NULL THEN l.phone ELSE c.phone END,
		       CASE WHEN l.contact_id IS NULL THEN l.email ELSE c.email END,
		       CASE WHEN l.contact_id IS NULL THEN l.company ELSE c.company END,
		       CASE WHEN l.contact_id IS NULL THEN l.age ELSE c.age END,
		       CASE WHEN l.contact_id IS NULL THEN l.dni ELSE c.dni END,
		       CASE WHEN l.contact_id IS NULL THEN l.birth_date ELSE c.birth_date END,
		       CASE WHEN l.contact_id IS NULL THEN l.address ELSE c.address END,
		       CASE WHEN l.contact_id IS NULL THEN NULLIF(l.distrito,'') ELSE NULLIF(c.distrito,'') END,
		       CASE WHEN l.contact_id IS NULL THEN NULLIF(l.ocupacion,'') ELSE NULLIF(c.ocupacion,'') END,
		       l.status, l.source, l.notes,
		       l.tags, l.custom_fields, l.assigned_to, l.pipeline_id, l.stage_id, l.created_at, l.updated_at,
		       ps.name, ps.color, ps.position, l.kommo_id,
		       l.is_archived,l.archived_at,
		       CASE WHEN l.contact_id IS NULL THEN COALESCE(l.is_blocked,FALSE) ELSE COALESCE(c.do_not_contact,FALSE) END,
		       CASE WHEN l.contact_id IS NULL THEN l.blocked_at ELSE c.do_not_contact_at END,
		       CASE WHEN l.contact_id IS NULL THEN l.block_reason ELSE c.do_not_contact_reason END,l.kommo_deleted_at,
		       l.title, l.closed_at, l.closed_by, l.close_reason, l.deleted_at, l.deleted_by, l.delete_reason
		FROM leads l
		LEFT JOIN contacts c ON c.id=l.contact_id AND c.account_id=l.account_id
		LEFT JOIN pipeline_stages ps ON ps.id = l.stage_id
		WHERE l.account_id = $1 AND l.jid = $2
		ORDER BY (l.deleted_at IS NULL) DESC, (l.status = 'open') DESC, l.updated_at DESC, l.id LIMIT 1
	`, accountID, jid).Scan(
		&lead.ID, &lead.AccountID, &lead.ContactID, &lead.JID, &lead.Name, &lead.LastName, &lead.ShortName, &lead.Phone,
		&lead.Email, &lead.Company, &lead.Age, &lead.DNI, &lead.BirthDate, &lead.Address, &lead.Distrito, &lead.Ocupacion, &lead.Status, &lead.Source, &lead.Notes, &lead.Tags,
		&lead.CustomFields, &lead.AssignedTo, &lead.PipelineID, &lead.StageID, &lead.CreatedAt, &lead.UpdatedAt,
		&lead.StageName, &lead.StageColor, &lead.StagePosition, &lead.KommoID,
		&lead.IsArchived, &lead.ArchivedAt, &lead.IsBlocked, &lead.BlockedAt, &lead.BlockReason, &lead.KommoDeletedAt,
		&lead.Title, &lead.ClosedAt, &lead.ClosedBy, &lead.CloseReason, &lead.DeletedAt, &lead.DeletedBy, &lead.DeleteReason,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return lead, err
}

func (r *LeadRepository) UpdateStatus(ctx context.Context, id uuid.UUID, status string) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var accountID uuid.UUID
	if err = tx.QueryRow(ctx, `SELECT account_id FROM leads WHERE id=$1`, id).Scan(&accountID); err != nil {
		return err
	}
	if err = requireLeadPolicyTx(ctx, tx, accountID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE leads SET status = $1, updated_at = NOW() WHERE id = $2 AND account_id=$3`, status, id, accountID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *LeadRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Lead, error) {
	lead := &domain.Lead{}
	err := r.db.QueryRow(ctx, `
		SELECT l.id, l.account_id, l.contact_id, l.jid,
		       CASE WHEN l.contact_id IS NULL THEN COALESCE(l.name,'') ELSE COALESCE(c.custom_name,c.name,c.push_name,c.phone,c.jid,'') END,
		       CASE WHEN l.contact_id IS NULL THEN l.last_name ELSE c.last_name END,
		       CASE WHEN l.contact_id IS NULL THEN l.short_name ELSE c.short_name END,
		       CASE WHEN l.contact_id IS NULL THEN l.phone ELSE c.phone END,
		       CASE WHEN l.contact_id IS NULL THEN l.email ELSE c.email END,
		       CASE WHEN l.contact_id IS NULL THEN l.company ELSE c.company END,
		       CASE WHEN l.contact_id IS NULL THEN l.age ELSE c.age END,
		       CASE WHEN l.contact_id IS NULL THEN l.dni ELSE c.dni END,
		       CASE WHEN l.contact_id IS NULL THEN l.birth_date ELSE c.birth_date END,
		       CASE WHEN l.contact_id IS NULL THEN l.address ELSE c.address END,
		       CASE WHEN l.contact_id IS NULL THEN NULLIF(l.distrito,'') ELSE NULLIF(c.distrito,'') END,
		       CASE WHEN l.contact_id IS NULL THEN NULLIF(l.ocupacion,'') ELSE NULLIF(c.ocupacion,'') END,
		       l.status, l.source, l.notes,
		       l.tags, l.custom_fields, l.assigned_to, l.pipeline_id, l.stage_id, l.created_at, l.updated_at,
		       ps.name, ps.color, ps.position, l.kommo_id,
		       l.is_archived,l.archived_at,
		       CASE WHEN l.contact_id IS NULL THEN COALESCE(l.is_blocked,FALSE) ELSE COALESCE(c.do_not_contact,FALSE) END,
		       CASE WHEN l.contact_id IS NULL THEN l.blocked_at ELSE c.do_not_contact_at END,
		       CASE WHEN l.contact_id IS NULL THEN l.block_reason ELSE c.do_not_contact_reason END,l.kommo_deleted_at,
		       l.title, l.closed_at, l.closed_by, l.close_reason, l.deleted_at, l.deleted_by, l.delete_reason
		FROM leads l
		LEFT JOIN contacts c ON c.id=l.contact_id AND c.account_id=l.account_id
		LEFT JOIN pipeline_stages ps ON ps.id = l.stage_id
		WHERE l.id = $1
	`, id).Scan(
		&lead.ID, &lead.AccountID, &lead.ContactID, &lead.JID, &lead.Name, &lead.LastName, &lead.ShortName, &lead.Phone,
		&lead.Email, &lead.Company, &lead.Age, &lead.DNI, &lead.BirthDate, &lead.Address, &lead.Distrito, &lead.Ocupacion, &lead.Status, &lead.Source, &lead.Notes, &lead.Tags,
		&lead.CustomFields, &lead.AssignedTo, &lead.PipelineID, &lead.StageID, &lead.CreatedAt, &lead.UpdatedAt,
		&lead.StageName, &lead.StageColor, &lead.StagePosition, &lead.KommoID,
		&lead.IsArchived, &lead.ArchivedAt, &lead.IsBlocked, &lead.BlockedAt, &lead.BlockReason, &lead.KommoDeletedAt,
		&lead.Title, &lead.ClosedAt, &lead.ClosedBy, &lead.CloseReason, &lead.DeletedAt, &lead.DeletedBy, &lead.DeleteReason,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return lead, err
}

func (r *LeadRepository) Update(ctx context.Context, lead *domain.Lead) error {
	lead.Title = strings.TrimSpace(lead.Title)
	if lead.Title == "" {
		lead.Title = "Oportunidad"
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = requireLeadPolicyTx(ctx, tx, lead.AccountID); err != nil {
		return err
	}
	var contactID *uuid.UUID
	if err := tx.QueryRow(ctx, `
		SELECT contact_id FROM leads WHERE id=$1 AND account_id=$2 FOR UPDATE
	`, lead.ID, lead.AccountID).Scan(&contactID); err != nil {
		return err
	}
	if lead.AssignedTo != nil {
		var valid bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM user_accounts WHERE account_id=$1 AND user_id=$2)`, lead.AccountID, *lead.AssignedTo).Scan(&valid); err != nil {
			return err
		}
		if !valid {
			return fmt.Errorf("lead assignee does not belong to account")
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE leads SET notes=$1, source=$2, tags=$3, custom_fields=$4,
			assigned_to=$5, title=$6, updated_at=NOW()
		WHERE id=$7 AND account_id=$8
	`, lead.Notes, lead.Source, lead.Tags, lead.CustomFields, lead.AssignedTo, lead.Title, lead.ID, lead.AccountID); err != nil {
		return err
	}
	if contactID != nil && len(lead.PersonalFieldChanges) > 0 {
		if lead.PersonalFieldChanges["phone"] && lead.Phone != nil {
			normalized, err := normalizeContactProfilePhone(*lead.Phone)
			if err != nil {
				return err
			}
			lead.Phone = &normalized
			if err := ensureContactProfilePhoneOwnershipTx(ctx, tx, lead.AccountID, *contactID, []string{normalized}); err != nil {
				return err
			}
		}
		result, err := tx.Exec(ctx, `
			UPDATE contacts SET
				custom_name=CASE WHEN $15 THEN NULLIF(BTRIM($1),'') ELSE custom_name END,
				name=CASE WHEN $15 THEN COALESCE(NULLIF(BTRIM($1),''),name) ELSE name END,
				last_name=CASE WHEN $16 THEN $2 ELSE last_name END,
				short_name=CASE WHEN $17 THEN $3 ELSE short_name END,
				phone=CASE WHEN $18 THEN $4 ELSE phone END,
				email=CASE WHEN $19 THEN $5 ELSE email END,
				company=CASE WHEN $20 THEN $6 ELSE company END,
				age=CASE WHEN $21 THEN $7 ELSE age END,
				dni=CASE WHEN $22 THEN $8 ELSE dni END,
				birth_date=CASE WHEN $23 THEN $9 ELSE birth_date END,
				address=CASE WHEN $24 THEN $10 ELSE address END,
				distrito=CASE WHEN $25 THEN $11 ELSE distrito END,
				ocupacion=CASE WHEN $26 THEN $12 ELSE ocupacion END,
				updated_at = NOW()
			WHERE id = $13 AND account_id = $14
		`, lead.Name, lead.LastName, lead.ShortName, lead.Phone, lead.Email,
			lead.Company, lead.Age, lead.DNI, lead.BirthDate, lead.Address, lead.Distrito, lead.Ocupacion, *contactID, lead.AccountID,
			lead.PersonalFieldChanges["name"], lead.PersonalFieldChanges["last_name"], lead.PersonalFieldChanges["short_name"],
			lead.PersonalFieldChanges["phone"], lead.PersonalFieldChanges["email"], lead.PersonalFieldChanges["company"],
			lead.PersonalFieldChanges["age"], lead.PersonalFieldChanges["dni"], lead.PersonalFieldChanges["birth_date"],
			lead.PersonalFieldChanges["address"], lead.PersonalFieldChanges["distrito"], lead.PersonalFieldChanges["ocupacion"])
		if err != nil {
			return err
		}
		if result.RowsAffected() != 1 {
			return fmt.Errorf("lead contact does not belong to account")
		}
		if _, err := tx.Exec(ctx, `
			UPDATE leads SET
				name=NULL,last_name=NULL,short_name=NULL,phone=NULL,email=NULL,company=NULL,age=NULL,
				dni=NULL,birth_date=NULL,address=NULL,distrito=NULL,ocupacion=NULL,updated_at=NOW()
			WHERE account_id=$1 AND contact_id=$2
		`, lead.AccountID, *contactID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE event_participants ep SET
				name=COALESCE(NULLIF(BTRIM(c.custom_name),''),NULLIF(BTRIM(c.name),''),NULLIF(BTRIM(c.push_name),''),NULLIF(BTRIM(c.phone),''),c.jid),
				last_name=c.last_name, short_name=c.short_name, phone=c.phone, email=c.email, age=c.age,
				company=c.company, dni=c.dni, birth_date=c.birth_date, address=c.address, distrito=c.distrito, ocupacion=c.ocupacion,
				updated_at=NOW()
			FROM contacts c WHERE ep.contact_id=c.id AND c.id=$1 AND c.account_id=$2
		`, *contactID, lead.AccountID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE campaign_recipients cr SET
				name=COALESCE(NULLIF(BTRIM(c.custom_name),''),NULLIF(BTRIM(c.name),''),NULLIF(BTRIM(c.push_name),''),NULLIF(BTRIM(c.phone),''),c.jid), phone=c.phone, jid=c.jid
			FROM contacts c WHERE cr.contact_id=c.id AND c.id=$1 AND c.account_id=$2
		`, *contactID, lead.AccountID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// UpdateStage moves a lead to a different pipeline stage
func (r *LeadRepository) UpdateStage(ctx context.Context, id uuid.UUID, stageID *uuid.UUID) error {
	_, err := r.db.Exec(ctx, `UPDATE leads SET stage_id = $1, updated_at = NOW() WHERE id = $2`, stageID, id)
	return err
}

// SyncToContact remains for compatibility with older service callers. Contact
// is the source of truth and updates must carry explicit field-presence data to
// Lead.Update, so an implicit full-profile write here would be unsafe.
func (r *LeadRepository) SyncToContact(ctx context.Context, lead *domain.Lead) error {
	return nil
}

// GetByContactID finds a lead linked to a specific contact
func (r *LeadRepository) GetByContactID(ctx context.Context, contactID uuid.UUID) (*domain.Lead, error) {
	lead := &domain.Lead{}
	err := r.db.QueryRow(ctx, `
		SELECT l.id, l.account_id, l.contact_id, l.jid,
		       CASE WHEN l.contact_id IS NULL THEN COALESCE(l.name,'') ELSE COALESCE(c.custom_name,c.name,c.push_name,c.phone,c.jid,'') END,
		       CASE WHEN l.contact_id IS NULL THEN l.last_name ELSE c.last_name END,
		       CASE WHEN l.contact_id IS NULL THEN l.short_name ELSE c.short_name END,
		       CASE WHEN l.contact_id IS NULL THEN l.phone ELSE c.phone END,
		       CASE WHEN l.contact_id IS NULL THEN l.email ELSE c.email END,
		       CASE WHEN l.contact_id IS NULL THEN l.company ELSE c.company END,
		       CASE WHEN l.contact_id IS NULL THEN l.age ELSE c.age END,
		       CASE WHEN l.contact_id IS NULL THEN l.dni ELSE c.dni END,
		       CASE WHEN l.contact_id IS NULL THEN l.birth_date ELSE c.birth_date END,
		       CASE WHEN l.contact_id IS NULL THEN l.address ELSE c.address END,
		       CASE WHEN l.contact_id IS NULL THEN NULLIF(l.distrito,'') ELSE NULLIF(c.distrito,'') END,
		       CASE WHEN l.contact_id IS NULL THEN NULLIF(l.ocupacion,'') ELSE NULLIF(c.ocupacion,'') END,
		       l.status, l.source, l.notes,
		       l.tags, l.custom_fields, l.assigned_to, l.pipeline_id, l.stage_id, l.created_at, l.updated_at,
		       ps.name, ps.color, ps.position, l.kommo_id,
		       l.is_archived,l.archived_at,
		       CASE WHEN l.contact_id IS NULL THEN COALESCE(l.is_blocked,FALSE) ELSE COALESCE(c.do_not_contact,FALSE) END,
		       CASE WHEN l.contact_id IS NULL THEN l.blocked_at ELSE c.do_not_contact_at END,
		       CASE WHEN l.contact_id IS NULL THEN l.block_reason ELSE c.do_not_contact_reason END,l.kommo_deleted_at,
		       l.title, l.closed_at, l.closed_by, l.close_reason, l.deleted_at, l.deleted_by, l.delete_reason
		FROM leads l
		LEFT JOIN contacts c ON c.id=l.contact_id AND c.account_id=l.account_id
		LEFT JOIN pipeline_stages ps ON ps.id = l.stage_id
		WHERE l.contact_id = $1
		ORDER BY (l.deleted_at IS NULL) DESC, (l.status = 'open') DESC, l.updated_at DESC, l.id
		LIMIT 1
	`, contactID).Scan(
		&lead.ID, &lead.AccountID, &lead.ContactID, &lead.JID, &lead.Name, &lead.LastName, &lead.ShortName, &lead.Phone,
		&lead.Email, &lead.Company, &lead.Age, &lead.DNI, &lead.BirthDate, &lead.Address, &lead.Distrito, &lead.Ocupacion, &lead.Status, &lead.Source, &lead.Notes, &lead.Tags,
		&lead.CustomFields, &lead.AssignedTo, &lead.PipelineID, &lead.StageID, &lead.CreatedAt, &lead.UpdatedAt,
		&lead.StageName, &lead.StageColor, &lead.StagePosition, &lead.KommoID,
		&lead.IsArchived, &lead.ArchivedAt, &lead.IsBlocked, &lead.BlockedAt, &lead.BlockReason, &lead.KommoDeletedAt,
		&lead.Title, &lead.ClosedAt, &lead.ClosedBy, &lead.CloseReason, &lead.DeletedAt, &lead.DeletedBy, &lead.DeleteReason,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return lead, err
}

func (r *LeadRepository) GetSummariesByContactID(ctx context.Context, accountID, contactID uuid.UUID) ([]*domain.OpportunitySummary, error) {
	rows, err := r.db.Query(ctx, `
		SELECT l.id, l.contact_id, COALESCE(NULLIF(BTRIM(l.title),''),'Oportunidad'),
		       COALESCE(l.status,'open'), l.pipeline_id, pp.name, l.stage_id,
		       ps.name, ps.color, ps.stage_type, COALESCE(l.is_archived,false),
		       l.deleted_at, l.updated_at
		FROM leads l
		LEFT JOIN pipelines pp ON pp.id=l.pipeline_id AND pp.account_id=l.account_id
		LEFT JOIN pipeline_stages ps ON ps.id=l.stage_id AND ps.pipeline_id=pp.id
		WHERE l.account_id=$1 AND l.contact_id=$2
		ORDER BY (l.deleted_at IS NULL) DESC, (l.status='open') DESC,
		         COALESCE(l.is_archived,false), l.updated_at DESC, l.id
	`, accountID, contactID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]*domain.OpportunitySummary, 0)
	for rows.Next() {
		item := &domain.OpportunitySummary{}
		if err := rows.Scan(&item.ID, &item.ContactID, &item.Title, &item.Status,
			&item.PipelineID, &item.PipelineName, &item.StageID, &item.StageName,
			&item.StageColor, &item.StageType, &item.IsArchived, &item.DeletedAt,
			&item.UpdatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *LeadRepository) Delete(ctx context.Context, accountID, id uuid.UUID) error {
	return r.deleteRows(ctx, accountID, "l.id=$2", true, id)
}

func (r *LeadRepository) DeleteBatch(ctx context.Context, accountID uuid.UUID, ids []uuid.UUID) error {
	return r.deleteRows(ctx, accountID, "l.id=ANY($2::uuid[])", false, ids)
}

func (r *LeadRepository) deleteRows(ctx context.Context, accountID uuid.UUID, filter string, requireMatch bool, args ...any) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	cmd, err := deleteLeadRows(ctx, tx, accountID, filter, args...)
	if err != nil {
		return err
	}
	if requireMatch && cmd.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return tx.Commit(ctx)
}

// GetContactIDForLead returns the contact_id linked to a lead, or nil.
func (r *LeadRepository) GetContactIDForLead(ctx context.Context, leadID uuid.UUID) (*uuid.UUID, error) {
	var contactID *uuid.UUID
	err := r.db.QueryRow(ctx, `SELECT contact_id FROM leads WHERE id = $1`, leadID).Scan(&contactID)
	if err != nil {
		return nil, err
	}
	return contactID, nil
}

func (r *LeadRepository) DeleteAll(ctx context.Context, accountID uuid.UUID) error {
	return r.deleteRows(ctx, accountID, "TRUE", false)
}

// ArchiveLead sets or clears the archived flag on a lead.
func (r *LeadRepository) ArchiveLead(ctx context.Context, id uuid.UUID, archive bool, reason string) error {
	return r.mutateLeadFlags(ctx, []uuid.UUID{id}, "archived", archive, reason)
}

// ArchiveLeadsBatch sets or clears the archived flag on multiple leads.
func (r *LeadRepository) ArchiveLeadsBatch(ctx context.Context, ids []uuid.UUID, archive bool, reason string) error {
	return r.mutateLeadFlags(ctx, ids, "archived", archive, reason)
}

// BlockLead sets or clears the blocked flag on a lead.
func (r *LeadRepository) BlockLead(ctx context.Context, id uuid.UUID, block bool, reason string) error {
	return r.mutateLeadFlags(ctx, []uuid.UUID{id}, "blocked", block, reason)
}

// BlockLeadsBatch sets or clears the blocked flag on multiple leads.
func (r *LeadRepository) BlockLeadsBatch(ctx context.Context, ids []uuid.UUID, block bool, reason string) error {
	return r.mutateLeadFlags(ctx, ids, "blocked", block, reason)
}

// GetArchivedBlockedCounts returns the count of archived and blocked leads for an account.
func (r *LeadRepository) GetArchivedBlockedCounts(ctx context.Context, accountID uuid.UUID) (active, archived, blocked int, err error) {
	err = r.db.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE NOT is_archived AND NOT is_blocked),
			COUNT(*) FILTER (WHERE is_archived AND NOT is_blocked),
			COUNT(*) FILTER (WHERE is_blocked)
		FROM leads WHERE account_id = $1
	`, accountID).Scan(&active, &archived, &blocked)
	return
}

// PipelineRepository handles pipeline data access
type PipelineRepository struct {
	db *pgxpool.Pool
}

func (r *PipelineRepository) GetByAccountID(ctx context.Context, accountID uuid.UUID) ([]*domain.Pipeline, error) {
	rows, err := r.db.Query(ctx, `
		SELECT p.id, p.account_id, p.name, p.description, p.is_default, p.kommo_id, p.created_at, p.updated_at
		FROM pipelines p WHERE p.account_id = $1 ORDER BY p.created_at
	`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var pipelines []*domain.Pipeline
	for rows.Next() {
		pipeline := &domain.Pipeline{}
		if err := rows.Scan(
			&pipeline.ID, &pipeline.AccountID, &pipeline.Name, &pipeline.Description,
			&pipeline.IsDefault, &pipeline.KommoID, &pipeline.CreatedAt, &pipeline.UpdatedAt,
		); err != nil {
			return nil, err
		}
		pipelines = append(pipelines, pipeline)
	}

	// Batch load all stages for all pipelines in one query
	if len(pipelines) > 0 {
		pipelineIDs := make([]uuid.UUID, len(pipelines))
		pipelineMap := make(map[uuid.UUID]*domain.Pipeline)
		for i, p := range pipelines {
			pipelineIDs[i] = p.ID
			pipelineMap[p.ID] = p
		}
		stageRows, err := r.db.Query(ctx, `
			SELECT ps.id, ps.pipeline_id, ps.name, ps.color, ps.position, ps.stage_type, ps.created_at,
			       (SELECT COUNT(*) FROM leads WHERE stage_id = ps.id AND deleted_at IS NULL) as lead_count
			FROM pipeline_stages ps WHERE ps.pipeline_id = ANY($1) ORDER BY ps.pipeline_id, ps.position
		`, pipelineIDs)
		if err != nil {
			return nil, fmt.Errorf("failed to batch load stages: %w", err)
		}
		defer stageRows.Close()
		for stageRows.Next() {
			stage := &domain.PipelineStage{}
			if err := stageRows.Scan(
				&stage.ID, &stage.PipelineID, &stage.Name, &stage.Color,
				&stage.Position, &stage.StageType, &stage.CreatedAt, &stage.LeadCount,
			); err != nil {
				return nil, err
			}
			if p, ok := pipelineMap[stage.PipelineID]; ok {
				p.Stages = append(p.Stages, stage)
			}
		}
	}

	return pipelines, nil
}

func (r *PipelineRepository) GetStages(ctx context.Context, pipelineID uuid.UUID) ([]*domain.PipelineStage, error) {
	rows, err := r.db.Query(ctx, `
		SELECT ps.id, ps.pipeline_id, ps.name, ps.color, ps.position, ps.stage_type, ps.created_at,
		       (SELECT COUNT(*) FROM leads WHERE stage_id = ps.id AND deleted_at IS NULL) as lead_count
		FROM pipeline_stages ps WHERE ps.pipeline_id = $1 ORDER BY ps.position
	`, pipelineID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var stages []*domain.PipelineStage
	for rows.Next() {
		stage := &domain.PipelineStage{}
		if err := rows.Scan(
			&stage.ID, &stage.PipelineID, &stage.Name, &stage.Color,
			&stage.Position, &stage.StageType, &stage.CreatedAt, &stage.LeadCount,
		); err != nil {
			return nil, err
		}
		stages = append(stages, stage)
	}
	return stages, nil
}

func (r *PipelineRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Pipeline, error) {
	pipeline := &domain.Pipeline{}
	err := r.db.QueryRow(ctx, `
		SELECT id, account_id, name, description, is_default, kommo_id, created_at, updated_at
		FROM pipelines WHERE id = $1
	`, id).Scan(
		&pipeline.ID, &pipeline.AccountID, &pipeline.Name, &pipeline.Description,
		&pipeline.IsDefault, &pipeline.KommoID, &pipeline.CreatedAt, &pipeline.UpdatedAt,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	stages, err := r.GetStages(ctx, pipeline.ID)
	if err != nil {
		return nil, err
	}
	pipeline.Stages = stages
	return pipeline, nil
}

func (r *PipelineRepository) Create(ctx context.Context, pipeline *domain.Pipeline) error {
	pipeline.ID = uuid.New()
	now := time.Now()
	pipeline.CreatedAt = now
	pipeline.UpdatedAt = now
	_, err := r.db.Exec(ctx, `
		INSERT INTO pipelines (id, account_id, name, description, is_default, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, pipeline.ID, pipeline.AccountID, pipeline.Name, pipeline.Description, pipeline.IsDefault, pipeline.CreatedAt, pipeline.UpdatedAt)
	return err
}

func (r *PipelineRepository) Update(ctx context.Context, pipeline *domain.Pipeline) error {
	pipeline.UpdatedAt = time.Now()
	_, err := r.db.Exec(ctx, `
		UPDATE pipelines SET name = $1, description = $2, updated_at = $3 WHERE id = $4
	`, pipeline.Name, pipeline.Description, pipeline.UpdatedAt, pipeline.ID)
	return err
}

func (r *PipelineRepository) Delete(ctx context.Context, id uuid.UUID) error {
	// Unlink leads from this pipeline's stages first
	_, _ = r.db.Exec(ctx, `UPDATE leads SET pipeline_id = NULL, stage_id = NULL WHERE pipeline_id = $1`, id)
	// Delete stages (FK cascade would also do it)
	_, _ = r.db.Exec(ctx, `DELETE FROM pipeline_stages WHERE pipeline_id = $1`, id)
	_, err := r.db.Exec(ctx, `DELETE FROM pipelines WHERE id = $1`, id)
	return err
}

func (r *PipelineRepository) DeleteForAccount(ctx context.Context, id, accountID uuid.UUID) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = requireLeadPolicyForAccountUpdateTx(ctx, tx, accountID); err != nil {
		return err
	}

	var leadCount int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM leads WHERE pipeline_id=$1 AND account_id=$2`, id, accountID).Scan(&leadCount); err != nil {
		return err
	}
	if leadCount > 0 {
		return ErrPipelineHasLeads
	}

	_, err = tx.Exec(ctx, `
		UPDATE accounts
		SET default_incoming_stage_id = NULL, updated_at = NOW()
		WHERE id = $2
		  AND default_incoming_stage_id IN (
			SELECT id FROM pipeline_stages WHERE pipeline_id = $1
		  )
	`, id, accountID)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
		DELETE FROM pipeline_stages
		WHERE pipeline_id = $1
		  AND EXISTS (
			SELECT 1 FROM pipelines
			WHERE id = $1 AND account_id = $2
		  )
	`, id, accountID)
	if err != nil {
		return err
	}

	tag, err := tx.Exec(ctx, `DELETE FROM pipelines WHERE id = $1 AND account_id = $2`, id, accountID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}

	return tx.Commit(ctx)
}

func (r *PipelineRepository) CreateStage(ctx context.Context, stage *domain.PipelineStage) error {
	stage.ID = uuid.New()
	stage.CreatedAt = time.Now()
	if stage.StageType == "" {
		stage.StageType = domain.PipelineStageTypeActive
	}
	// Auto-set position to the end
	if stage.Position == 0 {
		var maxPos *int
		r.db.QueryRow(ctx, `SELECT MAX(position) FROM pipeline_stages WHERE pipeline_id = $1`, stage.PipelineID).Scan(&maxPos)
		if maxPos != nil {
			stage.Position = *maxPos + 1
		}
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO pipeline_stages (id, pipeline_id, name, color, position, stage_type, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, stage.ID, stage.PipelineID, stage.Name, stage.Color, stage.Position, stage.StageType, stage.CreatedAt)
	return err
}

func (r *PipelineRepository) UpdateStage(ctx context.Context, stage *domain.PipelineStage) error {
	_, err := r.db.Exec(ctx, `
		UPDATE pipeline_stages SET name = $1, color = $2, position = $3 WHERE id = $4
	`, stage.Name, stage.Color, stage.Position, stage.ID)
	return err
}

func (r *PipelineRepository) DeleteStage(ctx context.Context, id uuid.UUID) error {
	// Move leads in this stage to no stage
	_, _ = r.db.Exec(ctx, `UPDATE leads SET stage_id = NULL WHERE stage_id = $1`, id)
	_, err := r.db.Exec(ctx, `DELETE FROM pipeline_stages WHERE id = $1`, id)
	return err
}

func (r *PipelineRepository) ReorderStages(ctx context.Context, pipelineID uuid.UUID, stageIDs []uuid.UUID) error {
	for i, stageID := range stageIDs {
		_, err := r.db.Exec(ctx, `UPDATE pipeline_stages SET position = $1 WHERE id = $2 AND pipeline_id = $3`, i, stageID, pipelineID)
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *PipelineRepository) GetDefaultPipeline(ctx context.Context, accountID uuid.UUID) (*domain.Pipeline, error) {
	pipeline := &domain.Pipeline{}
	err := r.db.QueryRow(ctx, `
		SELECT id, account_id, name, description, is_default, kommo_id, created_at, updated_at
		FROM pipelines WHERE account_id = $1 AND is_default = TRUE LIMIT 1
	`, accountID).Scan(
		&pipeline.ID, &pipeline.AccountID, &pipeline.Name, &pipeline.Description,
		&pipeline.IsDefault, &pipeline.KommoID, &pipeline.CreatedAt, &pipeline.UpdatedAt,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	stages, err := r.GetStages(ctx, pipeline.ID)
	if err != nil {
		return nil, err
	}
	pipeline.Stages = stages
	return pipeline, nil
}

// GetActivePipeline returns the pipeline connected to Kommo (enabled=TRUE), falling back to is_default, then any pipeline.
func (r *PipelineRepository) GetActivePipeline(ctx context.Context, accountID uuid.UUID) (*domain.Pipeline, error) {
	// 1. Try the Kommo-connected pipeline
	var pipelineID uuid.UUID
	err := r.db.QueryRow(ctx, `
		SELECT pipeline_id FROM kommo_connected_pipelines
		WHERE account_id = $1 AND enabled = TRUE AND pipeline_id IS NOT NULL LIMIT 1
	`, accountID).Scan(&pipelineID)
	if err == nil {
		return r.GetByID(ctx, pipelineID)
	}
	// 2. Fallback to default pipeline
	return r.GetDefaultPipeline(ctx, accountID)
}

func (r *PipelineRepository) ResolveStageDestination(ctx context.Context, accountID, stageID uuid.UUID) (*uuid.UUID, *uuid.UUID, error) {
	var pipelineID uuid.UUID
	err := r.db.QueryRow(ctx, `
		SELECT ps.pipeline_id
		FROM pipeline_stages ps
		JOIN pipelines p ON p.id = ps.pipeline_id
		WHERE ps.id = $1 AND p.account_id = $2 AND ps.stage_type = 'active'
	`, stageID, accountID).Scan(&pipelineID)
	if err == pgx.ErrNoRows {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	pid := pipelineID
	sid := stageID
	return &pid, &sid, nil
}

func (r *PipelineRepository) ResolveIncomingLeadDestination(ctx context.Context, accountID uuid.UUID) (*uuid.UUID, *uuid.UUID, error) {
	var configuredPipelineID, configuredStageID uuid.UUID
	err := r.db.QueryRow(ctx, `
		SELECT ps.pipeline_id, ps.id
		FROM accounts a
		JOIN pipeline_stages ps ON ps.id = a.default_incoming_stage_id
		JOIN pipelines p ON p.id = ps.pipeline_id
		WHERE a.id = $1 AND p.account_id = $1 AND ps.stage_type = 'active'
	`, accountID).Scan(&configuredPipelineID, &configuredStageID)
	if err == nil {
		pid := configuredPipelineID
		sid := configuredStageID
		return &pid, &sid, nil
	}
	if err != nil && err != pgx.ErrNoRows {
		return nil, nil, err
	}

	pickDestination := func(pipeline *domain.Pipeline) (*uuid.UUID, *uuid.UUID) {
		if pipeline == nil {
			return nil, nil
		}
		pid := pipeline.ID
		var stageID *uuid.UUID
		for _, st := range pipeline.Stages {
			if st.StageType == domain.PipelineStageTypeActive && strings.EqualFold(st.Name, "Leads Entrantes") {
				sid := st.ID
				stageID = &sid
				break
			}
		}
		if stageID == nil {
			for _, st := range pipeline.Stages {
				if st.StageType == domain.PipelineStageTypeActive {
					sid := st.ID
					stageID = &sid
					break
				}
			}
		}
		return &pid, stageID
	}

	pipeline, err := r.GetActivePipeline(ctx, accountID)
	if err != nil {
		return nil, nil, err
	}
	pipelineID, stageID := pickDestination(pipeline)
	if stageID != nil {
		return pipelineID, stageID, nil
	}

	pipelines, err := r.GetByAccountID(ctx, accountID)
	if err != nil {
		return nil, nil, err
	}
	for _, candidate := range pipelines {
		if pipeline != nil && candidate.ID == pipeline.ID {
			continue
		}
		candidatePipelineID, candidateStageID := pickDestination(candidate)
		if candidateStageID != nil {
			return candidatePipelineID, candidateStageID, nil
		}
	}
	return pipelineID, stageID, nil
}

// TagRepository handles tag data access
type TagRepository struct {
	db *pgxpool.Pool
}

func normalizeRepositoryTagName(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}

func (r *TagRepository) GetByAccountID(ctx context.Context, accountID uuid.UUID) ([]*domain.Tag, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, account_id, name, color, created_at, updated_at
		FROM tags WHERE account_id = $1 ORDER BY name
	`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tags []*domain.Tag
	for rows.Next() {
		t := &domain.Tag{}
		if err := rows.Scan(&t.ID, &t.AccountID, &t.Name, &t.Color, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		tags = append(tags, t)
	}
	return tags, nil
}

func (r *TagRepository) ListPaginated(ctx context.Context, accountID uuid.UUID, search string, limit, offset int) ([]*domain.Tag, int, error) {
	args := []interface{}{accountID}
	where := "WHERE account_id = $1"
	idx := 2
	if search != "" {
		where += fmt.Sprintf(" AND name ILIKE $%d", idx)
		args = append(args, "%"+search+"%")
		idx++
	}

	var total int
	err := r.db.QueryRow(ctx, "SELECT COUNT(*) FROM tags "+where, args...).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	args = append(args, limit, offset)
	query := fmt.Sprintf("SELECT id, account_id, name, color, created_at, updated_at FROM tags %s ORDER BY name LIMIT $%d OFFSET $%d", where, idx, idx+1)
	rows, err := r.db.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var tags []*domain.Tag
	for rows.Next() {
		t := &domain.Tag{}
		if err := rows.Scan(&t.ID, &t.AccountID, &t.Name, &t.Color, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, 0, err
		}
		tags = append(tags, t)
	}
	return tags, total, nil
}

func (r *TagRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Tag, error) {
	t := &domain.Tag{}
	err := r.db.QueryRow(ctx, `SELECT id, account_id, name, color, created_at, updated_at FROM tags WHERE id = $1`, id).
		Scan(&t.ID, &t.AccountID, &t.Name, &t.Color, &t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return t, nil
}

func (r *TagRepository) Create(ctx context.Context, tag *domain.Tag) error {
	tag.ID = uuid.New()
	now := time.Now()
	tag.CreatedAt = now
	tag.UpdatedAt = now
	_, err := r.db.Exec(ctx, `
		INSERT INTO tags (id, account_id, name, color, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, tag.ID, tag.AccountID, tag.Name, tag.Color, tag.CreatedAt, tag.UpdatedAt)
	return err
}

func (r *TagRepository) Update(ctx context.Context, tag *domain.Tag) error {
	tag.UpdatedAt = time.Now()
	_, err := r.db.Exec(ctx, `
		UPDATE tags SET name = $1, color = $2, updated_at = $3 WHERE id = $4
	`, tag.Name, tag.Color, tag.UpdatedAt, tag.ID)
	return err
}

func (r *TagRepository) Delete(ctx context.Context, id uuid.UUID) error {
	// Delete associations first
	r.db.Exec(ctx, `DELETE FROM contact_tags WHERE tag_id = $1`, id)
	r.db.Exec(ctx, `DELETE FROM chat_tags WHERE tag_id = $1`, id)
	_, err := r.db.Exec(ctx, `DELETE FROM tags WHERE id = $1`, id)
	return err
}

func (r *TagRepository) DeleteAll(ctx context.Context, accountID uuid.UUID) error {
	// Delete all tag associations for this account's tags
	r.db.Exec(ctx, `DELETE FROM contact_tags WHERE tag_id IN (SELECT id FROM tags WHERE account_id = $1)`, accountID)
	r.db.Exec(ctx, `DELETE FROM chat_tags WHERE tag_id IN (SELECT id FROM tags WHERE account_id = $1)`, accountID)
	_, err := r.db.Exec(ctx, `DELETE FROM tags WHERE account_id = $1`, accountID)
	return err
}

// SyncLeadTagsByNames populates contact_tags for a lead's linked contact from tag names.
// Creates tags that don't exist yet. Used by CSV import.
func (r *TagRepository) SyncLeadTagsByNames(ctx context.Context, accountID, leadID uuid.UUID, tagNames []string) error {
	// Resolve contact_id for this lead
	var contactID *uuid.UUID
	_ = r.db.QueryRow(ctx, `SELECT contact_id FROM leads WHERE id = $1`, leadID).Scan(&contactID)
	if contactID == nil {
		return nil // cannot assign tags without a linked contact
	}
	for _, name := range tagNames {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		var tagID uuid.UUID
		err := r.db.QueryRow(ctx, `SELECT id FROM tags WHERE account_id = $1 AND name = $2`, accountID, name).Scan(&tagID)
		if err != nil {
			tagID = uuid.New()
			_, err = r.db.Exec(ctx, `
				INSERT INTO tags (id, account_id, name, color, created_at, updated_at)
				VALUES ($1, $2, $3, '#6366f1', NOW(), NOW())
				ON CONFLICT (account_id, name) DO NOTHING
			`, tagID, accountID, name)
			if err != nil {
				_ = r.db.QueryRow(ctx, `SELECT id FROM tags WHERE account_id = $1 AND name = $2`, accountID, name).Scan(&tagID)
			}
		}
		_, _ = r.db.Exec(ctx, `INSERT INTO contact_tags (contact_id, tag_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, *contactID, tagID)
	}
	return nil
}

// SyncKommoStatusTagForContact keeps exactly one Kommo-status tag from the
// provided closed set on a contact, creating the canonical tag if needed.
func (r *TagRepository) SyncKommoStatusTagForContact(ctx context.Context, accountID, contactID uuid.UUID, statusTagName string, statusTagNames []string) error {
	statusTagName = strings.TrimSpace(statusTagName)
	if statusTagName == "" || len(statusTagNames) == 0 {
		return nil
	}
	normalizedStatusNames := make([]string, 0, len(statusTagNames))
	seen := map[string]bool{}
	for _, name := range statusTagNames {
		normalized := normalizeRepositoryTagName(name)
		if normalized == "" || seen[normalized] {
			continue
		}
		seen[normalized] = true
		normalizedStatusNames = append(normalizedStatusNames, normalized)
	}
	if len(normalizedStatusNames) == 0 {
		return nil
	}

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var tagID uuid.UUID
	err = tx.QueryRow(ctx, `
		INSERT INTO tags (id, account_id, name, color, created_at, updated_at)
		VALUES ($1, $2, $3, '#6366f1', NOW(), NOW())
		ON CONFLICT (account_id, name) DO UPDATE SET name = EXCLUDED.name
		RETURNING id
	`, uuid.New(), accountID, statusTagName).Scan(&tagID)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
		DELETE FROM contact_tags ct
		USING tags t
		WHERE ct.tag_id = t.id
		  AND ct.contact_id = $1
		  AND t.account_id = $2
		  AND lower(trim(regexp_replace(t.name, '\s+', ' ', 'g'))) = ANY($3)
	`, contactID, accountID, normalizedStatusNames)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO contact_tags (contact_id, tag_id)
		VALUES ($1, $2)
		ON CONFLICT DO NOTHING
	`, contactID, tagID)
	if err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// RemoveKommoStatusTagsForContact removes only tags from the controlled Kommo
// status family for one contact.
func (r *TagRepository) RemoveKommoStatusTagsForContact(ctx context.Context, accountID, contactID uuid.UUID, statusTagNames []string) error {
	if len(statusTagNames) == 0 {
		return nil
	}
	normalizedStatusNames := make([]string, 0, len(statusTagNames))
	seen := map[string]bool{}
	for _, name := range statusTagNames {
		normalized := normalizeRepositoryTagName(name)
		if normalized == "" || seen[normalized] {
			continue
		}
		seen[normalized] = true
		normalizedStatusNames = append(normalizedStatusNames, normalized)
	}
	if len(normalizedStatusNames) == 0 {
		return nil
	}
	_, err := r.db.Exec(ctx, `
		DELETE FROM contact_tags ct
		USING tags t
		WHERE ct.tag_id = t.id
		  AND ct.contact_id = $1
		  AND t.account_id = $2
		  AND lower(trim(regexp_replace(t.name, '\s+', ' ', 'g'))) = ANY($3)
	`, contactID, accountID, normalizedStatusNames)
	return err
}

// SyncKommoFechaTagForLead keeps the date-like tag generated from Kommo's
// "✅ Fecha" field in sync. An empty fechaTag removes the previous Kommo date tag.
func (r *TagRepository) SyncKommoFechaTagForLead(ctx context.Context, accountID, leadID uuid.UUID, fechaTag string) (bool, error) {
	fechaTag = strings.TrimSpace(fechaTag)
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)

	var contactID *uuid.UUID
	err = tx.QueryRow(ctx, `
		SELECT contact_id
		FROM leads
		WHERE id = $1 AND account_id = $2
	`, leadID, accountID).Scan(&contactID)
	if err == pgx.ErrNoRows || contactID == nil {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	dateTagPattern := `^[0-9]{1,2}[./-][0-9]{1,2}[./-][0-9]{2,4}$`
	cmd, err := tx.Exec(ctx, `
		DELETE FROM contact_tags ct
		USING tags t
		WHERE ct.tag_id = t.id
		  AND ct.contact_id = $1
		  AND t.account_id = $2
		  AND trim(t.name) ~ $3
	`, *contactID, accountID, dateTagPattern)
	if err != nil {
		return false, err
	}
	changed := cmd.RowsAffected() > 0

	if fechaTag != "" {
		var tagID uuid.UUID
		err = tx.QueryRow(ctx, `
			INSERT INTO tags (id, account_id, name, color, created_at, updated_at)
			VALUES ($1, $2, $3, '#6366f1', NOW(), NOW())
			ON CONFLICT (account_id, name) DO UPDATE SET name = EXCLUDED.name
			RETURNING id
		`, uuid.New(), accountID, fechaTag).Scan(&tagID)
		if err != nil {
			return false, err
		}
		cmd, err = tx.Exec(ctx, `
			INSERT INTO contact_tags (contact_id, tag_id)
			VALUES ($1, $2)
			ON CONFLICT DO NOTHING
		`, *contactID, tagID)
		if err != nil {
			return false, err
		}
		changed = changed || cmd.RowsAffected() > 0
	}

	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return changed, nil
}

// SyncContactTagsByNames replaces all contact_tags for a contact with the given tag names.
// Creates tags that don't exist yet. Used by contact create/update handlers.
func (r *TagRepository) SyncContactTagsByNames(ctx context.Context, accountID, contactID uuid.UUID, tagNames []string) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1::text))`, accountID); err != nil {
		return err
	}
	var contactValid bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM contacts WHERE id=$1 AND account_id=$2 AND is_group=FALSE)`, contactID, accountID).Scan(&contactValid); err != nil {
		return err
	}
	if !contactValid {
		return fmt.Errorf("contact does not belong to account")
	}
	// Collect resolved tag IDs
	var tagIDs []uuid.UUID
	seen := make(map[uuid.UUID]struct{})
	for _, name := range tagNames {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		var tagID uuid.UUID
		err := tx.QueryRow(ctx, `
			INSERT INTO tags (id,account_id,name,color,created_at,updated_at) VALUES($1,$2,$3,'#6366f1',NOW(),NOW())
			ON CONFLICT (account_id,name) DO UPDATE SET name=EXCLUDED.name RETURNING id
		`, uuid.New(), accountID, name).Scan(&tagID)
		if err != nil {
			return err
		}
		if _, ok := seen[tagID]; !ok {
			tagIDs = append(tagIDs, tagID)
			seen[tagID] = struct{}{}
		}
	}
	// Remove old contact_tags and insert new ones
	if _, err := tx.Exec(ctx, `DELETE FROM contact_tags WHERE contact_id = $1`, contactID); err != nil {
		return err
	}
	for _, tagID := range tagIDs {
		if _, err := tx.Exec(ctx, `INSERT INTO contact_tags (contact_id, tag_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, contactID, tagID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (r *TagRepository) AssignToContact(ctx context.Context, contactID, tagID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO contact_tags (contact_id, tag_id) VALUES ($1, $2) ON CONFLICT DO NOTHING
	`, contactID, tagID)
	return err
}

func (r *TagRepository) RemoveFromContact(ctx context.Context, contactID, tagID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `DELETE FROM contact_tags WHERE contact_id = $1 AND tag_id = $2`, contactID, tagID)
	return err
}

// RecalculateContactTags replaces all contact_tags for a contact with the union of tags
// from their active (non-archived, non-blocked) leads. If no active leads remain, all tags are removed.
func (r *TagRepository) RecalculateContactTags(ctx context.Context, contactID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `
		WITH active_lead_tags AS (
			SELECT DISTINCT ct.tag_id
			FROM contact_tags ct
			JOIN leads l ON l.contact_id = ct.contact_id
			WHERE ct.contact_id = $1
			  AND l.contact_id = $1
			  AND l.is_archived = false
			  AND l.is_blocked = false
		)
		DELETE FROM contact_tags
		WHERE contact_id = $1
		  AND tag_id NOT IN (SELECT tag_id FROM active_lead_tags)
	`, contactID)
	return err
}

func (r *TagRepository) AssignToLead(ctx context.Context, leadID, tagID uuid.UUID) error {
	return r.mutateLeadTag(ctx, leadID, tagID, true)
}
func (r *TagRepository) RemoveFromLead(ctx context.Context, leadID, tagID uuid.UUID) error {
	return r.mutateLeadTag(ctx, leadID, tagID, false)
}

func (r *TagRepository) AssignToChat(ctx context.Context, chatID, tagID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO chat_tags (chat_id, tag_id) VALUES ($1, $2) ON CONFLICT DO NOTHING
	`, chatID, tagID)
	return err
}

func (r *TagRepository) RemoveFromChat(ctx context.Context, chatID, tagID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `DELETE FROM chat_tags WHERE chat_id = $1 AND tag_id = $2`, chatID, tagID)
	return err
}

func (r *TagRepository) GetByContact(ctx context.Context, contactID uuid.UUID) ([]*domain.Tag, error) {
	rows, err := r.db.Query(ctx, `
		SELECT t.id, t.account_id, t.name, t.color, t.created_at, t.updated_at
		FROM tags t JOIN contact_tags ct ON ct.tag_id = t.id
		WHERE ct.contact_id = $1 ORDER BY t.name
	`, contactID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tags []*domain.Tag
	for rows.Next() {
		t := &domain.Tag{}
		if err := rows.Scan(&t.ID, &t.AccountID, &t.Name, &t.Color, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		tags = append(tags, t)
	}
	return tags, nil
}

// GetByContactsBatch loads tags for multiple contacts in a single query
func (r *TagRepository) GetByContactsBatch(ctx context.Context, contactIDs []uuid.UUID) (map[uuid.UUID][]*domain.Tag, error) {
	result := make(map[uuid.UUID][]*domain.Tag)
	if len(contactIDs) == 0 {
		return result, nil
	}
	rows, err := r.db.Query(ctx, `
		SELECT ct.contact_id, t.id, t.account_id, t.name, t.color, t.created_at, t.updated_at
		FROM tags t JOIN contact_tags ct ON ct.tag_id = t.id
		WHERE ct.contact_id = ANY($1)
		ORDER BY ct.contact_id, t.name
	`, contactIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid uuid.UUID
		t := &domain.Tag{}
		if err := rows.Scan(&cid, &t.ID, &t.AccountID, &t.Name, &t.Color, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		result[cid] = append(result[cid], t)
	}
	return result, nil
}

func (r *TagRepository) GetByLead(ctx context.Context, leadID uuid.UUID) ([]*domain.Tag, error) {
	rows, err := r.db.Query(ctx, `
		SELECT t.id, t.account_id, t.name, t.color, t.created_at, t.updated_at
		FROM tags t
		JOIN contact_tags ct ON ct.tag_id = t.id
		JOIN leads l ON l.contact_id = ct.contact_id
		WHERE l.id = $1 ORDER BY t.name
	`, leadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tags []*domain.Tag
	for rows.Next() {
		t := &domain.Tag{}
		if err := rows.Scan(&t.ID, &t.AccountID, &t.Name, &t.Color, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		tags = append(tags, t)
	}
	return tags, nil
}

func (r *TagRepository) GetByChat(ctx context.Context, chatID uuid.UUID) ([]*domain.Tag, error) {
	rows, err := r.db.Query(ctx, `
		SELECT t.id, t.account_id, t.name, t.color, t.created_at, t.updated_at
		FROM tags t JOIN chat_tags cht ON cht.tag_id = t.id
		WHERE cht.chat_id = $1 ORDER BY t.name
	`, chatID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tags []*domain.Tag
	for rows.Next() {
		t := &domain.Tag{}
		if err := rows.Scan(&t.ID, &t.AccountID, &t.Name, &t.Color, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		tags = append(tags, t)
	}
	return tags, nil
}

func (r *TagRepository) AssignToParticipant(ctx context.Context, participantID, tagID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO participant_tags (participant_id, tag_id) VALUES ($1, $2) ON CONFLICT DO NOTHING
	`, participantID, tagID)
	return err
}

func (r *TagRepository) RemoveFromParticipant(ctx context.Context, participantID, tagID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `DELETE FROM participant_tags WHERE participant_id = $1 AND tag_id = $2`, participantID, tagID)
	return err
}

func (r *TagRepository) GetByParticipant(ctx context.Context, participantID uuid.UUID) ([]*domain.Tag, error) {
	rows, err := r.db.Query(ctx, `
		SELECT t.id, t.account_id, t.name, t.color, t.created_at, t.updated_at
		FROM tags t JOIN participant_tags pt ON pt.tag_id = t.id
		WHERE pt.participant_id = $1 ORDER BY t.name
	`, participantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tags []*domain.Tag
	for rows.Next() {
		t := &domain.Tag{}
		if err := rows.Scan(&t.ID, &t.AccountID, &t.Name, &t.Color, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		tags = append(tags, t)
	}
	return tags, nil
}

// CampaignRepository handles campaign data access
type CampaignRepository struct {
	db *pgxpool.Pool
}

type CampaignContactRecipientResult struct {
	MatchedCount        int
	EligibleCount       int
	AddedCount          int
	ExcludedCount       int
	AlreadyPresentCount int
	TotalRecipients     int
}

func (r *CampaignRepository) Create(ctx context.Context, c *domain.Campaign) error {
	c.ID = uuid.New()
	now := time.Now()
	c.CreatedAt = now
	c.UpdatedAt = now
	if c.Status == "" {
		c.Status = domain.CampaignStatusDraft
	}
	if c.Settings == nil {
		c.Settings = domain.DefaultCampaignSettings()
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO campaigns (id, account_id, device_id, name, message_template, media_url, media_type, status, scheduled_at, settings, total_recipients, sent_count, failed_count, event_id, source, created_by, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)
	`, c.ID, c.AccountID, c.DeviceID, c.Name, c.MessageTemplate, c.MediaURL, c.MediaType,
		c.Status, c.ScheduledAt, c.Settings, c.TotalRecipients, c.SentCount, c.FailedCount, c.EventID, c.Source, c.CreatedBy, c.CreatedAt, c.UpdatedAt)
	return err
}

func (r *CampaignRepository) GetByAccountID(ctx context.Context, accountID uuid.UUID) ([]*domain.Campaign, error) {
	rows, err := r.db.Query(ctx, `
		SELECT c.id, c.account_id, c.device_id, c.name, c.message_template, c.media_url, c.media_type,
			c.status, c.scheduled_at, c.started_at, c.completed_at, c.total_recipients, c.sent_count, c.failed_count,
			c.settings, c.event_id, c.source, c.created_by, c.started_by, c.created_at, c.updated_at,
			d.name as device_name, uc.email as created_by_name, us.email as started_by_name
		FROM campaigns c
		LEFT JOIN devices d ON d.id = c.device_id
		LEFT JOIN users uc ON uc.id = c.created_by
		LEFT JOIN users us ON us.id = c.started_by
		WHERE c.account_id = $1
		ORDER BY c.created_at DESC
		LIMIT 100
	`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var campaigns []*domain.Campaign
	for rows.Next() {
		camp := &domain.Campaign{}
		if err := rows.Scan(
			&camp.ID, &camp.AccountID, &camp.DeviceID, &camp.Name, &camp.MessageTemplate,
			&camp.MediaURL, &camp.MediaType, &camp.Status, &camp.ScheduledAt, &camp.StartedAt,
			&camp.CompletedAt, &camp.TotalRecipients, &camp.SentCount, &camp.FailedCount,
			&camp.Settings, &camp.EventID, &camp.Source, &camp.CreatedBy, &camp.StartedBy,
			&camp.CreatedAt, &camp.UpdatedAt, &camp.DeviceName, &camp.CreatedByName, &camp.StartedByName,
		); err != nil {
			return nil, err
		}
		campaigns = append(campaigns, camp)
	}
	return campaigns, nil
}

func (r *CampaignRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Campaign, error) {
	camp := &domain.Campaign{}
	err := r.db.QueryRow(ctx, `
		SELECT c.id, c.account_id, c.device_id, c.name, c.message_template, c.media_url, c.media_type,
			c.status, c.scheduled_at, c.started_at, c.completed_at, c.total_recipients, c.sent_count, c.failed_count,
			c.settings, c.event_id, c.source, c.created_by, c.started_by, c.created_at, c.updated_at,
			d.name as device_name, uc.email as created_by_name, us.email as started_by_name
		FROM campaigns c
		LEFT JOIN devices d ON d.id = c.device_id
		LEFT JOIN users uc ON uc.id = c.created_by
		LEFT JOIN users us ON us.id = c.started_by
		WHERE c.id = $1
	`, id).Scan(
		&camp.ID, &camp.AccountID, &camp.DeviceID, &camp.Name, &camp.MessageTemplate,
		&camp.MediaURL, &camp.MediaType, &camp.Status, &camp.ScheduledAt, &camp.StartedAt,
		&camp.CompletedAt, &camp.TotalRecipients, &camp.SentCount, &camp.FailedCount,
		&camp.Settings, &camp.EventID, &camp.Source, &camp.CreatedBy, &camp.StartedBy,
		&camp.CreatedAt, &camp.UpdatedAt, &camp.DeviceName, &camp.CreatedByName, &camp.StartedByName,
	)
	if err != nil {
		return nil, err
	}
	return camp, nil
}

var ErrCampaignConflict = errors.New("campaign changed; reload before updating")

func (r *CampaignRepository) Update(ctx context.Context, c *domain.Campaign) error {
	previousUpdatedAt := c.UpdatedAt
	updatedAt := time.Now().UTC().Truncate(time.Microsecond)
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(hashtextextended('storage-self-service:' || $1::text,0))`, c.AccountID); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `
		UPDATE campaigns SET name=$1, message_template=$2, media_url=$3, media_type=$4, status=$5,
			scheduled_at=$6, started_at=$7, completed_at=$8, total_recipients=$9, sent_count=$10,
			failed_count=$11, settings=$12, device_id=$13, started_by=$14, updated_at=$15
		WHERE id=$16 AND account_id=$17 AND updated_at=$18
	`, c.Name, c.MessageTemplate, c.MediaURL, c.MediaType, c.Status,
		c.ScheduledAt, c.StartedAt, c.CompletedAt, c.TotalRecipients, c.SentCount,
		c.FailedCount, c.Settings, c.DeviceID, c.StartedBy, updatedAt, c.ID, c.AccountID, previousUpdatedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrCampaignConflict
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	c.UpdatedAt = updatedAt
	return nil
}

func (r *CampaignRepository) Delete(ctx context.Context, id uuid.UUID) error {
	r.db.Exec(ctx, `DELETE FROM campaign_recipients WHERE campaign_id = $1`, id)
	_, err := r.db.Exec(ctx, `DELETE FROM campaigns WHERE id = $1`, id)
	return err
}

func (r *CampaignRepository) AddRecipients(ctx context.Context, recipients []*domain.CampaignRecipient) error {
	if len(recipients) == 0 {
		return nil
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var accountID uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT account_id FROM campaigns WHERE id=$1 FOR UPDATE`, recipients[0].CampaignID).Scan(&accountID); err != nil {
		return err
	}
	for _, rec := range recipients {
		if strings.HasSuffix(strings.ToLower(strings.TrimSpace(rec.JID)), "@g.us") {
			return fmt.Errorf("los grupos no son destinatarios de campañas")
		}
		if rec.CampaignID != recipients[0].CampaignID || rec.ContactID == nil {
			return fmt.Errorf("cada destinatario debe pertenecer a la campaña y tener un contacto")
		}
		var allowed bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM contacts c
				WHERE c.id=$1 AND c.account_id=$2 AND c.do_not_contact=FALSE AND c.is_group=FALSE
				  AND NOT EXISTS (
					SELECT 1 FROM contact_suppressions cs
					WHERE cs.account_id=c.account_id AND cs.active=TRUE
					  AND cs.normalized_value IN (LOWER(BTRIM(c.jid)), REGEXP_REPLACE(COALESCE(c.phone,''), '[^0-9]', '', 'g'))
				  )
			)
		`, *rec.ContactID, accountID).Scan(&allowed); err != nil {
			return err
		}
		if !allowed {
			return fmt.Errorf("el destinatario no es un contacto vigente y habilitado de la cuenta")
		}
		rec.ID = uuid.New()
		if rec.Status == "" {
			rec.Status = "pending"
		}
		metaJSON := []byte("{}")
		if rec.Metadata != nil {
			if b, err := json.Marshal(rec.Metadata); err == nil {
				metaJSON = b
			}
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO campaign_recipients (id, campaign_id, contact_id, jid, name, phone, status, metadata)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
			ON CONFLICT (campaign_id, contact_id) WHERE contact_id IS NOT NULL DO NOTHING
		`, rec.ID, rec.CampaignID, rec.ContactID, rec.JID, rec.Name, rec.Phone, rec.Status, metaJSON)
		if err != nil {
			return err
		}
	}
	// Update total count
	_, err = tx.Exec(ctx, `
		UPDATE campaigns SET total_recipients = (SELECT count(*) FROM campaign_recipients WHERE campaign_id = $1), updated_at = NOW()
		WHERE id = $1
	`, recipients[0].CampaignID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// AddRecipientsFromContactIDs resolves canonical Contact data and inserts all
// eligible recipients in one account-scoped statement. Contacts without a
// usable phone, groups, durable suppressions and do-not-contact records are
// excluded without blocking the rest of the batch.
func (r *CampaignRepository) AddRecipientsFromContactIDs(ctx context.Context, campaignID, accountID uuid.UUID, contactIDs []uuid.UUID) (CampaignContactRecipientResult, error) {
	result := CampaignContactRecipientResult{}
	seen := make(map[uuid.UUID]struct{}, len(contactIDs))
	uniqueIDs := make([]uuid.UUID, 0, len(contactIDs))
	for _, contactID := range contactIDs {
		if contactID == uuid.Nil {
			continue
		}
		if _, exists := seen[contactID]; exists {
			continue
		}
		seen[contactID] = struct{}{}
		uniqueIDs = append(uniqueIDs, contactID)
	}
	result.MatchedCount = len(uniqueIDs)

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return result, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := tx.QueryRow(ctx, `
		SELECT total_recipients
		FROM campaigns
		WHERE id=$1 AND account_id=$2 AND status IN ('draft','scheduled')
		FOR UPDATE
	`, campaignID, accountID).Scan(&result.TotalRecipients); err != nil {
		return result, err
	}

	if len(uniqueIDs) > 0 {
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*)
			FROM contacts c
			WHERE c.account_id=$1
			  AND c.id=ANY($2::uuid[])
			  AND c.is_group=FALSE
			  AND REGEXP_REPLACE(COALESCE(c.phone,''), '[^0-9]', '', 'g') <> ''
			  AND COALESCE(c.do_not_contact,FALSE)=FALSE
			  AND NOT EXISTS (
			    SELECT 1
			    FROM contact_suppressions cs
			    WHERE cs.account_id=c.account_id
			      AND cs.active=TRUE
			      AND cs.normalized_value IN (
			        LOWER(BTRIM(COALESCE(c.jid,''))),
			        REGEXP_REPLACE(COALESCE(c.phone,''), '[^0-9]', '', 'g')
			      )
			  )
		`, accountID, uniqueIDs).Scan(&result.EligibleCount); err != nil {
			return result, err
		}

		commandTag, err := tx.Exec(ctx, `
			INSERT INTO campaign_recipients (id, campaign_id, contact_id, jid, name, phone, status, metadata)
			SELECT gen_random_uuid(), $1, c.id,
			       COALESCE(
			         NULLIF(BTRIM(c.jid), ''),
			         REGEXP_REPLACE(COALESCE(c.phone,''), '[^0-9]', '', 'g') || '@s.whatsapp.net'
			       ),
			       COALESCE(
			         NULLIF(BTRIM(c.custom_name), ''),
			         NULLIF(BTRIM(CONCAT_WS(' ', c.name, c.last_name)), ''),
			         NULLIF(BTRIM(c.push_name), ''),
			         NULLIF(BTRIM(c.phone), ''),
			         c.jid
			       ),
			       c.phone,
			       'pending',
			       JSONB_STRIP_NULLS(JSONB_BUILD_OBJECT(
			         'nombre_corto', NULLIF(BTRIM(c.short_name), ''),
			         'empresa', NULLIF(BTRIM(c.company), '')
			       ))
			FROM contacts c
			WHERE c.account_id=$2
			  AND c.id=ANY($3::uuid[])
			  AND c.is_group=FALSE
			  AND REGEXP_REPLACE(COALESCE(c.phone,''), '[^0-9]', '', 'g') <> ''
			  AND COALESCE(c.do_not_contact,FALSE)=FALSE
			  AND NOT EXISTS (
			    SELECT 1
			    FROM contact_suppressions cs
			    WHERE cs.account_id=c.account_id
			      AND cs.active=TRUE
			      AND cs.normalized_value IN (
			        LOWER(BTRIM(COALESCE(c.jid,''))),
			        REGEXP_REPLACE(COALESCE(c.phone,''), '[^0-9]', '', 'g')
			      )
			  )
			ON CONFLICT (campaign_id, contact_id) WHERE contact_id IS NOT NULL DO NOTHING
		`, campaignID, accountID, uniqueIDs)
		if err != nil {
			return result, err
		}
		result.AddedCount = int(commandTag.RowsAffected())
	}

	if err := tx.QueryRow(ctx, `
		UPDATE campaigns
		SET total_recipients=(SELECT COUNT(*) FROM campaign_recipients WHERE campaign_id=$1),
		    updated_at=NOW()
		WHERE id=$1 AND account_id=$2
		RETURNING total_recipients
	`, campaignID, accountID).Scan(&result.TotalRecipients); err != nil {
		return result, err
	}
	result.ExcludedCount = result.MatchedCount - result.EligibleCount
	if result.ExcludedCount < 0 {
		result.ExcludedCount = 0
	}
	result.AlreadyPresentCount = result.EligibleCount - result.AddedCount
	if result.AlreadyPresentCount < 0 {
		result.AlreadyPresentCount = 0
	}
	if err := tx.Commit(ctx); err != nil {
		return result, err
	}
	return result, nil
}

func (r *CampaignRepository) GetRecipients(ctx context.Context, campaignID uuid.UUID) ([]*domain.CampaignRecipient, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, campaign_id, contact_id, jid, name, phone, status, sent_at, error_message, wait_time_ms, COALESCE(metadata, '{}')
		FROM campaign_recipients WHERE campaign_id = $1 ORDER BY sent_at ASC NULLS LAST, id
	`, campaignID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var recipients []*domain.CampaignRecipient
	for rows.Next() {
		rec := &domain.CampaignRecipient{}
		var metaJSON []byte
		if err := rows.Scan(&rec.ID, &rec.CampaignID, &rec.ContactID, &rec.JID, &rec.Name, &rec.Phone, &rec.Status, &rec.SentAt, &rec.ErrorMessage, &rec.WaitTimeMs, &metaJSON); err != nil {
			return nil, err
		}
		if len(metaJSON) > 2 {
			json.Unmarshal(metaJSON, &rec.Metadata)
		}
		recipients = append(recipients, rec)
	}
	return recipients, nil
}

func (r *CampaignRepository) GetRecipientByID(ctx context.Context, recipientID uuid.UUID) (*domain.CampaignRecipient, error) {
	rec := &domain.CampaignRecipient{}
	var metaJSON []byte
	err := r.db.QueryRow(ctx, `
		SELECT id, campaign_id, contact_id, jid, name, phone, status, sent_at, error_message, wait_time_ms, COALESCE(metadata, '{}')
		FROM campaign_recipients WHERE id = $1
	`, recipientID).Scan(&rec.ID, &rec.CampaignID, &rec.ContactID, &rec.JID, &rec.Name, &rec.Phone, &rec.Status, &rec.SentAt, &rec.ErrorMessage, &rec.WaitTimeMs, &metaJSON)
	if err != nil {
		return nil, err
	}
	if len(metaJSON) > 2 {
		json.Unmarshal(metaJSON, &rec.Metadata)
	}
	return rec, nil
}

func (r *CampaignRepository) GetNextPendingRecipient(ctx context.Context, campaignID uuid.UUID) (*domain.CampaignRecipient, error) {
	rec := &domain.CampaignRecipient{}
	var metaJSON []byte
	err := r.db.QueryRow(ctx, `
		SELECT id, campaign_id, contact_id, jid, name, phone, status, sent_at, error_message, wait_time_ms, COALESCE(metadata, '{}')
		FROM campaign_recipients WHERE campaign_id = $1 AND status = 'pending'
		ORDER BY id LIMIT 1
	`, campaignID).Scan(&rec.ID, &rec.CampaignID, &rec.ContactID, &rec.JID, &rec.Name, &rec.Phone, &rec.Status, &rec.SentAt, &rec.ErrorMessage, &rec.WaitTimeMs, &metaJSON)
	if err != nil {
		return nil, err
	}
	if len(metaJSON) > 2 {
		json.Unmarshal(metaJSON, &rec.Metadata)
	}
	return rec, nil
}

func (r *CampaignRepository) UpdateRecipientStatus(ctx context.Context, id uuid.UUID, status string, errMsg *string, waitTimeMs *int) error {
	if status == "sent" {
		now := time.Now()
		_, err := r.db.Exec(ctx, `
			UPDATE campaign_recipients SET status = $1, sent_at = $2, error_message = $3, wait_time_ms = $4 WHERE id = $5
		`, status, now, errMsg, waitTimeMs, id)
		return err
	}
	_, err := r.db.Exec(ctx, `
		UPDATE campaign_recipients SET status = $1, error_message = $2, wait_time_ms = $3 WHERE id = $4
	`, status, errMsg, waitTimeMs, id)
	return err
}

func (r *CampaignRepository) IncrementSentCount(ctx context.Context, campaignID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `UPDATE campaigns SET sent_count = sent_count + 1, updated_at = NOW() WHERE id = $1`, campaignID)
	return err
}

func (r *CampaignRepository) IncrementFailedCount(ctx context.Context, campaignID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `UPDATE campaigns SET failed_count = failed_count + 1, updated_at = NOW() WHERE id = $1`, campaignID)
	return err
}

func (r *CampaignRepository) DecrementFailedCount(ctx context.Context, campaignID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `UPDATE campaigns SET failed_count = GREATEST(failed_count - 1, 0), updated_at = NOW() WHERE id = $1`, campaignID)
	return err
}

func (r *CampaignRepository) DeleteRecipient(ctx context.Context, campaignID, recipientID uuid.UUID) error {
	result, err := r.db.Exec(ctx, `
		DELETE FROM campaign_recipients WHERE id = $1 AND campaign_id = $2 AND status = 'pending'
	`, recipientID, campaignID)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("recipient not found or already processed")
	}
	_, err = r.db.Exec(ctx, `
		UPDATE campaigns SET total_recipients = (SELECT count(*) FROM campaign_recipients WHERE campaign_id = $1), updated_at = NOW()
		WHERE id = $1
	`, campaignID)
	return err
}

func (r *CampaignRepository) UpdateRecipientData(ctx context.Context, campaignID, recipientID uuid.UUID, name *string, phone *string, metadata map[string]interface{}) (*domain.CampaignRecipient, error) {
	metaJSON, _ := json.Marshal(metadata)
	_, err := r.db.Exec(ctx, `
		UPDATE campaign_recipients SET name = $1, phone = $2, metadata = $3
		WHERE id = $4 AND campaign_id = $5 AND status = 'pending'
	`, name, phone, metaJSON, recipientID, campaignID)
	if err != nil {
		return nil, err
	}
	rec := &domain.CampaignRecipient{}
	err = r.db.QueryRow(ctx, `
		SELECT id, campaign_id, contact_id, jid, name, phone, status, sent_at, error_message, wait_time_ms, metadata
		FROM campaign_recipients WHERE id = $1
	`, recipientID).Scan(
		&rec.ID, &rec.CampaignID, &rec.ContactID, &rec.JID, &rec.Name, &rec.Phone,
		&rec.Status, &rec.SentAt, &rec.ErrorMessage, &rec.WaitTimeMs, &rec.Metadata,
	)
	if err != nil {
		return nil, err
	}
	return rec, nil
}

func (r *CampaignRepository) GetRunningCampaigns(ctx context.Context) ([]*domain.Campaign, error) {
	rows, err := r.db.Query(ctx, `
		SELECT c.id, c.account_id, c.device_id, c.name, c.message_template, c.media_url, c.media_type,
			c.status, c.scheduled_at, c.started_at, c.completed_at, c.total_recipients, c.sent_count, c.failed_count,
			c.settings, c.created_at, c.updated_at
		FROM campaigns c
		WHERE c.status IN ('running', 'scheduled')
		ORDER BY c.created_at
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var campaigns []*domain.Campaign
	for rows.Next() {
		camp := &domain.Campaign{}
		var deviceName *string
		if err := rows.Scan(
			&camp.ID, &camp.AccountID, &camp.DeviceID, &camp.Name, &camp.MessageTemplate,
			&camp.MediaURL, &camp.MediaType, &camp.Status, &camp.ScheduledAt, &camp.StartedAt,
			&camp.CompletedAt, &camp.TotalRecipients, &camp.SentCount, &camp.FailedCount,
			&camp.Settings, &camp.CreatedAt, &camp.UpdatedAt,
		); err != nil {
			return nil, err
		}
		camp.DeviceName = deviceName
		campaigns = append(campaigns, camp)
	}
	return campaigns, nil
}

// ============================================================
// EventRepository handles event data access
// ============================================================

type EventRepository struct {
	db *pgxpool.Pool
}

func (r *EventRepository) Create(ctx context.Context, e *domain.Event) error {
	e.ID = uuid.New()
	now := time.Now()
	e.CreatedAt = now
	e.UpdatedAt = now
	if e.Status == "" {
		e.Status = domain.EventStatusActive
	}
	if !domain.IsValidEventStatus(e.Status) {
		return fmt.Errorf("invalid event status %q", e.Status)
	}
	if e.Color == "" {
		e.Color = "#3b82f6"
	}
	if e.TagFormulaMode == "" {
		e.TagFormulaMode = "OR"
	}
	if e.TagFormulaType == "" {
		e.TagFormulaType = "simple"
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO events (id, account_id, folder_id, pipeline_id, name, description, event_date, event_end, location, status, color, tag_formula_mode, tag_formula, tag_formula_type, created_by, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)
	`, e.ID, e.AccountID, e.FolderID, e.PipelineID, e.Name, e.Description, e.EventDate, e.EventEnd, e.Location, e.Status, e.Color, e.TagFormulaMode, e.TagFormula, e.TagFormulaType, e.CreatedBy, e.CreatedAt, e.UpdatedAt)
	return err
}

func (r *EventRepository) GetByAccountID(ctx context.Context, accountID uuid.UUID, filter domain.EventFilter) ([]*domain.Event, int, error) {
	baseQuery, args := eventListConditions(accountID, filter)

	var total int
	if err := r.db.QueryRow(ctx, "SELECT COUNT(*) "+baseQuery, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	selectQuery := `SELECT id, account_id, folder_id, pipeline_id, name, description, event_date, event_end, location, status, color, tag_formula_mode, tag_formula, tag_formula_type, rule_revision, created_by, created_at, updated_at` + baseQuery + eventListOrder(filter)
	if filter.Limit > 0 {
		selectQuery += fmt.Sprintf(" LIMIT %d", filter.Limit)
		if filter.Offset > 0 {
			selectQuery += fmt.Sprintf(" OFFSET %d", filter.Offset)
		}
	}

	rows, err := r.db.Query(ctx, selectQuery, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var events []*domain.Event
	for rows.Next() {
		ev := &domain.Event{}
		if err := rows.Scan(&ev.ID, &ev.AccountID, &ev.FolderID, &ev.PipelineID, &ev.Name, &ev.Description, &ev.EventDate, &ev.EventEnd, &ev.Location, &ev.Status, &ev.Color, &ev.TagFormulaMode, &ev.TagFormula, &ev.TagFormulaType, &ev.RuleRevision, &ev.CreatedBy, &ev.CreatedAt, &ev.UpdatedAt); err != nil {
			return nil, 0, err
		}
		events = append(events, ev)
	}

	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	rows.Close()
	if err := r.hydrateEventSummaries(ctx, accountID, events); err != nil {
		return nil, 0, err
	}

	return events, total, nil
}

func (r *EventRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Event, error) {
	ev := &domain.Event{}
	err := r.db.QueryRow(ctx, `
		SELECT id, account_id, folder_id, pipeline_id, name, description, event_date, event_end, location, status, color, tag_formula_mode, tag_formula, tag_formula_type, rule_revision, created_by, created_at, updated_at
		FROM events WHERE id = $1
	`, id).Scan(&ev.ID, &ev.AccountID, &ev.FolderID, &ev.PipelineID, &ev.Name, &ev.Description, &ev.EventDate, &ev.EventEnd, &ev.Location, &ev.Status, &ev.Color, &ev.TagFormulaMode, &ev.TagFormula, &ev.TagFormulaType, &ev.RuleRevision, &ev.CreatedBy, &ev.CreatedAt, &ev.UpdatedAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	counts, total, _ := r.GetParticipantCounts(ctx, ev.ID)
	ev.ParticipantCounts = counts
	ev.TotalParticipants = total
	ev.StageCounts, _ = r.GetStageNameCounts(ctx, ev.ID)
	return ev, nil
}

func (r *EventRepository) Update(ctx context.Context, e *domain.Event) error {
	e.UpdatedAt = time.Now()
	if e.TagFormulaMode == "" {
		e.TagFormulaMode = "OR"
	}
	if e.TagFormulaType == "" {
		e.TagFormulaType = "simple"
	}
	// Rule fields are deliberately excluded. They are versioned and may only be
	// changed by SaveEventRule after a confirmed impact preview.
	result, err := r.db.Exec(ctx, `
		UPDATE events SET name=$1, description=$2, event_date=$3, event_end=$4, location=$5, status=$6, color=$7, pipeline_id=$8, updated_at=$9
		WHERE id=$10 AND account_id=$11 AND status=$6
	`, e.Name, e.Description, e.EventDate, e.EventEnd, e.Location, e.Status, e.Color, e.PipelineID, e.UpdatedAt, e.ID, e.AccountID)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return ErrEventStatusConflict
	}
	return nil
}

func (r *EventRepository) UpdateWithExpectedStatus(ctx context.Context, e *domain.Event, expectedStatus string) (bool, error) {
	if !domain.CanTransitionEventStatus(expectedStatus, e.Status) {
		return false, ErrEventStatusConflict
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	// Serialize lifecycle changes with rule/manual membership transactions. This
	// prevents a reconciler from committing after an event becomes terminal.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1::text))`, e.AccountID); err != nil {
		return false, err
	}
	var currentStatus string
	var currentUpdatedAt time.Time
	if err := tx.QueryRow(ctx, `SELECT status,updated_at FROM events WHERE id=$1 AND account_id=$2 FOR UPDATE`, e.ID, e.AccountID).Scan(&currentStatus, &currentUpdatedAt); err != nil {
		if err == pgx.ErrNoRows {
			return false, nil
		}
		return false, err
	}
	if currentStatus != expectedStatus {
		return false, nil
	}
	if !eventConfigurationMatches(e.ExpectedUpdatedAt, currentUpdatedAt) {
		return false, ErrEventConfigurationConflict
	}
	e.UpdatedAt = time.Now().UTC().Truncate(time.Microsecond)
	result, err := tx.Exec(ctx, `
		UPDATE events SET name=$1,description=$2,event_date=$3,event_end=$4,location=$5,status=$6,color=$7,pipeline_id=$8,updated_at=$9
		WHERE id=$10 AND account_id=$11 AND status=$12
	`, e.Name, e.Description, e.EventDate, e.EventEnd, e.Location, e.Status, e.Color, e.PipelineID, e.UpdatedAt, e.ID, e.AccountID, expectedStatus)
	if err != nil {
		return false, err
	}
	if result.RowsAffected() != 1 {
		return false, nil
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

func (r *EventRepository) Delete(ctx context.Context, accountID, id uuid.UUID) error {
	// Participants cascade. Both provenance FKs on interactions are SET NULL.
	_, err := r.db.Exec(ctx, `DELETE FROM events WHERE id = $1 AND account_id=$2`, id, accountID)
	return err
}

func (r *EventRepository) DuplicateWithStageConfig(ctx context.Context, sourceID, accountID uuid.UUID, createdBy *uuid.UUID) (*domain.Event, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	source := &domain.Event{}
	if err := tx.QueryRow(ctx, `
		SELECT id, account_id, pipeline_id, name, description, event_date, event_end, location, color
		FROM events
		WHERE id = $1 AND account_id = $2
	`, sourceID, accountID).Scan(&source.ID, &source.AccountID, &source.PipelineID, &source.Name, &source.Description, &source.EventDate, &source.EventEnd, &source.Location, &source.Color); err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}

	newPipelineID := uuid.New()
	pipelineName := "Etapas - Copia de " + source.Name
	pipelineDesc := "Pipeline duplicado desde " + source.Name
	if _, err := tx.Exec(ctx, `
		INSERT INTO event_pipelines (id, account_id, name, description, is_default, created_at, updated_at)
		VALUES ($1, $2, $3, $4, FALSE, NOW(), NOW())
	`, newPipelineID, accountID, pipelineName, pipelineDesc); err != nil {
		return nil, err
	}

	var sourceStages []struct {
		name     string
		color    string
		position int
	}
	if source.PipelineID != nil {
		rows, err := tx.Query(ctx, `
			SELECT name, color, position
			FROM event_pipeline_stages
			WHERE pipeline_id = $1
			ORDER BY position
		`, *source.PipelineID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var stage struct {
				name     string
				color    string
				position int
			}
			if err := rows.Scan(&stage.name, &stage.color, &stage.position); err != nil {
				rows.Close()
				return nil, err
			}
			sourceStages = append(sourceStages, stage)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	if len(sourceStages) == 0 {
		for i, stage := range defaultEventPipelineStages {
			sourceStages = append(sourceStages, struct {
				name     string
				color    string
				position int
			}{name: stage.name, color: stage.color, position: i})
		}
	}
	for i, stage := range sourceStages {
		position := stage.position
		if position < 0 {
			position = i
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO event_pipeline_stages (id, pipeline_id, name, color, position, created_at)
			VALUES ($1, $2, $3, $4, $5, NOW())
		`, uuid.New(), newPipelineID, stage.name, stage.color, position); err != nil {
			return nil, err
		}
	}

	duplicate := &domain.Event{
		ID:             uuid.New(),
		AccountID:      accountID,
		PipelineID:     &newPipelineID,
		Name:           "Copia de " + source.Name,
		Description:    source.Description,
		EventDate:      source.EventDate,
		EventEnd:       source.EventEnd,
		Location:       source.Location,
		Status:         domain.EventStatusDraft,
		Color:          source.Color,
		TagFormulaMode: "OR",
		TagFormulaType: "simple",
		CreatedBy:      createdBy,
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
	}
	if duplicate.Color == "" {
		duplicate.Color = "#3b82f6"
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO events (id, account_id, pipeline_id, name, description, event_date, event_end, location, status, color, tag_formula_mode, tag_formula, tag_formula_type, created_by, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'',$12,$13,$14,$15)
	`, duplicate.ID, duplicate.AccountID, duplicate.PipelineID, duplicate.Name, duplicate.Description, duplicate.EventDate, duplicate.EventEnd, duplicate.Location, duplicate.Status, duplicate.Color, duplicate.TagFormulaMode, duplicate.TagFormulaType, duplicate.CreatedBy, duplicate.CreatedAt, duplicate.UpdatedAt); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return duplicate, nil
}

func (r *EventRepository) GetParticipantCounts(ctx context.Context, eventID uuid.UUID) (map[string]int, int, error) {
	rows, err := r.db.Query(ctx, `
		SELECT status, COUNT(*) FROM event_participants WHERE event_id = $1 AND membership_state='active' GROUP BY status
	`, eventID)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	counts := make(map[string]int)
	total := 0
	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return nil, 0, err
		}
		counts[status] = count
		total += count
	}
	return counts, total, nil
}

func (r *EventRepository) GetStageNameCounts(ctx context.Context, eventID uuid.UUID) (map[string]int, error) {
	rows, err := r.db.Query(ctx, `
		SELECT eps.name, COUNT(*) FROM event_participants ep
		JOIN event_pipeline_stages eps ON eps.id = ep.stage_id
		WHERE ep.event_id = $1 AND ep.membership_state='active' AND ep.stage_id IS NOT NULL
		GROUP BY eps.name
	`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := make(map[string]int)
	for rows.Next() {
		var name string
		var count int
		if err := rows.Scan(&name, &count); err != nil {
			return nil, err
		}
		counts[name] = count
	}
	return counts, nil
}

func (r *EventRepository) GetByContactID(ctx context.Context, accountID, contactID uuid.UUID) ([]*domain.Event, error) {
	rows, err := r.db.Query(ctx, `
		SELECT e.id, e.account_id, e.folder_id, e.pipeline_id, e.name, e.description, e.event_date, e.event_end, e.location, e.status, e.color, e.tag_formula_mode, e.tag_formula, e.tag_formula_type, e.rule_revision, e.created_by, e.created_at, e.updated_at
		FROM events e
		WHERE e.account_id = $1 AND EXISTS (
			SELECT 1 FROM event_participants ep JOIN contacts c ON c.id=ep.contact_id AND c.account_id=e.account_id
			WHERE ep.event_id=e.id AND ep.contact_id=$2 AND ep.membership_state='active')
		ORDER BY COALESCE(e.event_date, e.created_at) DESC
	`, accountID, contactID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var events []*domain.Event
	for rows.Next() {
		ev := &domain.Event{}
		if err := rows.Scan(&ev.ID, &ev.AccountID, &ev.FolderID, &ev.PipelineID, &ev.Name, &ev.Description, &ev.EventDate, &ev.EventEnd, &ev.Location, &ev.Status, &ev.Color, &ev.TagFormulaMode, &ev.TagFormula, &ev.TagFormulaType, &ev.RuleRevision, &ev.CreatedBy, &ev.CreatedAt, &ev.UpdatedAt); err != nil {
			return nil, err
		}
		events = append(events, ev)
	}
	return events, nil
}

// ============================================================
// EventTagSync — event_tags CRUD + reconciliation queries
// ============================================================

// EventTagEntry represents a tag configured on an event with its negate flag.
type EventTagEntry struct {
	Tag    *domain.Tag
	Negate bool
}

// GetEventTags returns the tags configured on an event with their negate flags.
func (r *EventRepository) GetEventTags(ctx context.Context, eventID uuid.UUID) ([]*domain.Tag, error) {
	rows, err := r.db.Query(ctx, `
		SELECT t.id, t.account_id, t.name, t.color, t.kommo_id, t.created_at, t.updated_at, et.negate
		FROM tags t JOIN event_tags et ON et.tag_id = t.id
		WHERE et.event_id = $1
		ORDER BY et.negate ASC, t.name
	`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tags []*domain.Tag
	for rows.Next() {
		t := &domain.Tag{}
		var negate bool
		if err := rows.Scan(&t.ID, &t.AccountID, &t.Name, &t.Color, &t.KommoID, &t.CreatedAt, &t.UpdatedAt, &negate); err != nil {
			return nil, err
		}
		if negate {
			t.Negate = true
		}
		tags = append(tags, t)
	}
	return tags, nil
}

// GetEventTagsBatch loads tags for multiple events in a single query
func (r *EventRepository) GetEventTagsBatch(ctx context.Context, eventIDs []uuid.UUID) (map[uuid.UUID][]*domain.Tag, error) {
	result := make(map[uuid.UUID][]*domain.Tag)
	if len(eventIDs) == 0 {
		return result, nil
	}
	rows, err := r.db.Query(ctx, `
		SELECT et.event_id, t.id, t.account_id, t.name, t.color, t.kommo_id, t.created_at, t.updated_at, et.negate
		FROM tags t JOIN event_tags et ON et.tag_id = t.id
		WHERE et.event_id = ANY($1)
		ORDER BY et.event_id, et.negate ASC, t.name
	`, eventIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var eid uuid.UUID
		t := &domain.Tag{}
		var negate bool
		if err := rows.Scan(&eid, &t.ID, &t.AccountID, &t.Name, &t.Color, &t.KommoID, &t.CreatedAt, &t.UpdatedAt, &negate); err != nil {
			return nil, err
		}
		if negate {
			t.Negate = true
		}
		result[eid] = append(result[eid], t)
	}
	return result, nil
}

// GetEventTagEntries returns include/exclude tag ID lists for an event.
func (r *EventRepository) GetEventTagEntries(ctx context.Context, eventID uuid.UUID) (includes []uuid.UUID, excludes []uuid.UUID, err error) {
	rows, err := r.db.Query(ctx, `SELECT tag_id, negate FROM event_tags WHERE event_id = $1`, eventID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var tid uuid.UUID
		var neg bool
		if err := rows.Scan(&tid, &neg); err != nil {
			return nil, nil, err
		}
		if neg {
			excludes = append(excludes, tid)
		} else {
			includes = append(includes, tid)
		}
	}
	return includes, excludes, nil
}

// FindActiveEventsByTagID returns active events that have a specific tag configured (include or exclude).
func (r *EventRepository) FindActiveEventsByTagID(ctx context.Context, tagID uuid.UUID) ([]*domain.Event, error) {
	rows, err := r.db.Query(ctx, `
		SELECT e.id, e.account_id, e.pipeline_id, e.name, e.status, e.tag_formula_mode, e.tag_formula, e.tag_formula_type
		FROM events e
		JOIN event_tags et ON et.event_id = e.id
		WHERE et.tag_id = $1 AND e.status = 'active'
	`, tagID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []*domain.Event
	for rows.Next() {
		ev := &domain.Event{}
		if err := rows.Scan(&ev.ID, &ev.AccountID, &ev.PipelineID, &ev.Name, &ev.Status, &ev.TagFormulaMode, &ev.TagFormula, &ev.TagFormulaType); err != nil {
			return nil, err
		}
		events = append(events, ev)
	}
	return events, nil
}

// GetActiveEventsWithTags returns all active events that have tags or an advanced formula configured.
func (r *EventRepository) GetActiveEventsWithTags(ctx context.Context) ([]struct {
	Event    *domain.Event
	Includes []uuid.UUID
	Excludes []uuid.UUID
}, error) {
	rows, err := r.db.Query(ctx, `
		SELECT e.id, e.account_id, e.pipeline_id, e.name, e.status, e.tag_formula_mode, e.tag_formula, e.tag_formula_type,
		       array_agg(et.tag_id) FILTER (WHERE et.negate = FALSE) AS include_ids,
		       array_agg(et.tag_id) FILTER (WHERE et.negate = TRUE) AS exclude_ids
		FROM events e
		LEFT JOIN event_tags et ON et.event_id = e.id
		WHERE e.status = 'active'
		  AND (et.event_id IS NOT NULL OR (e.tag_formula_type = 'advanced' AND e.tag_formula != ''))
		GROUP BY e.id, e.account_id, e.pipeline_id, e.name, e.status, e.tag_formula_mode, e.tag_formula, e.tag_formula_type
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type eventWithTags = struct {
		Event    *domain.Event
		Includes []uuid.UUID
		Excludes []uuid.UUID
	}
	var results []eventWithTags
	for rows.Next() {
		ev := &domain.Event{}
		var includes, excludes []uuid.UUID
		if err := rows.Scan(&ev.ID, &ev.AccountID, &ev.PipelineID, &ev.Name, &ev.Status, &ev.TagFormulaMode, &ev.TagFormula, &ev.TagFormulaType, &includes, &excludes); err != nil {
			return nil, err
		}
		results = append(results, eventWithTags{Event: ev, Includes: includes, Excludes: excludes})
	}
	return results, nil
}

// GetActiveAdvancedFormulaEvents returns all active events using advanced tag formulas.
// Used by the real-time hooks to check if a lead tag change affects any advanced-formula event.
func (r *EventRepository) GetActiveAdvancedFormulaEvents(ctx context.Context, accountID uuid.UUID) ([]*domain.Event, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, account_id, pipeline_id, name, status, tag_formula_mode, tag_formula, tag_formula_type
		FROM events
		WHERE account_id = $1 AND status = 'active' AND tag_formula_type = 'advanced' AND tag_formula != ''
	`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []*domain.Event
	for rows.Next() {
		ev := &domain.Event{}
		if err := rows.Scan(&ev.ID, &ev.AccountID, &ev.PipelineID, &ev.Name, &ev.Status, &ev.TagFormulaMode, &ev.TagFormula, &ev.TagFormulaType); err != nil {
			return nil, err
		}
		events = append(events, ev)
	}
	return events, nil
}

// GetLeadIDsByFormulaText executes a formula AST SQL query and returns matching lead IDs.
func (r *EventRepository) GetLeadIDsByFormulaText(ctx context.Context, sql string, args []interface{}) ([]uuid.UUID, error) {
	rows, err := r.db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// GetLeadTagNames returns the lowercase tag names for a lead (via its linked contact).
func (r *EventRepository) GetLeadTagNames(ctx context.Context, leadID uuid.UUID) ([]string, error) {
	rows, err := r.db.Query(ctx, `
		SELECT LOWER(t.name) FROM contact_tags ct JOIN tags t ON t.id = ct.tag_id JOIN leads l ON l.contact_id = ct.contact_id WHERE l.id = $1
	`, leadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, nil
}

// GetLeadIDsByTagFormula returns lead IDs matching a formula: (includes with mode AND/OR) minus (excludes).
func (r *EventRepository) GetLeadIDsByTagFormula(ctx context.Context, accountID uuid.UUID, mode string, includes []uuid.UUID, excludes []uuid.UUID) ([]uuid.UUID, error) {
	if len(includes) == 0 {
		return nil, nil
	}

	var query string
	args := []interface{}{accountID, includes}

	if mode == "AND" {
		// Leads must have ALL include tags
		query = `
			SELECT l.id AS lead_id
			FROM leads l
			JOIN contact_tags ct ON ct.contact_id = l.contact_id
			WHERE l.account_id = $1 AND l.is_archived = false AND l.is_blocked = false AND ct.tag_id = ANY($2)
			GROUP BY l.id
			HAVING COUNT(DISTINCT ct.tag_id) = $3
		`
		args = append(args, len(includes))
	} else {
		// OR mode: leads with ANY include tag
		query = `
			SELECT DISTINCT l.id AS lead_id
			FROM leads l
			JOIN contact_tags ct ON ct.contact_id = l.contact_id
			WHERE l.account_id = $1 AND l.is_archived = false AND l.is_blocked = false AND ct.tag_id = ANY($2)
		`
	}

	// Subtract excludes
	if len(excludes) > 0 {
		excArgNum := len(args) + 1
		query = `SELECT lead_id FROM (` + query + `) inc WHERE lead_id NOT IN (
			SELECT l2.id FROM leads l2 JOIN contact_tags ct2 ON ct2.contact_id = l2.contact_id WHERE ct2.tag_id = ANY($` + fmt.Sprintf("%d", excArgNum) + `)
		)`
		args = append(args, excludes)
	}

	rows, err := r.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// GetLeadIDsWithAnyTag returns lead IDs in an account that have at least one of the given tags.
// Kept for backward compatibility with HandleLeadTagAssigned/Removed.
func (r *EventRepository) GetLeadIDsWithAnyTag(ctx context.Context, accountID uuid.UUID, tagIDs []uuid.UUID) ([]uuid.UUID, error) {
	return r.GetLeadIDsByTagFormula(ctx, accountID, "OR", tagIDs, nil)
}

// GetAutoSyncParticipantLeadIDs returns lead_ids of participants created by auto_tag_sync.
func (r *EventRepository) GetAutoSyncParticipantLeadIDs(ctx context.Context, eventID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := r.db.Query(ctx, `
		SELECT lead_id FROM event_participants
		WHERE event_id = $1 AND auto_tag_sync = TRUE AND lead_id IS NOT NULL
	`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// BulkAddParticipantsFromLeads creates participants from lead data in batch.
// Returns the count of actually inserted participants.
func (r *EventRepository) BulkAddParticipantsFromLeads(ctx context.Context, eventID uuid.UUID, stageID *uuid.UUID, leadIDs []uuid.UUID) (int, error) {
	if len(leadIDs) == 0 {
		return 0, nil
	}
	tag, err := r.db.Exec(ctx, `
		INSERT INTO event_participants (id, event_id, lead_id, contact_id, stage_id, name, last_name, short_name, phone, email, age, status, auto_tag_sync, invited_at, created_at, updated_at)
		SELECT gen_random_uuid(), $1, l.id, l.contact_id, $3,
		       CASE WHEN l.contact_id IS NULL THEN COALESCE(l.name,'') ELSE COALESCE(c.custom_name,c.name,c.push_name,c.phone,c.jid,'') END,
		       COALESCE(CASE WHEN l.contact_id IS NULL THEN l.last_name ELSE c.last_name END,''),
		       COALESCE(CASE WHEN l.contact_id IS NULL THEN l.short_name ELSE c.short_name END,''),
		       COALESCE(CASE WHEN l.contact_id IS NULL THEN l.phone ELSE c.phone END,''),
		       COALESCE(CASE WHEN l.contact_id IS NULL THEN l.email ELSE c.email END,''),
		       COALESCE(CASE WHEN l.contact_id IS NULL THEN l.age ELSE c.age END,0),
		       'invited', TRUE, NOW(), NOW(), NOW()
		FROM events event_scope
		JOIN leads l ON l.account_id=event_scope.account_id
		LEFT JOIN contacts c ON c.id=l.contact_id AND c.account_id=event_scope.account_id
		WHERE event_scope.id=$1 AND l.id=ANY($2)
		AND NOT EXISTS (
			SELECT 1 FROM event_participants ep
			WHERE ep.event_id = $1 AND ep.lead_id = l.id
		)
		ON CONFLICT DO NOTHING
	`, eventID, leadIDs, stageID)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// RemoveAutoSyncParticipantsByLeadID is legacy compatibility. It never deletes
// history; active code reconciles by contact and rule instead.
func (r *EventRepository) RemoveAutoSyncParticipantsByLeadID(ctx context.Context, leadID uuid.UUID) (int, error) {
	tag, err := r.db.Exec(ctx, `
		UPDATE event_participants SET membership_state='inactive',membership_reason='legacy_rule_ineligible',membership_changed_at=NOW(),updated_at=NOW()
		WHERE lead_id = $1 AND auto_tag_sync = TRUE AND membership_state='active'
	`, leadID)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// RemoveAutoSyncParticipantsByLeadIDs is the batch legacy compatibility path.
func (r *EventRepository) RemoveAutoSyncParticipantsByLeadIDs(ctx context.Context, eventID uuid.UUID, leadIDs []uuid.UUID) (int, error) {
	if len(leadIDs) == 0 {
		return 0, nil
	}
	tag, err := r.db.Exec(ctx, `
		UPDATE event_participants SET membership_state='inactive',membership_reason='legacy_rule_ineligible',membership_changed_at=NOW(),updated_at=NOW()
		WHERE event_id = $1 AND lead_id = ANY($2) AND auto_tag_sync = TRUE AND membership_state='active'
	`, eventID, leadIDs)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// LeadHasAnyTag checks if a lead still has at least one of the given tags (via contact_tags).
func (r *EventRepository) LeadHasAnyTag(ctx context.Context, leadID uuid.UUID, tagIDs []uuid.UUID) (bool, error) {
	var exists bool
	err := r.db.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM contact_tags ct JOIN leads l ON l.contact_id = ct.contact_id WHERE l.id = $1 AND ct.tag_id = ANY($2))
	`, leadID, tagIDs).Scan(&exists)
	return exists, err
}

// LeadMatchesFormula checks if a lead matches a formula (mode AND/OR, includes, excludes).
func (r *EventRepository) LeadMatchesFormula(ctx context.Context, leadID uuid.UUID, mode string, includes []uuid.UUID, excludes []uuid.UUID) (bool, error) {
	// Check excludes first — if lead has any exclude tag, it doesn't match
	if len(excludes) > 0 {
		var hasExclude bool
		err := r.db.QueryRow(ctx, `
			SELECT EXISTS(SELECT 1 FROM contact_tags ct JOIN leads l ON l.contact_id = ct.contact_id WHERE l.id = $1 AND ct.tag_id = ANY($2))
		`, leadID, excludes).Scan(&hasExclude)
		if err != nil {
			return false, err
		}
		if hasExclude {
			return false, nil
		}
	}

	if len(includes) == 0 {
		return true, nil
	}

	if mode == "AND" {
		// Lead must have ALL include tags
		var cnt int
		err := r.db.QueryRow(ctx, `
			SELECT COUNT(DISTINCT ct.tag_id) FROM contact_tags ct JOIN leads l ON l.contact_id = ct.contact_id WHERE l.id = $1 AND ct.tag_id = ANY($2)
		`, leadID, includes).Scan(&cnt)
		if err != nil {
			return false, err
		}
		return cnt == len(includes), nil
	}
	// OR mode: lead has at least one include tag
	var exists bool
	err := r.db.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM contact_tags ct JOIN leads l ON l.contact_id = ct.contact_id WHERE l.id = $1 AND ct.tag_id = ANY($2))
	`, leadID, includes).Scan(&exists)
	return exists, err
}

// ParticipantExistsForLead checks if a lead already has a participant row in a given event.
func (r *EventRepository) ParticipantExistsForLead(ctx context.Context, eventID, leadID uuid.UUID) (bool, error) {
	var exists bool
	err := r.db.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM event_participants WHERE event_id = $1 AND lead_id = $2)
	`, eventID, leadID).Scan(&exists)
	return exists, err
}

// ============================================================
// EventFolderRepository handles event folder data access
// ============================================================

type EventFolderRepository struct {
	db *pgxpool.Pool
}

func (r *EventFolderRepository) Create(ctx context.Context, f *domain.EventFolder) error {
	f.ID = uuid.New()
	now := time.Now()
	f.CreatedAt = now
	f.UpdatedAt = now
	if f.Color == "" {
		f.Color = "#3b82f6"
	}
	if f.Icon == "" {
		f.Icon = "📁"
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO event_folders (id, account_id, parent_id, name, color, icon, position, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
	`, f.ID, f.AccountID, f.ParentID, f.Name, f.Color, f.Icon, f.Position, f.CreatedAt, f.UpdatedAt)
	return err
}

func (r *EventFolderRepository) GetByAccountID(ctx context.Context, accountID uuid.UUID) ([]*domain.EventFolder, error) {
	rows, err := r.db.Query(ctx, `
		SELECT ef.id, ef.account_id, ef.parent_id, ef.name, ef.color, ef.icon, ef.position, ef.created_at, ef.updated_at,
		       COUNT(e.id) AS event_count
		FROM event_folders ef
		LEFT JOIN events e ON e.folder_id = ef.id
		WHERE ef.account_id = $1
		GROUP BY ef.id
		ORDER BY ef.position, ef.name
	`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var folders []*domain.EventFolder
	for rows.Next() {
		f := &domain.EventFolder{}
		if err := rows.Scan(&f.ID, &f.AccountID, &f.ParentID, &f.Name, &f.Color, &f.Icon, &f.Position, &f.CreatedAt, &f.UpdatedAt, &f.EventCount); err != nil {
			return nil, err
		}
		folders = append(folders, f)
	}
	return folders, nil
}

func (r *EventFolderRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.EventFolder, error) {
	f := &domain.EventFolder{}
	err := r.db.QueryRow(ctx, `
		SELECT id, account_id, parent_id, name, color, icon, position, created_at, updated_at
		FROM event_folders WHERE id = $1
	`, id).Scan(&f.ID, &f.AccountID, &f.ParentID, &f.Name, &f.Color, &f.Icon, &f.Position, &f.CreatedAt, &f.UpdatedAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return f, err
}

func (r *EventFolderRepository) Update(ctx context.Context, f *domain.EventFolder) error {
	f.UpdatedAt = time.Now()
	_, err := r.db.Exec(ctx, `
		UPDATE event_folders SET name=$1, color=$2, icon=$3, position=$4, updated_at=$5 WHERE id=$6
	`, f.Name, f.Color, f.Icon, f.Position, f.UpdatedAt, f.ID)
	return err
}

func (r *EventFolderRepository) Delete(ctx context.Context, id uuid.UUID) error {
	// Determine parent so we can re-home children and events
	var parentID *uuid.UUID
	_ = r.db.QueryRow(ctx, `SELECT parent_id FROM event_folders WHERE id = $1`, id).Scan(&parentID)
	// Move events in this folder to parent (or root)
	_, _ = r.db.Exec(ctx, `UPDATE events SET folder_id = $1 WHERE folder_id = $2`, parentID, id)
	// Move sub-folders to parent
	_, _ = r.db.Exec(ctx, `UPDATE event_folders SET parent_id = $1 WHERE parent_id = $2`, parentID, id)
	_, err := r.db.Exec(ctx, `DELETE FROM event_folders WHERE id = $1`, id)
	return err
}

func (r *EventFolderRepository) MoveEvent(ctx context.Context, eventID uuid.UUID, folderID *uuid.UUID) error {
	_, err := r.db.Exec(ctx, `UPDATE events SET folder_id = $1, updated_at = NOW() WHERE id = $2`, folderID, eventID)
	return err
}

// ============================================================
// EventPipelineRepository handles event pipeline data access
// ============================================================

type EventPipelineRepository struct {
	db *pgxpool.Pool
}

type EventStageLayoutStage struct {
	ID       *uuid.UUID
	Name     string
	Color    string
	Position int
}

type EventStageLayoutDeletion struct {
	ID            uuid.UUID
	MoveToStageID uuid.UUID
}

var defaultEventPipelineStages = []struct {
	name  string
	color string
}{
	{"Registrados", "#3b82f6"},
	{"Confirmados", "#10b981"},
	{"Asistentes", "#059669"},
	{"Interesados", "#8b5cf6"},
	{"Contactados", "#eab308"},
	{"Declinados", "#ef4444"},
	{"Pre inscritos", "#f59e0b"},
	{"Inscrito", "#6366f1"},
}

func (r *EventPipelineRepository) Create(ctx context.Context, p *domain.EventPipeline) error {
	p.ID = uuid.New()
	now := time.Now()
	p.CreatedAt = now
	p.UpdatedAt = now
	_, err := r.db.Exec(ctx, `
		INSERT INTO event_pipelines (id, account_id, name, description, is_default, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
	`, p.ID, p.AccountID, p.Name, p.Description, p.IsDefault, p.CreatedAt, p.UpdatedAt)
	return err
}

func (r *EventPipelineRepository) EnsureDefaultByAccountID(ctx context.Context, accountID uuid.UUID) (*domain.EventPipeline, error) {
	pipeline, err := r.GetDefaultByAccountID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if pipeline == nil {
		desc := "Pipeline por defecto para eventos"
		pipeline = &domain.EventPipeline{
			AccountID:   accountID,
			Name:        "Pipeline por Defecto",
			Description: &desc,
			IsDefault:   true,
			CreatedAt:   time.Now(),
			UpdatedAt:   time.Now(),
		}
		if err := r.Create(ctx, pipeline); err != nil {
			return nil, err
		}
	}

	_, _ = r.db.Exec(ctx, `
		UPDATE event_pipeline_stages
		SET name = 'Pre inscritos'
		WHERE pipeline_id = $1 AND name = 'Pre inscrito'
	`, pipeline.ID)

	var maxPos int
	_ = r.db.QueryRow(ctx, `SELECT COALESCE(MAX(position), -1) FROM event_pipeline_stages WHERE pipeline_id = $1`, pipeline.ID).Scan(&maxPos)
	for _, stage := range defaultEventPipelineStages {
		var exists bool
		err := r.db.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM event_pipeline_stages
				WHERE pipeline_id = $1 AND LOWER(name) = LOWER($2)
			)
		`, pipeline.ID, stage.name).Scan(&exists)
		if err != nil {
			return nil, err
		}
		if exists {
			continue
		}
		maxPos++
		_, err = r.db.Exec(ctx, `
			INSERT INTO event_pipeline_stages (pipeline_id, name, color, position)
			VALUES ($1, $2, $3, $4)
		`, pipeline.ID, stage.name, stage.color, maxPos)
		if err != nil {
			return nil, err
		}
	}
	return r.GetByID(ctx, pipeline.ID)
}

func (r *EventPipelineRepository) GetByAccountID(ctx context.Context, accountID uuid.UUID) ([]*domain.EventPipeline, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, account_id, name, description, is_default, created_at, updated_at
		FROM event_pipelines WHERE account_id = $1
		ORDER BY is_default DESC, name
	`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var pipelines []*domain.EventPipeline
	for rows.Next() {
		p := &domain.EventPipeline{}
		if err := rows.Scan(&p.ID, &p.AccountID, &p.Name, &p.Description, &p.IsDefault, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		// Load stages
		stageRows, err := r.db.Query(ctx, `
			SELECT id, pipeline_id, name, color, position, created_at
			FROM event_pipeline_stages WHERE pipeline_id = $1
			ORDER BY position
		`, p.ID)
		if err == nil {
			for stageRows.Next() {
				s := &domain.EventPipelineStage{}
				if err := stageRows.Scan(&s.ID, &s.PipelineID, &s.Name, &s.Color, &s.Position, &s.CreatedAt); err == nil {
					p.Stages = append(p.Stages, s)
				}
			}
			stageRows.Close()
		}
		if p.Stages == nil {
			p.Stages = make([]*domain.EventPipelineStage, 0)
		}
		pipelines = append(pipelines, p)
	}
	return pipelines, nil
}

func (r *EventPipelineRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.EventPipeline, error) {
	p := &domain.EventPipeline{}
	err := r.db.QueryRow(ctx, `
		SELECT id, account_id, name, description, is_default, created_at, updated_at
		FROM event_pipelines WHERE id = $1
	`, id).Scan(&p.ID, &p.AccountID, &p.Name, &p.Description, &p.IsDefault, &p.CreatedAt, &p.UpdatedAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// Load stages
	stageRows, err := r.db.Query(ctx, `
		SELECT id, pipeline_id, name, color, position, created_at
		FROM event_pipeline_stages WHERE pipeline_id = $1
		ORDER BY position
	`, p.ID)
	if err == nil {
		for stageRows.Next() {
			s := &domain.EventPipelineStage{}
			if err := stageRows.Scan(&s.ID, &s.PipelineID, &s.Name, &s.Color, &s.Position, &s.CreatedAt); err == nil {
				p.Stages = append(p.Stages, s)
			}
		}
		stageRows.Close()
	}
	if p.Stages == nil {
		p.Stages = make([]*domain.EventPipelineStage, 0)
	}
	return p, nil
}

func (r *EventPipelineRepository) GetDefaultByAccountID(ctx context.Context, accountID uuid.UUID) (*domain.EventPipeline, error) {
	p := &domain.EventPipeline{}
	err := r.db.QueryRow(ctx, `
		SELECT id, account_id, name, description, is_default, created_at, updated_at
		FROM event_pipelines WHERE account_id = $1 AND is_default = TRUE LIMIT 1
	`, accountID).Scan(&p.ID, &p.AccountID, &p.Name, &p.Description, &p.IsDefault, &p.CreatedAt, &p.UpdatedAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// Load stages
	stageRows, err := r.db.Query(ctx, `
		SELECT id, pipeline_id, name, color, position, created_at
		FROM event_pipeline_stages WHERE pipeline_id = $1
		ORDER BY position
	`, p.ID)
	if err == nil {
		for stageRows.Next() {
			s := &domain.EventPipelineStage{}
			if err := stageRows.Scan(&s.ID, &s.PipelineID, &s.Name, &s.Color, &s.Position, &s.CreatedAt); err == nil {
				p.Stages = append(p.Stages, s)
			}
		}
		stageRows.Close()
	}
	if p.Stages == nil {
		p.Stages = make([]*domain.EventPipelineStage, 0)
	}
	return p, nil
}

func (r *EventPipelineRepository) Update(ctx context.Context, p *domain.EventPipeline) error {
	p.UpdatedAt = time.Now()
	_, err := r.db.Exec(ctx, `
		UPDATE event_pipelines SET name=$1, description=$2, updated_at=$3 WHERE id=$4
	`, p.Name, p.Description, p.UpdatedAt, p.ID)
	return err
}

func (r *EventPipelineRepository) Delete(ctx context.Context, id uuid.UUID) error {
	_, err := r.db.Exec(ctx, `DELETE FROM event_pipelines WHERE id = $1`, id)
	return err
}

func (r *EventPipelineRepository) EnsureDedicatedForEvent(ctx context.Context, eventID, accountID, pipelineID uuid.UUID, eventName string) (uuid.UUID, map[uuid.UUID]uuid.UUID, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return uuid.Nil, nil, err
	}
	defer tx.Rollback(ctx)

	var pipelineName string
	var description *string
	var isDefault bool
	err = tx.QueryRow(ctx, `
		SELECT name, description, is_default
		FROM event_pipelines
		WHERE id = $1 AND account_id = $2
	`, pipelineID, accountID).Scan(&pipelineName, &description, &isDefault)
	if err != nil {
		return uuid.Nil, nil, err
	}

	var usageCount int
	if err := tx.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM events
		WHERE account_id = $1 AND pipeline_id = $2
	`, accountID, pipelineID).Scan(&usageCount); err != nil {
		return uuid.Nil, nil, err
	}

	if !isDefault && usageCount <= 1 {
		return pipelineID, map[uuid.UUID]uuid.UUID{}, tx.Commit(ctx)
	}

	newPipelineID := uuid.New()
	localDesc := "Pipeline local para " + eventName
	if description != nil && *description != "" {
		localDesc = *description
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO event_pipelines (id, account_id, name, description, is_default, created_at, updated_at)
		VALUES ($1, $2, $3, $4, FALSE, NOW(), NOW())
		RETURNING id
	`, newPipelineID, accountID, pipelineName+" - "+eventName, localDesc).Scan(&newPipelineID); err != nil {
		return uuid.Nil, nil, err
	}

	stageRows, err := tx.Query(ctx, `
		SELECT id, name, color, position
		FROM event_pipeline_stages
		WHERE pipeline_id = $1
		ORDER BY position
	`, pipelineID)
	if err != nil {
		return uuid.Nil, nil, err
	}
	type sourceStage struct {
		id       uuid.UUID
		name     string
		color    string
		position int
	}
	var sourceStages []sourceStage
	for stageRows.Next() {
		var stage sourceStage
		if err := stageRows.Scan(&stage.id, &stage.name, &stage.color, &stage.position); err != nil {
			stageRows.Close()
			return uuid.Nil, nil, err
		}
		sourceStages = append(sourceStages, stage)
	}
	stageRows.Close()
	if err := stageRows.Err(); err != nil {
		return uuid.Nil, nil, err
	}

	stageMap := make(map[uuid.UUID]uuid.UUID)
	for _, stage := range sourceStages {
		newStageID := uuid.New()
		stageMap[stage.id] = newStageID
		if _, err := tx.Exec(ctx, `
			INSERT INTO event_pipeline_stages (id, pipeline_id, name, color, position, created_at)
			VALUES ($1, $2, $3, $4, $5, NOW())
		`, newStageID, newPipelineID, stage.name, stage.color, stage.position); err != nil {
			return uuid.Nil, nil, err
		}
	}

	if len(stageMap) == 0 {
		for i, stage := range defaultEventPipelineStages {
			newStageID := uuid.New()
			if _, err := tx.Exec(ctx, `
				INSERT INTO event_pipeline_stages (id, pipeline_id, name, color, position, created_at)
				VALUES ($1, $2, $3, $4, $5, NOW())
			`, newStageID, newPipelineID, stage.name, stage.color, i); err != nil {
				return uuid.Nil, nil, err
			}
		}
	}

	for oldID, newID := range stageMap {
		if _, err := tx.Exec(ctx, `
			UPDATE event_participants
			SET stage_id = $1, updated_at = NOW()
			WHERE event_id = $2 AND stage_id = $3
		`, newID, eventID, oldID); err != nil {
			return uuid.Nil, nil, err
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE events
		SET pipeline_id = $1, updated_at = NOW()
		WHERE id = $2 AND account_id = $3
	`, newPipelineID, eventID, accountID); err != nil {
		return uuid.Nil, nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return uuid.Nil, nil, err
	}
	return newPipelineID, stageMap, nil
}

func (r *EventPipelineRepository) CreateStage(ctx context.Context, stage *domain.EventPipelineStage) error {
	stage.ID = uuid.New()
	stage.CreatedAt = time.Now()
	var maxPos *int
	_ = r.db.QueryRow(ctx, `SELECT MAX(position) FROM event_pipeline_stages WHERE pipeline_id = $1`, stage.PipelineID).Scan(&maxPos)
	if maxPos != nil {
		stage.Position = *maxPos + 1
	} else {
		stage.Position = 0
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO event_pipeline_stages (id, pipeline_id, name, color, position, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, stage.ID, stage.PipelineID, stage.Name, stage.Color, stage.Position, stage.CreatedAt)
	return err
}

func (r *EventPipelineRepository) UpdateStage(ctx context.Context, pipelineID, stageID uuid.UUID, name, color *string) (*domain.EventPipelineStage, error) {
	stage := &domain.EventPipelineStage{}
	err := r.db.QueryRow(ctx, `
		UPDATE event_pipeline_stages
		SET name = COALESCE($1, name), color = COALESCE($2, color)
		WHERE id = $3 AND pipeline_id = $4
		RETURNING id, pipeline_id, name, color, position, created_at
	`, name, color, stageID, pipelineID).Scan(&stage.ID, &stage.PipelineID, &stage.Name, &stage.Color, &stage.Position, &stage.CreatedAt)
	if err != nil {
		return nil, err
	}
	return stage, nil
}

func (r *EventPipelineRepository) DeleteStageForEvent(ctx context.Context, eventID, pipelineID, stageID uuid.UUID) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `
		UPDATE event_participants
		SET stage_id = NULL, updated_at = NOW()
		WHERE event_id = $1 AND stage_id = $2
	`, eventID, stageID); err != nil {
		return err
	}
	cmd, err := tx.Exec(ctx, `
		DELETE FROM event_pipeline_stages
		WHERE id = $1 AND pipeline_id = $2
	`, stageID, pipelineID)
	if err != nil {
		return err
	}
	if cmd.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return tx.Commit(ctx)
}

func (r *EventPipelineRepository) SaveStageLayoutForEvent(ctx context.Context, eventID, pipelineID uuid.UUID, stages []EventStageLayoutStage, deletions []EventStageLayoutDeletion) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	deleteSet := make(map[uuid.UUID]struct{}, len(deletions))
	for _, deletion := range deletions {
		deleteSet[deletion.ID] = struct{}{}
		var exists bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM event_pipeline_stages
				WHERE id = $1 AND pipeline_id = $2
			)
		`, deletion.ID, pipelineID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return pgx.ErrNoRows
		}
	}

	for _, deletion := range deletions {
		if deletion.MoveToStageID == uuid.Nil {
			return fmt.Errorf("move destination is required")
		}
		if deletion.MoveToStageID == deletion.ID {
			return fmt.Errorf("move destination cannot be the deleted stage")
		}
		if _, willDelete := deleteSet[deletion.MoveToStageID]; willDelete {
			return fmt.Errorf("move destination cannot be another deleted stage")
		}
		var destinationExists bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM event_pipeline_stages
				WHERE id = $1 AND pipeline_id = $2
			)
		`, deletion.MoveToStageID, pipelineID).Scan(&destinationExists); err != nil {
			return err
		}
		if !destinationExists {
			return fmt.Errorf("move destination stage not found")
		}
	}

	seenStageIDs := make(map[uuid.UUID]struct{})
	for i, stage := range stages {
		name := strings.TrimSpace(stage.Name)
		if name == "" {
			return fmt.Errorf("stage name is required")
		}
		color := strings.TrimSpace(stage.Color)
		if color == "" {
			color = "#6366f1"
		}
		position := stage.Position
		if position < 0 {
			position = i
		}

		if stage.ID == nil || *stage.ID == uuid.Nil {
			newID := uuid.New()
			if _, err := tx.Exec(ctx, `
				INSERT INTO event_pipeline_stages (id, pipeline_id, name, color, position, created_at)
				VALUES ($1, $2, $3, $4, $5, NOW())
			`, newID, pipelineID, name, color, position); err != nil {
				return err
			}
			seenStageIDs[newID] = struct{}{}
			continue
		}

		if _, willDelete := deleteSet[*stage.ID]; willDelete {
			return fmt.Errorf("deleted stage cannot remain in layout")
		}
		if _, seen := seenStageIDs[*stage.ID]; seen {
			return fmt.Errorf("duplicate stage in layout")
		}
		cmd, err := tx.Exec(ctx, `
			UPDATE event_pipeline_stages
			SET name = $1, color = $2, position = $3
			WHERE id = $4 AND pipeline_id = $5
		`, name, color, position, *stage.ID, pipelineID)
		if err != nil {
			return err
		}
		if cmd.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		seenStageIDs[*stage.ID] = struct{}{}
	}

	for _, deletion := range deletions {
		if _, err := tx.Exec(ctx, `
			UPDATE event_participants
			SET stage_id = $1, updated_at = NOW()
			WHERE event_id = $2 AND stage_id = $3
		`, deletion.MoveToStageID, eventID, deletion.ID); err != nil {
			return err
		}
		cmd, err := tx.Exec(ctx, `
			DELETE FROM event_pipeline_stages
			WHERE id = $1 AND pipeline_id = $2
		`, deletion.ID, pipelineID)
		if err != nil {
			return err
		}
		if cmd.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
	}

	return tx.Commit(ctx)
}

// ReplaceStages deletes all stages for a pipeline and inserts new ones
func (r *EventPipelineRepository) ReplaceStages(ctx context.Context, pipelineID uuid.UUID, stages []*domain.EventPipelineStage) error {
	_, err := r.db.Exec(ctx, `DELETE FROM event_pipeline_stages WHERE pipeline_id = $1`, pipelineID)
	if err != nil {
		return err
	}
	for i, s := range stages {
		s.ID = uuid.New()
		s.PipelineID = pipelineID
		s.Position = i
		s.CreatedAt = time.Now()
		_, err := r.db.Exec(ctx, `
			INSERT INTO event_pipeline_stages (id, pipeline_id, name, color, position, created_at)
			VALUES ($1,$2,$3,$4,$5,$6)
		`, s.ID, s.PipelineID, s.Name, s.Color, s.Position, s.CreatedAt)
		if err != nil {
			return err
		}
	}
	return nil
}

// GetStagesByPipelineID returns stages for a pipeline
func (r *EventPipelineRepository) GetStagesByPipelineID(ctx context.Context, pipelineID uuid.UUID) ([]*domain.EventPipelineStage, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, pipeline_id, name, color, position, created_at
		FROM event_pipeline_stages WHERE pipeline_id = $1
		ORDER BY position
	`, pipelineID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var stages []*domain.EventPipelineStage
	for rows.Next() {
		s := &domain.EventPipelineStage{}
		if err := rows.Scan(&s.ID, &s.PipelineID, &s.Name, &s.Color, &s.Position, &s.CreatedAt); err != nil {
			return nil, err
		}
		stages = append(stages, s)
	}
	return stages, nil
}

// GetParticipantCountsByStage returns counts per stage_id for an event
func (r *EventPipelineRepository) GetParticipantCountsByStage(ctx context.Context, eventID uuid.UUID) (map[uuid.UUID]int, int, error) {
	rows, err := r.db.Query(ctx, `
		SELECT stage_id, COUNT(*) FROM event_participants WHERE event_id = $1 AND membership_state='active' AND stage_id IS NOT NULL GROUP BY stage_id
	`, eventID)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	counts := make(map[uuid.UUID]int)
	total := 0
	for rows.Next() {
		var stageID uuid.UUID
		var count int
		if err := rows.Scan(&stageID, &count); err != nil {
			return nil, 0, err
		}
		counts[stageID] = count
		total += count
	}
	var noStageCount int
	_ = r.db.QueryRow(ctx, `SELECT COUNT(*) FROM event_participants WHERE event_id = $1 AND membership_state='active' AND stage_id IS NULL`, eventID).Scan(&noStageCount)
	total += noStageCount
	return counts, total, nil
}

// ============================================================
// ParticipantRepository handles event participant data access
// ============================================================

type ParticipantRepository struct {
	db *pgxpool.Pool
}

func (r *ParticipantRepository) Add(ctx context.Context, p *domain.EventParticipant) error {
	if p.ContactID == nil {
		return fmt.Errorf("participant contact_id is required")
	}
	var valid bool
	if err := r.db.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM events e JOIN contacts c ON c.id=$2 AND c.account_id=e.account_id
			WHERE e.id=$1
			  AND ($3::uuid IS NULL OR EXISTS (
				SELECT 1 FROM leads l WHERE l.id=$3 AND l.account_id=e.account_id AND l.contact_id=c.id
			  ))
			  AND ($4::uuid IS NULL OR EXISTS (
				SELECT 1 FROM event_pipeline_stages eps WHERE eps.id=$4 AND eps.pipeline_id=e.pipeline_id
			  ))
		)
	`, p.EventID, *p.ContactID, p.LeadID, p.StageID).Scan(&valid); err != nil {
		return err
	}
	if !valid {
		return fmt.Errorf("participant contact, lead or stage does not belong to event account")
	}
	// Contact is the source of truth for personal data. Snapshots are retained
	// only for legacy compatibility and exports, and are refreshed on writes.
	if err := r.db.QueryRow(ctx, `
		SELECT COALESCE(NULLIF(BTRIM(c.custom_name),''), NULLIF(BTRIM(c.name),''), NULLIF(BTRIM(c.push_name),''), NULLIF(BTRIM(c.phone),''), c.jid),
		       c.last_name, c.short_name, c.phone, c.email, c.age,
		       c.company, c.dni, c.birth_date, c.address, c.distrito, c.ocupacion
		FROM contacts c JOIN events e ON e.account_id=c.account_id
		WHERE c.id=$1 AND e.id=$2
	`, *p.ContactID, p.EventID).Scan(
		&p.Name, &p.LastName, &p.ShortName, &p.Phone, &p.Email, &p.Age,
		&p.Company, &p.DNI, &p.BirthDate, &p.Address, &p.Distrito, &p.Ocupacion,
	); err != nil {
		return fmt.Errorf("load participant contact: %w", err)
	}
	p.ID = uuid.New()
	now := time.Now()
	p.CreatedAt = now
	p.UpdatedAt = now
	if p.Status == "" {
		p.Status = domain.ParticipantStatusInvited
	}
	p.InvitedAt = &now
	if err := r.db.QueryRow(ctx, `
		INSERT INTO event_participants (id, event_id, contact_id, lead_id, stage_id, name, last_name, short_name, phone, email, age,
			company, dni, birth_date, address, distrito, ocupacion, status, notes, next_action, next_action_date, membership_state, membership_reason, membership_source, membership_changed_at, invited_at, created_at, updated_at)
		VALUES ($1,$2,$3,NULL,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,'active','','manual',NOW(),$21,$22,$23)
		ON CONFLICT (event_id,contact_id) WHERE contact_id IS NOT NULL DO UPDATE SET
			membership_state='active',membership_reason='',membership_source='manual',membership_changed_at=NOW(),updated_at=NOW()
		RETURNING id
	`, p.ID, p.EventID, p.ContactID, p.StageID, p.Name, p.LastName, p.ShortName, p.Phone, p.Email, p.Age,
		p.Company, p.DNI, p.BirthDate, p.Address, p.Distrito, p.Ocupacion, p.Status, p.Notes, p.NextAction, p.NextActionDate,
		p.InvitedAt, p.CreatedAt, p.UpdatedAt).Scan(&p.ID); err != nil {
		return err
	}
	// Tags are now derived from contact_tags via contact_id
	return nil
}

func (r *ParticipantRepository) BulkAdd(ctx context.Context, eventID uuid.UUID, participants []*domain.EventParticipant) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, p := range participants {
		p.EventID = eventID
		if p.ContactID == nil {
			return fmt.Errorf("participant contact_id is required")
		}
		status := p.Status
		if status == "" {
			status = domain.ParticipantStatusInvited
		}
		now := time.Now()
		if err := tx.QueryRow(ctx, `
			INSERT INTO event_participants (id,event_id,contact_id,stage_id,name,last_name,short_name,phone,email,age,company,dni,birth_date,address,distrito,ocupacion,status,membership_state,membership_reason,membership_source,membership_changed_at,invited_at,created_at,updated_at)
			SELECT gen_random_uuid(),e.id,c.id,$3,COALESCE(c.custom_name,c.name,c.push_name,c.phone,c.jid),c.last_name,c.short_name,c.phone,c.email,c.age,c.company,c.dni,c.birth_date,c.address,c.distrito,c.ocupacion,$4,'active','','manual',NOW(),$5,$5,$5
			FROM events e JOIN contacts c ON c.account_id=e.account_id
			WHERE e.id=$1 AND c.id=$2 AND c.is_group=FALSE
			  AND ($3::uuid IS NULL OR EXISTS(SELECT 1 FROM event_pipeline_stages eps WHERE eps.id=$3 AND eps.pipeline_id=e.pipeline_id))
			ON CONFLICT (event_id,contact_id) WHERE contact_id IS NOT NULL DO UPDATE SET membership_state='active',membership_reason='',membership_source='manual',membership_changed_at=NOW(),updated_at=NOW()
			RETURNING id
		`, eventID, *p.ContactID, p.StageID, status, now).Scan(&p.ID); err != nil {
			return err
		}
		p.Status = status
		p.InvitedAt = &now
	}
	return tx.Commit(ctx)
}

func (r *ParticipantRepository) GetByEventID(ctx context.Context, eventID uuid.UUID, search, statusFilter string, tagIDs []uuid.UUID, hasPhone *bool) ([]*domain.EventParticipant, error) {
	useDistinct := len(tagIDs) > 0
	selectClause := `SELECT p.id, p.event_id, p.contact_id, p.lead_id, p.stage_id,
		CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.name ELSE COALESCE(NULLIF(BTRIM(c.custom_name),''),NULLIF(BTRIM(c.name),''),NULLIF(BTRIM(c.push_name),''),NULLIF(BTRIM(c.phone),''),c.jid,'') END,
		CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.last_name ELSE c.last_name END,
		CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.short_name ELSE c.short_name END,
		CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.phone ELSE c.phone END,
		CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.email ELSE c.email END,
		CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.age ELSE c.age END,
		CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.company ELSE c.company END,
		CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.dni ELSE c.dni END,
		CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.birth_date ELSE c.birth_date END,
		CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.address ELSE c.address END,
		CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.distrito ELSE c.distrito END,
		CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.ocupacion ELSE c.ocupacion END,
		p.status, p.notes, p.next_action, p.next_action_date, p.invited_at, p.confirmed_at, p.attended_at, p.auto_tag_sync, p.membership_state, p.membership_reason, p.membership_source, p.membership_changed_at, p.created_at, p.updated_at,
		eps.name AS stage_name, eps.color AS stage_color, l.pipeline_id AS lead_pipeline_id, l.stage_id AS lead_stage_id, ps.name AS lead_stage_name, ps.color AS lead_stage_color,
		COALESCE(l.is_archived,false) AS is_archived,
		CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN COALESCE(l.is_blocked,false) ELSE COALESCE(c.do_not_contact,false) END AS is_blocked`
	if useDistinct {
		selectClause = strings.Replace(selectClause, "SELECT ", "SELECT DISTINCT ", 1)
	}
	query := selectClause + ` FROM event_participants p JOIN events e ON e.id=p.event_id LEFT JOIN leads l ON l.id=p.lead_id AND l.account_id=e.account_id LEFT JOIN contacts c ON c.id=COALESCE(p.contact_id,l.contact_id) AND c.account_id=e.account_id LEFT JOIN event_pipeline_stages eps ON eps.id=p.stage_id AND eps.pipeline_id=e.pipeline_id LEFT JOIN pipeline_stages ps ON ps.id=l.stage_id AND ps.pipeline_id=l.pipeline_id`
	args := []interface{}{eventID}
	argNum := 2

	if useDistinct {
		query += ` JOIN contact_tags ct ON ct.contact_id=COALESCE(p.contact_id,l.contact_id)`
	}
	query += ` WHERE p.event_id = $1 AND p.membership_state='active'`

	if statusFilter != "" {
		// Check if it's a UUID (stage_id filter) or a status string
		if _, err := uuid.Parse(statusFilter); err == nil {
			query += fmt.Sprintf(" AND p.stage_id = $%d", argNum)
		} else {
			query += fmt.Sprintf(" AND p.status = $%d", argNum)
		}
		args = append(args, statusFilter)
		argNum++
	}
	if search != "" {
		query += fmt.Sprintf(` AND (
			CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN COALESCE(p.name,'') ELSE COALESCE(c.custom_name,c.name,c.push_name,c.phone,c.jid,'') END ILIKE $%d
			OR CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN COALESCE(p.last_name,'') ELSE COALESCE(c.last_name,'') END ILIKE $%d
			OR CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN COALESCE(p.phone,'') ELSE COALESCE(c.phone,'') END ILIKE $%d
			OR CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN COALESCE(p.email,'') ELSE COALESCE(c.email,'') END ILIKE $%d
		)`, argNum, argNum, argNum, argNum)
		args = append(args, "%"+search+"%")
		argNum++
	}
	if useDistinct {
		placeholders := ""
		for i, tid := range tagIDs {
			if i > 0 {
				placeholders += ","
			}
			placeholders += fmt.Sprintf("$%d", argNum)
			args = append(args, tid)
			argNum++
		}
		query += fmt.Sprintf(" AND ct.tag_id IN (%s)", placeholders)
	}
	if hasPhone != nil && *hasPhone {
		query += " AND NULLIF(BTRIM(CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN COALESCE(p.phone,'') ELSE COALESCE(c.phone,'') END),'') IS NOT NULL"
	}
	query += " ORDER BY p.next_action_date ASC NULLS LAST, CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.name ELSE COALESCE(c.custom_name,c.name,c.push_name,c.phone,c.jid,'') END ASC"

	rows, err := r.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var participants []*domain.EventParticipant
	for rows.Next() {
		p := &domain.EventParticipant{}
		if err := rows.Scan(&p.ID, &p.EventID, &p.ContactID, &p.LeadID, &p.StageID, &p.Name, &p.LastName, &p.ShortName, &p.Phone, &p.Email, &p.Age,
			&p.Company, &p.DNI, &p.BirthDate, &p.Address, &p.Distrito, &p.Ocupacion,
			&p.Status, &p.Notes, &p.NextAction, &p.NextActionDate, &p.InvitedAt, &p.ConfirmedAt, &p.AttendedAt, &p.AutoTagSync, &p.MembershipState, &p.MembershipReason, &p.MembershipSource, &p.MembershipChangedAt, &p.CreatedAt, &p.UpdatedAt,
			&p.StageName, &p.StageColor, &p.LeadPipelineID, &p.LeadStageID, &p.LeadStageName, &p.LeadStageColor, &p.IsArchived, &p.IsBlocked); err != nil {
			return nil, err
		}
		participants = append(participants, p)
	}

	// Load tags for each participant from contact_tags (via contact_id)
	for _, p := range participants {
		if p.ContactID == nil {
			p.Tags = make([]*domain.Tag, 0)
			continue
		}
		tags, err := r.db.Query(ctx, `
			SELECT t.id, t.account_id, t.name, t.color, t.created_at
			FROM tags t
			JOIN contact_tags ct ON ct.tag_id = t.id
			WHERE ct.contact_id = $1
		`, *p.ContactID)
		if err == nil {
			defer tags.Close()
			for tags.Next() {
				tag := &domain.Tag{}
				if err := tags.Scan(&tag.ID, &tag.AccountID, &tag.Name, &tag.Color, &tag.CreatedAt); err == nil {
					p.Tags = append(p.Tags, tag)
				}
			}
		}
		if p.Tags == nil {
			p.Tags = make([]*domain.Tag, 0)
		}
	}

	return participants, nil
}

func (r *ParticipantRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.EventParticipant, error) {
	p := &domain.EventParticipant{}
	err := r.db.QueryRow(ctx, `
		SELECT p.id, p.event_id, p.contact_id, p.lead_id, p.stage_id,
		       CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.name ELSE COALESCE(NULLIF(BTRIM(c.custom_name),''),NULLIF(BTRIM(c.name),''),NULLIF(BTRIM(c.push_name),''),NULLIF(BTRIM(c.phone),''),c.jid,'') END,
		       CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.last_name ELSE c.last_name END,
		       CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.short_name ELSE c.short_name END,
		       CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.phone ELSE c.phone END,
		       CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.email ELSE c.email END,
		       CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.age ELSE c.age END,
		       CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.company ELSE c.company END,
		       CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.dni ELSE c.dni END,
		       CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.birth_date ELSE c.birth_date END,
		       CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.address ELSE c.address END,
		       CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.distrito ELSE c.distrito END,
		       CASE WHEN COALESCE(p.contact_id,l.contact_id) IS NULL THEN p.ocupacion ELSE c.ocupacion END,
		       p.status, p.notes, p.next_action, p.next_action_date, p.invited_at, p.confirmed_at, p.attended_at, p.auto_tag_sync, p.membership_state, p.membership_reason, p.membership_source, p.membership_changed_at, p.created_at, p.updated_at
		FROM event_participants p
		JOIN events e ON e.id=p.event_id
		LEFT JOIN leads l ON l.id=p.lead_id AND l.account_id=e.account_id
		LEFT JOIN contacts c ON c.id=COALESCE(p.contact_id,l.contact_id) AND c.account_id=e.account_id
		WHERE p.id = $1
	`, id).Scan(&p.ID, &p.EventID, &p.ContactID, &p.LeadID, &p.StageID, &p.Name, &p.LastName, &p.ShortName, &p.Phone, &p.Email, &p.Age, &p.Company, &p.DNI, &p.BirthDate, &p.Address, &p.Distrito, &p.Ocupacion, &p.Status, &p.Notes, &p.NextAction, &p.NextActionDate, &p.InvitedAt, &p.ConfirmedAt, &p.AttendedAt, &p.AutoTagSync, &p.MembershipState, &p.MembershipReason, &p.MembershipSource, &p.MembershipChangedAt, &p.CreatedAt, &p.UpdatedAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return p, err
}

// beginWritableEventParticipantMutation locks the event row before touching a
// participant. Lifecycle transitions lock the same row, so a mutation either
// commits before the event becomes terminal or observes the terminal state and
// fails without writing.
func (r *ParticipantRepository) beginWritableEventParticipantMutation(ctx context.Context, accountID, eventID uuid.UUID) (pgx.Tx, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	var eventStatus string
	if err := tx.QueryRow(ctx, `SELECT status FROM events WHERE id=$1 AND account_id=$2 FOR UPDATE`, eventID, accountID).Scan(&eventStatus); err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	if eventStatus == domain.EventStatusCompleted || eventStatus == domain.EventStatusCancelled {
		_ = tx.Rollback(ctx)
		return nil, ErrEventMembershipFrozen
	}
	return tx, nil
}

func ensureEventStageTx(ctx context.Context, tx pgx.Tx, accountID, eventID, stageID uuid.UUID) error {
	var valid bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1
			FROM events e
			JOIN event_pipeline_stages eps ON eps.pipeline_id=e.pipeline_id
			WHERE e.id=$1 AND e.account_id=$2 AND eps.id=$3
		)
	`, eventID, accountID, stageID).Scan(&valid); err != nil {
		return err
	}
	if !valid {
		return ErrEventStageMismatch
	}
	return nil
}

func finishEventParticipantMutation(ctx context.Context, tx pgx.Tx, affected, expected int64) (int64, error) {
	if affected != expected {
		return affected, ErrEventParticipantInactive
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return affected, nil
}

func (r *ParticipantRepository) UpdateStatus(ctx context.Context, accountID, eventID, id uuid.UUID, status string) (int64, error) {
	tx, err := r.beginWritableEventParticipantMutation(ctx, accountID, eventID)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	result, err := tx.Exec(ctx, `
		UPDATE event_participants
		SET status=$1,
			confirmed_at=CASE WHEN $1='confirmed' THEN NOW() ELSE confirmed_at END,
			attended_at=CASE WHEN $1='attended' THEN NOW() ELSE attended_at END,
			updated_at=NOW()
		WHERE id=$2 AND event_id=$3 AND membership_state='active'
	`, status, id, eventID)
	if err != nil {
		return 0, err
	}
	return finishEventParticipantMutation(ctx, tx, result.RowsAffected(), 1)
}

func (r *ParticipantRepository) BulkUpdateStatus(ctx context.Context, accountID, eventID uuid.UUID, ids []uuid.UUID, status string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	tx, err := r.beginWritableEventParticipantMutation(ctx, accountID, eventID)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	result, err := tx.Exec(ctx, `
		UPDATE event_participants
		SET status=$1,
			confirmed_at=CASE WHEN $1='confirmed' THEN NOW() ELSE confirmed_at END,
			attended_at=CASE WHEN $1='attended' THEN NOW() ELSE attended_at END,
			updated_at=NOW()
		WHERE event_id=$2 AND id=ANY($3::uuid[]) AND membership_state='active'
	`, status, eventID, ids)
	if err != nil {
		return 0, err
	}
	return finishEventParticipantMutation(ctx, tx, result.RowsAffected(), int64(len(ids)))
}

// UpdateStage updates a participant's stage after revalidating the stage
// against the event's current pipeline inside the same transaction.
func (r *ParticipantRepository) UpdateStage(ctx context.Context, accountID, eventID, id uuid.UUID, stageID *uuid.UUID) (int64, error) {
	tx, err := r.beginWritableEventParticipantMutation(ctx, accountID, eventID)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if stageID != nil {
		if err := ensureEventStageTx(ctx, tx, accountID, eventID, *stageID); err != nil {
			return 0, err
		}
	}
	result, err := tx.Exec(ctx, `UPDATE event_participants SET stage_id=$1,updated_at=NOW() WHERE id=$2 AND event_id=$3 AND membership_state='active'`, stageID, id, eventID)
	if err != nil {
		return 0, err
	}
	return finishEventParticipantMutation(ctx, tx, result.RowsAffected(), 1)
}

// BulkUpdateStage moves an exact participant set. Partial updates roll back.
func (r *ParticipantRepository) BulkUpdateStage(ctx context.Context, accountID, eventID uuid.UUID, ids []uuid.UUID, stageID *uuid.UUID) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	tx, err := r.beginWritableEventParticipantMutation(ctx, accountID, eventID)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if stageID != nil {
		if err := ensureEventStageTx(ctx, tx, accountID, eventID, *stageID); err != nil {
			return 0, err
		}
	}
	result, err := tx.Exec(ctx, `UPDATE event_participants SET stage_id=$1,updated_at=NOW() WHERE event_id=$2 AND id=ANY($3::uuid[]) AND membership_state='active'`, stageID, eventID, ids)
	if err != nil {
		return 0, err
	}
	return finishEventParticipantMutation(ctx, tx, result.RowsAffected(), int64(len(ids)))
}

func (r *ParticipantRepository) Update(ctx context.Context, expectedAccountID uuid.UUID, p *domain.EventParticipant) error {
	p.UpdatedAt = time.Now()
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var accountID uuid.UUID
	var eventStatus string
	if err := tx.QueryRow(ctx, `
		SELECT account_id,status
		FROM events
		WHERE id=$1 AND account_id=$2
		FOR UPDATE
	`, p.EventID, expectedAccountID).Scan(&accountID, &eventStatus); err != nil {
		return err
	}
	if eventStatus == domain.EventStatusCompleted || eventStatus == domain.EventStatusCancelled {
		return ErrEventMembershipFrozen
	}
	var contactID *uuid.UUID
	if err := tx.QueryRow(ctx, `
		SELECT contact_id
		FROM event_participants
		WHERE id=$1 AND event_id=$2 AND membership_state='active'
		FOR UPDATE
	`, p.ID, p.EventID).Scan(&contactID); err != nil {
		return err
	}
	if p.ContactID != nil {
		if contactID != nil && *contactID != *p.ContactID {
			return fmt.Errorf("participant is already linked to a different contact")
		}
		if contactID == nil {
			var contactValid bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM contacts WHERE id=$1 AND account_id=$2)`, *p.ContactID, accountID).Scan(&contactValid); err != nil {
				return err
			}
			if !contactValid {
				return fmt.Errorf("participant contact does not belong to event account")
			}
			if _, err := tx.Exec(ctx, `UPDATE event_participants SET contact_id=$1,updated_at=NOW() WHERE id=$2 AND event_id=$3`, *p.ContactID, p.ID, p.EventID); err != nil {
				return err
			}
			linkedContactID := *p.ContactID
			contactID = &linkedContactID
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE event_participants
		SET notes=$1, next_action=$2, next_action_date=$3, updated_at=$4
		WHERE id=$5
	`, p.Notes, p.NextAction, p.NextActionDate, p.UpdatedAt, p.ID); err != nil {
		return err
	}
	if contactID != nil && len(p.PersonalFieldChanges) > 0 {
		if p.PersonalFieldChanges["phone"] && p.Phone != nil {
			normalized, err := normalizeContactProfilePhone(*p.Phone)
			if err != nil {
				return err
			}
			p.Phone = &normalized
			if err := ensureContactProfilePhoneOwnershipTx(ctx, tx, accountID, *contactID, []string{normalized}); err != nil {
				return err
			}
		}
		result, err := tx.Exec(ctx, `
			UPDATE contacts SET
				custom_name=CASE WHEN $15 THEN NULLIF(BTRIM($1),'') ELSE custom_name END,
				name=CASE WHEN $15 THEN COALESCE(NULLIF(BTRIM($1),''),name) ELSE name END,
				last_name=CASE WHEN $16 THEN $2 ELSE last_name END,
				short_name=CASE WHEN $17 THEN $3 ELSE short_name END,
				phone=CASE WHEN $18 THEN $4 ELSE phone END,
				email=CASE WHEN $19 THEN $5 ELSE email END,
				age=CASE WHEN $20 THEN $6 ELSE age END,
				company=CASE WHEN $21 THEN $7 ELSE company END,
				dni=CASE WHEN $22 THEN $8 ELSE dni END,
				birth_date=CASE WHEN $23 THEN $9 ELSE birth_date END,
				address=CASE WHEN $24 THEN $10 ELSE address END,
				distrito=CASE WHEN $25 THEN $11 ELSE distrito END,
				ocupacion=CASE WHEN $26 THEN $12 ELSE ocupacion END,
				updated_at=NOW()
			WHERE id=$13 AND account_id=$14
		`, p.Name, p.LastName, p.ShortName, p.Phone, p.Email, p.Age, p.Company, p.DNI,
			p.BirthDate, p.Address, p.Distrito, p.Ocupacion, *contactID, accountID,
			p.PersonalFieldChanges["name"], p.PersonalFieldChanges["last_name"], p.PersonalFieldChanges["short_name"],
			p.PersonalFieldChanges["phone"], p.PersonalFieldChanges["email"], p.PersonalFieldChanges["age"],
			p.PersonalFieldChanges["company"], p.PersonalFieldChanges["dni"], p.PersonalFieldChanges["birth_date"],
			p.PersonalFieldChanges["address"], p.PersonalFieldChanges["distrito"], p.PersonalFieldChanges["ocupacion"])
		if err != nil {
			return err
		}
		if result.RowsAffected() != 1 {
			return fmt.Errorf("participant contact does not belong to event account")
		}
		if _, err := tx.Exec(ctx, `
			UPDATE leads SET
				name=NULL,last_name=NULL,short_name=NULL,phone=NULL,email=NULL,company=NULL,age=NULL,
				dni=NULL,birth_date=NULL,address=NULL,distrito=NULL,ocupacion=NULL,updated_at=NOW()
			WHERE account_id=$1 AND contact_id=$2
		`, accountID, *contactID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE event_participants ep SET
				name=COALESCE(NULLIF(BTRIM(c.custom_name),''),NULLIF(BTRIM(c.name),''),NULLIF(BTRIM(c.push_name),''),NULLIF(BTRIM(c.phone),''),c.jid),
				last_name=c.last_name, short_name=c.short_name, phone=c.phone, email=c.email, age=c.age,
				company=c.company, dni=c.dni, birth_date=c.birth_date, address=c.address, distrito=c.distrito, ocupacion=c.ocupacion,
				updated_at=NOW()
			FROM contacts c WHERE ep.contact_id=c.id AND c.id=$1 AND c.account_id=$2
		`, *contactID, accountID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE campaign_recipients cr SET
				name=COALESCE(NULLIF(BTRIM(c.custom_name),''),NULLIF(BTRIM(c.name),''),NULLIF(BTRIM(c.push_name),''),NULLIF(BTRIM(c.phone),''),c.jid),
				phone=c.phone,jid=c.jid
			FROM contacts c WHERE cr.contact_id=c.id AND c.id=$1 AND c.account_id=$2
		`, *contactID, accountID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// SyncToContact remains for compatibility with older service callers. Contact
// is the source of truth and updates must carry explicit field-presence data to
// Participant.Update, so an implicit full-profile write here would be unsafe.
func (r *ParticipantRepository) SyncToContact(ctx context.Context, p *domain.EventParticipant) error {
	return nil
}

func (r *ParticipantRepository) LinkContact(ctx context.Context, accountID, eventID, participantID, contactID uuid.UUID) error {
	tx, err := r.beginWritableEventParticipantMutation(ctx, accountID, eventID)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var contactValid bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM contacts WHERE id=$1 AND account_id=$2)`, contactID, accountID).Scan(&contactValid); err != nil {
		return err
	}
	if !contactValid {
		return fmt.Errorf("participant or contact not found in account")
	}
	// Only first-time ownership of a participant can claim unlinked notes.
	// Relinking a participant never moves existing history between contacts.
	if _, err := tx.Exec(ctx, `
		UPDATE interactions i
		SET contact_id=$4,source_label=CASE WHEN btrim(i.source_label)='' THEN 'Evento · '||e.name ELSE i.source_label END
		FROM event_participants ep JOIN events e ON e.id=ep.event_id
		WHERE i.account_id=$1 AND e.account_id=$1 AND e.id=$2 AND ep.id=$3
		  AND ep.contact_id IS NULL AND ep.lead_id IS NULL AND ep.membership_state='active'
		  AND i.participant_id=ep.id AND (i.event_id IS NULL OR i.event_id=e.id)
		  AND i.contact_id IS NULL AND i.lead_id IS NULL AND i.program_participant_id IS NULL
	`, accountID, eventID, participantID, contactID); err != nil {
		return err
	}
	result, err := tx.Exec(ctx, `UPDATE event_participants SET contact_id=$1,updated_at=NOW() WHERE id=$2 AND event_id=$3 AND membership_state='active'`, contactID, participantID, eventID)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return fmt.Errorf("participant or contact not found in account")
	}
	return tx.Commit(ctx)
}

func (r *ParticipantRepository) Delete(ctx context.Context, accountID, id uuid.UUID) error {
	_, err := r.db.Exec(ctx, `DELETE FROM event_participants ep USING events e WHERE ep.id=$1 AND e.id=ep.event_id AND e.account_id=$2`, id, accountID)
	return err
}

func (r *ParticipantRepository) GetUpcomingActions(ctx context.Context, accountID uuid.UUID, limit int) ([]*domain.EventParticipant, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := r.db.Query(ctx, `
		SELECT ep.id, ep.event_id, ep.contact_id, ep.lead_id, ep.stage_id,
		       CASE WHEN COALESCE(ep.contact_id,l.contact_id) IS NULL THEN ep.name ELSE COALESCE(NULLIF(BTRIM(c.custom_name),''),NULLIF(BTRIM(c.name),''),NULLIF(BTRIM(c.push_name),''),NULLIF(BTRIM(c.phone),''),c.jid,'') END,
		       CASE WHEN COALESCE(ep.contact_id,l.contact_id) IS NULL THEN ep.last_name ELSE c.last_name END,
		       CASE WHEN COALESCE(ep.contact_id,l.contact_id) IS NULL THEN ep.short_name ELSE c.short_name END,
		       CASE WHEN COALESCE(ep.contact_id,l.contact_id) IS NULL THEN ep.phone ELSE c.phone END,
		       CASE WHEN COALESCE(ep.contact_id,l.contact_id) IS NULL THEN ep.email ELSE c.email END,
		       CASE WHEN COALESCE(ep.contact_id,l.contact_id) IS NULL THEN ep.age ELSE c.age END,
		       ep.status, ep.notes, ep.next_action, ep.next_action_date, ep.invited_at, ep.confirmed_at, ep.attended_at,
		       ep.auto_tag_sync, ep.membership_state, ep.membership_reason, ep.membership_source, ep.membership_changed_at, ep.created_at, ep.updated_at
		FROM event_participants ep
		JOIN events e ON e.id = ep.event_id
		LEFT JOIN leads l ON l.id=ep.lead_id AND l.account_id=e.account_id
		LEFT JOIN contacts c ON c.id=COALESCE(ep.contact_id,l.contact_id) AND c.account_id=e.account_id
		WHERE e.account_id = $1 AND ep.membership_state='active' AND ep.next_action_date IS NOT NULL AND ep.status NOT IN ('attended','no_show','declined')
		ORDER BY ep.next_action_date ASC
		LIMIT $2
	`, accountID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var participants []*domain.EventParticipant
	for rows.Next() {
		p := &domain.EventParticipant{}
		if err := rows.Scan(&p.ID, &p.EventID, &p.ContactID, &p.LeadID, &p.StageID, &p.Name, &p.LastName, &p.ShortName, &p.Phone, &p.Email, &p.Age, &p.Status, &p.Notes, &p.NextAction, &p.NextActionDate, &p.InvitedAt, &p.ConfirmedAt, &p.AttendedAt, &p.AutoTagSync, &p.MembershipState, &p.MembershipReason, &p.MembershipSource, &p.MembershipChangedAt, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		participants = append(participants, p)
	}
	return participants, nil
}

// ============================================================
// InteractionRepository handles interaction data access
// ============================================================

type InteractionRepository struct {
	db *pgxpool.Pool
}

func (r *InteractionRepository) Create(ctx context.Context, i *domain.Interaction) error {
	i.ID = uuid.New()
	i.CreatedAt = time.Now()
	return r.db.QueryRow(ctx, `
		WITH inserted AS (
			INSERT INTO interactions (id, account_id, contact_id, lead_id, event_id, participant_id, type, direction, outcome, notes, next_action, next_action_date, created_by, created_at, program_id, program_session_id, program_participant_id, source_label)
			SELECT $1,$2,ct.id,
			       CASE WHEN $7::varchar='note' AND ct.id IS NOT NULL THEN NULL ELSE l.id END,
			       $5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,
			       CASE WHEN $18::text<>'' THEN $18 WHEN l.id IS NOT NULL THEN 'Oportunidad · ' || l.title ELSE '' END
			FROM (SELECT $3::uuid AS requested_contact,$4::uuid AS requested_lead) request
			LEFT JOIN leads l ON l.id=request.requested_lead AND l.account_id=$2
			LEFT JOIN contacts ct ON ct.id=COALESCE(request.requested_contact,l.contact_id) AND ct.account_id=$2
			WHERE (request.requested_lead IS NULL OR l.id IS NOT NULL AND (request.requested_contact IS NULL OR l.contact_id=request.requested_contact))
			  AND (COALESCE(request.requested_contact,l.contact_id) IS NULL OR ct.id IS NOT NULL)
			RETURNING id,created_by,contact_id,lead_id,source_label
		)
		SELECT inserted.id,inserted.contact_id,inserted.lead_id,inserted.source_label,
		       COALESCE(NULLIF(BTRIM(u.display_name), ''), NULLIF(BTRIM(u.username), ''), NULLIF(BTRIM(u.email), ''))
		FROM inserted
		LEFT JOIN users u ON u.id=inserted.created_by
	`, i.ID, i.AccountID, i.ContactID, i.LeadID, i.EventID, i.ParticipantID, i.Type, i.Direction, i.Outcome, i.Notes, i.NextAction, i.NextActionDate, i.CreatedBy, i.CreatedAt, i.ProgramID, i.ProgramSessionID, i.ProgramParticipantID, i.SourceLabel).Scan(&i.ID, &i.ContactID, &i.LeadID, &i.SourceLabel, &i.CreatedByName)
}

func (r *InteractionRepository) GetByParticipantID(ctx context.Context, accountID, participantID uuid.UUID) ([]*domain.Interaction, error) {
	rows, err := r.db.Query(ctx, `
		SELECT i.id, i.account_id, i.contact_id, i.lead_id, i.event_id, i.participant_id, i.type, i.direction, i.outcome, i.notes, i.next_action, i.next_action_date, i.created_by, i.created_at,
		       COALESCE(NULLIF(BTRIM(u.display_name), ''), NULLIF(BTRIM(u.username), ''), NULLIF(BTRIM(u.email), ''),i.transfer_author_name) AS created_by_name,
		       COALESCE(i.source_label, '')
		FROM interactions i
		LEFT JOIN users u ON u.id = i.created_by
		WHERE i.account_id = $1 AND i.participant_id = $2
		ORDER BY i.created_at DESC
	`, accountID, participantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var interactions []*domain.Interaction
	for rows.Next() {
		it := &domain.Interaction{}
		if err := rows.Scan(&it.ID, &it.AccountID, &it.ContactID, &it.LeadID, &it.EventID, &it.ParticipantID, &it.Type, &it.Direction, &it.Outcome, &it.Notes, &it.NextAction, &it.NextActionDate, &it.CreatedBy, &it.CreatedAt, &it.CreatedByName, &it.SourceLabel); err != nil {
			return nil, err
		}
		interactions = append(interactions, it)
	}
	return interactions, nil
}

func (r *InteractionRepository) GetByContactID(ctx context.Context, accountID, contactID uuid.UUID, limit, offset int) ([]*domain.Interaction, error) {
	return (&ContactProfileRepository{db: r.db}).ListObservations(ctx, accountID, contactID, limit, offset)
}

func (r *InteractionRepository) GetByEventID(ctx context.Context, accountID, eventID uuid.UUID, limit, offset int) ([]*domain.Interaction, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.db.Query(ctx, `
		SELECT i.id, i.account_id, i.contact_id, i.lead_id, i.event_id, i.participant_id, i.type, i.direction, i.outcome, i.notes, i.next_action, i.next_action_date, i.created_by, i.created_at,
		       COALESCE(NULLIF(BTRIM(u.display_name), ''), NULLIF(BTRIM(u.username), ''), NULLIF(BTRIM(u.email), ''),i.transfer_author_name) AS created_by_name,
		       COALESCE(i.source_label, '')
		FROM interactions i
		LEFT JOIN users u ON u.id = i.created_by
		WHERE i.account_id = $1 AND i.event_id = $2
		ORDER BY i.created_at DESC
		LIMIT $3 OFFSET $4
	`, accountID, eventID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var interactions []*domain.Interaction
	for rows.Next() {
		it := &domain.Interaction{}
		if err := rows.Scan(&it.ID, &it.AccountID, &it.ContactID, &it.LeadID, &it.EventID, &it.ParticipantID, &it.Type, &it.Direction, &it.Outcome, &it.Notes, &it.NextAction, &it.NextActionDate, &it.CreatedBy, &it.CreatedAt, &it.CreatedByName, &it.SourceLabel); err != nil {
			return nil, err
		}
		interactions = append(interactions, it)
	}
	return interactions, nil
}

func (r *InteractionRepository) GetLastByParticipantID(ctx context.Context, participantID uuid.UUID) (*domain.Interaction, error) {
	it := &domain.Interaction{}
	err := r.db.QueryRow(ctx, `
		SELECT id, account_id, contact_id, lead_id, event_id, participant_id, type, direction, outcome, notes, next_action, next_action_date, created_by, created_at
		FROM interactions WHERE participant_id = $1
		ORDER BY created_at DESC LIMIT 1
	`, participantID).Scan(&it.ID, &it.AccountID, &it.ContactID, &it.LeadID, &it.EventID, &it.ParticipantID, &it.Type, &it.Direction, &it.Outcome, &it.Notes, &it.NextAction, &it.NextActionDate, &it.CreatedBy, &it.CreatedAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return it, err
}

func (r *InteractionRepository) GetByLeadID(ctx context.Context, accountID, leadID uuid.UUID, limit, offset int) ([]*domain.Interaction, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.db.Query(ctx, observationProjectionSQL+`
		JOIN leads l ON l.id=$2 AND l.account_id=i.account_id
		WHERE i.account_id=$1 AND (i.contact_id=l.contact_id OR
			(i.contact_id IS NULL AND l.contact_id IS NULL AND i.lead_id=l.id))
		`+observationOrderSQL+` LIMIT $3 OFFSET $4`, accountID, leadID, min(limit, 200), max(offset, 0))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var interactions []*domain.Interaction
	for rows.Next() {
		item, err := scanObservation(rows, uuid.Nil, false)
		if err != nil {
			return nil, err
		}
		interactions = append(interactions, item)
	}
	return interactions, rows.Err()
}

func (r *InteractionRepository) Delete(ctx context.Context, accountID, id, userID uuid.UUID, isAdmin bool) error {
	cmd, err := r.db.Exec(ctx, `DELETE FROM interactions WHERE id=$1 AND account_id=$2 AND type='note' AND ($4 OR created_by=$3)`, id, accountID, userID, isAdmin)
	if err != nil {
		return err
	}
	if cmd.RowsAffected() != 1 {
		return ErrContactProfileObservationForbidden
	}
	return nil
}

// GetCallsByLeadID returns all call-type interactions for a lead, ordered by created_at ASC.
func (r *InteractionRepository) GetCallsByLeadID(ctx context.Context, leadID uuid.UUID) ([]*domain.Interaction, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, account_id, contact_id, lead_id, event_id, participant_id, type, direction, outcome, notes,
		       next_action, next_action_date, created_by, created_at, kommo_call_slot
		FROM interactions
		WHERE lead_id = $1 AND type = 'call'
		ORDER BY created_at ASC
	`, leadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var interactions []*domain.Interaction
	for rows.Next() {
		it := &domain.Interaction{}
		if err := rows.Scan(&it.ID, &it.AccountID, &it.ContactID, &it.LeadID, &it.EventID, &it.ParticipantID,
			&it.Type, &it.Direction, &it.Outcome, &it.Notes, &it.NextAction, &it.NextActionDate,
			&it.CreatedBy, &it.CreatedAt, &it.KommoCallSlot); err != nil {
			return nil, err
		}
		interactions = append(interactions, it)
	}
	return interactions, nil
}

// SavedStickerRepository handles saved sticker data access
type SavedStickerRepository struct {
	db *pgxpool.Pool
}

func (r *SavedStickerRepository) GetAll(ctx context.Context, accountID uuid.UUID) ([]string, error) {
	rows, err := r.db.Query(ctx, `
		SELECT media_url FROM saved_stickers
		WHERE account_id = $1
		ORDER BY created_at DESC
	`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var urls []string
	for rows.Next() {
		var url string
		if err := rows.Scan(&url); err != nil {
			return nil, err
		}
		urls = append(urls, url)
	}
	return urls, nil
}

func (r *SavedStickerRepository) Save(ctx context.Context, accountID uuid.UUID, mediaURL string) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO saved_stickers (account_id, media_url)
		VALUES ($1, $2)
		ON CONFLICT (account_id, media_url) DO NOTHING
	`, accountID, mediaURL)
	return err
}

func (r *SavedStickerRepository) Delete(ctx context.Context, accountID uuid.UUID, mediaURL string) error {
	_, err := r.db.Exec(ctx, `
		DELETE FROM saved_stickers
		WHERE account_id = $1 AND media_url = $2
	`, accountID, mediaURL)
	return err
}

// ReactionRepository handles message reaction data access
type ReactionRepository struct {
	db reactionDB
}

type reactionDB interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
}

func (r *ReactionRepository) Upsert(ctx context.Context, reaction *domain.MessageReaction) (bool, error) {
	err := r.db.QueryRow(ctx, `
		INSERT INTO message_reactions (account_id, chat_id, target_message_id, sender_jid, sender_name, emoji, is_from_me, timestamp)
		VALUES ($1, $2, $3,
			regexp_replace($4::text, '^([0-9]+)(\.[0-9]+)?:[0-9]+@(s\.whatsapp\.net)$', '\1@\3'),
			$5, $6, $7, $8)
		ON CONFLICT (account_id, chat_id, target_message_id, sender_jid) DO UPDATE SET
			emoji = EXCLUDED.emoji,
			sender_name = EXCLUDED.sender_name,
			is_from_me = EXCLUDED.is_from_me,
			timestamp = EXCLUDED.timestamp
		WHERE EXCLUDED.timestamp >= message_reactions.timestamp
		  AND (
			message_reactions.emoji IS DISTINCT FROM EXCLUDED.emoji
			OR message_reactions.is_from_me IS DISTINCT FROM EXCLUDED.is_from_me
		  )
		RETURNING id, created_at
	`, reaction.AccountID, reaction.ChatID, reaction.TargetMessageID, reaction.SenderJID, reaction.SenderName, reaction.Emoji, reaction.IsFromMe, reaction.Timestamp,
	).Scan(&reaction.ID, &reaction.CreatedAt)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (r *ReactionRepository) Delete(ctx context.Context, accountID, chatID uuid.UUID, targetMessageID, senderJID string, removalTimestamp time.Time) (bool, error) {
	result, err := r.db.Exec(ctx, `
		DELETE FROM message_reactions
		WHERE account_id = $1
		  AND chat_id IN(SELECT id FROM chats WHERE account_id=$1 AND (id=$2 OR canonical_chat_id=$2))
		  AND target_message_id = $3
		  AND sender_jid = regexp_replace($4::text, '^([0-9]+)(\.[0-9]+)?:[0-9]+@(s\.whatsapp\.net)$', '\1@\3')
		  AND timestamp <= $5
	`, accountID, chatID, targetMessageID, senderJID, removalTimestamp)
	if err != nil {
		return false, err
	}
	return result.RowsAffected() > 0, nil
}

// Reactions belong to the provider stanza. If two verified private copies
// have the same sender's reaction, keep the latest only, including in filters.
const conversationReactionsSQL = `
		SELECT DISTINCT ON (target_message_id,sender_jid)
		  id, account_id, chat_id, target_message_id, sender_jid, sender_name, emoji, is_from_me, timestamp, created_at
		FROM message_reactions
		WHERE account_id = $1 AND (chat_id = $2 OR (chat_id IN(SELECT id FROM chats WHERE account_id=$1 AND canonical_chat_id=$2)
		AND EXISTS(SELECT FROM messages m JOIN chats source ON source.account_id=m.account_id AND source.id=m.chat_id
		  WHERE m.account_id=$1 AND m.chat_id=message_reactions.chat_id AND m.message_id=message_reactions.target_message_id
		  AND (source.channel_key='whatsapp_web' OR NOT EXISTS(SELECT FROM whatsapp_message_aliases a WHERE a.account_id=m.account_id AND a.alias_message_id=m.id)))))`
const conversationReactionOrder = ` ORDER BY target_message_id,sender_jid,timestamp DESC,(chat_id=$2) DESC,id DESC`

func (r *ReactionRepository) GetByChatID(ctx context.Context, accountID, chatID uuid.UUID) ([]*domain.MessageReaction, error) {
	rows, err := r.db.Query(ctx, `SELECT * FROM (`+conversationReactionsSQL+conversationReactionOrder+`) visible ORDER BY timestamp,id`, accountID, chatID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var reactions []*domain.MessageReaction
	for rows.Next() {
		r := &domain.MessageReaction{}
		if err := rows.Scan(&r.ID, &r.AccountID, &r.ChatID, &r.TargetMessageID, &r.SenderJID, &r.SenderName, &r.Emoji, &r.IsFromMe, &r.Timestamp, &r.CreatedAt); err != nil {
			return nil, err
		}
		r.ChatID = chatID
		reactions = append(reactions, r)
	}
	return reactions, rows.Err()
}

// GetByChatMessageIDs keeps paginated history, search and quoted-context
// hydration bounded to the messages in the current projection.
func (r *ReactionRepository) GetByChatMessageIDs(ctx context.Context, accountID, chatID uuid.UUID, targetMessageIDs []string) ([]*domain.MessageReaction, error) {
	if len(targetMessageIDs) == 0 {
		return []*domain.MessageReaction{}, nil
	}
	rows, err := r.db.Query(ctx, `SELECT * FROM (`+conversationReactionsSQL+` AND target_message_id = ANY($3)`+conversationReactionOrder+`) visible ORDER BY timestamp,id`, accountID, chatID, targetMessageIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var reactions []*domain.MessageReaction
	for rows.Next() {
		reaction := &domain.MessageReaction{}
		if err := rows.Scan(&reaction.ID, &reaction.AccountID, &reaction.ChatID, &reaction.TargetMessageID, &reaction.SenderJID, &reaction.SenderName, &reaction.Emoji, &reaction.IsFromMe, &reaction.Timestamp, &reaction.CreatedAt); err != nil {
			return nil, err
		}
		reaction.ChatID = chatID
		reactions = append(reactions, reaction)
	}
	return reactions, rows.Err()
}

// PollRepository handles poll data access
type PollRepository struct {
	db *pgxpool.Pool
}

func (r *PollRepository) CreateOptions(ctx context.Context, messageID uuid.UUID, options []string) error {
	for _, opt := range options {
		_, err := r.db.Exec(ctx, `
			INSERT INTO poll_options (message_id, name) VALUES ($1, $2)
		`, messageID, opt)
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *PollRepository) GetOptions(ctx context.Context, messageID uuid.UUID) ([]*domain.PollOption, error) {
	return r.logicalOptions(ctx, messageID)
}

func (r *PollRepository) UpsertVote(ctx context.Context, vote *domain.PollVote) error {
	return r.db.QueryRow(ctx, `
		INSERT INTO poll_votes (message_id, voter_jid, selected_names, timestamp)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (message_id, voter_jid) DO UPDATE SET
			selected_names = EXCLUDED.selected_names, timestamp = EXCLUDED.timestamp
		RETURNING id
	`, vote.MessageID, vote.VoterJID, vote.SelectedNames, vote.Timestamp).Scan(&vote.ID)
}

func (r *PollRepository) RecalculateVoteCounts(ctx context.Context, messageID uuid.UUID) error {
	// Reset all counts to 0, then recalculate from votes
	_, err := r.db.Exec(ctx, `UPDATE poll_options SET vote_count = 0 WHERE message_id = $1`, messageID)
	if err != nil {
		return err
	}

	// For each vote, increment the count of selected options
	rows, err := r.db.Query(ctx, `SELECT selected_names FROM poll_votes WHERE message_id = $1`, messageID)
	if err != nil {
		return err
	}
	defer rows.Close()

	countMap := make(map[string]int)
	for rows.Next() {
		var names []string
		if err := rows.Scan(&names); err != nil {
			return err
		}
		for _, n := range names {
			countMap[n]++
		}
	}
	for name, count := range countMap {
		_, _ = r.db.Exec(ctx, `UPDATE poll_options SET vote_count = $1 WHERE message_id = $2 AND name = $3`, count, messageID, name)
	}
	return nil
}

func (r *PollRepository) GetVotes(ctx context.Context, messageID uuid.UUID) ([]*domain.PollVote, error) {
	return r.logicalVotes(ctx, messageID)
}

// CampaignAttachmentRepository handles campaign attachment operations
type CampaignAttachmentRepository struct {
	db *pgxpool.Pool
}

func (r *CampaignAttachmentRepository) CreateBatch(ctx context.Context, campaignID uuid.UUID, attachments []*domain.CampaignAttachment) error {
	if len(attachments) == 0 {
		return nil
	}
	for i, a := range attachments {
		a.ID = uuid.New()
		a.CampaignID = campaignID
		if a.Position == 0 {
			a.Position = i
		}
		a.CreatedAt = time.Now()
		_, err := r.db.Exec(ctx, `
			INSERT INTO campaign_attachments (id, campaign_id, media_url, media_type, caption, file_name, file_size, position, created_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		`, a.ID, a.CampaignID, a.MediaURL, a.MediaType, a.Caption, a.FileName, a.FileSize, a.Position, a.CreatedAt)
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *CampaignAttachmentRepository) GetByCampaignID(ctx context.Context, campaignID uuid.UUID) ([]*domain.CampaignAttachment, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, campaign_id, media_url, media_type, caption, file_name, file_size, position, created_at
		FROM campaign_attachments WHERE campaign_id = $1 ORDER BY position
	`, campaignID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var attachments []*domain.CampaignAttachment
	for rows.Next() {
		a := &domain.CampaignAttachment{}
		if err := rows.Scan(&a.ID, &a.CampaignID, &a.MediaURL, &a.MediaType, &a.Caption, &a.FileName, &a.FileSize, &a.Position, &a.CreatedAt); err != nil {
			return nil, err
		}
		attachments = append(attachments, a)
	}
	return attachments, nil
}

func (r *CampaignAttachmentRepository) DeleteByCampaignID(ctx context.Context, campaignID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `DELETE FROM campaign_attachments WHERE campaign_id = $1`, campaignID)
	return err
}

// ============================================================
// QuickReplyRepository handles quick reply (canned response) data access
// ============================================================

type QuickReplyRepository struct {
	db *pgxpool.Pool
}

// RoleRepository handles RBAC role and permission management
type RoleRepository struct {
	db *pgxpool.Pool
}

func (r *RoleRepository) GetAll(ctx context.Context) ([]*domain.Role, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, name, description, is_system, COALESCE(permissions, '{}'), created_at, updated_at
		FROM roles ORDER BY is_system DESC, name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var roles []*domain.Role
	for rows.Next() {
		role := &domain.Role{}
		if err := rows.Scan(&role.ID, &role.Name, &role.Description, &role.IsSystem,
			&role.Permissions, &role.CreatedAt, &role.UpdatedAt); err != nil {
			return nil, err
		}
		if role.Permissions == nil {
			role.Permissions = []string{}
		}
		roles = append(roles, role)
	}
	return roles, nil
}

func (r *RoleRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Role, error) {
	role := &domain.Role{}
	err := r.db.QueryRow(ctx, `
		SELECT id, name, description, is_system, COALESCE(permissions, '{}'), created_at, updated_at
		FROM roles WHERE id = $1
	`, id).Scan(&role.ID, &role.Name, &role.Description, &role.IsSystem,
		&role.Permissions, &role.CreatedAt, &role.UpdatedAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if role.Permissions == nil {
		role.Permissions = []string{}
	}
	return role, nil
}

func (r *RoleRepository) Create(ctx context.Context, role *domain.Role) error {
	if role.Permissions == nil {
		role.Permissions = []string{}
	}
	err := r.db.QueryRow(ctx, `
		INSERT INTO roles (name, description, is_system, permissions)
		VALUES ($1, $2, FALSE, $3)
		RETURNING id, created_at, updated_at
	`, role.Name, role.Description, role.Permissions).Scan(&role.ID, &role.CreatedAt, &role.UpdatedAt)
	return normalizeRoleWriteError(err)
}

func (r *RoleRepository) UpdateWithAuthorityImpact(ctx context.Context, role *domain.Role) (*WhiteboardAuthorityMutationEffect, error) {
	if role.Permissions == nil {
		role.Permissions = []string{}
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var roleLocked uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT id FROM roles WHERE id=$1 FOR UPDATE`, role.ID).Scan(&roleLocked); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrRoleNotFound
		}
		return nil, err
	}
	accountIDs, userIDs, err := roleAuthorityImpactTx(ctx, tx, role.ID)
	if err != nil {
		return nil, err
	}
	result, err := tx.Exec(ctx, `
		UPDATE roles SET name = $2, description = $3, permissions = $4, updated_at = NOW()
		WHERE id = $1
	`, role.ID, role.Name, role.Description, role.Permissions)
	if err != nil {
		return nil, normalizeRoleWriteError(err)
	}
	if result.RowsAffected() == 0 {
		return nil, ErrRoleNotFound
	}
	for _, accountID := range accountIDs {
		if err := bumpAllWhiteboardAccessRevisionTx(ctx, tx, accountID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &WhiteboardAuthorityMutationEffect{AccountIDs: accountIDs, UserIDs: userIDs}, nil
}

func (r *RoleRepository) DeleteWithAuthorityImpact(ctx context.Context, id uuid.UUID) (*WhiteboardAuthorityMutationEffect, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var isSystem bool
	if err := tx.QueryRow(ctx, `SELECT is_system FROM roles WHERE id=$1 FOR UPDATE`, id).Scan(&isSystem); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrRoleNotFound
		}
		return nil, err
	}
	if isSystem {
		return nil, ErrRoleNotFound
	}
	accountIDs, userIDs, err := roleAuthorityImpactTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	result, err := tx.Exec(ctx, `DELETE FROM roles WHERE id = $1 AND is_system = FALSE`, id)
	if err != nil {
		return nil, err
	}
	if result.RowsAffected() == 0 {
		return nil, ErrRoleNotFound
	}
	for _, accountID := range accountIDs {
		if err := bumpAllWhiteboardAccessRevisionTx(ctx, tx, accountID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &WhiteboardAuthorityMutationEffect{AccountIDs: accountIDs, UserIDs: userIDs}, nil
}

func roleAuthorityImpactTx(ctx context.Context, tx pgx.Tx, roleID uuid.UUID) ([]uuid.UUID, []uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT account_id,user_id FROM user_accounts
		WHERE role_id=$1 ORDER BY account_id,user_id FOR UPDATE`, roleID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	accountIDs := make([]uuid.UUID, 0)
	userIDs := make([]uuid.UUID, 0)
	for rows.Next() {
		var accountID, userID uuid.UUID
		if err := rows.Scan(&accountID, &userID); err != nil {
			return nil, nil, err
		}
		accountIDs = append(accountIDs, accountID)
		userIDs = append(userIDs, userID)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	return canonicalAuthorityUUIDs(accountIDs), canonicalAuthorityUUIDs(userIDs), nil
}
