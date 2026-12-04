package repository

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/naperu/clarin/internal/domain"
)

func TestMCPChatFileStorageFormat(t *testing.T) {
	digest := sha256.Sum256([]byte("col1,col2"))
	for _, ext := range []string{".jpg", ".png", ".pdf"} {
		if mcpChatFileHash(digest[:], ext) != "mcp_file:"+hex.EncodeToString(digest[:]) {
			t.Errorf("existing %s asset key changed", ext)
		}
	}
	if mcpChatFileHash(digest[:], ".csv") == mcpChatFileHash(digest[:], ".txt") {
		t.Fatal("different MIME types could reuse the wrong stored representation")
	}
	for _, ext := range []string{".DOC", ".docx", ".xlsx", ".pptx", ".rar", ".mp4", ".opus"} {
		if mime := domain.ChatAttachmentMIMEForExtension(ext); mime == "" || domain.ChatAttachmentExtension(mime) == "" {
			t.Errorf("no storage type for supported %s attachment", ext)
		}
	}
}
