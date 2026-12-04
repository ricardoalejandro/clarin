package service

import (
	"context"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"testing"
	"time"
)

func TestChatGrantUsesAccountSubscriptionPolicy(t *testing.T) {
	now := time.Now()
	before, after := now.Add(-time.Hour), now.Add(time.Hour)
	for _, tc := range []struct {
		sub   *domain.Subscription
		allow bool
	}{
		{nil, false}, {&domain.Subscription{Status: "active", PlanCode: "free"}, true},
		{&domain.Subscription{Status: "active", CurrentPeriodEnd: &before}, false},
		{&domain.Subscription{Status: "trialing", TrialEndsAt: &after}, true}, {&domain.Subscription{Status: "trialing", TrialEndsAt: &before}, false},
		{&domain.Subscription{Status: "grace", GraceEndsAt: &after}, true}, {&domain.Subscription{Status: "grace", GraceEndsAt: &before}, false},
		{&domain.Subscription{Status: "suspended"}, false}, {&domain.Subscription{Status: "past_due"}, false}, {&domain.Subscription{Status: "unknown"}, false},
	} {
		d := subscriptionDecisionAt(tc.sub, now)
		if d.Allowed != tc.allow || d.Allowed != subscriptionAllowsAccess(tc.sub, now) {
			t.Errorf("access=%v want %v", d.Allowed, tc.allow)
		}
	}
	for _, svc := range []*Services{nil, {}, {Subscription: NewSubscriptionService(nil)}} {
		if allow, e := svc.ChatGrantAccessAllowed(context.Background(), uuid.New()); allow || e == nil {
			t.Fatal("missing subscription service must fail closed")
		}
	}
}
