package api

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

func attachmentRequest(t *testing.T, fields map[string]string, name string, data []byte, extra func(*multipart.Writer) error) *http.Request {
	t.Helper()
	var input bytes.Buffer
	writer := multipart.NewWriter(&input)
	for k, v := range fields {
		if err := writer.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	file, err := writer.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = file.Write(data); err != nil {
		t.Fatal(err)
	}
	if extra != nil {
		if err = extra(writer); err != nil {
			t.Fatal(err)
		}
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/attachment", &input)
	r.Header.Set("Content-Type", writer.FormDataContentType())
	return r
}

func TestCloudAttachmentRequestIdentity(t *testing.T) {
	app := fiber.New(fiber.Config{BodyLimit: cloudPDFLimit + 64*1024})
	app.Post("/attachment", parseCloudAttachment, func(c *fiber.Ctx) error {
		file := c.Locals(attachmentKey).(*cloudAttachment)
		if file.validate(c.Context()) != nil {
			return invalidAttachment.respond(c)
		}
		return c.Send(c.Body())
	})
	id := uuid.NewString()
	fields := map[string]string{"device_id": uuid.NewString(), "client_operation_id": id, "chat_id": uuid.NewString(), "body": "  Para revisar  "}
	pdf := []byte("%PDF-1.7\n% sintético\n%%EOF\n")
	call := func(name string, data []byte, status int, extra func(*multipart.Writer) error) string {
		t.Helper()
		response, err := app.Test(attachmentRequest(t, fields, name, data, extra), -1)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		raw, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode != status {
			t.Fatalf("%s: got %d, expected %d: %.200s", name, response.StatusCode, status, raw)
		}
		return string(raw)
	}
	first := call("Prueba.pdf", pdf, 200, nil)
	var clean map[string]string
	if err := json.Unmarshal([]byte(first), &clean); err != nil || clean["client_operation_id"] != id || len(clean["sha256"]) != 64 || clean["type"] != "attachment" || clean["body"] != "Para revisar" || strings.Contains(first, "sintético") {
		t.Fatalf("unexpected normalized form %s", first)
	}
	if call("Prueba.pdf", pdf, 200, nil) != first || call("Prueba.pdf", []byte("%PDF-1.6\n%%EOF"), 200, nil) == first || call("Otra.pdf", pdf, 200, nil) == first {
		t.Fatal("inconsistent request digest")
	}
	fields["body"] = "Otro"
	if call("Prueba.pdf", pdf, 200, nil) == first {
		t.Fatal("caption not bound to operation")
	}
	for _, name := range []string{"archive.exe", "...pdf", ".pdf", "archivo.\u202epdf", "archivo\u2068.pdf", "a\\b.pdf", strings.Repeat("中", 100) + ".pdf"} {
		call(name, pdf, 400, nil)
	}
	call("vacío.pdf", nil, 400, nil)
	call("incompleto.pdf", []byte("%PDF-1.7\n"), 400, nil)
	call("audio.mp3", pdf, 400, nil)
	call("imagen.png", pdf, 400, nil)
	call("foto.JPEG", metaImageFixture(t, ".jpg"), 200, nil)
	call("foto.png", metaImageFixture(t, ".png"), 200, nil)
	call("foto.jpg", metaImageFixture(t, ".png"), 400, nil)
	call("foto.jpg", make([]byte, 5<<20+1), 413, nil)
	call("prueba.pdf", pdf, 400, func(w *multipart.Writer) error { return w.WriteField("body", "otro") })
	call("prueba.pdf", pdf, 400, func(w *multipart.Writer) error { _, err := w.CreateFormFile("file", "otra.pdf"); return err })
	for _, k := range []string{"to", "access_token", "url", "type", "template_id", "opt_in_confirmed"} {
		fields[k] = "x"
		call("prueba.pdf", pdf, 400, nil)
		delete(fields, k)
	}
	for _, caption := range []string{"Hola\x00", "Hola\x07", strings.Repeat("é", 1025)} {
		fields["body"] = caption
		call("prueba.pdf", pdf, 400, nil)
	}
	fields["body"] = strings.Repeat("á", 1022) + "\r\nb"
	canonical := call("prueba.pdf", pdf, 200, nil)
	fields["body"] = strings.ReplaceAll(fields["body"], "\r\n", "\n")
	if call("prueba.pdf", pdf, 200, nil) != canonical {
		t.Fatal("browser line endings changed the operation identity")
	}
	delete(fields, "body")
	call("prueba.pdf", pdf, 200, nil)
	for _, key := range []string{"device_id", "client_operation_id", "chat_id"} {
		original := fields[key]
		for _, value := range []string{"", uuid.Nil.String(), "1"} {
			fields[key] = value
			call("prueba.pdf", pdf, 400, nil)
		}
		fields[key] = original
	}
}

func TestCloudAttachmentTracks(t *testing.T) {
	for _, program := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(program); err != nil {
			t.Skip("ffmpeg and ffprobe required")
		}
	}
	for _, tc := range []struct {
		name  string
		codec string
		audio string
		want  bool
	}{
		{"sonido.mp3", "", "libmp3lame", true},
		{"reel.mp4", "libx264", "aac", true},
		{"video.mp4", "libx264", "", true},
		{"no-h264.mp4", "mpeg4", "aac", false},
		{"audio-solo.mp4", "", "aac", false},
		{"no-aac.mp4", "libx264", "libmp3lame", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			filename := filepath.Join(t.TempDir(), tc.name)
			args := []string{"-v", "error"}
			if tc.codec != "" {
				args = append(args, "-f", "lavfi", "-i", "color=c=black:s=96x96:d=0.5")
			}
			if tc.audio != "" {
				args = append(args, "-f", "lavfi", "-i", "anullsrc=r=44100:cl=mono", "-c:a", tc.audio)
			}
			if tc.codec != "" {
				args = append(args, "-c:v", tc.codec)
			}
			args = append(args, "-t", "0.5", "-threads", "1", filename)
			if output, err := exec.CommandContext(t.Context(), "ffmpeg", args...).CombinedOutput(); err != nil {
				t.Fatalf("fixture %v %s", err, output)
			}
			data, err := os.ReadFile(filename)
			if err != nil {
				t.Fatal(err)
			}
			format, _ := cloudAttachmentFormat(tc.name)
			err = inspectCloudAV(t.Context(), format, data)
			if (err == nil) != tc.want {
				t.Fatalf("unexpected validation result %v", err)
			}
			if inspectCloudAV(t.Context(), format, data[:32]) == nil {
				t.Fatal("accepted truncated media")
			}
		})
	}
}
