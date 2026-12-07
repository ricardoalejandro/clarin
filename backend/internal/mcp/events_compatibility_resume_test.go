package mcp

// Recovery is test-only and opt-in. It reconnects to an existing synthetic QA
// database without re-registering the client or modifying any authorization.

import (
	"context"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
)

var errDotCompatibilityResume = errors.New("QA recovery requires the existing synthetic database, fixed client, exact callback and unchanged authorized actors")
var errDotCompatibilityResumeContent = errors.New("QA recovery cannot restore previously emitted fixtures, replies or encrypted subscriptions")

type dotCompatibilityResume struct {
	database string
	clientID uuid.UUID
	callback string
}

func readDotCompatibilityResumeCallback(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errDotCompatibilityResume
	}
	// The callback belongs only in the already private QA state bind, outside
	// source checkouts. Reject symbolic directories and either form of .git.
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", errDotCompatibilityResume
		}
		if _, err := os.Lstat(filepath.Join(dir, ".git")); !errors.Is(err, os.ErrNotExist) {
			return "", errDotCompatibilityResume
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	before, err := os.Lstat(path)
	if err != nil || !privateDotCompatibilityResumeFile(before) {
		return "", errDotCompatibilityResume
	}
	file, err := os.Open(path)
	if err != nil {
		return "", errDotCompatibilityResume
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(before, opened) || !privateDotCompatibilityResumeFile(opened) {
		return "", errDotCompatibilityResume
	}
	data, err := io.ReadAll(io.LimitReader(file, 8193))
	if err != nil || len(data) > 8192 {
		return "", errDotCompatibilityResume
	}
	callback := strings.TrimSpace(string(data))
	if !domain.ValidMCPChatGPTRedirect(callback) {
		return "", errDotCompatibilityResume
	}
	return callback, nil
}

func privateDotCompatibilityResumeFile(info os.FileInfo) bool {
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 8192 {
		return false
	}
	// Recovery runs on the Linux QA host. Reflection keeps this opt-in test
	// harness portable to compile while failing closed on unsupported metadata.
	metadata := reflect.ValueOf(info.Sys())
	if metadata.Kind() != reflect.Pointer || metadata.IsNil() || metadata.Elem().Kind() != reflect.Struct {
		return false
	}
	links := metadata.Elem().FieldByName("Nlink")
	return links.IsValid() && links.CanUint() && links.Uint() == 1
}

func parseDotCompatibilityResume(name string, clientID uuid.UUID, callback string) (dotCompatibilityResume, error) {
	if name == "" && callback == "" {
		return dotCompatibilityResume{}, nil
	}
	const prefix = "clarin_dot_compat_"
	if clientID == uuid.Nil || !domain.ValidMCPChatGPTRedirect(callback) || len(name) != len(prefix)+32 || !strings.HasPrefix(name, prefix) {
		return dotCompatibilityResume{}, errDotCompatibilityResume
	}
	for _, c := range name[len(prefix):] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return dotCompatibilityResume{}, errDotCompatibilityResume
		}
	}
	return dotCompatibilityResume{database: name, clientID: clientID, callback: callback}, nil
}

func resumeDotCompatibilityHarness(t *testing.T, ctx context.Context, origin, setupKey string, resume dotCompatibilityResume) (*dotCompatibilityHarness, error) {
	t.Helper()
	if _, err := parseDotCompatibilityResume(resume.database, resume.clientID, resume.callback); err != nil || resume.database == "" {
		return nil, errDotCompatibilityResume
	}
	u, err := url.Parse(os.Getenv("MCP_TEST_DATABASE_URL"))
	if err != nil || u.Host == "" {
		return nil, errDotCompatibilityResume
	}
	u.Path = "/" + resume.database
	db, err := pgxpool.New(ctx, u.String())
	if err != nil {
		return nil, errDotCompatibilityResume
	}
	// A resumed database is durable evidence. No CREATE, migration, seed, grant
	// renewal, credential rotation or DROP is allowed, even on setup failure.
	t.Cleanup(db.Close)
	h, err := loadDotCompatibilityResume(ctx, db, resume)
	if err != nil {
		return nil, err
	}
	h.origin, h.setupKey, h.statePath = origin, setupKey, os.Getenv("MCP_EVENTS_COMPAT_STATE_PATH")
	h.blobs, h.operations = make(map[string]dotCompatibilityFixture), make(map[uuid.UUID]string)
	h.state = dotCompatibilityState{Phase: "awaiting_dot_subscription", AttachmentReads: make(map[string]int), InterpretationVerified: make(map[string]bool), FixtureSizes: make(map[string]int), FixtureHashes: make(map[string]string), MissingFixtures: []string{}}
	configureDotCompatibilityHarness(t, h)
	h.client, err = h.server.repos.MCP.GetMessagingClient(ctx, h.account, h.clientID)
	if err != nil {
		return nil, errDotCompatibilityResume
	}
	return h, nil
}

func loadDotCompatibilityResume(ctx context.Context, db *pgxpool.Pool, resume dotCompatibilityResume) (*dotCompatibilityHarness, error) {
	if _, err := parseDotCompatibilityResume(resume.database, resume.clientID, resume.callback); err != nil || resume.database == "" {
		return nil, errDotCompatibilityResume
	}
	tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, errDotCompatibilityResume
	}
	defer tx.Rollback(ctx)
	var database string
	var syntheticOnly bool
	// Referencing the existing projections/columns verifies the baseline schema;
	// absent or incompatible schema fails closed instead of running migrations.
	if err := tx.QueryRow(ctx, `SELECT current_database(),
	 (SELECT count(*)=1 FROM accounts) AND (SELECT count(*)=1 FROM users)
	 AND (SELECT count(*)=1 FROM devices) AND (SELECT count(*)=1 FROM mcp_clients)
	 AND (SELECT count(*)=1 FROM whatsapp_conversation_owners)
	 AND (SELECT count(*)=1 FROM whatsapp_device_owner_epochs)
	 AND (SELECT count(*)=2 FROM chats)`).Scan(&database, &syntheticOnly); err != nil || database != resume.database || !syntheticOnly {
		return nil, errDotCompatibilityResume
	}
	h := &dotCompatibilityHarness{db: db, clientID: resume.clientID}
	if err := tx.QueryRow(ctx, `SELECT c.account_id,u.id,c.sender_device_id,c.sender_epoch_id
	 FROM mcp_clients c JOIN accounts a ON a.id=c.account_id AND a.name='MCP Events QA ficticia'
	 JOIN users u ON u.account_id=c.account_id AND u.id=c.created_by_user_id
	  AND u.username='dot-fixture' AND u.email='dot-fixture@example.invalid' AND u.password_hash='unused'
	 JOIN mcp_chat_account_admins admin ON admin.account_id=c.account_id AND admin.user_id=u.id
	 WHERE c.id=$1::uuid AND c.oauth_redirect_uri=$2::text AND c.name='Dot QA aislado'
	 AND c.status='active' AND c.scope_type='account' AND c.send_only AND c.events_enabled
	 AND c.events_authorized_phone='+12025550101' AND c.token_hash='oauth-only:'||c.id::text`, resume.clientID, resume.callback).
		Scan(&h.account, &h.user, &h.device, &h.epoch); err != nil {
		return nil, errDotCompatibilityResume
	}
	// Keep the checks separate: expanding every authorization/line projection
	// in one many-way join causes avoidable planning work on the CPU-limited QA.
	var validLine, authorized bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM mcp_clients c JOIN mcp_verified_chat_lines l
	 ON l.account_id=c.account_id AND l.device_id=c.sender_device_id AND l.epoch_id=c.sender_epoch_id
	 AND l.owner_id=c.sender_owner_id AND l.phone=c.sender_phone
	 WHERE c.account_id=$1 AND c.id=$2 AND l.device_id=$3 AND l.epoch_id=$4
	 AND l.phone='+12025550100' AND l.name='Asistente QA ficticio' AND l.device_status='connected'
	 AND l.session_fingerprint=l.epoch_id::text)`, h.account, h.clientID, h.device, h.epoch).Scan(&validLine); err != nil || !validLine {
		return nil, errDotCompatibilityResume
	}
	if err := tx.QueryRow(ctx, `SELECT ch.id,outsider.id
	 FROM chats ch JOIN contacts contact ON contact.account_id=ch.account_id AND contact.id=ch.contact_id AND NOT contact.is_group
	 JOIN chats outsider ON outsider.account_id=ch.account_id AND outsider.device_id=ch.device_id AND outsider.jid='12025550102@s.whatsapp.net' AND outsider.canonical_chat_id IS NULL
	 JOIN contacts outsider_contact ON outsider_contact.account_id=ch.account_id AND outsider_contact.id=outsider.contact_id AND NOT outsider_contact.is_group
	 WHERE ch.account_id=$1 AND ch.device_id=$2 AND ch.jid='12025550101@s.whatsapp.net' AND ch.canonical_chat_id IS NULL`, h.account, h.device).
		Scan(&h.chat, &h.outsiderChat); err != nil {
		return nil, errDotCompatibilityResume
	}
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM mcp_authorized_event_grants
	 WHERE account_id=$1 AND client_id=$2 AND user_id=$3 AND device_id=$4 AND epoch_id=$5)`, h.account, h.clientID, h.user, h.device, h.epoch).
		Scan(&authorized); err != nil || !authorized {
		return nil, errDotCompatibilityResume
	}
	var pristine bool
	if err := tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM messages)
	 AND NOT EXISTS(SELECT FROM mcp_event_outbox) AND NOT EXISTS(SELECT FROM mcp_event_subscriptions)
	 AND NOT EXISTS(SELECT FROM mcp_direct_sends) AND NOT EXISTS(SELECT FROM mcp_chat_approvals)
	 AND NOT EXISTS(SELECT FROM media_assets) AND NOT EXISTS(SELECT FROM storage_objects)`).Scan(&pristine); err != nil {
		return nil, errDotCompatibilityResume
	}
	// Legacy QA masters and in-memory blobs/reply ledgers were not persisted.
	// Current recovery is deliberately limited to the pre-emission checkpoint.
	if !pristine {
		return nil, errDotCompatibilityResumeContent
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, errDotCompatibilityResume
	}
	return h, nil
}
