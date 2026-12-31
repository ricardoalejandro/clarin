package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

var (
	ErrAIImage        = errors.New("La imagen no está disponible en esta cuenta. Vuelve a elegirla.")
	ErrAIImageUsed    = errors.New("La imagen aún figura en un borrador o en un agente activo. Retírala de sus fichas antes de quitarla de la biblioteca.")
	ErrAIImageFull    = errors.New("La biblioteca admite 40 imágenes. Retira una que ya no uses.")
	ErrAIImagePending = errors.New("Esta imagen se está guardando. Actualiza la biblioteca en unos segundos.")
)

type AIImage struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Thumbnail []byte    `json:"thumbnail,omitempty"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
	Account   uuid.UUID `json:"-"`
	User      uuid.UUID `json:"-"`
	Asset     uuid.UUID `json:"-"`
	Ext       string    `json:"-"`
	Digest    []byte    `json:"-"`
}

func (a AIImage) Filename() string  { return a.Asset.String() + a.Ext }
func (a AIImage) ObjectKey() string { return a.Account.String() + "/agent-images/" + a.Filename() }
func (a AIImage) MIME() string {
	switch a.Ext {
	case ".jpg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	}
	return ""
}
func (a AIImage) hash() string {
	return "ai-image:" + a.ID.String() + ":" + hex.EncodeToString(a.Digest)
}
func (a AIImage) valid() bool {
	return a.ID != uuid.Nil && a.Account != uuid.Nil && a.User != uuid.Nil && a.ID != a.Asset && a.Asset != uuid.Nil &&
		a.Name != "" && path.Base(a.Name) == a.Name && !strings.ContainsAny(a.Name, "\\\r\n") && utf8.RuneCountInString(a.Name) <= 150 &&
		a.Size > 0 && a.Size <= domain.AIAgentImageBytes && a.MIME() != "" && len(a.Digest) == sha256.Size
}

const aiImageReady = ` FROM ai_agent_images a
 JOIN media_assets ma ON ma.account_id=a.account_id AND ma.id=a.media_asset_id AND ma.status='active' AND ma.media_type='image'
 JOIN storage_objects so ON so.account_id=a.account_id AND so.object_key=ma.object_key AND so.source='ai_agent' AND so.status='active'
 WHERE a.account_id=$1 AND a.status='ready' AND ma.size_bytes=so.size_bytes AND ma.content_type=so.content_type
 AND ma.content_hash='ai-image:'||a.id::text||':'||encode(a.digest,'hex')
 AND ma.object_key=a.account_id::text||'/agent-images/'||a.media_asset_id::text||a.extension`

func checkAgentImages(ctx context.Context, tx pgx.Tx, account uuid.UUID, p domain.AIBotProfile) error {
	ids := make([]uuid.UUID, 0, domain.AIAgentMaxImages)
	for _, a := range p.Articles {
		if a.ImageID != "" {
			id, err := uuid.Parse(a.ImageID)
			if err != nil || id == uuid.Nil {
				return ErrAIImage
			}
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var count int
	if err := tx.QueryRow(ctx, "SELECT count(*)"+aiImageReady+" AND a.id=ANY($2::uuid[])", account, ids).Scan(&count); err != nil {
		return err
	}
	if count != len(ids) {
		return ErrAIImage
	}
	return nil
}

func (r *BotRepository) AIImages(ctx context.Context, actor AIBotActor) ([]AIImage, error) {
	if ok, err := r.CanManageAI(ctx, actor); err != nil {
		return nil, err
	} else if !ok {
		return nil, ErrAIBotDenied
	}
	rows, err := r.db.Query(ctx, "SELECT a.id,a.filename,a.thumbnail,ma.size_bytes,a.created_at"+aiImageReady+" ORDER BY a.created_at DESC,a.id DESC LIMIT $2", actor.Account, domain.AIAgentLibraryLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	images := make([]AIImage, 0)
	for rows.Next() {
		var a AIImage
		if err = rows.Scan(&a.ID, &a.Name, &a.Thumbnail, &a.Size, &a.CreatedAt); err != nil {
			return nil, err
		}
		images = append(images, a)
	}
	return images, rows.Err()
}

// Called for a single model-selected, account-bound id. Do not load the
// original (or any of the other thumbnails) during ordinary text replies.
func (r *BotRepository) AIImage(ctx context.Context, account, id uuid.UUID) (AIImage, error) {
	a := AIImage{Account: account, ID: id}
	var mime string
	err := r.db.QueryRow(ctx, "SELECT a.filename,a.user_id,a.media_asset_id,a.extension,a.digest,ma.size_bytes,a.created_at,ma.content_type"+aiImageReady+" AND a.id=$2", account, id).
		Scan(&a.Name, &a.User, &a.Asset, &a.Ext, &a.Digest, &a.Size, &a.CreatedAt, &mime)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (!a.valid() || mime != a.MIME())) {
		return AIImage{}, ErrAIImage
	}
	return a, err
}

func lockAIImageStorage(ctx context.Context, tx pgx.Tx, account uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(hashtextextended('storage-self-service:'||$1::text,0))`, account)
	return err
}

// aiWrite serializes library mutations with draft saves, activation and key
// rotation. Never keep a transaction open while contacting object storage.
func (r *BotRepository) StageAIImage(ctx context.Context, actor AIBotActor, a AIImage) (image AIImage, existing bool, reserved int64, err error) {
	if !a.valid() || a.Account != actor.Account || a.User != actor.User || len(a.Thumbnail) < 30 || len(a.Thumbnail) > 25000 {
		return image, false, 0, ErrAIImage
	}
	err = r.aiWrite(ctx, actor, func(tx pgx.Tx) error {
		if err := lockAIImageStorage(ctx, tx, actor.Account); err != nil {
			return err
		}
		var state string
		err := tx.QueryRow(ctx, `SELECT a.id,a.filename,a.thumbnail,ma.size_bytes,a.created_at,a.status FROM ai_agent_images a
      JOIN media_assets ma ON ma.account_id=a.account_id AND ma.id=a.media_asset_id WHERE a.account_id=$1 AND a.digest=$2`, actor.Account, a.Digest).
			Scan(&image.ID, &image.Name, &image.Thumbnail, &image.Size, &image.CreatedAt, &state)
		if err == nil {
			if state != "ready" {
				return ErrAIImagePending
			}
			existing = true
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var count int
		err = tx.QueryRow(ctx, `SELECT count(*),coalesce(sum(ma.size_bytes) FILTER(WHERE a.status='uploading' AND a.created_at>now()-interval '3 minutes'),0)
    FROM ai_agent_images a JOIN media_assets ma ON ma.account_id=a.account_id AND ma.id=a.media_asset_id WHERE a.account_id=$1`, actor.Account).Scan(&count, &reserved)
		if err != nil {
			return err
		}
		if count >= domain.AIAgentLibraryLimit {
			return ErrAIImageFull
		}
		if _, err = tx.Exec(ctx, `INSERT INTO media_assets(id,account_id,content_hash,object_key,media_type,content_type,filename,size_bytes,status)
    VALUES($1,$2,$3,$4,'image',$5,$6,$7,'ai_upload_pending')`, a.Asset, a.Account, a.hash(), a.ObjectKey(), a.MIME(), a.Filename(), a.Size); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO storage_objects(account_id,object_key,media_type,content_type,filename,size_bytes,source,status,next_delete_at)
    VALUES($1,$2,'image',$3,$4,$5,'ai_agent','ai_upload_pending',now()+interval '1 hour')`, a.Account, a.ObjectKey(), a.MIME(), a.Filename(), a.Size); err != nil {
			return err
		}
		image = a
		return tx.QueryRow(ctx, `INSERT INTO ai_agent_images(id,account_id,user_id,media_asset_id,filename,extension,digest,thumbnail)
    VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING created_at`, a.ID, a.Account, a.User, a.Asset, a.Name, a.Ext, a.Digest, a.Thumbnail).Scan(&image.CreatedAt)
	})
	return
}

func (r *BotRepository) CommitAIImage(ctx context.Context, actor AIBotActor, a AIImage) error {
	return r.aiWrite(ctx, actor, func(tx pgx.Tx) error {
		if err := lockAIImageStorage(ctx, tx, actor.Account); err != nil {
			return err
		}
		return commitAIImageTx(ctx, tx, actor, a)
	})
}

// Caller holds both the account and library locks. Imports publish the
// entire batch and the destination draft in this same transaction.
func commitAIImageTx(ctx context.Context, tx pgx.Tx, actor AIBotActor, a AIImage) error {
	if !a.valid() || a.Account != actor.Account || a.User != actor.User {
		return ErrAIImage
	}
	if err := aiChanged(tx.Exec(ctx, `UPDATE ai_agent_images SET status='ready',cleanup_after=NULL
    WHERE account_id=$1 AND id=$2 AND user_id=$3 AND media_asset_id=$4 AND digest=$5 AND extension=$6
      AND status='uploading' AND cleanup_after>now()`, a.Account, a.ID, a.User, a.Asset, a.Digest, a.Ext)); err != nil {
		return err
	}
	if err := aiChanged(tx.Exec(ctx, `UPDATE media_assets SET status='active',updated_at=now() WHERE account_id=$1 AND id=$2
   AND object_key=$3 AND content_hash=$4 AND status='ai_upload_pending'`, a.Account, a.Asset, a.ObjectKey(), a.hash())); err != nil {
		return err
	}
	return aiChanged(tx.Exec(ctx, `UPDATE storage_objects SET status='active',next_delete_at=NULL,updated_at=now()
   WHERE account_id=$1 AND object_key=$2 AND source='ai_agent' AND status='ai_upload_pending'`, a.Account, a.ObjectKey()))
}

// Release a library reference only. Existing chats and inventory still
// reference their original bytes. The verified uploader can review unused
// files later under the normal retention and reference checks in Storage.
func (r *BotRepository) RemoveAIImage(ctx context.Context, actor AIBotActor, id uuid.UUID) error {
	return r.aiWrite(ctx, actor, func(tx pgx.Tx) error {
		if err := lockAIImageStorage(ctx, tx, actor.Account); err != nil {
			return err
		}
		var inUse bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM (
    SELECT profile FROM ai_bots WHERE account_id=$1 UNION ALL
    SELECT profile FROM ai_bot_publications WHERE account_id=$1 AND active
  ) profiles WHERE (profile->'articles') @> jsonb_build_array(jsonb_build_object('image_id',$2::text)))`, actor.Account, id.String()).Scan(&inUse); err != nil {
			return err
		}
		if inUse {
			return ErrAIImageUsed
		}
		var name, key string
		var owner uuid.UUID
		if err := tx.QueryRow(ctx, `DELETE FROM ai_agent_images a USING media_assets ma
    WHERE a.account_id=$1 AND a.id=$2 AND a.status='ready' AND ma.id=a.media_asset_id AND ma.account_id=a.account_id AND ma.status='active'
    RETURNING a.user_id,a.filename,ma.object_key`, actor.Account, id).Scan(&owner, &name, &key); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrAIImage
			}
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO storage_upload_ownership(account_id,object_key,actor_id,provenance_verified,state,filename)
   SELECT $1,$2,$3,true,'active',$4 WHERE EXISTS(SELECT FROM users WHERE id=$3)
     AND NOT EXISTS(SELECT FROM messages WHERE account_id=$1 AND media_asset_id=(SELECT id FROM media_assets WHERE account_id=$1 AND object_key=$2) AND NOT coalesce(media_deleted,false))
   ON CONFLICT DO NOTHING`, actor.Account, key, owner, name)
		return err
	})
}

// Expired staging rows never become ready. Only the cleanup pass may
// discard an expired, never-published object. The caller also uses this
// before the first write, when a quota admission has been denied.
func (r *BotRepository) DiscardStagedAIImage(ctx context.Context, a AIImage) error {
	if !a.valid() {
		return ErrAIImage
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if err = lockAIImageStorage(ctx, tx, a.Account); err != nil {
		return err
	}
	if err = aiChanged(tx.Exec(ctx, `DELETE FROM ai_agent_images WHERE account_id=$1 AND id=$2 AND media_asset_id=$3 AND status='uploading' AND digest=$4`, a.Account, a.ID, a.Asset, a.Digest)); err != nil {
		return err
	}
	if err = aiChanged(tx.Exec(ctx, `DELETE FROM media_assets WHERE account_id=$1 AND id=$2 AND content_hash=$3 AND object_key=$4 AND status='ai_upload_pending'`, a.Account, a.Asset, a.hash(), a.ObjectKey())); err != nil {
		return err
	}
	if err = aiChanged(tx.Exec(ctx, `DELETE FROM storage_objects WHERE account_id=$1 AND object_key=$2 AND source='ai_agent' AND status='ai_upload_pending'`, a.Account, a.ObjectKey())); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *BotRepository) ExpiredAIImages(ctx context.Context) ([]AIImage, error) {
	rows, err := r.db.Query(ctx, `SELECT a.account_id,a.id,a.user_id,a.filename,a.media_asset_id,a.extension,a.digest,ma.size_bytes,ma.object_key,ma.content_hash
   FROM ai_agent_images a JOIN media_assets ma ON ma.account_id=a.account_id AND ma.id=a.media_asset_id AND ma.status='ai_upload_pending'
   JOIN storage_objects so ON so.account_id=a.account_id AND so.object_key=ma.object_key AND so.source='ai_agent' AND so.status='ai_upload_pending'
   WHERE a.status='uploading' AND a.cleanup_after<=now() ORDER BY a.cleanup_after,a.id LIMIT 5`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var images []AIImage
	for rows.Next() {
		var a AIImage
		var key, hash string
		if err = rows.Scan(&a.Account, &a.ID, &a.User, &a.Name, &a.Asset, &a.Ext, &a.Digest, &a.Size, &key, &hash); err != nil {
			return nil, err
		}
		if a.valid() && key == a.ObjectKey() && hash == a.hash() {
			images = append(images, a)
		}
	}
	return images, rows.Err()
}
