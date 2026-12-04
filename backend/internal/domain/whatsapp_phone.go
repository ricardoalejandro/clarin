package domain

import "regexp"

var internationalWhatsAppPhone = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)

func ValidWhatsAppE164(phone string) bool { return internationalWhatsAppPhone.MatchString(phone) }
