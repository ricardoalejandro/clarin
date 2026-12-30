package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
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

type agentQAQR struct {
	uploads, images, texts int
	failUpload, failSend   bool
	image                  uuid.UUID
	data                   []byte
}

func (q *agentQAQR) SendMessage(ctx context.Context, device uuid.UUID, jid, text string) (*domain.Message, error) {
	q.texts++
	if !strings.Contains(text, "No pude adjuntar") {
		return nil, errors.New("missing fallback")
	}
	return nil, domain.ValidateMessageSendAuthorization(ctx)
}
func (q *agentQAQR) UploadAgentImage(_ context.Context, _ uuid.UUID, _ string, a repository.AIImage, url string, data []byte) (*whatsapp.PreUploadedMedia, error) {
	q.uploads++
	if q.failUpload || a.ID != q.image || !bytes.Equal(q.data, data) || url != mediaProxyURLFromObjectKey(a.ObjectKey()) {
		return nil, errors.New("upload failed")
	}
	return &whatsapp.PreUploadedMedia{MediaType: "image", OriginalURL: url}, nil
}
func (q *agentQAQR) SendPreUploadedMediaMessage(ctx context.Context, device uuid.UUID, jid, caption string, m *whatsapp.PreUploadedMedia) (*domain.Message, error) {
	q.images++
	if err := domain.ValidateMessageSendAuthorization(ctx); err != nil {
		return nil, err
	}
	if q.failSend {
		return nil, domain.ErrSendOutcomePending
	}
	if m.MediaType != "image" || caption != "Te comparto los horarios." {
		return nil, errors.New("wrong media caption")
	}
	return nil, nil
}

// Real HTTP, PostgreSQL and isolated MinIO. Both WhatsApp transports and
// the model are simulated. There is no route to an external provider.
func TestAIAgentImagesPostgres(t *testing.T) {
	store := metaAssetTestStorage(t)
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(sql string, args ...any) { t.Helper(); _, err := pool.Exec(ctx, sql, args...); must(err) }
	assertDB := func(sql string, args ...any) {
		t.Helper()
		var ok bool
		must(pool.QueryRow(ctx, sql, args...).Scan(&ok))
		if !ok {
			t.Fatal("database invariant failed", sql)
		}
	}
	actor := repository.AIBotActor{Account: uuid.New(), User: uuid.New()}
	account, admin, deviceID := actor.Account, actor.User, uuid.New()
	foreign := uuid.New()
	line, channel, peer := "51900000111", "80000000062", "51900000222"
	provider := domain.DeviceProviderWhatsAppCloudAPI
	const token = "synthetic-cloud-token"
	key := "sk-" + strings.Repeat("x", 32)
	raw := metaImageFixture(t, ".png")
	alternate := metaImageFixture(t, ".jpg")
	app := fiber.New(fiber.Config{BodyLimit: 7 << 20})
	uploadCount, sendCount, textCount, readCount := 0, 0, 0, 0
	forceUploadFailure := false
	s := &Server{app: app, storage: store, repos: repository.NewRepositories(pool), cfg: &config.Config{WhatsAppCloudAppID: "123", WhatsAppCloudAppSecret: "synthetic",
		WhatsAppCloudGraphBaseURL: "https://graph.facebook.com", WhatsAppCloudGraphVersion: "v23.0", WhatsAppCloudTokenEncryptionKey: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{42}, 32))},
		cloudHTTP: &http.Client{Transport: providerTestTransport(func(req *http.Request) (*http.Response, error) {
			if req.Method != "POST" || req.URL.Host != "graph.facebook.com" || req.Header.Get("Authorization") != "Bearer "+token {
				return nil, errors.New("wrong route")
			}
			response := ""
			switch req.URL.Path {
			case "/v23.0/" + channel + "/media":
				uploadCount++
				if forceUploadFailure {
					return nil, errors.New("upload unavailable")
				}
				file, header, err := req.FormFile("file")
				if err != nil {
					return nil, err
				}
				data, _ := io.ReadAll(file)
				file.Close()
				if !bytes.Equal(raw, data) || !strings.HasSuffix(header.Filename, ".png") || header.Filename == "afiche.png" {
					t.Error("incorrect or identifying upload")
				}
				response = `{"id":"99900000027"}`
			case "/v23.0/" + channel + "/messages":
				var payload struct {
					Type, To string
					Image    struct{ ID, Caption string }
					Text     struct{ Body string }
				}
				if json.NewDecoder(req.Body).Decode(&payload) != nil || payload.To != peer {
					return nil, errors.New("wrong destination")
				}
				switch payload.Type {
				case "image":
					if payload.Image.ID != "99900000027" || payload.Image.Caption != "Te comparto los horarios." || payload.Text.Body != "" {
						t.Error("invalid Cloud attachment")
					}
					sendCount++
				case "text":
					if !strings.Contains(payload.Text.Body, "No pude adjuntar") {
						t.Error("missing fallback")
					}
					textCount++
				default:
					t.Error("wrong Cloud payload")
				}
				response = fmt.Sprintf(`{"contacts":[{"wa_id":%q}],"messages":[{"id":%q}]}`, peer, uuid.NewString())
			default:
				return nil, errors.New("unexpected Cloud call")
			}
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(response))}, nil
		})}}
	s.services = service.NewServices(s.repos, nil, nil)
	exec("INSERT INTO accounts(id,name) VALUES ($1,'Images'),($2,'Other')", account, foreign)
	cipher, err := s.cloudTokenCipher()
	must(err)
	enc, err := cipher.Seal(token, cloudCredentialAAD(account, deviceID))
	must(err)
	exec("INSERT INTO users(id,account_id,username,email,password_hash,is_active) VALUES($1,$2,$3,$4,'fixture',true)", admin, account, admin.String(), admin.String()+"@example.invalid")
	exec("INSERT INTO user_accounts(user_id,account_id,role) VALUES($1,$2,'admin'),($1,$3,'admin')", admin, account, foreign)
	exec(`INSERT INTO devices(id,account_id,name,provider,status,receive_messages,phone,jid,api_sending_enabled,phone_number_id,waba_id,api_webhook_status)
 VALUES($1,$2,'Test','whatsapp_cloud_api','connected',true,$3,$4,true,$5,'80000000068','subscribed')`, deviceID, account, line, line+"@s.whatsapp.net", channel)
	exec("INSERT INTO whatsapp_cloud_credentials(account_id,device_id,access_token_encrypted) VALUES($1,$2,$3)", account, deviceID, enc)
	protected := app.Group("/api", func(c *fiber.Ctx) error {
		accountID := uuid.MustParse(c.Get("qa-account"))
		c.Locals("user_id", admin)
		c.Locals("account_id", accountID)
		c.Locals("claims", &service.JWTClaims{UserID: admin, AccountID: accountID, Role: "admin", Permissions: []string{domain.PermBots, domain.PermChats}})
		return c.Next()
	})
	var imageID string
	var modelCalls int
	respond := func(_ context.Context, secret string, p domain.AIBotProfile, question string, h []domain.AIBotTurn) (domain.AIBotReply, error) {
		modelCalls++
		if key != secret || len(p.RuntimeImageIDs) != 1 || p.RuntimeImageIDs[0] != imageID || strings.Contains(p.RuntimeKnowledge, imageID) || !strings.Contains(p.RuntimeKnowledge, `"media_index":1`) {
			t.Error("unsafe image projection")
		}
		if question == "Otra foto del taller" && (len(h) != 1 || h[0].Answer != "Te comparto los horarios.") {
			t.Error("missing verified caption in context")
		}
		return domain.AIBotReply{Text: "Te comparto los horarios.", MediaIndex: 1}, nil
	}
	s.registerAIBotProvider(protected, respond, nil)
	// Same middleware as the production endpoint, with a test-only reader.
	protected.Post("/qa/:image", s.requireAIBotAdmin, s.describeAIImage(func(_ context.Context, secret, model, mime string, data []byte) (string, error) {
		readCount++
		if secret != key || model != "gpt-6.1-terra" || mime != "image/png" || !bytes.Equal(data, raw) {
			return "", errors.New("wrong image scope")
		}
		return "Taller de primavera, lunes.", nil
	}))
	type body = map[string]any
	request := func(id uuid.UUID, method, route string, payload any, status int) []byte {
		t.Helper()
		var buf bytes.Buffer
		ct := "application/json"
		if form, ok := payload.(map[string][]byte); ok {
			writer := multipart.NewWriter(&buf)
			for name, data := range form {
				part, err := writer.CreateFormFile("file", name)
				must(err)
				_, err = part.Write(data)
				must(err)
			}
			must(writer.Close())
			ct = writer.FormDataContentType()
		} else if payload != nil {
			must(json.NewEncoder(&buf).Encode(payload))
		}
		req := httptest.NewRequest(method, "/api"+route, &buf)
		req.Header.Set("Content-Type", ct)
		req.Header.Set("qa-account", id.String())
		if !strings.Contains(route, "unauthorized") {
			req.Header.Set("X-Requested-With", "Clarin-Bots-"+id.String()+"-"+admin.String())
		}
		res, err := app.Test(req, 12000)
		must(err)
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		must(err)
		if res.StatusCode != status {
			t.Fatalf("%s %s: got %d, want %d, %.180s", method, route, res.StatusCode, status, data)
		}
		if bytes.Contains(data, []byte(key)) || bytes.Contains(data, []byte("/agent-images/")) {
			t.Fatal("storage key or credential leaked")
		}
		return data
	}
	const root = "/ai-bots"
	const lib = root + "/images"
	request(account, "GET", lib+"?unauthorized", nil, 403)
	request(account, "PUT", root+"/openai", body{"key_revision": 0, "key": key, "confirmed": true}, 200)
	request(account, "POST", lib, map[string][]byte{"bad.png": []byte("not an image")}, 422)
	request(account, "POST", lib, map[string][]byte{"bad.jpg": raw}, 422)
	request(account, "POST", lib, map[string][]byte{"bad.mp4": raw}, 422)
	request(account, "POST", lib, map[string][]byte{"bad.png": append(raw, 1)}, 422)
	request(account, "POST", lib, map[string][]byte{"too-large.png": make([]byte, (5<<20)+1)}, 413)
	request(account, "POST", lib, map[string][]byte{"a.png": raw, "b.jpg": alternate}, 400)
	var created struct {
		Image    repository.AIImage
		Existing bool
	}
	upload := func(id uuid.UUID, name string, data []byte) string {
		t.Helper()
		must(json.Unmarshal(request(id, "POST", lib, map[string][]byte{name: data}, 200), &created))
		if created.Image.ID == uuid.Nil || len(created.Image.Thumbnail) < 30 || created.Image.Size != int64(len(data)) {
			t.Fatal("missing image metadata")
		}
		return created.Image.ID.String()
	}
	imageID = upload(account, "afiche.png", raw)
	if created.Existing || upload(account, "otra.png", raw) != imageID || !created.Existing {
		t.Fatal("same account dedupe failed")
	}
	if upload(foreign, "afiche.png", raw) == imageID || created.Existing {
		t.Fatal("cross-account collision")
	}
	if !bytes.Equal(request(account, "GET", lib+"/"+imageID, nil, 200), raw) {
		t.Fatal("preview changed")
	}
	request(foreign, "GET", lib+"/"+imageID, nil, 409)
	request(foreign, "DELETE", lib+"/"+imageID, body{"confirmed": true}, 409)
	if bytes.Contains(request(foreign, "GET", lib, nil, 200), []byte(imageID)) {
		t.Fatal("other tenant saw library")
	}
	request(account, "POST", lib+"/"+imageID+"/describe", body{"key_revision": 1, "model": "gpt-6.1-terra"}, 400)
	desc := body{"key_revision": 1, "model": "gpt-6.1-terra", "confirmed": true}
	request(foreign, "POST", "/qa/"+imageID, desc, 409)
	if !bytes.Contains(request(account, "POST", "/qa/"+imageID, desc, 200), []byte("primavera")) || readCount != 1 {
		t.Fatal("opt-in reading mismatch")
	}
	draft := domain.AIBotProfile{Name: "Luz", Tone: "friendly", Topics: "Talleres", Personality: "Amable", Boundaries: "No aceptar pagos", Knowledge: "Taller de primavera", Model: "gpt-6.1-terra",
		Articles: []domain.AIAgentArticle{{ID: uuid.NewString(), Title: "Taller", Text: "Lunes de 9 a 12", ImageID: imageID, SendWhen: "Quieren ver los horarios del taller"}}}
	request(foreign, "POST", root, body{"profile": draft}, 409)
	var saved struct {
		Bot uuid.UUID `json:"bot_id"`
	}
	must(json.Unmarshal(request(account, "POST", root, body{"profile": draft}, 200), &saved))
	path := root + "/" + saved.Bot.String()
	request(account, "DELETE", lib+"/"+imageID, body{"confirmed": false}, 400)
	request(account, "DELETE", lib+"/"+imageID, body{"confirmed": true}, 409)
	if !bytes.Contains(request(account, "POST", path+"/test", body{"question": "Muéstrame el afiche", "revision": 1, "key_revision": 1}, 200), []byte(imageID)) {
		t.Fatal("trial did not receive image")
	}
	settings := domain.AIBotActivation{DeviceID: deviceID, Provider: provider, Phone: line, Audience: "pilot", PilotPhones: []string{peer}, DailyLimit: 20, Confirmed: true}
	request(account, "POST", path+"/activate", body{"revision": 1, "key_revision": 1, "settings": settings}, 200)
	draft.Articles = []domain.AIAgentArticle{}
	request(account, "PUT", path, body{"revision": 1, "profile": draft}, 200)
	request(account, "DELETE", lib+"/"+imageID, body{"confirmed": true}, 409)
	asset, err := s.repos.Bot.AIImage(ctx, account, uuid.MustParse(imageID))
	must(err)
	assertDB(`SELECT EXISTS(SELECT FROM storage_objects WHERE account_id=$1 AND object_key=$2 AND status='active' AND source='ai_agent')`, account, asset.ObjectKey())
	jid := peer + "@s.whatsapp.net"
	chat, err := s.repos.Chat.GetOrCreate(ctx, account, deviceID, jid, "Prueba")
	must(err)
	claim := func(question string) *repository.AIRun {
		t.Helper()
		msg := &domain.Message{AccountID: account, DeviceID: &deviceID, ChatID: chat.ID, Provider: &provider, FromJID: &jid, MessageID: uuid.NewString(), Body: &question, MessageType: strPtr("text"), Status: strPtr("received"), Timestamp: time.Now()}
		must(s.repos.Message.Create(ctx, msg))
		must(s.repos.WhatsAppAPI.UpdateChatServiceWindow(ctx, chat.ID, provider, true, msg.Timestamp))
		s.repos.Bot.EnqueueAI(ctx, msg, provider, "")
		exec("UPDATE ai_bot_runs SET created_at=now()-interval '3 seconds' WHERE account_id=$1 AND incoming_id=$2", account, msg.ID)
		run, err := s.repos.Bot.ClaimAI(ctx)
		must(err)
		if run == nil {
			t.Fatal("expected queued turn")
		}
		return run
	}
	worker := &aiWorker{repo: s.repos.Bot, cipher: cipher, ready: s.aiBotReady, allowed: func(context.Context, uuid.UUID) (bool, error) { return true, nil }, respond: respond, send: s.sendAIText}
	run := claim("Quiero el afiche")
	worker.process(ctx, *run)
	if sendCount != 1 || uploadCount != 1 || textCount != 0 {
		t.Fatalf("Cloud delivery %d uploads, %d images, %d texts", uploadCount, sendCount, textCount)
	}
	assertDB(`SELECT EXISTS(SELECT FROM ai_bot_runs r JOIN messages m ON m.id=r.outgoing_id AND m.account_id=r.account_id
    WHERE r.account_id=$1 AND r.id=$2 AND r.state='sent' AND m.media_asset_id=$3 AND m.message_type='image' AND m.sender->>'origin'='ai_bot' AND m.body='Te comparto los horarios.')`, account, run.ID, asset.Asset)
	forceUploadFailure = true
	worker.process(ctx, *claim("Otra foto del taller"))
	if uploadCount != 2 || sendCount != 1 || textCount != 1 {
		t.Fatal("Cloud number of attempts after upload failure")
	}
	run = claim("Imagen del horario")
	job, err := s.repos.Bot.ReserveAI(ctx, *run)
	must(err)
	attempts := 0
	sendCtx := domain.WithMessageSendContext(ctx, domain.MessageSendContext{AccountID: account, ChatID: job.Chat, Sender: domain.MessageSender{Origin: "ai_bot"}, BeforeProviderSend: func(context.Context) error { attempts++; return nil }})
	q := &agentQAQR{image: asset.ID, data: raw}
	sendQR := func() error {
		job.Decision = domain.AIBotReply{Text: "Te comparto los horarios.", ImageID: imageID}
		_, err := s.sendAIQR(sendCtx, job, job.Decision.Text, q)
		return err
	}
	must(sendQR())
	q.failSend = true
	if !errors.Is(sendQR(), domain.ErrSendOutcomePending) || q.texts != 0 || q.images != 2 {
		t.Fatal("ambiguous QR retried")
	}
	q.failUpload = true
	must(sendQR())
	if attempts != 3 || q.texts != 1 || q.uploads != 3 || q.images != 2 {
		t.Fatal("wrong QR attempts")
	}
	// Different bytes behind an inventoried key must never reach either provider.
	modified := bytes.Clone(raw)
	modified[len(modified)-1] ^= 1
	_, err = store.UploadObject(ctx, asset.ObjectKey(), modified, asset.MIME())
	must(err)
	must(sendQR())
	if q.uploads != 3 || q.texts != 2 || attempts != 4 {
		t.Fatal("tampered image sent")
	}
	_, err = store.UploadObject(ctx, asset.ObjectKey(), raw, asset.MIME())
	must(err)
	must(s.repos.Bot.FinishAI(ctx, *run, "skipped", nil))
	exec("UPDATE ai_bot_publications SET active=false WHERE account_id=$1", account)
	request(account, "DELETE", lib+"/"+imageID, body{"confirmed": true}, 200)
	request(account, "GET", lib+"/"+imageID, nil, 409)
	stored, err := store.GetFileLimited(ctx, asset.ObjectKey(), asset.Size)
	must(err)
	if !bytes.Equal(stored, raw) {
		t.Fatal("historic media changed")
	}
	unused := upload(account, "test.jpg", alternate)
	request(account, "DELETE", lib+"/"+unused, body{"confirmed": true}, 200)
	assertDB("SELECT count(*)=1 FROM storage_upload_ownership WHERE account_id=$1 AND actor_id=$2 AND provenance_verified AND state='active'", account, admin)
	digest := sha256.Sum256(alternate)
	staged, _, _, err := s.repos.Bot.StageAIImage(ctx, actor, repository.AIImage{ID: uuid.New(), Asset: uuid.New(), Account: account, User: admin, Digest: digest[:], Size: int64(len(alternate)), Ext: ".jpg", Thumbnail: created.Image.Thumbnail, Name: "incomplete.jpg"})
	must(err)
	_, err = store.UploadObject(ctx, staged.ObjectKey(), alternate, staged.MIME())
	must(err)
	exec("UPDATE ai_agent_images SET cleanup_after=now()-interval '1 hour' WHERE account_id=$1 AND id=$2", account, staged.ID)
	s.cleanupAIImages(ctx)
	assertDB("SELECT NOT EXISTS(SELECT FROM media_assets WHERE account_id=$1 AND id=$2)", account, staged.Asset)
	if _, err = store.GetFileInfo(ctx, staged.ObjectKey()); err == nil {
		t.Fatal("expired staging bytes remain")
	}
	if modelCalls != 3 {
		t.Fatalf("unexpected generations %d", modelCalls)
	}
}
