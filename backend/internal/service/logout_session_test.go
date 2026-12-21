package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestLogoutPresenceScopeAfterSessionRevocation(t *testing.T) {
	claims := JWTClaims{AccountID: uuid.New(), UserID: uuid.New(), SessionID: uuid.NewString()}
	raw, err := json.Marshal(refreshTokenData{AccountID: claims.AccountID.String(), UserID: claims.UserID.String(), SessionID: claims.SessionID})
	if err != nil {
		t.Fatal(err)
	}
	sessionKey := sessionKeyPrefix + claims.SessionID
	for _, mode := range []string{"jwt", "refresh"} {
		t.Run(mode, func(t *testing.T) {
			cache := &authSessionFakeCache{values: map[string][]byte{refreshTokenKeyPrefix + "refresh": raw, sessionKey: []byte("session")}}
			auth := &AuthService{cache: cache}
			end := func() *BrowserSessionRef {
				if mode == "jwt" {
					return auth.Logout(context.Background(), &claims, "refresh")
				}
				return auth.LogoutByRefreshToken(context.Background(), "refresh")
			}
			cache.delErrors = map[string]error{sessionKey: errors.New("redis unavailable")}
			if ref := end(); ref != nil {
				t.Fatal("failed revocation must not announce logout")
			}
			cache.delErrors = nil
			cache.values[refreshTokenKeyPrefix+"refresh"] = raw
			ref := end()
			if ref == nil || *ref != claims.BrowserSessionRef() || ref.Scope == claims.SessionID || cache.values[sessionKey] != nil || cache.values[refreshTokenKeyPrefix+"refresh"] != nil {
				t.Fatal("revoked login must be identified by its account, user and opaque session scope")
			}
		})
	}
}
