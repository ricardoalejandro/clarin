package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/metastudio"
	"github.com/naperu/clarin/internal/repository"
)

const metaMediaPath = "/api/meta/media/"
const metaMediaLifetime = 70 * time.Minute

func (m *metaStudio) mediaBase() string {
	if m == nil || !m.assetsEnabled || m.social.AppSecret == "" {
		return ""
	}
	return strings.TrimSuffix(m.oauth.Callback(), metastudio.ReturnPath)
}

func metaFileID(file string) (uuid.UUID, bool) {
	name, ext, ok := strings.Cut(file, ".")
	f, valid := metaFormatFor("." + ext)
	id, err := uuid.Parse(name)
	return id, ok && valid && err == nil && id != uuid.Nil && file == id.String()+f.extension
}

// Enforce the persisted approval, current connection, active subscription,
// membership and rights on every fetch, including follow-up byte ranges.
// A worker must own the current lease. Public fetches may outlive a single
// step, never a suspension, cancellation, disconnection or failed operation.
func (m *metaStudio) approvedMediaPost(ctx context.Context, id uuid.UUID, lease *uuid.UUID) (repository.MetaOperation, metastudio.Post, error) {
	o := repository.MetaOperation{ID: id, Provider: metastudio.Social, Mode: "publish", Action: "publish"}
	var empty metastudio.Post
	if m.store.DB == nil || m.store.Cipher == nil || id == uuid.Nil || m.access == nil {
		return o, empty, metastudio.ErrAsset
	}
	err := m.store.DB.QueryRow(ctx, `SELECT o.account_id,o.user_id,o.generation,o.approved_at,o.scheduled_at,o.content
      FROM meta_studio_operations o JOIN meta_studio_connections c
       ON c.account_id=o.account_id AND c.user_id=o.user_id AND c.provider=o.provider
        AND c.generation=o.generation AND c.can_write AND (c.expires_at IS NULL OR c.expires_at>now())
      WHERE o.id=$1 AND o.provider='social' AND o.action='publish' AND o.mode='publish'
        AND o.approved_at IS NOT NULL AND o.approved_at<=now() AND coalesce(o.scheduled_at,o.approved_at)<=now()
        AND (o.state='waiting' OR (o.state='running' AND o.updated_at>now()-interval '4 minutes')
          OR (o.state='completed' AND o.updated_at>now()-interval '10 minutes'))
        AND ($2::uuid IS NULL OR (o.state='running' AND o.lease=$2))`, id, lease).
		Scan(&o.Actor.Account, &o.Actor.User, &o.Generation, &o.ApprovedAt, &o.ScheduledAt, &o.Content)
	if err != nil || o.Generation == nil || o.ApprovedAt == nil || time.Now().Unix() >= mediaDeadline(o) {
		return o, empty, metastudio.ErrAsset
	}
	if use, write, e := m.store.Rights(ctx, o.Actor); e != nil || !use || !write {
		return o, empty, metastudio.ErrAsset
	}
	if active, e := m.access(ctx, o.Actor.Account); e != nil || !active {
		return o, empty, metastudio.ErrAsset
	}
	content, err := m.openContent(o)
	if err != nil || content.Post == nil {
		return o, empty, metastudio.ErrAsset
	}
	return o, *content.Post, nil
}

// Stable across lease, revision, state and progress changes. Recomputing
// from wall-clock time would invalidate the provider's signed carousel cursor.
func mediaDeadline(o repository.MetaOperation) int64 {
	if o.ApprovedAt == nil {
		return 0
	}
	due := o.ApprovedAt
	if o.ScheduledAt != nil {
		due = o.ScheduledAt
	}
	return due.Add(metaMediaLifetime).Unix()
}

func (m *metaStudio) mediaMAC(scope string, fields ...string) string {
	mac := hmac.New(sha256.New, []byte(m.social.AppSecret))
	mac.Write([]byte("clarin:meta-media:v1:" + scope))
	for _, v := range fields {
		mac.Write([]byte{0})
		mac.Write([]byte(v))
	}
	return hex.EncodeToString(mac.Sum(nil))
}

func (m *metaStudio) mediaBinding(o repository.MetaOperation, a metaAsset) string {
	return m.mediaMAC("binding", o.Actor.Account.String(), o.Actor.User.String(), a.membership.String(),
		o.ID.String(), o.Generation.String(), a.reference(), a.hash(), a.etag)
}
func (m *metaStudio) mediaURL(o repository.MetaOperation, a metaAsset) string {
	base := m.mediaBase() + metaMediaPath + a.file()
	until := strconv.FormatInt(mediaDeadline(o), 10)
	binding := m.mediaBinding(o, a)
	signature := m.mediaMAC("request", base, o.ID.String(), until, binding)
	return base + "?op=" + o.ID.String() + "&until=" + until + "&sig=" + signature + binding
}

// Drafts retain opaque references. For review only the media format is
// resolved. A short-lived HTTPS capability is minted strictly for execution.
func (m *metaStudio) resolveMetaAssets(ctx context.Context, o repository.MetaOperation, p metastudio.Post, deliver bool) (metastudio.Post, error) {
	var empty metastudio.Post
	if len(p.Media) > 20 {
		return empty, metastudio.ErrArguments
	}
	ids := make([]uuid.UUID, 0, len(p.Media))
	for _, ref := range p.Media {
		file, private := strings.CutPrefix(ref, "asset:")
		if !private {
			// Never accept a copied private capability as an external URL.
			if u, err := url.Parse(ref); err == nil && strings.HasPrefix(u.Path, metaMediaPath) {
				return empty, metastudio.ErrAsset
			}
			continue
		}
		id, ok := metaFileID(file)
		if !ok {
			return empty, metastudio.ErrAsset
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return p, nil
	}
	if m.mediaBase() == "" || o.Actor.Account == uuid.Nil || o.Actor.User == uuid.Nil ||
		o.Provider != metastudio.Social || o.Mode != "publish" || o.Action != "publish" {
		return empty, metastudio.ErrAsset
	}
	if deliver {
		if o.Lease == uuid.Nil || o.State != "running" || o.Generation == nil {
			return empty, metastudio.ErrAsset
		}
		current, approved, err := m.approvedMediaPost(ctx, o.ID, &o.Lease)
		if err != nil || current.Actor.Account != o.Actor.Account || current.Actor.User != o.Actor.User ||
			*current.Generation != *o.Generation || !reflect.DeepEqual(approved, p) {
			return empty, metastudio.ErrAsset
		}
		o = current
	}
	assets, err := m.readyMetaAssets(ctx, o.Actor, ids)
	if err != nil {
		return empty, metastudio.ErrAsset
	}
	p.Media = slices.Clone(p.Media)
	for i, ref := range p.Media {
		if file, private := strings.CutPrefix(ref, "asset:"); private {
			id, _ := metaFileID(file)
			a, ok := assets[id]
			if !ok || ref != a.reference() {
				return empty, metastudio.ErrAsset
			}
			p.Media[i] = m.mediaBase() + metaMediaPath + file
			if deliver {
				p.Media[i] = m.mediaURL(o, a)
			}
		}
	}
	return p, nil
}

func (s *Server) publicMetaAsset(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	c.Set("Referrer-Policy", "no-referrer")
	c.Set("X-Content-Type-Options", "nosniff")
	m := s.metaStudio
	file := c.Params("id")
	id, ok := metaFileID(file)
	if !ok || s.storage == nil || m.mediaBase() == "" || c.Path() != metaMediaPath+file ||
		(c.Method() != fiber.MethodGet && c.Method() != fiber.MethodHead) || c.Context().QueryArgs().Len() != 3 {
		return c.SendStatus(404)
	}
	rawOp, until, sig := c.Query("op"), c.Query("until"), c.Query("sig")
	op, err := uuid.Parse(rawOp)
	if err != nil || op == uuid.Nil || rawOp != op.String() || len(sig) != 4*sha256.Size || len(until) != 10 {
		return c.SendStatus(404)
	}
	expires, err := strconv.ParseInt(until, 10, 64)
	now := time.Now()
	if err != nil || expires <= now.Unix() || expires > now.Add(metaMediaLifetime).Unix() {
		return c.SendStatus(404)
	}
	// Authenticate public path, operation, expiry and opaque binding before
	// touching the database. Neither user nor account id travels in the URL.
	signature, binding := sig[:2*sha256.Size], sig[2*sha256.Size:]
	expected := m.mediaMAC("request", m.mediaBase()+metaMediaPath+file, rawOp, until, binding)
	if !hmac.Equal([]byte(signature), []byte(expected)) {
		return c.SendStatus(404)
	}
	ctx, stop := context.WithTimeout(c.Context(), 8*time.Second)
	defer stop()
	o, p, err := m.approvedMediaPost(ctx, op, nil)
	if err != nil || expires != mediaDeadline(o) || !slices.Contains(p.Media, "asset:"+file) {
		return c.SendStatus(404)
	}
	assets, err := m.readyMetaAssets(ctx, o.Actor, []uuid.UUID{id})
	a, ok := assets[id]
	if err != nil || !ok || a.file() != file || !hmac.Equal([]byte(binding), []byte(m.mediaBinding(o, a))) {
		return c.SendStatus(404)
	}
	return s.serveMetaAsset(c, a)
}
