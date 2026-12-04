package api

import (
	"bytes"
	"context"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
)

func validateMCPChatFile(file domain.MCPChatFile, data []byte) (normalizedTaskAttachment, error) {
	invalid := &repository.MCPSendUnavailable{Reason: "El archivo debe ser una imagen JPEG o PNG válida, o un documento PDF, de hasta 10 MiB."}
	if len(data) == 0 || len(data) > domain.MCPFileMaxBytes {
		return normalizedTaskAttachment{}, invalid
	}
	mime := http.DetectContentType(data)
	if file.MIME != "" && file.MIME != "application/octet-stream" && file.MIME != mime {
		return normalizedTaskAttachment{}, invalid
	}
	switch mime {
	case "image/png", "image/jpeg":
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 16384 || cfg.Height > 16384 || int64(cfg.Width)*int64(cfg.Height) > 16_000_000 {
			return normalizedTaskAttachment{}, invalid
		}
		if _, _, err = image.Decode(bytes.NewReader(data)); err != nil {
			return normalizedTaskAttachment{}, invalid
		}
	case "application/pdf":
		if !mcpPDFHasCrossReference(data) {
			return normalizedTaskAttachment{}, invalid
		}
	default:
		return normalizedTaskAttachment{}, invalid
	}
	name := sanitizeSurveyUploadFilename(file.Name)
	if name == "" {
		name = "adjunto"
	}
	extension := extensionForTaskAttachment(mime)
	ext := strings.ToLower(path.Ext(name))
	if ext == "" {
		name += extension
	} else if ext != extension && !(extension == ".jpg" && ext == ".jpeg") {
		return normalizedTaskAttachment{}, invalid
	}
	if _, err := validateSurveyUploadContent(&domain.SurveyQuestion{}, name, mime, data); err != nil {
		return normalizedTaskAttachment{}, invalid
	}
	return normalizeTaskAttachment(name, mime, data)
}

var mcpPDFHeader = regexp.MustCompile(`^%PDF-(1\.[0-7]|2\.0)[\r\n]`)
var mcpPDFStreamHeader = regexp.MustCompile(`^[0-9]+[[:space:]]+[0-9]+[[:space:]]+obj[[:space:]]*<<`)
var mcpPDFXRefType = regexp.MustCompile(`/Type[[:space:]]*/XRef\b`)

// Validate both traditional xref tables and PDF 1.5+ xref streams at the
// offset the document actually declares. No document content is executed.
func mcpPDFHasCrossReference(data []byte) bool {
	if !mcpPDFHeader.Match(data) {
		return false
	}
	marker := bytes.LastIndex(data, []byte("startxref"))
	if marker < 0 || len(data)-marker > 1024 {
		return false
	}
	tail := bytes.Fields(data[marker:])
	if len(tail) != 3 || !bytes.Equal(tail[2], []byte("%%EOF")) {
		return false
	}
	offset, err := strconv.ParseUint(string(tail[1]), 10, 32)
	if err != nil || offset >= uint64(marker) {
		return false
	}
	xref := bytes.TrimLeft(data[offset:marker], "\r\n\t ")
	if bytes.HasPrefix(xref, []byte("xref")) && len(xref) > 4 && strings.ContainsRune(" \r\n\t", rune(xref[4])) {
		return true
	}
	header := xref[:min(len(xref), 4096)]
	return mcpPDFStreamHeader.Match(header) && mcpPDFXRefType.Match(header)
}

func (s *Server) prepareMCPChatFile(ctx context.Context, account uuid.UUID, file domain.MCPChatFile) (context.Context, error) {
	if s.storage == nil || s.cfg == nil {
		return ctx, &repository.MCPSendUnavailable{Reason: "El almacenamiento de archivos no está disponible."}
	}
	select {
	case mcpFilePreparationSlots <- struct{}{}:
		defer func() { <-mcpFilePreparationSlots }()
	default:
		return ctx, &repository.MCPSendUnavailable{Reason: "Se están preparando otros archivos. Vuelve a intentarlo con la misma clave de envío."}
	}
	data, err := service.DownloadMCPChatFile(ctx, file.DownloadURL, s.cfg.MCPFileOrigins)
	if err != nil {
		return ctx, &repository.MCPSendUnavailable{Reason: err.Error()}
	}
	return s.stageMCPChatFile(ctx, account, file, data, s.storage.UploadObject)
}

var mcpFilePreparationSlots = make(chan struct{}, 2)

func (s *Server) stageMCPChatFile(ctx context.Context, account uuid.UUID, file domain.MCPChatFile, data []byte, upload func(context.Context, string, []byte, string) (string, error)) (context.Context, error) {
	unavailable := &repository.MCPSendUnavailable{Reason: "No se pudo guardar el archivo. Comprueba el espacio disponible de la cuenta y vuelve a intentarlo."}
	info, err := validateMCPChatFile(file, data)
	if err != nil {
		return ctx, err
	}
	file = file.WithContent(data)
	id, key, reused, err := s.repos.MediaAsset.ReserveMCPChatFile(ctx, account, file.ContentSHA256, int64(len(data)), info.Filename, info.ContentType)
	if err != nil {
		return ctx, unavailable
	}
	if !reused {
		_, uploadErr := upload(ctx, key, data, info.ContentType)
		finish, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err = s.repos.MediaAsset.CompleteMCPChatFile(finish, account, id, key, uploadErr == nil)
		cancel()
		if uploadErr != nil || err != nil {
			return ctx, unavailable
		}
	}
	file.DownloadURL = ""
	file.AssetID = id
	file.MediaURL = mediaProxyURLFromObjectKey(key)
	file.MediaType = info.MediaType
	file.DisplayName = info.Filename
	return domain.WithMCPChatFile(ctx, file), nil
}
