package api

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/pkg/database"
	"io"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

var forwardingAPIMigrationOnce sync.Once
var forwardingAPIMigrationError error

func forwardingAPIPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	raw := os.Getenv("INTEGRITY_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("INTEGRITY_TEST_DATABASE_URL requires isolated PostgreSQL")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Path != "/program_survey_integrity_test" {
		t.Fatal("requires exact disposable program_survey_integrity_test database")
	}
	pool, err := pgxpool.New(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	forwardingAPIMigrationOnce.Do(func() { forwardingAPIMigrationError = database.Migrate(pool) })
	if forwardingAPIMigrationError != nil {
		t.Fatal(forwardingAPIMigrationError)
	}
	return pool
}

type forwardingFakeTransport struct {
	repos           *repository.Repositories
	account, device uuid.UUID
	mu              sync.Mutex
	calls           int
	failures        map[string]bool
}

func (f *forwardingFakeTransport) NewWhatsAppMessageID(uuid.UUID) (string, error) {
	return "QA" + strings.ReplaceAll(uuid.NewString(), "-", ""), nil
}
func (f *forwardingFakeTransport) ShareMessageWithID(ctx context.Context, device uuid.UUID, to string, source *domain.Message, id, mode, variant string) (*domain.Message, error) {
	f.mu.Lock()
	f.calls++
	unknown, failed := f.failures[to]
	f.mu.Unlock()
	if failed {
		return nil, &domain.ForwardSendError{Code: "synthetic_failure", OutcomeUnknown: unknown, Err: errors.New("synthetic transport result")}
	}
	chat, err := f.repos.Chat.FindByDeviceJID(ctx, f.account, device, to)
	if err != nil || chat == nil {
		return nil, errors.New("synthetic missing target")
	}
	next := domain.MessageForwarding{State: domain.ForwardingNotForwarded}
	if mode == domain.MessageSharingNative {
		next, err = domain.NextForwarding(*source)
		if err != nil {
			return nil, err
		}
	}
	kind, audio := source.MessageType, source.AudioPTT
	if variant == domain.MessageContentAudioDocument {
		document := "document"
		kind = &document
		audio = nil
	}
	limits, err := domain.MessageSharingOutputLimits(source, mode)
	if err != nil {
		return nil, err
	}
	status := "sent"
	message := &domain.Message{AccountID: f.account, ChatID: chat.ID, DeviceID: &device, MessageID: id, Body: source.Body, MessageType: kind, AudioPTT: audio, SharingLimits: &limits, IsFromMe: true, Status: &status, Timestamp: time.Now().UTC(), Forwarding: next, ForwardingSource: "clarin"}
	if err = f.repos.Message.Create(ctx, message); err != nil {
		return nil, err
	}
	return message, nil
}
func TestForwardBatchHTTPIntegrity(t *testing.T) {
	pool := forwardingAPIPool(t)
	ctx := context.Background()
	repos := repository.NewRepositories(pool)
	account, foreign, user, device := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO accounts(id,name) VALUES($1,'Synthetic forward API'),($2,'Synthetic other')`, account, foreign)
	originalAccount := account
	t.Cleanup(func() { exec(`DELETE FROM accounts WHERE id=ANY($1::uuid[])`, []uuid.UUID{originalAccount, foreign}) })
	exec(`INSERT INTO users(id,account_id,username,email,password_hash,display_name) VALUES($1,$2,$3,$4,'test-only','Synthetic operator')`, user, account, "fwd-"+user.String(), user.String()+"@test.invalid")
	exec(`INSERT INTO devices(id,account_id,name,status,provider) VALUES($1,$2,'Synthetic forwarding','connected','whatsapp_web')`, device, account)
	if _, err := repos.Chat.BindWhatsAppOwner(ctx, account, device, "51900000999@s.whatsapp.net", "70000999@lid", "qa-active-synthetic"); err != nil {
		t.Fatal(err)
	}
	chats := make([]*domain.Chat, 3)
	for i, phone := range []string{"51900000111", "51900000222", "51900000333"} {
		chat, err := repos.Chat.GetOrCreate(ctx, account, device, phone+"@s.whatsapp.net", "Synthetic")
		if err != nil {
			t.Fatal(err)
		}
		chats[i] = chat
	}
	body, kind, status := "QA synthetic forward", "text", "received"
	source := &domain.Message{AccountID: account, ChatID: chats[0].ID, DeviceID: &device, MessageID: uuid.NewString(), Body: &body, MessageType: &kind, Status: &status, Timestamp: time.Now().UTC(), Forwarding: domain.MessageForwarding{State: domain.ForwardingNotForwarded}}
	if err := repos.Message.Create(ctx, source); err != nil {
		t.Fatal(err)
	}
	fake := &forwardingFakeTransport{repos: repos, account: account, device: device, failures: map[string]bool{}}
	server := &Server{repos: repos, services: service.NewServices(repos, nil, nil), forwardTransport: fake}
	t.Run("status source revision and removal", func(t *testing.T) {
		current, err := repos.Chat.GetByID(ctx, chats[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		share := statusSource{account: account, device: device, chat: current.ID, message: source.ID, kind: kind, revision: current.BindingRevision}
		if _, err := server.checkStatusSource(ctx, share); err != nil {
			t.Fatal("current, authorized original", err)
		}
		stale := share
		stale.revision++
		if _, err := server.checkStatusSource(ctx, stale); err == nil {
			t.Fatal("changed line accepted")
		}
		foreignSource := share
		foreignSource.account = foreign
		if _, err := server.checkStatusSource(ctx, foreignSource); err == nil {
			t.Fatal("foreign account accepted")
		}
		exec(`UPDATE messages SET mcp_hide_after=NOW()+interval '1 hour' WHERE account_id=$1 AND id=$2`, account, source.ID)
		defer exec(`UPDATE messages SET mcp_hide_after=NULL WHERE account_id=$1 AND id=$2`, account, source.ID)
		if _, err := server.checkStatusSource(ctx, share); err == nil {
			t.Fatal("disappearing message accepted")
		}
	})
	enabled := false
	server.forwardCapabilityCheck = func(uuid.UUID) bool { return enabled }
	server.forwardDeviceCheck = func(ctx context.Context, accountID, deviceID uuid.UUID) (*domain.Device, error) {
		candidate, err := repos.Device.GetByID(ctx, deviceID)
		if err != nil {
			return nil, err
		}
		if candidate == nil || candidate.AccountID != accountID {
			return nil, fiber.ErrNotFound
		}
		if !deviceCanSendManual(candidate) {
			return nil, fiber.ErrConflict
		}
		return candidate, nil
	}

	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error { c.Locals("account_id", account); c.Locals("user_id", user); return c.Next() })
	app.Post("/batch", server.handleForwardBatch)
	app.Post("/legacy", server.handleForwardMessage)
	app.Get("/batch/:id", server.handleGetForwardBatch)
	// A stale client without an idempotency key must fail before looking up
	// content or calling a provider, rather than manufacturing another send key.
	legacyRaw, _ := json.Marshal(map[string]any{"device_id": device, "to": chats[1].JID, "chat_id": chats[0].ID, "message_id": source.MessageID})
	legacyRequest := httptest.NewRequest("POST", "/legacy", strings.NewReader(string(legacyRaw)))
	legacyRequest.Header.Set("Content-Type", "application/json")
	legacyResponse, legacyErr := app.Test(legacyRequest, 30000)
	if legacyErr != nil || legacyResponse.StatusCode != 409 || fake.calls != 0 {
		t.Fatal("legacy forwarding without a key was accepted", legacyErr)
	}
	var legacyResult map[string]any
	if err := json.NewDecoder(legacyResponse.Body).Decode(&legacyResult); err != nil || legacyResult["code"] != "forward_batch_required" {
		t.Fatal("missing-key upgrade response absent", err)
	}
	legacyResponse.Body.Close()
	request := forwardBatchRequest{SourceChatID: chats[0].ID, SourceMessageID: source.ID, DeviceID: device, DestinationChatIDs: []uuid.UUID{chats[1].ID}, ClientOperationID: uuid.New()}
	send := func(req forwardBatchRequest) (int, map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(req)
		r := httptest.NewRequest("POST", "/batch", strings.NewReader(string(raw)))
		r.Header.Set("Content-Type", "application/json")
		response, err := app.Test(r, 30000)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		payload, _ := io.ReadAll(response.Body)
		var data map[string]any
		if err = json.Unmarshal(payload, &data); err != nil {
			t.Fatalf("decode response: %s", payload)
		}
		return response.StatusCode, data
	}
	code, receipt := send(request)
	if code != 503 || receipt["code"] != "forward_capability_unverified" || fake.calls != 0 {
		t.Fatalf("unverified capability sent: %d %+v", code, receipt)
	}
	enabled = true
	exec(`UPDATE contacts SET custom_name='Nélida Pérez' WHERE account_id=$1 AND id=$2`, account, chats[1].ContactID)
	code, receipt = send(request)
	if code != 200 || receipt["success"] != true || fake.calls != 1 {
		t.Fatalf("initial result %d %+v calls=%d", code, receipt, fake.calls)
	}
	if receipt["results"].([]any)[0].(map[string]any)["destination_name"] != "Nélida Pérez" {
		t.Fatal("missing destination label")
	}
	enabled = false
	exec(`UPDATE contacts SET custom_name='Ana Pérez' WHERE account_id=$1 AND id=$2`, account, chats[1].ContactID)
	code, receipt = send(request)
	if receipt["results"].([]any)[0].(map[string]any)["destination_name"] != "Ana Pérez" {
		t.Fatal("stale destination label in restored receipt")
	}
	if code != 200 || fake.calls != 1 {
		t.Fatal("lost-response replay unavailable or called transport while capability disabled")
	}
	statusResponse, statusErr := app.Test(httptest.NewRequest("GET", "/batch/"+request.ClientOperationID.String(), nil))
	if statusErr != nil || statusResponse.StatusCode != 200 {
		t.Fatal("disabled capability hid prior receipt", statusErr)
	}
	statusResponse.Body.Close()
	newRequest := request
	newRequest.ClientOperationID = uuid.New()
	code, receipt = send(newRequest)
	if code != 503 || receipt["code"] != "forward_capability_unverified" || fake.calls != 1 {
		t.Fatal("disabled capability prepared a new send")
	}
	enabled = true
	request.DestinationChatIDs = []uuid.UUID{chats[2].ID}
	code, receipt = send(request)
	if code != 409 || receipt["code"] != "forward_operation_conflict" || fake.calls != 1 {
		t.Fatal("changed operation accepted", code, receipt)
	}
	// Reject an entire batch before any recipient is sent.
	request.ClientOperationID = uuid.New()
	request.DestinationChatIDs = []uuid.UUID{chats[1].ID, uuid.New()}
	code, _ = send(request)
	if code != 404 || fake.calls != 1 {
		t.Fatal("partial send during prevalidation")
	}
	request.ClientOperationID = uuid.New()
	request.DestinationChatIDs = []uuid.UUID{chats[1].ID, chats[2].ID}
	fake.failures[chats[2].JID] = true
	code, receipt = send(request)
	if code != 200 || fake.calls != 3 {
		t.Fatalf("partial receipt %d %+v", code, receipt)
	}
	results := receipt["results"].([]any)
	uncertain := 0
	sent := 0
	for _, item := range results {
		row := item.(map[string]any)
		if row["state"] == "uncertain" {
			uncertain++
			if row["can_retry"] != false {
				t.Fatal("unsafe retry offered")
			}
		}
		if row["state"] == "sent" {
			sent++
		}
	}
	if sent != 1 || uncertain != 1 {
		t.Fatal("partial outcomes not represented", receipt)
	}
	code, _ = send(request)
	if code != 200 || fake.calls != 3 {
		t.Fatal("uncertain replay resent messages")
	}
	response, err := app.Test(httptest.NewRequest("GET", "/batch/"+request.ClientOperationID.String(), nil))
	if err != nil || response.StatusCode != 200 {
		t.Fatal("receipt status unavailable", err)
	}
	response.Body.Close()
	// Change the exact destination after the operation/target snapshot is
	// inserted but before the first fresh preflight. A same-UUID retry must
	// never silently address the replacement JID selected by this race.
	changingTarget, createErr := repos.Chat.GetOrCreate(ctx, originalAccount, device, "51900000444@s.whatsapp.net", "Synthetic changing target")
	if createErr != nil {
		t.Fatal(createErr)
	}
	triggerName := "qa_forward_destination_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	exec(`CREATE FUNCTION ` + triggerName + `() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
      IF NEW.account_id='` + originalAccount.String() + `'::uuid AND NEW.chat_id='` + changingTarget.ID.String() + `'::uuid THEN
       UPDATE chats SET jid='51900000555@s.whatsapp.net' WHERE account_id=NEW.account_id AND id=NEW.chat_id;
      END IF;RETURN NEW;END $$`)
	exec(`CREATE TRIGGER ` + triggerName + ` AFTER INSERT ON message_forward_targets FOR EACH ROW EXECUTE FUNCTION ` + triggerName + `()`)
	dropRaceTrigger := func() {
		exec(`DROP TRIGGER IF EXISTS ` + triggerName + ` ON message_forward_targets`)
		exec(`DROP FUNCTION IF EXISTS ` + triggerName + `() `)
	}
	t.Cleanup(dropRaceTrigger)
	request.ClientOperationID = uuid.New()
	request.DestinationChatIDs = []uuid.UUID{changingTarget.ID}
	callsBeforeRace := fake.calls
	code, receipt = send(request)
	if code != 200 || fake.calls != callsBeforeRace {
		t.Fatal("changed recipient reached transport", code, receipt)
	}
	raceResults := receipt["results"].([]any)
	if len(raceResults) != 1 {
		t.Fatal("missing changed destination receipt")
	}
	raceResult := raceResults[0].(map[string]any)
	if raceResult["state"] != "failed" || raceResult["code"] != "forward_destination_changed" || raceResult["can_retry"] != false {
		t.Fatal("changed destination offered blind retry", raceResult)
	}
	if _, leaked := raceResult["destination_name"]; leaked {
		t.Fatal("changed destination inherited a recipient label")
	}
	// Even if an older transport failure allowed retry, a later reassignment
	// must never attach the new name or give permission to retry.
	exec(`UPDATE message_forward_targets SET can_retry=TRUE WHERE account_id=$1 AND operation_id=$2`, account, request.ClientOperationID)
	code, receipt = send(request)
	if code != 200 || fake.calls != callsBeforeRace {
		t.Fatal("changed recipient replay reached transport")
	}
	replayed := receipt["results"].([]any)[0].(map[string]any)
	if _, leaked := replayed["destination_name"]; leaked || replayed["can_retry"] != false {
		t.Fatal("changed destination leaked its new identity on replay")
	}
	dropRaceTrigger()

	// A new operation can reserve each confirmed failure only once. A stale
	// second tab cannot use the old receipt to send another copy.
	failed := newRequest
	failed.ClientOperationID = uuid.New()
	fake.failures[chats[1].JID] = false
	code, receipt = send(failed)
	if code != 200 || receipt["results"].([]any)[0].(map[string]any)["can_retry"] != true {
		t.Fatal("expected a retryable failure", code, receipt)
	}
	delete(fake.failures, chats[1].JID)
	beforeRetry := fake.calls
	retry := failed
	retry.ClientOperationID = uuid.New()
	retry.RetryOf = &failed.ClientOperationID
	for _, prior := range []uuid.UUID{uuid.New(), request.ClientOperationID} {
		invalid := retry
		invalid.RetryOf = &prior
		if code, receipt = send(invalid); code != 409 || receipt["code"] != "forward_retry_unavailable" || fake.calls != beforeRetry {
			t.Fatal("unrelated receipt used for a retry", code, receipt)
		}
	}
	for i := 0; i < 2; i++ {
		if code, receipt = send(retry); code != 200 || fake.calls != beforeRetry+1 {
			t.Fatal("retry not idempotent", code, receipt)
		}
	}
	retry.ClientOperationID = uuid.New()
	if code, receipt = send(retry); code != 409 || receipt["code"] != "forward_retry_unavailable" || fake.calls != beforeRetry+1 {
		t.Fatal("a stale second tab repeated a retry", code, receipt)
	}

	// Copy is an explicit fresh envelope and works without native capability or
	// legacy provenance. Its local restrictions still survive persistence/replay.
	enabled = false
	copySource := *source
	copySource.ID = uuid.Nil
	copySource.MessageID = uuid.NewString()
	copySource.Forwarding = domain.MessageForwarding{}
	copySource.SharingLimits = &domain.MessageSharingLimits{MaxChats: 1, MaxGroups: 1}
	if err = repos.Message.Create(ctx, &copySource); err != nil {
		t.Fatal(err)
	}
	copyRequest := forwardBatchRequest{SourceChatID: chats[0].ID, SourceMessageID: copySource.ID, DeviceID: device, DestinationChatIDs: []uuid.UUID{chats[1].ID}, ClientOperationID: uuid.New(), Mode: domain.MessageSharingCopy}
	beforeCopy := fake.calls
	code, receipt = send(copyRequest)
	if code != 200 || fake.calls != beforeCopy+1 || receipt["mode"] != "copy" || receipt["content_variant"] != "original" {
		t.Fatal("copy was gated by native capability", code, receipt)
	}
	copyResult := receipt["results"].([]any)[0].(map[string]any)["message"].(map[string]any)
	if copyResult["forwarding"].(map[string]any)["state"] != domain.ForwardingNotForwarded || copyResult["sharing_limits"].(map[string]any)["max_chats"] != float64(1) {
		t.Fatal("copy lost distinct flags/policy", copyResult)
	}
	code, _ = send(copyRequest)
	if code != 200 || fake.calls != beforeCopy+1 {
		t.Fatal("copy replay resent")
	}
	changedMode := copyRequest
	changedMode.Mode = domain.MessageSharingNative
	code, receipt = send(changedMode)
	if code != 409 || receipt["code"] != "forward_operation_conflict" || fake.calls != beforeCopy+1 {
		t.Fatal("mode change reused reservation", code, receipt)
	}
	copyRequest.ClientOperationID = uuid.New()
	copyRequest.DestinationChatIDs = []uuid.UUID{chats[1].ID, chats[2].ID}
	code, receipt = send(copyRequest)
	if code != 422 || receipt["code"] != "forward_frequent_limit" || fake.calls != beforeCopy+1 {
		t.Fatal("copy laundered local limit", code, receipt)
	}
	// An uncertain copy cannot be retried as native or converted to another
	// content variant under the same operation identity.
	copyRequest.ClientOperationID = uuid.New()
	copyRequest.DestinationChatIDs = []uuid.UUID{chats[2].ID}
	code, receipt = send(copyRequest)
	if code != 200 || receipt["results"].([]any)[0].(map[string]any)["state"] != "uncertain" {
		t.Fatal("copy uncertainty absent", code, receipt)
	}
	callsAfterUncertain := fake.calls
	code, _ = send(copyRequest)
	if code != 200 || fake.calls != callsAfterUncertain {
		t.Fatal("uncertain copy replay resent")
	}
	copyRequest.ContentVariant = domain.MessageContentAudioDocument
	code, receipt = send(copyRequest)
	if code != 409 || receipt["code"] != "forward_operation_conflict" || fake.calls != callsAfterUncertain {
		t.Fatal("uncertain variant changed", code, receipt)
	}
	// audio_document is opt-in; an unknown voice-note kind is never guessed.
	audioSource := copySource
	audioSource.ID = uuid.Nil
	audioSource.MessageID = uuid.NewString()
	audioKind := "audio"
	audioSource.MessageType = &audioKind
	audioURL := "https://test.invalid/synthetic.wav"
	audioSource.MediaURL = &audioURL
	if err = repos.Message.Create(ctx, &audioSource); err != nil {
		t.Fatal(err)
	}
	audioRequest := forwardBatchRequest{SourceChatID: chats[0].ID, SourceMessageID: audioSource.ID, DeviceID: device, DestinationChatIDs: []uuid.UUID{chats[1].ID}, ClientOperationID: uuid.New(), Mode: domain.MessageSharingCopy}
	code, receipt = send(audioRequest)
	if code != 409 || receipt["code"] != "forward_audio_kind_unknown" || fake.calls != callsAfterUncertain {
		t.Fatal("unknown PTT guessed", code, receipt)
	}
	audioRequest.ContentVariant = domain.MessageContentAudioDocument
	code, receipt = send(audioRequest)
	if code != 200 || fake.calls != callsAfterUncertain+1 {
		t.Fatal("explicit audio document rejected", code, receipt)
	}
	audioResult := receipt["results"].([]any)[0].(map[string]any)["message"].(map[string]any)
	if audioResult["message_type"] != "document" || audioResult["audio_ptt"] != nil {
		t.Fatal("audio document fidelity misrepresented", audioResult)
	}
	// Another account cannot observe an operation even with the same actor UUID.
	account = foreign
	response, err = app.Test(httptest.NewRequest("GET", "/batch/"+request.ClientOperationID.String(), nil))
	if err != nil || response.StatusCode != 404 {
		t.Fatal("foreign receipt visible", err)
	}
	response.Body.Close()
}
