package api

import (
	"bytes"
	"container/list"
	"context"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http/httptest"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/storage"
	"github.com/naperu/clarin/pkg/config"
)

func qaJPEG(t *testing.T) []byte {
	t.Helper()
	var raw bytes.Buffer
	if err := jpeg.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 1200, 600)), nil); err != nil {
		t.Fatal(err)
	}
	return raw.Bytes()
}

func TestChatPreviewBoundaries(t *testing.T) {
	raw := qaJPEG(t)
	small := renderChatPreview(raw)
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(small))
	if err != nil || cfg.Width != 576 || cfg.Height != 288 || len(small) >= len(raw) {
		t.Fatal(cfg, err)
	}
	var transparent bytes.Buffer
	if err = png.Encode(&transparent, image.NewRGBA(image.Rect(0, 0, 600, 100))); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{nil, raw[:100], transparent.Bytes(), []byte("not an image")} {
		if renderChatPreview(bad) != nil {
			t.Fatal("unsafe preview")
		}
	}
	account, user, id := uuid.New(), uuid.New(), uuid.New()
	secret := "fixture"
	base := chatPreviewKey(secret, account, user, id, "a")
	for _, value := range []string{chatPreviewKey(secret, uuid.New(), user, id, "a"), chatPreviewKey(secret, account, uuid.New(), id, "a"), chatPreviewKey(secret, account, user, uuid.New(), "a"), chatPreviewKey(secret, account, user, id, "b")} {
		if value == base {
			t.Fatal("preview not isolated")
		}
	}
}
func TestChatPreviewBurst(t *testing.T) {
	c := chatThumbCache{entries: make(map[string]*list.Element), slots: make(chan struct{}, 2)}
	var count atomic.Int32
	var workers sync.WaitGroup
	for i := 0; i < 100; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for n := 0; n < 100; n++ {
				if string(c.load("shared", func() []byte { count.Add(1); return []byte("ok") })) != "ok" {
					t.Error("lost preview")
					return
				}
			}
		}()
	}
	workers.Wait()
	if count.Load() != 1 {
		t.Fatal(count.Load())
	}
	data := make([]byte, 260<<10)
	for n := 0; n < 600; n++ {
		c.load(strconv.Itoa(n), func() []byte { return data })
	}
	if c.queue.Len() > 512 || c.size > 16<<20 || c.entries["shared"] != nil {
		t.Fatal("unbounded cache")
	}
}

// Real, isolated PostgreSQL temporary tables and loopback MinIO. Never use
// production object storage or test on a customer record.
func TestChatMediaAuthorizationPostgres(t *testing.T) {
	raw := os.Getenv("CLARIN_MIGRATION_TEST_DATABASE_URL")
	password := os.Getenv("CLARIN_TEST_MEDIA_PASSWORD")
	if raw == "" || password == "" {
		t.Skip("requires isolated media lab")
	}
	cfg, err := pgxpool.ParseConfig(raw)
	if err != nil || cfg.ConnConfig.Database != "clarin_migration_test" || cfg.ConnConfig.Host != "127.0.0.1" {
		t.Fatal("require local disposable database")
	}
	ctx := context.Background()
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("test pool unavailable")
	}
	defer pool.Close()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE TEMP TABLE chats(account_id uuid,id uuid,jid text); CREATE TEMP TABLE messages(account_id uuid,id uuid,chat_id uuid,media_url text,message_type text,mcp_hide_after timestamptz,media_deleted bool,is_revoked bool,is_view_once bool)")
	store, err := storage.New(storage.Config{Endpoint: "127.0.0.1:19967", AccessKey: "qa67local", SecretKey: password, Bucket: "qa-chat-media"})
	if err != nil {
		t.Fatal(err)
	}
	account, user, id, chat := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	key := account.String() + "/uploads/fixture.jpg"
	data := qaJPEG(t)
	url, err := store.UploadObject(ctx, key, data, "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	defer store.DeleteFile(ctx, key)
	exec("INSERT INTO chats VALUES ($1,$2,'fixture@s.whatsapp.net')", account, chat)
	exec("INSERT INTO messages(account_id,id,chat_id,media_url,message_type) VALUES($1,$2,$3,$4,'image')", account, id, chat, url)
	s := &Server{repos: repository.NewRepositories(pool), storage: store, cfg: &config.Config{JWTSecret: "fixture"}}
	app := fiber.New()
	app.Get("/:id", func(c *fiber.Ctx) error {
		a := account
		if c.Get("Other") != "" {
			a = uuid.New()
		}
		c.Locals("account_id", a)
		c.Locals("user_id", user)
		c.Locals("auth_session", service.AuthSessionSnapshot{TrustedDevice: c.Get("Trust") != ""})
		return s.handleChatMedia(c)
	})
	check := func(status int, view, trust, revision, other, part string) (string, []byte) {
		t.Helper()
		req := httptest.NewRequest("GET", "/"+id.String()+"?view="+view, nil)
		req.Header.Set("Trust", trust)
		req.Header.Set("Other", other)
		if revision != "" {
			req.Header.Set("X-Chat-Revision", revision)
		}
		if part != "" {
			req.Header.Set("Range", part)
		}
		res, err := app.Test(req, 5000)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil || status != res.StatusCode || res.Header.Get("Cache-Control") != "private, no-store, max-age=0" {
			t.Fatal(status, res.StatusCode, err)
		}
		want := status < 400 && view == "thumb" && trust != ""
		if (res.Header.Get("X-Chat-Preview-Key") != "") != want {
			t.Fatal("wrong key scope")
		}
		return res.Header.Get("X-Chat-Revision"), body
	}
	_, small := check(200, "thumb", "", "", "", "")
	if len(small) >= len(data) {
		t.Fatal("full size")
	}
	rev, _ := check(200, "thumb", "yes", "", "", "")
	if rev == "" {
		t.Fatal("missing revision")
	}
	check(204, "thumb", "yes", rev, "", "")
	check(404, "thumb", "yes", rev, "yes", "")
	_, part := check(206, "video", "yes", "", "", "bytes=1-8")
	if !bytes.Equal(part, data[1:9]) {
		t.Fatal("range")
	}
	for _, flag := range []string{"is_revoked", "is_view_once", "media_deleted"} {
		exec("UPDATE messages SET " + flag + "=true")
		check(404, "thumb", "yes", rev, "", "")
		exec("UPDATE messages SET " + flag + "=false")
	}
	exec("UPDATE chats SET jid='100@g.us'")
	check(404, "thumb", "yes", rev, "", "")
	exec("UPDATE chats SET jid='fixture@s.whatsapp.net'")
	exec("UPDATE messages SET mcp_hide_after=now()-interval '1 second'")
	check(404, "thumb", "yes", rev, "", "")
	exec("UPDATE messages SET mcp_hide_after=NULL,media_url=$1", store.GetPublicURL(uuid.NewString()+"/uploads/fixture.jpg"))
	check(404, "thumb", "yes", rev, "", "")
}
