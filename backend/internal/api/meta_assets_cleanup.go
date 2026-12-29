package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/metastudio"
)

// Only unpublished, never-activated staging records expire. Ready assets
// are permanent private inventory, even when OAuth or membership is revoked.
func (s *Server) startMetaAssetCleanup() {
	if s.storage == nil || s.repos == nil || s.repos.DB() == nil {
		return
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(5 * time.Minute)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				sweep, cancel := context.WithTimeout(ctx, 40*time.Second)
				err := s.cleanupMetaAssets(sweep)
				cancel()
				if err != nil && ctx.Err() == nil {
					log.Printf("[Meta] pending upload cleanup deferred (%T)", err)
				}
			}
		}
	}()
	s.app.Hooks().OnShutdown(func() error { stop(); <-done; return nil })
}

func (s *Server) cleanupMetaAssets(ctx context.Context) error {
	var last error
	for range 10 {
		var id, account uuid.UUID
		err := s.repos.DB().QueryRow(ctx, `WITH due AS (
            SELECT id FROM meta_studio_assets WHERE cleanup_after<=now() AND created_at<now()-interval '1 hour'
              AND status IN ('uploading','deleting') ORDER BY cleanup_after,id LIMIT 1 FOR UPDATE SKIP LOCKED)
            UPDATE meta_studio_assets a SET cleanup_after=now()+interval '20 minutes' FROM due
            WHERE a.id=due.id RETURNING a.id,a.account_id`).Scan(&id, &account)
		if errors.Is(err, pgx.ErrNoRows) {
			return last
		}
		if err != nil {
			return err
		}
		operation, cancel := context.WithTimeout(ctx, 15*time.Second)
		err = s.cleanupMetaAsset(operation, account, id, time.Now())
		cancel()
		if err != nil {
			last = err
		}
	}
	return last
}

// Serialize with reference writers and recovery. A durable tombstone blocks
// new references and promotion while the storage round trip runs outside the
// account-wide lock. Retrying an interrupted deletion follows the same checks.
func (s *Server) fenceMetaAsset(ctx context.Context, account, id uuid.UUID) (metaAsset, error) {
	var a metaAsset
	tx, err := s.repos.DB().Begin(ctx)
	if err != nil {
		return a, err
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(ctx, storageSelfServiceReferenceLock, account); err != nil {
		return a, err
	}
	if err = metaAssetOne(ctx, tx, `UPDATE storage_reference_epochs SET version=version+1 WHERE account_id=$1`, account); err != nil {
		return a, err
	}
	var hash, stage string
	err = tx.QueryRow(ctx, `SELECT a.id,a.account_id,a.user_id,a.media_asset_id,a.extension,a.digest,
        ma.object_key,ma.media_type,ma.content_type,ma.size_bytes,ma.content_hash,a.status
      FROM meta_studio_assets a
       JOIN media_assets ma ON ma.id=a.media_asset_id AND ma.account_id=a.account_id
       JOIN storage_objects so ON so.account_id=ma.account_id AND so.object_key=ma.object_key
      WHERE a.account_id=$1 AND a.id=$2 AND a.created_at<now()-interval '1 hour'
       AND a.etag='' AND a.cleanup_after IS NOT NULL AND so.source='meta_studio' AND so.status=ma.status
       AND so.size_bytes=ma.size_bytes AND so.content_type=ma.content_type
       AND ((a.status='uploading' AND ma.status='meta_upload_pending') OR (a.status='deleting' AND ma.status='deleting'))
       AND NOT EXISTS(SELECT FROM media_assets twin WHERE twin.object_key=ma.object_key AND twin.id<>ma.id)
       AND NOT EXISTS(SELECT FROM storage_media_trash WHERE account_id=$1 AND object_key=ma.object_key)
       AND NOT EXISTS(SELECT FROM storage_removed_references WHERE account_id=$1 AND object_key=ma.object_key)
       AND NOT EXISTS(SELECT FROM storage_upload_ownership WHERE account_id=$1 AND object_key=ma.object_key)
       AND NOT EXISTS(SELECT FROM storage_admin_delete_intents WHERE account_id=$1 AND object_key=ma.object_key)
       FOR UPDATE OF a,ma,so`, account, id).
		Scan(&a.id, &a.actor.Account, &a.actor.User, &a.mediaID, &a.format.extension, &a.digest, &a.key,
			&a.format.kind, &a.format.mime, &a.size, &hash, &stage)
	if err != nil {
		return a, err
	}
	format, ok := metaFormatFor(a.format.extension)
	a.format.limit = format.limit
	if !ok || !a.valid() || a.hash() != hash {
		return a, metastudio.ErrAsset
	}
	refs, err := storageSelfServiceObjectReferences(ctx, tx, account, a.key, s.storage)
	if err != nil {
		return a, err
	}
	if len(refs) != 1 || refs[0].Origin != "private_meta" || refs[0].ID != id.String() {
		return a, metastudio.ErrAsset
	}
	if stage == "uploading" {
		if err = metaAssetOne(ctx, tx, `UPDATE meta_studio_assets SET status='deleting'
            WHERE id=$1 AND account_id=$2 AND status='uploading'`, id, account); err != nil {
			return a, err
		}
		if err = metaAssetOne(ctx, tx, `UPDATE media_assets SET status='deleting',updated_at=now()
            WHERE id=$1 AND account_id=$2 AND object_key=$3 AND status='meta_upload_pending'`, a.mediaID, account, a.key); err != nil {
			return a, err
		}
		if err = metaAssetOne(ctx, tx, `UPDATE storage_objects SET status='deleting',updated_at=now()
            WHERE account_id=$1 AND object_key=$2 AND status='meta_upload_pending' AND source='meta_studio'`, account, a.key); err != nil {
			return a, err
		}
	}
	return a, tx.Commit(ctx)
}

func (s *Server) cleanupMetaAsset(ctx context.Context, account, id uuid.UUID, now time.Time) error {
	a, err := s.fenceMetaAsset(ctx, account, id)
	if err != nil {
		return err
	}
	info, err := s.storage.GetFileInfo(ctx, a.key)
	if err == nil {
		// A timeout may have interrupted attachment before the ETag was
		// recorded. Verify the original digest, age and current ETag instead.
		if info.Size != a.size || info.ContentType != a.format.mime || !validMetaETag(info.ETag) ||
			info.LastModified.IsZero() || info.LastModified.After(now.Add(-30*time.Minute)) {
			return metastudio.ErrAsset
		}
		r, err := s.storage.OpenFileRange(ctx, a.key, 0, a.size, info.ETag)
		if err != nil {
			return err
		}
		h := sha256.New()
		n, err := io.Copy(h, io.LimitReader(r, a.size+1))
		closeErr := r.Close()
		if err != nil || closeErr != nil || n != a.size || !bytes.Equal(h.Sum(nil), a.digest) {
			return metastudio.ErrAsset
		}
		current, err := s.storage.GetFileInfo(ctx, a.key)
		if err != nil || current.ETag != info.ETag || !current.LastModified.Equal(info.LastModified) {
			return metastudio.ErrAsset
		}
		if err = s.storage.DeleteFile(ctx, a.key); err != nil {
			return err
		}
		if _, err = s.storage.GetFileInfo(ctx, a.key); !storageSelfServiceObjectMissing(err) {
			return metastudio.ErrAsset
		}
	} else if !storageSelfServiceObjectMissing(err) {
		return err
	}
	tx, err := s.repos.DB().Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if err = metaAssetOne(ctx, tx, `DELETE FROM meta_studio_assets WHERE account_id=$1 AND id=$2
        AND media_asset_id=$3 AND status='deleting'`, account, id, a.mediaID); err != nil {
		return err
	}
	if err = metaAssetOne(ctx, tx, `UPDATE media_assets SET status='deleted',deleted_at=now(),updated_at=now()
        WHERE account_id=$1 AND id=$2 AND object_key=$3 AND status='deleting'`, account, a.mediaID, a.key); err != nil {
		return err
	}
	if err = metaAssetOne(ctx, tx, `UPDATE storage_objects SET status='deleted',deleted_at=now(),updated_at=now(),next_delete_at=NULL
        WHERE account_id=$1 AND object_key=$2 AND source='meta_studio' AND status='deleting'`, account, a.key); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
