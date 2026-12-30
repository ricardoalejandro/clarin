package api

import (
	"context"
	"log"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/whatsapp"
)

type aiCloudAttachment struct {
	id    string
	image repository.AIImage
}

type aiQRTransport interface {
	SendMessage(context.Context, uuid.UUID, string, string) (*domain.Message, error)
	UploadAgentImage(context.Context, uuid.UUID, string, repository.AIImage, string, []byte) (*whatsapp.PreUploadedMedia, error)
	SendPreUploadedMediaMessage(context.Context, uuid.UUID, string, string, *whatsapp.PreUploadedMedia) (*domain.Message, error)
}

// A different upload or a retry after an uncertain send could duplicate
// the reply. Only upload failures BEFORE sending the message may fall
// back to text. The last authorization still checks audience and binding.
func fallbackAIImage(job *repository.AIDelivery, caption string) string {
	job.Decision.ImageID = ""
	job.Decision.ReplyFallback = "image"
	log.Print("[AI agents] image unavailable before send, using text")
	return caption + "\n\nNo pude adjuntar la imagen en este momento."
}

func (s *Server) prepareAIImage(ctx context.Context, job *repository.AIDelivery) (repository.AIImage, []byte, error) {
	decision := job.Decision
	if decision.Handoff || decision.AwaitingConfirmation || decision.HandoffReason != "" || !slices.Contains(job.Profile.RuntimeImageIDs, decision.ImageID) {
		return repository.AIImage{}, nil, repository.ErrAIBotDenied
	}
	if err := s.repos.Bot.CheckAIExclusion(ctx, job); err != nil {
		return repository.AIImage{}, nil, err
	}
	return s.loadAIImage(ctx, job.Run.Account, decision.ImageID)
}

func (s *Server) sendAIQR(ctx context.Context, job *repository.AIDelivery, text string, pool aiQRTransport) (*domain.Message, error) {
	if job.Decision.ImageID != "" {
		upload, cancel := context.WithTimeout(ctx, 9*time.Second)
		defer cancel()
		image, data, err := s.prepareAIImage(upload, job)
		if err == nil {
			media, err := pool.UploadAgentImage(upload, job.Line.DeviceID, job.JID, image, mediaProxyURLFromObjectKey(image.ObjectKey()), data)
			if err == nil && media != nil {
				return pool.SendPreUploadedMediaMessage(ctx, job.Line.DeviceID, job.JID, text, media)
			}
		}
		text = fallbackAIImage(job, text)
	}
	return pool.SendMessage(ctx, job.Line.DeviceID, job.JID, text)
}

func (s *Server) sendAIText(ctx context.Context, job *repository.AIDelivery, text string) (*domain.Message, error) {
	if job.Line.Provider == domain.DeviceProviderWhatsAppWeb && s.pool != nil {
		return s.sendAIQR(ctx, job, text, s.pool)
	}
	if job.Line.Provider != domain.DeviceProviderWhatsAppCloudAPI {
		return nil, repository.ErrAIBotLine
	}
	token, err := s.loadCloudAccessToken(ctx, job.Run.Account, job.Line.DeviceID)
	if err != nil {
		return nil, err
	}
	client, err := s.cloudClient()
	if err != nil {
		return nil, err
	}
	if job.Decision.ImageID != "" {
		open, _, err := s.repos.WhatsAppAPI.CanSendFreeform(ctx, job.Run.Account, job.Chat)
		if err != nil || !open {
			return nil, repository.ErrAIBotLine
		}
		upload, cancel := context.WithTimeout(ctx, 9*time.Second)
		defer cancel()
		image, data, err := s.prepareAIImage(upload, job)
		if err == nil {
			id, err := client.UploadMedia(upload, token, job.Line.Binding, image.Filename(), image.MIME(), data)
			if err == nil && id != "" {
				current, err := s.loadCloudAccessToken(ctx, job.Run.Account, job.Line.DeviceID)
				if err != nil || current != token {
					return nil, repository.ErrAIBotLine
				}
				return s.sendAICloudReply(ctx, job, text, token, client.Send, &aiCloudAttachment{id: id, image: image})
			}
		}
		text = fallbackAIImage(job, text)
	}
	return s.sendAICloud(ctx, job, text, token, client.Send)
}
