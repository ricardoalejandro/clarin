package api

import (
	"bytes"
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
)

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

func (s *Server) prepareMCPChatFile(ctx context.Context, account uuid.UUID, file domain.MCPChatFile, caption string) (context.Context, error) {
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
	return s.stageMCPChatFile(ctx, account, file, caption, data, s.storage.UploadObject)
}

var mcpFilePreparationSlots = make(chan struct{}, 2)

func (s *Server) stageMCPChatFile(ctx context.Context, account uuid.UUID, file domain.MCPChatFile, caption string, download service.MCPFileDownload, upload func(context.Context, string, []byte, string) (string, error)) (context.Context, error) {
	unavailable := &repository.MCPSendUnavailable{Reason: "No se pudo guardar el archivo. Comprueba el espacio disponible de la cuenta y vuelve a intentarlo."}
	data := download.Data
	// Native metadata is part of the stable idempotency hash. Response headers
	// can fill missing display hints but never change the hashed request.
	hints := file
	if hints.Name == "" {
		hints.Name = download.Filename
	}
	if hints.MIME == "" {
		hints.MIME = download.ContentType
	}
	info, err := validateMCPChatFile(hints, data)
	if err != nil {
		return ctx, err
	}
	if strings.HasPrefix(info.ContentType, "audio/") && caption != "" {
		return ctx, &repository.MCPSendUnavailable{Reason: "El audio se envía sin pie de texto, también como documento."}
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
