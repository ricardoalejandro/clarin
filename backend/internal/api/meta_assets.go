package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/metastudio"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/storage"
)

type metaAsset struct {
	actor                   repository.MetaActor
	id, mediaID, membership uuid.UUID
	format                  metaFormat
	key, name, etag         string
	digest, thumbnail       []byte
	size                    int64
}

func (a metaAsset) file() string      { return a.id.String() + a.format.extension }
func (a metaAsset) reference() string { return "asset:" + a.file() }
func (a metaAsset) objectKey() string {
	return storage.PrivateObjectKey(a.actor.Account, "meta", a.actor.User.String(), a.file())
}

// Never collide with chat, survey or other hash-based media deduplication.
func (a metaAsset) hash() string {
	return "meta:" + a.id.String() + ":" + hex.EncodeToString(a.digest)
}
func (a metaAsset) valid() bool {
	format, ok := metaFormatFor(a.format.extension)
	return ok && a.format == format && a.size > 0 && a.size <= format.limit && len(a.digest) == sha256.Size &&
		a.actor.Account != uuid.Nil && a.actor.User != uuid.Nil && a.id != uuid.Nil && a.mediaID != uuid.Nil &&
		a.mediaID != a.id && a.key == a.objectKey() && storage.IsPrivateObjectKey(a.key)
}

func (s *Server) uploadMetaAsset(c *fiber.Ctx) error {
	caller := metaCaller(c)
	if !caller.publish {
		return metaDenied(c)
	}
	m := s.metaStudio
	if s.storage == nil || s.services == nil || s.services.Account == nil || m == nil || m.store.DB == nil ||
		m.store.Cipher == nil || m.mediaBase() == "" || m.access == nil {
		return mcpFail(c, 503, "La carga privada requiere almacenamiento y una conexión social configurada con HTTPS.")
	}
	if active, err := m.access(c.Context(), caller.Account); err != nil || !active {
		return metaDenied(c)
	}
	if c.Request().Header.ContentLength() > metaVideoBytes+65536 {
		return mcpFail(c, 413, errMetaMediaSize.Error())
	}
	select {
	case metaUploadSlots <- struct{}{}:
		defer func() { <-metaUploadSlots }()
	default:
		return mcpFail(c, 429, "Hay otras cargas en curso. Espera unos segundos e inténtalo de nuevo.")
	}
	form, err := c.MultipartForm()
	if err != nil || len(form.File) != 1 || len(form.File["file"]) != 1 || len(form.Value) != 0 {
		return mcpFail(c, 400, "Selecciona un solo archivo para subir.")
	}
	ctx, stop := context.WithTimeout(c.Context(), 90*time.Second)
	defer stop()
	var thumb []byte
	name, format, data, err := readMetaUpload(ctx, form.File["file"][0], &thumb)
	switch err {
	case nil:
	case errMetaMediaSize:
		return mcpFail(c, 413, err.Error())
	case errMetaMediaType:
		return mcpFail(c, 422, "Usa JPEG o PNG de hasta 16 MP, o un vídeo MP4 o MOV con H.264 o HEVC.")
	case errStatusVideoProcessorBusy:
		return mcpFail(c, 429, "Hay otros vídeos en proceso. Inténtalo de nuevo en unos segundos.")
	default:
		return metaFailure(c, err)
	}
	digest := sha256.Sum256(data)
	a := metaAsset{actor: caller.MetaActor, id: uuid.New(), mediaID: uuid.New(), name: name, format: format,
		size: int64(len(data)), digest: digest[:]}
	a.key = a.objectKey()
	if len(thumb) > 0 {
		a.thumbnail, err = m.store.Seal(a.actor, "asset-thumb", a.id, string(thumb))
		if err != nil {
			return metaFailure(c, err)
		}
	}
	if err = m.stageMetaAsset(ctx, &a); err != nil {
		return metaFailure(c, err)
	}
	// This reservation is already durable before the live MinIO scan. A
	// simultaneous process must count it, even if the object is not there yet.
	var other int64
	err = m.store.DB.QueryRow(ctx, `SELECT coalesce(sum(ma.size_bytes),0)
        FROM meta_studio_assets a JOIN media_assets ma ON ma.account_id=a.account_id AND ma.id=a.media_asset_id
        WHERE a.account_id=$1 AND a.id<>$2 AND a.status='uploading' AND a.created_at>now()-interval '3 minutes'
          AND a.cleanup_after>now()`, caller.Account, a.id).Scan(&other)
	if err != nil || other < 0 || other > (1<<63-1)-a.size {
		m.cancelUnwrittenMetaAsset(ctx, a)
		return metaFailure(c, err)
	}
	release, err := s.reserveDirectUpload(ctx, caller.Account, a.size+other)
	if err != nil {
		m.cancelUnwrittenMetaAsset(ctx, a)
		if err.Error() == "storage limit reached" {
			return mcpFail(c, 507, "La cuenta no tiene espacio disponible para este archivo.")
		}
		return metaFailure(c, err)
	}
	defer release()
	if _, err = s.storage.UploadObject(ctx, a.key, data, format.mime); err != nil {
		return metaFailure(c, err)
	}
	info, err := s.storage.GetFileInfo(ctx, a.key)
	if err != nil || info.Size != a.size || info.ContentType != a.format.mime || !validMetaETag(info.ETag) {
		return metaFailure(c, err)
	}
	a.etag = info.ETag
	if err = m.commitMetaAsset(ctx, a); err != nil {
		return metaFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "asset": fiber.Map{
		"id": a.id, "name": name, "kind": format.kind, "size": a.size, "url": a.reference(),
	}})
}

// Called only before the first storage write. A rejected admission must
// not create inventory for nonexistent bytes. Any cancellation failure
// leaves the durable reservation for the ordinary delayed cleanup pass.
func (m *metaStudio) cancelUnwrittenMetaAsset(ctx context.Context, a metaAsset) {
	if !a.valid() {
		return
	}
	tx, err := m.store.DB.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(context.Background())
	if metaAssetOne(ctx, tx, `DELETE FROM meta_studio_assets WHERE account_id=$1 AND user_id=$2 AND id=$3
            AND media_asset_id=$4 AND status='uploading'`, a.actor.Account, a.actor.User, a.id, a.mediaID) != nil {
		return
	}
	if metaAssetOne(ctx, tx, `DELETE FROM media_assets WHERE account_id=$1 AND id=$2 AND object_key=$3
            AND content_hash=$4 AND status='meta_upload_pending'`, a.actor.Account, a.mediaID, a.key, a.hash()) != nil {
		return
	}
	if metaAssetOne(ctx, tx, `DELETE FROM storage_objects WHERE account_id=$1 AND object_key=$2
            AND source='meta_studio' AND status='meta_upload_pending'`, a.actor.Account, a.key) != nil {
		return
	}
	_ = tx.Commit(ctx)
}

func validMetaETag(tag string) bool {
	return tag != "" && len(tag) <= 200 && strings.IndexFunc(tag, func(r rune) bool {
		return r < 33 || r > 126 || r == '"' || r == '\\'
	}) < 0
}

// Record both inventory entries and cleanup eligibility atomically before
// storage I/O. A failed/ambiguous commit never deletes a potentially live file.
func (m *metaStudio) stageMetaAsset(ctx context.Context, a *metaAsset) error {
	if !a.valid() {
		return metastudio.ErrAsset
	}
	tx, err := m.store.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(hashtextextended('storage-self-service:'||$1::text,0))`, a.actor.Account); err != nil {
		return err
	}
	err = tx.QueryRow(ctx, `SELECT ua.id FROM user_accounts ua JOIN users u ON u.id=ua.user_id AND u.is_active
        JOIN accounts ac ON ac.id=ua.account_id AND ac.is_active WHERE ua.account_id=$1 AND ua.user_id=$2 FOR SHARE OF ua`,
		a.actor.Account, a.actor.User).Scan(&a.membership)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO media_assets(id,account_id,content_hash,object_key,media_type,content_type,filename,size_bytes,status)
      VALUES($1,$2,$3,$4,$5,$6,$7,$8,'meta_upload_pending')`,
		a.mediaID, a.actor.Account, a.hash(), a.key, a.format.kind, a.format.mime, a.file(), a.size); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO storage_objects(account_id,object_key,media_type,content_type,filename,size_bytes,source,status,next_delete_at)
      VALUES($1,$2,$3,$4,$5,$6,'meta_studio','meta_upload_pending',now()+interval '1 hour')`,
		a.actor.Account, a.key, a.format.kind, a.format.mime, a.file(), a.size); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO meta_studio_assets(id,account_id,user_id,membership_id,media_asset_id,filename,extension,digest,thumbnail)
      VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		a.id, a.actor.Account, a.actor.User, a.membership, a.mediaID, a.name, a.format.extension, a.digest, a.thumbnail); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func metaAssetOne(ctx context.Context, tx pgx.Tx, sql string, args ...any) error {
	result, err := tx.Exec(ctx, sql, args...)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return metastudio.ErrAsset
	}
	return nil
}
func (m *metaStudio) commitMetaAsset(ctx context.Context, a metaAsset) error {
	if !a.valid() || !validMetaETag(a.etag) {
		return metastudio.ErrAsset
	}
	use, write, err := m.store.Rights(ctx, a.actor)
	if err != nil || !use || !write {
		return metastudio.ErrCredentials
	}
	tx, err := m.store.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(hashtextextended('storage-self-service:'||$1::text,0))`, a.actor.Account); err != nil {
		return err
	}
	if err = metaAssetOne(ctx, tx, `UPDATE meta_studio_assets SET etag=$6,status='ready',cleanup_after=NULL
        WHERE id=$1 AND account_id=$2 AND user_id=$3 AND media_asset_id=$4 AND membership_id=$5 AND status='uploading'
         AND cleanup_after>now() AND digest=$7 AND extension=$8`, a.id, a.actor.Account, a.actor.User, a.mediaID, a.membership, a.etag, a.digest, a.format.extension); err != nil {
		return err
	}
	if err = metaAssetOne(ctx, tx, `UPDATE media_assets SET status='active',updated_at=now()
        WHERE id=$1 AND account_id=$2 AND object_key=$3 AND content_hash=$4 AND status='meta_upload_pending'`,
		a.mediaID, a.actor.Account, a.key, a.hash()); err != nil {
		return err
	}
	if err = metaAssetOne(ctx, tx, `UPDATE storage_objects SET status='active',next_delete_at=NULL,updated_at=now()
        WHERE account_id=$1 AND object_key=$2 AND source='meta_studio' AND status='meta_upload_pending'`,
		a.actor.Account, a.key); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Use a single lookup for a carousel. The immutable membership, tenant, owner,
// private namespace, two inventory records and content binding must all match.
func (m *metaStudio) readyMetaAssets(ctx context.Context, actor repository.MetaActor, ids []uuid.UUID) (map[uuid.UUID]metaAsset, error) {
	if m == nil || m.store.DB == nil || len(ids) == 0 || len(ids) > 20 {
		return nil, metastudio.ErrAsset
	}
	rows, err := m.store.DB.Query(ctx, `SELECT a.id,a.account_id,a.user_id,a.membership_id,a.media_asset_id,a.extension,a.digest,a.etag,
        ma.object_key,ma.media_type,ma.content_type,ma.size_bytes,ma.content_hash
        FROM meta_studio_assets a
        JOIN user_accounts ua ON ua.id=a.membership_id AND ua.user_id=a.user_id AND ua.account_id=a.account_id
        JOIN accounts ac ON ac.id=ua.account_id AND ac.is_active JOIN users u ON u.id=ua.user_id AND u.is_active
        JOIN media_assets ma ON ma.account_id=a.account_id AND ma.id=a.media_asset_id AND ma.status='active'
        JOIN storage_objects so ON so.account_id=ma.account_id AND so.object_key=ma.object_key
          AND so.source='meta_studio' AND so.status='active' AND so.size_bytes=ma.size_bytes AND so.content_type=ma.content_type
        WHERE a.id=ANY($1::uuid[]) AND a.account_id=$2 AND a.user_id=$3 AND a.status='ready'`, ids, actor.Account, actor.User)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byID := make(map[uuid.UUID]metaAsset, len(ids))
	for rows.Next() {
		var a metaAsset
		var hash string
		if err = rows.Scan(&a.id, &a.actor.Account, &a.actor.User, &a.membership, &a.mediaID, &a.format.extension, &a.digest, &a.etag,
			&a.key, &a.format.kind, &a.format.mime, &a.size, &hash); err != nil {
			return nil, err
		}
		f, ok := metaFormatFor(a.format.extension)
		a.format.limit = f.limit
		if !ok || !a.valid() || !validMetaETag(a.etag) || hash != a.hash() {
			return nil, metastudio.ErrAsset
		}
		byID[a.id] = a
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return byID, nil
}

func (s *Server) previewMetaAsset(c *fiber.Ctx) error {
	caller := metaCaller(c)
	id, err := uuid.Parse(c.Params("id"))
	if err != nil || id.String() != c.Params("id") || s.storage == nil {
		return c.SendStatus(404)
	}
	if s.metaStudio == nil || s.metaStudio.access == nil {
		return c.SendStatus(404)
	}
	if active, e := s.metaStudio.access(c.Context(), caller.Account); e != nil || !active {
		return c.SendStatus(404)
	}
	assets, err := s.metaStudio.readyMetaAssets(c.Context(), caller.MetaActor, []uuid.UUID{id})
	if err != nil {
		if errors.Is(err, metastudio.ErrAsset) {
			return c.SendStatus(404)
		}
		return metaFailure(c, err)
	}
	a, ok := assets[id]
	if !ok {
		return c.SendStatus(404)
	}
	return s.serveMetaAsset(c, a)
}
func (s *Server) serveMetaAsset(c *fiber.Ctx, a metaAsset) error {
	if !a.valid() || !validMetaETag(a.etag) || s.storage == nil {
		return c.SendStatus(404)
	}
	ctx, stop := context.WithTimeout(c.Context(), 8*time.Second)
	defer stop()
	info, err := s.storage.GetFileInfo(ctx, a.key)
	if err != nil {
		return storageObjectReadError(c, err)
	}
	if info.ETag != a.etag || info.Size != a.size || info.ContentType != a.format.mime {
		return c.SendStatus(404)
	}
	c.Set("Cache-Control", "private, no-store")
	c.Set("Referrer-Policy", "no-referrer")
	c.Set("X-Content-Type-Options", "nosniff")
	c.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	c.Set("Accept-Ranges", "bytes")
	c.Set("Content-Type", a.format.mime)
	c.Set("Content-Disposition", `inline; filename="`+a.file()+`"`)
	quoted := strconv.Quote(info.ETag)
	c.Set("ETag", quoted)
	return s.sendStorageStream(c, a.key, a.size, quoted, info.ETag, info.LastModified)
}
