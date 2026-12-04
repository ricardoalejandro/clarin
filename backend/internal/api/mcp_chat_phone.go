package api

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

func (s *Server) ResolveMCPSendPhone(ctx context.Context, actor repository.MCPChatActor, phone string, key uuid.UUID) (uuid.UUID, error) {
	if s.services == nil || s.services.Chat == nil || s.pool == nil {
		return uuid.Nil, &repository.MCPSendUnavailable{Reason: "WhatsApp no está disponible."}
	}
	return s.resolveMCPSendPhoneVia(ctx, actor, phone, key, s.services.Chat.IsOnWhatsApp)
}

func (s *Server) resolveMCPSendPhoneVia(ctx context.Context, actor repository.MCPChatActor, phone string, key uuid.UUID, check func(context.Context, uuid.UUID, []string) ([]domain.WhatsAppCheckResult, error)) (uuid.UUID, error) {
	if !domain.ValidWhatsAppE164(phone) || key == uuid.Nil {
		return uuid.Nil, &repository.MCPSendUnavailable{Reason: "Se requiere un único número internacional, con + y código de país."}
	}
	ok, err := s.services.ChatGrantAccessAllowed(ctx, actor.Account)
	if err != nil {
		return uuid.Nil, err
	}
	if !ok {
		return uuid.Nil, &repository.MCPSendUnavailable{Reason: "La cuenta no tiene acceso a mensajería."}
	}
	if previous, err := s.repos.MCPRecordedPhoneTarget(ctx, actor, key, phone); err != nil || previous != uuid.Nil {
		return previous, err
	}
	line, err := s.repos.MCPPhoneLine(ctx, actor)
	if err != nil {
		return uuid.Nil, err
	}
	digits := strings.TrimPrefix(phone, "+")
	jid := digits + "@s.whatsapp.net"
	if err = s.ensureOutboundContactAllowed(ctx, actor.Account, jid); err != nil {
		return uuid.Nil, &repository.MCPSendUnavailable{Reason: "Este destino no admite mensajes salientes."}
	}
	match, err := check(ctx, line.DeviceID, []string{phone})
	if err != nil || len(match) != 1 || !match[0].IsOnWhatsApp || match[0].JID != jid {
		return uuid.Nil, &repository.MCPSendUnavailable{Reason: "WhatsApp no pudo confirmar ese número en la línea seleccionada."}
	}
	return s.repos.MCPOpenVerifiedPhone(ctx, actor, line, jid, digits)
}
