package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

func TestPrivateWebChatLines(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	account, a := privatePeerFixture(t, pool)
	ctx := context.Background()
	repos := NewRepositories(pool)
	b := uuid.New()
	integrityExec(t, pool, `INSERT INTO devices(id,account_id,name,status) VALUES($1,$2,'Second line','connected')`, b, account)
	pnA, pnB := "51900000001@s.whatsapp.net", "51900000002@s.whatsapp.net"
	first, err := repos.Chat.GetOrCreate(ctx, account, a, pnA, "")
	if err != nil {
		t.Fatal(err)
	}
	bind := func(device uuid.UUID, pn, fingerprint string) uuid.UUID {
		t.Helper()
		owner, err := repos.Chat.BindWhatsAppOwner(ctx, account, device, pn, "", fingerprint)
		if err != nil {
			t.Fatal(err)
		}
		return owner
	}
	ownerA := bind(a, pnA, "first-a")
	bind(b, pnB, "first-b")
	create := func(device uuid.UUID, pn string) *domain.Chat {
		t.Helper()
		chat, err := repos.Chat.GetOrCreate(ctx, account, device, pn, "")
		if err != nil {
			t.Fatal(err)
		}
		return chat
	}
	aa, ba, ab, bb := create(a, pnA), create(b, pnA), create(a, pnB), create(b, pnB)
	seen := map[uuid.UUID]bool{}
	for _, chat := range []*domain.Chat{aa, ba, ab, bb} {
		seen[chat.ID] = true
	}
	if len(seen) != 4 || aa.ID != first.ID || *aa.ContactID != *ba.ContactID || *ab.ContactID != *bb.ContactID {
		t.Fatal("private histories must be distinct per line, preserve the initial history, and share only the Contact")
	}
	if chat, err := repos.Chat.FindByJID(ctx, account, pnA); err != nil || chat != nil {
		t.Fatal("ambiguous global selection", err)
	}
	for _, chat := range []*domain.Chat{aa, ba} {
		integrityExec(t, pool, `INSERT INTO messages(account_id,chat_id,device_id,message_id,is_from_me,status,timestamp)
		 VALUES($1,$2,$3,'identical-provider-id',true,'sent',now())`, account, chat.ID, *chat.DeviceID)
	}
	if err := repos.Message.UpdateStatusUpgrade(ctx, account, aa.ID, "identical-provider-id", "delivered", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := repos.Message.MarkAsRevoked(ctx, account, aa.ID, "identical-provider-id"); err != nil {
		t.Fatal(err)
	}
	var untouched bool
	if err := pool.QueryRow(ctx, `SELECT status='sent' AND NOT COALESCE(is_revoked,false) FROM messages WHERE account_id=$1 AND chat_id=$2 AND message_id='identical-provider-id'`, account, ba.ID).Scan(&untouched); err != nil || !untouched {
		t.Fatal("receipt or revocation crossed lines", err)
	}
	bind(a, "51900000003@s.whatsapp.net", "new-number")
	saved, err := repos.Chat.GetByID(ctx, aa.ID)
	if err != nil || saved.DeviceID != nil || saved.WhatsAppOwnerID == nil || *saved.WhatsAppOwnerID != ownerA || saved.BindingState != "pending" {
		t.Fatal("prior line was rebound to a new number", err)
	}
	if chat := create(a, pnA); chat.ID == aa.ID || chat.ID == ba.ID {
		t.Fatal("new number reused prior history")
	}
	priorSession := WithCompanionSession(ctx, "first-a")
	if chat, err := repos.Chat.GetOrCreate(priorSession, account, a, pnB, ""); err == nil || chat != nil {
		t.Fatal("an event from the previous pairing could write a chat for the new number")
	}
	if chat, err := repos.Chat.FindByDeviceJID(priorSession, account, a, pnA); err != nil || chat != nil {
		t.Fatal("a receipt from the previous pairing could resolve a live chat", err)
	}
}
