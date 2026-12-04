package api

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"hash/crc32"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"path"
	"strings"

	"github.com/gabriel-vasile/mimetype"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/richardlehane/mscfb"
)

func chatFileMIME(raw string) string {
	base, _, err := mime.ParseMediaType(raw)
	if err != nil {
		return strings.ToLower(strings.TrimSpace(raw))
	}
	switch base {
	case "audio/x-m4a", "audio/m4a":
		return "audio/mp4"
	case "audio/mp3", "audio/x-mpeg":
		return "audio/mpeg"
	case "audio/x-wav", "audio/vnd.wave", "audio/wave":
		return "audio/wav"
	case "video/3gp":
		return "video/3gpp"
	case "application/x-rar", "application/x-rar-compressed":
		return "application/vnd.rar"
	case "application/x-zip", "application/x-zip-compressed":
		return "application/zip"
	case "application/x-pdf":
		return "application/pdf"
	case "application/vnd.ms-word":
		return "application/msword"
	case "image/apng":
		return "image/png"
	}
	return base
}

func validateMCPChatFile(file domain.MCPChatFile, data []byte) (normalizedTaskAttachment, error) {
	invalid := &repository.MCPSendUnavailable{Reason: "El contenido del archivo no es válido o no coincide con un formato admitido en Chats."}
	if len(data) == 0 || len(data) > domain.MCPFileMaxBytes {
		return normalizedTaskAttachment{}, &repository.MCPSendUnavailable{Reason: "El archivo debe contener datos y pesar como máximo 32 MiB."}
	}
	name := sanitizeSurveyUploadFilename(file.Name)
	ext := strings.ToLower(path.Ext(name))
	expected := domain.ChatAttachmentMIMEForExtension(ext)
	claimed := chatFileMIME(file.MIME)
	detected := chatFileMIME(mimetype.Detect(data).String())
	switch {
	case bytes.HasPrefix(data, []byte("PK\x03\x04")) || bytes.HasPrefix(data, []byte("PK\x05\x06")):
		detected = chatArchiveMIME(data, detected)
	case bytes.HasPrefix(data, []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")):
		detected = chatLegacyOfficeMIME(data)
	case detected == "text/plain" || detected == "text/csv":
		if expected == "text/csv" || claimed == "text/csv" {
			detected = "text/csv"
		} else if expected == "text/plain" || claimed == "text/plain" {
			detected = "text/plain"
		}
	case (detected == "audio/ogg" || detected == "application/ogg") && bytes.HasPrefix(data, []byte("OggS")) && bytes.Contains(data[:min(len(data), 512)], []byte("OpusHead")):
		// Opus uses the Ogg container. Preserve the inventoried type of the same
		// bytes across .ogg and .opus sends.
		detected = "audio/ogg"
		if expected == "audio/opus" {
			expected = detected
		}
		if claimed == "audio/opus" || claimed == "application/ogg" {
			claimed = detected
		}
	}
	canonicalExt := domain.ChatAttachmentExtension(detected)
	if canonicalExt == "" || (ext != "" && expected != detected) {
		return normalizedTaskAttachment{}, invalid
	}
	generic := claimed == "" || claimed == "application/octet-stream" || claimed == "binary/octet-stream"
	// Signed downloads sometimes describe an Office package by its container.
	container := (claimed == "application/zip" && strings.HasPrefix(detected, "application/vnd.openxmlformats-officedocument.")) ||
		(claimed == "application/x-ole-storage" && (expected == "application/msword" || expected == "application/vnd.ms-excel" || expected == "application/vnd.ms-powerpoint"))
	if !generic && !container && claimed != detected {
		return normalizedTaskAttachment{}, invalid
	}
	if name == "" {
		name = "adjunto"
	}
	if ext == "" {
		name += canonicalExt
	}
	kind := domain.MessageTypeDocument
	switch {
	case strings.HasPrefix(detected, "video/"):
		if file.AsDocument {
			return normalizedTaskAttachment{}, &repository.MCPSendUnavailable{Reason: "El video se envía como video en Chats."}
		}
		kind = domain.MessageTypeVideo
	case detected == "image/gif" && !file.AsDocument:
		kind = domain.MessageTypeGIF
	case strings.HasPrefix(detected, "image/") && !file.AsDocument:
		kind = domain.MessageTypeImage
	case strings.HasPrefix(detected, "audio/") && !file.AsDocument:
		kind = domain.MessageTypeAudio
	}
	if (kind == domain.MessageTypeVideo || kind == domain.MessageTypeGIF) && len(data) > domain.MCPChatVideoMaxBytes {
		return normalizedTaskAttachment{}, &repository.MCPSendUnavailable{Reason: "El GIF o video supera el máximo de 15 MiB para reproducción en Chats."}
	}
	if strings.HasPrefix(detected, "image/") && !validChatImage(detected, data) || detected == "application/pdf" && !mcpPDFHasCrossReference(data) {
		return normalizedTaskAttachment{}, invalid
	}
	return normalizedTaskAttachment{Filename: name, ContentType: detected, MediaType: kind, Extension: canonicalExt}, nil
}

// Read the Office package's main content declaration. Identical ZIP magic,
// names in a nested document and a filename alone cannot identify a DOCX.
func chatArchiveMIME(data []byte, sniffed string) string {
	ar, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return ""
	}
	var manifest *zip.File
	for _, file := range ar.File {
		if file.Name == "[Content_Types].xml" {
			manifest = file
			break
		}
	}
	if manifest == nil {
		// Preserve explicit detection of unsupported ZIP-based formats such as APK.
		if sniffed != "application/zip" {
			return ""
		}
		return "application/zip"
	}
	const maxManifest = 1 << 20
	if manifest.UncompressedSize64 > maxManifest {
		return ""
	}
	stream, err := manifest.Open()
	if err != nil {
		return ""
	}
	defer stream.Close()
	raw, err := io.ReadAll(io.LimitReader(stream, maxManifest+1))
	if err != nil || len(raw) > maxManifest {
		return ""
	}
	var types struct {
		XMLName xml.Name `xml:"http://schemas.openxmlformats.org/package/2006/content-types Types"`
		Parts   []struct {
			Name string `xml:"PartName,attr"`
			Type string `xml:"ContentType,attr"`
		} `xml:"Override"`
	}
	if xml.Unmarshal(raw, &types) != nil {
		return ""
	}
	for _, part := range types.Parts {
		var ext string
		switch part.Type {
		case "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml":
			ext = ".docx"
		case "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml":
			ext = ".xlsx"
		case "application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml":
			ext = ".pptx"
		default:
			continue
		}
		main, err := ar.Open(strings.TrimPrefix(part.Name, "/"))
		if err != nil {
			return ""
		}
		main.Close()
		return domain.ChatAttachmentMIMEForExtension(ext)
	}
	return "application/zip"
}

func chatLegacyOfficeMIME(data []byte) string {
	doc, err := mscfb.New(bytes.NewReader(data))
	if err != nil {
		return ""
	}
	for _, f := range doc.File {
		if len(f.Path) != 0 || f.Size == 0 || f.FileInfo().IsDir() {
			continue
		}
		switch f.Name {
		case "WordDocument":
			return "application/msword"
		case "Workbook", "Book":
			return "application/vnd.ms-excel"
		case "PowerPoint Document":
			return "application/vnd.ms-powerpoint"
		}
	}
	return ""
}

func validChatImage(kind string, data []byte) bool {
	if kind == "image/webp" {
		return len(data) >= 20 && uint64(binary.LittleEndian.Uint32(data[4:8]))+8 == uint64(len(data))
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 {
		return false
	}
	if kind == "image/gif" {
		return data[len(data)-1] == 0x3b
	}
	if cfg.Width <= 16384 && cfg.Height <= 16384 && int64(cfg.Width)*int64(cfg.Height) <= 16_000_000 {
		_, _, err = image.Decode(bytes.NewReader(data))
		return err == nil
	}
	// Larger originals can be sent as in Chats without allocating their pixel
	// buffers. Check the JPEG terminator or the complete PNG chunk envelope.
	if kind == "image/jpeg" {
		return bytes.HasSuffix(data, []byte{0xff, 0xd9})
	}
	hasData := false
	for rest := data[8:]; len(rest) >= 12; {
		n := uint64(binary.BigEndian.Uint32(rest))
		if n+12 > uint64(len(rest)) {
			return false
		}
		end := 8 + int(n)
		if crc32.ChecksumIEEE(rest[4:end]) != binary.BigEndian.Uint32(rest[end:]) {
			return false
		}
		switch string(rest[4:8]) {
		case "IDAT":
			hasData = hasData || n > 0
		case "IEND":
			return hasData && n == 0 && len(rest) == 12
		}
		rest = rest[end+4:]
	}
	return false
}
