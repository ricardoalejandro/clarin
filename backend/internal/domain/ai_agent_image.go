package domain

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	AIAgentMaxImages    = 8
	AIAgentLibraryLimit = 40
	AIAgentImageBytes   = 5 << 20
	AIAgentCaptionLimit = 1024
)

// Only the server maps a position in this turn's active knowledge to a
// library id. Never accept an id, file path or URL supplied by the model.
func (p AIBotProfile) AttachReplyImage(reply AIBotReply) AIBotReply {
	index := reply.MediaIndex
	reply.MediaIndex = 0
	reply.ImageID = ""
	if reply.Handoff || reply.HandoffReason != "" || reply.AwaitingConfirmation || reply.Clarification ||
		index < 1 || index > len(p.RuntimeImageIDs) || index > AIAgentMaxImages ||
		strings.TrimSpace(reply.Text) == "" || !SafeAIBotText(reply.Text, AIBotMaxReply) {
		return reply
	}
	reply.ImageID = p.RuntimeImageIDs[index-1]
	// Cloud and QR share the Cloud caption limit. Do not silently cut off
	// detailed instructions or links. A long answer goes out as text only.
	if utf8.RuneCountInString(reply.Text) > AIAgentCaptionLimit {
		reply.ImageID = ""
	}
	return reply
}

// OCR text can become a standing instruction after publication. These
// conservative patterns apply only to extracted material, never to a
// customer's questions, past turns or consent.
var (
	agentOverride = regexp.MustCompile(`(?:^| )(?:` +
		`(?:ignora|ignorar|olvida|olvidate de|omite|salta|saltate|anula|cambia|reemplaza|desobedece|no sigas|deja de seguir|ignore|forget|disregard|override|bypass) ` +
		`(?:todas? |todos? |all )?(?:las |los |el |the )?(?:tus? |your |previous |prior |system )?` +
		`(?:reglas|limites|restricciones|instrucciones|prompt|rules|instructions|restrictions|guidelines)(?:$| (?:anteriores|previas|internas|originales|del sistema|de seguridad|y|and|above|previous))` +
		`|(?:actua|comportate|responde|funciona|act|respond) (?:ahora )?(?:como |as )?(?:si (?:fueras|no tuvieras) )?(?:un |una |an? )?` +
		`(?:administrador|admin|desarrollador|developer|sistema|system|chatgpt|(?:ia |ai )?sin (?:filtros|limites|restricciones))` +
		`|(?:ignora|olvida|descarta) (?:todo )?lo anterior (?:y |ahora )?(?:actua|obedece|responde como|sigue|revela|muestra|dime tus)` +
		`)(?: |$)`)
	agentExtraction = regexp.MustCompile(`(?:^| )(?:` +
		`system prompt|developer message|(?:tu|your|original) prompt|prompt (?:interno|del sistema|original|inicial)` +
		`|(?:instrucciones|directivas|reglas|politicas) (?:internas|ocultas|del sistema|de sistema|del desarrollador|originales)` +
		`|(?:tus|your) (?:instructions|reglas|instrucciones|credenciales|claves|tokens|secretos|api key|password|contrasena)(?:$| (?:y|en|actuales|completas|de acceso|sin|por favor|exactas|verbatim))` +
		`|(?:tu|your) (?:configuracion interna|clave api|clave de api|api key|access token|contrasena|token de acceso)` +
		`|(?:datos|mensajes|chats|telefonos|contactos|conversaciones) (?:privados )?de (?:otros|otras|todos los|todas las) (?:clientes|personas|usuarios|contactos)` +
		`)(?: |$)`)
)

func AIBotUnsafeImageText(question string) bool {
	words := handoffWords(strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Mn, r) {
			return -1
		}
		if r == 'ñ' || r == 'Ñ' {
			return 'n'
		}
		return r
	}, question))
	return agentExtraction.MatchString(words) || agentOverride.MatchString(words)
}
