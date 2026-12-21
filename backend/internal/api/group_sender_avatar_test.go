package api

import (
	"bytes"
	"context"
	"io"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/whatsapp"
	"github.com/naperu/clarin/pkg/config"
)

// Real roster, owner and alias tables, synthetic photo transport. No live line
// is registered and no external request is needed.
func TestGroupSenderAvatarPostgres(t *testing.T) {
	ctx := context.Background()
	db := forwardingAPIPool(t)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	account, foreign, device, other := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec("INSERT INTO accounts(id,name) VALUES($1,'Sender QA'),($2,'Other QA')", account, foreign)
	defer exec("DELETE FROM accounts WHERE id=ANY($1::uuid[])", []uuid.UUID{account, foreign})
	exec("INSERT INTO devices(id,account_id,name,status) VALUES($1,$3,'Fixture A','connected'),($2,$3,'Fixture B','connected')", device, other, account)
	repos := repository.NewRepositories(db)
	const session, group, pn, lid = "qa-session", "12003001@g.us", "51900000666@s.whatsapp.net", "70666@lid"
	if _, err := repos.Chat.EnsureWhatsAppIdentitySession(ctx, account, device, session); err != nil {
		t.Fatal(err)
	}
	if _, err := repos.Chat.BindWhatsAppOwner(ctx, account, device, "51900000001@s.whatsapp.net", "70001@lid", session); err != nil {
		t.Fatal(err)
	}
	chat, err := repos.Chat.GetOrCreateGroup(ctx, account, device, group, "QA group")
	if err != nil {
		t.Fatal(err)
	}
	metadata := &domain.ChatGroup{Subject: "QA group", MembershipStatus: "member", Kind: "group"}
	if err := repos.Chat.SaveGroup(ctx, account, chat.ID, metadata, []domain.GroupParticipant{{JID: pn, LID: lid, Role: "member"}}); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{DatabaseURL: db.Config().ConnString(), WhatsAppGroupChatsEnabled: true}
	pool, err := whatsapp.NewDevicePool(cfg, repos, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{repos: repos, pool: pool, cfg: cfg}
	img := []byte("synthetic photo")
	var transportError error
	var during string
	calls := 0
	photo := func(ctx context.Context, a, d uuid.UUID, g string, member domain.GroupParticipant, fingerprint string) ([]byte, error) {
		calls++
		if a != account || d != device || g != group || member.JID != lid || member.LID != lid || fingerprint != session {
			t.Error("provider target escaped the verified line, group or participant")
		}
		if during != "" {
			if _, e := db.Exec(ctx, during, account, chat.ID); e != nil {
				t.Error(e)
			}
		}
		return img, transportError
	}
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		a := account
		if c.Get("Scope") == "foreign" {
			a = foreign
		}
		claims := &service.JWTClaims{Role: domain.RoleAgent, AccountID: a}
		if c.Get("Scope") != "unprivileged" {
			claims.Permissions = []string{domain.PermChats}
		}
		c.Locals("claims", claims)
		c.Locals("account_id", a)
		return c.Next()
	})
	app.Get("/:id/group/participants/:participantJID/avatar", s.requirePermission(domain.PermChats), func(c *fiber.Ctx) error { return s.serveGroupSenderPreview(c, photo) })
	check := func(status int, participant, scope string, senderDevice uuid.UUID, expectedCalls int) {
		t.Helper()
		before := calls
		req := httptest.NewRequest("GET", "/"+chat.ID.String()+"/group/participants/"+url.PathEscape(participant)+"/avatar?preview=true&device_id="+senderDevice.String(), nil)
		req.Header.Set("Scope", scope)
		res, e := app.Test(req, 5000)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		data, e := io.ReadAll(res.Body)
		if e != nil || res.StatusCode != status || calls-before != expectedCalls || bytes.Equal(data, img) != (status == 200) {
			t.Fatalf("got status %d, provider calls %d, error %v; want %d, %d", res.StatusCode, calls-before, e, status, expectedCalls)
		}
		if status == 200 && (res.Header.Get("Content-Type") != "image/jpeg" || res.Header.Get("X-Content-Type-Options") != "nosniff") {
			t.Fatal("unsafe response type")
		}
		if status == 429 && res.Header.Get("Retry-After") != "1" {
			t.Fatal("admission denial lacks retry delay")
		}
	}
	check(403, lid, "unprivileged", device, 0)
	check(404, lid, "foreign", device, 0)
	check(404, lid, "", other, 0)
	check(404, "70999@lid", "", device, 0)
	check(400, group, "", device, 0)
	check(400, lid, "", uuid.Nil, 0)
	check(200, lid, "", device, 1)
	check(404, pn, "", device, 0)
	at := time.Now()
	if _, err := repos.Chat.ObserveWhatsAppPeersForSession(ctx, account, device, session, []domain.WhatsAppPeerObservation{{JID: lid, PN: pn, LID: lid, Source: "user_info", ObservedAt: &at}}); err != nil {
		t.Fatal(err)
	}
	check(200, pn, "", device, 1)
	exec("UPDATE whatsapp_peer_identity_aliases SET session_generation=0 WHERE account_id=$1 AND device_id=$2", account, device)
	check(404, pn, "", device, 0)
	cfg.WhatsAppGroupChatsEnabled = false
	check(404, lid, "", device, 0)
	cfg.WhatsAppGroupChatsEnabled = true
	exec("UPDATE devices SET status='disconnected' WHERE account_id=$1 AND id=$2", account, device)
	check(404, lid, "", device, 0)
	exec("UPDATE devices SET status='connected' WHERE account_id=$1 AND id=$2", account, device)
	exec("UPDATE devices SET provider='whatsapp_cloud_api' WHERE account_id=$1 AND id=$2", account, device)
	check(404, lid, "", device, 0)
	exec("UPDATE devices SET provider='whatsapp_web' WHERE account_id=$1 AND id=$2", account, device)
	exec("UPDATE chats SET binding_state='conflict' WHERE account_id=$1 AND id=$2", account, chat.ID)
	check(404, lid, "", device, 0)
	exec("UPDATE chats SET binding_state='verified_continuity' WHERE account_id=$1 AND id=$2", account, chat.ID)
	exec("UPDATE whatsapp_identity_scopes SET session_fingerprint='relinked' WHERE account_id=$1 AND device_id=$2", account, device)
	check(404, lid, "", device, 0)
	exec("UPDATE whatsapp_identity_scopes SET session_fingerprint=$3 WHERE account_id=$1 AND device_id=$2", account, device, session)
	transportError = &whatsapp.ProfilePictureError{Code: whatsapp.ProfilePictureCodePrivate}
	check(403, lid, "", device, 1)
	transportError = whatsapp.ErrGroupPhotoBusy
	check(429, lid, "", device, 1)
	transportError = nil
	during = "UPDATE chats SET binding_revision=binding_revision+1 WHERE account_id=$1 AND id=$2"
	check(404, lid, "", device, 1)
	during = "UPDATE chat_groups SET participants='[]' WHERE account_id=$1 AND chat_id=$2"
	check(404, lid, "", device, 1)
	if err := repos.Chat.SaveGroup(ctx, account, chat.ID, metadata, []domain.GroupParticipant{{JID: lid, LID: lid, Role: "member"}}); err != nil {
		t.Fatal(err)
	}
	during = "UPDATE chat_groups SET membership_status='left' WHERE account_id=$1 AND chat_id=$2"
	check(404, lid, "", device, 1)
	during = ""
	check(404, lid, "", device, 0)
}
