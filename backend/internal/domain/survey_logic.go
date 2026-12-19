package domain

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

var surveyDecimal = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)

// SurveyNumber follows the public form's decimal grammar. ParseFloat alone
// accepts special values and hexadecimal literals that the form does not.
func SurveyNumber(raw string) (float64, bool) {
	value := strings.TrimSpace(raw)
	if !surveyDecimal.MatchString(value) {
		return 0, false
	}
	n, err := strconv.ParseFloat(value, 64)
	return n, err == nil
}

// Matches is shared by submission validation and score calculation. A choice
// rule names an option, not the serialized JSON representation of a selection.
func (rule SurveyLogicRule) Matches(questionType, value string) bool {
	expected := rule.Value
	switch questionType {
	case "single_choice":
		value = strings.TrimSpace(value)
		expected = strings.TrimSpace(expected)
	case "multiple_choice":
		var selected []string
		if value != "" && json.Unmarshal([]byte(value), &selected) != nil {
			return false
		}
		expected = strings.TrimSpace(expected)
		if rule.Operator == "contains" {
			for _, option := range selected {
				if strings.TrimSpace(option) == expected {
					return true
				}
			}
			return false
		}
		if len(selected) != 1 {
			return rule.Operator == "neq"
		}
		value = strings.TrimSpace(selected[0])
	}
	switch rule.Operator {
	case "", "eq":
		return value == expected
	case "neq":
		return value != expected
	case "contains":
		return strings.Contains(value, expected)
	case "gt", "lt":
		actual, ok := SurveyNumber(value)
		threshold, valid := SurveyNumber(expected)
		if !ok || !valid {
			return false
		}
		if rule.Operator == "gt" {
			return actual > threshold
		}
		return actual < threshold
	default:
		return false
	}
}
