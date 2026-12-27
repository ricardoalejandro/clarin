package repository

import (
	"strings"
	"testing"
)

func TestInteractionReadsKeepAccountScopeAndCanonicalAuthorFallback(t *testing.T) {
	t.Parallel()
	source := readRepositorySource(t, "repository.go")
	for _, predicate := range []string{"WHERE i.account_id = $1 AND i.participant_id = $2", "WHERE i.account_id = $1 AND i.event_id = $2",
		"JOIN leads l ON l.id=$2 AND l.account_id=i.account_id", "i.contact_id=l.contact_id", "i.contact_id IS NULL AND l.contact_id IS NULL AND i.lead_id=l.id"} {
		if !strings.Contains(source, predicate) {
			t.Fatalf("interaction read lost scope %q", predicate)
		}
	}
	if observationMembershipSQL != "i.account_id=$1 AND i.contact_id=$2" {
		t.Fatalf("old links must not grant membership: %s", observationMembershipSQL)
	}
	for _, query := range []string{observationSelectSQL, readRepositorySource(t, "contact_observation_batch.go")} {
		for _, required := range []string{"i.account_id=$1", "COALESCE(i.source_label,'')", "COALESCE(NULLIF(BTRIM(u.display_name),''),NULLIF(BTRIM(u.username),''),NULLIF(BTRIM(u.email),''),i.transfer_author_name)"} {
			if !strings.Contains(query, required) {
				t.Fatalf("contact history lost %q", required)
			}
		}
	}
}

func TestContactProfileAuthorUsesCreatorIdentityAcrossAccountMemberships(t *testing.T) {
	t.Parallel()
	source := readRepositorySource(t, "contact_profile_repository.go")

	if strings.Contains(source, "u.id=i.created_by AND u.account_id=i.account_id") {
		t.Fatal("created_by lookup must not depend on the user's primary account")
	}
	for _, invariant := range []string{
		"LEFT JOIN users u ON u.id=i.created_by",
		"NULLIF(BTRIM(u.display_name),'')",
		"NULLIF(BTRIM(u.username),'')",
		"NULLIF(BTRIM(u.email),'')",
		"WHERE i.account_id=$1",
	} {
		if !strings.Contains(source, invariant) {
			t.Fatalf("contact history author contract lost %q", invariant)
		}
	}
}
