package domain

import (
	"fmt"
	"testing"
)

func TestNormalizeMCPEventPhone(t *testing.T) {
	for _, tc := range []struct {
		raw, want string
		bad       bool
	}{
		{"", "", false}, {" +1 (202) 555-0100 ", "+12025550100", false},
		{"+51\t999 123 456", "+51999123456", false},
		{"12025550100", "", true}, {"12345@lid", "", true},
		{"+0123456789", "", true}, {"+123456", "", true},
		{"+1234567890123456", "", true}, {"+12025550100 ext 1", "", true},
	} {
		got, err := NormalizeMCPEventPhone(tc.raw)
		if got != tc.want || (err != nil) != tc.bad {
			t.Errorf("normalization: got %q error=%v", got, err)
		}
	}
}

func TestNormalizeMCPEventPhones(t *testing.T) {
	raw := make([]string, MaxMCPEventPhones)
	for i := range raw {
		raw[i] = fmt.Sprintf("+1 (202) 555-%04d", 20-i)
	}
	got, err := NormalizeMCPEventPhones(raw)
	if err != nil || len(got) != 20 || got[0] != "+12025550001" || got[19] != "+12025550020" || raw[0] != "+1 (202) 555-0020" {
		t.Fatal("the whole normalized set should be sorted without mutating input", err)
	}
	empty, err := NormalizeMCPEventPhones(nil)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatal("empty set must serialize as []")
	}
	for _, tc := range []struct {
		values []string
		want   error
	}{
		{append(raw, "+12025550021"), ErrMCPEventPhoneLimit},
		{[]string{"+1 (202) 555-0100", "+12025550100"}, ErrMCPEventPhoneDuplicate},
		{[]string{"+12025550100", ""}, ErrMCPEventPhone},
		{[]string{"invalid@lid"}, ErrMCPEventPhone},
	} {
		if got, err := NormalizeMCPEventPhones(tc.values); err != tc.want || got != nil {
			t.Fatal("invalid set was partially accepted", err)
		}
	}
}
