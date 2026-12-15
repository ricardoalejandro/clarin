package domain

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestNormalizeMCPNoticeMembers(t *testing.T) {
	phones := []string{"+12025550100", "+12025550101"}
	first := MCPNoticeMember{"Ana", phones[0]}
	second := MCPNoticeMember{"Noé Ríos", phones[1]}
	raw := []MCPNoticeMember{{" Noe\u0301   Ríos ", "+1 (202) 555-0101"}, first}
	got, err := NormalizeMCPNoticeMembers(raw, phones, true)
	if err != nil || !slices.Equal(got, []MCPNoticeMember{first, second}) || raw[1] != first {
		t.Fatalf("expected normalized names and canonical order without mutating input, got %v, %v", got, err)
	}
	for _, tc := range []struct {
		name     string
		raw      []MCPNoticeMember
		required bool
		want     error
	}{
		{"legacy", nil, false, nil},
		{"partial draft", []MCPNoticeMember{first}, false, nil},
		{"missing active name", []MCPNoticeMember{first}, true, ErrMCPNoticeMembers},
		{"duplicate alias", []MCPNoticeMember{first, {"ána", phones[1]}}, true, ErrMCPNoticeName},
		{"duplicate phone", []MCPNoticeMember{first, {"Paz", "+1 (202) 555-0100"}}, true, ErrMCPNoticeMembers},
		{"unlisted", []MCPNoticeMember{{"Paz", "+12025550102"}}, false, ErrMCPNoticeMembers},
		{"empty", []MCPNoticeMember{{"  ", phones[0]}}, false, ErrMCPNoticeName},
		{"injected newline", []MCPNoticeMember{{"Ana\nDot", phones[0]}}, false, ErrMCPNoticeName},
		{"bidi control", []MCPNoticeMember{{"Ana\u202eDot", phones[0]}}, false, ErrMCPNoticeName},
		{"too long", []MCPNoticeMember{{strings.Repeat("Á", 61), phones[0]}}, false, ErrMCPNoticeName},
	} {
		t.Run(tc.name, func(t *testing.T) {
			members, err := NormalizeMCPNoticeMembers(tc.raw, phones, tc.required)
			if !errors.Is(err, tc.want) || (err != nil && members != nil) {
				t.Fatal("invalid directory accepted or partial response returned", err)
			}
		})
	}
}
