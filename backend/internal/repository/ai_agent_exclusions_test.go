package repository

import (
	"slices"
	"strings"
	"testing"
)

func TestAIExclusionNormalization(t *testing.T) {
	c := AIExclusionCommand{Action: "add", Version: strings.Repeat("a", 64), Confirmed: true, Phones: []string{"+51 900 000 001", "00 51 (900) 000-002", "51900.000.003", "(51) 900\u00a0000 004"}}
	got, err := c.normalizedPhones()
	if err != nil || !slices.Equal(got, []string{"51900000001", "51900000002", "51900000003", "51900000004"}) {
		t.Fatalf("unrecognized international formats: %v %v", got, err)
	}
	for _, bad := range [][]string{{""}, {"1234567", " +1 (234) 567 "}, {"(12-34567"}, {"0 1234567"}, {"+001234567"}, {"1-23"}, {"12345678@lid"}, {"12345678 ext 5"}, {"1234567\n7654321"}, {"1234567890123456"}, {"+++1234567"}, {"12+34567"}, nil} {
		c.Phones = bad
		if _, err := c.normalizedPhones(); err != ErrAIExclusionInput {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, c := range []AIExclusionCommand{{Action: "remove", Phones: []string{"1234567"}, Version: strings.Repeat("a", 64)}, {Action: "remove", Confirmed: true, Phones: []string{"1234567"}}, {Action: "view", Confirmed: true}, {Action: "replace", Confirmed: true, Phones: []string{"1234567"}, Version: strings.Repeat("a", 64)}} {
		if _, err := c.normalizedPhones(); err != ErrAIExclusionInput {
			t.Error("accepted unsafe mutation")
		}
	}
}
