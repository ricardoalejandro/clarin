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
	"unicode"
	"unicode/utf8"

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
	case "text/xml":
		return "application/xml"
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
	invalid := &repository.MCPSendUnavailable{Reason: "El contenido, el nombre o el tipo del archivo no corresponde a un adjunto permitido por el MCP."}
	if len(data) == 0 || len(data) > domain.MCPFileMaxBytes {
		return normalizedTaskAttachment{}, &repository.MCPSendUnavailable{Reason: "El archivo debe contener datos y pesar como máximo 32 MiB."}
	}
	name := sanitizeSurveyUploadFilename(file.Name)
	ext := strings.ToLower(path.Ext(name))
	expected := domain.ChatAttachmentMIMEForExtension(ext)
	claimed := chatFileMIME(file.MIME)
	detected := chatFileMIME(mimetype.Detect(data).String())
	xmlInput := bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	switch {
	case bytes.HasPrefix(data, []byte("PK\x03\x04")) || bytes.HasPrefix(data, []byte("PK\x05\x06")):
		detected = chatWordPackageMIME(data)
	case bytes.HasPrefix(data, []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")):
		detected = chatLegacyOfficeMIME(data)
	case isChatXMLType(expected) || isChatXMLType(claimed) || bytes.HasPrefix(bytes.TrimSpace(xmlInput), []byte("<")):
		detected = chatXMLMIME(xmlInput)
		// BPMN modelers also export the same XML under a .xml name.
		if detected == "application/bpmn+xml" && expected == "application/xml" {
			detected = expected
		}
	case detected == "text/plain":
		if !utf8.Valid(data) || bytes.IndexFunc(data, func(r rune) bool {
			return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t'
		}) >= 0 {
			return normalizedTaskAttachment{}, invalid
		}
	}
	canonicalExt := domain.ChatAttachmentExtension(detected)
	if canonicalExt == "" || (ext != "" && expected != detected) {
		return normalizedTaskAttachment{}, invalid
	}
	generic := claimed == "" || claimed == "application/octet-stream" || claimed == "binary/octet-stream"
	// Signed downloads sometimes describe an Office package by its container.
	container := (claimed == "application/zip" && detected == domain.ChatAttachmentMIMEForExtension(".docx")) ||
		(claimed == "application/x-ole-storage" && detected == "application/msword") ||
		((claimed == "application/xml" || claimed == "text/plain") && isChatXMLType(detected))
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
	case detected == "image/gif" && !file.AsDocument:
		kind = domain.MessageTypeGIF
	case strings.HasPrefix(detected, "image/") && detected != "image/svg+xml" && !file.AsDocument:
		kind = domain.MessageTypeImage
	}
	if kind == domain.MessageTypeGIF && len(data) > domain.MCPChatVideoMaxBytes {
		return normalizedTaskAttachment{}, &repository.MCPSendUnavailable{Reason: "El GIF supera el máximo de 15 MiB para su reproducción en Chats."}
	}
	if strings.HasPrefix(detected, "image/") && detected != "image/svg+xml" && !validChatImage(detected, data) || detected == "application/pdf" && !mcpPDFHasCrossReference(data) {
		return normalizedTaskAttachment{}, invalid
	}
	return normalizedTaskAttachment{Filename: name, ContentType: detected, MediaType: kind, Extension: canonicalExt}, nil
}

// Read the Office package's main content declaration. Identical ZIP magic,
// names in a nested document and a filename alone cannot identify a DOCX.
func chatWordPackageMIME(data []byte) string {
	ar, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return ""
	}
	var manifest *zip.File
	for _, file := range ar.File {
		if strings.HasSuffix(strings.ToLower(file.Name), "/vbaproject.bin") {
			return ""
		}
		if file.Name == "[Content_Types].xml" {
			if manifest != nil {
				return ""
			}
			manifest = file
		}
	}
	if manifest == nil {
		return ""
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
		if part.Type != "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml" {
			continue
		}
		main, err := ar.Open(strings.TrimPrefix(part.Name, "/"))
		if err != nil {
			return ""
		}
		main.Close()
		return domain.ChatAttachmentMIMEForExtension(".docx")
	}
	return ""
}

func chatLegacyOfficeMIME(data []byte) string {
	doc, err := mscfb.New(bytes.NewReader(data))
	if err != nil {
		return ""
	}
	word := false
	for _, f := range doc.File {
		if strings.EqualFold(f.Name, "VBA") || strings.EqualFold(f.Name, "Macros") {
			return ""
		}
		if len(f.Path) != 0 || f.Size == 0 || f.FileInfo().IsDir() {
			continue
		}
		word = word || f.Name == "WordDocument"
	}
	if word {
		return "application/msword"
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
