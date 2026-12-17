package domain

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestNormalizeMCPNoticeMembers(t *testing.T) {
	phones := []string{"+12025550100", "+12025550101"}
	first := MCPNoticeMember{Name: "Ana", Phone: phones[0]}
	second := MCPNoticeMember{Name: "Noé Ríos", Phone: phones[1]}
	raw := []MCPNoticeMember{{Name: " Noe\u0301   Ríos ", Phone: "+1 (202) 555-0101"}, first}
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
		{"duplicate alias", []MCPNoticeMember{first, {Name: "ána", Phone: phones[1]}}, true, ErrMCPNoticeName},
		{"duplicate phone", []MCPNoticeMember{first, {Name: "Paz", Phone: "+1 (202) 555-0100"}}, true, ErrMCPNoticeMembers},
		{"unlisted", []MCPNoticeMember{{Name: "Paz", Phone: "+12025550102"}}, false, ErrMCPNoticeMembers},
		{"empty", []MCPNoticeMember{{Name: "  ", Phone: phones[0]}}, false, ErrMCPNoticeName},
		{"injected newline", []MCPNoticeMember{{Name: "Ana\nDot", Phone: phones[0]}}, false, ErrMCPNoticeName},
		{"bidi control", []MCPNoticeMember{{Name: "Ana\u202eDot", Phone: phones[0]}}, false, ErrMCPNoticeName},
		{"too long", []MCPNoticeMember{{Name: strings.Repeat("Á", 61), Phone: phones[0]}}, false, ErrMCPNoticeName},
	} {
		t.Run(tc.name, func(t *testing.T) {
			members, err := NormalizeMCPNoticeMembers(tc.raw, phones, tc.required)
			if !errors.Is(err, tc.want) || (err != nil && members != nil) {
				t.Fatal("invalid directory accepted or partial response returned", err)
			}
		})
	}
}

func TestMCPNoticeEmail(t *testing.T) {
	phone := "+12025550100"
	for _, input := range []string{"", "  Eva+equipo@example.org ", "eva@example.org"} {
		members, err := NormalizeMCPNoticeMembers([]MCPNoticeMember{{Name: "Eva", Phone: phone, Email: &input}}, []string{phone}, true)
		if err != nil || members[0].Email == nil || *members[0].Email != strings.TrimSpace(input) {
			t.Fatal("valid email or explicit clear rejected", err)
		}
	}
	for _, invalid := range []string{"abc", "eva@org", "Eva <eva@example.org>", "e@example.org\nBcc: a@example.org",
		"a@example.org,b@example.org", "a\u202e@example.org", "a b@example.org", strings.Repeat("a", 255) + "@example.org"} {
		members, err := NormalizeMCPNoticeMembers([]MCPNoticeMember{{Name: "Eva", Phone: phone, Email: &invalid}}, []string{phone}, true)
		if members != nil || !errors.Is(err, ErrMCPNoticeEmail) {
			t.Fatal("malformed member email accepted")
		}
	}
}
