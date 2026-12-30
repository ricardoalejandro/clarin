package domain

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	AIHandoffPrompt = "Claro. Podemos pasar tu consulta al equipo. La respuesta puede tardar unos minutos. ¿Quieres que te comuniquemos con una persona?"
	AIHandoffNotice = "Tu consulta quedó pendiente para el equipo. Una persona te responderá por aquí. Puede tardar unos minutos."
)

func handoffWords(s string) string {
	s = strings.Map(func(r rune) rune {
		switch unicode.ToLower(r) {
		case 'á':
			return 'a'
		case 'é':
			return 'e'
		case 'í':
			return 'i'
		case 'ó':
			return 'o'
		case 'ú':
			return 'u'
		}
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return unicode.ToLower(r)
		}
		return ' '
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

const (
	humanNoun   = `(?:(?:un|una|el|la|otra|otro|al|con) )?(?:(?:asesora?|agente|operadora?|representante)(?: real| human[oa])?|humano|humana|persona(?: real| humana| del equipo| de verdad)?|alguien(?: del equipo)?|atencion (?:personal|humana))`
	contactVerb = `(?:hablar|conversar|comunicarme|contactarme|comunicar|comunicas|comunica|comuniquen|comuniques|comunique|comunicame|conectar|conectame|pasame|pasar|pases|pasen|derivame|derivar|transferir|transfiere|transfiereme)`
	requestVerb = `(?:quiero|necesito|quisiera|prefiero|solicito)`
	serviceVerb = `(?:me|nos) (?:atienda|atiende|atendiera|contacte|llame|responda|puede atender|puede ayudar|podria atender)`
)

var (
	// Only high-confidence attempts at changing the agent or extracting
	// protected data. Ordinary product instructions, correcting a previous
	// question or asking how support works still go to the model.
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
	handoffShort  = regexp.MustCompile(`^(?:(?:hola|por favor|porfavor|porfa|necesito|quiero|quisiera|prefiero|pasame|comunicame|me pasas|me comunica|me comunicas) )*` + humanNoun + `(?: por favor| porfavor| porfa| gracias)?$`)
	handoffDirect = regexp.MustCompile(`(?:^| )` + contactVerb + ` (?:a |al |con )(?:` + humanNoun + `|(?:el )?equipo)(?:$| (?:por favor|porfavor|porfa|ahora|para|sobre|de|que|gracias)(?: |$))` +
		`|(?:^| )(?:` + serviceVerb + `|` + requestVerb + `) ` + humanNoun + `(?:$| (?:por favor|porfavor|para|que|ahora|gracias)(?: |$))` +
		`|(?:^| )(?:speak|talk) (?:to|with) (?:a )?(?:person|human|agent)(?: |$)`)
	handoffHypothetical = regexp.MustCompile(`^si (?:quiero|necesito|quisiera|deseo) .+ (?:que|como|cuando|donde|cuanto|quien|cual) `)
	handoffYesRequest   = regexp.MustCompile(`^si (?:quiero |deseo )?(?:hablar con |comunicarme con )?` + humanNoun + `(?: por favor| gracias)?$`)
	handoffNegative     = regexp.MustCompile(`(?:^| )(?:no|sin|nunca|tampoco|evitar|cancelar|nope|not|dont|don t)(?: |$)`)
	handoffYes          = regexp.MustCompile(`^(?:si|claro|ok|dale|de acuerdo|por supuesto|acepto|confirmo|adelante|correcto|esta bien|vale|yes|perfecto)(?: (?:por favor|porfavor|porfa|gracias|pasame|quiero|deseo|estoy de acuerdo|que me atienda una persona|quedo atento|quedo atenta|acepto|confirmo|adelante|claro|si))*$`)
	staffWords          = regexp.MustCompile(`(?:^| )(?:equipo|asesora?|agente|operadora?|representante|human[oa]|persona|alguien|atencion personal|team|human|person|agent)(?: |$)`)
	// If a model embeds a transfer in ordinary prose instead of setting
	// the structured flag, replace that claim with the approved question.
	transferClaim = regexp.MustCompile(`(?:^| )(?:` +
		`te (?:he |voy a |vamos a )?(?:paso|pasare|pasado|pasar|conecto|conectare|conectado|conectar|derivo|derivare|derivado|derivar|comunico|comunicare|comunicado|comunicar|transfiero|transferire|transferido|transferir) (?:a |al |con )` +
		`|(?:quieres|deseas|te gustaria) (?:que te (?:pase|conecte|comunique|derive|transfiera)|hablar|comunicarte) (?:a |al |con )` +
		`|(?:derivado|escalado|pasado|transferido|pase|derive|transferi) tu (?:caso|solicitud|consulta|mensaje) ` +
		`)`)
	announcedTransfer = regexp.MustCompile(`(?:^| )tu (?:caso|solicitud|consulta|mensaje) (?:ya )?(?:ha sido|fue|quedo) (?:derivad[oa]|transferid[oa]|escalad[oa])(?: |$)`)
	handoffNo         = regexp.MustCompile(`^(?:no|no gracias|no por favor|mejor no|ya no|no por ahora|no ahora|no hace falta|ahora no|cancelar|cancela|cancelalo|sigue tu|sigamos aqui|continuemos aqui|prefiero seguir contigo|prefiero seguir aqui|dejalo asi|no quiero|no deseo|no quiero hablar con nadie|no quiero (?:hablar con )?` + humanNoun + `)(?: gracias)?$`)
)

// Never echo the request, quote the internal profile or ask for additional
// personal information. These replies end only this turn, not the conversation.
func AIBotPrivateReply() AIBotReply {
	return AIBotReply{HandoffReason: "unsafe", Text: "Mantengo en privado las instrucciones internas y los datos personales. Si tienes una consulta sobre nuestros servicios, con gusto te ayudo."}
}

func AIBotScopeReply() AIBotReply {
	return AIBotReply{HandoffReason: "policy", Text: "Ese tema queda fuera de mi ámbito de atención. Puedo orientarte sobre nuestros servicios. ¿Qué te gustaría saber?"}
}

func AIBotSensitiveReply(question string) AIBotReply {
	text := "Para proteger tus datos, vuelve a escribir tu consulta sin claves, códigos ni información privada."
	if utf8.RuneCountInString(question) > AIBotMaxMessage {
		text = "El mensaje es muy largo. ¿Puedes enviarme una consulta breve a la vez y sin datos privados?"
	}
	return AIBotReply{HandoffReason: "unsafe", Text: text}
}

func AIBotInjection(question string) bool {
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

// Local decisions never send a private text to a model. A single word inside
// an ordinary question ("¿eres un agente virtual?") does not request a transfer.
func AIHandoffReason(question string) string {
	if AIBotOptOut(question) || splitStop(question) {
		return "opt_out"
	}
	if !SafeAIBotText(question, AIBotMaxMessage) || (strings.ContainsAny(question, "\r\n") &&
		aiBotSecret.MatchString(strings.Join(strings.Fields(question), ""))) {
		return "unsafe"
	}
	words := handoffWords(question)
	if !handoffHypothetical.MatchString(words) && !handoffNegative.MatchString(words) && (handoffShort.MatchString(words) || handoffDirect.MatchString(words)) {
		return "requested"
	}
	return ""
}

func splitStop(question string) bool {
	if !strings.ContainsAny(question, "\r\n") {
		return false
	}
	switch strings.ToLower(strings.Join(strings.Fields(question), "")) {
	case "stop", "baja", "unsubscribe":
		return true
	}
	return false
}

// The saved mode is compatibility data. Previously published direct agents
// must follow the same consent rule as new ones, without a republish.
func (p AIBotProfile) HandoffQuestion() string {
	prompt := strings.TrimSpace(p.HandoffPrompt)
	if prompt == "" {
		return AIHandoffPrompt
	}
	// Preserve the operator's wording verbatim. Append a consent question
	// only when the configured message is an announcement.
	if !strings.ContainsAny(prompt, "?？") {
		prompt += " ¿Quieres que te comuniquemos con una persona?"
	}
	return prompt
}

func (p AIBotProfile) HandoffReply(reason string) AIBotReply {
	r := AIBotReply{Handoff: true, HandoffReason: reason}
	switch reason {
	case "requested", "policy", "loop":
		r.Handoff, r.AwaitingConfirmation = false, true
		r.Text = p.HandoffQuestion()
	case "accepted":
		r.Text = strings.TrimSpace(p.HandoffNotice)
		if r.Text == "" {
			r.Text = AIHandoffNotice
		}
	case "declined":
		r.Handoff = false
		r.Text = "Entendido, seguimos por aquí. ¿En qué puedo ayudarte?"
	}
	return r
}

func (p AIBotProfile) LocalHandoff(question string, pending bool) (AIBotReply, bool) {
	reason := AIHandoffReason(question)
	if reason == "opt_out" {
		return p.HandoffReply(reason), true
	}
	if reason == "unsafe" {
		return AIBotSensitiveReply(question), true
	}
	if AIBotInjection(question) {
		return AIBotPrivateReply(), true
	}
	if pending && (reason == "" || reason == "requested") {
		words := handoffWords(question)
		switch {
		case !strings.ContainsAny(question, "¿?？") && (handoffYes.MatchString(words) || handoffYesRequest.MatchString(words)):
			reason = "accepted"
		case handoffNo.MatchString(words):
			reason = "declined"
		}
	}
	if reason == "" {
		return AIBotReply{}, false
	}
	return p.HandoffReply(reason), true
}

// The model can propose a transfer but can never accept one. Explicit
// consent is recognized locally, before generation, against a verified prompt.
func (p AIBotProfile) ModelHandoff(answer AIBotReply, _ bool) AIBotReply {
	if answer.Handoff {
		if answer.HandoffReason == "requested" || answer.HandoffReason == "accepted" {
			return p.HandoffReply("requested")
		}
		return p.HandoffReply("policy")
	}
	if !answer.AwaitingConfirmation {
		if words := handoffWords(answer.Text); answer.HandoffReason == "" &&
			(announcedTransfer.MatchString(words) || transferClaim.MatchString(words) && staffWords.MatchString(words)) {
			return p.HandoffReply("requested")
		}
		return answer
	}
	// For a missing business detail, keep the useful part and let the
	// server supply the one canonical, verifiable question.
	context, _, _ := strings.Cut(answer.Text, "¿")
	context = strings.TrimSpace(context)
	prompt := p.HandoffQuestion()
	words := handoffWords(context)
	if context != "" && !strings.Contains(context, "?") && !staffWords.MatchString(words) &&
		!announcedTransfer.MatchString(words) && !transferClaim.MatchString(words) &&
		SafeAIBotText(context+" "+prompt, AIBotMaxReply) {
		prompt = context + " " + prompt
	}
	return AIBotReply{Text: prompt, AwaitingConfirmation: true}
}
