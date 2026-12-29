package mcp

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/naperu/clarin/internal/repository"
)

var googleContactKey = regexp.MustCompile(`^[a-zA-Z0-9._:/-]{1,128}$`)

func contactGoogleTools() []mcp.Tool {
	contact := mcp.WithString("contact_id", mcp.Required(), mcp.Description("UUID del contacto de Clarín."))
	tools := []mcp.Tool{
		readOnlyTool("get_contact_google_sync", mcp.WithDescription("Consulta el último estado local de la sincronización individual con Google Contacts. No consulta Google ni modifica la ficha."), contact),
		mcp.NewTool("sync_contact_google", mcp.WithDescription("Activa la sincronización del contacto con Google Contacts de la cuenta y envía sus datos de perfil. Si ya está sincronizado, usa refresh solo para actualizar el vínculo existente. Si el estado es uncertain, comprueba el contacto en Google antes de continuar. No borra contactos."),
			mcp.WithReadOnlyHintAnnotation(false), mcp.WithIdempotentHintAnnotation(true),
			mcp.WithDestructiveHintAnnotation(true), mcp.WithOpenWorldHintAnnotation(true), contact,
			mcp.WithString("idempotency_key", mcp.Required(), mcp.Pattern(googleContactKey.String()), mcp.Description("Clave única de la solicitud. Consérvala en todos los reintentos.")),
			mcp.WithBoolean("dry_run", mcp.Description("Previsualiza la acción sin modificar la ficha ni contactar con Google.")),
			mcp.WithBoolean("refresh", mcp.Description("Actualiza en Google una ficha ya vinculada usando el perfil actual de Clarín."))),
	}
	for i := range tools {
		tools[i].InputSchema.AdditionalProperties = false
	}
	return tools
}

func parseContactGoogle(tool string, args map[string]any) (repository.MCPGoogleRequest, error) {
	invalid := errors.New("parámetros de Google Contacts no válidos")
	req := repository.MCPGoogleRequest{Tool: tool}
	raw, _ := args["contact_id"].(string)
	contact, err := uuid.Parse(raw)
	if err != nil || contact == uuid.Nil || len(raw) != 36 {
		return req, invalid
	}
	req.Contact = contact
	if tool == "get_contact_google_sync" && len(args) == 1 {
		return req, nil
	}
	if tool != "sync_contact_google" {
		return req, invalid
	}
	key, _ := args["idempotency_key"].(string)
	if !googleContactKey.MatchString(key) {
		return req, invalid
	}
	for name, value := range args {
		switch name {
		case "contact_id", "idempotency_key":
		case "dry_run", "refresh":
			flag, ok := value.(bool)
			if !ok {
				return req, invalid
			}
			if name == "dry_run" {
				req.DryRun = flag
			} else {
				req.Refresh = flag
			}
		default:
			return req, invalid
		}
	}
	req.KeyHash = hashKey(key)
	req.RequestHash = hashKey(contact.String() + "|" + strconv.FormatBool(req.Refresh))
	return req, nil
}

func (s *MCPServer) contactGoogle(ctx context.Context, p *MCPPrincipal, tool string, args map[string]any) (*mcp.CallToolResult, error) {
	if p == nil || !p.canUseChatTool(tool) {
		return errResult("Esta conexión no permite la operación de Google Contacts."), nil
	}
	req, err := parseContactGoogle(tool, args)
	if err != nil {
		return errResult(err.Error()), nil
	}
	req.MCPChatActor = repository.MCPChatActor{Account: p.AccountID, User: p.UserID, Client: p.ClientID, Session: p.SessionID}
	req.Configured = s.SyncGoogleContact != nil
	reserve, done := context.WithTimeout(ctx, 15*time.Second)
	result, dispatch, err := s.repos.MCP.StartGoogleContact(reserve, req)
	done()
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return errResult("Contacto no encontrado."), nil
	case errors.Is(err, repository.ErrMCPContactAccess), errors.Is(err, repository.ErrMCPGoogleKey), errors.Is(err, repository.ErrMCPGoogleUnavailable), errors.Is(err, repository.ErrMCPGoogleLimit), errors.Is(err, repository.ErrMCPGoogleReview):
		return errResult(err.Error()), nil
	case err != nil:
		return errResult("No se pudo comprobar la sincronización con Google."), nil
	}
	if dispatch {
		work, cancel := context.WithTimeout(ctx, 45*time.Second)
		providerErr := s.SyncGoogleContact(work, p.AccountID, req.Contact)
		cancel()
		// Settle the durable claim even when the transport stopped waiting.
		finish, release := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer release()
		if e := s.repos.MCP.FinishGoogleContact(finish, req, result, providerErr == nil); e != nil {
			result.Status = "uncertain"
		}
	}
	out := jsonResult(result)
	out.StructuredContent = result
	return out, nil
}
