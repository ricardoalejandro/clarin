package database

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"go.mau.fi/whatsmeow/proto/waAdv"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
)

// Synthetic SQLStore records only. No network client or deletion worker runs.
func TestDeviceDeletionConfirmRequiresOwnedPausedSession(t *testing.T) {
	if os.Getenv("CLARIN_RUN_DEVICE_DELETION_INTEGRATION") != "1" {
		t.Skip("isolated device deletion integration not enabled")
	}
	raw := os.Getenv("DEVICE_DELETION_TEST_DATABASE_URL")
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Path != "/clarin_device_deletion_test" {
		t.Fatal("DEVICE_DELETION_TEST_DATABASE_URL must target clarin_device_deletion_test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatal("cannot open isolated test database")
	}
	defer db.Close()
	var dbName string
	if db.QueryRow(ctx, "SELECT current_database()").Scan(&dbName) != nil || dbName != "clarin_device_deletion_test" {
		t.Fatal("unexpected device test database")
	}
	if err = Migrate(db); err != nil {
		t.Fatal(err)
	}
	container, err := sqlstore.New(ctx, "pgx", raw, nil)
	if err != nil {
		t.Fatal("cannot initialize synthetic WhatsApp store")
	}
	defer container.Close()
	repo := repository.NewRepositories(db).Device
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	account, foreign, actor, id, other := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	peer := types.NewADJID("qa"+uuid.NewString(), 0, 7)
	jid := peer.String()
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_, _ = db.Exec(cleanup, `DELETE FROM whatsmeow_device WHERE jid=$1`, jid)
		_, _ = db.Exec(cleanup, `DELETE FROM accounts WHERE id=ANY($1::uuid[])`, []uuid.UUID{account, foreign})
	}()
	exec(`INSERT INTO accounts(id,name) VALUES($1,'Confirmation QA'),($2,'Second QA')`, account, foreign)
	exec(`INSERT INTO users(id,account_id,username,email,password_hash,is_active,is_super_admin)
		VALUES ($1,$2,$3,$4,'test',true,true)`, actor, foreign, actor.String(), actor.String()+"@example.invalid")
	exec(`INSERT INTO user_accounts(user_id,account_id,role) VALUES ($1,$2,'admin'),($1,$3,'agent')`, actor, foreign, account)
	exec(`INSERT INTO devices(id,account_id,name,jid,status) VALUES
		($1,$2,'Synthetic linked device',$3,'disconnected'),($4,$2,'Other device',NULL,'disconnected')`, id, account, jid, other)
	contact, chat, message := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO contacts(id,account_id,device_id,jid,name) VALUES($1,$2,$3,'confirm@s.whatsapp.net','Synthetic')`, contact, account, id)
	exec(`INSERT INTO chats(id,account_id,device_id,contact_id,jid) VALUES($1,$2,$3,$4,'confirm@s.whatsapp.net')`, chat, account, id, contact)
	exec(`INSERT INTO messages(id,account_id,device_id,chat_id,message_id,body,message_type,timestamp)
		VALUES($1,$2,$3,$4,'confirmation-qa','Preserved','text',NOW())`, message, account, id, chat)

	const fingerprint = "synthetic-locked-fingerprint"
	pending, err := repo.BeginDeletion(ctx, account, id, jid, fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	op := pending.OperationID
	session := container.NewDevice()
	session.ID = &peer
	session.Account = &waAdv.ADVSignedDeviceIdentity{
		Details: []byte{1}, AccountSignature: make([]byte, 64),
		AccountSignatureKey: make([]byte, 32), DeviceSignature: make([]byte, 64),
	}
	verify := func(full, fp string, registration uint32, noise, identity []byte) bool {
		return full == jid && fp == fingerprint && registration == session.RegistrationID &&
			bytes.Equal(noise, session.NoiseKey.Priv[:]) && bytes.Equal(identity, session.IdentityKey.Priv[:])
	}
	confirm := func() (*domain.DeviceDeletionResult, error) {
		return repo.ConfirmUnlinkedDevice(ctx, account, id, op, actor, 5, verify)
	}
	reject := func(want error) {
		t.Helper()
		if result, err := confirm(); result != nil || !errors.Is(err, want) {
			t.Fatalf("expected rejection %v, got %v", want, err)
		}
	}
	exec(`UPDATE devices SET delete_attempts=5,delete_next_attempt_at=NULL,delete_last_error_code='whatsapp_cleanup_timeout'
		WHERE account_id=$1 AND id=$2`, account, id)
	// Global administration and administrator membership elsewhere are insufficient.
	reject(repository.ErrDeviceDeletionChanged)
	exec(`UPDATE user_accounts SET role='admin' WHERE account_id=$1 AND user_id=$2`, account, actor)
	reject(repository.ErrDeviceSessionConflict) // Missing store must use the worker's fenced path.
	if err := session.Save(ctx); err != nil {
		t.Fatal("cannot save synthetic device")
	}
	exec(`INSERT INTO whatsmeow_sessions(our_jid,their_id,session) VALUES($1,'synthetic',$2)`, jid, []byte{1})
	preserved := func() {
		t.Helper()
		assertInt(t, db, `SELECT COUNT(*) FROM devices WHERE account_id=$1 AND id=$2 AND delete_operation_id=$3`, 1, account, id, op)
		assertInt(t, db, `SELECT COUNT(*) FROM whatsmeow_sessions WHERE our_jid=$1`, 1, jid)
		assertInt(t, db, `SELECT COUNT(*) FROM crm_audit_events WHERE account_id=$1 AND correlation_id=$2`, 0, account, op)
	}
	exec(`UPDATE users SET is_active=false WHERE id=$1`, actor)
	reject(repository.ErrDeviceDeletionChanged)
	exec(`UPDATE users SET is_active=true WHERE id=$1`, actor)
	for _, tc := range []struct {
		account, op, actor uuid.UUID
		attempts           int
		want               error
	}{
		{foreign, op, actor, 5, repository.ErrDeviceNotFound},
		{account, uuid.New(), actor, 5, repository.ErrDeviceDeletionChanged},
		{account, op, uuid.Nil, 5, repository.ErrDeviceDeletionChanged},
		{account, op, actor, 6, repository.ErrDeviceDeletionChanged},
	} {
		if result, err := repo.ConfirmUnlinkedDevice(ctx, tc.account, id, tc.op, tc.actor, tc.attempts, verify); result != nil || !errors.Is(err, tc.want) {
			t.Fatalf("invalid confirmation accepted or wrong rejection: %v", err)
		}
	}
	exec(`UPDATE devices SET delete_attempts=4 WHERE account_id=$1 AND id=$2`, account, id)
	if _, err := repo.ConfirmUnlinkedDevice(ctx, account, id, op, actor, 4, verify); !errors.Is(err, repository.ErrDeviceDeletionChanged) {
		t.Fatal("accepted too few attempts")
	}
	exec(`UPDATE devices SET delete_attempts=5 WHERE account_id=$1 AND id=$2`, account, id)
	for _, change := range []string{
		"delete_last_error_code='whatsapp_cleanup_storage'", "delete_last_error_code='whatsapp_session_identity_conflict'",
		"delete_last_error_code='whatsapp_cleanup_retry'", "delete_last_error_code=NULL", "delete_phase='remote_unlinked'",
		"provider='whatsapp_cloud_api'", "delete_lease_token=gen_random_uuid()", "delete_lease_until=NOW()+INTERVAL '1 minute'",
		"delete_next_attempt_at=NOW()",
	} {
		exec("UPDATE devices SET "+change+" WHERE account_id=$1 AND id=$2", account, id)
		reject(repository.ErrDeviceDeletionChanged)
		exec(`UPDATE devices SET delete_last_error_code='whatsapp_cleanup_timeout',delete_phase='pending',
			provider='whatsapp_web',delete_lease_token=NULL,delete_lease_until=NULL,delete_next_attempt_at=NULL
			WHERE account_id=$1 AND id=$2`, account, id)
	}
	exec(`INSERT INTO devices(id,account_id,name,jid) VALUES($1,$2,'Foreign session',$3)`, uuid.New(), foreign, jid)
	reject(repository.ErrDeviceSessionConflict)
	exec(`DELETE FROM devices WHERE account_id=$1 AND jid=$2`, foreign, jid)
	exec(`UPDATE whatsmeow_device SET registration_id=registration_id # 1 WHERE jid=$1`, jid)
	reject(repository.ErrDeviceSessionConflict)
	exec(`UPDATE whatsmeow_device SET registration_id=registration_id # 1 WHERE jid=$1`, jid)
	preserved()

	// A failure after deleting the SQLStore parent must roll back its cascades.
	guard := pgx.Identifier{"confirmation_" + uuid.NewString()}.Sanitize()
	exec("CREATE TABLE " + guard + " (device_id uuid REFERENCES devices(id))")
	defer func() { _, _ = db.Exec(context.Background(), "DROP TABLE IF EXISTS "+guard) }()
	exec("INSERT INTO "+guard+" VALUES ($1)", id)
	if result, err := confirm(); result != nil || err == nil {
		t.Fatal("committed despite blocked finalization")
	}
	preserved()
	exec("DELETE FROM " + guard)

	// Two confirmations can commit only one deletion and one audit record.
	type outcome struct {
		result *domain.DeviceDeletionResult
		err    error
	}
	done := make(chan outcome, 2)
	for range 2 {
		go func() {
			result, err := confirm()
			done <- outcome{result, err}
		}()
	}
	success := 0
	for range 2 {
		attempt := <-done
		if errors.Is(attempt.err, repository.ErrDeviceNotFound) && attempt.result == nil {
			continue
		}
		result := attempt.result
		if attempt.err != nil || result == nil || result.OperationID != op || result.DeviceID != id ||
			result.DeletionStatus != "completed" || result.CleanupScope != "local" || result.DevicesTotal != 1 || result.DevicesAvailable != 1 {
			t.Fatalf("incorrect local completion: %v", attempt.err)
		}
		success++
	}
	if success != 1 {
		t.Fatalf("committed %d confirmations", success)
	}
	assertInt(t, db, `SELECT COUNT(*) FROM devices WHERE account_id=$1 AND id=$2`, 0, account, id)
	assertInt(t, db, `SELECT COUNT(*) FROM whatsmeow_device WHERE jid=$1`, 0, jid)
	assertInt(t, db, `SELECT COUNT(*) FROM whatsmeow_sessions WHERE our_jid=$1`, 0, jid)
	assertInt(t, db, `SELECT COUNT(*) FROM contacts WHERE account_id=$1 AND id=$2 AND device_id IS NULL`, 1, account, contact)
	assertInt(t, db, `SELECT COUNT(*) FROM chats WHERE account_id=$1 AND id=$2 AND contact_id=$3 AND device_id IS NULL`, 1, account, chat, contact)
	assertInt(t, db, `SELECT COUNT(*) FROM messages WHERE account_id=$1 AND id=$2 AND chat_id=$3 AND body='Preserved'`, 1, account, message, chat)
	assertInt(t, db, `SELECT COUNT(*) FROM crm_audit_events WHERE account_id=$1 AND actor_user_id=$2 AND correlation_id=$3
		AND category='device_deletion' AND action='local_removal_confirmed'
		AND metadata=jsonb_build_object('device_id',$4::uuid,'attempts',5,'error_code','whatsapp_cleanup_timeout')`, 1, account, actor, op, id)
}
