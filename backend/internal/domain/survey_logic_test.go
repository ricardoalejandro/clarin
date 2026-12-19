package domain

import "testing"

func TestSurveyLogicRuleMatches(t *testing.T) {
	for _, test := range []struct {
		kind, value, operator, expected string
		match                           bool
	}{
		{"multiple_choice", `["A"]`, "eq", "A", true},
		{"multiple_choice", `["A","B"]`, "eq", "A", false},
		{"multiple_choice", `["A","B"]`, "neq", "A", true},
		{"multiple_choice", `["A", " B "]`, "contains", "B", true},
		{"multiple_choice", `["AA"]`, "contains", "A", false},
		{"multiple_choice", `[]`, "eq", "", false},
		{"multiple_choice", "", "neq", "A", true},
		{"multiple_choice", `["4"]`, "gt", "3", true},
		{"multiple_choice", `["4","5"]`, "gt", "3", false},
		{"single_choice", " Sí ", "", "Sí", true},
		{"single_choice", "Sí", "eq", "sí", false},
		{"short_text", " A ", "eq", "A", false},
		{"short_text", "AA", "contains", "A", true},
		{"short_text", "10abc", "gt", "2", false},
		{"short_text", "0x1p2", "gt", "2", false},
		{"short_text", "1e1000", "gt", "2", false},
		{"short_text", " .3e+2 ", "lt", " 31. ", true},
	} {
		rule := SurveyLogicRule{Operator: test.operator, Value: test.expected}
		if got := rule.Matches(test.kind, test.value); got != test.match {
			t.Errorf("%s %q %s %q: %v, want %v", test.kind, test.value, test.operator, test.expected, got, test.match)
		}
	}
}
