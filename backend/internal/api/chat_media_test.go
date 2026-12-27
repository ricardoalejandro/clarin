package api

import (
	"bytes"
	"container/list"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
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
				data, err := c.load(context.Background(), "shared", func() ([]byte, error) { count.Add(1); return []byte("ok"), nil })
				if err != nil || string(data) != "ok" {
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
		if _, err := c.load(context.Background(), strconv.Itoa(n), func() ([]byte, error) { return data, nil }); err != nil {
			t.Fatal(err)
		}
	}
	if c.queue.Len() > 512 || c.size > 16<<20 || c.entries["shared"] != nil {
		t.Fatal("unbounded cache")
	}
}

// Each connection uses its own empty temporary tables. Keep these fixtures
// independent of the full catalog: an accidental fallback cannot succeed.
func createChatMediaTestTables(t *testing.T, db *pgxpool.Pool) {
	t.Helper()
	_, err := db.Exec(context.Background(), `
CREATE TEMP TABLE user_accounts(account_id uuid, user_id uuid, role text);
CREATE TEMP TABLE chats(account_id uuid, id uuid, jid text, canonical_chat_id uuid,
 whatsapp_owner_id uuid, PRIMARY KEY(account_id,id));
CREATE TEMP TABLE messages(account_id uuid, id uuid, chat_id uuid, message_id text,
 media_url text, media_asset_id uuid, message_type text, mcp_hide_after timestamptz,
 media_deleted bool, is_revoked bool, is_view_once bool, body text,
 link_preview jsonb, link_preview_media_asset_id uuid, PRIMARY KEY(account_id,id));
CREATE TEMP TABLE whatsapp_message_aliases(account_id uuid,alias_message_id uuid,
 canonical_message_id uuid, PRIMARY KEY(account_id,alias_message_id));
CREATE INDEX ON whatsapp_message_aliases(account_id,canonical_message_id);
CREATE TEMP TABLE chat_group_message_state(account_id uuid,chat_id uuid,message_id text,
 revoked bool, edited_body text, edited_link_preview jsonb, edited_link_preview_media_asset_id uuid,
 PRIMARY KEY(account_id,chat_id,message_id));
CREATE TEMP TABLE media_assets(account_id uuid,id uuid,object_key text,content_hash text,
 status text DEFAULT 'active', PRIMARY KEY(account_id,id));
CREATE TEMP TABLE storage_objects(account_id uuid,object_key text,status text DEFAULT 'active',
 PRIMARY KEY(account_id,object_key));`)
	if err != nil {
		t.Fatal(err)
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
	createChatMediaTestTables(t, pool)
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
	app.Use(func(c *fiber.Ctx) error {
		a := account
		if c.Get("Other") != "" {
			a = uuid.New()
		}
		c.Locals("account_id", a)
		c.Locals("user_id", user)
		c.Locals("auth_session", service.AuthSessionSnapshot{TrustedDevice: c.Get("Trust") != ""})
		claims := &service.JWTClaims{UserID: user, AccountID: a, Role: domain.RoleAgent}
		if c.Get("No-Chats") == "" {
			claims.Permissions = []string{domain.PermChats}
		}
		c.Locals("claims", claims)
		return c.Next()
	})
	app.Get("/:id", s.requirePermission(domain.PermChats), s.handleChatMedia)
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
		if status == 429 && res.Header.Get("Retry-After") != "1" {
			t.Fatal("missing retry delay")
		}
		want := status < 400 && view == "thumb" && trust != ""
		if (res.Header.Get("X-Chat-Preview-Key") != "") != want {
			t.Fatal("wrong key scope")
		}
		return res.Header.Get("X-Chat-Revision"), body
	}
	// A cold request at decoder saturation must not serve the original or
	// a trusted-device key. Once there is capacity, a retry should succeed.
	func() {
		for i := 0; i < cap(chatThumbs.slots); i++ {
			chatThumbs.slots <- struct{}{}
			defer func() { <-chatThumbs.slots }()
		}
		for i := 0; i < cap(chatThumbs.waiters); i++ {
			chatThumbs.waiters <- struct{}{}
			defer func() { <-chatThumbs.waiters }()
		}
		check(429, "thumb", "yes", "", "", "")
	}()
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
	alias, aliasChat, owner := uuid.New(), uuid.New(), uuid.New()
	exec("UPDATE chats SET whatsapp_owner_id=$1", owner)
	exec("INSERT INTO chats VALUES ($1,$2,'fixture@s.whatsapp.net',$3,$4)", account, aliasChat, chat, owner)
	exec("INSERT INTO messages(account_id,id,chat_id) VALUES($1,$2,$3)", account, alias, aliasChat)
	exec("INSERT INTO whatsapp_message_aliases VALUES($1,$2,$3)", account, alias, id)
	if got, _, _, err := s.resolveChatMedia(ctx, account, alias, ""); err != nil || got != key {
		t.Fatal("historical UUID did not resolve the visible message", err)
	}
	for _, flag := range []string{"is_revoked", "is_view_once", "media_deleted"} {
		exec("UPDATE messages SET "+flag+"=true WHERE id=$1", alias)
		check(404, "thumb", "yes", rev, "", "")
		exec("UPDATE messages SET "+flag+"=false WHERE id=$1", alias)
	}
	exec("UPDATE messages SET mcp_hide_after=now()+interval '1 hour' WHERE id=$1", alias)
	if _, cacheable, _, err := s.resolveChatMedia(ctx, account, id, ""); cacheable || err != nil {
		t.Fatal("expiring alias must disable caching", err)
	}
	exec("UPDATE messages SET mcp_hide_after=now()-interval '1 second' WHERE id=$1", alias)
	check(404, "thumb", "yes", rev, "", "")
	exec("UPDATE messages SET mcp_hide_after=NULL WHERE id=$1", alias)
	exec("UPDATE chats SET whatsapp_owner_id=$1 WHERE id=$2", uuid.New(), aliasChat)
	check(404, "thumb", "yes", rev, "", "")
	exec("DELETE FROM whatsapp_message_aliases; DELETE FROM messages WHERE media_url IS NULL; DELETE FROM chats WHERE canonical_chat_id IS NOT NULL")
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
	exec("UPDATE messages SET media_url=$1,message_id='provider-event'", url)
	testChatMediaSlots(t, app, s, account, id)
}

func TestChatMediaSlotContract(t *testing.T) {
	app := fiber.New()
	app.Get("/", func(c *fiber.Ctx) error {
		slot, ok := chatMediaSlot(c)
		if !ok {
			return fiber.ErrNotFound
		}
		return c.SendString(slot)
	})
	for query, want := range map[string]string{
		"": "", "view=thumb": "", "view=full": "", "view=video": "",
		"slot=link_preview": "link_preview", "slot=link_preview&view=thumb": "link_preview",
		"slot=sticker": "sticker", "slot=document": "document", "slot=audio": "audio",
		"slot=": "-", "slot=image": "-", "slot=video": "-", "slot=link_preview&view=video": "-",
		"slot=sticker&slot=audio": "-", "view=other": "-", "view=full&view=thumb": "-",
		"slot=audio&view=thumb": "-", "slot=edited_link_preview": "-", "slot=" + legacyChatMediaSlot: "-",
	} {
		res, err := app.Test(httptest.NewRequest("GET", "/?"+query, nil))
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || (want == "-" && res.StatusCode != 404) || (want != "-" && (res.StatusCode != 200 || string(data) != want)) {
			t.Errorf("wrong result for %q: %d", query, res.StatusCode)
		}
	}
}

func TestChatPreviewAdmissionAndRetry(t *testing.T) {
	cache := chatThumbCache{entries: make(map[string]*list.Element), slots: make(chan struct{}, 1), waiters: make(chan struct{}, 1)}
	cache.slots <- struct{}{}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := cache.acquire(cancelled); !errors.Is(err, context.Canceled) || len(cache.waiters) != 0 {
		t.Fatal("cancelled waiter retained", err)
	}
	<-cache.slots
	ctx := context.Background()
	if _, err := cache.load(ctx, "key", func() ([]byte, error) { return nil, io.ErrUnexpectedEOF }); !errors.Is(err, io.ErrUnexpectedEOF) || len(cache.slots) != 0 {
		t.Fatal("storage failure swallowed or decoder leaked", err)
	}
	got, err := cache.load(ctx, "key", func() ([]byte, error) { return []byte("ok"), nil })
	if string(got) != "ok" || err != nil {
		t.Fatal("failed retry", err)
	}
}

func testChatMediaSlots(t *testing.T, app *fiber.App, s *Server, account, id uuid.UUID) {
	t.Helper()
	store, pool := s.storage, s.repos.DB()
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	check := func(slot string, wantStatus int, contentType string, want []byte, header ...string) {
		t.Helper()
		req := httptest.NewRequest("GET", "/"+id.String()+"?slot="+slot, nil)
		for i := 0; i < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		res, err := app.Test(req, 5000)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != wantStatus || res.Header.Get("X-Chat-Preview-Key") != "" {
			t.Fatalf("slot %s: expected %d, got %d: %v", slot, wantStatus, res.StatusCode, err)
		}
		if wantStatus < 400 && (!bytes.Equal(data, want) || res.Header.Get("Content-Type") != contentType ||
			res.Header.Get("X-Content-Type-Options") != "nosniff" || res.Header.Get("Vary") != "Cookie, Authorization" ||
			res.Header.Get("Cache-Control") != "private, no-store, max-age=0" || res.Header.Get("X-Chat-Cache") != "session") {
			t.Fatalf("wrong bytes or response policy: %s", slot)
		}
	}
	for _, item := range []struct{ slot, filename, mime string }{
		{"sticker", "fixture.webp", "image/webp"}, {"audio", "fixture.ogg", "audio/ogg"}, {"document", "file one%20.pdf", "application/pdf"},
	} {
		key := account.String() + "/media/" + item.filename
		data := []byte("test data " + item.slot)
		url, err := store.UploadObject(ctx, key, data, item.mime)
		if err != nil {
			t.Fatal(err)
		}
		defer store.DeleteFile(ctx, key)
		asset := uuid.New()
		exec("INSERT INTO media_assets(account_id,id,object_key) VALUES($1,$2,$3)", account, asset, key)
		exec("INSERT INTO storage_objects(account_id,object_key) VALUES($1,$2)", account, key)
		exec("UPDATE messages SET media_url=$1,media_asset_id=$2,message_type=$3", url, asset, item.slot)
		check(item.slot, 200, item.mime, data)
		check(item.slot, 206, item.mime, data[1:6], "Range", "bytes=1-5")
		check(item.slot, 403, "", nil, "No-Chats", "1")
		check(item.slot, 404, "", nil, "Other", "1")
		check("link_preview", 404, "", nil)
		exec("UPDATE messages SET media_url=NULL, message_type='legacy'")
		check(item.slot, 404, "", nil)
		check(legacyChatMediaSlot, 404, "", nil)
		if got, _, _, err := s.resolveChatMedia(ctx, account, id, legacyChatMediaSlot); err != nil || got != key {
			t.Fatal("missing legacy URL did not resolve its active asset", err)
		}
		exec("UPDATE messages SET media_url=$1", store.GetPublicURL(account.String()+"/uploads/fixture.jpg"))
		if _, _, _, err := s.resolveChatMedia(ctx, account, id, legacyChatMediaSlot); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal("mismatched URL allowed through legacy proxy", err)
		}
		exec("UPDATE messages SET media_url=$1,message_type=$2", url, item.slot)
		exec("UPDATE storage_objects SET status='deleted' WHERE account_id=$1 AND object_key=$2", account, key)
		check(item.slot, 404, "", nil)
		exec("UPDATE messages SET media_asset_id=NULL")
		check(item.slot, 404, "", nil)
		exec("UPDATE storage_objects SET status='active' WHERE account_id=$1 AND object_key=$2", account, key)
		check(item.slot, 200, item.mime, data)
	}
	check("sticker", 404, "", nil)
	check("audio", 404, "", nil)
	hash := strings.Repeat("a", 64)
	asset := uuid.New()
	key := account.String() + "/link-previews/" + hash + ".jpg"
	preview := qaJPEG(t)
	url, err := store.UploadObject(ctx, key, preview, "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	defer store.DeleteFile(ctx, key)
	exec("INSERT INTO media_assets(account_id,id,object_key,content_hash) VALUES($1,$2,$3,$4)", account, asset, key, "link_preview:"+hash)
	exec("INSERT INTO storage_objects(account_id,object_key) VALUES($1,$2)", account, key)
	exec(`UPDATE messages SET body='*https://example.org/*',link_preview_media_asset_id=$1,
 link_preview=jsonb_build_object('url','https://example.org','thumbnail_url',$2::text)`, asset, url)
	check("link_preview&view=thumb", 200, "image/jpeg", preview, "Trust", "yes")
	check("document", 200, "application/pdf", []byte("test data document"))
	exec("UPDATE messages SET message_type='text',media_url=NULL,media_deleted=true")
	check("link_preview", 200, "image/jpeg", preview)
	check("document", 404, "", nil)
	check("link_preview", 404, "", nil, "Other", "1")
	check("link_preview", 403, "", nil, "No-Chats", "1")
	for _, flag := range []string{"is_revoked", "is_view_once"} {
		exec("UPDATE messages SET " + flag + "=true")
		check("link_preview", 404, "", nil)
		exec("UPDATE messages SET " + flag + "=false")
	}
	exec("UPDATE messages SET body='https://unrelated.invalid'")
	check("link_preview", 404, "", nil)
	exec(`UPDATE messages SET body='Me interesa',link_preview=jsonb_build_object('origin','ad','platform','instagram','url','https://fb.me/example','thumbnail_url',$1::text)`, url)
	check("link_preview", 200, "image/jpeg", preview)
	check("link_preview", 404, "", nil, "Other", "1")
	exec(`UPDATE messages SET link_preview=jsonb_build_object('url','https://example.org','thumbnail_url',$1::text)`, url)
	exec("UPDATE messages SET body='https://example.org'")
	exec("UPDATE media_assets SET status='deleting' WHERE id=$1", asset)
	check("link_preview", 404, "", nil)
	exec("UPDATE media_assets SET status='active' WHERE id=$1", asset)
	exec("UPDATE messages SET link_preview=jsonb_set(link_preview,'{thumbnail_url}',to_jsonb($1::text))", store.GetPublicURL(account.String()+"/uploads/fixture.jpg"))
	check("link_preview", 404, "", nil)
	exec("UPDATE messages SET link_preview=jsonb_set(link_preview,'{thumbnail_url}',to_jsonb($1::text))", url)
	exec(`INSERT INTO chat_group_message_state(account_id,chat_id,message_id,edited_body,edited_link_preview,edited_link_preview_media_asset_id)
 SELECT account_id,chat_id,message_id,body,link_preview,link_preview_media_asset_id FROM messages`)
	check("link_preview", 200, "image/jpeg", preview)
	exec("UPDATE chat_group_message_state SET edited_link_preview=NULL,edited_link_preview_media_asset_id=NULL")
	check("link_preview", 404, "", nil)
	exec("UPDATE messages SET link_preview=NULL,link_preview_media_asset_id=NULL")
	check("link_preview", 404, "", nil)
	exec("UPDATE messages SET message_type='image',media_deleted=false,media_url=$1", url)
	exec("UPDATE chat_group_message_state SET revoked=true")
	res, err := app.Test(httptest.NewRequest("GET", "/"+id.String(), nil))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 404 {
		t.Fatal("revoked group state exposed original")
	}
}
