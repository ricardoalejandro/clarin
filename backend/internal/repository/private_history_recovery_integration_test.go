package repository

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
)

const historyPN = "51900000117@s.whatsapp.net"
const historyLID = "745217@lid"
const historyPeer = "51900000118@s.whatsapp.net"
const historySession = "synthetic-private-session"

type historyPair struct {
	account, device, root, old uuid.UUID
	ctx                        context.Context
	at                         time.Time
}

func setupHistoryPair(t *testing.T, pool *pgxpool.Pool) historyPair {
	t.Helper()
	account, device := privatePeerFixture(t, pool)
	r := NewRepositories(pool).Chat
	ctx := WithCompanionSession(context.Background(), historySession)
	if _, err := r.BindWhatsAppOwner(ctx, account, device, historyPN, historyLID, historySession); err != nil {
		t.Fatal(err)
	}
	privatePeerProof(t, pool, account, device, historyPeer, "745218@lid")
	root, err := r.GetOrCreate(ctx, account, device, historyPeer, "")
	if err != nil {
		t.Fatal(err)
	}
	old := uuid.New()
	integrityExec(t, pool, `INSERT INTO chats(id,account_id,jid,contact_id,channel_key)
 SELECT $1,account_id,jid,contact_id,'whatsapp_web' FROM chats WHERE account_id=$2 AND id=$3`, old, account, root.ID)
	at := time.Now().UTC().Truncate(time.Second).Add(-1 * time.Hour)
	// Only one provider echo. m1 is independently supported by a verified
	// outgoing reply, m2 has its own LID, m3 was read only in the new import.
	integrityExec(t, pool, `INSERT INTO messages(account_id,device_id,chat_id,message_id,from_jid,is_from_me,is_read,body,timestamp,quoted_message_id,quoted_is_from_me,provider)
	VALUES ($1,NULL,$2,'m1',$3,false,false,'one',$4::timestamptz,NULL,NULL,'whatsapp_web'),
	($1,NULL,$2,'m2','745217:27@lid',true,true,'two',$4::timestamptz+interval '1 second','m1',false,'whatsapp_web'),
	($1,NULL,$2,'m3',$3,false,false,'three',$4::timestamptz+interval '2 seconds',NULL,NULL,'whatsapp_web'),
	($1,$5,$6,'m3',$3,false,true,'three',$4::timestamptz+interval '2 seconds',NULL,NULL,'whatsapp_web'),
	($1,$5,$6,'m4',$7,true,true,'four',$4::timestamptz+interval '3 seconds',NULL,NULL,'whatsapp_web')`, account, old, historyPeer, at, device, root.ID, historyPN)
	return historyPair{account, device, root.ID, old, ctx, at}
}

func (p historyPair) review(t *testing.T, pool *pgxpool.Pool) privateHistoryReview {
	t.Helper()
	tx, err := pool.BeginTx(p.ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(p.ctx)
	v, err := reviewPrivateHistory(p.ctx, tx, p.account, p.device, p.root)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestPrivateHistoryRecoveryRetainsBothPhysicalSources(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	p := setupHistoryPair(t, pool)
	repos := NewRepositories(pool)
	if v := p.review(t, pool); v.decision != "verified" || v.total != 3 || v.matched != 1 || v.unread != 2 {
		t.Fatalf("initial diagnosis %+v", v)
	}
	ids, err := repos.Chat.PrivateHistoryCandidates(p.ctx, p.account, p.device, []uuid.UUID{p.root, p.old, p.root})
	if err != nil || len(ids) != 1 || ids[0] != p.root {
		t.Fatal("wrong scope", ids, err)
	}
	var wg sync.WaitGroup
	success := make(chan bool, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			done, err := repos.Chat.RecoverPrivateHistory(p.ctx, p.account, p.device, p.root, historyPN, historyLID)
			if err != nil {
				t.Error(err)
			}
			success <- done == "recovered"
		}()
	}
	wg.Wait()
	if <-success == <-success {
		t.Fatal("concurrent replay did not commit once")
	}
	if v := p.review(t, pool); v.decision != "linked" {
		t.Fatal(v)
	}
	integrityExec(t, pool, `INSERT INTO message_reactions(account_id,chat_id,target_message_id,sender_jid,emoji,timestamp)
	VALUES ($1,$2,'m1',$4,'👍',NOW()),($1,$2,'m3',$4,'🙏',NOW()),($1,$3,'m3',$4,'🙂',NOW()+interval '1 second')`, p.account, p.old, p.root, historyPeer)
	for emoji, want := range map[string]int{"👍": 1, "🙏": 0, "🙂": 1} {
		chats, total, err := repos.Chat.GetByAccountIDWithFilters(p.ctx, p.account, domain.ChatFilter{Provider: domain.DeviceProviderWhatsAppWeb, HasReaction: true, ReactionEmojis: []string{emoji}, Limit: 10})
		if err != nil || total != want || len(chats) != want || (want == 1 && chats[0].ID != p.root) {
			t.Fatal("reaction filter", emoji, want, total, err)
		}
	}
	reactions, err := repos.Reaction.GetByChatMessageIDs(p.ctx, p.account, p.root, []string{"m3"})
	if err != nil || len(reactions) != 1 || reactions[0].Emoji != "🙂" || reactions[0].ChatID != p.root {
		t.Fatal("reaction projection", err)
	}
	if all, err := repos.Reaction.GetByChatID(p.ctx, p.account, p.root); err != nil || len(all) != 2 {
		t.Fatal("all reactions", err)
	}
	chat, err := repos.Chat.GetByID(p.ctx, p.old)
	if err != nil || chat == nil || chat.ID != p.root || chat.UnreadCount != 2 || len(chat.AliasChatIDs) != 1 || chat.AliasChatIDs[0] != p.old {
		t.Fatalf("bad projection %+v, %v", chat, err)
	}
	messages, err := repos.Message.GetWindowByChatID(p.ctx, p.account, p.root, 50, 0)
	if err != nil || len(messages) != 4 {
		t.Fatalf("visible history %v: %v", len(messages), err)
	}
	for i, id := range []string{"m1", "m2", "m3", "m4"} {
		if messages[i].MessageID != id || messages[i].ChatID != p.root {
			t.Fatalf("wrong logical history at %d", i)
		}
	}
	var count int
	integrityScanCount(t, pool, `SELECT count(*) FROM messages WHERE account_id=$1`, p.account, &count)
	if count != 5 {
		t.Fatal("physical source rows lost")
	}
	if err = pool.QueryRow(p.ctx, `SELECT count(*) FROM messages WHERE account_id=$1 AND chat_id=$2 AND device_id IS NULL`, p.account, p.old).Scan(&count); err != nil || count != 3 {
		t.Fatal("origin rewritten", err)
	}
	if _, _, err = repos.Chat.MarkAsRead(p.ctx, p.account, p.root, "m3"); err != nil {
		t.Fatal(err)
	}
	if chat, err = repos.Chat.GetByID(p.ctx, p.root); err != nil || chat.UnreadCount != 0 {
		t.Fatal("read did not span replicas", err)
	}
	from := historyPN
	kind := "text"
	if err = repos.Message.Create(p.ctx, &domain.Message{AccountID: p.account, DeviceID: &p.device, ChatID: p.root, MessageID: "m2", MessageType: &kind, FromJID: &from, IsFromMe: true, IsRead: true, Timestamp: p.at.Add(time.Second), Body: strPtrHistory("two"), Sender: &domain.MessageSender{Origin: "history"}}); err != nil {
		t.Fatal(err)
	}
	if messages, err = repos.Message.GetWindowByChatID(p.ctx, p.account, p.root, 50, 0); err != nil || len(messages) != 4 {
		t.Fatal("late echo appeared twice", len(messages), err)
	}
	// A later conflicting delivery must not be collapsed just because it
	// copied a provider ID and timestamp from this destination.
	integrityExec(t, pool, `INSERT INTO messages(account_id,device_id,chat_id,message_id,from_jid,is_from_me,body,timestamp,provider)
	VALUES($1,$2,$3,'m1','51900000999@s.whatsapp.net',false,'one',$4,'whatsapp_web')`, p.account, p.device, p.root, p.at)
	if err := repos.Message.ReconcileConversationMessage(p.ctx, p.account, p.root, "m1"); err != nil {
		t.Fatal(err)
	}
	integrityScanCount(t, pool, `SELECT count(*) FROM whatsapp_message_aliases a JOIN messages m ON m.account_id=a.account_id AND m.id=a.alias_message_id WHERE a.account_id=$1 AND m.message_id='m1'`, p.account, &count)
	if count != 0 {
		t.Fatal("conflicting echo became an alias")
	}
	if err = repos.Message.MarkAsRevoked(p.ctx, p.account, p.root, "m3"); err != nil {
		t.Fatal(err)
	}
	integrityScanCount(t, pool, `SELECT count(*) FROM messages WHERE account_id=$1 AND message_id='m3' AND is_revoked`, p.account, &count)
	if count != 2 {
		t.Fatal("a revoked replica was still readable")
	}
}

func strPtrHistory(value string) *string { return &value }

const privateHistoryUnlinkSQL = `
-- Maintenance only. Run inside an explicit transaction, with all five
-- parameters from the reviewed account, root, source and their revisions.
-- Keep the source blocked from future automatic recovery. No message content,
-- restrictive flags, read/receipt state or CRM entity is changed.
WITH locked AS MATERIALIZED (
 SELECT * FROM chats WHERE account_id=$1 AND id IN ($2,$3) ORDER BY id FOR UPDATE
), pair AS (
 SELECT c.account_id,c.id AS root,h.id AS historical
 FROM locked c JOIN locked h ON h.account_id=c.account_id AND h.canonical_chat_id=c.id
   AND h.whatsapp_owner_id=c.whatsapp_owner_id AND h.contact_id=c.contact_id
 WHERE c.id=$2 AND h.id=$3 AND c.binding_revision=$4::bigint AND h.binding_revision=$5::bigint
   AND c.canonical_chat_id IS NULL AND c.channel_key='whatsapp_web_owner:'||c.whatsapp_owner_id::text
   AND c.jid ~ '^[0-9]+@(s[.]whatsapp[.]net|lid)$'
   AND h.device_id IS NULL AND h.channel_key='whatsapp_web' AND h.binding_state='verified_continuity'
   AND h.jid ~ '^[0-9]+@(s[.]whatsapp[.]net|lid)$'
), detached AS (
 DELETE FROM whatsapp_message_aliases a USING pair p,messages m,messages k
 WHERE a.account_id=p.account_id AND m.account_id=p.account_id AND k.account_id=p.account_id
   AND m.id=a.alias_message_id AND k.id=a.canonical_message_id
   AND (m.chat_id,k.chat_id) IN ((p.root,p.historical),(p.historical,p.root))
 RETURNING a.alias_message_id
), restored AS (
 UPDATE chats c SET canonical_chat_id=NULL,
   whatsapp_owner_id=CASE WHEN c.id=p.historical THEN NULL ELSE c.whatsapp_owner_id END,
   binding_state=CASE WHEN c.id=p.historical THEN 'conflict' ELSE c.binding_state END,
   binding_revision=c.binding_revision+1,state_version=c.state_version+1,updated_at=now(),
   unread_count=(SELECT count(*) FROM messages m WHERE m.account_id=c.account_id AND m.chat_id=c.id
      AND NOT m.is_from_me AND NOT m.is_read AND NOT coalesce(m.is_revoked,false))
 FROM pair p WHERE c.account_id=p.account_id AND c.id IN (p.root,p.historical)
 RETURNING c.id
)
SELECT (SELECT count(*) FROM restored) AS chats,(SELECT count(*) FROM detached) AS replicas
`

func TestPrivateHistoryRecoveryUnlinkIsGuardedAndReversible(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	p := setupHistoryPair(t, pool)
	repos := NewRepositories(pool)
	if done, err := repos.Chat.RecoverPrivateHistory(p.ctx, p.account, p.device, p.root, historyPN, historyLID); done != "recovered" || err != nil {
		t.Fatal("link failed", err)
	}
	chats, total, err := repos.Chat.GetByAccountIDWithFilters(p.ctx, p.account, domain.ChatFilter{Provider: domain.DeviceProviderWhatsAppWeb, UnreadOnly: true, Limit: 1, DeviceIDs: []uuid.UUID{p.device}})
	if err != nil || total != 1 || len(chats) != 1 || chats[0].ID != p.root {
		t.Fatalf("unread filter failed %v %d %v", chats, total, err)
	}
	if err := repos.Message.UpdateBody(p.ctx, p.account, p.root, "m3", "Edited"); err != nil {
		t.Fatal(err)
	}
	var count int
	integrityScanCount(t, pool, `SELECT count(*) FROM messages WHERE account_id=$1 AND message_id='m3' AND body='Edited' AND is_edited`, p.account, &count)
	if count != 2 {
		t.Fatal("edit skipped a replica")
	}
	var rootRev, oldRev int64
	if err := pool.QueryRow(p.ctx, `SELECT c.binding_revision,h.binding_revision FROM chats c JOIN chats h ON h.account_id=c.account_id AND h.canonical_chat_id=c.id WHERE c.account_id=$1 AND c.id=$2 AND h.id=$3`, p.account, p.root, p.old).Scan(&rootRev, &oldRev); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		account                 uuid.UUID
		revision                int64
		wantChats, wantReplicas int
	}{
		{uuid.New(), rootRev, 0, 0}, {p.account, rootRev + 1, 0, 0}, {p.account, rootRev, 2, 1}, {p.account, rootRev, 0, 0},
	} {
		var chats, replicas int
		if err := pool.QueryRow(p.ctx, privateHistoryUnlinkSQL, tc.account, p.root, p.old, tc.revision, oldRev).Scan(&chats, &replicas); err != nil || chats != tc.wantChats || replicas != tc.wantReplicas {
			t.Fatal(chats, replicas, err)
		}
	}
	if done, err := repos.Chat.RecoverPrivateHistory(p.ctx, p.account, p.device, p.root, historyPN, historyLID); err != nil || done == "recovered" {
		t.Fatal("manual review bypassed", err)
	}
	if old, err := repos.Chat.GetByID(p.ctx, p.old); err != nil || old.ID != p.old || old.DeviceID != nil || old.BindingState != "conflict" || old.UnreadCount != 2 {
		t.Fatal("orphan not restored", err)
	}
	if _, total, err := repos.Chat.GetByAccountIDWithFilters(p.ctx, p.account, domain.ChatFilter{Provider: domain.DeviceProviderWhatsAppWeb, Limit: 50}); err != nil || total != 2 {
		t.Fatal("expected both roots", total, err)
	}
}

func TestPrivateHistoryRecoveryRelinkSameOwnerOnly(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	p := setupHistoryPair(t, pool)
	r := NewRepositories(pool).Chat
	if done, err := r.RecoverPrivateHistory(p.ctx, p.account, p.device, p.root, historyPN, historyLID); done != "recovered" || err != nil {
		t.Fatal("link failed", err)
	}
	if err := r.EndWhatsAppOwnerEpoch(p.ctx, p.account, p.device); err != nil {
		t.Fatal(err)
	}
	integrityExec(t, pool, `DELETE FROM devices WHERE account_id=$1 AND id=$2`, p.account, p.device)
	replacement := uuid.New()
	integrityExec(t, pool, `INSERT INTO devices(id,account_id,name,status) VALUES($1,$2,'re-linked','connected')`, replacement, p.account)
	for _, unverified := range []string{"", "900900@lid"} {
		if _, err := r.BindWhatsAppOwner(p.ctx, p.account, replacement, historyPN, unverified, "fresh-session"); !errors.Is(err, ErrWhatsAppOwnerConflict) {
			t.Fatal("phone reuse claimed a retired identity", err)
		}
	}
	if _, err := r.BindWhatsAppOwner(p.ctx, p.account, replacement, historyPN, historyLID, "fresh-session"); err != nil {
		t.Fatal(err)
	}
	chat, err := r.GetOrCreate(WithCompanionSession(p.ctx, "fresh-session"), p.account, replacement, historyPeer, "")
	if err != nil || chat.ID != p.root || chat.DeviceID == nil || *chat.DeviceID != replacement {
		t.Fatal("new registration did not reuse the verified conversation", err)
	}
	if _, err := r.BindWhatsAppOwner(p.ctx, p.account, replacement, "51900000912@s.whatsapp.net", "900912@lid", "another-owner"); err != nil {
		t.Fatal(err)
	}
	saved, err := r.GetByID(p.ctx, p.old)
	if err != nil || saved.ID != p.root || saved.DeviceID != nil || saved.BindingState != "pending" {
		t.Fatal("different line inherited history", err)
	}
}

func TestPrivateHistoryRecoveryRejectsUnverifiedAndStale(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	p := setupHistoryPair(t, pool)
	r := NewRepositories(pool).Chat
	for _, invalid := range []historyPair{
		{uuid.New(), p.device, p.root, p.old, p.ctx, p.at},
		{p.account, uuid.New(), p.root, p.old, p.ctx, p.at},
		{p.account, p.device, p.root, p.old, WithCompanionSession(p.ctx, "retired"), p.at},
		{p.account, p.device, p.root, p.old, context.Background(), p.at},
	} {
		if done, err := r.RecoverPrivateHistory(invalid.ctx, invalid.account, invalid.device, invalid.root, historyPN, historyLID); done == "recovered" || !errors.Is(err, ErrWhatsAppIdentitySessionChanged) {
			t.Fatal("wrong actor accepted", err)
		}
	}
	for _, test := range []struct{ name, sql, want string }{
		{"foreign author", `UPDATE messages SET from_jid='745219@lid' WHERE chat_id=$1 AND message_id='m2'`, "conflict"},
		{"other direction", `UPDATE messages SET is_from_me=true WHERE chat_id=$1 AND message_id='m3'`, "conflict"},
		{"timestamp conflict", `UPDATE messages SET timestamp=timestamp-interval '1 minute' WHERE chat_id=$1 AND message_id='m3'`, "conflict"},
		{"unsupported incoming", `UPDATE messages SET quoted_message_id=NULL WHERE chat_id=$1 AND message_id='m2'`, "insufficient"},
		{"reconstructed phone", `UPDATE messages SET from_jid='51900000117@s.whatsapp.net',sender='{"origin":"history"}' WHERE chat_id=$1 AND message_id='m2'`, "insufficient"},
		{"same contact another peer", `UPDATE chats SET jid='51900000999@s.whatsapp.net' WHERE id=$1`, "no_candidate"},
		{"verified peer alias", `UPDATE chats SET jid='745218@lid' WHERE id=$1`, "verified"},
		{"different content", `UPDATE messages SET body='changed' WHERE chat_id=$1 AND message_id='m3'`, "conflict"},
	} {
		t.Run(test.name, func(t *testing.T) {
			tx, err := pool.Begin(p.ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(p.ctx)
			integrityExec(t, tx, test.sql, p.old)
			v, err := reviewPrivateHistory(p.ctx, tx, p.account, p.device, p.root)
			if err != nil || v.decision != test.want {
				t.Fatalf("got %+v, %v", v, err)
			}
		})
	}
	integrityExec(t, pool, `UPDATE messages SET from_jid='70003@lid' WHERE chat_id=$1 AND message_id='m2'`, p.old)
	if done, err := r.RecoverPrivateHistory(p.ctx, p.account, p.device, p.root, historyPN, historyLID); err != nil || done == "recovered" {
		t.Fatal("mixed sources combined", err)
	}
	if id, err := r.ResolveCanonicalChatID(p.ctx, p.account, p.old); err != nil || id != p.old {
		t.Fatal("unsafe source hidden", err)
	}
}
