package whatsappcloud

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

var ErrInvalidMedia = errors.New("invalid outbound WhatsApp attachment")

// OutboundMedia refers to a file already uploaded for this phone number.
// Kind selects the message member. There is no URL or voice-note fallback.
type OutboundMedia struct {
	ID       string `json:"id"`
	Kind     string `json:"-"`
	Caption  string `json:"caption,omitempty"`
	Filename string `json:"filename,omitempty"`
}

func validMediaNumber(id string) bool {
	return decimalID.MatchString(id) && strings.Trim(id, "0") != ""
}

func validMediaOrigin(token, phone string) bool {
	return validMediaNumber(phone) && token != "" && len(token) <= 8192 &&
		strings.IndexFunc(token, func(r rune) bool { return r <= ' ' || r > '~' }) < 0
}

func validFilename(name, mimeType string) bool {
	if name == "" || len(name) > 255 || !utf8.ValidString(name) || name != strings.TrimSpace(name) ||
		strings.ContainsAny(name, "/\\") || strings.IndexFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) }) >= 0 {
		return false
	}
	ext := path.Ext(name)
	if strings.Trim(name[:len(name)-len(ext)], ". ") == "" {
		return false
	}
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg":
		return mimeType == "image/jpeg"
	case ".png":
		return mimeType == "image/png"
	case ".pdf":
		return mimeType == "application/pdf"
	case ".mp4":
		return mimeType == "video/mp4"
	case ".mp3":
		return mimeType == "audio/mpeg"
	}
	return false
}

func (m OutboundMedia) valid() bool {
	if !validMediaNumber(m.ID) || !utf8.ValidString(m.Caption) || utf8.RuneCountInString(m.Caption) > 1024 ||
		strings.IndexFunc(m.Caption, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' }) >= 0 {
		return false
	}
	switch m.Kind {
	case "image", "video":
		return m.Filename == ""
	case "audio":
		return m.Filename == "" && m.Caption == ""
	case "document":
		return m.Filename == "" || validFilename(m.Filename, "application/pdf")
	}
	return false
}

// Keep typed provider codes for classification, never raw diagnostics that
// could contain credentials, filenames or content.
func safeMediaError(err error) error {
	var e *GraphError
	if errors.As(err, &e) && e != nil {
		return &GraphError{HTTPStatus: e.HTTPStatus, Code: e.Code, Subcode: e.Subcode, IsTransient: e.IsTransient}
	}
	return ErrMediaUnavailable
}

func failedGraphReceipt(problem json.RawMessage, success *bool) bool {
	return (len(problem) > 0 && string(problem) != "null") || (success != nil && !*success)
}

func (c *Client) safeMediaID(id, token string) bool {
	return len(id) > 0 && len(id) <= 1024 && !strings.ContainsAny(id, "?#:") && !strings.Contains(id, token) &&
		(c.appSecret == "" || !strings.Contains(id, c.appSecret)) &&
		(len(id) < 64 || c.appSecret == "" || !strings.Contains(id, c.graphProof(token))) &&
		strings.IndexFunc(id, func(r rune) bool { return r <= ' ' || r > '~' }) < 0
}

// Only multipart framing is buffered. The final reader borrows the original
// byte slice for the duration of the upload and includes an exact length.
func mediaUploadBody(filename, mimeType string, data []byte) (graphBody, error) {
	var frame bytes.Buffer
	writer := multipart.NewWriter(&frame)
	if err := writer.WriteField("messaging_product", "whatsapp"); err != nil {
		return graphBody{}, err
	}
	if err := writer.WriteField("type", mimeType); err != nil {
		return graphBody{}, err
	}
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", multipart.FileContentDisposition("file", filename))
	header.Set("Content-Type", mimeType)
	if _, err := writer.CreatePart(header); err != nil {
		return graphBody{}, err
	}
	start := frame.Len()
	if err := writer.Close(); err != nil {
		return graphBody{}, err
	}
	prefix, suffix := frame.Bytes()[:start], frame.Bytes()[start:]
	return graphBody{
		reader:      io.MultiReader(bytes.NewReader(prefix), bytes.NewReader(data), bytes.NewReader(suffix)),
		length:      int64(frame.Len()) + int64(len(data)),
		contentType: writer.FormDataContentType(),
	}, nil
}

// UploadMedia uploads once. A missing or ambiguous ID cannot authorize a
// subsequent message. The caller separately verifies file signatures/codecs.
func (c *Client) UploadMedia(ctx context.Context, accessToken, phoneNumberID, filename, mimeType string, data []byte) (string, error) {
	if !validMediaOrigin(accessToken, phoneNumberID) || len(data) == 0 || !validFilename(filename, mimeType) {
		return "", ErrInvalidMedia
	}
	var limit int64
	switch mimeType {
	case "image/jpeg", "image/png":
		limit = 5 << 20
	case "application/pdf":
		limit = maxCloudMedia
	case "video/mp4", "audio/mpeg":
		limit = 16 << 20
	default:
		return "", ErrInvalidMedia
	}
	if int64(len(data)) > limit {
		return "", ErrMediaTooLarge
	}
	body, err := mediaUploadBody(filename, mimeType, data)
	if err != nil {
		return "", ErrInvalidMedia
	}
	var response struct {
		ID      string          `json:"id"`
		Error   json.RawMessage `json:"error"`
		Success *bool           `json:"success"`
	}
	if err = c.doGraph(ctx, http.MethodPost, c.objectURL(phoneNumberID, "media"), accessToken, body, &response); err != nil {
		return "", safeMediaError(err)
	}
	if !validMediaNumber(response.ID) || !c.safeMediaID(response.ID, accessToken) || failedGraphReceipt(response.Error, response.Success) {
		return "", ErrMediaUnavailable
	}
	return response.ID, nil
}
