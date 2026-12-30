package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/aibot"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

func (s *Server) registerAIImageRoutes(bots fiber.Router) {
	bots.Get("/images", s.listAIImages)
	bots.Post("/images", s.uploadAIImage)
	bots.Get("/images/:image", s.previewAIImage)
	bots.Delete("/images/:image", s.removeAIImage)
	bots.Post("/images/:image/describe", s.describeAIImage(aibot.ReadImage))
}

func (s *Server) listAIImages(c *fiber.Ctx) error {
	actor := aiActor(c)
	images, err := s.repos.Bot.AIImages(c.Context(), actor)
	if err != nil {
		return aiFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "account_id": actor.Account, "images": images, "limit": domain.AIAgentLibraryLimit})
}

func (s *Server) uploadAIImage(c *fiber.Ctx) error {
	actor := aiActor(c)
	if s.storage == nil || s.services == nil || s.services.Account == nil {
		return aiBad(c, 503, "El almacenamiento de imágenes no está disponible.")
	}
	const formatError = "Elige una imagen JPG o PNG válida de hasta 5 MB y 16 megapíxeles."
	if len(c.BodyRaw()) > domain.AIAgentImageBytes+65536 {
		return aiBad(c, 413, formatError)
	}
	select {
	case metaUploadSlots <- struct{}{}:
		defer func() { <-metaUploadSlots }()
	default:
		return aiBad(c, 429, "Hay otras imágenes en proceso. Vuelve a intentarlo en unos segundos.")
	}
	form, err := c.MultipartForm()
	if err != nil || len(form.File) != 1 || len(form.File["file"]) != 1 || len(form.Value) != 0 {
		return aiBad(c, 400, "Selecciona una sola imagen.")
	}
	file := form.File["file"][0]
	if file.Size > domain.AIAgentImageBytes {
		return aiBad(c, 413, formatError)
	}
	if !slices.Contains([]string{".jpg", ".jpeg", ".png"}, strings.ToLower(path.Ext(file.Filename))) {
		return aiBad(c, 422, formatError)
	}
	ctx, cancel := context.WithTimeout(c.Context(), 45*time.Second)
	defer cancel()
	var thumbnail []byte
	name, format, data, err := readMetaUpload(ctx, file, &thumbnail)
	if err != nil || format.kind != "image" || len(thumbnail) < 30 || !domain.SafeAIBotText(name, 150) {
		return aiBad(c, 422, formatError)
	}
	digest := sha256.Sum256(data)
	a, existing, other, err := s.repos.Bot.StageAIImage(ctx, actor, repository.AIImage{Account: actor.Account, User: actor.User, ID: uuid.New(), Asset: uuid.New(), Name: name, Ext: format.extension, Size: int64(len(data)), Digest: digest[:], Thumbnail: thumbnail})
	if err != nil {
		return aiFailure(c, err)
	}
	if !existing {
		release, err := s.reserveDirectUpload(ctx, actor.Account, a.Size+other)
		if err != nil {
			_ = s.repos.Bot.DiscardStagedAIImage(ctx, a)
			if err.Error() == "storage limit reached" {
				return aiBad(c, 507, "La cuenta no tiene espacio para esta imagen.")
			}
			return aiFailure(c, err)
		}
		defer release()
		if _, err = s.storage.UploadObject(ctx, a.ObjectKey(), data, a.MIME()); err != nil {
			return aiFailure(c, err)
		}
		info, err := s.storage.GetFileInfo(ctx, a.ObjectKey())
		if err != nil || info.Size != a.Size || info.ContentType != a.MIME() {
			return aiBad(c, 503, "No se pudo verificar la carga de la imagen.")
		}
		if err = s.repos.Bot.CommitAIImage(ctx, actor, a); err != nil {
			return aiFailure(c, err)
		}
	}
	return c.JSON(fiber.Map{"success": true, "account_id": actor.Account, "image": a, "existing": existing})
}

func (s *Server) loadAIImage(ctx context.Context, account uuid.UUID, raw string) (repository.AIImage, []byte, error) {
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil || id.String() != raw || s.storage == nil || s.repos == nil || s.repos.Bot == nil {
		return repository.AIImage{}, nil, repository.ErrAIImage
	}
	a, err := s.repos.Bot.AIImage(ctx, account, id)
	if err != nil {
		return repository.AIImage{}, nil, err
	}
	data, err := s.storage.GetFileLimited(ctx, a.ObjectKey(), a.Size)
	if err != nil || int64(len(data)) != a.Size || http.DetectContentType(data) != a.MIME() {
		return repository.AIImage{}, nil, repository.ErrAIImage
	}
	sum := sha256.Sum256(data)
	if !bytes.Equal(sum[:], a.Digest) {
		return repository.AIImage{}, nil, repository.ErrAIImage
	}
	return a, data, nil
}

func (s *Server) previewAIImage(c *fiber.Ctx) error {
	ctx, cancel := context.WithTimeout(c.Context(), 12*time.Second)
	defer cancel()
	a, data, err := s.loadAIImage(ctx, aiActor(c).Account, c.Params("image"))
	if err != nil {
		return aiFailure(c, err)
	}
	c.Set("Content-Type", a.MIME())
	c.Set("X-Content-Type-Options", "nosniff")
	c.Set("Content-Security-Policy", "default-src 'none'")
	return c.Send(data)
}

func (s *Server) removeAIImage(c *fiber.Ctx) error {
	var in struct {
		Confirmed bool `json:"confirmed"`
	}
	id, err := uuid.Parse(c.Params("image"))
	if err != nil || id == uuid.Nil || !aiJSON(c, &in, 256) || !in.Confirmed {
		return aiBad(c, 400, "Confirma que quieres quitar la imagen de la biblioteca.")
	}
	actor := aiActor(c)
	if err = s.repos.Bot.RemoveAIImage(c.Context(), actor, id); err != nil {
		return aiFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "account_id": actor.Account, "id": id})
}

type aiImageReader func(context.Context, string, string, string, []byte) (string, error)

func (s *Server) describeAIImage(read aiImageReader) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var in struct {
			KeyRevision int64  `json:"key_revision"`
			Model       string `json:"model"`
			Confirmed   bool   `json:"confirmed"`
		}
		if !aiJSON(c, &in, 512) || !in.Confirmed || in.KeyRevision <= 0 || !slices.Contains(domain.AIBotModels(), in.Model) {
			return aiBad(c, 400, "Confirma la lectura con OpenAI y revisa el modelo y la clave.")
		}
		actor := aiActor(c)
		cipher, err := s.cloudTokenCipher()
		if err != nil {
			return aiBad(c, 503, "El cifrado de credenciales no está disponible.")
		}
		ctx, cancel := context.WithTimeout(c.Context(), 38*time.Second)
		defer cancel()
		a, data, err := s.loadAIImage(ctx, actor.Account, c.Params("image"))
		if err != nil {
			return aiFailure(c, err)
		}
		trial, err := s.repos.Bot.ReserveAIDesign(ctx, actor, in.KeyRevision)
		if err != nil {
			return aiFailure(c, err)
		}
		key, err := cipher.Open(trial.Ciphertext, aiKeyAAD(actor.Account))
		var text string
		if err == nil {
			text, err = read(ctx, key, in.Model, a.MIME(), data)
			if err == nil && (strings.TrimSpace(text) == "" || !domain.SafeAIBotText(text, 2400) || strings.Contains(text, key) || domain.AIBotUnsafeImageText(text)) {
				err = aibot.ErrUnsafe
			}
		}
		if finalErr := s.repos.Bot.CompleteAIDesign(c.Context(), actor, in.KeyRevision, trial.Run, err == nil); finalErr != nil {
			return aiFailure(c, finalErr)
		}
		if err != nil {
			return aiFailure(c, err)
		}
		return c.JSON(fiber.Map{"success": true, "account_id": actor.Account, "id": a.ID, "text": text})
	}
}

// A stage expires an hour after admission. Uploads have a much shorter
// deadline and promotion requires cleanup_after > now(). Never touch a
// committed asset, even if the client did not receive the success response.
func (s *Server) cleanupAIImages(ctx context.Context) {
	if s.storage == nil {
		return
	}
	images, err := s.repos.Bot.ExpiredAIImages(ctx)
	if err != nil {
		return
	}
	for _, image := range images {
		if err := s.storage.DeleteFile(ctx, image.ObjectKey()); err == nil {
			_ = s.repos.Bot.DiscardStagedAIImage(ctx, image)
		}
	}
}
