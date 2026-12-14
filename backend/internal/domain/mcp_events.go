package domain

import (
	"errors"
	"regexp"
	"slices"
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

// The set, not presentation or order, determines the scope of consent.
const MaxMCPEventPhones = 20

var (
	ErrMCPEventPhoneLimit     = errors.New("Puedes autorizar hasta 20 números por conexión.")
	ErrMCPEventPhoneDuplicate = errors.New("Hay números repetidos. Cada persona debe aparecer una sola vez.")
	ErrMCPEventPhoneList      = errors.New("Usa una sola lista de números autorizados para Dot.")
)

// NormalizeMCPEventPhones always returns a non-nil sorted set. [] is permitted
// to clear a disabled connection. A blank item is never an implicit removal.
func NormalizeMCPEventPhones(raw []string) ([]string, error) {
	if len(raw) > MaxMCPEventPhones {
		return nil, ErrMCPEventPhoneLimit
	}
	phones := make([]string, len(raw))
	for i, value := range raw {
		phone, err := NormalizeMCPEventPhone(value)
		if err != nil || phone == "" {
			return nil, ErrMCPEventPhone
		}
		phones[i] = phone
	}
	slices.Sort(phones)
	for i := 1; i < len(phones); i++ {
		if phones[i] == phones[i-1] {
			return nil, ErrMCPEventPhoneDuplicate
		}
	}
	return phones, nil
}
