package repository

import (
	"context"
	"log"
	"time"

	"github.com/naperu/clarin/internal/domain"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// --- Account Google Methods ---

// SaveGoogleTokens stores Google OAuth tokens for an account
func (r *AccountRepository) SaveGoogleTokens(ctx context.Context, accountID uuid.UUID, email, accessToken, refreshToken, contactGroupID string) error {
	now := time.Now()
	_, err := r.db.Exec(ctx, `
		UPDATE accounts SET
			google_email = $2, google_access_token = $3, google_refresh_token = $4,
			google_contact_group_id = $5, google_connected_at = $6, updated_at = NOW()
		WHERE id = $1
	`, accountID, email, accessToken, refreshToken, contactGroupID, now)
	return err
}

// UpdateGoogleAccessToken updates only the access token (after refresh)
func (r *AccountRepository) UpdateGoogleAccessToken(ctx context.Context, accountID uuid.UUID, refreshToken, accessToken string) error {
	cmd, err := r.db.Exec(ctx, `
		UPDATE accounts SET google_access_token = $2, updated_at = NOW()
        WHERE id = $1 AND google_refresh_token = $3
	`, accountID, accessToken, refreshToken)
	if err == nil && cmd.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	return err
}

// DisconnectGoogle removes Google tokens and clears sync status for all contacts
func (r *AccountRepository) DisconnectGoogle(ctx context.Context, accountID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `
		UPDATE accounts SET
			google_email = NULL, google_access_token = NULL, google_refresh_token = NULL,
			google_contact_group_id = NULL, google_connected_at = NULL, updated_at = NOW()
		WHERE id = $1
	`, accountID)
	if err != nil {
		return err
	}
	// Clear sync flags on all contacts for this account
	_, err = r.db.Exec(ctx, `
		UPDATE contacts SET
			google_sync = FALSE, google_resource_name = NULL, google_synced_at = NULL, google_sync_error = NULL
		WHERE account_id = $1 AND google_sync = TRUE
	`, accountID)
	return err
}

// GetGoogleTokens retrieves Google tokens for an account
func (r *AccountRepository) GetGoogleTokens(ctx context.Context, accountID uuid.UUID) (email, accessToken, refreshToken, groupID string, err error) {
	var pEmail, pAccess, pRefresh, pGroup *string
	err = r.db.QueryRow(ctx, `
		SELECT google_email, google_access_token, google_refresh_token, google_contact_group_id
		FROM accounts WHERE id = $1
	`, accountID).Scan(&pEmail, &pAccess, &pRefresh, &pGroup)
	if err != nil {
		return
	}
	if pEmail != nil {
		email = *pEmail
	}
	if pAccess != nil {
		accessToken = *pAccess
	}
	if pRefresh != nil {
		refreshToken = *pRefresh
	}
	if pGroup != nil {
		groupID = *pGroup
	}
	return
}

// GetGoogleSyncCount returns how many contacts are synced for this account
func (r *AccountRepository) GetGoogleSyncCount(ctx context.Context, accountID uuid.UUID) (int, error) {
	var count int
	err := r.db.QueryRow(ctx, `
		SELECT COUNT(*) FROM contacts WHERE account_id = $1 AND google_sync = TRUE
	`, accountID).Scan(&count)
	return count, err
}

// --- Contact Google Sync Methods ---

// SetGoogleSyncPending marks a contact as google_sync=true without a resource name yet (pre-sync)
func (r *ContactRepository) SetGoogleSyncPending(ctx context.Context, contactID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `
		UPDATE contacts SET google_sync = TRUE, google_sync_error = NULL, updated_at = NOW() WHERE id = $1
	`, contactID)
	return err
}

// GoogleContactAccess obtains credentials only for an active account link.
// While an MCP create is being processed, an automatic mirror of a profile
// edit must not send a second create for the same unlinked contact.
func (r *ContactRepository) GoogleContactAccess(ctx context.Context, contact *domain.Contact, fromMCP bool) (access, refresh, group string, err error) {
	err = r.db.QueryRow(ctx, `
        SELECT a.google_access_token, coalesce(a.google_refresh_token,''), coalesce(a.google_contact_group_id,'')
        FROM accounts a JOIN contacts c ON c.account_id=a.id
        WHERE a.id=$1 AND c.id=$2 AND c.google_sync AND c.google_resource_name IS NOT DISTINCT FROM $3::text
            AND coalesce(a.google_email,'')<>'' AND coalesce(a.google_access_token,'')<>''
            AND CASE WHEN $4::boolean THEN EXISTS(
                SELECT FROM mcp_contact_operations o WHERE o.account_id=a.id AND o.tool='sync_contact_google'
                  AND o.result->>'contact_id'=c.id::text AND o.result->>'status'='processing'
                  AND (o.result->>'action'='refresh')=(coalesce(c.google_resource_name,'')<>'')
                  AND (a.google_connected_at IS NULL OR o.created_at>=a.google_connected_at))
              ELSE coalesce(c.google_resource_name,'')<>'' OR NOT EXISTS(
                SELECT FROM mcp_contact_operations o WHERE o.account_id=a.id AND o.tool='sync_contact_google'
                  AND o.result->>'contact_id'=c.id::text AND o.result->>'status' IN ('processing','uncertain')
                  AND o.result->>'action'='enable')
              END`, contact.AccountID, contact.ID, contact.GoogleResourceName, fromMCP).Scan(&access, &refresh, &group)
	return
}

// A response for a superseded or disconnected Google account must never
// reinstate that link or overwrite a resource selected by a contact merge.
func (r *ContactRepository) SaveGoogleContactResult(ctx context.Context, contact *domain.Contact, refreshToken, resourceName, syncError string) error {
	cmd, err := r.db.Exec(ctx, `
        UPDATE contacts c SET
            google_resource_name=coalesce(nullif($5::text,''),c.google_resource_name),
            google_synced_at=CASE WHEN $5::text<>'' THEN now() ELSE c.google_synced_at END,
            google_sync_error=nullif($6::text,''),updated_at=now()
        FROM accounts a WHERE c.account_id=$1 AND c.id=$2 AND c.google_sync AND a.id=c.account_id
            AND c.google_resource_name IS NOT DISTINCT FROM $3::text AND coalesce(a.google_refresh_token,'')=$4
            AND coalesce(a.google_email,'')<>''`,
		contact.AccountID, contact.ID, contact.GoogleResourceName, refreshToken, resourceName, syncError)
	if err == nil && cmd.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	return err
}

// ClearGoogleSync removes sync status from a contact
func (r *ContactRepository) ClearGoogleSync(ctx context.Context, contactID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `
		UPDATE contacts SET
			google_sync = FALSE, google_resource_name = NULL, google_synced_at = NULL, google_sync_error = NULL, updated_at = NOW()
		WHERE id = $1
	`, contactID)
	return err
}

// GetGoogleSyncedContacts returns all contacts that are synced to Google for an account
func (r *ContactRepository) GetGoogleSyncedContacts(ctx context.Context, accountID uuid.UUID) ([]*domain.Contact, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, account_id, jid, phone, name, last_name, short_name, custom_name, push_name,
		       email, company, notes, google_resource_name
		FROM contacts
		WHERE account_id = $1 AND google_sync = TRUE
		ORDER BY updated_at DESC
	`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var contacts []*domain.Contact
	for rows.Next() {
		c := &domain.Contact{}
		if err := rows.Scan(
			&c.ID, &c.AccountID, &c.JID, &c.Phone,
			&c.Name, &c.LastName, &c.ShortName, &c.CustomName, &c.PushName,
			&c.Email, &c.Company, &c.Notes, &c.GoogleResourceName,
		); err != nil {
			return nil, err
		}
		contacts = append(contacts, c)
	}
	return contacts, nil
}

// GetContactsByIDs returns contacts by a list of IDs
func (r *ContactRepository) GetContactsByIDs(ctx context.Context, accountID uuid.UUID, ids []uuid.UUID) ([]*domain.Contact, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, account_id, device_id, jid, phone, name, last_name, short_name, custom_name, push_name, avatar_url,
		       email, company, age, dni, birth_date, tags, notes, source, is_group,
		       google_sync, google_resource_name, google_synced_at, google_sync_error,
		       created_at, updated_at
		FROM contacts
		WHERE account_id = $1 AND id = ANY($2)
	`, accountID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var contacts []*domain.Contact
	for rows.Next() {
		c := &domain.Contact{}
		if err := rows.Scan(
			&c.ID, &c.AccountID, &c.DeviceID, &c.JID, &c.Phone,
			&c.Name, &c.LastName, &c.ShortName, &c.CustomName, &c.PushName, &c.AvatarURL,
			&c.Email, &c.Company, &c.Age, &c.DNI, &c.BirthDate, &c.Tags, &c.Notes, &c.Source, &c.IsGroup,
			&c.GoogleSync, &c.GoogleResourceName, &c.GoogleSyncedAt, &c.GoogleSyncError,
			&c.CreatedAt, &c.UpdatedAt,
		); err != nil {
			return nil, err
		}
		contacts = append(contacts, c)
	}
	return contacts, nil
}

// --- Contact Phones ---

// GetContactPhones returns extra phone numbers for a contact
func (r *ContactRepository) GetContactPhones(ctx context.Context, contactID uuid.UUID) ([]domain.ContactPhone, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, contact_id, phone, label, created_at
		FROM contact_phones
		WHERE contact_id = $1
		ORDER BY created_at ASC
	`, contactID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var phones []domain.ContactPhone
	for rows.Next() {
		var p domain.ContactPhone
		if err := rows.Scan(&p.ID, &p.ContactID, &p.Phone, &p.Label, &p.CreatedAt); err != nil {
			return nil, err
		}
		phones = append(phones, p)
	}
	return phones, nil
}

// SetContactPhones replaces all extra phone numbers for a contact
func (r *ContactRepository) SetContactPhones(ctx context.Context, contactID uuid.UUID, phones []domain.ContactPhone) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	_, err = tx.Exec(ctx, `DELETE FROM contact_phones WHERE contact_id = $1`, contactID)
	if err != nil {
		return err
	}

	for _, p := range phones {
		_, err = tx.Exec(ctx, `
			INSERT INTO contact_phones (id, contact_id, phone, label) VALUES ($1, $2, $3, $4)
		`, uuid.New(), contactID, p.Phone, p.Label)
		if err != nil {
			return err
		}
	}

	return tx.Commit(ctx)
}

// FindAccountByGoogleEmail checks if a Google email is already connected to any account
func (r *AccountRepository) FindAccountByGoogleEmail(ctx context.Context, email string) (*domain.Account, error) {
	a := &domain.Account{}
	err := r.db.QueryRow(ctx, `
		SELECT id, name FROM accounts WHERE google_email = $1 LIMIT 1
	`, email).Scan(&a.ID, &a.Name)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return a, nil
}

// GetContactIDsFromLeadIDs fetches the unique contact_ids for a list of lead IDs
func (r *ContactRepository) GetContactIDsFromLeadIDs(ctx context.Context, accountID uuid.UUID, leadIDs []uuid.UUID) ([]uuid.UUID, error) {
	rows, err := r.db.Query(ctx, `
		SELECT DISTINCT contact_id FROM leads
		WHERE account_id = $1 AND id = ANY($2) AND contact_id IS NOT NULL
	`, accountID, leadIDs)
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

func init() {
	// Suppress unused import warning
	_ = log.Println
}
