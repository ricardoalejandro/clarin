package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

type AdminAccountUpdateMask struct {
	Actor                   uuid.UUID
	Name                    bool
	Slug                    bool
	Plan                    bool
	MaxDevices              bool
	MaxUsersOverride        bool
	StorageLimitBytes       bool
	KommoEnabled            bool
	AINuevaAcropolisEnabled bool
	SubscriptionStatus      bool
	TrialEndsAt             bool
	CurrentPeriodEnd        bool
}

// CreateWithSubscription persists the account and its canonical subscription
// in one transaction. No caller can observe an account without a subscription
// when the subscription insert fails.
func (r *AccountRepository) CreateWithSubscription(ctx context.Context, account *domain.Account) error {
	return r.CreateWithSubscriptionBy(ctx, account, uuid.Nil)
}

func (r *AccountRepository) CreateWithSubscriptionBy(ctx context.Context, account *domain.Account, actor uuid.UUID) error {
	if account == nil {
		return fmt.Errorf("account is required")
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if err := tx.QueryRow(ctx, `
		INSERT INTO accounts AS a (
			name, slug, plan, max_devices, max_users_override, storage_limit_bytes, is_active, kommo_enabled, ai_nueva_acropolis_enabled
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		RETURNING id,created_at,updated_at,session_idle_timeout_minutes,`+trustedSessionIdleSQL+`
	`, account.Name, account.Slug, account.Plan, account.MaxDevices, account.MaxUsersOverride,
		account.StorageLimitBytes, account.IsActive, account.KommoEnabled, account.AINuevaAcropolisEnabled).Scan(
		&account.ID, &account.CreatedAt, &account.UpdatedAt, &account.SessionIdleTimeoutMinutes, &account.TrustedSessionIdleMinutes,
	); err != nil {
		return err
	}
	if err := auditAgentCatalogChange(ctx, tx, actor, account, false); err != nil {
		return err
	}
	if err := upsertAdminAccountSubscriptionTx(ctx, tx, account); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// UpdateWithSubscription updates only account fields managed by the admin
// form and the subscription fields exposed by that form. Provider identifiers,
// billing metadata and all other subscription state remain untouched.
func (r *AccountRepository) UpdateWithSubscription(ctx context.Context, account *domain.Account, mask AdminAccountUpdateMask) error {
	if account == nil || account.ID == uuid.Nil {
		return fmt.Errorf("account is required")
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	current := &domain.Account{}
	if err := tx.QueryRow(ctx, `
		SELECT id,name,COALESCE(slug,''),COALESCE(plan,'basic'),max_devices,max_users_override,
			COALESCE(storage_limit_bytes,0),COALESCE(kommo_enabled,FALSE),ai_nueva_acropolis_enabled
		FROM accounts WHERE id=$1 FOR UPDATE
	`, account.ID).Scan(&current.ID, &current.Name, &current.Slug, &current.Plan, &current.MaxDevices,
		&current.MaxUsersOverride, &current.StorageLimitBytes, &current.KommoEnabled, &current.AINuevaAcropolisEnabled); err != nil {
		return err
	}
	if !mask.Name {
		account.Name = current.Name
	}
	if !mask.Slug {
		account.Slug = current.Slug
	}
	if !mask.MaxDevices {
		account.MaxDevices = current.MaxDevices
	}
	if !mask.MaxUsersOverride {
		account.MaxUsersOverride = current.MaxUsersOverride
	}
	if !mask.StorageLimitBytes {
		account.StorageLimitBytes = current.StorageLimitBytes
	}
	if !mask.KommoEnabled {
		account.KommoEnabled = current.KommoEnabled
	}
	if !mask.AINuevaAcropolisEnabled {
		account.AINuevaAcropolisEnabled = current.AINuevaAcropolisEnabled
	}
	if err := auditAgentCatalogChange(ctx, tx, mask.Actor, account, current.AINuevaAcropolisEnabled); err != nil {
		return err
	}

	// subscriptions.plan_code is canonical while accounts.plan is only its
	// compatibility mirror. Preserve the locked subscription value for partial
	// updates and use the account mirror only when no subscription exists yet.
	currentPlan := current.Plan
	currentStatus := domain.SubscriptionStatusActive
	var currentTrialEnd, currentPeriodEnd *time.Time
	if err := tx.QueryRow(ctx, `
			SELECT plan_code,status,trial_ends_at,current_period_end
			FROM subscriptions WHERE account_id=$1 FOR UPDATE
		`, account.ID).Scan(&currentPlan, &currentStatus, &currentTrialEnd, &currentPeriodEnd); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if !mask.Plan {
		account.Plan = currentPlan
	}
	if !mask.SubscriptionStatus {
		account.SubscriptionStatus = currentStatus
	}
	if !mask.TrialEndsAt {
		account.TrialEndsAt = currentTrialEnd
	}
	if !mask.CurrentPeriodEnd {
		account.CurrentPeriodEnd = currentPeriodEnd
	}
	result, err := tx.Exec(ctx, `
		UPDATE accounts SET
			name=$2,slug=$3,plan=$4,max_devices=$5,max_users_override=$6,
			storage_limit_bytes=$7,kommo_enabled=$8,ai_nueva_acropolis_enabled=$9,updated_at=NOW()
		WHERE id=$1
	`, account.ID, account.Name, account.Slug, account.Plan, account.MaxDevices,
		account.MaxUsersOverride, account.StorageLimitBytes, account.KommoEnabled, account.AINuevaAcropolisEnabled)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	if err := upsertAdminAccountSubscriptionTx(ctx, tx, account); err != nil {
		return err
	}
	if err := bumpAllWhiteboardAccessRevisionTx(ctx, tx, account.ID); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `SELECT updated_at FROM accounts WHERE id=$1`, account.ID).Scan(&account.UpdatedAt); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Check the actor again under lock. A stale super-admin session must not
// grant access, and neither a failed update nor a no-op should leave an event.
func auditAgentCatalogChange(ctx context.Context, tx pgx.Tx, actor uuid.UUID, account *domain.Account, previous bool) error {
	if previous == account.AINuevaAcropolisEnabled {
		return nil
	}
	var allowed bool
	err := tx.QueryRow(ctx, `SELECT is_active AND is_super_admin FROM users WHERE id=$1 FOR SHARE`, actor).Scan(&allowed)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !allowed) {
		return ErrAIBotDenied
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO security_events(type,account_id,user_id,metadata)
		VALUES ('ai_agent_catalog_changed',$1,$2,
			jsonb_build_object('template','nueva_acropolis','previous',$3::boolean,'enabled',$4::boolean))`,
		account.ID, actor, previous, account.AINuevaAcropolisEnabled)
	return err
}

func upsertAdminAccountSubscriptionTx(ctx context.Context, tx pgx.Tx, account *domain.Account) error {
	status := account.SubscriptionStatus
	if status == "" {
		status = domain.SubscriptionStatusActive
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO subscriptions (
			account_id,plan_code,status,trial_ends_at,current_period_start,current_period_end,
			canceled_at,suspended_at,metadata
		) VALUES (
			$1,$2,$3::text,$4,NOW(),$5,
			CASE WHEN $3::text='canceled' THEN NOW() ELSE NULL END,
			CASE WHEN $3::text='suspended' THEN NOW() ELSE NULL END,
			'{"source":"admin_account_write"}'::jsonb
		)
		ON CONFLICT (account_id) DO UPDATE SET
			plan_code=EXCLUDED.plan_code,
			status=EXCLUDED.status,
			trial_ends_at=EXCLUDED.trial_ends_at,
			current_period_end=EXCLUDED.current_period_end,
			canceled_at=CASE
				WHEN EXCLUDED.status='canceled' THEN COALESCE(subscriptions.canceled_at,NOW())
				WHEN EXCLUDED.status IN ('active','trialing','grace') THEN NULL
				ELSE subscriptions.canceled_at
			END,
			suspended_at=CASE
				WHEN EXCLUDED.status='suspended' THEN COALESCE(subscriptions.suspended_at,NOW())
				WHEN EXCLUDED.status IN ('active','trialing','grace') THEN NULL
				ELSE subscriptions.suspended_at
			END,
			updated_at=NOW()
	`, account.ID, account.Plan, status, account.TrialEndsAt, account.CurrentPeriodEnd)
	return err
}
