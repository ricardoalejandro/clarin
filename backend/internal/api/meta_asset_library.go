package api

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// The image has already been decoded and dimension checked during upload.
// Bounded sampling discards source metadata and flattens transparency on
// white. The picker never needs to transfer or decode the originals.
func metaThumbnail(src image.Image) []byte {
	const edge = 224
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w == 0 || h == 0 {
		return nil
	}
	if scale := max(w, h); scale > edge {
		w, h = max(1, w*edge/scale), max(1, h*edge/scale)
	}
	preview := image.NewRGBA(image.Rect(0, 0, w, h))
	nx, ny := min(3, bounds.Dx()/w), min(3, bounds.Dy()/h)
	total := uint32(nx * ny * 257)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var red, green, blue uint32
			for i := 0; i < ny; i++ {
				yy := bounds.Min.Y + ((2*(y*ny+i)+1)*bounds.Dy())/(2*h*ny)
				for j := 0; j < nx; j++ {
					xx := bounds.Min.X + ((2*(x*nx+j)+1)*bounds.Dx())/(2*w*nx)
					r, g, b, a := src.At(xx, yy).RGBA()
					red += r + 65535 - a
					green += g + 65535 - a
					blue += b + 65535 - a
				}
			}
			preview.SetRGBA(x, y, color.RGBA{R: uint8(red / total), G: uint8(green / total), B: uint8(blue / total), A: 255})
		}
	}
	var buf bytes.Buffer
	for _, q := range []int{77, 53, 35} {
		buf.Reset()
		if jpeg.Encode(&buf, preview, &jpeg.Options{Quality: q}) == nil && buf.Len() <= 24<<10 {
			return buf.Bytes()
		}
	}
	return nil
}

type metaLibraryItem struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	Size      int64     `json:"size"`
	Kind      string    `json:"kind"`
	Created   time.Time `json:"created_at"`
	Thumbnail []byte    `json:"thumbnail,omitempty"`
}

func (s *Server) listMetaAssets(c *fiber.Ctx) error {
	const limit = 12
	actor := metaCaller(c)
	m := s.metaStudio
	if !actor.publish || m == nil || m.store.Cipher == nil || m.access == nil || s.storage == nil {
		return metaDenied(c)
	}
	if ok, err := m.access(c.Context(), actor.Account); err != nil || !ok {
		return metaDenied(c)
	}
	var req struct {
		Query      string     `json:"query"`
		Before     *time.Time `json:"before"`
		ID         *uuid.UUID `json:"id"`
		Extensions []string   `json:"extensions"`
	}
	if !metaJSON(c, &req, 2048) || utf8.RuneCountInString(req.Query) > 150 || strings.ContainsRune(req.Query, 0) ||
		(req.Before == nil) != (req.ID == nil) || len(req.Extensions) == 0 || len(req.Extensions) > 4 {
		return metaBad(c)
	}
	for _, ext := range req.Extensions {
		if f, ok := metaFormatFor(ext); !ok || f.extension != ext {
			return metaBad(c)
		}
	}
	// Scope results before pagination even if an operator was removed and
	// later invited again under the same user/account pair.
	rows, err := m.store.DB.Query(c.Context(), `SELECT a.id,a.filename,a.extension,a.created_at,a.thumbnail
 FROM meta_studio_assets a JOIN user_accounts u ON u.id=a.membership_id AND u.user_id=a.user_id AND u.account_id=a.account_id
 WHERE a.account_id=$1 AND a.user_id=$2 AND a.status='ready' AND a.extension=ANY($3::text[])
 AND ($4::text='' OR strpos(lower(a.filename),lower($4))>0)
 AND ($5::timestamptz IS NULL OR (a.created_at,a.id)<($5,$6::uuid))
 ORDER BY a.created_at DESC,a.id DESC LIMIT $7`, actor.Account, actor.User, req.Extensions, strings.TrimSpace(req.Query), req.Before, req.ID, limit+1)
	if err != nil {
		return metaFailure(c, err)
	}
	defer rows.Close()
	page := make([]metaLibraryItem, 0, limit)
	ids := make([]uuid.UUID, 0, limit)
	more := false
	for rows.Next() {
		if len(page) == limit {
			more = true
			break
		}
		var item metaLibraryItem
		var ext string
		if err = rows.Scan(&item.ID, &item.Name, &ext, &item.Created, &item.Thumbnail); err != nil {
			return metaFailure(c, err)
		}
		item.URL = "asset:" + item.ID.String() + ext
		ids = append(ids, item.ID)
		page = append(page, item)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return metaFailure(c, err)
	}
	if len(page) > 0 {
		assets, e := m.readyMetaAssets(c.Context(), actor.MetaActor, ids)
		if e != nil {
			return metaFailure(c, e)
		}
		for i := range page {
			item := &page[i]
			a, ok := assets[item.ID]
			if !ok || a.reference() != item.URL {
				return mcpFail(c, 409, "El archivo cambió. Actualiza la biblioteca.")
			}
			item.Size, item.Kind = a.size, a.format.kind
			if len(item.Thumbnail) > 0 {
				data, e := m.store.Open(actor.MetaActor, "asset-thumb", item.ID, item.Thumbnail)
				if e != nil {
					return metaFailure(c, e)
				}
				item.Thumbnail = []byte(data)
			}
		}
	}
	return c.JSON(fiber.Map{"success": true, "assets": page, "has_more": more})
}
