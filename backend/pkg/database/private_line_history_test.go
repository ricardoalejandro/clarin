package database

import (
	"context"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPrivateLineHistorySplit(t *testing.T) {
	raw := os.Getenv("INTEGRITY_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("requires a disposable PostgreSQL database")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() != "127.0.0.1" || u.Path != "/program_survey_integrity_test" {
		t.Fatal("expected dedicated local integration database")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatal("could not open integration database")
	}
	defer db.Close()
	if err = Migrate(db); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	exec := func(query string) {
		t.Helper()
		if _, err := tx.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	exec(`DELETE FROM migration_flags WHERE key='private_line_history_v1';
	CREATE TEMP TABLE line_fixture AS SELECT gen_random_uuid() ac,gen_random_uuid() a,gen_random_uuid() b,
	 gen_random_uuid() owner_a,gen_random_uuid() owner_b,gen_random_uuid() chat,gen_random_uuid() contact;
	INSERT INTO accounts(id,name) SELECT ac,'Synthetic' FROM line_fixture;
	INSERT INTO devices(id,account_id,name) SELECT a,ac,'A' FROM line_fixture UNION ALL SELECT b,ac,'B' FROM line_fixture;
	INSERT INTO whatsapp_conversation_owners(id,account_id,own_pn) SELECT owner_a,ac,'111@s.whatsapp.net' FROM line_fixture
	 UNION ALL SELECT owner_b,ac,'222@s.whatsapp.net' FROM line_fixture;
	INSERT INTO whatsapp_device_owner_epochs(account_id,device_id,owner_id,session_fingerprint)
	 SELECT ac,a,owner_a,'test-a' FROM line_fixture UNION ALL SELECT ac,b,owner_b,'test-b' FROM line_fixture;
	INSERT INTO contacts(id,account_id,jid) SELECT contact,ac,'111@s.whatsapp.net' FROM line_fixture;
	INSERT INTO chats(id,account_id,device_id,contact_id,jid) SELECT chat,ac,b,contact,'111@s.whatsapp.net' FROM line_fixture;
	INSERT INTO messages(account_id,chat_id,device_id,message_id,is_from_me,from_jid,sender,timestamp)
	 SELECT ac,chat,a,'self',true,'111@s.whatsapp.net',NULL::jsonb,now() FROM line_fixture
	 UNION ALL SELECT ac,chat,b,'other',true,'222@s.whatsapp.net',NULL::jsonb,now() FROM line_fixture
	 UNION ALL SELECT ac,chat,NULL,'manual',true,'111:2@s.whatsapp.net','{"origin":"manual"}'::jsonb,now() FROM line_fixture
	 UNION ALL SELECT ac,chat,NULL,'unknown',true,'333@s.whatsapp.net',NULL::jsonb,now() FROM line_fixture;
	CREATE TEMP TABLE original_messages AS SELECT id,message_id FROM messages WHERE account_id=(SELECT ac FROM line_fixture);
	INSERT INTO message_reactions(account_id,chat_id,target_message_id,sender_jid,emoji,timestamp)
	 SELECT ac,chat,'self','111@s.whatsapp.net','test',now() FROM line_fixture;`)
	exec(privateLineHistorySQL)
	exec(privateLineHistorySQL)
	var valid bool
	err = tx.QueryRow(ctx, `SELECT count(*)=4 AND count(DISTINCT c.id)=3
	 AND bool_and(c.contact_id=f.contact AND original.id=m.id AND
	  CASE m.message_id WHEN 'self' THEN c.whatsapp_owner_id=f.owner_a AND c.device_id=f.a
	    WHEN 'manual' THEN c.whatsapp_owner_id=f.owner_a AND m.device_id IS NULL
	    WHEN 'other' THEN c.whatsapp_owner_id=f.owner_b AND c.device_id=f.b
	    WHEN 'unknown' THEN c.channel_key='whatsapp_web' AND c.id=f.chat AND c.device_id IS NULL ELSE false END)
	 AND (SELECT count(*) FROM message_reactions r JOIN messages x ON x.chat_id=r.chat_id AND x.account_id=r.account_id
	  AND x.message_id=r.target_message_id WHERE r.account_id=(SELECT ac FROM line_fixture))=1
	 FROM line_fixture f JOIN messages m ON m.account_id=f.ac JOIN chats c ON c.id=m.chat_id
	 JOIN original_messages original ON original.message_id=m.message_id`).Scan(&valid)
	if err != nil || !valid {
		t.Fatalf("split did not conserve line ownership, history and reactions: %v", err)
	}
}
