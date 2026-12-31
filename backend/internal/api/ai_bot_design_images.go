package api

import (
	"bytes"
	"crypto/sha256"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/aibot"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
)

// Design screenshots never enter the agent image library, user storage,
// disk-backed application caches, trial transcripts or saved profiles.
type designOwner struct {
	actor repository.AIBotActor
	scope [32]byte
}

func designCaller(c *fiber.Ctx) (designOwner, bool) {
	s, ok := c.Locals("auth_session").(service.AuthSessionSnapshot)
	actor := aiActor(c)
	return designOwner{actor: actor, scope: sha256.Sum256([]byte(s.Scope))}, ok && s.Scope != "" && actor.Account == s.AccountID && actor.User != uuid.Nil
}

type designImage struct {
	owner   designOwner
	expires time.Time
	rawSize int
	data    []byte
	timer   *time.Timer
}

const designImageTTL = 3 * time.Minute
const designImageError = "Selecciona una captura JPG o PNG de hasta 5 MB y 16 megapíxeles. Retira la imagen que no se pudo leer."

// Decode dimensions before allocating pixel buffers. Re-encoding strips EXIF,
// embedded comments and trailing content. Do not trust extension or MIME alone.
func cleanDesignImage(raw []byte, extension string) ([]byte, bool) {
	if len(raw) == 0 || len(raw) > domain.AIAgentImageBytes {
		return nil, false
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 16384 || cfg.Height > 16384 || int64(cfg.Width)*int64(cfg.Height) > 16_000_000 {
		return nil, false
	}
	if !(format == "jpeg" && (extension == ".jpg" || extension == ".jpeg") || format == "png" && extension == ".png") {
		return nil, false
	}
	img, actual, err := image.Decode(bytes.NewReader(raw))
	if err != nil || actual != format || img.Bounds().Dx() != cfg.Width || img.Bounds().Dy() != cfg.Height {
		return nil, false
	}
	var clean bytes.Buffer
	if format == "jpeg" {
		err = jpeg.Encode(&clean, img, &jpeg.Options{Quality: 93})
	} else {
		err = png.Encode(&clean, img)
	}
	if err != nil || clean.Len() > domain.AIAgentImageBytes {
		return nil, false
	}
	return clean.Bytes(), true
}

func (s *Server) uploadDesignImage(c *fiber.Ctx) error {
	owner, ok := designCaller(c)
	if !ok {
		return aiBad(c, 401, "Abre la configuración desde tu sesión de Clarín.")
	}
	if len(c.BodyRaw()) > domain.AIAgentImageBytes+65536 {
		return aiBad(c, 413, designImageError)
	}
	select {
	case metaUploadSlots <- struct{}{}:
		defer func() { <-metaUploadSlots }()
	default:
		return aiBad(c, 429, "Hay otras imágenes en proceso. Vuelve a intentarlo en unos segundos.")
	}
	form, err := c.MultipartForm()
	if err != nil || len(form.File) != 1 || len(form.File["file"]) != 1 || len(form.Value) != 0 {
		return aiBad(c, 400, designImageError)
	}
	file := form.File["file"][0]
	if file.Size > domain.AIAgentImageBytes {
		return aiBad(c, 413, designImageError)
	}
	f, err := file.Open()
	if err != nil {
		return aiBad(c, 422, designImageError)
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, domain.AIAgentImageBytes+1))
	if err != nil {
		return aiBad(c, 422, designImageError)
	}
	data, ok := cleanDesignImage(raw, strings.ToLower(filepath.Ext(file.Filename)))
	clear(raw)
	if !ok {
		return aiBad(c, 422, designImageError)
	}
	id, ok := s.designJobs.storeImage(owner, data, len(raw))
	if !ok {
		clear(data)
		return aiBad(c, 429, "Hay demasiadas capturas temporales. Retira alguna o vuelve a intentarlo en tres minutos.")
	}
	return c.JSON(fiber.Map{"success": true, "account_id": owner.actor.Account, "id": id, "size": len(data), "expires_in": int(designImageTTL.Seconds())})
}

func (j *aiDesignJobs) storeImage(owner designOwner, data []byte, rawSize int) (uuid.UUID, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	// Global and per-actor ceilings are independent of expiry and of the
	// smaller per-question cap. A lost upload response cannot exhaust memory.
	if j.images == nil {
		j.images = make(map[uuid.UUID]designImage)
	}
	total, own, ownCount := 0, 0, 0
	for _, image := range j.images {
		total += len(image.data)
		if image.owner.actor == owner.actor {
			own += len(image.data)
			ownCount++
		}
	}
	if total+len(data) > 64<<20 || own+len(data) > 16<<20 || ownCount >= 6 || len(j.images) >= 80 {
		return uuid.Nil, false
	}
	id := uuid.New()
	timer := time.AfterFunc(designImageTTL, func() { j.discardImage(owner, id) })
	j.images[id] = designImage{owner: owner, data: data, expires: time.Now().Add(designImageTTL), rawSize: rawSize, timer: timer}
	return id, true
}
func (j *aiDesignJobs) discardImage(owner designOwner, id uuid.UUID) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	img, ok := j.images[id]
	if !ok || img.owner != owner {
		return false
	}
	img.timer.Stop()
	clear(img.data)
	delete(j.images, id)
	return true
}
func (s *Server) removeDesignImage(c *fiber.Ctx) error {
	owner, ok := designCaller(c)
	id, err := uuid.Parse(c.Params("image"))
	if !ok || err != nil || !s.designJobs.discardImage(owner, id) {
		return aiBad(c, 404, "La captura temporal ya no está disponible.")
	}
	return c.JSON(fiber.Map{"success": true})
}

// Caller holds mu. Ownership moves atomically to exactly one job and is
// released once both reviewers and the synthesis have exited.
func (j *aiDesignJobs) claimImages(owner designOwner, ids []uuid.UUID) ([][]byte, bool) {
	if len(ids) > aibot.DesignMaxScreens {
		return nil, false
	}
	out := make([][]byte, 0, len(ids))
	seen := map[uuid.UUID]bool{}
	raw, clean := 0, 0
	for _, id := range ids {
		image, ok := j.images[id]
		if !ok || seen[id] || image.owner != owner || !time.Now().Before(image.expires) {
			return nil, false
		}
		seen[id] = true
		raw += image.rawSize
		clean += len(image.data)
		if raw > aibot.DesignMaxBytes || clean > aibot.DesignMaxBytes {
			return nil, false
		}
		out = append(out, image.data)
	}
	for _, id := range ids {
		j.images[id].timer.Stop()
		delete(j.images, id)
	}
	return out, true
}
