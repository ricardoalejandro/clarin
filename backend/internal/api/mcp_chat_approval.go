package api

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/whatsapp"
)

func (s *Server) DotReadCommitted(account, chat uuid.UUID) {
	s.invalidateChatCaches(account, &chat)
}

type mcpManualDevice func(context.Context, uuid.UUID, uuid.UUID) (*domain.Device, error)
type mcpSendText func(context.Context, uuid.UUID, string, string, *repository.MCPChatQuote) (*domain.Message, error)
type mcpPrepareGroup func(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string, []domain.MessageMention, bool) (context.Context, error)

func (s *Server) SendMCPChat(ctx context.Context, p repository.MCPChatActor, chat, key uuid.UUID, body string, groups bool, replies ...uuid.UUID) (*repository.MCPSendResult, error) {
	if s.pool == nil || s.services == nil || s.services.Chat == nil {
		return nil, &repository.MCPSendUnavailable{Reason: "El servicio de WhatsApp no está disponible."}
	}
	return s.sendMCPChatVia(ctx, p, chat, key, body, groups, s.requireManualDeviceForAccount, s.pool.PrepareGroupSend, func(c context.Context, d uuid.UUID, to, body string, q *repository.MCPChatQuote) (*domain.Message, error) {
		if file, ok := domain.MCPChatFileFromContext(c); ok {
			if file.AssetID == uuid.Nil {
				return nil, &repository.MCPSendUnavailable{Reason: "El archivo no está disponible para enviar."}
			}
			if q != nil {
				return s.services.Chat.SendMediaReplyMessageWithFilename(c, d, to, body, file.MediaURL, file.MediaType, file.DisplayName, q.ProviderID, q.TransportBody(), q.SenderJID, q.FromMe)
			}
			return s.services.Chat.SendMediaMessageWithFilename(c, d, to, body, file.MediaURL, file.MediaType, file.DisplayName)
		}
		if q != nil {
			return s.services.Chat.SendReplyMessage(c, d, to, body, q.ProviderID, q.TransportBody(), q.SenderJID, q.FromMe)
		}
		return s.services.Chat.SendMessage(c, d, to, body)
	}, replies...)
}

func (s *Server) sendMCPChatVia(ctx context.Context, p repository.MCPChatActor, chat, key uuid.UUID, body string, groups bool, device mcpManualDevice, prepareGroup mcpPrepareGroup, send mcpSendText, replies ...uuid.UUID) (*repository.MCPSendResult, error) {
	return s.sendMCPChatFileVia(ctx, p, chat, key, body, groups, device, prepareGroup, send, s.prepareMCPChatFile, replies...)
}

func (s *Server) sendMCPChatFileVia(ctx context.Context, p repository.MCPChatActor, chat, key uuid.UUID, body string, groups bool, device mcpManualDevice, prepareGroup mcpPrepareGroup, send mcpSendText, prepareFile func(context.Context, repository.MCPChatActor, domain.MCPChatFile, string) (context.Context, error), replies ...uuid.UUID) (*repository.MCPSendResult, error) {
	file, hasFile := domain.MCPChatFileFromContext(ctx)
	if chat == uuid.Nil || key == uuid.Nil || (strings.TrimSpace(body) == "" && (!hasFile || body != "")) || !utf8.ValidString(body) || strings.ContainsRune(body, '\x00') || utf8.RuneCountInString(body) > 4096 || (hasFile && utf8.RuneCountInString(body) > 1024) || len(replies) > 1 || (len(replies) == 1 && replies[0] == uuid.Nil) {
		return nil, &repository.MCPSendUnavailable{Reason: "El chat, el texto o la clave del envío no son válidos."}
	}
	timeout := 40 * time.Second
	if hasFile {
		timeout = domain.MCPChatFileTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	checkAccess := func(c context.Context, groupDestination bool) error {
		ok, err := s.services.ChatGrantAccessAllowed(c, p.Account)
		if err != nil {
			return err
		}
		if !ok {
			return &repository.MCPSendUnavailable{Reason: "El acceso a la mensajería de esta cuenta está deshabilitado."}
		}
		if groupDestination && s.pool != nil && !s.pool.GroupsEnabledForAccount(p.Account) {
			return &repository.MCPSendUnavailable{Reason: "El envío a grupos fue deshabilitado."}
		}
		return nil
	}
	if err := checkAccess(ctx, false); err != nil {
		return nil, err
	}
	prior, err := s.repos.MCPFindSend(ctx, p, chat, key, body, replies...)
	if prior != nil || err != nil {
		return prior, err
	}
	target, err := s.repos.MCPResolveSendTarget(ctx, p, chat, groups)
	if err != nil {
		return nil, err
	}
	if _, err = device(ctx, p.Account, target.DeviceID); err != nil {
		return nil, &repository.MCPSendUnavailable{Reason: "La línea seleccionada no está disponible para enviar."}
	}
	if err = s.ensureOutboundContactAllowed(ctx, p.Account, target.JID); err != nil {
		return nil, &repository.MCPSendUnavailable{Reason: "Este destino no admite mensajes salientes."}
	}
	isGroup := domain.IsGroupJID(target.JID)
	if isGroup {
		if !groups || prepareGroup == nil {
			return nil, &repository.MCPSendUnavailable{Reason: "El envío a grupos no está disponible."}
		}
		ctx, err = prepareGroup(ctx, p.Account, target.DeviceID, chat, target.JID, nil, true)
		if err != nil {
			return nil, &repository.MCPSendUnavailable{Reason: "La línea seleccionada no tiene acceso de envío verificado en este grupo."}
		}
	}
	var quote *repository.MCPChatQuote
	if len(replies) > 0 {
		quote, err = s.repos.MCPSendQuote(ctx, p.Account, chat, replies[0])
		if err != nil {
			return nil, err
		}
		if isGroup && !validMCPQuotedGroupSender(quote.SenderJID) {
			return nil, &repository.MCPSendUnavailable{Reason: "No se pudo verificar el autor del mensaje citado."}
		}
	}

	if hasFile {
		ctx, err = prepareFile(ctx, p, file, body)
		if err != nil {
			return nil, err
		}
		// Uploading media contacts the provider before the final message hook.
		// Recheck group access, grant and sender after staging the user's file.
		prepared, ok := domain.MCPChatFileFromContext(ctx)
		if !ok || prepared.AssetID == uuid.Nil {
			return nil, &repository.MCPSendUnavailable{Reason: "El archivo no está disponible."}
		}
		prepared.BeforeUpload = func(c context.Context) error {
			if err := checkAccess(c, isGroup); err != nil {
				return err
			}
			current, err := s.repos.MCPResolveSendTarget(c, p, chat, groups)
			if err != nil {
				return err
			}
			if current != target {
				return &repository.MCPSendUnavailable{Reason: "La línea seleccionada cambió antes de subir el archivo."}
			}
			return nil
		}
		ctx = domain.WithMCPChatFile(ctx, prepared)
	}

	id := uuid.New()
	admitted := false
	var admissionErr error
	authorize := func(c context.Context) error {
		if err := checkAccess(c, isGroup); err != nil {
			return err
		}
		if quote != nil {
			current, err := s.repos.MCPSendQuote(c, p.Account, chat, quote.ID)
			if err != nil {
				return err
			}
			if *current != *quote {
				return &repository.MCPSendUnavailable{Reason: "El mensaje citado cambió antes del envío."}
			}
		}
		var err error
		prior, err = s.repos.MCPAdmitSend(c, p, target, id, chat, key, body, groups, replies...)
		if err != nil {
			return err
		}
		if prior != nil {
			return errors.New("send intent already processed")
		}
		admitted = true
		return nil
	}
	ctx = domain.WithMessageSendContext(ctx, domain.MessageSendContext{
		AccountID: p.Account, ChatID: chat, OperationID: &id, BindingRevision: &target.ChatRevision,
		DeviceSessionFingerprint: target.Fingerprint, DeferAttention: true,
		Sender: domain.MessageSender{Origin: "mcp", UserID: &p.User, Name: target.ClientName},
		BeforeProviderSend: func(c context.Context) error {
			admissionErr = authorize(c)
			return admissionErr
		},
	})
	m, sendErr := send(ctx, target.DeviceID, target.JID, body, quote)
	if prior != nil {
		return prior, nil
	}
	if admissionErr != nil {
		return nil, admissionErr
	}
	if !admitted {
		if errors.Is(sendErr, whatsapp.ErrMCPDestinationUnverified) {
			return nil, &repository.MCPSendUnavailable{Reason: "No se pudo verificar el destinatario de esta conversación."}
		}
		return nil, &repository.MCPSendUnavailable{Reason: "No se pudo iniciar el envío. Comprueba la conexión y los permisos de la línea."}
	}
	var message *uuid.UUID
	if sendErr == nil && m != nil && m.ID != uuid.Nil && m.ChatID == chat && m.AccountID == p.Account {
		message = &m.ID
	}
	// Persist an indeterminate or accepted delivery even after disconnection.
	// The committed admission itself prevents replay if this final update fails.
	finish, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	result, err := s.repos.MCPFinishSend(finish, p, id, message)
	if message != nil {
		s.invalidateChatCaches(p.Account, &chat)
	}
	return result, err
}

func validMCPQuotedGroupSender(jid string) bool {
	left, right, ok := strings.Cut(jid, "@")
	return ok && left != "" && (right == "s.whatsapp.net" || right == "lid")
}
