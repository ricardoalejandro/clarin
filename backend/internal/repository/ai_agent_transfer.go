package repository

import (
	"bytes"
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

var ErrAICatalogUnavailable = errors.New("La plantilla dejó de estar disponible. Puedes empezar en blanco o importar un archivo.")

type AIDraftTarget struct {
	BotID       uuid.UUID `json:"bot_id,omitempty"`
	Revision    int64     `json:"revision"`
	KeyRevision int64     `json:"key_revision"`
}

// Estimate the amount of new data without staging anything during preview.
// StageAIImage and the upload reservation remain authoritative at commit.
func (r *BotRepository) AIImportSpace(ctx context.Context, actor AIBotActor, images []AIImage) (int64, error) {
	if ok, err := r.CanManageAI(ctx, actor); err != nil {
		return 0, err
	} else if !ok {
		return 0, ErrAIBotDenied
	}
	rows, err := r.db.Query(ctx, `SELECT digest,status FROM ai_agent_images WHERE account_id=$1`, actor.Account)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var size int64
	count := len(images)
	for _, a := range images {
		size += a.Size
	}
	for rows.Next() {
		var digest []byte
		var status string
		if err := rows.Scan(&digest, &status); err != nil {
			return 0, err
		}
		count++
		for _, a := range images {
			if bytes.Equal(a.Digest, digest) {
				if status != "ready" {
					return 0, ErrAIImagePending
				}
				size -= a.Size
				count--
				break
			}
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if count > domain.AIAgentLibraryLimit {
		return 0, ErrAIImageFull
	}
	return size, nil
}

// Expire only this attempt's never-committed object. An ambiguous COMMIT
// must never cause a ready object to be deleted, even after client timeout.
func (r *BotRepository) ExpireAIImportImage(ctx context.Context, image AIImage) bool {
	if !image.valid() {
		return false
	}
	return aiChanged(r.db.Exec(ctx, `UPDATE ai_agent_images SET cleanup_after=now()
		WHERE account_id=$1 AND id=$2 AND media_asset_id=$3 AND digest=$4 AND status='uploading'`,
		image.Account, image.ID, image.Asset, image.Digest)) == nil
}

type AIDraftImport struct {
	Target        AIDraftTarget
	Operation     uuid.UUID
	Fingerprint   string
	ExternalCopy  bool
	ExternalVoice bool
	// Set only by the internal catalog endpoint. File copies carry no
	// catalog entitlement or lineage, even when they include the voice.
	Template     string
	SourceRows   map[string]string
	Staged       []AIImage
	StorageLimit int64
}

type AIDraftState struct {
	Profile        domain.AIBotProfile
	ReplayID       uuid.UUID
	StorageLimit   int64
	CatalogEnabled bool
}

type aiDraftReader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func (r *BotRepository) AICatalog(ctx context.Context, actor AIBotActor) (enabled bool, keyRevision int64, err error) {
	err = r.db.QueryRow(ctx, `SELECT a.ai_nueva_acropolis_enabled,coalesce(k.revision,0)
		FROM (`+aiBotAdminSQL+` AND ua.account_id=$1 AND ua.user_id=$2) manager
		JOIN accounts a ON a.id=manager.account_id
		LEFT JOIN ai_bot_credentials k ON k.account_id=a.id`, actor.Account, actor.User).Scan(&enabled, &keyRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrAIBotDenied
	}
	return
}

// Only the local origin map is used to distinguish an edited instruction
// from an unrelated addition. File copies have no catalog origin.
func (r *BotRepository) AICatalogRows(ctx context.Context, actor AIBotActor, bot uuid.UUID, revision int64) (map[string]string, error) {
	var ids map[string]string
	err := r.db.QueryRow(ctx, `SELECT coalesce(i.source_rows,'{}'::jsonb)
		FROM (`+aiBotAdminSQL+` AND ua.account_id=$1 AND ua.user_id=$2) manager
		JOIN accounts a ON a.id=manager.account_id AND a.ai_nueva_acropolis_enabled
		JOIN ai_bots b ON b.account_id=a.id AND b.id=$3 AND b.revision=$4
		LEFT JOIN ai_agent_imports i ON i.account_id=b.account_id AND i.bot_id=b.id AND i.template<>''
		WHERE coalesce(b.profile->>'voice','')<>''`, actor.Account, actor.User, bot, revision).Scan(&ids)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrAIBotConflict
	}
	return ids, err
}

func (r *BotRepository) AIImportTarget(ctx context.Context, actor AIBotActor, in AIDraftImport) (AIDraftState, error) {
	return aiDraftState(ctx, r.db, actor, in)
}

// Read exactly the requested draft. Never return the identity of a bot for
// someone else's operation, or accept a receipt for a different selection.
func aiDraftState(ctx context.Context, q aiDraftReader, actor AIBotActor, in AIDraftImport) (AIDraftState, error) {
	var state AIDraftState
	var enabled bool
	var revision, keyRevision, receiptRevision, currentRevision int64
	var receiptID, receiptUser uuid.UUID
	var receiptHash string
	var total int
	t := in.Target
	err := q.QueryRow(ctx, `SELECT a.ai_nueva_acropolis_enabled,coalesce(a.storage_limit_bytes,0),coalesce(k.revision,0),
		coalesce(b.revision,0),coalesce(b.profile,'{}'::jsonb),
		(SELECT count(*) FROM ai_bots WHERE account_id=a.id),
		coalesce(i.bot_id,$5),coalesce(i.user_id,$5),coalesce(i.fingerprint,''),coalesce(i.revision,0),coalesce(saved.revision,0)
		FROM (`+aiBotAdminSQL+` AND ua.account_id=$1 AND ua.user_id=$2) manager
		JOIN accounts a ON a.id=manager.account_id
		LEFT JOIN ai_bot_credentials k ON k.account_id=a.id
		LEFT JOIN ai_bots b ON b.account_id=a.id AND b.id=$3
		LEFT JOIN ai_agent_imports i ON i.account_id=a.id AND i.operation_id=$4
		LEFT JOIN ai_bots saved ON saved.account_id=i.account_id AND saved.id=i.bot_id`,
		actor.Account, actor.User, t.BotID, in.Operation, uuid.Nil).Scan(&enabled, &state.StorageLimit, &keyRevision, &revision, &state.Profile, &total, &receiptID, &receiptUser, &receiptHash, &receiptRevision, &currentRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		return AIDraftState{}, ErrAIBotDenied
	}
	if err != nil {
		return AIDraftState{}, err
	}
	state.CatalogEnabled = enabled
	if in.ExternalCopy && (t.BotID != uuid.Nil || in.Template != "" || len(in.SourceRows) != 0) {
		return AIDraftState{}, ErrAIBotConflict
	}
	if (in.ExternalVoice && (!in.ExternalCopy || !enabled)) || (in.Template != "" && (!enabled || in.Template != domain.AcroVoiceID)) {
		return AIDraftState{}, ErrAICatalogUnavailable
	}
	if t.KeyRevision != keyRevision {
		return AIDraftState{}, ErrAIBotConflict
	}
	if receiptID != uuid.Nil {
		if in.Operation == uuid.Nil || in.Fingerprint != receiptHash || actor.User != receiptUser || currentRevision != receiptRevision {
			return AIDraftState{}, ErrAIBotConflict
		}
		return AIDraftState{ReplayID: receiptID}, nil
	}
	if revision != t.Revision || (t.BotID == uuid.Nil) != (t.Revision == 0) {
		return AIDraftState{}, ErrAIBotConflict
	}
	if t.BotID == uuid.Nil && total >= domain.AIBotMaxBots {
		return AIDraftState{}, ErrAIBotCount
	}
	return state, nil
}

// ImportAIDraft never modifies a publication, key, line, or activation. The
// caller constructs the complete draft using a checked, signed selection.
// Recheck that exact baseline while holding the same locks as SaveAIProfile.
func (r *BotRepository) ImportAIDraft(ctx context.Context, actor AIBotActor, in AIDraftImport, p domain.AIBotProfile) (uuid.UUID, error) {
	if in.Operation == uuid.Nil || len(in.Fingerprint) != 64 || len(in.Staged) > domain.AIAgentMaxImages || p.Validate(false) != nil {
		return uuid.Nil, ErrAIBotConflict
	}
	if in.Template != "" && (in.Target.BotID != uuid.Nil || in.Template != p.Voice) {
		return uuid.Nil, ErrAIBotConflict
	}
	if in.ExternalCopy && in.ExternalVoice != (p.Voice != "") {
		return uuid.Nil, ErrAIBotConflict
	}
	if in.SourceRows == nil {
		in.SourceRows = map[string]string{}
	}
	id := in.Target.BotID
	err := r.aiWrite(ctx, actor, func(tx pgx.Tx) error {
		state, err := aiDraftState(ctx, tx, actor, in)
		if err != nil {
			return err
		}
		if state.ReplayID != uuid.Nil {
			id = state.ReplayID
			return nil
		}
		if len(in.Staged) > 0 {
			if state.StorageLimit != in.StorageLimit {
				return ErrAIBotConflict
			}
			if err := lockAIImageStorage(ctx, tx, actor.Account); err != nil {
				return err
			}
			for _, image := range in.Staged {
				if err := commitAIImageTx(ctx, tx, actor, image); err != nil {
					return err
				}
			}
		}
		if err := checkAgentEvents(ctx, tx, actor.Account, p.EventIDs); err != nil {
			return err
		}
		if err := checkAgentImages(ctx, tx, actor.Account, p); err != nil {
			return err
		}
		revision := in.Target.Revision + 1
		if id == uuid.Nil {
			id = uuid.New()
			_, err = tx.Exec(ctx, `INSERT INTO ai_bots(account_id,id,profile,updated_by) VALUES($1,$2,$3,$4)`, actor.Account, id, p, actor.User)
		} else if p.Equal(state.Profile) {
			// Reimporting the same voice or adding only library items does
			// not change the draft. Do not invalidate a genuine test result.
			revision = in.Target.Revision
		} else {
			err = aiChanged(tx.Exec(ctx, `UPDATE ai_bots SET profile=profile || $4::jsonb,
				revision=revision+1,updated_by=$5,updated_at=now(),
				tested_revision=NULL,tested_key_revision=NULL,tested_model=NULL
				WHERE account_id=$1 AND id=$2 AND revision=$3`, actor.Account, id, in.Target.Revision, p, actor.User))
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO ai_agent_imports(account_id,operation_id,user_id,bot_id,revision,fingerprint,template,source_rows)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, actor.Account, in.Operation, actor.User, id, revision, in.Fingerprint, in.Template, in.SourceRows)
		return err
	})
	if err != nil {
		return uuid.Nil, err
	}
	return id, nil
}
