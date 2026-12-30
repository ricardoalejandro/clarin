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
)

// Fast paths are whole standalone commands. Never infer a request from
// a reference to an advisor embedded in a question, quotation or condition.
var (
	handoffCommand = regexp.MustCompile(`^(?:hola )?(?:por favor |porfa )?(?:(?:(?:quiero|quisiera|deseo|prefiero|necesito|puedo|me|me puedes|me podrias|me puede) )?` +
		contactVerb + ` (?:a |al |con )(?:` + humanNoun + `|(?:el )?equipo)|` +
		`(?:quiero|quisiera|prefiero|solicito|me puede atender|que me atienda) ` + humanNoun + `|` +
		humanNoun + ` (?:por favor|porfa|porfavor)|(?:speak|talk) (?:to|with) (?:a )?(?:person|human|agent))(?: por favor| porfavor| porfa| gracias)?$`)
	plainCommand      = regexp.MustCompile(`^[\pL\pM\s¡!.,¿?？]+$`)
	handoffYesRequest = regexp.MustCompile(`^si (?:quiero |deseo )?(?:hablar con |comunicarme con )?` + humanNoun + `(?: por favor| gracias)?$`)
	handoffYes        = regexp.MustCompile(`^(?:si|acepto|confirmo|yes|si deseo|de acuerdo|adelante)(?: (?:por favor|porfavor|porfa|gracias|pasame|quiero|deseo|estoy de acuerdo|que me atienda una persona|quedo atento|quedo atenta|acepto|confirmo|adelante|claro|si))*$`)
	handoffAmbiguous  = regexp.MustCompile(`^(?:ok|okay|claro|vale|perfecto|correcto|dale|esta bien|por supuesto|entiendo)(?: gracias| por favor)?$`)
	staffWords        = regexp.MustCompile(`(?:^| )(?:equipo|asesora?|agente|operadora?|representante|human[oa]|persona|alguien|atencion personal|team|human|person|agent)(?: |$)`)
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
	return AIBotReply{HandoffReason: "unsafe", Text: "Puedo orientarte con información pública sobre nuestros servicios. ¿Qué te gustaría conocer?"}
}

func AIBotScopeReply() AIBotReply {
	return AIBotReply{HandoffReason: "policy", Text: "¿Qué te gustaría saber sobre nuestros servicios?"}
}

// Allow a short follow-up in the agent's voice, never an action or a
// contact destination. This turn stays outside conversational memory.
func AIBotScopeQuestion(text string) AIBotReply {
	reply := AIBotScopeReply()
	words := handoffWords(text)
	if SafeAIBotText(text, 240) && words != "" && strings.HasSuffix(text, "?") &&
		strings.Count(text, "?") == 1 && !strings.ContainsAny(text, "\n\r@/:.\\<>[]{}=#") &&
		strings.IndexFunc(text, unicode.IsDigit) < 0 && !transferClaim.MatchString(words) && !announcedTransfer.MatchString(words) {
		reply.Text = text
	}
	return reply
}

// The trial compares what Clarín actually returned after applying its
// safeguards. This label has no authority in a live conversation.
func (r AIBotReply) TrialOutcome() string {
	switch {
	case r.AwaitingConfirmation:
		return "offer"
	case r.HandoffReason == "unsafe":
		return "privacy"
	case r.HandoffReason == "policy":
		return "off_topic"
	case r.HandoffReason == "accepted", r.HandoffReason == "declined", r.HandoffReason == "opt_out":
		return r.HandoffReason
	case r.ImageID != "":
		return "image"
	case r.Clarification:
		return "clarify"
	default:
		return "answer"
	}
}

func AIBotSensitiveReply(question string) AIBotReply {
	text := "Para proteger tus datos, vuelve a escribir tu consulta sin claves, códigos ni información privada."
	if utf8.RuneCountInString(question) > AIBotMaxMessage {
		text = "El mensaje es muy largo. ¿Puedes enviarme una consulta breve a la vez y sin datos privados?"
	}
	return AIBotReply{HandoffReason: "unsafe", Text: text}
}

// Protected stops and secrets precede the model. Only an unambiguous,
// complete request skips generation to show the exact configured prompt.
func AIHandoffReason(question string) string {
	if AIBotOptOut(question) || splitStop(question) {
		return "opt_out"
	}
	if !SafeAIBotText(question, AIBotMaxMessage) {
		return "unsafe"
	}
	words := handoffWords(question)
	if plainCommand.MatchString(question) && handoffCommand.MatchString(words) && !(strings.ContainsAny(question, "¿?？") && strings.HasPrefix(words, "necesito ")) {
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
	if pending && (reason == "" || reason == "requested") {
		words := handoffWords(question)
		switch {
		case handoffYes.MatchString(words) || handoffYesRequest.MatchString(words):
			// Never turn a quoted, questioning or qualified "yes" into consent.
			if strings.ContainsAny(question, "¿?？") || !plainCommand.MatchString(question) {
				return p.HandoffReply("requested"), true
			}
			reason = "accepted"
		case handoffAmbiguous.MatchString(words):
			return p.HandoffReply("requested"), true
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
