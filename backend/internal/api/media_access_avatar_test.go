package api

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/service"
)

func TestOrdinaryContactAvatarScopeAndFailures(t *testing.T) {
	ctx := context.Background()
	account := uuid.New()
	key := account.String() + "/avatars/contact.jpg"
	reader := &service.JWTClaims{AccountID: account, Permissions: []string{domain.PermContacts}}
	for name, tc := range map[string]struct {
		claims *service.JWTClaims
		key    string
	}{
		"no identity":     {nil, key},
		"chats only":      {&service.JWTClaims{AccountID: account, Permissions: []string{domain.PermChats}}, key},
		"another account": {&service.JWTClaims{AccountID: uuid.New(), Role: "admin"}, key},
		"private avatar":  {reader, account.String() + "/_private/avatars/contact.jpg"},
		"different path":  {reader, account.String() + "/uploads/avatars/contact.jpg"},
	} {
		// No database call is permitted for ineligible requests.
		if ok, err := ordinaryContactAvatarAllowed(ctx, nil, tc.claims, tc.key); err != nil || ok {
			t.Fatalf("%s: allowed=%v err=%v", name, ok, err)
		}
	}
	if ok, err := ordinaryContactAvatarAllowed(ctx, storageRecoveryErrorQuerier{pgx.ErrNoRows}, reader, key); ok || err != nil {
		t.Fatalf("an absent reference must fall through: allowed=%v err=%v", ok, err)
	}
	if ok, err := ordinaryContactAvatarAllowed(ctx, storageRecoveryErrorQuerier{context.DeadlineExceeded}, reader, key); ok || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("authorization errors must fail closed: allowed=%v err=%v", ok, err)
	}
}

func TestOrdinaryContactAvatarIntegration(t *testing.T) {
	db := newFunctionalIntegrityIntegrationDB(t, "CLARIN_RUN_AVATAR_ACCESS_INTEGRATION", "clarin_avatar_access_")
	f := newStorageSQLFixture(t, db)
	ctx := context.Background()
	claims := &service.JWTClaims{AccountID: f.account, UserID: f.user, Permissions: []string{domain.PermContacts}}
	key := f.account.String() + "/avatars/fixture_0123456789abcdef.jpg"
	url := mediaProxyURLFromObjectKey(key)
	contact, asset := uuid.New(), uuid.New()
	f.exec(`INSERT INTO contacts(id,account_id,jid,avatar_url) VALUES($1,$2,'fixture@test.invalid',$3)`, contact, f.account, url)
	check := func(stage string, fast, catalog bool) {
		t.Helper()
		ok, err := ordinaryContactAvatarAllowed(ctx, db, claims, key)
		if err != nil || ok != fast {
			t.Fatalf("%s: fast authorization=%v err=%v", stage, ok, err)
		}
		refs, err := storageSelfServiceObjectReferences(ctx, db, claims.AccountID, key)
		if err != nil || storageSelfServiceCanRead(claims, refs) != catalog {
			t.Fatalf("%s: catalog authorization mismatch err=%v", stage, err)
		}
	}
	check("legacy proxy URL", true, true)
	f.exec(`UPDATE contacts SET avatar_url=$3 WHERE account_id=$1 AND id=$2`, f.account, contact, url+"?v=2")
	check("legacy URL variant uses fallback", false, true)
	f.exec(`UPDATE contacts SET avatar_url=$3 WHERE account_id=$1 AND id=$2`, f.account, contact, url+".bak")
	check("similar name", false, false)
	f.exec(`INSERT INTO media_assets(id,account_id,content_hash,object_key) VALUES($1,$2,$3,$4)`, asset, f.account, asset.String(), key)
	check("unattached asset", false, false)
	f.exec(`UPDATE contacts SET avatar_url=NULL,avatar_media_asset_id=$3 WHERE account_id=$1 AND id=$2`, f.account, contact, asset)
	check("live asset", true, true)
	f.exec(`UPDATE contacts SET avatar_media_asset_id=NULL WHERE account_id=$1 AND id=$2`, f.account, contact)
	check("revoked reference", false, false)
}
