package api

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/storage"
	"github.com/naperu/clarin/internal/whatsapp"
)

func recordingUploadTestRequest(t *testing.T, user, account uuid.UUID, folder string, files int, payload []byte, flags ...string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for i := 0; i < files; i++ {
		file, err := writer.CreateFormFile("file", "original.ogg")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(payload); err != nil {
			t.Fatal(err)
		}
	}
	for _, flag := range flags {
		if err := writer.WriteField("audio_ptt", flag); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.WriteField("folder", folder); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/media/upload", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("X-Chat-Account-ID", account.String())
	req.Header.Set("X-Chat-User-ID", user.String())
	req.Header.Set("X-Chat-Session-Scope", "active")
	return req
}

func recordingUploadTestAuth(user, account uuid.UUID, permissions []string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		c.Locals("claims", &service.JWTClaims{UserID: user, AccountID: account, SessionID: "session", Permissions: permissions})
		c.Locals("auth_session", service.AuthSessionSnapshot{Scope: "active", AccountID: account})
		c.Locals("user_id", user)
		c.Locals("account_id", account)
		return c.Next()
	}
}

func TestVoiceRecordingRejectsBeforeStorage(t *testing.T) {
	user, account := uuid.New(), uuid.New()
	for _, tc := range []struct {
		name, folder  string
		files         int
		flags         []string
		header, value string
		want          int
	}{
		{"missing actor", "uploads", 1, []string{"true"}, "*", "", 409},
		{"no scope", "uploads", 1, []string{"true"}, "X-Chat-Session-Scope", "", 409},
		{"stale", "uploads", 1, []string{"true"}, "X-Chat-Session-Scope", "prior", 409},
		{"foreign account", "uploads", 1, []string{"true"}, "X-Chat-Account-ID", uuid.NewString(), 409},
		{"other user", "uploads", 1, []string{"true"}, "X-Chat-User-ID", uuid.NewString(), 409},
		{"document", "documents", 1, []string{"true"}, "", "", 400},
		{"extra file", "uploads", 2, []string{"true"}, "", "", 400},
		{"duplicate flag", "uploads", 1, []string{"false", "true"}, "", "", 400},
		{"malformed flag", "uploads", 1, []string{"1"}, "", "", 400},
		{"invalid bytes", "uploads", 1, []string{"true"}, "", "", 422},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.want == 422 {
				if _, err := exec.LookPath("ffprobe"); err != nil {
					t.Skip("ffprobe is required")
				}
			}
			// No configured inventory, object client, cache or database. Reaching
			// any of them for a rejected recording makes this test fail.
			s := &Server{storage: &storage.Storage{}}
			app := fiber.New()
			app.Post("/api/media/upload", recordingUploadTestAuth(user, account, []string{domain.PermChats}), s.verifyManualUploadActor, s.handleDirectUpload)
			req := recordingUploadTestRequest(t, user, account, tc.folder, tc.files, []byte("OggS fake OpusHead"), tc.flags...)
			if tc.header == "*" {
				for _, h := range []string{"X-Chat-Session-Scope", "X-Chat-Account-ID", "X-Chat-User-ID"} {
					req.Header.Del(h)
				}
			} else if tc.header != "" {
				req.Header.Set(tc.header, tc.value)
			}
			res, err := app.Test(req, 5000)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != tc.want {
				t.Fatalf("status %d, want %d", res.StatusCode, tc.want)
			}
		})
	}
}

func TestVoiceRecordingUploadContract(t *testing.T) {
	user, account := uuid.New(), uuid.New()
	for _, tc := range []struct {
		name       string
		flags      []string
		permission string
		size       int64
		status     int
		recording  bool
	}{
		{"ordinary", nil, domain.PermContacts, 123, 200, false},
		{"attachment", []string{"false"}, domain.PermChats, whatsapp.MaxVoiceRecordingBytes + 1, 200, false},
		{"recording", []string{"true"}, domain.PermChats, whatsapp.MaxVoiceRecordingBytes, 200, true},
		{"admin", []string{"true"}, domain.PermAll, 123, 200, true},
		{"no permission", []string{"true"}, domain.PermContacts, 123, 403, false},
		{"too large", []string{"true"}, domain.PermChats, whatsapp.MaxVoiceRecordingBytes + 1, 413, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := fiber.New()
			app.Post("/api/media/upload", recordingUploadTestAuth(user, account, []string{tc.permission}), func(c *fiber.Ctx) error {
				isRecording, err := voiceRecordingRequest(c, "uploads", tc.size)
				if err != nil {
					return err
				}
				return writeDirectUploadResponse(c, isRecording, fiber.Map{"filename": "original.ogg", "success": true, "deduped": true})
			})
			res, err := app.Test(recordingUploadTestRequest(t, user, account, "uploads", 1, []byte("test"), tc.flags...))
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != tc.status {
				t.Fatalf("status %d, want %d", res.StatusCode, tc.status)
			}
			if tc.status != 200 {
				return
			}
			var result fiber.Map
			if err := json.NewDecoder(res.Body).Decode(&result); err != nil || result["deduped"] != true || result["success"] != true {
				t.Fatal("lost upload metadata", err)
			}
			if tc.recording {
				if result["audio_ptt"] != true || result["content_type"] != whatsapp.VoiceRecordingMIME || result["filename"] != recordingFilename {
					t.Fatal("wrong voice note response")
				}
			} else if result["audio_ptt"] != nil || result["content_type"] != nil || result["filename"] != "original.ogg" {
				t.Fatal("ordinary upload was changed")
			}
		})
	}
}

// A successful conversion is insufficient if the session cannot be verified
// afterwards. Do not persist any bytes or mark the user's session as expired.
func TestVoiceRecordingRevalidatesAfterConversion(t *testing.T) {
	for _, tool := range []string{"ffprobe", "ffmpeg"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is required", tool)
		}
	}
	input, err := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-nostdin",
		"-f", "lavfi", "-i", "sine=frequency=630:duration=0.2", "-c:a", "libopus", "-f", "webm", "pipe:1").Output()
	if err != nil {
		t.Fatal(err)
	}
	user, account := uuid.New(), uuid.New()
	s := &Server{storage: &storage.Storage{}, services: &service.Services{Auth: &service.AuthService{}}}
	app := fiber.New()
	app.Post("/api/media/upload", recordingUploadTestAuth(user, account, []string{domain.PermChats}), s.verifyManualUploadActor, s.handleDirectUpload)
	res, err := app.Test(recordingUploadTestRequest(t, user, account, "uploads", 1, input, "true"), 10000)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var result fiber.Map
	if err := json.NewDecoder(res.Body).Decode(&result); err != nil || res.StatusCode != 503 || result["code"] != "authorization_unavailable" {
		t.Fatalf("expected temporary session failure after normalization: %d %v", res.StatusCode, err)
	}
}
