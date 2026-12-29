package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/whatsappcloud"
)

// Preserve the exact bytes the operator reviewed. A file never goes to
// object storage, a local queue, the operation ledger or a user-provided URL.
type cloudAttachment struct {
	name   string
	format metaFormat
	data   []byte
}

const attachmentKey = "cloud_outbound_attachment"
const cloudPDFLimit = 32 << 20

func cloudAttachmentFormat(name string) (metaFormat, bool) {
	if len(name) > 255 || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 150 || strings.ContainsAny(name, "/\\\"") ||
		strings.IndexFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) }) >= 0 {
		return metaFormat{}, false
	}
	ext := strings.ToLower(path.Ext(name))
	if len(ext) >= len(name) || strings.Trim(name[:len(name)-len(ext)], ". ") == "" {
		return metaFormat{}, false
	}
	switch ext {
	case ".jpg", ".jpeg":
		return metaFormat{".jpg", "image", "image/jpeg", 5 << 20}, true
	case ".png":
		return metaFormat{".png", "image", "image/png", 5 << 20}, true
	case ".pdf":
		return metaFormat{".pdf", "document", "application/pdf", cloudPDFLimit}, true
	case ".mp4":
		return metaFormat{".mp4", "video", "video/mp4", 16 << 20}, true
	case ".mp3":
		return metaFormat{".mp3", "audio", "audio/mpeg", 16 << 20}, true
	}
	return metaFormat{}, false
}

var (
	invalidAttachment   = cloudSendProblem{400, "cloud_attachment_invalid", "Revisa el archivo, su nombre y el texto del mensaje."}
	oversizedAttachment = cloudSendProblem{413, "cloud_attachment_too_large", "El límite es de 5 MiB para fotos, 16 MiB para vídeos y audio, y 32 MiB para PDF."}
	busyAttachment      = cloudSendProblem{429, "cloud_media_busy", "Hay otros archivos en proceso. Vuelve a intentarlo en unos segundos."}
)

// Multipart boundaries are random. Normalize only the authorized fields
// plus a digest of the bytes before messageActorMiddleware takes its claim.
// Retrying the same operation can then recover an acknowledgment without
// sending again, even if the browser generated a different boundary.
func parseCloudAttachment(c *fiber.Ctx) error {
	ct, _, err := mime.ParseMediaType(c.Get(fiber.HeaderContentType))
	if err != nil || ct != "multipart/form-data" || len(c.Request().Header.ContentEncoding()) != 0 {
		return invalidAttachment.respond(c)
	}
	if c.Request().Header.ContentLength() > cloudPDFLimit+64*1024 {
		return oversizedAttachment.respond(c)
	}
	select {
	case metaUploadSlots <- struct{}{}:
		defer func() { <-metaUploadSlots }()
	default:
		return busyAttachment.respond(c)
	}
	form, err := c.MultipartForm()
	if err != nil || form == nil || len(form.File) != 1 || len(form.File["file"]) != 1 {
		return invalidAttachment.respond(c)
	}
	for key, v := range form.Value {
		switch key {
		case "chat_id", "client_operation_id", "body", "device_id", "attention_through_message_id":
		default:
			return invalidAttachment.respond(c)
		}
		if len(v) != 1 || !utf8.ValidString(v[0]) || strings.ContainsRune(v[0], 0) {
			return invalidAttachment.respond(c)
		}
	}
	value := func(name string) string {
		if len(form.Value[name]) != 1 {
			return ""
		}
		return strings.TrimSpace(form.Value[name][0])
	}
	metadata := map[string]string{"type": "attachment"}
	for _, key := range []string{"chat_id", "client_operation_id", "device_id"} {
		id, err := uuid.Parse(value(key))
		if err != nil || id == uuid.Nil {
			return invalidAttachment.respond(c)
		}
		metadata[key] = id.String()
	}
	// A browser posts textarea line breaks as CRLF in multipart forms.
	caption, through := strings.ReplaceAll(value("body"), "\r\n", "\n"), value("attention_through_message_id")
	if len(through) > 512 || utf8.RuneCountInString(caption) > 1024 || strings.IndexFunc(caption, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t'
	}) >= 0 {
		return invalidAttachment.respond(c)
	}
	file := form.File["file"][0]
	name := strings.TrimSpace(file.Filename)
	format, ok := cloudAttachmentFormat(name)
	if !ok || file.Size <= 0 || format.kind == "audio" && caption != "" {
		return invalidAttachment.respond(c)
	}
	if file.Size > format.limit {
		return oversizedAttachment.respond(c)
	}
	f, err := file.Open()
	if err != nil {
		return invalidAttachment.respond(c)
	}
	defer f.Close()
	data := make([]byte, int(file.Size))
	if _, err = io.ReadFull(f, data); err != nil {
		return invalidAttachment.respond(c)
	}
	digest := sha256.Sum256(data)
	metadata["body"], metadata["attention_through_message_id"] = caption, through
	metadata["filename"], metadata["sha256"] = name, hex.EncodeToString(digest[:])
	raw, err := json.Marshal(metadata)
	if err != nil {
		return invalidAttachment.respond(c)
	}
	c.Locals(attachmentKey, &cloudAttachment{name, format, data})
	c.Request().SetBodyRaw(raw)
	c.Request().Header.SetContentType("application/json")
	c.Request().Header.SetContentLength(len(raw))
	return c.Next()
}

func (a cloudAttachment) validate(ctx context.Context) error {
	switch a.format.kind {
	case "image":
		return inspectMetaImage(a.format, a.data, nil)
	case "document":
		if bytes.HasPrefix(a.data, []byte("%PDF-")) && bytes.HasSuffix(bytes.TrimSpace(a.data), []byte("%%EOF")) {
			return nil
		}
	case "audio", "video":
		return inspectCloudAV(ctx, a.format, a.data)
	}
	return errMetaMediaType
}

func (s *Server) uploadCloudAttachment(c *fiber.Ctx, a *cloudAttachment, client *whatsappcloud.Client, d *domain.Device, chat *domain.Chat, token, caption string) (*whatsappcloud.OutboundMedia, *cloudSendProblem) {
	if a == nil || chat == nil || d == nil || d.PhoneNumberID == nil {
		return nil, &invalidAttachment
	}
	if e := a.validate(c.Context()); e != nil {
		if errors.Is(e, errStatusVideoProcessorBusy) {
			return nil, &busyAttachment
		}
		return nil, &invalidAttachment
	}
	id, err := client.UploadMedia(c.Context(), token, *d.PhoneNumberID, a.name, a.format.mime, a.data)
	if err != nil || !validMetaObjectID(id) {
		return nil, &cloudSendProblem{422, "cloud_attachment_upload_failed", "Meta no confirmó la carga del archivo. No se envió ningún mensaje."}
	}
	// Uploading to the business account is separate from delivery. Recheck
	// the actor, line, recipient and customer-service window after the upload.
	if p := s.cloudSenderProblem(c); p != nil {
		return nil, p
	}
	fresh, e := s.loadCloudAccessToken(c.Context(), d.AccountID, d.ID)
	if e != nil || fresh != token {
		return nil, &cloudSendProblem{409, "cloud_credential_unavailable", "La conexión cambió. Verifica la línea antes de enviar."}
	}
	media := &whatsappcloud.OutboundMedia{ID: id, Kind: a.format.kind, Caption: caption}
	if a.format.kind == domain.MessageTypeDocument {
		media.Filename = a.name
	}
	return media, nil
}
