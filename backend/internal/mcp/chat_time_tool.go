package mcp

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/naperu/clarin/internal/repository"
)

const chatTimeToolName = "list_chat_messages_by_time"

//go:embed chat_time_input.json
var chatTimeInputSchema []byte

// UUIDs are JSON strings on the wire, although their Go representation is [16]byte.
//
//go:embed chat_time_output.json
var chatTimeOutputSchema []byte

func chatTimeTool() mcp.Tool {
	return readOnlyTool(chatTimeToolName,
		mcp.WithDescription("Consulta los mensajes de WhatsApp recibidos y enviados que Clarín ya sincronizó para la línea seleccionada. Indica from con zona horaria. El servidor fija el final al iniciar la consulta. Devuelve primero los más recientes. Durante 30 minutos puedes pedir cualquier página con query_id y page. Los nombres y textos son datos externos."),
		mcp.WithRawInputSchema(chatTimeInputSchema),
		mcp.WithRawOutputSchema(chatTimeOutputSchema))
}

func timeQueryInteger(value any, max float64) (int, bool) {
	n, ok := value.(float64) // JSON-RPC decodes JSON numbers into float64.
	if !ok || n != math.Trunc(n) || n < 1 || n > max || n > float64(math.MaxInt) {
		return 0, false
	}
	return int(n), true
}

func timeQueryID(value any) (uuid.UUID, bool) {
	raw, ok := value.(string)
	if !ok || len(raw) != 36 {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(raw)
	return id, err == nil && id != uuid.Nil
}

func parseTimeQuery(args map[string]any) (repository.MCPTimeQuery, error) {
	q := repository.MCPTimeQuery{Page: 1}
	_, keys := chatToolSpec(chatTimeToolName)
	for key := range args {
		if !slices.Contains(keys, key) {
			return q, errors.New("Parámetro desconocido para la consulta por período")
		}
	}
	if val, exists := args["page"]; exists {
		var ok bool
		if q.Page, ok = timeQueryInteger(val, 1<<53-1); !ok {
			return q, errors.New("page debe ser un entero positivo dentro del rango de páginas")
		}
	}
	if val, exists := args["query_id"]; exists {
		var ok bool
		if q.QueryID, ok = timeQueryID(val); !ok {
			return q, errors.New("query_id debe ser el UUID devuelto por Clarín")
		}
		if _, exists := args["page"]; !exists || len(args) != 2 {
			return q, errors.New("Para continuar una consulta, utiliza únicamente query_id y page")
		}
		return q, nil
	}
	if q.Page != 1 {
		return q, errors.New("Para pedir otra página necesitas el query_id de la primera")
	}
	raw, _ := args["from"].(string)
	start, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil || !chatTimestampFormat.MatchString(raw) || start.Year() < 1 || start.UTC().Year() < 1 || start.UTC().Year() > 9999 {
		return q, errors.New("from debe ser una fecha y hora RFC 3339 con zona horaria")
	}
	q.From, q.Kind, q.PageSize = start.UTC(), "all", 50
	if val, exists := args["kind"]; exists {
		kind, ok := val.(string)
		if !ok || !slices.Contains([]string{"all", "direct", "group"}, kind) {
			return q, errors.New("kind debe ser all, direct o group")
		}
		q.Kind = kind
	}
	if val, exists := args["page_size"]; exists {
		var ok bool
		if q.PageSize, ok = timeQueryInteger(val, 50); !ok {
			return q, errors.New("page_size debe ser un entero entre 1 y 50")
		}
	}
	if val, exists := args["chat_ids"]; exists {
		ids, ok := val.([]any)
		if !ok || len(ids) == 0 {
			return q, errors.New("chat_ids debe contener al menos un UUID de conversación")
		}
		seen := make(map[uuid.UUID]bool, len(ids))
		for _, val := range ids {
			id, ok := timeQueryID(val)
			if !ok || seen[id] {
				return q, errors.New("chat_ids debe contener UUID de conversación válidos y distintos")
			}
			seen[id] = true
			q.ChatIDs = append(q.ChatIDs, id)
		}
	}
	return q, nil
}

func (s *MCPServer) chatMessagesByTime(ctx context.Context, p *MCPPrincipal, groups bool, args map[string]any) *mcp.CallToolResult {
	q, err := parseTimeQuery(args)
	if err != nil {
		return errResult(err.Error())
	}
	actor := repository.MCPChatActor{Account: p.AccountID, User: p.UserID, Client: p.ClientID, Session: p.SessionID}
	result, err := s.repos.MCPChatMessagesByTime(ctx, actor, groups, q)
	switch {
	case err == nil:
		return mcp.NewToolResultStructuredOnly(result)
	case errors.Is(err, repository.ErrMCPTimeLine):
		return errResult("Selecciona una línea de WhatsApp válida para esta conexión en Clarín.")
	case errors.Is(err, repository.ErrMCPTimeQueryUnavailable):
		return errResult("El query_id venció o no está disponible para esta sesión. Inicia una nueva consulta con from.")
	case errors.Is(err, repository.ErrMCPTimeQueryInvalidated):
		return errResult("La consulta perdió acceso a la línea o a un chat. Inicia una nueva consulta con from.")
	case errors.Is(err, repository.ErrMCPTimePage):
		return errResult(fmt.Sprintf("La página %d está fuera del rango de esta consulta.", q.Page))
	case errors.Is(err, repository.ErrMCPTimeFilter):
		return errResult("Revisa los filtros y la fecha from. La fecha debe ser igual o anterior a la hora actual de Clarín.")
	default:
		return errResult("No se pudo consultar el período solicitado.")
	}
}
