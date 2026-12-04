package domain

import "strings"

// These are the attachment formats offered by the Chats composer. Store the
// validated MIME and its canonical extension independently of the display name.
var chatAttachmentFormats = map[string]string{
	"image/jpeg":         ".jpg",
	"image/png":          ".png",
	"image/webp":         ".webp",
	"image/gif":          ".gif",
	"video/mp4":          ".mp4",
	"video/3gpp":         ".3gp",
	"video/quicktime":    ".mov",
	"audio/mpeg":         ".mp3",
	"audio/ogg":          ".ogg",
	"audio/opus":         ".opus",
	"audio/wav":          ".wav",
	"audio/aac":          ".aac",
	"audio/mp4":          ".m4a",
	"application/pdf":    ".pdf",
	"application/msword": ".doc",
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document": ".docx",
	"application/vnd.ms-excel": ".xls",
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":         ".xlsx",
	"application/vnd.ms-powerpoint":                                             ".ppt",
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": ".pptx",
	"text/plain":          ".txt",
	"text/csv":            ".csv",
	"application/zip":     ".zip",
	"application/vnd.rar": ".rar",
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
