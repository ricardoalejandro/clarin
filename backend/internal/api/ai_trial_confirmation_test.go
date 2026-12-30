package api

import (
	"bytes"
	"encoding/base64"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/whatsappcloud"
)

func TestAIAgentTrialConfirmationBoundToOperatorAndRevision(t *testing.T) {
	cipher, err := whatsappcloud.NewTokenCipher(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{42}, 32)))
	if err != nil {
		t.Fatal(err)
	}
	operator := repository.AIBotActor{Account: uuid.New(), User: uuid.New()}
	change := repository.AIBotChange{ID: uuid.New(), Revision: 3, KeyRevision: 4}
	scope := aiTrialScope(operator, change)
	now := time.Now().Truncate(time.Second)
	sealed, err := cipher.Seal(strconv.FormatInt(now.Unix(), 10), scope)
	if err != nil {
		t.Fatal(err)
	}
	token := base64.RawURLEncoding.EncodeToString(sealed)
	if !validTrialConfirmation(cipher, scope, token, now.Add(9*time.Minute)) ||
		validTrialConfirmation(cipher, scope, token, now.Add(10*time.Minute)) ||
		validTrialConfirmation(cipher, scope, token, now.Add(-time.Second)) ||
		validTrialConfirmation(cipher, scope, token+"A", now) ||
		validTrialConfirmation(cipher, scope, "", now) {
		t.Fatal("trial consent expiry or integrity boundary failed")
	}
	for _, stale := range [][]byte{
		aiTrialScope(repository.AIBotActor{Account: uuid.New(), User: operator.User}, change),
		aiTrialScope(repository.AIBotActor{Account: operator.Account, User: uuid.New()}, change),
		aiTrialScope(operator, repository.AIBotChange{ID: uuid.New(), Revision: 3, KeyRevision: 4}),
		aiTrialScope(operator, repository.AIBotChange{ID: change.ID, Revision: 4, KeyRevision: 4}),
		aiTrialScope(operator, repository.AIBotChange{ID: change.ID, Revision: 3, KeyRevision: 5}),
	} {
		if validTrialConfirmation(cipher, stale, token, now) {
			t.Fatal("trial acceptance escaped its scope")
		}
	}
}
