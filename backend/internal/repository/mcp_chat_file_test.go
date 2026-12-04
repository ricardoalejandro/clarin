package repository

import (
	"bytes"
	"context"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"testing"
)

func TestMCPIntentFileReplay(t *testing.T) {
	ctx := context.Background()
	chat, quote := uuid.New(), uuid.New()
	file := domain.MCPChatFile{ID: "file_qa", Name: "qa.pdf", MIME: "application/pdf", DownloadURL: "temporary-a"}
	hash := func(f domain.MCPChatFile, id uuid.UUID, caption string) []byte {
		return mcpIntentHash(domain.WithMCPChatFile(ctx, f), id, caption, quote)
	}
	admitted := hash(file.WithContent([]byte("file A")), chat, "caption")
	file.DownloadURL = "temporary-b"
	asDocument := file
	asDocument.AsDocument = true
	if matchesMCPIntent(hash(asDocument, chat, "caption"), admitted) {
		t.Fatal("delivery mode was not part of the operation's identity")
	}
	if !matchesMCPIntent(hash(file, chat, "caption"), admitted) || !matchesMCPIntent(hash(file.WithContent([]byte("file A")), chat, "caption"), admitted) {
		t.Fatal("signed URL renewal altered intent")
	}
	if matchesMCPIntent(hash(file.WithContent([]byte("file B")), chat, "caption"), admitted) || matchesMCPIntent(hash(file, uuid.New(), "caption"), admitted) || matchesMCPIntent(hash(file, chat, "other"), admitted) {
		t.Fatal("admitted file operation was changed")
	}
	file.ID = "file_other"
	if matchesMCPIntent(hash(file, chat, "caption"), admitted) || matchesMCPIntent(sendIntentHash(chat, "caption", quote), admitted) {
		t.Fatal("file omitted or replaced")
	}
	if !bytes.Equal(mcpIntentHash(ctx, chat, "caption", quote), sendIntentHash(chat, "caption", quote)) {
		t.Fatal("legacy text intent changed")
	}
}
