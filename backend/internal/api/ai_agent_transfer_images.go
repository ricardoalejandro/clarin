package api

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/agentfile"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

var errAIImportQuota = errors.New("La cuenta no tiene espacio para las imágenes. Puedes omitirlas y volver a comparar.")

// Both file inspection and confirmation validate bytes, type and dimensions.
// Never reuse another tenant's filename, asset, object key or thumbnail.
func inspectTransferImages(actor repository.AIBotActor, assets []agentfile.Image) ([]repository.AIImage, error) {
	images := make([]repository.AIImage, 0, len(assets))
	seen := map[[sha256.Size]byte]bool{}
	for i, a := range assets {
		format, ok := metaFormatFor(a.Ext)
		var thumb []byte
		if !ok || format.kind != "image" || len(a.Data) > domain.AIAgentImageBytes || inspectMetaImage(format, a.Data, &thumb) != nil || len(thumb) < 30 || len(thumb) > 25000 {
			return nil, agentfile.Invalid
		}
		digest := sha256.Sum256(a.Data)
		if seen[digest] {
			return nil, agentfile.Invalid
		}
		seen[digest] = true
		images = append(images, repository.AIImage{
			Account: actor.Account, User: actor.User, ID: uuid.New(), Asset: uuid.New(),
			Name: fmt.Sprintf("Imagen importada %d%s", i+1, a.Ext), Ext: a.Ext, Size: int64(len(a.Data)), Digest: digest[:], Thumbnail: thumb,
		})
	}
	return images, nil
}

func (s *Server) reserveAIImport(ctx context.Context, actor repository.AIBotActor, size int64) (func(), error) {
	if s.storage == nil || s.services == nil || s.services.Account == nil {
		return nil, agentfile.Problem("La biblioteca no está disponible. Puedes omitir las imágenes y volver a comparar.")
	}
	release, err := s.reserveDirectUpload(ctx, actor.Account, size)
	if err != nil && err.Error() == "storage limit reached" {
		return nil, errAIImportQuota
	}
	return release, err
}

func (s *Server) checkAIImportSpace(ctx context.Context, actor repository.AIBotActor, images []repository.AIImage) error {
	if len(images) == 0 {
		return nil
	}
	size, err := s.repos.Bot.AIImportSpace(ctx, actor, images)
	if err != nil {
		return err
	}
	release, err := s.reserveAIImport(ctx, actor, size)
	if err == nil {
		release()
	}
	return err
}

func (s *Server) importWithImages(ctx context.Context, actor repository.AIBotActor, op repository.AIDraftImport,
	draft domain.AIBotProfile, assets []agentfile.Image, images []repository.AIImage) (uuid.UUID, error) {
	if len(images) == 0 {
		return s.repos.Bot.ImportAIDraft(ctx, actor, op, draft)
	}
	if len(assets) != len(images) {
		return uuid.Nil, agentfile.Invalid
	}
	// Pending rows are never visible as library items. Mark them ready only
	// in the same transaction as the final draft and its idempotency receipt.
	var pending [][]byte
	var reserved int64
	attempted := 0
	defer func() {
		if len(op.Staged) == 0 {
			return
		}
		cleanup, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		for i, a := range op.Staged {
			if !s.repos.Bot.ExpireAIImportImage(cleanup, a) {
				continue
			}
			// Failed deletes stay in the normal AI image cleanup queue.
			if i >= attempted || s.storage.DeleteFile(cleanup, a.ObjectKey()) == nil {
				_ = s.repos.Bot.DiscardStagedAIImage(cleanup, a)
			}
		}
	}()
	ids := map[string]string{}
	for i, a := range images {
		image, existing, other, err := s.repos.Bot.StageAIImage(ctx, actor, a)
		if err != nil {
			return uuid.Nil, err
		}
		ids[assets[i].ID] = image.ID.String()
		if !existing {
			pending = append(pending, assets[i].Data)
			op.Staged = append(op.Staged, image)
			// The final reservation includes earlier rows in this batch.
			reserved = image.Size + other
		}
	}
	for i := range draft.Articles {
		row := &draft.Articles[i]
		if id, ok := ids[row.ImageID]; ok {
			row.ImageID = id
		}
	}
	release, err := s.reserveAIImport(ctx, actor, reserved)
	if err != nil {
		return uuid.Nil, err
	}
	defer release()
	for i, a := range op.Staged {
		attempted++
		if _, err = s.storage.UploadObject(ctx, a.ObjectKey(), pending[i], a.MIME()); err != nil {
			return uuid.Nil, err
		}
		info, err := s.storage.GetFileInfo(ctx, a.ObjectKey())
		if err != nil || info.Size != a.Size || info.ContentType != a.MIME() {
			return uuid.Nil, repository.ErrAIImage
		}
	}
	return s.repos.Bot.ImportAIDraft(ctx, actor, op, draft)
}
