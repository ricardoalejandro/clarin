package service

import (
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
)

func TestEventMembershipInvalidationIncludesRemovalsAndBatches(t *testing.T) {
	account := uuid.New()
	svc := &EventService{}
	var calls int
	svc.SetCacheInvalidator(func(id uuid.UUID) {
		if id != account {
			t.Fatal("cache invalidation escaped the current account")
		}
		calls++
	})
	svc.notifyTagChanges(account, map[uuid.UUID]repository.ContactMembershipImpact{uuid.New(): {}})
	if calls != 0 {
		t.Fatal("empty reconciliation invalidated the event cache")
	}
	svc.notifyTagChanges(account, map[uuid.UUID]repository.ContactMembershipImpact{uuid.New(): {Deactivated: 1}})
	if calls != 1 {
		t.Fatal("a removal must invalidate the cached board")
	}
	added := svc.notifyTagChanges(account, map[uuid.UUID]repository.ContactMembershipImpact{
		uuid.New(): {Created: 2, Deactivated: 1},
		uuid.New(): {Reactivated: 1},
	})
	if calls != 2 || added != 3 {
		t.Fatalf("one invalidation per committed batch expected: %d callbacks, %d additions", calls, added)
	}
}
