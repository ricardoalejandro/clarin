package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/metastudio"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/storage"
	"github.com/naperu/clarin/pkg/config"
)

// Never touch a configured application bucket. Only this test's randomized
// buckets on an explicitly enabled, loopback-only MinIO may be used or purged.
func metaAssetTestStorage(t *testing.T) *storage.Storage {
	t.Helper()
	if os.Getenv("CLARIN_META_TEST_MINIO") != "1" {
		t.Skip("requires an isolated loopback MinIO")
	}
	endpoint, key, secret := os.Getenv("MINIO_ENDPOINT"), os.Getenv("MINIO_ACCESS_KEY"), os.Getenv("MINIO_SECRET_KEY")
	host, _, err := net.SplitHostPort(endpoint)
	if err != nil || host != "127.0.0.1" || key == "" || secret == "" {
		t.Fatal("local MinIO credentials required")
	}
	bucket := "clarin-meta-test-" + uuid.NewString()
	client, err := minio.New(endpoint, &minio.Options{Creds: credentials.NewStaticV4(key, secret, "")})
	if err != nil {
		t.Fatal("isolated MinIO unavailable")
	}
	store, err := storage.New(storage.Config{Endpoint: endpoint, AccessKey: key, SecretKey: secret, Bucket: bucket})
	if err != nil {
		t.Fatal("could not create disposable test buckets")
	}
	t.Cleanup(func() {
		ctx, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		for _, b := range []string{bucket, bucket + "-private"} {
			for obj := range client.ListObjects(ctx, b, minio.ListObjectsOptions{Recursive: true}) {
				if obj.Err != nil || client.RemoveObject(ctx, b, obj.Key, minio.RemoveObjectOptions{}) != nil {
					t.Error("test object cleanup failed")
				}
			}
			if client.RemoveBucket(ctx, b) != nil {
				t.Error("test bucket cleanup failed")
			}
		}
	})
	return store
}

func TestMetaAssetsPrivatePublication(t *testing.T) {
	store := metaAssetTestStorage(t)
	db := providerTestDB(t, "CLARIN_META_TEST_DATABASE_URL")
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	assertDB := func(sql string, args ...any) {
		t.Helper()
		var ok bool
		if err := db.QueryRow(ctx, sql, args...).Scan(&ok); err != nil || !ok {
			t.Fatalf("unexpected inventory state %v", err)
		}
	}
	owner := repository.MetaActor{Account: uuid.New(), User: uuid.New(), Session: "fixture"}
	second := repository.MetaActor{Account: owner.Account, User: uuid.New(), Session: "fixture"}
	other := repository.MetaActor{Account: uuid.New(), User: owner.User, Session: "fixture"}
	reader := repository.MetaActor{Account: owner.Account, User: uuid.New(), Session: "fixture"}
	role := uuid.New()
	exec(`INSERT INTO accounts(id,name) VALUES($1,'Meta'),($2,'Other')`, owner.Account, other.Account)
	exec(`INSERT INTO roles(id,name,permissions) VALUES($1,'Meta reader',ARRAY['meta'])`, role)
	for _, a := range []repository.MetaActor{owner, second, reader} {
		exec(`INSERT INTO users(id,account_id,username,email,password_hash,is_active) VALUES($1,$2,$3,$4,'test',true)`,
			a.User, a.Account, a.User.String(), a.User.String()+"@example.invalid")
		exec(`INSERT INTO user_accounts(account_id,user_id,role) VALUES($1,$2,'admin')`, a.Account, a.User)
	}
	exec(`INSERT INTO user_accounts(account_id,user_id,role) VALUES($1,$2,'admin')`, other.Account, other.User)
	exec(`UPDATE user_accounts SET role='agent',role_id=$1 WHERE user_id=$2`, role, reader.User)
	app := fiber.New(fiber.Config{BodyLimit: 64 << 20})
	server := &Server{app: app, storage: store, repos: repository.NewRepositories(db), cfg: &config.Config{
		PublicURL: "https://app.example.com", MetaGraphVersion: "v27.0", MetaSocialAppID: "555",
		MetaSocialAppSecret: "fake-social-secret", MetaStudioKey: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x19}, 32)),
	}}
	server.services = service.NewServices(server.repos, nil, nil)
	server.metaStudio = server.newMetaStudio()
	m := server.metaStudio
	var allowed atomic.Bool
	allowed.Store(true)
	m.access = func(context.Context, uuid.UUID) (bool, error) { return allowed.Load(), nil }
	app.Get(metaMediaPath+":id", server.publicMetaAsset)
	protected := app.Group("/api", func(c *fiber.Ctx) error {
		a := repository.MetaActor{}
		a.Account, _ = uuid.Parse(c.Get("test-account"))
		a.User, _ = uuid.Parse(c.Get("test-user"))
		claims := &service.JWTClaims{UserID: a.User, AccountID: a.Account, Role: "admin", Permissions: []string{domain.PermAll}}
		c.Locals("user_id", a.User)
		c.Locals("account_id", a.Account)
		c.Locals("claims", claims)
		c.Locals("auth_session", service.AuthSessionSnapshot{AccountID: a.Account, Scope: "fixture"})
		return c.Next()
	})
	server.registerMetaRoutes(protected)
	request := func(actor repository.MetaActor, method, route, filename string, data []byte, byteRange string, want int) ([]byte, http.Header) {
		t.Helper()
		var payload bytes.Buffer
		var typ string
		if filename != "" {
			writer := multipart.NewWriter(&payload)
			file, err := writer.CreateFormFile("file", filename)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = file.Write(data); err != nil {
				t.Fatal(err)
			}
			if err = writer.Close(); err != nil {
				t.Fatal(err)
			}
			typ = writer.FormDataContentType()
		} else if data != nil {
			typ = "application/json"
			payload.Write(data)
		}
		req := httptest.NewRequest(method, route, &payload)
		if actor.User != uuid.Nil {
			req.Header.Set("test-account", actor.Account.String())
			req.Header.Set("test-user", actor.User.String())
			req.Header.Set("X-Requested-With", "Clarin-Meta-"+actor.Account.String()+"-"+actor.User.String())
		}
		if typ != "" {
			req.Header.Set("Content-Type", typ)
		}
		if byteRange != "" {
			req.Header.Set("Range", byteRange)
		}
		res, err := app.Test(req, 15000)
		if err != nil {
			t.Fatal("request failed")
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != want {
			t.Fatalf("%s status %d wanted %d", method, res.StatusCode, want)
		}
		return body, res.Header
	}
	get := func(a repository.MetaActor, route string, want int) []byte {
		t.Helper()
		data, _ := request(a, "GET", route, "", nil, "", want)
		return data
	}
	jpeg := metaImageFixture(t, ".jpg")
	const upload = "/api/meta/assets"
	request(reader, "POST", upload, "foto.jpg", jpeg, "", 403)
	request(owner, "POST", upload, "foto.png", jpeg, "", 422)
	request(owner, "POST", upload, "foto.jpg", []byte("fake image"), "", 422)
	exec(`UPDATE accounts SET storage_limit_bytes=10 WHERE id=$1`, owner.Account)
	request(owner, "POST", upload, "foto.jpg", jpeg, "", 507)
	assertDB(`SELECT NOT EXISTS(SELECT FROM meta_studio_assets)
        AND NOT EXISTS(SELECT FROM media_assets WHERE status='meta_upload_pending')
        AND NOT EXISTS(SELECT FROM storage_objects WHERE source='meta_studio')`)
	exec(`UPDATE accounts SET storage_limit_bytes=$2 WHERE id=$1`, owner.Account, len(jpeg))
	raw, _ := request(owner, "POST", upload, "Taller.JPEG", jpeg, "", 200)
	var result struct {
		Success bool `json:"success"`
		Asset   struct {
			ID              uuid.UUID
			Kind, Name, URL string
			Size            int
		} `json:"asset"`
	}
	if json.Unmarshal(raw, &result) != nil || !result.Success || result.Asset.ID == uuid.Nil || result.Asset.Kind != "image" ||
		result.Asset.Name != "Taller.JPEG" || result.Asset.Size != len(jpeg) || result.Asset.URL != "asset:"+result.Asset.ID.String()+".jpg" ||
		bytes.Contains(raw, []byte("_private")) || bytes.Contains(raw, []byte("https://")) {
		t.Fatal("unexpected upload response")
	}
	library := func(a repository.MetaActor, body string, status, count int) {
		t.Helper()
		raw, _ := request(a, "POST", upload+"/list", "", []byte(body), "", status)
		if status != 200 {
			return
		}
		var list struct {
			Assets []metaLibraryItem `json:"assets"`
			More   bool              `json:"has_more"`
		}
		if json.Unmarshal(raw, &list) != nil || len(list.Assets) != count || list.More || bytes.Contains(raw, []byte("_private")) {
			t.Fatal("unsafe library response")
		}
		if count > 0 {
			item := list.Assets[0]
			if item.ID != result.Asset.ID || item.Name != "Taller.JPEG" || item.URL != result.Asset.URL || len(item.Thumbnail) == 0 || item.Kind != "image" || item.Size != int64(len(jpeg)) {
				t.Fatal("incorrect library item")
			}
			assertDB(`SELECT thumbnail<>$2::bytea FROM meta_studio_assets WHERE id=$1`, item.ID, item.Thumbnail)
		}
	}
	const picker = `{"query":"talLER","extensions":[".jpg",".png"]}`
	library(owner, picker, 200, 1)
	library(owner, `{"query":"%","extensions":[".jpg"]}`, 200, 0)
	library(owner, `{"extensions":[".mp4"]}`, 200, 0)
	library(owner, `{"extensions":[".bmp"]}`, 400, 0)
	library(owner, `{"extensions":[".jpg"],"before":"2025-01-01T00:00:00Z"}`, 400, 0)
	library(other, picker, 200, 0)
	library(second, picker, 200, 0)
	library(reader, picker, 403, 0)
	request(owner, "POST", upload, "duplicate.jpg", jpeg, "", 507)
	preview := upload + "/" + result.Asset.ID.String()
	if data := get(owner, preview, 200); !bytes.Equal(data, jpeg) {
		t.Fatal("owner preview failed")
	}
	get(second, preview, 404)
	get(other, preview, 404)
	get(reader, preview, 404)
	request(owner, "GET", preview, "", nil, "bytes=0-2,4-6", 416)
	refs, err := m.readyMetaAssets(ctx, owner, []uuid.UUID{result.Asset.ID})
	a := refs[result.Asset.ID]
	if err != nil || !a.valid() || a.mediaID == a.id || a.name != "" {
		t.Fatal("private asset lookup")
	}
	if err = server.ReconcileStorageInventory(ctx, owner.Account); err != nil {
		t.Fatal(err)
	}
	if freshness, e := server.storageInventoryFreshness(ctx, owner.Account); e != nil || !freshness.Complete {
		t.Fatal("private studio files blocked inventory freshness")
	}
	assertDB(`SELECT NOT EXISTS(SELECT FROM storage_inventory_backfill WHERE account_id=$1 AND source_kind='meta_studio_assets')`, owner.Account)
	assertDB(`SELECT EXISTS(SELECT FROM storage_inventory_references WHERE account_id=$1
        AND object_key=$2 AND source_kind='meta_studio_assets' AND origin='private_meta')`, owner.Account, a.key)
	assertDB(`SELECT EXISTS(SELECT FROM storage_inventory_objects WHERE account_id=$1 AND object_key=$2
        AND bucket_kind='private' AND presence='present' AND size_bytes=$3)`, owner.Account, a.key, len(jpeg))
	if storageSelfServiceCanRead(&service.JWTClaims{Role: "admin"}, []storageSelfServiceReference{{Origin: "private_meta"}}) {
		t.Fatal("ordinary media permissions must not open private studio files")
	}
	for _, actor := range []repository.MetaActor{owner, second} {
		claims := &service.JWTClaims{Role: "admin", UserID: actor.User, AccountID: actor.Account, Permissions: []string{domain.PermAll}}
		if _, allow, e := server.storageAuthorizeContent(ctx, storageUseActor{AccountID: actor.Account, UserID: actor.User, Claims: claims}, a.key); e != nil || allow {
			t.Fatal("generic content authorization bypassed private owner preview")
		}
	}
	generation := uuid.New()
	exec(`INSERT INTO meta_studio_connections(account_id,user_id,provider,generation,connection_type,secret,catalog,can_write)
        VALUES($1,$2,'social',$3,'token','synthetic','synthetic',true)`, owner.Account, owner.User, generation)
	op := repository.MetaOperation{ID: uuid.New(), Actor: owner, Provider: "social", Action: "publish", Mode: "publish",
		State: "review", Generation: &generation, Title: "Taller"}
	post := metastudio.Post{Platform: "facebook", Format: "photo", PageID: "555", Text: "Prueba", Media: []string{a.reference()}}
	reviewed, err := m.resolveMetaAssets(ctx, op, post, false)
	if err != nil || reviewed.Validate() != nil || strings.Contains(reviewed.Media[0], "?") || post.Media[0] != a.reference() {
		t.Fatal("review must retain private references and never sign")
	}
	for _, actor := range []repository.MetaActor{second, other, reader} {
		foreign := op
		foreign.Actor = actor
		if _, err = m.resolveMetaAssets(ctx, foreign, post, false); err == nil {
			t.Fatal("review crossed ownership")
		}
	}
	fake := post
	fake.Media = []string{"asset:" + a.id.String() + ".png"}
	if _, err = m.resolveMetaAssets(ctx, op, fake, false); err == nil {
		t.Fatal("mismatched extension accepted")
	}
	if _, err = m.resolveMetaAssets(ctx, op, post, true); err == nil {
		t.Fatal("review minted a capability")
	}
	content, err := json.Marshal(metaContent{Post: &post})
	if err != nil {
		t.Fatal(err)
	}
	op.Content, err = m.store.Seal(owner, "content:social:publish", op.ID, string(content))
	if err != nil {
		t.Fatal(err)
	}
	op, err = m.store.Save(ctx, op)
	if err != nil {
		t.Fatal(err)
	}
	op, err = m.store.Confirm(ctx, owner, op.ID, op.Revision, metaContent{Post: &post}.minimumValidity())
	if err != nil {
		t.Fatal(err)
	}
	op, err = m.store.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	approved, err := m.resolveMetaAssets(ctx, op, post, true)
	if err != nil || approved.Validate() != nil || post.Media[0] != a.reference() ||
		strings.Contains(approved.Media[0], owner.Account.String()) || strings.Contains(approved.Media[0], owner.User.String()) {
		t.Fatal("approved media unavailable")
	}
	changed := post
	changed.Text = "otro"
	if _, err = m.resolveMetaAssets(ctx, op, changed, true); err == nil {
		t.Fatal("operation body changed")
	}
	parsed, err := url.Parse(approved.Media[0])
	if err != nil || parsed.Host != "app.example.com" || parsed.Scheme != "https" {
		t.Fatal("invalid delivery URL")
	}
	route := parsed.RequestURI()
	anon := repository.MetaActor{}
	if data := get(anon, route, 200); !bytes.Equal(data, jpeg) {
		t.Fatal("delivery failed")
	}
	partial, headers := request(anon, "GET", route, "", nil, "bytes=4-8", 206)
	if !bytes.Equal(partial, jpeg[4:9]) || headers.Get("Content-Type") != "image/jpeg" ||
		!strings.Contains(headers.Get("Cache-Control"), "no-store") || strings.Contains(headers.Get("Content-Disposition"), "Taller") {
		t.Fatal("bad range delivery or leaked name")
	}
	body, headers := request(anon, "HEAD", route, "", nil, "", 200)
	if len(body) > 0 || headers.Get("Content-Length") != strconv.Itoa(len(jpeg)) {
		t.Fatal("invalid HEAD")
	}
	for _, bad := range []string{parsed.Path, route + "&op=" + op.ID.String(), strings.Replace(route, ".jpg", ".png", 1),
		strings.Replace(route, op.ID.String(), uuid.NewString(), 1), strings.Replace(route, "sig=", "sig=0", 1),
		strings.Replace(route, a.id.String(), uuid.NewString(), 1)} {
		get(anon, bad, 404)
	}
	tampered := []byte(route)
	tampered[len(tampered)-1] ^= 1
	get(anon, string(tampered), 404)
	expired := op
	history := time.Now().Add(-2 * time.Hour)
	expired.ApprovedAt = &history
	oldURL, e := url.Parse(m.mediaURL(expired, a))
	if e != nil {
		t.Fatal("expired fixture URL invalid")
	}
	get(anon, oldURL.RequestURI(), 404)
	if _, err = m.resolveMetaAssets(ctx, op, approved, false); err == nil {
		t.Fatal("copied delivery URL admitted")
	}
	allowed.Store(false)
	get(anon, route, 404)
	get(owner, preview, 404)
	allowed.Store(true)
	exec(`UPDATE accounts SET is_active=false WHERE id=$1`, owner.Account)
	get(anon, route, 404)
	exec(`UPDATE accounts SET is_active=true WHERE id=$1`, owner.Account)
	exec(`UPDATE users SET is_active=false WHERE id=$1`, owner.User)
	get(anon, route, 404)
	exec(`UPDATE users SET is_active=true WHERE id=$1`, owner.User)
	exec(`UPDATE user_accounts SET role='agent',role_id=$3 WHERE account_id=$1 AND user_id=$2`, owner.Account, owner.User, role)
	get(anon, route, 404)
	exec(`UPDATE user_accounts SET role='admin',role_id=NULL WHERE account_id=$1 AND user_id=$2`, owner.Account, owner.User)
	exec(`UPDATE meta_studio_connections SET generation=gen_random_uuid()`)
	get(anon, route, 404)
	exec(`UPDATE meta_studio_connections SET generation=$1`, generation)
	op.State = "waiting"
	if err = m.store.Finish(ctx, op, time.Second); err != nil {
		t.Fatal(err)
	}
	get(anon, route, 200)
	exec(`UPDATE meta_studio_operations SET due_at=now() WHERE id=$1`, op.ID)
	next, err := m.store.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	op.State = "running"
	if _, err = m.resolveMetaAssets(ctx, op, post, true); err == nil {
		t.Fatal("stale step reused its lease")
	}
	resumed, err := m.resolveMetaAssets(ctx, next, post, true)
	if err != nil || resumed.Media[0] != approved.Media[0] {
		t.Fatal("issued URL changed across cursor steps")
	}
	next.State = "completed"
	if err = m.store.Finish(ctx, next, 0); err != nil {
		t.Fatal(err)
	}
	get(anon, route, 200)
	exec(`UPDATE meta_studio_operations SET updated_at=now()-interval '11 minutes' WHERE id=$1`, op.ID)
	get(anon, route, 404)
	for _, state := range []string{"failed", "unknown", "cancelled", "draft", "queued", "scheduled"} {
		exec(`UPDATE meta_studio_operations SET state=$1,due_at=now(),updated_at=now() WHERE id=$2`, state, op.ID)
		get(anon, route, 404)
	}
	exec(`UPDATE meta_studio_operations SET state='completed',updated_at=now() WHERE id=$1`, op.ID)
	get(anon, route, 200)
	testMetaAssetStagingRecovery(t, server, a, jpeg)
	replaced := bytes.Clone(jpeg)
	replaced[12] ^= 1
	if _, err = store.UploadObject(ctx, a.key, replaced, a.format.mime); err != nil {
		t.Fatal("fixture replacement failed")
	}
	get(anon, route, 404)
	get(owner, preview, 404)
	if _, err = store.UploadObject(ctx, a.key, jpeg, a.format.mime); err != nil {
		t.Fatal("fixture restoration failed")
	}
	get(anon, route, 200)
	exec(`DELETE FROM user_accounts WHERE id=$1`, a.membership)
	exec(`INSERT INTO user_accounts(id,account_id,user_id,role) VALUES($1,$2,$3,'admin')`, a.membership, owner.Account, owner.User)
	get(anon, route, 404)
	get(owner, preview, 404)
	library(owner, picker, 200, 0)
	assertDB(`SELECT EXISTS(SELECT FROM meta_studio_assets WHERE id=$1 AND membership_id IS NULL AND status='ready')`, a.id)
}
func testMetaAssetStagingRecovery(t *testing.T, s *Server, live metaAsset, data []byte) {
	t.Helper()
	ctx := t.Context()
	db := s.repos.DB()
	future := time.Now().Add(time.Hour)
	if err := s.cleanupMetaAsset(ctx, live.actor.Account, live.id, future); err == nil {
		t.Fatal("active media entered cleanup")
	}
	stage := func() metaAsset {
		t.Helper()
		digest := sha256.Sum256(data)
		a := metaAsset{actor: live.actor, id: uuid.New(), mediaID: uuid.New(), name: "prueba.jpg", format: live.format,
			size: int64(len(data)), digest: digest[:]}
		a.key = a.objectKey()
		if err := s.metaStudio.stageMetaAsset(ctx, &a); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `UPDATE meta_studio_assets SET created_at=now()-interval '2 hours',cleanup_after=now() WHERE id=$1`, a.id); err != nil {
			t.Fatal(err)
		}
		return a
	}
	missing := stage()
	if err := s.cleanupMetaAssets(ctx); err != nil {
		t.Fatal(err)
	}
	var absent bool
	if err := db.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM meta_studio_assets WHERE id=$1)`, missing.id).Scan(&absent); err != nil || !absent {
		t.Fatal("orphan reservation survived")
	}
	pending := stage()
	if _, err := s.storage.UploadObject(ctx, pending.key, data, pending.format.mime); err != nil {
		t.Fatal("fixture write")
	}
	if err := s.cleanupMetaAsset(ctx, pending.actor.Account, pending.id, time.Now()); err == nil {
		t.Fatal("recent object deleted")
	}
	if err := s.cleanupMetaAsset(ctx, pending.actor.Account, pending.id, future); err != nil {
		t.Fatal(err)
	}
	if _, err := s.storage.GetFileInfo(ctx, pending.key); !storageSelfServiceObjectMissing(err) {
		t.Fatal("abandoned upload still present")
	}
	different := stage()
	changed := bytes.Clone(data)
	changed[12] ^= 1
	if _, err := s.storage.UploadObject(ctx, different.key, changed, different.format.mime); err != nil {
		t.Fatal("fixture write")
	}
	if err := s.cleanupMetaAsset(ctx, different.actor.Account, different.id, future); err == nil {
		t.Fatal("digest mismatch accepted")
	}
	for _, item := range []metaAsset{live, different} {
		if _, err := s.storage.GetFileInfo(ctx, item.key); err != nil {
			t.Fatal("protected object removed")
		}
	}
}
