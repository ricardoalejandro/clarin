package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	goosedb "github.com/pressly/goose/v3/database"
	"github.com/pressly/goose/v3/lock"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

var migrationID = regexp.MustCompile(`^[0-9]{12}_[a-z][a-z0-9_]*$`)
var migrationRevision = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

// MigrationInfo deliberately excludes SQL, configuration and application data.
type MigrationInfo struct {
	ID        string     `json:"id"`
	Checksum  string     `json:"checksum"`
	Status    string     `json:"status,omitempty"`
	Revision  string     `json:"revision,omitempty"`
	AppliedAt *time.Time `json:"applied_at,omitempty"`
	version   int64
}

// MigrationCatalog reads only the immutable files embedded in the binary.
func MigrationCatalog() ([]MigrationInfo, error) {
	catalog, err := readCatalog(migrationFiles)
	if err != nil {
		return nil, err
	}
	if err := checkCoverage(catalog, migrationChecks); err != nil {
		return nil, err
	}
	return catalog, nil
}

func checkCoverage(catalog []MigrationInfo, checks map[string]string) error {
	if len(checks) != len(catalog) {
		return fmt.Errorf("migration and postcondition counts differ")
	}
	for _, item := range catalog {
		if strings.TrimSpace(checks[item.ID]) == "" {
			return fmt.Errorf("missing verification for migration %s", item.ID)
		}
	}
	return nil
}

func readCatalog(files fs.FS) ([]MigrationInfo, error) {
	names, err := fs.Glob(files, "migrations/*.sql")
	if err != nil || len(names) == 0 {
		return nil, fmt.Errorf("missing migration catalog")
	}
	var catalog []MigrationInfo
	var previous string
	for _, path := range names {
		id := strings.TrimSuffix(strings.TrimPrefix(path, "migrations/"), ".sql")
		if !migrationID.MatchString(id) || id[:12] <= previous {
			return nil, fmt.Errorf("invalid or duplicate migration sequence: %s", id)
		}
		previous = id[:12]
		data, err := fs.ReadFile(files, path)
		if err != nil {
			return nil, err
		}
		// Windows checkouts and Linux builds must produce the same digest.
		sql := strings.ReplaceAll(string(data), "\r\n", "\n")
		version, err := strconv.ParseInt(previous, 10, 64)
		if err != nil || version <= 0 || !strings.HasPrefix(sql, "-- +goose Up\n") ||
			strings.Contains(strings.ToUpper(sql), "NO TRANSACTION") ||
			strings.Contains(strings.ToUpper(sql), "+GOOSE ENVSUB ON") {
			return nil, fmt.Errorf("expected transactional Goose Up SQL: %s", id)
		}
		catalog = append(catalog, MigrationInfo{ID: id, Checksum: fmt.Sprintf("%x", sha256.Sum256([]byte(sql))), version: version})
	}
	return catalog, nil
}

// MigrationStatus uses read-only queries because Goose's Status bootstraps
// goose_db_version on first use. A preflight must not modify the database.
func MigrationStatus(ctx context.Context, db *pgxpool.Pool) ([]MigrationInfo, error) {
	return migrationStatus(ctx, db, false)
}

func migrationStatus(ctx context.Context, db *pgxpool.Pool, allowNewer bool) ([]MigrationInfo, error) {
	catalog, err := MigrationCatalog()
	if err != nil {
		return nil, err
	}
	conn := stdlib.OpenDBFromPool(db)
	defer conn.Close()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := readHistory(ctx, tx, catalog, allowNewer); err != nil {
		return nil, err
	}
	if err := verifyInstalled(ctx, tx, catalog); err != nil {
		return nil, err
	}
	return catalog, tx.Commit()
}

// Applied rows must be an exact prefix. Only startup of a previous release
// may see a newer suffix, so a compatible application rollback stays possible.
func readHistory(ctx context.Context, tx *sql.Tx, catalog []MigrationInfo, allowNewer bool) error {
	for i := range catalog {
		catalog[i].Status = "pending"
	}
	var ledger, versions bool
	if err := tx.QueryRowContext(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL,
		to_regclass('goose_db_version') IS NOT NULL`).Scan(&ledger, &versions); err != nil {
		return err
	}
	if ledger != versions {
		return fmt.Errorf("incomplete Goose migration history")
	}
	if !ledger {
		return nil
	}
	var initialized bool
	if err := tx.QueryRowContext(ctx, `SELECT count(*)=1 AND bool_and(is_applied)
		FROM goose_db_version WHERE version_id=0`).Scan(&initialized); err != nil || !initialized {
		return fmt.Errorf("missing or invalid Goose initialization record")
	}
	// A missing counterpart on either side of the join fails the scan.
	rows, err := tx.QueryContext(ctx, `SELECT g.version_id, g.is_applied, s.id, s.checksum, s.revision, s.applied_at
		FROM (SELECT version_id, is_applied FROM goose_db_version WHERE version_id<>0) g
		FULL JOIN schema_migrations s ON g.version_id=left(s.id,12)::bigint
		ORDER BY g.version_id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	i := 0
	var previous int64
	for rows.Next() {
		var id, checksum, revision string
		var applied time.Time
		var version int64
		var active bool
		if err := rows.Scan(&version, &active, &id, &checksum, &revision, &applied); err != nil ||
			!active || version <= previous || !migrationID.MatchString(id) || !migrationRevision.MatchString(revision) {
			return fmt.Errorf("inconsistent migration registries")
		}
		previous = version
		if i >= len(catalog) && allowNewer {
			continue
		}
		if i >= len(catalog) || catalog[i].ID != id || catalog[i].Checksum != checksum {
			return fmt.Errorf("migration history or checksum mismatch at position %d", i+1)
		}
		catalog[i].Status, catalog[i].Revision, catalog[i].AppliedAt = "applied", revision, &applied
		i++
	}
	return rows.Err()
}

// Extend Goose's PostgreSQL store to persist provenance and validate the
// schema inside the same transaction as each migration and Goose version.
type releaseStore struct {
	goosedb.Store
	catalog  []MigrationInfo
	revision string
}

func (s releaseStore) TableExists(ctx context.Context, db goosedb.DBTxConn) (bool, error) {
	var exists bool
	err := db.QueryRowContext(ctx, `SELECT to_regclass('goose_db_version') IS NOT NULL`).Scan(&exists)
	return exists, err
}

func (s releaseStore) Insert(ctx context.Context, db goosedb.DBTxConn, req goosedb.InsertRequest) error {
	if _, ok := db.(*sql.Tx); !ok {
		return fmt.Errorf("migration requires a transaction")
	}
	if err := s.Store.Insert(ctx, db, req); err != nil {
		return err
	}
	if req.Version == 0 {
		_, err := db.ExecContext(ctx, `CREATE TABLE schema_migrations (
			id TEXT PRIMARY KEY,
			checksum TEXT NOT NULL CHECK (checksum ~ '^[a-f0-9]{64}$'),
			revision TEXT NOT NULL,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
		)`)
		return err
	}
	for _, m := range s.catalog {
		if m.version == req.Version {
			m.Status = "applied"
			if err := verifyInstalled(ctx, db, []MigrationInfo{m}); err != nil {
				return err
			}
			_, err := db.ExecContext(ctx, `INSERT INTO schema_migrations (id,checksum,revision) VALUES ($1,$2,$3)`,
				m.ID, m.Checksum, s.revision)
			return err
		}
	}
	return fmt.Errorf("migration absent from embedded catalog")
}

func (s releaseStore) Delete(context.Context, goosedb.DBTxConn, int64) error {
	return fmt.Errorf("down migrations disabled")
}

func MigratePending(ctx context.Context, db *pgxpool.Pool, revision string) error {
	return applyVersioned(ctx, db, revision, false)
}

func applyVersioned(ctx context.Context, db *pgxpool.Pool, revision string, allowNewer bool) error {
	if !migrationRevision.MatchString(revision) {
		return fmt.Errorf("invalid migration revision")
	}
	var initialized bool
	if err := db.QueryRow(ctx, `SELECT to_regclass('accounts') IS NOT NULL`).Scan(&initialized); err != nil {
		return err
	}
	if !initialized {
		return fmt.Errorf("uninitialized database, run migrate first")
	}
	catalog, err := migrationStatus(ctx, db, allowNewer)
	if err != nil || catalog[len(catalog)-1].Status == "applied" {
		return err
	}
	files, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return err
	}
	base, err := goosedb.NewStore(goosedb.DialectPostgres, goose.DefaultTablename)
	if err != nil {
		return err
	}
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(1, 5), lock.WithUnlockTimeout(1, 2))
	if err != nil {
		return err
	}
	// A dedicated physical connection avoids leaking a session lock into the
	// application pool even if rollback or unlock fails on cancellation.
	conn := stdlib.OpenDB(*db.Config().ConnConfig)
	defer conn.Close()
	conn.SetMaxOpenConns(1)
	provider, err := goose.NewProvider("", conn, files, goose.WithSessionLocker(locker),
		goose.WithStore(releaseStore{base, catalog, revision}), goose.WithDisableGlobalRegistry(true),
		goose.WithLogger(goose.NopLogger()))
	if err != nil {
		return err
	}
	if _, err := provider.Up(ctx); err != nil {
		// Goose includes SQL in some errors. Keep raw statements out of logs.
		return fmt.Errorf("Goose migration failed, check schema contract and locks")
	}
	after, err := migrationStatus(ctx, db, allowNewer)
	if err != nil {
		return err
	}
	if after[len(after)-1].Status != "applied" {
		return fmt.Errorf("Goose migrations still pending")
	}
	return nil
}

// Each migration must supply a read-only query returning one boolean. It runs
// before the transaction commits, and again on subsequent status checks.
var migrationChecks = map[string]string{
	"202701090001_ai_request_reservations": `SELECT count(*)=2 AND EXISTS (
        SELECT FROM pg_constraint WHERE conrelid=to_regclass('ai_chat_requests')
        AND conname='ai_request_reservation_valid' AND contype='c' AND convalidated
        AND pg_get_expr(conbin,conrelid) LIKE '%manual_reminder%reserved%state%session_id%participation_date%')
        FROM pg_attribute a JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
        WHERE a.attrelid=to_regclass('ai_chat_requests') AND a.attname IN('reserved','manual_reminder')
          AND NOT a.attisdropped AND a.attnotnull AND a.atttypid='boolean'::regtype
          AND a.attgenerated='' AND pg_get_expr(d.adbin,d.adrelid)='false'`,
	"202701080001_event_sessions": eventSessionsCheck,
	"202701080003_ai_suggestions": aiSuggestionsMigrationCheck,
	"202701080004_ai_followups": `SELECT to_regclass('ai_agent_followups') IS NOT NULL
 AND (SELECT count(*)=5 FROM pg_index WHERE indexrelid IN(to_regclass('ai_follow_due'),to_regclass('ai_follow_expiry'),
 to_regclass('ai_follow_source'),to_regclass('ai_follow_chat'),to_regclass('ai_follow_busy')) AND indisvalid AND indisready)
 AND (SELECT count(*)=2 FROM pg_constraint WHERE conrelid=to_regclass('ai_agent_followups') AND contype='f'
 AND convalidated AND confdeltype='c' AND cardinality(conkey)=2)
 AND (SELECT count(*)=7 FROM pg_attribute WHERE attrelid=to_regclass('ai_agent_followups')
 AND attname IN('run_id','version','status','timeline','activity','expires_at','once_only') AND attnotnull AND NOT attisdropped)`,
	"202701070002_ai_agent_catalog": aiAgentCatalogMigrationCheck,
	"202701070001_ai_chat_requests": aiChatRequestsMigrationCheck,
	"202701060001_observation_format": `SELECT count(*)=2
        FROM pg_attribute a JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
        WHERE a.attrelid IN (to_regclass('interactions'),to_regclass('program_session_observations'))
          AND a.attname='formatted' AND NOT a.attisdropped AND a.attnotnull
          AND a.atttypid='boolean'::regtype AND a.attgenerated=''
          AND pg_get_expr(d.adbin,d.adrelid)='false'`,
	"202701050001_ai_agent_limits":         aiAgentLimitsMigrationCheck,
	"202701040001_ai_agent_quality_cases":  aiAgentQualityCasesMigrationCheck,
	"202701030003_ai_agent_reply_fallback": aiAgentReplyFallbackMigrationCheck,
	"202701030002_ai_agent_images":         aiAgentImagesMigrationCheck,
	"202701030001_ai_agent_exclusions":     aiAgentExclusionsMigrationCheck,
	"202701020002_ai_agent_memory":         aiAgentMemoryMigrationCheck,
	"202701020001_ai_handoff":              aiHandoffMigrationCheck,
	"202701010006_meta_plans":              metaPlansCheck,
	"202701010005_cloud_marketing":         cloudMarketingCheck,
	"202701010004_meta_assets":             metaAssetsMigrationCheck,
	"202701010003_meta_studio":             metaStudioCheck,
	"202701010002_ai_bots":                 aiBotsMigrationCheck,
	"202701010001_cloud_coexistence":       cloudCoexistenceCheck,
	"202612310001_mcp_contacts_only": `SELECT
      EXISTS(SELECT FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='mcp_clients'
        AND column_name='contacts_only' AND data_type='boolean' AND is_nullable='NO' AND column_default='false')
      AND EXISTS(SELECT FROM pg_constraint WHERE conrelid='mcp_clients'::regclass
        AND conname='mcp_contacts_only_profile' AND contype='c' AND convalidated
        AND pg_get_constraintdef(oid) LIKE '%NOT contacts_only%sender_device_id IS NULL%read_device_id IS NULL%NOT events_enabled%')
      AND EXISTS(SELECT FROM pg_trigger WHERE tgrelid='mcp_clients'::regclass AND tgname='mcp_protect_contact_profile'
        AND tgenabled='O' AND tgtype=19 AND tgfoid=to_regprocedure('mcp_protect_contact_profile()'))
      AND (SELECT count(*)=2 FROM pg_trigger WHERE tgenabled='O' AND tgtype=23 AND tgqual IS NULL
        AND tgfoid=to_regprocedure('mcp_enforce_contacts_only_scope()')
        AND pg_get_triggerdef(oid) LIKE '%UPDATE OF scope, client_id, contact_revision ON %'
        AND ((tgrelid='mcp_sessions'::regclass AND tgname='mcp_contacts_only_session')
          OR (tgrelid='mcp_oauth_codes'::regclass AND tgname='mcp_contacts_only_code')))`,
	"202612300001_mcp_contact_permissions": `SELECT
      (SELECT count(*)=2 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='mcp_clients'
       AND is_nullable='NO' AND ((column_name='contact_tools' AND udt_name='_text' AND column_default='''{}''::text[]')
       OR (column_name='contact_revision' AND data_type='bigint' AND column_default='1')))
      AND (SELECT count(*)=2 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name IN ('mcp_sessions','mcp_oauth_codes')
       AND column_name='contact_revision' AND data_type='bigint' AND column_default IS NULL AND is_nullable='YES')
      AND EXISTS(SELECT FROM pg_constraint WHERE conrelid='mcp_clients'::regclass AND conname='mcp_client_contact_policy' AND convalidated)
      AND EXISTS(SELECT FROM pg_trigger WHERE tgrelid='mcp_clients'::regclass AND tgname='mcp_contact_policy_revision'
       AND tgenabled='O' AND tgfoid=to_regprocedure('mcp_track_contact_policy()'))`,
	"202612300002_mcp_contacts": `SELECT to_regclass('contact_external_owner') IS NOT NULL
 AND to_regclass('mcp_contact_google_active') IS NOT NULL
 AND EXISTS(SELECT FROM pg_index WHERE indexrelid=to_regclass('interaction_external_item') AND indisunique AND indisvalid)
 AND (SELECT count(*)=4 FROM pg_attribute WHERE attrelid='interactions'::regclass
 AND attname IN ('external_source','external_id','external_timestamp','external_author') AND NOT attisdropped)
 AND EXISTS(SELECT FROM pg_index WHERE indrelid='mcp_contact_operations'::regclass AND indisprimary AND indnkeyatts=5)
 AND EXISTS(SELECT FROM pg_index WHERE indrelid='contact_external_refs'::regclass AND indisprimary AND indnkeyatts=3)`,
	"202612290001_contact_review": `SELECT to_regclass('contact_review_history') IS NOT NULL AND to_regclass('contact_review_expiry') IS NOT NULL
 AND EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='contact_review_operations' AND column_name='recovery' AND data_type='jsonb')
 AND EXISTS(SELECT 1 FROM pg_constraint WHERE conrelid='contact_review_decisions'::regclass AND contype='p' AND pg_get_constraintdef(oid)='PRIMARY KEY (account_id, first_id, second_id)')
 AND EXISTS(SELECT 1 FROM pg_constraint WHERE conrelid='contact_review_names'::regclass AND contype='p' AND pg_get_constraintdef(oid)='PRIMARY KEY (account_id, contact_id, label)')`,
	"202612280001_contact_observation_history": `SELECT EXISTS (
        SELECT FROM pg_index WHERE indrelid='interactions'::regclass
          AND indexrelid=to_regclass('interactions_contact_history') AND indisvalid AND indisready AND indislive
          AND pg_get_indexdef(indexrelid) LIKE '%USING btree (account_id, contact_id, %type%note%is_pinned% DESC, pinned_at DESC NULLS LAST, created_at DESC, id DESC)%'
          AND pg_get_expr(indpred,indrelid)='(contact_id IS NOT NULL)') AND EXISTS (
        SELECT FROM pg_index WHERE indrelid='program_participant_notes'::regclass
          AND indexrelid=to_regclass('program_participant_notes_contact_history') AND indisvalid AND indisready AND indislive
          AND pg_get_indexdef(indexrelid) LIKE '%USING btree (account_id, contact_id, created_at DESC, id DESC)')`,
	"202612270001_contact_whatsapp_username": `SELECT to_regclass('contacts_whatsapp_username_search') IS NOT NULL AND EXISTS (
 SELECT FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='contacts' AND column_name='whatsapp_username' AND character_maximum_length=35 AND is_nullable='YES')`,
	"202612240001_whatsapp_transport_identity": `SELECT EXISTS (
        SELECT FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='messages' AND column_name='wa_inbound_lid' AND data_type='text'
    ) AND (SELECT count(*)=2 FROM pg_constraint WHERE conrelid=to_regclass('whatsapp_transport_pairs') AND contype IN ('p','u') AND convalidated)`,
	"202612240002_whatsapp_private_history_jobs": `SELECT to_regclass('whatsapp_private_history_jobs_due') IS NOT NULL
        AND to_regclass('whatsapp_private_history_jobs_lease') IS NOT NULL
        AND (SELECT count(*)=14 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='whatsapp_private_history_jobs'
            AND column_name IN ('account_id','device_id','epoch_id','session_generation','owner_id','chat_id','evidence_version','state','attempts','projection_attempts','last_error_code','next_attempt_at','lease_id','updated_at'))`,
	"202612220001_event_membership_defaults": `SELECT EXISTS (
		SELECT FROM pg_attribute a JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
		WHERE a.attrelid='event_membership_policy_state'::regclass AND a.attname='mode'
		  AND a.atttypid='text'::regtype AND a.attnotnull AND NOT a.attisdropped
		  AND pg_get_expr(d.adbin,d.adrelid)='''strict''::text'
	) AND EXISTS (
		SELECT FROM pg_trigger WHERE tgrelid='accounts'::regclass AND tgname='init_event_membership_policy'
		  AND tgenabled='O' AND tgtype=5 AND tgqual IS NULL
		  AND tgfoid='init_event_membership_policy()'::regprocedure
	) AND NOT EXISTS (
		SELECT FROM accounts a LEFT JOIN event_membership_policy_state p ON p.account_id=a.id
		WHERE p.account_id IS NULL OR p.mode NOT IN ('strict','audit_only')
	)`,
	"202612210001_product_release": `SELECT EXISTS (
		SELECT 1 FROM pg_attribute a
		JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
		WHERE a.attrelid='users'::regclass AND a.attname='seen_product_release'
		  AND NOT a.attisdropped AND a.attnotnull AND a.atttypid='bigint'::regtype
		  AND pg_get_expr(d.adbin,d.adrelid)='0'
	)`,
	"202612200001_trusted_activity": `SELECT EXISTS (
		SELECT 1 FROM pg_attribute a
		JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
		JOIN pg_constraint c ON c.conrelid=a.attrelid AND c.conname='trusted_session_extension_range'
		WHERE a.attrelid='account_trusted_session_policies'::regclass AND a.attname='extended_idle_minutes'
			AND a.atttypid='integer'::regtype AND a.attnotnull AND NOT a.attisdropped
			AND pg_get_expr(d.adbin,d.adrelid)='43200' AND c.contype='c' AND c.convalidated
			AND pg_get_expr(c.conbin,c.conrelid)='((extended_idle_minutes >= 10080) AND (extended_idle_minutes <= 43200))'
	) AND EXISTS (SELECT FROM pg_constraint WHERE conrelid='account_trusted_session_policies'::regclass
			AND contype='p' AND NOT condeferrable AND pg_get_constraintdef(oid)='PRIMARY KEY (account_id)')
	  AND EXISTS (SELECT FROM pg_constraint WHERE conrelid='account_trusted_session_policies'::regclass
			AND contype='f' AND confrelid='accounts'::regclass AND convalidated
			AND pg_get_constraintdef(oid)='FOREIGN KEY (account_id) REFERENCES accounts(id) ON DELETE CASCADE')`,
	"202612190005_chat_message_album": `SELECT count(*)=2 FROM pg_attribute
		WHERE attrelid='messages'::regclass AND NOT attisdropped AND NOT attnotnull AND NOT atthasdef
		AND ((attname='album_id' AND atttypid='varchar'::regtype AND atttypmod=164)
		  OR (attname='album_index' AND atttypid='integer'::regtype))`,
	"202612190004_chat_search": `SELECT clarin_chat_key('¡MUÑOZ, José!') = 'munozjose'
        AND clarin_chat_key(NULL)='' AND (SELECT count(*)=4 FROM pg_index i
        JOIN pg_class idx ON idx.oid=i.indexrelid
        WHERE i.indisvalid AND i.indisready AND i.indislive AND (
          (i.indrelid='messages'::regclass AND pg_get_expr(i.indpred,i.indrelid) LIKE '%is_revoked%is_view_once%' AND (
            (idx.relname='idx_chat_search_messages' AND pg_get_indexdef(i.indexrelid) LIKE '%USING gin%clarin_chat_key%body%clarin_chat_key%media_filename%gin_trgm_ops%')
            OR (idx.relname='idx_chat_search_account_time' AND pg_get_indexdef(i.indexrelid) LIKE '%USING btree (account_id, %"timestamp" DESC, id DESC)%')))
          OR (i.indrelid='contacts'::regclass AND idx.relname='idx_chat_search_contacts' AND pg_get_indexdef(i.indexrelid) LIKE '%USING gin%custom_name%last_name%short_name%push_name%company%gin_trgm_ops%')
          OR (i.indrelid='chats'::regclass AND idx.relname='idx_chat_search_name' AND pg_get_indexdef(i.indexrelid) LIKE '%USING gin%clarin_chat_key%name%gin_trgm_ops%canonical_chat_id IS NULL%')))`,
	"202612190003_team_presence": `SELECT (
		SELECT count(*)=6 FROM pg_attribute WHERE attrelid='team_presence_days'::regclass AND attnotnull AND NOT attisdropped AND (
			(attname IN ('user_id','account_id') AND atttypid='uuid'::regtype) OR
			(attname='day' AND atttypid='date'::regtype) OR
			(attname IN ('connected','active') AND atttypid='bit'::regtype AND atttypmod=1440) OR
			(attname='last_activity_at' AND atttypid='timestamptz'::regtype)))
		AND EXISTS (SELECT FROM pg_constraint WHERE conrelid='team_presence_days'::regclass
			AND contype='p' AND pg_get_constraintdef(oid)='PRIMARY KEY (account_id, day, user_id)')
		AND EXISTS (SELECT FROM pg_constraint WHERE conrelid='team_presence_days'::regclass
			AND contype='f' AND confrelid='user_accounts'::regclass AND confdeltype='c' AND convalidated)`,
	"202612190002_trusted_sessions": `SELECT EXISTS (
		SELECT 1 FROM pg_attribute a
		JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
		JOIN pg_constraint c ON c.conrelid=a.attrelid AND c.conname='accounts_trusted_session_idle_timeout_check'
		WHERE a.attrelid='accounts'::regclass AND a.attname='trusted_session_idle_timeout_minutes'
			AND a.atttypid='integer'::regtype AND a.attnotnull AND NOT a.attisdropped
			AND pg_get_expr(d.adbin,d.adrelid)='10080' AND c.contype='c' AND c.convalidated
			AND pg_get_expr(c.conbin,c.conrelid)='((trusted_session_idle_timeout_minutes = 0) OR ((trusted_session_idle_timeout_minutes >= 5) AND (trusted_session_idle_timeout_minutes <= 10080)))'
	)`,
	"202612170004_mcp_dot_reconnect": `SELECT EXISTS (
        SELECT FROM pg_attribute WHERE attrelid='mcp_event_code_grants'::regclass
          AND attname='reconnect_binding' AND atttypid='bytea'::regtype
          AND NOT attnotnull AND NOT atthasdef AND NOT attisdropped
    )`,
	"202612170003_mcp_task_status": `SELECT (
        SELECT count(*)=3 FROM pg_attribute WHERE attrelid='mcp_event_outbox'::regclass
          AND NOT attnotnull AND NOT atthasdef AND NOT attisdropped AND
          ((attname='task_status' AND atttypid='text'::regtype) OR
           (attname IN ('task_updated_at','task_read_at') AND atttypid='timestamptz'::regtype))
    ) AND EXISTS (
        SELECT FROM pg_constraint WHERE conrelid='mcp_event_outbox'::regclass AND conname='mcp_task_status_valid'
          AND contype='c' AND convalidated AND translate(pg_get_expr(conbin,conrelid),'()','') =
            'task_status = ANY ARRAY[''processing''::text, ''progress''::text, ''waiting_user''::text, ''completed''::text, ''failed''::text, ''cancelled''::text]'
    ) AND EXISTS (
        SELECT FROM pg_index WHERE indrelid='mcp_event_outbox'::regclass AND indexrelid='mcp_dot_activity'::regclass
          AND NOT indisunique AND indisvalid AND indnkeyatts=1 AND pg_get_indexdef(indexrelid,1,true)='task_updated_at'
          AND translate(pg_get_expr(indpred,indrelid),'()','')='task_updated_at IS NOT NULL'
    )`,
	"202612170001_mcp_member_email": `SELECT EXISTS (
        SELECT FROM pg_attribute WHERE attrelid='mcp_notice_members'::regclass AND attname='email'
          AND atttypid='text'::regtype AND NOT attnotnull AND NOT atthasdef AND NOT attisdropped
    ) AND (
        SELECT count(*)=2 FROM pg_attribute a JOIN pg_attrdef d ON a.attrelid=d.adrelid AND a.attnum=d.adnum
        WHERE a.attrelid IN ('mcp_event_code_grants'::regclass,'mcp_event_session_grants'::regclass)
          AND a.attname='include_member_services' AND a.atttypid='boolean'::regtype AND a.attnotnull AND NOT a.attisdropped
          AND pg_get_expr(d.adbin,d.adrelid)='false'
    )`,
	"202612150002_mcp_owner_deliveries": `WITH guards AS (
        SELECT tgname,tgfoid,translate(split_part(split_part(pg_get_triggerdef(oid),' WHEN ',2),' EXECUTE ',1),'()','') AS predicate
        FROM pg_trigger WHERE tgrelid='mcp_direct_sends'::regclass AND tgenabled='O' AND tgtype=7
    ) SELECT EXISTS (
        SELECT FROM pg_attribute WHERE attrelid='mcp_direct_sends'::regclass AND attname='owner_recipient_id'
          AND atttypid='uuid'::regtype AND NOT attnotnull AND NOT atthasdef AND NOT attisdropped
    ) AND EXISTS (
        SELECT FROM pg_constraint WHERE conrelid='mcp_direct_sends'::regclass AND contype='c'
          AND conname='mcp_owner_delivery_exclusive' AND convalidated
          AND translate(pg_get_expr(conbin,conrelid),'()','') =
              'owner_recipient_id IS NULL OR event_reply_id IS NULL AND notice_id IS NULL AND notice_recipient_id IS NULL'
    ) AND EXISTS (
        SELECT FROM pg_index WHERE indrelid='mcp_direct_sends'::regclass AND indexrelid='mcp_owner_delivery_key'::regclass
          AND indisunique AND indisvalid AND indnkeyatts=3 AND pg_get_indexdef(indexrelid,1,true)='account_id'
          AND pg_get_indexdef(indexrelid,2,true)='client_id' AND pg_get_indexdef(indexrelid,3,true)='idempotency_key'
          AND translate(pg_get_expr(indpred,indrelid),'()','')='owner_recipient_id IS NOT NULL'
    ) AND (SELECT count(*)=3 FROM guards WHERE
        (tgname='mcp_require_event_reply' AND tgfoid='mcp_require_event_reply()'::regprocedure
          AND predicate='new.notice_id IS NULL AND new.owner_recipient_id IS NULL') OR
        (tgname='mcp_require_notice' AND tgfoid='mcp_require_notice()'::regprocedure
          AND predicate='new.notice_id IS NOT NULL') OR
        (tgname='mcp_require_owner_delivery' AND tgfoid='mcp_require_owner_delivery()'::regprocedure
          AND predicate='new.owner_recipient_id IS NOT NULL'))`,
	"202612150001_mcp_private_notices": `SELECT
        (SELECT count(*)=3 FROM pg_attribute a JOIN pg_attrdef d ON a.attrelid=d.adrelid AND a.attnum=d.adnum
          WHERE a.attrelid='mcp_clients'::regclass AND a.attname IN ('notice_proactive','notice_delegated','notice_team')
          AND a.atttypid='boolean'::regtype AND a.attnotnull AND NOT a.attisdropped AND pg_get_expr(d.adbin,d.adrelid)='false')
        AND (SELECT count(*)=2 FROM pg_trigger WHERE tgenabled='O' AND (
          (tgrelid='mcp_clients'::regclass AND tgname='mcp_notice_revision' AND tgfoid='mcp_track_notice_permissions()'::regprocedure) OR
          (tgrelid='mcp_direct_sends'::regclass AND tgname='mcp_require_notice' AND tgfoid='mcp_require_notice()'::regprocedure)))
        AND EXISTS(SELECT FROM pg_index WHERE indexrelid='mcp_notice_single_send'::regclass AND indisunique AND indisvalid)
        AND (SELECT count(*)=4 FROM pg_constraint WHERE conrelid IN ('mcp_notice_members'::regclass,
          'mcp_notice_grants'::regclass,'mcp_notices'::regclass,'mcp_notice_recipients'::regclass) AND contype='p')
        AND NOT EXISTS (SELECT FROM mcp_clients WHERE events_enabled AND (notice_proactive OR notice_team OR notice_delegated)
          AND NOT (events_replies_only AND send_only))`,
	"202612140001_mcp_event_phones": `SELECT EXISTS (
        SELECT FROM pg_attribute a JOIN pg_attrdef d ON a.attrelid=d.adrelid AND a.attnum=d.adnum
        WHERE a.attrelid='mcp_clients'::regclass AND a.attname='events_authorized_phones'
          AND a.atttypid='text[]'::regtype AND a.attnotnull AND NOT a.attisdropped
          AND a.attgenerated='s'
    ) AND EXISTS (
        SELECT FROM pg_attribute WHERE attrelid='mcp_clients'::regclass AND attname='events_phone_list'
          AND atttypid='text[]'::regtype AND NOT attnotnull AND NOT atthasdef AND NOT attisdropped
    ) AND (
        SELECT count(*)=2 FROM pg_attribute a JOIN pg_attrdef d ON a.attrelid=d.adrelid AND a.attnum=d.adnum
        WHERE a.attrelid='mcp_clients'::regclass AND a.attname IN ('events_group_mentions','events_replies_only')
          AND a.atttypid='boolean'::regtype AND a.attnotnull AND NOT a.attisdropped
          AND pg_get_expr(d.adbin,d.adrelid)='false'
    ) AND EXISTS (
        SELECT FROM pg_attribute a JOIN pg_attrdef d ON a.attrelid=d.adrelid AND a.attnum=d.adnum
        WHERE a.attrelid='mcp_event_code_grants'::regclass AND a.attname='event_replies_only'
          AND a.atttypid='boolean'::regtype AND a.attnotnull AND NOT a.attisdropped
          AND pg_get_expr(d.adbin,d.adrelid)='false'
    ) AND (
        SELECT count(*)=2 FROM pg_attribute a JOIN pg_attrdef d ON a.attrelid=d.adrelid AND a.attnum=d.adnum
        WHERE a.attrelid IN ('mcp_event_code_grants'::regclass,'mcp_event_session_grants'::regclass)
          AND a.attname='include_sender_identity' AND a.atttypid='boolean'::regtype AND a.attnotnull AND NOT a.attisdropped
          AND pg_get_expr(d.adbin,d.adrelid)='false'
    ) AND EXISTS (
        SELECT FROM pg_attribute WHERE attrelid='mcp_direct_sends'::regclass AND attname='event_reply_id'
          AND atttypid='text'::regtype AND NOT attnotnull AND NOT attisdropped
    ) AND EXISTS (
        SELECT FROM pg_constraint WHERE conrelid='mcp_clients'::regclass AND conname='mcp_event_phones_check'
          AND contype='c' AND convalidated
    ) AND (SELECT count(*)=2 FROM pg_trigger WHERE tgenabled='O' AND (
        (tgrelid='mcp_event_code_grants'::regclass AND tgname='mcp_require_event_profile' AND tgfoid='mcp_require_event_profile()'::regprocedure) OR
        (tgrelid='mcp_direct_sends'::regclass AND tgname='mcp_require_event_reply' AND tgfoid='mcp_require_event_reply()'::regprocedure)
    )) AND NOT EXISTS (
        SELECT FROM mcp_clients WHERE NOT mcp_event_phones_valid(events_authorized_phones)
          OR events_authorized_phone<>COALESCE(events_authorized_phones[1],'')
          OR (events_phone_list IS NOT NULL)<>(events_group_mentions OR cardinality(events_authorized_phones)>1)
          OR events_replies_only<>(events_enabled AND (events_phone_list IS NOT NULL
            OR COALESCE((to_jsonb(mcp_clients)->>'notice_proactive')::boolean,false)
            OR COALESCE((to_jsonb(mcp_clients)->>'notice_delegated')::boolean,false)
            OR COALESCE((to_jsonb(mcp_clients)->>'notice_team')::boolean,false)))
          OR (events_enabled AND (sender_phone IS NULL OR cardinality(events_authorized_phones)=0
            OR sender_phone=ANY(events_authorized_phones) OR ((events_group_mentions OR cardinality(events_authorized_phones)>1) AND NOT send_only)))
    )`,
	"202612130001_api_keys": `WITH required(col, dtype, required, default_expr) AS (VALUES
			('id','uuid',true,'gen_random_uuid()'),
			('account_id','uuid',true,NULL),
			('name','text',true,$d$''::text$d$),
			('key_hash','text',true,NULL),
			('key_prefix','text',true,$d$''::text$d$),
			('permissions','text',true,$d$'read'::text$d$),
			('is_active','boolean',true,'true'),
			('last_used_at','timestamptz',false,NULL),
			('created_at','timestamptz',true,'now()'),
			('updated_at','timestamptz',true,'now()')
		), cols AS (
			SELECT a.attname, a.attnum, a.atttypid, a.attnotnull, pg_get_expr(d.adbin, d.adrelid) AS def
			FROM pg_attribute a LEFT JOIN pg_attrdef d ON a.attrelid=d.adrelid AND a.attnum=d.adnum
			WHERE a.attrelid='api_keys'::regclass AND a.attnum>0 AND NOT a.attisdropped
		)
		SELECT NOT EXISTS (
			SELECT 1 FROM required r LEFT JOIN cols c ON c.attname=r.col
			WHERE c.attnum IS NULL OR c.atttypid<>r.dtype::regtype OR c.attnotnull<>r.required
				OR c.def IS DISTINCT FROM r.default_expr
		) AND EXISTS (
			SELECT 1 FROM pg_constraint WHERE conrelid='api_keys'::regclass AND contype='p'
				AND conkey=ARRAY[(SELECT attnum FROM cols WHERE attname='id')]
		) AND EXISTS (
			SELECT 1 FROM pg_constraint WHERE conrelid='api_keys'::regclass AND contype='f'
				AND confrelid='accounts'::regclass AND convalidated AND confdeltype='c'
				AND conkey=ARRAY[(SELECT attnum FROM cols WHERE attname='account_id')]
				AND confkey=ARRAY[(SELECT attnum FROM pg_attribute WHERE attrelid='accounts'::regclass AND attname='id')]
		) AND (
			SELECT count(*)=2 FROM pg_index i JOIN cols c ON c.attnum=i.indkey[0]
			WHERE i.indrelid='api_keys'::regclass AND i.indisvalid AND i.indpred IS NULL AND i.indnkeyatts=1
				AND c.attname IN ('account_id','key_hash')
				AND i.indexrelid=to_regclass('idx_api_keys_' || c.attname)
		)`,
}

// IF NOT EXISTS alone cannot prove that an older table has the required shape.
func verifyInstalled(ctx context.Context, tx goosedb.DBTxConn, catalog []MigrationInfo) error {
	for _, m := range catalog {
		if m.Status != "applied" {
			continue
		}
		var valid bool
		if err := tx.QueryRowContext(ctx, migrationChecks[m.ID]).Scan(&valid); err != nil {
			return fmt.Errorf("verify migration %s: %w", m.ID, err)
		}
		if !valid {
			return fmt.Errorf("schema mismatch after migration %s", m.ID)
		}
	}
	return nil
}
