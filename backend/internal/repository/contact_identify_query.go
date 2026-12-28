package repository

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"
)

var (
	ErrIdentifyQuery      = errors.New("Revisa el término de búsqueda o los filtros.")
	ErrIdentifyLimit      = errors.New("Busca con un máximo de 256 caracteres y 12 términos.")
	ErrIdentifyID         = errors.New("Usa un ID de contacto completo, un prefijo de al menos 8 caracteres hexadecimales o un enlace de Contactos de Clarín.")
	ErrIdentifyPermission = errors.New("No tienes permiso para usar ese filtro.")
	identifyHex           = regexp.MustCompile(`^[a-fA-F0-9]{8,32}$`)
	identifyDNI           = regexp.MustCompile(`^[0-9]{8}$`)
	identifyNumber        = regexp.MustCompile(`^-?[0-9]+([.][0-9]+)?$`)
)

type identifyTerm struct {
	text, mode string
	idPrefix   string
}

// A pasted link is a local ID reference. Never resolve an address on the network.
func identifyLink(text, origin string) (string, error) {
	if len(text) > 4096 {
		return "", ErrIdentifyID
	}
	u, err := url.Parse(text)
	if err != nil || u.User != nil || u.Fragment != "" || u.EscapedPath() != "/dashboard/contacts" {
		return "", ErrIdentifyID
	}
	if u.IsAbs() || u.Host != "" {
		base, err := url.Parse(origin)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Scheme != base.Scheme || !strings.EqualFold(u.Host, base.Host) || u.Host == "" {
			return "", ErrIdentifyID
		}
	}
	v, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return "", ErrIdentifyID
	}
	for _, values := range v {
		if len(values) != 1 {
			return "", ErrIdentifyID
		}
	}
	id := identifyIDPrefix(v.Get("contact_id"))
	if len(id) != 32 {
		return "", ErrIdentifyID
	}
	return id, nil
}

func identifyIDPrefix(s string) string {
	hex := strings.ReplaceAll(s, "-", "")
	if !identifyHex.MatchString(hex) {
		return ""
	}
	if strings.HasSuffix(s, "-") {
		return ""
	}
	if hex != s {
		full, _ := uuid.Parse(hex + strings.Repeat("0", 32-len(hex)))
		if !strings.HasPrefix(full.String(), strings.ToLower(s)) {
			return ""
		}
	}
	return hex
}

func identifyTerms(text, origin string) ([]identifyTerm, error) {
	s := strings.TrimSpace(text)
	if s == "" {
		return nil, nil
	}
	if strings.HasPrefix(s, "/") || strings.Contains(s, "://") {
		id, err := identifyLink(s, origin)
		if err != nil {
			return nil, err
		}
		return []identifyTerm{{idPrefix: id, mode: "id"}}, nil
	}
	if !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
		return nil, ErrIdentifyQuery
	}
	if utf8.RuneCountInString(s) > 256 {
		return nil, ErrIdentifyLimit
	}
	s = norm.NFC.String(strings.ToLower(s))
	mode := ""
	if key, v, ok := strings.Cut(s, ":"); ok {
		switch key {
		case "id", "nombre", "dni", "linea", "línea":
			s = strings.TrimSpace(v)
			mode = ChatSearchKey(key)
		}
	}
	prefix := identifyIDPrefix(s)
	if mode == "id" || (mode == "" && len(prefix) == 32) {
		if prefix == "" {
			return nil, ErrIdentifyID
		}
		return []identifyTerm{{mode: "id", idPrefix: prefix}}, nil
	}
	if mode == "dni" {
		if !identifyDNI.MatchString(s) {
			return nil, ErrIdentifyQuery
		}
		return []identifyTerm{{mode: mode, text: s}}, nil
	}
	if s == "" {
		return nil, ErrIdentifyQuery
	}
	if _, err := time.Parse(time.DateOnly, s); err == nil && mode == "" {
		return []identifyTerm{{mode: "date", text: s}}, nil
	}
	if mode == "" && reviewPhone(s) != "" && strings.ContainsAny(s, "+ ()-") {
		return []identifyTerm{{mode: "phone", text: s}}, nil
	}
	tokens := strings.Fields(s)
	terms := make([]identifyTerm, 0, len(tokens))
	for i := 0; i < len(tokens); i++ {
		word := tokens[i]
		branch := mode
		if mode == "" {
			switch {
			case strings.HasPrefix(word, "@"):
				if UsernameSearchPrefix(word) == "" {
					return nil, ErrIdentifyQuery
				}
				branch = "username"
			case strings.Contains(word, "@"):
				branch = "email"
			case reviewPhoneSyntax.MatchString(word):
				// Only consume adjacent numeric groups if they form a full
				// telephone. "2 Mayo 25" must retain all three terms.
				j := i + 1
				for j < len(tokens) && reviewPhoneSyntax.MatchString(tokens[j]) && !strings.HasPrefix(tokens[j], "+") {
					j++
				}
				if j > i+1 && reviewPhone(strings.Join(tokens[i:j], " ")) != "" {
					word = strings.Join(tokens[i:j], "")
					i = j - 1
				}
			}
		}
		if ChatSearchKey(word) == "" {
			return nil, ErrIdentifyQuery
		}
		terms = append(terms, identifyTerm{mode: branch, text: word})
	}
	if len(terms) > 12 {
		return nil, ErrIdentifyLimit
	}
	if mode == "" && len(terms) == 1 {
		terms[0].idPrefix = prefix
	}
	return terms, nil
}

var identifyEscape = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
