package domain

import "testing"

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
