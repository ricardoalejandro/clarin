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
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/storage"
	"golang.org/x/sync/singleflight"
)

// The protected chat route resolves the object's key from one live message.
// It never trusts a path from the browser or caches an authorization decision.
const chatMediaLookup = `SELECT m.media_url,c.jid,m.message_type,m.mcp_hide_after IS NULL
 FROM messages m JOIN chats c ON c.account_id=m.account_id AND c.id=m.chat_id
 WHERE m.account_id=$1 AND m.id=$2 AND NULLIF(m.media_url,'') IS NOT NULL
 AND NOT COALESCE(m.media_deleted,false) AND NOT COALESCE(m.is_revoked,false)
 AND NOT COALESCE(m.is_view_once,false)
 AND (m.mcp_hide_after IS NULL OR m.mcp_hide_after>now())
 AND m.message_type IN ('image','video','gif')`

func (s *Server) handleChatMedia(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store, max-age=0")
	c.Set("Vary", "Cookie, Authorization")
	c.Set("X-Content-Type-Options", "nosniff")
	account := c.Locals("account_id").(uuid.UUID)
	user := c.Locals("user_id").(uuid.UUID)
	id, err := uuid.Parse(c.Params("id"))
	if err != nil || id == uuid.Nil || s.storage == nil {
		return fiber.ErrNotFound
	}
	ctx, cancel := context.WithTimeout(c.Context(), 10*time.Second)
	defer cancel()
	var raw, jid, kind string
	var cacheable bool
	err = s.repos.DB().QueryRow(ctx, chatMediaLookup, account, id).Scan(&raw, &jid, &kind, &cacheable)
	if errors.Is(err, pgx.ErrNoRows) {
		return fiber.ErrNotFound
	}
	if err != nil {
		return fiber.ErrServiceUnavailable
	}
	if domain.IsGroupJID(jid) && (s.pool == nil || !s.pool.GroupsEnabledForAccount(account)) {
		return fiber.ErrNotFound
	}
	key, ok := s.ordinaryObjectKeyFromURL(raw)
	if !ok || !storageSelfServiceValidKey(account, key) || storage.IsProtectedMediaObjectKey(key) {
		return fiber.ErrNotFound
	}
	if cacheable {
		c.Set("X-Chat-Cache", "session")
	}
	if c.Query("view") != "thumb" || kind != "image" {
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
		if cacheable && session.TrustedDevice && s.cfg != nil && s.cfg.JWTSecret != "" {
			c.Set("X-Chat-Revision", rev)
			c.Set("X-Chat-Preview-Key", chatPreviewKey(s.cfg.JWTSecret, account, user, id, rev))
			if c.Get("X-Chat-Revision") == rev {
				return c.SendStatus(fiber.StatusNoContent)
			}
		}
		thumb := chatThumbs.load(rev, func() []byte {
			reader, e := s.storage.OpenFileRange(ctx, key, 0, info.Size, info.ETag)
			if e != nil {
				return nil
			}
			defer reader.Close()
			raw, e := io.ReadAll(io.LimitReader(reader, info.Size))
			if e != nil || int64(len(raw)) != info.Size {
				return nil
			}
			return renderChatPreview(raw)
		})
		if len(thumb) > 0 {
			c.Set("Content-Type", "image/jpeg")
			return c.Send(thumb)
		}
		c.Response().Header.Del("X-Chat-Preview-Key")
		c.Response().Header.Del("X-Chat-Revision")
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
	pending singleflight.Group
	size    int
}

var chatThumbs = chatThumbCache{entries: make(map[string]*list.Element), slots: make(chan struct{}, 2)}

func (t *chatThumbCache) load(key string, generate func() []byte) []byte {
	v, _, _ := t.pending.Do(key, func() (any, error) {
		t.mu.Lock()
		if it := t.entries[key]; it != nil {
			t.queue.MoveToFront(it)
			t.mu.Unlock()
			return it.Value.(chatThumbEntry).data, nil
		}
		t.mu.Unlock()
		select {
		case t.slots <- struct{}{}:
			defer func() { <-t.slots }()
		default:
			return []byte(nil), nil
		}
		data := generate()
		if len(data) == 0 || len(data) > 320<<10 {
			return []byte(nil), nil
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
	return b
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
