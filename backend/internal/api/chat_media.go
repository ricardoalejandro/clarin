package api

import (
	"bytes"
	"container/list"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"io"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/service"
	"golang.org/x/sync/singleflight"
)

func (s *Server) handleChatMedia(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store, max-age=0")
	c.Set("Vary", "Cookie, Authorization")
	c.Set("X-Content-Type-Options", "nosniff")
	account := c.Locals("account_id").(uuid.UUID)
	user := c.Locals("user_id").(uuid.UUID)
	id, err := uuid.Parse(c.Params("id"))
	slot, ok := chatMediaSlot(c)
	if err != nil || id == uuid.Nil || s.storage == nil || !ok {
		return fiber.ErrNotFound
	}
	ctx, cancel := context.WithTimeout(c.Context(), 10*time.Second)
	defer cancel()
	key, cacheable, thumb, err := s.resolveChatMedia(ctx, account, id, slot)
	if errors.Is(err, pgx.ErrNoRows) {
		return fiber.ErrNotFound
	}
	if err != nil {
		return fiber.ErrServiceUnavailable
	}
	if cacheable {
		c.Set("X-Chat-Cache", "session")
	}
	if c.Query("view") != "thumb" || !thumb {
		return s.serveStorageObject(c, key, "private, no-store, max-age=0", "")
	}
	info, err := s.storage.GetFileInfo(ctx, key)
	if err != nil {
		return storageObjectReadError(c, err)
	}
	if info.Size > 0 && info.Size <= 12<<20 {
		version := fmt.Sprintf("%s:%s:%d:%d:%s", key, info.ETag, info.LastModified.UnixNano(), info.Size, "thumb-v1")
		rev := fmt.Sprintf("%x", sha256.Sum256([]byte(version)))
		// Derive a per-user, per-revision key only after live authorization.
		// No persistent key is issued to shared computers or expiring messages.
		session, _ := c.Locals("auth_session").(service.AuthSessionSnapshot)
		persistent := cacheable && session.TrustedDevice && s.cfg != nil && s.cfg.JWTSecret != ""
		setPreviewHeaders := func() {
			c.Set("X-Chat-Revision", rev)
			c.Set("X-Chat-Preview-Key", chatPreviewKey(s.cfg.JWTSecret, account, user, id, rev))
		}
		if persistent && c.Get("X-Chat-Revision") == rev {
			setPreviewHeaders()
			return c.SendStatus(fiber.StatusNoContent)
		}
		preview, err := chatThumbs.load(ctx, rev, func() ([]byte, error) {
			reader, e := s.storage.OpenFileRange(ctx, key, 0, info.Size, info.ETag)
			if e != nil {
				return nil, e
			}
			defer reader.Close()
			raw, e := io.ReadAll(io.LimitReader(reader, info.Size))
			if e != nil {
				return nil, e
			}
			if int64(len(raw)) != info.Size {
				return nil, io.ErrUnexpectedEOF
			}
			return renderChatPreview(raw), nil
		})
		if errors.Is(err, errChatThumbBusy) {
			c.Set("Retry-After", "1")
			return c.SendStatus(fiber.StatusTooManyRequests)
		}
		if err != nil {
			return storageObjectReadError(c, err)
		}
		if len(preview) > 0 {
			if persistent {
				setPreviewHeaders()
			}
			c.Set("Content-Type", "image/jpeg")
			return c.Send(preview)
		}
	}
	return s.serveStorageObject(c, key, "private, no-store, max-age=0", "")
}

func chatPreviewKey(secret string, account, user, id uuid.UUID, rev string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "clarin/chat-preview/v1/%s/%s/%s/%s", account, user, id, rev)
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

type chatThumbEntry struct {
	key  string
	data []byte
}
type chatThumbCache struct {
	mu      sync.Mutex
	queue   list.List
	entries map[string]*list.Element
	slots   chan struct{}
	waiters chan struct{}
	pending singleflight.Group
	size    int
}

var chatThumbs = chatThumbCache{
	entries: make(map[string]*list.Element),
	slots:   make(chan struct{}, 2),
	waiters: make(chan struct{}, 32),
}
var errChatThumbBusy = errors.New("chat preview queue full")

// Only unique, cold revisions wait for a decoder, before reading any bytes.
// Overload must never turn thumbnail requests into large original downloads.
func (t *chatThumbCache) acquire(ctx context.Context) error {
	select {
	case t.slots <- struct{}{}:
		return nil
	default:
	}
	select {
	case t.waiters <- struct{}{}:
		defer func() { <-t.waiters }()
	default:
		return errChatThumbBusy
	}
	wait := time.NewTimer(750 * time.Millisecond)
	defer wait.Stop()
	select {
	case t.slots <- struct{}{}:
		return nil
	case <-wait.C:
		return errChatThumbBusy
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (t *chatThumbCache) load(ctx context.Context, key string, generate func() ([]byte, error)) ([]byte, error) {
	v, err, _ := t.pending.Do(key, func() (any, error) {
		t.mu.Lock()
		if it := t.entries[key]; it != nil {
			t.queue.MoveToFront(it)
			t.mu.Unlock()
			return it.Value.(chatThumbEntry).data, nil
		}
		t.mu.Unlock()
		if err := t.acquire(ctx); err != nil {
			return nil, err
		}
		defer func() { <-t.slots }()
		data, err := generate()
		if err != nil || len(data) == 0 || len(data) > 320<<10 {
			return nil, err
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		t.entries[key] = t.queue.PushFront(chatThumbEntry{key, data})
		t.size += len(data)
		for t.size > 16<<20 || t.queue.Len() > 512 {
			old := t.queue.Remove(t.queue.Back()).(chatThumbEntry)
			delete(t.entries, old.key)
			t.size -= len(old.data)
		}
		return data, nil
	})
	b, _ := v.([]byte)
	return b, err
}

// Downsample bounded JPEG/PNG inputs using four samples per output pixel.
// Leave unsupported formats and alpha-sensitive PNGs to the browser.
func renderChatPreview(raw []byte) []byte {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "jpeg" && format != "png") || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 16000000 {
		return nil
	}
	w, h := cfg.Width, cfg.Height
	longest := max(w, h)
	if longest <= 576 && format == "jpeg" {
		return raw
	}
	if longest <= 576 {
		return nil
	}
	w = max(1, w*576/longest)
	h = max(1, h*576/longest)
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var r, g, b uint32
			for _, dy := range []int{1, 3} {
				for _, dx := range []int{1, 3} {
					sr, sg, sb, a := src.At((x*4+dx)*cfg.Width/(4*w), (y*4+dy)*cfg.Height/(4*h)).RGBA()
					if a != 65535 {
						return nil
					}
					r += sr
					g += sg
					b += sb
				}
			}
			out.SetRGBA(x, y, color.RGBA{uint8(r >> 10), uint8(g >> 10), uint8(b >> 10), 255})
		}
	}
	var buf bytes.Buffer
	if jpeg.Encode(&buf, out, &jpeg.Options{Quality: 78}) != nil {
		return nil
	}
	return buf.Bytes()
}
