package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

func TestMessageAlbumIntegrity(t *testing.T) {
	db := programSurveyIntegrityPool(t)
	f := integrityProgram(t, db)
	repos := NewRepositories(db)
	ctx := context.Background()
	device := uuid.New()
	integrityExec(t, db, `INSERT INTO devices(id,account_id,name,status) VALUES($1,$2,'Synthetic album','connected')`, device, f.account)
	chat, err := repos.Chat.GetOrCreate(ctx, f.account, device, "51900000123@s.whatsapp.net", "Synthetic album")
	if err != nil {
		t.Fatal(err)
	}
	kind, status, id, index := domain.MessageTypeImage, "received", "wa:Album-1", int32(0)
	body := "synthetic album"
	source := &domain.Message{Body: &body, AccountID: f.account, DeviceID: &device, ChatID: chat.ID, MessageID: uuid.NewString(), MessageType: &kind, Status: &status, Timestamp: time.Now().UTC(), AlbumID: &id, AlbumIndex: &index}
	if err = repos.Message.Create(ctx, source); err != nil {
		t.Fatal(err)
	}
	check := func(item *domain.Message) {
		t.Helper()
		if item.AlbumID == nil || *item.AlbumID != id || item.AlbumIndex == nil || *item.AlbumIndex != index || item.ID != source.ID {
			t.Fatal("lost album metadata")
		}
	}
	found, err := repos.Message.GetByReference(ctx, f.account, chat.ID, source.MessageID)
	if err != nil {
		t.Fatal(err)
	}
	check(found)
	page, err := repos.Message.GetWindowByChatID(ctx, f.account, chat.ID, 50, 0)
	if err != nil || len(page) != 1 {
		t.Fatalf("history: %v", err)
	}
	check(page[0])
	hits, count, err := repos.Message.SearchByChat(ctx, f.account, chat.ID, "synthetic album", 10, 0)
	if err != nil || count != 1 || len(hits) != 1 {
		t.Fatalf("search: %v", err)
	}
	check(hits[0])

	// The WhatsApp echo can arrive first. The confirmed local send must
	// annotate that exact row instead of adding a duplicate attachment.
	echo := &domain.Message{AccountID: f.account, DeviceID: &device, ChatID: chat.ID, MessageID: uuid.NewString(), MessageType: &kind, Status: &status, Timestamp: time.Now().UTC(), IsFromMe: true, Sender: &domain.MessageSender{Origin: "whatsapp_external"}}
	if err = repos.Message.Create(ctx, echo); err != nil {
		t.Fatal(err)
	}
	localID := "local:" + uuid.NewString()
	local := *echo
	local.ID = uuid.Nil
	send := domain.WithMessageSendContext(ctx, domain.MessageSendContext{
		AccountID: f.account, ChatID: chat.ID, Sender: domain.MessageSender{UserID: &f.user, Origin: "manual"},
		AlbumID: &localID, AlbumIndex: &index, DeferAttention: true,
	})
	if err = repos.Message.Create(send, &local); err != nil {
		t.Fatal(err)
	}
	reloaded, err := repos.Message.GetByReference(ctx, f.account, chat.ID, local.MessageID)
	if err != nil || reloaded.ID != echo.ID || reloaded.AlbumID == nil || *reloaded.AlbumID != localID || reloaded.AlbumIndex == nil || *reloaded.AlbumIndex != index {
		t.Fatalf("local send lost association: %v", err)
	}

	if item, _ := repos.Message.GetByReference(ctx, uuid.New(), chat.ID, source.MessageID); item != nil {
		t.Fatal("cross-account lookup")
	}
}
