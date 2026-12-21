package api

import (
	"bytes"
	"context"
	"io"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/whatsapp"
)

func lineAvatarApp(s *Server, account, foreign uuid.UUID, photo lineAvatarPhoto) *fiber.App {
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
	app.Get("/:id/line-avatar", s.requirePermission(domain.PermChats), func(c *fiber.Ctx) error {
		return s.serveLineAvatar(c, photo)
	})
	return app
}

func TestLineAvatarRejectsUnboundTargets(t *testing.T) {
	// No repositories or provider are configured. Reject malformed targets before either is used.
	app := lineAvatarApp(&Server{}, uuid.New(), uuid.New(), nil)
	chat, device := uuid.NewString(), uuid.NewString()
	path := "/" + chat + "/line-avatar?device_id=" + device
	for _, target := range []string{
		path, path + "&binding_revision=-1", path + "&binding_revision=9223372036854775808",
		path + "&binding_revision=0&jid=51900000000@s.whatsapp.net",
		path + "&binding_revision=0&binding_revision=1", path + "&binding_revision=0&device_id=" + device,
		"/invalid/line-avatar?device_id=" + device + "&binding_revision=0",
		"/" + chat + "/line-avatar?device_id=" + uuid.Nil.String() + "&binding_revision=0",
	} {
		res, err := app.Test(httptest.NewRequest("GET", target, nil))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 400 {
			t.Fatalf("expected 400 for %s, got %d", target, res.StatusCode)
		}
	}
}

// Exercise the actual ownership and session tables with a synthetic photo transport.
func TestLineAvatarPostgres(t *testing.T) {
	ctx := context.Background()
	db := forwardingAPIPool(t)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	account, foreign, device, other := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec("INSERT INTO accounts(id,name) VALUES($1,'Line QA'),($2,'Other QA')", account, foreign)
	defer exec("DELETE FROM accounts WHERE id=ANY($1::uuid[])", []uuid.UUID{account, foreign})
	exec("INSERT INTO devices(id,account_id,name,status) VALUES($1,$3,'Line A','connected'),($2,$3,'Line B','connected')", device, other, account)
	repos := repository.NewRepositories(db)
	const session, ownPN = "qa-line-session", "51900000001@s.whatsapp.net"
	if _, err := repos.Chat.EnsureWhatsAppIdentitySession(ctx, account, device, session); err != nil {
		t.Fatal(err)
	}
	if _, err := repos.Chat.BindWhatsAppOwner(ctx, account, device, ownPN, "70001@lid", session); err != nil {
		t.Fatal(err)
	}
	chat, err := repos.Chat.GetOrCreate(ctx, account, device, "51900000002@s.whatsapp.net", "Recipient")
	if err != nil {
		t.Fatal(err)
	}
	group, err := repos.Chat.GetOrCreateGroup(ctx, account, device, "12003001@g.us", "Group")
	if err != nil {
		t.Fatal(err)
	}

	img := []byte("synthetic line photo")
	calls := 0
	var during string
	var transportError error
	app := lineAvatarApp(&Server{repos: repos}, account, foreign, func(ctx context.Context, a, d uuid.UUID, target, fingerprint string) ([]byte, error) {
		calls++
		if a != account || d != device || target != ownPN || fingerprint != session {
			t.Error("preview did not target the verified owner and session")
		}
		if during != "" {
			if _, e := db.Exec(ctx, during, account, device); e != nil {
				t.Error(e)
			}
		}
		return img, transportError
	})
	check := func(status int, selectedChat, selectedDevice uuid.UUID, revision, scope string, wantCalls int) {
		t.Helper()
		before := calls
		req := httptest.NewRequest("GET", "/"+selectedChat.String()+"/line-avatar?device_id="+selectedDevice.String()+"&binding_revision="+revision, nil)
		req.Header.Set("Scope", scope)
		res, e := app.Test(req, 5000)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		data, e := io.ReadAll(res.Body)
		if e != nil || res.StatusCode != status || calls-before != wantCalls || bytes.Equal(data, img) != (status == 200) {
			t.Fatalf("got status %d, provider calls %d, error %v; want %d, %d", res.StatusCode, calls-before, e, status, wantCalls)
		}
		if status == 200 && (res.Header.Get("Content-Type") != "image/jpeg" || res.Header.Get("X-Content-Type-Options") != "nosniff" || res.Header.Get("Cache-Control") != "private, no-store") {
			t.Fatal("line thumbnail lacks private image headers")
		}
	}
	check(403, chat.ID, device, "0", "unprivileged", 0)
	check(404, chat.ID, device, "0", "foreign", 0)
	check(404, chat.ID, other, "0", "", 0)
	check(404, group.ID, device, "0", "", 0)
	check(404, chat.ID, device, "1", "", 0)
	check(200, chat.ID, device, "0", "", 1)
	transportError = &whatsapp.ProfilePictureError{Code: whatsapp.ProfilePictureCodePrivate}
	check(403, chat.ID, device, "0", "", 1)
	transportError = whatsapp.ErrGroupPhotoBusy
	check(429, chat.ID, device, "0", "", 1)
	transportError = nil
	for _, state := range []string{"pending", "conflict"} {
		exec("UPDATE chats SET binding_state=$3 WHERE account_id=$1 AND id=$2", account, chat.ID, state)
		check(404, chat.ID, device, "0", "", 0)
	}
	exec("UPDATE chats SET binding_state='verified_continuity' WHERE account_id=$1 AND id=$2", account, chat.ID)
	exec("UPDATE devices SET status='disconnected' WHERE account_id=$1 AND id=$2", account, device)
	check(404, chat.ID, device, "0", "", 0)
	exec("UPDATE devices SET status='connected',provider='whatsapp_cloud_api' WHERE account_id=$1 AND id=$2", account, device)
	check(404, chat.ID, device, "0", "", 0)
	exec("UPDATE devices SET provider='whatsapp_web' WHERE account_id=$1 AND id=$2", account, device)
	during = "UPDATE chats SET binding_revision=binding_revision+1 WHERE account_id=$1 AND device_id=$2"
	check(404, chat.ID, device, "0", "", 1)
	during = ""
	check(404, chat.ID, device, "0", "", 0)
	check(200, chat.ID, device, "1", "", 1)
	during = "UPDATE whatsapp_identity_scopes SET session_generation=session_generation+1 WHERE account_id=$1 AND device_id=$2"
	check(404, chat.ID, device, "1", "", 1)
	during = "UPDATE whatsapp_identity_scopes SET session_fingerprint='relinked' WHERE account_id=$1 AND device_id=$2"
	check(404, chat.ID, device, "1", "", 1)
	during = ""
	check(404, chat.ID, device, "1", "", 0)
	exec("UPDATE whatsapp_identity_scopes SET session_fingerprint=$3 WHERE account_id=$1 AND device_id=$2", account, device, session)
	during = "UPDATE whatsapp_device_owner_epochs SET ended_at=NOW() WHERE account_id=$1 AND device_id=$2"
	check(404, chat.ID, device, "1", "", 1)
	during = ""
	check(404, chat.ID, device, "1", "", 0)
}
