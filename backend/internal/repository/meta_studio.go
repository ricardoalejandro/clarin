package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/whatsappcloud"
)

var ErrMetaConflict = errors.New("La operación cambió o ya no está disponible. Actualiza para ver su estado.")

type MetaActor struct {
	Account, User uuid.UUID
	Membership    uuid.UUID
	Session       string
}
type MetaStore struct {
	DB     *pgxpool.Pool
	Cipher *whatsappcloud.TokenCipher
}
type MetaConnection struct {
	Provider  string     `json:"provider"`
	Type      string     `json:"connection_type"`
	Version   uuid.UUID  `json:"generation"`
	CanWrite  bool       `json:"can_write"`
	Expires   *time.Time `json:"expires_at,omitempty"`
	Connected time.Time  `json:"connected_at"`
	Updated   time.Time  `json:"updated_at"`
	Secret    []byte     `json:"-"`
	Catalog   []byte     `json:"-"`
}
type MetaLogin struct {
	MetaActor
	ID          uuid.UUID
	Provider    string
	Login, Code []byte
}

func (a MetaActor) aad(purpose string, key uuid.UUID) []byte {
	return []byte(strings.Join([]string{"clarin-meta", "1", a.Account.String(), a.User.String(), purpose, key.String()}, ":"))
}
func (r MetaStore) Seal(a MetaActor, purpose string, key uuid.UUID, data string) ([]byte, error) {
	return r.Cipher.Seal(data, a.aad(purpose, key))
}
func (r MetaStore) Open(a MetaActor, purpose string, key uuid.UUID, data []byte) (string, error) {
	return r.Cipher.Open(data, a.aad(purpose, key))
}

// Re-evaluated when a scheduled job runs, including for sessions that are
// no longer open. No authorization is inferred from an unrelated account.
func (r MetaStore) Rights(ctx context.Context, a MetaActor) (canUse, canPublish bool, err error) {
	id, use, publish, err := r.Membership(ctx, a)
	if a.Membership != uuid.Nil && a.Membership != id {
		return false, false, err
	}
	return use, publish, err
}

func (r MetaStore) Membership(ctx context.Context, a MetaActor) (id uuid.UUID, canUse, canPublish bool, err error) {
	err = r.DB.QueryRow(ctx, `WITH actor AS (
 SELECT ua.id, (ua.role IN ('admin','super_admin') OR '*'=ANY(coalesce(ro.permissions,'{}'))) privileged,coalesce(ro.permissions,'{}') perms
 FROM user_accounts ua JOIN accounts a ON a.id=ua.account_id AND a.is_active
 JOIN users u ON u.id=ua.user_id AND u.is_active LEFT JOIN roles ro ON ro.id=ua.role_id
 WHERE ua.account_id=$1 AND ua.user_id=$2)
 SELECT id, privileged OR 'meta'=ANY(perms), privileged OR ('meta'=ANY(perms) AND 'meta.publish'=ANY(perms)) FROM actor`, a.Account, a.User).Scan(&id, &canUse, &canPublish)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return
}
func oneMetaRow(tag pgconn.CommandTag, err error) error {
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrMetaConflict
	}
	return nil
}
func (r MetaStore) StartLogin(ctx context.Context, a MetaActor, provider, nonceHash, login string) error {
	id := uuid.New()
	sealed, err := r.Seal(a, "login:"+provider, id, login)
	if err != nil {
		return err
	}
	return oneMetaRow(r.DB.Exec(ctx, `INSERT INTO meta_studio_logins(id,user_id,account_id,provider,session_hash,nonce_hash,sealed_login)
 SELECT $1,user_id,account_id,$4,$5,$6,$7 FROM user_accounts WHERE id=$8 AND user_id=$2 AND account_id=$3
 ON CONFLICT(account_id,user_id,provider,session_hash) DO UPDATE SET id=excluded.id,nonce_hash=excluded.nonce_hash,
 sealed_login=excluded.sealed_login,sealed_code=NULL,expires_at=excluded.expires_at`, id, a.User, a.Account, provider, a.Session, nonceHash, sealed, a.Membership))
}
func (r MetaStore) ReceiveCode(ctx context.Context, stateHash, receiptHash, code string) error {
	var login MetaLogin
	err := r.DB.QueryRow(ctx, `SELECT id,account_id,user_id,provider FROM meta_studio_logins
 WHERE nonce_hash=$1 AND sealed_code IS NULL AND expires_at>now()`, stateHash).Scan(&login.ID, &login.Account, &login.User, &login.Provider)
	if err != nil {
		return err
	}
	sealed, err := r.Seal(login.MetaActor, "code:"+login.Provider, login.ID, code)
	if err != nil {
		return err
	}
	return oneMetaRow(r.DB.Exec(ctx, `UPDATE meta_studio_logins SET sealed_code=$1,nonce_hash=$2,expires_at=LEAST(expires_at,now()+interval '2 minutes')
 WHERE id=$3 AND nonce_hash=$4 AND expires_at>now() AND sealed_code IS NULL`, sealed, receiptHash, login.ID, stateHash))
}

func (r MetaStore) TakeLogin(ctx context.Context, a MetaActor, receiptHash string) (MetaLogin, error) {
	login := MetaLogin{MetaActor: a}
	err := r.DB.QueryRow(ctx, `DELETE FROM meta_studio_logins WHERE user_id=$1 AND account_id=$2 AND session_hash=$3 AND nonce_hash=$4
 AND expires_at>now() AND sealed_code IS NOT NULL RETURNING id,provider,sealed_login,sealed_code`, a.User, a.Account, a.Session, receiptHash).
		Scan(&login.ID, &login.Provider, &login.Login, &login.Code)
	return login, err
}

func (r MetaStore) Connections(ctx context.Context, a MetaActor) ([]MetaConnection, error) {
	rows, err := r.DB.Query(ctx, `SELECT provider,connection_type,generation,can_write,expires_at,connected_at,updated_at
 FROM meta_studio_connections WHERE account_id=$1 AND user_id=$2 ORDER BY provider`, a.Account, a.User)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (MetaConnection, error) {
		var c MetaConnection
		err := row.Scan(&c.Provider, &c.Type, &c.Version, &c.CanWrite, &c.Expires, &c.Connected, &c.Updated)
		return c, err
	})
}

func (r MetaStore) Connection(ctx context.Context, a MetaActor, provider string) (MetaConnection, error) {
	c := MetaConnection{Provider: provider}
	err := r.DB.QueryRow(ctx, `SELECT connection_type,generation,can_write,expires_at,connected_at,updated_at,secret,catalog
 FROM meta_studio_connections WHERE account_id=$1 AND user_id=$2 AND provider=$3 AND (expires_at IS NULL OR expires_at>now()+interval '1 minute')`,
		a.Account, a.User, provider).Scan(&c.Type, &c.Version, &c.CanWrite, &c.Expires, &c.Connected, &c.Updated, &c.Secret, &c.Catalog)
	return c, err
}

// Changing credentials cancels all pending writes that relied on the old
// grant. Known in-flight requests cannot be cancelled on the provider.
func (r MetaStore) Replace(ctx context.Context, a MetaActor, provider string, expected uuid.UUID, next *MetaConnection) error {
	tx, err := r.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "meta:"+a.Account.String()+":"+a.User.String()+":"+provider); err != nil {
		return err
	}
	// User/account IDs can be used again after re-invitation. Lock the
	// original membership before saving a new authorization.
	var membership uuid.UUID
	err = tx.QueryRow(ctx, `SELECT id FROM user_accounts WHERE account_id=$1 AND user_id=$2 AND id=$3 FOR SHARE`,
		a.Account, a.User, a.Membership).Scan(&membership)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrMetaConflict
	}
	if err != nil {
		return err
	}
	var current uuid.UUID
	err = tx.QueryRow(ctx, `SELECT generation FROM meta_studio_connections WHERE account_id=$1 AND user_id=$2 AND provider=$3 FOR UPDATE`, a.Account, a.User, provider).Scan(&current)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if current != expected {
		return ErrMetaConflict
	}
	if _, err = tx.Exec(ctx, `DELETE FROM meta_studio_logins WHERE user_id=$1 AND account_id=$2 AND provider=$3`, a.User, a.Account, provider); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM meta_studio_connections WHERE account_id=$1 AND user_id=$2 AND provider=$3`, a.Account, a.User, provider); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE meta_studio_operations SET state=CASE WHEN awaiting_confirmation THEN 'unknown' ELSE 'cancelled' END,
 feedback=CASE WHEN awaiting_confirmation THEN 'Meta ya recibió el envío. Verifica la publicación antes de repetirla.' ELSE 'Cambió la autorización de Meta.' END,
 progress=NULL,awaiting_confirmation=false,updated_at=now(),revision=revision+1
 WHERE account_id=$1 AND user_id=$2 AND provider=$3 AND state IN ('review','scheduled','queued','waiting')`, a.Account, a.User, provider); err != nil {
		return err
	}
	if next != nil {
		if next.Provider != provider || next.Version == uuid.Nil {
			return ErrMetaConflict
		}
		_, err = tx.Exec(ctx, `INSERT INTO meta_studio_connections(account_id,user_id,provider,generation,connection_type,secret,catalog,can_write,expires_at)
  VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, a.Account, a.User, provider, next.Version, next.Type, next.Secret, next.Catalog, next.CanWrite, next.Expires)
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (r MetaStore) Refresh(ctx context.Context, a MetaActor, c MetaConnection) error {
	return oneMetaRow(r.DB.Exec(ctx, `UPDATE meta_studio_connections SET catalog=$5,updated_at=now()
  WHERE account_id=$1 AND user_id=$2 AND provider=$3 AND generation=$4`, a.Account, a.User, c.Provider, c.Version, c.Catalog))
}

type MetaOperation struct {
	Actor                     MetaActor  `json:"-"`
	ID                        uuid.UUID  `json:"id"`
	Revision                  int64      `json:"revision"`
	Provider                  string     `json:"provider"`
	Action                    string     `json:"action"`
	Title                     string     `json:"title"`
	PlanID                    *uuid.UUID `json:"plan_id,omitempty"`
	Mode                      string     `json:"mode"`
	State                     string     `json:"state"`
	ScheduledAt               *time.Time `json:"scheduled_at,omitempty"`
	ApprovedAt                *time.Time `json:"approved_at,omitempty"`
	ReviewUntil               *time.Time `json:"review_until,omitempty"`
	Updated                   time.Time  `json:"updated_at"`
	Created                   time.Time  `json:"created_at"`
	AwaitingConfirmation      bool       `json:"awaiting_confirmation,omitempty"`
	Feedback                  string     `json:"feedback,omitempty"`
	Generation                *uuid.UUID `json:"-"`
	sealedTitle               []byte
	Content, Progress, Result []byte    `json:"-"`
	Lease                     uuid.UUID `json:"-"`
	Steps                     int       `json:"-"`
}

const opColumns = `id,revision,provider,action,title,mode,state,scheduled_at,approved_at,review_until,updated_at,created_at,feedback,awaiting_confirmation,plan_id`

func (o *MetaOperation) fields() []any {
	return []any{&o.ID, &o.Revision, &o.Provider, &o.Action, &o.sealedTitle, &o.Mode, &o.State, &o.ScheduledAt, &o.ApprovedAt, &o.ReviewUntil, &o.Updated, &o.Created, &o.Feedback, &o.AwaitingConfirmation, &o.PlanID}
}

// The title often starts with the caption. Encrypt it independently to
// list operations without reading or decrypting entire private drafts.
func (r MetaStore) withTitle(a MetaActor, o MetaOperation, err error) (MetaOperation, error) {
	if err != nil {
		return o, err
	}
	title, e := r.Open(a, "title", o.ID, o.sealedTitle)
	if e != nil {
		title = "Título no disponible"
	}
	o.Title = title
	return o, nil
}

func (r MetaStore) Operations(ctx context.Context, a MetaActor, limit int, before time.Time, id uuid.UUID) ([]MetaOperation, error) {
	rows, err := r.DB.Query(ctx, `SELECT `+opColumns+` FROM meta_studio_operations WHERE account_id=$1 AND user_id=$2
 AND (updated_at,id)<($3::timestamptz,$4) ORDER BY updated_at DESC,id DESC LIMIT $5`, a.Account, a.User, before, id, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (MetaOperation, error) {
		var o MetaOperation
		err := row.Scan(o.fields()...)
		return r.withTitle(a, o, err)
	})
}

// Scheduled posts need their own ordering: a busy account may have
// hundreds of newer drafts updated after the next scheduled publication.
func (r MetaStore) Agenda(ctx context.Context, a MetaActor, from, until, after time.Time, id uuid.UUID, limit int) ([]MetaOperation, error) {
	rows, err := r.DB.Query(ctx, `SELECT `+opColumns+` FROM meta_studio_operations WHERE account_id=$1 AND user_id=$2 AND state='scheduled'
 AND scheduled_at>=$3 AND scheduled_at<$4 AND (scheduled_at,id)>($5::timestamptz,$6)
 ORDER BY scheduled_at,id LIMIT $7`, a.Account, a.User, from, until, after, id, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (MetaOperation, error) {
		var o MetaOperation
		err := row.Scan(o.fields()...)
		return r.withTitle(a, o, err)
	})
}

func (r MetaStore) Operation(ctx context.Context, a MetaActor, id uuid.UUID) (MetaOperation, error) {
	o := MetaOperation{Actor: a}
	err := r.DB.QueryRow(ctx, `SELECT `+opColumns+`,generation,content,result FROM meta_studio_operations
 WHERE account_id=$1 AND user_id=$2 AND id=$3`, a.Account, a.User, id).Scan(append(o.fields(), &o.Generation, &o.Content, &o.Result)...)
	return r.withTitle(a, o, err)
}

func (r MetaStore) Save(ctx context.Context, o MetaOperation) (MetaOperation, error) {
	if o.State != "draft" && o.State != "review" {
		return o, ErrMetaConflict
	}
	a := o.Actor
	title, e := r.Seal(a, "title", o.ID, o.Title)
	if e != nil {
		return o, e
	}
	args := []any{o.ID, a.Account, a.User, o.Provider, o.Action, title, o.Mode, o.State, o.Generation, o.Content, o.ScheduledAt, a.Session}
	sql := `INSERT INTO meta_studio_operations
 (id,account_id,user_id,provider,action,title,mode,state,generation,content,scheduled_at,review_session,review_until)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,CASE WHEN $8='review' THEN now()+interval '10 minutes' END)
 ON CONFLICT(id) DO NOTHING`
	if o.Revision > 0 {
		args = append(args, o.Revision)
		sql = `UPDATE meta_studio_operations SET provider=$4,action=$5,title=$6,mode=$7,state=$8,generation=$9,content=$10,scheduled_at=$11,
  review_session=$12,review_until=CASE WHEN $8='review' THEN now()+interval '10 minutes' END,updated_at=now(),revision=revision+1
  WHERE id=$1 AND account_id=$2 AND user_id=$3 AND revision=$13 AND state IN ('review','draft')`
	}
	err := r.DB.QueryRow(ctx, sql+` RETURNING `+opColumns, args...).Scan(o.fields()...)
	if errors.Is(err, pgx.ErrNoRows) {
		return o, ErrMetaConflict
	}
	return o, err
}
func (r MetaStore) Confirm(ctx context.Context, a MetaActor, id uuid.UUID, revision int64, minimumValidity time.Duration) (MetaOperation, error) {
	o := MetaOperation{Actor: a}
	err := r.DB.QueryRow(ctx, `UPDATE meta_studio_operations o SET state=CASE WHEN scheduled_at IS NULL THEN 'queued' ELSE 'scheduled' END,
 revision=revision+1,updated_at=now(),approved_at=now(),due_at=coalesce(scheduled_at,now())
 WHERE account_id=$1 AND user_id=$2 AND id=$3 AND revision=$4 AND review_session=$5
 AND state='review' AND review_until>now() AND (scheduled_at IS NULL OR scheduled_at>now())
 AND EXISTS(SELECT FROM meta_studio_connections c WHERE c.account_id=o.account_id AND c.user_id=o.user_id AND c.provider=o.provider
   AND c.generation=o.generation AND c.can_write AND (c.expires_at IS NULL OR c.expires_at>coalesce(o.scheduled_at,now())+$6::bigint*interval '1 second'))
 RETURNING `+opColumns, a.Account, a.User, id, revision, a.Session, int64(max(minimumValidity, time.Minute)/time.Second)).Scan(o.fields()...)
	if errors.Is(err, pgx.ErrNoRows) {
		return o, ErrMetaConflict
	}
	return r.withTitle(a, o, err)
}
func (r MetaStore) Cancel(ctx context.Context, a MetaActor, id uuid.UUID, revision int64) error {
	return oneMetaRow(r.DB.Exec(ctx, `UPDATE meta_studio_operations SET revision=revision+1,updated_at=now(),state='cancelled',progress=NULL
 WHERE account_id=$1 AND user_id=$2 AND id=$3 AND revision=$4 AND NOT awaiting_confirmation AND state IN ('draft','review','queued','scheduled','waiting')`, a.Account, a.User, id, revision))
}

func (r MetaStore) Claim(ctx context.Context) (MetaOperation, error) {
	var o MetaOperation
	err := r.DB.QueryRow(ctx, `WITH next AS (
 SELECT id FROM meta_studio_operations WHERE state IN ('queued','scheduled','waiting') AND due_at<=now()
 ORDER BY due_at,id LIMIT 1 FOR UPDATE SKIP LOCKED), claimed AS (
 UPDATE meta_studio_operations o SET state='running',lease=gen_random_uuid(),steps=steps+1,updated_at=now(),revision=revision+1
 FROM next n WHERE o.id=n.id RETURNING o.*)
 SELECT `+opColumns+`,account_id,user_id,generation,content,progress,lease,steps FROM claimed`).
		Scan(append(o.fields(), &o.Actor.Account, &o.Actor.User, &o.Generation, &o.Content, &o.Progress, &o.Lease, &o.Steps)...)
	return o, err
}

// MayWrite checks the exact authorization and current worker lease at the
// final dispatch boundary. No SQL transaction is kept open across HTTP.
func (r MetaStore) MayWrite(ctx context.Context, o MetaOperation) bool {
	var ok bool
	err := r.DB.QueryRow(ctx, `SELECT EXISTS (SELECT FROM meta_studio_operations o
 JOIN meta_studio_connections c USING(account_id,user_id,provider,generation)
 WHERE o.account_id=$1 AND o.user_id=$2 AND o.id=$3 AND o.provider=$4 AND o.generation=$5
   AND o.lease=$6 AND o.state='running' AND o.updated_at>now()-interval '4 minutes'
   AND c.can_write AND (c.expires_at IS NULL OR c.expires_at>now()+interval '1 minute'))`,
		o.Actor.Account, o.Actor.User, o.ID, o.Provider, o.Generation, o.Lease).Scan(&ok)
	return err == nil && ok
}

func (r MetaStore) Finish(ctx context.Context, o MetaOperation, wait time.Duration) error {
	if o.State != "completed" && o.State != "unknown" && o.State != "failed" && o.State != "waiting" {
		return ErrMetaConflict
	}
	return oneMetaRow(r.DB.Exec(ctx, `UPDATE meta_studio_operations SET state=$5,feedback=$6,progress=$7,result=$8,lease=NULL,awaiting_confirmation=$10,
 revision=revision+1,due_at=CASE WHEN $5='waiting' THEN now()+$9::bigint*interval '1 second' END,updated_at=now()
 WHERE account_id=$1 AND user_id=$2 AND id=$3 AND state='running' AND lease=$4`,
		o.Actor.Account, o.Actor.User, o.ID, o.Lease, o.State, o.Feedback, o.Progress, o.Result, max(1, int64(wait.Seconds())), o.AwaitingConfirmation && o.State == "waiting"))
}

// Never put an interrupted external write back in the queue. Check its
// result in Meta before issuing a different, explicitly reviewed operation.
func (r MetaStore) Maintain(ctx context.Context) error {
	if _, err := r.DB.Exec(ctx, `DELETE FROM meta_studio_logins WHERE expires_at<=now()`); err != nil {
		return err
	}
	_, err := r.DB.Exec(ctx, `UPDATE meta_studio_operations SET state='unknown',awaiting_confirmation=false,updated_at=now(),revision=revision+1,lease=NULL,progress=NULL,
 feedback='No se confirmó el resultado. Verifica el estado en Meta antes de continuar.'
 WHERE state='running' AND updated_at<now()-interval '4 minutes'`)
	return err
}
