package domain

import (
	"errors"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// MCPNoticeMember is a connection-local profile. Omission preserves a saved email
// on PATCH. An explicit empty string clears it.
type MCPNoticeMember struct {
	Name  string  `json:"name"`
	Phone string  `json:"phone"`
	Email *string `json:"email,omitempty"`
}

func (c MCPClient) NoticesEnabled() bool {
	return c.NoticeProactive || c.NoticeDelegated || c.NoticeTeam
}

var (
	ErrMCPNoticeConsent = errors.New("Confirma que cada integrante aceptó recibir los avisos seleccionados por WhatsApp.")
	ErrMCPNoticeMembers = errors.New("Revisa los integrantes. Cada aviso requiere nombres distintos y un número autorizado por persona.")
	ErrMCPNoticeName    = errors.New("Usa nombres distintos de hasta 60 caracteres. Empieza con una letra y evita símbolos o saltos de línea.")
	ErrMCPNoticeEmail   = errors.New("Revisa el correo de cada integrante. Usa una dirección como nombre@ejemplo.com o deja el campo vacío.")
	ErrMCPNoticeProfile = errors.New("Para enviar avisos privados, activa Dot, elige una línea de envío y desactiva el acceso al historial.")
	mcpNoticeName       = regexp.MustCompile(`^[\p{L}][\p{L}\p{M}\p{N} .'’-]*$`)
)

func validMCPMemberEmail(email string) bool {
	// Accept exactly one mailbox, never a display name, comment or list.
	if len(email) > 254 || strings.ContainsAny(email, "<>[]") || strings.ContainsFunc(email, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.Is(unicode.Cf, r)
	}) {
		return false
	}
	address, err := mail.ParseAddress(email)
	_, host, _ := strings.Cut(email, "@")
	return err == nil && address.Address == email && strings.Contains(host, ".")
}

// NormalizeMCPNoticeMembers never infers a recipient from the contact
// directory. On an existing connection without notices some numbers may still
// be unnamed. Once notices are enabled every allowed phone must have a label.
func NormalizeMCPNoticeMembers(raw []MCPNoticeMember, phones []string, required bool) ([]MCPNoticeMember, error) {
	if len(raw) > MaxMCPEventPhones || (required && (len(raw) == 0 || len(raw) != len(phones))) {
		return nil, ErrMCPNoticeMembers
	}
	seenPhones := make(map[string]bool, len(raw))
	seenNames := make(map[string]bool, len(raw))
	members := make([]MCPNoticeMember, 0, len(raw))
	for _, item := range raw {
		phone, err := NormalizeMCPEventPhone(item.Phone)
		if err != nil || phone == "" || seenPhones[phone] || !slices.Contains(phones, phone) {
			return nil, ErrMCPNoticeMembers
		}
		name := strings.Trim(norm.NFC.String(item.Name), " ")
		if !mcpNoticeName.MatchString(name) {
			return nil, ErrMCPNoticeName
		}
		name = strings.Join(strings.Fields(name), " ")
		key := strings.Map(func(r rune) rune {
			if unicode.IsMark(r) {
				return -1
			}
			return unicode.ToLower(r)
		}, norm.NFD.String(name))
		if utf8.RuneCountInString(name) > 60 || seenNames[key] {
			return nil, ErrMCPNoticeName
		}
		if item.Email != nil {
			email := strings.Trim(*item.Email, " ")
			if email != "" && !validMCPMemberEmail(email) {
				return nil, ErrMCPNoticeEmail
			}
			item.Email = &email
		}
		seenNames[key], seenPhones[phone] = true, true
		members = append(members, MCPNoticeMember{Name: name, Phone: phone, Email: item.Email})
	}
	slices.SortFunc(members, func(a, b MCPNoticeMember) int { return strings.Compare(a.Phone, b.Phone) })
	return members, nil
}
