package api

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
	whiteboardcore "github.com/naperu/clarin/internal/whiteboard"
)

func TestWhiteboardJSONGuardsRejectCompressedBodiesBeforeHandler(t *testing.T) {
	t.Parallel()
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	if _, err := writer.Write([]byte(`{"body":"`)); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte(strings.Repeat("x", 64*1024))); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte(`"}`)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if compressed.Len() >= 1024 {
		t.Fatalf("gzip fixture is not small: %d bytes", compressed.Len())
	}

	server := &Server{abuseLimiter: newInMemoryAbuseLimiter()}
	for _, test := range []struct {
		name, method, path string
		guard              fiber.Handler
	}{
		{"guest session", fiber.MethodPost, "/api/public/whiteboard-links/" + uuid.NewString() + "/session", server.guardWhiteboardGuestSessionExchange},
		{"guest snapshot", fiber.MethodPatch, "/api/whiteboard-guest/scene", server.guardWhiteboardGuestSnapshotWrite},
		{"library callback or complete", fiber.MethodPost, "/api/whiteboards/library-import", server.guardWhiteboardLibraryImportMutation},
		{"comment mutation", fiber.MethodPost, "/api/whiteboards/" + uuid.NewString() + "/comment-threads", server.guardWhiteboardCommentMutation},
	} {
		t.Run(test.name, func(t *testing.T) {
			called := false
			observedEncoding := ""
			app := fiber.New()
			app.Add(test.method, test.path, func(c *fiber.Ctx) error {
				observedEncoding = c.Get(fiber.HeaderContentEncoding)
				return c.Next()
			}, test.guard, func(c *fiber.Ctx) error {
				called = true
				return c.SendStatus(fiber.StatusNoContent)
			})
			request := httptest.NewRequest(test.method, test.path, bytes.NewReader(compressed.Bytes()))
			request.Header.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSON)
			request.Header.Set(fiber.HeaderContentEncoding, "gzip")
			response, err := app.Test(request)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(response.Body)
			if err != nil {
				t.Fatal(err)
			}
			_ = response.Body.Close()
			if response.StatusCode != fiber.StatusUnsupportedMediaType || called || !bytes.Contains(body, []byte(`"code":"whiteboard_content_encoding_unsupported"`)) {
				t.Fatalf("encoded request was not rejected before handler: status=%d called=%v encoding=%q body=%s", response.StatusCode, called, observedEncoding, body)
			}
		})
	}
}

func TestWhiteboardGuestSessionGuardRejectsOversizeBeforeHandler(t *testing.T) {
	t.Parallel()
	server := &Server{abuseLimiter: newInMemoryAbuseLimiter()}
	called := false
	app := fiber.New()
	app.Post("/api/public/whiteboard-links/:id/session", server.guardWhiteboardGuestSessionExchange, func(c *fiber.Ctx) error {
		called = true
		var payload map[string]any
		if err := c.BodyParser(&payload); err != nil {
			return err
		}
		return c.SendStatus(fiber.StatusNoContent)
	})
	body := bytes.Repeat([]byte("x"), whiteboardGuestSessionMaxRequestBytes+1)
	request := httptest.NewRequest(fiber.MethodPost, "/api/public/whiteboard-links/"+uuid.NewString()+"/session", bytes.NewReader(body))
	request.Header.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSON)
	response, err := app.Test(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != fiber.StatusRequestEntityTooLarge || called {
		t.Fatalf("oversized public exchange reached parser/handler: status=%d called=%v", response.StatusCode, called)
	}
}

func TestWhiteboardGuestSessionGuardRatesInvalidBodiesBeforeParser(t *testing.T) {
	server := &Server{abuseLimiter: newInMemoryAbuseLimiter()}
	parsed := 0
	app := fiber.New()
	linkID := uuid.NewString()
	app.Post("/api/public/whiteboard-links/:id/session", server.guardWhiteboardGuestSessionExchange, func(c *fiber.Ctx) error {
		parsed++
		var payload map[string]any
		if err := c.BodyParser(&payload); err != nil {
			return c.SendStatus(fiber.StatusBadRequest)
		}
		return c.SendStatus(fiber.StatusNoContent)
	})
	for attempt := 0; attempt < 13; attempt++ {
		request := httptest.NewRequest(fiber.MethodPost, "/api/public/whiteboard-links/"+linkID+"/session", bytes.NewBufferString("{"))
		request.Header.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSON)
		response, err := app.Test(request)
		if err != nil {
			t.Fatal(err)
		}
		if attempt < 12 && response.StatusCode != fiber.StatusBadRequest {
			t.Fatalf("attempt %d status=%d, want invalid JSON", attempt+1, response.StatusCode)
		}
		if attempt == 12 && response.StatusCode != fiber.StatusTooManyRequests {
			t.Fatalf("rate limit ran after parser or was not enforced: status=%d", response.StatusCode)
		}
	}
	if parsed != 12 {
		t.Fatalf("rate-limited request reached BodyParser: parsed=%d", parsed)
	}
}

func TestWhiteboardGuestSnapshotRequestBudgetKeepsValidSceneEnvelope(t *testing.T) {
	if whiteboardGuestSnapshotMaxRequestBytes <= 16*1024*1024 {
		t.Fatalf("snapshot envelope has no overhead budget: %d", whiteboardGuestSnapshotMaxRequestBytes)
	}
	if whiteboardGuestSnapshotMaxRequestBytes >= 17*1024*1024 {
		t.Fatalf("snapshot request budget is unexpectedly broad: %d", whiteboardGuestSnapshotMaxRequestBytes)
	}
}

func TestWhiteboardGuestPatchGuardRatesBeforeParser(t *testing.T) {
	server := &Server{abuseLimiter: newInMemoryAbuseLimiter()}
	parsed := 0
	app := fiber.New()
	linkID := uuid.New()
	app.Patch("/api/whiteboard-guest/scene", server.guardWhiteboardGuestSnapshotWrite, func(c *fiber.Ctx) error {
		parsed++
		var payload map[string]any
		if err := c.BodyParser(&payload); err != nil {
			return c.SendStatus(fiber.StatusBadRequest)
		}
		return c.SendStatus(fiber.StatusNoContent)
	})
	for attempt := 0; attempt < 61; attempt++ {
		request := httptest.NewRequest(fiber.MethodPatch, "/api/whiteboard-guest/scene?link_id="+linkID.String(), bytes.NewBufferString("{"))
		request.Header.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSON)
		request.Header.Set("Cookie", whiteboardGuestCookieName(linkID)+"=bounded-guest-session")
		response, err := app.Test(request)
		if err != nil {
			t.Fatal(err)
		}
		if attempt < 60 && response.StatusCode != fiber.StatusBadRequest {
			t.Fatalf("patch attempt %d status=%d, want invalid JSON", attempt+1, response.StatusCode)
		}
		if attempt == 60 && response.StatusCode != fiber.StatusTooManyRequests {
			t.Fatalf("guest PATCH rate limit ran after parser: status=%d", response.StatusCode)
		}
		if attempt == 60 {
			assertWhiteboardRetryAfter(t, response.Header.Get(fiber.HeaderRetryAfter), response.Body, 60)
		}
		_ = response.Body.Close()
	}
	if parsed != 60 {
		t.Fatalf("rate-limited guest PATCH reached BodyParser: parsed=%d", parsed)
	}
}

func assertWhiteboardRetryAfter(t *testing.T, header string, body io.Reader, maxSeconds int) {
	t.Helper()
	seconds, err := strconv.Atoi(header)
	if err != nil || seconds < 1 || seconds > maxSeconds {
		t.Fatalf("invalid Retry-After: %q", header)
	}
	var response struct {
		Code         string `json:"code"`
		RetryAfterMS int    `json:"retry_after_ms"`
	}
	if err := json.NewDecoder(body).Decode(&response); err != nil ||
		response.Code != "whiteboard_guest_save_rate_limited" || response.RetryAfterMS != 1000*seconds {
		t.Fatalf("inconsistent retry hint: seconds=%d response=%+v err=%v", seconds, response, err)
	}
}

func TestWhiteboardGuestSnapshotLimitsReportActualRemainingCooldown(t *testing.T) {
	for _, persistence := range []bool{false, true} {
		server := &Server{abuseLimiter: newInMemoryAbuseLimiter()}
		app := fiber.New()
		account, board, link := uuid.New(), uuid.New(), uuid.New()
		key := "abuse:whiteboard-guest-snapshot:session:minute:missing"
		if persistence {
			key = "abuse:whiteboard-guest-snapshot:board:minute:" + account.String() + ":" + board.String()
		}
		server.abuseLimiter.buckets[key] = inMemoryAbuseBucket{Count: 30, ExpiresAt: time.Now().Add(8 * time.Second)}
		called := false
		app.Put("/scene", server.guardWhiteboardGuestSnapshotWrite, func(c *fiber.Ctx) error {
			delay, err := server.checkWhiteboardGuestSnapshotPersistenceBudget(c, account, board)
			if err != nil {
				return whiteboardError(c, err)
			}
			if delay > 0 {
				return whiteboardGuestSaveRateLimited(c, delay)
			}
			called = true
			return c.SendStatus(fiber.StatusNoContent)
		})
		request := httptest.NewRequest(fiber.MethodPut, "/scene?link_id="+link.String(), nil)
		response, err := app.Test(request)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != fiber.StatusTooManyRequests || called {
			t.Fatalf("persistence=%v status=%d called=%v", persistence, response.StatusCode, called)
		}
		assertWhiteboardRetryAfter(t, response.Header.Get(fiber.HeaderRetryAfter), response.Body, 8)
		_ = response.Body.Close()
	}
}

func TestWhiteboardPatchBudgetsAndErrorContracts(t *testing.T) {
	patch := func(value string) whiteboardSceneWriteRequest {
		return whiteboardSceneWriteRequest{Patch: json.RawMessage(`{"elements":[{"id":"a","value":"` + value + `"}]}`)}
	}
	// The idempotency hash includes the sanitized app state and Go HTML escapes.
	// Check both the raw REST envelope and the hashed payload budget.
	const hashOverhead = len(`{"client_base_sequence":0,"elements":[{"id":"a","value":""}],"app_state":{}}`)
	boundary := strings.Repeat("x", whiteboardcore.MaxRealtimeMessageBytes-hashOverhead)
	if _, hash, err := parseWhiteboardScenePatch(patch(boundary)); err != nil || len(hash) != 64 {
		t.Fatalf("valid 1 MiB patch rejected: %v", err)
	}
	_, _, hashSizeErr := parseWhiteboardScenePatch(patch(boundary + "x"))
	_, _, rawSizeErr := parseWhiteboardScenePatch(patch(strings.Repeat("x", whiteboardcore.MaxRealtimeMessageBytes)))
	_, _, escapedSizeErr := parseWhiteboardScenePatch(patch(strings.Repeat("<", whiteboardcore.MaxRealtimeMessageBytes/5)))
	_, _, elementsErr := parseWhiteboardScenePatch(whiteboardSceneWriteRequest{
		Patch: json.RawMessage(`{"elements":[` + strings.Repeat(`{},`, whiteboardcore.MaxElementsPerPatch) + `{}]}`),
	})
	if _, _, err := parseWhiteboardScenePatch(patch("small")); err != nil {
		t.Fatalf("valid small patch rejected: %v", err)
	}
	for _, tc := range []struct {
		err                   error
		code                  string
		maxBytes, maxElements int
	}{
		{hashSizeErr, "whiteboard_patch_too_large", whiteboardcore.MaxRealtimeMessageBytes, 0},
		{rawSizeErr, "whiteboard_patch_too_large", whiteboardcore.MaxRealtimeMessageBytes, 0},
		{escapedSizeErr, "whiteboard_patch_too_large", whiteboardcore.MaxRealtimeMessageBytes, 0},
		{elementsErr, "whiteboard_patch_too_large", 0, whiteboardcore.MaxElementsPerPatch},
		{whiteboardMaterializationError(whiteboardcore.ErrSceneTooLarge), "whiteboard_scene_too_large", whiteboardcore.MaxCanonicalSceneBytes, 0},
	} {
		if whiteboardWriteFailureCode(tc.err) != tc.code {
			t.Fatalf("WebSocket failure code for %v: want %s", tc.err, tc.code)
		}
		app := fiber.New()
		app.Patch("/scene", func(c *fiber.Ctx) error {
			return whiteboardError(c, tc.err)
		})
		response, err := app.Test(httptest.NewRequest(fiber.MethodPatch, "/scene", nil))
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			Code        string `json:"code"`
			MaxBytes    int    `json:"max_bytes"`
			MaxElements int    `json:"max_elements"`
		}
		err = json.NewDecoder(response.Body).Decode(&result)
		_ = response.Body.Close()
		if response.StatusCode != fiber.StatusRequestEntityTooLarge || err != nil ||
			result.Code != tc.code || result.MaxBytes != tc.maxBytes || result.MaxElements != tc.maxElements {
			t.Fatalf("unexpected REST response: status=%d result=%+v err=%v", response.StatusCode, result, err)
		}
	}
	if err := whiteboardMaterializationError(whiteboardcore.ErrDuplicateElementID); err != repository.ErrWhiteboardInvalid {
		t.Fatalf("malformed scene was misclassified: %v", err)
	}
}

func TestWhiteboardGuestPatchBudgetTightensWithPayloadSize(t *testing.T) {
	t.Parallel()
	small := whiteboardGuestSceneWriteRateBudget(fiber.MethodPatch, 32*1024)
	medium := whiteboardGuestSceneWriteRateBudget(fiber.MethodPatch, 2*1024*1024)
	large := whiteboardGuestSceneWriteRateBudget(fiber.MethodPatch, 8*1024*1024)
	if small.SessionPerMinute != 60 || medium.SessionPerMinute != 20 || large.SessionPerMinute != 6 {
		t.Fatalf("unexpected size-weighted patch budgets: small=%#v medium=%#v large=%#v", small, medium, large)
	}
	put := whiteboardGuestSceneWriteRateBudget(fiber.MethodPut, 1)
	if put.SessionPerMinute != 6 {
		t.Fatalf("full snapshot budget became permissive: %#v", put)
	}
}
