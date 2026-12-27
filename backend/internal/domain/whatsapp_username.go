package domain

import (
	"errors"
	"regexp"
	"strings"
)

// A declared handle is searchable CRM data. It never proves a PN/LID mapping.
type WhatsAppHandle struct {
	WhatsAppUsername string `json:"whatsapp_username,omitempty"`
	ObservedUsername string `json:"observed_whatsapp_username,omitempty"`
}

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.]{1,33}[a-zA-Z0-9_]$`)
var usernameLetter = regexp.MustCompile(`[a-zA-Z]`)
var usernameDomain = regexp.MustCompile(`(?i)\.(com|net|org|int|edu|gov|mil|arpa|html?|txt|xml)$`)

func NormalizeWhatsAppUsername(raw string) (string, error) {
	value := strings.TrimPrefix(strings.TrimSpace(raw), "@")
	if !usernamePattern.MatchString(value) || !usernameLetter.MatchString(value) || strings.Contains(value, "..") || strings.HasPrefix(strings.ToLower(value), "www.") || usernameDomain.MatchString(value) {
		return "", errors.New("Usuario de WhatsApp inválido. Usa de 3 a 35 caracteres con letras, números, puntos o guiones bajos")
	}
	return value, nil
}
