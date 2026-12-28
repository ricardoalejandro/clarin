package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

func TestReviewChatsConvergeOnVerifiedDestination(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		p, l, copies          int
		sameParent, ambiguous bool
	}{
		{"A04", 16, 14, 14, false, false}, {"C01", 22, 20, 20, true, false}, {"A03", 5, 4, 3, false, true},
		{"disjoint", 5, 3, 0, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool := programSurveyIntegrityPool(t)
			account, device := privatePeerFixture(t, pool)
			a := ReviewAccess{Account: account, Chats: true, Leads: true}
			ctx := WithCompanionSession(context.Background(), historySession)
			r := NewRepositories(pool)
			if _, err := r.Chat.BindWhatsAppOwner(ctx, account, device, historyPN, historyLID, historySession); err != nil {
				t.Fatal(err)
			}
			const lid = "7003@lid"
			p, err := r.Chat.GetOrCreate(ctx, account, device, historyPeer, "QA PN")
			if err != nil {
				t.Fatal(err)
			}
			l, err := r.Chat.GetOrCreate(ctx, account, device, lid, "QA LID")
			if err != nil {
				t.Fatal(err)
			}
			q := ReviewRequest{Kind: "contacts", KeepID: *p.ContactID, MergeIDs: []uuid.UUID{*l.ContactID}}
			if tc.sameParent {
				integrityExec(t, pool, `UPDATE chats SET contact_id=$3 WHERE account_id=$1 AND id=$2`, account, l.ID, *p.ContactID)
				integrityExec(t, pool, `DELETE FROM contacts WHERE account_id=$1 AND id=$2`, account, *l.ContactID)
				q.Kind = "chats"
				q.MergeIDs = nil
			}
			at := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
			for _, chat := range []*domain.Chat{p, l} {
				count := tc.p
				if chat == l {
					count = tc.l
				}
				integrityExec(t, pool, `INSERT INTO messages(account_id,device_id,chat_id,message_id,message_type,provider,body,timestamp,
      from_jid,is_from_me,is_read,is_view_once)
      SELECT $1,$2,$3,CASE WHEN i<=$6::int THEN 'QA' ELSE $3::uuid::text END||i,'text','whatsapp_web','QA',
        $5::timestamptz+(i+CASE WHEN i=3 AND $9::bool THEN 1 ELSE 0 END)*interval '1 second',
        CASE WHEN i%2=0 THEN $7::text ELSE $4::text END,i%2=0,i%2=0,i=1 AND $10::bool
      FROM generate_series(1,$8::int) i`, account, device, chat.ID, chat.JID, at, tc.copies, historyPN, count, tc.ambiguous && chat == l, chat == l)
			}
			if tc.copies > 0 {
				if _, err = r.Reaction.Upsert(ctx, &domain.MessageReaction{AccountID: account, ChatID: l.ID, TargetMessageID: "QA2", SenderJID: lid, Emoji: "🙂", Timestamp: at}); err != nil {
					t.Fatal(err)
				}
				integrityExec(t, pool, `UPDATE messages SET is_revoked=true,body=NULL WHERE account_id=$1 AND chat_id=$2 AND message_id='QA2'`, account, l.ID)
				integrityExec(t, pool, `UPDATE messages SET quoted_message_id='QA2',quoted_body='QA' WHERE account_id=$1 AND message_id='QA3'`, account)
			} else {
				integrityExec(t, pool, `UPDATE chats SET waiting_since=NULL WHERE account_id=$1 AND id=$2`, account, p.ID)
			}
			privatePeerProof(t, pool, account, device, historyPeer, lid)
			preview, err := r.Contact.PreviewMergeContactsForActor(ctx, a, q)
			if err != nil {
				t.Fatal(err)
			}
			if preview.Conflict != "" || len(preview.Conversations) != 1 {
				t.Fatalf("no verified plan: conflict=%t rows=%d", preview.Conflict != "", len(preview.Conversations))
			}
			plan := preview.Conversations[0]
			expected := tc.p + tc.l - tc.copies
			if tc.ambiguous {
				expected++
			}
			if !plan.Verified || plan.RootID != p.ID || plan.Sources != 2 || plan.Messages != tc.p+tc.l || plan.Visible != expected {
				t.Fatalf("bad plan: verified=%t roots=%d physical=%d visible=%d", plan.Verified, plan.Sources, plan.Messages, plan.Visible)
			}
			q.Token = preview.Token
			if _, err = r.Contact.MergeContactsForActor(ctx, a, q); err != nil {
				t.Fatal(err)
			}
			checkPage := func(want int) {
				t.Helper()
				seen := map[uuid.UUID]bool{}
				for offset := 0; offset < want; offset += 5 {
					page, e := r.Message.GetWindowByChatID(ctx, account, l.ID, 5, offset)
					if e != nil {
						t.Fatal(e)
					}
					for _, m := range page {
						if seen[m.ID] || m.ChatID != p.ID {
							t.Fatal("duplicate or unprojected message")
						}
						if m.MessageID == "QA1" && !m.IsViewOnce {
							t.Fatal("weakened view once")
						}
						if m.MessageID == "QA2" && (!m.IsRevoked || m.Body != nil) {
							t.Fatal("revoked content recovered")
						}
						if m.MessageID == "QA3" && (m.QuotedMessageID == nil || m.QuotedBody != nil) {
							t.Fatal("protected quote preview exposed or reference lost")
						}
						seen[m.ID] = true
					}
				}
				if len(seen) != want {
					t.Fatalf("visible=%d, want %d", len(seen), want)
				}
			}
			checkPage(expected)
			if tc.copies > 0 {
				reactions, e := r.Reaction.GetByChatID(ctx, account, p.ID)
				if e != nil || len(reactions) != 1 || reactions[0].ChatID != p.ID {
					t.Fatalf("missing source reaction: %v", e)
				}
			}
			if tc.ambiguous {
				if err = r.Message.MarkAsRevoked(ctx, account, p.ID, "QA3"); !errors.Is(err, ErrMessageIdentityAmbiguous) {
					t.Fatalf("ambiguous revocation accepted: %v", err)
				}
				return
			}
			if tc.copies >= 4 {
				if err = r.Message.MarkAsRevoked(ctx, account, l.ID, "QA4"); err != nil {
					t.Fatal(err)
				}
				var count int
				integrityScanCount(t, pool, `SELECT count(*) FROM messages WHERE account_id=$1 AND message_id='QA4' AND is_revoked AND body IS NULL`, account, &count)
				if count != 2 {
					t.Fatal("revocation skipped a copy")
				}
			}
			for _, jid := range []string{lid, historyPeer} {
				got, e := r.Chat.GetOrCreateFromMessage(ctx, account, device, jid, "")
				if e != nil || got.ID != p.ID || *got.ContactID != q.KeepID {
					t.Fatalf("reopened a second route: %v", e)
				}
				got, e = r.Chat.GetOrCreateForContact(ctx, account, device, q.KeepID, jid, "", "")
				if e != nil || got.ID != p.ID {
					t.Fatalf("selected contact opened wrong route: %v", e)
				}
			}
			body, kind := "same", "text"
			native := lid
			if tc.copies == 0 {
				pending, count, e := r.Chat.GetByAccountIDWithFilters(ctx, account, domain.ChatFilter{PendingOnly: true, Limit: 10})
				if e != nil || count != 1 || len(pending) != 1 || !pending[0].NeedsReply || pending[0].ID != p.ID {
					t.Fatalf("pending source lost: %v", e)
				}
				previousBody := "QA"
				replayed := &domain.Message{AccountID: account, DeviceID: &device, ChatID: p.ID, Body: &previousBody, MessageType: &kind, FromJID: &native, Timestamp: at.Add(time.Second), MessageID: l.ID.String() + "1"}
				if err = r.Message.Create(ctx, replayed); !errors.Is(err, pgx.ErrNoRows) {
					t.Fatalf("historical replay notified again: %v", err)
				}
				checkPage(expected)
			}
			delayed := &domain.Message{AccountID: account, DeviceID: &device, ChatID: l.ID, Body: &body, MessageType: &kind, FromJID: &native, Timestamp: at.Add(time.Minute), MessageID: "delayed"}
			stale := domain.WithMessageSendContext(ctx, domain.MessageSendContext{AccountID: account, ChatID: l.ID})
			if err = r.Message.Create(stale, delayed); !errors.Is(err, ErrChatBindingChanged) {
				t.Fatalf("stale composer redirected: %v", err)
			}
			if err = r.Message.Create(ctx, delayed); err != nil || delayed.ChatID != p.ID {
				t.Fatalf("late inbound not recovered: %v", err)
			}
			expected++
			incoming := func(jid, providerID string) error {
				got, e := r.Chat.GetOrCreateFromMessage(ctx, account, device, jid, "")
				if e != nil {
					return e
				}
				return r.Message.Create(ctx, &domain.Message{AccountID: account, DeviceID: &device, ChatID: got.ID, Body: &body, MessageType: &kind, FromJID: &jid, Timestamp: at.Add(time.Hour), MessageID: providerID})
			}
			if err = incoming(lid, "new"); err != nil {
				t.Fatal(err)
			}
			if err = incoming(historyPeer, "new"); !errors.Is(err, pgx.ErrNoRows) {
				t.Fatalf("echo was not suppressed: %v", err)
			}
			checkPage(expected + 1)
			if err = incoming(historyPeer, "repeat"); err != nil {
				t.Fatal(err)
			}
			checkPage(expected + 2)
			privatePeerCounts(t, pool, account, 1, 2, 0)
			privatePeerProof(t, pool, account, device, historyPeer, "7999@lid")
			if _, err = r.Chat.GetOrCreate(ctx, account, device, historyPeer, ""); !errors.Is(err, ErrChatBindingChanged) {
				t.Fatalf("reassigned pair allowed: %v", err)
			}
			current, err := r.Chat.GetByID(ctx, l.ID)
			if err != nil || current.BindingState != "conflict" {
				t.Fatalf("reassigned pair still writable: %v", err)
			}
			checkPage(expected + 2)
		})
	}
}
