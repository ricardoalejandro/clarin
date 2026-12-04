package mcp

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/naperu/clarin/internal/domain"
)

func nativeChatFile(t *mcp.Tool) {
	if t.Meta == nil {
		t.Meta = &mcp.Meta{}
	}
	if t.Meta.AdditionalFields == nil {
		t.Meta.AdditionalFields = make(map[string]any)
	}
	t.Meta.AdditionalFields["openai/fileParams"] = []string{"file"}
	properties := make(map[string]any)
	for _, name := range []string{"file_id", "download_url", "file_name", "mime_type"} {
		properties[name] = map[string]any{"type": "string"}
	}
	t.InputSchema.Properties["file"] = map[string]any{
		"type":        "object",
		"description": fmt.Sprintf("Un adjunto de ChatGPT. Admite imágenes JPEG, PNG o WebP, GIF, vídeo, audio y documentos PDF, Word (DOC/DOCX), Excel, PowerPoint, TXT, CSV, ZIP o RAR. Hasta %d MiB por archivo, o %d MiB para vídeo y GIF en reproducción.", domain.MCPFileMaxBytes>>20, domain.MCPChatVideoMaxBytes>>20),
		"properties":  properties, "required": []string{"download_url", "file_id"}, "additionalProperties": false,
	}
}

func parseNativeChatFile(value any) (domain.MCPChatFile, bool) {
	var file domain.MCPChatFile
	fields, ok := value.(map[string]any)
	if !ok {
		return file, false
	}
	for key, entry := range fields {
		raw, ok := entry.(string)
		if !ok || !utf8.ValidString(raw) || strings.IndexFunc(raw, unicode.IsControl) >= 0 {
			return file, false
		}
		switch key {
		case "file_id":
			if len(raw) > 256 || raw != strings.TrimSpace(raw) {
				return file, false
			}
			file.ID = raw
		case "download_url":
			if len(raw) > 8192 || !strings.HasPrefix(raw, "https://") {
				return file, false
			}
			file.DownloadURL = raw
		case "file_name":
			if utf8.RuneCountInString(raw) > 180 || strings.ContainsAny(raw, "/\\") {
				return file, false
			}
			file.Name = raw
		case "mime_type":
			if len(raw) > 127 {
				return file, false
			}
			file.MIME = strings.ToLower(strings.TrimSpace(raw))
		default:
			return file, false
		}
	}
	return file, file.ID != "" && file.DownloadURL != ""
}
