package repository

import "testing"

func TestMCPTimeDisplayName(t *testing.T) {
	phone, jid, alias, numericGroup := "+1 (202) 555-0100", "12025550100@LID", " Ana Demo ", "12"
	for _, tc := range []struct {
		name       string
		candidates []*string
		want       string
	}{
		{"use the next visible name", []*string{nil, &phone, &jid, &alias}, "Ana Demo"},
		{"no phone or transport fallback", []*string{&phone, &jid}, ""},
		{"short numeric group title", []*string{&numericGroup}, "12"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := mcpTimeDisplayName(tc.candidates); got != tc.want {
				t.Fatalf("display name = %q, want %q", got, tc.want)
			}
		})
	}
}
