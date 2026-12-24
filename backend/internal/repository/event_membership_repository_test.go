package repository

import (
	"testing"

	"github.com/google/uuid"
)

func TestEventRuleConfigHasRulesSupportsExclusionOnly(t *testing.T) {
	tagID := uuid.New()
	if !(EventRuleConfig{FormulaType: "simple", Excludes: []uuid.UUID{tagID}}).HasRules() {
		t.Fatal("an exclusion-only rule must be authoritative")
	}
	if (EventRuleConfig{FormulaType: "simple"}).HasRules() {
		t.Fatal("an empty simple configuration must mean no rules")
	}
	if !(EventRuleConfig{FormulaType: "advanced", Formula: `not "JULIO"`}).HasRules() {
		t.Fatal("a pure negative advanced formula must be authoritative")
	}
}

func TestMembershipFingerprintIsOrderIndependent(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	cfgA := EventRuleConfig{FormulaType: "simple", FormulaMode: "or", Includes: []uuid.UUID{a, b}}
	cfgB := EventRuleConfig{FormulaType: "simple", FormulaMode: "OR", Includes: []uuid.UUID{b, a}}
	gotA := membershipFingerprint(7, cfgA, []uuid.UUID{a, b})
	gotB := membershipFingerprint(7, cfgB, []uuid.UUID{b, a})
	if gotA != gotB {
		t.Fatalf("fingerprint changed with set order: %s != %s", gotA, gotB)
	}
	if gotA == membershipFingerprint(8, cfgA, []uuid.UUID{a, b}) {
		t.Fatal("fingerprint must include the rule revision")
	}
}

func TestEventMembershipPreviewBindsModeStatusAndRoster(t *testing.T) {
	event, tag, contact := uuid.New(), uuid.New(), uuid.New()
	cfg := EventRuleConfig{Includes: []uuid.UUID{tag}}
	matched := []uuid.UUID{contact}
	impact := EventMembershipImpact{PolicyMode: "strict", EventStatus: "active", RuleRevision: 3, Created: 1}
	want := eventRulePreviewFingerprint(event, cfg, matched, impact, []byte("original"))
	check := func(id uuid.UUID, other EventMembershipImpact, roster string) {
		t.Helper()
		if eventRulePreviewFingerprint(id, cfg, matched, other, []byte(roster)) == want {
			t.Fatalf("stale preview accepted: %+v", other)
		}
	}
	check(uuid.New(), impact, "original")
	check(event, impact, "changed")
	for _, change := range []func(*EventMembershipImpact){
		func(i *EventMembershipImpact) { i.PolicyMode = "audit_only" },
		func(i *EventMembershipImpact) { i.EventStatus = "draft" },
		func(i *EventMembershipImpact) { i.RuleRevision++ },
		func(i *EventMembershipImpact) { i.Created, i.Activated = 0, 1 },
		func(i *EventMembershipImpact) { i.Deactivated++ },
	} {
		other := impact
		change(&other)
		check(event, other, "original")
	}
}

func TestEventMembershipSavedProjectionIsNotApplied(t *testing.T) {
	impact := EventMembershipImpact{PolicyMode: "audit_only", Created: 2, Activated: 1, Deactivated: 4, ActiveNow: 8, Matched: 7}
	impact.clearProjectedChanges()
	if impact.Applied || impact.Created+impact.Activated+impact.Deactivated != 0 || impact.Unchanged != 8 || impact.Matched != 7 {
		t.Fatalf("save exposed projected membership changes: %+v", impact)
	}
}
