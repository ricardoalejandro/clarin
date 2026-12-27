package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/whatsapp"
)

func TestContactChatOptions(t *testing.T) {
	line, other := uuid.New(), uuid.New()
	status, cloud := domain.DeviceStatusConnected, domain.DeviceProviderWhatsAppCloudAPI
	caps := &domain.DeviceRuntimeCapabilities{CanStartChat: true, CanCheckWhatsApp: true}
	devices := []*domain.Device{
		{ID: line, Status: &status},
		{ID: other, Status: &status, RuntimeCapabilities: caps},
		{ID: uuid.New(), Status: &status, Provider: &cloud, RuntimeCapabilities: caps},
	}
	chats := []*domain.Chat{
		{ID: uuid.New(), DeviceID: &line, JID: "12345678@lid", BindingState: "verified_continuity"},
		{ID: uuid.New(), DeviceID: &line, JID: "12345679@lid", BindingState: "conflict"},
		{ID: uuid.New(), JID: "12345680@lid", BindingState: "pending"},
	}
	options := contactChatOptions(chats, devices, false)
	if len(options) != 3 || options[0].HistoryOnly || options[0].ExistingChat != chats[0] ||
		!options[1].HistoryOnly || !options[2].HistoryOnly || options[2].ID != "" {
		t.Fatalf("incorrect private destinations: %+v", options)
	}
	options = contactChatOptions(chats, devices, true)
	if len(options) != 4 || options[3].ID != other.String() || options[3].ExistingChat != nil {
		t.Fatalf("expected one new available Web line, got %+v", options)
	}
	status = domain.DeviceStatusDisconnected
	options = contactChatOptions(chats[:1], devices, true)
	if len(options) != 1 || !options[0].HistoryOnly {
		t.Fatal("disconnected line offered a send")
	}
}

func TestContactConversationsIntegration(t *testing.T) {
	db := newFunctionalIntegrityIntegrationDB(t, "CLARIN_RUN_CONTACT_CONVERSATIONS_INTEGRATION", "clarin_chat_contact_qa_")
	ctx := context.Background()
	account, other, contact, foreign, line, id := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO accounts(id,name) VALUES($1,'A'),($2,'B')`, account, other)
	exec(`INSERT INTO contacts(id,account_id,jid) VALUES($1,$2,'81512001@lid'),($3,$4,'81512001@lid')`, contact, account, foreign, other)
	exec(`INSERT INTO devices(id,account_id,name,status) VALUES($1,$2,'QR','connected')`, line, account)
	repos := repository.NewRepositories(db)
	if _, err := repos.Chat.BindWhatsAppOwner(ctx, account, line, "51900000010@s.whatsapp.net", "70010@lid", "synthetic"); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO chats(id,account_id,device_id,contact_id,jid,channel_key)
		VALUES($1,$2,$3,$4,'81512001@lid',clarin_device_chat_channel($2,$3)),
		(gen_random_uuid(),$2,$3,$4,'81512001@g.us','whatsapp_web'),
		(gen_random_uuid(),$2,NULL,$4,'51910000011@s.whatsapp.net','whatsapp_cloud_api:'||$3::uuid::text)`, id, account, line, contact)
	chats, err := repos.Chat.ContactWebConversations(ctx, account, contact)
	if err != nil || len(chats) != 1 || chats[0].ID != id || chats[0].BindingState != "verified_continuity" {
		t.Fatalf("wrong linked chat or binding: %v %v", chats, err)
	}
	if chats, err = repos.Chat.ContactWebConversations(ctx, other, contact); err != nil || len(chats) != 0 {
		t.Fatal("another account could list the conversation")
	}
	pool := &whatsapp.DevicePool{}
	s := &Server{repos: repos, pool: pool, services: service.NewServices(repos, pool, nil)}
	app := fiber.New()
	app.Get("/resolve-whatsapp", func(c *fiber.Ctx) error {
		c.Locals("account_id", account)
		return s.handleResolveWhatsAppChat(c)
	})
	for _, target := range []uuid.UUID{contact, foreign} {
		res, err := app.Test(httptest.NewRequest("GET", "/resolve-whatsapp?contact_id="+target.String(), nil), -1)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if target == foreign {
			if res.StatusCode != 404 {
				t.Fatal("foreign contact resolved")
			}
			continue
		}
		var result struct {
			Mode string       `json:"mode"`
			Chat *domain.Chat `json:"chat"`
		}
		if err = json.NewDecoder(res.Body).Decode(&result); err != nil || result.Mode != "read_only" || result.Chat == nil || result.Chat.ID != id {
			t.Fatalf("offline history not resolved: %d %+v %v", res.StatusCode, result, err)
		}
	}
	if err := repos.Chat.EndWhatsAppOwnerEpoch(ctx, account, line); err != nil {
		t.Fatal(err)
	}
	chats, err = repos.Chat.ContactWebConversations(ctx, account, contact)
	if err != nil || len(chats) != 1 || chats[0].BindingState == "verified_continuity" {
		t.Fatal("expired line retained sending authority")
	}
}
