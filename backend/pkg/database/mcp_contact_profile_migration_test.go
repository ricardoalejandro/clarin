package database

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func checkMCPContactProfileUpgrade(t *testing.T, ctx context.Context, db *pgxpool.Pool, exec func(string, ...any), check func(string)) {
	t.Helper()
	reject := func(query string) {
		t.Helper()
		_, err := db.Exec(ctx, query)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Fatalf("expected contact profile constraint violation for %s, got %v", query, err)
		}
	}
	check(`SELECT count(*)=1 FROM schema_migrations WHERE id='202612310001_mcp_contacts_only'`)
	check(`SELECT count(*)=1 FROM goose_db_version WHERE version_id=202612310001 AND is_applied`)
	check(`SELECT count(DISTINCT account_id)=2 AND bool_and(NOT contacts_only) FROM mcp_clients`)
	reject(`UPDATE mcp_clients SET contacts_only=true WHERE NOT events_enabled`)
	reject(`INSERT INTO mcp_clients(contacts_only) VALUES(true)`)
	exec(`INSERT INTO mcp_clients(account_id,contacts_only) SELECT id,true FROM accounts CROSS JOIN generate_series(1,3)`)
	check(`SELECT count(*)=6 AND count(DISTINCT account_id)=2 AND bool_and(contact_revision=1)
        FROM mcp_clients WHERE contacts_only`)
	for _, setting := range []string{
		"contacts_only=false", "send_only=true", "sender_device_id=gen_random_uuid()",
		"read_device_id=gen_random_uuid()", "notice_team=true", "file_download_mode='trusted'",
		"account_id=(SELECT a.id FROM accounts a WHERE a.id<>mcp_clients.account_id)",
	} {
		reject("UPDATE mcp_clients SET " + setting + " WHERE contacts_only")
	}
	reject(`INSERT INTO mcp_sessions(id,client_id,scope,contact_revision)
        SELECT gen_random_uuid(),id,'mcp:contacts',contact_revision FROM mcp_clients WHERE contacts_only`)
	exec(`UPDATE mcp_clients SET contact_tools=ARRAY['get_contact']`)
	for _, table := range []string{"mcp_sessions", "mcp_oauth_codes"} {
		insert := "INSERT INTO " + table + "(id,client_id,scope,contact_revision) SELECT gen_random_uuid(),id,"
		for _, grant := range []string{
			"'mcp:read',NULL", "'mcp:send',contact_revision", "'mcp:read mcp:contacts',contact_revision",
			"'mcp:contacts',NULL", "'mcp:contacts',contact_revision-1",
		} {
			reject(insert + grant + " FROM mcp_clients WHERE contacts_only")
		}
		reject(insert + "'mcp:contacts',contact_revision FROM mcp_clients WHERE NOT contacts_only")
		exec(insert + "'mcp:read',NULL FROM mcp_clients WHERE NOT contacts_only")
		exec(insert + "'mcp:contacts',contact_revision FROM mcp_clients WHERE contacts_only")
		reject("UPDATE " + table + " SET scope='mcp:read' WHERE scope='mcp:contacts'")
		reject("UPDATE " + table + " SET contact_revision=NULL WHERE scope='mcp:contacts'")
	}
	// Reverting the authorized Dot phone must not revive consent for a
	// previous recipient. Other connections keep their own revisions.
	exec(`UPDATE mcp_clients SET events_authorized_phone='+12025550104' WHERE events_enabled;
        UPDATE mcp_clients SET events_authorized_phone='+12025550103' WHERE events_enabled`)
	check(`SELECT bool_and(contact_revision=CASE WHEN events_enabled THEN 4 ELSE 2 END) FROM mcp_clients`)
	exec(`ALTER TABLE mcp_sessions DISABLE TRIGGER mcp_contacts_only_session`)
	if _, err := MigrationStatus(ctx, db); err == nil {
		t.Fatal("disabled contacts-only scope guard accepted")
	}
	exec(`ALTER TABLE mcp_sessions ENABLE TRIGGER mcp_contacts_only_session`)
}
