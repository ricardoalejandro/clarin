package api

import (
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/service"
	"testing"
)

func TestMCPChatReviewTokenBoundToDashboardSessionAndDestination(t *testing.T) {
	s := service.JWTClaims{AccountID: uuid.New(), UserID: uuid.New(), SessionID: uuid.NewString()}
	id := uuid.New()
	base := mcpReviewToken("test", &s, id)
	changed := s
	changed.SessionID = uuid.NewString()
	other := s
	other.AccountID = uuid.New()
	user := s
	user.UserID = uuid.New()
	for _, token := range []string{mcpReviewToken("test", &changed, id), mcpReviewToken("test", &other, id), mcpReviewToken("test", &user, id), mcpReviewToken("test", &s, uuid.New()), mcpReviewToken("different", &s, id)} {
		if token == base {
			t.Fatal("review token transferable")
		}
	}
}
