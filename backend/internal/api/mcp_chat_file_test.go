package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
)

func TestMCPChatFileContent(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	var pngData, jpegData bytes.Buffer
	if err := png.Encode(&pngData, img); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&jpegData, img, nil); err != nil {
		t.Fatal(err)
	}
	prefix := "%PDF-1.4\n1 0 obj\n<< /Type /Catalog >>\nendobj\n"
	pdf := []byte(prefix + fmt.Sprintf("xref\n0 2\n0000000000 65535 f \n0000000009 00000 n \ntrailer\n<< /Size 2 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF", len(prefix)))
	for _, tc := range []struct {
		name, mime string
		data       []byte
		ok         bool
	}{
		{"", "", pngData.Bytes(), true}, {"foo.jpeg", "image/jpeg", jpegData.Bytes(), true}, {"doc.pdf", "application/pdf", pdf, true},
		{"foo.jpg", "image/jpeg", pngData.Bytes(), false}, {"doc.pdf", "", []byte("%PDF-1.4\ntruncated"), false}, {"img.png", "", pngData.Bytes()[:30], false}, {"bad.html", "", pngData.Bytes(), false}, {"", "", []byte("plain"), true},
	} {
		got, err := validateMCPChatFile(domain.MCPChatFile{Name: tc.name, MIME: tc.mime}, tc.data)
		if (err == nil) != tc.ok || (tc.ok && (got.Filename == "" || got.MediaType == "")) {
			t.Errorf("file %q, mime %q accepted=%t", tc.name, tc.mime, err == nil)
		}
	}
}

// Called by TestMCPChatMessagingIntegration in its isolated PostgreSQL account.
func testMCPChatFileDelivery(t *testing.T, s *Server, p repository.MCPChatActor, chat, device uuid.UUID, manual mcpManualDevice) {
	data := officeChatFixture(t, "word/document.xml", "wordprocessingml.document")
	docx := domain.ChatAttachmentMIMEForExtension(".docx")
	// An actual native file can omit both filename and MIME. The download
	// response supplies the display name without changing the retry hash.
	file := domain.MCPChatFile{ID: "file_synthetic", DownloadURL: "https://files.oaiusercontent.com/fixture"}
	key := uuid.New()
	downloads, uploads, sends := 0, 0, 0
	var assetID uuid.UUID
	prepare := func(c context.Context, actor repository.MCPChatActor, f domain.MCPChatFile, caption string) (context.Context, error) {
		account := actor.Account
		if actor != p {
			t.Fatal("file prepared in a different account")
		}
		downloads++
		return s.stageMCPChatFile(c, account, f, caption, service.MCPFileDownload{Data: data, Filename: "Carta.docx", ContentType: "application/octet-stream"}, func(_ context.Context, key string, contents []byte, mime string) (string, error) {
			uploads++
			if !strings.HasPrefix(key, account.String()+"/mcp-attachments/") || mime != docx || !bytes.Equal(contents, data) {
				t.Fatal("invalid stored file")
			}
			return "", nil
		})
	}
	transport := func(c context.Context, d uuid.UUID, to, body string, _ *repository.MCPChatQuote) (*domain.Message, error) {
		f, ok := domain.MCPChatFileFromContext(c)
		op, hasOp := domain.MessageSendContextFrom(c)
		if !ok || !hasOp || d != device || op.ChatID != chat || f.AssetID == uuid.Nil || f.DownloadURL != "" || f.MediaType != "document" || f.DisplayName != "Carta.docx" || f.Name != "" || f.MIME != "" {
			t.Fatal("invalid attachment provider context")
		}
		if err := f.BeforeUpload(c); err != nil {
			return nil, err
		}
		if err := domain.ValidateMessageSendAuthorization(c); err != nil {
			return nil, err
		}
		sends++
		assetID = f.AssetID
		m := &domain.Message{AccountID: p.Account, DeviceID: &d, ChatID: chat, MessageID: op.OperationID.String(), MediaURL: &f.MediaURL, MediaAssetID: &assetID, MessageType: &f.MediaType, Body: &body, IsFromMe: true, Timestamp: time.Now()}
		return m, s.repos.Message.Create(c, m)
	}
	run := func() (*repository.MCPSendResult, error) {
		return s.sendMCPChatFileVia(domain.WithMCPChatFile(context.Background(), file), p, chat, key, "", true, manual, nil, transport, prepare)
	}
	first, err := run()
	if err != nil || first == nil || first.State != "sent" || first.MessageID == nil {
		t.Fatal("media delivery failed", err)
	}
	file.DownloadURL += "?renewed=1"
	retry, err := run()
	if err != nil || retry == nil || retry.OperationID != first.OperationID || downloads != 1 || uploads != 1 || sends != 1 {
		t.Fatal("file retry repeated external work", err)
	}
	file.ID = "file_replacement"
	if _, err = run(); !errors.Is(err, repository.ErrMCPSendConflict) || downloads != 1 || sends != 1 {
		t.Fatal("file swap was accepted")
	}
	var bound bool
	err = s.repos.DB().QueryRow(context.Background(), `SELECT EXISTS(SELECT 1 FROM messages m JOIN media_assets a ON a.account_id=m.account_id AND a.id=m.media_asset_id JOIN storage_objects o ON o.account_id=a.account_id AND o.object_key=a.object_key WHERE m.account_id=$1 AND m.id=$2 AND a.id=$3 AND a.status='active' AND o.source='mcp_file' AND m.media_url='/api/media/file/'||a.object_key)`, p.Account, *first.MessageID, assetID).Scan(&bound)
	if err != nil || !bound {
		t.Fatal("sent file lost its live storage reference", err)
	}
	key = uuid.New()
	providerUploads := 0
	revokeBeforeUpload := func(c context.Context, d uuid.UUID, jid, body string, q *repository.MCPChatQuote) (*domain.Message, error) {
		if _, err := s.repos.DB().Exec(c, `UPDATE mcp_sessions SET scope='mcp:read' WHERE id=$1`, p.Session); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := s.repos.DB().Exec(context.Background(), `UPDATE mcp_sessions SET scope='mcp:read mcp:send' WHERE id=$1`, p.Session); err != nil {
				t.Fatal(err)
			}
		}()
		prepared, _ := domain.MCPChatFileFromContext(c)
		if err := prepared.BeforeUpload(c); err != nil {
			return nil, err
		}
		providerUploads++
		return transport(c, d, jid, body, q)
	}
	_, err = s.sendMCPChatFileVia(domain.WithMCPChatFile(context.Background(), file), p, chat, key, "", true, manual, nil, revokeBeforeUpload, prepare)
	if err == nil || providerUploads != 0 || sends != 1 {
		t.Fatal("revoked grant allowed uploading file bytes")
	}
}
