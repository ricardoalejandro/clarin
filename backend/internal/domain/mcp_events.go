package domain

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
)

var ErrMCPEventPhone = errors.New("Indica el número autorizado con + y código de país (7 a 15 dígitos).")

var mcpEventPhonePattern = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)

// NormalizeMCPEventPhone accepts presentation separators, never provider LIDs,
// national numbers, extensions or contact-derived identity. Empty clears a
// disabled configuration; callers must require a value before enabling events.
func NormalizeMCPEventPhone(raw string) (string, error) {
	phone := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '-' || r == '(' || r == ')' {
			return -1
		}
		return r
	}, raw)
	if phone != "" && !mcpEventPhonePattern.MatchString(phone) {
		return "", ErrMCPEventPhone
	}
	return phone, nil
}
