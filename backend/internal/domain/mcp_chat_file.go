package domain

import (
	"context"
	"crypto/sha256"
	"time"

	"github.com/google/uuid"
)

const (
	MCPFileMaxBytes      = 32 << 20
	MCPChatVideoMaxBytes = 15 << 20
	MCPChatFileTimeout   = 2 * time.Minute
)

// MCPChatFile exists for this tool request only. The signed download URL must
// never appear in a message, persisted operation, error, or audit record.
type MCPChatFile struct {
	ID, DownloadURL, Name, MIME      string
	AsDocument                       bool
	ContentSHA256                    []byte
	AssetID                          uuid.UUID
	MediaURL, MediaType, DisplayName string
	BeforeUpload                     func(context.Context) error
}

type mcpChatFileKey struct{}

func WithMCPChatFile(ctx context.Context, file MCPChatFile) context.Context {
	return context.WithValue(ctx, mcpChatFileKey{}, file)
}

func MCPChatFileFromContext(ctx context.Context) (MCPChatFile, bool) {
	file, ok := ctx.Value(mcpChatFileKey{}).(MCPChatFile)
	return file, ok
}

func (f MCPChatFile) WithContent(data []byte) MCPChatFile {
	hash := sha256.Sum256(data)
	f.ContentSHA256 = hash[:]
	return f
}
