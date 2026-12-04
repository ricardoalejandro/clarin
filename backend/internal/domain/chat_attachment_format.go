package domain

import "strings"

// This catalog governs MCP uploads. The normal Chats composer has its own policy.
var chatAttachmentFormats = map[string]string{
	"image/jpeg":           ".jpg",
	"image/png":            ".png",
	"image/webp":           ".webp",
	"image/gif":            ".gif",
	"image/svg+xml":        ".svg",
	"application/xml":      ".xml",
	"application/bpmn+xml": ".bpmn",
	"application/pdf":      ".pdf",
	"application/msword":   ".doc",
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document": ".docx",
	"text/plain": ".txt",
}

func ChatAttachmentExtension(canonicalMIME string) string {
	return chatAttachmentFormats[canonicalMIME]
}

func ChatAttachmentMIMEForExtension(extension string) string {
	extension = strings.ToLower(extension)
	if extension == ".jpeg" {
		return "image/jpeg"
	}
	for mime, canonical := range chatAttachmentFormats {
		if canonical == extension {
			return mime
		}
	}
	return ""
}
